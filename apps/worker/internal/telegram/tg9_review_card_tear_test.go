package telegram

import (
	"context"
	"encoding/json"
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

var tg9LiveSeq atomic.Int64
var tg9CardSeq atomic.Int64

func tg9Must(err error) {
	if err != nil {
		panic(err)
	}
}

func tg9Pool() *pgxpool.Pool {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		panic(fmt.Errorf("TEST_DATABASE_URL is not configured"))
	}
	cfg, err := pgxpool.ParseConfig(url)
	tg9Must(err)
	cfg.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	tg9Must(err)
	return pool
}

type tg9App struct {
	pool      *pgxpool.Pool
	ctx       context.Context
	household string
	user      string
	chat      int64
	other     int64
	stamp     int64
	sources   int
}

var tg9PoolInst *pgxpool.Pool

func tg9Open(_ tearhost.Ctx) (any, error) {
	if tg9PoolInst == nil {
		tg9PoolInst = tg9Pool()
	}
	ctx := context.Background()
	stamp := testsupport.UniqueStamp()
	a := &tg9App{pool: tg9PoolInst, ctx: ctx, chat: stamp, other: stamp + 1, stamp: stamp}
	var household, user string
	tg9Must(a.pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("tg9 %d", stamp)).Scan(&household))
	tg9Must(a.pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Pemilik','unused') RETURNING id`, fmt.Sprintf("tg9-%d@example.test", stamp)).Scan(&user))
	_, err := a.pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, household, user)
	tg9Must(err)
	_, err = a.pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, a.chat, household, user)
	tg9Must(err)
	a.household, a.user = household, user
	return a, nil
}

func tg9Tx(a *tg9App, status string) string {
	a.sources++
	var txID, src string
	tg9Must(a.pool.QueryRow(a.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at) VALUES($1,'EXPENSE',$2,42000,now()) RETURNING id`, a.household, status).Scan(&txID))
	tg9Must(a.pool.QueryRow(a.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',$2,now(),$3,'PROCESSED') RETURNING id`, a.household, fmt.Sprintf("tg9-%d-%d", a.stamp, a.sources), []byte(fmt.Sprint(a.stamp, a.sources))).Scan(&src))
	_, err := a.pool.Exec(a.ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TEST')`, txID, src)
	tg9Must(err)
	return txID
}

func tg9Tracked(a *tg9App) (reqs, recips, items []string) {
	rows, err := a.pool.Query(a.ctx, `SELECT rr.review_request_id::text,rr.id::text,r.review_item_id::text FROM review_request_recipient rr JOIN review_request r ON r.id=rr.review_request_id WHERE r.household_id=$1 AND rr.telegram_chat_id=$2 ORDER BY r.created_at,r.id`, a.household, a.chat)
	tg9Must(err)
	defer rows.Close()
	for rows.Next() {
		var rq, rc, it string
		tg9Must(rows.Scan(&rq, &rc, &it))
		reqs, recips, items = append(reqs, rq), append(recips, rc), append(items, it)
	}
	tg9Must(rows.Err())
	return reqs, recips, items
}

func tg9Admit(a *tg9App) {
	txID := tg9Tx(a, "NEEDS_REVIEW")
	tx, err := a.pool.Begin(a.ctx)
	tg9Must(err)
	defer tx.Rollback(a.ctx)
	tg9Must(EnqueueReviewRequest(a.ctx, tx, txID, "UNKNOWN_PURPOSE", a.chat, 0, "Perlu ditinjau Nominal: Rp42.000"))
	tg9Must(tx.Commit(a.ctx))
}

func tg9Row(a *tg9App, recip string) (string, string, bool) {
	var d, r string
	var m bool
	tg9Must(a.pool.QueryRow(a.ctx, `SELECT rr.delivery_status,r.status,rr.telegram_message_id IS NOT NULL FROM review_request_recipient rr JOIN review_request r ON r.id=rr.review_request_id WHERE rr.id=$1`, recip).Scan(&d, &r, &m))
	return d, r, m
}

func tg9RowOfReq(a *tg9App, req string) (string, string, bool) {
	var d, r string
	var m bool
	tg9Must(a.pool.QueryRow(a.ctx, `SELECT rr.delivery_status,r.status,rr.telegram_message_id IS NOT NULL FROM review_request_recipient rr JOIN review_request r ON r.id=rr.review_request_id WHERE r.id=$1 AND rr.telegram_chat_id=$2 ORDER BY rr.created_at DESC LIMIT 1`, req, a.chat).Scan(&d, &r, &m))
	return d, r, m
}

