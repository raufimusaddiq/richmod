package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func tg5CaseMemberAuth() (err error) {
	defer tg5Recover(&err)

	pool := tg5MemberPool()
	ctx := context.Background()
	f := tg5Access(pool)
	check := func(label, household string, want bool) {

		got, err := telegramMemberAuthorized(ctx, pool, f.telegramID, household)
		if err != nil || got != want {
			tg5Failf("%s: authorized=%v err=%v, want %v", label, got, err, want)
		}
	}
	check("active member, own household", f.household, true)
	check("active member, any household", "", true)
	check("active member, another household", f.otherHousehold, false)
	if _, err := pool.Exec(ctx, `UPDATE "user" SET active=false WHERE id=$1`, f.user); err != nil {
		tg5Die(err)
	}
	check("disabled user", f.household, false)
	if _, err := pool.Exec(ctx, `UPDATE "user" SET active=true WHERE id=$1`, f.user); err != nil {
		tg5Die(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE household_member SET active=false,deactivated_at=now() WHERE user_id=$1`, f.user); err != nil {
		tg5Die(err)
	}
	check("removed member", f.household, false)
	return nil
}

func tg5CaseRemovedMember() (err error) {
	defer tg5Recover(&err)

	pool := tg5MemberPool()
	ctx := context.Background()
	f := tg5Access(pool)
	var sourceEvent string
	if err := pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_chat_id) VALUES($1,'TELEGRAM_TEXT',$2,now(),'\x01','RECEIVED',$3) RETURNING id`, f.household, fmt.Sprintf("telegram:update:access-%d", f.telegramID), f.telegramID).Scan(&sourceEvent); err != nil {
		tg5Die(err)
	}
	payload := fmt.Sprintf(`{"update_id":1,"message":{"message_id":5,"text":"berapa pengeluaran bulan ini","from":{"id":%d},"chat":{"id":%d,"type":"private"}}}`, f.telegramID, f.telegramID)
	if _, err := pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, sourceEvent, payload); err != nil {
		tg5Die(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE household_member SET active=false,deactivated_at=now() WHERE user_id=$1`, f.user); err != nil {
		tg5Die(err)
	}
	if err := NewProcessor(pool, nil).ProcessAgent(ctx, sourceEvent); err != nil {
		tg5Die(err)
	}
	var status string
	var replies int
	if err := pool.QueryRow(ctx, `SELECT processing_status,(SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'chat_id'=$2::bigint::text) FROM source_event WHERE id=$1`, sourceEvent, f.telegramID).Scan(&status, &replies); err != nil {
		tg5Die(err)
	}
	if status != "IGNORED" || replies != 0 {
		tg5Failf("status=%s replies=%d, want IGNORED and no reply", status, replies)
	}
	return nil
}

func tg5CaseMerchantOnly() (err error) {
	defer tg5Recover(&err)

	ctx := context.Background()
	f := tg5AgentFixture("merchant-only")
	var categoryID, transactionID, reviewID string
	tg5Chk(f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Dining','dining') RETURNING id`, f.householdID).Scan(&categoryID))
	tg5Chk(f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,category_id,created_by_user_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',54000,'IDR',now(),$2,$3) RETURNING id`, f.householdID, categoryID, f.userID).Scan(&transactionID))
	tx, err := f.pool.Begin(ctx)
	tg5Chk(err)
	tg5Chk(EnqueueReviewRequest(ctx, tx, transactionID, "UNKNOWN_MERCHANT", f.chatID, 0, "Nominal: Rp54.000"))
	tg5Chk(tx.Commit(ctx))
	tg5Chk(f.pool.QueryRow(ctx, `SELECT id FROM review_request WHERE transaction_id=$1`, transactionID).Scan(&reviewID))
	_, err = f.pool.Exec(ctx, `UPDATE review_item SET decision=decision||'{"missingFacts":["merchant"],"knownFacts":{"category":"dining"}}'::jsonb WHERE transaction_id=$1`, transactionID)
	tg5Chk(err)
	p := NewProcessor(f.pool, &merchantReplyGateway{})
	tg5Chk(p.BindReviewMessage(ctx, reviewID, f.chatID, 99, ""))
	f.update.Message.Text = "Warung Baru"
	f.update.Message.ReplyToMessage = &struct {
		MessageID int64 `json:"message_id"`
	}{99}
	raw, err := json.Marshal(f.update)
	tg5Chk(err)
	_, err = f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, f.sourceID, string(raw))
	tg5Chk(err)
	tg5Chk(p.ProcessAgent(ctx, f.sourceID))
	var status, conversation string
	tg5Chk(f.pool.QueryRow(ctx, `SELECT status FROM transaction WHERE id=$1`, transactionID).Scan(&status))
	tg5Chk(f.pool.QueryRow(ctx, `SELECT state FROM review_conversation WHERE review_request_id=$1`, reviewID).Scan(&conversation))
	if status != "CONFIRMED" || conversation != "RESOLVED" {
		tg5Failf("merchant-only review status=%s conversation=%s", status, conversation)
	}
	return nil
}

