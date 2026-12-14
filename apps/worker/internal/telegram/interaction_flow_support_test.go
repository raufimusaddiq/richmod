package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

var interactionMessageSeq atomic.Int64

func nextMessageID() int64 { return 20000 + interactionMessageSeq.Add(1) }

func seedText(t *testing.T, ctx context.Context, f agentIntegrationFixture, text string, messageID, replyTo int64) string {
	t.Helper()
	update := f.update
	update.Message.Text = text
	update.Message.MessageID = messageID
	if replyTo != 0 {
		update.Message.ReplyToMessage = replyToMessage(replyTo)
	}
	raw, err := json.Marshal(update)
	mustAgentTest(t, err)
	stamp := testsupport.UniqueStamp()
	var sourceID string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_message_id,telegram_chat_id) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED',$4,$5) RETURNING id`,
		f.householdID, fmt.Sprintf("seed-%d-%d", stamp, messageID), []byte(fmt.Sprintf("seed-%d-%d", stamp, messageID)), messageID, f.chatID).Scan(&sourceID))
	_, err = f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, sourceID, string(raw))
	mustAgentTest(t, err)
	return sourceID
}

func sendText(t *testing.T, ctx context.Context, f agentIntegrationFixture, p *Processor, text string, replyTo int64) (string, error) {
	t.Helper()
	sourceID := seedText(t, ctx, f, text, nextMessageID(), replyTo)
	return sourceID, p.ProcessAgent(ctx, sourceID)
}

func seedBotMessage(t *testing.T, ctx context.Context, f agentIntegrationFixture, text string, replyTo, messageID int64) {
	t.Helper()
	var jobID string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO job(type,payload_json,status) VALUES('SEND_TELEGRAM_MESSAGE',jsonb_build_object('chat_id',$1::bigint,'reply_to_message_id',$2::bigint,'text',$3::text),'SUCCEEDED') RETURNING id::text`, f.chatID, replyTo, text).Scan(&jobID))
	_, err := f.pool.Exec(ctx, `INSERT INTO telegram_outbound_delivery(job_id,household_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,$3,$4)`, jobID, f.householdID, f.chatID, messageID)
	mustAgentTest(t, err)
}

func interactionEvents(t *testing.T, ctx context.Context, f agentIntegrationFixture, action string) []string {
	t.Helper()
	rows, err := f.pool.Query(ctx, `SELECT COALESCE(source_type,'') FROM product_telemetry_event WHERE household_id=$1 AND event_type='INTERACTION' AND action=$2 ORDER BY occurred_at,id`, f.householdID, action)
	mustAgentTest(t, err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var source string
		mustAgentTest(t, rows.Scan(&source))
		out = append(out, source)
	}
	return out
}

func wantInteraction(t *testing.T, ctx context.Context, f agentIntegrationFixture, action string, want ...string) {
	t.Helper()
	got := interactionEvents(t, ctx, f, action)
	if fmt.Sprintf("%q", got) != fmt.Sprintf("%q", want) {
		t.Fatalf("%s telemetry = %q, want %q", action, got, want)
	}
}
