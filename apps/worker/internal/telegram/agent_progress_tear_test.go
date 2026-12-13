package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/queue"
)

type tgAgentProgressApp struct {
	mu         sync.Mutex
	ctx        context.Context
	pool       *pgxpool.Pool
	p          *Processor
	jobs       *queue.Queue
	household  string
	chat       int64
	notices    int64
	terminalIn int64
}

func tgAgentProgressOpen(_ tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	app := &tgAgentProgressApp{ctx: context.Background()}
	pool, err := pgxpool.New(app.ctx, url)
	if err != nil {
		return nil, err
	}
	app.pool = pool
	app.chat = testsupport.UniqueStamp()%1_000_000_000 + 6_000_000_000
	if err := pool.QueryRow(app.ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("agent progress %d", app.chat)).Scan(&app.household); err != nil {
		return nil, err
	}
	app.p = NewProcessor(pool, nil)
	app.jobs = queue.New(pool)
	return app, nil
}

func (a *tgAgentProgressApp) close() { a.pool.Close() }

func (a *tgAgentProgressApp) noticeCount(messageID int64) (int, error) {
	var count int
	err := a.pool.QueryRow(a.ctx, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'reply_to_message_id')::bigint=$2 AND COALESCE((payload_json->>'notice')::boolean,false)`, a.chat, messageID).Scan(&count)
	return count, err
}

func (a *tgAgentProgressApp) sendCount(messageID int64) (int, error) {
	var count int
	err := a.pool.QueryRow(a.ctx, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'reply_to_message_id')::bigint=$2 AND NOT COALESCE((payload_json->>'notice')::boolean,false)`, a.chat, messageID).Scan(&count)
	return count, err
}

func (a *tgAgentProgressApp) textEvent(messageID int64) (string, error) {
	var id string
	payload := fmt.Sprintf(`{"update_id":%d,"message":{"message_id":%d,"text":"jelaskan analisis bulan ini","from":{"id":%d},"chat":{"id":%d}}}`,
		a.chat+messageID, messageID, a.chat, a.chat)
	err := a.pool.QueryRow(a.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),convert_to($2,'UTF8'),'RECEIVED') RETURNING id`, a.household, fmt.Sprintf("progress-text-%d-%d", a.chat, messageID)).Scan(&id)
	if err != nil {
		return "", err
	}
	_, err = a.pool.Exec(a.ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, id, payload)
	return id, err
}

func (a *tgAgentProgressApp) callbackEvent(messageID int64) (string, error) {
	var id string
	payload := fmt.Sprintf(`{"update_id":%d,"callback_query":{"id":"cb","data":"x","from":{"id":%d},"message":{"message_id":%d,"text":"kartu","chat":{"id":%d}}}}`,
		a.chat+messageID, a.chat, messageID, a.chat)
	err := a.pool.QueryRow(a.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_CALLBACK',$2,now(),convert_to($2,'UTF8'),'RECEIVED') RETURNING id`, a.household, fmt.Sprintf("progress-callback-%d-%d", a.chat, messageID)).Scan(&id)
	if err != nil {
		return "", err
	}
	_, err = a.pool.Exec(a.ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, id, payload)
	return id, err
}

func (a *tgAgentProgressApp) runningJob(sourceEventID string) (queue.Job, error) {
	payload, _ := json.Marshal(map[string]string{"source_event_id": sourceEventID})
	job := queue.Job{LockedBy: "tear", Type: "PROCESS_TELEGRAM_TEXT", Payload: payload, Attempts: 5, MaxAttempts: 5}
	err := a.pool.QueryRow(a.ctx, `INSERT INTO job(type,payload_json,status,attempts,max_attempts,locked_at,locked_by) VALUES('PROCESS_TELEGRAM_TEXT',$1::jsonb,'RUNNING',5,5,now(),'tear') RETURNING id::text`, string(payload)).Scan(&job.ID)
	return job, err
}

func (a *tgAgentProgressApp) failText(job queue.Job, sourceEventID string) error {
	return a.jobs.FailWithHook(a.ctx, job, timeoutError(), func(ctx context.Context, tx pgx.Tx) error {
		return a.p.TerminalTextFailureTx(ctx, tx, sourceEventID, testTimeoutCause)
	})
}

func (a *tgAgentProgressApp) status(sourceEventID string) (string, error) {
	var status string
	err := a.pool.QueryRow(a.ctx, `SELECT processing_status FROM source_event WHERE id=$1`, sourceEventID).Scan(&status)
	return status, err
}

func (a *tgAgentProgressApp) fails(sourceEventID string) (int, error) {
	var count int
	err := a.pool.QueryRow(a.ctx, `SELECT count(*) FROM integration_action WHERE household_id=$1 AND dedupe_key=$2`, a.household, sourceEventID).Scan(&count)
	return count, err
}

