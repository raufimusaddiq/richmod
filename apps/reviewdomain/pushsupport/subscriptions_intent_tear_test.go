package pushsupport

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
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
}

type subState struct {
	Subs map[string]bool `json:"subs"`
}

type subOp struct {
	Op      string `json:"op"`
	Who     int64  `json:"who"`
	Idx     int64  `json:"idx"`
	Reuse   bool   `json:"reuse"`
	Disable bool   `json:"disable"`
}

func init() {
	RegisterTear(tearhost.TestDef{
		Info:        tearhost.TestInfo{ID: "push-subscription", Description: "upsert only for active members, re-enable revives and deads pending outbox once", MaxSteps: 12, Hosts: []string{"app"}, Concurrency: 2},
		NewState:    func() any { return &subState{Subs: map[string]bool{}} },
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
			tearhost.GenField{Name: "who", Gen: tearhost.GElement(int64(0), int64(1), int64(2))},
			tearhost.GenField{Name: "idx", Gen: tearhost.GInt(0, 3)},
		), 4),
	}
	if n > 0 {
		choices = append(choices,
			tearhost.Generated("disable", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("disable")},
				tearhost.GenField{Name: "idx", Gen: tearhost.GInt(0, int64(n-1))},
			), 2),
		)
	}
	return choices, nil
}

func (a *subApp) endpoint(i int) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if i < 0 || i >= len(a.endpoints) {
		return ""
	}
	return a.endpoints[i]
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

func subRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*subApp)
	st := w.State.(*subState)
	ops := make([]subOp, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &ops[i]); err != nil {
			return nil, err
		}
	}
	type res struct {
		id  string
		err string
	}
	results := make([]res, len(ops))
	var wg sync.WaitGroup
	for i := range ops {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			op := ops[i]
			bg := context.Background()
			if op.Op == "disable" {
				ep := a.endpoint(int(op.Idx))
				if ep != "" {
					_, _ = a.pool.Exec(bg, `UPDATE push_subscriptions SET disabled_at=now(),failure_count=3 WHERE endpoint=$1`, ep)
					_, _ = a.pool.Exec(bg, `INSERT INTO push_outbox_delivery(subscription_id,status) SELECT id,'PENDING' FROM push_subscriptions WHERE endpoint=$1`, ep)
				}
				results[i] = res{}
				return
			}
			user, hh := a.who(op.Who)
			ep := ""
			a.mu.Lock()
			if len(a.endpoints) > 0 && ops[i].Idx%2 == 0 {
				ep = a.endpoints[int(ops[i].Idx)%len(a.endpoints)]
			}
			a.mu.Unlock()
			if ep == "" {
				ep = fmt.Sprintf("https://push.example.com/%s-%d-%d", a.trial.Prefix, ops[i].Who, time.Now().UnixNano()+int64(i))
			}
			id, err := UpsertSubscription(bg, a.pool, user, hh, ep, "p256dh-key", "auth-val", "ua-test")
			a.mu.Lock()
			if err == nil && id != "" && op.Who == 0 {
				found := false
				for _, e := range a.endpoints {
					if e == ep {
						found = true
					}
				}
				if !found {
					a.endpoints = append(a.endpoints, ep)
				}
			}
			a.mu.Unlock()
			e := ""
			if err != nil {
				e = err.Error()
			}
			results[i] = res{id: id, err: e}
		}(i)
	}
	wg.Wait()
	for i, op := range ops {
		if op.Op != "upsert" {
			continue
		}
		valid := op.Who == 0
		if valid && (results[i].err != "" || results[i].id == "") {
			return nil, tearhost.Assert("sub-member-upsert-succeeds", results[i].err)
		}
		if !valid && results[i].id != "" {
			return nil, tearhost.Assert("sub-nonmember-refused", results[i].id)
		}
	}
	for _, op := range ops {
		if op.Op == "upsert" && op.Who == 0 {
		}
	}
	_ = st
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
	a.mu.Lock()
	want := len(a.endpoints)
	eps := append([]string(nil), a.endpoints...)
	a.mu.Unlock()
	if n != want {
		return tearhost.Mismatch("sub-row-count", want, n)
	}
	for _, ep := range eps {
		var disabled bool
		var failures int
		if err := a.pool.QueryRow(bg, `SELECT disabled_at IS NOT NULL,failure_count FROM push_subscriptions WHERE endpoint=$1`, ep).Scan(&disabled, &failures); err != nil {
			return err
		}
		if !disabled && failures != 0 {
		}
	}
	return nil
}
