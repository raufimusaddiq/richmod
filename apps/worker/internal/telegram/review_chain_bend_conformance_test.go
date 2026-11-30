package telegram

import (
	"context"
	"os"
	"path/filepath"
	"strings"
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

func TestReviewChainBendSequencesMatchSQL(t *testing.T) {
	t.Parallel()
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "verify", "bend", "review_chain", "sequences.txt"))
	mustAgentTest(t, err)
	want := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 4 {
			t.Fatalf("malformed sequence line %q", line)
		}
		want[fields[0]] = strings.Join(fields[1:], " ")
	}
	f := newAgentIntegrationFixture(t, "review-chain-sequences")
	respunk := func(q string, args ...any) {
		mustExecAgentTest(t, f, ctx, q, args...)
	}
	for name, expected := range want {
		t.Run(name, func(t *testing.T) {
			row := seedReviewChainRow(t, ctx, f, "CONFIRMED")
			switch name {
			case "resolve":
				respunk(`UPDATE review_item SET status='RESOLVED',resolved_at=now() WHERE id=$1`, row.item)
			case "cancel":
				respunk(`UPDATE review_request SET status='CANCELLED' WHERE id=$1`, row.request)
				respunk(`UPDATE review_item SET status='RESOLVED',resolved_at=now() WHERE id=$1`, row.item)
			case "ask":
				respunk(`UPDATE review_item SET status='RESOLVED',resolved_at=now() WHERE id=$1`, row.item)
				respunk(`UPDATE review_conversation SET state='AWAITING_MERCHANT_DECISION' WHERE review_request_id=$1`, row.request)
			case "expire":
				respunk(`UPDATE review_request SET status='EXPIRED' WHERE id=$1`, row.request)
			case "revive-from-expired":
				respunk(`UPDATE review_request SET status='EXPIRED' WHERE id=$1`, row.request)
				respunk(`UPDATE review_request SET status='OPEN' WHERE id=$1`, row.request)
			case "reopen-project":
				respunk(`UPDATE review_item SET status='RESOLVED',resolved_at=now() WHERE id=$1`, row.item)
				respunk(`UPDATE review_conversation SET state='AWAITING_MERCHANT_DECISION' WHERE review_request_id=$1`, row.request)
				mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW"]}'::jsonb) RETURNING id`, f.householdID, row.transaction).Scan(&row.item))
				mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO review_request(review_item_id,household_id,transaction_id,review_type,status) VALUES($1,$2,$3,'AMBIGUOUS_CATEGORY','OPEN') RETURNING id`, row.item, f.householdID, row.transaction).Scan(&row.request))
				respunk(`INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_CATEGORY')`, row.request)
			case "ask-void-answer":
				respunk(`UPDATE review_item SET status='RESOLVED',resolved_at=now() WHERE id=$1`, row.item)
				respunk(`UPDATE review_conversation SET state='AWAITING_MERCHANT_DECISION' WHERE review_request_id=$1`, row.request)
				respunk(`UPDATE transaction SET status='VOIDED',confirmed_at=NULL,voided_at=now() WHERE id=$1`, row.transaction)
				respunk(`UPDATE review_conversation SET state='RESOLVED' WHERE review_request_id=$1 AND EXISTS(SELECT 1 FROM transaction WHERE id=$2 AND status='CONFIRMED')`, row.request, row.transaction)
			default:
				t.Fatalf("no SQL replay for sequence %q", name)
			}
			if got := readReviewChainRow(t, ctx, f, row); got != expected {
				t.Fatalf("%s: sql=%q bend=%q", name, got, expected)
			}
		})
	}
}
