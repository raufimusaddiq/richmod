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
	pool   *pgxpool.Pool
	admin  *pgxpool.Pool
	schema string
	q      *Queue
}

type qmState struct {
	Seeded   bool                 `json:"seeded"`
	Jobs     map[string]qmJobInfo `json:"jobs"`
	Claimed  map[string]bool      `json:"claimed"`
	Terminal map[string]string    `json:"terminal"`
	Hooks    map[string]int       `json:"hooks"`
	Order    []string             `json:"order"`
	Prev     map[string]qmSnap    `json:"prev,omitempty"`
	Fair     qmFair               `json:"fair"`
	mu       sync.Mutex
}

type qmFair struct {
	Lane   string            `json:"lane,omitempty"`
	Cohort map[string]string `json:"cohort,omitempty"`
	Expect string            `json:"expect,omitempty"`
	Ready  bool              `json:"ready,omitempty"`
	Seq    int               `json:"seq,omitempty"`
}

type qmJobInfo struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Lane      string `json:"lane"`
	Household string `json:"household"`
	Serial    bool   `json:"serial"`
}

type qmAction struct {
	Op      string `json:"op"`
	Job     int    `json:"job"`
	Worker  int    `json:"worker"`
	Kind    string `json:"kind"`
	Sub     string `json:"sub"`
	Hook    string `json:"hook"`
	Variant string `json:"variant,omitempty"`
}

type qmReply struct {
	Op       string   `json:"op"`
	ID       string   `json:"id,omitempty"`
	Status   string   `json:"status,omitempty"`
	LockedBy string   `json:"locked_by,omitempty"`
	Attempts int      `json:"attempts,omitempty"`
	Found    bool     `json:"found,omitempty"`
	HookRuns int      `json:"hook_runs,omitempty"`
	Claims   []string `json:"claims,omitempty"`
	First    string   `json:"first,omitempty"`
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
			a, ok := app.(*qmApp)
			if !ok {
				return nil
			}
			if a.pool != nil {
				a.pool.Close()
			}
			if a.admin != nil {
				_, _ = a.admin.Exec(context.Background(), `DROP SCHEMA `+a.schema+` CASCADE`)
				a.admin.Close()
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
	leaseRenewal = 20 * time.Millisecond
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
	if _, err := admin.Exec(bg, `CREATE TABLE `+schema+`.job (LIKE public.job INCLUDING ALL)`); err != nil {
		admin.Close()
		return nil, err
	}
	if _, err := admin.Exec(bg, `CREATE TABLE `+schema+`.job_retry_log (LIKE public.job_retry_log INCLUDING ALL)`); err != nil {
		admin.Close()
		return nil, err
	}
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
	return &qmApp{pool: pool, admin: admin, schema: schema, q: New(pool)}, nil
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
		{"10000000-0000-4000-8000-000000000002", "PROCESS_TELEGRAM_TEXT", "DEFAULT", "00000000-0000-4000-8000-0000000000a1", true, 3, 5},
		{"10000000-0000-4000-8000-000000000003", "PROCESS_TELEGRAM_TEXT", "DEFAULT", "00000000-0000-4000-8000-0000000000a1", true, 3, 10},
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
		if _, err := a.pool.Exec(bg, `INSERT INTO job(id,type,lane,household_id,status,payload_json,attempts,max_attempts,run_after,created_at,started_at) VALUES($1,$2,$3,$4,'PENDING','{}',0,$5,$6,$7,$8)`, s.id, s.typ, s.lane, hh, s.max, now.Add(-time.Minute), created, func() any {
			if s.hh == "00000000-0000-4000-8000-0000000000a1" {
				return now.Add(-time.Minute)
			}
			return nil
		}()); err != nil {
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
			tearhost.GenField{Name: "job", Gen: tearhost.GInt(0, int64(n-1))},
			tearhost.GenField{Name: "worker", Gen: tearhost.GInt(0, 2)},
			tearhost.GenField{Name: "kind", Gen: tearhost.GElement("succeed", "fail", "defer", "release", "permfail")},
			tearhost.GenField{Name: "hook", Gen: tearhost.GElement("none", "ok", "err")},
		), 4),
		tearhost.Generated("expire", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("expire")},
			tearhost.GenField{Name: "job", Gen: tearhost.GInt(0, int64(n-1))},
		), 1),
		tearhost.Generated("renew", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("renews")},
			tearhost.GenField{Name: "job", Gen: tearhost.GInt(0, int64(n-1))},
			tearhost.GenField{Name: "worker", Gen: tearhost.GInt(0, 2)},
		), 1),
		tearhost.Generated("makedue", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("makedue")},
			tearhost.GenField{Name: "job", Gen: tearhost.GInt(0, int64(n-1))},
		), 1),
		tearhost.Generated("claimall", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("claimall")},
			tearhost.GenField{Name: "worker", Gen: tearhost.GInt(0, 2)},
			tearhost.GenField{Name: "sub", Gen: tearhost.GElement("BACKGROUND", "DEFAULT", "DETERMINISTIC", "INTERACTIVE")},
		), 2),
		tearhost.Generated("fairstate", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("fairstate")},
			tearhost.GenField{Name: "sub", Gen: tearhost.GElement("BACKGROUND", "DETERMINISTIC", "INTERACTIVE")},
			tearhost.GenField{Name: "variant", Gen: tearhost.GElement("started", "never")},
		), 2),
	}
	if st.Fair.Ready && st.Fair.Lane != "" {
		choices = append(choices, tearhost.Exact(qmAction{Op: "claim", Sub: st.Fair.Lane}, 8))
	}
	return choices, nil
}

