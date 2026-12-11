package telegram

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type callingGateway struct {
	*scriptedPicker
	call     gateway.ToolCall
	requests []gateway.AgentRequest
}

func (g *callingGateway) AgentTurn(_ context.Context, _ string, request gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.agentCalls++
	g.requests = append(g.requests, request)
	if len(request.ToolOutputs) == 0 {
		return gateway.AgentResponse{ResponseID: "call", ToolCalls: []gateway.ToolCall{g.call}}, nil
	}
	return gateway.AgentResponse{Text: "Belum bisa kujawab dari sini."}, nil
}

func (g *callingGateway) offered(name string) bool {
	return len(g.requests) > 0 && slices.ContainsFunc(g.requests[0].Tools, func(tool gateway.ToolDefinition) bool { return tool.Name == name })
}

func (h *contractHarness) answerer(name string, arguments string) *callingGateway {
	gw := &callingGateway{scriptedPicker: h.picker, call: gateway.ToolCall{CallID: "answer", Name: name, Arguments: json.RawMessage(arguments)}}
	h.p = NewProcessor(h.f.pool, gw)
	return gw
}
