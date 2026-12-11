package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type typedReplyGateway struct {
	calls int
}

func (*typedReplyGateway) NativeToolCall(context.Context, string, string, any, []gateway.ToolDefinition, ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	return gateway.ToolCall{}, gateway.Metadata{}, fmt.Errorf("a typed review reply must use the conversational agent")
}

func (g *typedReplyGateway) AgentTurn(context.Context, string, gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.calls++
	return gateway.AgentResponse{Text: "Sudah dicatat."}, nil
}

var typedReplyModes = []struct {
	name  string
	reply bool
}{
	{"reply", true},
	{"plain", false},
}

func sendTypedReviewReply(t *testing.T, ctx context.Context, f agentIntegrationFixture, p *Processor, reviewID, text string, reply bool) {
	t.Helper()
	mustAgentTest(t, p.BindReviewMessage(ctx, reviewID, f.chatID, 99, ""))
	f.update.Message.Text = text
	if reply {
		f.update.Message.ReplyToMessage = &struct {
			MessageID int64 `json:"message_id"`
		}{99}
	}
	raw, err := json.Marshal(f.update)
	mustAgentTest(t, err)
	_, err = f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, f.sourceID, string(raw))
	mustAgentTest(t, err)
	mustAgentTest(t, p.ProcessAgent(ctx, f.sourceID))
}

func runTypedAmountReply(t *testing.T, label, reply, wantAmount string) {
	t.Helper()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, label)
	var categoryID, imageSourceID, attachmentID, documentID, proposalID, itemID, reviewID string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Groceries','groceries') RETURNING id`, f.householdID).Scan(&categoryID))
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, f.householdID, fmt.Sprintf("typed-amount-%d", testsupport.UniqueStamp()), []byte("image")).Scan(&imageSourceID))
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO attachment(household_id,storage_ref,media_type,byte_size,content_hash,width,height) VALUES($1,$2,'image/png',10,$3,10,10) RETURNING id`, f.householdID, fmt.Sprintf("test/screenshot-%d.png", testsupport.UniqueStamp()), []byte(fmt.Sprint(testsupport.UniqueStamp()))).Scan(&attachmentID))
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status,document_type) VALUES($1,$2,$3,'NEEDS_REVIEW','EWALLET_SCREENSHOT') RETURNING id`, f.householdID, imageSourceID, attachmentID).Scan(&documentID))
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,merchant_raw,category_candidate_id,confidence,proposal_status,metadata_json)
		VALUES($1,$2,'row-001','EXPENSE',NULL,'IDR','2026-10-03T12:00:00+07:00','Indomaret',$3,0.9,'NEEDS_REVIEW',jsonb_build_object('date_known',true,'row_index',0,'document_id',$4::text)) RETURNING id`, f.householdID, imageSourceID, categoryID, documentID).Scan(&proposalID))
	decision := `{"version":1,"reasonCode":"MISSING_AMOUNT","decisionClass":"EVIDENCE_GAP","knownFacts":{},"missingFacts":["amount"],"allowedActions":["CONFIRM_REVIEW","IGNORE"],"interactionMode":"SINGLE_FIELD"}`
	tx, err := f.pool.Begin(ctx)
	mustAgentTest(t, err)
	mustAgentTest(t, tx.QueryRow(ctx, `INSERT INTO review_item(household_id,proposal_id,review_type,status,decision) VALUES($1,$2,'MISSING_AMOUNT','OPEN',$3::jsonb) RETURNING id`, f.householdID, proposalID, decision).Scan(&itemID))
	mustAgentTest(t, ProjectReviewItem(ctx, tx, f.householdID, itemID, 0, "", f.chatID))
	mustAgentTest(t, tx.QueryRow(ctx, `SELECT id FROM review_request WHERE review_item_id=$1`, itemID).Scan(&reviewID))
	mustAgentTest(t, tx.Commit(ctx))

	p := NewProcessor(f.pool, &typedReplyGateway{})
	sendTypedReviewReply(t, ctx, f, p, reviewID, reply, true)

	var amount, status, itemStatus string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT COALESCE(t.amount::text,''),COALESCE(t.status,''),ri.status FROM review_item ri LEFT JOIN transaction_evidence te ON te.metadata_json->>'proposal_id'=ri.proposal_id::text LEFT JOIN transaction t ON t.id=te.transaction_id WHERE ri.id=$1 LIMIT 1`, itemID).Scan(&amount, &status, &itemStatus))
	if !strings.HasPrefix(amount, wantAmount) || itemStatus != "RESOLVED" {
		t.Fatalf("typed amount was not recorded: amount=%q transaction=%s review=%s", amount, status, itemStatus)
	}
}
