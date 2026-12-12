package reviewdomain

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type rdaApp struct {
	ctx  context.Context
	pool *pgxpool.Pool
}

func rdaDBURL() string {
	if url := os.Getenv("TEST_DATABASE_URL"); url != "" {
		return url
	}
	return "postgres://family_finance_test:test-only-password@127.0.0.1:55432/family_finance_test?sslmode=disable"
}

func rdaOpen(tearhost.Ctx) (any, error) {
	cfg, err := pgxpool.ParseConfig(rdaDBURL())
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 6
	ctx := context.Background()
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return &rdaApp{ctx: ctx, pool: pool}, nil
}

func rdaClose(app any) error {
	app.(*rdaApp).pool.Close()
	return nil
}

type rdaFail struct{ msg string }

func (f rdaFail) Error() string { return f.msg }

func rdaRun(fn func(t *testing.T)) (err error) {
	defer func() {
		if r := recover(); r != nil {
			switch v := r.(type) {
			case rdaFail:
				err = v
			case error:
				err = v
			default:
				err = fmt.Errorf("%v", r)
			}
		}
	}()
	rdaShim(fn)
	return nil
}

func rdaShim(fn func(t *testing.T)) {
	tt := &testing.T{}
	done := make(chan any, 1)
	go func() {
		defer func() { done <- recover() }()
		fn(tt)
	}()
	if r := <-done; r != nil {
		panic(r)
	}
	if tt.Failed() {
		panic(rdaFail{"subtest failed (see testing output)"})
	}
}

type rdaCase struct {
	name string
	run  func(t *testing.T, app *rdaApp)
}

type rdaAction struct {
	Op   string `json:"op"`
	Case string `json:"case"`
	From int    `json:"from"`
	To   int    `json:"to"`
}

func rdaGoldenDef(id string, cases []rdaCase, chunks int) tearhost.TestDef {
	if chunks < 1 {
		chunks = 1
	}
	return tearhost.TestDef{
		Info:  tearhost.TestInfo{ID: id, MaxSteps: 3, Hosts: []string{"app"}},
		Open:  rdaOpen,
		Close: rdaClose,
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			out := make([]tearhost.Choice, 0, len(cases)+chunks)
			for _, c := range cases {
				out = append(out, tearhost.Exact(map[string]any{"op": "case", "case": c.name}, 1))
			}
			size := (len(cases) + chunks - 1) / chunks
			for i := 0; i < chunks; i++ {
				from := i * size
				to := from + size
				if from > len(cases) {
					from = len(cases)
				}
				if to > len(cases) {
					to = len(cases)
				}
				out = append(out, tearhost.Exact(map[string]any{"op": "chunk", "from": from, "to": to}, 30))
			}
			return out, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a rdaAction
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			app := w.App.(*rdaApp)
			one := func(i int) error {
				return rdaRun(func(t *testing.T) { cases[i].run(t, app) })
			}
			if a.Op == "chunk" {
				for i := a.From; i < a.To; i++ {
					if err := one(i); err != nil {
						return nil, err
					}
				}
			} else {
				for i, c := range cases {
					if c.name == a.Case {
						if err := one(i); err != nil {
							return nil, err
						}
						break
					}
				}
			}
			w.Send("app", raw)
			return raw, nil
		},
	}
}

func rdaLines(model, file string) []string {
	raw, err := testsupport.ReadGolden(model, file)
	if err != nil {
		panic(err)
	}
	var lines []string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, strings.TrimSpace(line))
		}
	}
	return lines
}

type rdaDisputeFixture struct {
	household, user, document, source, original string
}

func rdaSeedMergedScreenshot(t *testing.T, ctx context.Context, pool *pgxpool.Pool, label string) rdaDisputeFixture {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	stamp := fmt.Sprintf("%s-%d", label, testsupport.UniqueStamp())
	var f rdaDisputeFixture
	must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id::text`, "Dispute "+stamp).Scan(&f.household))
	must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Dispute Owner','unused') RETURNING id::text`, stamp+"@example.test").Scan(&f.user))
	_, err := pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, f.household, f.user)
	must(err)
	var attachment string
	must(pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',10,1,1,$3) RETURNING id::text`, f.household, []byte(stamp), stamp+".png").Scan(&attachment))
	must(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',7500,'IDR',$2,now()) RETURNING id::text`, f.household, time.Date(2026, 10, 12, 2, 48, 0, 0, time.UTC)).Scan(&f.original))
	must(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSED') RETURNING id::text`, f.household, "img-"+stamp, []byte("img-"+stamp)).Scan(&f.source))
	must(pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'EWALLET_SCREENSHOT','EXTRACTED') RETURNING id::text`, f.household, f.source, attachment).Scan(&f.document))
	return f
}