func tg9PendingSend(a *tg9App, req string) (queuedSend, bool) {
	var id, raw string
	err := a.pool.QueryRow(a.ctx, `SELECT id::text,payload_json::text FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND status IN ('PENDING','RUNNING') AND payload_json->>'review_request_id'=$1 AND (payload_json->>'chat_id')::bigint=$2 ORDER BY created_at DESC,id LIMIT 1`, req, a.chat).Scan(&id, &raw)
	if err != nil {
		return queuedSend{}, false
	}
	payload, err := DecodeSendPayload(json.RawMessage(raw))
	tg9Must(err)
	return queuedSend{JobID: id, Payload: payload}, true
}

func tg9Bot(fn func(*Bot)) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(fmt.Sprintf(`{"ok":true,"result":{"message_id":%d}}`, 70000+tg9LiveSeq.Add(1))))
	}))
	defer server.Close()
	bot := NewBot("token")
	bot.base = server.URL
	fn(bot)
}

func tg9FinishJob(a *tg9App, id, status string) {
	_, err := a.pool.Exec(a.ctx, `UPDATE job SET status=$2,finished_at=now() WHERE id=$1`, id, status)
	tg9Must(err)
}

func tg9Processor(a *tg9App) *Processor { return NewProcessor(a.pool, boundReviewGateway{}) }

func tg9Deliver(a *tg9App, req, recip string) {
	d, _, _ := tg9Row(a, recip)
	if d != "PENDING" {
		return
	}
	send, ok := tg9PendingSend(a, req)
	if !ok {
		return
	}
	p := tg9Processor(a)
	tg9Bot(func(bot *Bot) { tg9Must(p.DeliverSend(a.ctx, bot, send.JobID, a.household, send.Payload)) })
	tg9FinishJob(a, send.JobID, "SUCCEEDED")
}

func tg9FailSendJob(a *tg9App, req, recip string) {
	d, _, _ := tg9Row(a, recip)
	if d != "PENDING" {
		return
	}
	send, ok := tg9PendingSend(a, req)
	if !ok {
		return
	}
	tx, err := a.pool.Begin(a.ctx)
	tg9Must(err)
	defer tx.Rollback(a.ctx)
	tg9Must(ReviewDeliveryFailedTx(a.ctx, tx, send.JobID, send.Payload, fmt.Errorf("send failed")))
	tg9Must(tx.Commit(a.ctx))
	tg9FinishJob(a, send.JobID, "FAILED")
}

func tg9ClaimSend(a *tg9App, req string) queuedSend {
	send, ok := tg9PendingSend(a, req)
	if !ok {
		panic(fmt.Errorf("card %s has no pending send", req))
	}
	_, err := a.pool.Exec(a.ctx, `UPDATE job SET status='RUNNING' WHERE id=$1`, send.JobID)
	tg9Must(err)
	return send
}

func tg9CompleteSend(a *tg9App, send queuedSend) {
	p := tg9Processor(a)
	tg9Bot(func(bot *Bot) { tg9Must(p.DeliverSend(a.ctx, bot, send.JobID, a.household, send.Payload)) })
	tg9FinishJob(a, send.JobID, "SUCCEEDED")
}

func tg9Active(status string) bool { return status == "PENDING_SEND" || status == "OPEN" }

func tg9Close(a *tg9App, req, item string) {
	if _, r, _ := tg9RowOfReq(a, req); !tg9Active(r) {
		return
	}
	_, err := a.pool.Exec(a.ctx, `UPDATE review_item SET status='RESOLVED',resolved_at=now(),resolved_by_user_id=$2,resolution_action='TELEGRAM_CONFIRM' WHERE id=$1 AND status IN ('PENDING_SEND','OPEN')`, item, a.user)
	tg9Must(err)
	_, err = a.pool.Exec(a.ctx, `UPDATE review_request SET status='RESOLVED',resolved_at=now() WHERE id=$1 AND status IN ('PENDING_SEND','OPEN')`, req)
	tg9Must(err)
}

func tg9ExpireReq(a *tg9App, req string) {
	_, err := a.pool.Exec(a.ctx, `UPDATE review_request SET status='EXPIRED' WHERE id=$1 AND status IN ('PENDING_SEND','OPEN')`, req)
	tg9Must(err)
}

