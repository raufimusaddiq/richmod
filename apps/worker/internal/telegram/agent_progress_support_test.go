package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/queue"
)

func tg7ReplayCallbackFailure(f *terminalFixture, processor *Processor, event string) error {
	tx, err := f.pool.Begin(f.ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(f.ctx)
	if err := processor.TerminalCallbackFailureTx(f.ctx, tx, event); err != nil {
		return err
	}
	return tx.Commit(f.ctx)
}

func tg7CallbackEvent(f *terminalFixture, messageID int64, withText bool) string {
	message := map[string]any{"message_id": messageID, "chat": map[string]any{"id": f.chatID}}
	if withText {
		message["text"] = "Pilih kategori untuk transaksi ini"
	}
	return seedTelegramRaw(f.t, f.pool, f.householdID, "TELEGRAM_CALLBACK", map[string]any{
		"update_id": f.stamp + messageID,
		"callback_query": map[string]any{
			"id": fmt.Sprintf("cb-%d-%d", f.stamp, messageID), "data": "review:ignore",
			"from": map[string]any{"id": f.chatID}, "message": message,
		},
	})
}

func tg7FailedSourceItems(f *terminalFixture, eventID string) (count int, sourceType string) {
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*),COALESCE(max(metadata_json->>'source_type'),'') FROM integration_action WHERE household_id=$1 AND integration_type='SOURCE_PROCESSING' AND action_type='SOURCE_FAILED' AND status='OPEN' AND dedupe_key=$2`,
		f.householdID, eventID).Scan(&count, &sourceType); err != nil {
		f.t.Fatal(err)
	}
	return count, sourceType
}

func tg7ProgressNotices(f *terminalFixture, messageID int64) int {
	var count int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'chat_id'=$1 AND payload_json->>'reply_to_message_id'=$2 AND payload_json->>'text'=$3`,
		fmt.Sprint(f.chatID), fmt.Sprint(messageID), progressNoticeMessage).Scan(&count); err != nil {
		f.t.Fatal(err)
	}
	return count
}

func tg7AnyReply(f *terminalFixture, messageID int64) int {
	var count int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'chat_id'=$1 AND payload_json->>'reply_to_message_id'=$2`,
		fmt.Sprint(f.chatID), fmt.Sprint(messageID)).Scan(&count); err != nil {
		f.t.Fatal(err)
	}
	return count
}

func tg7Update(f *terminalFixture, messageID int64) telegramUpdate {
	var u telegramUpdate
	u.Message.MessageID, u.Message.Chat.ID, u.Message.From.ID = messageID, f.chatID, f.chatID
	return u
}

func tg7CaseProgress() error {
	return tg7Do(func(t *testing.T) {
		f := tg7Term(t)
		processor := NewProcessor(f.pool, nil)
		tg7Chk(processor.enqueueProgressNotice(f.ctx, tg7Update(f, 11), progressNoticeMessage))
		tg7Chk(processor.enqueueProgressNotice(f.ctx, tg7Update(f, 11), progressNoticeMessage))
		tg7Require(tg7ProgressNotices(f, 11) == 1, "the notice must be queued once per message")
		tg7Chk(processor.enqueueProgressNotice(f.ctx, tg7Update(f, 12), progressNoticeMessage))
		tg7Require(tg7ProgressNotices(f, 12) == 1, "each message gets its own notice")
		_, err := f.pool.Exec(f.ctx, `INSERT INTO job(type,payload_json) VALUES('SEND_TELEGRAM_MESSAGE',jsonb_build_object('chat_id',$1::bigint,'reply_to_message_id',13::bigint,'text','jawaban'))`, f.chatID)
		tg7Chk(err)
		tg7Chk(processor.enqueueProgressNotice(f.ctx, tg7Update(f, 13), progressNoticeMessage))
		tg7Require(tg7ProgressNotices(f, 13) == 0, "a notice must not follow an existing answer")
		tg7Require(tg7AnyReply(f, 13) == 1, "only the answer should exist for that message")
		var empty telegramUpdate
		tg7Chk(processor.enqueueProgressNotice(f.ctx, empty, progressNoticeMessage))
	})
}

func tg7CaseProgressKeepsTerminal() error {
	return tg7Do(func(t *testing.T) {
		f := tg7Term(t)
		processor := NewProcessor(f.pool, nil)
		jobs := queue.New(f.pool)
		event := f.event(21)
		update := tg7Update(f, 21)
		tg7Chk(processor.enqueueProgressNotice(f.ctx, update, progressNoticeMessage))
		var notices int
		tg7Chk(f.pool.QueryRow(f.ctx, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'chat_id'=$1 AND payload_json->>'text'=$2`, fmt.Sprint(f.chatID), progressNoticeMessage).Scan(&notices))
		tg7Require(notices == 1, "setup: the progress notice must exist, got %d", notices)
		job := f.job(event, 2)
		hook := func(ctx context.Context, tx pgx.Tx) error {
			return processor.TerminalTextFailureTx(ctx, tx, event, testTimeoutCause)
		}
		tg7Chk(jobs.FailWithHook(f.ctx, job, timeoutError(), hook))
		tg7Require(f.jobStatus(job.ID) == "FAILED" && f.eventStatus(event) == "FAILED", "job=%s event=%s", f.jobStatus(job.ID), f.eventStatus(event))
		tg7Require(f.replies() == 1, "the terminal notice must still be queued after a progress notice")
	})
}

