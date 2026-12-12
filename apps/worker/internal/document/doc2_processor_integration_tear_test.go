package document

import (
	"fmt"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	workerTelegram "github.com/raufimusaddiq/richmod/apps/worker/internal/telegram"
)

func init() {
	RegisterTear(doc2CaseDef("doc2-processor-integration", []string{
		"terminal-telegram-failure-is-infrastructure",
		"telegram-projection-idempotent",
	}, func(app *doc2App, c string) error {
		ctx := app.ctx
		switch c {
		case "terminal-telegram-failure-is-infrastructure":
			householdID, err := app.household("Document failure")
			if err != nil {
				return err
			}
			var sourceID, attachmentID, documentID string
			ext := app.unique("telegram:document-failure")
			if err := app.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_message_id) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSING',$4) RETURNING id`, householdID, ext, []byte(ext), app.trial.Stamp).Scan(&sourceID); err != nil {
				return err
			}
			if _, err := app.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,'{"message":{"chat":{"id":719809965}}}')`, sourceID); err != nil {
				return err
			}
			if err := app.pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',3,1,1,$3) RETURNING id`, householdID, []byte(app.unique("hash")), app.unique("test")+".jpg").Scan(&attachmentID); err != nil {
				return err
			}
			if err := app.pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status) VALUES($1,$2,$3,'RECEIVED') RETURNING id`, householdID, sourceID, attachmentID).Scan(&documentID); err != nil {
				return err
			}
			processor := &Processor{pool: app.pool}
			if err := processor.HandleTerminalFailure(ctx, documentID, fmt.Errorf("LLM gateway returned no native tool call")); err != nil {
				return err
			}
			if err := processor.HandleTerminalFailure(ctx, documentID, fmt.Errorf("duplicate terminal callback")); err != nil {
				return err
			}
			var documentStatus, sourceStatus string
			var reviews, replies, audits int
			if err := app.pool.QueryRow(ctx, `SELECT d.status,s.processing_status,(SELECT count(*) FROM review_item WHERE document_id=d.id AND status='OPEN'),(SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'reply_to_message_id'=$2),(SELECT count(*) FROM audit_log WHERE entity_id=s.id AND action='DOCUMENT_CLASSIFICATION_FAILED') FROM document d JOIN source_event s ON s.id=d.source_event_id WHERE d.id=$1`, documentID, fmt.Sprint(app.trial.Stamp)).Scan(&documentStatus, &sourceStatus, &reviews, &replies, &audits); err != nil {
				return err
			}
			if documentStatus != "FAILED" || sourceStatus != "FAILED" || reviews != 0 || replies != 0 || audits != 1 {
				return tearhost.Mismatch("terminal failure", "FAILED FAILED 0 0 1", []any{documentStatus, sourceStatus, reviews, replies, audits})
			}
			var failedSourceActions int
			if err := app.pool.QueryRow(ctx, `SELECT count(*) FROM integration_action WHERE household_id=$1 AND integration_type='SOURCE_PROCESSING' AND action_type='SOURCE_FAILED' AND dedupe_key=$2::text`, householdID, sourceID).Scan(&failedSourceActions); err != nil {
				return err
			}
			if failedSourceActions != 1 {
				return tearhost.Mismatch("one failed-source action", 1, failedSourceActions)
			}
			if err := processor.persistInvalidDocumentExtraction(ctx, documentID, sourceID, "RECEIPT", map[string]any{"total": "unknown"}, .2, "stub", fmt.Errorf("schema repair failed")); err != nil {
				return err
			}
			var invalidExtractions int
			if err := app.pool.QueryRow(ctx, `SELECT count(*) FROM document_extraction WHERE document_id=$1 AND NOT validated`, documentID).Scan(&invalidExtractions); err != nil {
				return err
			}
			if err := app.pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE document_id=$1`, documentID).Scan(&reviews); err != nil || invalidExtractions != 1 || reviews != 0 {
				return tearhost.Mismatch("schema repair failure retains extraction", "1 extraction 0 reviews", []any{invalidExtractions, reviews})
			}
			return nil
		case "telegram-projection-idempotent":
			householdID, err := app.household("Wealth prompt")
			if err != nil {
				return err
			}
			var sourceID string
			ext := app.unique("telegram:wealth-prompt")
			if err := app.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_message_id) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW',117) RETURNING id`, householdID, ext, []byte(ext)).Scan(&sourceID); err != nil {
				return err
			}
			if _, err := app.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,'{"message":{"chat":{"id":719809965}}}')`, sourceID); err != nil {
				return err
			}
			var itemID string
			if err := app.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','PENDING_SEND','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"],"decisionClass":"EVIDENCE_GAP"}'::jsonb) RETURNING id`, householdID, sourceID).Scan(&itemID); err != nil {
				return err
			}
			projectOnce := func() error {
				tx, txErr := app.pool.Begin(ctx)
				if txErr != nil {
					return txErr
				}
				defer tx.Rollback(ctx)
				if txErr = workerTelegram.ProjectReviewItem(ctx, tx, householdID, itemID, 117, "", 719809965); txErr != nil {
					return txErr
				}
				return tx.Commit(ctx)
			}
			for attempt := 0; attempt < 2; attempt++ {
				if err := projectOnce(); err != nil {
					return err
				}
			}
			var conversations int
			if err := app.pool.QueryRow(ctx, `SELECT count(*) FROM review_conversation c JOIN review_request r ON r.id=c.review_request_id JOIN review_item ri ON ri.id=r.review_item_id WHERE ri.id=$1`, itemID).Scan(&conversations); err != nil {
				return err
			}
			return doc2Eq("one conversation", conversations, 1)
		}
		return nil
	}))
}
