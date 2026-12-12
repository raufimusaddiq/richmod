package reviewdomain

import (
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func rdcDisputeCases() []rdcCase {
	return []rdcCase{
		{"stages-then-human-confirmation-supersedes-link-without-losing-evidence", func(t *rdcT, app *rdaApp) {
			ctx, pool := app.ctx, app.pool
			f := rdcSeedMergedScreenshot(t, ctx, pool, "confirm")
			staged, item, request := rdcStageDispute(t, ctx, pool, f)
			if !staged.Created || staged.Status != "NEEDS_REVIEW" {
				t.Fatalf("staged=%#v", staged)
			}
			var originalStatus, proposalStatus string
			if err := pool.QueryRow(ctx, `SELECT t.status,p.proposal_status FROM transaction t,transaction_proposal p WHERE t.id=$1 AND p.id=$2`, f.original, f.proposal).Scan(&originalStatus, &proposalStatus); err != nil || originalStatus != "CONFIRMED" || proposalStatus != "MERGED" {
				t.Fatalf("staging mutated original: %v %s %s", err, originalStatus, proposalStatus)
			}
			var confirmedCount int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1 AND status='CONFIRMED'`, f.household).Scan(&confirmedCount); err != nil || confirmedCount != 1 {
				t.Fatalf("staging must not confirm a second transaction: %v %d", err, confirmedCount)
			}
			again, _, _ := rdcStageDispute(t, ctx, pool, f)
			if again.Created || again.TransactionID != staged.TransactionID {
				t.Fatalf("retry staged again: %#v", again)
			}
			generic := func(run func(tx pgx.Tx) error) error {
				tx, err := pool.Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer tx.Rollback(ctx)
				return run(tx)
			}
			if err := generic(func(tx pgx.Tx) error {
				_, e := ConfirmTransactionReview(ctx, tx, ConfirmCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: staged.TransactionID, Action: "CONFIRM_REVIEW"})
				return e
			}); !errors.Is(err, ErrEvidenceDisputeConfirmationRequired) {
				t.Fatalf("generic confirm err=%v", err)
			}
			if err := generic(func(tx pgx.Tx) error {
				_, e := MergeDuplicateReview(ctx, tx, DuplicateCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: staged.TransactionID, TargetTransactionID: f.original})
				return e
			}); !errors.Is(err, ErrEvidenceDisputeConfirmationRequired) {
				t.Fatalf("generic merge err=%v", err)
			}
			other := rdcSeedMergedScreenshot(t, ctx, pool, "other")
			if err := generic(func(tx pgx.Tx) error {
				_, e := StageEvidenceDispute(ctx, tx, EvidenceDisputeCommand{HouseholdID: other.household, ActorUserID: other.user, DocumentID: f.document, SourceEventID: f.source})
				return e
			}); !errors.Is(err, ErrEvidenceDisputeInvalid) {
				t.Fatalf("cross-household stage err=%v", err)
			}
			if err := generic(func(tx pgx.Tx) error {
				return ResolveEvidenceDispute(ctx, tx, EvidenceDisputeCommand{HouseholdID: other.household, ActorUserID: other.user, TransactionID: staged.TransactionID, ReviewItemID: item, RequestID: request}, true)
			}); !errors.Is(err, ErrAlreadyResolved) {
				t.Fatalf("cross-household resolve err=%v", err)
			}
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if err := ResolveEvidenceDispute(ctx, tx, EvidenceDisputeCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: staged.TransactionID, ReviewItemID: item, RequestID: request}, true); err != nil {
				tx.Rollback(ctx)
				t.Fatalf("confirm dispute: %v", err)
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			var newStatus, linkStatus, origProposal string
			var activeScreenshotLinks, totalScreenshotLinks, confirmed int
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			must(pool.QueryRow(ctx, `SELECT status FROM transaction WHERE id=$1`, staged.TransactionID).Scan(&newStatus))
			must(pool.QueryRow(ctx, `SELECT metadata_json->>'link_status' FROM transaction_evidence WHERE id=$1`, f.evidence).Scan(&linkStatus))
			must(pool.QueryRow(ctx, `SELECT proposal_status FROM transaction_proposal WHERE id=$1`, f.proposal).Scan(&origProposal))
			must(pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE COALESCE(metadata_json->>'link_status','ACTIVE')='ACTIVE'),count(*) FROM transaction_evidence WHERE source_event_id=$1 AND evidence_type='TRANSACTION_SCREENSHOT'`, f.source).Scan(&activeScreenshotLinks, &totalScreenshotLinks))
			must(pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1 AND status='CONFIRMED'`, f.household).Scan(&confirmed))
			if newStatus != "CONFIRMED" || linkStatus != "SUPERSEDED" || origProposal != "MERGED" || activeScreenshotLinks != 1 || totalScreenshotLinks != 2 || confirmed != 2 {
				t.Fatalf("new=%s link=%s proposal=%s active=%d total=%d confirmed=%d", newStatus, linkStatus, origProposal, activeScreenshotLinks, totalScreenshotLinks, confirmed)
			}
			if err := generic(func(tx pgx.Tx) error {
				return ResolveEvidenceDispute(ctx, tx, EvidenceDisputeCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: staged.TransactionID, ReviewItemID: item, RequestID: request}, true)
			}); !errors.Is(err, ErrAlreadyResolved) {
				t.Fatalf("repeat confirm err=%v", err)
			}
		}},
		{"reject-keeps-original-link-and-records-nothing", func(t *rdcT, app *rdaApp) {
			ctx, pool := app.ctx, app.pool
			f := rdcSeedMergedScreenshot(t, ctx, pool, "reject")
			staged, item, request := rdcStageDispute(t, ctx, pool, f)
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if err := ResolveEvidenceDispute(ctx, tx, EvidenceDisputeCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: staged.TransactionID, ReviewItemID: item, RequestID: request}, false); err != nil {
				tx.Rollback(ctx)
				t.Fatalf("reject: %v", err)
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			var stagedStatus string
			var activeLinks, confirmed int
			if err := pool.QueryRow(ctx, `SELECT status FROM transaction WHERE id=$1`, staged.TransactionID).Scan(&stagedStatus); err != nil {
				t.Fatal(err)
			}
			if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE COALESCE(metadata_json->>'link_status','ACTIVE')='ACTIVE' AND transaction_id=$2) FROM transaction_evidence WHERE source_event_id=$1 AND evidence_type='TRANSACTION_SCREENSHOT'`, f.source, f.original).Scan(&activeLinks); err != nil {
				t.Fatal(err)
			}
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1 AND status='CONFIRMED'`, f.household).Scan(&confirmed); err != nil {
				t.Fatal(err)
			}
			if stagedStatus != "VOIDED" || activeLinks != 1 || confirmed != 1 {
				t.Fatalf("staged=%s activeOriginalLinks=%d confirmed=%d", stagedStatus, activeLinks, confirmed)
			}
		}},
		{"fails-closed-for-multi-row", func(t *rdcT, app *rdaApp) {
			ctx, pool := app.ctx, app.pool
			f := rdcSeedMergedScreenshot(t, ctx, pool, "multirow")
			if _, err := pool.Exec(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,confidence,proposal_status,metadata_json) VALUES($1,$2,'row-002','EXPENSE',9000,'IDR',now(),.9,'NEEDS_REVIEW',jsonb_build_object('document_id',$3::uuid,'row_index',1))`, f.household, f.source, f.document); err != nil {
				t.Fatal(err)
			}
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if _, err = StageEvidenceDispute(ctx, tx, EvidenceDisputeCommand{HouseholdID: f.household, ActorUserID: f.user, DocumentID: f.document, SourceEventID: f.source}); !errors.Is(err, ErrEvidenceDisputeInvalid) {
				t.Fatalf("multi-row dispute err=%v", err)
			}
		}},
		{"refuses-income-rows", func(t *rdcT, app *rdaApp) {
			ctx, pool := app.ctx, app.pool
			f := rdcSeedMergedScreenshot(t, ctx, pool, "income")
			if _, err := pool.Exec(ctx, `UPDATE transaction_proposal SET proposed_type='INCOME' WHERE id=$1`, f.proposal); err != nil {
				t.Fatal(err)
			}
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if _, err = StageEvidenceDispute(ctx, tx, EvidenceDisputeCommand{HouseholdID: f.household, ActorUserID: f.user, DocumentID: f.document, SourceEventID: f.source}); !errors.Is(err, ErrEvidenceDisputeInvalid) {
				t.Fatalf("INCOME dispute err=%v, want ErrEvidenceDisputeInvalid", err)
			}
		}},
		{"confirm-requires-a-valid-household-category", func(t *rdcT, app *rdaApp) {
			ctx, pool := app.ctx, app.pool
			f := rdcSeedMergedScreenshot(t, ctx, pool, "needs-category")
			unresolved := f
			unresolved.category = ""
			staged, item, request := rdcStageDispute(t, ctx, pool, unresolved)
			foreign := rdcSeedMergedScreenshot(t, ctx, pool, "foreign-category")
			resolve := func(category string) error {
				tx, err := pool.Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer tx.Rollback(ctx)
				if err := ResolveEvidenceDispute(ctx, tx, EvidenceDisputeCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: staged.TransactionID, ReviewItemID: item, RequestID: request, CategoryID: category}, true); err != nil {
					return err
				}
				return tx.Commit(ctx)
			}
			for name, category := range map[string]string{"no category": "", "another household's category": foreign.category} {
				err := resolve(category)
				if name == "no category" && !errors.Is(err, ErrMissingCategory) || name != "no category" && !errors.Is(err, ErrInvalidCandidate) {
					t.Fatalf("%s: err=%v", name, err)
				}
				var status, link string
				if err := pool.QueryRow(ctx, `SELECT t.status,COALESCE(e.metadata_json->>'link_status','ACTIVE') FROM transaction t,transaction_evidence e WHERE t.id=$1 AND e.id=$2`, staged.TransactionID, f.evidence).Scan(&status, &link); err != nil {
					t.Fatal(err)
				}
				if status != "NEEDS_REVIEW" || link != "ACTIVE" {
					t.Fatalf("%s mutated state: %s/%s", name, status, link)
				}
			}
			if err := resolve(f.category); err != nil {
				t.Fatalf("household-chosen category: %v", err)
			}
			var category string
			var classification *float64
			var merchant *string
			if err := pool.QueryRow(ctx, `SELECT category_id::text,classification_confidence::float8,merchant_id::text FROM transaction WHERE id=$1`, staged.TransactionID).Scan(&category, &classification, &merchant); err != nil {
				t.Fatal(err)
			}
			if category != f.category || classification == nil || *classification != 1 || merchant == nil {
				t.Fatalf("category=%s classification=%v merchant=%v", category, classification, merchant)
			}
		}},
		{"source-stays-in-review-until-it-resolves", func(t *rdcT, app *rdaApp) {
			ctx, pool := app.ctx, app.pool
			f := rdcSeedMergedScreenshot(t, ctx, pool, "source")
			var reply string
			if err := pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED') RETURNING id::text`, f.household, fmt.Sprintf("reply-%s-%d", f.source, testsupport.UniqueStamp()), []byte(fmt.Sprintf("reply-%d", testsupport.UniqueStamp()))).Scan(&reply); err != nil {
				t.Fatal(err)
			}
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			staged, err := StageEvidenceDispute(ctx, tx, EvidenceDisputeCommand{HouseholdID: f.household, ActorUserID: f.user, DocumentID: f.document, SourceEventID: reply, CategoryID: f.category})
			if err != nil {
				tx.Rollback(ctx)
				t.Fatalf("stage: %v", err)
			}
			var item, request string
			if err = tx.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN','{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id::text`, f.household, staged.TransactionID).Scan(&item); err != nil {
				tx.Rollback(ctx)
				t.Fatal(err)
			}
			if err = tx.QueryRow(ctx, `INSERT INTO review_request(household_id,review_item_id,transaction_id,review_type,status) VALUES($1,$2,$3,'POSSIBLE_DUPLICATE','OPEN') RETURNING id::text`, f.household, item, staged.TransactionID).Scan(&request); err != nil {
				tx.Rollback(ctx)
				t.Fatal(err)
			}
			if err = SettleEvidenceDisputeSource(ctx, tx, f.household, reply); err != nil {
				tx.Rollback(ctx)
				t.Fatal(err)
			}
			if err = tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			if got := rdcDisputeSourceStatus(t, ctx, pool, reply); got != "NEEDS_REVIEW" {
				t.Fatalf("reply source while the dispute review is open = %s", got)
			}
			tx, err = pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if err = ResolveEvidenceDispute(ctx, tx, EvidenceDisputeCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: staged.TransactionID, ReviewItemID: item, RequestID: request}, true); err != nil {
				tx.Rollback(ctx)
				t.Fatalf("confirm: %v", err)
			}
			if err = tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			if got := rdcDisputeSourceStatus(t, ctx, pool, reply); got != "PROCESSED" {
				t.Fatalf("reply source after the dispute resolves = %s", got)
			}
		}},
	}
}

func init() {
	RegisterTear(rdcCaseDef("rdc-evidence-dispute", rdcDisputeCases(), 3, 10))
}
