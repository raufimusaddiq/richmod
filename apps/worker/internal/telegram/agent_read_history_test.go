package telegram

import (
	"context"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type multiPhaseCaptureGateway struct {
	requests  []gateway.AgentRequest
	responses []gateway.AgentResponse
	stopErr   error
}

func (g *multiPhaseCaptureGateway) AgentTurn(_ context.Context, _ string, request gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.requests = append(g.requests, request)
	index := len(g.requests) - 1
	if index >= len(g.responses) {
		return gateway.AgentResponse{}, g.stopErr
	}
	return g.responses[index], nil
}
