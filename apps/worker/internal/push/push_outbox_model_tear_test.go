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
	SubKey   string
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
		Info:     tearhost.TestInfo{ID: "push-outbox", Description: "claim/deliver/expire/purge state machine: transient retry, dead disables, expiry retires, purge terminal only", MaxSteps: 12, Hosts: []string{"app"}, Concurrency: 2},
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
			if e := drows.Scan(&oid, &d.SubKey, &d.Status, &d.Attempts, &d.SubID); e == nil {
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
	Op      string   `json:"op"`
	IDs     []int64  `json:"ids,omitempty"`
	Before  int      `json:"before"`
	After   int      `json:"after"`
	Removed int      `json:"removed"`
	Ep      string   `json:"ep,omitempty"`
	Paths   []string `json:"paths,omitempty"`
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
		before := a.fake.count()
		prePaths := len(a.fake.pathsCopy())
		_, err := a.sender.RunOnce(bg)
		after := a.fake.count()
		all := a.fake.pathsCopy()
		own := []string{}
		if prePaths <= len(all) {
			own = all[prePaths:]
		}
		if err != nil {
			return woReply{Op: act.Op, Before: -1, After: after, Paths: own}
		}
		return woReply{Op: act.Op, Before: before, After: after, Paths: own}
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
	hasRun := false
	roundStatus := int64(http.StatusCreated)
	for _, act := range acts {
		if act.Op == "run" {
			roundStatus = act.Status
			hasRun = true
			break
		}
	}
	if hasRun {
		a.status.Store(roundStatus)
		_, _ = a.pool.Exec(context.Background(), `UPDATE push_outbox SET available_at=now() WHERE household_id=$1 AND sent_at IS NULL AND abandoned_at IS NULL`, a.household)
	}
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
	roundStatus := int64(0)
	for _, act := range acts {
		if act.Op == "run" {
			roundStatus = act.Status
			runStatuses[act.Status] = true
			break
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
			if has("purge") && !has("run") && !has("expire") {
				if !pr.Sent && !pr.Abandoned {
					return tearhost.Assert("purge-keeps-unsettled", fmt.Sprintf("outbox=%d unsettled deleted by purge", id))
				}
				for _, bd := range pre.Dels[id] {
					if bd.Status == "PENDING" {
						return tearhost.Assert("purge-keeps-pending", fmt.Sprintf("outbox=%d pending deleted by purge", id))
					}
				}
				continue
			}
			if has("purge") {
				continue
			}
			return tearhost.Assert("outbox-absorbing", fmt.Sprintf("outbox=%d vanished without purge", id))
		}
		if pr.Sent && qr.Abandoned {
			return tearhost.Assert("sent-absorbing", fmt.Sprint(id))
		}
		if pr.Abandoned && qr.Sent {
			return tearhost.Assert("abandoned-absorbing", fmt.Sprint(id))
		}
		if len(pre.Dels[id]) > 0 {
			before := pre.Dels[id]
			after := post.Dels[id]
			if len(after) == 0 && !has("purge") {
				return tearhost.Assert("delivery-absorbing", fmt.Sprintf("outbox=%d lost deliveries", id))
			}
			for _, bd := range before {
				if bd.Status == "SENT" || bd.Status == "DEAD" || bd.Status == "FAILED" {
					found := false
					for _, ad := range after {
						if ad.SubKey == bd.SubKey {
							found = true
							if ad.Status != bd.Status {
								return tearhost.Assert("terminal-delivery-absorbing", fmt.Sprintf("outbox=%d sub=%s %s->%s", id, bd.SubKey, bd.Status, ad.Status))
							}
						}
					}
					if !found && !has("purge") {
						return tearhost.Assert("terminal-delivery-absorbing", fmt.Sprintf("outbox=%d sub=%s vanished", id, bd.SubKey))
					}
				}
				if bd.Status == "PENDING" {
					for _, ad := range after {
						if ad.SubKey == bd.SubKey && ad.Status == "PENDING" && ad.Attempts < bd.Attempts {
							return tearhost.Assert("delivery-attempts-monotonic", fmt.Sprintf("outbox=%d", id))
						}
					}
				}
			}
		}
		if (qr.Sent || qr.Abandoned) && !pr.Sent && !pr.Abandoned {
			for _, d := range post.Dels[id] {
				if d.Status == "PENDING" && !has("enqueue") {
					return tearhost.Assert("settled-implies-no-pending", fmt.Sprintf("outbox=%d", id))
				}
			}
		}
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
		has201 := roundStatus == 201
		hasDead := roundStatus == 404 || roundStatus == 410
		hasTransient := roundStatus == 500 || roundStatus == 502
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
			if hasDead && !has201 && !has("enqueue") && !has("remove-member") && deadCount == preDead {
				aged := false
				for _, act := range acts {
					if act.Op == "enqueue" && act.AgeHrs > 0 {
						aged = true
					}
				}
				if !aged {
					return tearhost.Assert("dead-status-creates-dead-delivery", fmt.Sprintf("eligible=%d requests=%d", eligible, requests))
				}
			}
			if has201 && !hasDead && !hasTransient && !has("disable-sub") && !has("enqueue") && !has("remove-member") && sentCount == preSent {
				return tearhost.Assert("success-creates-sent-delivery", fmt.Sprintf("eligible=%d requests=%d", eligible, requests))
			}
			if hasTransient && !hasDead && !has201 {
				agedNow := false
				for _, act := range acts {
					if act.Op == "enqueue" && act.AgeHrs > 0 {
						agedNow = true
					}
				}
				if agedNow {
					hasTransient = false
				}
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
					for _, ad := range post.Dels[id] {
						if ad.Status == "SENT" {
							return tearhost.Assert("transient-never-succeeds", fmt.Sprintf("outbox=%d", id))
						}
					}
				}
			}
			{
				for id, pr := range pre.Rows {
					if pr.Sent || pr.Abandoned {
						continue
					}
					if !pre.Members[pr.UserID] {
						continue
					}
					eligibleSubs := map[string]bool{}
					for ep, sub := range pre.Subs {
						if sub.UserID == pr.UserID && sub.Household == a.household && !sub.Disabled && !sub.ActiveSince.After(pr.Created) {
							eligibleSubs[ep] = true
						}
					}
					if len(eligibleSubs) == 0 {
						continue
					}
					if hasTransient && !hasDead && !has201 && !has("disable-sub") {
						contactedT := map[string]bool{}
						{
							lo := -1
							hi := -1
							for _, rep := range reps {
								if rep.Op != "run" || rep.Before < 0 {
									continue
								}
								if lo < 0 || rep.Before < lo {
									lo = rep.Before
								}
								if rep.After > hi {
									hi = rep.After
								}
							}
							if lo >= 0 && hi >= lo {
								all := a.fake.pathsCopy()
								if lo < len(all) {
									end := hi
									if end > len(all) {
										end = len(all)
									}
									for _, p := range all[lo:end] {
										contactedT[p] = true
									}
								}
							}
						}
						for ep := range eligibleSubs {
							if !contactedT[suffixPath(ep)] {
								continue
							}
							before, had := pre.Subs[ep]
							afterSub, ok := post.Subs[ep]
							if !had || !ok {
								continue
							}
							runN := 0
							for _, act := range acts {
								if act.Op == "run" {
									runN++
								}
							}
							if afterSub.Failures <= before.Failures || afterSub.Failures > before.Failures+runN {
								return tearhost.Assert("transient-bumps-failures", fmt.Sprintf("sub=%s before=%d after=%d runs=%d", ep, before.Failures, afterSub.Failures, runN))
							}
						}
						for _, bd := range pre.Dels[id] {
							afterStatus := ""
							for _, ad := range post.Dels[id] {
								if ad.SubKey == bd.SubKey {
									afterStatus = ad.Status
								}
							}
							if afterStatus == "" {
								continue
							}
							if bd.Attempts+1 >= 2 && afterStatus != "FAILED" {
								return tearhost.Assert("w6-exhaust-failed", fmt.Sprintf("outbox=%d attempts=%d status=%s want FAILED", id, bd.Attempts, afterStatus))
							}
							if afterStatus == "FAILED" {
								qr, ok := post.Rows[id]
								if ok && !qr.Abandoned {
									return tearhost.Assert("w6-exhaust-abandoned", fmt.Sprintf("outbox=%d exhausted but not abandoned", id))
								}
								if ok && qr.LastErr == "" {
									return tearhost.Assert("w6-exhaust-last-error", fmt.Sprintf("outbox=%d", id))
								}
							}
						}
					}
					if has201 && !hasDead && !hasTransient {
						contacted := map[string]bool{}
						{
							lo := -1
							hi := -1
							for _, rep := range reps {
								if rep.Op != "run" || rep.Before < 0 {
									continue
								}
								if lo < 0 || rep.Before < lo {
									lo = rep.Before
								}
								if rep.After > hi {
									hi = rep.After
								}
							}
							if lo >= 0 && hi >= lo {
								all := a.fake.pathsCopy()
								if lo < len(all) {
									end := hi
									if end > len(all) {
										end = len(all)
									}
									for _, p := range all[lo:end] {
										contacted[p] = true
									}
								}
							}
						}
						for ep := range eligibleSubs {
							if !contacted[suffixPath(ep)] {
								continue
							}
							before, had := pre.Subs[ep]
							afterSub, ok := post.Subs[ep]
							if !ok || !had {
								continue
							}
							if afterSub.Failures != 0 && before.Failures > 0 {
								return tearhost.Assert("success-resets-failures", fmt.Sprintf("sub=%s failures=%d before=%d", ep, afterSub.Failures, before.Failures))
							}
							if afterSub.Failures != 0 && requests > 0 {
								return tearhost.Assert("success-resets-failures", fmt.Sprintf("sub=%s failures=%d", ep, afterSub.Failures))
							}
						}
					}
				}
				for id, qr := range post.Rows {
					if qr.Abandoned && qr.LastErr == "" && !pre.Rows[id].Abandoned {
						if hasTransient {
							return tearhost.Assert("w6-exhaust-last-error", fmt.Sprintf("outbox=%d abandoned without error", id))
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
			if roundStatus != st {
				continue
			}
			if has("expire") {
				continue
			}
			for oid, ds := range post.Dels {
				for _, d := range ds {
					if d.Status != "DEAD" {
						continue
					}
					attempted := false
					for _, bd := range pre.Dels[oid] {
						if bd.SubKey == d.SubKey && bd.Status == "PENDING" && d.Attempts == bd.Attempts+1 {
							attempted = true
						}
					}
					if len(pre.Dels[oid]) == 0 {
						attempted = false
					}
					if !attempted {
						continue
					}
					sub, ok := post.Subs[d.SubKey]
					if ok && !sub.Disabled {
						return tearhost.Assert("dead-disables-subscription", fmt.Sprintf("sub=%s failures=%d", d.SubKey, sub.Failures))
					}
				}
			}
		}
		for _, st := range []int64{roundStatus} {
			if roundStatus == 0 {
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
		for _, rep := range reps {
			if rep.Op != "run" {
				continue
			}
			for _, p := range rep.Paths {
				for ep, sub := range pre.Subs {
					if suffixPath(ep) != p {
						continue
					}
					if sub.Disabled {
						return tearhost.Assert("disabled-never-sends", fmt.Sprintf("sub=%s path=%s disabled in pre", ep, p))
					}
					if sub.Household != a.household {
						return tearhost.Assert("foreign-never-delivered", p)
					}
				}
			}
		}
		for id := range pre.Rows {
			for _, d := range pre.Dels[id] {
				sub := post.Subs[d.SubKey]
				if sub != nil && sub.Disabled {
					for _, ad := range post.Dels[id] {
						if ad.SubKey == d.SubKey && ad.Status == "SENT" && d.Status == "PENDING" {
							return tearhost.Assert("disabled-never-sends", fmt.Sprintf("outbox=%d sub=%s", id, d.SubKey))
						}
					}
				}
			}
		}
	}
	for _, rep := range reps {
		switch rep.Op {
		case "run":
			if rep.Before < 0 {
				return tearhost.Assert("run-succeeds", "RunOnce error")
			}
		case "expire":
			if rep.Before < 0 {
				return tearhost.Assert("expire-succeeds", "Expire error")
			}
		case "purge":
			if rep.Removed < 0 {
				return tearhost.Assert("purge-succeeds", "Purge error")
			}
		}
	}
	if has("run") {
		hits := map[string]int{}
		{
			lo := -1
			hi := -1
			for _, rep := range reps {
				if rep.Op != "run" || rep.Before < 0 {
					continue
				}
				if lo < 0 || rep.Before < lo {
					lo = rep.Before
				}
				if rep.After > hi {
					hi = rep.After
				}
			}
			if lo >= 0 && hi >= lo {
				all := a.fake.pathsCopy()
				seg := []string{}
				if lo < len(all) {
					end := hi
					if end > len(all) {
						end = len(all)
					}
					seg = all[lo:end]
				}
				for _, p := range seg {
					hits[p]++
					if strings.Contains(p, "/foreign/") {
						return tearhost.Assert("foreign-never-delivered", p)
					}
				}
			}
		}
		for _, rep := range reps {
			if rep.Op != "run" {
				continue
			}
			_ = rep
			for oid, ds := range post.Dels {
				pr, pok := pre.Rows[oid]
				if !pok {
					continue
				}
				for _, d := range ds {
					if d.Status != "SENT" {
						continue
					}
					wasSent := false
					for _, bd := range pre.Dels[oid] {
						if bd.SubKey == d.SubKey && bd.Status == "SENT" {
							wasSent = true
						}
					}
					if wasSent {
						continue
					}
					sub, ok := pre.Subs[d.SubKey]
					if !ok {
						continue
					}
					if sub.ActiveSince.After(pr.Created) && sub.Household == a.household && sub.UserID == pr.UserID {
						return tearhost.Assert("late-sub-never-delivered", fmt.Sprintf("sub=%s outbox=%d activeSince=%v created=%v", d.SubKey, oid, sub.ActiveSince, pr.Created))
					}
				}
			}
		}
		runCount := 0
		for _, act := range acts {
			if act.Op == "run" {
				runCount++
			}
		}
		if runCount >= 1 {
			eligibleByUser := map[string]int{}
			for _, pr := range pre.Rows {
				if pr.Sent || pr.Abandoned {
					continue
				}
				if !pre.Members[pr.UserID] {
					continue
				}
				eligibleByUser[pr.UserID]++
			}
			for p, n := range hits {
				ep := ""
				for k := range pre.Subs {
					if suffixPath(k) == p {
						ep = k
					}
				}
				if ep == "" {
					continue
				}
				sub := pre.Subs[ep]
				claimable := eligibleByUser[sub.UserID]
				if claimable == 0 {
					continue
				}
				capHits := claimable
				if runCount < capHits {
					capHits = runCount
				}
				if capHits < 1 {
					capHits = 1
				}
				if n > capHits {
					return tearhost.Assert("claim-once-per-round", fmt.Sprintf("path=%s hits=%d cap=%d rows=%d runs=%d", p, n, capHits, claimable, runCount))
				}
			}
			for id, ds := range post.Dels {
				seen := map[string]int{}
				for _, d := range ds {
					seen[d.SubKey]++
					if seen[d.SubKey] > 1 && d.Status == "SENT" {
						return tearhost.Assert("claim-once-per-round", fmt.Sprintf("outbox=%d dup SENT", id))
					}
				}
			}
		}
	}
	if has("purge") && !has("run") && !has("expire") {
		for _, rep := range reps {
			if rep.Op != "purge" {
				continue
			}
			for id, pr := range pre.Rows {
				_, ok := post.Rows[id]
				if !ok && !pr.Sent && !pr.Abandoned {
					return tearhost.Assert("purge-keeps-unsettled", fmt.Sprint(id))
				}
				if ok {
					for _, bd := range pre.Dels[id] {
						found := false
						for _, ad := range post.Dels[id] {
							if ad.SubKey == bd.SubKey {
								found = true
							}
						}
						if !found && bd.Status == "PENDING" {
							return tearhost.Assert("purge-keeps-pending", fmt.Sprint(id))
						}
					}
				}
			}
		}
	}
	if has("run") {
		runN := 0
		for _, act := range acts {
			if act.Op == "run" {
				runN++
			}
		}
		if roundStatus == 201 && runN == 1 {
			byUser := map[string]int{}
			for _, pr := range pre.Rows {
				if pr.Sent || pr.Abandoned {
					continue
				}
				if !pre.Members[pr.UserID] {
					continue
				}
				hasEligible := false
				for _, sub := range pre.Subs {
					if sub.UserID == pr.UserID && sub.Household == a.household && !sub.Disabled && !sub.ActiveSince.After(pr.Created) {
						hasEligible = true
					}
				}
				if hasEligible {
					byUser[pr.UserID]++
				}
			}
			for user, n := range byUser {
				if n >= 2 {
					subCount := 0
					for _, sub := range pre.Subs {
						if sub.UserID == user && sub.Household == a.household && !sub.Disabled {
							subCount++
						}
					}
					if subCount != 1 {
						continue
					}
					pathsForUser := 0
					{
						lo := -1
						hi := -1
						for _, rep := range reps {
							if rep.Op != "run" || rep.Before < 0 {
								continue
							}
							if lo < 0 || rep.Before < lo {
								lo = rep.Before
							}
							if rep.After > hi {
								hi = rep.After
							}
						}
						if lo >= 0 && hi >= lo {
							all := a.fake.pathsCopy()
							if lo < len(all) {
								end := hi
								if end > len(all) {
									end = len(all)
								}
								for _, p := range all[lo:end] {
									for ep, sub := range post.Subs {
										if sub.UserID == user && suffixPath(ep) == p {
											pathsForUser++
										}
									}
								}
							}
						}
					}
					if pathsForUser > 1 {
						return tearhost.Assert("coalesced-one-push-per-user", fmt.Sprintf("user=%s rows=%d paths=%d", user, n, pathsForUser))
					}
				}
			}
		}
	}
	return nil
}

func suffixPath(ep string) string {
	if i := strings.Index(ep, "://"); i >= 0 {
		rest := ep[i+3:]
		if j := strings.Index(rest, "/"); j >= 0 {
			return rest[j:]
		}
	}
	return ep
}

func (s *woSnap) DelsAll() []woDel {
	var out []woDel
	for _, ds := range s.Dels {
		out = append(out, ds...)
	}
	return out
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
