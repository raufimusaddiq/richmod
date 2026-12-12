package analytics

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/api/internal/auth"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

var amCanonicalAmount = regexp.MustCompile(`^-?[0-9]+$`)

type amApp struct {
	pool     *pgxpool.Pool
	h        *Handler
	mine     auth.Principal
	foreign  auth.Principal
	household string
	other    string
	user     string
	source   string
	now      time.Time
	mu       sync.Mutex
	anchors  []string
	txs      []amTx
	cats     []string
}

type amTx struct {
	ID       string
	At       time.Time
	Type     string
	Status   string
	Amount   string
	CatIdx   int
	Foreign  bool
	Purpose  string
	NeedsRev bool
}

type amState struct {
	Anchors []string          `json:"anchors"`
	Txs     map[string]amTx   `json:"txs"`
	Cats    map[string]string `json:"cats"`
	Decided map[string]bool   `json:"decided"`
}

type amAction struct {
	Op     string `json:"op"`
	Day    int    `json:"day"`
	Kind   int    `json:"kind"`
	Amount string `json:"amount"`
	Query  string `json:"query"`
}

var amKinds = []any{"EXPENSE", "REFUND", "INCOME", "TRANSFER"}

func newAmState() any {
	return &amState{Txs: map[string]amTx{}, Cats: map[string]string{}, Decided: map[string]bool{}}
}

func init() {
	RegisterTear(amDef())
}

func amDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "analytics-model",
			Description: "seed varied confirmed/review rows and reconcile cashflow, overview, cycle daily and review passthrough against them",
			MaxSteps:    14,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: newAmState,
		Open:     amOpen,
		Close: func(app any) error {
			app.(*amApp).pool.Close()
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*amApp)
			a.mu.Lock()
			defer a.mu.Unlock()
			b, _ := json.Marshal(map[string]any{"anchors": len(a.anchors), "txs": len(a.txs)})
			return b
		},
		Choices: amChoices,
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := amRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: amRound,
		Check: amCheck,
	}
}

func amOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	bg := context.Background()
	pool, err := pgxpool.New(bg, url)
	if err != nil {
		return nil, err
	}
	trial := testsupport.NewTrial(ctx, "analytics-model")
	var household, other, user, source string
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
	now := time.Date(2026, 8, 25, 12, 0, 0, 0, time.FixedZone("Asia/Jakarta", 7*60*60))
	a := &amApp{
		pool: pool, household: household, other: other, user: user, source: source, now: now,
		mine:    auth.Principal{UserID: user, HouseholdID: household, HasHousehold: true},
		foreign: auth.Principal{UserID: user, HouseholdID: other, HasHousehold: true},
	}
	a.h = NewCycleHandler(pool, func() time.Time { return a.now })
	return a, nil
}

func amDate(base time.Time, day int) time.Time {
	return base.AddDate(0, 0, day)
}

func amChoices(w *tearhost.World) ([]tearhost.Choice, error) {
	a := w.App.(*amApp)
	a.mu.Lock()
	anchors := len(a.anchors)
	a.mu.Unlock()
	base := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	_ = base
	acts := []tearhost.Choice{}
	if anchors < 3 {
		acts = append(acts, tearhost.Generated("anchor", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("anchor")},
			tearhost.GenField{Name: "day", Gen: tearhost.GInt(0, 70)},
		), 2))
	}
	acts = append(acts,
		tearhost.Generated("seed", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("seed")},
			tearhost.GenField{Name: "day", Gen: tearhost.GInt(0, 85)},
			tearhost.GenField{Name: "kind", Gen: tearhost.GInt(0, 3)},
			tearhost.GenField{Name: "amount", Gen: tearhost.GElement("0", "1", "100", "999", "50000", "250000", "1000000", "9223372036854775807")},
		), 5),
		tearhost.Generated("seed-review", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("seed")},
			tearhost.GenField{Name: "day", Gen: tearhost.GInt(0, 85)},
			tearhost.GenField{Name: "kind", Gen: tearhost.GConst(0)},
			tearhost.GenField{Name: "amount", Gen: tearhost.GElement("777", "12345")},
			tearhost.GenField{Name: "query", Gen: tearhost.GConst("review")},
		), 1),
		tearhost.Generated("verify", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("verify")},
			tearhost.GenField{Name: "query", Gen: tearhost.GElement("cashflow", "overview", "daily", "review", "summary", "categories", "merchants", "members", "foreign")},
		), 4),
	)
	return acts, nil
}

func amRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*amApp)
	acts := make([]amAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]amReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = amDo(a, acts[i])
		}(i)
	}
	wg.Wait()
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

