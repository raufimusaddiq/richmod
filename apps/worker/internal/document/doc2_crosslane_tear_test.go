package document

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func init() {
	RegisterTear(doc2CaseDef("doc2-crosslane", []string{
		"receipt-after-other-lane-links",
		"receipt-after-ambiguous-lane-asks",
		"screenshot-matcher-sees-review",
		"concurrent-bank-and-receipt-one-transaction",
		"dateless-receipt-flags-duplicate",
		"screenshot-ledger-recheck-single-connection",
	}, func(app *doc2App, c string) error {
		ctx := app.ctx
		switch c {
		case "receipt-after-other-lane-links":
			for _, tt := range []struct {
				name, status, evidence, merchant string
				wantSource                       string
			}{
				{"bank first, still in review", "NEEDS_REVIEW", "BANK_EMAIL", "QRIS ALFAMART SUDIRMAN", "NEEDS_REVIEW"},
				{"bank first, confirmed", "CONFIRMED", "BANK_EMAIL", "QRIS ALFAMART SUDIRMAN", "PROCESSED"},
				{"screenshot first, still in review", "NEEDS_REVIEW", "TRANSACTION_SCREENSHOT", "Alfamart", "NEEDS_REVIEW"},
			} {
				f, err := app.seedReceipt("Cross-lane receipt")
				if err != nil {
					return err
				}
				existing, _, err := app.seedLaneTransaction(f, tt.status, tt.evidence, tt.merchant, doc2ReceiptTime().Add(-20*time.Minute))
				if err != nil {
					return err
				}
				slug := f.categorySlug
				value := receiptExtraction{Merchant: "Alfamart", Total: "57500", Currency: "IDR", CategorySlug: &slug, CategoryConfidence: .95, Confidence: .95, Items: []receiptItem{{Name: "Roti", Amount: "57500"}}}
				if err := app.persistReceipt(f, value, receiptValidation{TransactionAt: doc2ReceiptTime(), DateKnown: true}, []categoryOption{{ID: f.categoryID, Slug: f.categorySlug}}); err != nil {
					return err
				}
				var transactions, evidence int
				var sourceStatus string
				if err := app.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM transaction WHERE household_id=$1),(SELECT count(*) FROM transaction_evidence WHERE transaction_id=$2),(SELECT processing_status FROM source_event WHERE id=$3)`, f.householdID, existing, f.sourceID).Scan(&transactions, &evidence, &sourceStatus); err != nil {
					return err
				}
				if transactions != 1 || evidence != 2 {
					return tearhost.Mismatch(tt.name, "1 transaction 2 evidence", fmt.Sprintf("%d %d", transactions, evidence))
				}
				if sourceStatus != tt.wantSource {
					return tearhost.Mismatch(tt.name+" source", tt.wantSource, sourceStatus)
				}
			}
			return nil
		case "receipt-after-ambiguous-lane-asks":
			f, err := app.seedReceipt("Cross-lane ambiguous receipt")
			if err != nil {
				return err
			}
			existing, _, err := app.seedLaneTransaction(f, "NEEDS_REVIEW", "BANK_EMAIL", "", doc2ReceiptTime().Add(-30*time.Minute))
			if err != nil {
				return err
			}
			slug := f.categorySlug
			value := receiptExtraction{Merchant: "Alfamart", Total: "57500", Currency: "IDR", CategorySlug: &slug, CategoryConfidence: .95, Confidence: .95}
			if err := app.persistReceipt(f, value, receiptValidation{TransactionAt: doc2ReceiptTime(), DateKnown: true}, []categoryOption{{ID: f.categoryID, Slug: f.categorySlug}}); err != nil {
				return err
			}
			var reviewType string
			var named bool
			if err := app.pool.QueryRow(ctx, `SELECT ri.review_type,ri.decision->'knownFacts'->'prior_match_transaction_ids' ? $2 FROM review_item ri JOIN transaction t ON t.id=ri.transaction_id WHERE ri.household_id=$1 AND ri.status='OPEN' AND t.id<>$2::uuid`, f.householdID, existing).Scan(&reviewType, &named); err != nil {
				return err
			}
			if reviewType != "POSSIBLE_DUPLICATE" || !named {
				return tearhost.Mismatch("ambiguous cross-lane", "POSSIBLE_DUPLICATE named", fmt.Sprintf("%s %t", reviewType, named))
			}
			return nil
		case "screenshot-matcher-sees-review":
			f, err := app.seedReceipt("Cross-lane screenshot")
			if err != nil {
				return err
			}
			existing, _, err := app.seedLaneTransaction(f, "NEEDS_REVIEW", "RECEIPT_IMAGE", "Alfamart", doc2ReceiptTime().Add(-10*time.Minute))
			if err != nil {
				return err
			}
			row := validatedScreenshotRow{Value: screenshotRow{Amount: ptr("57500"), Merchant: "Alfamart"}, Type: "EXPENSE", TransactionAt: doc2ReceiptTime(), DateKnown: true}
			matches, err := (&Processor{pool: app.pool}).findScreenshotMatches(ctx, f.householdID, row)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(matches, func(candidate matchCandidate) bool {
				return candidate.ID == existing && candidate.Status == "NEEDS_REVIEW"
			}) {
				return tearhost.Mismatch("pending receipt is candidate", existing, matches)
			}
			if ids := pendingCandidateIDs(matches); !slices.Contains(ids, existing) {
				return tearhost.Mismatch("pending candidate named", existing, ids)
			}
			return nil
		case "concurrent-bank-and-receipt-one-transaction":
			f, err := app.seedReceipt("Cross-lane race")
			if err != nil {
				return err
			}
			var bankSource, merchantID string
			if err := app.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',gen_random_uuid()::text,now(),decode(md5(random()::text),'hex'),'PROCESSED') RETURNING id::text`, f.householdID).Scan(&bankSource); err != nil {
				return err
			}
			if err := app.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'QRIS ALFAMART') RETURNING id::text`, f.householdID).Scan(&merchantID); err != nil {
				return err
			}
			bank, err := app.pool.Begin(ctx)
			if err != nil {
				return err
			}
			defer bank.Rollback(ctx)
			if err := reviewdomain.LockLedgerEvent(ctx, bank, f.householdID, "57500"); err != nil {
				return err
			}
			var bankTransaction string
			if err := bank.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,merchant_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',57500,'IDR',$2,$3,now()) RETURNING id::text`, f.householdID, doc2ReceiptTime().Add(-5*time.Minute), merchantID).Scan(&bankTransaction); err != nil {
				return err
			}
			if _, err := bank.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,confidence) VALUES($1,$2,'BANK_EMAIL',.95)`, bankTransaction, bankSource); err != nil {
				return err
			}
			done := make(chan error, 1)
			go func() {
				slug := f.categorySlug
				value := receiptExtraction{Merchant: "Alfamart", Total: "57500", Currency: "IDR", CategorySlug: &slug, CategoryConfidence: .95, Confidence: .95}
				done <- (&Processor{pool: app.pool}).persistReceipt(ctx, f.documentID, f.householdID, f.sourceID, value, "test-model", receiptValidation{TransactionAt: doc2ReceiptTime(), DateKnown: true}, []categoryOption{{ID: f.categoryID, Slug: f.categorySlug}})
			}()
			watch, err := doc2Pool()
			if err != nil {
				return err
			}
			defer watch.Close()
			waitCtx, cancelWait := context.WithTimeout(ctx, 5*time.Second)
			defer cancelWait()
			bankPID := int32(bank.Conn().PgConn().PID())
			ticker := time.NewTicker(10 * time.Millisecond)
			defer ticker.Stop()
			for waiting := false; !waiting; {
				if err := watch.QueryRow(waitCtx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND wait_event='advisory' AND $1=ANY(pg_blocking_pids(pid)))`, bankPID).Scan(&waiting); err != nil {
					return err
				}
				if waiting {
					break
				}
				select {
				case err := <-done:
					return tearhost.Mismatch("receipt finished before bank committed", "blocked", err)
				case <-waitCtx.Done():
					return tearhost.Mismatch("advisory lock waiter", "found", waitCtx.Err())
				case <-ticker.C:
				}
			}
			if err := bank.Commit(ctx); err != nil {
				return err
			}
			if err := <-done; err != nil {
				return err
			}
			var transactions, evidence int
			if err := app.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM transaction WHERE household_id=$1),(SELECT count(*) FROM transaction_evidence WHERE transaction_id=$2)`, f.householdID, bankTransaction).Scan(&transactions, &evidence); err != nil {
				return err
			}
			if transactions != 1 || evidence != 2 {
				return tearhost.Mismatch("concurrent lanes", "1 transaction 2 evidence", fmt.Sprintf("%d %d", transactions, evidence))
			}
			return nil
		case "dateless-receipt-flags-duplicate":
			f, err := app.seedReceipt("Dateless receipt duplicate")
			if err != nil {
				return err
			}
			var merchantID, existing, bankSource string
			if err := app.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'QRIS ALFAMART SUDIRMAN') RETURNING id::text`, f.householdID).Scan(&merchantID); err != nil {
				return err
			}
			if err := app.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',gen_random_uuid()::text,now(),decode(md5(random()::text),'hex'),'PROCESSED') RETURNING id::text`, f.householdID).Scan(&bankSource); err != nil {
				return err
			}
			if err := app.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,merchant_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',85000,'IDR',$2,$3,now()) RETURNING id::text`, f.householdID, doc2ReceiptTime().Add(-20*time.Minute), merchantID).Scan(&existing); err != nil {
				return err
			}
			if _, err := app.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,confidence) VALUES($1,$2,'BANK_EMAIL',.95)`, existing, bankSource); err != nil {
				return err
			}
			slug := f.categorySlug
			value := receiptExtraction{Merchant: "Alfamart", Total: "85000", Currency: "IDR", CategorySlug: &slug, CategoryConfidence: .95, Confidence: .95}
			if err := app.persistReceipt(f, value, receiptValidation{TransactionAt: doc2ReceiptTime()}, []categoryOption{{ID: f.categoryID, Slug: f.categorySlug}}); err != nil {
				return err
			}
			var transactions, existingEvidence int
			var existingStatus, reviewType string
			if err := app.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM transaction WHERE household_id=$1),(SELECT count(*) FROM transaction_evidence WHERE transaction_id=$2),(SELECT status FROM transaction WHERE id=$2),
				(SELECT review_type FROM review_item ri JOIN transaction t ON t.id=ri.transaction_id WHERE ri.household_id=$1 AND t.id<>$2::uuid AND ri.status='OPEN')`, f.householdID, existing).Scan(&transactions, &existingEvidence, &existingStatus, &reviewType); err != nil {
				return err
			}
			if transactions != 2 || existingEvidence != 1 || existingStatus != "CONFIRMED" {
				return tearhost.Mismatch("dateless no auto-link", "2 transactions 1 evidence CONFIRMED", fmt.Sprintf("%d %d %s", transactions, existingEvidence, existingStatus))
			}
			if reviewType != "POSSIBLE_DUPLICATE" {
				return tearhost.Mismatch("dateless duplicate review", "POSSIBLE_DUPLICATE", reviewType)
			}
			var transactionID, reviewID string
			if err := app.pool.QueryRow(ctx, `SELECT t.id::text,ri.id::text FROM review_item ri JOIN transaction t ON t.id=ri.transaction_id WHERE ri.household_id=$1 AND t.id<>$2::uuid AND ri.status='OPEN'`, f.householdID, existing).Scan(&transactionID, &reviewID); err != nil {
				return err
			}
			tx, err := app.pool.Begin(ctx)
			if err != nil {
				return err
			}
			defer tx.Rollback(ctx)
			if _, err := reviewdomain.ConfirmTransactionReview(ctx, tx, reviewdomain.ConfirmCommand{HouseholdID: f.householdID, TransactionID: transactionID, ReviewItemID: reviewID, Action: "CONFIRM_REVIEW", ResolveReview: true}); err != nil {
				var missing *reviewdomain.ErrMissingFacts
				if !errors.As(err, &missing) || len(missing.Facts) != 1 || missing.Facts[0] != "transaction_at" {
					return tearhost.Mismatch("dateless confirm asks for date", "transaction_at", err)
				}
			} else {
				return tearhost.Assert("dateless must not confirm", "confirmed")
			}
			if err := tx.Commit(ctx); err != nil {
				return err
			}
			var status, followUp string
			var missingFacts []string
			if err := app.pool.QueryRow(ctx, `SELECT t.status,ri.review_type,ARRAY(SELECT jsonb_array_elements_text(ri.decision->'missingFacts')) FROM review_item ri JOIN transaction t ON t.id=ri.transaction_id WHERE ri.id=$1`, reviewID).Scan(&status, &followUp, &missingFacts); err != nil {
				return err
			}
			if status != "NEEDS_REVIEW" || followUp != "MISSING_TRANSACTION_DATE" || len(missingFacts) != 1 || missingFacts[0] != "transaction_at" {
				return tearhost.Mismatch("non-duplicate answer keeps date gap", "NEEDS_REVIEW MISSING_TRANSACTION_DATE transaction_at", fmt.Sprintf("%s %s %v", status, followUp, missingFacts))
			}
			return nil
		case "screenshot-ledger-recheck-single-connection":
			f, err := app.seedReceipt("Cross-lane single connection")
			if err != nil {
				return err
			}
			config, err := pgxpool.ParseConfig(doc2DatabaseURL())
			if err != nil {
				return err
			}
			config.MaxConns = 1
			pool, err := pgxpool.NewWithConfig(context.Background(), config)
			if err != nil {
				return err
			}
			defer pool.Close()
			runCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			row := validatedScreenshotRow{Value: screenshotRow{Amount: ptr("12500"), Merchant: "Warung", Confidence: .4}, Type: "EXPENSE", TransactionAt: doc2ReceiptTime(), DateKnown: true}
			if err := (&Processor{pool: pool, rowAutoConfirmOff: true}).persistScreenshot(runCtx, f.documentID, f.householdID, f.sourceID, "TRANSACTION_HISTORY_SCREENSHOT", screenshotExtraction{Confidence: .95}, "test-model", []validatedScreenshotRow{row}); err != nil {
				return err
			}
			return nil
		}
		return nil
	}))

	RegisterTear(doc2CaseDef("doc2-residual-reopen", []string{"auto-confirmed-receipt-reopens-waiting-residual"}, func(app *doc2App, c string) error {
		f, err := app.seedReceipt("Receipt reopens residual")
		if err != nil {
			return err
		}
		caseID, err := app.seedWaitingCycle(f)
		if err != nil {
			return err
		}
		slug := f.categorySlug
		value := receiptExtraction{Merchant: "Indomaret", Total: "57500", Currency: "IDR", CategorySlug: &slug, CategoryConfidence: .95, Confidence: .95}
		at := time.Date(2026, 9, 23, 13, 45, 0, 0, time.FixedZone("WIB", 7*3600))
		if err := app.persistReceipt(f, value, receiptValidation{TransactionAt: at, DateKnown: true}, []categoryOption{{ID: f.categoryID, Slug: f.categorySlug}}); err != nil {
			return err
		}
		var residual string
		if err := app.pool.QueryRow(app.ctx, `SELECT decision->'knownFacts'->>'residual_idr' FROM review_item WHERE cycle_residual_case_id=$1 AND status='OPEN'`, caseID).Scan(&residual); err != nil {
			return err
		}
		return doc2Eq("reopened residual", residual, "942500")
	}))
}
