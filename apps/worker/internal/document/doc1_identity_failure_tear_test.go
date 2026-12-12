package document

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/blob"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type doc1IdentityGateway struct {
	extraction    screenshotExtraction
	repairPrompts []string
	extractions   int
	classifyAs    string
}

func (g *doc1IdentityGateway) NativeToolCall(_ context.Context, _ string, prompt string, _ any, tools []gateway.ToolDefinition, _ ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	switch tools[0].Name {
	case "extract_transaction_screenshot":
		g.extractions++
		args, err := json.Marshal(g.extraction)
		return gateway.ToolCall{Name: "extract_transaction_screenshot", Arguments: args}, gateway.Metadata{Model: "synthetic"}, err
	case "classify_financial_document":
		args, err := json.Marshal(map[string]any{"document_type": g.classifyAs, "confidence": .98, "reason": "synthetic"})
		return gateway.ToolCall{Name: "classify_financial_document", Arguments: args}, gateway.Metadata{Model: "synthetic"}, err
	case "repair_transaction_fields":
		g.repairPrompts = append(g.repairPrompts, prompt)
		return gateway.ToolCall{}, gateway.Metadata{}, fmt.Errorf("repair unavailable")
	}
	return gateway.ToolCall{}, gateway.Metadata{}, fmt.Errorf("unexpected tool %s", tools[0].Name)
}

func doc1RunTypedScreenshot(app *doc1App, label, documentType string, extraction screenshotExtraction) (*doc1Fixture, *doc1IdentityGateway, *Processor, error) {
	f, err := app.seedScreenshot(label)
	if err != nil {
		return nil, nil, nil, err
	}
	ctx := app.ctx
	if err := f.exec(`UPDATE document SET document_type=$2 WHERE id=$1`, f.documentID, documentType); err != nil {
		return nil, nil, nil, err
	}
	dir, err := os.MkdirTemp("", "doc1-identity")
	if err != nil {
		return nil, nil, nil, err
	}
	storage, err := blob.NewLocal(dir)
	if err != nil {
		return nil, nil, nil, err
	}
	var ref string
	if err := app.pool.QueryRow(ctx, `SELECT a.storage_ref FROM document d JOIN attachment a ON a.id=d.attachment_id WHERE d.id=$1`, f.documentID).Scan(&ref); err != nil {
		return nil, nil, nil, err
	}
	if err := storage.Put(ctx, ref, []byte("synthetic screenshot page"), "image/jpeg"); err != nil {
		return nil, nil, nil, err
	}
	gw := &doc1IdentityGateway{extraction: extraction, classifyAs: documentType}
	p := &Processor{pool: app.pool, gateway: gw, storage: storage}
	if err := p.ProcessScreenshot(ctx, f.documentID); err != nil {
		return nil, nil, nil, err
	}
	return f, gw, p, nil
}

type doc1PaidInvoiceRepairGateway struct {
	repairs int
}

func (g *doc1PaidInvoiceRepairGateway) NativeToolCall(_ context.Context, _ string, _ string, _ any, tools []gateway.ToolDefinition, _ ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	switch tools[0].Name {
	case "extract_transaction_screenshot":
		args, err := json.Marshal(screenshotExtraction{Confidence: .97, PaymentStatus: "UNPAID"})
		return gateway.ToolCall{Name: tools[0].Name, Arguments: args}, gateway.Metadata{Model: "synthetic"}, err
	case "repair_transaction_fields":
		g.repairs++
		at := time.Now().In(jakarta()).Add(-time.Hour).Format(time.RFC3339)
		args, err := json.Marshal(map[string]any{
			"payment_status": "PAID",
			"transactions":   []screenshotRow{{Amount: ptr("150000"), Currency: "IDR", Direction: "OUT", Merchant: "PLN", TransactionAt: &at, Confidence: .97, CategoryConfidence: .9}},
		})
		return gateway.ToolCall{Name: tools[0].Name, Arguments: args}, gateway.Metadata{Model: "synthetic"}, err
	}
	return gateway.ToolCall{}, gateway.Metadata{}, fmt.Errorf("unexpected tool %s", tools[0].Name)
}

