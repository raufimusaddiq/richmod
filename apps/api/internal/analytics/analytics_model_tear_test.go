package analytics

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/api/internal/auth"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

var amCanonicalAmount = regexp.MustCompile(`^-?[0-9]+$`)

type amApp struct {
	pool          *pgxpool.Pool
	h             *Handler
	mine          auth.Principal
	foreign       auth.Principal
	household     string
	other         string
	user          string
	user2         string
	foreigner     string
	aliasMerchant string
	catalogIDs    []string
	source        string
	wealth        string
	now           time.Time
	mu            sync.Mutex
	anchors       []string
	txs           []amTx
	cats          []string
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
	HasCat   bool
	CatID    string
	Merchant string
	Counter  string
	MerchKey string
	MemberID string
}

type amState struct {
	Anchors []string          `json:"anchors"`
	Txs     map[string]amTx   `json:"txs"`
	Cats    map[string]string `json:"cats"`
	Decided map[string]bool   `json:"decided"`
}

type amAction struct {
	Op      string `json:"op"`
	Day     int    `json:"day"`
	Kind    int    `json:"kind"`
	Amount  string `json:"amount"`
	Query   string `json:"query"`
	Edge    string `json:"edge,omitempty"`
	Counter string `json:"counter,omitempty"`
	Purpose string `json:"purpose,omitempty"`
	Creator string `json:"creator,omitempty"`
	Cat     int    `json:"cat,omitempty"`
	CatIdx  int    `json:"catIdx,omitempty"`
	Link    string `json:"link,omitempty"`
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
	var household, other, user, user2, foreigner, source, wealthAccount string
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
	for _, target := range []*string{&user2, &foreigner} {
		if err := pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Model2','unused') RETURNING id`, fmt.Sprintf("%s-b-%d@example.test", trial.Prefix, time.Now().UnixNano())).Scan(target); err != nil {
			pool.Close()
			return nil, err
		}
	}
	if _, err := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'MEMBER')`, household, user2); err != nil {
		pool.Close()
		return nil, err
	}
	if _, err := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, household, user); err != nil {
		pool.Close()
		return nil, err
	}
	if err := pool.QueryRow(bg, `INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Model savings','ASSET','BANK','SAVINGS') RETURNING id`, household).Scan(&wealthAccount); err != nil {
		pool.Close()
		return nil, err
	}
	if err := pool.QueryRow(bg, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'SYSTEM',$2,now(),decode(md5($2),'hex'),'PROCESSED') RETURNING id`, household, trial.Prefix+"-src").Scan(&source); err != nil {
		pool.Close()
		return nil, err
	}
	now := time.Date(2026, 8, 25, 12, 0, 0, 0, time.FixedZone("Asia/Jakarta", 7*60*60))
	var aliasMerchant string
	if err := pool.QueryRow(bg, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Orang Tua Payee') RETURNING id`, household).Scan(&aliasMerchant); err != nil {
		pool.Close()
		return nil, err
	}
	if _, err := pool.Exec(bg, `INSERT INTO merchant_alias(household_id,raw_name,normalized_merchant_id) VALUES($1,'ORANG  TUA payee',$2)`, household, aliasMerchant); err != nil {
		pool.Close()
		return nil, err
	}
	var catalogIDs []string
	for i := 0; i < 12; i++ {
		var mid string
		if err := pool.QueryRow(bg, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,$2) RETURNING id`, household, fmt.Sprintf("Catalog %02d", i)).Scan(&mid); err != nil {
			pool.Close()
			return nil, err
		}
		catalogIDs = append(catalogIDs, mid)
	}
	a := &amApp{
		pool: pool, household: household, other: other, user: user, user2: user2, foreigner: foreigner, aliasMerchant: aliasMerchant, catalogIDs: catalogIDs, source: source, wealth: wealthAccount, now: now,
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
			tearhost.GenField{Name: "amount", Gen: tearhost.GElement("1", "100", "999", "50000", "250000", "1000000", "9223372036854775807")},
			tearhost.GenField{Name: "cat", Gen: tearhost.GInt(0, 3)},
			tearhost.GenField{Name: "purpose", Gen: tearhost.GElement("SAVINGS_TRANSFER", "INTERNAL_TRANSFER", "GENERAL")},
			tearhost.GenField{Name: "creator", Gen: tearhost.GElement("owner", "member2", "foreign", "none")},
		), 5),
		tearhost.Generated("seed-edge", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("seed")},
			tearhost.GenField{Name: "edge", Gen: tearhost.GElement("start", "end", "cycle-start", "cycle-end")},
			tearhost.GenField{Name: "kind", Gen: tearhost.GInt(0, 3)},
			tearhost.GenField{Name: "amount", Gen: tearhost.GElement("12345", "777")},
		), 1),
		tearhost.Generated("seed-merchant", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("seed")},
			tearhost.GenField{Name: "day", Gen: tearhost.GInt(0, 85)},
			tearhost.GenField{Name: "kind", Gen: tearhost.GConst(0)},
			tearhost.GenField{Name: "amount", Gen: tearhost.GElement("100", "5000", "99999")},
			tearhost.GenField{Name: "catIdx", Gen: tearhost.GInt(0, 11)},
			tearhost.GenField{Name: "counter", Gen: tearhost.GElement("Warung  Baru", "warung baru", "WARUNG BARU", "Orang  Tua", "ORANG  TUA payee", "orang tua  PAYEE", "")},
			tearhost.GenField{Name: "link", Gen: tearhost.GElement("alias", "direct", "catalog")},
		), 3),
		tearhost.Generated("seed-merchant-batch", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("seed-batch")},
		), 1),
		tearhost.Generated("seed-review", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("seed")},
			tearhost.GenField{Name: "day", Gen: tearhost.GInt(0, 85)},
			tearhost.GenField{Name: "kind", Gen: tearhost.GConst(0)},
			tearhost.GenField{Name: "amount", Gen: tearhost.GElement("777", "12345")},
			tearhost.GenField{Name: "query", Gen: tearhost.GConst("review")},
		), 1),
		tearhost.Generated("verify", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("verify")},
			tearhost.GenField{Name: "query", Gen: tearhost.GElement("cashflow", "overview", "daily", "review", "summary", "categories", "merchants", "members", "foreign", "cycle", "bad-params")},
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
	for _, r := range replies {
		if r.Status >= 500 {
			return nil, tearhost.Assert("verify-no-5xx", fmt.Sprintf("%s got %d %s", r.Op, r.Status, r.Body))
		}
	}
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
		loc := time.FixedZone("Asia/Jakarta", 7*60*60)
		cur := time.Date(2026, 8, 1, 0, 0, 0, 0, loc)
		windowStart := cur.AddDate(0, -2, 0)
		windowEnd := cur.AddDate(0, 1, 0)
		var at time.Time
		switch act.Edge {
		case "start":
			at = windowStart
		case "end":
			at = windowEnd
		case "cycle-start":
			a.mu.Lock()
			if len(a.anchors) > 0 {
				sortedA := append([]string(nil), a.anchors...)
				a.mu.Unlock()
				best := sortedA[0]
				for _, x := range sortedA {
					if x < best {
						best = x
					}
				}
				at, _ = time.ParseInLocation("2006-01-02", best, loc)
			} else {
				a.mu.Unlock()
				at = windowStart
			}
		case "cycle-end":
			a.mu.Lock()
			if len(a.anchors) > 1 {
				sortedA := append([]string(nil), a.anchors...)
				a.mu.Unlock()
				sort.Strings(sortedA)
				at, _ = time.ParseInLocation("2006-01-02", sortedA[1], loc)
			} else {
				a.mu.Unlock()
				at = windowEnd
			}
		default:
			at = amDate(time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC), act.Day)
		}
		var cat *string
		if (act.Kind == 0 || act.Kind == 1) && act.Cat >= 0 {
			catIdx := act.Cat % 4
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
			if act.Purpose == "INTERNAL_TRANSFER" {
				purpose = "INTERNAL_TRANSFER"
			} else {
				purpose = "SAVINGS_TRANSFER"
			}
		}
		creator := a.user
		switch act.Creator {
		case "member2":
			creator = a.user2
		case "foreign":
			creator = a.foreigner
		case "none":
			creator = ""
		}
		var wealthRef *string
		if typ == "TRANSFER" && purpose == "SAVINGS_TRANSFER" {
			wealthRef = &a.wealth
		}
		var id string
		err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,category_id,created_by_user_id,purpose,related_wealth_account_id) VALUES($1,$2,$3,$4::numeric,$5::timestamptz,CASE WHEN $3='CONFIRMED' THEN now() END,$6,NULLIF($7,'')::uuid,$8,$9) RETURNING id`, a.household, typ, status, act.Amount, at, cat, creator, purpose, wealthRef).Scan(&id)
		if err != nil {
			return amReply{Op: act.Op, Status: 500, Body: err.Error()}
		}
		tx := amTx{ID: id, At: at, Type: typ, Status: status, Amount: act.Amount, NeedsRev: needsRev, Purpose: purpose, Counter: act.Counter}
		if cat != nil {
			tx.CatIdx = 1
			tx.HasCat = true
			tx.CatID = *cat
		}
		counterName := act.Counter
		merchKey := "tanpa merchant"
		if act.Link == "catalog" {
			idx := act.CatIdx % 12
			counterName = fmt.Sprintf("Catalog %02d", idx)
			merchKey = strings.ToLower(counterName)
			if idx < len(a.catalogIDs) {
				if _, err := a.pool.Exec(ctx, `UPDATE transaction SET merchant_id=$2 WHERE id=$1`, id, a.catalogIDs[idx]); err != nil {
					return amReply{Op: act.Op, Status: 500, Body: err.Error()}
				}
			}
		} else if counterName != "" {
			merchKey = strings.ToLower(strings.Join(strings.Fields(counterName), " "))
			if act.Link == "direct" && strings.Contains(merchKey, "orang") {
				merchKey = "orang tua payee"
				if _, err := a.pool.Exec(ctx, `UPDATE transaction SET merchant_id=$2 WHERE id=$1`, id, a.aliasMerchant); err != nil {
					return amReply{Op: act.Op, Status: 500, Body: err.Error()}
				}
			}
		}
		tx.Counter = counterName
		tx.MerchKey = merchKey
		if counterName != "" {
			if _, err := a.pool.Exec(ctx, `UPDATE transaction SET counterparty_name=$2 WHERE id=$1`, id, counterName); err != nil {
				return amReply{Op: act.Op, Status: 500, Body: err.Error()}
			}
		}
		a.mu.Lock()
		a.txs = append(a.txs, tx)
		a.mu.Unlock()
		return amReply{Op: act.Op, Status: 201}
	case "seed-batch":
		return amSeedBatch(a)
	case "verify":
		return amVerify(a, act.Query)
	}
	return amReply{Op: act.Op, Status: -1}
}

