package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type capturingGateway struct {
	requests []gateway.AgentRequest
	script   []gateway.AgentResponse
	err      error
	respond  func(call int, request gateway.AgentRequest) gateway.AgentResponse
}

func (*capturingGateway) NativeToolCall(context.Context, string, string, any, []gateway.ToolDefinition, ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	panic("evidence turns use the conversational agent path")
}

func (g *capturingGateway) AgentTurn(_ context.Context, _ string, request gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.requests = append(g.requests, request)
	if g.err != nil {
		return gateway.AgentResponse{}, g.err
	}
	if g.respond != nil {
		return g.respond(len(g.requests)-1, request), nil
	}
	if len(g.requests) <= len(g.script) {
		return g.script[len(g.requests)-1], nil
	}
	return gateway.AgentResponse{Text: "Baik."}, nil
}

func (g *capturingGateway) turnContext(t *testing.T, call int) map[string]any {
	t.Helper()
	if len(g.requests) <= call {
		t.Fatalf("the model was called %d times, wanted call %d", len(g.requests), call)
	}
	content, _ := g.requests[call].Content.(map[string]any)
	turn, _ := content["turn_context"].(map[string]any)
	if turn == nil {
		t.Fatalf("model request %d has no turn_context: %#v", call, g.requests[call].Content)
	}
	return turn
}

func (g *capturingGateway) toolNames(call int) map[string]bool {
	names := map[string]bool{}
	for _, tool := range g.requests[call].Tools {
		names[tool.Name] = true
	}
	return names
}

var turnSequence atomic.Int64

func runEvidenceTurn(t *testing.T, ctx context.Context, f agentIntegrationFixture, p *Processor, text string, replyTo int64) (string, error) {
	t.Helper()
	turnCounter := turnSequence.Add(1)
	update := f.update
	update.Message.Text = text
	update.Message.MessageID = 9000 + turnCounter
	if replyTo != 0 {
		update.Message.ReplyToMessage = &struct {
			MessageID int64 `json:"message_id"`
		}{MessageID: replyTo}
	}
	raw, err := json.Marshal(update)
	mustAgentTest(t, err)
	stamp := testsupport.UniqueStamp()
	var sourceID string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED') RETURNING id`,
		f.householdID, fmt.Sprintf("turn-%d-%d", stamp, turnCounter), []byte(fmt.Sprintf("turn-%d-%d", stamp, turnCounter))).Scan(&sourceID))
	_, err = f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, sourceID, string(raw))
	mustAgentTest(t, err)
	return sourceID, p.ProcessAgent(ctx, sourceID)
}

func evidenceTurnProcessor(f agentIntegrationFixture, model *capturingGateway) *Processor {
	return NewProcessor(f.pool, model)
}

func testNaturalCategoryReviewReply(t *testing.T, replyTo int64) {
	t.Helper()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "turn-review")
	a := seedEvidence(t, ctx, f, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101})
	reviewID := linkReceiptReview(t, ctx, f, a, 301)
	var transactionID string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT transaction_id FROM review_request WHERE id=$1`, reviewID).Scan(&transactionID))
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Makan','makan') RETURNING id`, f.householdID).Scan(new(string)))
	_, err := f.pool.Exec(ctx, `UPDATE review_request_recipient SET delivery_status='SENT' WHERE review_request_id=$1`, reviewID)
	mustAgentTest(t, err)
	model := &capturingGateway{script: []gateway.AgentResponse{
		{ResponseID: "show", ToolCalls: []gateway.ToolCall{{CallID: "c1", Name: toolShowReviewCard, Arguments: json.RawMessage(`{"card_ref":"k1","step":"category"}`)}}},
		{Text: "Kartunya sudah kukirim, tinggal diketuk."},
	}}
	p := evidenceTurnProcessor(f, model)

	before := countRows(t, ctx, f, `SELECT count(*) FROM transaction WHERE household_id=$1`, f.householdID)
	_, err = runEvidenceTurn(t, ctx, f, p, "masukin ke makan aja", replyTo)
	mustAgentTest(t, err)

	names := model.toolNames(0)
	if !names[toolShowReviewCard] || names["resolve_review"] {
		t.Fatalf("the card was not offered as a card: tools=%v", names)
	}
	var status string
	var category *string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT status,category_id::text FROM transaction WHERE id=$1`, transactionID).Scan(&status, &category))
	if status != "NEEDS_REVIEW" || category != nil {
		t.Fatalf("the assistant answered the card: status=%s category=%v", status, category)
	}
	if after := countRows(t, ctx, f, `SELECT count(*) FROM transaction WHERE household_id=$1`, f.householdID); after != before {
		t.Fatalf("the turn created a second transaction: %d -> %d", before, after)
	}
	if n := countRows(t, ctx, f, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'assistant_shown'='true' AND payload_json->>'review_request_id'=$1`, reviewID); n != 1 {
		t.Fatalf("shown card jobs = %d, want 1", n)
	}
}
