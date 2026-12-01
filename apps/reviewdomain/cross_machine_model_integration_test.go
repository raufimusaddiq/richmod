package reviewdomain

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type cmWorld struct {
	tx, item, req, conv, src, merge, sal, card byte
}

func (w cmWorld) String() string {
	return string([]byte{w.tx, w.item, w.req, w.conv, w.src, w.merge, w.sal, w.card})
}

func parseCmWorld(t *testing.T, raw string) cmWorld {
	t.Helper()
	raw = strings.TrimSpace(raw)
	if len(raw) != 8 {
		t.Fatalf("world %q is %d chars, want 8", raw, len(raw))
	}
	return cmWorld{raw[0], raw[1], raw[2], raw[3], raw[4], raw[5], raw[6], raw[7]}
}

type cmFixture struct {
	t         *testing.T
	ctx       context.Context
	pool      *pgxpool.Pool
	household string
	user      string
	tx        string
	source    string
	item      string
	request   string
	recipient string
	mergeID   string
	chat      int64
	stamp     int64
}

func newCmFixture(t *testing.T) *cmFixture {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	f := &cmFixture{t: t, ctx: ctx, pool: pool, stamp: testsupport.UniqueStamp()}
	f.must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("bend cross machine %d", f.stamp)).Scan(&f.household))
	f.must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("bend-cross-%d@example.test", f.stamp)).Scan(&f.user))
	_, err = pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, f.household, f.user)
	f.must(err)
	f.chat = 9000000000 + f.stamp%1000000
	return f
}

func (f *cmFixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *cmFixture) exec(sql string, args ...any) {
	f.t.Helper()
	_, err := f.pool.Exec(f.ctx, sql, args...)
	f.must(err)
}

func (f *cmFixture) inTx(run func(pgx.Tx) error) {
	f.t.Helper()
	tx, err := f.pool.Begin(f.ctx)
	f.must(err)
	defer tx.Rollback(f.ctx)
	if err := run(tx); err != nil {
		f.t.Fatal(err)
	}
	f.must(tx.Commit(f.ctx))
}

