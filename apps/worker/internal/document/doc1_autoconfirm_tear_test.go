package document

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func doc1SeedCandidates(app *doc1App, f *doc1Fixture, n int) ([]string, error) {
	ids := make([]string, 0, n)
	for i := 0; i < n; i++ {
		var id string
		if err := app.pool.QueryRow(app.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',54000,'IDR',$2,now()) RETURNING id`, f.householdID, screenshotRowTime().Add(-time.Duration(10*(i+1))*time.Minute)).Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func doc1ProposalReview(app *doc1App, f *doc1Fixture, extra string) (proposalID, reviewID, userID string, err error) {
	err = app.pool.QueryRow(app.ctx, `SELECT p.id::text,ri.id::text,(SELECT user_id::text FROM telegram_identity WHERE household_id=p.household_id LIMIT 1)`+extra+` FROM transaction_proposal p JOIN review_item ri ON ri.proposal_id=p.id WHERE p.source_event_id=$1`, f.sourceID).Scan(&proposalID, &reviewID, &userID)
	return
}

func doc1ResolveMissingAmount(app *doc1App, f *doc1Fixture, proposalID, reviewID, userID string, cmd reviewdomain.MissingAmountCommand) (reviewdomain.MissingAmountResult, error) {
	cmd.HouseholdID, cmd.UserID, cmd.ReviewItemID, cmd.ProposalID, cmd.SourceEventID, cmd.ActorType = f.householdID, userID, reviewID, proposalID, f.sourceID, "USER"
	tx, err := app.pool.Begin(app.ctx)
	if err != nil {
		return reviewdomain.MissingAmountResult{}, err
	}
	defer tx.Rollback(app.ctx)
	result, err := reviewdomain.ResolveMissingAmountProposal(app.ctx, tx, cmd)
	if err != nil {
		return result, err
	}
	return result, tx.Commit(app.ctx)
}

type doc1DecisionFacts struct {
	MissingFacts []string       `json:"missingFacts"`
	ReasonCode   string         `json:"reasonCode"`
	KnownFacts   map[string]any `json:"knownFacts"`
}

func doc1AssertSummary(app *doc1App, f *doc1Fixture, wants ...string) error {
	var summary string
	if err := app.pool.QueryRow(app.ctx, `SELECT COALESCE(max(payload_json->>'text'),'') FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id' IS NULL AND payload_json->>'chat_id'=$1`, fmt.Sprint(f.chatID)).Scan(&summary); err != nil {
		return err
	}
	for _, want := range wants {
		if err := doc1True("summary/"+want, strings.Contains(summary, want)); err != nil {
			return err
		}
	}
	return nil
}

func doc1AssertReviewDecisions(app *doc1App, f *doc1Fixture, want int) error {
	rows, err := app.pool.Query(app.ctx, `SELECT review_type,decision FROM review_item WHERE household_id=$1 AND decision IS NOT NULL`, f.householdID)
	if err != nil {
		return err
	}
	defer rows.Close()
	found := map[string]doc1DecisionFacts{}
	for rows.Next() {
		var reviewType string
		var raw []byte
		if err := rows.Scan(&reviewType, &raw); err != nil {
			return err
		}
		var facts doc1DecisionFacts
		if err := json.Unmarshal(raw, &facts); err != nil {
			return err
		}
		found[reviewType] = facts
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := doc1Fail("decision_contracts", len(found), want); err != nil {
		return err
	}
	if category, ok := found["AMBIGUOUS_CATEGORY"]; !ok || len(category.MissingFacts) != 1 || category.MissingFacts[0] != "category" {
		return tearhost.Assert("category_gap", fmt.Sprintf("%+v", found))
	}
	if transfer, ok := found["TRANSFER_CLASSIFICATION"]; !ok || len(transfer.MissingFacts) != 1 || transfer.MissingFacts[0] != "transfer_relationship" {
		return tearhost.Assert("transfer_gap", fmt.Sprintf("%+v", found))
	}
	if amount, ok := found["AMBIGUOUS_CATEGORY"].KnownFacts["amount_idr"]; !ok || amount != "25000" {
		return tearhost.Assert("known_amount", fmt.Sprintf("%+v", found["AMBIGUOUS_CATEGORY"].KnownFacts))
	}
	return nil
}

func doc1RunAutoConfirmCase(app *doc1App, c string) error {
	ctx := app.ctx
	switch c {
	case "TestScreenshotRowWithUnresolvedCandidatesStaysInReview":
		f, err := app.seedScreenshot("Screenshot ambiguous row")
		if err != nil {
			return err
		}
		categoryID := f.categoryID
		row := f.dataRow("EXPENSE", "54000", "Indomaret")
		row.CategoryID, row.CategoryDecided = &categoryID, true
		seeded, err := doc1SeedCandidates(app, f, 2)
		if err != nil {
			return err
		}
		matches, err := (&Processor{pool: app.pool}).findScreenshotMatches(ctx, f.householdID, row)
		if err != nil {
			return err
		}
		if err := doc1Fail("candidates", len(matches), 2); err != nil {
			return err
		}
		row.Candidates = matches
		if err := f.persist([]validatedScreenshotRow{row}); err != nil {
			return err
		}
		var confirmed, needsReview int
		if err := app.pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status='CONFIRMED'),count(*) FILTER (WHERE status='NEEDS_REVIEW') FROM transaction WHERE household_id=$1 AND NOT id=ANY($2::uuid[])`, f.householdID, seeded).Scan(&confirmed, &needsReview); err != nil {
			return err
		}
		if err := doc1Fail("ambiguous_no_second_transaction", confirmed, 0); err != nil {
			return err
		}
		return doc1Fail("ambiguous_needs_review", needsReview, 1)
	case "TestScreenshotWriteRetriesWhenANonChosenCandidateVanished":
		f, err := app.seedScreenshot("Screenshot vanished candidate")
		if err != nil {
			return err
		}
		categoryID := f.categoryID
		row := f.dataRow("EXPENSE", "54000", "Indomaret")
		row.CategoryID, row.CategoryDecided = &categoryID, true
		seeded, err := doc1SeedCandidates(app, f, 2)
		if err != nil {
			return err
		}
		matches, err := (&Processor{pool: app.pool}).findScreenshotMatches(ctx, f.householdID, row)
		if err != nil {
			return err
		}
		if err := doc1Fail("candidates", len(matches), 2); err != nil {
			return err
		}
		if err := doc1True("no_match_yet", row.Matched == nil); err != nil {
			return err
		}
		row.Candidates = matches
		if err := f.exec(`UPDATE transaction SET status='VOIDED',voided_at=now(),confirmed_at=NULL WHERE id=$1`, seeded[0]); err != nil {
			return err
		}
		err = (&Processor{pool: app.pool}).persistScreenshot(ctx, f.documentID, f.householdID, f.sourceID, "TRANSACTION_HISTORY_SCREENSHOT", screenshotExtraction{Confidence: .95}, "test-model", []validatedScreenshotRow{row})
		if err := doc1True("raced", errors.Is(err, reviewdomain.ErrLedgerRaced)); err != nil {
			return err
		}
		var written int
		if err := app.pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1 AND NOT id=ANY($2::uuid[])`, f.householdID, seeded).Scan(&written); err != nil {
			return err
		}
		return doc1Fail("raced_wrote_nothing", written, 0)
	case "TestScreenshotMissingAmountReviewFinalizesWithoutSentinel":
		f, err := app.seedScreenshot("Screenshot absent amount")
		if err != nil {
			return err
		}
		category := f.categoryID
		row := f.dataRow("EXPENSE", "54000", "Warung")
		row.Value.Amount = nil
		row.Value.Direction, row.Value.CategorySlug = "OUT", &f.categorySlug
		row.CategoryID, row.CategoryDecided = &category, true
		if err := f.persist([]validatedScreenshotRow{row}); err != nil {
			return err
		}
		var amount *string
		if err := app.pool.QueryRow(ctx, `SELECT amount::text FROM transaction_proposal WHERE source_event_id=$1`, f.sourceID).Scan(&amount); err != nil {
			return err
		}
		proposalID, reviewID, userID, err := doc1ProposalReview(app, f, "")
		if err != nil {
			return err
		}
		if err := doc1True("amount_stays_null", amount == nil); err != nil {
			return err
		}
		var count int
		if err := app.pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1`, f.householdID).Scan(&count); err != nil {
			return err
		}
		if err := doc1Fail("no_canonical_before_amount", count, 0); err != nil {
			return err
		}
		zero := "0"
		if _, err := doc1ResolveMissingAmount(app, f, proposalID, reviewID, userID, reviewdomain.MissingAmountCommand{AmountIDR: &zero}); !errors.Is(err, reviewdomain.ErrMissingAmountReviewInvalid) {
			return tearhost.Assert("zero_rejected", fmt.Sprint(err))
		}
		amountIDR := "54000"
		result, err := doc1ResolveMissingAmount(app, f, proposalID, reviewID, userID, reviewdomain.MissingAmountCommand{AmountIDR: &amountIDR})
		if err != nil {
			return err
		}
		var status, recorded string
		if err := app.pool.QueryRow(ctx, `SELECT status,amount::text FROM transaction WHERE id=$1`, result.TransactionID).Scan(&status, &recorded); err != nil {
			return err
		}
		if err := doc1Fail("transaction_status", status, "CONFIRMED"); err != nil {
			return err
		}
		if err := doc1Fail("transaction_amount", recorded, amountIDR); err != nil {
			return err
		}
		if _, err := doc1ResolveMissingAmount(app, f, proposalID, reviewID, userID, reviewdomain.MissingAmountCommand{AmountIDR: &amountIDR}); !errors.Is(err, reviewdomain.ErrMissingAmountReviewInvalid) {
			return tearhost.Assert("no_double_finalize", fmt.Sprint(err))
		}
		return nil
	case "TestScreenshotMissingAmountDuplicateAmbiguousMerchantKeepsMerchantGap":
		f, err := app.seedScreenshot("Screenshot ambiguous merchant amount")
		if err != nil {
			return err
		}
		long := "1128 5635 31"
		aliasRaw := "JOHN DOE BANK MANDIRI 1128 5635 31"
		var shortMerchant, longMerchant string
		if err := app.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'PAYEE SHORT') RETURNING id`, f.householdID).Scan(&shortMerchant); err != nil {
			return err
		}
		if err := app.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'PAYEE LONG') RETURNING id`, f.householdID).Scan(&longMerchant); err != nil {
			return err
		}
		if _, err := app.pool.Exec(ctx, `INSERT INTO merchant_alias(household_id,raw_name,normalized_merchant_id) VALUES($1,'JOHN DOE',$2),($1,$3,$4)`, f.householdID, shortMerchant, aliasRaw, longMerchant); err != nil {
			return err
		}
		category := f.categoryID
		row := f.dataRow("EXPENSE", "54000", long)
		row.Value.Amount = nil
		row.Value.Direction, row.Value.CategorySlug = "OUT", &f.categorySlug
		row.CategoryID, row.CategoryDecided = &category, true
		if err := f.persist([]validatedScreenshotRow{row}); err != nil {
			return err
		}
		proposalID, reviewID, userID, err := doc1ProposalReview(app, f, "")
		if err != nil {
			return err
		}
		var prior string
		if err := app.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',54000,'IDR',now(),now()) RETURNING id`, f.householdID).Scan(&prior); err != nil {
			return err
		}
		if _, err := app.pool.Exec(ctx, `UPDATE review_item SET decision=jsonb_set(decision,'{knownFacts,prior_match_transaction_ids}',jsonb_build_array($2::text)) WHERE id=$1`, reviewID, prior); err != nil {
			return err
		}
		amount := "54000"
		result, err := doc1ResolveMissingAmount(app, f, proposalID, reviewID, userID, reviewdomain.MissingAmountCommand{AmountIDR: &amount})
		if err != nil {
			return err
		}
		var status, transactionCategory string
		var merchantID *string
		if err := app.pool.QueryRow(ctx, `SELECT status,category_id::text,merchant_id::text FROM transaction WHERE id=$1`, result.TransactionID).Scan(&status, &transactionCategory, &merchantID); err != nil {
			return err
		}
		if err := doc1Fail("ambiguous_status", status, "NEEDS_REVIEW"); err != nil {
			return err
		}
		if err := doc1True("ambiguous_merchant_empty", merchantID == nil); err != nil {
			return err
		}
		if err := doc1Fail("ambiguous_category", transactionCategory, category); err != nil {
			return err
		}
		var reviewType string
		var duplicateGap, merchantGap, knownMerchant bool
		if err := app.pool.QueryRow(ctx, `SELECT review_type,decision->'missingFacts' ? 'duplicate_relationship',decision->'missingFacts' ? 'merchant',decision->'knownFacts' ? 'merchant' FROM review_item WHERE household_id=$1 AND transaction_id=$2 AND review_type='POSSIBLE_DUPLICATE' AND status IN ('OPEN','PENDING_SEND')`, f.householdID, result.TransactionID).Scan(&reviewType, &duplicateGap, &merchantGap, &knownMerchant); err != nil {
			return err
		}
		if err := doc1Fail("review_type", reviewType, "POSSIBLE_DUPLICATE"); err != nil {
			return err
		}
		if err := doc1True("duplicate_gap", duplicateGap); err != nil {
			return err
		}
		if err := doc1True("merchant_gap", merchantGap); err != nil {
			return err
		}
		if err := doc1True("merchant_unknown", !knownMerchant); err != nil {
			return err
		}

		g, err := app.seedScreenshot("Screenshot merchant gap without category")
		if err != nil {
			return err
		}
		row = g.dataRow("INCOME", "54000", long)
		row.Value.Amount, row.Value.Direction, row.Value.CategorySlug, row.CategoryID = nil, "IN", nil, nil
		if err := g.persist([]validatedScreenshotRow{row}); err != nil {
			return err
		}
		proposalID, reviewID, userID, err = doc1ProposalReview(app, g, "")
		if err != nil {
			return err
		}
		result, err = doc1ResolveMissingAmount(app, g, proposalID, reviewID, userID, reviewdomain.MissingAmountCommand{AmountIDR: &amount, IncomeConfirmed: true})
		if err != nil {
			return err
		}
		var merchantGap2, categoryGap, knownCategory bool
		if err := app.pool.QueryRow(ctx, `SELECT review_type,decision->'missingFacts' ? 'merchant',decision->'missingFacts' ? 'category',decision->'knownFacts' ? 'category_id' FROM review_item WHERE household_id=$1 AND transaction_id=$2 AND review_type='UNKNOWN_MERCHANT' AND status IN ('OPEN','PENDING_SEND')`, g.householdID, result.TransactionID).Scan(&reviewType, &merchantGap2, &categoryGap, &knownCategory); err != nil {
			return err
		}
		if err := doc1Fail("no_category_type", reviewType, "UNKNOWN_MERCHANT"); err != nil {
			return err
		}
		if err := doc1True("no_category_merchant_gap", merchantGap2); err != nil {
			return err
		}
		if err := doc1True("no_category_category_gap", categoryGap); err != nil {
			return err
		}
		if err := doc1True("no_category_unknown", !knownCategory); err != nil {
			return err
		}

		h, err := app.seedScreenshot("Screenshot merchant gap with category")
		if err != nil {
			return err
		}
		category = h.categoryID
		row = h.dataRow("EXPENSE", "54000", long)
		row.Value.Amount = nil
		row.Value.Direction, row.Value.CategorySlug = "OUT", &h.categorySlug
		row.CategoryID, row.CategoryDecided = &category, true
		if err := h.persist([]validatedScreenshotRow{row}); err != nil {
			return err
		}
		proposalID, reviewID, userID, err = doc1ProposalReview(app, h, "")
		if err != nil {
			return err
		}
		result, err = doc1ResolveMissingAmount(app, h, proposalID, reviewID, userID, reviewdomain.MissingAmountCommand{AmountIDR: &amount})
		if err != nil {
			return err
		}
		var merchantGap3, categoryGap3, knownCategory3 bool
		if err := app.pool.QueryRow(ctx, `SELECT review_type,decision->'missingFacts' ? 'merchant',decision->'missingFacts' ? 'category',decision->'knownFacts' ? 'category_id' FROM review_item WHERE household_id=$1 AND transaction_id=$2 AND review_type='UNKNOWN_MERCHANT' AND status IN ('OPEN','PENDING_SEND')`, h.householdID, result.TransactionID).Scan(&reviewType, &merchantGap3, &categoryGap3, &knownCategory3); err != nil {
			return err
		}
		if err := doc1Fail("known_category_type", reviewType, "UNKNOWN_MERCHANT"); err != nil {
			return err
		}
		if err := doc1True("known_category_merchant_gap", merchantGap3); err != nil {
			return err
		}
		if err := doc1True("known_category_no_category_gap", !categoryGap3); err != nil {
			return err
		}
		return doc1True("known_category_known", knownCategory3)
	case "TestScreenshotMissingAmountCanBeIgnoredWithoutInventingAmount":
		f, err := app.seedScreenshot("Screenshot absent amount ignored")
		if err != nil {
			return err
		}
		row := f.dataRow("EXPENSE", "54000", "Warung")
		row.Value.Amount = nil
		row.Value.Direction = "OUT"
		if err := f.persist([]validatedScreenshotRow{row}); err != nil {
			return err
		}
		if err := f.exec(`UPDATE transaction_proposal SET proposal_status='REJECTED' WHERE source_event_id=$1 AND amount IS NULL AND proposal_status='NEEDS_REVIEW'`, f.sourceID); err != nil {
			return err
		}
		var count int
		if err := app.pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1`, f.householdID).Scan(&count); err != nil {
			return err
		}
		return doc1Fail("ignored_creates_nothing", count, 0)
	case "TestMissingAmountIncomeProjectsAndKeepsDuplicateReview":
		f, err := app.seedScreenshot("Screenshot absent amount income")
		if err != nil {
			return err
		}
		row := f.dataRow("INCOME", "5000000", "Teman")
		row.Value.Amount, row.Value.Direction, row.Value.CategorySlug, row.CategoryID = nil, "IN", nil, nil
		if err := f.persist([]validatedScreenshotRow{row}); err != nil {
			return err
		}
		var requestState string
		proposalID, reviewID, userID, err := doc1ProposalReview(app, f, "")
		if err != nil {
			return err
		}
		if err := app.pool.QueryRow(ctx, `SELECT COALESCE((SELECT c.state FROM review_request r JOIN review_conversation c ON c.review_request_id=r.id WHERE r.review_item_id=$1 LIMIT 1),'')`, reviewID).Scan(&requestState); err != nil {
			return err
		}
		if err := doc1True("card_projected", requestState != ""); err != nil {
			return err
		}
		printedAt := screenshotRowTime()
		if _, err := app.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,description,source_confidence,classification_confidence,confirmed_at) VALUES($1,'INCOME','CONFIRMED',5000000,'IDR',$2,'Honor',.95,.95,now())`, f.householdID, printedAt); err != nil {
			return err
		}
		amount, day := "5000000", printedAt.AddDate(0, 0, 2).Format("2006-01-02")
		result, err := doc1ResolveMissingAmount(app, f, proposalID, reviewID, userID, reviewdomain.MissingAmountCommand{AmountIDR: &amount, TransactionDate: day, IncomeConfirmed: true})
		if err != nil {
			return err
		}
		var duplicates int
		if err := app.pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE transaction_id=$1 AND review_type='POSSIBLE_DUPLICATE' AND status='OPEN'`, result.TransactionID).Scan(&duplicates); err != nil {
			return err
		}
		return doc1Fail("duplicate_stays", duplicates, 1)
	case "TestScreenshotRowAutoConfirmKillSwitchGatesConfirmation":
		f, err := app.seedScreenshot("Screenshot kill switch")
		if err != nil {
			return err
		}
		categoryID := f.categoryID
		row := f.dataRow("EXPENSE", "54000", "Indomaret")
		row.CategoryID, row.CategoryDecided = &categoryID, true
		processor := &Processor{pool: app.pool}
		processor.SetRowAutoConfirm(false)
		if err := processor.persistScreenshot(ctx, f.documentID, f.householdID, f.sourceID, "TRANSACTION_HISTORY_SCREENSHOT", screenshotExtraction{Confidence: .95}, "test-model", []validatedScreenshotRow{row}); err != nil {
			return err
		}
		var confirmed, needsReview int
		if err := app.pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status='CONFIRMED'),count(*) FILTER (WHERE status='NEEDS_REVIEW') FROM transaction WHERE household_id=$1`, f.householdID).Scan(&confirmed, &needsReview); err != nil {
			return err
		}
		if err := doc1Fail("kill_switch_confirmed", confirmed, 0); err != nil {
			return err
		}
		return doc1Fail("kill_switch_needs_review", needsReview, 1)
	case "TestScreenshotRowsAutoConfirmClearRowsOnly":
		f, err := app.seedScreenshot("Screenshot rows")
		if err != nil {
			return err
		}
		clear := f.dataRow("EXPENSE", "54000", "Indomaret")
		categoryID := f.categoryID
		clear.CategoryID, clear.CategoryDecided = &categoryID, true
		incoming := f.dataRow("INCOME", "100000", "Teman")
		undecided := f.dataRow("EXPENSE", "25000", "Warung Bu Tini")
		if err := f.persist([]validatedScreenshotRow{clear, incoming, undecided}); err != nil {
			return err
		}
		var confirmed, needsReview int
		if err := app.pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status='CONFIRMED'),count(*) FILTER (WHERE status='NEEDS_REVIEW') FROM transaction WHERE household_id=$1`, f.householdID).Scan(&confirmed, &needsReview); err != nil {
			return err
		}
		if err := doc1Fail("mixed_confirmed", confirmed, 1); err != nil {
			return err
		}
		if err := doc1Fail("mixed_needs_review", needsReview, 2); err != nil {
			return err
		}
		var category, confirmedAt *string
		if err := app.pool.QueryRow(ctx, `SELECT category_id::text,confirmed_at::text FROM transaction WHERE household_id=$1 AND status='CONFIRMED'`, f.householdID).Scan(&category, &confirmedAt); err != nil {
			return err
		}
		if err := doc1True("confirmed_category", category != nil && *category == f.categoryID); err != nil {
			return err
		}
		if err := doc1True("confirmed_at", confirmedAt != nil); err != nil {
			return err
		}
		var documented, sourced string
		if err := app.pool.QueryRow(ctx, `SELECT d.status,s.processing_status FROM document d JOIN source_event s ON s.id=d.source_event_id WHERE d.id=$1`, f.documentID).Scan(&documented, &sourced); err != nil {
			return err
		}
		if err := doc1Fail("mixed_document", documented, "NEEDS_REVIEW"); err != nil {
			return err
		}
		if err := doc1Fail("mixed_source", sourced, "NEEDS_REVIEW"); err != nil {
			return err
		}
		if err := doc1AssertSummary(app, f, "3 transaksi ditemukan.", "✅ 1 tersimpan", "⏳ 2 menunggu jawabanmu"); err != nil {
			return err
		}
		return doc1AssertReviewDecisions(app, f, 2)
	case "TestScreenshotBatchWithOnlyClearRowsNeedsNoReview":
		f, err := app.seedScreenshot("Screenshot clean batch")
		if err != nil {
			return err
		}
		categoryID := f.categoryID
		rows := []validatedScreenshotRow{f.dataRow("EXPENSE", "54000", "Indomaret"), f.dataRow("EXPENSE", "18000", "Kopi Kenangan")}
		for index := range rows {
			rows[index].CategoryID, rows[index].CategoryDecided = &categoryID, true
		}
		if err := f.persist(rows); err != nil {
			return err
		}
		var confirmed, reviews int
		if err := app.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM transaction WHERE household_id=$1 AND status='CONFIRMED'),(SELECT count(*) FROM review_item WHERE household_id=$1)`, f.householdID).Scan(&confirmed, &reviews); err != nil {
			return err
		}
		if err := doc1Fail("clean_confirmed", confirmed, 2); err != nil {
			return err
		}
		if err := doc1Fail("clean_reviews", reviews, 0); err != nil {
			return err
		}
		var documented, sourced string
		if err := app.pool.QueryRow(ctx, `SELECT d.status,s.processing_status FROM document d JOIN source_event s ON s.id=d.source_event_id WHERE d.id=$1`, f.documentID).Scan(&documented, &sourced); err != nil {
			return err
		}
		if err := doc1Fail("clean_document", documented, "EXTRACTED"); err != nil {
			return err
		}
		if err := doc1Fail("clean_source", sourced, "PROCESSED"); err != nil {
			return err
		}
		if err := doc1AssertSummary(app, f, "2 transaksi ditemukan.", "✅ 2 tersimpan"); err != nil {
			return err
		}
		var summary string
		if err := app.pool.QueryRow(ctx, `SELECT COALESCE(max(payload_json->>'text'),'') FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'chat_id'=$1`, fmt.Sprint(f.chatID)).Scan(&summary); err != nil {
			return err
		}
		return doc1True("clean_asks_nothing", !strings.Contains(summary, "butuh keputusan"))
	case "TestScreenshotReprocessWithPriorMatchNeverAutoConfirmsNewRow":
		for _, tc := range []struct{ status, key string }{{"MERGED", "primary"}, {"REJECTED", "primary"}, {"NEEDS_REVIEW", "primary"}, {"MERGED", "row-001"}, {"REJECTED", "row-001"}, {"MERGED", "merged_into"}, {"REJECTED", "garbage"}} {
			priorStatus, priorKey := tc.status, tc.key
			f, err := app.seedScreenshot("Screenshot reprocess " + priorStatus)
			if err != nil {
				return err
			}
			var originalID, priorProposalID string
			if err := app.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,category_id,source_confidence,classification_confidence,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',54000,'IDR',$2,$3,.9,.9,now()) RETURNING id`, f.householdID, screenshotRowTime().Add(-100*time.Hour), f.categoryID).Scan(&originalID); err != nil {
				return err
			}
			link := "matched_transaction_id"
			if priorKey == "merged_into" {
				link, priorKey = "merged_into", "primary"
			}
			if _, err := app.pool.Exec(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,confidence,proposal_status,metadata_json) VALUES($1,$2,'legacy-garbage','EXPENSE',54000,'IDR',$3,.9,'REJECTED','{"matched_transaction_id":"not-a-uuid"}')`, f.householdID, f.sourceID, screenshotRowTime()); err != nil {
				return err
			}
			if err := app.pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,confidence,proposal_status,metadata_json) VALUES($1,$2,$7,'EXPENSE',54000,'IDR',$3,.9,$4,jsonb_build_object('document_id',$5::uuid,'row_index',0,$8::text,$6::uuid)) RETURNING id`, f.householdID, f.sourceID, screenshotRowTime(), priorStatus, f.documentID, originalID, priorKey, link).Scan(&priorProposalID); err != nil {
				return err
			}
			categoryID := f.categoryID
			row := f.dataRow("EXPENSE", "54000", "Indomaret")
			row.Value.Direction = "OUT"
			row.CategoryID, row.CategoryDecided = &categoryID, true
			if err := doc1True("fixture_autoconfirmable", row.autoConfirmable()); err != nil {
				return err
			}
			if err := (&Processor{pool: app.pool}).persistScreenshot(ctx, f.documentID, f.householdID, f.sourceID, "TRANSACTION_HISTORY_SCREENSHOT", screenshotExtraction{Confidence: .95}, "test-model", []validatedScreenshotRow{row}); err != nil {
				return err
			}
			var confirmed, total, evidenceOnOriginal, openReviews int
			if err := app.pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status='CONFIRMED'),count(*) FROM transaction WHERE household_id=$1`, f.householdID).Scan(&confirmed, &total); err != nil {
				return err
			}
			if err := doc1Fail("reprocess_confirmed", confirmed, 1); err != nil {
				return err
			}
			if err := app.pool.QueryRow(ctx, `SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1 AND source_event_id=$2`, originalID, f.sourceID).Scan(&evidenceOnOriginal); err != nil {
				return err
			}
			if err := app.pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE household_id=$1 AND review_type='POSSIBLE_DUPLICATE' AND status IN ('OPEN','PENDING_SEND')`, f.householdID).Scan(&openReviews); err != nil {
				return err
			}
			var carried bool
			if err := app.pool.QueryRow(ctx, `SELECT COALESCE(decision->'knownFacts'->'prior_match_transaction_ids' ? $2,false) FROM review_item WHERE household_id=$1 AND review_type='POSSIBLE_DUPLICATE'`, f.householdID, originalID).Scan(&carried); err != nil {
				return err
			}
			if err := doc1True("review_carries_prior", carried); err != nil {
				return err
			}
			if err := doc1True("linked_or_reviewed", evidenceOnOriginal != 0 || openReviews != 0); err != nil {
				return err
			}
		}
		return nil
	case "TestScreenshotReprocessMissingAmountKeepsPriorMatch":
		for _, tc := range []struct {
			priorType string
			offered   bool
		}{{"EXPENSE", true}, {"INCOME", false}} {
			if err := doc1ReprocessMissingAmount(app, tc.priorType, tc.offered); err != nil {
				return err
			}
		}
		return nil
	}
	return tearhost.Assert("unknown_autoconfirm_case", c)
}

