package telegram

import (
	"context"
	"fmt"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type timingOutModel struct{}

func (timingOutModel) AgentTurn(context.Context, string, gateway.AgentRequest) (gateway.AgentResponse, error) {
	return gateway.AgentResponse{}, fmt.Errorf("call chat completion gateway: %w", context.DeadlineExceeded)
}
