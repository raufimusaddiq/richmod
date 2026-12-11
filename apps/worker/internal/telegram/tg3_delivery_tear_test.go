package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func tg3DeliveryTx(f *tg3Fixture, seq int, sourceType string) (string, error) {
	var txID, srcID string
	if err := f.pool.QueryRow(f.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,created_by_user_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',42000,now(),CASE WHEN $2 LIKE 'TELEGRAM%' THEN $3::uuid END) RETURNING id`, f.householdID, sourceType, f.userA).Scan(&txID); err != nil {
		return "", err
	}
	if err := f.pool.QueryRow(f.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,$2,$3,now(),$4,'PROCESSED') RETURNING id`, f.householdID, sourceType, fmt.Sprintf("tg3-delivery-%d-%d", f.stamp, seq), []byte(fmt.Sprint(f.stamp, seq))).Scan(&srcID); err != nil {
		return "", err
	}
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TEST')`, txID, srcID); err != nil {
		return "", err
	}
	return txID, nil
}

func tg3Enqueue(f *tg3Fixture, txID string, chat, replyTo int64) (string, error) {
	tx, err := f.pool.Begin(f.ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(f.ctx)
	if err := EnqueueReviewRequest(f.ctx, tx, txID, "UNKNOWN_PURPOSE", chat, replyTo, "🟡 Perlu ditinjau\n\nNominal: Rp42.000"); err != nil {
		return "", err
	}
	if err := tx.Commit(f.ctx); err != nil {
		return "", err
	}
	return tg3Row(f.ctx, f.pool, `SELECT id FROM review_request WHERE transaction_id=$1`, txID)
}

type tg3Queued struct {
	JobID   string
	Payload SendPayload
}

func tg3Sends(f *tg3Fixture, reqID string, chat int64) ([]tg3Queued, error) {
	rows, err := f.pool.Query(f.ctx, `SELECT id,payload_json::text FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id'=$1 AND payload_json->>'chat_id'=$2::bigint::text ORDER BY created_at,id`, reqID, chat)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []tg3Queued
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		p, err := DecodeSendPayload(json.RawMessage(raw))
		if err != nil {
			return nil, fmt.Errorf("queued card payload does not decode: %v (%s)", err, raw)
		}
		out = append(out, tg3Queued{JobID: id, Payload: p})
	}
	return out, rows.Err()
}

func tg3Status(f *tg3Fixture, reqID string, chat int64) (string, error) {
	return tg3Row(f.ctx, f.pool, `SELECT delivery_status FROM review_request_recipient WHERE review_request_id=$1 AND telegram_chat_id=$2`, reqID, chat)
}

func tg3SweepReal(f *tg3Fixture, p *Processor, limit int) error {
	sp, err := tg3SweepPool(f)
	if err != nil {
		return err
	}
	_, _, err = (&Processor{pool: sp}).SweepReviewProjections(f.ctx, limit)
	return err
}

func tg3SweepPool(f *tg3Fixture) (*pgxpool.Pool, error) {
	if f.sweepPool != nil {
		return f.sweepPool, nil
	}
	schema := fmt.Sprintf("tg3_sweep_%d", f.stamp)
	stmts := []string{
		"CREATE SCHEMA " + schema,
		fmt.Sprintf(`CREATE VIEW %s.review_request AS SELECT * FROM public.review_request WHERE household_id='%s'`, schema, f.householdID),
		fmt.Sprintf(`CREATE VIEW %s.review_item AS SELECT * FROM public.review_item WHERE household_id='%s'`, schema, f.householdID),
		fmt.Sprintf(`CREATE VIEW %s.review_request_recipient AS SELECT * FROM public.review_request_recipient WHERE review_request_id IN (SELECT id FROM public.review_request WHERE household_id='%s')`, schema, f.householdID),
		fmt.Sprintf(`CREATE VIEW %s.job AS SELECT * FROM public.job WHERE payload_json->>'review_request_id' IN (SELECT id::text FROM public.review_request WHERE household_id='%s')`, schema, f.householdID),
	}
	for _, stmt := range stmts {
		if _, err := f.pool.Exec(f.ctx, stmt); err != nil {
			return nil, err
		}
	}
	cfg, err := pgxpool.ParseConfig(f.url)
	if err != nil {
		return nil, err
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	sp, err := pgxpool.NewWithConfig(f.ctx, cfg)
	if err != nil {
		return nil, err
	}
	f.sweepPool, f.sweepSchema = sp, schema
	return sp, nil
}

func tg3Resolve(f *tg3Fixture, reqID string) error {
	var cat string
	if err := f.pool.QueryRow(f.ctx, `SELECT id FROM category WHERE household_id=$1 LIMIT 1`, f.householdID).Scan(&cat); err != nil {
		return err
	}
	if _, err := f.pool.Exec(f.ctx, `WITH item AS (UPDATE review_item ri SET status='RESOLVED',resolved_at=now(),resolved_by_user_id=$2,resolution_action='TELEGRAM_CONFIRM' FROM review_request r WHERE r.id=$1 AND ri.id=r.review_item_id RETURNING ri.transaction_id) UPDATE transaction SET status='CONFIRMED',confirmed_at=now(),category_id=$3 WHERE id IN (SELECT transaction_id FROM item)`, reqID, f.userA, cat); err != nil {
		return err
	}
	_, err := f.pool.Exec(f.ctx, `UPDATE review_request SET status='RESOLVED',resolved_at=now() WHERE id=$1`, reqID)
	return err
}

func tg3Category(f *tg3Fixture) (string, error) {
	return tg3Row(f.ctx, f.pool, `INSERT INTO category(household_id,name,slug) VALUES($1,'Makan','makan-tg3') RETURNING id`, f.householdID)
}

func tg3ConcurrentProjectionRound(f *tg3Fixture, nextTx func(string) (string, error)) error {
	ctx := f.ctx
	var txs [2]string
	for i, user := range []string{f.userA, f.userB} {
		tid, err := nextTx("BANK_EMAIL")
		if err != nil {
			return err
		}
		txs[i] = tid
		if _, err := f.pool.Exec(ctx, `UPDATE transaction SET created_by_user_id=$2 WHERE id=$1`, tid, user); err != nil {
			return err
		}
	}
	start := make(chan struct{})
	errs := make(chan error, 2)
	for _, tid := range txs {
		go func(tid string) {
			cctx, cancel := context.WithTimeout(ctx, 120*time.Second)
			defer cancel()
			tx, err := f.pool.Begin(cctx)
			if err != nil {
				errs <- err
				return
			}
			defer tx.Rollback(cctx)
			<-start
			if err := EnqueueReviewRequest(cctx, tx, tid, "UNKNOWN_PURPOSE", f.chatA, 0, "🟡 Perlu ditinjau"); err != nil {
				errs <- err
				return
			}
			time.Sleep(20 * time.Millisecond)
			errs <- tx.Commit(cctx)
		}(tid)
	}
	close(start)
	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil {
			return fmt.Errorf("concurrent projection failed: %v", err)
		}
	}
	return nil
}

