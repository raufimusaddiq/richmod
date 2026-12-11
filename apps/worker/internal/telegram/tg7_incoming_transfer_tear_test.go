package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
)

func tg7CaseIncoming(callback, wantType, wantStatus string) error {
	return tg7Do(func(t *testing.T) {
		ctx := context.Background()
		f := tg7Agent(t, "incoming-"+callback)
		pool := f.pool
		chatID := f.chatID
		var transactionID, itemID, reviewID, cbSourceID string
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at) VALUES($1,'INCOME','NEEDS_REVIEW',2097373,'IDR',now()) RETURNING id`, f.householdID).Scan(&transactionID))
		decision := `{"version":1,"reasonCode":"TRANSFER_CLASSIFICATION","decisionClass":"HUMAN_POLICY_CHOICE","missingFacts":["transfer_relationship"],"boundedChoices":[],"allowedActions":["CLASSIFY_TRANSFER","OWN_ACCOUNT","HOUSEHOLD_ACCOUNT","IGNORE"]}`
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'TRANSFER_CLASSIFICATION','OPEN',$3::jsonb) RETURNING id`, f.householdID, transactionID, decision).Scan(&itemID))
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO review_request(household_id,review_item_id,transaction_id,review_type,telegram_chat_id,status) VALUES($1,$2,$3,'TRANSFER_CLASSIFICATION',$4,'OPEN') RETURNING id`, f.householdID, itemID, transactionID, chatID).Scan(&reviewID))
		_, err := pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,71)`, reviewID, chatID)
		tg7Chk(err)
		_, err = pool.Exec(ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_DETAIL')`, reviewID)
		tg7Chk(err)

		tx, err := pool.Begin(ctx)
		tg7Chk(err)
		var parsed reviewdec.Decision
		tg7Chk(json.Unmarshal([]byte(decision), &parsed))
		_, markup, err := renderStepCard(ctx, tx, reviewID, "TRANSFER_CLASSIFICATION", "", parsed, reviewSubject{TransactionType: "INCOME"})
		tg7Chk(err)
		tg7Chk(tx.Rollback(ctx))
		encoded, _ := json.Marshal(markup)
		for _, want := range []string{"review:income", "review:own", "review:household", "review:ignore"} {
			tg7Require(strings.Contains(string(encoded), want), "an incoming row must offer %s: %s", want, encoded)
		}
		for _, banned := range []string{"review:expense", "review:asset", "review:investment"} {
			tg7Require(!strings.Contains(string(encoded), banned), "an incoming row must not offer %s: %s", banned, encoded)
		}

		raw, _ := json.Marshal(callbackUpdate(chatID, 71, callback))
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_CALLBACK',$2,now(),$3,'RECEIVED') RETURNING id`, f.householdID, fmt.Sprintf("incoming-cb-%d", tg7StampNow()), raw).Scan(&cbSourceID))
		_, err = pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2)`, cbSourceID, raw)
		tg7Chk(err)
		tg7Chk(NewProcessor(pool, boundReviewGateway{}).Process(ctx, cbSourceID))

		var gotType, gotStatus, itemStatus string
		tg7Chk(pool.QueryRow(ctx, `SELECT t.type,t.status,ri.status FROM transaction t JOIN review_item ri ON ri.transaction_id=t.id WHERE t.id=$1`, transactionID).Scan(&gotType, &gotStatus, &itemStatus))
		tg7Require(gotType == wantType && gotStatus == wantStatus, "%s: type=%s status=%s, want %s/%s", callback, gotType, gotStatus, wantType, wantStatus)
		tg7Require((wantStatus != "NEEDS_REVIEW") == (itemStatus == "RESOLVED"), "%s: review item status=%s for transaction %s", callback, itemStatus, gotStatus)
		if callback == "review:ignore" {
			var reason, reviewType string
			tg7Chk(pool.QueryRow(ctx, `SELECT after_json->>'reason',after_json->>'review_type' FROM audit_log WHERE entity_id=$1 AND action='REJECT_REVIEW' AND actor_type='TELEGRAM'`, transactionID).Scan(&reason, &reviewType))
			tg7Require(reason == "telegram_ignore" && reviewType == "TRANSFER_CLASSIFICATION", "ignore audit reason=%s review_type=%s", reason, reviewType)
		}
	})
}
