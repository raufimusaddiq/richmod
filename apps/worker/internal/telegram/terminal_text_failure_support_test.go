package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/queue"
)

type terminalFixture struct {
	t           *testing.T
	pool        *pgxpool.Pool
	ctx         context.Context
	householdID string
	chatID      int64
	stamp       int64
}

func newTerminalFixture(t *testing.T) *terminalFixture {
	t.Helper()
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	stamp := testsupport.UniqueStamp()
	f := &terminalFixture{t: t, pool: pool, ctx: ctx, stamp: stamp, chatID: stamp%1_000_000_000 + 7_000_000_000}
	if err := pool.QueryRow(ctx, "INSERT INTO household(name) VALUES($1) RETURNING id", fmt.Sprintf("Terminal text %d", stamp)).Scan(&f.householdID); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *terminalFixture) event(id int64) string {
	return seedTelegramRaw(f.t, f.pool, f.householdID, "TELEGRAM_TEXT", map[string]any{
		"update_id": f.stamp + id,
		"message": map[string]any{
			"message_id": id, "text": "jelaskan analisis bulan ini",
			"from": map[string]any{"id": f.chatID}, "chat": map[string]any{"id": f.chatID},
		},
	})
}

func (f *terminalFixture) job(sourceEventID string, attempts int) queue.Job {
	payload, _ := json.Marshal(map[string]string{"source_event_id": sourceEventID})
	job := queue.Job{LockedBy: "test", Type: "PROCESS_TELEGRAM_TEXT", Payload: payload, Attempts: attempts, MaxAttempts: 5}
	if err := f.pool.QueryRow(f.ctx, `INSERT INTO job(type,payload_json,status,attempts,max_attempts,locked_at,locked_by) VALUES('PROCESS_TELEGRAM_TEXT',$1::jsonb,'RUNNING',$2,5,now(),'test') RETURNING id::text`, string(payload), attempts).Scan(&job.ID); err != nil {
		f.t.Fatal(err)
	}
	return job
}

func (f *terminalFixture) eventStatus(id string) string {
	var status string
	if err := f.pool.QueryRow(f.ctx, `SELECT processing_status FROM source_event WHERE id=$1`, id).Scan(&status); err != nil {
		f.t.Fatal(err)
	}
	return status
}

func (f *terminalFixture) jobStatus(id string) string {
	var status string
	if err := f.pool.QueryRow(f.ctx, `SELECT status FROM job WHERE id=$1`, id).Scan(&status); err != nil {
		f.t.Fatal(err)
	}
	return status
}

func (f *terminalFixture) replies() int {
	var count int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'chat_id'=$1 AND payload_json->>'text'=$2`,
		fmt.Sprint(f.chatID), terminalTextFailureMessage).Scan(&count); err != nil {
		f.t.Fatal(err)
	}
	return count
}

func timeoutError() error {
	return TerminalError(fmt.Errorf("%w: %w", errModelPhase, context.DeadlineExceeded))
}

var testTimeoutCause = fmt.Errorf("%w: %w", errModelPhase, context.DeadlineExceeded)

func (p *Processor) HandleTerminalTextFailure(ctx context.Context, sourceEventID string, cause error) error {
	tx, err := p.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := p.TerminalTextFailureTx(ctx, tx, sourceEventID, cause); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
