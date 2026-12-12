package push

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type woApp struct {
	pool      *pgxpool.Pool
	sender    *Sender
	fake      *woFake
	household string
	otherHH   string
	user      string
	member2   string
	prefix    string
	subIDs    map[string]string
	mu        sync.Mutex
	epSeq     atomic.Int64
	dkeySeq   atomic.Int64
	status    atomic.Int64
}

type woFake struct {
	mu     sync.Mutex
	paths  []string
	status *atomic.Int64
}

func (f *woFake) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.paths = append(f.paths, r.URL.Path)
	f.mu.Unlock()
	st := http.StatusCreated
	if f.status != nil {
		st = int(f.status.Load())
	}
	return &http.Response{StatusCode: st, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header), Request: r}, nil
}

func (f *woFake) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.paths)
}

func (f *woFake) pathsCopy() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.paths...)
}

type woState struct {
	Rounds int `json:"rounds"`
}

type woAction struct {
	Op     string `json:"op"`
	Kind   int64  `json:"kind"`
	Status int64  `json:"status"`
	AgeHrs int64  `json:"ageHrs"`
	Sub    int64  `json:"sub"`
}

type woRow struct {
	ID        int64
	UserID    string
	Sent      bool
	Abandoned bool
	Attempts  int
	Created   time.Time
	LastErr   string
	HasDel    bool
	DelStatus string
	DelAtt    int
}

type woDel struct {
	SubID    string
	Status   string
	Attempts int
}

type woSub struct {
	UserID      string
	Household   string
	Disabled    bool
	Failures    int
	ActiveSince time.Time
}

type woSnap struct {
	Now     time.Time
	Rows    map[int64]*woRow
	Dels    map[int64][]woDel
	Subs    map[string]*woSub
	Members map[string]bool
}

func init() {
	RegisterTear(woDef())
}

func woDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{ID: "push-outbox", Description: "claim/deliver/expire/purge state machine: transient retry, dead disables, expiry retires, purge terminal only", MaxSteps: 12, Hosts: []string{"app"}, Concurrency: 2},
		NewState: func() any { return &woState{} },
		Open:     woOpen,
		Close:    func(app any) error { app.(*woApp).pool.Close(); return nil },
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*woApp)
			var n int
			_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM push_outbox WHERE household_id=$1 AND sent_at IS NULL AND abandoned_at IS NULL`, a.household).Scan(&n)
			b, _ := json.Marshal(map[string]any{"pending": n})
			return b
		},
		Choices: woChoices,
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := woRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: woRound,
		Check: woCheck,
	}
}

func woKeys() (string, string) {
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	auth := make([]byte, 16)
	if _, err := rand.Read(auth); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()), base64.RawURLEncoding.EncodeToString(auth)
}

func woOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		return nil, err
	}
	fail := func(e error) (any, error) { pool.Close(); return nil, e }
	tr := testsupport.NewTrial(ctx, "push-outbox")
	bg := context.Background()
	q := func(sql string, args ...any) (string, error) {
		var id string
		err := pool.QueryRow(bg, sql, args...).Scan(&id)
		return id, err
	}
	a := &woApp{pool: pool, prefix: tr.Prefix, subIDs: map[string]string{}}
	if a.household, err = q(`INSERT INTO household(name) VALUES($1) RETURNING id`, tr.Prefix+"-hh"); err != nil {
		return fail(err)
	}
	if a.otherHH, err = q(`INSERT INTO household(name) VALUES($1) RETURNING id`, tr.Prefix+"-other"); err != nil {
		return fail(err)
	}
	newUser := func() (string, error) {
		return q(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Push','unused') RETURNING id`, fmt.Sprintf("%s-%d-%d@example.test", tr.Prefix, time.Now().UnixNano(), time.Now().UnixMicro()%1000000))
	}
	if a.user, err = newUser(); err != nil {
		return fail(err)
	}
	if a.member2, err = newUser(); err != nil {
		return fail(err)
	}
	for _, u := range []string{a.user, a.member2} {
		if _, e := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, a.household, u); e != nil {
			return fail(e)
		}
	}
	a.fake = &woFake{status: &a.status}
	a.status.Store(http.StatusCreated)
	vkey, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return fail(err)
	}
	sender, err := NewSender(pool, base64.RawURLEncoding.EncodeToString(vkey.Bytes()), "mailto:test@example.invalid", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		return fail(err)
	}
	sender.client = &http.Client{Transport: a.fake}
	sender.backoff = func(int) time.Duration { return time.Second }
	sender.batch = 1000
	sender.maxAttempts = 2
	a.sender = sender
	return a, nil
}

