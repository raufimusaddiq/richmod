package reviewdomain

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type rdcCase struct {
	name string
	run  func(t *rdcT, app *rdaApp)
}

type rdcCaseAction struct {
	Op   string `json:"op"`
	Case string `json:"case"`
	From int    `json:"from"`
	To   int    `json:"to"`
}

type rdcFail struct{ msg string }

func (f rdcFail) Error() string { return f.msg }

type rdcT struct {
	errs     []string
	cleanups []func()
}

func (x *rdcT) Helper() {}

func (x *rdcT) Logf(string, ...any) {}

func (x *rdcT) Errorf(format string, args ...any) {
	x.errs = append(x.errs, fmt.Sprintf(format, args...))
}

func (x *rdcT) Error(args ...any) {
	x.errs = append(x.errs, fmt.Sprint(args...))
}

func (x *rdcT) Fatalf(format string, args ...any) {
	panic(rdcFail{fmt.Sprintf(format, args...)})
}

func (x *rdcT) Fatal(args ...any) {
	panic(rdcFail{fmt.Sprint(args...)})
}

func (x *rdcT) Cleanup(fn func()) {
	x.cleanups = append(x.cleanups, fn)
}

func (x *rdcT) Failed() bool { return len(x.errs) > 0 }

func rdcRun(fn func(t *rdcT)) (err error) {
	tt := &rdcT{}
	done := make(chan any, 1)
	go func() {
		defer func() { done <- recover() }()
		fn(tt)
	}()
	r := <-done
	for i := len(tt.cleanups) - 1; i >= 0; i-- {
		tt.cleanups[i]()
	}
	if r != nil {
		switch v := r.(type) {
		case rdcFail:
			if len(tt.errs) > 0 {
				return rdcFail{strings.Join(tt.errs, "; ") + "; " + v.msg}
			}
			return v
		case error:
			return v
		default:
			return fmt.Errorf("%v", r)
		}
	}
	if len(tt.errs) > 0 {
		return rdcFail{strings.Join(tt.errs, "; ")}
	}
	return nil
}

func rdcSub(t *rdcT, name string, fn func(t *rdcT)) {
	t.Helper()
	inner := &rdcT{}
	done := make(chan any, 1)
	go func() {
		defer func() { done <- recover() }()
		fn(inner)
	}()
	r := <-done
	for i := len(inner.cleanups) - 1; i >= 0; i-- {
		inner.cleanups[i]()
	}
	if r != nil {
		t.Fatalf("%s: %v", name, r)
	}
	for _, e := range inner.errs {
		t.Errorf("%s: %s", name, e)
	}
}

func rdcCaseDef(id string, cases []rdcCase, chunk, replay int) tearhost.TestDef {
	if chunk < 1 {
		chunk = 1
	}
	if replay < 1 {
		replay = 8
	}
	return tearhost.TestDef{
		Info:  tearhost.TestInfo{ID: id, MaxSteps: 1, Hosts: []string{"app"}},
		Open:  rdaOpen,
		Close: rdaClose,
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			out := make([]tearhost.Choice, 0, len(cases)+len(cases)/chunk+1)
			for _, c := range cases {
				out = append(out, tearhost.Exact(map[string]any{"op": "case", "case": c.name}, 1))
			}
			for from := 0; from < len(cases); from += chunk {
				to := min(from+chunk, len(cases))
				out = append(out, tearhost.Exact(map[string]any{"op": "chunk", "from": from, "to": to}, replay))
			}
			return out, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a rdcCaseAction
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			app := w.App.(*rdaApp)
			one := func(i int) error {
				return rdcRun(func(t *rdcT) { cases[i].run(t, app) })
			}
			if a.Op == "chunk" {
				for i := a.From; i < a.To; i++ {
					if err := one(i); err != nil {
						return nil, fmt.Errorf("%s: %w", cases[i].name, err)
					}
				}
			} else {
				found := false
				for i, c := range cases {
					if c.name == a.Case {
						found = true
						if err := one(i); err != nil {
							return nil, fmt.Errorf("%s: %w", c.name, err)
						}
						break
					}
				}
				if !found {
					return nil, fmt.Errorf("unknown case %q", a.Case)
				}
			}
			w.Send("app", raw)
			return raw, nil
		},
	}
}

