package push

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/api/internal/auth"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type paApp struct {
	pool      *pgxpool.Pool
	handler   *Handler
	hhA, hhB  string
	userA     string
	userB     string
	prefix    string
	eps       []string
	p256dhA   string
	authA     string
	p256dhB   string
	authB     string
	vapidPriv string
}

type paState struct {
	Rounds int `json:"rounds"`
}

type paAction struct {
	Op     string `json:"op"`
	Who    int64  `json:"who"`
	EpIdx  int64  `json:"epIdx"`
	Bad    int64  `json:"bad"`
	Kind   int64  `json:"kind"`
	LimIdx int64  `json:"limIdx"`
	OffIdx int64  `json:"offIdx"`
}

type paReply struct {
	Op      string   `json:"op"`
	Status  int      `json:"status"`
	Code    string   `json:"code,omitempty"`
	Enabled bool     `json:"enabled"`
	HasPub  bool     `json:"hasPub"`
	Eps     []string `json:"eps,omitempty"`
	Active  []bool   `json:"active,omitempty"`
	NextOff any      `json:"nextOff,omitempty"`
	Total   int      `json:"total"`
}

type paRow struct {
	Exists    bool
	ID        string
	UserID    string
	Household string
	P256dh    string
	Disabled  bool
	Failures  int
	LastSeen  string
}

func init() {
	RegisterTear(paDef())
}

func paDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:     tearhost.TestInfo{ID: "push-api", Description: "public key degradation, subscribe/list/unsubscribe/heartbeat scoped to caller, endpoint conflicts, SSRF and key validation", MaxSteps: 12, Hosts: []string{"app"}, Concurrency: 2},
		NewState: func() any { return &paState{} },
		Open:     paOpen,
		Close:    func(app any) error { app.(*paApp).pool.Close(); return nil },
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*paApp)
			var n int
			_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM push_subscriptions WHERE household_id=$1`, a.hhA).Scan(&n)
			b, _ := json.Marshal(map[string]any{"subsA": n})
			return b
		},
		Choices: paChoices,
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := paRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: paRound,
		Check: paCheck,
	}
}

func paKeys() (string, string) {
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

func paOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		return nil, err
	}
	fail := func(e error) (any, error) { pool.Close(); return nil, e }
	tr := testsupport.NewTrial(ctx, "push-api")
	bg := context.Background()
	q := func(sql string, args ...any) (string, error) {
		var id string
		err := pool.QueryRow(bg, sql, args...).Scan(&id)
		return id, err
	}
	a := &paApp{pool: pool, prefix: tr.Prefix}
	if a.hhA, err = q(`INSERT INTO household(name) VALUES($1) RETURNING id`, tr.Prefix+"-a"); err != nil {
		return fail(err)
	}
	if a.hhB, err = q(`INSERT INTO household(name) VALUES($1) RETURNING id`, tr.Prefix+"-b"); err != nil {
		return fail(err)
	}
	member := func(hh string) (string, error) {
		user, e := q(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Push','unused') RETURNING id`, fmt.Sprintf("%s-%s-%d@example.test", tr.Prefix, hh[:8], time.Now().UnixNano()))
		if e != nil {
			return "", e
		}
		if _, e := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, hh, user); e != nil {
			return "", e
		}
		return user, nil
	}
	if a.userA, err = member(a.hhA); err != nil {
		return fail(err)
	}
	if a.userB, err = member(a.hhB); err != nil {
		return fail(err)
	}
	a.p256dhA, a.authA = paKeys()
	a.p256dhB, a.authB = paKeys()
	vkey, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return fail(err)
	}
	a.vapidPriv = base64.RawURLEncoding.EncodeToString(vkey.Bytes())
	a.handler = NewHandler(pool, a.vapidPriv, "mailto:test@example.invalid")
	for i := 0; i < 4; i++ {
		a.eps = append(a.eps, fmt.Sprintf("https://1.1.1.1/p/%s-%d", tr.Prefix, i))
	}
	return a, nil
}