func (f *cmFixture) materialise(w cmWorld) {
	f.t.Helper()
	sourceStatus := map[byte]string{'R': "RECEIVED", 'D': "PROCESSED", 'V': "NEEDS_REVIEW", 'F': "FAILED", 'I': "IGNORED"}[w.src]
	txStatus := map[byte]string{'R': "NEEDS_REVIEW", 'C': "CONFIRMED", 'V': "VOIDED"}[w.tx]
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,$4) RETURNING id`, f.household, fmt.Sprintf("cross-%d", f.stamp), []byte(fmt.Sprintf("cross-%d", f.stamp)), sourceStatus).Scan(&f.source))
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at,voided_at) VALUES($1,'INCOME',$2,10000,'IDR',now(),CASE WHEN $2='CONFIRMED' THEN now() END,CASE WHEN $2='VOIDED' THEN now() END) RETURNING id`, f.household, txStatus).Scan(&f.tx))
	f.exec(`INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TELEGRAM_REVIEW_REPLY')`, f.tx, f.source)
	if w.merge != '-' {
		var partnerStatus string
		if w.merge == 's' {
			partnerStatus = "CONFIRMED"
		} else {
			partnerStatus = "VOIDED"
		}
		var partner string
		f.must(f.pool.QueryRow(f.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at,voided_at) VALUES($1,'INCOME',$2,10000,'IDR',now(),CASE WHEN $2='CONFIRMED' THEN now() END,CASE WHEN $2='VOIDED' THEN now() END) RETURNING id`, f.household, partnerStatus).Scan(&partner))
		if w.merge == 's' {
			f.must(f.pool.QueryRow(f.ctx, `INSERT INTO reconciliation_merge(household_id,source_transaction_id,target_transaction_id,status,created_by_user_id) VALUES($1,$2,$3,'ACTIVE',$4) RETURNING id`, f.household, f.tx, partner, f.user).Scan(&f.mergeID))
		} else {
			f.must(f.pool.QueryRow(f.ctx, `INSERT INTO reconciliation_merge(household_id,source_transaction_id,target_transaction_id,status,created_by_user_id) VALUES($1,$2,$3,'ACTIVE',$4) RETURNING id`, f.household, partner, f.tx, f.user).Scan(&f.mergeID))
		}
	}
	if w.sal != '-' {
		var salarySource string
		f.must(f.pool.QueryRow(f.ctx, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Fixture employer','fixture employer',true) ON CONFLICT (household_id,normalized_employer) WHERE active DO UPDATE SET updated_at=now() RETURNING id`, f.household, f.user).Scan(&salarySource))
		salStatus := map[byte]string{'c': "CONFIRMED", 'v': "VOIDED"}[w.sal]
		f.exec(`INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,currency,transaction_id,status,source_event_id) VALUES($1,$2,to_date('2026-05','YYYY-MM'),current_date,10000,'IDR',$3,$4,$5)`, salarySource, f.household, f.tx, salStatus, f.source)
	}
	if w.item != '-' {
		itemStatus := map[byte]string{'L': "OPEN", 'r': "RESOLVED", 'x': "CANCELLED", 'e': "EXPIRED"}[w.item]
		resolved := itemStatus == "RESOLVED"
		action := ""
		if resolved {
			action = "CONFIRM_REVIEW"
		}
		f.must(f.pool.QueryRow(f.ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,resolved_at,resolution_action,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY',$3,CASE WHEN $3='RESOLVED' THEN now() END,NULLIF($4,''),'{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, f.household, f.tx, itemStatus, action).Scan(&f.item))
	}
	if w.req != '-' && f.item != "" {
		reqStatus := map[byte]string{'L': "OPEN", 'r': "RESOLVED", 'x': "CANCELLED", 'e': "EXPIRED"}[w.req]
		f.must(f.pool.QueryRow(f.ctx, `INSERT INTO review_request(review_item_id,household_id,transaction_id,review_type,status,telegram_chat_id,expires_at,resolved_at) VALUES($1,$2,$3,'AMBIGUOUS_CATEGORY',$4,$5,now()-interval '1 hour',CASE WHEN $4='RESOLVED' THEN now() END) RETURNING id`, f.item, f.household, f.tx, reqStatus, f.chat).Scan(&f.request))
	}
	if w.conv != '-' && f.request != "" {
		convState := map[byte]string{'a': "AWAITING_CATEGORY", 'm': "AWAITING_MERCHANT_DECISION", 'r': "RESOLVED"}[w.conv]
		f.exec(`INSERT INTO review_conversation(review_request_id,state) VALUES($1,$2)`, f.request, convState)
	}
	if w.card != '-' && f.request != "" {
		delivery := map[byte]string{'q': "QUEUED", 'l': "SENT", 'e': "EXPIRED"}[w.card]
		payload := "NULL"
		if delivery == "QUEUED" {
			payload = `'{"review_request_id":"` + f.request + `"}'::jsonb`
		}
		f.must(f.pool.QueryRow(f.ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,delivery_status,queued_payload,card_expires_at) VALUES($1,$2,$3,`+payload+`,now()-interval '1 hour') RETURNING id`, f.request, f.chat, delivery).Scan(&f.recipient))
	}
}

func (f *cmFixture) code(sql string, args ...any) string {
	f.t.Helper()
	var value string
	f.must(f.pool.QueryRow(f.ctx, sql, args...).Scan(&value))
	return value
}

func (f *cmFixture) snapshot() string {
	f.t.Helper()
	tx := map[string]byte{"NEEDS_REVIEW": 'R', "CONFIRMED": 'C', "VOIDED": 'V'}[f.code(`SELECT status FROM transaction WHERE id=$1`, f.tx)]
	item := byte('-')
	if f.item != "" {
		item = map[string]byte{"PENDING_SEND": 'L', "OPEN": 'L', "RESOLVED": 'r', "CANCELLED": 'x', "EXPIRED": 'e'}[f.code(`SELECT status FROM review_item WHERE id=$1`, f.item)]
	}
	req := byte('-')
	if f.request != "" {
		req = map[string]byte{"PENDING_SEND": 'L', "OPEN": 'L', "RESOLVED": 'r', "CANCELLED": 'x', "EXPIRED": 'e'}[f.code(`SELECT status FROM review_request WHERE id=$1`, f.request)]
	}
	conv := byte('-')
	var convRaw string
	if err := f.pool.QueryRow(f.ctx, `SELECT c.state FROM review_conversation c JOIN review_request r ON r.id=c.review_request_id WHERE r.transaction_id=$1 ORDER BY c.created_at DESC, c.id DESC LIMIT 1`, f.tx).Scan(&convRaw); err == nil {
		switch convRaw {
		case "AWAITING_MERCHANT_DECISION":
			conv = 'm'
		case "RESOLVED":
			conv = 'r'
		default:
			conv = 'a'
		}
	}
	src := map[string]byte{"RECEIVED": 'R', "PROCESSED": 'D', "NEEDS_REVIEW": 'V', "FAILED": 'F', "IGNORED": 'I'}[f.code(`SELECT processing_status FROM source_event WHERE id=$1`, f.source)]
	merge := map[string]byte{"s": 's', "t": 't', "-": '-'}[f.code(`SELECT CASE WHEN EXISTS(SELECT 1 FROM reconciliation_merge WHERE household_id=$1 AND source_transaction_id=$2 AND status='ACTIVE') THEN 's' WHEN EXISTS(SELECT 1 FROM reconciliation_merge WHERE household_id=$1 AND target_transaction_id=$2 AND status='ACTIVE') THEN 't' ELSE '-' END`, f.household, f.tx)]
	sal := map[string]byte{"NONE": '-', "CONFIRMED": 'c', "VOIDED": 'v'}[f.code(`SELECT COALESCE((SELECT status FROM salary_event WHERE transaction_id=$1 ORDER BY created_at DESC, id DESC LIMIT 1),'NONE')`, f.tx)]
	card := byte('-')
	recipient, delivery, requestStatus := f.cardRow()
	if recipient != "" {
		live := requestStatus == "PENDING_SEND" || requestStatus == "OPEN"
		if delivery == "QUEUED" {
			if requestStatus == "RESOLVED" || requestStatus == "CANCELLED" {
				card = 'e'
			} else {
				card = 'q'
			}
		} else if live {
			card = map[string]byte{"PENDING": 'l', "SENT": 'l', "EXPIRED": 'e'}[delivery]
		} else {
			card = 'e'
		}
	}
	return string([]byte{tx, item, req, conv, src, merge, sal, card})
}

func (f *cmFixture) cardRow() (recipient, delivery, requestStatus string) {
	f.t.Helper()
	if f.recipient != "" {
		var status string
		err := f.pool.QueryRow(f.ctx, `SELECT rr.delivery_status,r.status FROM review_request_recipient rr JOIN review_request r ON r.id=rr.review_request_id WHERE rr.id=$1`, f.recipient).Scan(&delivery, &status)
		if err == nil {
			return f.recipient, delivery, status
		}
	}
	err := f.pool.QueryRow(f.ctx, `SELECT rr.id,rr.delivery_status,r.status FROM review_request_recipient rr JOIN review_request r ON r.id=rr.review_request_id WHERE r.transaction_id=$1 ORDER BY rr.created_at DESC, rr.id DESC LIMIT 1`, f.tx).Scan(&recipient, &delivery, &requestStatus)
	if err != nil {
		return "", "", ""
	}
	return recipient, delivery, requestStatus
}

func (f *cmFixture) addExpiredCard() {
	f.t.Helper()
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,delivery_status,card_expires_at) VALUES($1,$2,'EXPIRED',now()-interval '1 hour') RETURNING id`, f.request, f.chat).Scan(&f.recipient))
}

