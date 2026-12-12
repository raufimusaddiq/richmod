package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"crypto/sha256"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/api/internal/auth"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func init() {
	RegisterTear(adminModelDef())
}

type adApp struct {
	mu      sync.Mutex
	pool    *pgxpool.Pool
	h       *Handler
	schema  string
	spool   *pgxpool.Pool
	sh      *Handler
	stamp   string
	admins  []string
	targets []string
	hh      string
	fhh     string
	adminP  auth.Principal
	plainP  auth.Principal
}

type adAction struct {
	Op       string `json:"op"`
	Kind     string `json:"kind"`
	Who      string `json:"who"`
	Idx      int    `json:"idx"`
	Field    string `json:"field"`
	Value    bool   `json:"value"`
	Email    string `json:"email"`
	Telegram int64  `json:"telegram"`
	Reset    bool   `json:"reset"`
	Cursor   string `json:"cursor"`
	Query    string `json:"query"`
}

type adReply struct {
	Op     string `json:"op"`
	Status int    `json:"status"`
	Kind   string `json:"kind,omitempty"`
	Code   string `json:"code,omitempty"`
}

func adminModelDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:      tearhost.TestInfo{ID: "admin-model", Description: "super-admin gate, patch-user lockouts and audit, household create/reissue, paged cursor rejection, overview health, review-ops counts and redaction", MaxSteps: 12, Hosts: []string{"app"}, Concurrency: 2},
		NewState:  func() any { return &struct{}{} },
		Open:      adOpen,
		Close: func(app any) error {
			a := app.(*adApp)
			if a.schema != "" {
				_, _ = a.pool.Exec(context.Background(), `DROP SCHEMA IF EXISTS "`+a.schema+`" CASCADE`)
			}
			if a.spool != nil {
				a.spool.Close()
			}
			a.pool.Close()
			return nil
		},
		Observe:   func(app any, _ tearhost.Ctx) tearhost.Raw { b, _ := json.Marshal(map[string]any{"admins": len(app.(*adApp).admins)}); return b },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("gate", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("gate")},
					tearhost.GenField{Name: "who", Gen: tearhost.GElement("super", "plain", "none")},
				), 1),
				tearhost.Generated("patch-user", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("patch-user")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("self-deactivate", "self-demote", "last-admin-demote", "deactivate-other", "activate-other", "grant-super", "unknown-user", "both-change")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GInt(0, 2)},
				), 3),
				tearhost.Generated("create-household", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("create-household")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("valid", "bad-email", "blank-name", "unknown-field", "neg-telegram", "existing-email", "linked-telegram", "plain-caller", "adopt-google", "adopt-former")},
				), 2),
				tearhost.Generated("reissue", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("reissue")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("unknown-hh", "no-reset", "reset")},
				), 1),
				tearhost.Generated("paged-cursor", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("paged-cursor")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("jobs", "llmcalls", "logs", "platformaudit", "householdaudit", "allaudit", "projections")},
					tearhost.GenField{Name: "cursor", Gen: tearhost.GElement("garbage", "percent", "wrongkind")},
				), 2),
				tearhost.Generated("overview", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("overview")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("healthy", "stale", "none", "decision-excluded")},
				), 1),
				tearhost.Generated("households-list", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("households-list")},
					tearhost.GenField{Name: "query", Gen: tearhost.GElement("", "name", "email", "nomatch")},
				), 1),
				tearhost.Generated("patch-fresh", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("patch-fresh")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("deactivate-fresh", "grant-fresh", "concurrent-demote", "session-revoke", "both-fresh")},
				), 1),
				tearhost.Generated("review-ops", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("review-ops")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("summary", "projections-redaction", "job-detail", "job-detail-refs", "overview-hh", "overview-hh-404", "audit-no-hh", "page-walk", "tarc-deliver", "tarc-webonly", "web-escape", "web-voluntary", "delivery-stale", "surface-split", "tarc-snapshot")},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := adRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: adRound,
	}
}

func adOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (any, error) { pool.Close(); return nil, err }
	schema := fmt.Sprintf("adminfs_%d", time.Now().UnixNano())
	if _, err := pool.Exec(context.Background(), `CREATE SCHEMA "`+schema+`"`); err != nil {
		return fail(err)
	}
	for _, tbl := range []string{`"user"`, "session", "platform_audit_log"} {
		if _, err := pool.Exec(context.Background(), `CREATE TABLE "`+schema+`".`+tbl+` (LIKE public.`+tbl+` INCLUDING ALL)`); err != nil {
			return fail(err)
		}
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return fail(err)
	}
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, `SET search_path TO "`+schema+`",public`)
		return err
	}
	spool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		return fail(err)
	}
	_ = spool
	trial := testsupport.NewTrial(ctx, "admin-model")
	stamp := fmt.Sprintf("%d", time.Now().UnixNano())
	bg := context.Background()
	a := &adApp{pool: pool, h: NewHandler(pool, false, "responses"), stamp: stamp, schema: schema, spool: spool, sh: NewHandler(spool, false, "responses")}
	if err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household).Scan(&a.hh); err != nil {
		return fail(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household+"-foreign").Scan(&a.fhh); err != nil {
		return fail(err)
	}
	mkUser := func(label string, super, active bool) (string, error) {
		var id string
		err := pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash,is_super_admin,active) VALUES($1,$2,'x',$3,$4) RETURNING id`, fmt.Sprintf("%s-%s-%s@example.test", strings.ToLower(label), strings.ToLower(trial.Prefix), stamp), label, super, active).Scan(&id)
		return id, err
	}
	for _, label := range []string{"adminA", "adminB"} {
		id, err := mkUser(label, true, true)
		if err != nil {
			return fail(err)
		}
		a.admins = append(a.admins, id)
	}
	for _, label := range []string{"target", "plain"} {
		id, err := mkUser(label, false, true)
		if err != nil {
			return fail(err)
		}
		a.targets = append(a.targets, id)
	}
	if _, err := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, a.hh, a.admins[0]); err != nil {
		return fail(err)
	}
	a.adminP = auth.Principal{UserID: a.admins[0], IsSuperAdmin: true, HasHousehold: true, HouseholdID: a.hh, HouseholdRole: "OWNER"}
	a.plainP = auth.Principal{UserID: a.targets[1], HasHousehold: true, HouseholdID: a.hh, HouseholdRole: "MEMBER"}
	return a, nil
}

func adRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*adApp)
	acts := make([]adAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]adReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = adDo(a, acts[i])
		}(i)
	}
	wg.Wait()
	for i := range replies {
		if err := adJudge(a, acts[i], replies[i]); err != nil {
			return nil, err
		}
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func (a *adApp) call(p auth.Principal, path, body string, h http.HandlerFunc, pathVal string) *httptest.ResponseRecorder {
	var rdr *bytes.Buffer
	if body == "" {
		rdr = bytes.NewBuffer(nil)
	} else {
		rdr = bytes.NewBufferString(body)
	}
	req := httptest.NewRequest(http.MethodPost, path, rdr)
	if pathVal != "" {
		req.SetPathValue("householdId", pathVal)
		req.SetPathValue("id", pathVal)
	}
	req = req.WithContext(auth.ContextWithPrincipal(req.Context(), p))
	rec := httptest.NewRecorder()
	a.h.Require(h).ServeHTTP(rec, req)
	return rec
}

func adCode(rec *httptest.ResponseRecorder) string {
	var body map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return body["error"]
}

func adDo(a *adApp, act adAction) adReply {
	if act.Op == "review-ops" || act.Op == "households-list" {
		a.mu.Lock()
		defer a.mu.Unlock()
	}
	ctx := context.Background()
	switch act.Op {
	case "gate":
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/users", nil)
		switch act.Who {
		case "super":
			req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.adminP))
		case "plain":
			req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.plainP))
		}
		rec := httptest.NewRecorder()
		a.h.Require(http.HandlerFunc(a.h.Users)).ServeHTTP(rec, req)
		return adReply{Op: act.Op, Status: rec.Code, Code: adCode(rec)}
	case "patch-user":
		return adPatchUser(a, act)
	case "create-household":
		return adCreateHousehold(a, act)
	case "reissue":
		return adReissue(a, act)
	case "paged-cursor":
		return adPagedCursor(a, act)
	case "overview":
		return adOverview(a, act)
	case "households-list":
		return adHouseholdsList(a, act)
	case "patch-fresh":
		return adPatchFresh(a, act)
	case "review-ops":
		return adReviewOps(a, act)
	}
	_ = ctx
	return adReply{Op: act.Op, Status: -1}
}

func adPatchUser(a *adApp, act adAction) adReply {
	ctx := context.Background()
	target := a.targets[0]
	body := `{}`
	switch act.Kind {
	case "self-deactivate":
		target = a.admins[0]
		body = `{"active":false}`
	case "self-demote":
		target = a.admins[0]
		body = `{"isSuperAdmin":false}`
	case "last-admin-demote":
		target = a.admins[1]
		body = `{"isSuperAdmin":false}`
	case "deactivate-other":
		body = `{"active":false}`
	case "activate-other":
		body = `{"active":true}`
	case "grant-super":
		body = `{"isSuperAdmin":true}`
	case "unknown-user":
		target = "00000000-0000-4000-8000-000000000000"
		body = `{"active":false}`
	case "both-change":
		body = `{"active":false,"isSuperAdmin":true}`
	}
	before := a.auditCount(ctx, target)
	rec := a.call(a.adminP, "/api/v1/admin/users/"+target, body, a.h.PatchUser, target)
	after := a.auditCount(ctx, target)
	changed := after - before
	kind := fmt.Sprintf("changed=%d", changed)
	if rec.Code == 409 {
		kind = adCode(rec)
	} else if rec.Code == 404 {
		kind = "USER_NOT_FOUND"
	}
	return adReply{Op: act.Op, Status: rec.Code, Kind: kind, Code: adCode(rec)}
}

func (a *adApp) auditCount(ctx context.Context, target string) int {
	var n int
	_ = ctx
	_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM platform_audit_log WHERE entity_type='USER' AND entity_id=$1`, target).Scan(&n)
	return n
}