func amSeedBatch(a *amApp) amReply {
	ctx := context.Background()
	loc := time.FixedZone("Asia/Jakarta", 7*60*60)
	at := time.Date(2026, 7, 15, 10, 0, 0, 0, loc)
	for i := 0; i < 12; i++ {
		amt := fmt.Sprintf("%d", 1000*(i+1))
		var id string
		if err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,created_by_user_id,purpose) VALUES($1,'EXPENSE','CONFIRMED',$2::numeric,$3::timestamptz,now(),$4,'GENERAL') RETURNING id`, a.household, amt, at, a.user).Scan(&id); err != nil {
			return amReply{Op: "seed-batch", Status: 500, Body: err.Error()}
		}
		if _, err := a.pool.Exec(ctx, `UPDATE transaction SET merchant_id=$2,counterparty_name=$3 WHERE id=$1`, id, a.catalogIDs[i], fmt.Sprintf("Catalog %02d", i)); err != nil {
			return amReply{Op: "seed-batch", Status: 500, Body: err.Error()}
		}
		a.mu.Lock()
		a.txs = append(a.txs, amTx{ID: id, At: at, Type: "EXPENSE", Status: "CONFIRMED", Amount: amt, Purpose: "GENERAL", Counter: fmt.Sprintf("Catalog %02d", i), MerchKey: strings.ToLower(fmt.Sprintf("Catalog %02d", i))})
		a.mu.Unlock()
	}
	return amReply{Op: "seed-batch", Status: 201}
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
				return amReply{Op: "verify", Status: 501, Body: "amount-canonical"}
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
			Configured bool                `json:"configured"`
			Daily      []map[string]string `json:"daily"`
			Spent      string              `json:"spent"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
			return amReply{Op: "verify", Status: 500, Body: err.Error()}
		}
		if d.Configured && len(d.Daily) > 0 && d.Daily[len(d.Daily)-1]["cumulativeExpense"] != d.Spent {
			return amReply{Op: "verify", Status: 501, Body: "daily-cumulative-equals-spent"}
		}
		return amReply{Op: "verify", Status: 200}
	case "review":
		w := a.serve(a.mine, a.h.CycleReview, "cycle-review")
		if w.Code != 200 {
			return amReply{Op: "verify", Status: w.Code, Body: w.Body.String()}
		}
		if w.Header().Get("Cache-Control") != "private, no-store" {
			return amReply{Op: "verify", Status: 501, Body: "review-no-store"}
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
	case "cycle":
		w := a.serve(a.mine, a.h.Cycle, "cycle")
		if w.Code != 200 {
			return amReply{Op: "verify", Status: w.Code, Body: w.Body.String()}
		}
		return amReply{Op: "verify", Status: 200}
	case "bad-params":
		w := a.serve(a.mine, a.h.CycleReview, "cycle-review?history=0")
		if w.Code != 400 {
			return amReply{Op: "verify", Status: 501, Body: "bad-params-400"}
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
				return amReply{Op: "verify", Status: 501, Body: "foreign-isolation"}
			}
		}
		return amReply{Op: "verify", Status: 200}
	}
	return amReply{Op: "verify", Status: 400}
}

