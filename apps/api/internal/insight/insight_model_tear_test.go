package insight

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

type imApp struct {
	pool      *pgxpool.Pool
	h         *Handler
	household string
	other     string
	user      string
	now       time.Time
	mu        sync.Mutex
	ids       []string
	seeded    []string
	lowCov    bool
	advanced  bool
}

type imState struct {
	Generated map[string]string `json:"generated"`
	Stubbed   map[string]bool   `json:"stubbed"`
}

type imAction struct {
	Op    string `json:"op"`
	Query string `json:"query"`
}

var imGenQueries = []any{"same", "bad-period", "bad-date", "unknown-cycle", "calendar", "foreign", "selected"}

func init() {
	RegisterTear(imDef())
}

func imDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "insight-api-model",
			Description: "generate statuses, coverage floor, existing reuse, limits and list scoping",
			MaxSteps:    12,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &imState{Generated: map[string]string{}, Stubbed: map[string]bool{}} },
		Open:     imOpen,
		Close: func(app any) error {
			app.(*imApp).pool.Close()
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*imApp)
			a.mu.Lock()
			defer a.mu.Unlock()
			b, _ := json.Marshal(map[string]any{"insights": len(a.ids), "seeded": len(a.seeded)})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("generate", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("generate")},
					tearhost.GenField{Name: "query", Gen: tearhost.GElement(imGenQueries...)},
				), 4),
				tearhost.Generated("list", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("list")},
					tearhost.GenField{Name: "query", Gen: tearhost.GElement("same", "foreign", "bad-date", "all")},
				), 2),
				tearhost.Generated("seed-row", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("seed-row")},
					tearhost.GenField{Name: "query", Gen: tearhost.GElement("succeeded-now", "succeeded-old", "failed", "legacy-succeeded", "legacy-pending", "stale-pending")},
				), 2),
				tearhost.Generated("seed-low", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("seed-low")},
				), 1),
				tearhost.Generated("advance", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("advance")},
					tearhost.GenField{Name: "query", Gen: tearhost.GElement("plus-2h", "plus-2d")},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := imRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: imRound,
		Check: imCheck,
	}
}

func imOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	bg := context.Background()
	pool, err := pgxpool.New(bg, url)
	if err != nil {
		return nil, err
	}
	trial := testsupport.NewTrial(ctx, "insight-api-model")
	var household, other, user, source, salarySource string
	if err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household).Scan(&household); err != nil {
		pool.Close()
		return nil, err
	}
	if err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household+"-other").Scan(&other); err != nil {
		pool.Close()
		return nil, err
	}
	if err := pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Model','unused') RETURNING id`, fmt.Sprintf("%s-%d@example.test", trial.Prefix, time.Now().UnixNano())).Scan(&user); err != nil {
		pool.Close()
		return nil, err
	}
	if _, err := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, household, user); err != nil {
		pool.Close()
		return nil, err
	}
	if err := pool.QueryRow(bg, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'SYSTEM',$2,now(),decode(md5($2),'hex'),'PROCESSED') RETURNING id`, household, trial.Prefix+"-src").Scan(&source); err != nil {
		pool.Close()
		return nil, err
	}
	if err := pool.QueryRow(bg, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Model','model',true) RETURNING id`, household, user).Scan(&salarySource); err != nil {
		pool.Close()
		return nil, err
	}
	for _, date := range []string{"2026-08-24"} {
		var txID string
		if err := pool.QueryRow(bg, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,created_by_user_id) VALUES($1,'INCOME','CONFIRMED',10000000,($2::date::timestamp AT TIME ZONE 'Asia/Jakarta'),now(),$3) RETURNING id`, household, date, user).Scan(&txID); err != nil {
			pool.Close()
			return nil, err
		}
		if _, err := pool.Exec(bg, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,source_event_id,status) VALUES($1,$2,$3::date,$3::date,10000000,$4,$5,'CONFIRMED')`, salarySource, household, date, txID, source); err != nil {
			pool.Close()
			return nil, err
		}
	}
	now := time.Date(2026, 8, 31, 12, 0, 0, 0, time.FixedZone("Asia/Jakarta", 7*60*60))
	a := &imApp{pool: pool, household: household, other: other, user: user, now: now}
	a.h = &Handler{pool: pool, now: func() time.Time { return a.now }}
	return a, nil
}

