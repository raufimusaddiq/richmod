package document

import (
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

var doc1TerminalCases = []string{
	"TestTerminalDownstreamFailureFailsDocumentAndSource",
	"TestTerminalDownstreamFailureKeepsAFinishedDocument",
	"TestTerminalDownstreamFailureIgnoresResolvedReviewHistory",
}

func doc1RunTerminalCase(app *doc1App, c string) error {
	ctx := app.ctx
	f, err := app.seedScreenshot("Terminal downstream " + c)
	if err != nil {
		return err
	}
	run := func() error {
		tx, err := app.pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		if err := (&Processor{pool: app.pool}).TerminalDownstreamFailureTx(ctx, tx, f.documentID); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	switch c {
	case "TestTerminalDownstreamFailureFailsDocumentAndSource":
		if err := f.exec(`UPDATE document SET status='CLASSIFIED' WHERE id=$1`, f.documentID); err != nil {
			return err
		}
		if err := f.exec(`UPDATE source_event SET processing_status='PROCESSED' WHERE id=$1`, f.sourceID); err != nil {
			return err
		}
		if err := run(); err != nil {
			return err
		}
		if err := run(); err != nil {
			return err
		}
		var document, source string
		var actions int
		if err := app.pool.QueryRow(ctx, `SELECT d.status,s.processing_status,(SELECT count(*) FROM integration_action WHERE household_id=d.household_id AND dedupe_key=s.id::text) FROM document d JOIN source_event s ON s.id=d.source_event_id WHERE d.id=$1`, f.documentID).Scan(&document, &source, &actions); err != nil {
			return err
		}
		if err := doc1Fail("document", document, "FAILED"); err != nil {
			return err
		}
		if err := doc1Fail("source", source, "FAILED"); err != nil {
			return err
		}
		return doc1Fail("actions_deduped", actions, 1)
	case "TestTerminalDownstreamFailureKeepsAFinishedDocument":
		if err := f.exec(`UPDATE document SET status='EXTRACTED' WHERE id=$1`, f.documentID); err != nil {
			return err
		}
		if err := f.exec(`UPDATE source_event SET processing_status='PROCESSED' WHERE id=$1`, f.sourceID); err != nil {
			return err
		}
		if err := run(); err != nil {
			return err
		}
		var document, source string
		if err := app.pool.QueryRow(ctx, `SELECT d.status,s.processing_status FROM document d JOIN source_event s ON s.id=d.source_event_id WHERE d.id=$1`, f.documentID).Scan(&document, &source); err != nil {
			return err
		}
		if err := doc1Fail("finished_document", document, "EXTRACTED"); err != nil {
			return err
		}
		return doc1Fail("finished_source", source, "PROCESSED")
	case "TestTerminalDownstreamFailureIgnoresResolvedReviewHistory":
		if err := f.exec(`UPDATE document SET status='CLASSIFIED' WHERE id=$1`, f.documentID); err != nil {
			return err
		}
		if err := f.exec(`UPDATE source_event SET processing_status='PROCESSED' WHERE id=$1`, f.sourceID); err != nil {
			return err
		}
		preset, ok := reviewdec.Preset("DOCUMENT_EXTRACTION_LOW_CONFIDENCE", "document", f.documentID)
		if !ok {
			return tearhost.Assert("missing_preset", "DOCUMENT_EXTRACTION_LOW_CONFIDENCE")
		}
		encoded, err := preset.JSON()
		if err != nil {
			return err
		}
		if err := f.exec(`INSERT INTO review_item(household_id,source_event_id,document_id,review_type,status,resolved_at,resolution_action,decision) VALUES($1,$2,$3,'DOCUMENT_EXTRACTION_LOW_CONFIDENCE','RESOLVED',now(),'REPROCESS_DOCUMENT',$4::jsonb)`, f.householdID, f.sourceID, f.documentID, string(encoded)); err != nil {
			return err
		}
		if err := run(); err != nil {
			return err
		}
		var source string
		if err := app.pool.QueryRow(ctx, `SELECT processing_status FROM source_event WHERE id=$1`, f.sourceID).Scan(&source); err != nil {
			return err
		}
		return doc1Fail("history_not_hiding", source, "FAILED")
	}
	return tearhost.Assert("unknown_terminal_case", c)
}

func init() {
	RegisterTear(doc1CaseDef("doc1-terminal", doc1TerminalCases, 1, doc1RunTerminalCase))
}