type amReply struct {
	Op     string `json:"op"`
	Status int    `json:"status"`
	Body   string `json:"body,omitempty"`
}

func amDo(a *amApp, act amAction) amReply {
	ctx := context.Background()
	switch act.Op {
	case "anchor":
		date := amDate(time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), act.Day).Format("2006-01-02")
		a.mu.Lock()
		defer a.mu.Unlock()
		for _, existing := range a.anchors {
			if existing == date {
				return amReply{Op: act.Op, Status: 200}
			}
		}
		var salarySource string
		err := a.pool.QueryRow(ctx, `SELECT id FROM salary_source WHERE household_id=$1 AND is_primary AND active LIMIT 1`, a.household).Scan(&salarySource)
		if err != nil {
			if _, err := a.pool.Exec(ctx, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Model','model',true)`, a.household, a.user); err != nil {
				return amReply{Op: act.Op, Status: 500, Body: err.Error()}
			}
			if err := a.pool.QueryRow(ctx, `SELECT id FROM salary_source WHERE household_id=$1 AND is_primary AND active LIMIT 1`, a.household).Scan(&salarySource); err != nil {
				return amReply{Op: act.Op, Status: 500, Body: err.Error()}
			}
		}
		var txID string
		if err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,created_by_user_id) VALUES($1,'INCOME','CONFIRMED',10000000,($2::date::timestamp AT TIME ZONE 'Asia/Jakarta'),now(),$3) RETURNING id`, a.household, date, a.user).Scan(&txID); err != nil {
			return amReply{Op: act.Op, Status: 500, Body: err.Error()}
		}
		if _, err := a.pool.Exec(ctx, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,source_event_id,status) VALUES($1,$2,$3::date,$3::date,10000000,$4,$5,'CONFIRMED')`, salarySource, a.household, date, txID, a.source); err != nil {
			return amReply{Op: act.Op, Status: 500, Body: err.Error()}
		}
		a.anchors = append(a.anchors, date)
		at, _ := time.Parse("2006-01-02", date)
		a.txs = append(a.txs, amTx{ID: txID, At: at, Type: "INCOME", Status: "CONFIRMED", Amount: "10000000"})
		return amReply{Op: act.Op, Status: 201}
	case "seed":
		kinds := []string{"EXPENSE", "REFUND", "INCOME", "TRANSFER"}
		typ := kinds[act.Kind%len(kinds)]
		status := "CONFIRMED"
		needsRev := act.Query == "review"
		if needsRev {
			status = "NEEDS_REVIEW"
		}
		at := amDate(time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC), act.Day)
		var cat *string
		if act.Kind%2 == 0 {
			catIdx := act.Kind % 2
			a.mu.Lock()
			name := fmt.Sprintf("AmCat%d", catIdx)
			var known bool
			for _, c := range a.cats {
				if c == name {
					known = true
				}
			}
			if !known {
				a.cats = append(a.cats, name)
			}
			a.mu.Unlock()
			var id string
			if err := a.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,$2,$3) ON CONFLICT (household_id,slug) WHERE parent_id IS NULL DO UPDATE SET name=EXCLUDED.name RETURNING id`, a.household, name, strings.ToLower(name)).Scan(&id); err == nil {
				cat = &id
					}
		}
		purpose := "GENERAL"
		if typ == "TRANSFER" {
			purpose = "SAVINGS_TRANSFER"
		}
		var id string
		err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,category_id,created_by_user_id,purpose) VALUES($1,$2,$3,$4::numeric,$5::timestamptz,CASE WHEN $3='CONFIRMED' THEN now() END,$6,$7,$8) RETURNING id`, a.household, typ, status, act.Amount, at, cat, a.user, purpose).Scan(&id)
		if err != nil {
			return amReply{Op: act.Op, Status: 500, Body: err.Error()}
		}
		tx := amTx{ID: id, At: at, Type: typ, Status: status, Amount: act.Amount, NeedsRev: needsRev, Purpose: purpose}
		if cat != nil {
			tx.CatIdx = 1
		}
		a.mu.Lock()
		a.txs = append(a.txs, tx)
		a.mu.Unlock()
		return amReply{Op: act.Op, Status: 201}
	case "verify":
		return amVerify(a, act.Query)
	}
	return amReply{Op: act.Op, Status: -1}
}

func (a *amApp) serve(p auth.Principal, handler func(http.ResponseWriter, *http.Request), query string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/analytics/"+query, nil)
	r = r.WithContext(auth.ContextWithPrincipal(r.Context(), p))
	w := httptest.NewRecorder()
	handler(w, r)
	return w
}

