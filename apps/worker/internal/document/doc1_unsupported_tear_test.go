package document

import (
	"encoding/json"
	"os"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/blob"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

func doc1RunUnsupportedCase(app *doc1App, c string) error {
	if c != "TestAuditF11UnsupportedFinancialEvidenceDoesNotPromiseReview" {
		return tearhost.Assert("unknown_unsupported_case", c)
	}
	ctx := app.ctx
	f, err := app.seedScreenshot("Synthetic unsupported evidence")
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "doc1-unsupported")
	if err != nil {
		return err
	}
	storage, err := blob.NewLocal(dir)
	if err != nil {
		return err
	}
	ref := "synthetic/" + f.documentID + "/document.jpg"
	if err := storage.Put(ctx, ref, []byte("synthetic document"), "image/jpeg"); err != nil {
		return err
	}
	if err := f.exec(`UPDATE attachment SET storage_ref=$2 WHERE id=(SELECT attachment_id FROM document WHERE id=$1)`, f.documentID, ref); err != nil {
		return err
	}
	gw := &classificationGateway{call: gateway.ToolCall{Name: "classify_financial_document", Arguments: json.RawMessage(`{"document_type":"OTHER_FINANCIAL_DOCUMENT","confidence":1,"reason":"no supported extraction"}`)}}
	if err := (&Processor{pool: app.pool, storage: storage, gateway: gw}).Process(ctx, f.documentID); err != nil {
		return err
	}
	var document, source string
	var reviews int
	if err := app.pool.QueryRow(ctx, `SELECT d.status,s.processing_status,(SELECT count(*) FROM review_item WHERE household_id=d.household_id) FROM document d JOIN source_event s ON s.id=d.source_event_id WHERE d.id=$1`, f.documentID).Scan(&document, &source, &reviews); err != nil {
		return err
	}
	if err := doc1Fail("document", document, "EXTRACTED"); err != nil {
		return err
	}
	if err := doc1Fail("source", source, "PROCESSED"); err != nil {
		return err
	}
	return doc1Fail("no_unactionable_review", reviews, 0)
}

func init() {
	RegisterTear(doc1CaseDef("doc1-unsupported", []string{"TestAuditF11UnsupportedFinancialEvidenceDoesNotPromiseReview"}, 1, doc1RunUnsupportedCase))
}
