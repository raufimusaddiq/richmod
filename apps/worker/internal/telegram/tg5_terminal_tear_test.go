package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/queue"
)

func tg5CaseTerminalAtomic() (err error) {
	defer tg5Recover(&err)

	f := tg5Term()
	processor := NewProcessor(f.pool, nil)
	jobs := queue.New(f.pool)
	hookFor := func(eventID string) func(context.Context, pgx.Tx) error {
		return func(ctx context.Context, tx pgx.Tx) error {
			return processor.TerminalTextFailureTx(ctx, tx, eventID, testTimeoutCause)
		}
	}

	event := f.tg5Event(1)
	job := f.job(event, 2)
	if err := jobs.FailWithHook(f.ctx, job, timeoutError(), hookFor(event)); err != nil {
		tg5Die(err)
	}
	if f.tg5JobStatus(job.ID) != "FAILED" || f.tg5EventStatus(event) != "FAILED" || f.tg5Replies() != 1 {
		tg5Failf("final failure: job=%s event=%s replies=%d", f.tg5JobStatus(job.ID), f.tg5EventStatus(event), f.tg5Replies())
	}

	if err := processor.HandleTerminalTextFailure(f.ctx, event, testTimeoutCause); err != nil {
		tg5Die(err)
	}
	if f.tg5Replies() != 1 {
		tg5Failf("the notice must be sent once, got %d", f.tg5Replies())
	}

	early := f.tg5Event(2)
	earlyJob := f.job(early, 1)
	if err := jobs.FailWithHook(f.ctx, earlyJob, errors.New("temporary"), hookFor(early)); err != nil {
		tg5Die(err)
	}
	if f.tg5JobStatus(earlyJob.ID) != "PENDING" || f.tg5EventStatus(early) != "RECEIVED" || f.tg5Replies() != 1 {
		tg5Failf("early failure: job=%s event=%s replies=%d", f.tg5JobStatus(earlyJob.ID), f.tg5EventStatus(early), f.tg5Replies())
	}

	answered := f.tg5Event(3)
	if _, err := f.pool.Exec(f.ctx, `UPDATE source_event SET processing_status='PROCESSED' WHERE id=$1`, answered); err != nil {
		tg5Die(err)
	}
	answeredJob := f.job(answered, 2)
	if err := jobs.FailWithHook(f.ctx, answeredJob, timeoutError(), hookFor(answered)); err != nil {
		tg5Die(err)
	}
	if f.tg5JobStatus(answeredJob.ID) != "FAILED" || f.tg5EventStatus(answered) != "PROCESSED" || f.tg5Replies() != 1 {
		tg5Failf("answered event: job=%s event=%s replies=%d", f.tg5JobStatus(answeredJob.ID), f.tg5EventStatus(answered), f.tg5Replies())
	}
	return nil
}

func tg5CaseTerminalHookFails() (err error) {
	defer tg5Recover(&err)

	f := tg5Term()
	jobs := queue.New(f.pool)
	event := f.tg5Event(1)
	job := f.job(event, 2)
	hook := func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE source_event SET processing_status='FAILED' WHERE id=$1`, event); err != nil {
			return err
		}
		return errors.New("notice could not be queued")
	}
	if err := jobs.FailWithHook(f.ctx, job, timeoutError(), hook); err != nil {
		tg5Die(err)
	}
	if f.tg5JobStatus(job.ID) != "FAILED" {
		tg5Failf("a job whose notice failed must still be marked FAILED, got %s", f.tg5JobStatus(job.ID))
	}
	if got := f.tg5EventStatus(event); got != "RECEIVED" {
		tg5Failf("the rolled-back hook must leave the event untouched, got %s", got)
	}
	if f.tg5Replies() != 0 {
		tg5Failf("no notice may exist when the hook failed, got %d", f.tg5Replies())
	}
	return nil
}

func tg5CaseTerminalNotOwned() (err error) {
	defer tg5Recover(&err)

	f := tg5Term()
	processor := NewProcessor(f.pool, nil)
	jobs := queue.New(f.pool)
	event := f.tg5Event(1)
	job := f.job(event, 2)
	if _, err := f.pool.Exec(f.ctx, `UPDATE job SET status='SUCCEEDED' WHERE id=$1`, job.ID); err != nil {
		tg5Die(err)
	}
	hook := func(ctx context.Context, tx pgx.Tx) error {
		return processor.TerminalTextFailureTx(ctx, tx, event, testTimeoutCause)
	}
	if err := jobs.FailWithHook(f.ctx, job, timeoutError(), hook); err != nil {
		tg5Die(err)
	}
	if f.tg5EventStatus(event) != "RECEIVED" || f.tg5Replies() != 0 {
		tg5Failf("a worker that lost the job must not announce a failure: event=%s replies=%d", f.tg5EventStatus(event), f.tg5Replies())
	}
	return nil
}

func tg5CaseTerminalMalformed() (err error) {
	defer tg5Recover(&err)

	f := tg5Term()
	processor := NewProcessor(f.pool, nil)
	for _, id := range []string{"", "not-a-uuid", "00000000-0000-0000-0000-000000000000"} {
		if err := processor.HandleTerminalTextFailure(f.ctx, id, testTimeoutCause); err != nil {
			tg5Failf("id %q must be a no-op, got %v", id, err)
		}
	}
	return nil
}

func tg5CaseTerminalCause() (err error) {
	defer tg5Recover(&err)

	f := tg5Term()
	processor := NewProcessor(f.pool, nil)
	for _, tc := range []struct {
		message string
		cause   error
		reason  string
		text    string
	}{
		{"1", testTimeoutCause, "TIMEOUT", terminalTextFailureMessage},
		{"2", errors.New("database unavailable"), "ERROR", terminalTextErrorMessage},
		{"3", fmt.Errorf("%w: %w", errModelPhase, &gateway.UnavailableError{Err: errors.New("dial tcp: connection refused")}), "UNAVAILABLE", terminalTextUnavailableMessage},
	} {
		event := f.tg5Event(map[string]int64{"1": 101, "2": 102, "3": 103}[tc.message])
		if err := processor.HandleTerminalTextFailure(f.ctx, event, tc.cause); err != nil {
			tg5Die(err)
		}
		var replies int
		if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'chat_id'=$1 AND payload_json->>'text'=$2`, fmt.Sprint(f.chatID), tc.text).Scan(&replies); err != nil || replies != 1 {
			tg5Failf("%s: expected one reply with the matching text, got %d (%v)", tc.reason, replies, err)
		}
		if !strings.Contains(tc.text, "belum ada yang dicatat") || strings.Contains(tc.text, "kata lain") {
			tg5Failf("%s: the notice must say nothing was recorded and not blame the wording: %q", tc.reason, tc.text)
		}
		var reason string
		if err := f.pool.QueryRow(f.ctx, `SELECT metadata_json->>'reason' FROM integration_action WHERE household_id=$1 AND dedupe_key=$2`, f.householdID, event).Scan(&reason); err != nil || reason != tc.reason {
			tg5Failf("%s: expected the recorded reason, got %q (%v)", tc.reason, reason, err)
		}
		var failure, text string
		if err := f.pool.QueryRow(f.ctx, `SELECT public_context_json->>'failure',message_text FROM telegram_conversation_turn WHERE source_event_id=$1 AND role='ASSISTANT'`, event).Scan(&failure, &text); err != nil || failure != tc.reason || text != tc.text {
			tg5Failf("%s: expected an ASSISTANT failure turn, got %q %q (%v)", tc.reason, failure, text, err)
		}
	}
	return nil
}
