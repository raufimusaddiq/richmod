package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
)

func tg7CaseResolver(name string) error {
	return tg7Do(func(t *testing.T) {
		ctx := context.Background()
		switch name {
		case "reply-to-card":
			f := tg7Agent(t, "resolver-reply")
			seedCategory(t, ctx, f, "makan", "Makan")
			createAgentTransactionReview(t, ctx, f, "36500", 501)
			model := &capturingGateway{}
			_, err := sendText(t, ctx, f, NewProcessor(f.pool, model), "makan", 501)
			tg7Chk(err)
			requireBoundToCard(t, model)
			wantInteraction(t, ctx, f, interactionAnswered, "REPLY")
		case "reply-to-follow-up":
			f := tg7Agent(t, "resolver-thread")
			seedCategory(t, ctx, f, "makan", "Makan")
			createMerchantReview(t, ctx, f, "36500", 501)
			seedBotMessage(t, ctx, f, "Balas pesan ini dengan akun kekayaan tujuan.", 501, 502)
			seedBotMessage(t, ctx, f, "Masih ada yang kurang.", 502, 503)
			model := &capturingGateway{}
			_, err := sendText(t, ctx, f, NewProcessor(f.pool, model), "emas", 503)
			tg7Chk(err)
			requireBoundToCard(t, model)
			wantInteraction(t, ctx, f, interactionAnswered, "THREAD_REPLY")
		case "reply-to-own-answer":
			f := tg7Agent(t, "resolver-own-answer")
			createMerchantReview(t, ctx, f, "36500", 501)
			seedText(t, ctx, f, "kopi", 600, 501)
			model := &capturingGateway{}
			_, err := sendText(t, ctx, f, NewProcessor(f.pool, model), "maksudku Kopi Kenangan", 600)
			tg7Chk(err)
			requireBoundToCard(t, model)
			wantInteraction(t, ctx, f, interactionAnswered, "THREAD_REPLY")
		case "reply-chain-stops-at-merchant-learning":
			f := tg7Agent(t, "resolver-merchant-learning")
			learningID, _ := createMerchantLearningReview(t, ctx, f, 301, "resolvera")
			_, err := f.pool.Exec(ctx, `UPDATE review_request SET review_type='UNKNOWN_PURPOSE' WHERE id=$1`, learningID)
			tg7Chk(err)
			_, err = f.pool.Exec(ctx, `UPDATE review_item SET review_type='UNKNOWN_PURPOSE' WHERE id=(SELECT review_item_id FROM review_request WHERE id=$1)`, learningID)
			tg7Chk(err)
			createMerchantReview(t, ctx, f, "70000", 501)
			seedBotMessage(t, ctx, f, "Catatan tambahan.", 301, 302)
			model := &capturingGateway{}
			_, err = sendText(t, ctx, f, NewProcessor(f.pool, model), "ya", 302)
			tg7Chk(err)
			tg7Require(len(model.requests) != 0 && !model.toolNames(0)["resolve_review"], "a reply chained to a merchant-learning question bound to a review card")
			model = &capturingGateway{}
			_, err = sendText(t, ctx, f, NewProcessor(f.pool, model), "ya", 301)
			tg7Chk(err)
			for _, removed := range []string{"resolve_review", "resolve_merchant_learning"} {
				if len(model.requests) != 0 && model.toolNames(0)[removed] {
					tg7Failf("the assistant was offered %s for a reply to the merchant-learning question", removed)
				}
			}
		case "reply-chain-closed-card":
			f := tg7Agent(t, "resolver-closed")
			reviewID, _ := createMerchantReview(t, ctx, f, "36500", 501)
			_, err := f.pool.Exec(ctx, `UPDATE review_request SET status='RESOLVED',resolved_at=now() WHERE id=$1`, reviewID)
			tg7Chk(err)
			seedBotMessage(t, ctx, f, "Balas pesan ini dengan akun kekayaan tujuan.", 501, 502)
			model := &capturingGateway{}
			_, err = sendText(t, ctx, f, NewProcessor(f.pool, model), "emas", 502)
			tg7Chk(err)
			tg7Require(len(model.requests) == 0 && lastReply(t, ctx, f) == closedCardReply, "closed card: model calls=%d reply=%q", len(model.requests), lastReply(t, ctx, f))
			wantInteraction(t, ctx, f, interactionClosedReply, "")
		case "reply-chain-nothing":
			f := tg7Agent(t, "resolver-unmatched")
			createMerchantReview(t, ctx, f, "36500", 501)
			seedBotMessage(t, ctx, f, "Halo.", 9000, 9001)
			model := &capturingGateway{}
			_, err := sendText(t, ctx, f, NewProcessor(f.pool, model), "berapa pengeluaran bulan ini?", 9001)
			tg7Chk(err)
			tg7Require(len(model.requests) != 0 && model.turnContext(t, 0)["workflow_scope"] == string(agentWorkflowGeneral) && !model.toolNames(0)["resolve_review"], "an unbound reply was not ordinary chat: %v", model.requests)
			wantInteraction(t, ctx, f, interactionUnmatched, "")
		case "plain-single":
			f := tg7Agent(t, "resolver-plain")
			createMerchantReview(t, ctx, f, "36500", 501)
			model := &capturingGateway{}
			_, err := sendText(t, ctx, f, NewProcessor(f.pool, model), "Warung Bu Siti", 0)
			tg7Chk(err)
			requireBoundToCard(t, model)
			wantInteraction(t, ctx, f, interactionAnswered, "PLAIN")
		case "plain-two-cards":
			f := tg7Agent(t, "resolver-two-cards")
			seedCategory(t, ctx, f, "makan", "Makan")
			createAgentTransactionReview(t, ctx, f, "36500", 501)
			createAgentTransactionReview(t, ctx, f, "70000", 502)
			model := &capturingGateway{}
			_, err := sendText(t, ctx, f, NewProcessor(f.pool, model), "makan", 0)
			tg7Chk(err)
			tg7Require(len(model.requests) == 0 && countRows(t, ctx, f, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'text' LIKE '%Untuk yang mana%' AND (payload_json->>'chat_id')::bigint=$1`, f.chatID) == 1, "two matching cards must ask which one without the model (calls=%d)", len(model.requests))
			wantInteraction(t, ctx, f, interactionAmbiguousEvent, "")
		case "amount-answer-or-new":
			f := tg7Agent(t, "resolver-answer-or-new")
			createMerchantReview(t, ctx, f, "36500", 501)
			p := NewProcessor(f.pool, nil)
			sourceID, err := sendText(t, ctx, f, p, "kopi kenangan 26rb", 0)
			tg7Chk(err)
			tg7Require(countRows(t, ctx, f, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'text'=$1 AND (payload_json->>'chat_id')::bigint=$2 AND (payload_json->'reply_markup')::text LIKE '%interaction:answer%'`, answerOrNewQuestion, f.chatID) == 1, "the answer-or-new question with both buttons was not sent")
			model := &capturingGateway{}
			p = NewProcessor(f.pool, model)
			chooseInteraction(t, ctx, f, p, answerOrNewQuestion, callbackInteractionAnswer)
			tg7Chk(p.ProcessAgent(ctx, sourceID))
			requireBoundToCard(t, model)
			wantInteraction(t, ctx, f, interactionAnswered, "PLAIN")
		case "amount-new-note":
			f := tg7Agent(t, "resolver-new-note")
			createMerchantReview(t, ctx, f, "36500", 501)
			p := NewProcessor(f.pool, nil)
			sourceID, err := sendText(t, ctx, f, p, "kopi kenangan 26rb", 0)
			tg7Chk(err)
			model := &capturingGateway{}
			p = NewProcessor(f.pool, model)
			chooseInteraction(t, ctx, f, p, answerOrNewQuestion, callbackInteractionNew)
			tg7Chk(p.ProcessAgent(ctx, sourceID))
			tg7Require(len(model.requests) != 0 && !model.toolNames(0)["resolve_review"] && model.toolNames(0)["record_transaction"], "a new note must be ordinary chat: %v", model.requests)
			wantInteraction(t, ctx, f, interactionAnswered)
		case "exact-button-label":
			f := tg7Agent(t, "resolver-label")
			reviewID, transactionID := createMerchantReview(t, ctx, f, "36500", 501)
			model := &capturingGateway{}
			_, err := sendText(t, ctx, f, NewProcessor(f.pool, model), " abaikan ", 501)
			tg7Chk(err)
			var status string
			tg7Chk(f.pool.QueryRow(ctx, `SELECT status FROM transaction WHERE id=$1`, transactionID).Scan(&status))
			tg7Require(len(model.requests) == 0 && status == "VOIDED" && countRows(t, ctx, f, `SELECT count(*) FROM review_request WHERE id=$1 AND status='OPEN'`, reviewID) == 0, "typed Abaikan: model calls=%d transaction=%s", len(model.requests), status)
			wantInteraction(t, ctx, f, interactionAnswered, "LABEL_TEXT")
		case "repeated-input":
			f := tg7Agent(t, "resolver-repeated")
			model := &capturingGateway{}
			p := NewProcessor(f.pool, model)
			_, err := sendText(t, ctx, f, p, "Berapa total bulan ini", 0)
			tg7Chk(err)
			wantInteraction(t, ctx, f, interactionRepeated)
			if _, flagged := model.turnContext(t, 0)["repeated_question"]; flagged {
				tg7Failf("a first question must not carry the repeated flag")
			}
			_, err = sendText(t, ctx, f, p, "  berapa  TOTAL bulan ini ", 0)
			tg7Chk(err)
			wantInteraction(t, ctx, f, interactionRepeated, "")
			tg7Require(model.turnContext(t, 1)["repeated_question"] == true, "the repeated question must reach the model context")
		case "replay-salary-label":
			f := tg7Agent(t, "replay-salary-label")
			itemID, requestID := createPayslipCard(t, ctx, f, 61)
			_, err := sendText(t, ctx, f, NewProcessor(f.pool, payslipDateGateway{}), "Gaji utama", 0)
			tg7Chk(err)
			var state string
			tg7Chk(f.pool.QueryRow(ctx, `SELECT state FROM review_conversation WHERE review_request_id=$1`, requestID).Scan(&state))
			var choice string
			tg7Chk(f.pool.QueryRow(ctx, `SELECT COALESCE(decision->'knownFacts'->>'salary_classification','') FROM review_item WHERE id=$1`, itemID).Scan(&choice))
			tg7Require(state == "AWAITING_DATE" && choice != "", "typed salary label did not act as the tap: state=%s classification=%q", state, choice)
			wantInteraction(t, ctx, f, interactionAnswered, "LABEL_TEXT")
		case "replay-plain-yes":
			f := tg7Agent(t, "replay-plain-yes")
			var imageID, proposalID, itemID, requestID string
			stamp := tg7StampNow()
			tg7Chk(f.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, f.householdID, fmt.Sprintf("yes-image-%d", tg7StampNow()), []byte("yes")).Scan(&imageID))
			tg7Chk(f.pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,merchant_raw,confidence,proposal_status,metadata_json) VALUES($1,$2,'row-001','INCOME',NULL,'IDR','2026-10-03T12:00:00+07:00','Pengirim',0.9,'NEEDS_REVIEW','{"date_known":true,"row_index":0}'::jsonb) RETURNING id`, f.householdID, imageID).Scan(&proposalID))
			decision := `{"version":1,"reasonCode":"MISSING_AMOUNT","decisionClass":"EVIDENCE_GAP","knownFacts":{},"missingFacts":["amount","transfer_relationship"],"allowedActions":["CONFIRM_REVIEW","IGNORE"],"interactionMode":"SINGLE_FIELD"}`
			tg7Chk(f.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,proposal_id,source_event_id,review_type,status,decision) VALUES($1,$2,$3,'MISSING_AMOUNT','OPEN',$4::jsonb) RETURNING id`, f.householdID, proposalID, imageID, decision).Scan(&itemID))
			tg7Chk(f.pool.QueryRow(ctx, `INSERT INTO review_request(review_item_id,household_id,review_type,telegram_chat_id,status) VALUES($1,$2,'MISSING_AMOUNT',$3,'OPEN') RETURNING id`, itemID, f.householdID, f.chatID).Scan(&requestID))
			_, err := f.pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,71)`, requestID, f.chatID)
			tg7Chk(err)
			_, err = f.pool.Exec(ctx, `INSERT INTO review_conversation(review_request_id,state,context_json) VALUES($1,'AWAITING_CONFIRMATION','{"amount_idr":"150000"}'::jsonb)`, requestID)
			tg7Chk(err)
			model := &capturingGateway{}
			_, err = sendText(t, ctx, f, NewProcessor(f.pool, model), "ya", 0)
			tg7Chk(err)
			tg7Require(len(model.requests) == 0, "a plain yes beside a single confirmation card went to the model instead of the card")
			tg7Require(countRows(t, ctx, f, `SELECT count(*) FROM review_item WHERE id=$1 AND status='OPEN'`, itemID) == 1 && countRows(t, ctx, f, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND payload_json->>'text' LIKE '%dicatat sebagai apa%'`, f.chatID) == 1, "the card did not answer its own confirmation step")
			wantInteraction(t, ctx, f, interactionAnswered, "PLAIN")
			_ = stamp
		case "tap-and-card-delivery":
			f := tg7Agent(t, "resolver-tap-step")
			reviewID, _ := createMerchantReview(t, ctx, f, "36500", 501)
			p := NewProcessor(f.pool, nil)
			tg7Chk(p.BindReviewMessage(ctx, reviewID, f.chatID, 777, "Kartu baru"))
			tg7Require(countRows(t, ctx, f, `SELECT count(*) FROM product_telemetry_event WHERE household_id=$1 AND event_type='INTERACTION' AND action='STEP_SHOWN'`, f.householdID) == 1, "STEP_SHOWN rows must be 1")
			tap := func(data string) {
				raw, err := json.Marshal(callbackUpdate(f.chatID, 777, data))
				tg7Chk(err)
				var sourceID string
				tg7Chk(f.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_CALLBACK',$2,now(),$3,'RECEIVED') RETURNING id`, f.householdID, fmt.Sprintf("tap-%d-%s", tg7StampNow(), data), raw).Scan(&sourceID))
				_, err = f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, sourceID, string(raw))
				tg7Chk(err)
				tg7Chk(p.Process(ctx, sourceID))
			}
			tap("review:catpage:1")
			wantInteraction(t, ctx, f, interactionAnswered)
			tap("review:ignore")
			wantInteraction(t, ctx, f, interactionAnswered, "TAP")
		case "review-resolved-on-web":
			f := tg7Agent(t, "resolver-web")
			reviewID, _ := createMerchantReview(t, ctx, f, "36500", 501)
			p := NewProcessor(f.pool, nil)
			tg7Chk(p.BindReviewMessage(ctx, reviewID, f.chatID, 501, "Kartu"))
			resolve := func(applicationName string) {
				conn, err := f.pool.Acquire(ctx)
				tg7Chk(err)
				defer conn.Release()
				_, err = conn.Exec(ctx, `SELECT set_config('application_name',$1,false)`, applicationName)
				tg7Chk(err)
				defer conn.Exec(ctx, `SELECT set_config('application_name','',false)`)
				_, err = conn.Exec(ctx, `UPDATE review_item SET status='RESOLVED',resolved_at=now(),resolved_by_user_id=$2,resolution_action='IGNORE' WHERE id=(SELECT review_item_id FROM review_request WHERE id=$1)`, reviewID, f.userID)
				tg7Chk(err)
			}
			resolve("richmod-api")
			wantInteraction(t, ctx, f, "FINISHED_ON_WEB", "")
			otherReview, _ := createMerchantReview(t, ctx, f, "40000", 601)
			tg7Chk(p.BindReviewMessage(ctx, otherReview, f.chatID, 601, "Kartu"))
			reviewID = otherReview
			resolve("richmod-worker")
			wantInteraction(t, ctx, f, "FINISHED_ON_WEB", "")
		default:
			tg7Failf("unknown tg7 resolver case %q", name)
		}
	})
}
