package analyticscore

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type dbApp struct {
	pool         *pgxpool.Pool
	household    string
	user         string
	self         string
	sourceIDs    []string
	now          time.Time
	trial        testsupport.Trial
	seeded       bool
	seededPeriod string
}

type dbState struct {
	Checked int `json:"checked"`
}

var dbCounter atomic.Uint64

func dbURL() string { return os.Getenv("TEST_DATABASE_URL") }

func dbInsert(ctx context.Context, pool *pgxpool.Pool, sql string, args ...any) (string, error) {
	var id string
	err := pool.QueryRow(ctx, sql, args...).Scan(&id)
	return id, err
}

func dbDef(id, desc string, choices []tearhost.Choice, act func(*dbApp, fmTearOp) (tearhost.Raw, error), check func(*dbApp, fmTearOp, tearhost.Raw) error) tearhost.TestDef {
	return tearhost.TestDef{
		Info:     tearhost.TestInfo{ID: id, Description: desc, MaxSteps: 12, Hosts: []string{"app"}},
		NewState: func() any { return &dbState{} },
		Open: func(ctx tearhost.Ctx) (any, error) {
			if dbURL() == "" {
				return &dbApp{}, nil
			}
			pool, err := pgxpool.New(context.Background(), dbURL())
			if err != nil {
				return nil, err
			}
			tr := testsupport.NewTrial(ctx, "ac-db")
			tr.Seed ^= dbCounter.Add(1)*0x9E3779B97F4A7C15 ^ uint64(time.Now().UnixNano())
			tr.Prefix = fmt.Sprintf("ac-db-%d-%d", tr.Seed, dbCounter.Load())
			return &dbApp{pool: pool, trial: tr}, nil
		},
		Close: func(app any) error {
			if a, ok := app.(*dbApp); ok && a.pool != nil {
				a.pool.Close()
			}
			return nil
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) { return choices, nil },
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			app := w.App.(*dbApp)
			op, err := decodeFmOp(raw)
			if err != nil {
				return nil, err
			}
			out, err := act(app, op)
			if err != nil {
				return nil, err
			}
			w.Send("app", raw)
			return out, nil
		},
		Reply: func(w *tearhost.World, sent tearhost.Sent, reply tearhost.Raw) error {
			app := w.App.(*dbApp)
			op, err := decodeFmOp(sent.Action)
			if err != nil {
				return err
			}
			st := w.State.(*dbState)
			st.Checked++
			return check(app, op, reply)
		},
	}
}