func adCreateHousehold(a *adApp, act adAction) adReply {
	ctx := context.Background()
	stamp := a.stamp
	uniq := time.Now().UnixNano()
	email := fmt.Sprintf("new-owner-%s-%d@example.test", stamp, uniq)
	body := fmt.Sprintf(`{"householdName":"Keluarga %s","ownerName":"Pemilik","ownerEmail":%q}`, stamp, email)
	caller := a.adminP
	switch act.Kind {
	case "bad-email":
		body = fmt.Sprintf(`{"householdName":"BadEmailHH%d","ownerName":"X","ownerEmail":"not-an-email-%d"}`, uniq, uniq)
	case "blank-name":
		body = fmt.Sprintf(`{"householdName":" ","ownerName":"X","ownerEmail":%q}`, email)
	case "unknown-field":
		body = fmt.Sprintf(`{"householdName":"X","ownerName":"X","ownerEmail":%q,"role":"SUPER"}`, email)
	case "neg-telegram":
		body = fmt.Sprintf(`{"householdName":"X","ownerName":"X","ownerEmail":%q,"telegramUserId":-1}`, email)
	case "existing-email":
		var em string
		_ = a.pool.QueryRow(ctx, `SELECT email FROM "user" WHERE id=$1`, a.admins[0]).Scan(&em)
		body = fmt.Sprintf(`{"householdName":"X","ownerName":"X","ownerEmail":%q}`, em)
	case "linked-telegram":
		var tg int64
		_ = a.pool.QueryRow(ctx, `SELECT telegram_user_id FROM telegram_identity WHERE user_id=$1 LIMIT 1`, a.admins[0]).Scan(&tg)
		var ownerID string
		_ = a.pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'X','x') RETURNING id`, fmt.Sprintf("linked-%s-%d@example.test", stamp, uniq)).Scan(&ownerID)
		if tg == 0 {
			tg = int64(800000000) + uniq%1000000
			_, _ = a.pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, tg, a.hh, a.admins[0])
		}
		body = fmt.Sprintf(`{"householdName":"X","ownerName":"X","ownerEmail":"other-%s@example.test","telegramUserId":%d}`, stamp, tg)
	case "plain-caller":
		caller = a.plainP
	case "adopt-google":
		var gid string
		gemail := fmt.Sprintf("google-new-%s-%d@example.test", stamp, uniq)
		_ = a.pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash,google_sub,google_linked_at) VALUES($1,'Google','google-hash',$2,now()) RETURNING id`, gemail, fmt.Sprintf("admin-sub-%d", uniq)).Scan(&gid)
		body = fmt.Sprintf(`{"householdName":"Google Home %d","ownerName":"Google Owner","ownerEmail":%q}`, uniq, gemail)
		rec := a.call(caller, "/api/v1/admin/households", body, a.h.CreateHousehold, "")
		if rec.Code == 201 {
			var created struct {
				Household struct{ ID string }
				Owner     struct {
					ID             string
					TelegramLinked bool
				}
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &created)
			var role string
			var initialized, googleLinked bool
			_ = a.pool.QueryRow(ctx, `SELECT hm.role,u.password_initialized_at IS NULL,u.google_sub IS NOT NULL FROM household_member hm JOIN "user" u ON u.id=hm.user_id WHERE hm.household_id=$1 AND hm.user_id=$2`, created.Household.ID, gid).Scan(&role, &initialized, &googleLinked)
			return adReply{Op: act.Op, Status: 201, Kind: fmt.Sprintf("owner=%v role=%s uninit=%v glink=%v", created.Owner.ID == gid, role, initialized, googleLinked)}
		}
		return adReply{Op: act.Op, Status: rec.Code, Code: adCode(rec)}
	case "adopt-former":
		var oldHH, former string
		femail := fmt.Sprintf("former-owner-%s-%d@example.test", stamp, uniq)
		tg := int64(211000000) + uniq%6000000000
		_ = a.pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("Old home %d", uniq)).Scan(&oldHH)
		_ = a.pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash,password_initialized_at) VALUES($1,'Former','former-hash',now()) RETURNING id`, femail).Scan(&former)
		_, _ = a.pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role,active,deactivated_at) VALUES($1,$2,'MEMBER',false,now())`, oldHH, former)
		_, _ = a.pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id,active) VALUES($1,$2,$3,false)`, tg, oldHH, former)
		body = fmt.Sprintf(`{"householdName":"Moved Home %d","ownerName":"Former Owner","ownerEmail":%q,"telegramUserId":%d}`, uniq, femail, tg)
		rec := a.call(caller, "/api/v1/admin/households", body, a.h.CreateHousehold, "")
		if rec.Code == 201 {
			var created struct {
				Household struct{ ID string }
				Owner     struct{ ID string }
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &created)
			var ihh string
			var iactive bool
			_ = a.pool.QueryRow(ctx, `SELECT household_id::text,active FROM telegram_identity WHERE telegram_user_id=$1`, tg).Scan(&ihh, &iactive)
			return adReply{Op: act.Op, Status: 201, Kind: fmt.Sprintf("rebound=%v active=%v", ihh == created.Household.ID && created.Owner.ID == former, iactive)}
		}
		return adReply{Op: act.Op, Status: rec.Code, Code: adCode(rec)}
	}
	rec := a.call(caller, "/api/v1/admin/households", body, a.h.CreateHousehold, "")
	code := adCode(rec)
	var emailRows, hhNameRows int
	_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM "user" WHERE email=$1`, email).Scan(&emailRows)
	_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM household WHERE name=$1`, fmt.Sprintf("BadEmailHH%d", uniq)).Scan(&hhNameRows)
	delta := fmt.Sprintf("rows=%d hhrows=%d", emailRows, hhNameRows)
	if (act.Kind == "valid") && rec.Code == 201 {
		var created struct {
			Household struct{ ID string }
			Owner     struct{ ID string }
			Invite    struct{ Link string }
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &created)
		if !strings.HasPrefix(created.Invite.Link, "/invite#") || !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
			return adReply{Op: act.Op, Status: rec.Code, Kind: "bad-invite"}
		}
		var role string
		var initialized, adminMember bool
		var cats, hAudit, pAudit int
		_ = a.pool.QueryRow(ctx, `SELECT hm.role,u.password_initialized_at IS NOT NULL,EXISTS(SELECT 1 FROM household_member WHERE household_id=$1 AND user_id=$3),(SELECT count(*) FROM category WHERE household_id=$1),(SELECT count(*) FROM audit_log WHERE household_id=$1 AND action='CREATE_HOUSEHOLD' AND actor_id=$3),(SELECT count(*) FROM platform_audit_log WHERE action='ADMIN_CREATE_HOUSEHOLD' AND entity_id=$1::text AND actor_user_id=$3) FROM household_member hm JOIN "user" u ON u.id=hm.user_id WHERE hm.household_id=$1 AND u.id=$2`, created.Household.ID, created.Owner.ID, a.admins[0]).Scan(&role, &initialized, &adminMember, &cats, &hAudit, &pAudit)
		return adReply{Op: act.Op, Status: 201, Kind: fmt.Sprintf("role=%s init=%v adminMember=%v cats=%v hAudit=%d pAudit=%d %s", role, initialized, adminMember, cats > 0, hAudit, pAudit, delta)}
	}
	return adReply{Op: act.Op, Status: rec.Code, Code: code, Kind: delta}
}

func adReissue(a *adApp, act adAction) adReply {
	ctx := context.Background()
	uniq := time.Now().UnixNano()
	if act.Kind == "unknown-hh" {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/households/x/owner-invite", bytes.NewBuffer(nil))
		req.SetPathValue("householdId", "00000000-0000-4000-8000-000000000000")
		req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.adminP))
		rec := httptest.NewRecorder()
		a.h.Require(http.HandlerFunc(a.h.ReissueOwnerInvite)).ServeHTTP(rec, req)
		return adReply{Op: act.Op, Status: rec.Code, Code: adCode(rec)}
	}
	email := fmt.Sprintf("reissue-%s-%d@example.test", a.stamp, uniq)
	body := fmt.Sprintf(`{"householdName":"Reissue %d","ownerName":"Owner","ownerEmail":%q}`, uniq, email)
	crec := a.call(a.adminP, "/api/v1/admin/households", body, a.h.CreateHousehold, "")
	if crec.Code != 201 {
		return adReply{Op: act.Op, Status: crec.Code, Code: adCode(crec), Kind: "create-failed"}
	}
	var created struct {
		Household struct{ ID string }
		Invite    struct{ Link string }
	}
	_ = json.Unmarshal(crec.Body.Bytes(), &created)
	svc := auth.NewService(a.pool)
	oldToken := strings.TrimPrefix(created.Invite.Link, "/invite#")
	if _, _, _, err := svc.AcceptDashboardInvite(ctx, oldToken, "a-strong-owner-password"); err != nil {
		return adReply{Op: act.Op, Status: 500, Kind: "enroll-failed:" + err.Error()}
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/households/x/owner-invite", bytes.NewBuffer(nil))
	req.SetPathValue("householdId", created.Household.ID)
	req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.adminP))
	rec := httptest.NewRecorder()
	a.h.Require(http.HandlerFunc(a.h.ReissueOwnerInvite)).ServeHTTP(rec, req)
	if rec.Code != 409 || adCode(rec) != "OWNER_ALREADY_ENROLLED" {
		return adReply{Op: act.Op, Status: rec.Code, Code: adCode(rec), Kind: "no-reset-not-enrolled"}
	}
	var resetAudits int
	_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM platform_audit_log WHERE action='ADMIN_RESET_OWNER_PASSWORD' AND entity_id=$1::text`, created.Household.ID).Scan(&resetAudits)
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/admin/households/x/owner-invite", bytes.NewBufferString(`{"reset":true}`))
	req2.SetPathValue("householdId", created.Household.ID)
	req2 = req2.WithContext(auth.ContextWithPrincipal(req2.Context(), a.adminP))
	rec2 := httptest.NewRecorder()
	a.h.Require(http.HandlerFunc(a.h.ReissueOwnerInvite)).ServeHTTP(rec2, req2)
	if rec2.Code != 200 {
		return adReply{Op: act.Op, Status: rec2.Code, Code: adCode(rec2), Kind: "reset-failed"}
	}
	var reset struct {
		Link string `json:"link"`
	}
	_ = json.Unmarshal(rec2.Body.Bytes(), &reset)
	newToken := strings.TrimPrefix(reset.Link, "/invite#")
	var pendingOld int
	_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM dashboard_account_invite WHERE household_id=$1 AND token_hash=$2 AND status='PENDING'`, created.Household.ID, hashTokenForTest(oldToken)).Scan(&pendingOld)
	_, _, _, acceptErr := svc.AcceptDashboardInvite(ctx, newToken, "a-brand-new-owner-password")
	var resetAudits2 int
	_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM platform_audit_log WHERE action='ADMIN_RESET_OWNER_PASSWORD' AND entity_id=$1::text`, created.Household.ID).Scan(&resetAudits2)
	kind := fmt.Sprintf("pendingOld=%d audits=%d acceptErr=%v", pendingOld, resetAudits2-resetAudits, acceptErr)
	return adReply{Op: act.Op, Status: 200, Kind: kind}
}