func amVerify(a *amApp, what string) amReply {
	switch what {
	case "cashflow":
		w := a.serve(a.mine, a.h.Cashflow, "cashflow?range=3")
		if w.Code != 200 {
			return amReply{Op: "verify", Status: w.Code, Body: w.Body.String()}
		}
		var rows []struct {
			Period  string `json:"period"`
			Income  string `json:"income"`
			Expense string `json:"expense"`
			Refund  string `json:"refund"`
			Net     string `json:"netCashflow"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
			return amReply{Op: "verify", Status: 500, Body: err.Error()}
		}
		if len(rows) != 3 {
			return amReply{Op: "verify", Status: 500, Body: "cashflow rows"}
		}
		for _, r := range rows {
			if !amCanonicalAmount.MatchString(r.Income) || !amCanonicalAmount.MatchString(r.Expense) || !amCanonicalAmount.MatchString(r.Net) {
				return amReply{Op: "verify", Status: 500, Body: "noncanonical amount"}
			}
		}
		return amReply{Op: "verify", Status: 200}
	case "overview":
		w := a.serve(a.mine, a.h.Overview, "overview")
		if w.Code != 200 {
			return amReply{Op: "verify", Status: w.Code, Body: w.Body.String()}
		}
		var ov map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &ov); err != nil {
			return amReply{Op: "verify", Status: 500, Body: err.Error()}
		}
		if ov["currency"] != "IDR" {
			return amReply{Op: "verify", Status: 500, Body: "currency"}
		}
		return amReply{Op: "verify", Status: 200}
	case "daily":
		w := a.serve(a.mine, a.h.CycleDaily, "cycle-daily")
		if w.Code != 200 {
			return amReply{Op: "verify", Status: w.Code, Body: w.Body.String()}
		}
		var d struct {
			Configured bool              `json:"configured"`
			Daily      []map[string]string `json:"daily"`
			Spent      string            `json:"spent"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
			return amReply{Op: "verify", Status: 500, Body: err.Error()}
		}
		if d.Configured && len(d.Daily) > 0 && d.Daily[len(d.Daily)-1]["cumulativeExpense"] != d.Spent {
			return amReply{Op: "verify", Status: 500, Body: "cumulative mismatch"}
		}
		return amReply{Op: "verify", Status: 200}
	case "review":
		w := a.serve(a.mine, a.h.CycleReview, "cycle-review")
		if w.Code != 200 {
			return amReply{Op: "verify", Status: w.Code, Body: w.Body.String()}
		}
		if w.Header().Get("Cache-Control") != "private, no-store" {
			return amReply{Op: "verify", Status: 500, Body: "cache header"}
		}
		return amReply{Op: "verify", Status: 200}
	case "summary":
		w := a.serve(a.mine, a.h.RangeSummary, "range-summary?range=3")
		if w.Code != 200 {
			return amReply{Op: "verify", Status: w.Code, Body: w.Body.String()}
		}
		return amReply{Op: "verify", Status: 200}
	case "categories":
		w := a.serve(a.mine, a.h.Categories, "categories?range=3")
		if w.Code != 200 {
			return amReply{Op: "verify", Status: w.Code, Body: w.Body.String()}
		}
		return amReply{Op: "verify", Status: 200}
	case "merchants":
		w := a.serve(a.mine, a.h.Merchants, "merchants?range=3")
		if w.Code != 200 {
			return amReply{Op: "verify", Status: w.Code, Body: w.Body.String()}
		}
		var rows []struct{ Amount string }
		_ = json.Unmarshal(w.Body.Bytes(), &rows)
		if len(rows) > 10 {
			return amReply{Op: "verify", Status: 500, Body: "merchant cap"}
		}
		return amReply{Op: "verify", Status: 200}
	case "members":
		w := a.serve(a.mine, a.h.Members, "members?range=3")
		if w.Code != 200 {
			return amReply{Op: "verify", Status: w.Code, Body: w.Body.String()}
		}
		return amReply{Op: "verify", Status: 200}
	case "foreign":
		w := a.serve(a.foreign, a.h.Cashflow, "cashflow?range=3")
		if w.Code != 200 {
			return amReply{Op: "verify", Status: w.Code, Body: w.Body.String()}
		}
		var rows []struct{ Income string }
		_ = json.Unmarshal(w.Body.Bytes(), &rows)
		for _, r := range rows {
			if r.Income != "0" {
				return amReply{Op: "verify", Status: 500, Body: "foreign income leaked"}
			}
		}
		return amReply{Op: "verify", Status: 200}
	}
	return amReply{Op: "verify", Status: 400}
}