func (a *tgAgentProgressApp) terminalReplies(messageID int64) (int, error) {
	var count int
	err := a.pool.QueryRow(a.ctx, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'reply_to_message_id')::bigint=$2 AND payload_json->>'text'=ANY($3)`, a.chat, messageID, []string{terminalTextFailureMessage, terminalTextUnavailableMessage, terminalTextErrorMessage}).Scan(&count)
	return count, err
}

func (a *tgAgentProgressApp) edits(messageID int64) (int, error) {
	var count int
	err := a.pool.QueryRow(a.ctx, `SELECT count(*) FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=$2`, a.chat, messageID).Scan(&count)
	return count, err
}

type tgAgentProgressAction struct {
	Op string `json:"op"`
}

func tgAgentProgressChoices(*tearhost.World) ([]tearhost.Choice, error) {
	out := make([]tearhost.Choice, 0, 6)
	for _, op := range []string{"notice", "answer-notice", "old-answer-notice", "text-fail", "text-fail-replay", "callback-fail", "callback-fail-replay", "callback-done"} {
		out = append(out, tearhost.Generated(op, tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst(op)},
		), 2))
	}
	return out, nil
}

func tgAgentProgressAct(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
	var act tgAgentProgressAction
	if err := json.Unmarshal(raw, &act); err != nil {
		return nil, err
	}
	app := w.App.(*tgAgentProgressApp)
	app.mu.Lock()
	app.notices++
	messageID := 700 + app.notices
	app.mu.Unlock()
	switch act.Op {
	case "notice":
		var update telegramUpdate
		update.Message.Chat.ID = app.chat
		update.Message.MessageID = messageID
		if err := app.p.enqueueProgressNotice(app.ctx, update, progressNoticeMessage); err != nil {
			return nil, err
		}
		if err := app.p.enqueueProgressNotice(app.ctx, update, progressNoticeMessage); err != nil {
			return nil, err
		}
		count, err := app.noticeCount(messageID)
		if err != nil {
			return nil, err
		}
		if count != 1 {
			panic(tearhost.Assert("progress-notice-once", fmt.Sprintf("message %d has %d notices", messageID, count)))
		}
	case "answer-notice":
		if _, err := app.pool.Exec(app.ctx, `INSERT INTO job(type,payload_json) VALUES('SEND_TELEGRAM_MESSAGE',jsonb_build_object('chat_id',$1::bigint,'reply_to_message_id',$2::bigint,'text','jawaban'))`, app.chat, messageID); err != nil {
			return nil, err
		}
		var update telegramUpdate
		update.Message.Chat.ID = app.chat
		update.Message.MessageID = messageID
		if err := app.p.enqueueProgressNotice(app.ctx, update, progressNoticeMessage); err != nil {
			return nil, err
		}
		notices, err := app.noticeCount(messageID)
		if err != nil {
			return nil, err
		}
		if notices != 0 {
			panic(tearhost.Assert("progress-notice-after-answer", fmt.Sprintf("message %d queued %d notices after an answer", messageID, notices)))
		}
		sends, err := app.sendCount(messageID)
		if err != nil {
			return nil, err
		}
		if sends != 1 {
			panic(tearhost.Assert("progress-answer-kept", fmt.Sprintf("message %d has %d answers", messageID, sends)))
		}
	case "old-answer-notice":
		if _, err := app.pool.Exec(app.ctx, `INSERT INTO job(type,payload_json,created_at) VALUES('SEND_TELEGRAM_MESSAGE',jsonb_build_object('chat_id',$1::bigint,'reply_to_message_id',$2::bigint,'text','lama'),now()-interval '1 hour')`, app.chat, messageID); err != nil {
			return nil, err
		}
		var update telegramUpdate
		update.Message.Chat.ID = app.chat
		update.Message.MessageID = messageID
		if err := app.p.enqueueProgressNotice(app.ctx, update, progressNoticeMessage); err != nil {
			return nil, err
		}
		notices, err := app.noticeCount(messageID)
		if err != nil {
			return nil, err
		}
		if notices != 1 {
			panic(tearhost.Assert("progress-notice-lookback", fmt.Sprintf("message %d queued %d notices after an old answer", messageID, notices)))
		}
	case "text-fail", "text-fail-replay":
		source, err := app.textEvent(messageID)
		if err != nil {
			return nil, err
		}
		job, err := app.runningJob(source)
		if err != nil {
			return nil, err
		}
		if err := app.failText(job, source); err != nil {
			return nil, err
		}
		if act.Op == "text-fail-replay" {
			replay, err := app.runningJob(source)
			if err != nil {
				return nil, err
			}
			if err := app.failText(replay, source); err != nil {
				return nil, err
			}
		}
		status, err := app.status(source)
		if err != nil {
			return nil, err
		}
		if status != "FAILED" {
			panic(tearhost.Assert("text-failure-status", fmt.Sprintf("%s is %s", source, status)))
		}
		replies, err := app.terminalReplies(messageID)
		if err != nil {
			return nil, err
		}
		if replies != 1 {
			panic(tearhost.Assert("text-failure-one-reply", fmt.Sprintf("message %d has %d terminal replies", messageID, replies)))
		}
		fails, err := app.fails(source)
		if err != nil {
			return nil, err
		}
		if fails != 1 {
			panic(tearhost.Assert("text-failure-one-item", fmt.Sprintf("%s has %d failed items", source, fails)))
		}
	case "callback-fail", "callback-fail-replay":
		source, err := app.callbackEvent(messageID)
		if err != nil {
			return nil, err
		}
		job, err := app.runningJob(source)
		if err != nil {
			return nil, err
		}
		hook := func(ctx context.Context, tx pgx.Tx) error {
			return app.p.TerminalCallbackFailureTx(ctx, tx, source)
		}
		if err := app.jobs.FailWithHook(app.ctx, job, timeoutError(), hook); err != nil {
			return nil, err
		}
		if act.Op == "callback-fail-replay" {
			replay, err := app.runningJob(source)
			if err != nil {
				return nil, err
			}
			if err := app.jobs.FailWithHook(app.ctx, replay, timeoutError(), hook); err != nil {
				return nil, err
			}
		}
		status, err := app.status(source)
		if err != nil {
			return nil, err
		}
		replies, err := app.sendCount(messageID)
		if err != nil {
			return nil, err
		}
		edits, err := app.edits(messageID)
		if err != nil {
			return nil, err
		}
		fails, err := app.fails(source)
		if err != nil {
			return nil, err
		}
		if status != "FAILED" || replies != 1 || edits != 1 || fails != 1 {
			panic(tearhost.Assert("callback-failure-once", fmt.Sprintf("status=%s replies=%d edits=%d items=%d", status, replies, edits, fails)))
		}
	case "callback-done":
		source, err := app.callbackEvent(messageID)
		if err != nil {
			return nil, err
		}
		if _, err := app.pool.Exec(app.ctx, `UPDATE source_event SET processing_status='PROCESSED' WHERE id=$1`, source); err != nil {
			return nil, err
		}
		job, err := app.runningJob(source)
		if err != nil {
			return nil, err
		}
		hook := func(ctx context.Context, tx pgx.Tx) error {
			return app.p.TerminalCallbackFailureTx(ctx, tx, source)
		}
		if err := app.jobs.FailWithHook(app.ctx, job, timeoutError(), hook); err != nil {
			return nil, err
		}
		status, err := app.status(source)
		if err != nil {
			return nil, err
		}
		replies, err := app.sendCount(messageID)
		if err != nil {
			return nil, err
		}
		edits, err := app.edits(messageID)
		if err != nil {
			return nil, err
		}
		fails, err := app.fails(source)
		if err != nil {
			return nil, err
		}
		if status != "PROCESSED" || replies != 0 || edits != 0 || fails != 0 {
			panic(tearhost.Assert("callback-finished-inert", fmt.Sprintf("status=%s replies=%d edits=%d items=%d", status, replies, edits, fails)))
		}
	}
	return tearhost.Raw(fmt.Sprintf(`{"op":%q}`, act.Op)), nil
}

func tgAgentProgressCheck(w *tearhost.World) error {
	app := w.App.(*tgAgentProgressApp)
	var duplicateNotices int
	if err := app.pool.QueryRow(app.ctx, `SELECT count(*) FROM (SELECT payload_json->>'reply_to_message_id' m FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND COALESCE((payload_json->>'notice')::boolean,false) GROUP BY 1 HAVING count(*)>1) d`, app.chat).Scan(&duplicateNotices); err != nil {
		return tearhost.Assert("progress-notice-read", err.Error())
	}
	if duplicateNotices != 0 {
		return tearhost.Assert("progress-notice-once", fmt.Sprintf("%d messages queued more than one notice", duplicateNotices))
	}
	var duplicateItems int
	if err := app.pool.QueryRow(app.ctx, `SELECT count(*) FROM (SELECT dedupe_key FROM integration_action WHERE household_id=$1 GROUP BY 1 HAVING count(*)>1) d`, app.household).Scan(&duplicateItems); err != nil {
		return tearhost.Assert("progress-item-read", err.Error())
	}
	if duplicateItems != 0 {
		return tearhost.Assert("progress-failed-item-once", fmt.Sprintf("%d sources have duplicate failed items", duplicateItems))
	}
	return nil
}

func tgAgentProgressDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID: "tg-agent-progress", Description: "turn progress and terminal failure handling: one notice per message, one terminal reply, one retired card, one failed item, replays inert",
			MaxSteps: 10, Concurrency: 2, Hosts: []string{"app"},
		},
		Open:    tgAgentProgressOpen,
		Close:   func(app any) error { app.(*tgAgentProgressApp).close(); return nil },
		Choices: tgAgentProgressChoices,
		Act:     tgAgentProgressAct,
		Check:   tgAgentProgressCheck,
	}
}

func init() {
	RegisterTear(tgAgentProgressDef())
}