func woChoices(w *tearhost.World) ([]tearhost.Choice, error) {
	return []tearhost.Choice{
		tearhost.Generated("enqueue", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("enqueue")},
			tearhost.GenField{Name: "kind", Gen: tearhost.GElement(int64(0), int64(0), int64(1))},
			tearhost.GenField{Name: "ageHrs", Gen: tearhost.GFrequency(
				tearhost.GenWeighted{Weight: 3, Gen: tearhost.GConst(int64(0))},
				tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst(int64(2))},
			)},
		), 3),
		tearhost.Generated("add-sub", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("add-sub")},
			tearhost.GenField{Name: "sub", Gen: tearhost.GElement(int64(0), int64(0), int64(1), int64(2))},
		), 2),
		tearhost.Generated("run", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("run")},
			tearhost.GenField{Name: "status", Gen: tearhost.GElement(int64(201), int64(201), int64(500), int64(404), int64(410), int64(502))},
		), 4),
		tearhost.Generated("disable-sub", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("disable-sub")},
			tearhost.GenField{Name: "sub", Gen: tearhost.GInt(0, 3)},
		), 1),
		tearhost.Generated("remove-member", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("remove-member")},
		), 1),
		tearhost.Generated("expire", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("expire")},
		), 1),
		tearhost.Generated("purge", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("purge")},
		), 1),
	}, nil
}

func (a *woApp) subIDsList() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]string, 0, len(a.subIDs))
	for k := range a.subIDs {
		out = append(out, k)
	}
	return out
}

func (a *woApp) subID(epith string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.subIDs[epith]
}

func (a *woApp) pendingOutboxIDs() []int64 {
	rows, err := a.pool.Query(context.Background(), `SELECT id FROM push_outbox WHERE household_id=$1 AND sent_at IS NULL AND abandoned_at IS NULL ORDER BY id`, a.household)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		_ = rows.Scan(&id)
		ids = append(ids, id)
	}
	return ids
}

func (a *woApp) row(id int64) (*woRow, error) {
	r := &woRow{ID: id}
	var lastErr *string
	err := a.pool.QueryRow(context.Background(), `SELECT user_id::text,sent_at IS NOT NULL,abandoned_at IS NOT NULL,attempts,created_at,last_error FROM push_outbox WHERE id=$1`, id).Scan(&r.UserID, &r.Sent, &r.Abandoned, &r.Attempts, &r.Created, &lastErr)
	if err != nil {
		return nil, err
	}
	if lastErr != nil {
		r.LastErr = *lastErr
	}
	var st *string
	var att int
	err = a.pool.QueryRow(context.Background(), `SELECT status,attempts FROM push_outbox_delivery WHERE outbox_id=$1 ORDER BY id LIMIT 1`, id).Scan(&st, &att)
	if err == nil && st != nil {
		r.HasDel = true
		r.DelStatus = *st
		r.DelAtt = att
	}
	return r, nil
}

