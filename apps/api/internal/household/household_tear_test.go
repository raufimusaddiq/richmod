package household

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/api/internal/auth"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func init() {
	RegisterTear(householdModelDef())
}

type hhApp struct {
	pool          *pgxpool.Pool
	smallPool     *pgxpool.Pool
	handler       *Handler
	smallHandler  *Handler
	trial         testsupport.Trial
	household     string
	foreignHH     string
	foreignMember string
	foreignMail   string
	adoptMail     string
	owner         auth.Principal
	member        auth.Principal
	memberID      string
	telegramID    int64
	mu            sync.Mutex
	added         map[string]string
	addedIDs      []string
	deactAudits   map[string]int
	actAudits     map[string]int
	movedAway     bool
}

type hhState struct {
	Added map[string]bool `json:"added"`
}

type hhAction struct {
	Op     string `json:"op"`
	Actor  string `json:"actor"`
	Email  string `json:"email"`
	Name   string `json:"name"`
	Target int    `json:"target"`
	Active bool   `json:"active"`
	Kind   string `json:"kind"`
}

type hhReply struct {
	Op     string `json:"op"`
	Status int    `json:"status"`
	Body   string `json:"body,omitempty"`
	ID     string `json:"id,omitempty"`
	Actor  string `json:"actor,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Tag    string `json:"tag,omitempty"`
}

func householdModelDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "household-members-model",
			Description: "owner-only member management, cross-household isolation, invites, deactivate/reactivate",
			MaxSteps:    12,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &hhState{Added: map[string]bool{}} },
		Open:     hhOpen,
		Close: func(app any) error {
			a := app.(*hhApp)
			a.pool.Close()
			a.smallPool.Close()
			return nil
		},
		Observe: func(any, tearhost.Ctx) tearhost.Raw {
			return tearhost.Raw(`{"ok":true}`)
		},
		Choices: hhChoices,
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := hhRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: hhRound,
		Check: hhCheck,
	}
}

func hhOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		return nil, err
	}
	trial := testsupport.NewTrial(ctx, "household-model")
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		pool.Close()
		return nil, err
	}
	cfg.MaxConns = 1
	smallPool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		pool.Close()
		return nil, err
	}
	a := &hhApp{
		pool:         pool,
		smallPool:    smallPool,
		handler:      NewHandler(pool, "richmod_bot"),
		smallHandler: NewHandler(smallPool, "richmod_bot"),
		trial:        trial,
		added:        map[string]string{},
		deactAudits:  map[string]int{},
		actAudits:    map[string]int{},
	}
	if err := a.seed(); err != nil {
		pool.Close()
		return nil, err
	}
	return a, nil
}

func (a *hhApp) seedUser(email, name, role string, household string) (string, error) {
	bg := context.Background()
	var id string
	if err := a.pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,$2,'unused') RETURNING id`, email, name).Scan(&id); err != nil {
		return "", err
	}
	if _, err := a.pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,$3)`, household, id, role); err != nil {
		return "", err
	}
	return id, nil
}

func (a *hhApp) seed() error {
	bg := context.Background()
	if err := a.pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, a.trial.Household).Scan(&a.household); err != nil {
		return err
	}
	ownerID, err := a.seedUser(fmt.Sprintf("hh-owner-%d@example.test", a.trial.Stamp), "Owner", "OWNER", a.household)
	if err != nil {
		return err
	}
	memberID, err := a.seedUser(fmt.Sprintf("hh-member-%d@example.test", a.trial.Stamp), "Member", "MEMBER", a.household)
	if err != nil {
		return err
	}
	a.memberID = memberID
	a.owner = auth.Principal{UserID: ownerID, HasHousehold: true, HouseholdID: a.household, HouseholdRole: "OWNER"}
	a.member = auth.Principal{UserID: memberID, HasHousehold: true, HouseholdID: a.household, HouseholdRole: "MEMBER"}
	if err := a.pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("Foreign %d", a.trial.Stamp)).Scan(&a.foreignHH); err != nil {
		return err
	}
	a.foreignMail = fmt.Sprintf("hh-foreign-%d@example.test", a.trial.Stamp)
	fm, err := a.seedUser(a.foreignMail, "Foreign Member", "MEMBER", a.foreignHH)
	if err != nil {
		return err
	}
	a.foreignMember = fm
	ftok := fmt.Sprintf("foreign-invite-%d", a.trial.Stamp)
	fdigest := sha256.Sum256([]byte(ftok))
	if _, err := a.pool.Exec(bg, `INSERT INTO dashboard_account_invite(household_id,user_id,token_hash,status,expires_at,created_by_user_id) VALUES($1,$2,$3,'PENDING',now()+interval '1 hour',$2)`, a.foreignHH, fm, fdigest[:]); err != nil {
		return err
	}
	a.adoptMail = fmt.Sprintf("hh-adopt-%d@example.test", a.trial.Stamp)
	if _, err := a.pool.Exec(bg, `INSERT INTO "user"(email,display_name,password_hash,google_sub,google_linked_at) VALUES($1,'Google Waiting','unused-g',$2,now())`, a.adoptMail, fmt.Sprintf("sub-adopt-%d", a.trial.Stamp)); err != nil {
		return err
	}
	a.telegramID = a.trial.Stamp%8_000_000_000 + 1_000_000_000
	if _, err := a.pool.Exec(bg, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id,active) VALUES($1,$2,$3,true)`, a.telegramID, a.household, memberID); err != nil {
		return err
	}
	digest := sha256.Sum256([]byte(fmt.Sprintf("hh-session-%d", a.trial.Stamp)))
	if _, err := a.pool.Exec(bg, `INSERT INTO session(user_id,token_hash,expires_at) VALUES($1,$2,now()+interval '1 day')`, memberID, digest[:]); err != nil {
		return err
	}
	return nil
}