func tg5CaseMerchantFirst() (err error) {
	defer tg5Recover(&err)

	for _, mode := range []string{"remembered", "legacy-card", "unknown", "inactive-category", "unconfirmed-alias", "other-household"} {
		tg5Run(mode, func(t *testing.T) {
			ctx := context.Background()
			f := tg5AgentFixture("merchant-first-" + mode)
			var categoryID, merchantID, transactionID, reviewID string
			aliasHousehold := f.householdID
			if mode == "other-household" {
				tg5Chk(f.pool.QueryRow(ctx, `INSERT INTO household(name) VALUES('other merchant household') RETURNING id`).Scan(&aliasHousehold))
			}
			tg5Chk(f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug,active) VALUES($1,'Dining','dining',$2) RETURNING id`, aliasHousehold, mode != "inactive-category").Scan(&categoryID))
			if mode != "unknown" {
				tg5Chk(f.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'New Cafe') RETURNING id`, aliasHousehold).Scan(&merchantID))
				_, err := f.pool.Exec(ctx, `INSERT INTO merchant_alias(household_id,raw_name,normalized_merchant_id,default_category_id,auto_apply,created_from_user_confirmation) VALUES($1,'New Cafe',$2,$3,true,$4)`, aliasHousehold, merchantID, categoryID, mode != "unconfirmed-alias")
				tg5Chk(err)
			}
			tg5Chk(f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,created_by_user_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',54000,'IDR',now(),$2) RETURNING id`, f.householdID, f.userID).Scan(&transactionID))
			tx, err := f.pool.Begin(ctx)
			tg5Chk(err)
			tg5Chk(EnqueueReviewRequest(ctx, tx, transactionID, "UNKNOWN_MERCHANT", f.chatID, 0, "Nominal: Rp54.000"))
			tg5Chk(tx.Commit(ctx))
			tg5Chk(f.pool.QueryRow(ctx, `SELECT id FROM review_request WHERE transaction_id=$1`, transactionID).Scan(&reviewID))
			var conversation string
			tg5Chk(f.pool.QueryRow(ctx, `SELECT state FROM review_conversation WHERE review_request_id=$1`, reviewID).Scan(&conversation))
			if conversation != "AWAITING_MERCHANT" {
				tg5Failf("initial state=%s; must ask merchant first", conversation)
			}
			if mode == "legacy-card" {
				_, err := f.pool.Exec(ctx, `UPDATE review_conversation SET state='AWAITING_CATEGORY' WHERE review_request_id=$1`, reviewID)
				tg5Chk(err)
			}
			var prompt string
			var markup string
			tg5Chk(f.pool.QueryRow(ctx, `SELECT payload_json->>'text',COALESCE(payload_json->>'reply_markup','') FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id'=$1 LIMIT 1`, reviewID).Scan(&prompt, &markup))
			if !strings.Contains(prompt, "bayar ke mana") {
				tg5Failf("initial prompt=%q", prompt)
			}
			if !strings.Contains(markup, "review:asset") || !strings.Contains(markup, "Beli aset") || !strings.Contains(markup, "review:ignore") {
				tg5Failf("merchant prompt must keep Beli aset and Abaikan: %q", markup)
			}
			model := &merchantReplyGateway{}
			p := NewProcessor(f.pool, model)
			tg5Chk(p.BindReviewMessage(ctx, reviewID, f.chatID, 99, ""))
			if mode == "remembered" {
				asset := callbackUpdate(f.chatID, 99, "review:asset")
				assetRaw, marshalErr := json.Marshal(asset)
				tg5Chk(marshalErr)
				tg5Chk(p.Process(ctx, f.seedSourceEvent(ctx, t, "asset-callback", assetRaw)))
				var assetState string
				tg5Chk(f.pool.QueryRow(ctx, `SELECT state FROM review_conversation WHERE review_request_id=$1`, reviewID).Scan(&assetState))
				if assetState != "AWAITING_ASSET_WEALTH" {
					tg5Failf("Beli aset must ask for the Wealth Account, state=%s", assetState)
				}
				return
			}
			f.update.Message.Text = "New Cafe"
			if mode == "remembered" || mode == "legacy-card" {
				f.update.Message.Text = "  NEW   CAFE  "
			}
			f.update.Message.ReplyToMessage = &struct {
				MessageID int64 `json:"message_id"`
			}{99}
			raw, err := json.Marshal(f.update)
			tg5Chk(err)
			_, err = f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, f.sourceID, string(raw))
			tg5Chk(err)
			tg5Chk(p.ProcessAgent(ctx, f.sourceID))
			var status, gotCategory, name string
			tg5Chk(f.pool.QueryRow(ctx, `SELECT t.status,COALESCE(t.category_id::text,''),m.normalized_name FROM transaction t JOIN merchant m ON m.id=t.merchant_id WHERE t.id=$1`, transactionID).Scan(&status, &gotCategory, &name))
			var stored []byte
			tg5Chk(f.pool.QueryRow(ctx, `SELECT decision FROM review_item WHERE transaction_id=$1`, transactionID).Scan(&stored))
			if strings.Contains(string(stored), `"missingFacts":["merchant"`) || strings.Contains(string(stored), `"missingFacts": ["merchant"`) {
				tg5Failf("merchant reply did not advance decision: %s", stored)
			}
			if mode == "remembered" || mode == "legacy-card" {
				if status != "CONFIRMED" || gotCategory != categoryID {
					tg5Failf("learned merchant result=%s category=%s", status, gotCategory)
				}
				tg5Chk(p.ProcessAgent(ctx, f.sourceID))
				tg5Chk(f.pool.QueryRow(ctx, `SELECT state FROM review_conversation WHERE review_request_id=$1`, reviewID).Scan(&conversation))
				if conversation != "RESOLVED" {
					tg5Failf("already learned alias must not ask to learn again: %s", conversation)
				}
			} else {
				tg5Chk(f.pool.QueryRow(ctx, `SELECT state FROM review_conversation WHERE review_request_id=$1`, reviewID).Scan(&conversation))
				if status != "NEEDS_REVIEW" || gotCategory != "" || conversation != "AWAITING_CATEGORY" {
					tg5Failf("unsafe alias applied: %s category=%s state=%s", status, gotCategory, conversation)
				}
			}
		})
	}
	return nil
}

