package analyticscore

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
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
	user      string
	selfEvent string
	now       time.Time
	seeded    bool
	seedN     int64
}

var acdbCounter atomic.Uint64

func init() {
	tearTests = append(tearTests, tearhost.TestDef{
		Info:    tearhost.TestInfo{ID: "ac-intent-db", Description: "Load isolates households, counts only confirmed cycle activity, quality scoped, wealth reconciles exactly", MaxSteps: 12, Hosts: []string{"app"}},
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
				), 4),
				tearhost.Generated("badargs", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("load")},
					tearhost.GenField{Name: "a", Gen: tearhost.GElement(int64(3), int64(4), int64(5))},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			app := w.App.(*acdbApp)
			var o struct {
				Op string `json:"op"`
				A  int64  `json:"a"`
			}
			if err := json.Unmarshal(raw, &o); err != nil {
				return nil, err
			}
			bg := context.Background()
			if err := app.seed(bg); err != nil {
				out, _ := json.Marshal(map[string]any{"seedErr": err.Error()})
				w.Send("app", raw)
				return out, nil
			}
			out := map[string]any{"mode": o.A}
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
				out["completeness"] = facts.Completeness()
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
					out["leakedSelf"] = containsStr(string(bb), app.selfEvent)
				}
			}
			bb, _ := json.Marshal(out)
			w.Send("app", raw)
			return bb, nil
		},
		Reply: func(w *tearhost.World, sent tearhost.Sent, reply tearhost.Raw) error {
			var got map[string]any
			if err := json.Unmarshal(reply, &got); err != nil {
				return err
			}
			if got["seedErr"] != nil {
				return tearhost.Assert("db-seed-runner", fmt.Sprint(got["seedErr"]))
			}
			if got["wantHistoryErr"] == true {
				if got["historyErr"] != true {
					return tearhost.Assert("db-load-rejects-bad-args", fmt.Sprint(got["mode"]))
				}
				return nil
			}
			if got["err"] != nil && got["err"] != "" {
				return tearhost.Assert("db-load-runs", got["err"].(string))
			}
			if got["kind"] != "SALARY_CYCLE" || got["state"] != "ACTIVE" || got["start"] != "2026-09-01" {
				return tearhost.Assert("db-current-cycle", fmt.Sprint(got["kind"], got["state"], got["start"]))
			}
			if got["income"] != "10000000" || got["gross"] != "4000000" || got["refund"] != "500000" || got["expense"] != "3500000" {
				return tearhost.Assert("db-confirmed-cashflow-exact", fmt.Sprint(got["income"], got["gross"], got["refund"], got["expense"]))
			}
			if got["allocated"] != "700000" || got["net"] != "6500000" || got["unallocated"] != "5800000" {
				return tearhost.Assert("db-savings-not-expense", fmt.Sprint(got["allocated"], got["net"], got["unallocated"]))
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
			if got["leakedSelf"] == true {
				return tearhost.Assert("db-no-source-id-leak", "self event leaked")
			}
			if got["wealthChange"] != nil {
				change := mustBI(got["wealthChange"].(string))
				cf := mustBI(got["wealthCF"].(string))
				other := mustBI(got["wealthOther"].(string))
				if new(big.Int).Add(cf, other).Cmp(change) != 0 {
					return tearhost.Assert("db-wealth-reconciles-exactly", change.String())
				}
			}
			return nil
		},
	})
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

func containsStr(s, sub string) bool {
	if sub == "" {
		return false
	}
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func (a *acdbApp) seed(ctx context.Context) error {
	if a.seeded {
		return nil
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
	a.user = insert(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Member','unused') RETURNING id`, fmt.Sprintf("acdb-%s-%d@example.test", extra, time.Now().UnixNano()))
	salary := insert(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Fixture','fixture',true) RETURNING id`, a.household, a.user)
	if _, err := a.pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, a.household, a.user); err != nil {
		return err
	}
	for _, date := range []string{"2026-08-01", "2026-09-01"} {
		event := insert(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,($3::date::timestamp AT TIME ZONE 'Asia/Jakarta'),decode(md5($2::text),'hex'),'PROCESSED') RETURNING id`, a.household, "salary-"+date+"-"+extra, date)
		tx := insert(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,created_by_user_id) VALUES($1,'INCOME','CONFIRMED',10000000,($2::date::timestamp AT TIME ZONE 'Asia/Jakarta'),now(),$3) RETURNING id`, a.household, date, a.user)
		if _, err := a.pool.Exec(ctx, `INSERT INTO salary_event(household_id,salary_source_id,payroll_period,pay_date,net_pay,transaction_id,source_event_id,status) VALUES($1,$2,$3::date,$3::date,10000000,$4,$5,'CONFIRMED')`, a.household, salary, date, tx, event); err != nil {
			return err
		}
	}
	acct := insert(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,$2,'ASSET','BANK','SAVINGS') RETURNING id`, a.household, "Savings "+extra)
	expense := func(at string, amount int64, typ, purpose string) {
		if purpose == "" {
			purpose = "GENERAL"
		}
		if _, err := a.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,purpose,status,amount,transaction_at,confirmed_at,created_by_user_id,related_wealth_account_id) VALUES($1,$2,$3,'CONFIRMED',$4,($5::timestamp AT TIME ZONE 'Asia/Jakarta'),now(),$6,NULLIF($7,'')::uuid)`, a.household, typ, purpose, amount, at, a.user, map[bool]string{true: acct}[typ == "TRANSFER"]); err != nil {
			panic(err)
		}
	}
	expense("2026-09-02 12:00", 3000000, "EXPENSE", "GENERAL")
	expense("2026-09-03 12:00", 1000000, "EXPENSE", "GENERAL")
	expense("2026-09-04 12:00", 500000, "REFUND", "GENERAL")
	expense("2026-09-05 12:00", 700000, "TRANSFER", "SAVINGS_TRANSFER")
	expense("2026-08-15 12:00", 9999999, "EXPENSE", "GENERAL")
	if _, err := a.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,created_by_user_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',123456,('2026-09-06'::date::timestamp AT TIME ZONE 'Asia/Jakarta'),$2)`, a.otherHH, a.user); err != nil {
		return err
	}
	a.selfEvent = insert(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,('2026-09-09'::date::timestamp AT TIME ZONE 'Asia/Jakarta'),decode(md5($2::text),'hex'),'RECEIVED') RETURNING id`, a.household, "self-"+extra)
	for _, st := range []string{"RECEIVED", "PROCESSING", "FAILED"} {
		_ = insert(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,('2026-09-09'::date::timestamp AT TIME ZONE 'Asia/Jakarta'),decode(md5($2::text),'hex'),$3) RETURNING id`, a.household, ("other-"+st+"-"+extra), st)
	}
	a.seeded = true
	return nil
}