func (a *hhApp) principalFor(actor string) auth.Principal {
	switch actor {
	case "member":
		return a.member
	case "nohousehold":
		return auth.Principal{UserID: "no-household-user"}
	}
	return a.owner
}

func hhChoices(w *tearhost.World) ([]tearhost.Choice, error) {
	a := w.App.(*hhApp)
	a.mu.Lock()
	nAdded := len(a.addedIDs)
	a.mu.Unlock()
	choices := []tearhost.Choice{
		tearhost.Generated("add-member", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("add-member")},
			tearhost.GenField{Name: "actor", Gen: tearhost.GElement("owner", "member", "nohousehold")},
			tearhost.GenField{Name: "email", Gen: tearhost.GElement("new1", "dup", "bad", "foreign", "adopt")},
			tearhost.GenField{Name: "name", Gen: tearhost.GElement("Anggota Baru", "", "   ")},
		), 3),
		tearhost.Generated("list-members", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("list-members")},
			tearhost.GenField{Name: "actor", Gen: tearhost.GElement("owner", "member", "nohousehold")},
		), 1),
		tearhost.Generated("patch-seed-member", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("patch-member")},
			tearhost.GenField{Name: "actor", Gen: tearhost.GElement("owner", "member")},
			tearhost.GenField{Name: "target", Gen: tearhost.GConst(0)},
			tearhost.GenField{Name: "active", Gen: tearhost.GElement(true, false)},
		), 2),
		tearhost.Generated("dash-invite", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("dash-invite")},
			tearhost.GenField{Name: "actor", Gen: tearhost.GElement("owner", "member")},
			tearhost.GenField{Name: "target", Gen: tearhost.GConst(0)},
		), 1),
		tearhost.Generated("telegram-invite", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("telegram-invite")},
			tearhost.GenField{Name: "actor", Gen: tearhost.GElement("owner", "member")},
			tearhost.GenField{Name: "target", Gen: tearhost.GConst(0)},
		), 1),
		tearhost.Generated("dash-revoke", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("dash-revoke")},
			tearhost.GenField{Name: "actor", Gen: tearhost.GElement("owner", "member")},
			tearhost.GenField{Name: "target", Gen: tearhost.GConst(0)},
		), 1),
		tearhost.Generated("get-household", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("get-household")},
			tearhost.GenField{Name: "actor", Gen: tearhost.GElement("owner", "member", "nohousehold")},
		), 1),
		tearhost.Generated("foreign-ops", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("patch-member")},
			tearhost.GenField{Name: "actor", Gen: tearhost.GConst("owner")},
			tearhost.GenField{Name: "target", Gen: tearhost.GConst(-1)},
			tearhost.GenField{Name: "active", Gen: tearhost.GElement(true, false)},
		), 1),
		tearhost.Generated("foreign-dash-invite", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("dash-invite")},
			tearhost.GenField{Name: "actor", Gen: tearhost.GConst("owner")},
			tearhost.GenField{Name: "target", Gen: tearhost.GConst(-1)},
		), 1),
		tearhost.Generated("foreign-dash-revoke", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("dash-revoke")},
			tearhost.GenField{Name: "actor", Gen: tearhost.GConst("owner")},
			tearhost.GenField{Name: "target", Gen: tearhost.GConst(-1)},
		), 1),
		tearhost.Generated("add-dup-smallpool", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("add-dup-smallpool")},
			tearhost.GenField{Name: "actor", Gen: tearhost.GConst("owner")},
		), 1),
		tearhost.Generated("init-password", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("init-password")},
			tearhost.GenField{Name: "target", Gen: tearhost.GConst(0)},
		), 1),
		tearhost.Generated("fixture-expire-invite", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("fixture-expire-invite")},
			tearhost.GenField{Name: "target", Gen: tearhost.GConst(0)},
		), 1),
		tearhost.Generated("move-member-elsewhere", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("move-member-elsewhere")},
			tearhost.GenField{Name: "target", Gen: tearhost.GConst(0)},
		), 1),
	}
	if nAdded > 0 {
		choices = append(choices,
			tearhost.Generated("patch-added", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("patch-member")},
				tearhost.GenField{Name: "actor", Gen: tearhost.GElement("owner", "member")},
				tearhost.GenField{Name: "target", Gen: tearhost.GInt(1, int64(nAdded))},
				tearhost.GenField{Name: "active", Gen: tearhost.GElement(true, false)},
			), 2),
			tearhost.Generated("dash-invite-added", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("dash-invite")},
				tearhost.GenField{Name: "actor", Gen: tearhost.GElement("owner", "member")},
				tearhost.GenField{Name: "target", Gen: tearhost.GInt(1, int64(nAdded))},
			), 1),
		)
	}
	return choices, nil
}

func hhRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*hhApp)
	acts := make([]hhAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]hhReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = a.do(acts[i])
		}(i)
	}
	wg.Wait()
	if err := a.judge(acts, replies); err != nil {
		return nil, err
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		b, _ := json.Marshal(r)
		out[i] = b
	}
	return out, nil
}

func (a *hhApp) emailFor(kind string) string {
	switch kind {
	case "new1":
		return fmt.Sprintf("new1-%d@example.test", a.trial.Stamp)
	case "dup":
		mail := ""
		_ = a.pool.QueryRow(context.Background(), `SELECT email FROM "user" WHERE id=$1`, a.memberID).Scan(&mail)
		return mail
	case "foreign":
		return a.foreignMail
	case "adopt":
		return a.adoptMail
	}
	return "not-an-email"
}

func (a *hhApp) targetID(idx int) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if idx == -1 {
		return a.foreignMember
	}
	if idx == 0 {
		return a.memberID
	}
	if idx-1 >= 0 && idx-1 < len(a.addedIDs) {
		return a.addedIDs[idx-1]
	}
	return ""
}

func (a *hhApp) serve(p auth.Principal, method, path string, body any, handle func(http.ResponseWriter, *http.Request), id string) *httptest.ResponseRecorder {
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, path, strings.NewReader(string(raw)))
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if id != "" {
		r.SetPathValue("id", id)
	}
	r = r.WithContext(auth.ContextWithPrincipal(r.Context(), p))
	rec := httptest.NewRecorder()
	handle(rec, r)
	return rec
}

