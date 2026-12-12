package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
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
	RegisterTear(adminModelDef())
}

type adApp struct {
	pool    *pgxpool.Pool
	h       *Handler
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
		Info:      tearhost.TestInfo{ID: "admin-model", Description: "super-admin gate, patch-user lockouts and audit, household create/reissue, paged cursor rejection, overview health, review-ops counts and redaction", MaxSteps: 12, Hosts: []string{"app"}},
		NewState:  func() any { return &struct{}{} },
		Open:      adOpen,
		Close:     func(app any) error { app.(*adApp).pool.Close(); return nil },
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
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("valid", "bad-email", "blank-name", "unknown-field", "neg-telegram", "existing-email", "linked-telegram", "plain-caller")},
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
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("deactivate-fresh", "grant-fresh", "concurrent-demote")},
				), 1),
				tearhost.Generated("review-ops", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("review-ops")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("summary", "projections-redaction", "job-detail")},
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
	trial := testsupport.NewTrial(ctx, "admin-model")
	stamp := fmt.Sprintf("%d", time.Now().UnixNano())
	bg := context.Background()
	a := &adApp{pool: pool, h: NewHandler(pool, false, "responses"), stamp: stamp}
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
	stamp := a.stamp
	email := fmt.Sprintf("new-owner-%s-%d@example.test", stamp, time.Now().UnixNano())
	body := fmt.Sprintf(`{"householdName":"Keluarga %s","ownerName":"Pemilik","ownerEmail":%q}`, stamp, email)
	caller := a.adminP
	switch act.Kind {
	case "bad-email":
		body = `{"householdName":"X","ownerName":"X","ownerEmail":"not-an-email"}`
	case "blank-name":
		body = fmt.Sprintf(`{"householdName":" ","ownerName":"X","ownerEmail":%q}`, email)
	case "unknown-field":
		body = fmt.Sprintf(`{"householdName":"X","ownerName":"X","ownerEmail":%q,"role":"SUPER"}`, email)
	case "neg-telegram":
		body = fmt.Sprintf(`{"householdName":"X","ownerName":"X","ownerEmail":%q,"telegramUserId":-1}`, email)
	case "existing-email":
		var em string
		_ = a.pool.QueryRow(context.Background(), `SELECT email FROM "user" WHERE id=$1`, a.admins[0]).Scan(&em)
		body = fmt.Sprintf(`{"householdName":"X","ownerName":"X","ownerEmail":%q}`, em)
	case "linked-telegram":
		var tg int64
		_ = a.pool.QueryRow(context.Background(), `SELECT telegram_user_id FROM telegram_identity WHERE user_id=$1 LIMIT 1`, a.admins[0]).Scan(&tg)
		var ownerID string
		_ = a.pool.QueryRow(context.Background(), `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'X','x') RETURNING id`, fmt.Sprintf("linked-%s@example.test", stamp)).Scan(&ownerID)
		if tg == 0 {
			tg = int64(800000000) + int64(time.Now().UnixNano()%1000000)
			_, _ = a.pool.Exec(context.Background(), `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, tg, a.hh, a.admins[0])
		}
		body = fmt.Sprintf(`{"householdName":"X","ownerName":"X","ownerEmail":"other-%s@example.test","telegramUserId":%d}`, stamp, tg)
	case "plain-caller":
		caller = a.plainP
	}
	rec := a.call(caller, "/api/v1/admin/households", body, a.h.CreateHousehold, "")
	code := adCode(rec)
	if act.Kind == "valid" && rec.Code == 201 {
		var created struct {
			Household struct{ ID string }
			Invite    struct{ Link string }
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &created)
		if !strings.HasPrefix(created.Invite.Link, "/invite#") || !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
			return adReply{Op: act.Op, Status: rec.Code, Kind: "bad-invite"}
		}
		return adReply{Op: act.Op, Status: 201, Kind: created.Household.ID}
	}
	return adReply{Op: act.Op, Status: rec.Code, Code: code}
}

func adReissue(a *adApp, act adAction) adReply {
	body := ""
	if act.Reset {
		body = `{"reset":true}`
	}
	target := "00000000-0000-4000-8000-000000000000"
	if act.Kind == "no-reset" || act.Kind == "reset" {
		target = a.hh
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/households/x/owner-invite", bytes.NewBufferString(body))
	req.SetPathValue("householdId", target)
	req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.adminP))
	rec := httptest.NewRecorder()
	a.h.Require(http.HandlerFunc(a.h.ReissueOwnerInvite)).ServeHTTP(rec, req)
	return adReply{Op: act.Op, Status: rec.Code, Code: adCode(rec)}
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
	_, _ = a.pool.Exec(ctx, `DELETE FROM worker_heartbeat WHERE worker_id LIKE $1`, "admin-model-"+a.stamp+"%")
	switch act.Kind {
	case "healthy":
		_, _ = a.pool.Exec(ctx, `INSERT INTO worker_heartbeat(worker_id,last_seen_at) VALUES($1,now())`, "admin-model-"+a.stamp+"-h")
	case "stale":
		_, _ = a.pool.Exec(ctx, `INSERT INTO worker_heartbeat(worker_id,last_seen_at) VALUES($1,now()-interval '2 minutes')`, "admin-model-"+a.stamp+"-s")
	case "decision-excluded":
		_, _ = a.pool.Exec(ctx, `INSERT INTO worker_heartbeat(worker_id,last_seen_at) VALUES($1,now())`, "admin-model-"+a.stamp+"-d")
		_, _ = a.pool.Exec(ctx, `INSERT INTO llm_call(household_id,task,protocol,model,status,call_kind,duration_ms,input_tokens,output_tokens,attempt) VALUES($1,'task','responses','m','FAILED','DECISION',10,1,1,1) ON CONFLICT DO NOTHING`, a.hh)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/overview", nil)
	req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.adminP))
	rec := httptest.NewRecorder()
	a.h.Require(http.HandlerFunc(a.h.Overview)).ServeHTTP(rec, req)
	var body struct {
		Status string `json:"status"`
		LLM    struct {
			Calls24h int `json:"calls24h"`
		} `json:"llm"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	kind := body.Status
	if act.Kind == "decision-excluded" {
		kind = fmt.Sprintf("%s:%d", body.Status, body.LLM.Calls24h)
	}
	return adReply{Op: act.Op, Status: rec.Code, Kind: kind}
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
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/reviews/projections", nil)
		req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.adminP))
		rec := httptest.NewRecorder()
		a.h.Require(http.HandlerFunc(a.h.ReviewOpsProjections)).ServeHTTP(rec, req)
		body := rec.Body.String()
		for _, bad := range []string{"amount", "merchant", "description"} {
			if strings.Contains(strings.ToLower(body), bad) {
				leak = bad
			}
		}
		return adReply{Op: act.Op, Status: rec.Code, Kind: leak}
	case "summary":
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/reviews/summary", nil)
		req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.adminP))
		rec := httptest.NewRecorder()
		a.h.Require(http.HandlerFunc(a.h.ReviewOpsSummary)).ServeHTTP(rec, req)
		return adReply{Op: act.Op, Status: rec.Code}
	}
	return adReply{Op: act.Op, Status: -1}
}