func (a *imApp) principal(foreign bool) auth.Principal {
	if foreign {
		return auth.Principal{UserID: a.user, HouseholdID: a.other, HasHousehold: true}
	}
	return auth.Principal{UserID: a.user, HouseholdID: a.household, HasHousehold: true}
}

type imReply struct {
	Op     string `json:"op"`
	Query  string `json:"query,omitempty"`
	ID     string `json:"id,omitempty"`
	Status int    `json:"status"`
	Kind   string `json:"kind,omitempty"`
	Body   string `json:"body,omitempty"`
}

func imRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*imApp)
	acts := make([]imAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]imReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = imDo(a, acts[i])
		}(i)
	}
	wg.Wait()
	for _, r := range replies {
		if r.Op == "seed-row" && r.Status == 409 {
			continue
		}
		if r.Status >= 500 {
			return nil, tearhost.Assert("generate-no-5xx", fmt.Sprintf("%s %s got %d %s", r.Op, r.Query, r.Status, r.Body))
		}
	}
	for _, r := range replies {
		if err := imJudgeReply(a, acts[replyIndex(acts, r)], r); err != nil {
			return nil, err
		}
	}
	a.mu.Lock()
	low := a.lowCov
	a.mu.Unlock()
	if low {
		for _, act := range acts {
			if act.Op == "generate" && (act.Query == "same" || act.Query == "selected") {
				bi, bj, ba := imCounts(a)
				code, _, _ := imProbeGenerate(a, "?period=cycle")
				ai, aj, aa := imCounts(a)
				if code == 422 {
					if ai != bi || aj != bj || aa != ba {
						return nil, tearhost.Assert("coverage-creates-nothing", fmt.Sprintf("422 created rows ins %d->%d jobs %d->%d audits %d->%d", bi, ai, bj, aj, ba, aa))
					}
					continue
				}
				if code != 200 && code != 429 {
					return nil, tearhost.Assert("coverage-below-floor-422", fmt.Sprintf("low coverage generate got %d want 422 (or EXISTING/429 precedence)", code))
				}
				if code == 200 && (ai != bi || aj != bj || aa != ba) {
					return nil, tearhost.Assert("coverage-creates-nothing", "EXISTING probe created rows")
				}
			}
		}
	}
	st := w.State.(*imState)
	for _, r := range replies {
		if r.Op == "generate" && r.Status == http.StatusAccepted && r.ID != "" {
			if _, seen := st.Generated[r.ID]; !seen {
				st.Generated[r.ID] = "accepted"
			}
		}
		if r.Op == "seed-row" && r.ID != "" {
			st.Stubbed[r.ID] = true
		}
		if r.Op == "advance" {
			st.Generated["__advanced__"] = r.Query
		}
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func replyIndex(acts []imAction, r imReply) int {
	for i, a := range acts {
		if a.Op == r.Op && a.Query == r.Query {
			return i
		}
	}
	return 0
}

func imJudgeReply(a *imApp, act imAction, r imReply) error {
	if act.Op != "generate" {
		return nil
	}
	switch act.Query {
	case "calendar":
		if r.Status != 409 {
			return tearhost.Assert("generate-status", fmt.Sprintf("calendar got %d want 409", r.Status))
		}
	case "unknown-cycle":
		if r.Status != 404 {
			return tearhost.Assert("generate-status", fmt.Sprintf("unknown cycle got %d want 404", r.Status))
		}
	case "bad-date":
		if r.Status != 400 {
			return tearhost.Assert("generate-status", fmt.Sprintf("bad date got %d want 400", r.Status))
		}
	case "bad-period":
		if r.Status != 400 {
			return tearhost.Assert("generate-status", fmt.Sprintf("bad period got %d want 400", r.Status))
		}
	case "foreign":
		if r.Status >= 500 || (r.Status != 202 && r.Status != 200 && r.Status != 409 && r.Status != 429 && r.Status != 422 && r.Status != 404) {
			return tearhost.Assert("generate-status", fmt.Sprintf("foreign got %d", r.Status))
		}
	}
	return nil
}

func imDo(a *imApp, act imAction) imReply {
	var r *http.Request
	var w *httptest.ResponseRecorder
	foreign := act.Query == "foreign" || act.Query == "calendar"
	switch act.Op {
	case "generate":
		suffix := "?period=cycle&cycle_start=2026-08-24"
		switch act.Query {
		case "same":
			suffix = "?period=cycle"
		case "bad-period":
			suffix = "?period=month"
		case "bad-date":
			suffix = "?period=cycle&cycle_start=bad"
		case "unknown-cycle":
			suffix = "?period=cycle&cycle_start=2026-01-01"
		case "calendar":
			suffix = ""
		}
		r = httptest.NewRequest(http.MethodPost, "/api/v1/insights/generate"+suffix, nil)
		r = r.WithContext(auth.ContextWithPrincipal(r.Context(), a.principal(foreign)))
		w = httptest.NewRecorder()
		a.h.Generate(w, r)
	case "list":
		suffix := "/api/v1/insights"
		if act.Query == "same" {
			suffix += "?cycle_start=2026-08-24"
		} else if act.Query == "bad-date" {
			suffix += "?cycle_start=bad"
		}
		r = httptest.NewRequest(http.MethodGet, suffix, nil)
		r = r.WithContext(auth.ContextWithPrincipal(r.Context(), a.principal(foreign)))
		w = httptest.NewRecorder()
		a.h.List(w, r)
	case "seed-low":
		return imSeedLow(a)
	case "seed-row":
		return imSeedRow(a, act.Query)
	case "advance":
		return imAdvance(a, act.Query)
	default:
		return imReply{Op: act.Op, Query: act.Query, Status: -1}
	}
	reply := imReply{Op: act.Op, Query: act.Query, Status: w.Code, Body: w.Body.String()}
	var parsed struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &parsed)
	reply.ID = parsed.ID
	reply.Kind = parsed.Status
	if act.Op == "generate" && w.Code == http.StatusAccepted && parsed.ID != "" {
		a.mu.Lock()
		a.ids = append(a.ids, parsed.ID)
		a.mu.Unlock()
	}
	return reply
}

