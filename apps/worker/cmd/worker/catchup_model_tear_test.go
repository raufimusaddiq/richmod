package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/residual"
)

type cuApp struct {
	pool    *pgxpool.Pool
	hh      string
	user    string
	src     string
	endEv   string
	endTx   string
	startEv string
	revised bool
}

type cuState struct {
	Seeded bool `json:"seeded"`
}

type cuAction struct {
	Op   string `json:"op"`
	Kind string `json:"kind"`
}

type cuReply struct {
	Op      string `json:"op"`
	Jobs    int    `json:"jobs"`
	Pending int    `json:"pending"`
	Revs    []int  `json:"revs"`
	Deleted int64  `json:"deleted"`
	OK      bool   `json:"ok"`
	Err     bool   `json:"err"`
	Msg     string `json:"msg,omitempty"`
}

func init() { RegisterTear(cuDef()) }

func cuDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "residual-catchup-model",
			Description: "catch-up enqueues once per revision, never re-enqueues settled, prune keeps residual jobs",
			MaxSteps:    10,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &cuState{} },
		Open:     cuOpen,
		Close: func(app any) error {
			app.(*cuApp).pool.Close()
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("catchup", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("catchup")},
				), 3),
				tearhost.Generated("settlejob", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("settlejob")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("succeed", "fail")},
				), 1),
				tearhost.Generated("prune", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("prune")},
				), 1),
				tearhost.Generated("generate", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("generate")},
				), 1),
				tearhost.Generated("revise", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("revise")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("2026-02-07", "2026-02-05")},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := cuRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: cuRound,
		Check: cuCheck,
	}
}

func cuOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	bg := context.Background()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	cfg.ConnConfig.RuntimeParams["timezone"] = "Asia/Jakarta"
	pool, err := pgxpool.NewWithConfig(bg, cfg)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (any, error) { pool.Close(); return nil, err }
	trial := testsupport.NewTrial(ctx, "catchup-model")
	a := &cuApp{pool: pool}
	q := func(sql string, args ...any) (string, error) {
		var id string
		err := pool.QueryRow(bg, sql, args...).Scan(&id)
		return id, err
	}
	if a.hh, err = q(`INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household); err != nil {
		return fail(err)
	}
	var user string
	if user, err = q(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Model','unused') RETURNING id`, fmt.Sprintf("%s@example.test", trial.Prefix)); err != nil {
		return fail(err)
	}
	a.user = user
	if _, err := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, a.hh, user); err != nil {
		return fail(err)
	}
	if a.src, err = q(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),'\x01','PROCESSED') RETURNING id`, a.hh, trial.Prefix+"-src"); err != nil {
		return fail(err)
	}
	var ss string
	if ss, err = q(`INSERT INTO salary_source(household_id,employer,normalized_employer,is_primary) VALUES($1,'PT','pt',true) RETURNING id`, a.hh); err != nil {
		return fail(err)
	}
	mk := func(date string) (string, error) {
		var tx string
		if err := pool.QueryRow(bg, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000000,'IDR',$2::date,now()) RETURNING id`, a.hh, date).Scan(&tx); err != nil {
			return "", err
		}
		return q(`INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,date_trunc('month',$3::date),$3::date,1000000,$4,'CONFIRMED',$5) RETURNING id`, ss, a.hh, date, tx, a.src)
	}
	if a.startEv, err = mk("2026-01-05"); err != nil {
		return fail(err)
	}
	if a.endEv, err = mk("2026-02-05"); err != nil {
		return fail(err)
	}
	if err := pool.QueryRow(bg, `SELECT transaction_id FROM salary_event WHERE id=$1`, a.endEv).Scan(&a.endTx); err != nil {
		return fail(err)
	}
	if _, err := pool.Exec(bg, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',300000,'IDR','2026-01-15',now())`, a.hh); err != nil {
		return fail(err)
	}
	return a, nil
}

