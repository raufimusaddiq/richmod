package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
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

func deliverQueuedReply(t *testing.T, ctx context.Context, f agentIntegrationFixture, text string) int64 {
	t.Helper()
	messageID := nextMessageID()
	var jobID string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT id::text FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND payload_json->>'text'=$2 ORDER BY created_at DESC LIMIT 1`, f.chatID, text).Scan(&jobID))
	_, err := f.pool.Exec(ctx, `INSERT INTO telegram_outbound_delivery(job_id,household_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,$3,$4)`, jobID, f.householdID, f.chatID, messageID)
	mustAgentTest(t, err)
	return messageID
}

func chooseInteraction(t *testing.T, ctx context.Context, f agentIntegrationFixture, p *Processor, question, data string) {
	t.Helper()
	questionID := deliverQueuedReply(t, ctx, f, question)
	raw, err := json.Marshal(callbackUpdate(f.chatID, questionID, data))
	mustAgentTest(t, err)
	stamp := testsupport.UniqueStamp()
	var sourceID string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_CALLBACK',$2,now(),$3,'RECEIVED') RETURNING id`,
		f.householdID, fmt.Sprintf("choice-%d", stamp), []byte(fmt.Sprintf("choice-%d", stamp))).Scan(&sourceID))
	_, err = f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, sourceID, string(raw))
	mustAgentTest(t, err)
	mustAgentTest(t, p.Process(ctx, sourceID))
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

func createMerchantReview(t *testing.T, ctx context.Context, f agentIntegrationFixture, amount string, messageID int64) (string, string) {
	t.Helper()
	reviewID, transactionID := createAgentTransactionReview(t, ctx, f, amount, messageID)
	_, err := f.pool.Exec(ctx, `UPDATE review_conversation SET state='AWAITING_MERCHANT' WHERE review_request_id=$1`, reviewID)
	mustAgentTest(t, err)
	_, err = f.pool.Exec(ctx, `UPDATE review_request SET review_type='UNKNOWN_MERCHANT' WHERE id=$1`, reviewID)
	mustAgentTest(t, err)
	return reviewID, transactionID
}

func requireBoundToCard(t *testing.T, model *capturingGateway) {
	t.Helper()
	if len(model.requests) == 0 {
		t.Fatal("the model was never called")
	}
	raw, err := json.Marshal(model.turnContext(t, 0)["open_review_cards"])
	mustAgentTest(t, err)
	if !strings.Contains(string(raw), `"card_ref":"k1"`) {
		t.Fatalf("the answer did not bind to the card: %s", raw)
	}
	names := model.toolNames(0)
	if !names[toolShowReviewCard] || names["resolve_review"] {
		t.Fatalf("the card step is not shown as a card: %v", names)
	}
}

func createPayslipCard(t *testing.T, ctx context.Context, f agentIntegrationFixture, messageID int64) (string, string) {
	t.Helper()
	stamp := testsupport.UniqueStamp()
	var imageID, attachmentID, documentID, proposalID, itemID, requestID string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, f.householdID, fmt.Sprintf("slip-image-%d", stamp), []byte(fmt.Sprint(stamp))).Scan(&imageID))
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',100,10,10,$3) RETURNING id`, f.householdID, []byte(fmt.Sprint(stamp)), fmt.Sprintf("%s/slip.png", f.householdID)).Scan(&attachmentID))
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'PAYSLIP','NEEDS_REVIEW') RETURNING id`, f.householdID, imageID, attachmentID).Scan(&documentID))
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,currency,transaction_at,counterparty_raw,description,confidence,proposal_status,metadata_json) VALUES($1,$2,'INCOME',1000000,'IDR',now(),'Employer','Penghasilan dari slip gaji',.99,'NEEDS_REVIEW',jsonb_build_object('period','2026-09','document_id',$3::uuid)) RETURNING id`, f.householdID, imageID, documentID).Scan(&proposalID))
	decision := `{"version":1,"reasonCode":"MISSING_PAY_DATE","decisionClass":"HUMAN_POLICY_CHOICE","interactionMode":"POLICY_CHOICE","knownFacts":{},"missingFacts":["transaction_at","salary_classification"],"allowedActions":["SET_PAY_DATE","PRIMARY_SALARY","ORDINARY_INCOME","IGNORE"],"decisionSource":"DETERMINISTIC"}`
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,proposal_id,source_event_id,document_id,review_type,status,decision) VALUES($1,$2,$3,$4,'MISSING_PAY_DATE','OPEN',$5::jsonb) RETURNING id`, f.householdID, proposalID, imageID, documentID, decision).Scan(&itemID))
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO review_request(review_item_id,household_id,review_type,telegram_chat_id,status) VALUES($1,$2,'MISSING_PAY_DATE',$3,'OPEN') RETURNING id`, itemID, f.householdID, f.chatID).Scan(&requestID))
	_, err := f.pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,$3)`, requestID, f.chatID, messageID)
	mustAgentTest(t, err)
	_, err = f.pool.Exec(ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_DETAIL')`, requestID)
	mustAgentTest(t, err)
	return itemID, requestID
}