func hashTokenForTest(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}


func adPagedCursor(a *adApp, act adAction) adReply {
	cursorVal := "not-a-cursor"
	if act.Cursor == "percent" {
		cursorVal = url.QueryEscape("%%%")
	} else if act.Cursor == "wrongkind" {
		cursorVal = makeCursor(time.Now(), "not-a-uuid")
		if act.Kind == "platformaudit" {
			cursorVal = makeCursor(time.Now(), "not-a-number")
		}
	}
	var path string
	var handler http.HandlerFunc
	switch act.Kind {
	case "jobs":
		path, handler = "/api/v1/admin/jobs", a.h.Jobs
	case "llmcalls":
		path, handler = "/api/v1/admin/llm/calls", a.h.LLMCalls
	case "logs":
		path, handler = "/api/v1/admin/logs", a.h.Logs
	case "platformaudit":
		path, handler = "/api/v1/admin/audit/platform", a.h.PlatformAudit
	case "householdaudit":
		path, handler = "/api/v1/admin/audit/household?householdId=" + a.hh, a.h.HouseholdAudit
	case "allaudit":
		path, handler = "/api/v1/admin/audit/all", a.h.AllAudit
	case "projections":
		path, handler = "/api/v1/admin/reviews/projections", a.h.ReviewOpsProjections
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	req := httptest.NewRequest(http.MethodGet, path+sep+"cursor="+cursorVal, nil)
	req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.adminP))
	rec := httptest.NewRecorder()
	a.h.Require(handler).ServeHTTP(rec, req)
	return adReply{Op: act.Op, Status: rec.Code, Code: adCode(rec)}
}

func adOverview(a *adApp, act adAction) adReply {
	ctx := context.Background()
	callOverview := func() (string, bool, int) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/overview", nil)
		req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.adminP))
		rec := httptest.NewRecorder()
		a.h.Require(http.HandlerFunc(a.h.Overview)).ServeHTTP(rec, req)
		var body struct {
			Status string `json:"status"`
			Worker struct {
				Healthy bool `json:"healthy"`
			} `json:"worker"`
			LLM struct {
				Calls24h int `json:"calls24h"`
			} `json:"llm"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return body.Status, body.Worker.Healthy, body.LLM.Calls24h
	}
	switch act.Kind {
	case "decision-excluded":
		_, _, pre := callOverview()
		_, _ = a.pool.Exec(ctx, `INSERT INTO llm_call(household_id,task,protocol,model,status,call_kind,duration_ms,input_tokens,output_tokens,attempt) VALUES($1,'task','responses','m','FAILED','DECISION',10,1,1,1)`, a.hh)
		_, _, post := callOverview()
		return adReply{Op: act.Op, Status: 200, Kind: fmt.Sprintf("dCalls=%d", post-pre)}
	case "healthy":
		if _, err := a.pool.Exec(ctx, `INSERT INTO worker_heartbeat(worker_id,started_at,last_seen_at) VALUES($1,now(),now())`, "admin-model-"+a.stamp+"-h-"+fmt.Sprint(time.Now().UnixNano())); err != nil {
			return adReply{Op: act.Op, Status: 500, Kind: "hb:" + err.Error()}
		}
		st, healthy, _ := callOverview()
		return adReply{Op: act.Op, Status: 200, Kind: fmt.Sprintf("status=%s healthy=%v", st, healthy)}
	case "stale":
		st, healthy, _ := callOverview()
		return adReply{Op: act.Op, Status: 200, Kind: fmt.Sprintf("status=%s healthy=%v", st, healthy)}
	case "none":
		st, healthy, _ := callOverview()
		return adReply{Op: act.Op, Status: 200, Kind: fmt.Sprintf("status=%s healthy=%v", st, healthy)}
	}
	return adReply{Op: act.Op, Status: -1}
}

func adHouseholdsList(a *adApp, act adAction) adReply {
	ctx := context.Background()
	var hhID string
	name := "ListFig " + a.stamp
	_ = a.pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, name).Scan(&hhID)
	for i, active := range []bool{true, true, false} {
		var uid string
		_ = a.pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'M','x') RETURNING id`, fmt.Sprintf("listm-%s-%d@example.test", a.stamp, i)).Scan(&uid)
		_, _ = a.pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role,active) VALUES($1,$2,'MEMBER',$3)`, hhID, uid, active)
	}
	for i := 0; i < 3; i++ {
		_, _ = a.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at) VALUES($1,'EXPENSE','NEEDS_REVIEW',1000,now())`, hhID)
	}
	for i := 0; i < 2; i++ {
		var sid string
		_ = a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, hhID, fmt.Sprintf("list-%s-%d", a.stamp, i), []byte(fmt.Sprint(a.stamp, i))).Scan(&sid)
		_, _ = a.pool.Exec(ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb)`, hhID, sid)
	}
	q := act.Query
	search := name
	if q == "email" {
		search = fmt.Sprintf("listm-%s-0@example.test", a.stamp)
	} else if q == "nomatch" {
		search = "zzz-no-match-" + a.stamp
	} else if q == "name" {
		search = name
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/households?q="+url.QueryEscape(search), nil)
	req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.adminP))
	rec := httptest.NewRecorder()
	a.h.Require(http.HandlerFunc(a.h.Households)).ServeHTTP(rec, req)
	var list []struct {
		ID             string `json:"id"`
		Members        int    `json:"members"`
		Transactions   int    `json:"transactions"`
		OpenReviews    int    `json:"openReviews"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	kind := fmt.Sprintf("n=%d", len(list))
	for _, it := range list {
		if it.Members == 2 && it.Transactions == 3 && it.OpenReviews == 2 {
			kind = "m=2 t=3 r=2"
		}
	}
	return adReply{Op: act.Op, Status: rec.Code, Kind: kind}
}