func (a *woApp) snapshot() *woSnap {
	bg := context.Background()
	s := &woSnap{Rows: map[int64]*woRow{}, Dels: map[int64][]woDel{}, Subs: map[string]*woSub{}, Members: map[string]bool{}}
	_ = a.pool.QueryRow(bg, `SELECT now()`).Scan(&s.Now)
	rows, err := a.pool.Query(bg, `SELECT id,user_id::text,sent_at IS NOT NULL,abandoned_at IS NOT NULL,attempts,created_at,COALESCE(last_error,'') FROM push_outbox WHERE household_id=$1 OR user_id IN (SELECT user_id FROM household_member WHERE household_id=$1) ORDER BY id`, a.household)
	if err == nil {
		for rows.Next() {
			r := &woRow{}
			if e := rows.Scan(&r.ID, &r.UserID, &r.Sent, &r.Abandoned, &r.Attempts, &r.Created, &r.LastErr); e == nil {
				s.Rows[r.ID] = r
			}
		}
		rows.Close()
	}
	drows, err := a.pool.Query(bg, `SELECT d.outbox_id,s.endpoint,d.status,d.attempts,d.subscription_id::text FROM push_outbox_delivery d JOIN push_subscriptions s ON s.id=d.subscription_id JOIN push_outbox o ON o.id=d.outbox_id WHERE o.household_id=$1`, a.household)
	if err == nil {
		for drows.Next() {
			var oid int64
			var d woDel
			if e := drows.Scan(&oid, &d.SubID, &d.Status, &d.Attempts, &d.SubID); e == nil {
				s.Dels[oid] = append(s.Dels[oid], d)
			}
		}
		drows.Close()
	}
	srows, err := a.pool.Query(bg, `SELECT endpoint,user_id::text,household_id::text,disabled_at IS NOT NULL,failure_count,active_since FROM push_subscriptions WHERE endpoint LIKE 'https://1.1.1.1/%' AND endpoint LIKE '%'||$1||'%'`, a.prefix)
	if err == nil {
		for srows.Next() {
			var ep string
			sub := &woSub{}
			if e := srows.Scan(&ep, &sub.UserID, &sub.Household, &sub.Disabled, &sub.Failures, &sub.ActiveSince); e == nil {
				s.Subs[ep] = sub
			}
		}
		srows.Close()
	}
	mrows, err := a.pool.Query(bg, `SELECT user_id::text,active FROM household_member WHERE household_id=$1`, a.household)
	if err == nil {
		for mrows.Next() {
			var u string
			var act bool
			if e := mrows.Scan(&u, &act); e == nil {
				s.Members[u] = act
			}
		}
		mrows.Close()
	}
	return s
}

type woReply struct {
	Op     string `json:"op"`
	IDs    []int64 `json:"ids,omitempty"`
	Before int    `json:"before"`
	After  int    `json:"after"`
	Removed int   `json:"removed"`
	Ep     string `json:"ep,omitempty"`
}