func paChoices(w *tearhost.World) ([]tearhost.Choice, error) {
	return []tearhost.Choice{
		tearhost.Generated("subscribe", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("subscribe")},
			tearhost.GenField{Name: "who", Gen: tearhost.GElement(int64(0), int64(0), int64(1), int64(2))},
			tearhost.GenField{Name: "epIdx", Gen: tearhost.GInt(0, 3)},
			tearhost.GenField{Name: "bad", Gen: tearhost.GElement(int64(0), int64(0), int64(0), int64(1), int64(5), int64(6), int64(7), int64(2), int64(3), int64(4))},
		), 4),
		tearhost.Generated("unsubscribe", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("unsubscribe")},
			tearhost.GenField{Name: "who", Gen: tearhost.GElement(int64(0), int64(1), int64(3))},
			tearhost.GenField{Name: "epIdx", Gen: tearhost.GInt(0, 3)},
			tearhost.GenField{Name: "bad", Gen: tearhost.GElement(int64(0), int64(0), int64(8), int64(9))},
		), 2),
		tearhost.Generated("heartbeat", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("heartbeat")},
			tearhost.GenField{Name: "who", Gen: tearhost.GElement(int64(0), int64(1), int64(3))},
			tearhost.GenField{Name: "epIdx", Gen: tearhost.GInt(0, 3)},
			tearhost.GenField{Name: "bad", Gen: tearhost.GElement(int64(0), int64(0), int64(9))},
		), 1),
		tearhost.Generated("list", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("list")},
			tearhost.GenField{Name: "who", Gen: tearhost.GElement(int64(0), int64(1), int64(2))},
			tearhost.GenField{Name: "limIdx", Gen: tearhost.GElement(int64(0), int64(0), int64(1), int64(2), int64(3), int64(4))},
			tearhost.GenField{Name: "offIdx", Gen: tearhost.GElement(int64(0), int64(0), int64(1), int64(2), int64(3))},
		), 2),
		tearhost.Generated("list-filter", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("list-filter")},
			tearhost.GenField{Name: "epIdx", Gen: tearhost.GInt(0, 3)},
		), 2),
		tearhost.Generated("pubkey", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("pubkey")},
			tearhost.GenField{Name: "kind", Gen: tearhost.GElement(int64(0), int64(1), int64(1), int64(2))},
		), 1),
	}, nil
}

func (a *paApp) principal(who int64) auth.Principal {
	switch who {
	case 0:
		return auth.Principal{UserID: a.userA, HouseholdID: a.hhA, HouseholdRole: "OWNER", HasHousehold: true}
	case 1:
		return auth.Principal{UserID: a.userB, HouseholdID: a.hhB, HouseholdRole: "OWNER", HasHousehold: true}
	case 2:
		return auth.Principal{UserID: a.userA, HasHousehold: false}
	default:
		return auth.Principal{HasHousehold: false}
	}
}

func (a *paApp) ep(act paAction) string {
	if int(act.EpIdx) < 0 || int(act.EpIdx) >= len(a.eps) {
		return a.eps[0]
	}
	return a.eps[act.EpIdx]
}

func (a *paApp) row(ep string) (*paRow, error) {
	r := &paRow{}
	err := a.pool.QueryRow(context.Background(), `SELECT id::text,user_id::text,household_id::text,p256dh,disabled_at IS NOT NULL,failure_count,last_seen_at::text FROM push_subscriptions WHERE endpoint=$1`, ep).
		Scan(&r.ID, &r.UserID, &r.Household, &r.P256dh, &r.Disabled, &r.Failures, &r.LastSeen)
	if err != nil {
		if strings.Contains(err.Error(), "no rows") {
			return r, nil
		}
		return nil, err
	}
	r.Exists = true
	return r, nil
}

func (a *paApp) serve(p auth.Principal, handle func(http.ResponseWriter, *http.Request), method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req = req.WithContext(auth.ContextWithPrincipal(req.Context(), p))
	rec := httptest.NewRecorder()
	handle(rec, req)
	return rec
}

func (a *paApp) callerKeys(who int64) (string, string) {
	if who == 1 {
		return a.p256dhB, a.authB
	}
	return a.p256dhA, a.authA
}

