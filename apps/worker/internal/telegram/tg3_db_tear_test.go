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
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type tg3Fixture struct {
	pool        *pgxpool.Pool
	householdID string
	userA       string
	userB       string
	chatA       int64
	chatB       int64
	stamp       int64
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
	stamp := time.Now().UnixNano()
	f := &tg3Fixture{pool: pool, ctx: context.Background(), stamp: stamp, chatA: stamp, chatB: stamp + 1}
	if err := pool.QueryRow(f.ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("%s %d", label, stamp)).Scan(&f.householdID); err != nil {
		pool.Close()
		return nil, err
	}
	if err := pool.QueryRow(f.ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Rina','unused') RETURNING id`, fmt.Sprintf("tg3-%s-%d-a@example.test", label, stamp)).Scan(&f.userA); err != nil {
		pool.Close()
		return nil, err
	}
	if err := pool.QueryRow(f.ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Budi','unused') RETURNING id`, fmt.Sprintf("tg3-%s-%d-b@example.test", label, stamp)).Scan(&f.userB); err != nil {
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
		_ = json.NewDecoder(r.Body).Decode(&body)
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
	if f, ok := app.(*tg3Fixture); ok && f.pool != nil {
		f.pool.Close()
	}
	return nil
}

func tg3DBDef(id string, cases []string, run func(f *tg3Fixture, caseName string) error) tearhost.TestDef {
	return tearhost.TestDef{
		Info:  tearhost.TestInfo{ID: id, MaxSteps: 1, Hosts: []string{"app"}},
		Open:  func(ctx tearhost.Ctx) (any, error) { return tg3Open(ctx, id) },
		Close: tg3CloseApp,
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			out := make([]tearhost.Choice, 0, len(cases)+1)
			for _, c := range cases {
				out = append(out, tearhost.Exact(map[string]any{"op": "case", "case": c}, 1))
			}
			if len(cases) <= 3 {
				out = append(out, tearhost.Exact(map[string]any{"op": "all"}, 8))
			}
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
			f := w.App.(*tg3Fixture)
			if in.Op == "all" {
				for _, c := range cases {
					fresh, err := tg3Open(w.Ctx, id+"-all-"+c)
					if err != nil {
						return nil, err
					}
					err = run(fresh, c)
					fresh.pool.Close()
					if err != nil {
						return nil, err
					}
				}
				w.Send("app", raw)
				b, _ := json.Marshal(map[string]any{"op": "all", "count": len(cases)})
				return b, nil
			}
			if err := run(f, in.Case); err != nil {
				return nil, err
			}
			w.Send("app", raw)
			b, _ := json.Marshal(map[string]any{"op": "case", "case": in.Case})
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

var _ = gateway.ToolCall{}
