package financialemail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

const previewNoopOutput = `{"observations":[{"kind":"NON_ACTIONABLE","movement_type":null,"amount_idr":null,"occurred_at":null,"funding_account_hint":null,"provider_account_hint":null,"provider_reference":null,"account_hint":null,"value_idr":null,"observed_date":null,"confidence":0.9}]}`

type previewGateway struct {
	raw  string
	fail bool
	hook func(context.Context) error
	once bool
}

func (g *previewGateway) NativeToolCall(ctx context.Context, _ string, _ string, _ any, _ []gateway.ToolDefinition, _ ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	if g.once && g.hook != nil {
		hook := g.hook
		g.hook = nil
		if err := hook(ctx); err != nil {
			return gateway.ToolCall{}, gateway.Metadata{}, err
		}
	}
	if g.fail {
		return gateway.ToolCall{}, gateway.Metadata{}, errors.New("gateway unavailable")
	}
	return gateway.ToolCall{Name: "emit_financial_email_observations", Arguments: json.RawMessage(g.raw)}, gateway.Metadata{Model: "test"}, nil
}

type previewFixture struct {
	t         *testing.T
	ctx       context.Context
	pool      *pgxpool.Pool
	household string
	user      string
	source    string
	preview   string
}

func newPreviewFixture(t *testing.T) *previewFixture {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	stamp := testsupport.UniqueStamp()
	f := &previewFixture{t: t, ctx: ctx, pool: pool}
	f.must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("bend financial email %d", stamp)).Scan(&f.household))
	f.must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("bend-financial-%d@example.test", stamp)).Scan(&f.user))
	f.must(pool.QueryRow(ctx, `INSERT INTO financial_email_source(household_id,provider_name,sender_address,capabilities,status,created_by_user_id) VALUES($1,'Provider','sender@example.test',ARRAY['CASH_MOVEMENT','WEALTH_VALUE']::text[],'DRAFT',$2) RETURNING id`, f.household, f.user).Scan(&f.source))
	f.must(pool.QueryRow(ctx, `INSERT INTO financial_email_preview(household_id,financial_source_id,source_config_version,subject,body,created_by_user_id) SELECT $1,id,config_version,'subject','body',$2 FROM financial_email_source WHERE id=$3 RETURNING id`, f.household, f.user, f.source).Scan(&f.preview))
	return f
}

func (f *previewFixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *previewFixture) status() string {
	f.t.Helper()
	var status string
	f.must(f.pool.QueryRow(f.ctx, `SELECT status FROM financial_email_preview WHERE id=$1`, f.preview).Scan(&status))
	return status
}

func (f *previewFixture) ensureJob() {
	f.t.Helper()
	_, err := f.pool.Exec(f.ctx, `INSERT INTO job(type,payload_json,status) SELECT 'PROCESS_FINANCIAL_EMAIL_PREVIEW',jsonb_build_object('preview_id',$1::uuid),'PENDING' WHERE NOT EXISTS (SELECT 1 FROM job WHERE type='PROCESS_FINANCIAL_EMAIL_PREVIEW' AND (payload_json->>'preview_id')::uuid=$1::uuid)`, f.preview)
	f.must(err)
}

func (f *previewFixture) setJobs(status string) {
	f.t.Helper()
	_, err := f.pool.Exec(f.ctx, `UPDATE job SET status=$2 WHERE type='PROCESS_FINANCIAL_EMAIL_PREVIEW' AND (payload_json->>'preview_id')::uuid=$1::uuid`, f.preview, status)
	f.must(err)
}

func (f *previewFixture) start(fail bool) {
	f.t.Helper()
	f.ensureJob()
	p := NewProcessor(f.pool, &previewGateway{raw: previewNoopOutput, fail: fail})
	err := p.ProcessPreview(f.ctx, PreviewPayload{PreviewID: f.preview})
	if fail && err == nil {
		f.t.Fatal("preview start with an unavailable gateway must fail")
	}
	if !fail {
		f.must(err)
	}
}

func (f *previewFixture) terminalFailure() {
	f.t.Helper()
	p := NewProcessor(f.pool, nil)
	tx, err := f.pool.Begin(f.ctx)
	f.must(err)
	defer tx.Rollback(f.ctx)
	f.must(p.TerminalPreviewFailureTx(f.ctx, tx, f.preview, errors.New("job failed")))
	f.must(tx.Commit(f.ctx))
}

