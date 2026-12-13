package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/residual"
)

type cuApp struct {
	pool       *pgxpool.Pool
	hh         string
	user       string
	src        string
	endEv      string
	endTx      string
	startEv    string
	revised    bool
	revisedPre bool
	others     []string
	mu         sync.Mutex
	revisedEnd string
	remarkSeen bool
	remarkPre  bool
}

func (a *cuApp) catchUp(hh string) error {
	cctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	return catchUpResidualReviewsFor(cctx, a.pool, 10000, hh)
}

func (a *cuApp) cleanup() {
	a.mu.Lock()
	others := append([]string(nil), a.others...)
	a.mu.Unlock()
	for _, hh := range append([]string{a.hh}, others...) {
		if hh == "" {
			continue
		}
		bg := context.Background()
		for _, q := range []string{
			`DELETE FROM review_request_recipient WHERE review_request_id IN (SELECT id FROM review_request WHERE household_id=$1)`,
			`DELETE FROM review_request WHERE household_id=$1`,
			`DELETE FROM review_item WHERE household_id=$1`,
			`DELETE FROM cycle_residual_case WHERE household_id=$1`,
			`DELETE FROM audit_log WHERE household_id=$1`,
			`DELETE FROM job_retry_log WHERE job_id IN (SELECT id FROM job WHERE household_id=$1)`,
			`DELETE FROM job WHERE household_id=$1`,
			`DELETE FROM salary_event WHERE household_id=$1`,
			`DELETE FROM transaction WHERE household_id=$1`,
			`DELETE FROM salary_source WHERE household_id=$1`,
			`DELETE FROM source_event WHERE household_id=$1`,
			`DELETE FROM household_member WHERE household_id=$1`,
			`DELETE FROM household WHERE id=$1`,
		} {
			_, _ = a.pool.Exec(bg, q, hh)
		}
	}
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
	Delta   int    `json:"delta"`
	OK      bool   `json:"ok"`
	Err     bool   `json:"err"`
	Msg     string `json:"msg,omitempty"`
	Open    int    `json:"open"`
	End     string `json:"end,omitempty"`
	Legacy  bool   `json:"legacy"`
	Cases   int    `json:"cases"`
	Run     bool   `json:"run"`
	ErrMsg  string `json:"err_msg,omitempty"`
}

func init() { RegisterTear(cuDef()) }

func cuDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "residual-catchup-model",
			Description: "catch-up enqueues once per revision, never re-enqueues settled, prune keeps residual jobs, the global branch sweeps every household",
			MaxSteps:    10,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &cuState{} },
		Open:     cuOpen,
		Close: func(app any) error {
			a := app.(*cuApp)
			a.cleanup()
			a.pool.Close()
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
				tearhost.Generated("global", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("global")},
				), 2),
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
				tearhost.Generated("otherseed", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("otherseed")},
				), 1),
				tearhost.Generated("legacyjob", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("legacyjob")},
				), 1),
				tearhost.Generated("revise", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("revise")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("2026-02-07", "2026-02-05")},
				), 1),
				tearhost.Generated("remark", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("remark")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("open-pending", "resolved-none", "resolved-current", "resolved-superseded")},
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
	a.mu.Lock()
	a.revisedPre = a.revised
	a.remarkPre = a.remarkSeen
	a.mu.Unlock()
	acts := make([]cuAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]cuReply, len(raws))
	var wg sync.WaitGroup
	for i, act := range acts {
		wg.Add(1)
		go func(i int, act cuAction) {
			defer wg.Done()
			replies[i] = cuDo(a, act)
		}(i, act)
	}
	wg.Wait()
	for i, act := range acts {
		if err := cuJudge(a, act, replies[i], acts); err != nil {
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
		catchErr := a.catchUp(a.hh)
		t, p, revs := a.jobs()
		msg := ""
		if catchErr != nil {
			msg = catchErr.Error()
		}
		return cuReply{Op: act.Op, Jobs: t, Pending: p, Revs: revs, OK: catchErr == nil, Err: catchErr != nil, Msg: msg}
	case "global":
		pre, _, _ := a.jobs()
		cctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		err1 := catchUpResidualReviewsFor(cctx, a.pool, 1, "")
		err2 := catchUpResidualReviewsFor(cctx, a.pool, 1, "")
		post, _, revs := a.jobs()
		msg := ""
		if err1 != nil {
			msg = err1.Error()
		} else if err2 != nil {
			msg = err2.Error()
		}
		return cuReply{Op: act.Op, Jobs: post, Delta: post - pre, Revs: revs, OK: err1 == nil && err2 == nil, Err: err1 != nil || err2 != nil, Msg: msg}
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
		a.mu.Lock()
		if a.revised {
			a.mu.Unlock()
			t, p, revs := a.jobs()
			return cuReply{Op: act.Op, Jobs: t, Pending: p, Revs: revs, OK: true}
		}
		defer a.mu.Unlock()
		a.revised = true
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
		a.revisedEnd = act.Kind
		t, p, revs := a.jobs()
		return cuReply{Op: act.Op, Jobs: t, Pending: p, Revs: revs, OK: true, End: a.caseEnd()}
	case "otherseed":
		var ohh string
		stamp := time.Now().UnixNano()
		if err := a.pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("Other %d", stamp)).Scan(&ohh); err != nil {
			return cuReply{Op: act.Op, Err: true, Msg: err.Error()}
		}
		a.mu.Lock()
		a.others = append(a.others, ohh)
		a.mu.Unlock()
		var oss string
		if err := a.pool.QueryRow(bg, `INSERT INTO salary_source(household_id,employer,normalized_employer,is_primary) VALUES($1,'PT','pt',true) RETURNING id`, ohh).Scan(&oss); err != nil {
			return cuReply{Op: act.Op, Err: true, Msg: err.Error()}
		}
		var osrc string
		if err := a.pool.QueryRow(bg, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),'\x01','PROCESSED') RETURNING id`, ohh, fmt.Sprintf("other-%d", stamp)).Scan(&osrc); err != nil {
			return cuReply{Op: act.Op, Err: true, Msg: err.Error()}
		}
		var oev string
		for _, d := range []string{"2026-01-05", "2026-02-05"} {
			var txid string
			if err := a.pool.QueryRow(bg, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000000,'IDR',$2::date,now()) RETURNING id`, ohh, d).Scan(&txid); err != nil {
				return cuReply{Op: act.Op, Err: true, Msg: err.Error()}
			}
			if err := a.pool.QueryRow(bg, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,date_trunc('month',$3::date),$3::date,1000000,$4,'CONFIRMED',$5) RETURNING id`, oss, ohh, d, txid, osrc).Scan(&oev); err != nil {
				return cuReply{Op: act.Op, Err: true, Msg: err.Error()}
			}
		}
		var settled int
		if err := a.pool.QueryRow(bg, `INSERT INTO job(type,household_id,status,payload_json,max_attempts,finished_at) VALUES('GENERATE_CYCLE_RESIDUAL_REVIEW',$1,'SUCCEEDED',jsonb_build_object('household_id',$1::uuid,'end_salary_event_id',$2::uuid),5,now()) RETURNING 1`, ohh, oev).Scan(&settled); err != nil {
			return cuReply{Op: act.Op, Err: true, Msg: err.Error()}
		}
		catchErr := a.catchUp(ohh)
		if catchErr2 := a.catchUp(a.hh); catchErr == nil {
			catchErr = catchErr2
		}
		t, p, revs := a.jobs()
		var ownJobs int
		_ = a.pool.QueryRow(bg, `SELECT count(*) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1`, oev).Scan(&ownJobs)
		return cuReply{Op: act.Op, Jobs: t, Pending: p, Revs: revs, OK: catchErr == nil && ownJobs == 1, Err: catchErr != nil, Msg: fmt.Sprint(catchErr)}
	case "legacyjob":
		if cases, _ := a.cuCounts(); cases < 1 {
			t, p, revs := a.jobs()
			return cuReply{Op: act.Op, Jobs: t, Pending: p, Revs: revs, OK: true}
		}
		_, _ = a.pool.Exec(bg, `UPDATE job SET payload_json=payload_json-'end_salary_event_revision' WHERE id=(SELECT id FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1 ORDER BY created_at DESC LIMIT 1)`, a.endEv)
		catchErr := a.catchUp(a.hh)
		t, p, revs := a.jobs()
		return cuReply{Op: act.Op, Jobs: t, Pending: p, Revs: revs, OK: catchErr == nil, Err: catchErr != nil, Legacy: true}
	case "remark":
		return a.doRemark(bg, act)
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

func cuJudge(a *cuApp, act cuAction, r cuReply, acts []cuAction) error {
	if act.Op == "global" {
		if r.Err {
			return tearhost.Assert("catchup-global-no-error", fmt.Sprintf("msg=%s", r.Msg))
		}
		if r.Delta > 1 {
			return tearhost.Assert("catchup-global-idempotent", fmt.Sprintf("delta=%d jobs=%d", r.Delta, r.Jobs))
		}
	}
	if act.Op == "catchup" || act.Op == "prune" {
		for _, o := range acts {
			if o.Op == "revise" && act.Op == "catchup" {
				return nil
			}
			if o.Op == "catchup" && act.Op == "prune" {
				return nil
			}
			if o.Op == "revise" && act.Op == "prune" {
				return nil
			}
			if o.Op == "remark" && act.Op == "prune" {
				return nil
			}
		}
	}
	total, _, revs := a.jobs()
	seen := map[int]int{}
	for _, rev := range revs {
		seen[rev]++
	}
	zeroN := seen[0]
	if !a.revisedPre && !a.revised {
		if zeroN > 1 {
			return tearhost.Assert("catchup-once-per-revision", fmt.Sprintf("revs=%v total=%d", revs, total))
		}
	} else if a.revisedPre || a.revised {
		if zeroN > 2 {
			return tearhost.Assert("catchup-once-per-revision", fmt.Sprintf("revs=%v total=%d", revs, total))
		}
	}
	if total > 3 {
		return tearhost.Assert("catchup-once-per-revision", fmt.Sprintf("total=%d revs=%v", total, revs))
	}
	cases, openReviews := a.cuCounts()
	if act.Op == "catchup" && !r.Err {
		if cases == 0 {
			if total == 0 {
				return tearhost.Assert("catchup-enqueues", fmt.Sprintf("no case and no job err=%v msg=%s", r.Err, r.Msg))
			}
		} else if !a.revisedPre && !a.revised {
			if total == 0 {
				return nil
			}
			if total > 1 {
				return tearhost.Assert("catchup-once-per-revision", fmt.Sprintf("case rev0 total=%d revs=%v", total, revs))
			}
		}
		if (a.revisedPre || a.revised) && cases >= 1 {
			skip := a.remarkSeen
			for _, o := range acts {
				if o.Op == "remark" || o.Op == "legacyjob" {
					skip = true
				}
			}
			if !skip {
				cntHi := 0
				cnt0 := 0
				perRev := map[int]int{}
				for _, rev := range revs {
					perRev[rev]++
					if rev >= 1 {
						cntHi++
					}
					if rev == 0 {
						cnt0++
					}
				}
				dup := false
				for rev, c := range perRev {
					if c > 1 && (rev >= 1 || !a.remarkSeen) {
						dup = true
					}
				}
				if cntHi == 0 || cntHi > 2 || cnt0 > 2 || dup {
					return tearhost.Assert("remark-enqueues-revision-once", fmt.Sprintf("revised revs=%v total=%d cases=%d", revs, total, cases))
				}
			}
		}
	}
	if act.Op == "revise" && r.Err {
		return tearhost.Assert("remark-revision", fmt.Sprintf("revise failed msg=%s", r.Msg))
	}
	if act.Op == "generate" && cases >= 1 && openReviews > 1 {
		return tearhost.Assert("remark-reopens-one-review", fmt.Sprintf("open=%d cases=%d", openReviews, cases))
	}
	if act.Op == "otherseed" && !r.OK && !r.Err {
		return tearhost.Assert("other-household-not-blocked", fmt.Sprintf("msg=%s err=%v", r.Msg, r.Err))
	}
	if act.Op == "legacyjob" && r.Legacy && cases >= 1 && !r.Err {
		if !a.revisedPre && !a.revised && total > 1 {
			return tearhost.Assert("legacy-revision-zero", fmt.Sprintf("revs=%v total=%d want <=1", revs, total))
		}
		if seen[1] > 1 {
			return tearhost.Assert("legacy-revision-zero", fmt.Sprintf("revs=%v", revs))
		}
	}
	if act.Op == "legacyjob" && r.Err {
		return tearhost.Assert("legacy-revision-zero", fmt.Sprintf("msg=%s", r.Msg))
	}
	if act.Op == "remark" {
		if r.Err || !r.Run {
			return tearhost.Assert("remark-reopens-one-review", fmt.Sprintf("kind=%s err=%v run=%v msg=%s", act.Kind, r.Err, r.Run, r.ErrMsg))
		}
		want := 0
		switch act.Kind {
		case "open-pending", "resolved-none", "resolved-superseded":
			want = 1
		}
		if r.Open != want {
			return tearhost.Assert("remark-reopens-one-review", fmt.Sprintf("kind=%s open=%d want %d", act.Kind, r.Open, want))
		}
		if act.Kind == "resolved-superseded" || act.Kind == "resolved-none" {
			if r.End != "2026-02-07" {
				return tearhost.Assert("remark-window-end", fmt.Sprintf("kind=%s cycle_end=%s want 2026-02-07", act.Kind, r.End))
			}
		}
	}
	if act.Op == "generate" && cases >= 1 && a.revisedEnd != "" {
		if e := a.caseEnd(); e != "" && e != a.revisedEnd {
			return tearhost.Assert("remark-window-end", fmt.Sprintf("cycle_end=%s want %s", e, a.revisedEnd))
		}
	}
	if act.Op == "prune" && !r.OK {
		n := 0
		for _, o := range acts {
			if o.Op == "prune" {
				n++
			}
		}
		if n > 1 {
			return nil
		}
		for _, o := range acts {
			if o.Op != "prune" && o.Op != act.Op {
				return nil
			}
		}
		return tearhost.Assert("prune-keeps-residual", fmt.Sprintf("prune ok=%v deleted=%d msg=%s", r.OK, r.Deleted, r.Msg))
	}
	return nil
}

func (a *cuApp) cuCounts() (int, int) {
	bg := context.Background()
	var cases, open int
	_ = a.pool.QueryRow(bg, `SELECT count(*) FROM cycle_residual_case WHERE household_id=$1 AND end_salary_event_id=$2`, a.hh, a.endEv).Scan(&cases)
	_ = a.pool.QueryRow(bg, `SELECT count(*) FROM review_item ri JOIN cycle_residual_case c ON c.id=ri.cycle_residual_case_id WHERE c.household_id=$1 AND c.end_salary_event_id=$2 AND ri.status IN ('OPEN','PENDING_SEND')`, a.hh, a.endEv).Scan(&open)
	return cases, open
}

func (a *cuApp) caseEnd() string {
	var e string
	_ = a.pool.QueryRow(context.Background(), `SELECT cycle_end::text FROM cycle_residual_case WHERE household_id=$1 AND end_salary_event_id=$2 ORDER BY created_at DESC LIMIT 1`, a.hh, a.endEv).Scan(&e)
	return e
}

type cuSeed struct {
	hh, user, src, ss, startEv, endEv, endTx string
}

func (a *cuApp) seedRemarkCycle(bg context.Context) (cuSeed, error) {
	var s cuSeed
	stamp := time.Now().UnixNano()
	q := func(sql string, args ...any) (string, error) {
		var id string
		err := a.pool.QueryRow(bg, sql, args...).Scan(&id)
		return id, err
	}
	var err error
	if s.hh, err = q(`INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("Remark %d", stamp)); err != nil {
		return s, err
	}
	a.mu.Lock()
	a.others = append(a.others, s.hh)
	a.mu.Unlock()
	if s.user, err = q(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("remark-%d@example.test", stamp)); err != nil {
		return s, err
	}
	if _, err = a.pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, s.hh, s.user); err != nil {
		return s, err
	}
	if s.ss, err = q(`INSERT INTO salary_source(household_id,employer,normalized_employer,is_primary) VALUES($1,'PT Contoh','pt contoh',true) RETURNING id`, s.hh); err != nil {
		return s, err
	}
	mk := func(period, payDate string) (string, string, error) {
		if s.src == "" {
			if s.src, err = q(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),'\x01','PROCESSED') RETURNING id`, s.hh, fmt.Sprintf("remark-%d-%s", stamp, period)); err != nil {
				return "", "", err
			}
		}
		var tx string
		if tx, err = q(`INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000000,'IDR',$2::date,now()) RETURNING id`, s.hh, payDate); err != nil {
			return "", "", err
		}
		ev, e := q(`INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,date_trunc('month',$3::date),$3::date,1000000,$4,'CONFIRMED',$5) RETURNING id`, s.ss, s.hh, payDate, tx, s.src)
		return ev, tx, e
	}
	if s.startEv, _, err = mk("2026-01", "2026-01-05"); err != nil {
		return s, err
	}
	if s.endEv, s.endTx, err = mk("2026-02", "2026-02-05"); err != nil {
		return s, err
	}
	if _, err = a.pool.Exec(bg, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',300000,'IDR','2026-01-15',now())`, s.hh); err != nil {
		return s, err
	}
	return s, nil
}