func adReviewOps(a *adApp, act adAction) adReply {
	ctx := context.Background()
	switch act.Kind {
	case "job-detail":
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/jobs/00000000-0000-4000-8000-000000000000", nil)
		req.SetPathValue("id", "00000000-0000-4000-8000-000000000000")
		req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.adminP))
		rec := httptest.NewRecorder()
		a.h.Require(http.HandlerFunc(a.h.Job)).ServeHTTP(rec, req)
		return adReply{Op: act.Op, Status: rec.Code, Code: adCode(rec)}
	case "projections-redaction":
		leak := ""
		var srcID, openItem, reqID string
		_ = a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, a.hh, "ro-"+a.stamp, []byte(a.stamp)).Scan(&srcID)
		_ = a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, a.hh, srcID).Scan(&openItem)
		_ = a.pool.QueryRow(ctx, `INSERT INTO review_request(review_item_id,household_id,review_type,status) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN') RETURNING id`, openItem, a.hh).Scan(&reqID)
		chatID := int64(600000000) + int64(time.Now().UnixNano()%1000000)
		_, _ = a.pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,99)`, reqID, chatID)
		_, _ = a.pool.Exec(ctx, `INSERT INTO job(type,payload_json,status) VALUES('SEND_TELEGRAM_MESSAGE',jsonb_build_object('chat_id',$1::bigint,'review_request_id',$2::text),'SUCCEEDED')`, chatID, reqID)
		_, _ = a.pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,100)`, reqID, chatID+5)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/reviews/projections?q="+reqID, nil)
		req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.adminP))
		rec := httptest.NewRecorder()
		a.h.Require(http.HandlerFunc(a.h.ReviewOpsProjections)).ServeHTTP(rec, req)
		body := rec.Body.String()
		for _, bad := range []string{"amount", "merchant", "description"} {
			if strings.Contains(strings.ToLower(body), bad) {
				leak = bad
			}
		}
		var parsed struct {
			Items []struct {
				DeliveryStatus string `json:"deliveryStatus"`
			} `json:"items"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &parsed)
		rows := 0
		ds := ""
		if len(parsed.Items) == 1 {
			rows = 1
			ds = parsed.Items[0].DeliveryStatus
		}
		return adReply{Op: act.Op, Status: rec.Code, Kind: fmt.Sprintf("rows=%d ds=%s leak=%s", rows, ds, leak)}
	case "summary":
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/reviews/summary", nil)
		req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.adminP))
		rec := httptest.NewRecorder()
		a.h.Require(http.HandlerFunc(a.h.ReviewOpsSummary)).ServeHTTP(rec, req)
		return adReply{Op: act.Op, Status: rec.Code}
	case "job-detail-refs":
		return adJobDetailRefs(a, act)
	case "overview-hh":
		return adHouseholdOverview(a, act)
	case "overview-hh-404":
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/households/00000000-0000-4000-8000-000000000000/overview", nil)
		req.SetPathValue("householdId", "00000000-0000-4000-8000-000000000000")
		req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.adminP))
		rec := httptest.NewRecorder()
		a.h.Require(http.HandlerFunc(a.h.HouseholdOverview)).ServeHTTP(rec, req)
		return adReply{Op: act.Op, Status: rec.Code, Code: adCode(rec)}
	case "audit-no-hh":
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/audit/household", nil)
		req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.adminP))
		rec := httptest.NewRecorder()
		a.h.Require(http.HandlerFunc(a.h.HouseholdAudit)).ServeHTTP(rec, req)
		return adReply{Op: act.Op, Status: rec.Code, Code: adCode(rec)}
	case "page-walk":
		return adPageWalk(a, act)
	case "tarc-deliver", "tarc-webonly", "web-escape", "web-voluntary", "delivery-stale", "surface-split", "tarc-snapshot":
		return adReviewAlgebra(a, act)
	}
	return adReply{Op: act.Op, Status: -1}
}

func adJobDetailRefs(a *adApp, act adAction) adReply {
	ctx := context.Background()
	var jobID string
	payload := fmt.Sprintf(`{"source_event_id":"src-%d","secret_key":"leak","amount":"999"}`, time.Now().UnixNano())
	if err := a.pool.QueryRow(ctx, `INSERT INTO job(type,payload_json) VALUES('TEST_JOB',$1::jsonb) RETURNING id`, payload).Scan(&jobID); err != nil {
		return adReply{Op: act.Op, Status: 500, Kind: err.Error()}
	}
	for att := 2; att >= 1; att-- {
		_, _ = a.pool.Exec(ctx, `INSERT INTO job_retry_log(job_id,attempt,lane,job_type,error_class) VALUES($1,$2,'DEFAULT','TEST_JOB','ERR') ON CONFLICT DO NOTHING`, jobID, att)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/jobs/"+jobID, nil)
	req.SetPathValue("id", jobID)
	req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.adminP))
	rec := httptest.NewRecorder()
	a.h.Require(http.HandlerFunc(a.h.Job)).ServeHTTP(rec, req)
	var body struct {
		References map[string]string `json:"references"`
		Retries    []struct {
			Attempt int `json:"attempt"`
		} `json:"retries"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	refsOK := len(body.References) == 1 && strings.HasPrefix(body.References["source_event_id"], "src-")
	orderOK := len(body.Retries) == 2 && body.Retries[0].Attempt == 1 && body.Retries[1].Attempt == 2
	return adReply{Op: act.Op, Status: rec.Code, Kind: fmt.Sprintf("refs=%v order=%v", refsOK, orderOK)}
}

func adHouseholdOverview(a *adApp, act adAction) adReply {
	ctx := context.Background()
	var hhID string
	uniq := time.Now().UnixNano()
	_ = a.pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("HHOv-%d", uniq)).Scan(&hhID)
	var ownerID string
	_ = a.pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Ov','x') RETURNING id`, fmt.Sprintf("hhov-%d@example.test", uniq)).Scan(&ownerID)
	_, _ = a.pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, hhID, ownerID)
	chatID := int64(300000000) + uniq%600000000
	_, _ = a.pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, chatID, hhID, ownerID)
	for i := 0; i < 2; i++ {
		if _, err := a.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',1000,now(),now())`, hhID); err != nil {
			return adReply{Op: act.Op, Status: 500, Kind: "txseed:" + err.Error()}
		}
	}
	var srcID, itemID, reqID string
	_ = a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, hhID, fmt.Sprintf("hhov-%d", uniq), []byte(fmt.Sprint(uniq))).Scan(&srcID)
	_ = a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, hhID, srcID).Scan(&itemID)
	_ = a.pool.QueryRow(ctx, `INSERT INTO review_request(review_item_id,household_id,review_type,status) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN') RETURNING id`, itemID, hhID).Scan(&reqID)
	_, _ = a.pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,7)`, reqID, chatID)
	_, _ = a.pool.Exec(ctx, `INSERT INTO job(type,payload_json,status,last_error) VALUES('SEND_TELEGRAM_MESSAGE',jsonb_build_object('review_request_id',$1::text),'FAILED','TELEGRAM_SEND_FAILED')`, reqID)
	_, _ = a.pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,delivery_status) VALUES($1,$2,'FAILED')`, reqID, chatID+1)
	_, _ = a.pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,delivery_status) VALUES($1,$2,'QUEUED')`, reqID, chatID+2)
	for _, surface := range []string{"USER", "TELEGRAM"} {
		resolve := func(actor string) {
			var it string
			var s2 string
			_ = a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, hhID, fmt.Sprintf("hhov-s-%s-%d", actor, uniq), []byte(fmt.Sprint(uniq, actor))).Scan(&s2)
			_ = a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, hhID, s2).Scan(&it)
			_, _ = a.pool.Exec(ctx, `UPDATE review_item SET status='RESOLVED',resolved_at=now(),resolved_by_user_id=$2 WHERE id=$1`, it, ownerID)
			_, _ = a.pool.Exec(ctx, `INSERT INTO audit_log(household_id,actor_type,actor_id,action,entity_type,entity_id) VALUES($1,$2,$3,'RESOLVE_REVIEW','review_item',$4)`, hhID, actor, ownerID, it)
		}
		resolve(surface)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/households/"+hhID+"/overview", nil)
	req.SetPathValue("householdId", hhID)
	req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.adminP))
	rec := httptest.NewRecorder()
	a.h.Require(http.HandlerFunc(a.h.HouseholdOverview)).ServeHTTP(rec, req)
	var body struct {
		Members int `json:"members"`
		Transactions int `json:"transactions"`
		OpenReviews int `json:"openReviews"`
		ReviewDiagnostics struct {
			EligibleTelegram int `json:"eligibleTelegram"`
			ActionableProjections int `json:"actionableProjections"`
			ResolvedTelegram int `json:"resolvedTelegram"`
			ResolvedWeb int `json:"resolvedWeb"`
			LatestFailureError *string `json:"latestDeliveryFailureErrorClass"`
			UndeliveredCards int `json:"undeliveredReviewCards"`
			QueuedCards int `json:"queuedReviewCards"`
		} `json:"reviewDiagnostics"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	d := body.ReviewDiagnostics
	fail := ""
	if d.LatestFailureError == nil || *d.LatestFailureError != "TELEGRAM_SEND_FAILED" {
		fail = "failure-class"
	}
	kind := fmt.Sprintf("m=%d t=%d open=%d elig=%d act=%d web=%d tg=%d undel=%d q=%d fail=%s", body.Members, body.Transactions, body.OpenReviews, d.EligibleTelegram, d.ActionableProjections, d.ResolvedWeb, d.ResolvedTelegram, d.UndeliveredCards, d.QueuedCards, fail)
	return adReply{Op: act.Op, Status: rec.Code, Kind: kind}
}