func qmFairType(lane string) string {
	switch lane {
	case "BACKGROUND":
		return "PROCESS_DOCUMENT"
	case "DETERMINISTIC":
		return "GENERATE_CYCLE_RESIDUAL_REVIEW"
	default:
		return "SEND_TELEGRAM_MESSAGE"
	}
}

func qmFairSeed(a *qmApp, st *qmState, lane, variant string) error {
	bg := context.Background()
	st.mu.Lock()
	st.Fair.Seq++
	seq := st.Fair.Seq
	st.mu.Unlock()
	typ := qmFairType(lane)
	hotHouse, coldHouse := fmt.Sprintf("00000000-0000-4000-8000-%012d", 700000+seq*10), fmt.Sprintf("00000000-0000-4000-8000-%012d", 700000+seq*10+1)
	hotJob, coldJob := fmt.Sprintf("20000000-0000-4000-8000-%012d", 700000+seq*10), fmt.Sprintf("20000000-0000-4000-8000-%012d", 700000+seq*10+1)
	hotOld, coldOld := fmt.Sprintf("20000000-0000-4000-8000-%012d", 700000+seq*10+2), fmt.Sprintf("20000000-0000-4000-8000-%012d", 700000+seq*10+3)
	newHouse, newJob := fmt.Sprintf("00000000-0000-4000-8000-%012d", 700000+seq*10+4), fmt.Sprintf("20000000-0000-4000-8000-%012d", 700000+seq*10+4)
	now := qmDBNow(a)
	if _, err := a.pool.Exec(bg, `UPDATE job SET status='SUCCEEDED',locked_at=NULL,locked_by=NULL,finished_at=now(),updated_at=now() WHERE lane=$1 AND status IN ('PENDING','RUNNING')`, lane); err != nil {
		return err
	}
	hist := func(id, hh string, startedAgo time.Duration) error {
		_, err := a.pool.Exec(bg, `INSERT INTO job(id,type,lane,household_id,status,payload_json,attempts,max_attempts,run_after,created_at,started_at,finished_at) VALUES($1,$2,$3,$4,'SUCCEEDED','{}',1,3,$5,$5,$5,$6)`, id, typ, lane, hh, now.Add(-startedAgo), now.Add(-startedAgo).Add(time.Second))
		return err
	}
	if err := hist(hotOld, hotHouse, 3*time.Hour); err != nil {
		return err
	}
	if err := hist(coldOld, coldHouse, 2*time.Hour); err != nil {
		return err
	}
	old := func(id, hh string, runAgo, createdAgo time.Duration) error {
		_, err := a.pool.Exec(bg, `INSERT INTO job(id,type,lane,household_id,status,payload_json,attempts,max_attempts,run_after,created_at) VALUES($1,$2,$3,$4,'PENDING','{}',0,3,$5,$6)`, id, typ, lane, hh, now.Add(-runAgo), now.Add(-createdAgo))
		return err
	}
	if err := old(hotJob, hotHouse, time.Minute, 0); err != nil {
		return err
	}
	if err := old(coldJob, coldHouse, 2*time.Minute, time.Minute); err != nil {
		return err
	}
	cohort := map[string]string{hotHouse: hotJob, coldHouse: coldJob}
	expect := hotJob
	rows := []struct{ id, hh string }{{hotOld, hotHouse}, {coldOld, coldHouse}, {hotJob, hotHouse}, {coldJob, coldHouse}}
	if variant == "never" {
		if err := old(newJob, newHouse, 5*time.Second, 0); err != nil {
			return err
		}
		cohort[newHouse] = newJob
		expect = newJob
		rows = append(rows, struct{ id, hh string }{newJob, newHouse})
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, row := range rows {
		st.Jobs[row.id] = qmJobInfo{ID: row.id, Type: typ, Lane: lane, Household: row.hh}
		st.Order = append(st.Order, row.id)
	}
	st.Fair = qmFair{Lane: lane, Cohort: cohort, Expect: expect, Ready: true, Seq: seq}
	return nil
}

type qmSnap struct {
	Status    string
	Owner     string
	Attempts  int
	Deferrals int
	Max       int
	Created   time.Time
	RunAfter  time.Time
	LockedAt  time.Time
	StartedAt time.Time
	HasLock   bool
	HasStart  bool
}

func qmRow(a *qmApp, id string) (qmSnap, bool) {
	bg := context.Background()
	var s, owner string
	var att, def, mx int
	var created, runAfter time.Time
	var lockedAt, startedAt *time.Time
	if err := a.pool.QueryRow(bg, `SELECT status,COALESCE(locked_by,''),attempts,deferrals,max_attempts,created_at,run_after,locked_at,started_at FROM job WHERE id=$1`, id).Scan(&s, &owner, &att, &def, &mx, &created, &runAfter, &lockedAt, &startedAt); err != nil {
		return qmSnap{}, false
	}
	snap := qmSnap{Status: s, Owner: owner, Attempts: att, Deferrals: def, Max: mx, Created: created, RunAfter: runAfter}
	if lockedAt != nil {
		snap.LockedAt = *lockedAt
		snap.HasLock = true
	}
	if startedAt != nil {
		snap.StartedAt = *startedAt
		snap.HasStart = true
	}
	return snap, true
}

func qmSnapshot(a *qmApp, st *qmState) map[string]qmSnap {
	out := map[string]qmSnap{}
	for _, id := range st.Order {
		if snap, ok := qmRow(a, id); ok {
			out[id] = snap
		}
	}
	return out
}

func qmDBNow(a *qmApp) time.Time {
	var now time.Time
	_ = a.pool.QueryRow(context.Background(), `SELECT now()`).Scan(&now)
	return now
}

func qmJobAt(st *qmState, idx int) (qmJobInfo, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if idx < 0 || idx >= len(st.Order) {
		return qmJobInfo{}, false
	}
	return st.Jobs[st.Order[idx]], true
}

func qmTargetID(st *qmState, act qmAction) (string, bool) {
	if act.Op != "settle" && act.Op != "expire" && act.Op != "renews" && act.Op != "makedue" {
		return "", false
	}
	info, ok := qmJobAt(st, act.Job)
	if !ok {
		return "", false
	}
	return info.ID, true
}

type qmClaimEvent struct {
	Idx    int
	Worker string
	Op     string
}

func qmClaimEvents(acts []qmAction, replies []qmReply) map[string][]qmClaimEvent {
	out := map[string][]qmClaimEvent{}
	for i, act := range acts {
		r := replies[i]
		worker := qmWorkerName(act.Worker)
		switch act.Op {
		case "claim":
			if r.Found && r.ID != "" {
				out[r.ID] = append(out[r.ID], qmClaimEvent{Idx: i, Worker: worker, Op: act.Op})
			}
		case "claimall":
			for _, id := range r.Claims {
				if id != "" {
					out[id] = append(out[id], qmClaimEvent{Idx: i, Worker: worker, Op: act.Op})
				}
			}
			if len(r.Claims) == 0 && r.Found && r.ID != "" {
				out[r.ID] = append(out[r.ID], qmClaimEvent{Idx: i, Worker: worker, Op: act.Op})
			}
		}
	}
	return out
}

func qmDistinctWorkers(events []qmClaimEvent) []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range events {
		if !seen[e.Worker] {
			seen[e.Worker] = true
			out = append(out, e.Worker)
		}
	}
	return out
}