func doc1ReprocessMissingAmount(app *doc1App, priorType string, offered bool) error {
	ctx := app.ctx
	f, err := app.seedScreenshot("Screenshot reprocess missing amount " + priorType)
	if err != nil {
		return err
	}
	var originalID, userID string
	if err := app.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,category_id,source_confidence,classification_confidence,confirmed_at) VALUES($1,$4,'CONFIRMED',54000,'IDR',$2,$3,.9,.9,now()) RETURNING id`, f.householdID, screenshotRowTime().Add(-100*time.Hour), f.categoryID, priorType).Scan(&originalID); err != nil {
		return err
	}
	if _, err := app.pool.Exec(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,confidence,proposal_status,metadata_json) VALUES($1,$2,'primary','EXPENSE',54000,'IDR',$3,.9,'MERGED',jsonb_build_object('document_id',$4::uuid,'row_index',0,'matched_transaction_id',$5::uuid))`, f.householdID, f.sourceID, screenshotRowTime(), f.documentID, originalID); err != nil {
		return err
	}
	categoryID := f.categoryID
	row := f.dataRow("EXPENSE", "54000", "Indomaret")
	row.Value.Amount = nil
	row.Value.Direction, row.Value.CategorySlug = "OUT", &f.categorySlug
	row.CategoryID, row.CategoryDecided = &categoryID, true
	if err := f.persist([]validatedScreenshotRow{row}); err != nil {
		return err
	}
	var proposalID, reviewID string
	if err := app.pool.QueryRow(ctx, `SELECT p.id::text,ri.id::text,(SELECT user_id::text FROM telegram_identity WHERE household_id=p.household_id LIMIT 1) FROM transaction_proposal p JOIN review_item ri ON ri.proposal_id=p.id WHERE p.source_event_id=$1 AND ri.review_type='MISSING_AMOUNT'`, f.sourceID).Scan(&proposalID, &reviewID, &userID); err != nil {
		return err
	}
	amountIDR := "58000"
	result, err := doc1ResolveMissingAmount(app, f, proposalID, reviewID, userID, reviewdomain.MissingAmountCommand{AmountIDR: &amountIDR})
	if err != nil {
		return err
	}
	var confirmed int
	if err := app.pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1 AND status='CONFIRMED'`, f.householdID).Scan(&confirmed); err != nil {
		return err
	}
	if err := doc1Fail("no_duplicate_confirmed", confirmed, 1); err != nil {
		return err
	}
	var status string
	var carried bool
	if err := app.pool.QueryRow(ctx, `SELECT t.status,COALESCE(ri.decision->'knownFacts'->'prior_match_transaction_ids' ? $2,false) FROM transaction t JOIN review_item ri ON ri.transaction_id=t.id AND ri.review_type='POSSIBLE_DUPLICATE' AND ri.status='OPEN' WHERE t.id=$1`, result.TransactionID, originalID).Scan(&status, &carried); err != nil {
		return err
	}
	if err := doc1Fail("new_row_status", status, "NEEDS_REVIEW"); err != nil {
		return err
	}
	return doc1Fail("prior_match_offered", carried, offered)
}

func init() {
	RegisterTear(doc1CaseDef("doc1-autoconfirm", []string{
		"TestScreenshotRowWithUnresolvedCandidatesStaysInReview",
		"TestScreenshotWriteRetriesWhenANonChosenCandidateVanished",
		"TestScreenshotMissingAmountReviewFinalizesWithoutSentinel",
		"TestScreenshotMissingAmountDuplicateAmbiguousMerchantKeepsMerchantGap",
		"TestScreenshotMissingAmountCanBeIgnoredWithoutInventingAmount",
		"TestMissingAmountIncomeProjectsAndKeepsDuplicateReview",
		"TestScreenshotRowAutoConfirmKillSwitchGatesConfirmation",
		"TestScreenshotRowsAutoConfirmClearRowsOnly",
		"TestScreenshotBatchWithOnlyClearRowsNeedsNoReview",
		"TestScreenshotReprocessWithPriorMatchNeverAutoConfirmsNewRow",
		"TestScreenshotReprocessMissingAmountKeepsPriorMatch",
	}, 1, doc1RunAutoConfirmCase))
}