func adPageWalk(a *adApp, act adAction) adReply {
	ctx := context.Background()
	uniq := time.Now().UnixNano()
	walkType := fmt.Sprintf("WALKJOB%d", uniq)
	for i := 0; i < 3; i++ {
		_, _ = a.pool.Exec(ctx, `INSERT INTO job(type,lane) VALUES($1,'DEFAULT')`, walkType)
	}
	walkAction := fmt.Sprintf("WALK_AUDIT_%d", uniq)
	for i := 0; i < 3; i++ {
		_, _ = a.pool.Exec(ctx, `INSERT INTO platform_audit_log(actor_user_id,action,entity_type,entity_id,metadata_json) VALUES($1,$2,'TEST','x','{}')`, a.admins[0], walkAction)
		_, _ = a.pool.Exec(ctx, `INSERT INTO audit_log(household_id,actor_type,actor_id,action,entity_type,entity_id) VALUES($1,'USER',$2,$3,'test',gen_random_uuid())`, a.hh, a.admins[0], walkAction)
	}
	call := func(path string, handler http.HandlerFunc) (map[string]any, int) {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.adminP))
		rec := httptest.NewRecorder()
		a.h.Require(handler).ServeHTTP(rec, req)
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return body, rec.Code
	}
	walk := func(path string, handler http.HandlerFunc) string {
		seen := map[string]bool{}
		cursor := ""
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		for page := 0; page < 20; page++ {
			p := path + sep + "limit=2"
			if cursor != "" {
				p += "&cursor=" + cursor
			}
			body, code := call(p, handler)
			if code != 200 {
				return fmt.Sprintf("code=%d", code)
			}
			items, _ := body["items"].([]any)
			for _, it := range items {
				m, _ := it.(map[string]any)
				id := fmt.Sprint(m["id"])
				if seen[id] {
					return "repeat"
				}
				seen[id] = true
			}
			next, _ := body["nextCursor"].(string)
			if next == "" {
				return fmt.Sprintf("ok:%d", len(seen))
			}
			cursor = next
		}
		return "loop"
	}
	kind := walk("/api/v1/admin/jobs?type="+walkType, a.h.Jobs) + " " + walk("/api/v1/admin/audit/platform?action="+walkAction, a.h.PlatformAudit) + " " + walk("/api/v1/admin/audit/all?action="+walkAction, a.h.AllAudit)
	_ = uniq
	return adReply{Op: act.Op, Status: 200, Kind: kind}
}

type adSummary struct {
	OpenReviews int `json:"openReviews"`
	Eligible int `json:"eligibleTelegramReviews"`
	Actionable int `json:"actionableTelegramProjections"`
	DeliveryAttempts int `json:"deliveryAttempts"`
	DeliverySucceeded int `json:"deliverySucceeded"`
	DeliveryFailed int `json:"deliveryFailed"`
	Stale int `json:"staleActionAttempts"`
	ResolvedTelegram int `json:"resolvedByTelegram"`
	ResolvedWeb int `json:"resolvedByWeb"`
	ResolvedSystem int `json:"resolvedBySystem"`
	WebEscapes *float64 `json:"webEscapeRate"`
}

func adSummaryCall(a *adApp) adSummary {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/reviews/summary?range=24h", nil)
	req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.adminP))
	rec := httptest.NewRecorder()
	a.h.Require(http.HandlerFunc(a.h.ReviewOpsSummary)).ServeHTTP(rec, req)
	var out adSummary
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out
}

func adFreshHH(a *adApp, uniq int64, tgActive bool) (string, string, int64) {
	ctx := context.Background()
	var hhID, uid string
	_ = a.pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("AlgHH-%d", uniq)).Scan(&hhID)
	_ = a.pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Alg','x') RETURNING id`, fmt.Sprintf("alghh-%d@example.test", uniq)).Scan(&uid)
	_, _ = a.pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, hhID, uid)
	tg := int64(400000000) + uniq%500000000
	_, _ = a.pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id,active) VALUES($1,$2,$3,$4)`, tg, hhID, uid, tgActive)
	return hhID, uid, tg
}

func adHHDiag(a *adApp, hhID string) (elig, act, web, tg, sys int) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/households/"+hhID+"/overview", nil)
	req.SetPathValue("householdId", hhID)
	req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.adminP))
	rec := httptest.NewRecorder()
	a.h.Require(http.HandlerFunc(a.h.HouseholdOverview)).ServeHTTP(rec, req)
	var body struct {
		ReviewDiagnostics struct {
			EligibleTelegram int `json:"eligibleTelegram"`
			ActionableProjections int `json:"actionableProjections"`
			ResolvedTelegram int `json:"resolvedTelegram"`
			ResolvedWeb int `json:"resolvedWeb"`
			ResolvedSystem int `json:"resolvedSystem"`
		} `json:"reviewDiagnostics"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	d := body.ReviewDiagnostics
	return d.EligibleTelegram, d.ActionableProjections, d.ResolvedWeb, d.ResolvedTelegram, d.ResolvedSystem
}

func adOracleEscape(a *adApp, hhID string) (pathResolved, escapes int) {
	ctx := context.Background()
	_ = a.pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE unresolved) FROM (SELECT false AS unresolved, ri.id FROM review_item ri WHERE ri.household_id=$1 AND ri.resolved_at>=$2 AND ri.decision IS NOT NULL AND EXISTS(SELECT 1 FROM review_request rr WHERE rr.review_item_id=ri.id) AND EXISTS(SELECT 1 FROM audit_log al WHERE al.household_id=ri.household_id AND al.entity_id=ri.id AND al.action='RESOLVE_REVIEW' AND al.actor_type='USER') AND NOT EXISTS(SELECT 1 FROM jsonb_array_elements_text(COALESCE(ri.decision->'allowedActions','[]'::jsonb)) x(action) WHERE x.action<>'IGNORE' AND x.action=ANY($3::text[]))) z`, hhID, time.Now().Add(-24*time.Hour), telegramCompleteActions).Scan(&pathResolved, &escapes)
	var base int
	_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM review_item ri WHERE ri.household_id=$1 AND ri.resolved_at>=now()-interval '24 hours' AND ri.decision IS NOT NULL AND EXISTS(SELECT 1 FROM review_request rr WHERE rr.review_item_id=ri.id) AND EXISTS(SELECT 1 FROM audit_log al WHERE al.household_id=ri.household_id AND al.entity_id=ri.id AND al.actor_type IN ('USER','TELEGRAM') AND (al.created_at=ri.resolved_at OR al.action IN ('RESOLVE_REVIEW','CLASSIFY_TRANSFER','RECONCILE_TELEGRAM_TRANSFER')))`, hhID).Scan(&base)
	escapes = 0
	_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM review_item ri WHERE ri.household_id=$1 AND ri.resolved_at>=now()-interval '24 hours' AND ri.decision IS NOT NULL AND EXISTS(SELECT 1 FROM review_request rr WHERE rr.review_item_id=ri.id) AND EXISTS(SELECT 1 FROM audit_log al WHERE al.household_id=ri.household_id AND al.entity_id=ri.id AND al.actor_type='USER' AND (al.created_at=ri.resolved_at OR al.action IN ('RESOLVE_REVIEW','CLASSIFY_TRANSFER','RECONCILE_TELEGRAM_TRANSFER'))) AND NOT EXISTS(SELECT 1 FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(ri.decision->'allowedActions')='array' THEN ri.decision->'allowedActions' ELSE '[]'::jsonb END) x(action) WHERE x.action<>'IGNORE' AND NOT (x.action=ANY($2::text[])))`, hhID, telegramCompleteActions).Scan(&escapes)
	return base, escapes
}

func adBreakdownFE(a *adApp) (rate *float64, resolvedWeb int) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/reviews/breakdown?range=1h", nil)
	req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.adminP))
	rec := httptest.NewRecorder()
	a.h.Require(http.HandlerFunc(a.h.ReviewOpsBreakdown)).ServeHTTP(rec, req)
	var body struct {
		Rows []struct {
			ReviewType string `json:"reviewType"`
			ResolvedWeb int `json:"resolvedWeb"`
			WebEscapeRate *float64 `json:"webEscapeRate"`
		} `json:"rows"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	for _, r := range body.Rows {
		if r.ReviewType == "FINANCIAL_EMAIL_RESOLUTION" {
			return r.WebEscapeRate, r.ResolvedWeb
		}
	}
	return nil, 0
}