func tg3DeliveryCase(f *tg3Fixture, name string) error {
	ctx := f.ctx
	p := NewProcessor(f.pool, boundReviewGateway{})
	seq := 0
	nextTx := func(st string) (string, error) { seq++; return tg3DeliveryTx(f, seq, st) }
	switch name {
	case "threads-only-originator":
		if _, err := tg3Category(f); err != nil {
			return err
		}
		txID, err := nextTx("TELEGRAM_TEXT")
		if err != nil {
			return err
		}
		reqID, err := tg3Enqueue(f, txID, f.chatA, 77)
		if err != nil {
			return err
		}
		own, err := tg3Sends(f, reqID, f.chatA)
		if err != nil {
			return err
		}
		spouse, err := tg3Sends(f, reqID, f.chatB)
		if err != nil {
			return err
		}
		if err := tg3True("own-spouse-count", len(own) == 1 && len(spouse) == 1, fmt.Sprintf("own=%d spouse=%d", len(own), len(spouse))); err != nil {
			return err
		}
		if err := tg3True("own-threads", own[0].Payload.ReplyToMessageID == 77 && !strings.Contains(own[0].Payload.Text, "Dari "), fmt.Sprintf("%+v", own[0].Payload)); err != nil {
			return err
		}
		if err := tg3True("spouse-not-threaded", spouse[0].Payload.ReplyToMessageID == 0 && strings.HasSuffix(spouse[0].Payload.Text, "\n\nDari Rina"), fmt.Sprintf("%+v", spouse[0].Payload)); err != nil {
			return err
		}
		if err := tg3Resolve(f, reqID); err != nil {
			return err
		}
		tx2, err := nextTx("BANK_EMAIL")
		if err != nil {
			return err
		}
		req2, err := tg3Enqueue(f, tx2, f.chatA, 0)
		if err != nil {
			return err
		}
		for _, chat := range []int64{f.chatA, f.chatB} {
			s, err := tg3MustSends(f, req2, chat)
			if err != nil {
				return err
			}
			if len(s) != 1 || s[0].Payload.ReplyToMessageID != 0 || strings.Contains(s[0].Payload.Text, "Dari ") {
				return fmt.Errorf("household-level card for chat %d = %+v", chat, s)
			}
		}
		return nil
	case "enqueue-reuses-projection":
		txID, err := nextTx("TELEGRAM_TEXT")
		if err != nil {
			return err
		}
		reqID, err := tg3Enqueue(f, txID, f.chatA, 77)
		if err != nil {
			return err
		}
		again, err := tg3Enqueue(f, txID, f.chatA, 78)
		if err != nil {
			return err
		}
		if err := tg3Expect("reuse-id", again, reqID); err != nil {
			return err
		}
		n, err := tg3Count(ctx, f.pool, `SELECT count(*) FROM review_request WHERE transaction_id=$1`, txID)
		if err != nil {
			return err
		}
		sendsA, err := tg3MustSends(f, reqID, f.chatA)
		if err != nil {
			return err
		}
		sendsB, err := tg3MustSends(f, reqID, f.chatB)
		if err != nil {
			return err
		}
		if err := tg3True("reuse-count", n == 1 && len(sendsA) == 1 && len(sendsB) == 1, fmt.Sprintf("requests=%d", n)); err != nil {
			return err
		}
		return nil
	case "pacing-expiry-sweep":
		if _, err := tg3Category(f); err != nil {
			return err
		}
		var reqs []string
		for i := 0; i < 4; i++ {
			txID, err := nextTx("TELEGRAM_TEXT")
			if err != nil {
				return err
			}
			r, err := tg3Enqueue(f, txID, f.chatA, int64(100+i))
			if err != nil {
				return err
			}
			reqs = append(reqs, r)
		}
		st0, err := tg3Status(f, reqs[0], f.chatA)
		if err != nil {
			return err
		}
		sends0, err := tg3MustSends(f, reqs[0], f.chatA)
		if err != nil {
			return err
		}
		if err := tg3True("first-sent", st0 == "PENDING" && len(sends0) == 1, fmt.Sprintf("%s", st0)); err != nil {
			return err
		}
		for i, r := range reqs[1:] {
			st, err := tg3Status(f, r, f.chatA)
			if err != nil {
				return err
			}
			rs, err := tg3MustSends(f, r, f.chatA)
			if err != nil {
				return err
			}
			if st != "QUEUED" || len(rs) != 0 {
				return fmt.Errorf("card %d must wait: %s sends=%d", i+1, st, len(rs))
			}
		}
		if err := tg3SweepReal(f, p, 100); err != nil {
			return err
		}
		st1, err := tg3Status(f, reqs[1], f.chatA)
		if err != nil {
			return err
		}
		if st1 != "QUEUED" {
			return fmt.Errorf("sweep released a card while one is live: %s", st1)
		}
		if err := tg3Resolve(f, reqs[0]); err != nil {
			return err
		}
		st1, err = tg3Status(f, reqs[1], f.chatA)
		if err != nil {
			return err
		}
		st2, err := tg3Status(f, reqs[2], f.chatA)
		if err != nil {
			return err
		}
		sends1, err := tg3MustSends(f, reqs[1], f.chatA)
		if err != nil {
			return err
		}
		if st1 != "PENDING" || len(sends1) != 1 || st2 != "QUEUED" {
			return fmt.Errorf("closing live must release oldest queued: %s/%s", st1, st2)
		}
		return nil
	case "pacing-per-copy-expiry":
		if _, err := tg3Category(f); err != nil {
			return err
		}
		var reqs []string
		for i := 0; i < 2; i++ {
			txID, err := nextTx("TELEGRAM_TEXT")
			if err != nil {
				return err
			}
			r, err := tg3Enqueue(f, txID, f.chatA, int64(100+i))
			if err != nil {
				return err
			}
			reqs = append(reqs, r)
		}
		if err := tg3Resolve(f, reqs[0]); err != nil {
			return err
		}
		if err := p.BindReviewMessage(ctx, reqs[1], f.chatA, 501, "🟡 Perlu ditinjau"); err != nil {
			return err
		}
		if err := p.BindReviewMessage(ctx, reqs[1], f.chatB, 502, "🟡 Perlu ditinjau"); err != nil {
			return err
		}
		if _, err := f.pool.Exec(ctx, `UPDATE review_request_recipient SET card_expires_at=now()-interval '100 years' WHERE review_request_id=$1 AND telegram_chat_id=$2`, reqs[1], f.chatA); err != nil {
			return err
		}
		if err := tg3SweepReal(f, p, 100); err != nil {
			return err
		}
		retire := func(msg int64) (int, error) {
			return tg3Count(ctx, f.pool, `SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND payload_json->>'review_request_id'=$1 AND payload_json->>'message_id'=$2::bigint::text`, reqs[1], msg)
		}
		var reqSt, itemSt string
		if err := f.pool.QueryRow(ctx, `SELECT r.status,ri.status FROM review_request r JOIN review_item ri ON ri.id=r.review_item_id WHERE r.id=$1`, reqs[1]).Scan(&reqSt, &itemSt); err != nil {
			return err
		}
		stA, err := tg3Status(f, reqs[1], f.chatA)
		if err != nil {
			return err
		}
		stB, err := tg3Status(f, reqs[1], f.chatB)
		if err != nil {
			return err
		}
		ret501, err := retire(501)
		if err != nil {
			return err
		}
		ret502, err := retire(502)
		if err != nil {
			return err
		}
		if reqSt != "OPEN" || stA != "EXPIRED" || stB != "SENT" || ret501 != 1 || ret502 != 0 {
			return fmt.Errorf("per-copy expiry: request=%s A=%s B=%s", reqSt, stA, stB)
		}
		recA, err := tg3Row(ctx, f.pool, `SELECT id FROM review_request_recipient WHERE review_request_id=$1 AND telegram_chat_id=$2`, reqs[1], f.chatA)
		if err != nil {
			return err
		}
		bot, fake := tg3NewFake(nil)
		if err := p.RetireReviewCard(ctx, bot, RetireCardPayload{ReviewRequestID: reqs[1], RecipientID: recA, ChatID: f.chatA, MessageID: 501, Status: "EXPIRED"}); err != nil {
			return err
		}
		if calls := fake.recorded(); len(calls) != 1 || !strings.Contains(fmt.Sprint(calls[0].Body["text"]), "Kotak Tinjauan") {
			return fmt.Errorf("expired copy retirement = %+v", calls)
		}
		return nil
	case "pacing-expiry-sweep2":
		if _, err := tg3Category(f); err != nil {
			return err
		}
		var reqs []string
		for i := 0; i < 2; i++ {
			txID, err := nextTx("TELEGRAM_TEXT")
			if err != nil {
				return err
			}
			r, err := tg3Enqueue(f, txID, f.chatA, int64(100+i))
			if err != nil {
				return err
			}
			reqs = append(reqs, r)
		}
		if err := tg3Resolve(f, reqs[0]); err != nil {
			return err
		}
		if err := p.BindReviewMessage(ctx, reqs[1], f.chatA, 501, "x"); err != nil {
			return err
		}
		if err := p.BindReviewMessage(ctx, reqs[1], f.chatB, 502, "x"); err != nil {
			return err
		}
		retire := func(msg int64) (int, error) {
			return tg3Count(ctx, f.pool, `SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND payload_json->>'review_request_id'=$1 AND payload_json->>'message_id'=$2::bigint::text`, reqs[1], msg)
		}
		var reqSt, itemSt string
		if _, err := f.pool.Exec(ctx, `UPDATE review_request_recipient SET card_expires_at=now()-interval '100 years' WHERE review_request_id=$1 AND telegram_chat_id=$2`, reqs[1], f.chatA); err != nil {
			return err
		}
		if _, err := f.pool.Exec(ctx, `UPDATE review_request_recipient SET card_expires_at=now()-interval '100 years' WHERE review_request_id=$1 AND telegram_chat_id=$2`, reqs[1], f.chatB); err != nil {
			return err
		}
		if err := tg3SweepReal(f, p, 100); err != nil {
			return err
		}
		if err := f.pool.QueryRow(ctx, `SELECT r.status,ri.status FROM review_request r JOIN review_item ri ON ri.id=r.review_item_id WHERE r.id=$1`, reqs[1]).Scan(&reqSt, &itemSt); err != nil {
			return err
		}
		ret502, err := retire(502)
		if err != nil {
			return err
		}
		ret501, err := retire(501)
		if err != nil {
			return err
		}
		if reqSt != "EXPIRED" || (itemSt != "OPEN" && itemSt != "PENDING_SEND") || ret502 != 1 || ret501 != 1 {
			return fmt.Errorf("expired projection: request=%s item=%s", reqSt, itemSt)
		}
		if err := tg3SweepReal(f, p, 100); err != nil {
			return err
		}
		ret501, err = retire(501)
		if err != nil {
			return err
		}
		ret502, err = retire(502)
		if err != nil {
			return err
		}
		if ret501 != 1 || ret502 != 1 {
			return fmt.Errorf("second sweep retired cards again")
		}
		upd := telegramUpdate{}
		upd.Message.Chat.ID, upd.Message.From.ID, upd.Message.MessageID = f.chatA, f.chatA, 9001
		upd.Message.ReplyToMessage = &struct {
			MessageID int64 `json:"message_id"`
		}{MessageID: 501}
		if err := p.renewExpiredReviewProjection(ctx, f.householdID, upd); err != nil {
			return err
		}
		if err := f.pool.QueryRow(ctx, `SELECT status FROM review_request WHERE id=$1`, reqs[1]).Scan(&reqSt); err != nil {
			return err
		}
		stA, err := tg3Status(f, reqs[1], f.chatA)
		if err != nil {
			return err
		}
		stB, err := tg3Status(f, reqs[1], f.chatB)
		if err != nil {
			return err
		}
		if reqSt != "OPEN" || stA != "SENT" || stB != "EXPIRED" {
			return fmt.Errorf("typed renewal: request=%s A=%s B=%s", reqSt, stA, stB)
		}
		return nil
	case "deliver-retry-bind":
		txID, err := nextTx("TELEGRAM_TEXT")
		if err != nil {
			return err
		}
		reqID, err := tg3Enqueue(f, txID, f.chatA, 77)
		if err != nil {
			return err
		}
		sends, err := tg3MustSends(f, reqID, f.chatA)
		if err != nil {
			return err
		}
		if len(sends) != 1 {
			return fmt.Errorf("want 1 send, got %d", len(sends))
		}
		send := sends[0]
		bot, fake := tg3NewFake(func(method string) (int, string) { return 200, `{"ok":true,"result":{"message_id":901}}` })
		if _, err := f.pool.Exec(ctx, `UPDATE review_request_recipient SET telegram_chat_id=-telegram_chat_id WHERE review_request_id=$1 AND telegram_chat_id=$2`, reqID, f.chatA); err != nil {
			return err
		}
		if err := p.DeliverSend(ctx, bot, send.JobID, f.householdID, send.Payload); err == nil {
			return fmt.Errorf("bind failure must fail the attempt")
		}
		if _, err := f.pool.Exec(ctx, `UPDATE review_request_recipient SET telegram_chat_id=-telegram_chat_id WHERE review_request_id=$1 AND telegram_chat_id=$2`, reqID, -f.chatA); err != nil {
			return err
		}
		if err := p.DeliverSend(ctx, bot, send.JobID, f.householdID, send.Payload); err != nil {
			return err
		}
		sent := 0
		for _, c := range fake.recorded() {
			if c.Method == "sendMessage" {
				sent++
			}
		}
		var bound int64
		if err := f.pool.QueryRow(ctx, `SELECT COALESCE(telegram_message_id,0) FROM review_request_recipient WHERE review_request_id=$1 AND telegram_chat_id=$2`, reqID, f.chatA).Scan(&bound); err != nil {
			return err
		}
		st, err := tg3Status(f, reqID, f.chatA)
		if err != nil {
			return err
		}
		if sent != 1 || bound != 901 || st != "SENT" {
			return fmt.Errorf("sendMessage calls=%d bound=%d status=%s", sent, bound, st)
		}
		return nil
	case "terminal-failure-releases":
		var reqs []string
		for i := 0; i < 4; i++ {
			txID, err := nextTx("TELEGRAM_TEXT")
			if err != nil {
				return err
			}
			r, err := tg3Enqueue(f, txID, f.chatA, int64(200+i))
			if err != nil {
				return err
			}
			reqs = append(reqs, r)
		}
		sends, err := tg3MustSends(f, reqs[0], f.chatA)
		if err != nil {
			return err
		}
		if len(sends) != 1 {
			return fmt.Errorf("want 1 send, got %d", len(sends))
		}
		send := sends[0]
		cause := &APIError{Method: "sendMessage", StatusCode: 403, Description: "Forbidden: bot was blocked by the user"}
		tx, err := f.pool.Begin(ctx)
		if err != nil {
			return err
		}
		if err := ReviewDeliveryFailedTx(ctx, tx, send.JobID, send.Payload, cause); err != nil {
			tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		var derr, itemSt string
		if err := f.pool.QueryRow(ctx, `SELECT COALESCE(rr.delivery_error,''),ri.status FROM review_request_recipient rr JOIN review_request r ON r.id=rr.review_request_id JOIN review_item ri ON ri.id=r.review_item_id WHERE r.id=$1 AND rr.telegram_chat_id=$2`, reqs[0], f.chatA).Scan(&derr, &itemSt); err != nil {
			return err
		}
		st0, err := tg3Status(f, reqs[0], f.chatA)
		if err != nil {
			return err
		}
		st1, err := tg3Status(f, reqs[1], f.chatA)
		if err != nil {
			return err
		}
		st2, err := tg3Status(f, reqs[2], f.chatA)
		if err != nil {
			return err
		}
		if st0 != "FAILED" || !strings.Contains(derr, "bot was blocked") || (itemSt != "OPEN" && itemSt != "PENDING_SEND") {
			return fmt.Errorf("failed delivery: status=%s error=%q item=%s", st0, derr, itemSt)
		}
		if st1 != "PENDING" || st2 != "QUEUED" {
			return fmt.Errorf("failed card must free slot for next only: %s/%s", st1, st2)
		}
		return nil
	case "followup-supersedes":
		if _, err := tg3Category(f); err != nil {
			return err
		}
		txID, err := nextTx("TELEGRAM_TEXT")
		if err != nil {
			return err
		}
		reqID, err := tg3Enqueue(f, txID, f.chatA, 77)
		if err != nil {
			return err
		}
		if err := p.BindReviewMessage(ctx, reqID, f.chatA, 610, "🟡 Perlu ditinjau"); err != nil {
			return err
		}
		if err := p.BindReviewMessage(ctx, reqID, f.chatA, 611, "Pilih kategori pengeluaran:"); err != nil {
			return err
		}
		raw, err := tg3Row(ctx, f.pool, `SELECT payload_json::text FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND payload_json->>'review_request_id'=$1 AND payload_json->>'message_id'='610'`, reqID)
		if err != nil {
			return err
		}
		payload, err := DecodeRetireCardPayload(json.RawMessage(raw))
		if err != nil {
			return err
		}
		if !payload.Superseded {
			return fmt.Errorf("superseded retirement payload = %s", raw)
		}
		bot, fake := tg3NewFake(nil)
		if err := p.RetireReviewCard(ctx, bot, payload); err != nil {
			return err
		}
		calls := fake.recorded()
		if len(calls) != 1 || calls[0].Method != "editMessageText" || calls[0].Body["message_id"] != float64(610) || calls[0].Body["text"] != "🟡 Perlu ditinjau\n\nDilanjutkan di pesan berikutnya." {
			return fmt.Errorf("superseded card retirement = %+v", calls)
		}
		cur := payload
		cur.MessageID = 611
		if err := p.RetireReviewCard(ctx, bot, cur); err != nil {
			return err
		}
		if len(fake.recorded()) != 1 {
			return fmt.Errorf("live card lost buttons")
		}
		if err := tg3Resolve(f, reqID); err != nil {
			return err
		}
		var msgs []int64
		rows, err := f.pool.Query(ctx, `SELECT (payload_json->>'message_id')::bigint FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND status='PENDING' AND payload_json->>'review_request_id'=$1 AND payload_json->>'status'='RESOLVED' ORDER BY 1`, reqID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			msgs = append(msgs, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(msgs) != 1 || msgs[0] != 611 {
			return fmt.Errorf("close retirements = %v", msgs)
		}
		total, err := tg3Count(ctx, f.pool, `SELECT count(DISTINCT payload_json->>'message_id') FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND payload_json->>'review_request_id'=$1`, reqID)
		if err != nil {
			return err
		}
		if total != 2 {
			return fmt.Errorf("every message must be retired, got %d", total)
		}
		closing := RetireCardPayload{ReviewRequestID: reqID, RecipientID: payload.RecipientID, ChatID: f.chatA, MessageID: 611, Status: "RESOLVED"}
		bot2, fake2 := tg3NewFake(nil)
		if err := p.RetireReviewCard(ctx, bot2, closing); err != nil {
			return err
		}
		if calls := fake2.recorded(); len(calls) != 1 || !strings.HasSuffix(fmt.Sprint(calls[0].Body["text"]), "Sudah diselesaikan oleh Rina di Telegram.\nDisimpan sebagai Makan.") {
			return fmt.Errorf("resolved retirement = %+v", calls)
		}
		return nil
	case "deliver-edit-notmodified":
		txID, err := nextTx("TELEGRAM_TEXT")
		if err != nil {
			return err
		}
		reqID, err := tg3Enqueue(f, txID, f.chatA, 77)
		if err != nil {
			return err
		}
		if err := p.BindReviewMessage(ctx, reqID, f.chatA, 700, "🟡 Perlu ditinjau"); err != nil {
			return err
		}
		markup := &InlineKeyboardMarkup{InlineKeyboard: [][]InlineKeyboardButton{{{Text: "Abaikan", CallbackData: "review:ignore"}}}}
		edit := EditPayload{ChatID: f.chatA, MessageID: 700, Text: "Pilih kategori pengeluaran:", ReplyMarkup: markup, ReviewRequestID: reqID}
		bot, fake := tg3NewFake(func(method string) (int, string) {
			return 400, `{"ok":false,"error_code":400,"description":"Bad Request: message is not modified: specified new message content and reply markup are exactly the same"}`
		})
		if err := p.DeliverEdit(ctx, bot, "", f.householdID, edit); err != nil {
			return fmt.Errorf("not modified must succeed: %v", err)
		}
		if calls := fake.recorded(); len(calls) != 1 || calls[0].Method != "editMessageText" {
			return fmt.Errorf("double tap must not send new message: %+v", calls)
		}
		jobID, err := tg3Row(ctx, f.pool, `INSERT INTO job(type,payload_json,status) VALUES('EDIT_TELEGRAM_MESSAGE',jsonb_build_object('chat_id',$1::bigint,'message_id',700,'text','x','review_request_id',$2::text),'RUNNING') RETURNING id`, f.chatA, reqID)
		if err != nil {
			return err
		}
		bot, fake = tg3NewFake(func(method string) (int, string) {
			if method == "sendMessage" {
				return 200, `{"ok":true,"result":{"message_id":701}}`
			}
			return 400, `{"ok":false,"error_code":400,"description":"Bad Request: message can't be edited"}`
		})
		if err := p.DeliverEdit(ctx, bot, jobID, f.householdID, edit); err != nil {
			return err
		}
		calls := fake.recorded()
		if len(calls) < 2 || calls[1].Method != "sendMessage" || calls[1].Body["reply_markup"] == nil {
			return fmt.Errorf("uneditable card must be re-sent with buttons: %+v", calls)
		}
		var bound int64
		if err := f.pool.QueryRow(ctx, `SELECT telegram_message_id FROM review_request_recipient WHERE review_request_id=$1 AND telegram_chat_id=$2`, reqID, f.chatA).Scan(&bound); err != nil {
			return err
		}
		if bound != 701 {
			return fmt.Errorf("re-sent card not bound: %d", bound)
		}
		if err := p.DeliverEdit(ctx, bot, jobID, f.householdID, edit); err != nil {
			return err
		}
		sends := 0
		for _, c := range fake.recorded() {
			if c.Method == "sendMessage" {
				sends++
			}
		}
		if sends != 1 {
			return fmt.Errorf("retry re-sent card: %d sends", sends)
		}
		bot, fake = tg3NewFake(func(string) (int, string) {
			return 400, `{"ok":false,"error_code":400,"description":"Bad Request: can't parse entities"}`
		})
		err = p.DeliverEdit(ctx, bot, "", f.householdID, EditPayload{ChatID: f.chatA, MessageID: 5, Text: "x"})
		if !tg3ErrIsPermanent(err) {
			return fmt.Errorf("rejected plain edit must fail terminally: %v", err)
		}
		for _, c := range fake.recorded() {
			if c.Method == "sendMessage" {
				return fmt.Errorf("plain edit replaced by unbound message")
			}
		}
		return nil
	case "late-tap-answered":
		if _, err := tg3Category(f); err != nil {
			return err
		}
		txID, err := nextTx("TELEGRAM_TEXT")
		if err != nil {
			return err
		}
		reqID, err := tg3Enqueue(f, txID, f.chatA, 77)
		if err != nil {
			return err
		}
		if err := p.BindReviewMessage(ctx, reqID, f.chatB, 801, "🟡 Perlu ditinjau"); err != nil {
			return err
		}
		if err := tg3Resolve(f, reqID); err != nil {
			return err
		}
		catID, err := tg3Row(ctx, f.pool, `SELECT id::text FROM category WHERE household_id=$1 ORDER BY slug LIMIT 1`, f.householdID)
		if err != nil {
			return err
		}
		tap := func(chat, message int64, data string) (string, error) {
			upd := telegramUpdate{}
			upd.Message.Chat.ID = chat
			upd.Message.From.ID = chat
			upd.Message.MessageID = message
			upd.CallbackQuery = &telegramCallbackQuery{ID: fmt.Sprint("cb-", message), Data: data}
			upd.CallbackQuery.From.ID = chat
			upd.CallbackQuery.Message.Chat.ID = chat
			upd.CallbackQuery.Message.MessageID = message
			raw, err := json.Marshal(upd)
			if err != nil {
				return "", err
			}
			srcID, err := tg3Row(ctx, f.pool, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_CALLBACK',$2,now(),$3,'RECEIVED') RETURNING id`, f.householdID, fmt.Sprintf("tg3-late-tap-%d-%d", f.stamp, message), raw)
			if err != nil {
				return "", err
			}
			if _, err := f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2)`, srcID, raw); err != nil {
				return "", err
			}
			if err := p.Process(ctx, srcID); err != nil {
				return "", err
			}
			return tg3Row(ctx, f.pool, `SELECT payload_json->>'text' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'chat_id'=$1::bigint::text AND payload_json->>'reply_to_message_id'=$2::bigint::text ORDER BY created_at DESC LIMIT 1`, chat, message)
		}
		reply, err := tap(f.chatB, 801, "review:cat:"+catID)
		if err != nil {
			return err
		}
		if reply != "Kartu ini sudah dijawab: disimpan sebagai Makan oleh Rina." {
			return fmt.Errorf("late tap reply = %q", reply)
		}
		tx2, err := nextTx("TELEGRAM_TEXT")
		if err != nil {
			return err
		}
		expReq, err := tg3Enqueue(f, tx2, f.chatA, 78)
		if err != nil {
			return err
		}
		if err := p.BindReviewMessage(ctx, expReq, f.chatA, 802, "🟡 Perlu ditinjau"); err != nil {
			return err
		}
		if _, err := f.pool.Exec(ctx, `UPDATE review_request SET status='EXPIRED',expires_at=now()-interval '1 day' WHERE id=$1`, expReq); err != nil {
			return err
		}
		if _, err := tap(f.chatA, 802, "review:edit"); err != nil {
			return err
		}
		st, err := tg3Row(ctx, f.pool, `SELECT status FROM review_request WHERE id=$1`, expReq)
		if err != nil {
			return err
		}
		if st != "EXPIRED" {
			return fmt.Errorf("tap renewed expired projection: %s", st)
		}
		return nil
	case "reply-superseded":
		if _, err := tg3Category(f); err != nil {
			return err
		}
		txID, err := nextTx("TELEGRAM_TEXT")
		if err != nil {
			return err
		}
		reqID, err := tg3Enqueue(f, txID, f.chatA, 77)
		if err != nil {
			return err
		}
		if err := p.BindReviewMessage(ctx, reqID, f.chatA, 900, "🟡 Perlu ditinjau"); err != nil {
			return err
		}
		if err := p.BindReviewMessage(ctx, reqID, f.chatA, 901, "Pilih kategori pengeluaran:"); err != nil {
			return err
		}
		reply, err := answeredReviewReply(ctx, f.pool, f.householdID, f.chatA, 900)
		if err != nil {
			return err
		}
		if reply != "Kartu ini masih terbuka di pesan yang lebih baru. Lanjutkan di pesan itu." {
			return fmt.Errorf("reply to superseded = %q", reply)
		}
		reply, err = answeredReviewReply(ctx, f.pool, f.householdID, f.chatA, 901)
		if err != nil {
			return err
		}
		if reply != "" {
			return fmt.Errorf("live card has stale answer: %q", reply)
		}
		if err := tg3Resolve(f, reqID); err != nil {
			return err
		}
		reply, err = answeredReviewReply(ctx, f.pool, f.householdID, f.chatA, 900)
		if err != nil {
			return err
		}
		if reply != "Kartu ini sudah dijawab: disimpan sebagai Makan oleh Rina." {
			return fmt.Errorf("answered reply = %q", reply)
		}
		reply, err = answeredReviewReply(ctx, f.pool, "00000000-0000-0000-0000-000000000000", f.chatA, 900)
		if err != nil {
			return err
		}
		if reply != "" {
			return fmt.Errorf("cross-household lookup = %q", reply)
		}
		return nil
	case "queued-survives-expiry":
		if _, err := tg3Category(f); err != nil {
			return err
		}
		tx0, err := nextTx("BANK_EMAIL")
		if err != nil {
			return err
		}
		filler, err := tg3Enqueue(f, tx0, f.chatA, 0)
		if err != nil {
			return err
		}
		if _, err := f.pool.Exec(ctx, `UPDATE review_request_recipient SET delivery_status='SKIPPED' WHERE telegram_chat_id=$1 AND review_request_id=$2`, f.chatA, filler); err != nil {
			return err
		}
		txID, err := nextTx("BANK_EMAIL")
		if err != nil {
			return err
		}
		reqID, err := tg3Enqueue(f, txID, f.chatA, 0)
		if err != nil {
			return err
		}
		stA, err := tg3Status(f, reqID, f.chatA)
		if err != nil {
			return err
		}
		stB, err := tg3Status(f, reqID, f.chatB)
		if err != nil {
			return err
		}
		if stA != "PENDING" || stB != "QUEUED" {
			return fmt.Errorf("setup A=%s B=%s", stA, stB)
		}
		if err := p.BindReviewMessage(ctx, reqID, f.chatA, 650, "🟡 Perlu ditinjau"); err != nil {
			return err
		}
		if _, err := f.pool.Exec(ctx, `UPDATE review_request_recipient SET card_expires_at=now()-interval '100 years' WHERE review_request_id=$1 AND telegram_chat_id=$2`, reqID, f.chatA); err != nil {
			return err
		}
		if err := tg3SweepReal(f, p, 100); err != nil {
			return err
		}
		st, err := tg3Row(ctx, f.pool, `SELECT status FROM review_request WHERE id=$1`, reqID)
		if err != nil {
			return err
		}
		stA, err = tg3Status(f, reqID, f.chatA)
		if err != nil {
			return err
		}
		stB, err = tg3Status(f, reqID, f.chatB)
		if err != nil {
			return err
		}
		if st != "OPEN" || stA != "EXPIRED" || stB != "QUEUED" {
			return fmt.Errorf("expiry dropped waiting copy: request=%s A=%s B=%s", st, stA, stB)
		}
		if _, err := f.pool.Exec(ctx, `UPDATE review_request SET status='EXPIRED' WHERE id=$1`, reqID); err != nil {
			return err
		}
		stB, err = tg3Status(f, reqID, f.chatB)
		if err != nil {
			return err
		}
		if stB != "QUEUED" {
			return fmt.Errorf("projection expiry dropped waiting copy")
		}
		if err := tg3Resolve(f, filler); err != nil {
			return err
		}
		st, err = tg3Row(ctx, f.pool, `SELECT status FROM review_request WHERE id=$1`, reqID)
		if err != nil {
			return err
		}
		stB, err = tg3Status(f, reqID, f.chatB)
		if err != nil {
			return err
		}
		sendsB, err := tg3MustSends(f, reqID, f.chatB)
		if err != nil {
			return err
		}
		if st != "OPEN" || stB != "PENDING" || len(sendsB) != 1 {
			return fmt.Errorf("released copy: request=%s B=%s", st, stB)
		}
		var live int
		if err := f.pool.QueryRow(ctx, `SELECT review_card_live_count($1::bigint)`, f.chatA).Scan(&live); err != nil {
			return err
		}
		stA, err = tg3Status(f, reqID, f.chatA)
		if err != nil {
			return err
		}
		if stA != "EXPIRED" || live != 0 {
			return fmt.Errorf("reopening revived expired copy: A=%s live=%d", stA, live)
		}
		recA, err := tg3Row(ctx, f.pool, `SELECT id FROM review_request_recipient WHERE review_request_id=$1 AND telegram_chat_id=$2`, reqID, f.chatA)
		if err != nil {
			return err
		}
		bot, fake := tg3NewFake(nil)
		if err := p.RetireReviewCard(ctx, bot, RetireCardPayload{ReviewRequestID: reqID, RecipientID: recA, ChatID: f.chatA, MessageID: 650, Status: "EXPIRED"}); err != nil {
			return err
		}
		if calls := fake.recorded(); len(calls) != 1 || !strings.Contains(fmt.Sprint(calls[0].Body["text"]), "kedaluwarsa") {
			return fmt.Errorf("expired copy must still be retired after reopen: %+v", calls)
		}
		return nil
	case "paced-release-close-lock":
		var live []string
		tx0, err := nextTx("BANK_EMAIL")
		if err != nil {
			return err
		}
		r0, err := tg3Enqueue(f, tx0, f.chatA, 0)
		if err != nil {
			return err
		}
		live = append(live, r0)
		tx1, err := nextTx("BANK_EMAIL")
		if err != nil {
			return err
		}
		waiting, err := tg3Enqueue(f, tx1, f.chatA, 0)
		if err != nil {
			return err
		}
		st, err := tg3Status(f, waiting, f.chatA)
		if err != nil {
			return err
		}
		if st != "QUEUED" {
			return fmt.Errorf("setup: fourth card must wait: %s", st)
		}
		closing, err := f.pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer closing.Rollback(ctx)
		if _, err := closing.Exec(ctx, `SELECT 1 FROM review_request WHERE id=$1 FOR UPDATE`, waiting); err != nil {
			return err
		}
		done := make(chan error, 1)
		go func() {
			cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			_, err := f.pool.Exec(cctx, `UPDATE review_request SET status='RESOLVED',resolved_at=now() WHERE id=$1`, live[0])
			done <- err
		}()
		if err := <-done; err != nil {
			return fmt.Errorf("closing live card waited on request being closed: %v", err)
		}
		st, err = tg3Status(f, waiting, f.chatA)
		if err != nil {
			return err
		}
		if st != "QUEUED" {
			return fmt.Errorf("request locked by its own close must not be released: %s", st)
		}
		if _, err := closing.Exec(ctx, `UPDATE review_request SET status='CANCELLED' WHERE id=$1`, waiting); err != nil {
			return err
		}
		if err := closing.Commit(ctx); err != nil {
			return err
		}
		st, err = tg3Status(f, waiting, f.chatA)
		if err != nil {
			return err
		}
		if st != "SKIPPED" {
			return fmt.Errorf("cancelled queued copy = %s", st)
		}
		return nil
	case "card-window":
		txID, err := nextTx("TELEGRAM_TEXT")
		if err != nil {
			return err
		}
		reqID, err := tg3Enqueue(f, txID, f.chatA, 77)
		if err != nil {
			return err
		}
		var unset bool
		if err := f.pool.QueryRow(ctx, `SELECT card_expires_at IS NULL FROM review_request_recipient WHERE review_request_id=$1 AND telegram_chat_id=$2`, reqID, f.chatA).Scan(&unset); err != nil {
			return err
		}
		if !unset {
			return fmt.Errorf("queued send must not start copy's window")
		}
		if _, err := f.pool.Exec(ctx, `UPDATE review_request SET expires_at=now()+interval '1 hour' WHERE id=$1`, reqID); err != nil {
			return err
		}
		if err := p.BindReviewMessage(ctx, reqID, f.chatA, 1200, "🟡 Perlu ditinjau"); err != nil {
			return err
		}
		var copyDays, reqDays float64
		if err := f.pool.QueryRow(ctx, `SELECT extract(epoch FROM rr.card_expires_at-now())/86400,extract(epoch FROM r.expires_at-now())/86400 FROM review_request_recipient rr JOIN review_request r ON r.id=rr.review_request_id WHERE r.id=$1 AND rr.telegram_chat_id=$2`, reqID, f.chatA).Scan(&copyDays, &reqDays); err != nil {
			return err
		}
		if copyDays < 6.9 || reqDays < 6.9 {
			return fmt.Errorf("first delivery window: copy=%.2fd request=%.2fd", copyDays, reqDays)
		}
		if _, err := f.pool.Exec(ctx, `UPDATE review_request_recipient SET card_expires_at=now()+interval '1 day' WHERE review_request_id=$1 AND telegram_chat_id=$2`, reqID, f.chatA); err != nil {
			return err
		}
		if err := p.BindReviewMessage(ctx, reqID, f.chatA, 1201, "Pilih kategori pengeluaran:"); err != nil {
			return err
		}
		if err := f.pool.QueryRow(ctx, `SELECT extract(epoch FROM card_expires_at-now())/86400 FROM review_request_recipient WHERE review_request_id=$1 AND telegram_chat_id=$2`, reqID, f.chatA).Scan(&copyDays); err != nil {
			return err
		}
		if copyDays > 1.01 {
			return fmt.Errorf("follow-up extended window to %.2fd", copyDays)
		}
		return nil
	case "lock-order":
		txID, err := nextTx("TELEGRAM_TEXT")
		if err != nil {
			return err
		}
		reqID, err := tg3Enqueue(f, txID, f.chatA, 77)
		if err != nil {
			return err
		}
		if err := p.BindReviewMessage(ctx, reqID, f.chatA, 1300, "🟡 Perlu ditinjau"); err != nil {
			return err
		}
		if err := p.BindReviewMessage(ctx, reqID, f.chatB, 1301, "🟡 Perlu ditinjau"); err != nil {
			return err
		}
		recA, err := tg3Row(ctx, f.pool, `UPDATE review_request_recipient SET card_expires_at=now()-interval '1 minute' WHERE review_request_id=$1 AND telegram_chat_id=$2 RETURNING id`, reqID, f.chatA)
		if err != nil {
			return err
		}
		failing, err := f.pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer failing.Rollback(ctx)
		if _, err := failing.Exec(ctx, `SELECT lock_review_card_chat($1)`, f.chatA); err != nil {
			return err
		}
		expired := make(chan error, 1)
		go func() {
			cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			var done bool
			expired <- f.pool.QueryRow(cctx, `SELECT expire_review_card_recipient($1::uuid)`, recA).Scan(&done)
		}()
		if err := tg3WaitBlocked(f.pool, failing); err != nil {
			return err
		}
		cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if _, err := failing.Exec(cctx, `UPDATE review_request_recipient SET delivery_error=delivery_error WHERE id=$1`, recA); err != nil {
			return fmt.Errorf("delivery failure waited on expiring copy: %v", err)
		}
		if err := failing.Commit(ctx); err != nil {
			return err
		}
		if err := <-expired; err != nil {
			return fmt.Errorf("expiry failed: %v", err)
		}
		st, err := tg3Status(f, reqID, f.chatA)
		if err != nil {
			return err
		}
		if st != "EXPIRED" {
			return fmt.Errorf("copy = %s", st)
		}
		return nil
	case "no-active-recipient":
		if _, err := f.pool.Exec(ctx, `UPDATE household_member SET active=false WHERE household_id=$1`, f.householdID); err != nil {
			return err
		}
		txID, err := nextTx("TELEGRAM_TEXT")
		if err != nil {
			return err
		}
		reqID, err := tg3Enqueue(f, txID, f.chatA, 0)
		if err != nil {
			return err
		}
		n, err := tg3Count(ctx, f.pool, `SELECT count(*) FROM review_request_recipient WHERE review_request_id=$1`, reqID)
		if err != nil {
			return err
		}
		sends, err := tg3Sends(f, reqID, f.chatA)
		if err != nil {
			return err
		}
		if n != 0 || len(sends) != 0 {
			return fmt.Errorf("unauthorized originator must not receive a card: recipients=%d sends=%d", n, len(sends))
		}
		return nil
	case "concurrent-projections":
		for round := 0; round < 3; round++ {
			if err := tg3ConcurrentProjectionRound(f, nextTx); err != nil {
				return fmt.Errorf("round %d: %w", round, err)
			}
		}
		return nil
	case "late-followup-no-revive":
		txID, err := nextTx("BANK_EMAIL")
		if err != nil {
			return err
		}
		reqID, err := tg3Enqueue(f, txID, f.chatA, 0)
		if err != nil {
			return err
		}
		if err := p.BindReviewMessage(ctx, reqID, f.chatA, 1400, "🟡 Perlu ditinjau"); err != nil {
			return err
		}
		if err := p.BindReviewMessage(ctx, reqID, f.chatB, 1401, "🟡 Perlu ditinjau"); err != nil {
			return err
		}
		recA, err := tg3Row(ctx, f.pool, `UPDATE review_request_recipient SET card_expires_at=now()-interval '1 minute' WHERE review_request_id=$1 AND telegram_chat_id=$2 RETURNING id`, reqID, f.chatA)
		if err != nil {
			return err
		}
		var done bool
		if err := f.pool.QueryRow(ctx, `SELECT expire_review_card_recipient($1::uuid)`, recA).Scan(&done); err != nil {
			return err
		}
		st, err := tg3Status(f, reqID, f.chatA)
		if err != nil {
			return err
		}
		if !done || st != "EXPIRED" {
			return fmt.Errorf("setup: Rina's copy must be expired done=%v st=%s", done, st)
		}
		if err := p.BindReviewMessage(ctx, reqID, f.chatA, 1402, "Pilih kategori pengeluaran:"); err != nil {
			return err
		}
		var live, retire int
		if err := f.pool.QueryRow(ctx, `SELECT review_card_live_count($1::bigint)`, f.chatA).Scan(&live); err != nil {
			return err
		}
		if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND payload_json->>'recipient_id'=$1 AND payload_json->>'message_id'='1402'`, recA).Scan(&retire); err != nil {
			return err
		}
		st, err = tg3Status(f, reqID, f.chatA)
		if err != nil {
			return err
		}
		if st != "EXPIRED" || live != 0 || retire != 1 {
			return fmt.Errorf("late follow-up revived copy: status=%s live=%d retire=%d", st, live, retire)
		}
		bot, fake := tg3NewFake(nil)
		if err := p.RetireReviewCard(ctx, bot, RetireCardPayload{ReviewRequestID: reqID, RecipientID: recA, ChatID: f.chatA, MessageID: 1402, Status: "EXPIRED"}); err != nil {
			return err
		}
		if calls := fake.recorded(); len(calls) != 1 || !strings.Contains(fmt.Sprint(calls[0].Body["text"]), "kedaluwarsa") {
			return fmt.Errorf("late follow-up retirement = %+v", calls)
		}
		return nil
	case "queued-edit-skips":
		txID, err := nextTx("BANK_EMAIL")
		if err != nil {
			return err
		}
		reqID, err := tg3Enqueue(f, txID, f.chatA, 0)
		if err != nil {
			return err
		}
		if err := p.BindReviewMessage(ctx, reqID, f.chatA, 1500, "🟡 Perlu ditinjau"); err != nil {
			return err
		}
		if err := p.BindReviewMessage(ctx, reqID, f.chatB, 1501, "🟡 Perlu ditinjau"); err != nil {
			return err
		}
		markup := &InlineKeyboardMarkup{InlineKeyboard: [][]InlineKeyboardButton{{{Text: "Abaikan", CallbackData: "review:ignore"}}}}
		bot, fake := tg3NewFake(nil)
		if err := p.BindReviewMessage(ctx, reqID, f.chatB, 1502, "Pilih kategori pengeluaran:"); err != nil {
			return err
		}
		if err := p.DeliverEdit(ctx, bot, "", f.householdID, EditPayload{ChatID: f.chatB, MessageID: 1501, Text: "x", ReplyMarkup: markup, ReviewRequestID: reqID}); err != nil {
			return err
		}
		recA, err := tg3Row(ctx, f.pool, `UPDATE review_request_recipient SET card_expires_at=now()-interval '1 minute' WHERE review_request_id=$1 AND telegram_chat_id=$2 RETURNING id`, reqID, f.chatA)
		if err != nil {
			return err
		}
		var done bool
		if err := f.pool.QueryRow(ctx, `SELECT expire_review_card_recipient($1::uuid)`, recA).Scan(&done); err != nil {
			return err
		}
		if err := p.DeliverEdit(ctx, bot, "", f.householdID, EditPayload{ChatID: f.chatA, MessageID: 1500, Text: "x", ReplyMarkup: markup, ReviewRequestID: reqID}); err != nil {
			return err
		}
		if calls := fake.recorded(); len(calls) != 0 {
			return fmt.Errorf("queued edit reached expired/superseded copy: %+v", calls)
		}
		if err := p.DeliverEdit(ctx, bot, "", f.householdID, EditPayload{ChatID: f.chatB, MessageID: 1502, Text: "Pilih kategori pengeluaran (halaman 2):", ReplyMarkup: markup, ReviewRequestID: reqID}); err != nil {
			return err
		}
		if calls := fake.recorded(); len(calls) != 1 || calls[0].Body["message_id"] != float64(1502) {
			return fmt.Errorf("live card not edited: %+v", calls)
		}
		return nil
	case "final-failure-binds":
		txID, err := nextTx("BANK_EMAIL")
		if err != nil {
			return err
		}
		reqID, err := tg3Enqueue(f, txID, f.chatA, 0)
		if err != nil {
			return err
		}
		sends, err := tg3MustSends(f, reqID, f.chatA)
		if err != nil {
			return err
		}
		if len(sends) != 1 {
			return fmt.Errorf("want 1 send, got %d", len(sends))
		}
		send := sends[0]
		if _, err := f.pool.Exec(ctx, `INSERT INTO telegram_outbound_delivery(job_id,household_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,$3,1600)`, send.JobID, f.householdID, f.chatA); err != nil {
			return err
		}
		tx, err := f.pool.Begin(ctx)
		if err != nil {
			return err
		}
		if err := ReviewDeliveryFailedTx(ctx, tx, send.JobID, send.Payload, errors.New("Telegram review request could not be bound")); err != nil {
			tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		var bound int64
		var live int
		if err := f.pool.QueryRow(ctx, `SELECT COALESCE(telegram_message_id,0) FROM review_request_recipient WHERE review_request_id=$1 AND telegram_chat_id=$2`, reqID, f.chatA).Scan(&bound); err != nil {
			return err
		}
		if err := f.pool.QueryRow(ctx, `SELECT review_card_live_count($1::bigint)`, f.chatA).Scan(&live); err != nil {
			return err
		}
		st, err := tg3Status(f, reqID, f.chatA)
		if err != nil {
			return err
		}
		if st != "SENT" || bound != 1600 || live != 1 {
			return fmt.Errorf("delivered card: status=%s bound=%d live=%d", st, bound, live)
		}
		return nil
	case "sweep-repairs-orphan":
		var reqs []string
		for i := 0; i < 4; i++ {
			txID, err := nextTx("BANK_EMAIL")
			if err != nil {
				return err
			}
			r, err := tg3Enqueue(f, txID, f.chatA, 0)
			if err != nil {
				return err
			}
			reqs = append(reqs, r)
		}
		sends, err := tg3MustSends(f, reqs[0], f.chatA)
		if err != nil {
			return err
		}
		if len(sends) != 1 {
			return fmt.Errorf("want 1 send, got %d", len(sends))
		}
		send := sends[0]
		if _, err := f.pool.Exec(ctx, `DELETE FROM job WHERE id=$1`, send.JobID); err != nil {
			return err
		}
		if err := tg3SweepReal(f, p, 100); err != nil {
			return err
		}
		s0, err := tg3Status(f, reqs[0], f.chatA)
		if err != nil {
			return err
		}
		s1, err := tg3Status(f, reqs[1], f.chatA)
		if err != nil {
			return err
		}
		s2, err := tg3Status(f, reqs[2], f.chatA)
		if err != nil {
			return err
		}
		if s0 != "FAILED" || s1 != "PENDING" || s2 != "QUEUED" {
			return fmt.Errorf("orphan repair: first=%s second=%s third=%s", s0, s1, s2)
		}
		return nil
	case "unrecorded-send-strips":
		txID, err := nextTx("BANK_EMAIL")
		if err != nil {
			return err
		}
		reqID, err := tg3Enqueue(f, txID, f.chatA, 0)
		if err != nil {
			return err
		}
		sends, err := tg3MustSends(f, reqID, f.chatA)
		if err != nil {
			return err
		}
		if len(sends) != 1 {
			return fmt.Errorf("want 1 send, got %d", len(sends))
		}
		send := sends[0]
		bot, fake := tg3NewFake(func(method string) (int, string) {
			if method == "sendMessage" {
				return 200, `{"ok":true,"result":{"message_id":1700}}`
			}
			return 200, `{"ok":true,"result":true}`
		})
		err = p.DeliverSend(ctx, bot, "00000000-0000-0000-0000-000000000001", f.householdID, send.Payload)
		if !tg3ErrIsPermanent(err) {
			return fmt.Errorf("unrecorded send must stop job: %v", err)
		}
		calls := fake.recorded()
		if len(calls) != 2 || calls[1].Method != "editMessageReplyMarkup" || calls[1].Body["message_id"] != float64(1700) {
			return fmt.Errorf("unrecorded card not stripped: %+v", calls)
		}
		return nil
	case "edit-resend-expired":
		txID, err := nextTx("BANK_EMAIL")
		if err != nil {
			return err
		}
		reqID, err := tg3Enqueue(f, txID, f.chatA, 0)
		if err != nil {
			return err
		}
		if err := p.BindReviewMessage(ctx, reqID, f.chatA, 1800, "🟡 Perlu ditinjau"); err != nil {
			return err
		}
		if err := p.BindReviewMessage(ctx, reqID, f.chatB, 1801, "🟡 Perlu ditinjau"); err != nil {
			return err
		}
		jobID, recipientA := "", ""
		if err := f.pool.QueryRow(ctx, `INSERT INTO job(type,payload_json,status) VALUES('EDIT_TELEGRAM_MESSAGE',jsonb_build_object('chat_id',$1::bigint,'message_id',1800,'text','x','review_request_id',$2::text),'RUNNING') RETURNING id`, f.chatA, reqID).Scan(&jobID); err != nil {
			return err
		}
		if _, err := f.pool.Exec(ctx, `INSERT INTO telegram_outbound_delivery(job_id,household_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,$3,1802)`, jobID, f.householdID, f.chatA); err != nil {
			return err
		}
		recipientA, err = tg3Row(ctx, f.pool, `UPDATE review_request_recipient SET card_expires_at=now()-interval '1 minute' WHERE review_request_id=$1 AND telegram_chat_id=$2 RETURNING id`, reqID, f.chatA)
		if err != nil {
			return err
		}
		var done bool
		if err := f.pool.QueryRow(ctx, `SELECT expire_review_card_recipient($1::uuid)`, recipientA).Scan(&done); err != nil {
			return err
		}
		bot, fake := tg3NewFake(nil)
		markup := &InlineKeyboardMarkup{InlineKeyboard: [][]InlineKeyboardButton{{{Text: "Abaikan", CallbackData: "review:ignore"}}}}
		if err := p.DeliverEdit(ctx, bot, jobID, f.householdID, EditPayload{ChatID: f.chatA, MessageID: 1800, Text: "Pilih kategori pengeluaran:", ReplyMarkup: markup, ReviewRequestID: reqID}); err != nil {
			return err
		}
		if calls := fake.recorded(); len(calls) != 0 {
			return fmt.Errorf("retry must bind, not send/edit: %+v", calls)
		}
		var recorded, retire int
		if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM review_request_message WHERE telegram_chat_id=$1 AND telegram_message_id=1802`, f.chatA).Scan(&recorded); err != nil {
			return err
		}
		if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND payload_json->>'message_id'='1802' AND payload_json->>'recipient_id'=$1`, recipientA).Scan(&retire); err != nil {
			return err
		}
		st, err := tg3Status(f, reqID, f.chatA)
		if err != nil {
			return err
		}
		if recorded != 1 || retire != 1 || st != "EXPIRED" {
			return fmt.Errorf("re-sent message: recorded=%d retire=%d status=%s", recorded, retire, st)
		}
		return nil
	}
	return fmt.Errorf("unknown delivery case %q", name)
}

func tg3MustSends(f *tg3Fixture, reqID string, chat int64) ([]tg3Queued, error) {
	return tg3Sends(f, reqID, chat)
}

func tg3WaitBlocked(pool *pgxpool.Pool, blocker pgx.Tx) error {
	ctx := context.Background()
	var blockerPID int
	if err := blocker.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&blockerPID); err != nil {
		return err
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var blocked bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid)))`, blockerPID).Scan(&blocked); err != nil {
			return err
		}
		if blocked {
			return nil
		}
		time.Sleep(2 * time.Millisecond)
	}
	return fmt.Errorf("no session ever blocked on the holder's lock")
}

func tg3RetireFixture(f *tg3Fixture) (hh, reqID, recA, recB string, chatC int64, err error) {
	chatC = f.chatA + 2
	var txID, itemID string
	if err := f.pool.QueryRow(f.ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("tg3 retire %d", f.stamp)).Scan(&hh); err != nil {
		return "", "", "", "", chatC, err
	}
	if err := f.pool.QueryRow(f.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at) VALUES($1,'EXPENSE','NEEDS_REVIEW',55000,now()) RETURNING id`, hh).Scan(&txID); err != nil {
		return "", "", "", "", chatC, err
	}
	if err := f.pool.QueryRow(f.ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM"]}'::jsonb) RETURNING id`, hh, txID).Scan(&itemID); err != nil {
		return "", "", "", "", chatC, err
	}
	if err := f.pool.QueryRow(f.ctx, `INSERT INTO review_request(review_item_id,household_id,transaction_id,review_type,status) VALUES($1,$2,$3,'AMBIGUOUS_CATEGORY','OPEN') RETURNING id`, itemID, hh, txID).Scan(&reqID); err != nil {
		return "", "", "", "", chatC, err
	}
	if err := f.pool.QueryRow(f.ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id,delivered_text) VALUES($1,$2,31,'🟡 Perlu ditinjau') RETURNING id`, reqID, f.chatA).Scan(&recA); err != nil {
		return "", "", "", "", chatC, err
	}
	if err := f.pool.QueryRow(f.ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,32) RETURNING id`, reqID, f.chatB).Scan(&recB); err != nil {
		return "", "", "", "", chatC, err
	}
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id) VALUES($1,$2)`, reqID, chatC); err != nil {
		return "", "", "", "", chatC, err
	}
	return hh, reqID, recA, recB, chatC, nil
}

func tg3RetireJobs(f *tg3Fixture, reqID string) ([]RetireCardPayload, error) {
	rows, err := f.pool.Query(f.ctx, `SELECT payload_json::text,lane FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND payload_json->>'review_request_id'=$1 ORDER BY payload_json->>'message_id',created_at`, reqID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RetireCardPayload
	for rows.Next() {
		var raw, lane string
		if err := rows.Scan(&raw, &lane); err != nil {
			return nil, err
		}
		if lane != "INTERACTIVE" {
			return nil, fmt.Errorf("retire job lane=%s, want INTERACTIVE", lane)
		}
		p, err := DecodeRetireCardPayload(json.RawMessage(raw))
		if err != nil {
			return nil, fmt.Errorf("trigger payload does not decode: %v (%s)", err, raw)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func tg3RetireCase(f *tg3Fixture, name string) error {
	ctx := f.ctx
	_, reqID, recA, recB, chatC, err := tg3RetireFixture(f)
	if err != nil {
		return err
	}
	processor := NewProcessor(f.pool, nil)
	switch name {
	case "closing-queues-one-per-card":
		preJobs, err := tg3RetireJobs(f, reqID)
		if err != nil {
			return err
		}
		if len(preJobs) != 0 {
			return fmt.Errorf("open request queued %d retirements", len(preJobs))
		}
		if _, err := f.pool.Exec(ctx, `UPDATE review_request SET status='RESOLVED',resolved_at=now() WHERE id=$1`, reqID); err != nil {
			return err
		}
		jobs, err := tg3RetireJobs(f, reqID)
		if err != nil {
			return err
		}
		if len(jobs) != 2 {
			return fmt.Errorf("resolved queued %d retirements, want 2", len(jobs))
		}
		if jobs[0].RecipientID != recA || jobs[0].ChatID != f.chatA || jobs[0].MessageID != 31 || jobs[0].Status != "RESOLVED" {
			return fmt.Errorf("first retirement = %+v", jobs[0])
		}
		if jobs[1].RecipientID != recB || jobs[1].ChatID != f.chatB || jobs[1].MessageID != 32 || jobs[1].Status != "RESOLVED" {
			return fmt.Errorf("second retirement = %+v", jobs[1])
		}
		if _, err := f.pool.Exec(ctx, `UPDATE review_request SET status='RESOLVED' WHERE id=$1`, reqID); err != nil {
			return err
		}
		if _, err := f.pool.Exec(ctx, `SELECT enqueue_review_card_retirement($1::uuid,NULL)`, reqID); err != nil {
			return err
		}
		jobs, err = tg3RetireJobs(f, reqID)
		if err != nil {
			return err
		}
		if len(jobs) != 2 {
			return fmt.Errorf("retirement not idempotent: %d jobs", len(jobs))
		}
		bot, fake := tg3NewFake(nil)
		for _, j := range jobs {
			if err := processor.RetireReviewCard(ctx, bot, j); err != nil {
				return err
			}
		}
		calls := fake.recorded()
		if len(calls) != 2 {
			return fmt.Errorf("retirement made %d calls, want 2: %+v", len(calls), calls)
		}
		if calls[0].Method != "editMessageText" || calls[0].Body["text"] != "🟡 Perlu ditinjau\n\n✅ Kartu ini sudah selesai." {
			return fmt.Errorf("card with known text = %+v", calls[0])
		}
		if calls[1].Method != "editMessageReplyMarkup" || calls[1].Body["text"] != nil {
			return fmt.Errorf("card without text = %+v", calls[1])
		}
		for _, c := range calls {
			markup, _ := c.Body["reply_markup"].(map[string]any)
			if keyboard, ok := markup["inline_keyboard"].([]any); !ok || len(keyboard) != 0 {
				return fmt.Errorf("retired card kept buttons: %+v", c.Body)
			}
			if c.Method == "sendMessage" {
				return fmt.Errorf("retirement must never send new message")
			}
		}
		return nil
	case "skips-renewed":
		if _, err := f.pool.Exec(ctx, `UPDATE review_request SET status='EXPIRED' WHERE id=$1`, reqID); err != nil {
			return err
		}
		if _, err := f.pool.Exec(ctx, `UPDATE review_request SET status='OPEN',expires_at=now()+interval '7 days' WHERE id=$1`, reqID); err != nil {
			return err
		}
		if _, err := f.pool.Exec(ctx, `UPDATE review_request SET status='EXPIRED' WHERE id=$1`, reqID); err != nil {
			return err
		}
		jobs, err := tg3RetireJobs(f, reqID)
		if err != nil {
			return err
		}
		if len(jobs) != 2 || jobs[0].Status != "EXPIRED" {
			return fmt.Errorf("expire/renew/expire queued %+v, want one EXPIRED per card", jobs)
		}
		if _, err := f.pool.Exec(ctx, `UPDATE review_request SET status='OPEN',expires_at=now()+interval '7 days' WHERE id=$1`, reqID); err != nil {
			return err
		}
		if _, err := f.pool.Exec(ctx, `UPDATE review_request_recipient SET delivery_status='SENT',card_expires_at=now()+interval '7 days' WHERE review_request_id=$1 AND telegram_message_id IS NOT NULL`, reqID); err != nil {
			return err
		}
		bot, fake := tg3NewFake(nil)
		for _, j := range jobs {
			if err := processor.RetireReviewCard(ctx, bot, j); err != nil {
				return err
			}
		}
		if calls := fake.recorded(); len(calls) != 0 {
			return fmt.Errorf("renewed request's cards were edited: %+v", calls)
		}
		if _, err := f.pool.Exec(ctx, `UPDATE job SET status='SUCCEEDED',finished_at=now() WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND payload_json->>'review_request_id'=$1`, reqID); err != nil {
			return err
		}
		if _, err := f.pool.Exec(ctx, `UPDATE review_request SET status='RESOLVED',resolved_at=now() WHERE id=$1`, reqID); err != nil {
			return err
		}
		jobs, err = tg3RetireJobs(f, reqID)
		if err != nil {
			return err
		}
		var resolved []RetireCardPayload
		for _, j := range jobs {
			if j.Status == "RESOLVED" {
				resolved = append(resolved, j)
			}
		}
		if len(resolved) != 2 {
			return fmt.Errorf("closing renewed queued %d new retirements, want 2", len(resolved))
		}
		if err := processor.RetireReviewCard(ctx, bot, resolved[0]); err != nil {
			return err
		}
		if calls := fake.recorded(); len(calls) != 1 || calls[0].Method != "editMessageText" {
			return fmt.Errorf("closed renewed card not retired: %+v", calls)
		}
		return nil
	case "bound-after-close":
		if _, err := f.pool.Exec(ctx, `UPDATE review_request SET status='RESOLVED',resolved_at=now() WHERE id=$1`, reqID); err != nil {
			return err
		}
		if err := processor.BindReviewMessage(ctx, reqID, chatC, 33, "  Kartu terlambat  "); err != nil {
			return err
		}
		var msgID int64
		var text, status string
		if err := f.pool.QueryRow(ctx, `SELECT rr.telegram_message_id,rr.delivered_text,r.status FROM review_request_recipient rr JOIN review_request r ON r.id=rr.review_request_id WHERE rr.review_request_id=$1 AND rr.telegram_chat_id=$2`, reqID, chatC).Scan(&msgID, &text, &status); err != nil {
			return err
		}
		if msgID != 33 || text != "Kartu terlambat" || status != "RESOLVED" {
			return fmt.Errorf("late card message=%d text=%q request=%s", msgID, text, status)
		}
		jobs, err := tg3RetireJobs(f, reqID)
		if err != nil {
			return err
		}
		var late []RetireCardPayload
		for _, j := range jobs {
			if j.MessageID == 33 {
				late = append(late, j)
			}
		}
		if len(jobs) != 3 || len(late) != 1 || late[0].ChatID != chatC {
			return fmt.Errorf("late retirements=%+v all=%d want exactly one for 33", late, len(jobs))
		}
		if err := processor.BindReviewMessage(ctx, reqID, chatC, 33, "Kartu terlambat"); err != nil {
			return err
		}
		jobs2, err := tg3RetireJobs(f, reqID)
		if err != nil {
			return err
		}
		if len(jobs2) != 3 {
			return fmt.Errorf("rebinding late card queued duplicate: %d", len(jobs2))
		}
		bot, fake := tg3NewFake(nil)
		if err := processor.RetireReviewCard(ctx, bot, late[0]); err != nil {
			return err
		}
		calls := fake.recorded()
		if len(calls) != 1 || calls[0].Method != "editMessageText" || calls[0].Body["text"] != "Kartu terlambat\n\n✅ Kartu ini sudah selesai." {
			return fmt.Errorf("late card retirement = %+v", calls)
		}
		return nil
	case "bind-pending-opens":
		if _, err := f.pool.Exec(ctx, `UPDATE review_request SET status='PENDING_SEND' WHERE id=$1`, reqID); err != nil {
			return err
		}
		if err := NewProcessor(f.pool, nil).BindReviewMessage(ctx, reqID, chatC, 34, "Kartu"); err != nil {
			return err
		}
		st, err := tg3Row(ctx, f.pool, `SELECT status FROM review_request WHERE id=$1`, reqID)
		if err != nil {
			return err
		}
		if st != "OPEN" {
			return fmt.Errorf("bound pending request status=%s want OPEN", st)
		}
		liveJobs, err := tg3RetireJobs(f, reqID)
		if err != nil {
			return err
		}
		if len(liveJobs) != 0 {
			return fmt.Errorf("binding live card queued %d retirements", len(liveJobs))
		}
		return nil
	case "queued-edit-dropped":
		tx, err := f.pool.Begin(ctx)
		if err != nil {
			return err
		}
		upd := telegramUpdate{}
		upd.Message.Chat.ID = f.chatA
		upd.Message.MessageID = 31
		markup := &InlineKeyboardMarkup{InlineKeyboard: [][]InlineKeyboardButton{{{Text: "Kembali", CallbackData: "review:edit"}}}}
		if err := enqueueReviewUpdateWithMarkup(ctx, tx, reqID, upd, "Pilih detail yang ingin diubah:", markup); err != nil {
			tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		raw, err := tg3Row(ctx, f.pool, `SELECT payload_json::text FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id'=$1`, reqID)
		if err != nil {
			return err
		}
		payload, err := DecodeEditPayload(json.RawMessage(raw))
		if err != nil {
			return err
		}
		if payload.ReviewRequestID != reqID {
			return fmt.Errorf("review edit payload lost request: %+v", payload)
		}
		live, err := processor.ReviewCardLive(ctx, payload.ReviewRequestID)
		if err != nil {
			return err
		}
		if !live {
			return fmt.Errorf("edit of open card must apply")
		}
		if _, err := f.pool.Exec(ctx, `UPDATE review_request SET status='CANCELLED' WHERE id=$1`, reqID); err != nil {
			return err
		}
		live, err = processor.ReviewCardLive(ctx, payload.ReviewRequestID)
		if err != nil {
			return err
		}
		if live {
			return fmt.Errorf("edit queued before close must not restore buttons")
		}
		if err := processor.RecordReviewCardText(ctx, f.chatB, 32, "Pilih kategori pengeluaran:"); err != nil {
			return err
		}
		text, err := tg3Row(ctx, f.pool, `SELECT delivered_text FROM review_request_recipient WHERE id=$1`, recB)
		if err != nil {
			return err
		}
		if text != "Pilih kategori pengeluaran:" {
			return fmt.Errorf("edited card text=%q", text)
		}
		return nil
	}
	return fmt.Errorf("unknown retire case %q", name)
}

