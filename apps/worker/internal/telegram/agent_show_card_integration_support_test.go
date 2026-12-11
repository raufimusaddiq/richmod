package telegram

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type showCardGateway struct {
	*scriptedPicker
	args     string
	before   func()
	requests []gateway.AgentRequest
}

func (g *showCardGateway) AgentTurn(_ context.Context, _ string, request gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.agentCalls++
	g.requests = append(g.requests, request)
	if len(request.ToolOutputs) == 0 {
		if g.before != nil {
			g.before()
		}
		return gateway.AgentResponse{ResponseID: "show", ToolCalls: []gateway.ToolCall{{CallID: "call-show", Name: toolShowReviewCard, Arguments: []byte(g.args)}}}, nil
	}
	return gateway.AgentResponse{Text: "Kartunya ada di chat, tinggal ketuk."}, nil
}

func (g *showCardGateway) offered(phase int) bool {
	return phase < len(g.requests) && slices.ContainsFunc(g.requests[phase].Tools, func(tool gateway.ToolDefinition) bool { return tool.Name == toolShowReviewCard })
}

func (g *showCardGateway) outcome(t *testing.T) string {
	t.Helper()
	for _, request := range g.requests {
		for _, output := range request.ToolOutputs {
			encoded, err := json.Marshal(output.Output)
			mustAgentTest(t, err)
			var decoded struct {
				Facts map[string]any `json:"facts"`
			}
			mustAgentTest(t, json.Unmarshal(encoded, &decoded))
			if value, _ := decoded.Facts["outcome"].(string); value != "" {
				if hint, _ := decoded.Facts["step_hint"].(string); hint != "" {
					return value + "/" + hint
				}
				return value
			}
		}
	}
	return ""
}

func (h *contractHarness) assistant(args string) *showCardGateway {
	gw := &showCardGateway{scriptedPicker: h.picker, args: args}
	h.p = NewProcessor(h.f.pool, gw)
	return gw
}

func (h *contractHarness) ask(text string) {
	h.t.Helper()
	h.chat(text)
	h.deliver()
}

func (h *contractHarness) shownCopies() int {
	h.t.Helper()
	var count int
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT count(*) FROM review_request_message WHERE review_request_id=$1 AND assistant_shown`, h.reviewID).Scan(&count))
	return count
}

func (h *contractHarness) wantShownJobs(want int) {
	h.t.Helper()
	h.wantJobs(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'assistant_shown'='true' AND (payload_json->>'chat_id')::bigint=ANY($1)`, want, h.chats())
}

func (h *contractHarness) wantAssistantAnswers(want int) {
	h.t.Helper()
	h.wantJobs(`SELECT count(*) FROM product_telemetry_event WHERE household_id=$1 AND event_type='INTERACTION' AND action='ANSWERED' AND decision_source='ASSISTANT_CARD'`, want, h.f.householdID)
}