func (a *cuApp) catchUpAndRun(bg context.Context, s cuSeed) error {
	if err := a.catchUp(s.hh); err != nil {
		return err
	}
	var pending int
	if err := a.pool.QueryRow(bg, `SELECT count(*) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND status='PENDING' AND payload_json->>'end_salary_event_id'=$1`, s.endEv).Scan(&pending); err != nil {
		return err
	}
	if pending == 0 {
		return nil
	}
	if _, err := a.pool.Exec(bg, `UPDATE job SET status='RUNNING' WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND status='PENDING' AND payload_json->>'end_salary_event_id'=$1`, s.endEv); err != nil {
		return err
	}
	if err := residual.New(a.pool).Generate(bg, residual.Payload{HouseholdID: s.hh, EndSalaryEventID: s.endEv}); err != nil {
		return err
	}
	_, err := a.pool.Exec(bg, `UPDATE job SET status='SUCCEEDED',finished_at=now() WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND status='RUNNING' AND payload_json->>'end_salary_event_id'=$1`, s.endEv)
	return err
}

func (a *cuApp) reviseSeed(bg context.Context, s cuSeed, payDate string) error {
	if _, err := a.pool.Exec(bg, `UPDATE transaction SET status='VOIDED',voided_at=now(),confirmed_at=NULL,updated_at=now() WHERE id=$1`, s.endTx); err != nil {
		return err
	}
	var replacement string
	if err := a.pool.QueryRow(bg, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000000,'IDR',$2::date,now()) RETURNING id`, s.hh, payDate).Scan(&replacement); err != nil {
		return err
	}
	tx, err := a.pool.Begin(bg)
	if err != nil {
		return err
	}
	defer tx.Rollback(bg)
	sal, err := reviewdomain.RecordSalaryEvent(bg, tx, reviewdomain.SalaryCommand{HouseholdID: s.hh, UserID: s.user, Employer: "PT Contoh", Period: "2026-02", PayDate: payDate, NetPay: "1000000", Transaction: replacement, SourceEvent: s.src})
	if err != nil {
		return err
	}
	if sal.SalaryEventID != s.endEv || sal.SalaryEventRevision != 1 {
		return fmt.Errorf("repointed revision %d want 1", sal.SalaryEventRevision)
	}
	return tx.Commit(bg)
}

func (s *cuSeed) openReviews(a *cuApp) int {
	var n int
	_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM review_item ri JOIN cycle_residual_case c ON c.id=ri.cycle_residual_case_id WHERE c.household_id=$1 AND c.end_salary_event_id=$2 AND ri.status IN ('OPEN','PENDING_SEND')`, s.hh, s.endEv).Scan(&n)
	return n
}

