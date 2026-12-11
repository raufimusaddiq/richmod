package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

func tg5CaseOneLiveCard() (err error) {
	defer tg5Recover(&err)

	f := tg5MakeDelivery()
	first := f.tg5Enqueue(f.tg5Transaction("BANK_EMAIL"), f.chatA, 0)
	second := f.tg5Enqueue(f.tg5Transaction("BANK_EMAIL"), f.chatA, 0)
	if f.tg5DeliveryStatus(first, f.chatA) != "PENDING" || f.tg5DeliveryStatus(second, f.chatA) != "QUEUED" {
		tg5Failf("one live card: first=%s second=%s", f.tg5DeliveryStatus(first, f.chatA), f.tg5DeliveryStatus(second, f.chatA))
	}
	bot, fake := tg5MessageBot(4001)
	defer fake.close()
	send := f.tg5Sends(first, f.chatA)[0]
	tg5Chk(f.processor.DeliverSend(f.ctx, bot, send.JobID, f.householdID, send.Payload))
	if text := fmt.Sprint(tg5LastCall(fake, "sendMessage").Body["text"]); !strings.HasSuffix(text, "\n\n1 dari 2") {
		tg5Failf("the live card with one waiting must say 1 dari 2: %q", text)
	}
	var stored string
	tg5Chk(f.pool.QueryRow(f.ctx, `SELECT delivered_text FROM review_request_recipient WHERE review_request_id=$1 AND telegram_chat_id=$2`, first, f.chatA).Scan(&stored))
	if strings.Contains(stored, "dari 2") {
		tg5Failf("the stored card text must not carry the position: %q", stored)
	}

	f.tg5Resolve(first)
	if f.tg5DeliveryStatus(second, f.chatA) != "PENDING" {
		tg5Die("finishing the live card must release the next one")
	}
	bot2, fake2 := tg5MessageBot(4002)
	defer fake2.close()
	next := f.tg5Sends(second, f.chatA)[0]
	tg5Chk(f.processor.DeliverSend(f.ctx, bot2, next.JobID, f.householdID, next.Payload))
	if text := fmt.Sprint(tg5LastCall(fake2, "sendMessage").Body["text"]); strings.Contains(text, " dari ") {
		tg5Failf("a card alone in its chat has no position line: %q", text)
	}
	return nil
}

func tg5CaseBurstPosition() (err error) {
	defer tg5Recover(&err)

	f := tg5MakeDelivery()
	first := f.tg5Enqueue(f.tg5Transaction("BANK_EMAIL"), f.chatA, 0)
	bot, fake := tg5MessageBot(4101)
	defer fake.close()
	send := f.tg5Sends(first, f.chatA)[0]
	tg5Chk(f.processor.DeliverSend(f.ctx, bot, send.JobID, f.householdID, send.Payload))
	for i := 0; i < 4; i++ {
		f.tg5Enqueue(f.tg5Transaction("BANK_EMAIL"), f.chatA, 0)
	}
	jobs := f.tg5PositionRefreshJobs(f.chatA)
	if len(jobs) != 1 {
		tg5Failf("a burst of four queued cards queued %d position edits, want 1", len(jobs))
	}
	edit, err := DecodeEditPayload(json.RawMessage(jobs[0].Payload.Text))
	tg5Chk(err)
	tg5Chk(f.processor.DeliverEdit(f.ctx, bot, jobs[0].JobID, f.householdID, edit))
	call := tg5LastCall(fake, "editMessageText")
	if text := fmt.Sprint(call.Body["text"]); !strings.HasSuffix(text, "\n\n1 dari 5") {
		tg5Failf("position edit = %q", text)
	}
	if !reflect.DeepEqual(call.Body["reply_markup"], tg5LastCall(fake, "sendMessage").Body["reply_markup"]) {
		tg5Failf("the position edit changed the buttons: %v", call.Body["reply_markup"])
	}
	return nil
}

func tg5CasePositionLeavesAlone() (err error) {
	defer tg5Recover(&err)

	f := tg5MakeDelivery()
	first := f.tg5Enqueue(f.tg5Transaction("BANK_EMAIL"), f.chatA, 0)
	bot, fake := tg5MessageBot(4201)
	defer fake.close()
	send := f.tg5Sends(first, f.chatA)[0]
	tg5Chk(f.processor.DeliverSend(f.ctx, bot, send.JobID, f.householdID, send.Payload))
	_, err = f.pool.Exec(f.ctx, `UPDATE review_request_message SET delivered_markup=NULL WHERE review_request_id=$1`, first)
	tg5Chk(err)
	f.tg5Enqueue(f.tg5Transaction("BANK_EMAIL"), f.chatA, 0)
	jobs := f.tg5PositionRefreshJobs(f.chatA)
	if len(jobs) != 1 {
		tg5Failf("position edits queued = %d", len(jobs))
	}
	edit, err := DecodeEditPayload(json.RawMessage(jobs[0].Payload.Text))
	tg5Chk(err)
	tg5Chk(f.processor.DeliverEdit(f.ctx, bot, jobs[0].JobID, f.householdID, edit))
	for _, call := range fake.recorded() {
		if call.Method == "editMessageText" {
			tg5Failf("a card delivered before the keyboard was recorded lost its buttons: %+v", call.Body)
		}
	}
	return nil
}