func (f *cmFixture) makeDue() {
	f.t.Helper()
	f.exec(`UPDATE review_request SET expires_at=now()-interval '1 hour' WHERE transaction_id=$1`, f.tx)
	f.exec(`UPDATE review_request_recipient SET card_expires_at=now()-interval '1 hour' WHERE review_request_id IN (SELECT id FROM review_request WHERE transaction_id=$1)`, f.tx)
}

func (f *cmFixture) projectRequest(convState string) {
	f.t.Helper()
	var liveItem string
	err := f.pool.QueryRow(f.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 AND status IN ('OPEN','PENDING_SEND') ORDER BY created_at DESC, id DESC LIMIT 1`, f.tx).Scan(&liveItem)
	if err == nil {
		f.item = liveItem
	}
	var request string
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO review_request(review_item_id,household_id,transaction_id,review_type,telegram_chat_id,status) VALUES($1,$2,$3,'POSSIBLE_DUPLICATE',$4,'OPEN') RETURNING id`, f.item, f.household, f.tx, f.chat).Scan(&request))
	f.request = request
	f.exec(`INSERT INTO review_conversation(review_request_id,state) VALUES($1,$2)`, request, convState)
}

func (f *cmFixture) seedPayslip() {
	f.t.Helper()
	var document string
	attachment := f.attachment()
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'PAYSLIP','EXTRACTED') RETURNING id`, f.household, f.source, attachment).Scan(&document))
	f.exec(`INSERT INTO document_extraction(document_id,stage,schema_version,output_json,validated) VALUES($1,'PAYSLIP','1','{"period":"2026-05"}'::jsonb,true)`, document)
	f.exec(`UPDATE transaction_evidence SET evidence_type='PAYSLIP_IMAGE',metadata_json=jsonb_build_object('document_id',$2::text) WHERE transaction_id=$1 AND source_event_id=$3`, f.tx, document, f.source)
	f.exec(`UPDATE transaction SET counterparty_name='Fixture employer' WHERE id=$1`, f.tx)
}

func (f *cmFixture) applies(name string) bool {
	w := f.snapshot()
	tx, item, req, conv, src, merge, sal, card := w[0], w[1], w[2], w[3], w[4], w[5], w[6], w[7]
	switch name {
	case "confirm":
		return tx == 'R' && item == 'L' && req == 'L'
	case "reject":
		return tx == 'R' && req == 'L' && merge != 't'
	case "merge":
		return tx == 'R' && req == 'L' && merge != 't' && sal == '-'
	case "unmerge":
		return merge == 's' && tx == 'V'
	case "void":
		return tx == 'C' && (item != 'L' || sal == 'c') && merge != 't'
	case "reopen":
		return tx == 'C' && item != 'L' && merge != 't' && sal != 'c'
	case "ask":
		return tx == 'C' && item != 'L' && conv != 'a' && conv != 'm'
	case "answer":
		return conv == 'm' && tx == 'C'
	case "salary":
		return tx == 'C' && sal == '-' && item != 'L'
	case "cycle":
		return item == 'L' && req == 'L' && tx == 'C' && sal == 'c'
	case "expire":
		return req == 'L' && card == 'l'
	case "revive":
		return card == 'e' && item == 'L' && (req == 'L' || req == 'e') && merge != 's'
	case "release":
		return card == 'q' && item == 'L' && (req == 'L' || req == 'e')
	case "copy":
		return card == 'l'
	case "fail":
		return src == 'V' && tx != 'C'
	case "refresh":
		return true
	case "transferIgnore":
		return tx == 'R' && item == 'L' && req == 'L' && sal == '-' && merge != 't'
	case "salaryIgnore":
		return tx == 'R' && item == 'L' && req == 'L' && sal == 'v' && merge != 't'
	case "dispute":
		return tx == 'C' && item != 'L' && sal == '-' && merge != 't'
	}
	return false
}

func (f *cmFixture) apply(name string) {
	f.t.Helper()
	if !f.applies(name) {
		return
	}
	switch name {
	case "confirm":
		f.inTx(func(tx pgx.Tx) error {
			_, err := ConfirmTransactionReview(f.ctx, tx, ConfirmCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: f.tx, Action: "CONFIRM_REVIEW", ResolveReview: true})
			return err
		})
	case "reject":
		f.inTx(func(tx pgx.Tx) error {
			return RejectTransactionReview(f.ctx, tx, RejectCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: f.tx, ReviewItemID: f.item, Action: "REJECT_REVIEW"})
		})
	case "merge":
		var target string
		f.must(f.pool.QueryRow(f.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',10000,'IDR',now(),now()) RETURNING id`, f.household).Scan(&target))
		f.inTx(func(tx pgx.Tx) error {
			result, err := MergeDuplicateReview(f.ctx, tx, DuplicateCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: f.tx, TargetTransactionID: target, ReviewItemID: f.item, Action: "MERGE_REVIEW"})
			f.mergeID = result.MergeID
			return err
		})
	case "unmerge":
		f.inTx(func(tx pgx.Tx) error {
			var sourceID string
			if err := tx.QueryRow(f.ctx, `UPDATE reconciliation_merge SET status='REVERSED',reversed_at=now() WHERE id=$1 AND household_id=$2 AND status='ACTIVE' RETURNING source_transaction_id`, f.mergeID, f.household).Scan(&sourceID); err != nil {
				return err
			}
			if _, err := tx.Exec(f.ctx, `UPDATE transaction_evidence SET metadata_json=metadata_json||jsonb_build_object('link_status','REVERSED') WHERE id IN (SELECT copied_evidence_id FROM reconciliation_merge_evidence WHERE merge_id=$1)`, f.mergeID); err != nil {
				return err
			}
			if _, err := tx.Exec(f.ctx, `UPDATE transaction SET status='NEEDS_REVIEW',confirmed_at=NULL,voided_at=NULL,updated_at=now() WHERE id=$1 AND household_id=$2 AND status='VOIDED'`, sourceID, f.household); err != nil {
				return err
			}
			if err := ReopenTransactionReview(f.ctx, tx, f.household, sourceID); err != nil {
				return err
			}
			if _, err := tx.Exec(f.ctx, `UPDATE transaction_proposal SET proposal_status='NEEDS_REVIEW',metadata_json=metadata_json-'merged_into',updated_at=now() WHERE proposal_status=$3 AND household_id=$2 AND id IN (SELECT NULLIF(metadata_json->>'proposal_id','')::uuid FROM transaction_evidence WHERE transaction_id=$1 AND metadata_json ? 'proposal_id' AND COALESCE(metadata_json->>'link_status','ACTIVE')='ACTIVE')`, sourceID, f.household, "MERGED"); err != nil {
				return err
			}
			_, err := tx.Exec(f.ctx, `UPDATE source_event SET processing_status='NEEDS_REVIEW' WHERE household_id=$2 AND processing_status IN ('PROCESSED','IGNORED','NEEDS_REVIEW') AND id IN (SELECT source_event_id FROM transaction_evidence WHERE transaction_id=$1)`, sourceID, f.household)
			return err
		})
		f.projectRequest("AWAITING_CATEGORY")
		f.addExpiredCard()
	case "void":
		var occurredAt time.Time
		f.must(f.pool.QueryRow(f.ctx, `SELECT transaction_at FROM transaction WHERE id=$1`, f.tx).Scan(&occurredAt))
		f.exec(`UPDATE transaction SET status='VOIDED',voided_at=now(),confirmed_at=NULL,updated_at=now() WHERE id=$1`, f.tx)
		f.inTx(func(tx pgx.Tx) error {
			if err := CloseCyclesForVoidedSalary(f.ctx, tx, f.household, f.tx, f.user); err != nil {
				return err
			}
			return RefreshOpenCycleResidualsFor(f.ctx, tx, f.household, occurredAt, f.user, CycleReopenTransactionVoided)
		})
	case "reopen":
		var itemID string
		f.inTx(func(tx pgx.Tx) error {
			var err error
			itemID, err = ReopenReview(f.ctx, tx, ReopenCommand{HouseholdID: f.household, ActorUserID: f.user, ReviewItemID: f.item})
			return err
		})
		f.item = itemID
		f.projectRequest("AWAITING_CATEGORY")
		f.addExpiredCard()
	case "ask":
		f.exec(`UPDATE review_conversation SET state='AWAITING_MERCHANT_DECISION',last_message_at=now(),updated_at=now() WHERE review_request_id=$1`, f.request)
	case "answer":
		f.exec(`UPDATE review_conversation SET state='RESOLVED',last_message_at=now(),updated_at=now() WHERE review_request_id=$1`, f.request)
	case "salary":
		f.seedPayslip()
		f.inTx(func(tx pgx.Tx) error {
			_, err := MarkPayslipIncomeAsSalary(f.ctx, tx, MarkSalaryCommand{HouseholdID: f.household, UserID: f.user, TransactionID: f.tx})
			return err
		})
	case "cycle":
		f.inTx(func(tx pgx.Tx) error {
			return ResolveByID(f.ctx, tx, Command{HouseholdID: f.household, ActorUserID: f.user, ReviewItemID: f.item, SubjectID: f.tx, Action: "CYCLE_RESIDUAL_ALLOCATION"})
		})
	case "expire":
		f.makeDue()
		var done bool
		f.must(f.pool.QueryRow(f.ctx, `SELECT expire_review_card_recipient($1::uuid)`, f.recipient).Scan(&done))
	case "revive":
		var done bool
		f.must(f.pool.QueryRow(f.ctx, `SELECT revive_review_card($1::uuid)`, f.recipient).Scan(&done))
	case "release":
		var count int
		f.must(f.pool.QueryRow(f.ctx, `SELECT release_review_cards($1)`, f.chat).Scan(&count))
	case "copy":
		f.makeDue()
		var other string
		f.must(f.pool.QueryRow(f.ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,delivery_status) VALUES($1,$2,'SENT') RETURNING id`, f.request, f.chat+1).Scan(&other))
		var done bool
		f.must(f.pool.QueryRow(f.ctx, `SELECT expire_review_card_recipient($1::uuid)`, f.recipient).Scan(&done))
		f.exec(`DELETE FROM review_request_recipient WHERE id=$1`, other)
	case "fail":
		f.exec(`UPDATE source_event SET processing_status='FAILED' WHERE id=$1`, f.source)
	case "refresh":
		f.inTx(func(tx pgx.Tx) error {
			return RefreshSourceLifecycle(f.ctx, tx, f.household, f.source)
		})
	case "transferIgnore":
		f.inTx(func(tx pgx.Tx) error {
			_, err := ClassifyTransferReview(f.ctx, tx, TransferCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: f.tx, ReviewItemID: f.item, Action: "IGNORE", Classification: "IGNORE"})
			return err
		})
	case "salaryIgnore":
		f.inTx(func(tx pgx.Tx) error {
			_, err := ClassifyTransferReview(f.ctx, tx, TransferCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: f.tx, ReviewItemID: f.item, Action: "IGNORE", Classification: "IGNORE"})
			return err
		})
	case "dispute":
		f.seedDispute()
		f.recipient = ""
		f.request = ""
		var staged EvidenceDisputeResult
		f.inTx(func(tx pgx.Tx) error {
			var err error
			staged, err = StageEvidenceDispute(f.ctx, tx, EvidenceDisputeCommand{HouseholdID: f.household, ActorUserID: f.user, DocumentID: f.documentID(), SourceEventID: f.source})
			return err
		})
		f.tx = staged.TransactionID
		var itemID string
		f.must(f.pool.QueryRow(f.ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN','{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, f.household, f.tx).Scan(&itemID))
		f.item = itemID
		f.projectRequest("AWAITING_CATEGORY")
		f.inTx(func(tx pgx.Tx) error {
			return SettleEvidenceDisputeSource(f.ctx, tx, f.household, f.source)
		})
	default:
		f.t.Fatalf("unknown event %q", name)
	}
}

func (f *cmFixture) documentID() string {
	f.t.Helper()
	return f.code(`SELECT d.id::text FROM document d JOIN transaction_evidence te ON te.metadata_json->>'document_id'=d.id::text WHERE te.transaction_id=$1 LIMIT 1`, f.tx)
}

func (f *cmFixture) seedDispute() {
	f.t.Helper()
	f.exec(`DELETE FROM transaction_evidence WHERE transaction_id=$1 AND source_event_id=$2`, f.tx, f.source)
	var image, document, proposal string
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSED') RETURNING id`, f.household, fmt.Sprintf("image-%d", f.stamp), []byte(fmt.Sprintf("image-%d", f.stamp))).Scan(&image))
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'BANK_TRANSACTION_SCREENSHOT','EXTRACTED') RETURNING id`, f.household, image, f.attachment()).Scan(&document))
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,currency,transaction_at,confidence,proposal_status,metadata_json) VALUES($1,$2,'EXPENSE',10000,'IDR',now(),0.9,'MERGED',jsonb_build_object('document_id',$3::text,'date_known','true','matched_transaction_id',$4::text)) RETURNING id`, f.household, image, document, f.tx).Scan(&proposal))
	f.exec(`INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'SCREENSHOT',jsonb_build_object('proposal_id',$3::text,'matched_transaction_id',$4::text,'document_id',$5::text))`, f.tx, image, proposal, f.tx, document)
}