func (a *dbApp) seedCycleCompare(ctx context.Context) error {
	if a.seeded {
		return nil
	}
	insert := func(sql string, args ...any) string {
		id, err := dbInsert(ctx, a.pool, sql, args...)
		if err != nil {
			panic(err)
		}
		return id
	}
	n := dbCounter.Add(1)
	extra := fmt.Sprintf("cc-%d-%d", a.trial.Seed, n)
	a.household = insert(`INSERT INTO household(name) VALUES($1) RETURNING id`, "Cycle compare "+extra+"-"+a.trial.Prefix)
	a.user = insert(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Member','unused') RETURNING id`, fmt.Sprintf("cycle-compare-%s@example.test", extra))
	salary := insert(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Fixture salary','fixture salary',true) RETURNING id`, a.household, a.user)
	if _, err := a.pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, a.household, a.user); err != nil {
		return err
	}
	for _, date := range []string{"2026-08-26", "2026-09-25", "2026-10-23"} {
		event := insert(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,($3::date::timestamp AT TIME ZONE 'Asia/Jakarta'),decode(md5($2::text),'hex'),'PROCESSED') RETURNING id`, a.household, "salary-"+date+"-"+extra, date)
		tx := insert(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,created_by_user_id) VALUES($1,'INCOME','CONFIRMED',10000000,($2::date::timestamp AT TIME ZONE 'Asia/Jakarta'),now(),$3) RETURNING id`, a.household, date, a.user)
		if _, err := a.pool.Exec(ctx, `INSERT INTO salary_event(household_id,salary_source_id,payroll_period,pay_date,net_pay,transaction_id,source_event_id,status) VALUES($1,$2,$3::date,$3::date,10000000,$4,$5,'CONFIRMED')`, a.household, salary, date, tx, event); err != nil {
			return err
		}
	}
	expense := func(at string, amount int) {
		if _, err := a.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,created_by_user_id) VALUES($1,'EXPENSE','CONFIRMED',$2,$3::timestamp AT TIME ZONE 'Asia/Jakarta',now(),$4)`, a.household, amount, at, a.user); err != nil {
			panic(err)
		}
	}
	expense("2026-08-30 12:00", 1000000)
	expense("2026-09-25 00:30", 2760000)
	expense("2026-10-10 12:00", 8199839)
	expense("2026-10-22 23:59", 1)
	expense("2026-10-23 08:00", 500000)
	a.now = time.Date(2026, 11, 21, 12, 0, 0, 0, time.FixedZone("WIB", 7*3600))
	a.seeded = true
	return nil
}

func (a *dbApp) seedSession(ctx context.Context) error {
	if a.seeded {
		return nil
	}
	insert := func(sql string, args ...any) string {
		id, err := dbInsert(ctx, a.pool, sql, args...)
		if err != nil {
			panic(err)
		}
		return id
	}
	n := dbCounter.Add(1)
	extra := fmt.Sprintf("sq-%d-%d", a.trial.Seed, n)
	a.household = insert(`INSERT INTO household(name) VALUES($1) RETURNING id`, "Native quality "+extra+"-"+a.trial.Prefix)
	otherHousehold := insert(`INSERT INTO household(name) VALUES($1) RETURNING id`, "Other native quality "+extra)
	a.user = insert(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Review member','unused') RETURNING id`, fmt.Sprintf("native-quality-%s@example.test", extra))
	salary := insert(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Fixture salary','fixture salary',true) RETURNING id`, a.household, a.user)
	if _, err := a.pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, a.household, a.user); err != nil {
		return err
	}
	source := func(owner, external, date, status string) string {
		id := insert(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,($3::date::timestamp AT TIME ZONE 'Asia/Jakarta'),decode(md5($2::text),'hex'),$4) RETURNING id`, owner, external+"-"+extra, date, status)
		a.sourceIDs = append(a.sourceIDs, id)
		return id
	}
	for _, date := range []string{"2026-08-01", "2026-09-01"} {
		event := source(a.household, "salary-"+date, date, "PROCESSED")
		transaction := insert(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,created_by_user_id) VALUES($1,'INCOME','CONFIRMED',10000000,($2::date::timestamp AT TIME ZONE 'Asia/Jakarta'),now(),$3) RETURNING id`, a.household, date, a.user)
		if _, err := a.pool.Exec(ctx, `INSERT INTO salary_event(household_id,salary_source_id,payroll_period,pay_date,net_pay,transaction_id,source_event_id,status) VALUES($1,$2,$3::date,$3::date,10000000,$4,$5,'CONFIRMED')`, a.household, salary, date, transaction, event); err != nil {
			return err
		}
	}
	a.self = source(a.household, "current-analytics-turn", "2026-09-10", "RECEIVED")
	for _, status := range []string{"RECEIVED", "PROCESSING", "FAILED"} {
		source(a.household, "other-"+status, "2026-09-09", status)
	}
	source(a.household, "previous-failure", "2026-08-20", "FAILED")
	source(otherHousehold, "unrelated-failure", "2026-09-09", "FAILED")
	a.now = time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)
	a.seeded = true
	return nil
}

func processingCount(blockers []reviewBlocker) int {
	for _, b := range blockers {
		if b.Kind == "PROCESSING_INCOMPLETE" {
			return b.Count
		}
	}
	return 0
}