func imAdvance(a *imApp, query string) imReply {
	a.mu.Lock()
	defer a.mu.Unlock()
	if query == "plus-2h" {
		a.now = a.now.Add(2 * time.Hour)
	} else {
		a.now = a.now.Add(48 * time.Hour)
	}
	a.advanced = true
	return imReply{Op: "advance", Query: query, Status: 200}
}

func imSeedRow(a *imApp, kind string) imReply {
	ctx := context.Background()
	status := "SUCCEEDED"
	prompt := insightPromptVersion
	created := "now()"
	periodEnd := "2026-09-01"
	switch kind {
	case "succeeded-now":
		created = "now()"
	case "succeeded-old":
		created = "now()-interval '2 hours'"
	case "failed":
		status = "FAILED"
		created = "now()"
	case "legacy-succeeded":
		prompt = "cycle-analyst-v4"
		created = "now()"
	case "legacy-pending":
		status = "PENDING"
		prompt = "cycle-analyst-v4"
		created = "now()"
	case "stale-pending":
		status = "PENDING"
		created = "now()-interval '20 minutes'"
		periodEnd = "2026-08-31"
	}
	metrics, _ := json.Marshal(map[string]any{"period_kind": "CURRENT_CYCLE", "period_start": "2026-08-24", "period_end": periodEnd, "facts_snapshot": map[string]any{"generatedAt": a.now.Format(time.RFC3339)}})
	query := fmt.Sprintf(`INSERT INTO insight(household_id,period,status,input_metrics_json,prompt_version,data_completeness,requested_by_user_id,created_at,completed_at) VALUES($1,'2026-08-24',$2,$3::jsonb,$4,1,$5,%s,CASE WHEN $2='SUCCEEDED' THEN now() END) RETURNING id`, created)
	var id string
	if err := a.pool.QueryRow(ctx, query, a.household, status, string(metrics), prompt, a.user).Scan(&id); err != nil {
		if strings.Contains(err.Error(), "23505") {
			return imReply{Op: "seed-row", Query: kind, Status: 409}
		}
		return imReply{Op: "seed-row", Query: kind, Status: 500, Body: err.Error()}
	}
	a.mu.Lock()
	a.seeded = append(a.seeded, id)
	a.mu.Unlock()
	return imReply{Op: "seed-row", Query: kind, ID: id, Status: 201}
}

