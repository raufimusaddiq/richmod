package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type qmApp struct {
	pool *pgxpool.Pool
	q    *Queue
}

type qmState struct {
	Seeded   bool                  `json:"seeded"`
	Jobs     map[string]qmJobInfo  `json:"jobs"`
	Claimed  map[string]bool       `json:"claimed"`
	Terminal map[string]string     `json:"terminal"`
	Hooks    map[string]int        `json:"hooks"`
	Order    []string              `json:"order"`
}

type qmJobInfo struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Lane      string `json:"lane"`
	Household string `json:"household"`
	Serial    bool   `json:"serial"`
}

type qmAction struct {
	Op     string `json:"op"`
	Job    int    `json:"job"`
	Worker int    `json:"worker"`
	Kind   string `json:"kind"`
	Sub    string `json:"sub"`
	Hook   string `json:"hook"`
}

type qmReply struct {
	Op       string `json:"op"`
	ID       string `json:"id,omitempty"`
	Status   string `json:"status,omitempty"`
	LockedBy string `json:"locked_by,omitempty"`
	Attempts int    `json:"attempts,omitempty"`
	Found    bool   `json:"found,omitempty"`
	HookRuns int    `json:"hook_runs,omitempty"`
}

func init() { RegisterTear(qmDef()) }

func qmDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "queue-model",
			Description: "concurrent claims never double-claim or lose jobs; only lock holder settles; terminal absorbs; attempts bounded; serialized chat per household; hook exactly once on final failure",
			MaxSteps:    14,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any {
			return &qmState{Jobs: map[string]qmJobInfo{}, Claimed: map[string]bool{}, Terminal: map[string]string{}, Hooks: map[string]int{}}
		},
		Open: qmOpen,
		Close: func(app any) error {
			if a, ok := app.(*qmApp); ok && a.pool != nil {
				a.pool.Close()
			}
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b
		},
		Choices: qmChoices,
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := qmRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: qmRound,
		Check: qmCheck,
	}
}

func qmOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	bg := context.Background()
	admin, err := pgxpool.New(bg, url)
	if err != nil {
		return nil, err
	}
	schema := fmt.Sprintf("qm_%d_%d", ctx.Seed, time.Now().UnixNano())
	if _, err := admin.Exec(bg, `CREATE SCHEMA `+schema); err != nil {
		admin.Close()
		return nil, err
	}
	if _, err := admin.Exec(bg, `CREATE TABLE `+schema+`.job (LIKE public.job INCLUDING DEFAULTS)`); err != nil {
		admin.Close()
		return nil, err
	}
	if _, err := admin.Exec(bg, `CREATE TABLE `+schema+`.job_retry_log (LIKE public.job_retry_log INCLUDING DEFAULTS)`); err != nil {
		admin.Close()
		return nil, err
	}
	go func() {
		time.Sleep(24 * time.Hour)
	}()
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		admin.Close()
		return nil, err
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	config.MaxConns = 12
	pool, err := pgxpool.NewWithConfig(bg, config)
	if err != nil {
		admin.Close()
		return nil, err
	}
	_ = admin
	return &qmApp{pool: pool, q: New(pool)}, nil
}

func qmWorkerName(n int) string { return fmt.Sprintf("w%d", n%3) }

