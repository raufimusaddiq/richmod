package telegram

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type contGateway struct{ agentCalls int }

func (*contGateway) NativeToolCall(ctx context.Context, a, b string, c any, d []gateway.ToolDefinition, o ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	return payslipDateGateway{}.NativeToolCall(ctx, a, b, c, d, o...)
}

func (g *contGateway) AgentTurn(context.Context, string, gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.agentCalls++
	return gateway.AgentResponse{Text: "model-answer"}, nil
}

type payslipReviewWorld struct {
	pool                                           *pgxpool.Pool
	householdID                                    string
	chatID                                         int64
	imageID, documentID, proposalID, itemID, reqID string
	gw                                             *contGateway
}