func imSeedLow(a *imApp) imReply {
	ctx := context.Background()
	if _, err := a.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,created_by_user_id,purpose) VALUES($1,'EXPENSE','CONFIRMED',500000,'2026-08-26T10:00:00+07:00',now(),$2,'GENERAL')`, a.household, a.user); err != nil {
		return imReply{Op: "seed-low", Status: 500, Body: err.Error()}
	}
	a.mu.Lock()
	a.lowCov = true
	a.mu.Unlock()
	return imReply{Op: "seed-low", Status: 201}
}

func imCheck(w *tearhost.World) error {
	a := w.App.(*imApp)
	st := w.State.(*imState)
	ctx := context.Background()
	a.mu.Lock()
	ids := make([]string, len(a.ids))
	copy(ids, a.ids)
	seeded := make([]string, len(a.seeded))
	copy(seeded, a.seeded)
	a.mu.Unlock()
	for _, id := range ids {
		var kind, start, status, prompt string
		if err := a.pool.QueryRow(ctx, `SELECT input_metrics_json->>'period_kind',input_metrics_json->>'period_start',status,prompt_version FROM insight WHERE id=$1`, id).Scan(&kind, &start, &status, &prompt); err != nil {
			return tearhost.Assert("insight-kept", "created insight missing: "+id)
		}
		if kind != "CURRENT_CYCLE" || start != "2026-08-24" {
			return tearhost.Assert("insight-cycle-anchored", fmt.Sprintf("%s kind=%s start=%s", id, kind, start))
		}
		if prompt != insightPromptVersion {
			return tearhost.Assert("insight-prompt-version", "wrong prompt version on "+id)
		}
		var jobs, audits int
		if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='GENERATE_INSIGHT' AND payload_json->>'insight_id'=$1`, id).Scan(&jobs); err != nil {
			return err
		}
		if jobs != 1 {
			return tearhost.Assert("insight-job-once", fmt.Sprintf("%s jobs=%d", id, jobs))
		}
		if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE household_id=$1 AND entity_id=$2 AND action='REQUEST_INSIGHT'`, a.household, id).Scan(&audits); err != nil {
			return err
		}
		if audits != 1 {
			return tearhost.Assert("insight-audit-once", fmt.Sprintf("%s audits=%d", id, audits))
		}
	}
	var dupes int
	if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM (SELECT 1 FROM insight WHERE household_id=$1 AND status='PENDING' GROUP BY period,input_metrics_json->>'period_kind',input_metrics_json->>'period_start' HAVING count(*)>1) s`, a.household).Scan(&dupes); err != nil {
		return err
	}
	if dupes != 0 {
		return tearhost.Assert("insight-single-pending", "duplicate pending insights")
	}
	if err := imJudgeExisting(a, st); err != nil {
		return err
	}
	if err := imJudgeList(a, st); err != nil {
		return err
	}
	fr := httptest.NewRequest(http.MethodGet, "/api/v1/insights", nil)
	fr = fr.WithContext(auth.ContextWithPrincipal(fr.Context(), a.principal(true)))
	fw := httptest.NewRecorder()
	a.h.List(fw, fr)
	if fw.Code != 200 {
		return tearhost.Assert("insight-list-isolation", fmt.Sprintf("status %d", fw.Code))
	}
	var fitems []any
	_ = json.Unmarshal(fw.Body.Bytes(), &fitems)
	if len(fitems) != 0 {
		return tearhost.Assert("insight-list-isolation", "foreign household saw insights")
	}
	return nil
}