func tg7CaseProgressLookback() error {
	return tg7Do(func(t *testing.T) {
		f := tg7Term(t)
		processor := NewProcessor(f.pool, nil)
		_, err := f.pool.Exec(f.ctx, `INSERT INTO job(type,payload_json,created_at) VALUES('SEND_TELEGRAM_MESSAGE',jsonb_build_object('chat_id',$1::bigint,'reply_to_message_id',31::bigint,'text','lama'),now()-interval '1 hour')`, f.chatID)
		tg7Chk(err)
		tg7Chk(processor.enqueueProgressNotice(f.ctx, tg7Update(f, 31), progressNoticeMessage))
		var notices int
		tg7Chk(f.pool.QueryRow(f.ctx, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'chat_id'=$1 AND payload_json->>'reply_to_message_id'='31' AND payload_json->>'text'=$2`, fmt.Sprint(f.chatID), progressNoticeMessage).Scan(&notices))
		tg7Require(notices == 1, "a reply older than the lookback must not suppress the notice")
	})
}

func tg7CaseDeadButton() error {
	return tg7Do(func(t *testing.T) {
		f := tg7Term(t)
		processor := NewProcessor(f.pool, nil)
		jobs := queue.New(f.pool)
		event := tg7CallbackEvent(f, 41, true)
		payload, _ := json.Marshal(map[string]string{"source_event_id": event, "callback_id": "cb"})
		job := queue.Job{LockedBy: "test", Type: "PROCESS_TELEGRAM_CALLBACK", Payload: payload, Attempts: 5, MaxAttempts: 5}
		tg7Chk(f.pool.QueryRow(f.ctx, `INSERT INTO job(type,payload_json,status,attempts,max_attempts,locked_at,locked_by) VALUES('PROCESS_TELEGRAM_CALLBACK',$1::jsonb,'RUNNING',5,5,now(),'test') RETURNING id::text`, string(payload)).Scan(&job.ID))
		hook := func(ctx context.Context, tx pgx.Tx) error { return processor.TerminalCallbackFailureTx(ctx, tx, event) }
		tg7Chk(jobs.FailWithHook(f.ctx, job, errors.New("ERROR: null value in column"), hook))
		tg7Require(f.jobStatus(job.ID) == "FAILED" && f.eventStatus(event) == "FAILED", "job=%s event=%s", f.jobStatus(job.ID), f.eventStatus(event))
		var replies, edits int
		tg7Chk(f.pool.QueryRow(f.ctx, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'chat_id'=$1 AND payload_json->>'text'=$2`, fmt.Sprint(f.chatID), terminalCallbackFailureMessage).Scan(&replies))
		tg7Chk(f.pool.QueryRow(f.ctx, `SELECT count(*) FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND payload_json->>'chat_id'=$1 AND payload_json->>'message_id'='41'`, fmt.Sprint(f.chatID)).Scan(&edits))
		tg7Require(replies == 1 && edits == 1, "expected one reply and one button retirement, got replies=%d edits=%d", replies, edits)
		if count, kind := tg7FailedSourceItems(f, event); count != 1 || kind != "TELEGRAM_CALLBACK" {
			tg7Failf("expected one dismissable item, got %d (%s)", count, kind)
		}
		tg7Chk(tg7ReplayCallbackFailure(f, processor, event))
		if count, _ := tg7FailedSourceItems(f, event); count != 1 {
			tg7Failf("a replay must not duplicate the item, got %d", count)
		}
		done := tg7CallbackEvent(f, 42, true)
		_, err := f.pool.Exec(f.ctx, `UPDATE source_event SET processing_status='PROCESSED' WHERE id=$1`, done)
		tg7Chk(err)
		tg7Chk(tg7ReplayCallbackFailure(f, processor, done))
		tg7Require(f.eventStatus(done) == "PROCESSED", "a finished tap must stay PROCESSED, got %s", f.eventStatus(done))
		if count, _ := tg7FailedSourceItems(f, done); count != 0 {
			tg7Failf("a finished tap must not be announced, got %d", count)
		}
	})
}

func tg7CaseDeadTyped() error {
	return tg7Do(func(t *testing.T) {
		f := tg7Term(t)
		processor := NewProcessor(f.pool, nil)
		jobs := queue.New(f.pool)
		event := f.event(51)
		job := f.job(event, 2)
		hook := func(ctx context.Context, tx pgx.Tx) error {
			return processor.TerminalTextFailureTx(ctx, tx, event, testTimeoutCause)
		}
		tg7Chk(jobs.FailWithHook(f.ctx, job, timeoutError(), hook))
		if count, kind := tg7FailedSourceItems(f, event); count != 1 || kind != "TELEGRAM_TEXT" {
			tg7Failf("expected one dismissable item for the dead message, got %d (%s)", count, kind)
		}
	})
}
