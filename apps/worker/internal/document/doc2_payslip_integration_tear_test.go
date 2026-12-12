package document

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/blob"
)

func init() {
	RegisterTear(doc2CaseDef("doc2-payslip-integration", []string{
		"quality-and-first-salary-policy",
		"invalid-machine-output",
		"conflicting-salary-event-routes-to-review",
		"held-payslip-recorded-as-salary",
		"uncheckable-payslip-auto-confirm",
	}, func(app *doc2App, c string) error {
		ctx := app.ctx
		switch c {
		case "quality-and-first-salary-policy":
			for _, first := range []bool{false, true} {
				f, err := app.seedScreenshot("SAVR07 payslip")
				if err != nil {
					return err
				}
				var user string
				if err := app.pool.QueryRow(ctx, `SELECT user_id::text FROM telegram_identity WHERE household_id=$1`, f.householdID).Scan(&user); err != nil {
					return err
				}
				if !first {
					if _, err := app.pool.Exec(ctx, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Existing','existing',true)`, f.householdID, user); err != nil {
						return err
					}
				}
				if _, err := app.pool.Exec(ctx, `UPDATE document SET document_type='PAYSLIP' WHERE id=$1`, f.documentID); err != nil {
					return err
				}
				date := "2026-09-25"
				slip := payslipExtraction{Period: "2026-09", Employer: "Employer", NetPay: "16000000", Currency: "IDR", PayDate: &date, Confidence: .21}
				at, parsedPeriod, arithmetic, err := validatePayslip(slip, payslipTestReceived)
				if err != nil || arithmetic {
					return tearhost.Mismatch("valid but arithmetic-unproved slip", "no error, no arithmetic", arithmetic)
				}
				if err := (&Processor{pool: app.pool}).persistPayslip(ctx, f.documentID, f.householdID, f.sourceID, slip, "test-model", at, parsedPeriod.Format("2006-01"), true, arithmetic); err != nil {
					return err
				}
				var reviews, incomes, events int
				check := func() error {
					return app.pool.QueryRow(ctx, `SELECT
						(SELECT count(*) FROM review_item WHERE household_id=$1 AND status IN ('OPEN','PENDING_SEND')),
						(SELECT count(*) FROM transaction WHERE household_id=$1 AND type='INCOME' AND status='CONFIRMED'),
						(SELECT count(*) FROM salary_event WHERE household_id=$1 AND status='CONFIRMED')`, f.householdID).Scan(&reviews, &incomes, &events)
				}
				if err := check(); err != nil {
					return err
				}
				if !first {
					if reviews != 0 || incomes != 1 || events != 1 {
						return tearhost.Mismatch("quality-only", "0 reviews 1 income 1 event", []int{reviews, incomes, events})
					}
					continue
				}
				if reviews != 1 || incomes != 0 || events != 0 {
					return tearhost.Mismatch("first salary", "1 review 0 income 0 event", []int{reviews, incomes, events})
				}
				var itemID, proposalID, amount, employer, period, knownDate string
				if err := app.pool.QueryRow(ctx, `SELECT id::text,proposal_id::text,decision->'knownFacts'->>'amount_idr',decision->'knownFacts'->>'merchant',decision->'knownFacts'->>'payroll_period',decision->'knownFacts'->>'transaction_at' FROM review_item WHERE document_id=$1`, f.documentID).Scan(&itemID, &proposalID, &amount, &employer, &period, &knownDate); err != nil {
					return err
				}
				if amount != slip.NetPay || employer != slip.Employer || period != slip.Period || knownDate == "" {
					return tearhost.Mismatch("accepted facts", "netPay employer period date", []string{amount, employer, period, knownDate})
				}
				tx, err := app.pool.Begin(ctx)
				if err != nil {
					return err
				}
				defer tx.Rollback(ctx)
				if _, err := reviewdomain.ResolvePayslipProposal(ctx, tx, reviewdomain.PayslipCommand{HouseholdID: f.householdID, UserID: user, ReviewItemID: itemID, ProposalID: proposalID, SourceEventID: f.sourceID, DocumentID: f.documentID, Action: "PRIMARY_SALARY", Choice: "PRIMARY_SALARY"}); err != nil {
					return err
				}
				if err := tx.Commit(ctx); err != nil {
					return err
				}
				if err := check(); err != nil {
					return err
				}
				if reviews != 0 || incomes != 1 || events != 1 {
					return tearhost.Mismatch("resolved salary", "0 reviews 1 income 1 event", []int{reviews, incomes, events})
				}
				var jobs int
				if err := app.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'household_id'=$1`, f.householdID).Scan(&jobs); err != nil {
					return err
				}
				if jobs != 1 {
					return tearhost.Mismatch("primary salary cycle jobs", 1, jobs)
				}
			}
			return nil
		case "invalid-machine-output":
			f, err := app.seedScreenshot("SAVR08 payslip repair")
			if err != nil {
				return err
			}
			if _, err := app.pool.Exec(ctx, `UPDATE document SET document_type='PAYSLIP' WHERE id=$1`, f.documentID); err != nil {
				return err
			}
			root, err := os.MkdirTemp("", "doc2-payslip")
			if err != nil {
				return err
			}
			defer os.RemoveAll(root)
			storage, err := blob.NewLocal(filepath.Join(root, "documents"))
			if err != nil {
				return err
			}
			var storageRef string
			if err := app.pool.QueryRow(ctx, `SELECT a.storage_ref FROM attachment a JOIN document d ON d.attachment_id=a.id WHERE d.id=$1`, f.documentID).Scan(&storageRef); err != nil {
				return err
			}
			if err := storage.Put(ctx, storageRef, []byte("img"), "image/jpeg"); err != nil {
				return err
			}
			llm := &doc2InvalidPayslipGateway{}
			if err := (&Processor{pool: app.pool, gateway: llm, storage: storage}).ProcessPayslip(ctx, f.documentID); err != nil {
				return err
			}
			var documentStatus, sourceStatus string
			var reviews, invalid int
			if err := app.pool.QueryRow(ctx, `SELECT d.status,s.processing_status,
				(SELECT count(*) FROM review_item WHERE document_id=d.id),
				(SELECT count(*) FROM document_extraction WHERE document_id=d.id AND stage='PAYSLIP' AND NOT validated)
				FROM document d JOIN source_event s ON s.id=d.source_event_id WHERE d.id=$1`, f.documentID).Scan(&documentStatus, &sourceStatus, &reviews, &invalid); err != nil {
				return err
			}
			if documentStatus != "FAILED" || sourceStatus != "FAILED" || reviews != 0 || invalid != 1 || llm.calls != 2 {
				return tearhost.Mismatch("machine failure", "FAILED FAILED 0 1 2 calls", []any{documentStatus, sourceStatus, reviews, invalid, llm.calls})
			}
			return nil
		case "conflicting-salary-event-routes-to-review":
			f, err := app.seedScreenshot("Payslip conflicting duplicate")
			if err != nil {
				return err
			}
			var user string
			if err := app.pool.QueryRow(ctx, `SELECT user_id::text FROM telegram_identity WHERE household_id=$1`, f.householdID).Scan(&user); err != nil {
				return err
			}
			if _, err := app.pool.Exec(ctx, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Existing','existing',true)`, f.householdID, user); err != nil {
				return err
			}
			if _, err := app.pool.Exec(ctx, `UPDATE document SET document_type='PAYSLIP' WHERE id=$1`, f.documentID); err != nil {
				return err
			}
			date := "2026-09-25"
			first := payslipExtraction{Period: "2026-09", Employer: "Employer", NetPay: "16000000", Currency: "IDR", PayDate: &date, Confidence: .9}
			at, period, arithmetic, err := validatePayslip(first, payslipTestReceived)
			if err != nil {
				return err
			}
			processor := &Processor{pool: app.pool}
			if err := processor.persistPayslip(ctx, f.documentID, f.householdID, f.sourceID, first, "test-model", at, period.Format("2006-01"), true, arithmetic); err != nil {
				return err
			}
			var secondSource, secondAttachment, secondDocument string
			if err := app.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSING') RETURNING id`, f.householdID, "payslip-conflict-"+f.sourceID, []byte("payslip-conflict-"+f.sourceID)).Scan(&secondSource); err != nil {
				return err
			}
			if err := app.pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',3,1,1,$3) RETURNING id`, f.householdID, []byte("payslip-conflict-hash-"+f.sourceID), "test/payslip-conflict-"+f.sourceID+".jpg").Scan(&secondAttachment); err != nil {
				return err
			}
			if err := app.pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status,document_type) VALUES($1,$2,$3,'RECEIVED','PAYSLIP') RETURNING id`, f.householdID, secondSource, secondAttachment).Scan(&secondDocument); err != nil {
				return err
			}
			conflicting := first
			conflicting.NetPay = "17000000"
			if err := processor.persistPayslip(ctx, secondDocument, f.householdID, secondSource, conflicting, "test-model", at, period.Format("2006-01"), true, arithmetic); err != nil {
				return err
			}
			var reviews, incomes int
			var documentStatus string
			if err := app.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM review_item WHERE document_id=$1 AND status IN ('OPEN','PENDING_SEND')),(SELECT count(*) FROM transaction WHERE household_id=$2 AND type='INCOME' AND status='CONFIRMED'),(SELECT status FROM document WHERE id=$1)`, secondDocument, f.householdID).Scan(&reviews, &incomes, &documentStatus); err != nil {
				return err
			}
			if reviews != 1 || incomes != 1 || documentStatus != "NEEDS_REVIEW" {
				return tearhost.Mismatch("conflict routed", "1 review 1 income NEEDS_REVIEW", []any{reviews, incomes, documentStatus})
			}
			return nil
		case "held-payslip-recorded-as-salary":
			f, err := app.seedScreenshot("SAVR07 held payslip")
			if err != nil {
				return err
			}
			var user, primaryID string
			if err := app.pool.QueryRow(ctx, `SELECT user_id::text FROM telegram_identity WHERE household_id=$1`, f.householdID).Scan(&user); err != nil {
				return err
			}
			if err := app.pool.QueryRow(ctx, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'PT Contoh','pt contoh',true) RETURNING id::text`, f.householdID, user).Scan(&primaryID); err != nil {
				return err
			}
			if _, err := app.pool.Exec(ctx, `UPDATE document SET document_type='PAYSLIP' WHERE id=$1`, f.documentID); err != nil {
				return err
			}
			date, gross := "2026-09-25", "10000000"
			slip := payslipExtraction{Period: "2026-09", Employer: "PT Contoh", GrossPay: &gross, NetPay: "8500000", Currency: "IDR", PayDate: &date, Confidence: .97}
			at, parsedPeriod, arithmetic, err := validatePayslip(slip, payslipTestReceived)
			if err != nil || arithmetic || payslipAutoConfirmable(slip, arithmetic) {
				return tearhost.Mismatch("slip held for arithmetic", "no error, not arithmetic, not auto", arithmetic)
			}
			if err := (&Processor{pool: app.pool}).persistPayslip(ctx, f.documentID, f.householdID, f.sourceID, slip, "test-model", at, parsedPeriod.Format("2006-01"), false, arithmetic); err != nil {
				return err
			}
			var itemID, proposalID string
			var actions []string
			if err := app.pool.QueryRow(ctx, `SELECT id::text,proposal_id::text,ARRAY(SELECT jsonb_array_elements_text(decision->'allowedActions')) FROM review_item WHERE document_id=$1`, f.documentID).Scan(&itemID, &proposalID, &actions); err != nil {
				return err
			}
			if !slices.Contains(actions, "HOUSEHOLD_POLICY") {
				return tearhost.Mismatch("held payslip offers salary", "HOUSEHOLD_POLICY", actions)
			}
			tx, err := app.pool.Begin(ctx)
			if err != nil {
				return err
			}
			defer tx.Rollback(ctx)
			if _, err := reviewdomain.ResolvePayslipProposal(ctx, tx, reviewdomain.PayslipCommand{HouseholdID: f.householdID, UserID: user, ReviewItemID: itemID, ProposalID: proposalID, SourceEventID: f.sourceID, DocumentID: f.documentID, Action: "HOUSEHOLD_POLICY", Choice: "HOUSEHOLD_POLICY"}); err != nil {
				return err
			}
			if err := tx.Commit(ctx); err != nil {
				return err
			}
			var events, jobs int
			if err := app.pool.QueryRow(ctx, `SELECT
				(SELECT count(*) FROM salary_event WHERE household_id=$1 AND salary_source_id=$2::uuid AND payroll_period='2026-09-01' AND status='CONFIRMED'),
				(SELECT count(*) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'household_id'=$1::text)`, f.householdID, primaryID).Scan(&events, &jobs); err != nil {
				return err
			}
			if events != 1 || jobs != 1 {
				return tearhost.Mismatch("salary recorded on primary", "1 event 1 job", []int{events, jobs})
			}
			return nil
		case "uncheckable-payslip-auto-confirm":
			for _, test := range []struct {
				name   string
				netPay string
				auto   bool
			}{
				{"same net pay as last salary", "8500000", true},
				{"different net pay", "8600000", false},
			} {
				f, err := app.seedScreenshot("SAVR07 uncheckable payslip " + test.name)
				if err != nil {
					return err
				}
				var user, primaryID, previousTx string
				if err := app.pool.QueryRow(ctx, `SELECT user_id::text FROM telegram_identity WHERE household_id=$1`, f.householdID).Scan(&user); err != nil {
					return err
				}
				if err := app.pool.QueryRow(ctx, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'PT Contoh','pt contoh',true) RETURNING id::text`, f.householdID, user).Scan(&primaryID); err != nil {
					return err
				}
				if err := app.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',8500000,'IDR','2026-08-25 12:00+07',now()) RETURNING id::text`, f.householdID).Scan(&previousTx); err != nil {
					return err
				}
				if _, err := app.pool.Exec(ctx, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,currency,transaction_id,status,source_event_id) VALUES($1,$2,'2026-08-01','2026-08-25',8500000,'IDR',$3,'CONFIRMED',$4)`, primaryID, f.householdID, previousTx, f.sourceID); err != nil {
					return err
				}
				if _, err := app.pool.Exec(ctx, `UPDATE document SET document_type='PAYSLIP' WHERE id=$1`, f.documentID); err != nil {
					return err
				}
				date, gross := "2026-09-25", "10000000"
				slip := payslipExtraction{Period: "2026-09", Employer: "PT  Contoh", GrossPay: &gross, OtherComponents: []moneyLine{{Name: "Saldo dompet", Amount: "400000"}}, NetPay: test.netPay, Currency: "IDR", PayDate: &date, Confidence: .97}
				at, parsedPeriod, arithmetic, err := validatePayslip(slip, payslipTestReceived)
				if err != nil || arithmetic {
					return tearhost.Mismatch("uncheckable slip", "no error, no arithmetic", arithmetic)
				}
				if err := (&Processor{pool: app.pool}).persistPayslip(ctx, f.documentID, f.householdID, f.sourceID, slip, "test-model", at, parsedPeriod.Format("2006-01"), payslipAutoConfirmable(slip, arithmetic), arithmetic); err != nil {
					return err
				}
				var reviews, events int
				var why string
				if err := app.pool.QueryRow(ctx, `SELECT
					(SELECT count(*) FROM review_item WHERE household_id=$1 AND status IN ('OPEN','PENDING_SEND')),
					(SELECT count(*) FROM salary_event WHERE household_id=$1 AND salary_source_id=$2::uuid AND payroll_period='2026-09-01' AND status='CONFIRMED'),
					COALESCE((SELECT decision->>'whyNotAutoConfirm' FROM review_item WHERE document_id=$3::uuid),'')`, f.householdID, primaryID, f.documentID).Scan(&reviews, &events, &why); err != nil {
					return err
				}
				if test.auto && (reviews != 0 || events != 1) {
					return tearhost.Mismatch("matching net pay records salary", "0 reviews 1 event", []int{reviews, events})
				}
				if !test.auto && (reviews != 1 || events != 0 || why != "the payslip's layout cannot be checked arithmetically and its net pay differs from the last recorded salary") {
					return tearhost.Mismatch("different net pay held", "1 review 0 event with reason", []any{reviews, events, why})
				}
			}
			return nil
		}
		return nil
	}))
}
