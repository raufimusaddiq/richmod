package telegram

import (
	"context"
	"fmt"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type payslipDateGateway struct{}

func (payslipDateGateway) NativeToolCall(context.Context, string, string, any, []gateway.ToolDefinition, ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	return gateway.ToolCall{}, gateway.Metadata{}, fmt.Errorf("payslip cards are answered without the model")
}
