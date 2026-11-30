package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
)

func mustExecAgentTest(t *testing.T, f agentIntegrationFixture, ctx context.Context, sql string, args ...any) {
	t.Helper()
	_, err := f.pool.Exec(ctx, sql, args...)
	mustAgentTest(t, err)
}

func TestReviewChainMerchantQuestionOutlivesItsTransaction(t *testing.T) {
	t.Parallel()
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	for _, tc := range []struct {
		name   string
		voided bool
		want   string
	}{
		{name: "confirmed transaction answers the question", voided: false, want: "RESOLVED"},
		{name: "voided transaction leaves the question open", voided: true, want: "AWAITING_MERCHANT_DECISION"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAgentIntegrationFixture(t, "review-chain")
			var merchantID, categoryID, transactionID, itemID, requestID string
			mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Kopi','kopi') RETURNING id`, f.householdID).Scan(&categoryID))
			mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Warung') RETURNING id`, f.householdID).Scan(&merchantID))
			mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,merchant_id,category_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',15000,'IDR',now(),$2,$3,now()) RETURNING id`, f.householdID, merchantID, categoryID).Scan(&transactionID))
			mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, f.householdID, transactionID).Scan(&itemID))
			mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO review_request(review_item_id,household_id,transaction_id,review_type,telegram_chat_id,telegram_message_id,status) VALUES($1,$2,$3,'AMBIGUOUS_CATEGORY',$4,17,'OPEN') RETURNING id`, itemID, f.householdID, transactionID, f.chatID).Scan(&requestID))
			mustExecAgentTest(t, f, ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_CATEGORY')`, requestID)
			mustExecAgentTest(t, f, ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id,delivered_text) VALUES($1,$2,17,'Pilih kategori')`, requestID, f.chatID)
			mustExecAgentTest(t, f, ctx, `UPDATE review_item SET status='RESOLVED',resolved_at=now(),resolution_action='CONFIRM_REVIEW' WHERE id=$1`, itemID)
			mustExecAgentTest(t, f, ctx, `UPDATE review_conversation SET state='AWAITING_MERCHANT_DECISION' WHERE review_request_id=$1`, requestID)
			if tc.voided {
				mustExecAgentTest(t, f, ctx, `UPDATE transaction SET status='VOIDED',confirmed_at=NULL,voided_at=now() WHERE id=$1`, transactionID)
			}
			payload, err := json.Marshal(callbackUpdate(f.chatID, 17, callbackRemember))
			mustAgentTest(t, err)
			mustAgentTest(t, NewProcessor(f.pool, nil).Process(ctx, f.seedSourceEvent(ctx, t, fmt.Sprintf("review-chain-%t", tc.voided), payload)))
			var state string
			mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT state FROM review_conversation WHERE review_request_id=$1`, requestID).Scan(&state))
			if state != tc.want {
				t.Fatalf("conversation=%s, want %s", state, tc.want)
			}
		})
	}
}