func qmEffOwner(base map[string]qmSnap, events map[string][]qmClaimEvent, id string) string {
	workers := qmDistinctWorkers(events[id])
	if len(workers) == 1 {
		return workers[0]
	}
	if len(workers) > 1 {
		return ""
	}
	if snap, ok := base[id]; ok {
		return snap.Owner
	}
	return ""
}

func qmRequeueInRound(acts []qmAction, st *qmState, id string, workers map[string]bool) bool {
	for _, act := range acts {
		tid, ok := qmTargetID(st, act)
		if !ok || tid != id {
			continue
		}
		if act.Op == "expire" {
			return true
		}
		if act.Op == "settle" && (act.Kind == "defer" || act.Kind == "release") {
			if workers == nil || workers[qmWorkerName(act.Worker)] {
				return true
			}
		}
	}
	return false
}

func qmLive(snap qmSnap, now time.Time) bool {
	return snap.Status == "RUNNING" && snap.HasLock && !snap.LockedAt.Before(now.Add(-5*time.Minute))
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
	base := st.Prev
	if len(base) != len(st.Order) {
		base = qmSnapshot(a, st)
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
	now := qmDBNow(a)
	events := qmClaimEvents(acts, replies)
	seeding := false
	for _, act := range acts {
		if act.Op == "fairstate" {
			seeding = true
		}
	}
	if !seeding {
		if err := qmJudgeClaims(a, st, acts, replies, base, events, now); err != nil {
			return nil, err
		}
		if err := qmJudgeSettles(a, st, acts, replies, base, events, now); err != nil {
			return nil, err
		}
		if err := qmJudgeRenews(a, st, acts, replies, base, events, now); err != nil {
			return nil, err
		}
		if err := qmJudgeFair(st, acts, replies, base, now); err != nil {
			return nil, err
		}
		if err := qmJudgeHooks(a, st, acts, replies); err != nil {
			return nil, err
		}
	}
	if err := qmJudgeTransitions(a, st, acts, replies, base, events); err != nil {
		return nil, err
	}
	for _, act := range acts {
		if act.Op == "claim" && act.Sub == st.Fair.Lane && st.Fair.Ready {
			st.Fair.Ready = false
		}
		if id, ok := qmTargetID(st, act); ok && st.Fair.Cohort != nil {
			for _, jobID := range st.Fair.Cohort {
				if jobID == id {
					st.Fair.Ready = false
				}
			}
		}
	}
	for id := range events {
		st.Claimed[id] = true
	}
	st.Prev = qmSnapshot(a, st)
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func qmJudgeClaims(a *qmApp, st *qmState, acts []qmAction, replies []qmReply, base map[string]qmSnap, events map[string][]qmClaimEvent, now time.Time) error {
	for i, act := range acts {
		r := replies[i]
		if act.Op != "claim" && act.Op != "claimall" {
			continue
		}
		claimedIDs := r.Claims
		if act.Op == "claim" && r.Found && r.ID != "" {
			claimedIDs = []string{r.ID}
		}
		for _, id := range claimedIDs {
			if info := st.Jobs[id]; info.Lane != act.Sub {
				return tearhost.Assert("claim-respects-lane", fmt.Sprintf("claimed %s lane=%s want %s", id, info.Lane, act.Sub))
			}
		}
	}
	for id, evs := range events {
		workers := qmDistinctWorkers(evs)
		workerSet := map[string]bool{}
		for _, wkr := range workers {
			workerSet[wkr] = true
		}
		distinctActs := map[int]bool{}
		for _, e := range evs {
			distinctActs[e.Idx] = true
		}
		sameActRepeat := false
		for _, e := range evs {
			count := 0
			for _, o := range evs {
				if o.Idx == e.Idx {
					count++
				}
			}
			if count > 1 {
				sameActRepeat = true
			}
		}
		if (len(distinctActs) > 1 || sameActRepeat) && !qmRequeueInRound(acts, st, id, workerSet) {
			return tearhost.Assert("no-double-claim", fmt.Sprintf("job %s claimed %d times in one round workers=%v", id, len(evs), workers))
		}
		snap, had := base[id]
		if !had || !qmLive(snap, now) {
			continue
		}
		for _, e := range evs {
			if e.Worker == snap.Owner {
				continue
			}
			interference := false
			for j, other := range acts {
				if j == e.Idx {
					continue
				}
				tid, ok := qmTargetID(st, other)
				if ok && tid == id && (other.Op == "settle" || other.Op == "expire") {
					interference = true
				}
			}
			if !interference {
				return tearhost.Assert("claim-respects-lane", fmt.Sprintf("claimed %s with live lease owner=%s claimant=%s", id, snap.Owner, e.Worker))
			}
		}
	}
	return nil
}

func qmJudgeSettles(a *qmApp, st *qmState, acts []qmAction, replies []qmReply, base map[string]qmSnap, events map[string][]qmClaimEvent, now time.Time) error {
	for i, act := range acts {
		if act.Op != "settle" {
			continue
		}
		info, ok := qmJobAt(st, act.Job)
		if !ok {
			continue
		}
		snap, had := base[info.ID]
		if !had || snap.Status != "RUNNING" {
			continue
		}
		worker := qmWorkerName(act.Worker)
		eff := qmEffOwner(base, events, info.ID)
		if eff == "" {
			continue
		}
		post, pok := qmRow(a, info.ID)
		if !pok {
			continue
		}
		onlySettle := true
		for j, other := range acts {
			if j == i || other.Op != "settle" {
				continue
			}
			if tid, tok := qmTargetID(st, other); tok && tid == info.ID {
				onlySettle = false
			}
		}
		if worker != eff {
			if onlySettle && post.Status != "RUNNING" {
				return tearhost.Assert("stale-worker-settles-nothing", fmt.Sprintf("%s pre=%s/%s post=%s/%s staleWorker=%s effOwner=%s kind=%s", info.ID, snap.Status, snap.Owner, post.Status, post.Owner, worker, eff, act.Kind))
			}
			continue
		}
		ownerClaimIdx := -1
		ownerClaimCount := 0
		for _, e := range events[info.ID] {
			if e.Worker == worker {
				ownerClaimIdx = e.Idx
				ownerClaimCount++
			}
		}
		confounded := false
		for j, other := range acts {
			if j == i {
				continue
			}
			if tid, tok := qmTargetID(st, other); tok && tid == info.ID && (other.Op == "settle" || other.Op == "expire" || other.Op == "makedue") {
				confounded = true
			}
			if (other.Op == "claim" || other.Op == "claimall") && j != ownerClaimIdx {
				for _, e := range events[info.ID] {
					if e.Idx == j {
						confounded = true
					}
				}
			}
		}
		if ownerClaimCount > 1 {
			confounded = true
		}
		if confounded {
			continue
		}
		baseline := snap.Attempts
		if ownerClaimCount == 1 {
			baseline = snap.Attempts + 1
		}
		r := replies[i]
		switch act.Kind {
		case "defer", "release":
			wantAtt := baseline - 1
			if wantAtt < 0 {
				wantAtt = 0
			}
			if post.Status != "PENDING" || post.Attempts != wantAtt {
				return tearhost.Assert("defer-release-return-attempt", fmt.Sprintf("%s kind=%s baselineAtt=%d post=%s/%d want PENDING/%d", info.ID, act.Kind, baseline, post.Status, post.Attempts, wantAtt))
			}
			if act.Kind == "defer" && post.Deferrals != snap.Deferrals+1 {
				return tearhost.Assert("defer-release-return-attempt", fmt.Sprintf("%s deferrals pre=%d post=%d", info.ID, snap.Deferrals, post.Deferrals))
			}
			if act.Kind == "release" && post.Deferrals != snap.Deferrals {
				return tearhost.Assert("defer-release-return-attempt", fmt.Sprintf("%s release deferrals pre=%d post=%d", info.ID, snap.Deferrals, post.Deferrals))
			}
		case "fail":
			if ownerClaimCount == 1 {
				continue
			}
			if baseline >= snap.Max {
				if post.Status != "FAILED" || post.Attempts != baseline {
					return tearhost.Assert("fail-final-at-max-or-permanent", fmt.Sprintf("%s att=%d max=%d post=%s/%d hook=%d", info.ID, baseline, snap.Max, post.Status, post.Attempts, r.HookRuns))
				}
			} else {
				if post.Status != "PENDING" || post.Attempts != baseline || !post.RunAfter.After(now) {
					return tearhost.Assert("fail-retries-before-max", fmt.Sprintf("%s att=%d max=%d post=%s/%d runAfter=%s", info.ID, baseline, snap.Max, post.Status, post.Attempts, post.RunAfter))
				}
			}
			if r.HookRuns > 0 && post.Status != "FAILED" {
				return tearhost.Assert("hook-only-on-final", fmt.Sprintf("%s hook=%d post=%s", info.ID, r.HookRuns, post.Status))
			}
		case "permfail":
			if post.Status != "FAILED" {
				return tearhost.Assert("fail-final-at-max-or-permanent", fmt.Sprintf("%s permfail post=%s att=%d", info.ID, post.Status, post.Attempts))
			}
			if r.HookRuns > 0 && post.Status != "FAILED" {
				return tearhost.Assert("hook-only-on-final", fmt.Sprintf("%s hook=%d post=%s", info.ID, r.HookRuns, post.Status))
			}
		case "succeed":
			if post.Status != "SUCCEEDED" {
				return tearhost.Assert("owner-succeeds", fmt.Sprintf("%s post=%s", info.ID, post.Status))
			}
		}
	}
	return nil
}

func qmJudgeRenews(a *qmApp, st *qmState, acts []qmAction, replies []qmReply, base map[string]qmSnap, events map[string][]qmClaimEvent, now time.Time) error {
	for i, act := range acts {
		if act.Op != "renews" {
			continue
		}
		info, ok := qmJobAt(st, act.Job)
		if !ok {
			continue
		}
		snap, had := base[info.ID]
		if !had {
			continue
		}
		worker := qmWorkerName(act.Worker)
		eff := qmEffOwner(base, events, info.ID)
		post, pok := qmRow(a, info.ID)
		if !pok || eff == "" {
			continue
		}
		claimToWorker := false
		for _, e := range events[info.ID] {
			if e.Worker == worker {
				claimToWorker = true
			}
		}
		if worker == eff && (snap.Status == "RUNNING" || claimToWorker) {
			removing := false
			for j, other := range acts {
				if j == i {
					continue
				}
				tid, tok := qmTargetID(st, other)
				if tok && tid == info.ID && (other.Op == "settle" || other.Op == "expire") {
					removing = true
				}
			}
			if !removing && (post.Status != "RUNNING" || post.Owner != worker || !post.HasLock || post.LockedAt.Before(now.Add(-2*time.Minute))) {
				return tearhost.Assert("lease-renew-owner", fmt.Sprintf("%s owner renew post=%s owner=%s lockedAt=%v", info.ID, post.Status, post.Owner, post.LockedAt))
			}
			continue
		}
		if worker != eff {
			if post.Status == "RUNNING" && post.Owner == worker {
				return tearhost.Assert("lease-renew-owner", fmt.Sprintf("%s stale renew took ownership effOwner=%s worker=%s", info.ID, eff, worker))
			}
			legalMover := false
			for j, other := range acts {
				if j == i {
					continue
				}
				for _, e := range events[info.ID] {
					if e.Idx == j {
						legalMover = true
					}
				}
				tid, tok := qmTargetID(st, other)
				if !tok || tid != info.ID {
					continue
				}
				if other.Op == "expire" {
					legalMover = true
				}
				if other.Op == "settle" && qmWorkerName(other.Worker) == eff {
					legalMover = true
				}
				if other.Op == "renews" && qmWorkerName(other.Worker) == eff {
					legalMover = true
				}
			}
			if legalMover {
				continue
			}
			moved := false
			if snap.HasLock {
				moved = !post.HasLock || !post.LockedAt.Equal(snap.LockedAt)
			} else {
				moved = post.HasLock
			}
			if moved {
				return tearhost.Assert("lease-renew-owner", fmt.Sprintf("%s stale renew moved locked_at pre=%v hasLock=%v post=%v effOwner=%s worker=%s", info.ID, snap.LockedAt, snap.HasLock, post.LockedAt, eff, worker))
			}
		}
	}
	return nil
}

func qmJudgeFair(st *qmState, acts []qmAction, replies []qmReply, base map[string]qmSnap, now time.Time) error {
	fair := st.Fair
	if !fair.Ready || fair.Lane == "" || len(fair.Cohort) == 0 {
		return nil
	}
	if len(acts) != 1 || acts[0].Op != "claim" || acts[0].Sub != fair.Lane {
		return nil
	}
	cohortJobs := map[string]bool{}
	for hh, id := range fair.Cohort {
		cohortJobs[id] = true
		snap, ok := base[id]
		if !ok || snap.Status != "PENDING" || snap.Deferrals != 0 || snap.RunAfter.After(now) {
			return nil
		}
		for _, oid := range st.Order {
			if st.Jobs[oid].Household != hh {
				continue
			}
			if other, ok := base[oid]; ok && other.Status == "RUNNING" {
				return nil
			}
		}
	}
	for _, id := range st.Order {
		if st.Jobs[id].Lane != fair.Lane || cohortJobs[id] {
			continue
		}
		if snap, ok := base[id]; ok && (snap.Status == "PENDING" || snap.Status == "RUNNING") {
			return nil
		}
	}
	r := replies[0]
	if !r.Found || r.ID != fair.Expect {
		return tearhost.Assert("fair-least-recently-started-household", fmt.Sprintf("lane=%s found=%v claimed=%q want %s (only head of the least-recently-started household)", fair.Lane, r.Found, r.ID, fair.Expect))
	}
	return nil
}

func qmJudgeTransitions(a *qmApp, st *qmState, acts []qmAction, replies []qmReply, base map[string]qmSnap, events map[string][]qmClaimEvent) error {
	for _, id := range st.Order {
		pre, had := base[id]
		if !had {
			continue
		}
		post, ok := qmRow(a, id)
		if !ok {
			continue
		}
		if (pre.Status == "SUCCEEDED" || pre.Status == "FAILED") && post.Status != pre.Status {
			return tearhost.Assert("terminal-absorbing", fmt.Sprintf("%s was %s now %s", id, pre.Status, post.Status))
		}
		deferSettles := 0
		deferReleaseSettles := 0
		for _, act := range acts {
			tid, tok := qmTargetID(st, act)
			if !tok || tid != id || act.Op != "settle" {
				continue
			}
			if act.Kind == "defer" {
				deferSettles++
			}
			if act.Kind == "defer" || act.Kind == "release" {
				deferReleaseSettles++
			}
		}
		if post.Deferrals < pre.Deferrals {
			return tearhost.Assert("deferrals-monotone", fmt.Sprintf("%s deferrals %d -> %d", id, pre.Deferrals, post.Deferrals))
		}
		if post.Deferrals > pre.Deferrals+deferSettles {
			return tearhost.Assert("deferrals-monotone", fmt.Sprintf("%s deferrals %d -> %d deferSettles=%d", id, pre.Deferrals, post.Deferrals, deferSettles))
		}
		if post.Attempts < pre.Attempts {
			if pre.Attempts-post.Attempts > deferReleaseSettles {
				return tearhost.Assert("attempts-monotone", fmt.Sprintf("%s attempts %d -> %d deferRelease=%d", id, pre.Attempts, post.Attempts, deferReleaseSettles))
			}
		}
		if post.Attempts > pre.Attempts {
			if post.Attempts-pre.Attempts > len(events[id]) {
				return tearhost.Assert("attempts-monotone", fmt.Sprintf("%s attempts %d -> %d claimEvents=%d", id, pre.Attempts, post.Attempts, len(events[id])))
			}
		}
	}
	return nil
}

func qmJudgeHooks(a *qmApp, st *qmState, acts []qmAction, replies []qmReply) error {
	for i, r := range replies {
		act := acts[i]
		if act.Op != "settle" {
			continue
		}
		if (act.Kind == "fail" || act.Kind == "permfail") && r.HookRuns > 1 {
			return tearhost.Assert("hook-once", fmt.Sprintf("%s hook ran %d times in one settle", r.ID, r.HookRuns))
		}
		if r.HookRuns > 0 {
			st.Hooks[r.ID]++
			if st.Hooks[r.ID] > 1 {
				return tearhost.Assert("hook-once", fmt.Sprintf("%s final hook ran %d times", r.ID, st.Hooks[r.ID]))
			}
		}
	}
	return nil
}

func qmDo(a *qmApp, st *qmState, act qmAction) qmReply {
	bg := context.Background()
	switch act.Op {
	case "claim":
		job, found, err := a.q.Claim(bg, qmWorkerName(act.Worker), act.Sub)
		if err != nil || !found {
			return qmReply{Op: act.Op, Found: false}
		}
		return qmReply{Op: act.Op, ID: job.ID, Found: true, LockedBy: job.LockedBy, Attempts: job.Attempts, First: job.ID}
	case "claimall":
		var claims []string
		seen := map[string]int{}
		for k := 0; k < 20; k++ {
			job, found, err := a.q.Claim(bg, qmWorkerName(act.Worker), act.Sub)
			if err != nil || !found {
				break
			}
			claims = append(claims, job.ID)
			seen[job.ID]++
			if seen[job.ID] > 1 {
				break
			}
		}
		r := qmReply{Op: act.Op, Found: len(claims) > 0, Claims: claims, LockedBy: qmWorkerName(act.Worker)}
		if len(claims) > 0 {
			r.ID = claims[len(claims)-1]
			r.First = claims[0]
		}
		return r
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
		return qmReply{Op: act.Op, ID: info.ID, HookRuns: hookRuns, LockedBy: worker}
	case "expire":
		info, ok := qmJobAt(st, act.Job)
		if !ok {
			return qmReply{Op: act.Op}
		}
		_, _ = a.pool.Exec(bg, `UPDATE job SET locked_at=now()-interval '10 minutes' WHERE id=$1 AND status='RUNNING'`, info.ID)
		return qmReply{Op: act.Op, ID: info.ID}
	case "renews":
		info, ok := qmJobAt(st, act.Job)
		if !ok {
			return qmReply{Op: act.Op}
		}
		worker := qmWorkerName(act.Worker)
		job := Job{ID: info.ID, Type: info.Type, LockedBy: worker}
		ctx, cancel := context.WithTimeout(bg, 5*time.Second)
		stop := a.q.KeepLease(ctx, job)
		time.Sleep(90 * time.Millisecond)
		stop()
		cancel()
		return qmReply{Op: act.Op, ID: info.ID, LockedBy: worker, Found: true}
	case "makedue":
		info, ok := qmJobAt(st, act.Job)
		if !ok {
			return qmReply{Op: act.Op}
		}
		_, _ = a.pool.Exec(bg, `UPDATE job SET run_after=now()-interval '1 second' WHERE id=$1 AND status='PENDING'`, info.ID)
		return qmReply{Op: act.Op, ID: info.ID}
	case "fairstate":
		if err := qmFairSeed(a, st, act.Sub, act.Variant); err != nil {
			return qmReply{Op: act.Op}
		}
		st.mu.Lock()
		expect := st.Fair.Expect
		st.mu.Unlock()
		return qmReply{Op: act.Op, ID: expect, Found: true, LockedBy: act.Sub}
	}
	return qmReply{Op: act.Op}
}

func qmCheck(w *tearhost.World) error {
	a := w.App.(*qmApp)
	st := w.State.(*qmState)
	bg := context.Background()
	now := qmDBNow(a)
	type row struct {
		id        string
		snap      qmSnap
		status    string
		lockedBy  string
		attempts  int
		maxA      int
		deferrals int
	}
	var rows []row
	for _, id := range st.Order {
		var status, lockedBy string
		var attempts, maxA, deferrals int
		var lockedAt *time.Time
		var created, runAfter time.Time
		var startedAt *time.Time
		if err := a.pool.QueryRow(bg, `SELECT status,COALESCE(locked_by,''),attempts,max_attempts,deferrals,locked_at,created_at,run_after,started_at FROM job WHERE id=$1`, id).Scan(&status, &lockedBy, &attempts, &maxA, &deferrals, &lockedAt, &created, &runAfter, &startedAt); err != nil {
			return tearhost.Assert("job-exists", fmt.Sprintf("%s missing: %v", id, err))
		}
		snap := qmSnap{Status: status, Owner: lockedBy, Attempts: attempts, Deferrals: deferrals, Max: maxA, Created: created, RunAfter: runAfter}
		if lockedAt != nil {
			snap.LockedAt = *lockedAt
			snap.HasLock = true
		}
		if startedAt != nil {
			snap.StartedAt = *startedAt
			snap.HasStart = true
		}
		rows = append(rows, row{id: id, snap: snap, status: status, lockedBy: lockedBy, attempts: attempts, maxA: maxA, deferrals: deferrals})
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
		if attempts > maxA+1 {
			return tearhost.Assert("attempts-bounded", fmt.Sprintf("%s attempts=%d max=%d status=%s", id, attempts, maxA, status))
		}
		if prev, ok := st.Terminal[id]; ok && prev != status {
			return tearhost.Assert("terminal-absorbing", fmt.Sprintf("%s %s -> %s", id, prev, status))
		}
		if status == "SUCCEEDED" || status == "FAILED" {
			st.Terminal[id] = status
		}
		var dupLogs int
		_ = a.pool.QueryRow(bg, `SELECT count(*) FROM (SELECT 1 FROM job_retry_log WHERE job_id=$1 GROUP BY attempt HAVING count(*)>1) s`, id).Scan(&dupLogs)
		if dupLogs > 0 {
			return tearhost.Assert("retry-log-once-per-attempt", fmt.Sprintf("%s dup attempt groups=%d", id, dupLogs))
		}
		if status == "FAILED" {
			var logged int
			_ = a.pool.QueryRow(bg, `SELECT count(DISTINCT attempt) FROM job_retry_log WHERE job_id=$1`, id).Scan(&logged)
			if logged < 1 {
				return tearhost.Assert("retry-log-once-per-attempt", fmt.Sprintf("%s FAILED with no retry log attempts=%d", id, attempts))
			}
		}
	}
	liveByHousehold := map[string]string{}
	for _, r := range rows {
		info := st.Jobs[r.id]
		if !info.Serial || info.Household == "" || !qmLive(r.snap, now) {
			continue
		}
		if prev, dup := liveByHousehold[info.Household]; dup {
			return tearhost.Assert("serialized-per-household", fmt.Sprintf("household %s has two live RUNNING serialized jobs %s and %s", info.Household, prev, r.id))
		}
		liveByHousehold[info.Household] = r.id
	}
	for _, r := range rows {
		info := st.Jobs[r.id]
		if !info.Serial || info.Household == "" || !qmLive(r.snap, now) {
			continue
		}
		for _, o := range rows {
			if o.id == r.id {
				continue
			}
			oi := st.Jobs[o.id]
			if !oi.Serial || oi.Household != info.Household || o.status != "PENDING" || o.deferrals != 0 {
				continue
			}
			older := o.snap.Created.Before(r.snap.Created) || (o.snap.Created.Equal(r.snap.Created) && o.id < r.id)
			if older {
				return tearhost.Assert("serialized-created-order", fmt.Sprintf("live %s while older %s PENDING deferrals=0", r.id, o.id))
			}
		}
	}
	return nil
}