type rdcFixture struct {
	t               *rdcT
	ctx             context.Context
	pool            *pgxpool.Pool
	household, user string
}

func rdcNewFixture(t *rdcT, app *rdaApp) *rdcFixture {
	t.Helper()
	f := &rdcFixture{t: t, ctx: app.ctx, pool: app.pool}
	stamp := testsupport.UniqueStamp()
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("Lifecycle followups %d", stamp)).Scan(&f.household))
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("lifecycle-%d-%d@test.invalid", stamp, os.Getpid())).Scan(&f.user))
	return f
}

func (f *rdcFixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *rdcFixture) id(sql string, args ...any) string {
	f.t.Helper()
	var id string
	f.must(f.pool.QueryRow(f.ctx, sql, args...).Scan(&id))
	return id
}

func (f *rdcFixture) source(kind string) string {
	f.t.Helper()
	stamp := fmt.Sprint(testsupport.UniqueStamp())
	return f.id(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,$2,$3,now(),$4,'NEEDS_REVIEW') RETURNING id`, f.household, kind, stamp, []byte(stamp))
}

func (f *rdcFixture) status(source string) string {
	f.t.Helper()
	var status string
	f.must(f.pool.QueryRow(f.ctx, `SELECT processing_status FROM source_event WHERE id=$1`, source).Scan(&status))
	return status
}

func (f *rdcFixture) inTx(run func(tx pgx.Tx) error) {
	f.t.Helper()
	tx, err := f.pool.Begin(f.ctx)
	f.must(err)
	defer tx.Rollback(f.ctx)
	f.must(run(tx))
	f.must(tx.Commit(f.ctx))
}

type rdcDisputeFixture struct {
	household, user, document, source, proposal, evidence, original, category string
}

func rdcSeedMergedScreenshot(t *rdcT, ctx context.Context, pool *pgxpool.Pool, label string) rdcDisputeFixture {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	stamp := fmt.Sprintf("%s-%d", label, testsupport.UniqueStamp())
	var f rdcDisputeFixture
	must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id::text`, "Dispute "+stamp).Scan(&f.household))
	must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Dispute Owner','unused') RETURNING id::text`, stamp+"@example.test").Scan(&f.user))
	_, err := pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, f.household, f.user)
	must(err)
	var attachment string
	must(pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Makanan','food') RETURNING id::text`, f.household).Scan(&f.category))
	must(pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',10,1,1,$3) RETURNING id::text`, f.household, []byte(stamp), stamp+".png").Scan(&attachment))
	must(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',7500,'IDR',$2,now()) RETURNING id::text`, f.household, time.Date(2026, 10, 12, 2, 48, 0, 0, time.UTC)).Scan(&f.original))
	must(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSED') RETURNING id::text`, f.household, "img-"+stamp, []byte("img-"+stamp)).Scan(&f.source))
	must(pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'EWALLET_SCREENSHOT','EXTRACTED') RETURNING id::text`, f.household, f.source, attachment).Scan(&f.document))
	must(pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,merchant_raw,confidence,proposal_status,metadata_json)
		VALUES($1,$2,'row-001','EXPENSE',7500,'IDR',$3,'Test Merchant',.99,'MERGED',jsonb_build_object('document_id',$4::uuid,'row_index',0,'date_known',true,'matched_transaction_id',$5::uuid,'match_score',.95)) RETURNING id::text`,
		f.household, f.source, time.Date(2026, 10, 12, 2, 38, 0, 0, time.UTC), f.document, f.original).Scan(&f.proposal))
	must(pool.QueryRow(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,confidence,metadata_json) VALUES($1,$2,'TRANSACTION_SCREENSHOT',.99,jsonb_build_object('proposal_id',$3::uuid,'document_id',$4::uuid,'row_index',0,'match_score',.95)) RETURNING id::text`, f.original, f.source, f.proposal, f.document).Scan(&f.evidence))
	return f
}

func rdcStageDispute(t *rdcT, ctx context.Context, pool *pgxpool.Pool, f rdcDisputeFixture) (EvidenceDisputeResult, string, string) {
	t.Helper()
	var chatEvent string
	if err := pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'PROCESSING') RETURNING id::text`, f.household, fmt.Sprintf("dispute-%s-%d", f.source, testsupport.UniqueStamp()), []byte(fmt.Sprintf("dispute-%d", testsupport.UniqueStamp()))).Scan(&chatEvent); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	staged, err := StageEvidenceDispute(ctx, tx, EvidenceDisputeCommand{HouseholdID: f.household, ActorUserID: f.user, DocumentID: f.document, SourceEventID: chatEvent, CategoryID: f.category})
	if err != nil {
		t.Fatalf("stage: %v", err)
	}
	var item, request string
	if staged.Created {
		decision := `{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","decisionClass":"DUPLICATE_AMBIGUITY","missingFacts":["duplicate_relationship"],"allowedActions":["MERGE_EXISTING","CONFIRM_REVIEW","IGNORE"],"decisionProvenance":{"evidence_link_dispute":true}}`
		if err = tx.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN',$3::jsonb) RETURNING id::text`, f.household, staged.TransactionID, decision).Scan(&item); err != nil {
			t.Fatal(err)
		}
		if err = tx.QueryRow(ctx, `INSERT INTO review_request(household_id,review_item_id,transaction_id,review_type,status) VALUES($1,$2,$3,'POSSIBLE_DUPLICATE','OPEN') RETURNING id::text`, f.household, item, staged.TransactionID).Scan(&request); err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_DETAIL')`, request); err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return staged, item, request
}

func rdcDisputeSourceStatus(t *rdcT, ctx context.Context, pool *pgxpool.Pool, source string) string {
	t.Helper()
	var status string
	if err := pool.QueryRow(ctx, `SELECT processing_status FROM source_event WHERE id=$1`, source).Scan(&status); err != nil {
		t.Fatal(err)
	}
	return status
}

const (
	rdcAPIReviewHandler = "../api/internal/review/handler.go"
	rdcAPIReviewCanon   = "../api/internal/review/canonical.go"
	rdcTelegramReview   = "../worker/internal/telegram/review*.go"
	rdcAgentAssetBuy    = "../worker/internal/telegram/agent_asset_purchase.go"
)

type rdcAdapterRule struct {
	name      string
	paths     []string
	section   [2]string
	callsAny  []string
	forbidden []string
}

func rdcRepoRoot(t *rdcT) string {
	t.Helper()
	root, err := testsupport.RepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func rdcReadSources(t *rdcT, patterns ...string) string {
	t.Helper()
	root := rdcRepoRoot(t)
	var body strings.Builder
	for _, pattern := range patterns {
		paths, err := filepath.Glob(filepath.Join(root, "apps", "reviewdomain", pattern))
		if err != nil || len(paths) == 0 {
			t.Fatalf("no sources match %q (err=%v)", pattern, err)
		}
		for _, path := range paths {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			body.Write(raw)
			body.WriteByte('\n')
		}
	}
	return body.String()
}

var (
	rdcInlineStatus   = regexp.MustCompile(`processing_status\s*=\s*CASE\b`)
	rdcParkedSettle   = regexp.MustCompile("(?s)SET\\s+processing_status\\s*=\\s*'PROCESSED'[^`]*processing_status\\s*=\\s*'NEEDS_REVIEW'")
	rdcSetStatus      = regexp.MustCompile(`SET\s+processing_status`)
	rdcParkedReply    = regexp.MustCompile(`finishWithoutTransaction\([^)]*"NEEDS_REVIEW"|SET\s+processing_status\s*=\s*'NEEDS_REVIEW'`)
	rdcDocumentParked = regexp.MustCompile(`UPDATE document SET status='NEEDS_REVIEW'`)
)