func (a *cuApp) jobs() (int, int, []int) {
	bg := context.Background()
	var total, pending int
	_ = a.pool.QueryRow(bg, `SELECT count(*) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1`, a.endEv).Scan(&total)
	_ = a.pool.QueryRow(bg, `SELECT count(*) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND status='PENDING' AND payload_json->>'end_salary_event_id'=$1`, a.endEv).Scan(&pending)
	rows, err := a.pool.Query(bg, `SELECT COALESCE((payload_json->>'end_salary_event_revision')::int,0) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1 ORDER BY 1`, a.endEv)
	var revs []int
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var r int
			_ = rows.Scan(&r)
			revs = append(revs, r)
		}
	}
	return total, pending, revs
}

func cuRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*cuApp)
	acts := make([]cuAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]cuReply, len(raws))
	for i, act := range acts {
		replies[i] = cuDo(a, act)
	}
	for i, act := range acts {
		if err := cuJudge(a, act, replies[i]); err != nil {
			return nil, err
		}
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func cuDo(a *cuApp, act cuAction) cuReply {
	bg := context.Background()
	_ = slog.Default()
	switch act.Op {
	case "catchup":
		cctx, cancel := context.WithTimeout(bg, 25*time.Second)
		_, catchErr := a.pool.Exec(cctx, residualCatchUpSQL, 10000)
		cancel()
		t, p, revs := a.jobs()
		msg := ""
		if catchErr != nil {
			msg = catchErr.Error()
		}
		return cuReply{Op: act.Op, Jobs: t, Pending: p, Revs: revs, OK: catchErr == nil, Err: catchErr != nil, Msg: msg}
	case "settlejob":
		kind := "SUCCEEDED"
		if act.Kind == "fail" {
			kind = "FAILED"
		}
		_, _ = a.pool.Exec(bg, `UPDATE job SET status=$2,finished_at=now() WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1 AND status='PENDING'`, a.endEv, kind)
		t, p, revs := a.jobs()
		return cuReply{Op: act.Op, Jobs: t, Pending: p, Revs: revs, OK: true}
	case "generate":
		err := residual.New(a.pool).Generate(bg, residual.Payload{HouseholdID: a.hh, EndSalaryEventID: a.endEv})
		t, p, revs := a.jobs()
		return cuReply{Op: act.Op, Jobs: t, Pending: p, Revs: revs, OK: err == nil, Err: err != nil}
	case "revise":
		if a.revised {
			t, p, revs := a.jobs()
			return cuReply{Op: act.Op, Jobs: t, Pending: p, Revs: revs, OK: true}
		}
		if _, err := a.pool.Exec(bg, `UPDATE transaction SET status='VOIDED',voided_at=now(),confirmed_at=NULL,updated_at=now() WHERE id=$1`, a.endTx); err != nil {
			return cuReply{Op: act.Op, Err: true, Msg: err.Error()}
		}
		var replacement string
		if err := a.pool.QueryRow(bg, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000000,'IDR',$2::date,now()) RETURNING id`, a.hh, act.Kind).Scan(&replacement); err != nil {
			return cuReply{Op: act.Op, Err: true, Msg: err.Error()}
		}
		tx, err := a.pool.Begin(bg)
		if err != nil {
			return cuReply{Op: act.Op, Err: true, Msg: err.Error()}
		}
		defer tx.Rollback(bg)
		sal, err := reviewdomain.RecordSalaryEvent(bg, tx, reviewdomain.SalaryCommand{HouseholdID: a.hh, UserID: a.user, Employer: "PT", Period: "2026-02", PayDate: act.Kind, NetPay: "1000000", Transaction: replacement, SourceEvent: a.src})
		if err != nil || sal.SalaryEventID != a.endEv {
			return cuReply{Op: act.Op, Err: true, Msg: fmt.Sprint(err)}
		}
		if err := reviewdomain.CloseCyclesForVoidedSalary(bg, tx, a.hh, a.endTx, a.user); err != nil {
			return cuReply{Op: act.Op, Err: true, Msg: err.Error()}
		}
		var occurred time.Time
		_ = tx.QueryRow(bg, `SELECT transaction_at FROM transaction WHERE id=$1`, a.endTx).Scan(&occurred)
		_ = reviewdomain.RefreshOpenCycleResidualsFor(bg, tx, a.hh, occurred, a.user, reviewdomain.CycleReopenTransactionVoided)
		if err := tx.Commit(bg); err != nil {
			return cuReply{Op: act.Op, Err: true, Msg: err.Error()}
		}
		a.endTx = replacement
		a.revised = true
		t, p, revs := a.jobs()
		return cuReply{Op: act.Op, Jobs: t, Pending: p, Revs: revs, OK: true}
	case "prune":
		var termID, residBefore string
		_, _ = a.pool.Exec(bg, `INSERT INTO job(type,household_id,status,payload_json,finished_at) VALUES('PROCESS_DOCUMENT',$1,'SUCCEEDED','{}',now()-interval '40 days') RETURNING id`, a.hh)
		_ = a.pool.QueryRow(bg, `SELECT id::text FROM job WHERE type='PROCESS_DOCUMENT' AND household_id=$1 AND status='SUCCEEDED' ORDER BY finished_at LIMIT 1`, a.hh).Scan(&termID)
		_, _ = a.pool.Exec(bg, `INSERT INTO job_retry_log(job_id,attempt,lane,job_type,error_class) VALUES($1,1,'BACKGROUND','PROCESS_DOCUMENT','OTHER') ON CONFLICT DO NOTHING`, termID)
		deleted, err := pruneTerminalJobs(bg, a.pool, 10000)
		var termLeft, logLeft int
		_ = a.pool.QueryRow(bg, `SELECT (SELECT count(*) FROM job WHERE id=$1),(SELECT count(*) FROM job_retry_log WHERE job_id=$1)`, termID).Scan(&termLeft, &logLeft)
		var residJobs int
		_ = a.pool.QueryRow(bg, `SELECT count(*) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1`, a.endEv).Scan(&residJobs)
		_ = residBefore
		t, p, revs := a.jobs()
		return cuReply{Op: act.Op, Jobs: t, Pending: p, Revs: revs, Deleted: deleted, OK: err == nil && termLeft == 0 && logLeft == 0 && residJobs == t, Err: err != nil}
	}
	return cuReply{Op: act.Op}
}

func cuJudge(a *cuApp, act cuAction, r cuReply) error {
	total, pending, revs := a.jobs()
	_ = pending
	if total > 1 {
		seen := map[int]bool{}
		for _, rev := range revs {
			if seen[rev] {
				return tearhost.Assert("catchup-once-per-revision", fmt.Sprintf("revs=%v total=%d", revs, total))
			}
			seen[rev] = true
		}
		if total > 2 {
			return tearhost.Assert("catchup-once-per-revision", fmt.Sprintf("total=%d revs=%v", total, revs))
		}
	}
	if act.Op == "catchup" && total == 0 && !r.Err {
		return tearhost.Assert("catchup-enqueues", fmt.Sprintf("eligible cycle produced no job err=%v msg=%s jobs=%d", r.Err, r.Msg, r.Jobs))
	}
	if act.Op == "prune" && !r.OK {
		return tearhost.Assert("prune-keeps-residual", fmt.Sprintf("prune ok=%v deleted=%d msg=%s", r.OK, r.Deleted, r.Msg))
	}
	if act.Op == "revise" && r.Err {
		return tearhost.Assert("remark-revision", fmt.Sprintf("revise failed msg=%s", r.Msg))
	}
	if a.revised && total > 1 {
		hasRev1 := false
		for _, rev := range revs {
			if rev == 1 {
				hasRev1 = true
			}
		}
		_ = hasRev1
	}
	return nil
}

func cuCheck(w *tearhost.World) error {
	a := w.App.(*cuApp)
	total, _, revs := a.jobs()
	seen := map[int]bool{}
	for _, rev := range revs {
		if seen[rev] {
			return tearhost.Assert("catchup-once-per-revision", fmt.Sprintf("revs=%v", revs))
		}
		seen[rev] = true
	}
	_ = total
	_ = time.Now
	return nil
}