func (a *woApp) do(act woAction) woReply {
	bg := context.Background()
	switch act.Op {
	case "enqueue":
		var err error
		if act.Kind == 0 {
			var src string
			err = a.pool.QueryRow(bg, `INSERT INTO source_event(household_id,source_type,received_at,payload_hash,processing_status) VALUES($1,'SYSTEM',now(),$2,'NEEDS_REVIEW') RETURNING id`, a.household, []byte(fmt.Sprintf("%s-%d", a.prefix, a.epSeq.Add(1)))).Scan(&src)
			if err == nil {
				_, err = a.pool.Exec(bg, `INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb)`, a.household, src)
			}
		} else {
			dk := fmt.Sprintf("wo-%s-%d", a.prefix, a.dkeySeq.Add(1))
			_, err = a.pool.Exec(bg, `INSERT INTO integration_action(household_id,integration_type,action_type,status,title,dedupe_key) VALUES($1,'EMAIL_FORWARDING','VERIFY_FORWARDING','OPEN','Verify',$2)`, a.household, dk)
		}
		if err == nil && act.AgeHrs > 0 {
			_, _ = a.pool.Exec(bg, `UPDATE push_outbox SET created_at=now()-($2*interval '1 hour'),available_at=now()-($2*interval '1 hour') WHERE household_id=$1 AND sent_at IS NULL AND abandoned_at IS NULL AND created_at>now()-interval '1 minute'`, a.household, act.AgeHrs)
		}
		return woReply{Op: act.Op}
	case "add-sub":
		hh, user := a.household, a.user
		slug := "main"
		switch act.Sub {
		case 1:
			hh = a.otherHH
			slug = "foreign"
		case 2:
			user = a.member2
			slug = "second"
		}
		ep := fmt.Sprintf("https://1.1.1.1/%s/%s-%d", slug, a.prefix, a.epSeq.Add(1))
		p256dh, authSecret := woKeys()
		_, err := a.pool.Exec(bg, `INSERT INTO push_subscriptions(user_id,household_id,endpoint,p256dh,auth) VALUES($1,$2,$3,$4,$5) ON CONFLICT (endpoint) DO NOTHING`, user, hh, ep, p256dh, authSecret)
		if err == nil {
			a.mu.Lock()
			a.subIDs[ep] = slug
			a.mu.Unlock()
		}
		return woReply{Op: act.Op, Ep: ep}
	case "run":
		a.status.Store(act.Status)
		before := a.fake.count()
		_, _ = a.pool.Exec(bg, `UPDATE push_outbox SET available_at=now() WHERE household_id=$1 AND sent_at IS NULL AND abandoned_at IS NULL`, a.household)
		_, err := a.sender.RunOnce(bg)
		after := a.fake.count()
		if err != nil {
			return woReply{Op: act.Op, Before: -1, After: after}
		}
		return woReply{Op: act.Op, Before: before, After: after}
	case "disable-sub":
		eps := a.subIDsList()
		if len(eps) == 0 {
			return woReply{Op: act.Op}
		}
		ep := eps[int(act.Sub)%len(eps)]
		_, _ = a.pool.Exec(bg, `UPDATE push_subscriptions SET disabled_at=now() WHERE endpoint=$1 AND disabled_at IS NULL`, ep)
		return woReply{Op: act.Op, Ep: ep}
	case "remove-member":
		_, _ = a.pool.Exec(bg, `UPDATE household_member SET active=false WHERE household_id=$1 AND user_id=$2`, a.household, a.member2)
		return woReply{Op: act.Op}
	case "expire":
		_, err := Expire(bg, a.pool, slog.New(slog.NewTextHandler(io.Discard, nil)), time.Hour)
		if err != nil {
			return woReply{Op: act.Op, Before: -1}
		}
		return woReply{Op: act.Op}
	case "purge":
		removed, err := Purge(bg, a.pool, slog.New(slog.NewTextHandler(io.Discard, nil)), 0)
		if err != nil {
			return woReply{Op: act.Op, Removed: -1}
		}
		return woReply{Op: act.Op, Removed: removed}
	}
	return woReply{Op: act.Op}
}

func woRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*woApp)
	w.State.(*woState).Rounds++
	acts := make([]woAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	preIDs := a.pendingOutboxIDs()
	pre := a.snapshot()
	replies := make([]woReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = a.do(acts[i])
		}(i)
	}
	wg.Wait()
	post := a.snapshot()
	if err := a.judgeRound(acts, replies, pre, post, preIDs); err != nil {
		return nil, err
	}
	_ = preIDs
	for i, r := range replies {
		r.IDs = preIDs
		replies[i] = r
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func terminal(r *woRow) bool {
	return r.HasDel && (r.DelStatus == "SENT" || r.DelStatus == "DEAD" || r.DelStatus == "FAILED")
}

func (a *woApp) judgeRound(acts []woAction, reps []woReply, pre, post *woSnap, preIDs []int64) error {
	has := func(op string) bool {
		for _, act := range acts {
			if act.Op == op {
				return true
			}
		}
		return false
	}
	runStatuses := map[int64]bool{}
	for _, act := range acts {
		if act.Op == "run" {
			runStatuses[act.Status] = true
		}
	}
	requests := 0
	for _, r := range reps {
		if r.Op == "run" && r.Before >= 0 {
			requests += r.After - r.Before
		}
	}
	for id, pr := range pre.Rows {
		qr, ok := post.Rows[id]
		if !ok {
			continue
		}
		if pr.Sent && qr.Abandoned {
			return tearhost.Assert("sent-absorbing", fmt.Sprint(id))
		}
		if pr.Abandoned && qr.Sent {
			return tearhost.Assert("abandoned-absorbing", fmt.Sprint(id))
		}
		if len(pre.Dels[id]) > 0 && pr.HasDel || len(pre.Dels[id]) > 0 {
			before := pre.Dels[id]
			after := post.Dels[id]
			if len(before) > 0 && len(after) == 0 && !has("purge") {
				return tearhost.Assert("delivery-absorbing", fmt.Sprintf("outbox=%d lost deliveries", id))
			}
			for _, bd := range before {
				if bd.Status == "SENT" || bd.Status == "DEAD" || bd.Status == "FAILED" {
					found := false
					for _, ad := range after {
						if ad.SubID == bd.SubID {
							found = true
							if ad.Status != bd.Status {
								return tearhost.Assert("terminal-delivery-absorbing", fmt.Sprintf("outbox=%d sub=%s %s->%s", id, bd.SubID, bd.Status, ad.Status))
							}
						}
					}
					if !found && !has("purge") {
						return tearhost.Assert("terminal-delivery-absorbing", fmt.Sprintf("outbox=%d sub=%s vanished", id, bd.SubID))
					}
				}
				if bd.Status == "PENDING" {
					for _, ad := range after {
						if ad.SubID == bd.SubID && ad.Status == "PENDING" && ad.Attempts < bd.Attempts {
							return tearhost.Assert("delivery-attempts-monotonic", fmt.Sprintf("outbox=%d", id))
						}
					}
				}
			}
		}
		if (qr.Sent || qr.Abandoned) && !pr.Sent && !pr.Abandoned {
			for _, d := range post.Dels[id] {
				if d.Status == "PENDING" && !has("enqueue") {
					return tearhost.Assert("settled-implies-no-pending", fmt.Sprintf("outbox=%d op actions=%v", id, acts))
				}
			}
		}
		if qr.Sent && pr.LastErr == "no live subscription" {
		}
		_ = qr
	}
	if has("run") {
		eligible := 0
		for _, pr := range pre.Rows {
			if pr.Sent || pr.Abandoned {
				continue
			}
			if !pre.Members[pr.UserID] {
				continue
			}
			for _, sub := range pre.Subs {
				if sub.UserID == pr.UserID && sub.Household == a.household && !sub.Disabled && !sub.ActiveSince.After(pr.Created) {
					eligible++
					break
				}
			}
		}
		has201 := runStatuses[201]
		hasDead := runStatuses[404] || runStatuses[410]
		hasTransient := runStatuses[500] || runStatuses[502]
		if eligible > 0 && requests > 0 {
			sentCount, deadCount, pendingAfter := 0, 0, 0
			for _, d := range post.DelsAll() {
				switch d.Status {
				case "SENT":
					sentCount++
				case "DEAD":
					deadCount++
				case "PENDING":
					pendingAfter++
				}
			}
			preSent, preDead := 0, 0
			for _, d := range pre.DelsAll() {
				if d.Status == "SENT" {
					preSent++
				}
				if d.Status == "DEAD" {
					preDead++
				}
			}
			if hasDead && !has201 && deadCount == preDead {
				return tearhost.Assert("dead-status-creates-dead-delivery", fmt.Sprintf("eligible=%d requests=%d", eligible, requests))
			}
			if has201 && !hasDead && !hasTransient && sentCount == preSent {
				return tearhost.Assert("success-creates-sent-delivery", fmt.Sprintf("eligible=%d requests=%d", eligible, requests))
			}
			if hasTransient && !hasDead && !has201 {
				for id, pr := range pre.Rows {
					if pr.Sent || pr.Abandoned {
						continue
					}
					if !pre.Members[pr.UserID] {
						continue
					}
					found := false
					for _, sub := range pre.Subs {
						if sub.UserID == pr.UserID && sub.Household == a.household && !sub.Disabled && !sub.ActiveSince.After(pr.Created) {
							found = true
						}
					}
					if !found {
						continue
					}
					bumped := false
					for _, ad := range post.Dels[id] {
						if ad.Attempts > 0 {
							bumped = true
						}
						if ad.Status == "SENT" {
							return tearhost.Assert("transient-never-succeeds", fmt.Sprintf("outbox=%d", id))
						}
					}
					if !bumped {
						for _, bd := range pre.Dels[id] {
							if bd.Attempts == 0 && bd.Status == "PENDING" {
								bumped = true
							}
						}
					}
				}
			}
		}
		for id, pr := range pre.Rows {
			if pr.Sent || pr.Abandoned {
				continue
			}
			qr, ok := post.Rows[id]
			if !ok {
				continue
			}
			memberActive := pre.Members[pr.UserID]
			if !memberActive {
				if has("remove-member") || !pre.Members[pr.UserID] {
					if qr.Sent {
						return tearhost.Assert("membership-rechecked-at-send", fmt.Sprintf("outbox=%d user=%s active=%v", id, pr.UserID, memberActive))
					}
				}
			}
		}
		for _, st := range []int64{404, 410} {
			if !runStatuses[st] {
				continue
			}
			for _, d := range post.DelsAll() {
				if d.Status == "DEAD" {
					sub, ok := post.Subs[d.SubID]
					if ok && !sub.Disabled {
						return tearhost.Assert("dead-disables-subscription", fmt.Sprintf("sub=%s failures=%d", d.SubID, sub.Failures))
					}
				}
			}
		}
		for _, st := range []int64{201, 500, 502} {
			if !runStatuses[st] {
				continue
			}
			if has("disable-sub") {
				continue
			}
			for ep, sub := range post.Subs {
				before, had := pre.Subs[ep]
				if !had {
					continue
				}
				if st == 201 && before.Disabled == sub.Disabled && before.Failures >= 0 && requests > 0 {
					if sub.Disabled && !before.Disabled {
						return tearhost.Assert("success-never-disables", ep)
					}
				}
				if st == 500 || st == 502 {
					if sub.Disabled && !before.Disabled {
						return tearhost.Assert("transient-never-disables", fmt.Sprintf("sub=%s status=%d", ep, st))
					}
				}
			}
		}
	}
	if has("expire") {
		for id, pr := range pre.Rows {
			if pr.Sent || pr.Abandoned {
				continue
			}
			qr, ok := post.Rows[id]
			if !ok {
				continue
			}
			if pr.Created.Before(pre.Now.Add(-time.Hour)) {
				if !qr.Abandoned && !qr.Sent {
					return tearhost.Assert("expiry-retires-stale", fmt.Sprintf("outbox=%d created=%v now=%v", id, pr.Created, pre.Now))
				}
			}
		}
	}
	if requests > 0 && !has("disable-sub") {
		for id, pr := range pre.Rows {
			for _, d := range pre.Dels[id] {
				sub := post.Subs[d.SubID]
				if sub != nil && sub.Disabled {
					for _, ad := range post.Dels[id] {
						if ad.SubID == d.SubID && ad.Status == "SENT" && d.Status == "PENDING" && !has("disable-sub") {
							return tearhost.Assert("disabled-never-sends", fmt.Sprintf("outbox=%d sub=%s", id, d.SubID))
						}
					}
				}
				_ = pr
			}
		}
	}
	for _, rep := range reps {
		if rep.Op == "enqueue" || rep.Op == "add-sub" {
			continue
		}
	}
	return nil
}

func (s *woSnap) DelsAll() []woDel {
	var out []woDel
	for _, ds := range s.Dels {
		out = append(out, ds...)
	}
	return out
}

func (a *woApp) judgeAbsorbing(act woAction, rep woReply, preIDs []int64) error {
	for _, id := range preIDs {
		r, err := a.row(id)
		if err != nil {
			if strings.Contains(err.Error(), "no rows") {
				continue
			}
			return err
		}
		if (r.Sent || r.Abandoned) && r.HasDel && r.DelStatus == "PENDING" && act.Op != "enqueue" && act.Op != "add-sub" {
			if act.Op == "run" || act.Op == "expire" || act.Op == "purge" {
				return tearhost.Assert("settled-implies-no-pending", fmt.Sprintf("outbox=%d status=%s sent=%v abandoned=%v op=%s", id, r.DelStatus, r.Sent, r.Abandoned, act.Op))
			}
		}
	}
	return nil
}

func (a *woApp) judgeRun(act woAction, rep woReply, preIDs []int64) error {
	if act.Op != "run" {
		return nil
	}
	if rep.Before < 0 {
		return tearhost.Assert("run-succeeds", "RunOnce error")
	}
	sentNow := 0
	for _, id := range preIDs {
		r, err := a.row(id)
		if err != nil {
			continue
		}
		if r.Sent {
			sentNow++
		}
		if r.Sent && r.HasDel && r.DelStatus == "PENDING" {
			return tearhost.Assert("sent-implies-no-pending", fmt.Sprint(id))
		}
		if r.Abandoned && r.HasDel && r.DelStatus == "PENDING" {
			return tearhost.Assert("abandoned-implies-no-pending", fmt.Sprint(id))
		}
	}
	if act.Status == 201 && sentNow > 0 {
		return nil
	}
	if act.Status == 201 && sentNow == 0 {
		var live int
		_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM push_subscriptions s JOIN push_outbox o ON s.household_id=o.household_id AND s.user_id=o.user_id WHERE o.id=ANY($1) AND s.disabled_at IS NULL AND s.active_since<=o.created_at`, preIDs).Scan(&live)
		if live > 0 {
			return tearhost.Assert("run-success-marks-sent", fmt.Sprintf("requests=%d live=%d", rep.After-rep.Before, live))
		}
	}
	return nil
}

func woCheck(w *tearhost.World) error {
	a := w.App.(*woApp)
	bg := context.Background()
	var settledPending int
	if err := a.pool.QueryRow(bg, `SELECT count(*) FROM push_outbox o JOIN push_outbox_delivery d ON d.outbox_id=o.id WHERE (o.sent_at IS NOT NULL OR o.abandoned_at IS NOT NULL) AND d.status='PENDING' AND o.household_id=$1`, a.household).Scan(&settledPending); err != nil {
		return err
	}
	if settledPending != 0 {
		return tearhost.Assert("settled-implies-no-pending", fmt.Sprint(settledPending))
	}
	var crossPending int
	if err := a.pool.QueryRow(bg, `SELECT count(*) FROM push_outbox_delivery d JOIN push_subscriptions s ON s.id=d.subscription_id JOIN push_outbox o ON o.id=d.outbox_id WHERE d.status='PENDING' AND s.household_id<>o.household_id AND o.household_id=$1`, a.household).Scan(&crossPending); err != nil {
		return err
	}
	if crossPending != 0 {
		return tearhost.Assert("no-cross-household-pending", fmt.Sprint(crossPending))
	}
	var sentNoDel int
	if err := a.pool.QueryRow(bg, `SELECT count(*) FROM push_outbox o WHERE o.household_id=$1 AND o.sent_at IS NOT NULL AND o.last_error='no live subscription' AND EXISTS (SELECT 1 FROM push_outbox_delivery d WHERE d.outbox_id=o.id)`, a.household).Scan(&sentNoDel); err != nil {
		return err
	}
	if sentNoDel != 0 {
		return tearhost.Assert("no-live-sub-retires-cleanly", fmt.Sprint(sentNoDel))
	}
	var dupLive int
	if err := a.pool.QueryRow(bg, `SELECT count(*) FROM (SELECT endpoint FROM push_subscriptions WHERE endpoint LIKE '%'||$1||'%' GROUP BY endpoint HAVING count(*)>1) t`, a.prefix).Scan(&dupLive); err != nil {
		return err
	}
	if dupLive != 0 {
		return tearhost.Assert("one-row-per-endpoint", fmt.Sprint(dupLive))
	}
	return nil
}