func tg5CaseNoJudgment() (err error) {
	defer tg5Recover(&err)

	ctx := context.Background()
	f := tg5AgentFixture("no-judgment")
	_, err = f.pool.Exec(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Food & Drink','food-drink')`, f.householdID)
	tg5Chk(err)
	f.update.Message.MessageID = 79
	f.update.Message.Text = "cilok 20rb jam 3 sore"
	payload, err := json.Marshal(f.update)
	tg5Chk(err)
	_, err = f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2)`, f.sourceID, payload)
	tg5Chk(err)

	agent := &ir04AgentGateway{amount: "20000", merchant: "Cilok", category: "food-drink", dateRef: "YESTERDAY", localTime: "15:00"}
	p := NewProcessor(f.pool, agent)
	p.now = func() time.Time { return time.Date(2026, 10, 12, 8, 0, 0, 0, jakartaLocation()) }
	if err = p.ProcessAgent(ctx, f.sourceID); err != nil {
		tg5Die(err)
	}
	var status string
	var amount int64
	tg5Chk(f.pool.QueryRow(ctx, `SELECT t.status,t.amount::bigint FROM transaction t JOIN transaction_evidence e ON e.transaction_id=t.id WHERE e.source_event_id=$1`, f.sourceID).Scan(&status, &amount))
	if agent.calls != 1 || status != "CONFIRMED" || amount != 20000 {
		tg5Failf("calls=%d status=%s amount=%d, want the stated expense confirmed", agent.calls, status, amount)
	}
	return nil
}