func imProbeGenerate(a *imApp, suffix string) (int, string, string) {
	r := httptest.NewRequest(http.MethodPost, "/api/v1/insights/generate"+suffix, nil)
	r = r.WithContext(auth.ContextWithPrincipal(r.Context(), a.principal(false)))
	w := httptest.NewRecorder()
	a.h.Generate(w, r)
	var body struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if w.Code == http.StatusAccepted && body.ID != "" {
		a.mu.Lock()
		a.ids = append(a.ids, body.ID)
		a.mu.Unlock()
	}
	return w.Code, body.ID, body.Status
}

func imCounts(a *imApp) (int, int, int) {
	ctx := context.Background()
	var ins, jobs, audits int
	_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM insight WHERE household_id=$1`, a.household).Scan(&ins)
	_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='GENERATE_INSIGHT' AND payload_json->>'insight_id' IN (SELECT id::text FROM insight WHERE household_id=$1)`, a.household).Scan(&jobs)
	_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE household_id=$1 AND entity_type='insight' AND action='REQUEST_INSIGHT'`, a.household).Scan(&audits)
	return ins, jobs, audits
}

func imJudgeExisting(a *imApp, st *imState) error {
	ctx := context.Background()
	for id := range st.Stubbed {
		var status, prompt, cutoff string
		var ageMin float64
		if err := a.pool.QueryRow(ctx, `SELECT status,prompt_version,input_metrics_json->>'period_end',extract(epoch FROM (now()-created_at))/60 FROM insight WHERE id=$1`, id).Scan(&status, &prompt, &cutoff, &ageMin); err != nil {
			continue
		}
		if prompt != insightPromptVersion {
			continue
		}
		freshPending := status == "PENDING" && ageMin < 15
		freshSucceeded := status == "SUCCEEDED" && ageMin < 60
		if !(freshPending || freshSucceeded) {
			continue
		}
		wantCutoff := a.now.In(time.FixedZone("Asia/Jakarta", 7*60*60)).AddDate(0, 0, 1).Format("2006-01-02")
		if cutoff != wantCutoff {
			continue
		}
		code, _, st2 := imProbeGenerate(a, "?period=cycle")
		if code != 200 || st2 != "EXISTING" {
			return tearhost.Assert("existing-reused", fmt.Sprintf("seeded %s (%s) regenerate got %d %s", id, status, code, st2))
		}
	}
	var recentSucceeded bool
	if err := a.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM insight WHERE household_id=$1 AND status='SUCCEEDED' AND prompt_version=$2 AND created_at>now()-interval '1 hour' AND input_metrics_json->>'period_start'='2026-08-24')`, a.household, insightPromptVersion).Scan(&recentSucceeded); err == nil && recentSucceeded {
		a.mu.Lock()
		advanced := a.advanced
		a.mu.Unlock()
		if advanced {
			a.mu.Lock()
			a.now = a.now.AddDate(0, 0, 2)
			a.mu.Unlock()
			code, id2, st2 := imProbeGenerate(a, "?period=cycle")
			if code != 429 {
				return tearhost.Assert("hourly-limit", fmt.Sprintf("succeeded<1h+different cutoff got %d id=%s status=%s want 429", code, id2, st2))
			}
		} else {
			if _, err := a.pool.Exec(ctx, `INSERT INTO insight(household_id,period,status,input_metrics_json,prompt_version,data_completeness,requested_by_user_id,created_at,completed_at) VALUES($1,'2026-08-24','SUCCEEDED',$2::jsonb,$3,1,$4,now(),now()) ON CONFLICT DO NOTHING`, a.household, `{"period_kind":"CURRENT_CYCLE","period_start":"2026-08-24","period_end":"2026-08-31"}`, insightPromptVersion, a.user); err == nil {
				a.mu.Lock()
				a.now = a.now.AddDate(0, 0, 2)
				a.mu.Unlock()
				code, id2, st2 := imProbeGenerate(a, "?period=cycle")
				if code != 429 {
					return tearhost.Assert("hourly-limit", fmt.Sprintf("seeded succeeded<1h+different cutoff got %d id=%s status=%s want 429", code, id2, st2))
				}
			}
		}
	}
	for id := range st.Stubbed {
		var status, prompt, pstart string
		if err := a.pool.QueryRow(ctx, `SELECT status,prompt_version,input_metrics_json->>'period_start' FROM insight WHERE id=$1`, id).Scan(&status, &prompt, &pstart); err != nil {
			continue
		}
		if status != "PENDING" || pstart != "2026-08-24" {
			continue
		}
		if prompt == insightPromptVersion {
			continue
		}
		before := 0
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM insight WHERE household_id=$1 AND status='PENDING' AND input_metrics_json->>'period_start'='2026-08-24'`, a.household).Scan(&before)
		code, bodyID, _ := imProbeGenerate(a, "?period=cycle&cycle_start=2026-08-24")
		after := 0
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM insight WHERE household_id=$1 AND status='PENDING' AND input_metrics_json->>'period_start'='2026-08-24'`, a.household).Scan(&after)
		if bodyID == id {
			return tearhost.Assert("pending-conflict", fmt.Sprintf("legacy pending %s returned code=%d", id, code))
		}
		if after != before {
			return tearhost.Assert("pending-conflict", fmt.Sprintf("legacy pending probe changed pending count %d->%d code=%d", before, after, code))
		}
		if code == 202 && bodyID != "" && bodyID != id {
			return tearhost.Assert("pending-conflict", "second PENDING created beside legacy pending")
		}
		if code != 409 && code != 422 && code != 429 && code != 200 {
			return tearhost.Assert("pending-conflict", fmt.Sprintf("legacy pending probe got %d want 409/422/429/200 precedence", code))
		}
	}
	return nil
}