func tg5CaseOtherCopies() (err error) {
	defer tg5Recover(&err)

	f := tg5MakeDelivery()
	retire := func(requestID string, chat, message int64) string {
		var recipient string
		tg5Chk(f.pool.QueryRow(f.ctx, `SELECT id::text FROM review_request_recipient WHERE review_request_id=$1 AND telegram_chat_id=$2`, requestID, chat).Scan(&recipient))
		bot, fake := tg5NewBotFake(nil)
		defer fake.close()
		tg5Chk(f.processor.RetireReviewCard(f.ctx, bot, RetireCardPayload{ReviewRequestID: requestID, RecipientID: recipient, ChatID: chat, MessageID: message, Status: "RESOLVED"}))
		calls := fake.recorded()
		if len(calls) != 1 {
			tg5Failf("retire calls = %+v", calls)
		}
		return fmt.Sprint(calls[0].Body["text"])
	}
	card := func(sourceType string, messageA, messageB int64) string {
		requestID := f.tg5Enqueue(f.tg5Transaction(sourceType), f.chatA, 0)
		tg5Chk(f.processor.BindReviewMessage(f.ctx, requestID, f.chatA, messageA, "🟡 Perlu ditinjau"))
		tg5Chk(f.processor.BindReviewMessage(f.ctx, requestID, f.chatB, messageB, "🟡 Perlu ditinjau"))
		return requestID
	}

	inTelegram := card("BANK_EMAIL", 8101, 8102)
	_, err = f.pool.Exec(f.ctx, `UPDATE review_conversation SET context_json=context_json||'{"done_line":"✅ Tersimpan: Makan · Rp42.000"}'::jsonb WHERE review_request_id=$1`, inTelegram)
	tg5Chk(err)
	f.tg5Resolve(inTelegram)
	if text := retire(inTelegram, f.chatB, 8102); !strings.HasSuffix(text, "Sudah diselesaikan oleh Rina di Telegram.\n✅ Tersimpan: Makan · Rp42.000") {
		tg5Failf("telegram closing note = %q", text)
	}

	onWeb := card("BANK_EMAIL", 8201, 8202)
	tx, err := f.pool.Begin(f.ctx)
	tg5Chk(err)
	_, err = tx.Exec(f.ctx, `SET LOCAL application_name='richmod-api'`)
	tg5Chk(err)
	_, err = tx.Exec(f.ctx, `UPDATE review_item ri SET status='RESOLVED',resolved_at=now(),resolved_by_user_id=$2,resolution_action='CONFIRM_REVIEW' FROM review_request r WHERE r.id=$1 AND ri.id=r.review_item_id`, onWeb, f.userB)
	tg5Chk(err)
	tg5Chk(tx.Commit(f.ctx))
	for _, copy := range []struct {
		chat, message int64
	}{{f.chatA, 8201}, {f.chatB, 8202}} {
		if text := retire(onWeb, copy.chat, copy.message); !strings.Contains(text, "Sudah diselesaikan oleh Budi di aplikasi.") {
			tg5Failf("web closing note on chat %d = %q", copy.chat, text)
		}
	}

	bySystem := card("BANK_EMAIL", 8301, 8302)
	_, err = f.pool.Exec(f.ctx, `UPDATE review_item ri SET status='RESOLVED',resolved_at=now(),resolution_action='NO_LONGER_APPLICABLE' FROM review_request r WHERE r.id=$1 AND ri.id=r.review_item_id`, bySystem)
	tg5Chk(err)
	if text := retire(bySystem, f.chatB, 8302); !strings.HasSuffix(text, "Sudah diselesaikan otomatis.") {
		tg5Failf("system closing note = %q", text)
	}
	return nil
}

