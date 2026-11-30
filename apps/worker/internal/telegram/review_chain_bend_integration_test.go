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

func TestReviewChainMerchantQuestionResolvesWhenItsTransactionVoids(t *testing.T) {
	t.Parallel()
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	for _, tc := range []struct {
		name      string
		voided    bool
		unconfirm bool
		want      string
	}{
		{name: "confirmed transaction answers the question", want: "RESOLVED"},
		{name: "voided transaction resolves the question", voided: true, want: "RESOLVED"},
		{name: "unconfirmed transaction resolves the question", unconfirm: true, want: "RESOLVED"},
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
			if tc.unconfirm {
				mustExecAgentTest(t, f, ctx, `UPDATE transaction SET status='NEEDS_REVIEW',confirmed_at=NULL WHERE id=$1`, transactionID)
			}
			payload, err := json.Marshal(callbackUpdate(f.chatID, 17, callbackRemember))
			mustAgentTest(t, err)
			mustAgentTest(t, NewProcessor(f.pool, nil).Process(ctx, f.seedSourceEvent(ctx, t, fmt.Sprintf("review-chain-%t-%t", tc.voided, tc.unconfirm), payload)))
			var state string
			mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT state FROM review_conversation WHERE review_request_id=$1`, requestID).Scan(&state))
			if state != tc.want {
				t.Fatalf("conversation=%s, want %s", state, tc.want)
			}
		})
	}
}

func TestReviewChainRememberCardIgnoresNonConfirmedTransaction(t *testing.T) {
	t.Parallel()
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "review-chain-remember")
	var transactionID, itemID, requestID string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at) VALUES($1,'EXPENSE','NEEDS_REVIEW',15000,'IDR',now()) RETURNING id`, f.householdID).Scan(&transactionID))
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision,resolved_at,resolution_action) VALUES($1,$2,'AMBIGUOUS_CATEGORY','RESOLVED','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW"]}'::jsonb,now(),'CONFIRM_REVIEW') RETURNING id`, f.householdID, transactionID).Scan(&itemID))
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO review_request(review_item_id,household_id,transaction_id,review_type,telegram_chat_id,telegram_message_id,status,resolved_at) VALUES($1,$2,$3,'AMBIGUOUS_CATEGORY',$4,17,'RESOLVED',now()) RETURNING id`, itemID, f.householdID, transactionID, f.chatID).Scan(&requestID))
	mustExecAgentTest(t, f, ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_MERCHANT_DECISION')`, requestID)
	mustExecAgentTest(t, f, ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id,delivered_text) VALUES($1,$2,17,'Pilih merchant')`, requestID, f.chatID)
	card, found, err := NewProcessor(f.pool, nil).rememberCard(ctx, f.householdID, f.chatID)
	mustAgentTest(t, err)
	if found {
		t.Fatalf("rememberCard bound %+v to a transaction that is not CONFIRMED", card)
	}
}

func TestReviewChainReviveExtendsLiveRequestPastExpiry(t *testing.T) {
	t.Parallel()
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "review-chain-revive-live")
	row := seedReviewChainRow(t, ctx, f, "CONFIRMED")
	mustExecAgentTest(t, f, ctx, `UPDATE review_request SET status='OPEN',expires_at=now()-interval '1 day' WHERE id=$1`, row.request)
	var recipientID string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id,delivery_status,card_expires_at) VALUES($1,$2,21,'EXPIRED',now()-interval '1 day') RETURNING id`, row.request, f.chatID).Scan(&recipientID))
	var revived bool
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT revive_review_card($1::uuid)`, recipientID).Scan(&revived))
	if !revived {
		t.Fatal("revive_review_card returned false for a live request past expiry")
	}
	var expiresInFuture bool
	var delivery string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT r.expires_at > now(), rr.delivery_status FROM review_request r JOIN review_request_recipient rr ON rr.review_request_id=r.id WHERE rr.id=$1`, recipientID).Scan(&expiresInFuture, &delivery))
	if !expiresInFuture {
		t.Fatal("revive_review_card left the live request past expiry")
	}
	if delivery != "SENT" {
		t.Fatalf("recipient=%s, want SENT", delivery)
	}
}

func TestReviewChainReviveDoesNotReopenNonExpiredRequest(t *testing.T) {
	t.Parallel()
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "review-chain-revive")
	for i, tc := range []struct {
		name   string
		status string
	}{
		{name: "cancelled request stays cancelled", status: "CANCELLED"},
		{name: "resolved request stays resolved", status: "RESOLVED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := seedReviewChainRow(t, ctx, f, "CONFIRMED")
			mustExecAgentTest(t, f, ctx, `UPDATE review_item SET status='RESOLVED',resolved_at=now() WHERE id=$1`, row.item)
			mustExecAgentTest(t, f, ctx, `UPDATE review_request SET status=$2,resolved_at=CASE WHEN $2='RESOLVED' THEN now() END,expires_at=now()-interval '1 day' WHERE id=$1`, row.request, tc.status)
			var recipientID string
			mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id,delivery_status,card_expires_at) VALUES($1,$2,$3,'EXPIRED',now()-interval '1 day') RETURNING id`, row.request, f.chatID, 20+i).Scan(&recipientID))
			var revived bool
			mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT revive_review_card($1::uuid)`, recipientID).Scan(&revived))
			var status, delivery string
			mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT status FROM review_request WHERE id=$1`, row.request).Scan(&status))
			mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT delivery_status FROM review_request_recipient WHERE id=$1`, recipientID).Scan(&delivery))
			if status != tc.status {
				t.Fatalf("request=%s after revival of an EXPIRED card, want %s", status, tc.status)
			}
			if delivery != "EXPIRED" || revived {
				t.Fatalf("revival of a closed request: delivery=%s revived=%v, want EXPIRED false", delivery, revived)
			}
		})
	}
}
