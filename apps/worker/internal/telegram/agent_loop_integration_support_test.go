package telegram

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

func lastReply(t *testing.T, ctx context.Context, f agentIntegrationFixture) string {
	t.Helper()
	var text string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT COALESCE((SELECT payload_json->>'text' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND NOT payload_json ? 'review_request_id' ORDER BY created_at DESC,id DESC LIMIT 1),'')`, f.chatID).Scan(&text))
	return text
}

func recordCall(id, arguments string) gateway.ToolCall {
	return gateway.ToolCall{CallID: id, Name: "record_transaction", Arguments: json.RawMessage(arguments)}
}

func seedCategory(t *testing.T, ctx context.Context, f agentIntegrationFixture, slug, name string) string {
	t.Helper()
	var id string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,$2,$3) RETURNING id`, f.householdID, name, slug).Scan(&id))
	return id
}

const kopiRecordArgs = `{"type":"EXPENSE","amount_idr":"26500","merchant":"Kopi Kenangan","category_slug":"makan","description":null,"note":null,"date_reference":"TODAY","date_provenance":"USER_STATED","explicit_date":null,"local_time":"15.00","ambiguous":false,"confidence":0.95,"category_confidence":0.9}`
