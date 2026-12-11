package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type tg3Fixture struct {
	pool        *pgxpool.Pool
	sweepPool   *pgxpool.Pool
	sweepSchema string
	url         string
	householdID string
	userA       string
	userB       string
	chatA       int64
	chatB       int64
	stamp       int64
	turn        atomic.Int64
	ctx         context.Context
}

func tg3Open(ctx tearhost.Ctx, label string) (*tg3Fixture, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		return nil, err
	}
	tr := testsupport.NewTrial(ctx, label)
	stamp := testsupport.UniqueStamp()
	f := &tg3Fixture{pool: pool, url: url, ctx: context.Background(), stamp: stamp, chatA: stamp, chatB: stamp + 1}
	if err := pool.QueryRow(f.ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, tr.Household).Scan(&f.householdID); err != nil {
		pool.Close()
		return nil, err
	}
	if err := pool.QueryRow(f.ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Rina','unused') RETURNING id`, fmt.Sprintf("%s-a@example.test", tr.Prefix)).Scan(&f.userA); err != nil {
		pool.Close()
		return nil, err
	}
	if err := pool.QueryRow(f.ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Budi','unused') RETURNING id`, fmt.Sprintf("%s-b@example.test", tr.Prefix)).Scan(&f.userB); err != nil {
		pool.Close()
		return nil, err
	}
	if _, err := pool.Exec(f.ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER'),($1,$3,'MEMBER')`, f.householdID, f.userA, f.userB); err != nil {
		pool.Close()
		return nil, err
	}
	if _, err := pool.Exec(f.ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3),($4,$2,$5)`, f.chatA, f.householdID, f.userA, f.chatB, f.userB); err != nil {
		pool.Close()
		return nil, err
	}
	return f, nil
}

func (f *tg3Fixture) nextTurn() int64 { return f.turn.Add(1) }

func tg3Must(err error) error { return err }

func tg3Row(ctx context.Context, pool *pgxpool.Pool, query string, args ...any) (string, error) {
	var v string
	err := pool.QueryRow(ctx, query, args...).Scan(&v)
	return v, err
}

func tg3Count(ctx context.Context, pool *pgxpool.Pool, query string, args ...any) (int, error) {
	var n int
	err := pool.QueryRow(ctx, query, args...).Scan(&n)
	return n, err
}

func tg3AddUser(ctx context.Context, pool *pgxpool.Pool, hh, userID string, chat int64) error {
	_, err := pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, chat, hh, userID)
	return err
}

func tg3NewSource(ctx context.Context, pool *pgxpool.Pool, hh, ext string, payload []byte) (string, error) {
	var id string
	if err := pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED',$4,$5) RETURNING id`, hh, ext, payload, nil, nil).Scan(&id); err != nil {
		return "", err
	}
	return id, nil
}

type tg3FakeCall struct {
	Method string
	Body   map[string]any
}

type tg3Fake struct {
	mu      sync.Mutex
	calls   []tg3FakeCall
	respond func(method string) (int, string)
}

func tg3NewFake(respond func(method string) (int, string)) (*Bot, *tg3Fake) {
	fake := &tg3Fake{respond: respond}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := strings.TrimPrefix(r.URL.Path, "/bottoken/")
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		fake.mu.Lock()
		fake.calls = append(fake.calls, tg3FakeCall{Method: method, Body: body})
		fake.mu.Unlock()
		status, response := http.StatusOK, `{"ok":true,"result":true}`
		if fake.respond != nil {
			status, response = fake.respond(method)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(response))
	}))
	bot := NewBot("token")
	bot.base = server.URL
	return bot, fake
}

func (f *tg3Fake) recorded() []tg3FakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]tg3FakeCall(nil), f.calls...)
}

func tg3CloseApp(app any) error {
	f, ok := app.(*tg3Fixture)
	if !ok {
		return nil
	}
	if f.sweepPool != nil {
		f.sweepPool.Close()
	}
	if f.sweepSchema != "" && f.pool != nil {
		_, _ = f.pool.Exec(f.ctx, "DROP SCHEMA "+f.sweepSchema+" CASCADE")
	}
	if f.pool != nil {
		f.pool.Close()
	}
	return nil
}

type tg3DBState struct {
	NextAll int `json:"next_all"`
}

func tg3DBDef(id string, cases []string, run func(f *tg3Fixture, caseName string) error) tearhost.TestDef {
	return tearhost.TestDef{
		Info:     tearhost.TestInfo{ID: id, MaxSteps: len(cases), Hosts: []string{"app"}},
		NewState: func() any { return &tg3DBState{} },
		Open:     func(ctx tearhost.Ctx) (any, error) { return tg3Open(ctx, id) },
		Close:    tg3CloseApp,
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			out := make([]tearhost.Choice, 0, len(cases)+1)
			for _, c := range cases {
				out = append(out, tearhost.Exact(map[string]any{"op": "case", "case": c}, 1))
			}
			out = append(out, tearhost.Exact(map[string]any{"op": "all"}, 8))
			return out, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in struct {
				Op   string `json:"op"`
				Case string `json:"case"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			st, _ := w.State.(*tg3DBState)
			if in.Op == "all" {
				if st == nil || st.NextAll >= len(cases) {
					b, err := json.Marshal(map[string]any{"op": "all", "count": len(cases)})
					if err != nil {
						return nil, err
					}
					w.Send("app", raw)
					return b, nil
				}
				c := cases[st.NextAll]
				st.NextAll++
				fresh, err := tg3Open(w.Ctx, id+"-all-"+c)
				if err != nil {
					return nil, err
				}
				err = run(fresh, c)
				tg3CloseApp(fresh)
				if err != nil {
					return nil, err
				}
				w.Send("app", raw)
				b, err := json.Marshal(map[string]any{"op": "all", "case": c, "next": st.NextAll})
				if err != nil {
					return nil, err
				}
				return b, nil
			}
			fresh, err := tg3Open(w.Ctx, id+"-case-"+in.Case)
			if err != nil {
				return nil, err
			}
			err = run(fresh, in.Case)
			tg3CloseApp(fresh)
			if err != nil {
				return nil, err
			}
			w.Send("app", raw)
			b, err := json.Marshal(map[string]any{"op": "case", "case": in.Case})
			if err != nil {
				return nil, err
			}
			return b, nil
		},
		Reply: func(_ *tearhost.World, _ tearhost.Sent, _ tearhost.Raw) error { return nil },
		Check: func(_ *tearhost.World) error { return nil },
	}
}

func tg3Expect(name string, got, want any) error {
	return tearhost.ExpectEqual(name, got, want)
}

func tg3True(name string, cond bool, msg string) error {
	if !cond {
		return fmt.Errorf("%s: %s", name, msg)
	}
	return nil
}

func tg3EqStrSlice(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func tg3ErrIsPermanent(err error) bool {
	var perm interface{ Permanent() bool }
	return errors.As(err, &perm) && perm.Permanent()
}
