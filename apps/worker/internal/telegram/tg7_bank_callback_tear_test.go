package telegram

import (
	"context"
	"fmt"
	"testing"
)

func tg7CaseBankCategoryKeepsProposalDate() error {
	return tg7Do(func(t *testing.T) {
		ctx := context.Background()
		f := tg7Agent(t, "bank-callback")
		pool := f.pool
		stamp := tg7StampNow()
		chatID := f.chatID
		var category, bankSource, proposal, transaction, item, request string
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Makan','makan') RETURNING id`, f.householdID).Scan(&category))
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, f.householdID, fmt.Sprintf("bank-callback-%d", stamp), []byte("bank-callback")).Scan(&bankSource))
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,transaction_at,confidence,proposal_status) VALUES($1,$2,'EXPENSE',270710,'2026-09-26T13:32:49Z',.98,'NEEDS_REVIEW') RETURNING id`, f.householdID, bankSource).Scan(&proposal))
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at) VALUES($1,'EXPENSE','NEEDS_REVIEW',270710,'2026-09-26T13:32:49Z') RETURNING id`, f.householdID).Scan(&transaction))
		_, err := pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'BANK_EMAIL',jsonb_build_object('proposal_id',$3::uuid))`, transaction, bankSource, proposal)
		tg7Chk(err)
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, f.householdID, transaction).Scan(&item))
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO review_request(household_id,review_item_id,transaction_id,review_type,status,telegram_chat_id) VALUES($1,$2,$3,'AMBIGUOUS_CATEGORY','OPEN',$4) RETURNING id`, f.householdID, item, transaction, chatID).Scan(&request))
		_, err = pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,17)`, request, chatID)
		tg7Chk(err)
		_, err = pool.Exec(ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_CATEGORY')`, request)
		tg7Chk(err)
		callback := callbackUpdate(chatID, 17, "review:cat:"+category)
		source := seedTelegramRaw(t, pool, f.householdID, "TELEGRAM_CALLBACK", map[string]any{"callback_query": callback.CallbackQuery})
		tg7Chk(NewProcessor(pool, boundReviewGateway{}).Process(ctx, source))
		var status, proposalDate string
		tg7Chk(pool.QueryRow(ctx, `SELECT status FROM transaction WHERE id=$1`, transaction).Scan(&status))
		tg7Chk(pool.QueryRow(ctx, `SELECT transaction_at::text FROM transaction_proposal WHERE id=$1`, proposal).Scan(&proposalDate))
		tg7Require(status == "CONFIRMED" && proposalDate != "", "transaction=%s proposal date=%q", status, proposalDate)
	})
}