func (a *hhApp) do(act hhAction) hhReply {
	p := a.principalFor(act.Actor)
	switch act.Op {
	case "add-member":
		email := a.emailFor(act.Email)
		rec := a.serve(p, http.MethodPost, "/api/v1/household/members", map[string]any{"displayName": act.Name, "email": email}, a.handler.Members, "")
		r := hhReply{Op: act.Op, Status: rec.Code, Actor: act.Actor, Body: rec.Body.String()}
		if rec.Code == http.StatusCreated {
			var created struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &created)
			r.ID = created.ID
			a.mu.Lock()
			if _, ok := a.added[email]; !ok {
				a.added[email] = created.ID
				a.addedIDs = append(a.addedIDs, created.ID)
			}
			a.mu.Unlock()
		}
		r.Kind = act.Email
		return r
	case "list-members":
		rec := a.serve(p, http.MethodGet, "/api/v1/household/members", nil, a.handler.Members, "")
		return hhReply{Op: act.Op, Status: rec.Code, Actor: act.Actor, Body: rec.Body.String()}
	case "get-household":
		rec := a.serve(p, http.MethodGet, "/api/v1/household", nil, a.handler.Get, "")
		return hhReply{Op: act.Op, Status: rec.Code, Actor: act.Actor, Body: rec.Body.String()}
	case "patch-member":
		target := a.targetID(act.Target)
		if target == "" {
			return hhReply{Op: act.Op, Status: 0, Actor: act.Actor, Tag: "no-target"}
		}
		rec := a.serve(p, http.MethodPatch, "/api/v1/household/members/"+target, map[string]any{"active": act.Active}, a.handler.PatchMember, target)
		return hhReply{Op: act.Op, Status: rec.Code, Actor: act.Actor, ID: target, Body: rec.Body.String()}
	case "dash-invite":
		target := a.targetID(act.Target)
		var preInit bool
		var preExpired int
		_ = a.pool.QueryRow(context.Background(), `SELECT password_initialized_at IS NOT NULL FROM "user" WHERE id=$1`, target).Scan(&preInit)
		_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM dashboard_account_invite WHERE household_id=$1 AND user_id=$2 AND status='PENDING' AND expires_at<=now()`, a.household, target).Scan(&preExpired)
		rec := a.serve(p, http.MethodPost, "/api/v1/household/members/"+target+"/dashboard-invite", nil, a.handler.CreateDashboardInvite, target)
		r := hhReply{Op: act.Op, Status: rec.Code, Actor: act.Actor, ID: target, Body: rec.Body.String()}
		if preInit {
			r.Tag = "init"
		}
		if preExpired > 0 {
			r.Tag += "+expired"
		}
		return r
	case "telegram-invite":
		target := a.targetID(act.Target)
		rec := a.serve(p, http.MethodPost, "/api/v1/household/members/"+target+"/telegram-invite", nil, a.handler.CreateInvite, target)
		return hhReply{Op: act.Op, Status: rec.Code, Actor: act.Actor, ID: target, Body: rec.Body.String()}
	case "dash-revoke":
		target := a.targetID(act.Target)
		rec := a.serve(p, http.MethodDelete, "/api/v1/household/members/"+target+"/dashboard-invite", nil, a.handler.RevokeDashboardInvite, target)
		return hhReply{Op: act.Op, Status: rec.Code, Actor: act.Actor, ID: target, Body: rec.Body.String()}
	case "add-dup-smallpool":
		mail := ""
		_ = a.pool.QueryRow(context.Background(), `SELECT email FROM "user" WHERE id=$1`, a.memberID).Scan(&mail)
		rec := a.serve(p, http.MethodPost, "/api/v1/household/members", map[string]any{"displayName": "Family", "email": mail}, a.smallHandler.Members, "")
		return hhReply{Op: act.Op, Status: rec.Code, Actor: act.Actor, Body: rec.Body.String()}
	case "init-password":
		target := a.targetID(act.Target)
		_, _ = a.pool.Exec(context.Background(), `UPDATE "user" SET password_initialized_at=now() WHERE id=$1`, target)
		return hhReply{Op: act.Op, Status: http.StatusNoContent, ID: target}
	case "fixture-expire-invite":
		target := a.targetID(act.Target)
		_, _ = a.pool.Exec(context.Background(), `UPDATE dashboard_account_invite SET expires_at=now()-interval '1 minute' WHERE household_id=$1 AND user_id=$2 AND status='PENDING'`, a.household, target)
		return hhReply{Op: act.Op, Status: http.StatusNoContent, ID: target}
	case "move-member-elsewhere":
		target := a.targetID(act.Target)
		a.mu.Lock()
		already := a.movedAway
		a.movedAway = true
		a.mu.Unlock()
		if already {
			return hhReply{Op: act.Op, Status: http.StatusNoContent, ID: target, Tag: "already"}
		}
		rec := a.serve(a.owner, http.MethodPatch, "/api/v1/household/members/"+target, map[string]any{"active": false}, a.handler.PatchMember, target)
		if rec.Code != http.StatusNoContent {
			return hhReply{Op: act.Op, Status: rec.Code, ID: target, Body: rec.Body.String()}
		}
		_, _ = a.pool.Exec(context.Background(), `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'MEMBER') ON CONFLICT DO NOTHING`, a.foreignHH, target)
		return hhReply{Op: act.Op, Status: http.StatusNoContent, ID: target}
	}
	return hhReply{Op: act.Op, Status: -1}
}

func (a *hhApp) judge(acts []hhAction, replies []hhReply) error {
	ctx := context.Background()
	for i, r := range replies {
		act := acts[i]
		if r.Status >= 500 {
			return tearhost.Assert("household-no-5xx", fmt.Sprintf("%s %s got %d body=%s", act.Op, act.Actor, r.Status, r.Body))
		}
		guarded := act.Op == "add-member" || act.Op == "patch-member" || act.Op == "dash-invite" || act.Op == "telegram-invite" || act.Op == "dash-revoke"
		if guarded && act.Actor != "owner" {
			if r.Status == http.StatusCreated || r.Status == http.StatusNoContent {
				return tearhost.Assert("owner-only-writes", fmt.Sprintf("%s by %s succeeded with %d", act.Op, act.Actor, r.Status))
			}
		}
		if act.Target == -1 && act.Actor == "owner" && act.Op != "dash-revoke" {
			if r.Status == http.StatusCreated || r.Status == http.StatusNoContent {
				return tearhost.Assert("cross-household-untouched", fmt.Sprintf("%s on foreign member got %d", act.Op, r.Status))
			}
		}
		if act.Target == -1 && act.Op == "dash-revoke" {
			var pending int
			_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM dashboard_account_invite WHERE household_id=$1 AND user_id=$2 AND status='PENDING'`, a.foreignHH, a.foreignMember).Scan(&pending)
			if pending != 1 {
				return tearhost.Assert("cross-household-untouched", "foreign revoke changed the foreign invite")
			}
		}
		if act.Op == "list-members" || act.Op == "get-household" {
			if act.Actor == "nohousehold" && r.Status != http.StatusForbidden {
				return tearhost.Assert("household-required-reads", fmt.Sprintf("%s without household got %d", act.Op, r.Status))
			}
			if act.Actor == "owner" || act.Actor == "member" {
				if r.Status != http.StatusOK {
					return tearhost.Assert("member-reads-own-household", fmt.Sprintf("%s by %s got %d body=%s", act.Op, act.Actor, r.Status, r.Body))
				}
			}
		}
		if act.Op == "add-member" && act.Actor == "owner" {
			switch {
			case strings.TrimSpace(act.Name) == "" || act.Email == "bad":
				if r.Status != http.StatusBadRequest {
					return tearhost.Assert("add-member-validation", fmt.Sprintf("name=%q email=%s got %d", act.Name, act.Email, r.Status))
				}
			case act.Email == "dup":
				if r.Status != http.StatusConflict || !strings.Contains(r.Body, "sudah menjadi anggota") {
					return tearhost.Assert("duplicate-email-same-household", fmt.Sprintf("status=%d body=%s", r.Status, r.Body))
				}
			case act.Email == "foreign":
				if r.Status != http.StatusConflict || !strings.Contains(r.Body, "dipakai akun lain") {
					return tearhost.Assert("duplicate-email-used-elsewhere", fmt.Sprintf("status=%d body=%s", r.Status, r.Body))
				}
			case act.Email == "adopt":
				if r.Status != http.StatusCreated {
					return tearhost.Assert("adopt-householdless-user", fmt.Sprintf("status=%d body=%s", r.Status, r.Body))
				}
				var role string
				var active, googleKept bool
				if err := a.pool.QueryRow(ctx, `SELECT hm.role,hm.active,u.google_sub IS NOT NULL FROM household_member hm JOIN "user" u ON u.id=hm.user_id WHERE hm.household_id=$1 AND hm.user_id=$2`, a.household, r.ID).Scan(&role, &active, &googleKept); err != nil {
					return tearhost.Assert("adopt-householdless-user", "adopted membership missing: "+err.Error())
				}
				if role != "MEMBER" || !active || !googleKept {
					return tearhost.Assert("adopt-householdless-user", fmt.Sprintf("role=%s active=%v google=%v", role, active, googleKept))
				}
			}
		}
		if act.Op == "add-member" && act.Actor == "owner" && r.Status == http.StatusCreated {
			var audits int
			_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE household_id=$1 AND entity_type='household_member' AND entity_id=$2 AND action='CREATE'`, a.household, r.ID).Scan(&audits)
			if audits != 1 {
				return tearhost.Assert("member-create-audited-once", fmt.Sprintf("member %s audits=%d", r.ID, audits))
			}
		}
		if act.Op == "add-dup-smallpool" {
			if r.Status != http.StatusConflict || !strings.Contains(r.Body, "sudah menjadi anggota") {
				return tearhost.Assert("add-duplicate-one-conn-pool", fmt.Sprintf("status=%d body=%s", r.Status, r.Body))
			}
		}
		if act.Op == "patch-member" && act.Actor == "owner" && act.Target >= 0 && r.Status == http.StatusNoContent {
			a.mu.Lock()
			if act.Active {
				a.actAudits[r.ID]++
			} else {
				a.deactAudits[r.ID]++
			}
			a.mu.Unlock()
			var audits int
			want := "DEACTIVATE"
			if act.Active {
				want = "ACTIVATE"
			}
			_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE household_id=$1 AND entity_type='household_member' AND entity_id=$2 AND action=$3`, a.household, r.ID, want).Scan(&audits)
			a.mu.Lock()
			exp := a.deactAudits[r.ID]
			if act.Active {
				exp = a.actAudits[r.ID]
			}
			a.mu.Unlock()
			if audits != exp {
				return tearhost.Assert("member-patch-audited", fmt.Sprintf("%s audits=%d want %d", want, audits, exp))
			}
			if !act.Active {
				var teleActive, hasPendingDash, hasPendingTele, liveSessions int
				_ = a.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM telegram_identity WHERE household_id=$1 AND user_id=$2 AND active),(SELECT count(*) FROM dashboard_account_invite WHERE household_id=$1 AND user_id=$2 AND status='PENDING'),(SELECT count(*) FROM telegram_link_invite WHERE household_id=$1 AND user_id=$2 AND status='PENDING')`, a.household, r.ID).Scan(&teleActive, &hasPendingDash, &hasPendingTele)
				_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM session WHERE user_id=$1 AND revoked_at IS NULL AND NOT EXISTS(SELECT 1 FROM household_member WHERE user_id=$1 AND active)`, r.ID).Scan(&liveSessions)
				if teleActive != 0 || hasPendingDash != 0 || hasPendingTele != 0 || liveSessions != 0 {
					return tearhost.Assert("deactivate-revokes-every-way-back-in", fmt.Sprintf("tele=%d dash=%d teleInv=%d sessions=%d", teleActive, hasPendingDash, hasPendingTele, liveSessions))
				}
			}
			if act.Active {
				var activeNow bool
				_ = a.pool.QueryRow(ctx, `SELECT active FROM household_member WHERE household_id=$1 AND user_id=$2`, a.household, r.ID).Scan(&activeNow)
				if !activeNow {
					return tearhost.Assert("reactivate-restores-member", "member still inactive after reactivate")
				}
			}
		}
		if act.Op == "patch-member" && act.Actor == "owner" && act.Active && act.Target >= 0 && r.Status == http.StatusConflict {
			a.mu.Lock()
			moved := a.movedAway
			a.mu.Unlock()
			if !moved {
				return tearhost.Assert("reactivate-active-elsewhere-refused", "reactivate got 409 without the member being active elsewhere")
			}
		}
		if act.Op == "patch-member" && act.Actor == "owner" && act.Active && act.Target >= 0 && r.Status == http.StatusNoContent {
			var elsewhere int
			_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM household_member WHERE user_id=$1 AND active AND household_id<>$2`, r.ID, a.household).Scan(&elsewhere)
			a.mu.Lock()
			moved := a.movedAway
			a.mu.Unlock()
			if moved && elsewhere > 0 {
				return tearhost.Assert("reactivate-active-elsewhere-refused", "member reactivated while active elsewhere")
			}
		}
		if act.Op == "dash-invite" && act.Actor == "owner" && act.Target >= 0 && r.Status == http.StatusCreated {
			var body struct {
				Purpose string `json:"purpose"`
			}
			_ = json.Unmarshal([]byte(r.Body), &body)
			initialized := strings.Contains(r.Tag, "init")
			want := "SETUP"
			if initialized {
				want = "RESET"
			}
			if body.Purpose != want {
				return tearhost.Assert("dashboard-invite-purpose", fmt.Sprintf("purpose=%q want %q (initialized=%v)", body.Purpose, want, initialized))
			}
			if strings.Contains(r.Tag, "expired") {
				var swept int
				if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM dashboard_account_invite WHERE household_id=$1 AND user_id=$2 AND status='EXPIRED'`, a.household, r.ID).Scan(&swept); err != nil {
					return err
				}
				if swept < 1 {
					return tearhost.Assert("invite-expired-swept", "expired pending invite was not swept to EXPIRED")
				}
			}
		}
		if act.Op == "dash-invite" && act.Actor == "owner" && act.Target >= 0 && r.Status == http.StatusConflict {
			var pending int
			var memberActive bool
			_ = a.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM dashboard_account_invite WHERE household_id=$1 AND user_id=$2 AND status='PENDING' AND expires_at>now()),(SELECT active FROM household_member WHERE household_id=$1 AND user_id=$2)`, a.household, r.ID).Scan(&pending, &memberActive)
			if pending == 0 && memberActive {
				return tearhost.Assert("dashboard-invite-duplicate-pending", "409 without a pending invite or ineligible member")
			}
		}
		if act.Op == "telegram-invite" && act.Actor == "owner" && act.Target >= 0 && r.Status == http.StatusCreated {
			var body struct {
				ExpiresAt time.Time `json:"expiresAt"`
			}
			_ = json.Unmarshal([]byte(r.Body), &body)
			delta := time.Until(body.ExpiresAt)
			if delta < 10*time.Minute || delta > 20*time.Minute {
				return tearhost.Assert("telegram-invite-15min", fmt.Sprintf("expires in %v", delta))
			}
		}
		if act.Op == "telegram-invite" && act.Actor == "owner" && act.Target >= 0 && r.Status == http.StatusConflict {
			var pending, teleActive int
			var memberActive bool
			_ = a.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM telegram_link_invite WHERE household_id=$1 AND user_id=$2 AND status='PENDING' AND expires_at>now()),(SELECT count(*) FROM telegram_identity WHERE household_id=$1 AND user_id=$2 AND active),(SELECT active FROM household_member WHERE household_id=$1 AND user_id=$2)`, a.household, r.ID).Scan(&pending, &teleActive, &memberActive)
			if pending == 0 && teleActive == 0 && memberActive {
				return tearhost.Assert("telegram-invite-conflict-reason", "409 telegram invite without pending invite, active identity or inactive member")
			}
		}
	}
	return nil
}