func tg9ExpireCopy(a *tg9App, req, recip string) {
	d, r, _ := tg9Row(a, recip)
	if d != "SENT" || !tg9Active(r) {
		return
	}
	_, err := a.pool.Exec(a.ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,delivery_status,card_expires_at) VALUES($1,$2,'SENT',now()+interval '7 days') ON CONFLICT (review_request_id,telegram_chat_id) DO NOTHING`, req, a.other)
	tg9Must(err)
	_, err = a.pool.Exec(a.ctx, `UPDATE review_request_recipient SET card_expires_at=now()-interval '1 minute' WHERE id=$1`, recip)
	tg9Must(err)
	var done bool
	tg9Must(a.pool.QueryRow(a.ctx, `SELECT expire_review_card_recipient($1::uuid)`, recip).Scan(&done))
	if !done {
		panic(fmt.Errorf("copy %s did not expire", recip))
	}
}

func tg9Renew(a *tg9App, recip string) {
	var mid int64
	tg9Must(a.pool.QueryRow(a.ctx, `SELECT COALESCE(telegram_message_id,0) FROM review_request_recipient WHERE id=$1`, recip).Scan(&mid))
	if mid == 0 {
		return
	}
	reply := telegramUpdate{}
	reply.Message.Chat.ID, reply.Message.From.ID, reply.Message.MessageID = a.chat, a.chat, 80000+tg9LiveSeq.Add(1)
	reply.Message.ReplyToMessage = &struct {
		MessageID int64 `json:"message_id"`
	}{MessageID: mid}
	tg9Must(tg9Processor(a).renewExpiredReviewProjection(a.ctx, a.household, reply))
}

func tg9Continue(a *tg9App, req, item string) {
	d, r, _ := tg9RowOfReq(a, req)
	if d != "SENT" || r != "OPEN" {
		return
	}
	txID := tg9Tx(a, "NEEDS_REVIEW")
	tx, err := a.pool.Begin(a.ctx)
	tg9Must(err)
	defer tx.Rollback(a.ctx)
	_, err = tx.Exec(a.ctx, `UPDATE review_item SET status='RESOLVED',resolved_at=now(),resolution_action='COMPLETE_BANK_FACTS',updated_at=now() WHERE id=$1 AND status IN ('OPEN','PENDING_SEND')`, item)
	tg9Must(err)
	_, err = tx.Exec(a.ctx, `UPDATE review_request SET status='RESOLVED',resolved_at=now() WHERE review_item_id=$1 AND status IN ('PENDING_SEND','OPEN')`, item)
	tg9Must(err)
	_, _, copies, err := loadCardCopies(a.ctx, tx, item)
	tg9Must(err)
	newItem, err := CreateTransactionReviewItem(a.ctx, tx, txID, "UNKNOWN_PURPOSE", "OPEN")
	tg9Must(err)
	var newReq string
	tg9Must(tx.QueryRow(a.ctx, `INSERT INTO review_request(review_item_id,household_id,transaction_id,review_type,status) VALUES($1,$2,$3,'UNKNOWN_PURPOSE','OPEN') RETURNING id::text`, newItem, a.household, txID).Scan(&newReq))
	tg9Must(moveCardsToRequest(a.ctx, tx, req, newReq, copies, "Perlu ditinjau", nil))
	tg9Must(tx.Commit(a.ctx))
}

func tg9SweepPool(a *tg9App) (*pgxpool.Pool, func(), error) {
	schema := fmt.Sprintf("tg9_%d_%d", a.stamp, tg9CardSeq.Add(1))
	stmts := []string{
		"CREATE SCHEMA " + schema,
		fmt.Sprintf(`CREATE VIEW %s.review_request AS SELECT * FROM public.review_request WHERE household_id='%s'`, schema, a.household),
		fmt.Sprintf(`CREATE VIEW %s.review_item AS SELECT * FROM public.review_item WHERE household_id='%s'`, schema, a.household),
		fmt.Sprintf(`CREATE VIEW %s.review_request_recipient AS SELECT * FROM public.review_request_recipient WHERE review_request_id IN (SELECT id FROM public.review_request WHERE household_id='%s')`, schema, a.household),
		fmt.Sprintf(`CREATE VIEW %s.job AS SELECT * FROM public.job WHERE payload_json->>'review_request_id' IN (SELECT id::text FROM public.review_request WHERE household_id='%s')`, schema, a.household),
	}
	for _, s := range stmts {
		if _, err := a.pool.Exec(a.ctx, s); err != nil {
			return nil, nil, err
		}
	}
	cfg, err := pgxpool.ParseConfig(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		return nil, nil, err
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	sp, err := pgxpool.NewWithConfig(a.ctx, cfg)
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() {
		sp.Close()
		_, _ = a.pool.Exec(a.ctx, "DROP SCHEMA "+schema+" CASCADE")
	}
	return sp, cleanup, nil
}

func tg9Sweep(a *tg9App) {
	sp, cleanup, err := tg9SweepPool(a)
	tg9Must(err)
	defer cleanup()
	_, _, err = (&Processor{pool: sp}).SweepReviewProjections(a.ctx, 1000)
	tg9Must(err)
}

type tg9CardAct struct {
	Op    string `json:"op"`
	I     int    `json:"i"`
	Other int    `json:"other"`
}

type tg9CardState struct {
	Seeded bool `json:"seeded"`
	N      int  `json:"n"`
}

func tg9RecipState(a *tg9App, recip string) (string, int64, int) {
	var d string
	var m int64
	tg9Must(a.pool.QueryRow(a.ctx, `SELECT delivery_status,COALESCE(telegram_message_id,0) FROM review_request_recipient WHERE id=$1`, recip).Scan(&d, &m))
	var retire int
	tg9Must(a.pool.QueryRow(a.ctx, `SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND payload_json->>'recipient_id'=$1`, recip).Scan(&retire))
	return d, m, retire
}

func tg9PrepClean(a *tg9App) {
	for try := 0; try < 6; try++ {
		reqs, _, items := tg9Tracked(a)
		for j := range reqs {
			tg9Close(a, reqs[j], items[j])
		}
		_, err := a.pool.Exec(a.ctx, `SELECT release_review_cards($1)`, a.chat)
		tg9Must(err)
		if tg9Live(a, a.chat) == 0 {
			return
		}
	}
}

func tg9Last(a *tg9App) (string, string, string) {
	reqs, recips, items := tg9Tracked(a)
	if len(reqs) == 0 {
		return "", "", ""
	}
	return reqs[len(reqs)-1], recips[len(recips)-1], items[len(items)-1]
}

func tg9MarkupJSON(a *tg9App, recip string) string {
	var raw string
	err := a.pool.QueryRow(a.ctx, `SELECT COALESCE(queued_payload->'reply_markup','null'::jsonb)::text FROM review_request_recipient WHERE id=$1`, recip).Scan(&raw)
	tg9Must(err)
	return raw
}

func tg9SameMarkup(x, y string) bool {
	var vx, vy any
	if json.Unmarshal([]byte(x), &vx) != nil || json.Unmarshal([]byte(y), &vy) != nil {
		return false
	}
	return fmt.Sprintf("%#v", vx) == fmt.Sprintf("%#v", vy)
}

func tg9ReplyResult(a *tg9App, msgID int64) interactionResult {
	upd := telegramUpdate{}
	upd.Message.Chat.ID, upd.Message.From.ID = a.chat, a.chat
	upd.Message.ReplyToMessage = &struct {
		MessageID int64 `json:"message_id"`
	}{MessageID: msgID}
	res, err := tg9Processor(a).resolveReply(a.ctx, a.household, upd)
	tg9Must(err)
	return res
}

func tg9TapResult(a *tg9App, msgID int64) interactionResult {
	upd := telegramUpdate{}
	upd.CallbackQuery = &telegramCallbackQuery{ID: "cb"}
	upd.CallbackQuery.From.ID = a.chat
	upd.CallbackQuery.Message.Chat.ID = a.chat
	upd.CallbackQuery.Message.MessageID = msgID
	res, err := tg9Processor(a).resolveTap(a.ctx, a.household, upd)
	tg9Must(err)
	return res
}

func tg9Event(a *tg9App, ev tg9CardAct, st *tg9CardState) error {
	reqs, recips, items := tg9Tracked(a)
	if ev.Op == "admit" {
		tg9Admit(a)
		st.Seeded = true
		r2, _, _ := tg9Tracked(a)
		st.N = len(r2)
		return nil
	}
	if ev.Op == "sweep" {
		tg9Sweep(a)
		return nil
	}
	if ev.Op == "close-deliver" {
		tg9Admit(a)
		r2, rc2, it2 := tg9Tracked(a)
		if len(r2) == 0 {
			return nil
		}
		req, recip, item := r2[len(r2)-1], rc2[len(rc2)-1], it2[len(it2)-1]
		if d, _, _ := tg9Row(a, recip); d != "PENDING" {
			return nil
		}
		tg9Close(a, req, item)
		tg9Deliver(a, req, recip)
		d3, _, _ := tg9RecipState(a, recip)
		if d3 != "SKIPPED" {
			return tearhost.Assert("closed-send-skipped", fmt.Sprintf("fresh closed deliver d=%s want SKIPPED", d3))
		}
		return nil
	}
	if ev.Op == "fail-fresh" {
		tg9Admit(a)
		tg9Admit(a)
		r2, rc2, _ := tg9Tracked(a)
		if len(r2) == 0 {
			return nil
		}
		var req, recip string
		hasWaiting := false
		for j := range rc2 {
			dj, _, _ := tg9Row(a, rc2[j])
			if dj == "QUEUED" {
				hasWaiting = true
			}
			if dj == "PENDING" && req == "" {
				req, recip = r2[j], rc2[j]
			}
		}
		if req == "" || !hasWaiting {
			return nil
		}
		tg9FailSendJob(a, req, recip)
		d3, _, _ := tg9RecipState(a, recip)
		if d3 != "FAILED" && d3 != "SKIPPED" {
			return tearhost.Assert("failed-send-frees-slot", fmt.Sprintf("fresh fail d=%s want FAILED/SKIPPED", d3))
		}
		if tg9Waiting(a) > 0 && tg9Live(a, a.chat) == 0 {
			return tearhost.Assert("failed-send-frees-slot", "slot not freed: waiting cards with no live card after fail")
		}
		return nil
	}
	if ev.Op == "late-yield" {
		tg9PrepClean(a)
		tg9Admit(a)
		reqA, recipA, _ := tg9Last(a)
		tg9Deliver(a, reqA, recipA)
		_, msgA, _ := tg9RecipState(a, recipA)
		var markupA string
		tg9Must(a.pool.QueryRow(a.ctx, `SELECT COALESCE(m.delivered_markup,'null'::jsonb)::text FROM review_request_message m WHERE m.recipient_id=$1 AND m.telegram_message_id=$2`, recipA, msgA).Scan(&markupA))
		tg9ExpireCopy(a, reqA, recipA)
		tg9Admit(a)
		reqB, recipB, itemB := tg9Last(a)
		tg9Deliver(a, reqB, recipB)
		_, msgB, _ := tg9RecipState(a, recipB)
		tg9Admit(a)
		reqC, recipC, itemC := tg9Last(a)
		var itemBID string
		tg9Must(a.pool.QueryRow(a.ctx, `SELECT review_item_id::text FROM review_request WHERE id=$1`, reqB).Scan(&itemBID))
		tg9Close(a, reqB, itemBID)
		_, err := a.pool.Exec(a.ctx, `SELECT release_review_cards($1)`, a.chat)
		tg9Must(err)
		sendC := tg9ClaimSend(a, reqC)
		tg9Renew(a, recipA)
		tg9CompleteSend(a, sendC)
		var lateMsg int64
		tg9Must(a.pool.QueryRow(a.ctx, `SELECT COALESCE(max(telegram_message_id),0) FROM review_request_message WHERE recipient_id=$1`, recipC).Scan(&lateMsg))
		if lateMsg != 0 {
			if res := tg9ReplyResult(a, lateMsg); res.Kind != interactionWaitingCard {
				if res.Kind == interactionCardStep {
					return tearhost.Assert("demoted-reply-resolves-waiting", fmt.Sprintf("kind=%s want WAITING_CARD req=%s", res.Kind, res.Card.ReviewRequestID))
				}
			}
		}
		dC, msgC, retireC := tg9RecipState(a, recipC)
		if dC != "QUEUED" || msgC != 0 {
			return tearhost.Assert("late-send-yields", fmt.Sprintf("late card d=%s msg=%d want QUEUED/0", dC, msgC))
		}
		if retireC < 1 {
			return tearhost.Assert("late-send-retires-demoted", fmt.Sprintf("retire=%d want >=1", retireC))
		}
		if live := tg9Live(a, a.chat); live != 1 {
			return tearhost.Assert("late-send-yields-to-live", fmt.Sprintf("live=%d want 1 (revived A must stay live)", live))
		}
		dA, msgA2, _ := tg9RecipState(a, recipA)
		if dA != "SENT" || msgA2 != msgA {
			return tearhost.Assert("revived-card-stays-live", fmt.Sprintf("revived d=%s msg=%d->%d", dA, msgA, msgA2))
		}
		if markupA != "null" && strings.Contains(markupA, "inline_keyboard") {
			qm := tg9MarkupJSON(a, recipC)
			if !tg9SameMarkup(qm, markupA) {
				return tearhost.Assert("late-send-preserves-markup", fmt.Sprintf("queued markup=%s want %s", qm, markupA))
			}
		}
		var itemAID string
		tg9Must(a.pool.QueryRow(a.ctx, `SELECT review_item_id::text FROM review_request WHERE id=$1`, reqA).Scan(&itemAID))
		tg9Close(a, reqA, itemAID)
		_, err = a.pool.Exec(a.ctx, `SELECT release_review_cards($1)`, a.chat)
		tg9Must(err)
		if d, _, _ := tg9Row(a, recipB); d == "PENDING" {
			tg9Deliver(a, reqB, recipB)
		}
		if d, _, _ := tg9Row(a, recipC); d == "PENDING" {
			tg9Deliver(a, reqC, recipC)
		}
		dC2, msgC2, _ := tg9RecipState(a, recipC)
		if dC2 == "SENT" {
			if msgC2 == msgA || msgC2 == 0 {
				return tearhost.Assert("demoted-redelivery-new-message", fmt.Sprintf("msg=%d old=%d", msgC2, msgA))
			}
			var markupC string
			tg9Must(a.pool.QueryRow(a.ctx, `SELECT COALESCE(m.delivered_markup,'null'::jsonb)::text FROM review_request_message m WHERE m.recipient_id=$1 AND m.telegram_message_id=$2`, recipC, msgC2).Scan(&markupC))
			if markupA != "null" && strings.Contains(markupA, "inline_keyboard") && !tg9SameMarkup(markupC, markupA) {
				return tearhost.Assert("demoted-redelivery-preserves-markup", fmt.Sprintf("redelivered markup=%s want %s", markupC, markupA))
			}
			if res := tg9ReplyResult(a, msgC2); res.Kind != interactionCardStep || res.Card.ReviewRequestID != reqC {
				return tearhost.Assert("redelivered-reply-rebinds", fmt.Sprintf("kind=%s req=%s want %s", res.Kind, res.Card.ReviewRequestID, reqC))
			}
			if res := tg9TapResult(a, msgC2); res.Kind != interactionCardStep || res.Card.ReviewRequestID != reqC {
				return tearhost.Assert("redelivered-tap-rebinds", fmt.Sprintf("kind=%s req=%s want %s", res.Kind, res.Card.ReviewRequestID, reqC))
			}
			if res := tg9ReplyResult(a, msgA); res.Kind == interactionCardStep && res.Card.ReviewRequestID == reqC {
				return tearhost.Assert("old-message-rebinds-to-new-card", "reply to old message bound to demoted card request")
			}
		}
		_ = msgB
		_ = itemB
		_ = itemC
		return nil
	}
	if ev.Op == "release-oldest" {
		tg9PrepClean(a)
		tg9Admit(a)
		reqLive, recipLive, itemLive := tg9Last(a)
		tg9Admit(a)
		_, recipW1, _ := tg9Last(a)
		tg9Admit(a)
		_, recipW2, _ := tg9Last(a)
		if recipLive == "" || recipW1 == "" || recipW2 == "" {
			return nil
		}
		if d, _, _ := tg9Row(a, recipW1); d != "QUEUED" {
			return nil
		}
		if d, _, _ := tg9Row(a, recipW2); d != "QUEUED" {
			return nil
		}
		tg9Close(a, reqLive, itemLive)
		_, err := a.pool.Exec(a.ctx, `SELECT release_review_cards($1)`, a.chat)
		tg9Must(err)
		dW1, _, _ := tg9RecipState(a, recipW1)
		dW2, _, _ := tg9RecipState(a, recipW2)
		if dW1 != "PENDING" {
			return tearhost.Assert("release-promotes-oldest", fmt.Sprintf("oldest waiting d=%s want PENDING (newest d=%s w1=%s w2=%s)", dW1, dW2, recipW1, recipW2))
		}
		return nil
	}
	i := ev.I
	if i < 0 || i >= len(recips) {
		return nil
	}
	req, recip, item := reqs[i], recips[i], items[i]
	dBefore, msgBefore, _ := tg9RecipState(a, recip)
	_, rBefore, _ := tg9Row(a, recip)
	_, hadSend := tg9PendingSend(a, req)
	switch ev.Op {
	case "deliver":
		tg9Deliver(a, req, recip)
	case "fail":
		tg9FailSendJob(a, req, recip)
	case "close":
		tg9Close(a, req, item)
	case "expire-request":
		tg9ExpireReq(a, req)
	case "expire-copy":
		tg9ExpireCopy(a, req, recip)
	case "renew":
		tg9Renew(a, recip)
	case "continue":
		tg9Continue(a, req, item)
	case "claim":
		if d, _, _ := tg9Row(a, recip); d == "PENDING" {
			if send, ok := tg9PendingSend(a, req); ok {
				_, err := a.pool.Exec(a.ctx, `UPDATE job SET status='RUNNING' WHERE id=$1 AND status='PENDING'`, send.JobID)
				tg9Must(err)
			}
		}
	case "claim-deliver":
		if d, _, _ := tg9Row(a, recip); d == "PENDING" {
			send := tg9ClaimSend(a, req)
			renewedOther := ev.Other >= 0 && ev.Other < len(recips)
			if renewedOther {
				tg9Renew(a, recips[ev.Other])
			}
			tg9CompleteSend(a, send)
			if renewedOther {
				d2, msg2, retire2 := tg9RecipState(a, recip)
				if d2 == "QUEUED" && msg2 == 0 {
					if retire2 < 1 {
						return tearhost.Assert("late-send-retires-demoted", fmt.Sprintf("late card QUEUED msg=0 retire=%d", retire2))
					}
					if live := tg9Live(a, a.chat); live != 1 {
						return tearhost.Assert("late-send-yields-to-live", fmt.Sprintf("live=%d want 1", live))
					}
				}
			}
		}
	case "sweep-deliver":
		tg9Sweep(a)
		tg9Deliver(a, req, recip)
	default:
		return fmt.Errorf("unknown op %q", ev.Op)
	}
	dAfter, msgAfter, _ := tg9RecipState(a, recip)
	_, rAfter, _ := tg9Row(a, recip)
	closedBefore := rBefore == "RESOLVED" || rBefore == "CANCELLED"
	switch ev.Op {
	case "deliver", "claim-deliver", "sweep-deliver":
		if closedBefore && dBefore == "PENDING" && hadSend && dAfter != "SKIPPED" && rAfter == rBefore {
			return tearhost.Assert("closed-send-skipped", fmt.Sprintf("op=%s d=%s->%s msg=%d r=%s", ev.Op, dBefore, dAfter, msgAfter, rAfter))
		}
	case "fail":
		if dBefore == "PENDING" {
			if dAfter != "FAILED" && dAfter != "SKIPPED" {
				return tearhost.Assert("failed-send-frees-slot", fmt.Sprintf("d=%s->%s want FAILED/SKIPPED", dBefore, dAfter))
			}
		}
	case "continue":
		if dBefore == "SENT" && rBefore == "OPEN" {
			if live := tg9Live(a, a.chat); live != 1 {
				return tearhost.Assert("continue-keeps-one-live", fmt.Sprintf("live=%d want 1", live))
			}
			var newMsg int64
			var n int
			tg9Must(a.pool.QueryRow(a.ctx, `SELECT count(*),COALESCE(min(rr.telegram_message_id),0) FROM review_request_recipient rr JOIN review_request r ON r.id=rr.review_request_id WHERE rr.telegram_chat_id=$1 AND rr.delivery_status='SENT' AND r.status='OPEN' AND rr.telegram_message_id IS NOT NULL`, a.chat).Scan(&n, &newMsg))
			if n == 1 && newMsg != 0 && msgBefore != 0 && newMsg != msgBefore {
				return tearhost.Assert("continue-keeps-old-message", fmt.Sprintf("live msg %d != old %d", newMsg, msgBefore))
			}
		}
	}
	return nil
}

func tg9Live(a *tg9App, chat int64) int {
	var n int
	tg9Must(a.pool.QueryRow(a.ctx, `SELECT review_card_live_count($1)`, chat).Scan(&n))
	return n
}

func tg9Waiting(a *tg9App) int {
	var n int
	tg9Must(a.pool.QueryRow(a.ctx, `SELECT count(*) FROM review_request_recipient rr JOIN review_request r ON r.id=rr.review_request_id JOIN review_item ri ON ri.id=r.review_item_id WHERE rr.telegram_chat_id=$1 AND rr.delivery_status='QUEUED' AND r.status IN ('PENDING_SEND','OPEN','EXPIRED') AND ri.status IN ('PENDING_SEND','OPEN')`, a.chat).Scan(&n))
	return n
}

func tg9CheckCard(a *tg9App) error {
	live, waiting := tg9Live(a, a.chat), tg9Waiting(a)
	if live > 1 {
		return tearhost.Assert("one-live-card", fmt.Sprintf("chat has %d live cards", live))
	}
	if live == 0 && waiting > 0 {
		return tearhost.Assert("waiting-implies-live", fmt.Sprintf("chat has 0 live and %d waiting cards", waiting))
	}
	return nil
}

func tg9CardDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg9-card-admission",
			Description: "one live card per chat under admit/deliver/fail/close/expire/renew/continue/claim/sweep events, two calls at a time",
			MaxSteps:    10,
			Concurrency: 2,
			Hosts:       []string{"app"},
		},
		NewState: func() any { return &tg9CardState{} },
		Open:     tg9Open,
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			st := w.State.(*tg9CardState)
			n := st.N
			ops := []tearhost.Choice{
				tearhost.Generated("admit", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("admit")},
					tearhost.GenField{Name: "i", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "other", Gen: tearhost.GConst(-1)},
				), 2),
				tearhost.Generated("sweep", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("sweep")},
					tearhost.GenField{Name: "i", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "other", Gen: tearhost.GConst(-1)},
				), 1),
				tearhost.Generated("close-deliver", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("close-deliver")},
					tearhost.GenField{Name: "i", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "other", Gen: tearhost.GConst(-1)},
				), 2),
				tearhost.Generated("fail-fresh", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("fail-fresh")},
					tearhost.GenField{Name: "i", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "other", Gen: tearhost.GConst(-1)},
				), 2),
				tearhost.Generated("late-yield", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("late-yield")},
					tearhost.GenField{Name: "i", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "other", Gen: tearhost.GConst(-1)},
				), 2),
				tearhost.Generated("release-oldest", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("release-oldest")},
					tearhost.GenField{Name: "i", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "other", Gen: tearhost.GConst(-1)},
				), 2),
			}
			if n > 0 {
				idx := tearhost.GInt(0, int64(n-1))
				other := tearhost.GInt(-1, int64(n-1))
				grp := func(op string, weight int, withOther bool) tearhost.Choice {
					og := tearhost.GConst(-1)
					if withOther {
						og = other
					}
					return tearhost.Generated(op, tearhost.GObject(
						tearhost.GenField{Name: "op", Gen: tearhost.GConst(op)},
						tearhost.GenField{Name: "i", Gen: idx},
						tearhost.GenField{Name: "other", Gen: og},
					), weight)
				}
				ops = append(ops,
					grp("deliver", 3, false), grp("fail", 3, false), grp("close", 2, false),
					grp("expire-request", 1, false), grp("expire-copy", 2, false), grp("renew", 2, false),
					grp("continue", 1, false), grp("claim", 1, false), grp("claim-deliver", 2, true),
					grp("sweep-deliver", 1, false),
				)
			}
			return ops, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act tg9CardAct
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			a := w.App.(*tg9App)
			st := w.State.(*tg9CardState)
			if err := tg9Event(a, act, st); err != nil {
				return nil, err
			}
			w.Send("app", raw)
			return raw, nil
		},
		Round: func(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
			a := w.App.(*tg9App)
			st := w.State.(*tg9CardState)
			acts := make([]tg9CardAct, len(raws))
			for i, raw := range raws {
				if err := json.Unmarshal(raw, &acts[i]); err != nil {
					return nil, err
				}
			}
			errs := make([]error, len(acts))
			done := make(chan int)
			var mu sync.Mutex
			for i := range acts {
				go func(j int) {
					mu.Lock()
					errs[j] = tg9Event(a, acts[j], st)
					mu.Unlock()
					done <- j
				}(i)
			}
			for range acts {
				<-done
			}
			out := make([]tearhost.Raw, len(acts))
			for i := range acts {
				if errs[i] != nil {
					return nil, errs[i]
				}
				out[i] = raws[i]
				w.Send("app", raws[i])
			}
			return out, nil
		},
		Check: func(w *tearhost.World) error {
			return tg9CheckCard(w.App.(*tg9App))
		},
	}
}

func tg9SweepDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg9-sweep-bounded",
			Description: "sweep does no work at limit 0 or under cancelled context",
			MaxSteps:    6,
			Concurrency: 2,
			Hosts:       []string{"app"},
		},
		Open: tg9Open,
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("zero", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("zero")}), 1),
				tearhost.Generated("cancel", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("cancel")}), 1),
				tearhost.Generated("expire", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("expire")}), 2),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in struct {
				Op string `json:"op"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			a := w.App.(*tg9App)
			p := NewProcessor(a.pool, nil)
			if in.Op == "zero" {
				expired, released, err := p.SweepReviewProjections(a.ctx, 0)
				if err != nil || expired != 0 || released != 0 {
					return nil, tearhost.Assert("sweep-zero-noop", fmt.Sprintf("zero sweep expired=%d released=%d err=%v", expired, released, err))
				}
			} else if in.Op == "expire" {
				sp, cleanup, err := tg9SweepPool(a)
				tg9Must(err)
				defer cleanup()
				tg9Admit(a)
				reqs, recips, _ := tg9Tracked(a)
				if len(reqs) > 0 {
					tg9Deliver(a, reqs[len(reqs)-1], recips[len(recips)-1])
					_, e2 := a.pool.Exec(a.ctx, `UPDATE review_request_recipient SET card_expires_at=now()-interval '1 minute' WHERE id=$1`, recips[len(recips)-1])
					tg9Must(e2)
					expired, _, serr := (&Processor{pool: sp}).SweepReviewProjections(a.ctx, 1000)
					if serr != nil || expired < 1 {
						return nil, tearhost.Assert("sweep-expires-due-copy", fmt.Sprintf("expired=%d err=%v", expired, serr))
					}
					var st string
					tg9Must(a.pool.QueryRow(a.ctx, `SELECT delivery_status FROM review_request_recipient WHERE id=$1`, recips[len(recips)-1]).Scan(&st))
					if st == "SENT" {
						return nil, tearhost.Assert("sweep-expires-due-copy", "due SENT copy still SENT after sweep")
					}
				}
			} else {
				ctx, cancel := context.WithCancel(a.ctx)
				cancel()
				expired, released, err := p.SweepReviewProjections(ctx, 1000)
				if err == nil || expired != 0 || released != 0 {
					return nil, tearhost.Assert("sweep-cancel-noop", fmt.Sprintf("cancelled sweep expired=%d released=%d err=%v", expired, released, err))
				}
			}
			w.Send("app", raw)
			return raw, nil
		},
	}
}

func init() {
	RegisterTear(tg9CardDef(), tg9SweepDef())
}
