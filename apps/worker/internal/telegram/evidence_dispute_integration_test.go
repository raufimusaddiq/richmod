package telegram

import (
	"context"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

func seedMergedDisputeEvidence(t *testing.T, ctx context.Context, f agentIntegrationFixture) evidenceSeed {
	t.Helper()
	a := seedEvidence(t, ctx, f, "a", evidenceSeedOptions{amount: "7500", merchant: "Test Merchant", messageID: 101, linkTransaction: true})
	_, err := f.pool.Exec(ctx, `UPDATE document SET document_type='EWALLET_SCREENSHOT' WHERE id=$1`, a.documentID)
	mustAgentTest(t, err)
	_, err = f.pool.Exec(ctx, `UPDATE transaction_proposal SET proposal_status='MERGED',proposal_key='row-001',metadata_json=jsonb_build_object('document_id',$2::uuid,'row_index',0,'date_known',true,'matched_transaction_id',$3::uuid,'match_score',.95) WHERE source_event_id=$1`, a.sourceID, a.documentID, a.transactionID)
	mustAgentTest(t, err)
	_, err = f.pool.Exec(ctx, `UPDATE transaction_evidence SET evidence_type='TRANSACTION_SCREENSHOT',metadata_json=jsonb_build_object('proposal_id',(SELECT id FROM transaction_proposal WHERE source_event_id=$1)) WHERE source_event_id=$1`, a.sourceID)
	mustAgentTest(t, err)
	return a
}

func disputeModel() *capturingGateway {
	return &capturingGateway{respond: func(call int, request gateway.AgentRequest) gateway.AgentResponse {
		if call == 0 {
			return gateway.AgentResponse{ToolCalls: []gateway.ToolCall{{CallID: "dispute", Name: "dispute_evidence_link", Arguments: []byte(`{}`)}}}
		}
		return gateway.AgentResponse{Text: "ok"}
	}}
}

func disputeToolStatus(t *testing.T, ctx context.Context, f agentIntegrationFixture, sourceID string) string {
	t.Helper()
	var status string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT COALESCE(public_context_json->>'status','') FROM telegram_conversation_turn WHERE source_event_id=$1 AND tool_name='dispute_evidence_link'`, sourceID).Scan(&status))
	return status
}