func hhCheck(w *tearhost.World) error {
	a := w.App.(*hhApp)
	ctx := context.Background()
	rows, err := a.pool.Query(ctx, `SELECT hm.role FROM household_member hm WHERE hm.household_id=$1 ORDER BY hm.created_at`, a.household)
	if err != nil {
		return err
	}
	defer rows.Close()
	seen := 0
	for rows.Next() {
		var role string
		if err := rows.Scan(&role); err != nil {
			return err
		}
		seen++
		if role != "OWNER" && role != "MEMBER" {
			return tearhost.Assert("valid-member-role", "unexpected role "+role)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if seen < 2 {
		return tearhost.Assert("seed-members-present", "seed members missing")
	}
	rec := a.serve(a.owner, http.MethodGet, "/api/v1/household", nil, a.handler.Get, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), a.household) {
		return tearhost.Assert("get-own-household", "Get returned wrong household: "+rec.Body.String())
	}
	var pending int
	if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM household_member hm WHERE hm.household_id=$1 AND NOT hm.active AND EXISTS(SELECT 1 FROM dashboard_account_invite di WHERE di.household_id=hm.household_id AND di.user_id=hm.user_id AND di.status='PENDING')`, a.household).Scan(&pending); err != nil {
		return err
	}
	if pending > 0 {
		return tearhost.Assert("deactivated-no-pending-invite", "an inactive member still has a pending dashboard invite")
	}
	var foreignActive bool
	if err := a.pool.QueryRow(ctx, `SELECT active FROM household_member WHERE household_id=$1 AND user_id=$2`, a.foreignHH, a.foreignMember).Scan(&foreignActive); err != nil {
		return err
	}
	if !foreignActive {
		return tearhost.Assert("cross-household-untouched", "foreign membership changed")
	}
	var foreignPending int
	if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM dashboard_account_invite WHERE household_id=$1 AND user_id=$2 AND status='PENDING'`, a.foreignHH, a.foreignMember).Scan(&foreignPending); err != nil {
		return err
	}
	if foreignPending != 1 {
		return tearhost.Assert("cross-household-untouched", "foreign invite rows changed")
	}
	return nil
}
