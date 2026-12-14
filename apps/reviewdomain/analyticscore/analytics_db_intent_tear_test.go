package analyticscore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type acdbApp struct {
	pool      *pgxpool.Pool
	trial     testsupport.Trial
	household string
	otherHH   string
	emptyHH   string
	user      string
	selfEvent string
	now       time.Time
	seeded    bool
	wealth    string
	catID     string
	seedB     int64
	seedC     int64
	seedD     int64
	seedMode  int64
}

type acdbWant struct {
	Income    string `json:"income"`
	Gross     string `json:"gross"`
	Refund    string `json:"refund"`
	Allocated string `json:"allocated"`
	Open      int    `json:"open"`
	UncatAmt  string `json:"uncatAmt"`
	UncatN    int    `json:"uncatN"`
	Wealth    string `json:"wealth"`
	PrevNW    string `json:"prevNW"`
	CurrNW    string `json:"currNW"`
	PrevExp   string `json:"prevExp"`
	PrevFull  string `json:"prevFull"`
	CatNet    string `json:"catNet"`
	CatID     string `json:"catID"`
}

var acdbCounter atomic.Uint64

func init() {
	tearTests = append(tearTests, tearhost.TestDef{
		Info: tearhost.TestInfo{ID: "ac-intent-db", Description: "Load isolates households, counts only confirmed cycle activity by generated sums, quality scoped, wealth reconciles exactly", MaxSteps: 12, Hosts: []string{"app"}},
		Open: func(ctx tearhost.Ctx) (any, error) {
			url := os.Getenv("TEST_DATABASE_URL")
			if url == "" {
				return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
			}
			pool, err := pgxpool.New(context.Background(), url)
			if err != nil {
				return nil, err
			}
			tr := testsupport.NewTrial(ctx, "ac-intent-db")
			return &acdbApp{pool: pool, trial: tr, now: time.Date(2026, 9, 10, 12, 0, 0, 0, time.FixedZone("WIB", 7*3600))}, nil
		},
		Close: func(app any) error { app.(*acdbApp).pool.Close(); return nil },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("load", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("load")},
					tearhost.GenField{Name: "a", Gen: tearhost.GElement(int64(0), int64(1), int64(2))},
					tearhost.GenField{Name: "b", Gen: tearhost.GInt(100000, 3000000)},
					tearhost.GenField{Name: "c", Gen: tearhost.GInt(100000, 2000000)},
					tearhost.GenField{Name: "d", Gen: tearhost.GInt(0, 1000000)},
					tearhost.GenField{Name: "flag", Gen: tearhost.GBool()},
				), 4),
				tearhost.Generated("badargs", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("load")},
					tearhost.GenField{Name: "a", Gen: tearhost.GElement(int64(3), int64(4), int64(5), int64(6), int64(7))},
					tearhost.GenField{Name: "b", Gen: tearhost.GConst(int64(1000000))},
					tearhost.GenField{Name: "c", Gen: tearhost.GConst(int64(500000))},
					tearhost.GenField{Name: "d", Gen: tearhost.GConst(int64(0))},
					tearhost.GenField{Name: "flag", Gen: tearhost.GConst(false)},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			app := w.App.(*acdbApp)
			var o struct {
				Op   string `json:"op"`
				A    int64  `json:"a"`
				B    int64  `json:"b"`
				C    int64  `json:"c"`
				D    int64  `json:"d"`
				Flag bool   `json:"flag"`
			}
			if err := json.Unmarshal(raw, &o); err != nil {
				return nil, err
			}
			bg := context.Background()
			want, serr := app.seedCase(bg, o.A, o.B, o.C, o.D)
			if serr != nil {
				out, _ := json.Marshal(map[string]any{"seedErr": serr.Error()})
				w.Send("app", raw)
				return out, nil
			}
			out := map[string]any{"mode": o.A, "want": want}
			switch o.A {
			case 3:
				_, err := LoadWithHistory(bg, app.pool, app.household, "", app.now, 13)
				out["historyErr"] = err != nil
				out["wantHistoryErr"] = true
			case 4:
				_, err := Load(bg, app.pool, "", "", app.now)
				out["historyErr"] = err != nil
				out["wantHistoryErr"] = true
			case 5:
				_, err := Load(bg, app.pool, app.household, "2026-02-30", app.now)
				out["historyErr"] = err != nil
				out["wantHistoryErr"] = true
			case 6:
				_, err := Load(bg, app.pool, app.household, "2099-01-01", app.now)
				out["notFound"] = errors.Is(err, ErrCycleNotFound)
			case 7:
				facts, err := Load(bg, app.pool, app.emptyHH, "", app.now)
				if err != nil {
					out["err"] = err.Error()
					break
				}
				out["kind"] = facts.Period.Kind
				out["state"] = facts.Period.State
				out["anchorBlock"] = blockerCount(facts.Quality, "MISSING_SALARY_ANCHOR") > 0
			default:
				facts, err := LoadWithHistory(bg, app.pool, app.household, "", app.now, 6)
				if err != nil {
					out["err"] = err.Error()
					break
				}
				out["kind"] = facts.Period.Kind
				out["state"] = facts.Period.State
				out["start"] = facts.Period.Start
				out["income"] = facts.Cashflow.Income
				out["expense"] = facts.Cashflow.Expense
				out["gross"] = facts.Cashflow.GrossExpense
				out["refund"] = facts.Cashflow.Refund
				out["net"] = facts.Cashflow.Net
				out["allocated"] = facts.Cashflow.Allocated
				out["unallocated"] = facts.Cashflow.Unallocated
				out["dailyLen"] = len(facts.Daily)
				out["modeCmp"] = facts.Comparison.Mode
				out["procCount"] = blockerCount(facts.Quality, "PROCESSING_INCOMPLETE")
				out["openCount"] = blockerCount(facts.Quality, "OPEN_REVIEWS")
				out["uncatCount"] = blockerCount(facts.Quality, "UNCATEGORIZED_EXPENSE")
				var uncatAmt any
				for _, b := range facts.Quality {
					if b.Kind == "UNCATEGORIZED_EXPENSE" && b.Amount != nil {
						uncatAmt = *b.Amount
					}
				}
				out["uncatAmt"] = uncatAmt
				out["qualityKinds"] = qualityKinds(facts.Quality)
				if facts.Comparison.Previous != nil {
					out["prevStart"] = facts.Comparison.Previous.Start
					out["prevUntil"] = facts.Comparison.Previous.MeasuredUntil
				}
				out["prevExp"] = strPtr(facts.Comparison.Expense.Previous)
				out["prevFull"] = strPtr(facts.Comparison.Expense.PreviousFull)
				for _, c := range facts.Categories {
					if c.ID == want.CatID {
						out["catNet"] = c.Amount
					}
				}
				if len(facts.Daily) > 0 {
					out["finalCum"] = facts.Daily[len(facts.Daily)-1]["cumulativeExpense"]
				}
				prevFacts, perr := Load(bg, app.pool, app.household, "2026-08-01", app.now)
				if perr == nil {
					out["prevProcLoad"] = blockerCount(prevFacts.Quality, "PROCESSING_INCOMPLETE")
					prevSess := NewSession(app.pool, app.household, app.now, app.selfEvent)
					if payload, serr := prevSess.Read(bg, "get_cycle_data_quality", json.RawMessage(`{"cycle_start":"2026-08-01"}`)); serr == nil {
						out["prevProcSess"] = blockerCountRaw(payload["blockers"], "PROCESSING_INCOMPLETE")
						out["prevScope"] = payload["data_completeness_scope"]
					}
				}
				if facts.Wealth.Change != nil {
					out["wealthChange"] = *facts.Wealth.Change
					out["wealthCF"] = *facts.Wealth.Cashflow
					out["wealthOther"] = *facts.Wealth.Other
				}
				sess := NewSession(app.pool, app.household, app.now, app.selfEvent)
				payload, serr := sess.Read(bg, "get_cycle_data_quality", json.RawMessage(`{"cycle_start":null}`))
				if serr == nil {
					out["sessProc"] = blockerCountRaw(payload["blockers"], "PROCESSING_INCOMPLETE")
					out["sessScope"] = payload["data_completeness_scope"]
					bb, _ := json.Marshal(payload)
					out["leakedSelf"] = strings.Contains(string(bb), app.selfEvent)
				}
			}
			bb2, _ := json.Marshal(out)
			w.Send("app", raw)
			return bb2, nil
		},
		Reply: func(w *tearhost.World, sent tearhost.Sent, reply tearhost.Raw) error {
			var got map[string]any
			if err := json.Unmarshal(reply, &got); err != nil {
				return err
			}
			if got["seedErr"] != nil {
				return tearhost.Assert("db-seed-runner", fmt.Sprint(got["seedErr"]))
			}
			mode := int64(got["mode"].(float64))
			if got["wantHistoryErr"] == true {
				if got["historyErr"] != true {
					return tearhost.Assert("db-load-rejects-bad-args", fmt.Sprint(mode))
				}
				return nil
			}
			if mode == 6 {
				if got["notFound"] != true {
					return tearhost.Assert("db-unknown-cycle-not-found", "want ErrCycleNotFound")
				}
				return nil
			}
			if mode == 7 {
				if got["err"] != nil && got["err"] != "" {
					return tearhost.Assert("db-empty-household-calendar-month", got["err"].(string))
				}
				if got["kind"] != "CALENDAR_MONTH" || got["anchorBlock"] != true {
					return tearhost.Assert("db-empty-household-calendar-month", fmt.Sprint(got["kind"], got["anchorBlock"]))
				}
				return nil
			}
			if got["err"] != nil && got["err"] != "" {
				return tearhost.Assert("db-load-runs", got["err"].(string))
			}
			rawWant, _ := json.Marshal(got["want"])
			var want acdbWant
			_ = json.Unmarshal(rawWant, &want)
			if got["kind"] != "SALARY_CYCLE" || got["state"] != "ACTIVE" || got["start"] != "2026-09-01" {
				return tearhost.Assert("db-current-cycle", fmt.Sprint(got["kind"], got["state"], got["start"]))
			}
			expense := new(big.Int).Sub(mustBI(want.Gross), mustBI(want.Refund)).String()
			net := new(big.Int).Sub(mustBI(want.Income), mustBI(expense)).String()
			unalloc := new(big.Int).Sub(mustBI(net), mustBI(want.Allocated)).String()
			if got["income"] != want.Income || got["gross"] != want.Gross || got["refund"] != want.Refund || got["expense"] != expense {
				return tearhost.Assert("db-confirmed-cashflow-exact", fmt.Sprintf("got %s/%s/%s/%s want %s/%s/%s/%s", got["income"], got["gross"], got["refund"], got["expense"], want.Income, want.Gross, want.Refund, expense))
			}
			if got["allocated"] != want.Allocated || got["net"] != net || got["unallocated"] != unalloc {
				return tearhost.Assert("db-savings-not-expense", fmt.Sprint(got["allocated"], got["net"], got["unallocated"], "want", want.Allocated, net, unalloc))
			}
			if int(got["dailyLen"].(float64)) != 10 {
				return tearhost.Assert("db-daily-covers-cycle-prefix", fmt.Sprint(got["dailyLen"]))
			}
			if got["modeCmp"] != "ELAPSED_DAYS" {
				return tearhost.Assert("db-active-comparison-elapsed", fmt.Sprint(got["modeCmp"]))
			}
			if got["procCount"] != float64(4) {
				return tearhost.Assert("db-processing-counts-all-load", fmt.Sprint(got["procCount"]))
			}
			if got["sessProc"] != float64(3) {
				return tearhost.Assert("db-session-excludes-only-self", fmt.Sprint(got["sessProc"]))
			}
			if got["sessScope"] != "CASHFLOW" {
				return tearhost.Assert("db-session-coverage-scope-cashflow", fmt.Sprint(got["sessScope"]))
			}
			if got["prevStart"] != "2026-08-01" || got["prevUntil"] != "2026-08-11" {
				return tearhost.Assert("db-compare-prev-period", fmt.Sprint(got["prevStart"], got["prevUntil"]))
			}
			if fmt.Sprint(got["prevExp"]) != want.PrevExp {
				return tearhost.Assert("db-compare-prev-exp-elapsed-prefix", fmt.Sprintf("prevExp=%v want %s (excludes 2026-08-15 9999999)", got["prevExp"], want.PrevExp))
			}
			if fmt.Sprint(got["prevFull"]) != want.PrevFull {
				return tearhost.Assert("db-compare-prev-full-includes-late", fmt.Sprintf("prevFull=%v want %s (includes 9999999)", got["prevFull"], want.PrevFull))
			}
			if got["prevProcLoad"] != float64(1) || got["prevProcSess"] != float64(1) {
				return tearhost.Assert("db-processing-scoped-by-cycle", fmt.Sprintf("prevLoad=%v prevSess=%v want 1/1", got["prevProcLoad"], got["prevProcSess"]))
			}
			if got["prevScope"] != nil && got["prevScope"] != "CASHFLOW" {
				return tearhost.Assert("db-session-coverage-scope-cashflow", fmt.Sprint(got["prevScope"]))
			}
			if fmt.Sprint(got["catNet"]) != want.CatNet {
				return tearhost.Assert("db-category-net-expense-minus-refund", fmt.Sprintf("catNet=%v want %s", got["catNet"], want.CatNet))
			}
			if fmt.Sprint(got["finalCum"]) != expense {
				return tearhost.Assert("db-daily-cumulative-equals-expense", fmt.Sprintf("finalCum=%v want %s", got["finalCum"], expense))
			}
			if got["leakedSelf"] == true {
				return tearhost.Assert("db-no-source-id-leak", "self event leaked")
			}
			if int(got["openCount"].(float64)) != want.Open {
				return tearhost.Assert("db-open-reviews-scoped", fmt.Sprintf("open=%v want %d kinds=%v", got["openCount"], want.Open, got["qualityKinds"]))
			}
			if int(got["uncatCount"].(float64)) != want.UncatN {
				return tearhost.Assert("db-uncategorized-count-scoped", fmt.Sprintf("uncat=%v want %d", got["uncatCount"], want.UncatN))
			}
			if want.UncatN > 0 && fmt.Sprint(got["uncatAmt"]) != want.UncatAmt {
				return tearhost.Assert("db-uncategorized-amount-scoped", fmt.Sprintf("uncatAmt=%v want %s", got["uncatAmt"], want.UncatAmt))
			}
			switch want.Wealth {
			case "reconciles":
				change := mustBI(got["wealthChange"].(string))
				cf := mustBI(got["wealthCF"].(string))
				other := mustBI(got["wealthOther"].(string))
				if new(big.Int).Add(cf, other).Cmp(change) != 0 {
					return tearhost.Assert("db-wealth-reconciles-exactly", change.String())
				}
				wantChange := new(big.Int).Sub(mustBI(want.CurrNW), mustBI(want.PrevNW)).String()
				if change.String() != wantChange {
					return tearhost.Assert("db-wealth-change-exact", change.String()+" want "+wantChange)
				}
				kinds, _ := got["qualityKinds"].([]any)
				for _, k := range kinds {
					if s, _ := k.(string); strings.Contains(s, "WEALTH") || s == "MISSING_WEALTH_SNAPSHOT" {
						return tearhost.Assert("db-wealth-no-blocker-when-reconciles", s)
					}
				}
			case "set-changed", "missing", "before-cycle":
				if got["wealthChange"] != nil {
					return tearhost.Assert("db-wealth-no-invented-change", want.Wealth)
				}
				kinds, _ := got["qualityKinds"].([]any)
				found := false
				for _, k := range kinds {
					if s, _ := k.(string); strings.Contains(s, "WEALTH") {
						found = true
					}
				}
				if !found {
					return tearhost.Assert("db-wealth-blocker-present", fmt.Sprint(kinds))
				}
			}
			return nil
		},
	})
}

