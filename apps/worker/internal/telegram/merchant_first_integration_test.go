package telegram

import (
	"context"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type merchantReplyGateway struct{}

func (*merchantReplyGateway) NativeToolCall(context.Context, string, string, any, []gateway.ToolDefinition, ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	panic("the merchant step saves typed text without a model")
}