func imJudgeList(a *imApp, st *imState) error {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/insights?cycle_start=2026-08-24", nil)
	r = r.WithContext(auth.ContextWithPrincipal(r.Context(), a.principal(false)))
	wr := httptest.NewRecorder()
	a.h.List(wr, r)
	if wr.Code != 200 {
		return tearhost.Assert("insight-list-ok", fmt.Sprintf("status %d", wr.Code))
	}
	if wr.Header().Get("Cache-Control") != "private, no-store" {
		return tearhost.Assert("insight-list-cache", "missing private cache header")
	}
	var items []struct {
		ID         string         `json:"id"`
		Metrics    map[string]any `json:"metrics"`
		Historical bool           `json:"historical"`
		CreatedAt  string         `json:"createdAt"`
	}
	if err := json.Unmarshal(wr.Body.Bytes(), &items); err != nil {
		return err
	}
	if len(items) > 12 {
		return tearhost.Assert("insight-list-cap", fmt.Sprintf("len=%d", len(items)))
	}
	created := make([]string, len(items))
	for i, it := range items {
		created[i] = it.CreatedAt
		if it.Metrics["facts_snapshot"] != nil || it.Metrics["tool_reads"] != nil {
			return tearhost.Assert("insight-list-no-audit-payload", "leaked "+it.ID)
		}
		if it.Metrics["period_start"] != "2026-08-24" {
			return tearhost.Assert("insight-list-filtered", fmt.Sprintf("%s period_start=%v", it.ID, it.Metrics["period_start"]))
		}
	}
	for i := 1; i < len(created); i++ {
		if created[i-1] < created[i] {
			return tearhost.Assert("insight-list-newest-first", fmt.Sprintf("%s before %s", created[i-1], created[i]))
		}
	}
	ctx := context.Background()
	for id := range st.Stubbed {
		var prompt string
		if err := a.pool.QueryRow(ctx, `SELECT prompt_version FROM insight WHERE id=$1`, id).Scan(&prompt); err != nil {
			continue
		}
		wantHistorical := prompt != insightPromptVersion
		for _, it := range items {
			if it.ID == id && it.Historical != wantHistorical {
				return tearhost.Assert("insight-list-historical", fmt.Sprintf("%s historical=%v want %v", id, it.Historical, wantHistorical))
			}
		}
	}
	return nil
}