func (a *paApp) do(act paAction) paReply {
	switch act.Op {
	case "pubkey":
		var h *Handler
		switch act.Kind {
		case 1:
			h = NewHandler(nil, a.vapidPriv, "mailto:test@example.invalid")
		case 2:
			h = NewHandler(nil, a.vapidPriv, "not-a-subject")
		default:
			h = NewHandler(nil, "", "")
		}
		rec := httptest.NewRecorder()
		h.PublicKey(rec, httptest.NewRequest(http.MethodGet, "/api/v1/push/public-key", nil))
		var payload map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &payload)
		_, hasPub := payload["publicKey"]
		enabled, _ := payload["enabled"].(bool)
		return paReply{Op: act.Op, Status: rec.Code, Enabled: enabled, HasPub: hasPub}
	case "subscribe":
		ep := a.ep(act)
		p256dh, authSecret := a.callerKeys(act.Who)
		bodyStr := ""
		switch act.Bad {
		case 1:
			ep = strings.Replace(ep, "https://", "http://", 1)
		case 2:
			ep = "https://127.0.0.1/p/" + a.prefix
		case 3:
			p256dh = "bad"
		case 4:
			if raw, err := base64.RawURLEncoding.DecodeString(p256dh); err == nil {
				p256dh = base64.URLEncoding.EncodeToString(raw)
			}
		case 5:
			bodyStr = "{not json"
		case 6:
			bodyStr = strings.Repeat("x", 9000)
		case 7:
			ep = ""
		}
		var bodyBytes []byte
		if bodyStr != "" {
			bodyBytes = []byte(bodyStr)
		} else {
			bodyBytes, _ = json.Marshal(map[string]any{"endpoint": ep, "keys": map[string]string{"p256dh": p256dh, "auth": authSecret}})
		}
		rec := a.serve(a.principal(act.Who), a.handler.Subscribe, http.MethodPost, "/api/v1/push/subscriptions", string(bodyBytes))
		var payload struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &payload)
		return paReply{Op: act.Op, Status: rec.Code, Code: payload.Code}
	case "unsubscribe":
		bodyStr := ""
		if act.Bad == 8 {
			bodyStr = "{not json"
		} else if act.Bad == 9 {
			b, _ := json.Marshal(map[string]string{"endpoint": ""})
			bodyStr = string(b)
		} else {
			b, _ := json.Marshal(map[string]string{"endpoint": a.ep(act)})
			bodyStr = string(b)
		}
		rec := a.serve(a.principal(act.Who), a.handler.Unsubscribe, http.MethodDelete, "/api/v1/push/subscriptions", bodyStr)
		return paReply{Op: act.Op, Status: rec.Code}
	case "heartbeat":
		bodyStr := ""
		if act.Bad == 8 || act.Bad == 9 {
			b, _ := json.Marshal(map[string]string{"endpoint": ""})
			bodyStr = string(b)
		} else {
			b, _ := json.Marshal(map[string]string{"endpoint": a.ep(act)})
			bodyStr = string(b)
		}
		rec := a.serve(a.principal(act.Who), a.handler.Heartbeat, http.MethodPost, "/api/v1/push/subscriptions/heartbeat", bodyStr)
		return paReply{Op: act.Op, Status: rec.Code}
	case "list":
		_, hh := a.whoHH(act.Who)
		qs := limValues[act.LimIdx]
		off := strings.TrimPrefix(offValues[act.OffIdx], "&")
		if off != "" {
			if qs == "" {
				qs = "?"
			} else {
				qs += "&"
			}
			qs += off
		}
		rec := a.serve(a.principal(act.Who), a.handler.List, http.MethodGet, "/api/v1/push/subscriptions"+qs, "")
		reply := paReply{Op: act.Op, Status: rec.Code}
		if rec.Code == http.StatusOK {
			var payload struct {
				Subscriptions []subscriptionView `json:"subscriptions"`
				NextOffset    any                `json:"nextOffset"`
			}
			if json.Unmarshal(rec.Body.Bytes(), &payload) == nil {
				for _, s := range payload.Subscriptions {
					reply.Eps = append(reply.Eps, s.Endpoint)
					reply.Active = append(reply.Active, s.Active)
				}
				reply.Total = len(payload.Subscriptions)
				reply.NextOff = payload.NextOffset
			}
			_ = hh
		}
		return reply
	case "list-filter":
		qs := "?endpoint=" + url.QueryEscape("  "+a.ep(act)+"  ")
		rec := a.serve(a.principal(0), a.handler.List, http.MethodGet, "/api/v1/push/subscriptions"+qs, "")
		reply := paReply{Op: act.Op, Status: rec.Code}
		if rec.Code == http.StatusOK {
			var payload struct {
				Subscriptions []subscriptionView `json:"subscriptions"`
			}
			if json.Unmarshal(rec.Body.Bytes(), &payload) == nil {
				for _, s := range payload.Subscriptions {
					reply.Eps = append(reply.Eps, s.Endpoint)
					reply.Active = append(reply.Active, s.Active)
				}
				reply.Total = len(payload.Subscriptions)
			}
		}
		return reply
	}
	return paReply{Op: act.Op, Status: -1}
}