func (f *cmFixture) attachment() string {
	f.t.Helper()
	var id string
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',100,10,10,$3) RETURNING id`, f.household, []byte(fmt.Sprintf("ahash-%d-%d", f.stamp, time.Now().UnixNano())), fmt.Sprintf("aref-%d-%d", f.stamp, time.Now().UnixNano())).Scan(&id))
	return id
}

func readCmLines(t *testing.T, name string) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "verify", "bend", "cross_machine", name))
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, strings.TrimSpace(line))
		}
	}
	return lines
}

func cmEventName(name string) string {
	return strings.TrimPrefix(name, "noop_")
}

func TestCrossMachineEventConformance(t *testing.T) {
	t.Parallel()
	for _, line := range readCmLines(t, "events.txt") {
		fields := strings.Fields(line)
		if len(fields) != 3 {
			t.Fatalf("malformed event line %q", line)
		}
		name, pre, want := fields[0], fields[1], fields[2]
		t.Run(name, func(t *testing.T) {
			f := newCmFixture(t)
			f.materialise(parseCmWorld(t, pre))
			f.apply(cmEventName(name))
			if got := f.snapshot(); got != want {
				t.Fatalf("%s: sql=%q bend=%q", name, got, want)
			}
		})
	}
}

func TestCrossMachineSequencesMatchSQL(t *testing.T) {
	t.Parallel()
	lines := readCmLines(t, "sequences.txt")
	if len(lines) < 50 {
		t.Fatalf("sequences.txt has %d lines, want the generated set", len(lines))
	}
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			t.Fatalf("malformed sequence line %q", line)
		}
		id := fields[0]
		pre := fields[1]
		steps := fields[2:]
		t.Run(id, func(t *testing.T) {
			f := newCmFixture(t)
			f.materialise(parseCmWorld(t, pre))
			for _, step := range steps {
				parts := strings.SplitN(step, ">", 2)
				if len(parts) != 2 {
					t.Fatalf("malformed step %q", step)
				}
				f.apply(parts[0])
				if got := f.snapshot(); got != parts[1] {
					t.Fatalf("%s after %s: sql=%q bend=%q", id, parts[0], got, parts[1])
				}
			}
		})
	}
}
