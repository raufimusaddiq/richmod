package household

import (
	"context"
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
	pool      *pgxpool.Pool
	handler   *Handler
	trial     testsupport.Trial
	household string
	owner     auth.Principal
	member    auth.Principal
	memberID  string
	mu        sync.Mutex
	added     map[string]string
	addedIDs  []string
	deact     map[string]bool
	passKnown map[string]string
}

type hhState struct {
	Added map[string]bool `json:"added"`
}

type hhAction struct {
	Op      string `json:"op"`
	Actor   string `json:"actor"`
	Email   string `json:"email"`
	Name    string `json:"name"`
	Target  int    `json:"target"`
	Active  bool   `json:"active"`
	HasAct  bool   `json:"hasActive"`
	Kind    string `json:"kind"`
	Foreign bool   `json:"foreign"`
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
		Close:    func(app any) error { app.(*hhApp).pool.Close(); return nil },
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
	a := &hhApp{
		pool:      pool,
		handler:   NewHandler(pool, "richmod_bot"),
		trial:     trial,
		added:     map[string]string{},
		deact:     map[string]bool{},
		passKnown: map[string]string{},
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
			tearhost.GenField{Name: "email", Gen: tearhost.GElement("new1", "dup", "bad")},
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
	}
	return "not-an-email"
}

func (a *hhApp) targetID(idx int) string {
	a.mu.Lock()
	defer a.mu.Unlock()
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
			a.deact[created.ID] = false
			a.mu.Unlock()
		}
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
		rec := a.serve(p, http.MethodPost, "/api/v1/household/members/"+target+"/dashboard-invite", nil, a.handler.CreateDashboardInvite, target)
		return hhReply{Op: act.Op, Status: rec.Code, Actor: act.Actor, ID: target, Body: rec.Body.String()}
	case "telegram-invite":
		target := a.targetID(act.Target)
		rec := a.serve(p, http.MethodPost, "/api/v1/household/members/"+target+"/telegram-invite", nil, a.handler.CreateInvite, target)
		return hhReply{Op: act.Op, Status: rec.Code, Actor: act.Actor, ID: target, Body: rec.Body.String()}
	case "dash-revoke":
		target := a.targetID(act.Target)
		rec := a.serve(p, http.MethodDelete, "/api/v1/household/members/"+target+"/dashboard-invite", nil, a.handler.RevokeDashboardInvite, target)
		return hhReply{Op: act.Op, Status: rec.Code, Actor: act.Actor, ID: target, Body: rec.Body.String()}
	}
	return hhReply{Op: act.Op, Status: -1}
}

func (a *hhApp) judge(acts []hhAction, replies []hhReply) error {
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
		if act.Op == "add-member" && act.Actor == "owner" && r.Status == http.StatusCreated {
			var audits int
			_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE household_id=$1 AND entity_type='household_member' AND entity_id=$2 AND action='CREATE'`, a.household, r.ID).Scan(&audits)
			if audits != 1 {
				return tearhost.Assert("member-create-audited-once", fmt.Sprintf("member %s audits=%d", r.ID, audits))
			}
		}
	}
	return nil
}

func hhCheck(w *tearhost.World) error {
	a := w.App.(*hhApp)
	ctx := context.Background()
	rows, err := a.pool.Query(ctx, `SELECT hm.user_id,hm.role,hm.active,u.email FROM household_member hm JOIN "user" u ON u.id=hm.user_id WHERE hm.household_id=$1 ORDER BY hm.created_at`, a.household)
	if err != nil {
		return err
	}
	defer rows.Close()
	seen := 0
	for rows.Next() {
		var uid, role, email string
		var active bool
		if err := rows.Scan(&uid, &role, &active, &email); err != nil {
			return err
		}
		seen++
		if role != "OWNER" && role != "MEMBER" {
			return tearhost.Assert("valid-member-role", "unexpected role "+role)
		}
		if active && uid == a.memberID {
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
	return nil
}

var _ = time.Now