func (s *cuSeed) caseWindow(a *cuApp) (string, string, int) {
	var start, end string
	var cases int
	_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM cycle_residual_case WHERE household_id=$1 AND end_salary_event_id=$2`, s.hh, s.endEv).Scan(&cases)
	if cases == 0 {
		return "", "", 0
	}
	_ = a.pool.QueryRow(context.Background(), `SELECT cycle_start::text,cycle_end::text FROM cycle_residual_case WHERE household_id=$1 AND end_salary_event_id=$2 ORDER BY created_at DESC LIMIT 1`, s.hh, s.endEv).Scan(&start, &end)
	return start, end, cases
}

func (a *cuApp) doRemark(bg context.Context, act cuAction) cuReply {
	s, err := a.seedRemarkCycle(bg)
	if err != nil {
		return cuReply{Op: act.Op, Err: true, ErrMsg: err.Error(), Msg: err.Error()}
	}
	if err := a.catchUpAndRun(bg, s); err != nil {
		return cuReply{Op: act.Op, Err: true, ErrMsg: err.Error(), Msg: err.Error()}
	}
	superseded := act.Kind == "resolved-superseded" || act.Kind == "resolved-none"
	switch act.Kind {
	case "resolved-none":
		if _, e := a.pool.Exec(bg, `DELETE FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1`, s.endEv); e != nil {
			return cuReply{Op: act.Op, Err: true, ErrMsg: e.Error(), Msg: e.Error()}
		}
	case "open-pending":
		if _, e := a.pool.Exec(bg, `UPDATE job SET status='PENDING',finished_at=NULL WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1`, s.endEv); e != nil {
			return cuReply{Op: act.Op, Err: true, ErrMsg: e.Error(), Msg: e.Error()}
		}
	default:
		if _, e := a.pool.Exec(bg, `UPDATE job SET status='SUCCEEDED',finished_at=now() WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1`, s.endEv); e != nil {
			return cuReply{Op: act.Op, Err: true, ErrMsg: e.Error(), Msg: e.Error()}
		}
	}
	if act.Kind == "resolved-none" || act.Kind == "resolved-current" || act.Kind == "resolved-superseded" {
		if _, e := a.pool.Exec(bg, `UPDATE review_item SET status='RESOLVED',resolved_at=now(),resolution_action='NO_LONGER_APPLICABLE' WHERE cycle_residual_case_id IN (SELECT id FROM cycle_residual_case WHERE household_id=$1 AND end_salary_event_id=$2) AND status IN ('OPEN','PENDING_SEND')`, s.hh, s.endEv); e != nil {
			return cuReply{Op: act.Op, Err: true, ErrMsg: e.Error(), Msg: e.Error()}
		}
	}
	if superseded {
		if e := a.reviseSeed(bg, s, "2026-02-07"); e != nil {
			return cuReply{Op: act.Op, Err: true, ErrMsg: e.Error(), Msg: e.Error()}
		}
	}
	if err := a.catchUpAndRun(bg, s); err != nil {
		return cuReply{Op: act.Op, Err: true, ErrMsg: err.Error(), Msg: err.Error()}
	}
	a.mu.Lock()
	a.remarkSeen = true
	a.mu.Unlock()
	_, end, cases := s.caseWindow(a)
	return cuReply{Op: act.Op, OK: true, Open: s.openReviews(a), End: end, Cases: cases, Run: true}
}

func (a *cuApp) revOne(bg context.Context) {
	if _, err := a.pool.Exec(bg, `UPDATE transaction SET status='VOIDED',voided_at=now(),confirmed_at=NULL,updated_at=now() WHERE id=$1`, a.endTx); err != nil {
		return
	}
	var replacement string
	if err := a.pool.QueryRow(bg, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000000,'IDR','2026-02-07'::date,now()) RETURNING id`, a.hh).Scan(&replacement); err != nil {
		return
	}
	tx, err := a.pool.Begin(bg)
	if err != nil {
		return
	}
	defer tx.Rollback(bg)
	if _, err := reviewdomain.RecordSalaryEvent(bg, tx, reviewdomain.SalaryCommand{HouseholdID: a.hh, UserID: a.user, Employer: "PT", Period: "2026-02", PayDate: "2026-02-07", NetPay: "1000000", Transaction: replacement, SourceEvent: a.src}); err != nil {
		return
	}
	if err := tx.Commit(bg); err != nil {
		return
	}
	a.endTx = replacement
	a.revised = true
	a.revisedEnd = "2026-02-07"
}