func tg3ChooserCase(f *tg3Fixture, name string) error {
	ctx := f.ctx
	chatID := (f.stamp % 1000000000) + 777000
	var hh, userID, txID, reviewID, itemID, catID string
	if err := f.pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("tg3 chooser %s %d", name, f.stamp)).Scan(&hh); err != nil {
		return err
	}
	if err := f.pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("tg3-cat-%s-%d@example.test", name, f.stamp)).Scan(&userID); err != nil {
		return err
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, hh, userID); err != nil {
		return err
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, chatID, hh, userID); err != nil {
		return err
	}
	decision := `{"version":1,"reasonCode":"UNKNOWN_MERCHANT","decisionClass":"EVIDENCE_GAP","missingFacts":["category"],"boundedChoices":[],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}`
	setup := func(msgID int64, expires string, inactive bool, cats int) error {
		active := "true"
		if inactive {
			active = "false"
		}
		if err := f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug,active) VALUES($1,'Makan','makan',`+active+`) RETURNING id`, hh).Scan(&catID); err != nil {
			return err
		}
		if cats > 0 {
			if _, err := f.pool.Exec(ctx, `INSERT INTO category(household_id,name,slug) SELECT $1,'Kategori '||n,'kategori-'||n||'-tg3-'||$2 FROM generate_series(1,$3) n`, hh, fmt.Sprint(f.stamp), cats); err != nil {
				return err
			}
		}
		if err := f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at) VALUES($1,'EXPENSE','NEEDS_REVIEW',21000,now()) RETURNING id`, hh).Scan(&txID); err != nil {
			return err
		}
		if err := f.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'UNKNOWN_MERCHANT','OPEN',$3::jsonb) RETURNING id`, hh, txID, decision).Scan(&itemID); err != nil {
			return err
		}
		if err := f.pool.QueryRow(ctx, `INSERT INTO review_request(household_id,review_item_id,transaction_id,review_type,telegram_chat_id,status`+func() string {
			if expires != "" {
				return ",expires_at"
			}
			return ""
		}()+`) VALUES($1,$2,$3,'UNKNOWN_MERCHANT',$4,'OPEN'::text`+func() string {
			if expires != "" {
				return "," + expires
			}
			return ""
		}()+`) RETURNING id`, hh, itemID, txID, chatID).Scan(&reviewID); err != nil {
			return err
		}
		if _, err := f.pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,$3)`, reviewID, chatID, msgID); err != nil {
			return err
		}
		_, err := f.pool.Exec(ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_CATEGORY')`, reviewID)
		return err
	}
	run := func(data string, msgID int64) (string, error) {
		upd := telegramUpdate{}
		upd.Message.Chat.ID = chatID
		upd.Message.From.ID = chatID
		upd.Message.MessageID = msgID
		upd.CallbackQuery = &telegramCallbackQuery{ID: "cb-" + name, Data: data}
		upd.CallbackQuery.From.ID = chatID
		upd.CallbackQuery.Message.Chat.ID = chatID
		upd.CallbackQuery.Message.MessageID = msgID
		raw, err := json.Marshal(upd)
		if err != nil {
			return "", err
		}
		srcID, err := tg3Row(ctx, f.pool, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_CALLBACK',$2,now(),$3,'RECEIVED') RETURNING id`, hh, fmt.Sprintf("tg3-cat-%s-%d", name, f.stamp), raw)
		if err != nil {
			return "", err
		}
		if _, err := f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2)`, srcID, raw); err != nil {
			return "", err
		}
		if err := NewProcessor(f.pool, boundReviewGateway{}).Process(ctx, srcID); err != nil {
			return "", err
		}
		return srcID, nil
	}
	switch name {
	case "pager-rerenders":
		if err := setup(77, "", false, 10); err != nil {
			return err
		}
		if _, err := run("review:catpage:1", 77); err != nil {
			return err
		}
		editText, err := tg3Row(ctx, f.pool, `SELECT payload_json->>'text' FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND payload_json->>'message_id'='77' AND payload_json->>'review_request_id'=$1 ORDER BY created_at DESC LIMIT 1`, reviewID)
		if err != nil {
			return err
		}
		if strings.Contains(editText, "Review Inbox") {
			return fmt.Errorf("pager callback still redirects to Review Inbox: %q", editText)
		}
		if !strings.Contains(editText, "halaman 2") {
			return fmt.Errorf("pager callback did not render requested page: %q", editText)
		}
		return nil
	case "inactive-finishes":
		if err := setup(82, "", true, 0); err != nil {
			return err
		}
		srcID, err := run("review:cat:"+catID, 82)
		if err != nil {
			return err
		}
		st, err := tg3Row(ctx, f.pool, `SELECT processing_status FROM source_event WHERE id=$1`, srcID)
		if err != nil {
			return err
		}
		return tg3Expect("inactive-source-status", st, "PROCESSED")
	case "expired-no-resolve":
		if err := setup(83, "now()-interval '1 hour'", false, 0); err != nil {
			return err
		}
		if _, err := run("review:cat:"+catID, 83); err != nil {
			return err
		}
		var txSt, catSet, itemSt string
		if err := f.pool.QueryRow(ctx, `SELECT status,COALESCE(category_id::text,'') FROM transaction WHERE id=$1`, txID).Scan(&txSt, &catSet); err != nil {
			return err
		}
		if err := f.pool.QueryRow(ctx, `SELECT status FROM review_item WHERE id=$1`, itemID).Scan(&itemSt); err != nil {
			return err
		}
		if txSt != "NEEDS_REVIEW" || catSet != "" || itemSt != "OPEN" {
			return fmt.Errorf("expired category tap resolved review: transaction=%s category=%s item=%s", txSt, catSet, itemSt)
		}
		return nil
	case "selection-completes":
		if err := setup(81, "", false, 0); err != nil {
			return err
		}
		if _, err := run("review:cat:"+catID, 81); err != nil {
			return err
		}
		var txSt, catSet string
		if err := f.pool.QueryRow(ctx, `SELECT status,COALESCE(category_id::text,'') FROM transaction WHERE id=$1`, txID).Scan(&txSt, &catSet); err != nil {
			return err
		}
		if txSt != "CONFIRMED" || catSet != catID {
			return fmt.Errorf("selection did not resolve review: status=%s category=%s", txSt, catSet)
		}
		return nil
	}
	return fmt.Errorf("unknown chooser case %q", name)
}

func init() {
	tearTests = append(tearTests, tg3DBDef("tg3-delivery", []string{
		"threads-only-originator", "enqueue-reuses-projection", "pacing-expiry-sweep", "pacing-per-copy-expiry", "pacing-expiry-sweep2", "deliver-retry-bind",
		"terminal-failure-releases",
	}, tg3DeliveryCase))
	tearTests = append(tearTests, tg3DBDef("tg3-delivery2", []string{
		"followup-supersedes", "deliver-edit-notmodified", "late-tap-answered",
		"reply-superseded", "queued-survives-expiry",
	}, tg3DeliveryCase))
	tearTests = append(tearTests, tg3DBDef("tg3-delivery3", []string{
		"paced-release-close-lock", "card-window",
		"lock-order", "concurrent-projections", "late-followup-no-revive", "no-active-recipient",
	}, tg3DeliveryCase))
	tearTests = append(tearTests, tg3DBDef("tg3-delivery4", []string{
		"queued-edit-skips",
		"final-failure-binds", "sweep-repairs-orphan", "unrecorded-send-strips", "edit-resend-expired",
	}, tg3DeliveryCase))
	tearTests = append(tearTests, tg3DBDef("tg3-retire", []string{
		"closing-queues-one-per-card", "skips-renewed", "bound-after-close", "bind-pending-opens", "queued-edit-dropped",
	}, tg3RetireCase))
	tearTests = append(tearTests, tg3DBDef("tg3-category-chooser", []string{
		"pager-rerenders", "inactive-finishes", "expired-no-resolve", "selection-completes",
	}, tg3ChooserCase))
}
