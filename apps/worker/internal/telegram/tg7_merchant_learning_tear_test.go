package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func tg7CaseMerchantLearningHistory(history string, asks bool) error {
	return tg7Do(func(t *testing.T) {
		ctx := context.Background()
		f := tg7Agent(t, "merchant-learning")
		pool := f.pool
		stamp := testsupport.UniqueStamp()
		var householdID, userID, categoryID, otherCategoryID, merchantID, transactionID, reviewID, sourceID string
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("Telegram learning history %d", stamp)).Scan(&householdID))
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Telegram Owner','unused') RETURNING id`, fmt.Sprintf("telegram-learning-history-%d@example.test", stamp)).Scan(&userID))
		_, err := pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, householdID, userID)
		tg7Chk(err)
		_, err = pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, stamp, householdID, userID)
		tg7Chk(err)
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Kopi','kopi') RETURNING id`, householdID).Scan(&categoryID))
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Lainnya','lainnya') RETURNING id`, householdID).Scan(&otherCategoryID))
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Yanss') RETURNING id`, householdID).Scan(&merchantID))
		switch history {
		case "auto":
			_, err = pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,merchant_id,category_id,confirmed_at,auto_confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',8000,now()-interval '20 days',$2,$3,now(),now())`, householdID, merchantID, otherCategoryID)
			tg7Chk(err)
		case "corrected":
			var historyID string
			tg7Chk(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,merchant_id,category_id,confirmed_at,auto_confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',8000,now()-interval '20 days',$2,$3,now(),now()) RETURNING id`, householdID, merchantID, categoryID).Scan(&historyID))
			_, err = pool.Exec(ctx, `UPDATE transaction SET category_id=$2 WHERE id=$1`, historyID, otherCategoryID)
			tg7Chk(err)
		case "manual":
			_, err = pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,merchant_id,category_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',8000,now()-interval '20 days',$2,$3,now())`, householdID, merchantID, otherCategoryID)
			tg7Chk(err)
		}
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,merchant_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',8000,now(),$2) RETURNING id`, householdID, merchantID).Scan(&transactionID))
		tg7Chk(pool.QueryRow(ctx, `WITH item AS (INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id) INSERT INTO review_request(review_item_id,household_id,transaction_id,review_type,telegram_chat_id,telegram_message_id,status) SELECT id,$1,$2,'AMBIGUOUS_CATEGORY',$3,17,'OPEN' FROM item RETURNING id`, householdID, transactionID, stamp).Scan(&reviewID))
		_, err = pool.Exec(ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_CATEGORY')`, reviewID)
		tg7Chk(err)
		external := fmt.Sprintf("confirm-history-%d", stamp)
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED') RETURNING id`, householdID, external, []byte(external)).Scan(&sourceID))
		_, err = pool.Exec(ctx, `UPDATE review_item SET decision=jsonb_set(decision,'{missingFacts}','["category"]'::jsonb) WHERE id=(SELECT review_item_id FROM review_request WHERE id=$1)`, reviewID)
		tg7Chk(err)
		_, err = pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id,delivered_text) VALUES($1,$2,17,'Pilih kategori')`, reviewID, stamp)
		tg7Chk(err)
		tap, err := json.Marshal(callbackUpdate(stamp, 17, callbackCategory+categoryID))
		tg7Chk(err)
		agent := agentIntegrationFixture{pool: pool, householdID: householdID}
		tg7Chk(NewProcessor(pool, nil).Process(ctx, agent.seedSourceEvent(ctx, t, external+"-tap", tap)))
		var state string
		tg7Chk(pool.QueryRow(ctx, `SELECT c.state FROM review_conversation c WHERE c.review_request_id=$1`, reviewID).Scan(&state))
		tg7Require((state == "AWAITING_MERCHANT_DECISION") == asks, "conversation=%s, want asked=%t", state, asks)
	})
}