func tg5CaseUbahReopen() (err error) {
	defer tg5Recover(&err)

	s := tg5UbahScene()
	f := s.f
	text, markup := f.tg5LastEdit(17)
	if !strings.HasPrefix(text, "✅ Tersimpan: Tins Mart · Galon Isi Ulang") || !strings.Contains(markup, "review:ubah") {
		tg5Failf("saved card = %q %s", text, markup)
	}
	if f.tg5Count(`SELECT count(*) FROM job WHERE type='EXPIRE_UBAH_BUTTON' AND status='PENDING' AND run_after>now()+interval '9 minutes' AND payload_json->>'review_request_id'=$1`, s.request) != 1 {
		tg5Die("the Ubah button must expire through one scheduled job about ten minutes out")
	}

	f.tg5Tap(17, "review:ubah", text)
	chooser, markup := f.tg5LastEdit(17)
	if !strings.Contains(chooser, "Mau ubah apa?") || !strings.Contains(markup, "review:ubah:cat") {
		tg5Failf("chooser = %q %s", chooser, markup)
	}
	if f.tg5Count(`SELECT count(*) FROM product_telemetry_event WHERE household_id=$1 AND event_type='INTERACTION' AND action='UBAH_REOPENED'`, f.household) != 1 {
		tg5Die("a reopen with Ubah must be recorded once")
	}
	f.tg5Tap(17, "review:ubah:cat", chooser)
	if _, markup = f.tg5LastEdit(17); !strings.Contains(markup, "review:cat:"+s.other) {
		tg5Failf("category step = %s", markup)
	}
	f.tg5Tap(17, "review:cat:"+s.other, chooser)
	text, markup = f.tg5LastEdit(17)
	if !strings.HasPrefix(text, "✅ Tersimpan: Tins Mart · Makan Siang") || !strings.Contains(markup, "review:ubah") {
		tg5Failf("card after the change = %q %s", text, markup)
	}
	var category string
	f.tg5Row(`SELECT category_id::text FROM transaction WHERE id=$1`, []any{&category}, s.tx)
	if category != s.other || f.tg5Count(`SELECT count(*) FROM transaction WHERE household_id=$1`, f.household) != 1 {
		tg5Failf("the change must land on the same transaction: category=%s", category)
	}
	if f.tg5Count(`SELECT count(*) FROM audit_log WHERE household_id=$1 AND entity_id=$2 AND action='EDIT_TRANSACTION' AND after_json->>'category_id'=$3`, f.household, s.tx, s.other) != 1 {
		tg5Die("the change must be audited once")
	}
	return nil
}

func tg5CaseUbahAfterWindow() (err error) {
	defer tg5Recover(&err)

	s := tg5UbahScene()
	f := s.f
	text, _ := f.tg5LastEdit(17)
	f.tg5Exec(`UPDATE review_conversation SET context_json=jsonb_set(context_json,'{ubah,until}',to_jsonb(to_char(now() at time zone 'utc'-interval '1 minute','YYYY-MM-DD"T"HH24:MI:SS"Z"'))) WHERE review_request_id=$1`, s.request)
	sendsBefore := f.tg5Count(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'text'='Sudah lewat 10 menit. Ubah di aplikasi.'`)
	var before string
	f.tg5Row(`SELECT category_id::text FROM transaction WHERE id=$1`, []any{&before}, s.tx)

	f.tg5Tap(17, "review:ubah", text)
	f.tg5Tap(17, "review:cat:"+s.other, text)
	if f.tg5Count(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'text'='Sudah lewat 10 menit. Ubah di aplikasi.'`) != sendsBefore+2 {
		tg5Die("a tap after the window must say it is too late")
	}
	if _, markup := f.tg5LastEdit(17); strings.Contains(markup, "review:") {
		tg5Failf("the button must be gone: %s", markup)
	}
	var after string
	f.tg5Row(`SELECT category_id::text FROM transaction WHERE id=$1`, []any{&after}, s.tx)
	if after != before || f.tg5Count(`SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, s.tx) != 0 || f.tg5Count(`SELECT count(*) FROM product_telemetry_event WHERE household_id=$1 AND action='UBAH_REOPENED'`, f.household) != 0 {
		tg5Die("a tap after the window must change nothing")
	}
	return nil
}

func tg5CaseUbahExpiryJob() (err error) {
	defer tg5Recover(&err)

	s := tg5UbahScene()
	f := s.f
	var raw string
	f.tg5Row(`SELECT payload_json::text FROM job WHERE type='EXPIRE_UBAH_BUTTON' AND payload_json->>'review_request_id'=$1`, []any{&raw}, s.request)
	payload, err := DecodeUbahExpirePayload(json.RawMessage(raw))
	tg5Chk(err)
	tg5Chk(NewProcessor(f.pool, nil).ExpireUbahButton(context.Background(), payload))
	text, markup := f.tg5LastEdit(17)
	if !strings.HasPrefix(text, "✅ Tersimpan: Tins Mart · Galon Isi Ulang") || strings.Contains(markup, "review:") {
		tg5Failf("expired card = %q %s", text, markup)
	}
	return nil
}
