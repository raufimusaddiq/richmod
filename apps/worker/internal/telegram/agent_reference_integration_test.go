package telegram

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

func recordAgentTransactionForRefTest(t *testing.T, ctx context.Context, f agentIntegrationFixture, sourceID string, update telegramUpdate, amount, merchant string) agentToolResult {
	t.Helper()
	p := NewProcessor(f.pool, nil)
	state := &agentState{
		SourceEventID: sourceID,
		HouseholdID:   f.householdID,
		Update:        update,
		Now:           time.Now().In(jakartaLocation()),
		ModelPhases:   1,
	}
	state.Update.Message.Text = merchant + " " + amount + " hari ini"
	result, synthesize, err := p.agentRecordTransaction(ctx, state, gateway.ToolCall{CallID: "record-" + amount, Name: "record_transaction"}, map[string]any{
		"type":                "EXPENSE",
		"amount_idr":          amount,
		"merchant":            merchant,
		"category_slug":       "dining",
		"description":         "makan",
		"note":                nil,
		"date_reference":      "TODAY",
		"date_provenance":     "USER_STATED",
		"explicit_date":       nil,
		"local_time":          "12:30",
		"ambiguous":           false,
		"confidence":          1.0,
		"category_confidence": 1.0,
	}, gateway.Metadata{Model: "test-model"})
	mustAgentTest(t, err)
	if synthesize || result.Status != "CONFIRMED" {
		t.Fatalf("record transaction synthesize=%v result=%+v", synthesize, result)
	}
	if len(result.References) != 1 {
		t.Fatalf("record transaction refs=%+v, want exactly one", result.References)
	}
	ref, _ := result.Mutation["ref"].(string)
	if ref == "" || ref != result.References[0].Ref || ref == "tx_1" || !strings.HasPrefix(ref, "a") {
		t.Fatalf("record transaction ref=%q references=%+v", ref, result.References)
	}
	return result
}