func doc1RunIdentityFailureCase(app *doc1App, c string) error {
	ctx := app.ctx
	switch c {
	case "TestIncidentDuplicateReferenceNumbersStillRecordThePayment":
		at := time.Now().In(jakarta()).Add(-time.Hour).Format(time.RFC3339)
		f, gw, _, err := doc1RunTypedScreenshot(app, "Identity duplicate kinds", "EWALLET_SCREENSHOT", screenshotExtraction{Confidence: .99, Transactions: []screenshotRow{incidentRow(at)}})
		if err != nil {
			return err
		}
		if err := doc1Fail("no_repair_spent", len(gw.repairPrompts), 0); err != nil {
			return err
		}
		var document, source, amount string
		var proposals, reviews int
		var identifiers string
		if err := app.pool.QueryRow(ctx, `SELECT d.status,s.processing_status,(SELECT count(*) FROM transaction_proposal WHERE source_event_id=s.id),(SELECT count(*) FROM review_item WHERE household_id=s.household_id AND source_event_id=s.id),
			COALESCE((SELECT amount::text FROM transaction_proposal WHERE source_event_id=s.id LIMIT 1),''),COALESCE((SELECT metadata_json->'transaction_identifiers'::text FROM transaction_proposal WHERE source_event_id=s.id LIMIT 1)::text,'')
			FROM document d JOIN source_event s ON s.id=d.source_event_id WHERE d.id=$1`, f.documentID).Scan(&document, &source, &proposals, &reviews, &amount, &identifiers); err != nil {
			return err
		}
		if err := doc1True("not_failed", document != "FAILED" && source != "FAILED"); err != nil {
			return err
		}
		if err := doc1Fail("one_proposal", proposals, 1); err != nil {
			return err
		}
		if err := doc1Fail("amount", amount, "72001"); err != nil {
			return err
		}
		if err := doc1Fail("reference_kept_once", strings.Count(identifiers, `"REFERENCE_NUMBER"`), 1); err != nil {
			return err
		}
		if err := doc1True("first_reference", strings.Contains(identifiers, "631703300775")); err != nil {
			return err
		}
		if err := doc1True("second_reference_dropped", !strings.Contains(identifiers, "1u4lajs36358")); err != nil {
			return err
		}
		var audits int
		var rows, values string
		if err := app.pool.QueryRow(ctx, `SELECT count(*),COALESCE(max((after_json->'rows')::text),''),COALESCE(max(after_json::text),'') FROM audit_log WHERE household_id=$1 AND action='NORMALIZE_SCREENSHOT_IDENTIFIERS' AND entity_id=$2 AND after_json->>'document_id'=$3`, f.householdID, f.sourceID, f.documentID).Scan(&audits, &rows, &values); err != nil {
			return err
		}
		if err := doc1Fail("audited_once", audits, 1); err != nil {
			return err
		}
		if err := doc1True("audit_rows", strings.Contains(rows, "REFERENCE_NUMBER")); err != nil {
			return err
		}
		return doc1True("audit_no_values", !strings.Contains(values, "631703300775") && !strings.Contains(values, "1u4lajs36358"))
	case "TestUnrecoverableScreenshotIdentityOpensAReview":
		at := time.Now().In(jakarta()).Add(-time.Hour).Format(time.RFC3339)
		row := incidentRow(at)
		row.TransactionIdentifiers = []screenshotIdentifier{{"ACCOUNT_NUMBER", "123456"}, {"REFERENCE_NUMBER", "a"}, {"REFERENCE_NUMBER", "b"}}
		f, gw, p, err := doc1RunTypedScreenshot(app, "Identity unrecoverable", "EWALLET_SCREENSHOT", screenshotExtraction{Confidence: .99, Transactions: []screenshotRow{row}})
		if err != nil {
			return err
		}
		if err := doc1Fail("one_repair", len(gw.repairPrompts), 1); err != nil {
			return err
		}
		if err := doc1True("repair_names_kind_rule", strings.Contains(gw.repairPrompts[0], "identifier kind must be")); err != nil {
			return err
		}
		if err := doc1True("repair_names_duplicate", strings.Contains(gw.repairPrompts[0], "duplicate identifier kind REFERENCE_NUMBER")); err != nil {
			return err
		}
		check := func() (reviewID string, err error) {
			var document, source string
			var proposals, transactions, items int
			var reason, kind string
			var actions []byte
			if err := app.pool.QueryRow(ctx, `SELECT d.status,s.processing_status,(SELECT count(*) FROM transaction_proposal WHERE source_event_id=s.id),(SELECT count(*) FROM transaction WHERE household_id=s.household_id),
				(SELECT count(*) FROM review_item WHERE household_id=s.household_id AND document_id=d.id),
				(SELECT after_json->>'reason' FROM audit_log WHERE entity_id=s.id AND action='REJECT_DOCUMENT_EXTRACTION' ORDER BY created_at DESC LIMIT 1)
				FROM document d JOIN source_event s ON s.id=d.source_event_id WHERE d.id=$1`, f.documentID).Scan(&document, &source, &proposals, &transactions, &items, &reason); err != nil {
				return "", err
			}
			if err := doc1Fail("document", document, "FAILED"); err != nil {
				return "", err
			}
			if err := doc1Fail("source", source, "NEEDS_REVIEW"); err != nil {
				return "", err
			}
			if err := doc1Fail("proposals", proposals, 0); err != nil {
				return "", err
			}
			if err := doc1Fail("transactions", transactions, 0); err != nil {
				return "", err
			}
			if err := doc1Fail("review_items", items, 1); err != nil {
				return "", err
			}
			if err := doc1True("reason_identity", strings.Contains(reason, "INVALID_TRANSACTION_IDENTITY")); err != nil {
				return "", err
			}
			if err := doc1True("reason_repair", strings.Contains(reason, "REPAIR_FAILED")); err != nil {
				return "", err
			}
			if err := app.pool.QueryRow(ctx, `SELECT id,review_type,status,decision->'allowedActions' FROM review_item WHERE household_id=$1 AND document_id=$2`, f.householdID, f.documentID).Scan(&reviewID, &kind, &document, &actions); err != nil {
				return "", err
			}
			if err := doc1Fail("review_kind", kind, "DOCUMENT_EXTRACTION_LOW_CONFIDENCE"); err != nil {
				return "", err
			}
			if err := doc1Fail("review_status", document, "OPEN"); err != nil {
				return "", err
			}
			if err := doc1True("review_reprocess", strings.Contains(string(actions), "REPROCESS_DOCUMENT")); err != nil {
				return "", err
			}
			return reviewID, doc1True("review_ignore", strings.Contains(string(actions), "IGNORE"))
		}
		reviewID, err := check()
		if err != nil {
			return err
		}
		if err := p.ProcessScreenshot(ctx, f.documentID); err != nil {
			return err
		}
		again, err := check()
		if err != nil {
			return err
		}
		if err := doc1Fail("no_second_review", again, reviewID); err != nil {
			return err
		}
		tx, err := app.pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		var userID string
		if err := tx.QueryRow(ctx, `SELECT user_id FROM household_member WHERE household_id=$1 LIMIT 1`, f.householdID).Scan(&userID); err != nil {
			return err
		}
		_, err = reviewdomain.ResolveDocumentReview(ctx, tx, reviewdomain.DocumentReviewCommand{HouseholdID: f.householdID, UserID: userID, ReviewItemID: reviewID, DocumentID: f.documentID, ActorType: "USER", Action: "IGNORE"})
		return err
	case "TestUnpaidInvoiceOpensNoReview":
		f, _, _, err := doc1RunTypedScreenshot(app, "Unpaid invoice", "BILL_OR_INVOICE", screenshotExtraction{Confidence: .97, PaymentStatus: "UNPAID", Transactions: []screenshotRow{}})
		if err != nil {
			return err
		}
		var document, source string
		var reviews, proposals int
		var validated bool
		if err := app.pool.QueryRow(ctx, `SELECT d.status,s.processing_status,(SELECT count(*) FROM review_item WHERE household_id=s.household_id AND (document_id=d.id OR source_event_id=s.id)),
			(SELECT count(*) FROM transaction_proposal WHERE source_event_id=s.id),(SELECT validated FROM document_extraction WHERE document_id=d.id AND stage='TRANSACTION_SCREENSHOT')
			FROM document d JOIN source_event s ON s.id=d.source_event_id WHERE d.id=$1`, f.documentID).Scan(&document, &source, &reviews, &proposals, &validated); err != nil {
			return err
		}
		if err := doc1Fail("unpaid_document", document, "FAILED"); err != nil {
			return err
		}
		if err := doc1Fail("unpaid_source", source, "FAILED"); err != nil {
			return err
		}
		if err := doc1Fail("unpaid_reviews", reviews, 0); err != nil {
			return err
		}
		if err := doc1Fail("unpaid_proposals", proposals, 0); err != nil {
			return err
		}
		return doc1True("unpaid_not_validated", !validated)
	case "TestUnpaidInvoiceCannotBeRepairedIntoAPaidExpense":
		f, err := app.seedScreenshot("Unpaid invoice repair")
		if err != nil {
			return err
		}
		if err := f.exec(`UPDATE document SET document_type='BILL_OR_INVOICE' WHERE id=$1`, f.documentID); err != nil {
			return err
		}
		dir, err := os.MkdirTemp("", "doc1-unpaid")
		if err != nil {
			return err
		}
		storage, err := blob.NewLocal(dir)
		if err != nil {
			return err
		}
		var ref string
		if err := app.pool.QueryRow(ctx, `SELECT a.storage_ref FROM document d JOIN attachment a ON a.id=d.attachment_id WHERE d.id=$1`, f.documentID).Scan(&ref); err != nil {
			return err
		}
		if err := storage.Put(ctx, ref, []byte("synthetic invoice page"), "image/jpeg"); err != nil {
			return err
		}
		gw := &doc1PaidInvoiceRepairGateway{}
		if err := (&Processor{pool: app.pool, gateway: gw, storage: storage}).ProcessScreenshot(ctx, f.documentID); err != nil {
			return err
		}
		var document, source string
		var proposals, transactions, reviews int
		if err := app.pool.QueryRow(ctx, `SELECT d.status,s.processing_status,(SELECT count(*) FROM transaction_proposal WHERE source_event_id=s.id),(SELECT count(*) FROM transaction WHERE household_id=s.household_id),(SELECT count(*) FROM review_item WHERE household_id=s.household_id AND (document_id=d.id OR source_event_id=s.id))
			FROM document d JOIN source_event s ON s.id=d.source_event_id WHERE d.id=$1`, f.documentID).Scan(&document, &source, &proposals, &transactions, &reviews); err != nil {
			return err
		}
		if err := doc1Fail("no_repair_reached", gw.repairs, 0); err != nil {
			return err
		}
		if err := doc1Fail("repair_document", document, "FAILED"); err != nil {
			return err
		}
		if err := doc1Fail("repair_source", source, "FAILED"); err != nil {
			return err
		}
		if err := doc1Fail("repair_proposals", proposals, 0); err != nil {
			return err
		}
		if err := doc1Fail("repair_transactions", transactions, 0); err != nil {
			return err
		}
		return doc1Fail("repair_reviews", reviews, 0)
	case "TestReprocessFromScreenshotReviewRerunsTheDocument":
		at := time.Now().In(jakarta()).Add(-time.Hour).Format(time.RFC3339)
		bad := incidentRow(at)
		bad.TransactionIdentifiers = []screenshotIdentifier{{"ACCOUNT_NUMBER", "123456"}}
		f, gw, p, err := doc1RunTypedScreenshot(app, "Identity reprocess", "EWALLET_SCREENSHOT", screenshotExtraction{Confidence: .99, Transactions: []screenshotRow{bad}})
		if err != nil {
			return err
		}
		var reviewID, userID string
		if err := app.pool.QueryRow(ctx, `SELECT id FROM review_item WHERE household_id=$1 AND document_id=$2 AND status='OPEN'`, f.householdID, f.documentID).Scan(&reviewID); err != nil {
			return err
		}
		if err := app.pool.QueryRow(ctx, `SELECT user_id FROM household_member WHERE household_id=$1 LIMIT 1`, f.householdID).Scan(&userID); err != nil {
			return err
		}
		tx, err := app.pool.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := reviewdomain.ResolveDocumentReview(ctx, tx, reviewdomain.DocumentReviewCommand{HouseholdID: f.householdID, UserID: userID, ReviewItemID: reviewID, DocumentID: f.documentID, ActorType: "USER", Action: "REPROCESS_DOCUMENT"}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO job(type,payload_json) SELECT 'PROCESS_DOCUMENT',jsonb_build_object('document_id',$1::uuid) WHERE NOT EXISTS(SELECT 1 FROM job WHERE type='PROCESS_DOCUMENT' AND payload_json->>'document_id'=$1::text AND status IN ('PENDING','RUNNING'))`, f.documentID); err != nil {
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		gw.extraction = screenshotExtraction{Confidence: .99, Transactions: []screenshotRow{incidentRow(at)}}
		extractionsBefore := gw.extractions
		if err := p.Process(ctx, f.documentID); err != nil {
			return err
		}
		var document, source string
		var jobs int
		if err := app.pool.QueryRow(ctx, `SELECT d.status,s.processing_status,(SELECT count(*) FROM job WHERE type='PROCESS_TRANSACTION_SCREENSHOT' AND payload_json->>'document_id'=d.id::text) FROM document d JOIN source_event s ON s.id=d.source_event_id WHERE d.id=$1`, f.documentID).Scan(&document, &source, &jobs); err != nil {
			return err
		}
		if err := doc1Fail("reprocess_document", document, "CLASSIFIED"); err != nil {
			return err
		}
		if err := doc1Fail("reprocess_source", source, "PROCESSED"); err != nil {
			return err
		}
		if err := doc1Fail("reprocess_jobs", jobs, 1); err != nil {
			return err
		}
		if err := p.ProcessScreenshot(ctx, f.documentID); err != nil {
			return err
		}
		if err := doc1Fail("reextracted", gw.extractions, extractionsBefore+1); err != nil {
			return err
		}
		var amount, resolution, reviewStatus string
		var proposals, openReviews int
		var validated bool
		if err := app.pool.QueryRow(ctx, `SELECT d.status,s.processing_status,(SELECT count(*) FROM transaction_proposal WHERE source_event_id=s.id),COALESCE((SELECT amount::text FROM transaction_proposal WHERE source_event_id=s.id LIMIT 1),''),
			(SELECT count(*) FROM review_item ri WHERE ri.household_id=s.household_id AND ri.status IN ('OPEN','PENDING_SEND') AND (ri.document_id=d.id OR ri.source_event_id=s.id OR ri.proposal_id IN (SELECT id FROM transaction_proposal WHERE source_event_id=s.id) OR ri.transaction_id IN (SELECT transaction_id FROM transaction_evidence WHERE source_event_id=s.id))),
			(SELECT status FROM review_item WHERE id=$2),(SELECT COALESCE(resolution_action,'') FROM review_item WHERE id=$2),
			(SELECT validated FROM document_extraction WHERE document_id=d.id AND stage='TRANSACTION_SCREENSHOT')
			FROM document d JOIN source_event s ON s.id=d.source_event_id WHERE d.id=$1`, f.documentID, reviewID).Scan(&document, &source, &proposals, &amount, &openReviews, &reviewStatus, &resolution, &validated); err != nil {
			return err
		}
		if err := doc1True("after_not_failed", document != "FAILED" && source != "FAILED"); err != nil {
			return err
		}
		if err := doc1True("after_review_or_open", source != "NEEDS_REVIEW" || openReviews != 0); err != nil {
			return err
		}
		if err := doc1Fail("after_proposals", proposals, 1); err != nil {
			return err
		}
		if err := doc1Fail("after_amount", amount, "72001"); err != nil {
			return err
		}
		if err := doc1Fail("review_status", reviewStatus, "RESOLVED"); err != nil {
			return err
		}
		if err := doc1Fail("review_resolution", resolution, "REPROCESS_DOCUMENT"); err != nil {
			return err
		}
		return doc1True("validated_extraction", validated)
	}
	return tearhost.Assert("unknown_identity_failure_case", c)
}

func init() {
	RegisterTear(doc1CaseDef("doc1-identity-failure", []string{
		"TestIncidentDuplicateReferenceNumbersStillRecordThePayment",
		"TestUnrecoverableScreenshotIdentityOpensAReview",
		"TestUnpaidInvoiceOpensNoReview",
		"TestUnpaidInvoiceCannotBeRepairedIntoAPaidExpense",
		"TestReprocessFromScreenshotReviewRerunsTheDocument",
	}, 1, doc1RunIdentityFailureCase))
}
