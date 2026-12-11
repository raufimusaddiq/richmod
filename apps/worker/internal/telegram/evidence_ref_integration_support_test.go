package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type evidenceSeed struct {
	documentID, sourceID, attachmentID, transactionID, reviewItemID string
}

type evidenceSeedOptions struct {
	caption, merchant, amount string
	linkTransaction           bool
	openReview                bool
	messageID                 int64
}

func seedEvidence(t *testing.T, ctx context.Context, f agentIntegrationFixture, label string, o evidenceSeedOptions) evidenceSeed {
	t.Helper()
	var s evidenceSeed
	stamp := testsupport.UniqueStamp()
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_message_id,telegram_chat_id) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSED',NULLIF($4::bigint,0),CASE WHEN $4::bigint>0 THEN $5::bigint END) RETURNING id`,
		f.householdID, fmt.Sprintf("ev-%s-%d", label, stamp), []byte(fmt.Sprintf("ev-%s-%d", label, stamp)), o.messageID, f.chatID).Scan(&s.sourceID))
	payload, _ := json.Marshal(map[string]any{"caption": o.caption, "telegram_user_id": f.chatID})
	_, err := f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2)`, s.sourceID, string(payload))
	mustAgentTest(t, err)
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',3,1,1,$3) RETURNING id`,
		f.householdID, []byte(fmt.Sprintf("hash-%s-%d", label, stamp)), fmt.Sprintf("test/%s-%d.jpg", label, stamp)).Scan(&s.attachmentID))
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'RECEIPT','EXTRACTED') RETURNING id`,
		f.householdID, s.sourceID, s.attachmentID).Scan(&s.documentID))
	if o.amount != "" {
		_, err = f.pool.Exec(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,transaction_at,merchant_raw,description,confidence,proposal_status) VALUES($1,$2,'EXPENSE',$3,now(),$4,'belanja',0.9,'NEEDS_REVIEW')`,
			f.householdID, s.sourceID, o.amount, o.merchant)
		mustAgentTest(t, err)
	}
	if o.linkTransaction {
		var categoryID string
		mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,$2,$3) RETURNING id`, f.householdID, "Dining "+label, "dining-"+label).Scan(&categoryID))
		mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,category_id,created_by_user_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',$2,'IDR',now(),$3,$4,now()) RETURNING id`,
			f.householdID, o.amount, categoryID, f.userID).Scan(&s.transactionID))
		_, err = f.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'RECEIPT_IMAGE')`, s.transactionID, s.sourceID)
		mustAgentTest(t, err)
	}
	if o.openReview {
		decision := `{"version":1,"reasonCode":"MISSING_TRANSACTION_DATE","missingFacts":["transaction_at"],"allowedActions":["SET_DATE","IGNORE"],"knownFacts":{},"decisionClass":"HUMAN_FACT","decisionSource":"GO","decisionPolicyVersion":"t","whyNotAutoConfirm":"t","interactionMode":"FREE_TEXT","subject":{"type":"document","id":"x"}}`
		mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,document_id,source_event_id,review_type,status,decision) VALUES($1,$2,$3,'MISSING_TRANSACTION_DATE','OPEN',$4::jsonb) RETURNING id`,
			f.householdID, s.documentID, s.sourceID, decision).Scan(&s.reviewItemID))
	}
	return s
}

func countRows(t *testing.T, ctx context.Context, f agentIntegrationFixture, query string, args ...any) int {
	t.Helper()
	var n int
	mustAgentTest(t, f.pool.QueryRow(ctx, query, args...).Scan(&n))
	return n
}

func truncateForTest(s string) string {
	if len(s) > 40 {
		return s[:40] + "..."
	}
	return s
}