func qmSeedJobs(w *tearhost.World, st *qmState) error {
	if st.Seeded {
		return nil
	}
	st.Seeded = true
	a := w.App.(*qmApp)
	bg := context.Background()
	now := time.Now()
	base := now.Add(-time.Hour)
	type spec struct {
		id, typ, lane, hh string
		serial            bool
		max               int
		ageMin            int
	}
	specs := []spec{
		{"10000000-0000-4000-8000-000000000001", "PROCESS_DOCUMENT", "BACKGROUND", "", false, 2, 30},
		{"10000000-0000-4000-8000-000000000002", "PROCESS_TELEGRAM_TEXT", "DEFAULT", "00000000-0000-4000-8000-0000000000a1", true, 3, 25},
		{"10000000-0000-4000-8000-000000000003", "PROCESS_TELEGRAM_TEXT", "DEFAULT", "00000000-0000-4000-8000-0000000000a1", true, 3, 20},
		{"10000000-0000-4000-8000-000000000004", "PROCESS_TELEGRAM_TEXT", "DEFAULT", "00000000-0000-4000-8000-0000000000b1", true, 3, 15},
		{"10000000-0000-4000-8000-000000000005", "GENERATE_CYCLE_RESIDUAL_REVIEW", "DETERMINISTIC", "", false, 2, 10},
		{"10000000-0000-4000-8000-000000000006", "PROCESS_TELEGRAM_CARD_ANSWER", "INTERACTIVE", "00000000-0000-4000-8000-0000000000a1", true, 3, 5},
	}
	for _, s := range specs {
		var hh any
		if s.hh != "" {
			hh = s.hh
		}
		created := base.Add(time.Duration(s.ageMin) * time.Minute)
		if _, err := a.pool.Exec(bg, `INSERT INTO job(id,type,lane,household_id,status,payload_json,attempts,max_attempts,run_after,created_at) VALUES($1,$2,$3,$4,'PENDING','{}',0,$5,$6,$7)`, s.id, s.typ, s.lane, hh, s.max, now.Add(-time.Minute), created); err != nil {
			return err
		}
		st.Jobs[s.id] = qmJobInfo{ID: s.id, Type: s.typ, Lane: s.lane, Household: s.hh, Serial: s.serial}
		st.Order = append(st.Order, s.id)
	}
	return nil
}

func qmChoices(w *tearhost.World) ([]tearhost.Choice, error) {
	st := w.State.(*qmState)
	_ = qmSeedJobs(w, st)
	n := len(st.Order)
	if n == 0 {
		return nil, fmt.Errorf("no jobs seeded")
	}
	choices := []tearhost.Choice{
		tearhost.Generated("claim", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("claim")},
			tearhost.GenField{Name: "worker", Gen: tearhost.GInt(0, 2)},
			tearhost.GenField{Name: "sub", Gen: tearhost.GElement("BACKGROUND", "DEFAULT", "DETERMINISTIC", "INTERACTIVE")},
		), 4),
		tearhost.Generated("settle", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("settle")},
			tearhost.GenField{Name: "job", Gen: tearhost.GInt(0, int64(n - 1))},
			tearhost.GenField{Name: "worker", Gen: tearhost.GInt(0, 2)},
			tearhost.GenField{Name: "kind", Gen: tearhost.GElement("succeed", "fail", "defer", "release", "permfail")},
			tearhost.GenField{Name: "hook", Gen: tearhost.GElement("none", "ok", "err")},
		), 4),
		tearhost.Generated("expire", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("expire")},
			tearhost.GenField{Name: "job", Gen: tearhost.GInt(0, int64(n - 1))},
		), 1),
		tearhost.Generated("renew", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("renew")},
			tearhost.GenField{Name: "job", Gen: tearhost.GInt(0, int64(n - 1))},
			tearhost.GenField{Name: "worker", Gen: tearhost.GInt(0, 2)},
		), 1),
		tearhost.Generated("makedue", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("makedue")},
			tearhost.GenField{Name: "job", Gen: tearhost.GInt(0, int64(n - 1))},
		), 1),
		tearhost.Generated("claimall", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("claimall")},
			tearhost.GenField{Name: "worker", Gen: tearhost.GInt(0, 2)},
			tearhost.GenField{Name: "sub", Gen: tearhost.GElement("BACKGROUND", "DEFAULT", "DETERMINISTIC", "INTERACTIVE")},
		), 2),
	}
	return choices, nil
}

func qmRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*qmApp)
	st := w.State.(*qmState)
	if err := qmSeedJobs(w, st); err != nil {
		return nil, err
	}
	acts := make([]qmAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	pre := map[string]qmSnap{}
	for _, id := range st.Order {
		var s string
		var owner string
		var att int
		if err := a.pool.QueryRow(context.Background(), `SELECT status,COALESCE(locked_by,''),attempts FROM job WHERE id=$1`, id).Scan(&s, &owner, &att); err == nil {
			pre[id] = qmSnap{Status: s, Owner: owner, Attempts: att}
		}
	}
	replies := make([]qmReply, len(raws))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = qmDo(a, st, acts[i])
		}(i)
	}
	wg.Wait()
	if err := qmJudgeStale(a, st, acts, replies, pre); err != nil {
		return nil, err
	}
	for i, r := range replies {
		act := acts[i]
		_ = act
		if r.Op == "claim" && r.Found {
			if st.Claimed[r.ID] {
			}
			st.Claimed[r.ID] = true
		}
	}
	if err := qmJudgeRound(a, st, acts, replies); err != nil {
		return nil, err
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func qmJobAt(st *qmState, idx int) (qmJobInfo, bool) {
	if idx < 0 || idx >= len(st.Order) {
		return qmJobInfo{}, false
	}
	return st.Jobs[st.Order[idx]], true
}

func qmDo(a *qmApp, st *qmState, act qmAction) qmReply {
	bg := context.Background()
	switch act.Op {
	case "claim":
		job, found, err := a.q.Claim(bg, qmWorkerName(act.Worker), act.Sub)
		if err != nil || !found {
			return qmReply{Op: act.Op, Found: false}
		}
		return qmReply{Op: act.Op, ID: job.ID, Found: true, LockedBy: job.LockedBy, Attempts: job.Attempts}
	case "claimall":
		seen := map[string]bool{}
		last := ""
		for k := 0; k < 20; k++ {
			job, found, err := a.q.Claim(bg, qmWorkerName(act.Worker), act.Sub)
			if err != nil || !found {
				break
			}
			if seen[job.ID] {
				return qmReply{Op: act.Op, ID: job.ID, Found: true, LockedBy: "double-claim-same-worker"}
			}
			seen[job.ID] = true
			last = job.ID
		}
		return qmReply{Op: act.Op, ID: last, Found: last != ""}
	case "settle":
		info, ok := qmJobAt(st, act.Job)
		if !ok {
			return qmReply{Op: act.Op}
		}
		worker := qmWorkerName(act.Worker)
		hookRuns := 0
		var hook func(context.Context, pgx.Tx) error
		if act.Hook == "ok" {
			hook = func(context.Context, pgx.Tx) error { hookRuns++; return nil }
		} else if act.Hook == "err" {
			hook = func(context.Context, pgx.Tx) error { hookRuns++; return errors.New("hook boom") }
		}
		var cerr error
		switch act.Kind {
		case "succeed":
			job := Job{ID: info.ID, Type: info.Type, LockedBy: worker}
			cerr = a.q.Succeed(bg, job)
		case "fail":
			job := Job{ID: info.ID, Type: info.Type, LockedBy: worker}
			var attempts, maxA int
			_ = a.pool.QueryRow(bg, `SELECT attempts,max_attempts FROM job WHERE id=$1`, info.ID).Scan(&attempts, &maxA)
			job.Attempts, job.MaxAttempts = attempts, maxA
			cerr = a.q.FailWithHook(bg, job, errors.New("model failure"), hook)
		case "permfail":
			job := Job{ID: info.ID, Type: info.Type, LockedBy: worker}
			var attempts, maxA int
			_ = a.pool.QueryRow(bg, `SELECT attempts,max_attempts FROM job WHERE id=$1`, info.ID).Scan(&attempts, &maxA)
			job.Attempts, job.MaxAttempts = attempts, maxA
			cerr = a.q.FailWithHook(bg, job, Permanent(errors.New("permanent model failure")), hook)
		case "defer":
			job := Job{ID: info.ID, Type: info.Type, LockedBy: worker}
			var d int
			_ = a.pool.QueryRow(bg, `SELECT deferrals FROM job WHERE id=$1`, info.ID).Scan(&d)
			job.Deferrals = d
			cerr = a.q.Defer(bg, job, errors.New("gateway unavailable"))
		case "release":
			job := Job{ID: info.ID, Type: info.Type, LockedBy: worker}
			cerr = a.q.Release(bg, job)
		}
		_ = cerr
		status := ""
		_ = a.pool.QueryRow(bg, `SELECT status FROM job WHERE id=$1`, info.ID).Scan(&status)
		return qmReply{Op: act.Op, ID: info.ID, Status: status, HookRuns: hookRuns, LockedBy: worker}
	case "expire":
		info, ok := qmJobAt(st, act.Job)
		if !ok {
			return qmReply{Op: act.Op}
		}
		_, _ = a.pool.Exec(bg, `UPDATE job SET locked_at=now()-interval '10 minutes' WHERE id=$1 AND status='RUNNING'`, info.ID)
		return qmReply{Op: act.Op, ID: info.ID}
	case "renew":
		info, ok := qmJobAt(st, act.Job)
		if !ok {
			return qmReply{Op: act.Op}
		}
		worker := qmWorkerName(act.Worker)
		_, _ = a.pool.Exec(bg, `UPDATE job SET locked_at=now() WHERE id=$1 AND status='RUNNING' AND locked_by=$2`, info.ID, worker)
		return qmReply{Op: act.Op, ID: info.ID, LockedBy: worker}
	case "makedue":
		info, ok := qmJobAt(st, act.Job)
		if !ok {
			return qmReply{Op: act.Op}
		}
		_, _ = a.pool.Exec(bg, `UPDATE job SET run_after=now()-interval '1 second' WHERE id=$1 AND status='PENDING'`, info.ID)
		return qmReply{Op: act.Op, ID: info.ID}
	}
	return qmReply{Op: act.Op}
}

type qmSnap struct {
	Status   string
	Owner    string
	Attempts int
}

func qmJudgeStale(a *qmApp, st *qmState, acts []qmAction, replies []qmReply, pre map[string]qmSnap) error {
	for i, act := range acts {
		if act.Op != "settle" {
			continue
		}
		info, ok := qmJobAt(st, act.Job)
		if !ok {
			continue
		}
		snap, had := pre[info.ID]
		if !had || snap.Status != "RUNNING" {
			continue
		}
		worker := qmWorkerName(act.Worker)
		if worker == snap.Owner {
			continue
		}
		confounded := false
		for j, other := range acts {
			if j == i {
				continue
			}
			oi, ok2 := qmJobAt(st, other.Job)
			_ = oi
			_ = ok2
			if other.Op == "claim" || other.Op == "claimall" || other.Op == "expire" {
				confounded = true
			}
			if other.Op == "settle" {
				if oj, ok3 := qmJobAt(st, other.Job); ok3 && oj.ID == info.ID && qmWorkerName(other.Worker) == snap.Owner {
					confounded = true
				}
			}
		}
		if confounded {
			continue
		}
		var status, owner string
		var att int
		_ = a.pool.QueryRow(context.Background(), `SELECT status,COALESCE(locked_by,''),attempts FROM job WHERE id=$1`, info.ID).Scan(&status, &owner, &att)
		if status != snap.Status || owner != snap.Owner || att != snap.Attempts {
			return tearhost.Assert("stale-worker-settles-nothing", fmt.Sprintf("%s pre=%s/%s/%d post=%s/%s/%d staleWorker=%s kind=%s", info.ID, snap.Status, snap.Owner, snap.Attempts, status, owner, att, worker, act.Kind))
		}
	}
	return nil
}

func qmJudgeRound(a *qmApp, st *qmState, acts []qmAction, replies []qmReply) error {
	bg := context.Background()
	claimedThisRound := map[string]string{}
	for i, r := range replies {
		act := acts[i]
		if (act.Op == "claim" || act.Op == "claimall") && r.Found && r.ID != "" {
			if prev, dup := claimedThisRound[r.ID]; dup {
				return tearhost.Assert("no-double-claim", fmt.Sprintf("job %s claimed twice in one round by %s and %s (%v)", r.ID, prev, r.LockedBy, act))
			}
			claimedThisRound[r.ID] = r.LockedBy
			if r.LockedBy == "double-claim-same-worker" {
				return tearhost.Assert("no-double-claim", fmt.Sprintf("same worker claimed %s twice in claimall", r.ID))
			}
		}
	}
	for _, id := range st.Order {
		var status, lockedBy string
		var attempts, maxA, deferrals int
		if err := a.pool.QueryRow(bg, `SELECT status,attempts,max_attempts,deferrals,COALESCE(locked_by,'') FROM job WHERE id=$1`, id).Scan(&status, &attempts, &maxA, &deferrals, &lockedBy); err != nil {
			continue
		}
		info := st.Jobs[id]
		if status == "PENDING" && lockedBy != "" {
			return tearhost.Assert("pending-unlocked", fmt.Sprintf("%s PENDING but locked_by=%s", id, lockedBy))
		}
		if status == "RUNNING" && lockedBy == "" {
			return tearhost.Assert("running-owned", fmt.Sprintf("%s RUNNING without owner", id))
		}
		if (status == "SUCCEEDED" || status == "FAILED") && lockedBy != "" {
			return tearhost.Assert("terminal-unlocked", fmt.Sprintf("%s %s but locked_by=%s", id, status, lockedBy))
		}
		if attempts < 0 || deferrals < 0 {
			return tearhost.Assert("attempts-nonnegative", fmt.Sprintf("%s attempts=%d deferrals=%d", id, attempts, deferrals))
		}
		if status == "PENDING" && attempts > maxA {
			return tearhost.Assert("attempts-bounded-pending", fmt.Sprintf("%s PENDING attempts=%d > max=%d", id, attempts, maxA))
		}
		if prev, ok := st.Terminal[id]; ok && prev != status {
			return tearhost.Assert("terminal-absorbing", fmt.Sprintf("%s was %s now %s", id, prev, status))
		}
		if status == "SUCCEEDED" || status == "FAILED" {
			st.Terminal[id] = status
		}
		_ = info
		var logCount int
		_ = a.pool.QueryRow(bg, `SELECT count(*) FROM job_retry_log WHERE job_id=$1`, id).Scan(&logCount)
		if logCount > maxA+2 {
			return tearhost.Assert("retry-log-bounded", fmt.Sprintf("%s retry logs=%d attempts=%d max=%d", id, logCount, attempts, maxA))
		}
	}
	for i, r := range replies {
		act := acts[i]
		if act.Op == "settle" && (act.Kind == "fail" || act.Kind == "permfail") && r.HookRuns > 1 {
			return tearhost.Assert("hook-once", fmt.Sprintf("%s hook ran %d times in one settle", r.ID, r.HookRuns))
		}
		if act.Op == "settle" && r.HookRuns > 0 {
			st.Hooks[r.ID]++
			if st.Hooks[r.ID] > 1 {
				var status string
				_ = a.pool.QueryRow(bg, `SELECT status FROM job WHERE id=$1`, r.ID).Scan(&status)
				if status == "FAILED" {
					return tearhost.Assert("hook-once", fmt.Sprintf("%s final hook ran %d times (status FAILED)", r.ID, st.Hooks[r.ID]))
				}
			}
		}
	}
	seenSerial := map[string]string{}
	for _, id := range st.Order {
		info := st.Jobs[id]
		if !info.Serial || info.Household == "" {
			continue
		}
		var status, lockedBy string
		if err := a.pool.QueryRow(bg, `SELECT status,COALESCE(locked_by,'') FROM job WHERE id=$1`, id).Scan(&status, &lockedBy); err != nil {
			continue
		}
		if status != "RUNNING" {
			continue
		}
		if prev, dup := seenSerial[info.Household]; dup {
			return tearhost.Assert("serialized-per-household", fmt.Sprintf("household %s has two RUNNING serialized jobs %s and %s", info.Household, prev, id))
		}
		seenSerial[info.Household] = id
	}
	return nil
}

func qmCheck(w *tearhost.World) error {
	a := w.App.(*qmApp)
	st := w.State.(*qmState)
	bg := context.Background()
	for _, id := range st.Order {
		var status string
		var attempts, maxA int
		if err := a.pool.QueryRow(bg, `SELECT status,attempts,max_attempts FROM job WHERE id=$1`, id).Scan(&status, &attempts, &maxA); err != nil {
			return tearhost.Assert("job-exists", fmt.Sprintf("%s missing: %v", id, err))
		}
		if attempts > maxA+1 {
			return tearhost.Assert("attempts-bounded", fmt.Sprintf("%s attempts=%d max=%d status=%s", id, attempts, maxA, status))
		}
		if prev, ok := st.Terminal[id]; ok && (status == "SUCCEEDED" || status == "FAILED") && prev != status {
			return tearhost.Assert("terminal-absorbing", fmt.Sprintf("%s %s -> %s", id, prev, status))
		}
	}
	return nil
}