func amCheck(w *tearhost.World) error {
	a := w.App.(*amApp)
	cf := a.serve(a.mine, a.h.Cashflow, "cashflow?range=3")
	if cf.Code != 200 {
		return tearhost.Assert("cashflow-ok", fmt.Sprintf("status %d", cf.Code))
	}
	var rows []struct {
		Income  string `json:"income"`
		Expense string `json:"expense"`
		Refund  string `json:"refund"`
		Net     string `json:"netCashflow"`
	}
	if err := json.Unmarshal(cf.Body.Bytes(), &rows); err != nil {
		return err
	}
	rs := a.serve(a.mine, a.h.RangeSummary, "range-summary?range=3")
	if rs.Code != 200 {
		return tearhost.Assert("summary-ok", fmt.Sprintf("status %d", rs.Code))
	}
	var sum struct {
		Income  string `json:"income"`
		Expense string `json:"expense"`
		Refund  string `json:"refund"`
		Net     string `json:"netCashflow"`
	}
	if err := json.Unmarshal(rs.Body.Bytes(), &sum); err != nil {
		return err
	}
	ti, te, tr, tn := "0", "0", "0", "0"
	for _, r := range rows {
		ti = add(ti, r.Income)
		te = add(te, r.Expense)
		tr = add(tr, r.Refund)
		tn = add(tn, r.Net)
		if subtract(r.Income, r.Expense) != r.Net {
			return tearhost.Assert("net-identity", fmt.Sprintf("row net %s != income-expense", r.Net))
		}
	}
	if sum.Income != ti || sum.Expense != te || sum.Refund != tr || sum.Net != tn {
		return tearhost.Assert("summary-reconciles", fmt.Sprintf("summary %+v vs rows totals %s %s %s %s", sum, ti, te, tr, tn))
	}
	a.mu.Lock()
	txs := make([]amTx, len(a.txs))
	copy(txs, a.txs)
	anchors := make([]string, len(a.anchors))
	copy(anchors, a.anchors)
	a.mu.Unlock()
	_ = anchors
	loc := time.FixedZone("Asia/Jakarta", 7*60*60)
	nowLocal := a.now.In(loc)
	cur := time.Date(nowLocal.Year(), nowLocal.Month(), 1, 0, 0, 0, 0, loc)
	start := cur.AddDate(0, -2, 0)
	end := cur.AddDate(0, 1, 0)
	oi, og, orr := "0", "0", "0"
	for _, tx := range txs {
		if tx.Status != "CONFIRMED" {
			continue
		}
		at := tx.At.In(loc)
		if at.Before(start) || !at.Before(end) {
			continue
		}
		switch tx.Type {
		case "INCOME":
			oi = add(oi, tx.Amount)
		case "EXPENSE":
			og = add(og, tx.Amount)
		case "REFUND":
			orr = add(orr, tx.Amount)
		}
	}
	wantExpense := subtract(og, orr)
	if ti != oi || te != wantExpense || tr != orr {
		return tearhost.Assert("cashflow-matches-seeded", fmt.Sprintf("served income=%s expense=%s refund=%s; oracle %s %s %s", ti, te, tr, oi, wantExpense, orr))
	}
	mw := a.serve(a.mine, a.h.Merchants, "merchants?range=3")
	if mw.Code != 200 {
		return tearhost.Assert("merchants-ok", fmt.Sprintf("status %d", mw.Code))
	}
	var mrows []struct{ Amount string }
	_ = json.Unmarshal(mw.Body.Bytes(), &mrows)
	if len(mrows) > 10 {
		return tearhost.Assert("merchant-top10", fmt.Sprintf("len=%d", len(mrows)))
	}
	memw := a.serve(a.mine, a.h.Members, "members?range=3")
	if memw.Code != 200 {
		return tearhost.Assert("members-ok", fmt.Sprintf("status %d", memw.Code))
	}
	var memrows []struct{ Amount string }
	_ = json.Unmarshal(memw.Body.Bytes(), &memrows)
	memTotal := "0"
	for _, r := range memrows {
		memTotal = add(memTotal, r.Amount)
	}
	if len(memrows) > 0 && memTotal != te && ti != "" {
		if memTotal != te {
			return tearhost.Assert("members-reconcile", fmt.Sprintf("members total %s vs expense %s", memTotal, te))
		}
	}
	fw := a.serve(a.foreign, a.h.Cashflow, "cashflow?range=3")
	var frows []struct{ Income, Expense string }
	_ = json.Unmarshal(fw.Body.Bytes(), &frows)
	for _, r := range frows {
		if r.Income != "0" || r.Expense != "0" {
			return tearhost.Assert("household-isolation", "foreign household saw seeded totals")
		}
	}
	return nil
}