func adReviewAlgebra(a *adApp, act adAction) adReply {
	ctx := context.Background()
	uniq := time.Now().UnixNano()
	mkItem := func(hhID, reviewType, decision string, withCard bool, chat int64) string {
		var srcID, itemID, reqID string
		_ = a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, hhID, fmt.Sprintf("alg-%d-%d", uniq, time.Now().UnixNano()), []byte(fmt.Sprint(uniq, decision))).Scan(&srcID)
		_ = a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,$4,'OPEN',$3::jsonb) RETURNING id`, hhID, srcID, decision, reviewType).Scan(&itemID)
		_ = a.pool.QueryRow(ctx, `INSERT INTO review_request(review_item_id,household_id,review_type,status) VALUES($1,$2,$3,'OPEN') RETURNING id`, itemID, hhID, reviewType).Scan(&reqID)
		if withCard {
			_, _ = a.pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,$3)`, reqID, chat, uniq%100000000)
		}
		return itemID
	}
	resolveWeb := func(hhID, uid, item string) {
		_, _ = a.pool.Exec(ctx, `UPDATE review_item SET status='RESOLVED',resolved_at=now(),resolved_by_user_id=$2 WHERE id=$1`, item, uid)
		_, _ = a.pool.Exec(ctx, `INSERT INTO audit_log(household_id,actor_type,actor_id,action,entity_type,entity_id) VALUES($1,'USER',$2,'RESOLVE_REVIEW','review_item',$3)`, hhID, uid, item)
	}
	summaryDelta := func(pre adSummary, post adSummary) string {
		return fmt.Sprintf("dElig=%d dAct=%d", post.Eligible-pre.Eligible, post.Actionable-pre.Actionable)
	}
	switch act.Kind {
	case "tarc-deliver":
		want := "dElig=1 dAct=1"
		last := ""
		for try := int64(0); try < 4; try++ {
			pre := adSummaryCall(a)
			hhID, _, tg := adFreshHH(a, uniq+try*7919, true)
			mkItem(hhID, "WEALTH_OBSERVATION_CONFIRMATION", `{"reasonCode":"WEALTH_OBSERVATION_CONFIRMATION","allowedActions":["SET_WEALTH_ACCOUNT","IGNORE"]}`, true, tg)
			post := adSummaryCall(a)
			last = summaryDelta(pre, post)
			if last == want {
				return adReply{Op: act.Op, Status: 200, Kind: "OK " + last}
			}
		}
		return adReply{Op: act.Op, Status: 200, Kind: last}
	case "tarc-webonly":
		want := "dElig=1 dAct=0"
		last := ""
		for try := int64(0); try < 4; try++ {
			pre := adSummaryCall(a)
			hhID, _, tg := adFreshHH(a, uniq+try*104729, true)
			mkItem(hhID, "WEALTH_OBSERVATION_CONFIRMATION", `{"reasonCode":"WEALTH_OBSERVATION_CONFIRMATION","allowedActions":["PREPARE_SNAPSHOT","IGNORE"]}`, true, tg)
			post := adSummaryCall(a)
			last = summaryDelta(pre, post)
			if last == want {
				return adReply{Op: act.Op, Status: 200, Kind: "OK " + last}
			}
		}
		return adReply{Op: act.Op, Status: 200, Kind: last}
	case "tarc-snapshot":
		pre := adSummaryCall(a)
		hhID, _, tg := adFreshHH(a, uniq, true)
		mkItem(hhID, "WEALTH_OBSERVATION_CONFIRMATION", `{"reasonCode":"WEALTH_OBSERVATION_CONFIRMATION","allowedActions":["SET_WEALTH_ACCOUNT","IGNORE"]}`, false, tg)
		_, _ = a.pool.Exec(ctx, `UPDATE telegram_identity SET active=false WHERE telegram_user_id=$1`, tg)
		mkItem(hhID, "WEALTH_OBSERVATION_CONFIRMATION", `{"reasonCode":"WEALTH_OBSERVATION_CONFIRMATION","allowedActions":["SET_WEALTH_ACCOUNT","IGNORE"]}`, false, tg)
		_, _ = a.pool.Exec(ctx, `UPDATE telegram_identity SET active=true WHERE telegram_user_id=$1`, tg)
		post := adSummaryCall(a)
		var snapTrue int
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE household_id=$1 AND telegram_eligible_at_creation IS TRUE`, hhID).Scan(&snapTrue)
		return adReply{Op: act.Op, Status: 200, Kind: summaryDelta(pre, post) + fmt.Sprintf(" snap=%d", snapTrue)}
	case "web-escape":
		r0, _ := adBreakdownFE(a)
		hhID, uid, tg := adFreshHH(a, uniq, true)
		vol := mkItem(hhID, "FINANCIAL_EMAIL_RESOLUTION", `{"reasonCode":"FINANCIAL_EMAIL_RESOLUTION","allowedActions":["SET_FINANCIAL_EMAIL_ENTITIES","IGNORE"]}`, true, tg)
		resolveWeb(hhID, uid, vol)
		r1, _ := adBreakdownFE(a)
		esc := mkItem(hhID, "FINANCIAL_EMAIL_RESOLUTION", `{"reasonCode":"FINANCIAL_EMAIL_RESOLUTION","allowedActions":["PREPARE_SNAPSHOT","IGNORE"]}`, true, tg)
		resolveWeb(hhID, uid, esc)
		r2, _ := adBreakdownFE(a)
		f := func(r *float64) float64 {
			if r == nil {
				return 0
			}
			return *r
		}
		return adReply{Op: act.Op, Status: 200, Kind: fmt.Sprintf("r0=%.4f r1=%.4f r2=%.4f le=%v gt=%v", f(r0), f(r1), f(r2), f(r1) <= f(r0)+1e-9, f(r2) > f(r1)+1e-9)}
	case "web-voluntary":
		r0, _ := adBreakdownFE(a)
		hhID, uid, tg := adFreshHH(a, uniq, true)
		item := mkItem(hhID, "FINANCIAL_EMAIL_RESOLUTION", `{"reasonCode":"FINANCIAL_EMAIL_RESOLUTION","allowedActions":["SET_FINANCIAL_EMAIL_ENTITIES","IGNORE"]}`, true, tg)
		resolveWeb(hhID, uid, item)
		r1, _ := adBreakdownFE(a)
		f := func(r *float64) float64 {
			if r == nil {
				return 0
			}
			return *r
		}
		return adReply{Op: act.Op, Status: 200, Kind: fmt.Sprintf("r0=%.4f r1=%.4f le=%v", f(r0), f(r1), f(r1) <= f(r0)+1e-9)}
	case "delivery-stale":
		hhID, uid, tg := adFreshHH(a, uniq, true)
		var srcID string
		_ = a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, hhID, fmt.Sprintf("algd-%d", uniq), []byte(fmt.Sprint(uniq))).Scan(&srcID)
		_, _ = a.pool.Exec(ctx, `INSERT INTO audit_log(household_id,actor_type,actor_id,action,entity_type,entity_id) VALUES($1,'TELEGRAM',$2,'STALE_REVIEW_ACTION','source_event',$3)`, hhID, uid, srcID)
		item := mkItem(hhID, "WEALTH_OBSERVATION_CONFIRMATION", `{"reasonCode":"WEALTH_OBSERVATION_CONFIRMATION","allowedActions":["SET_WEALTH_ACCOUNT","IGNORE"]}`, true, tg)
		var reqID string
		_ = a.pool.QueryRow(ctx, `SELECT rr.id::text FROM review_request rr WHERE rr.review_item_id=$1 LIMIT 1`, item).Scan(&reqID)
		_, _ = a.pool.Exec(ctx, `INSERT INTO job(type,payload_json,status) VALUES('SEND_TELEGRAM_MESSAGE',jsonb_build_object('review_request_id',$1::text,'household_id',$2::text),'SUCCEEDED')`, reqID, hhID)
		var att, succ, stale int
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'household_id'=$1`, hhID).Scan(&att)
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'household_id'=$1 AND status='SUCCEEDED'`, hhID).Scan(&succ)
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE household_id=$1 AND action='STALE_REVIEW_ACTION'`, hhID).Scan(&stale)
		return adReply{Op: act.Op, Status: 200, Kind: fmt.Sprintf("att=%d succ=%d stale=%d", att, succ, stale)}
	case "surface-split":
		hhID, uid, _ := adFreshHH(a, uniq, true)
		for _, actor := range []string{"USER", "TELEGRAM", "SYSTEM"} {
			var srcID, itemID string
			_ = a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, hhID, fmt.Sprintf("algs-%s-%d", actor, uniq), []byte(fmt.Sprint(uniq, actor))).Scan(&srcID)
			_ = a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, hhID, srcID).Scan(&itemID)
			_, _ = a.pool.Exec(ctx, `UPDATE review_item SET status='RESOLVED',resolved_at=now(),resolved_by_user_id=$2 WHERE id=$1`, itemID, uid)
			actorType := actor
			if actorType == "SYSTEM" {
				actorType = "WORKER"
			}
			_, _ = a.pool.Exec(ctx, `INSERT INTO audit_log(household_id,actor_type,actor_id,action,entity_type,entity_id) VALUES($1,$2,$3,'RESOLVE_REVIEW','review_item',$4)`, hhID, actorType, uid, itemID)
		}
		_, _, web, tgC, sys := adHHDiag(a, hhID)
		return adReply{Op: act.Op, Status: 200, Kind: fmt.Sprintf("web=%d tg=%d sys=%d", web, tgC, sys)}
	}
	return adReply{Op: act.Op, Status: -1}
}

