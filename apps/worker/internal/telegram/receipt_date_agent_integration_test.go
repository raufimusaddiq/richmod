package telegram

import (
	"context"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type receiptDateGateway struct {
	calls int
}

func (*receiptDateGateway) NativeToolCall(context.Context, string, string, any, []gateway.ToolDefinition, ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	panic("a typed reply must use the conversational agent")
}

func (g *receiptDateGateway) AgentTurn(context.Context, string, gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.calls++
	return gateway.AgentResponse{Text: "Tanggal disimpan."}, nil
}
