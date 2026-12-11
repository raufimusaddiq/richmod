package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func tg7CaseTransferChooser() error {
	return tg7Do(func(t *testing.T) {
		ctx := context.Background()
		f := tg7Agent(t, "transfer-review")
		pool := f.pool
		chatID := f.chatID
		var transactionID, reviewID, itemID, sourceID string
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at) VALUES($1,'UNCLASSIFIED','NEEDS_REVIEW',100000,now()) RETURNING id`, f.householdID).Scan(&transactionID))
		decision := `{"version":1,"reasonCode":"TRANSFER_CLASSIFICATION","decisionClass":"EVIDENCE_GAP","missingFacts":["transfer_relationship"],"boundedChoices":[],"allowedActions":["CLASSIFY_TRANSFER","IGNORE"]}`
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'TRANSFER_CLASSIFICATION','OPEN',$3::jsonb) RETURNING id`, f.householdID, transactionID, decision).Scan(&itemID))
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO review_request(household_id,review_item_id,transaction_id,review_type,telegram_chat_id,status) VALUES($1,$2,$3,'TRANSFER_CLASSIFICATION',$4,'OPEN') RETURNING id`, f.householdID, itemID, transactionID, chatID).Scan(&reviewID))
		_, err := pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,61)`, reviewID, chatID)
		tg7Chk(err)
		_, err = pool.Exec(ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_DETAIL')`, reviewID)
		tg7Chk(err)
		raw, _ := json.Marshal(map[string]any{"update_id": tg7StampNow(), "message": map[string]any{"message_id": 62, "text": "cek transfer ini", "reply_to_message": map[string]any{"message_id": 61}, "from": map[string]any{"id": chatID}, "chat": map[string]any{"id": chatID}}})
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED') RETURNING id`, f.householdID, fmt.Sprintf("transfer-%d", tg7StampNow()), raw).Scan(&sourceID))
		_, err = pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2)`, sourceID, raw)
		tg7Chk(err)
		if err = NewProcessor(pool, boundReviewGateway{}).ProcessAgent(ctx, sourceID); err != nil && !strings.Contains(err.Error(), "conversational gateway unavailable") {
			tg7Chk(err)
		}
		var transferType, transferStatus string
		tg7Chk(pool.QueryRow(ctx, `SELECT type,status FROM transaction WHERE id=$1`, transactionID).Scan(&transferType, &transferStatus))
		tg7Require(transferType == "UNCLASSIFIED" && transferStatus == "NEEDS_REVIEW", "free text must not mutate without typed intelligence: type=%s status=%s", transferType, transferStatus)
		cbUpdate := callbackUpdate(chatID, 61, "review:own")
		cbRaw, _ := json.Marshal(cbUpdate)
		var cbSourceID string
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_CALLBACK',$2,now(),$3,'RECEIVED') RETURNING id`, f.householdID, fmt.Sprintf("transfer-cb-%d", tg7StampNow()), cbRaw).Scan(&cbSourceID))
		_, err = pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2)`, cbSourceID, cbRaw)
		tg7Chk(err)
		tg7Chk(NewProcessor(pool, boundReviewGateway{}).Process(ctx, cbSourceID))
		tg7Chk(pool.QueryRow(ctx, `SELECT type,status FROM transaction WHERE id=$1`, transactionID).Scan(&transferType, &transferStatus))
		tg7Require(transferType == "TRANSFER" && transferStatus == "CONFIRMED", "transfer callback did not resolve the review: type=%s status=%s", transferType, transferStatus)
	})
}

func tg7CaseDuplicateChooser() error {
	return tg7Do(func(t *testing.T) {
		ctx := context.Background()
		f := tg7Agent(t, "duplicate-review")
		pool := f.pool
		chatID := f.chatID
		var transactionID, targetID, reviewID, itemID string
		at := time.Now()
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at) VALUES($1,'EXPENSE','NEEDS_REVIEW',57500,'IDR',$2) RETURNING id`, f.householdID, at).Scan(&transactionID))
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',57500,'IDR',$2,now()) RETURNING id`, f.householdID, at.Add(-30*time.Minute)).Scan(&targetID))
		decision := `{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","decisionClass":"DUPLICATE_AMBIGUITY","missingFacts":["duplicate_relationship"],"boundedChoices":[],"allowedActions":["MERGE_EXISTING","CONFIRM_REVIEW","IGNORE"]}`
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN',$3::jsonb) RETURNING id`, f.householdID, transactionID, decision).Scan(&itemID))
		tx, err := pool.Begin(ctx)
		tg7Chk(err)
		tg7Chk(ProjectReviewItem(ctx, tx, f.householdID, itemID, 0, "", chatID))
		tg7Chk(tx.QueryRow(ctx, `SELECT id FROM review_request WHERE review_item_id=$1`, itemID).Scan(&reviewID))
		tg7Chk(tx.Commit(ctx))
		var markup, candidatesJSON string
		tg7Chk(pool.QueryRow(ctx, `SELECT COALESCE(payload_json->>'reply_markup','') FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id'=$1`, reviewID).Scan(&markup))
		tg7Require(strings.Contains(markup, "review:dupm:1000") && strings.Contains(markup, "review:dup:new"), "duplicate card must offer a merge button per candidate: %s", markup)
		tg7Chk(pool.QueryRow(ctx, `SELECT COALESCE(context_json->>'duplicate_candidates','') FROM review_conversation WHERE review_request_id=$1`, reviewID).Scan(&candidatesJSON))
		tg7Require(strings.Contains(candidatesJSON, targetID), "duplicate card did not store its candidates: %q", candidatesJSON)
		_, err = pool.Exec(ctx, `UPDATE review_request_recipient SET telegram_message_id=71 WHERE review_request_id=$1`, reviewID)
		tg7Chk(err)
		cbUpdate := callbackUpdate(chatID, 71, "review:dupm:1000")
		cbRaw, _ := json.Marshal(cbUpdate)
		var cbSourceID string
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_CALLBACK',$2,now(),$3,'RECEIVED') RETURNING id`, f.householdID, fmt.Sprintf("dup-cb-%d", tg7StampNow()), cbRaw).Scan(&cbSourceID))
		_, err = pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2)`, cbSourceID, cbRaw)
		tg7Chk(err)
		tg7Chk(NewProcessor(pool, boundReviewGateway{}).Process(ctx, cbSourceID))
		var sourceStatus string
		tg7Chk(pool.QueryRow(ctx, `SELECT status FROM transaction WHERE id=$1`, transactionID).Scan(&sourceStatus))
		tg7Require(sourceStatus == "VOIDED", "duplicate merge did not void the source transaction: %s", sourceStatus)
	})
}
