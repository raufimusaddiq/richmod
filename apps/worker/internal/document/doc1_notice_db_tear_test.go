package document

import (
	"strings"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type doc1NoticeFixture struct {
	sourceID, documentID string
	chatID               int64
}

func doc1SeedNotice(app *doc1App, withChat bool, sourceType string) (*doc1NoticeFixture, error) {
	householdID, err := app.household("notice")
	if err != nil {
		return nil, err
	}
	f := &doc1NoticeFixture{}
	chatArg := any(nil)
	f.chatID = app.trial.Stamp % 9_000_000_000
	if withChat {
		chatArg = f.chatID
	}
	ext := app.unique("notice")
	var attachmentID string
	if err := app.pool.QueryRow(app.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_message_id,telegram_chat_id) VALUES($1,$2,$3,now(),$4,'PROCESSING',321,$5) RETURNING id`,
		householdID, sourceType, ext, []byte(ext), chatArg).Scan(&f.sourceID); err != nil {
		return nil, err
	}
	if err := app.pool.QueryRow(app.ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',3,1,1,$3) RETURNING id`, householdID, []byte(ext), "test/"+ext+".jpg").Scan(&attachmentID); err != nil {
		return nil, err
	}
	err = app.pool.QueryRow(app.ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status) VALUES($1,$2,$3,'RECEIVED') RETURNING id`, householdID, f.sourceID, attachmentID).Scan(&f.documentID)
	return f, err
}

func (f *doc1NoticeFixture) enqueue(app *doc1App, text string) error {
	tx, err := app.pool.Begin(app.ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(app.ctx)
	if err := enqueueEvidenceNotice(app.ctx, tx, f.sourceID, f.documentID, text); err != nil {
		return err
	}
	return tx.Commit(app.ctx)
}

func (f *doc1NoticeFixture) checkJobs(app *doc1App, name string, want int) error {
	var n int
	if err := app.pool.QueryRow(app.ctx, `SELECT count(*) FROM job WHERE payload_json->>'bind_document_id'=$1`, f.documentID).Scan(&n); err != nil {
		return err
	}
	return doc1Fail(name, n, want)
}

func doc1RunNoticeDBCase(app *doc1App, c string) error {
	switch c {
	case "TestEvidenceNoticeIsOnePerDocumentToTheUploadChatAsAReply":
		f, err := doc1SeedNotice(app, true, "TELEGRAM_IMAGE")
		if err != nil {
			return err
		}
		for i := 0; i < 3; i++ {
			if err := f.enqueue(app, receiptRecordedNotice("Mirota", "125000")); err != nil {
				return err
			}
		}
		var jobs, gotChat, replyTo int64
		var text, bind string
		if err := app.pool.QueryRow(app.ctx, `SELECT count(*) OVER(),(payload_json->>'chat_id')::bigint,(payload_json->>'reply_to_message_id')::bigint,payload_json->>'text',payload_json->>'bind_document_id'
			FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'bind_document_id'=$1`, f.documentID).Scan(&jobs, &gotChat, &replyTo, &text, &bind); err != nil {
			return err
		}
		if err := doc1Fail("jobs", jobs, int64(1)); err != nil {
			return err
		}
		if err := doc1Fail("chat", gotChat, f.chatID); err != nil {
			return err
		}
		if err := doc1Fail("reply_to", replyTo, int64(321)); err != nil {
			return err
		}
		if err := doc1Fail("bind", bind, f.documentID); err != nil {
			return err
		}
		return doc1True("text", strings.HasPrefix(text, "Struk Mirota Rp125.000"))
	case "TestEvidenceNoticeIsSkippedWithoutAnUploadChat":
		for name, c := range map[string]struct {
			withChat   bool
			sourceType string
		}{"telegram upload that recorded no chat": {false, "TELEGRAM_IMAGE"}, "non-Telegram evidence": {true, "BANK_EMAIL"}} {
			f, err := doc1SeedNotice(app, c.withChat, c.sourceType)
			if err != nil {
				return err
			}
			if err := f.enqueue(app, "x"); err != nil {
				return err
			}
			if err := f.checkJobs(app, "queued/"+name, 0); err != nil {
				return err
			}
		}
		return nil
	case "TestEvidenceNoticeRollsBackWithItsMutation":
		f, err := doc1SeedNotice(app, true, "TELEGRAM_IMAGE")
		if err != nil {
			return err
		}
		tx, err := app.pool.Begin(app.ctx)
		if err != nil {
			return err
		}
		if err := enqueueEvidenceNotice(app.ctx, tx, f.sourceID, f.documentID, "x"); err != nil {
			return err
		}
		if err := tx.Rollback(app.ctx); err != nil {
			return err
		}
		return f.checkJobs(app, "rolled_back_jobs", 0)
	case "TestEvidenceNoticeStaysOnePerDocumentAfterJobsArePruned":
		f, err := doc1SeedNotice(app, true, "TELEGRAM_IMAGE")
		if err != nil {
			return err
		}
		if err := f.enqueue(app, receiptRecordedNotice("Mirota", "125000")); err != nil {
			return err
		}
		if _, err := app.pool.Exec(app.ctx, `DELETE FROM job WHERE payload_json->>'bind_document_id'=$1`, f.documentID); err != nil {
			return err
		}
		if err := f.enqueue(app, receiptRecordedNotice("Mirota", "125000")); err != nil {
			return err
		}
		if err := f.checkJobs(app, "not_requeued", 0); err != nil {
			return err
		}
		var marked bool
		if err := app.pool.QueryRow(app.ctx, `SELECT evidence_notice_at IS NOT NULL FROM document WHERE id=$1`, f.documentID).Scan(&marked); err != nil {
			return err
		}
		return doc1True("marker", marked)
	case "TestEvidenceNoticeMarkerRollsBackWithItsMutation":
		f, err := doc1SeedNotice(app, true, "TELEGRAM_IMAGE")
		if err != nil {
			return err
		}
		tx, err := app.pool.Begin(app.ctx)
		if err != nil {
			return err
		}
		if err := enqueueEvidenceNotice(app.ctx, tx, f.sourceID, f.documentID, "x"); err != nil {
			return err
		}
		if err := tx.Rollback(app.ctx); err != nil {
			return err
		}
		var marked bool
		if err := app.pool.QueryRow(app.ctx, `SELECT evidence_notice_at IS NOT NULL FROM document WHERE id=$1`, f.documentID).Scan(&marked); err != nil {
			return err
		}
		return doc1True("marker_rolled_back", !marked)
	}
	return tearhost.Assert("unknown_notice_case", c)
}

func init() {
	RegisterTear(doc1CaseDef("doc1-notice-db", []string{
		"TestEvidenceNoticeIsOnePerDocumentToTheUploadChatAsAReply",
		"TestEvidenceNoticeIsSkippedWithoutAnUploadChat",
		"TestEvidenceNoticeRollsBackWithItsMutation",
		"TestEvidenceNoticeStaysOnePerDocumentAfterJobsArePruned",
		"TestEvidenceNoticeMarkerRollsBackWithItsMutation",
	}, 1, doc1RunNoticeDBCase))
}