func qualityKinds(blockers []reviewBlocker) []string {
	out := []string{}
	for _, b := range blockers {
		out = append(out, b.Kind)
	}
	return out
}

func blockerCount(blockers []reviewBlocker, kind string) int {
	for _, b := range blockers {
		if b.Kind == kind {
			return b.Count
		}
	}
	return 0
}

func blockerCountRaw(v any, kind string) int {
	list, _ := v.([]reviewBlocker)
	return blockerCount(list, kind)
}

func strPtr(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

func (a *acdbApp) seedCase(ctx context.Context, mode, bAmt, cAmt, dAmt int64) (acdbWant, error) {
	if a.seeded {
		return a.storedWant(), nil
	}
	insert := func(sql string, args ...any) string {
		var id string
		if err := a.pool.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			panic(err)
		}
		return id
	}
	n := acdbCounter.Add(1)
	extra := fmt.Sprintf("acdb-%d-%d", a.trial.Seed, n)
	a.household = insert(`INSERT INTO household(name) VALUES($1) RETURNING id`, "Intent DB "+extra)
	a.otherHH = insert(`INSERT INTO household(name) VALUES($1) RETURNING id`, "Intent other "+extra)
	a.emptyHH = insert(`INSERT INTO household(name) VALUES($1) RETURNING id`, "Intent empty "+extra)
	a.user = insert(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Member','unused') RETURNING id`, fmt.Sprintf("acdb-%s-%d@example.test", extra, time.Now().UnixNano()))
	salary := insert(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Fixture','fixture',true) RETURNING id`, a.household, a.user)
	if _, err := a.pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, a.household, a.user); err != nil {
		return acdbWant{}, err
	}
	for _, date := range []string{"2026-08-01", "2026-09-01"} {
		event := insert(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,($3::date::timestamp AT TIME ZONE 'Asia/Jakarta'),decode(md5($2::text),'hex'),'PROCESSED') RETURNING id`, a.household, "salary-"+date+"-"+extra, date)
		salAmt := int64(10000000)
		if date == "2026-09-01" {
			salAmt = bAmt + 7000000
			if salAmt <= 0 {
				salAmt = 10000000
			}
		}
		tx := insert(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,created_by_user_id) VALUES($1,'INCOME','CONFIRMED',$4,($2::date::timestamp AT TIME ZONE 'Asia/Jakarta'),now(),$3) RETURNING id`, a.household, date, a.user, salAmt)
		if _, err := a.pool.Exec(ctx, `INSERT INTO salary_event(household_id,salary_source_id,payroll_period,pay_date,net_pay,transaction_id,source_event_id,status) VALUES($1,$2,$3::date,$3::date,$4,$5,$6,'CONFIRMED')`, a.household, salary, date, salAmt, tx, event); err != nil {
			return acdbWant{}, err
		}
	}
	a.wealth = insert(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,$2,'ASSET','BANK','SAVINGS') RETURNING id`, a.household, "Savings "+extra)
	acct2 := insert(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,$2,'ASSET','BANK','SAVINGS') RETURNING id`, a.household, "Other "+extra)
	otherAcct := insert(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,$2,'ASSET','BANK','SAVINGS') RETURNING id`, a.otherHH, "OtherHH "+extra)
	cat := insert(`INSERT INTO category(household_id,name,slug) VALUES($1,$2,$3) RETURNING id`, a.household, "Makan "+extra, "makan-"+extra)
	txn := func(hh, at string, amount int64, typ, purpose, status, catID, acct string) {
		if purpose == "" {
			purpose = "GENERAL"
		}
		args := []any{hh, typ, purpose, status, amount, at, a.user, catID, acct}
		q := `INSERT INTO transaction(household_id,type,purpose,status,amount,transaction_at,confirmed_at,created_by_user_id,category_id,related_wealth_account_id) VALUES($1,$2,$3,$4,$5,($6::timestamp AT TIME ZONE 'Asia/Jakarta'),CASE WHEN $4='CONFIRMED' THEN now() END,$7,NULLIF($8,'')::uuid,NULLIF($9,'')::uuid)`
		if _, err := a.pool.Exec(ctx, q, args...); err != nil {
			panic(err)
		}
	}
	a.catID = cat
	exp1 := bAmt
	exp2 := cAmt
	refund := dAmt / 2
	alloc := dAmt + 200000
	if refund <= 0 {
		refund = 1
	}
	txn(a.household, "2026-09-02 12:00", exp1, "EXPENSE", "GENERAL", "CONFIRMED", cat, "")
	txn(a.household, "2026-09-03 12:00", exp2, "EXPENSE", "GENERAL", "CONFIRMED", "", "")
	txn(a.household, "2026-09-04 12:00", refund, "REFUND", "GENERAL", "CONFIRMED", cat, "")
	txn(a.household, "2026-09-05 12:00", alloc, "TRANSFER", "SAVINGS_TRANSFER", "CONFIRMED", "", a.wealth)
	txn(a.household, "2026-08-15 12:00", 9999999, "EXPENSE", "GENERAL", "CONFIRMED", cat, "")
	txn(a.otherHH, "2026-09-02 12:00", 8888888, "INCOME", "GENERAL", "CONFIRMED", "", "")
	txn(a.otherHH, "2026-09-03 12:00", 7777777, "EXPENSE", "GENERAL", "CONFIRMED", "", "")
	txn(a.otherHH, "2026-09-06 12:00", 123456, "EXPENSE", "GENERAL", "NEEDS_REVIEW", "", "")
	osnap := insert(`INSERT INTO wealth_snapshot(household_id,observed_at,created_by_user_id) VALUES($1,'2026-09-05T10:00:00+07:00',$2) RETURNING id`, a.otherHH, a.user)
	if _, err := a.pool.Exec(ctx, `INSERT INTO wealth_snapshot_item(snapshot_id,wealth_account_id,value_idr,source) VALUES($1,$2,42424242,'MANUAL')`, osnap, otherAcct); err != nil {
		return acdbWant{}, err
	}
	needsTx := insert(`INSERT INTO transaction(household_id,type,purpose,status,amount,transaction_at,created_by_user_id,category_id) VALUES($1,'EXPENSE','GENERAL','NEEDS_REVIEW',555000,('2026-09-06'::timestamp AT TIME ZONE 'Asia/Jakarta'),$2,$3) RETURNING id`, a.household, a.user, cat)
	if _, err := a.pool.Exec(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'UNKNOWN_MERCHANT','OPEN','{"version":1,"reasonCode":"UNKNOWN_MERCHANT","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb)`, a.household, needsTx); err != nil {
		return acdbWant{}, err
	}
	a.selfEvent = insert(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,('2026-09-09'::date::timestamp AT TIME ZONE 'Asia/Jakarta'),decode(md5($2::text),'hex'),'RECEIVED') RETURNING id`, a.household, "self-"+extra)
	for _, st := range []string{"RECEIVED", "PROCESSING", "FAILED"} {
		_ = insert(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,('2026-09-09'::date::timestamp AT TIME ZONE 'Asia/Jakarta'),decode(md5($2::text),'hex'),$3) RETURNING id`, a.household, ("other-" + st + "-" + extra), st)
	}
	_ = insert(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,('2026-08-20'::date::timestamp AT TIME ZONE 'Asia/Jakarta'),decode(md5($2::text),'hex'),'FAILED') RETURNING id`, a.household, "previous-failure-"+extra)
	prevNW := int64(20000000)
	currNW := prevNW + (bAmt % 1000000) + 500000
	if mode == 2 {
		prevS := insert(`INSERT INTO wealth_snapshot(household_id,observed_at,created_by_user_id) VALUES($1,'2026-08-31T23:00:00+07:00',$2) RETURNING id`, a.household, a.user)
		if _, err := a.pool.Exec(ctx, `INSERT INTO wealth_snapshot_item(snapshot_id,wealth_account_id,value_idr,source) VALUES($1,$2,$3,'MANUAL')`, prevS, a.wealth, prevNW); err != nil {
			return acdbWant{}, err
		}
		currS := insert(`INSERT INTO wealth_snapshot(household_id,observed_at,created_by_user_id) VALUES($1,'2026-09-05T10:00:00+07:00',$2) RETURNING id`, a.household, a.user)
		if _, err := a.pool.Exec(ctx, `INSERT INTO wealth_snapshot_item(snapshot_id,wealth_account_id,value_idr,source) VALUES($1,$2,$3,'MANUAL')`, currS, a.wealth, currNW); err != nil {
			return acdbWant{}, err
		}
	}
	if mode == 1 {
		prevS := insert(`INSERT INTO wealth_snapshot(household_id,observed_at,created_by_user_id) VALUES($1,'2026-08-31T23:00:00+07:00',$2) RETURNING id`, a.household, a.user)
		if _, err := a.pool.Exec(ctx, `INSERT INTO wealth_snapshot_item(snapshot_id,wealth_account_id,value_idr,source) VALUES($1,$2,$3,'MANUAL')`, prevS, a.wealth, prevNW); err != nil {
			return acdbWant{}, err
		}
		currS := insert(`INSERT INTO wealth_snapshot(household_id,observed_at,created_by_user_id) VALUES($1,'2026-09-05T10:00:00+07:00',$2) RETURNING id`, a.household, a.user)
		if _, err := a.pool.Exec(ctx, `INSERT INTO wealth_snapshot_item(snapshot_id,wealth_account_id,value_idr,source) VALUES($1,$2,$3,'MANUAL'),($1,$4,$5,'MANUAL')`, currS, a.wealth, currNW, acct2, 1000); err != nil {
			return acdbWant{}, err
		}
	}
	a.seeded = true
	a.seedB, a.seedC, a.seedD, a.seedMode = bAmt, cAmt, dAmt, mode
	return a.storedWant(), nil
}

func (a *acdbApp) storedWant() acdbWant {
	return a.wantFor(a.seedMode, a.seedB, a.seedC, a.seedD)
}

func (a *acdbApp) wantFor(mode, bAmt, cAmt, dAmt int64) acdbWant {
	income := bAmt + 7000000
	if income <= 0 {
		income = 10000000
	}
	refund := dAmt / 2
	if refund <= 0 {
		refund = 1
	}
	alloc := dAmt + 200000
	wealth := "missing"
	prevNW, currNW := "20000000", ""
	if mode == 1 {
		wealth = "set-changed"
	} else if mode == 2 {
		wealth = "reconciles"
		currNW = fmt.Sprint(20000000 + (bAmt % 1000000) + 500000)
	}
	return acdbWant{
		Income: fmt.Sprint(income), Gross: fmt.Sprint(bAmt + cAmt), Refund: fmt.Sprint(refund), Allocated: fmt.Sprint(alloc),
		Open: 1, UncatAmt: fmt.Sprint(cAmt), UncatN: 1, Wealth: wealth, PrevNW: prevNW, CurrNW: currNW,
		PrevExp: "0", PrevFull: fmt.Sprint(9999999),
		CatNet: fmt.Sprint(bAmt - refund), CatID: a.catID,
	}
}