func (a *paApp) whoHH(who int64) (string, string) {
	if who == 1 {
		return a.userB, a.hhB
	}
	return a.userA, a.hhA
}

var limValues = []string{"", "?limit=1", "?limit=2", "?limit=0", "?limit=201", "?limit=abc"}
var offValues = []string{"", "&offset=0", "&offset=1", "&offset=-1", "&offset=1000001"}

func paRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*paApp)
	w.State.(*paState).Rounds++
	acts := make([]paAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
		if acts[i].LimIdx < 0 || int(acts[i].LimIdx) >= len(limValues) {
			acts[i].LimIdx = 0
		}
		if acts[i].OffIdx < 0 || int(acts[i].OffIdx) >= len(offValues) {
			acts[i].OffIdx = 0
		}
	}
	touched := map[string]int{}
	for _, act := range acts {
		switch act.Op {
		case "subscribe", "unsubscribe", "heartbeat", "list-filter":
			touched[a.ep(act)]++
		}
	}
	pre := map[string]*paRow{}
	for ep := range touched {
		r, err := a.row(ep)
		if err != nil {
			return nil, err
		}
		pre[ep] = r
	}
	replies := make([]paReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = a.do(acts[i])
		}(i)
	}
	wg.Wait()
	for i, act := range acts {
		if err := a.judge(act, replies[i], pre, touched); err != nil {
			return nil, err
		}
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func (a *paApp) judge(act paAction, r paReply, pre map[string]*paRow, touched map[string]int) error {
	switch act.Op {
	case "pubkey":
		want := act.Kind == 1
		if r.Status != http.StatusOK || r.Enabled != want || r.HasPub != want {
			return tearhost.Assert("pubkey-enabled-only-with-full-config", fmt.Sprintf("kind=%d status=%d enabled=%v hasPub=%v", act.Kind, r.Status, r.Enabled, r.HasPub))
		}
	case "subscribe":
		ep := a.ep(act)
		solo := touched[ep] == 1
		valid := act.Bad == 0 || act.Bad == 4
		post, err := a.row(ep)
		if err != nil {
			return err
		}
		before := pre[ep]
		if act.Who == 2 {
			if r.Status != http.StatusForbidden {
				return tearhost.Assert("subscribe-requires-household", fmt.Sprintf("status=%d", r.Status))
			}
			if solo && before.Exists {
				if !post.Exists || post.UserID != before.UserID || post.P256dh != before.P256dh || post.Household != before.Household {
					return tearhost.Assert("subscribe-requires-household", "row changed for no-household caller "+ep)
				}
			}
			return nil
		}
		if !valid {
			if r.Status != http.StatusBadRequest {
				return tearhost.Assert("subscribe-rejects-bad-input", fmt.Sprintf("ep=%s bad=%d status=%d", ep, act.Bad, r.Status))
			}
			if solo && before.Exists && (!post.Exists || post.UserID != before.UserID || post.P256dh != before.P256dh) {
				return tearhost.Assert("subscribe-rejects-bad-input", "row changed on rejected subscribe "+ep)
			}
			return nil
		}
		user, hh := a.whoHH(act.Who)
		wantKey, _ := a.callerKeys(act.Who)
		if before.Exists && (before.UserID != user || before.Household != hh) {
			if solo {
				if r.Status != http.StatusConflict || r.Code != "ENDPOINT_OWNED_BY_ANOTHER_USER" {
					return tearhost.Assert("subscribe-endpoint-conflict", fmt.Sprintf("ep=%s status=%d code=%s", ep, r.Status, r.Code))
				}
				if !post.Exists || post.UserID != before.UserID || post.Household != before.Household || post.P256dh != before.P256dh || post.Disabled != before.Disabled {
					return tearhost.Assert("subscribe-endpoint-conflict", "row stolen or changed "+ep)
				}
			}
			return nil
		}
		if r.Status != http.StatusCreated {
			return tearhost.Assert("subscribe-owner-succeeds", fmt.Sprintf("ep=%s who=%d status=%d code=%s", ep, act.Who, r.Status, r.Code))
		}
		if solo {
			if !post.Exists || post.UserID != user || post.Household != hh || post.Disabled || post.Failures != 0 {
				return tearhost.Assert("subscribe-owner-succeeds", "row state wrong "+ep)
			}
			if before.Exists && post.ID != before.ID {
				return tearhost.Assert("subscribe-idempotent-same-row", ep)
			}
			if act.Bad == 0 && post.P256dh != wantKey {
				return tearhost.Assert("subscribe-owner-succeeds", "key not stored "+ep)
			}
		}
	case "unsubscribe":
		ep := a.ep(act)
		if act.Who == 3 {
			if r.Status != http.StatusForbidden {
				return tearhost.Assert("unsubscribe-requires-auth", fmt.Sprintf("status=%d", r.Status))
			}
			return nil
		}
		if act.Bad == 8 || act.Bad == 9 {
			if r.Status != http.StatusBadRequest {
				return tearhost.Assert("unsubscribe-malformed", fmt.Sprintf("bad=%d status=%d", act.Bad, r.Status))
			}
			return nil
		}
		if r.Status != http.StatusNoContent {
			return tearhost.Assert("unsubscribe-owner-always-204", fmt.Sprintf("ep=%s who=%d status=%d", ep, act.Who, r.Status))
		}
		if touched[ep] != 1 {
			return nil
		}
		post, err := a.row(ep)
		if err != nil {
			return err
		}
		before := pre[ep]
		if !before.Exists {
			return nil
		}
		user, _ := a.whoHH(act.Who)
		if before.UserID == user {
			if !post.Exists || !post.Disabled {
				return tearhost.Assert("unsubscribe-owner-disables", ep)
			}
		} else if !post.Exists || post.Disabled != before.Disabled || post.LastSeen != before.LastSeen || post.UserID != before.UserID {
			return tearhost.Assert("unsubscribe-foreign-noop", ep)
		}
	case "heartbeat":
		ep := a.ep(act)
		if act.Who == 3 {
			if r.Status != http.StatusForbidden {
				return tearhost.Assert("heartbeat-requires-auth", fmt.Sprintf("status=%d", r.Status))
			}
			return nil
		}
		if act.Bad == 9 {
			if r.Status != http.StatusBadRequest {
				return tearhost.Assert("heartbeat-malformed", fmt.Sprintf("status=%d", r.Status))
			}
			return nil
		}
		if r.Status != http.StatusNoContent {
			return tearhost.Assert("heartbeat-always-204", fmt.Sprintf("ep=%s who=%d status=%d", ep, act.Who, r.Status))
		}
		if touched[ep] != 1 {
			return nil
		}
		post, err := a.row(ep)
		if err != nil {
			return err
		}
		before := pre[ep]
		if !before.Exists {
			return nil
		}
		user, _ := a.whoHH(act.Who)
		if before.UserID != user && (!post.Exists || post.LastSeen != before.LastSeen || post.Disabled != before.Disabled) {
			return tearhost.Assert("heartbeat-foreign-noop", ep)
		}
	case "list":
		if act.Who == 2 {
			if r.Status != http.StatusForbidden {
				return tearhost.Assert("list-requires-household", fmt.Sprintf("status=%d", r.Status))
			}
			return nil
		}
		limitBad := act.LimIdx >= 3
		offsetBad := act.OffIdx >= 3
		if limitBad || offsetBad {
			if r.Status != http.StatusBadRequest {
				return tearhost.Assert("list-pagination-bounds", fmt.Sprintf("lim=%d off=%d status=%d", act.LimIdx, act.OffIdx, r.Status))
			}
			return nil
		}
		if r.Status != http.StatusOK {
			return tearhost.Assert("list-succeeds-for-member", fmt.Sprintf("status=%d", r.Status))
		}
		user, _ := a.whoHH(act.Who)
		for i, ep := range r.Eps {
			row, err := a.row(ep)
			if err != nil {
				return err
			}
			if !row.Exists || row.UserID != user {
				return tearhost.Assert("list-only-caller-subscriptions", ep)
			}
			if i < len(r.Active) && r.Active[i] == row.Disabled {
				return tearhost.Assert("list-active-flag", fmt.Sprintf("ep=%s active=%v disabled=%v", ep, r.Active[i], row.Disabled))
			}
		}
		return nil
	case "list-filter":
		if r.Status != http.StatusOK {
			return tearhost.Assert("list-filter-succeeds", fmt.Sprintf("status=%d", r.Status))
		}
		ep := a.ep(act)
		for _, got := range r.Eps {
			if got != ep {
				return tearhost.Assert("list-filter-exact", got)
			}
			row, err := a.row(got)
			if err != nil {
				return err
			}
			if row.Exists && row.UserID != a.userA {
				return tearhost.Assert("list-filter-never-foreign", got)
			}
		}
		if touched[ep] == 1 {
			before := pre[ep]
			want := 0
			if before.Exists && before.UserID == a.userA {
				want = 1
			}
			if r.Total != want {
				return tearhost.Assert("list-filter-exact", fmt.Sprintf("ep=%s got=%d want=%d", ep, r.Total, want))
			}
		}
	}
	return nil
}

func paCheck(w *tearhost.World) error {
	a := w.App.(*paApp)
	bg := context.Background()
	limit, offset := 100, 0
	_ = limit
	_ = offset
	var callerRows int
	if err := a.pool.QueryRow(bg, `SELECT count(*) FROM push_subscriptions WHERE user_id=$1`, a.userA).Scan(&callerRows); err != nil {
		return err
	}
	if callerRows >= 2 {
		rec := a.serve(a.principal(0), a.handler.List, http.MethodGet, "/api/v1/push/subscriptions?limit=1", "")
		if rec.Code == http.StatusOK {
			var payload struct {
				Subscriptions []subscriptionView `json:"subscriptions"`
				NextOffset    any                `json:"nextOffset"`
			}
			if json.Unmarshal(rec.Body.Bytes(), &payload) == nil {
				if len(payload.Subscriptions) != 1 {
					return tearhost.Assert("check-list-page-size", fmt.Sprintf("rows=%d page=%d", callerRows, len(payload.Subscriptions)))
				}
				f, ok := payload.NextOffset.(float64)
				if !ok || int(f) != 1 {
					return tearhost.Assert("list-next-offset", fmt.Sprintf("next=%v want 1 rows=%d", payload.NextOffset, callerRows))
				}
			}
		}
		rec2 := a.serve(a.principal(0), a.handler.List, http.MethodGet, "/api/v1/push/subscriptions?limit=1&offset=1", "")
		if rec2.Code == http.StatusOK {
			var payload2 struct {
				Subscriptions []subscriptionView `json:"subscriptions"`
				NextOffset    any                `json:"nextOffset"`
			}
			if json.Unmarshal(rec2.Body.Bytes(), &payload2) == nil {
				if len(payload2.Subscriptions) != 1 {
					return tearhost.Assert("check-list-page-size", fmt.Sprintf("offset page=%d rows=%d", len(payload2.Subscriptions), callerRows))
				}
				if callerRows > 2 {
					f, ok := payload2.NextOffset.(float64)
					if !ok || int(f) != 2 {
						return tearhost.Assert("list-next-offset", fmt.Sprintf("next=%v want 2", payload2.NextOffset))
					}
				} else {
					f, ok := payload2.NextOffset.(float64)
					if !ok || int(f) != 2 {
						return tearhost.Assert("list-next-offset", fmt.Sprintf("next=%v want 2 on full page rows=%d", payload2.NextOffset, callerRows))
					}
				}
			}
		}
	}
	for _, ep := range a.eps {
		row, err := a.row(ep)
		if err != nil {
			return err
		}
		if !row.Exists {
			continue
		}
		owned := (row.UserID == a.userA && row.Household == a.hhA) || (row.UserID == a.userB && row.Household == a.hhB)
		if !owned {
			return tearhost.Assert("check-endpoint-owner-stable", ep)
		}
		if !row.Disabled && row.Failures != 0 {
			return tearhost.Assert("check-enabled-no-failures", ep)
		}
	}
	var leak int
	if err := a.pool.QueryRow(context.Background(), `SELECT count(*) FROM push_subscriptions WHERE household_id NOT IN ($1,$2) AND endpoint=ANY($3)`, a.hhA, a.hhB, a.eps).Scan(&leak); err != nil {
		return err
	}
	if leak != 0 {
		return tearhost.Assert("check-no-third-household-row", fmt.Sprint(leak))
	}
	return nil
}