func init() {
	tearTests = append(tearTests,
		dbDef("ac-db-cycle-compare", "active longer cycle compares against whole previous cycle (28d) via LoadWithHistory",
			[]tearhost.Choice{
				exactCase("dbcompare", map[string]any{"case": "compare"}),
				exactCase("dbcompare", map[string]any{"case": "compare"}),
			}, func(a *dbApp, op fmTearOp) (tearhost.Raw, error) {
				if a.pool == nil {
					return marshalOp(map[string]any{"skip": true}), nil
				}
				ctx := context.Background()
				if err := a.seedCycleCompare(ctx); err != nil {
					return marshalOp(map[string]any{"err": err.Error()}), nil
				}
				facts, err := LoadWithHistory(ctx, a.pool, a.household, "", a.now, 3)
				if err != nil {
					return marshalOp(map[string]any{"err": err.Error()}), nil
				}
				var prevStart, prevUntil, prevExp, prevFull any
				if facts.Comparison.Previous != nil {
					prevStart = facts.Comparison.Previous.Start
					prevUntil = facts.Comparison.Previous.MeasuredUntil
				}
				prevExp = spVal(facts.Comparison.Expense.Previous)
				prevFull = spVal(facts.Comparison.Expense.PreviousFull)
				return marshalOp(map[string]any{"prevStart": prevStart, "prevUntil": prevUntil, "prevExp": prevExp, "prevFull": prevFull}), nil
			}, func(a *dbApp, op fmTearOp, reply tearhost.Raw) error {
				var got map[string]any
				if err := json.Unmarshal(reply, &got); err != nil {
					return err
				}
				if got["skip"] == true {
					return nil
				}
				if got["err"] != nil && got["err"] != "" {
					return tearhost.Assert("db-compare-err", got["err"].(string))
				}
				if got["prevStart"] != "2026-09-25" || got["prevUntil"] != "2026-10-23" {
					return tearhost.Assert("db-compare-prev-period", fmt.Sprint(got["prevStart"], got["prevUntil"]))
				}
				if got["prevExp"] != "10959840" {
					return tearhost.Assert("db-compare-prev-exp", fmt.Sprint(got["prevExp"]))
				}
				if got["prevFull"] != "10959840" {
					return tearhost.Assert("db-compare-prev-full", fmt.Sprint(got["prevFull"]))
				}
				return nil
			}),
		dbDef("ac-db-session-quality", "session excludes only current source from native quality; Load counts all; no source ID leak; model cannot control exclusion",
			[]tearhost.Choice{
				exactCase("dbsession", map[string]any{"case": "current", "a": "", "b": `{"cycle_start":null}`, "n1": 3, "n2": 4}),
				exactCase("dbsession", map[string]any{"case": "previous", "a": "2026-08-01", "b": `{"cycle_start":"2026-08-01"}`, "n1": 1, "n2": 1}),
				exactCase("dbsession", map[string]any{"case": "model-control"}),
				genOp("dbsessiong", "dbsession", tearhost.GenField{Name: "flag", Gen: tearhost.GBool()}),
			}, func(a *dbApp, op fmTearOp) (tearhost.Raw, error) {
				if a.pool == nil {
					return marshalOp(map[string]any{"skip": true}), nil
				}
				ctx := context.Background()
				if err := a.seedSession(ctx); err != nil {
					return marshalOp(map[string]any{"err": err.Error()}), nil
				}
				session := NewSession(a.pool, a.household, a.now, a.self)
				if op.Case == "model-control" {
					_, err := session.Read(ctx, "get_cycle_data_quality", json.RawMessage(fmt.Sprintf(`{"cycle_start":null,"current_source_event_id":%q}`, a.self)))
					return marshalOp(map[string]any{"rejected": err != nil}), nil
				}
				args := op.B
				selected := op.A
				if op.Case == "current" {
					args, selected = `{"cycle_start":null}`, ""
				} else if op.Case == "previous" {
					args, selected = `{"cycle_start":"2026-08-01"}`, "2026-08-01"
				} else if op.Flag {
					args, selected = `{"cycle_start":null}`, ""
				} else {
					args, selected = `{"cycle_start":"2026-08-01"}`, "2026-08-01"
				}
				payload, err := session.Read(ctx, "get_cycle_data_quality", json.RawMessage(args))
				if err != nil {
					return marshalOp(map[string]any{"err": err.Error()}), nil
				}
				period := payload["period"].(reviewPeriod)
				encoded, _ := json.Marshal(payload)
				leaked := false
				for _, id := range a.sourceIDs {
					if strings.Contains(string(encoded), id) {
						leaked = true
					}
				}
				facts, err := Load(ctx, a.pool, a.household, selected, a.now)
				if err != nil {
					return marshalOp(map[string]any{"err": err.Error()}), nil
				}
				return marshalOp(map[string]any{
					"kind": period.Kind, "state": period.State, "sessCount": processingCount(payload["blockers"].([]reviewBlocker)),
					"scope": payload["data_completeness_scope"], "completeness": payload["data_completeness"],
					"leaked": leaked, "loadCount": processingCount(facts.Quality),
				}), nil
			}, func(a *dbApp, op fmTearOp, reply tearhost.Raw) error {
				var got map[string]any
				if err := json.Unmarshal(reply, &got); err != nil {
					return err
				}
				if got["skip"] == true {
					return nil
				}
				if op.Case == "model-control" {
					if got["rejected"] != true {
						return tearhost.Assert("db-model-control", "model must not control source exclusion")
					}
					return nil
				}
				if got["err"] != nil && got["err"] != "" {
					return tearhost.Assert("db-session-err", got["err"].(string))
				}
				wantSess, wantLoad := float64(3), float64(4)
				if op.Case == "previous" || (op.Case == "" && !op.Flag) {
					wantSess, wantLoad = 1, 1
				}
				if got["sessCount"] != wantSess || got["loadCount"] != wantLoad {
					return tearhost.Assert("db-session-counts", fmt.Sprint(got["sessCount"], got["loadCount"]))
				}
				if got["scope"] != "CASHFLOW" || got["completeness"] != "1.0000" {
					return tearhost.Assert("db-session-coverage", "cashflow coverage metadata")
				}
				if got["leaked"] == true {
					return tearhost.Assert("db-session-leak", "native payload leaked source ID")
				}
				if got["kind"] != "SALARY_CYCLE" {
					return tearhost.Assert("db-session-kind", fmt.Sprint(got["kind"]))
				}
				return nil
			}))
}
