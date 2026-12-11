package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type prdAgentGateway struct{}

func (prdAgentGateway) NativeToolCall(context.Context, string, string, any, []gateway.ToolDefinition, ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	return gateway.ToolCall{}, gateway.Metadata{}, nil
}

func (prdAgentGateway) AgentTurn(_ context.Context, _ string, request gateway.AgentRequest) (gateway.AgentResponse, error) {
	for _, tool := range request.Tools {
		if tool.Name == "record_transaction" {
			args := json.RawMessage(`{"type":"EXPENSE","amount_idr":"5000","merchant":"Gorengan","category_slug":"food-drink","description":"jajan gorengan","note":null,"date_reference":"TODAY","date_provenance":"USER_STATED","explicit_date":null,"local_time":null,"ambiguous":false,"confidence":0.99,"category_confidence":0.99}`)
			return gateway.AgentResponse{ToolCalls: []gateway.ToolCall{{CallID: "prd-expense", Name: "record_transaction", Arguments: args}}}, nil
		}
	}
	return gateway.AgentResponse{Text: "Recorded."}, nil
}

type ir04AgentGateway struct {
	calls     int
	category  string
	dateRef   string
	localTime string
	amount    string
	merchant  string
}

func (g *ir04AgentGateway) NativeToolCall(context.Context, string, string, any, []gateway.ToolDefinition, ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	return gateway.ToolCall{}, gateway.Metadata{}, errors.New("complex path must use the conversational agent")
}

func (g *ir04AgentGateway) AgentTurn(_ context.Context, _ string, request gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.calls++
	for _, tool := range request.Tools {
		if tool.Name != "record_transaction" {
			continue
		}
		args := map[string]any{
			"type": "EXPENSE", "amount_idr": g.amount, "merchant": g.merchant,
			"category_slug": g.category, "description": g.merchant, "note": nil,
			"date_reference": g.dateRef, "date_provenance": "USER_STATED", "explicit_date": nil, "local_time": g.localTime,
			"ambiguous": false, "confidence": 0.91, "category_confidence": 0.91,
		}
		encoded, _ := json.Marshal(args)
		return gateway.AgentResponse{ToolCalls: []gateway.ToolCall{{CallID: "ir04-record", Name: "record_transaction", Arguments: encoded}}}, nil
	}
	return gateway.AgentResponse{}, errors.New("record_transaction was not exposed")
}

func runIR04ComplexTransaction(t *testing.T, categorySlug, wantStatus string, wantResidual []string) {
	t.Helper()
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "ir04-single-pass")
	_, err := f.pool.Exec(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Food & Drink','food-drink')`, f.householdID)
	mustAgentTest(t, err)
	f.update.Message.MessageID = 77
	f.update.Message.Text = "I paid 25k for lunch today"
	payload, err := json.Marshal(f.update)
	mustAgentTest(t, err)
	_, err = f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2)`, f.sourceID, payload)
	mustAgentTest(t, err)

	agent := &ir04AgentGateway{amount: "25000", merchant: "Warung", category: categorySlug, dateRef: "TODAY", localTime: "12:30"}
	p := NewProcessor(f.pool, agent)
	p.now = func() time.Time { return time.Date(2026, 9, 24, 12, 0, 0, 0, jakartaLocation()) }
	if err = p.ProcessAgent(ctx, f.sourceID); err != nil {
		t.Fatal(err)
	}
	if agent.calls != 1 {
		t.Fatalf("call budget: generative=%d (want 1)", agent.calls)
	}
	var status, gotCategory, sourceStatus, reviewType string
	var residual []string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT t.status,COALESCE(c.slug,''),s.processing_status,COALESCE((SELECT r.review_type FROM review_request r WHERE r.transaction_id=t.id),'') FROM transaction t LEFT JOIN category c ON c.id=t.category_id JOIN transaction_evidence e ON e.transaction_id=t.id JOIN source_event s ON s.id=e.source_event_id WHERE e.source_event_id=$1`, f.sourceID).Scan(&status, &gotCategory, &sourceStatus, &reviewType))
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT COALESCE(ARRAY(SELECT jsonb_array_elements_text(CASE WHEN jsonb_typeof(metadata_json->'residual_dimensions')='array' THEN metadata_json->'residual_dimensions' ELSE '[]'::jsonb END)),'{}') FROM transaction_proposal WHERE source_event_id=$1`, f.sourceID).Scan(&residual))
	wantCategory, wantSource, wantReview := "food-drink", "PROCESSED", ""
	if wantStatus == "NEEDS_REVIEW" {
		wantCategory, wantSource, wantReview = "", "NEEDS_REVIEW", "AMBIGUOUS_CATEGORY"
	}
	if status != wantStatus || gotCategory != wantCategory || sourceStatus != wantSource || reviewType != wantReview {
		t.Fatalf("canonical transaction: status=%s category=%q source=%s review=%q; want %s/%q/%s/%q", status, gotCategory, sourceStatus, reviewType, wantStatus, wantCategory, wantSource, wantReview)
	}
	if strings.Join(residual, ",") != strings.Join(wantResidual, ",") {
		t.Fatalf("residual dimensions=%v, want %v", residual, wantResidual)
	}
}