func amBig(raw string) *big.Int {
	v, _ := new(big.Int).SetString(raw, 10)
	if v == nil {
		return big.NewInt(0)
	}
	return v
}

func amPreviousCurve(a *amApp) ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	anchors := slices.Clone(a.anchors)
	slices.Sort(anchors)
	last := sort.SearchStrings(anchors, a.now.AddDate(0, 0, 1).Format(time.DateOnly)) - 1
	if last < 1 {
		return []byte("null"), nil
	}
	first, err := time.ParseInLocation(time.DateOnly, anchors[last-1], a.now.Location())
	if err != nil {
		return nil, err
	}
	start, err := time.ParseInLocation(time.DateOnly, anchors[last], a.now.Location())
	if err != nil {
		return nil, err
	}
	var curve []string
	for end := first.AddDate(0, 0, 1); !end.After(start); end = end.AddDate(0, 0, 1) {
		balance := new(big.Int)
		for _, tx := range a.txs {
			if tx.Status != "CONFIRMED" || tx.At.Before(first) || !tx.At.Before(end) {
				continue
			}
			switch tx.Type {
			case "INCOME", "REFUND":
				balance.Add(balance, amBig(tx.Amount))
			case "EXPENSE":
				balance.Sub(balance, amBig(tx.Amount))
			}
		}
		curve = append(curve, balance.String())
	}
	return json.Marshal(curve)
}

