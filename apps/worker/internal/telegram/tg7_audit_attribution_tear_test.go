package telegram

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
)

func tg7SeedAttributionReview(t *testing.T, label, kind, reason string, dateKnown bool) (agentIntegrationFixture, string, string, string) {
	t.Helper()
	ctx := context.Background()
	f := tg7Agent(t, "audit-attribution-"+label)
	var transaction, proposal, request string
	tg7Chk(f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at) VALUES($1,$2,'NEEDS_REVIEW',100,'2026-10-01T00:00:00+07:00') RETURNING id`, f.householdID, kind).Scan(&transaction))
	tg7Chk(f.pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,transaction_at,confidence,proposal_status,metadata_json) VALUES($1,$2,$3,100,'2026-10-01T00:00:00+07:00',.9,'NEEDS_REVIEW',jsonb_build_object('date_known',$4::boolean)) RETURNING id`, f.householdID, f.sourceID, kind, dateKnown).Scan(&proposal))
	_, err := f.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'TRANSACTION_SCREENSHOT',jsonb_build_object('proposal_id',$3::uuid))`, transaction, f.sourceID, proposal)
	tg7Chk(err)
	decision, _ := reviewdec.Preset(reason, "transaction", transaction)
	tx, err := f.pool.Begin(ctx)
	tg7Chk(err)
	tg7Chk(EnqueueReviewRequest(ctx, tx, transaction, reason, f.chatID, 0, "Synthetic review", decision))
	tg7Chk(tx.Commit(ctx))
	tg7Chk(f.pool.QueryRow(ctx, `SELECT id FROM review_request WHERE transaction_id=$1`, transaction).Scan(&request))
	tg7Chk(NewProcessor(f.pool, nil).BindReviewMessage(ctx, request, f.chatID, 99, ""))
	return f, transaction, proposal, request
}

func tg7SeedSource(t *testing.T, f agentIntegrationFixture, label string, raw []byte) string {
	t.Helper()
	var id string
	tg7Chk(f.pool.QueryRow(context.Background(), `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_CALLBACK',$2,now(),$3,'RECEIVED') RETURNING id`, f.householdID, label, raw).Scan(&id))
	_, err := f.pool.Exec(context.Background(), `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2)`, id, raw)
	tg7Chk(err)
	return id
}

func tg7TypedReply(t *testing.T, ctx context.Context, f agentIntegrationFixture, p *Processor, reviewID, text string, reply bool) {
	t.Helper()
	tg7Chk(p.BindReviewMessage(ctx, reviewID, f.chatID, 99, ""))
	f.update.Message.Text = text
	if reply {
		f.update.Message.ReplyToMessage = &struct {
			MessageID int64 `json:"message_id"`
		}{99}
	}
	raw, err := json.Marshal(f.update)
	tg7Chk(err)
	_, err = f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, f.sourceID, string(raw))
	tg7Chk(err)
	tg7Chk(p.ProcessAgent(ctx, f.sourceID))
}

