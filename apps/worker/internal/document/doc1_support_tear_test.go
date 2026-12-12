package document

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type doc1App struct {
	ctx     context.Context
	pool    *pgxpool.Pool
	trial   testsupport.Trial
	heading int64
}

type doc1Fixture struct {
	app                               *doc1App
	householdID, sourceID, documentID string
	attachmentID, userID              string
	categoryID, secondCategoryID      string
	categorySlug, secondCategorySlug  string
	chatID                            int64
}

var doc1PrintedAt = time.Date(2026, 9, 23, 15, 30, 0, 0, time.FixedZone("WIB", 7*3600))

func doc1DatabaseURL() string {
	if url := os.Getenv("TEST_DATABASE_URL"); url != "" {
		return url
	}
	return "postgres://family_finance_test:test-only-password@127.0.0.1:55432/family_finance_test?sslmode=disable"
}

func doc1Open(ctx tearhost.Ctx, label string) (*doc1App, error) {
	cfg, err := pgxpool.ParseConfig(doc1DatabaseURL())
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 2
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		return nil, err
	}
	trial := testsupport.NewTrial(ctx, label)
	return &doc1App{ctx: context.Background(), pool: pool, trial: trial, heading: trial.Stamp}, nil
}

func (a *doc1App) unique(prefix string) string {
	n := atomic.AddInt64(&a.heading, 1)
	return fmt.Sprintf("%s-%d-%d", prefix, n, time.Now().UnixNano())
}

func (a *doc1App) household(label string) (string, error) {
	var id string
	err := a.pool.QueryRow(a.ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, a.unique(label)).Scan(&id)
	return id, err
}

func (a *doc1App) user(householdID string) (string, error) {
	var id string
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','test-only-hash') RETURNING id`, a.unique("doc1")+"@example.test").Scan(&id); err != nil {
		return "", err
	}
	if _, err := a.pool.Exec(a.ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, householdID, id); err != nil {
		return "", err
	}
	return id, nil
}

func (a *doc1App) seedScreenshot(label string) (*doc1Fixture, error) {
	ctx := a.ctx
	f := &doc1Fixture{app: a, categorySlug: "food-and-drink", secondCategorySlug: "groceries"}
	var err error
	if f.householdID, err = a.household(label); err != nil {
		return nil, err
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Makanan & Minuman','food-and-drink') RETURNING id`, f.householdID).Scan(&f.categoryID); err != nil {
		return nil, err
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Belanja Rumah','groceries') RETURNING id`, f.householdID).Scan(&f.secondCategoryID); err != nil {
		return nil, err
	}
	ext := a.unique("screenshot-rows")
	if err := a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSING') RETURNING id`, f.householdID, ext, []byte(ext)).Scan(&f.sourceID); err != nil {
		return nil, err
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',3,1,1,$3) RETURNING id`, f.householdID, []byte(a.unique("screenshot-hash")), a.unique("test/screenshot")+".jpg").Scan(&f.attachmentID); err != nil {
		return nil, err
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status,document_type) VALUES($1,$2,$3,'RECEIVED','TRANSACTION_HISTORY_SCREENSHOT') RETURNING id`, f.householdID, f.sourceID, f.attachmentID).Scan(&f.documentID); err != nil {
		return nil, err
	}
	if f.userID, err = a.user(f.householdID); err != nil {
		return nil, err
	}
	f.chatID = a.trial.Stamp%1000000000 + int64(atomic.LoadInt64(&a.heading)%1000000)
	if _, err := a.pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, f.chatID, f.householdID, f.userID); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *doc1Fixture) count(query string, args ...any) (int, error) {
	var n int
	err := f.app.pool.QueryRow(f.app.ctx, query, args...).Scan(&n)
	return n, err
}

func (f *doc1Fixture) exec(query string, args ...any) error {
	_, err := f.app.pool.Exec(f.app.ctx, query, args...)
	return err
}

func (f *doc1Fixture) dataRow(rowType, amount, merchant string) validatedScreenshotRow {
	return validatedScreenshotRow{Value: screenshotRow{Amount: &amount, Currency: "IDR", Merchant: merchant, Confidence: .95, CategoryConfidence: .95}, Type: rowType, TransactionAt: doc1PrintedAt, DateKnown: true}
}

func (f *doc1Fixture) persist(rows []validatedScreenshotRow) error {
	return (&Processor{pool: f.app.pool}).persistScreenshot(f.app.ctx, f.documentID, f.householdID, f.sourceID, "TRANSACTION_HISTORY_SCREENSHOT", screenshotExtraction{Confidence: .95}, "test-model", rows)
}

func (f *doc1Fixture) proposalAndReview() (proposalID, reviewID, userID string, err error) {
	err = f.app.pool.QueryRow(f.app.ctx, `SELECT p.id::text,ri.id::text,(SELECT user_id::text FROM telegram_identity WHERE household_id=p.household_id LIMIT 1) FROM transaction_proposal p JOIN review_item ri ON ri.proposal_id=p.id WHERE p.source_event_id=$1`, f.sourceID).Scan(&proposalID, &reviewID, &userID)
	return
}

func doc1Fail(name string, observed, expected any) error {
	return tearhost.ExpectEqual(name, observed, expected)
}

func doc1True(name string, cond bool) error {
	if !cond {
		return tearhost.Assert(name, "expected true")
	}
	return nil
}

func doc1CaseDef(id string, cases []string, maxSteps int, run func(*doc1App, string) error) tearhost.TestDef {
	return tearhost.TestDef{
		Info:     tearhost.TestInfo{ID: id, MaxSteps: maxSteps, Hosts: []string{"app"}},
		NewState: func() any { return &struct{}{} },
		Open: func(ctx tearhost.Ctx) (any, error) {
			return doc1Open(ctx, id)
		},
		Close: func(app any) error {
			app.(*doc1App).pool.Close()
			return nil
		},
		Observe: func(any, tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b
		},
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
			app := w.App.(*doc1App)
			if in.Op == "all" {
				for _, c := range cases {
					if err := run(app, c); err != nil {
						return nil, fmt.Errorf("case %s: %w", c, err)
					}
				}
			} else if err := run(app, in.Case); err != nil {
				return nil, fmt.Errorf("case %s: %w", in.Case, err)
			}
			b, _ := json.Marshal(map[string]any{"op": in.Op, "case": in.Case})
			return b, nil
		},
	}
}
