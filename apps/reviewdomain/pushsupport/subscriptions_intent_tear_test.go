package pushsupport

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type subApp struct {
	pool      *pgxpool.Pool
	trial     testsupport.Trial
	household string
	otherHH   string
	user      string
	otherUser string
	mu        sync.Mutex
	endpoints []string
	seq       atomic.Uint64
}

type subState struct {
	Rounds int `json:"rounds"`
}

type subOp struct {
	Op  string `json:"op"`
	Who int64  `json:"who"`
	Idx int64  `json:"idx"`
}

func init() {
	RegisterTear(tearhost.TestDef{
		Info:        tearhost.TestInfo{ID: "push-subscription", Description: "upsert only for active members; re-enable revives and deads pending outbox; non-member reuse leaves row unchanged", MaxSteps: 12, Hosts: []string{"app"}, Concurrency: 2},
		NewState:    func() any { return &subState{} },
		Open:        subOpen,
		Close:       func(app any) error { app.(*subApp).pool.Close(); return nil },
		Choices:     subChoices,
		Act:         func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) { out, e := subRound(w, []tearhost.Raw{raw}); if e != nil { return nil, e }; return out[0], nil },
		Round:       subRound,
		Observe:     func(app any, _ tearhost.Ctx) tearhost.Raw { b, _ := json.Marshal(map[string]any{}); return b },
		Check:       subCheck,
	})
}

func subOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		return nil, err
	}
	tr := testsupport.NewTrial(ctx, "push-subscription")
	a := &subApp{pool: pool}
	bg := context.Background()
	insert := func(sql string, args ...any) string {
		var id string
		if err := pool.QueryRow(bg, sql, args...).Scan(&id); err != nil {
			panic(err)
		}
		return id
	}
	a.household = insert(`INSERT INTO household(name) VALUES($1) RETURNING id`, tr.Prefix+"-hh")
	a.otherHH = insert(`INSERT INTO household(name) VALUES($1) RETURNING id`, tr.Prefix+"-other")
	a.user = insert(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Sub','unused') RETURNING id`, fmt.Sprintf("%s-user-%d@example.test", tr.Prefix, time.Now().UnixNano()))
	a.otherUser = insert(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Other','unused') RETURNING id`, fmt.Sprintf("%s-other-%d@example.test", tr.Prefix, time.Now().UnixNano()))
	if _, err := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, a.household, a.user); err != nil {
		pool.Close()
		return nil, err
	}
	a.trial = tr
	return a, nil
}

func subChoices(w *tearhost.World) ([]tearhost.Choice, error) {
	a := w.App.(*subApp)
	a.mu.Lock()
	n := len(a.endpoints)
	a.mu.Unlock()
	choices := []tearhost.Choice{
		tearhost.Generated("upsert", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("upsert")},
			tearhost.GenField{Name: "who", Gen: tearhost.GElement(int64(0), int64(0), int64(1), int64(2))},
			tearhost.GenField{Name: "idx", Gen: tearhost.GInt(0, 3)},
		), 4),
	}
	if n > 0 {
		choices = append(choices,
			tearhost.Generated("disable", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("disable")},
				tearhost.GenField{Name: "who", Gen: tearhost.GConst(int64(0))},
				tearhost.GenField{Name: "idx", Gen: tearhost.GInt(0, int64(n-1))},
			), 2),
			tearhost.Generated("arm", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("arm")},
				tearhost.GenField{Name: "who", Gen: tearhost.GConst(int64(0))},
				tearhost.GenField{Name: "idx", Gen: tearhost.GInt(0, int64(n-1))},
			), 2),
		)
	}
	return choices, nil
}

func (a *subApp) snapshotEndpoints() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.endpoints...)
}

func (a *subApp) who(n int64) (user, hh string) {
	switch n {
	case 0:
		return a.user, a.household
	case 1:
		return a.otherUser, a.household
	default:
		return a.user, a.otherHH
	}
}

type subRow struct {
	ID        string
	UserID    string
	Household string
	P256dh    string
	Auth      string
	Disabled  bool
	Failures  int
	Pending   int
	Dead      int
}