func amJudgeOverview(a *amApp, reviewWanted int, wantCurve []byte) error {
	loc := time.FixedZone("Asia/Jakarta", 7*60*60)
	nowD := a.now.In(loc)
	a.mu.Lock()
	anchors := make([]string, len(a.anchors))
	copy(anchors, a.anchors)
	txs := make([]amTx, len(a.txs))
	copy(txs, a.txs)
	a.mu.Unlock()
	startD := time.Date(nowD.Year(), nowD.Month(), 1, 0, 0, 0, 0, loc)
	endD := startD.AddDate(0, 1, 0)
	best := ""
	next := ""
	for _, an := range anchors {
		d, err := time.ParseInLocation("2006-01-02", an, loc)
		if err != nil {
			continue
		}
		if !d.After(time.Date(nowD.Year(), nowD.Month(), nowD.Day(), 0, 0, 0, 0, loc)) {
			if best == "" || an > best {
				best = an
			}
		} else if next == "" || an < next {
			next = an
		}
	}
	if best != "" {
		startD, _ = time.ParseInLocation("2006-01-02", best, loc)
		if next != "" {
			endD, _ = time.ParseInLocation("2006-01-02", next, loc)
		} else {
			endD = time.Date(nowD.Year(), nowD.Month(), nowD.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
		}
	}
	oi, og, orr, oracleSaved := big.NewInt(0), big.NewInt(0), big.NewInt(0), big.NewInt(0)
	for _, tx := range txs {
		if tx.Status != "CONFIRMED" {
			continue
		}
		at := tx.At.In(loc)
		if at.Before(startD) || !at.Before(endD) {
			continue
		}
		switch tx.Type {
		case "INCOME":
			oi.Add(oi, amBig(tx.Amount))
		case "EXPENSE":
			og.Add(og, amBig(tx.Amount))
		case "REFUND":
			orr.Add(orr, amBig(tx.Amount))
		case "TRANSFER":
			if tx.Purpose == "SAVINGS_TRANSFER" {
				oracleSaved.Add(oracleSaved, amBig(tx.Amount))
			}
		}
	}
	wantExpense := new(big.Int).Sub(og, orr)
	w := a.serve(a.mine, a.h.Overview, "overview")
	if w.Code != 200 {
		return tearhost.Assert("overview-ok", fmt.Sprintf("status %d", w.Code))
	}
	var ov struct {
		Curve            json.RawMessage `json:"previousCycleCashflow"`
		Income           string          `json:"income"`
		Expense          string          `json:"expense"`
		NetCashflow      string          `json:"netCashflow"`
		SavingsRate      *string         `json:"savingsRate"`
		SavingsAllocated string          `json:"savingsAllocated"`
		Unallocated      string          `json:"unallocatedSurplus"`
		ReviewCount      int             `json:"reviewCount"`
		PeriodKind       string          `json:"periodKind"`
		ConfirmedCount   int             `json:"confirmedCount"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &ov); err != nil {
		return err
	}
	if !slices.Equal(ov.Curve, wantCurve) {
		return tearhost.Assert("overview-full-previous-cycle", fmt.Sprintf("got %s want %s", ov.Curve, wantCurve))
	}
	wantNet := new(big.Int).Sub(oi, wantExpense)
	if ov.Income != oi.String() || ov.Expense != wantExpense.String() || ov.NetCashflow != wantNet.String() {
		return tearhost.Assert("overview-identities", fmt.Sprintf("income=%s expense=%s net=%s want %s %s %s", ov.Income, ov.Expense, ov.NetCashflow, oi, wantExpense, wantNet))
	}
	if new(big.Int).Sub(amBig(ov.NetCashflow), amBig(ov.SavingsAllocated)).String() != ov.Unallocated {
		return tearhost.Assert("overview-identities", "unallocated != net - allocated")
	}
	if ov.PeriodKind == "CURRENT_CYCLE" {
		if amBig(ov.SavingsAllocated).Cmp(oracleSaved) != 0 {
			return tearhost.Assert("savings-allocated", fmt.Sprintf("allocated=%s want cycle savings %s", ov.SavingsAllocated, oracleSaved))
		}
	}
	if oi.Sign() == 0 && ov.SavingsRate != nil {
		return tearhost.Assert("savings-rate-null-zero-income", "savingsRate must be null at zero income")
	}
	if ov.ReviewCount != reviewWanted {
		return tearhost.Assert("review-count", fmt.Sprintf("reviewCount=%d want %d", ov.ReviewCount, reviewWanted))
	}
	return nil
}

func amJudgeRankings(a *amApp, wantExpense *big.Int) error {
	type ranked struct {
		ID     *string `json:"id"`
		Name   string  `json:"name"`
		Amount string  `json:"amount"`
		Share  string  `json:"share"`
	}
	catW := a.serve(a.mine, a.h.Categories, "categories?range=3")
	if catW.Code != 200 {
		return tearhost.Assert("categories-ok", fmt.Sprintf("status %d", catW.Code))
	}
	var cats []ranked
	_ = json.Unmarshal(catW.Body.Bytes(), &cats)
	catTotal := big.NewInt(0)
	for i, c := range cats {
		if amBig(c.Amount).Sign() == 0 {
			return tearhost.Assert("categories-drop-zero", c.Name)
		}
		if i > 0 && amBig(cats[i-1].Amount).Cmp(amBig(c.Amount)) < 0 {
			return tearhost.Assert("categories-desc", "category order not descending")
		}
		if c.Name == "Belum dikategorikan" && c.ID != nil {
			return tearhost.Assert("categories-uncategorized-noid", "uncategorized carries id")
		}
		catTotal.Add(catTotal, amBig(c.Amount))
	}
	if len(cats) > 0 && catTotal.String() != wantExpense.String() {
		return tearhost.Assert("categories-total", fmt.Sprintf("categories total %s vs expense %s", catTotal, wantExpense))
	}
	memW := a.serve(a.mine, a.h.Members, "members?range=3")
	if memW.Code != 200 {
		return tearhost.Assert("members-ok", fmt.Sprintf("status %d", memW.Code))
	}
	var mems []ranked
	_ = json.Unmarshal(memW.Body.Bytes(), &mems)
	for i, m := range mems {
		if amBig(m.Amount).Sign() == 0 {
			return tearhost.Assert("members-drop-zero", m.Name)
		}
		if i > 0 && amBig(mems[i-1].Amount).Cmp(amBig(m.Amount)) < 0 {
			return tearhost.Assert("members-desc", "member order not descending")
		}
		if m.Name == "Otomatis / rumah tangga" && m.ID != nil {
			return tearhost.Assert("members-automatic-noid", "automatic bucket carries id")
		}
	}
	merW := a.serve(a.mine, a.h.Merchants, "merchants?range=3")
	if merW.Code != 200 {
		return tearhost.Assert("merchants-ok", fmt.Sprintf("status %d", merW.Code))
	}
	var mers []ranked
	_ = json.Unmarshal(merW.Body.Bytes(), &mers)
	if len(mers) > 10 {
		return tearhost.Assert("merchant-top10", fmt.Sprintf("len=%d", len(mers)))
	}
	seenNames := map[string]bool{}
	aliasRows := 0
	for _, m := range mers {
		if m.ID != nil && *m.ID == a.aliasMerchant {
			aliasRows++
			if strings.TrimSpace(strings.ToLower(m.Name)) != strings.TrimSpace(strings.ToLower("Orang Tua Payee")) {
				return tearhost.Assert("merchant-alias-merged", "alias row name mismatch: "+m.Name)
			}
		}
		key := strings.ToLower(strings.Join(strings.Fields(m.Name), " "))
		if key == "tanpa merchant" && m.ID != nil {
			return tearhost.Assert("merchant-none-noid", "Tanpa merchant carries id")
		}
		if seenNames[key] {
			return tearhost.Assert("merchant-alias-merged", "duplicate merged merchant "+m.Name)
		}
		seenNames[key] = true
	}
	if aliasRows > 1 {
		return tearhost.Assert("merchant-alias-merged", fmt.Sprintf("alias merchant rows=%d", aliasRows))
	}
	for i := range mers {
		if i > 0 && amBig(mers[i-1].Amount).Cmp(amBig(mers[i].Amount)) < 0 {
			return tearhost.Assert("merchant-desc", "merchant order not descending")
		}
	}
	loc := time.FixedZone("Asia/Jakarta", 7*60*60)
	nowL := a.now.In(loc)
	winStart := time.Date(nowL.Year(), nowL.Month(), 1, 0, 0, 0, 0, loc).AddDate(0, -2, 0)
	winEnd := time.Date(nowL.Year(), nowL.Month(), 1, 0, 0, 0, 0, loc).AddDate(0, 1, 0)
	a.mu.Lock()
	stxs := make([]amTx, len(a.txs))
	copy(stxs, a.txs)
	a.mu.Unlock()
	netByKey := map[string]*big.Int{}
	for _, tx := range stxs {
		if tx.Status != "CONFIRMED" || (tx.Type != "EXPENSE" && tx.Type != "REFUND") {
			continue
		}
		at := tx.At.In(loc)
		if at.Before(winStart) || !at.Before(winEnd) {
			continue
		}
		key := tx.MerchKey
		if netByKey[key] == nil {
			netByKey[key] = big.NewInt(0)
		}
		amt := amBig(tx.Amount)
		if tx.Type == "REFUND" {
			amt.Neg(amt)
		}
		netByKey[key].Add(netByKey[key], amt)
	}
	fullPositive := big.NewInt(0)
	for _, v := range netByKey {
		if v.Sign() > 0 {
			fullPositive.Add(fullPositive, v)
		}
	}
	type oracleRow struct {
		Key    string
		Amount *big.Int
	}
	var positive []oracleRow
	for k, v := range netByKey {
		if v.Sign() > 0 {
			positive = append(positive, oracleRow{Key: k, Amount: new(big.Int).Set(v)})
		}
	}
	sort.Slice(positive, func(i, j int) bool {
		c := positive[i].Amount.Cmp(positive[j].Amount)
		if c != 0 {
			return c > 0
		}
		return positive[i].Key < positive[j].Key
	})
	if len(positive) > 10 {
		if len(mers) != 10 {
			return tearhost.Assert("merchant-top10", fmt.Sprintf("oracle positive=%d served=%d want 10", len(positive), len(mers)))
		}
	}
	for i, want := range positive {
		if i >= 10 || i >= len(mers) {
			break
		}
		gotKey := strings.ToLower(strings.Join(strings.Fields(mers[i].Name), " "))
		if gotKey != want.Key || amBig(mers[i].Amount).Cmp(want.Amount) != 0 {
			return tearhost.Assert("merchant-top10-rows", fmt.Sprintf("row %d got %s %s want %s %s", i, mers[i].Name, mers[i].Amount, want.Key, want.Amount))
		}
	}
	for _, m := range mers {
		if strings.ToLower(strings.Join(strings.Fields(m.Name), " ")) == "orang tua payee" {
			if m.ID == nil || *m.ID != a.aliasMerchant {
				return tearhost.Assert("merchant-alias-merged", "payee row not resolved to alias merchant: "+m.Name)
			}
		}
	}
	if fullPositive.Sign() > 0 && len(mers) > 0 {
		for _, m := range mers {
			want := new(big.Rat).SetFrac(amBig(m.Amount), fullPositive)
			if m.Share == "" {
				continue
			}
			got, ok := new(big.Rat).SetString(m.Share)
			if !ok {
				return tearhost.Assert("merchant-share-denominator", "unparseable share "+m.Share)
			}
			diff := new(big.Rat).Sub(got, want)
			diff.Abs(diff)
			if diff.Cmp(new(big.Rat).SetFrac(big.NewInt(1), big.NewInt(10000))) > 0 {
				return tearhost.Assert("merchant-share-denominator", fmt.Sprintf("%s share=%s want ~%s full=%s", m.Name, m.Share, want.FloatString(4), fullPositive))
			}
		}
	}
	return nil
}

func amJudgeCycle(a *amApp) error {
	w := a.serve(a.mine, a.h.Cycle, "cycle")
	if w.Code != 200 {
		return tearhost.Assert("cycle-ok", fmt.Sprintf("status %d", w.Code))
	}
	var cyc struct {
		Kind       string `json:"kind"`
		Start      string `json:"start"`
		Configured bool   `json:"configured"`
		Open       bool   `json:"open"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &cyc); err != nil {
		return err
	}
	a.mu.Lock()
	anchorsCopy := make([]string, len(a.anchors))
	copy(anchorsCopy, a.anchors)
	a.mu.Unlock()
	nowDate := a.now.In(time.FixedZone("Asia/Jakarta", 7*60*60)).Format("2006-01-02")
	due := ""
	for _, an := range anchorsCopy {
		if an <= nowDate && an > due {
			due = an
		}
	}
	if due != "" {
		if cyc.Kind != "CURRENT_CYCLE" || !cyc.Configured || cyc.Start != due {
			return tearhost.Assert("cycle-configured", fmt.Sprintf("kind=%s configured=%v start=%s want %s", cyc.Kind, cyc.Configured, cyc.Start, due))
		}
	} else if len(anchorsCopy) > 0 {
		if cyc.Kind != "CALENDAR_MONTH" || cyc.Configured {
			return tearhost.Assert("cycle-calendar-fallback", fmt.Sprintf("kind=%s configured=%v", cyc.Kind, cyc.Configured))
		}
	} else if cyc.Kind != "CALENDAR_MONTH" || cyc.Configured {
		return tearhost.Assert("cycle-calendar-fallback", fmt.Sprintf("kind=%s configured=%v", cyc.Kind, cyc.Configured))
	}
	return nil
}

func amJudgeReview(a *amApp, wantCurve []byte) error {
	w := a.serve(a.mine, a.h.CycleReview, "cycle-review")
	if w.Code != 200 {
		return tearhost.Assert("cycle-review-ok", fmt.Sprint(w.Code))
	}
	var facts struct {
		Curve    json.RawMessage `json:"previousCycleCashflow"`
		Cashflow struct {
			Expense string `json:"expense"`
		} `json:"cashflow"`
		CategoryRanking struct {
			Rows  []struct{ Amount string } `json:"rows"`
			Other struct{ Amount string }   `json:"other"`
		} `json:"categoryRanking"`
		MerchantRanking struct {
			Total struct{ Amount string } `json:"total"`
		} `json:"merchantRanking"`
		Members []struct{ Amount string } `json:"memberAttribution"`
		History []struct {
			Expense string `json:"expense"`
		} `json:"history"`
		CategoryHistory struct {
			Totals []string                     `json:"totals"`
			Rows   []struct{ Amounts []string } `json:"rows"`
			Other  struct{ Amounts []string }   `json:"other"`
		} `json:"categoryHistory"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &facts); err != nil {
		return err
	}
	if !slices.Equal(facts.Curve, wantCurve) {
		return tearhost.Assert("review-full-previous-cycle", fmt.Sprintf("got %s want %s", facts.Curve, wantCurve))
	}
	expense := facts.Cashflow.Expense
	if expense == "" {
		return nil
	}
	catSum := amBig(facts.CategoryRanking.Other.Amount)
	for _, r := range facts.CategoryRanking.Rows {
		catSum.Add(catSum, amBig(r.Amount))
	}
	if catSum.String() != expense {
		return tearhost.Assert("review-category-reconciles", fmt.Sprintf("rows+other=%s expense=%s", catSum, expense))
	}
	if facts.MerchantRanking.Total.Amount != expense {
		return tearhost.Assert("review-merchant-reconciles", fmt.Sprintf("merchant total=%s expense=%s", facts.MerchantRanking.Total.Amount, expense))
	}
	memSum := big.NewInt(0)
	for _, m := range facts.Members {
		memSum.Add(memSum, amBig(m.Amount))
	}
	if len(facts.Members) > 0 && memSum.String() != expense {
		return tearhost.Assert("review-members-reconcile", fmt.Sprintf("members=%s expense=%s", memSum, expense))
	}
	for i, h := range facts.History {
		if i < len(facts.CategoryHistory.Totals) && facts.CategoryHistory.Totals[i] != h.Expense {
			return tearhost.Assert("review-history-reconciles", fmt.Sprintf("col %d total=%s expense=%s", i, facts.CategoryHistory.Totals[i], h.Expense))
		}
	}
	return nil
}

func amJudgeBadParams(a *amApp) error {
	for _, q := range []string{"cycle-review?history=0", "cycle-review?history=13", "cycle-review?history=-1", "cycle-review?history=abc", "cycle-review?cycle_start=bad", "cashflow?range=5"} {
		w := a.serve(a.mine, a.h.CycleReview, q)
		if strings.HasPrefix(q, "cashflow") {
			w = a.serve(a.mine, a.h.Cashflow, q)
		}
		if w.Code != 400 {
			return tearhost.Assert("bad-params-400", fmt.Sprintf("%s got %d", q, w.Code))
		}
	}
	for _, q := range []string{"cycle-review?cycle_start=2000-01-01"} {
		w := a.serve(a.mine, a.h.CycleReview, q)
		if w.Code != 404 {
			return tearhost.Assert("unknown-cycle-404", fmt.Sprintf("%s got %d want 404", q, w.Code))
		}
	}
	return nil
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
	ti, te, tr, tn := big.NewInt(0), big.NewInt(0), big.NewInt(0), big.NewInt(0)
	for _, r := range rows {
		for _, cell := range []string{r.Income, r.Expense, r.Refund, r.Net} {
			if !amCanonicalAmount.MatchString(cell) {
				return tearhost.Assert("amount-canonical", fmt.Sprintf("cell %q", cell))
			}
		}
		ti.Add(ti, amBig(r.Income))
		te.Add(te, amBig(r.Expense))
		tr.Add(tr, amBig(r.Refund))
		tn.Add(tn, amBig(r.Net))
		if new(big.Int).Sub(amBig(r.Income), amBig(r.Expense)).String() != r.Net {
			return tearhost.Assert("net-identity", fmt.Sprintf("row net %s != income-expense", r.Net))
		}
	}
	if sum.Income != ti.String() || sum.Expense != te.String() || sum.Refund != tr.String() || sum.Net != tn.String() {
		return tearhost.Assert("summary-reconciles", fmt.Sprintf("summary %+v vs rows totals %s %s %s %s", sum, ti, te, tr, tn))
	}
	a.mu.Lock()
	txs := make([]amTx, len(a.txs))
	copy(txs, a.txs)
	a.mu.Unlock()
	loc := time.FixedZone("Asia/Jakarta", 7*60*60)
	nowLocal := a.now.In(loc)
	cur := time.Date(nowLocal.Year(), nowLocal.Month(), 1, 0, 0, 0, 0, loc)
	start := cur.AddDate(0, -2, 0)
	end := cur.AddDate(0, 1, 0)
	oi, og, orr := big.NewInt(0), big.NewInt(0), big.NewInt(0)
	var oracleSaved big.Int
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
			oi.Add(oi, amBig(tx.Amount))
		case "EXPENSE":
			og.Add(og, amBig(tx.Amount))
		case "REFUND":
			orr.Add(orr, amBig(tx.Amount))
		case "TRANSFER":
			if tx.Purpose == "SAVINGS_TRANSFER" {
				oracleSaved.Add(&oracleSaved, amBig(tx.Amount))
			}
		}
	}
	wantExpense := new(big.Int).Sub(og, orr)
	if ti.String() != oi.String() || te.String() != wantExpense.String() || tr.String() != orr.String() {
		return tearhost.Assert("cashflow-matches-seeded", fmt.Sprintf("served income=%s expense=%s refund=%s; oracle %s %s %s", ti, te, tr, oi, wantExpense, orr))
	}
	reviewWanted := 0
	for _, tx := range txs {
		if tx.NeedsRev {
			reviewWanted++
		}
	}
	wantCurve, err := amPreviousCurve(a)
	if err != nil {
		return err
	}
	if err := amJudgeOverview(a, reviewWanted, wantCurve); err != nil {
		return err
	}
	if err := amJudgeRankings(a, wantExpense); err != nil {
		return err
	}
	if err := amJudgeCycle(a); err != nil {
		return err
	}
	if err := amJudgeReview(a, wantCurve); err != nil {
		return err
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
	memTotal := big.NewInt(0)
	for _, r := range memrows {
		memTotal.Add(memTotal, amBig(r.Amount))
	}
	if len(memrows) > 0 && memTotal.String() != te.String() {
		return tearhost.Assert("members-reconcile", fmt.Sprintf("members total %s vs expense %s", memTotal, te))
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