func (a *cuApp) runPendingResidualSeed() {
	bg := context.Background()
	if err := a.catchUp(a.hh); err != nil {
		return
	}
	var pn int
	_ = a.pool.QueryRow(bg, `SELECT count(*) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND status='PENDING' AND payload_json->>'end_salary_event_id'=$1`, a.endEv).Scan(&pn)
	if pn == 0 {
		return
	}
	_, _ = a.pool.Exec(bg, `UPDATE job SET status='RUNNING' WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND status='PENDING' AND payload_json->>'end_salary_event_id'=$1`, a.endEv)
	_ = residual.New(a.pool).Generate(bg, residual.Payload{HouseholdID: a.hh, EndSalaryEventID: a.endEv})
	_, _ = a.pool.Exec(bg, `UPDATE job SET status='SUCCEEDED',finished_at=now() WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND status='RUNNING' AND payload_json->>'end_salary_event_id'=$1`, a.endEv)
}

func cuCheck(w *tearhost.World) error {
	a := w.App.(*cuApp)
	_, _, revs := a.jobs()
	seen := map[int]int{}
	for _, rev := range revs {
		seen[rev]++
	}
	if seen[1] > 1 || seen[0] > 2 {
		return tearhost.Assert("catchup-once-per-revision", fmt.Sprintf("revs=%v", revs))
	}
	return nil
}
