package telegram

import (
	"context"
	"testing"
)

type reviewChainRow struct {
	item, request, transaction string
}

func seedReviewChainRow(t *testing.T, ctx context.Context, f agentIntegrationFixture, transactionStatus string) reviewChainRow {
	t.Helper()
	row := reviewChainRow{}
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at,voided_at) VALUES($1,'EXPENSE',$2,15000,'IDR',now(),CASE WHEN $2='CONFIRMED' THEN now() END,CASE WHEN $2='VOIDED' THEN now() END) RETURNING id`, f.householdID, transactionStatus).Scan(&row.transaction))
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, f.householdID, row.transaction).Scan(&row.item))
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO review_request(review_item_id,household_id,transaction_id,review_type,status) VALUES($1,$2,$3,'AMBIGUOUS_CATEGORY','PENDING_SEND') RETURNING id`, row.item, f.householdID, row.transaction).Scan(&row.request))
	mustExecAgentTest(t, f, ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_CATEGORY')`, row.request)
	return row
}

func readReviewChainRow(t *testing.T, ctx context.Context, f agentIntegrationFixture, row reviewChainRow) string {
	t.Helper()
	var item, request, conv string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT status FROM review_item WHERE id=$1`, row.item).Scan(&item))
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT status FROM review_request WHERE id=$1`, row.request).Scan(&request))
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT state FROM review_conversation WHERE review_request_id=$1`, row.request).Scan(&conv))
	if conv != "RESOLVED" && conv != "AWAITING_MERCHANT_DECISION" {
		conv = "AWAITING"
	}
	return item + " " + request + " " + conv
}