func adPatchFresh(a *adApp, act adAction) adReply {
	ctx := context.Background()
	var fresh string
	if act.Kind == "concurrent-demote" {
		return adFinalSuper(a)
	}
	if act.Kind == "session-revoke" {
		return adSessionRevoke(a, act)
	}
	if act.Kind == "both-fresh" {
		return adBothFresh(a, act)
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Fresh','x') RETURNING id`, fmt.Sprintf("fresh-%s-%d@example.test", a.stamp, time.Now().UnixNano())).Scan(&fresh); err != nil {
		return adReply{Op: act.Op, Status: 500, Kind: err.Error()}
	}
	body := `{"active":false}`
	if act.Kind == "grant-fresh" {
		body = `{"isSuperAdmin":true}`
	}
	before := a.auditCount(ctx, fresh)
	rec := a.call(a.adminP, "/api/v1/admin/users/"+fresh, body, a.h.PatchUser, fresh)
	after := a.auditCount(ctx, fresh)
	return adReply{Op: act.Op, Status: rec.Code, Kind: fmt.Sprintf("changed=%d", after-before)}
}


func adFinalSuper(a *adApp) adReply {
	ctx := context.Background()
	_, _ = a.spool.Exec(ctx, `DELETE FROM "user"`)
	var sAdmins []string
	for i := 0; i < 2; i++ {
		var id string
		if err := a.spool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash,is_super_admin,active) VALUES($1,$2,'x',true,true) RETURNING id`, fmt.Sprintf("schema-admin%d-%s@example.test", i, a.stamp), fmt.Sprintf("SchemaAdmin%d", i)).Scan(&id); err != nil {
			return adReply{Op: "patch-fresh", Status: 500, Kind: "seed:" + err.Error()}
		}
		sAdmins = append(sAdmins, id)
	}
	var cnt int
	_ = a.spool.QueryRow(ctx, `SELECT count(*) FROM "user" WHERE active AND is_super_admin`).Scan(&cnt)
	if cnt != 2 {
		return adReply{Op: "patch-fresh", Status: 500, Kind: fmt.Sprintf("schema-admins=%d", cnt)}
	}
	prins := []auth.Principal{
		{UserID: sAdmins[0], IsSuperAdmin: true},
		{UserID: sAdmins[1], IsSuperAdmin: true},
	}
	codes := make([]int, 2)
	errCodes := make([]string, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			target := sAdmins[1-i]
			req := httptest.NewRequest(http.MethodPatch, "/api/v1/admin/users/"+target, bytes.NewBufferString(`{"isSuperAdmin":false}`))
			req.SetPathValue("id", target)
			req = req.WithContext(auth.ContextWithPrincipal(req.Context(), prins[i]))
			rec := httptest.NewRecorder()
			a.sh.Require(http.HandlerFunc(a.sh.PatchUser)).ServeHTTP(rec, req)
			codes[i] = rec.Code
			errCodes[i] = adCode(rec)
		}(i)
	}
	wg.Wait()
	var left int
	_ = a.spool.QueryRow(ctx, `SELECT count(*) FROM "user" WHERE active AND is_super_admin`).Scan(&left)
	n204 := 0
	n409 := 0
	finalCode := ""
	for i := range codes {
		if codes[i] == 204 {
			n204++
		}
		if codes[i] == 409 {
			n409++
			finalCode = errCodes[i]
		}
	}
	kind := fmt.Sprintf("ok=%d conflict=%d left=%d finalCode=%s", n204, n409, left, finalCode)
	return adReply{Op: "patch-fresh", Status: 200, Kind: kind}
}

func adCodeStr(codes []int) string {
	return fmt.Sprintf("%d,%d", codes[0], codes[1])
}

func adSessionRevoke(a *adApp, act adAction) adReply {
	ctx := context.Background()
	var fresh string
	if err := a.pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Sess','x') RETURNING id`, fmt.Sprintf("sess-%s-%d@example.test", a.stamp, time.Now().UnixNano())).Scan(&fresh); err != nil {
		return adReply{Op: act.Op, Status: 500, Kind: err.Error()}
	}
	_, _ = a.pool.Exec(ctx, `INSERT INTO session(user_id,token_hash,expires_at) VALUES($1,$2,now()+interval '1 hour')`, fresh, []byte("sesshash-"+fresh))
	rec := a.call(a.adminP, "/api/v1/admin/users/"+fresh, `{"active":false}`, a.h.PatchUser, fresh)
	var revoked bool
	_ = a.pool.QueryRow(ctx, `SELECT revoked_at IS NOT NULL FROM session WHERE user_id=$1`, fresh).Scan(&revoked)
	return adReply{Op: act.Op, Status: rec.Code, Kind: fmt.Sprintf("revoked=%v", revoked)}
}

func adBothFresh(a *adApp, act adAction) adReply {
	ctx := context.Background()
	var fresh string
	if err := a.pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Both','x') RETURNING id`, fmt.Sprintf("both-%s-%d@example.test", a.stamp, time.Now().UnixNano())).Scan(&fresh); err != nil {
		return adReply{Op: act.Op, Status: 500, Kind: err.Error()}
	}
	before := a.auditCount(ctx, fresh)
	rec := a.call(a.adminP, "/api/v1/admin/users/"+fresh, `{"active":false,"isSuperAdmin":true}`, a.h.PatchUser, fresh)
	after := a.auditCount(ctx, fresh)
	return adReply{Op: act.Op, Status: rec.Code, Kind: fmt.Sprintf("changed=%d", after-before)}
}

