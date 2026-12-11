package telegram

import (
	"context"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
)

func seedAttributionReview(t *testing.T, kind, reason string, dateKnown bool) (agentIntegrationFixture, string, string, string) {
	t.Helper()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "audit-attribution")
	var transaction, proposal, request string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at) VALUES($1,$2,'NEEDS_REVIEW',100,'2026-10-01T00:00:00+07:00') RETURNING id`, f.householdID, kind).Scan(&transaction))
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,transaction_at,confidence,proposal_status,metadata_json) VALUES($1,$2,$3,100,'2026-10-01T00:00:00+07:00',.9,'NEEDS_REVIEW',jsonb_build_object('date_known',$4::boolean)) RETURNING id`, f.householdID, f.sourceID, kind, dateKnown).Scan(&proposal))
	_, err := f.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'TRANSACTION_SCREENSHOT',jsonb_build_object('proposal_id',$3::uuid))`, transaction, f.sourceID, proposal)
	mustAgentTest(t, err)
	decision, _ := reviewdec.Preset(reason, "transaction", transaction)
	tx, err := f.pool.Begin(ctx)
	mustAgentTest(t, err)
	mustAgentTest(t, EnqueueReviewRequest(ctx, tx, transaction, reason, f.chatID, 0, "Synthetic review", decision))
	mustAgentTest(t, tx.Commit(ctx))
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT id FROM review_request WHERE transaction_id=$1`, transaction).Scan(&request))
	mustAgentTest(t, NewProcessor(f.pool, nil).BindReviewMessage(ctx, request, f.chatID, 99, ""))
	return f, transaction, proposal, request
}
