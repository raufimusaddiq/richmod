package telegram

import (
	"context"
	"errors"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

func badTransactionDetails(callID string) gateway.ToolCall {
	return gateway.ToolCall{ResponseID: "resp-1", CallID: callID, Name: "get_transaction_details", Arguments: []byte(`{"target_ref":""}`)}
}

type scriptedModel struct {
	requests []gateway.AgentRequest
	replies  []gateway.AgentResponse
}

func (m *scriptedModel) AgentTurn(_ context.Context, _ string, request gateway.AgentRequest) (gateway.AgentResponse, error) {
	m.requests = append(m.requests, request)
	if len(m.requests) > len(m.replies) {
		return gateway.AgentResponse{}, errors.New("script exhausted")
	}
	return m.replies[len(m.requests)-1], nil
}