func tg7CaseDistinctDuplicate() error {
	return tg7Do(func(t *testing.T) {
		ctx := context.Background()
		f, transaction, proposal, _ := tg7SeedAttributionReview(t, "f05", "EXPENSE", "POSSIBLE_DUPLICATE", true)
		raw, err := json.Marshal(callbackUpdate(f.chatID, 99, "review:dup:new"))
		tg7Chk(err)
		tg7Chk(NewProcessor(f.pool, nil).Process(ctx, f.seedSourceEvent(ctx, t, "distinct", raw)))
		var status, proposalStatus, reviewStatus string
		var missingCategory bool
		tg7Chk(f.pool.QueryRow(ctx, `SELECT t.status,t.category_id IS NULL,p.proposal_status,ri.status FROM transaction t JOIN review_item ri ON ri.transaction_id=t.id JOIN transaction_proposal p ON p.id=$2 WHERE t.id=$1`, transaction, proposal).Scan(&status, &missingCategory, &proposalStatus, &reviewStatus))
		tg7Require(status == "NEEDS_REVIEW" && missingCategory && proposalStatus == "NEEDS_REVIEW" && (reviewStatus == "OPEN" || reviewStatus == "PENDING_SEND"), "F05: transaction=%s categoryMissing=%v proposal=%s review=%s", status, missingCategory, proposalStatus, reviewStatus)
		var category string
		tg7Chk(f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Synthetic category','synthetic') RETURNING id`, f.householdID).Scan(&category))
		raw, err = json.Marshal(callbackUpdate(f.chatID, 99, "review:cat:"+category))
		tg7Chk(err)
		tg7Chk(NewProcessor(f.pool, nil).Process(ctx, f.seedSourceEvent(ctx, t, "distinct-category", raw)))
		tg7Chk(f.pool.QueryRow(ctx, `SELECT status FROM transaction WHERE id=$1`, transaction).Scan(&status))
		tg7Require(status == "CONFIRMED", "category continuation left transaction=%s", status)
	})
}

func tg7CaseDateThenCategory() error {
	return tg7Do(func(t *testing.T) {
		ctx := context.Background()
		f, transaction, proposal, request := tg7SeedAttributionReview(t, "f06", "EXPENSE", "TRANSACTION_FACTS_MISSING", false)
		var category string
		tg7Chk(f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Synthetic category','synthetic') RETURNING id`, f.householdID).Scan(&category))
		p := NewProcessor(f.pool, &typedReplyGateway{})
		tg7TypedReply(t, ctx, f, p, request, "2026-10-03", true)
		var residualDate, dateKnown bool
		tg7Chk(f.pool.QueryRow(ctx, `SELECT ri.decision->'missingFacts' ? 'transaction_at',COALESCE((p.metadata_json->>'date_known')::boolean,false) FROM review_item ri,transaction_proposal p WHERE ri.transaction_id=$1 AND p.id=$2`, transaction, proposal).Scan(&residualDate, &dateKnown))
		raw, err := json.Marshal(callbackUpdate(f.chatID, 99, "review:cat:"+category))
		tg7Chk(err)
		tg7Chk(p.Process(ctx, f.seedSourceEvent(ctx, t, "category", raw)))
		var status string
		tg7Chk(f.pool.QueryRow(ctx, `SELECT status FROM transaction WHERE id=$1`, transaction).Scan(&status))
		tg7Require(!residualDate && dateKnown && status == "CONFIRMED", "F06: residualDate=%v dateKnown=%v transaction=%s", residualDate, dateKnown, status)
	})
}

func tg7CaseIncomeFallbackDate() error {
	return tg7Do(func(t *testing.T) {
		ctx := context.Background()
		f, transaction, _, request := tg7SeedAttributionReview(t, "f07", "INCOME", "TRANSFER_CLASSIFICATION", false)
		raw, err := json.Marshal(callbackUpdate(f.chatID, 99, "review:income"))
		tg7Chk(err)
		tg7Chk(NewProcessor(f.pool, nil).Process(ctx, f.seedSourceEvent(ctx, t, "income", raw)))
		var status string
		tg7Chk(f.pool.QueryRow(ctx, `SELECT status FROM transaction WHERE id=$1`, transaction).Scan(&status))
		tg7Require(status == "NEEDS_REVIEW", "F07: transaction=%s; unchosen fallback date must remain in review", status)
		p := NewProcessor(f.pool, &typedReplyGateway{})
		tg7TypedReply(t, ctx, f, p, request, "2026-10-03", true)
		var date string
		tg7Chk(f.pool.QueryRow(ctx, `SELECT status,to_char(transaction_at AT TIME ZONE 'Asia/Jakarta','YYYY-MM-DD') FROM transaction WHERE id=$1`, transaction).Scan(&status, &date))
		tg7Require(status == "CONFIRMED" && date == "2026-10-03", "income date continuation: status=%s date=%s", status, date)
	})
}

func tg7CaseTransferSurvivesDate(choice struct{ callback, relationship string }) error {
	return tg7Do(func(t *testing.T) {
		ctx := context.Background()
		f, transaction, proposal, request := tg7SeedAttributionReview(t, "transfer-"+choice.relationship, "INCOME", "TRANSFER_CLASSIFICATION", false)
		_, err := f.pool.Exec(ctx, `UPDATE review_item SET decision=jsonb_set(decision,'{missingFacts}','["transfer_relationship","transaction_at"]'::jsonb) WHERE transaction_id=$1`, transaction)
		tg7Chk(err)
		raw, err := json.Marshal(callbackUpdate(f.chatID, 99, choice.callback))
		tg7Chk(err)
		tg7Chk(NewProcessor(f.pool, nil).Process(ctx, f.seedSourceEvent(ctx, t, "transfer-choice", raw)))
		var status, relationship string
		var missingDate, missingRelationship bool
		tg7Chk(f.pool.QueryRow(ctx, `SELECT t.status,COALESCE(ri.decision->'knownFacts'->>'relationship_choice',''),ri.decision->'missingFacts' ? 'transaction_at',ri.decision->'missingFacts' ? 'transfer_relationship' FROM transaction t JOIN review_item ri ON ri.transaction_id=t.id WHERE t.id=$1`, transaction).Scan(&status, &relationship, &missingDate, &missingRelationship))
		tg7Require(status == "NEEDS_REVIEW" && relationship == choice.relationship && missingDate && !missingRelationship, "classification first: status=%s relationship=%s missingDate=%v missingRelationship=%v", status, relationship, missingDate, missingRelationship)
		p := NewProcessor(f.pool, &typedReplyGateway{})
		tg7TypedReply(t, ctx, f, p, request, "2026-10-03", true)
		var kind, purpose, proposalKind, proposalStatus, proposalRelationship, date, itemStatus, requestStatus string
		var dateKnown, settled bool
		tg7Chk(f.pool.QueryRow(ctx, `SELECT t.status,t.type,t.purpose,p.proposed_type,p.proposal_status,COALESCE(p.metadata_json->>'transfer_classification',''),to_char(t.transaction_at AT TIME ZONE 'Asia/Jakarta','YYYY-MM-DD'),ri.status,r.status,COALESCE(ri.decision->'knownFacts'->>'relationship_choice',''),COALESCE((p.metadata_json->>'date_known')::boolean,false),ri.decision->'missingFacts'='[]'::jsonb
			FROM transaction t JOIN review_item ri ON ri.transaction_id=t.id JOIN review_request r ON r.review_item_id=ri.id JOIN transaction_proposal p ON p.id=$2 WHERE t.id=$1`, transaction, proposal).Scan(&status, &kind, &purpose, &proposalKind, &proposalStatus, &proposalRelationship, &date, &itemStatus, &requestStatus, &relationship, &dateKnown, &settled))
		tg7Require(status == "CONFIRMED" && kind == "TRANSFER" && purpose == "INTERNAL_TRANSFER" && proposalKind == "TRANSFER" && proposalStatus == "ACCEPTED" && proposalRelationship == choice.relationship && relationship == choice.relationship && date == "2026-10-03" && dateKnown && settled && itemStatus == "RESOLVED" && requestStatus == "RESOLVED", "date continuation: transaction=%s/%s/%s proposal=%s/%s/%s relationship=%s date=%s dateKnown=%v settled=%v review=%s/%s", status, kind, purpose, proposalKind, proposalStatus, proposalRelationship, relationship, date, dateKnown, settled, itemStatus, requestStatus)
	})
}

var tg7TransferChoices = map[string]struct{ callback, relationship string }{
	"own":       {"review:own", "OWN_ACCOUNT"},
	"household": {"review:household", "HOUSEHOLD_ACCOUNT"},
}