func (a *subApp) armPending(ctx context.Context, ep string) error {
	var subID string
	if err := a.pool.QueryRow(ctx, `SELECT id FROM push_subscriptions WHERE endpoint=$1`, ep).Scan(&subID); err != nil {
		return err
	}
	var outboxID int64
	if err := a.pool.QueryRow(ctx, `INSERT INTO push_outbox(household_id,user_id,kind,payload) VALUES($1,$2,'REVIEW','{"reviewItemId":"test"}') RETURNING id`, a.household, a.user).Scan(&outboxID); err != nil {
		return err
	}
	_, err := a.pool.Exec(ctx, `INSERT INTO push_outbox_delivery(outbox_id,subscription_id,status) VALUES($1,$2,'PENDING')`, outboxID, subID)
	return err
}

func (a *subApp) row(ep string) (*subRow, error) {
	var r subRow
	err := a.pool.QueryRow(context.Background(), `SELECT s.id,s.user_id,s.household_id,s.p256dh,s.auth,s.disabled_at IS NOT NULL,s.failure_count,
		(SELECT count(*) FROM push_outbox_delivery d WHERE d.subscription_id=s.id AND d.status='PENDING'),
		(SELECT count(*) FROM push_outbox_delivery d WHERE d.subscription_id=s.id AND d.status='DEAD')
		FROM push_subscriptions s WHERE endpoint=$1`, ep).Scan(&r.ID, &r.UserID, &r.Household, &r.P256dh, &r.Auth, &r.Disabled, &r.Failures, &r.Pending, &r.Dead)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func subRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*subApp)
	w.State.(*subState).Rounds++
	bg := context.Background()
	ops := make([]subOp, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &ops[i]); err != nil {
			return nil, err
		}
	}
	preEps := a.snapshotEndpoints()
	resolve := func(op subOp, i int) string {
		if op.Op == "upsert" {
			if len(preEps) > 0 && op.Idx%2 == 0 {
				return preEps[int(op.Idx)%len(preEps)]
			}
			return ""
		}
		if int(op.Idx) < len(preEps) && op.Idx >= 0 {
			return preEps[op.Idx]
		}
		return ""
	}
	touched := map[string]int{}
	for i, op := range ops {
		if ep := resolve(op, i); ep != "" {
			touched[ep]++
		}
	}
	pre := map[string]*subRow{}
	for ep := range touched {
		if r, err := a.row(ep); err == nil {
			pre[ep] = r
		}
	}
	eps := make([]string, len(ops))
	for i, op := range ops {
		eps[i] = resolve(op, i)
		if ops[i].Op == "upsert" && eps[i] == "" {
			eps[i] = fmt.Sprintf("https://push.example.com/%s-%d-%d", a.trial.Prefix, op.Who, a.seq.Add(1))
		}
	}
	type res struct {
		id  string
		err string
		key string
	}
	results := make([]res, len(ops))
	var wg sync.WaitGroup
	for i := range ops {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			op := ops[i]
			ep := eps[i]
			switch op.Op {
			case "disable":
				if ep != "" {
					if _, err := a.pool.Exec(bg, `UPDATE push_subscriptions SET disabled_at=now(),failure_count=3 WHERE endpoint=$1`, ep); err != nil {
						results[i] = res{err: "disable: " + err.Error()}
						return
					}
					if err := a.armPending(bg, ep); err != nil {
						results[i] = res{err: "arm-disable: " + err.Error()}
						return
					}
				}
			case "arm":
				if ep != "" {
					if err := a.armPending(bg, ep); err != nil {
						results[i] = res{err: "arm: " + err.Error()}
						return
					}
				}
			default:
				user, hh := a.who(op.Who)
				n := a.seq.Add(1)
				key := fmt.Sprintf("key-%d-%d", op.Who, n)
				id, err := UpsertSubscription(bg, a.pool, user, hh, ep, key, "auth-"+key, "ua-test")
				if err == nil && id != "" && op.Who == 0 {
					a.mu.Lock()
					found := false
					for _, e := range a.endpoints {
						if e == ep {
							found = true
						}
					}
					if !found {
						a.endpoints = append(a.endpoints, ep)
					}
					a.mu.Unlock()
				}
				e := ""
				if err != nil {
					e = err.Error()
				}
				results[i] = res{id: id, err: e, key: key}
			}
		}(i)
	}
	wg.Wait()
	for i, op := range ops {
		if results[i].err != "" && (op.Op == "disable" || op.Op == "arm") {
			return nil, tearhost.Assert("sub-arm-seed-succeeds", results[i].err)
		}
	}
	for i, op := range ops {
		if op.Op != "upsert" {
			continue
		}
		valid := op.Who == 0
		ep := eps[i]
		_, existed := pre[ep]
		clean := existed && touched[ep] == 1
		if valid && (results[i].err != "" || results[i].id == "") {
			return nil, tearhost.Assert("sub-member-upsert-succeeds", results[i].err)
		}
		if !valid {
			if results[i].id != "" {
				return nil, tearhost.Assert("sub-nonmember-refused", results[i].id)
			}
			if clean {
				post, err := a.row(ep)
				if err != nil {
					return nil, err
				}
				before := pre[ep]
				if post.UserID != before.UserID || post.Household != before.Household || post.P256dh != before.P256dh || post.Auth != before.Auth || post.ID != before.ID {
					return nil, tearhost.Assert("sub-nonmember-leaves-row-unchanged", ep)
				}
			}
			continue
		}
		if clean {
			post, err := a.row(ep)
			if err != nil {
				return nil, err
			}
			before := pre[ep]
			if post.ID != before.ID {
				return nil, tearhost.Assert("sub-same-id-on-reupsert", ep)
			}
			if post.P256dh != results[i].key || post.Auth != "auth-"+results[i].key {
				return nil, tearhost.Assert("sub-keys-updated-on-reupsert", fmt.Sprintf("%s want key=%s got p256dh=%s auth=%s", ep, results[i].key, post.P256dh, post.Auth))
			}
			if before.Disabled {
				if post.Disabled || post.Failures != 0 {
					return nil, tearhost.Assert("sub-reenable-clears-disabled", fmt.Sprintf("%s disabled=%v failures=%d", ep, post.Disabled, post.Failures))
				}
				if before.Pending == 0 {
					return nil, tearhost.Assert("sub-pending-exists-before-reenable", fmt.Sprintf("%s pending=%d", ep, before.Pending))
				}
				if post.Pending != 0 || post.Dead != before.Dead+before.Pending {
					return nil, tearhost.Assert("sub-pending-becomes-dead", fmt.Sprintf("%s pending=%d dead=%d beforePending=%d beforeDead=%d", ep, post.Pending, post.Dead, before.Pending, before.Dead))
				}
			} else {
				if post.Pending != before.Pending || post.Dead != before.Dead {
					return nil, tearhost.Assert("sub-never-disabled-keeps-pending", fmt.Sprintf("%s pending=%d dead=%d beforePending=%d beforeDead=%d", ep, post.Pending, post.Dead, before.Pending, before.Dead))
				}
				if post.Disabled || post.Failures != 0 {
					return nil, tearhost.Assert("sub-reenable-clears-disabled", fmt.Sprintf("%s disabled=%v failures=%d", ep, post.Disabled, post.Failures))
				}
			}
		}
	}
	out := make([]tearhost.Raw, len(ops))
	for i := range ops {
		b, _ := json.Marshal(map[string]any{"id": results[i].id, "err": results[i].err})
		out[i] = b
	}
	return out, nil
}

func subCheck(w *tearhost.World) error {
	a := w.App.(*subApp)
	bg := context.Background()
	var n int
	if err := a.pool.QueryRow(bg, `SELECT count(*) FROM push_subscriptions WHERE household_id=$1`, a.household).Scan(&n); err != nil {
		return err
	}
	eps := a.snapshotEndpoints()
	if n != len(eps) {
		return tearhost.Mismatch("sub-row-count", len(eps), n)
	}
	for _, ep := range eps {
		r, err := a.row(ep)
		if err != nil {
			return err
		}
		if r.UserID != a.user || r.Household != a.household {
			return tearhost.Assert("sub-row-owned-by-member", ep)
		}
		if !r.Disabled && r.Failures != 0 {
			return tearhost.Assert("sub-enabled-has-no-failures", fmt.Sprintf("%s failures=%d", ep, r.Failures))
		}
	}
	return nil
}
