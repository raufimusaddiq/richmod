package telegram

import (
	"encoding/json"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

func correctionCallFromEvidence(t *testing.T, request gateway.AgentRequest, category string, override string) gateway.AgentResponse {
	t.Helper()
	ref := override
	if ref == "" {
		content, _ := request.Content.(map[string]any)
		turn, _ := content["turn_context"].(map[string]any)
		bound, _ := turn["bound_evidence"].(map[string]any)
		canonical, _ := bound["canonical"].(map[string]any)
		ref, _ = canonical["transaction_ref"].(string)
		if ref == "" {
			t.Fatalf("the bound evidence carries no canonical transaction_ref: %v", bound)
		}
	}
	args, _ := json.Marshal(map[string]any{"target_ref": ref, "category_slug": category, "period": "THIS_MONTH"})
	return gateway.AgentResponse{ToolCalls: []gateway.ToolCall{{CallID: "correct", Name: "propose_transaction_correction", Arguments: args}}}
}
