package insight

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/api/internal/auth"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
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
}

type imState struct {
	Started bool `json:"started"`
}

type imAction struct {
	Op    string `json:"op"`
	Query string `json:"query"`
}

func init() {
	RegisterTear(imDef())
}

func imDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "insight-api-model",
			Description: "generate is idempotent per cutoff, lists stay household-scoped and leak no audit payloads",
			MaxSteps:    12,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &imState{} },
		Open:     imOpen,
		Close: func(app any) error {
			app.(*imApp).pool.Close()
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*imApp)
			a.mu.Lock()
			defer a.mu.Unlock()
			b, _ := json.Marshal(map[string]any{"insights": len(a.ids)})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("generate", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("generate")},
					tearhost.GenField{Name: "query", Gen: tearhost.GElement("same", "bad-period", "bad-date", "unknown-cycle", "calendar", "foreign")},
				), 4),
				tearhost.Generated("list", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("list")},
					tearhost.GenField{Name: "query", Gen: tearhost.GElement("same", "foreign", "bad-date")},
				), 2),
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
		if r.Status >= 500 {
			return nil, tearhost.Assert("generate-no-5xx", fmt.Sprintf("%s got %d %s", r.Op, r.Status, r.Body))
		}
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

type imReply struct {
	Op     string `json:"op"`
	ID     string `json:"id,omitempty"`
	Status int    `json:"status"`
	Body   string `json:"body,omitempty"`
}

func imDo(a *imApp, act imAction) imReply {
	var r *http.Request
	var w *httptest.ResponseRecorder
	foreign := act.Query == "foreign"
	switch act.Op {
	case "generate":
		suffix := "?period=cycle"
		switch act.Query {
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
	default:
		return imReply{Op: act.Op, Status: -1}
	}
	reply := imReply{Op: act.Op, Status: w.Code, Body: w.Body.String()}
	var parsed struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &parsed)
	reply.ID = parsed.ID
	if act.Op == "generate" && w.Code == http.StatusAccepted && parsed.ID != "" {
		a.mu.Lock()
		a.ids = append(a.ids, parsed.ID)
		a.mu.Unlock()
	}
	return reply
}

func imCheck(w *tearhost.World) error {
	a := w.App.(*imApp)
	ctx := context.Background()
	a.mu.Lock()
	ids := make([]string, len(a.ids))
	copy(ids, a.ids)
	a.mu.Unlock()
	for _, id := range ids {
		var period, kind, start, cutoff, status, prompt string
		var jobs, audits int
		if err := a.pool.QueryRow(ctx, `SELECT period::text,input_metrics_json->>'period_kind',input_metrics_json->>'period_start',input_metrics_json->>'period_end',status,prompt_version FROM insight WHERE id=$1`, id).Scan(&period, &kind, &start, &cutoff, &status, &prompt); err != nil {
			return tearhost.Assert("insight-kept", "created insight missing: "+id)
		}
		if kind != "CURRENT_CYCLE" || start != "2026-08-24" {
			return tearhost.Assert("insight-cycle-anchored", fmt.Sprintf("%s kind=%s start=%s", id, kind, start))
		}
		if prompt != insightPromptVersion {
			return tearhost.Assert("insight-prompt-version", "wrong prompt version on "+id)
		}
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
			return tearviewAssert("insight-audit-once", id, audits)
		}
	}
	var dupes int
	if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM (SELECT 1 FROM insight WHERE household_id=$1 AND status='PENDING' GROUP BY period,input_metrics_json->>'period_kind',input_metrics_json->>'period_start' HAVING count(*)>1) s`, a.household).Scan(&dupes); err != nil {
		return err
	}
	if dupes != 0 {
		return tearhost.Assert("insight-single-pending", "duplicate pending insights")
	}
	floor, _ := new(big.Rat).SetString(minimumCompleteness)
	for _, value := range []string{"0.0000", "0.6999", "0.7000", "1.0000", "n/a", ""} {
		got := belowMinimumCompleteness(value)
		v, ok := new(big.Rat).SetString(value)
		want := !ok || v.Cmp(floor) < 0
		if got != want {
			return tearhost.Assert("coverage-floor", fmt.Sprintf("%q below=%v want %v", value, got, want))
		}
	}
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
		ID      string         `json:"id"`
		Metrics map[string]any `json:"metrics"`
	}
	if err := json.Unmarshal(wr.Body.Bytes(), &items); err != nil {
		return err
	}
	if len(items) > 12 {
		return tearhost.Assert("insight-list-cap", fmt.Sprintf("len=%d", len(items)))
	}
	for _, it := range items {
		if it.Metrics["facts_snapshot"] != nil || it.Metrics["tool_reads"] != nil {
			return tearhost.Assert("insight-list-no-audit-payload", "leaked "+it.ID)
		}
	}
	fr := httptest.NewRequest(http.MethodGet, "/api/v1/insights", nil)
	fr = fr.WithContext(auth.ContextWithPrincipal(fr.Context(), a.principal(true)))
	fw := httptest.NewRecorder()
	a.h.List(fw, fr)
	if fw.Code != 200 || len(fw.Body.String()) < 2 {
		return tearhost.Assert("insight-list-isolation", fw.Body.String())
	}
	var fitems []any
	_ = json.Unmarshal(fw.Body.Bytes(), &fitems)
	if len(fitems) != 0 {
		return tearhost.Assert("insight-list-isolation", "foreign household saw insights")
	}
	return nil
}

func tearviewAssert(name, id string, n int) error {
	return tearhost.Assert(name, fmt.Sprintf("%s audits=%d", id, n))
}