func adPatchFresh(a *adApp, act adAction) adReply {
	ctx := context.Background()
	var fresh string
	if act.Kind == "concurrent-demote" {
		fresh = a.admins[1]
		body := `{"isSuperAdmin":false}`
		rec := a.call(a.adminP, "/api/v1/admin/users/"+fresh, body, a.h.PatchUser, fresh)
		var n int
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM "user" WHERE active AND is_super_admin`).Scan(&n)
		if rec.Code == 204 && n < 1 {
			return adReply{Op: act.Op, Status: 500, Kind: "lost-admin"}
		}
		return adReply{Op: act.Op, Status: rec.Code, Kind: fmt.Sprintf("admins=%d", n)}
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
			var n int
			_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM "user" WHERE active AND is_super_admin`).Scan(&n)
			if r.Status == 409 && r.Code != "FINAL_SUPER_ADMIN_REQUIRED" {
				return tearhost.Assert("admin-final-super", r.Code)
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
			if r.Status != 201 {
				return tearhost.Assert("admin-create-household", fmt.Sprintf("status=%d code=%s", r.Status, r.Code))
			}
		case "bad-email", "blank-name", "unknown-field", "neg-telegram":
			if r.Status != 400 || r.Code != "INVALID_HOUSEHOLD_REQUEST" {
				return tearhost.Assert("admin-create-invalid-400", fmt.Sprintf("kind=%s status=%d code=%s", act.Kind, r.Status, r.Code))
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
		} else if r.Status != 200 && r.Status != 409 {
			return tearhost.Assert("admin-reissue", fmt.Sprintf("kind=%s status=%d code=%s", act.Kind, r.Status, r.Code))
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
		if act.Kind == "none" && r.Kind != "UNHEALTHY" {
			return tearhost.Assert("admin-overview-health", "no heartbeat not UNHEALTHY: "+r.Kind)
		}
		if act.Kind == "stale" && r.Kind == "HEALTHY" {
			return tearhost.Assert("admin-overview-health", "stale heartbeat HEALTHY")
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
		if act.Kind == "concurrent-demote" {
			if r.Status == 500 {
				return tearhost.Assert("admin-patch-audit", r.Kind)
			}
		} else if r.Status != 204 || r.Kind != "changed=1" {
			return tearhost.Assert("admin-patch-audit", fmt.Sprintf("kind=%s status=%d %s", act.Kind, r.Status, r.Kind))
		}
	case "review-ops":
		if act.Kind == "job-detail" {
			if r.Status != 404 || r.Code != "JOB_NOT_FOUND" {
				return tearhost.Assert("admin-job-404", fmt.Sprintf("status=%d code=%s", r.Status, r.Code))
			}
		} else if act.Kind == "projections-redaction" {
			if r.Status != 200 || r.Kind != "" {
				return tearhost.Assert("admin-projections-redaction", fmt.Sprintf("status=%d leak=%s", r.Status, r.Kind))
			}
		} else if r.Status != 200 {
			return tearhost.Assert("admin-review-ops", fmt.Sprintf("status=%d", r.Status))
		}
	}
	return nil
}