func (f *previewFixture) apply(event string) {
	f.t.Helper()
	switch event {
	case "S":
		f.start(true)
	case "W":
		f.start(false)
		f.setJobs("SUCCEEDED")
	case "F":
		f.setJobs("FAILED")
		f.terminalFailure()
	case "R":
		f.terminalFailure()
	case "V":
		_, err := f.pool.Exec(f.ctx, `DELETE FROM job WHERE type='PROCESS_FINANCIAL_EMAIL_PREVIEW' AND (payload_json->>'preview_id')::uuid=$1::uuid`, f.preview)
		f.must(err)
	case "K":
		_, err := f.pool.Exec(f.ctx, `UPDATE financial_email_preview SET created_at=now()-interval '16 minutes' WHERE id=$1`, f.preview)
		f.must(err)
		_, err = SweepOrphanedPreviews(f.ctx, f.pool)
		f.must(err)
	default:
		f.t.Fatalf("unknown event %q", event)
	}
}

func previewSequences(t *testing.T) [][]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "verify", "bend", "financial_email", "sequences.txt"))
	if err != nil {
		t.Fatal(err)
	}
	out := [][]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		fields := strings.Split(line, "|")
		if fields[0] != "P" {
			continue
		}
		out = append(out, fields[2:])
	}
	return out
}

func TestPreviewStatusMatchesTheBendModel(t *testing.T) {
	previewSequencesList := previewSequences(t)
	if len(previewSequencesList) == 0 {
		t.Fatal("no preview sequences")
	}
	for _, fields := range previewSequencesList {
		fields := fields
		t.Run(bendName(fields[0]), func(t *testing.T) {
			f := newPreviewFixture(t)
			if got := f.status(); got != "PENDING" {
				t.Fatalf("seed status %s", got)
			}
			for i, event := range strings.Split(fields[0], ",") {
				f.apply(event)
				want := strings.Split(fields[i+2], "/")[1]
				if got := f.status(); got != want {
					t.Fatalf("%s after %s: preview=%s model=%s", fields[0], event, got, want)
				}
			}
		})
	}
}

func bendName(codes string) string {
	if len(codes) > 40 {
		return codes[:40]
	}
	return codes
}

func TestStalePreviewRunDoesNotReviveATerminalFailure(t *testing.T) {
	f := newPreviewFixture(t)
	var p *Processor
	p = NewProcessor(f.pool, &previewGateway{raw: previewNoopOutput, once: true, hook: func(ctx context.Context) error {
		tx, err := f.pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		if err := p.TerminalPreviewFailureTx(ctx, tx, f.preview, errors.New("job failed")); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}})
	if err := p.ProcessPreview(f.ctx, PreviewPayload{PreviewID: f.preview}); err != nil {
		t.Fatal(err)
	}
	if got := f.status(); got != "FAILED" {
		t.Fatalf("preview=%s after a stale success run; a failed preview must never revive", got)
	}
}

func TestSweepOrphanedPreviewsFailsOnlyPreviewsWithoutALiveJob(t *testing.T) {
	f := newPreviewFixture(t)
	insert := func(status string) string {
		var id string
		f.must(f.pool.QueryRow(f.ctx, `INSERT INTO financial_email_preview(household_id,financial_source_id,source_config_version,subject,body,status,created_at,created_by_user_id) SELECT $1,id,config_version,'subject','body',$2,now()-interval '16 minutes',$3 FROM financial_email_source WHERE id=$4 RETURNING id`, f.household, status, f.user, f.source).Scan(&id))
		return id
	}
	orphan := insert("PENDING")
	processing := insert("PROCESSING")
	succeeded := insert("SUCCEEDED")
	failed := insert("FAILED")
	_, err := f.pool.Exec(f.ctx, `UPDATE financial_email_preview SET created_at=now()-interval '16 minutes' WHERE id=$1`, f.preview)
	f.must(err)
	f.ensureJob()
	_, err = SweepOrphanedPreviews(f.ctx, f.pool)
	f.must(err)
	status := func(id string) string {
		var got string
		f.must(f.pool.QueryRow(f.ctx, `SELECT status FROM financial_email_preview WHERE id=$1`, id).Scan(&got))
		return got
	}
	if got := status(f.preview); got != "PENDING" {
		t.Fatalf("preview with a live job=%s, want PENDING", got)
	}
	f.setJobs("FAILED")
	_, err = SweepOrphanedPreviews(f.ctx, f.pool)
	f.must(err)
	want := map[string]string{f.preview: "FAILED", orphan: "FAILED", processing: "FAILED", succeeded: "SUCCEEDED", failed: "FAILED"}
	for id, expected := range want {
		if got := status(id); got != expected {
			t.Errorf("preview %s status=%s, want %s", id, got, expected)
		}
	}
}