func adJudge(a *adApp, act adAction, r adReply) error {
	switch act.Op {
	case "gate":
		if act.Who == "super" {
			if r.Status != 200 {
				return tearhost.Assert("admin-require-super", "super rejected")
			}
		} else if r.Status != 403 || r.Code != "SUPER_ADMIN_REQUIRED" {
			return tearhost.Assert("admin-require-super", fmt.Sprintf("who=%s status=%d code=%s", act.Who, r.Status, r.Code))
		}
	case "patch-user":
		switch act.Kind {
		case "self-deactivate", "self-demote":
			if r.Status != 409 || r.Code != "ADMIN_SELF_LOCKOUT" {
				return tearhost.Assert("admin-self-lockout", fmt.Sprintf("kind=%s status=%d code=%s", act.Kind, r.Status, r.Code))
			}
		case "last-admin-demote":
			if r.Status != 204 && !(r.Status == 409 && r.Code == "FINAL_SUPER_ADMIN_REQUIRED") {
				return tearhost.Assert("admin-final-super", fmt.Sprintf("status=%d code=%s", r.Status, r.Code))
			}
		case "deactivate-other", "both-change":
			if r.Status != 204 {
				return tearhost.Assert("admin-patch-audit", fmt.Sprintf("kind=%s status=%d %s", act.Kind, r.Status, r.Kind))
			}
		case "activate-other":
			if r.Status != 204 {
				return tearhost.Assert("admin-patch-user", fmt.Sprintf("status=%d", r.Status))
			}
		case "grant-super":
			if r.Status != 204 {
				return tearhost.Assert("admin-patch-audit", fmt.Sprintf("status=%d %s", r.Status, r.Kind))
			}
		case "unknown-user":
			if r.Status != 404 || r.Kind != "USER_NOT_FOUND" {
				return tearhost.Assert("admin-patch-unknown-404", fmt.Sprintf("status=%d", r.Status))
			}
		}
	case "create-household":
		switch act.Kind {
		case "valid":
			if r.Status != 201 || !strings.Contains(r.Kind, "role=OWNER") || !strings.Contains(r.Kind, "init=false") || !strings.Contains(r.Kind, "adminMember=false") || !strings.Contains(r.Kind, "cats=true") || !strings.Contains(r.Kind, "hAudit=1") || !strings.Contains(r.Kind, "pAudit=1") {
				return tearhost.Assert("admin-create-household", fmt.Sprintf("status=%d code=%s kind=%s", r.Status, r.Code, r.Kind))
			}
		case "adopt-google":
			if r.Status != 201 || !strings.Contains(r.Kind, "owner=true") || !strings.Contains(r.Kind, "role=OWNER") || !strings.Contains(r.Kind, "glink=true") || !strings.Contains(r.Kind, "uninit=true") {
				return tearhost.Assert("admin-create-adopt-google", fmt.Sprintf("status=%d %s", r.Status, r.Kind))
			}
		case "adopt-former":
			if r.Status != 201 || !strings.Contains(r.Kind, "rebound=true") || !strings.Contains(r.Kind, "active=true") {
				return tearhost.Assert("admin-create-adopt-former", fmt.Sprintf("status=%d %s %s", r.Status, r.Code, r.Kind))
			}
		case "bad-email", "blank-name", "unknown-field", "neg-telegram":
			if r.Status != 400 || r.Code != "INVALID_HOUSEHOLD_REQUEST" || !strings.Contains(r.Kind, "rows=0") || !strings.Contains(r.Kind, "hhrows=0") {
				return tearhost.Assert("admin-create-invalid-400", fmt.Sprintf("kind=%s status=%d code=%s %s", act.Kind, r.Status, r.Code, r.Kind))
			}
		case "existing-email":
			if r.Status != 409 || r.Code != "USER_ALREADY_EXISTS" {
				return tearhost.Assert("admin-create-existing-409", fmt.Sprintf("status=%d code=%s", r.Status, r.Code))
			}
		case "linked-telegram":
			if r.Status != 409 || r.Code != "TELEGRAM_ID_ALREADY_LINKED" {
				return tearhost.Assert("admin-create-telegram-409", fmt.Sprintf("status=%d code=%s", r.Status, r.Code))
			}
		case "plain-caller":
			if r.Status != 403 {
				return tearhost.Assert("admin-create-super-only", fmt.Sprintf("status=%d", r.Status))
			}
		}
	case "reissue":
		if act.Kind == "unknown-hh" {
			if r.Status != 404 || r.Code != "HOUSEHOLD_OWNER_NOT_FOUND" {
				return tearhost.Assert("admin-reissue-unknown-404", fmt.Sprintf("status=%d code=%s", r.Status, r.Code))
			}
		} else if r.Status != 200 || !strings.Contains(r.Kind, "pendingOld=0") || !strings.Contains(r.Kind, "audits=1") || !strings.Contains(r.Kind, "acceptErr=<nil>") {
			return tearhost.Assert("admin-reissue-enrolled-reset", fmt.Sprintf("kind=%s status=%d code=%s %s", act.Kind, r.Status, r.Code, r.Kind))
		}
	case "paged-cursor":
		if act.Kind == "allaudit" && act.Cursor == "wrongkind" {
			if r.Status != 200 {
				return tearhost.Assert("admin-invalid-cursor-400", fmt.Sprintf("allaudit text cursor status=%d", r.Status))
			}
			return nil
		}
		if r.Status != 400 || r.Code != "INVALID_CURSOR" {
			return tearhost.Assert("admin-invalid-cursor-400", fmt.Sprintf("kind=%s cursor=%s status=%d code=%s", act.Kind, act.Cursor, r.Status, r.Code))
		}
	case "overview":
		if r.Status != 200 {
			return tearhost.Assert("admin-overview", fmt.Sprintf("kind=%s status=%d", act.Kind, r.Status))
		}
		switch act.Kind {
		case "healthy":
			if !strings.Contains(r.Kind, "healthy=true") || strings.Contains(r.Kind, "status=UNHEALTHY") {
				return tearhost.Assert("admin-overview-health", r.Kind)
			}
		case "decision-excluded":
			if r.Kind != "dCalls=0" {
				return tearhost.Assert("admin-overview-decision-excluded", r.Kind)
			}
		case "none", "stale":
			if strings.Contains(r.Kind, "status=HEALTHY") && strings.Contains(r.Kind, "healthy=false") {
				return tearhost.Assert("admin-overview-health", r.Kind)
			}
		}
	case "households-list":
		if r.Status != 200 {
			return tearhost.Assert("admin-households-list", fmt.Sprintf("status=%d", r.Status))
		}
		if act.Query == "nomatch" && r.Kind != "n=0" {
			return tearhost.Assert("admin-households-search", r.Kind)
		}
		if (act.Query == "name" || act.Query == "email") && !strings.HasPrefix(r.Kind, "m=2 t=3 r=2") {
			return tearhost.Assert("admin-households-counts", act.Query+" "+r.Kind)
		}
	case "patch-fresh":
		switch act.Kind {
		case "concurrent-demote":
			if r.Kind != "ok=1 conflict=1 left=1 finalCode=FINAL_SUPER_ADMIN_REQUIRED" {
				return tearhost.Assert("admin-final-super", fmt.Sprintf("kind=%s", r.Kind))
			}
		case "session-revoke":
			if r.Status != 204 || r.Kind != "revoked=true" {
				return tearhost.Assert("admin-session-revoke", fmt.Sprintf("status=%d %s", r.Status, r.Kind))
			}
		case "both-fresh":
			if r.Status != 204 || r.Kind != "changed=2" {
				return tearhost.Assert("admin-patch-audit", fmt.Sprintf("status=%d %s", r.Status, r.Kind))
			}
		default:
			if r.Status != 204 || r.Kind != "changed=1" {
				return tearhost.Assert("admin-patch-audit", fmt.Sprintf("kind=%s status=%d %s", act.Kind, r.Status, r.Kind))
			}
		}
	case "review-ops":
		if act.Kind == "job-detail" {
			if r.Status != 404 || r.Code != "JOB_NOT_FOUND" {
				return tearhost.Assert("admin-job-404", fmt.Sprintf("status=%d code=%s", r.Status, r.Code))
			}
		} else if act.Kind == "projections-redaction" {
			if r.Status != 200 || !strings.Contains(r.Kind, "rows=1") || !strings.Contains(r.Kind, "ds=SUCCEEDED") || !strings.HasSuffix(r.Kind, "leak=") {
				return tearhost.Assert("admin-projections-redaction", fmt.Sprintf("status=%d %s", r.Status, r.Kind))
			}
		} else if act.Kind == "job-detail-refs" {
			if r.Status != 200 || r.Kind != "refs=true order=true" {
				return tearhost.Assert("admin-job-detail-refs-retries", fmt.Sprintf("status=%d %s", r.Status, r.Kind))
			}
		} else if act.Kind == "overview-hh" {
			if r.Status != 200 || !strings.Contains(r.Kind, "m=1 t=2 open=1") || !strings.Contains(r.Kind, "elig=1") || !strings.Contains(r.Kind, "act=1") || !strings.Contains(r.Kind, "web=1") || !strings.Contains(r.Kind, "tg=1") || !strings.Contains(r.Kind, "undel=1") || !strings.Contains(r.Kind, "q=1") || !strings.Contains(r.Kind, "fail=") {
				return tearhost.Assert("admin-household-overview", fmt.Sprintf("status=%d %s", r.Status, r.Kind))
			}
		} else if act.Kind == "overview-hh-404" {
			if r.Status != 404 || r.Code != "HOUSEHOLD_NOT_FOUND" {
				return tearhost.Assert("admin-household-overview-404", fmt.Sprintf("status=%d code=%s", r.Status, r.Code))
			}
		} else if act.Kind == "audit-no-hh" {
			if r.Status != 400 || r.Code != "HOUSEHOLD_ID_REQUIRED" {
				return tearhost.Assert("admin-household-audit-required", fmt.Sprintf("status=%d code=%s", r.Status, r.Code))
			}
		} else if act.Kind == "page-walk" {
			if r.Status != 200 || strings.Contains(r.Kind, "repeat") || strings.Contains(r.Kind, "loop") || strings.Contains(r.Kind, "code=") {
				return tearhost.Assert("admin-page-walk", r.Kind)
			}
		} else if strings.HasPrefix(act.Kind, "tarc-") || strings.HasPrefix(act.Kind, "web-") || act.Kind == "delivery-stale" || act.Kind == "surface-split" {
			if r.Status != 200 {
				return tearhost.Assert("admin-reviewops-algebra", fmt.Sprintf("kind=%s status=%d %s", act.Kind, r.Status, r.Kind))
			}
			switch act.Kind {
			case "tarc-deliver":
				if r.Kind != "OK dElig=1 dAct=1" {
					return tearhost.Assert("admin-reviewops-algebra", act.Kind+" "+r.Kind)
				}
			case "tarc-webonly":
				if r.Kind != "OK dElig=1 dAct=0" {
					return tearhost.Assert("admin-reviewops-algebra", act.Kind+" "+r.Kind)
				}
			case "web-voluntary":
				if !strings.HasSuffix(r.Kind, "le=true") {
					return tearhost.Assert("admin-reviewops-algebra", act.Kind+" "+r.Kind)
				}
			case "web-escape":
				if !strings.HasSuffix(r.Kind, "le=true gt=true") {
					return tearhost.Assert("admin-reviewops-algebra", act.Kind+" "+r.Kind)
				}
			case "delivery-stale":
				if r.Kind != "att=1 succ=1 stale=1" {
					return tearhost.Assert("admin-reviewops-algebra", act.Kind+" "+r.Kind)
				}
			case "surface-split":
				if r.Kind != "web=1 tg=1 sys=1" {
					return tearhost.Assert("admin-reviewops-algebra", act.Kind+" "+r.Kind)
				}
			case "tarc-snapshot":
				if !strings.Contains(r.Kind, "snap=1") || strings.Contains(r.Kind, "dElig=0") {
					return tearhost.Assert("admin-reviewops-algebra", act.Kind+" "+r.Kind)
				}
			}
		} else if r.Status != 200 {
			return tearhost.Assert("admin-review-ops", fmt.Sprintf("status=%d", r.Status))
		}
	}
	return nil
}
