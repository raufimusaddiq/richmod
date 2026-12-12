package reviewdomain

import (
	"errors"
	"fmt"
	"time"
)

func rdcMergeCases() []rdcCase {
	return []rdcCase{
		{"carried-prior-match-outside-amount-and-window", func(t *rdcT, app *rdaApp) {
			ctx, pool := app.ctx, app.pool
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			f := rdcNewFixture(t, app)
			var otherHousehold string
			must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("prior merge other %s", f.user)).Scan(&otherHousehold))
			insert := func(h, status string, amount int, ago string) string {
				var id string
				must(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,confirmed_at) VALUES($1,'EXPENSE',$2,$3,'IDR',now()-$4::interval,'Indomaret',CASE WHEN $2='CONFIRMED' THEN now() END) RETURNING id`, h, status, amount, ago).Scan(&id))
				return id
			}
			source := insert(f.household, "NEEDS_REVIEW", 57500, "1 hour")
			carried := insert(f.household, "CONFIRMED", 58000, "200 hours")
			bystander := insert(f.household, "CONFIRMED", 59000, "210 hours")
			foreign := insert(otherHousehold, "CONFIRMED", 58000, "200 hours")
			decision := fmt.Sprintf(`{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","allowedActions":["MERGE_EXISTING","CONFIRM_REVIEW","IGNORE"],"knownFacts":{"prior_match_transaction_ids":["%s","%s"]}}`, carried, foreign)
			var item string
			must(pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN',$3::jsonb) RETURNING id`, f.household, source, decision).Scan(&item))
			merge := func(target string) error {
				tx, err := pool.Begin(ctx)
				must(err)
				defer tx.Rollback(ctx)
				if _, err := MergeDuplicateReview(ctx, tx, DuplicateCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: source, TargetTransactionID: target, ReviewItemID: item}); err != nil {
					return err
				}
				return tx.Commit(ctx)
			}
			for name, target := range map[string]string{"drifted but not carried": bystander, "carried id of another household": foreign} {
				if err := merge(target); !errors.Is(err, ErrDuplicateTargetInvalid) {
					t.Fatalf("%s must be refused: %v", name, err)
				}
			}
			must(merge(carried))
			var status string
			must(pool.QueryRow(ctx, `SELECT status FROM transaction WHERE id=$1`, source).Scan(&status))
			if status != "VOIDED" {
				t.Fatalf("source status after merge = %s", status)
			}
		}},
		{"confirming-merge-target-keeps-source-proposal-merged", func(t *rdcT, app *rdaApp) {
			ctx, pool := app.ctx, app.pool
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			f := rdcNewFixture(t, app)
			_, err := pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, f.household, f.user)
			must(err)
			stage := func(at string) (string, string, string) {
				t.Helper()
				var event string
				must(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSED') RETURNING id`, f.household, fmt.Sprintf("%s-%s", at, f.user), []byte(fmt.Sprintf("%s-%s", at, f.user))).Scan(&event))
				var transactionID string
				must(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at) VALUES($1,'INCOME','NEEDS_REVIEW',10000,'IDR',now()) RETURNING id`, f.household).Scan(&transactionID))
				var proposalID string
				must(pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,currency,transaction_at,confidence,proposal_status) VALUES($1,$2,'INCOME',10000,'IDR',now(),0.9,'NEEDS_REVIEW') RETURNING id`, f.household, event).Scan(&proposalID))
				_, err := pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'TRANSACTION_SCREENSHOT',jsonb_build_object('proposal_id',$3::text))`, transactionID, event, proposalID)
				must(err)
				return transactionID, proposalID, event
			}
			source, sourceProposal, _ := stage("source")
			target, targetProposal, _ := stage("target")
			decision := fmt.Sprintf(`{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","allowedActions":["MERGE_EXISTING","CONFIRM_REVIEW","IGNORE"],"knownFacts":{"prior_match_transaction_ids":["%s"]}}`, target)
			var item string
			must(pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN',$3::jsonb) RETURNING id`, f.household, source, decision).Scan(&item))
			tx, err := pool.Begin(ctx)
			must(err)
			if _, err := MergeDuplicateReview(ctx, tx, DuplicateCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: source, TargetTransactionID: target, ReviewItemID: item}); err != nil {
				tx.Rollback(ctx)
				t.Fatalf("merge: %v", err)
			}
			must(tx.Commit(ctx))
			tx, err = pool.Begin(ctx)
			must(err)
			if _, err := ConfirmTransactionReview(ctx, tx, ConfirmCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: target, Action: "CONFIRM_REVIEW", ResolveReview: true}); err != nil {
				tx.Rollback(ctx)
				t.Fatalf("confirm target: %v", err)
			}
			must(tx.Commit(ctx))
			status := func(proposal string) string {
				t.Helper()
				var value string
				must(pool.QueryRow(ctx, `SELECT proposal_status FROM transaction_proposal WHERE id=$1`, proposal).Scan(&value))
				return value
			}
			if got := status(sourceProposal); got != "MERGED" {
				t.Fatalf("confirming the merge target changed the merged source proposal to %q", got)
			}
			if got := status(targetProposal); got != "ACCEPTED" {
				t.Fatalf("confirming the merge target left the target proposal %q", got)
			}
		}},
	}
}

func rdcReviewFactsCases() []rdcCase {
	return []rdcCase{
		{"transfer-requires-chosen-date", func(t *rdcT, app *rdaApp) {
			ctx, pool := app.ctx, app.pool
			for _, classification := range []string{"OWN_ACCOUNT", "HOUSEHOLD_ACCOUNT"} {
				classification := classification
				rdcSub(t, classification, func(t *rdcT) {
					f := rdcSeedMergedScreenshot(t, ctx, pool, "chosen-transfer-date")
					must := func(err error) {
						t.Helper()
						if err != nil {
							t.Fatal(err)
						}
					}
					_, err := pool.Exec(ctx, `UPDATE transaction SET type='INCOME',status='NEEDS_REVIEW',confirmed_at=NULL WHERE id=$1`, f.original)
					must(err)
					_, err = pool.Exec(ctx, `UPDATE transaction_proposal SET proposed_type='INCOME',proposal_status='NEEDS_REVIEW',metadata_json=metadata_json||'{"date_known":false}' WHERE id=$1`, f.proposal)
					must(err)
					tx, err := pool.Begin(ctx)
					must(err)
					_, err = ClassifyTransferReview(ctx, tx, TransferCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: f.original, Classification: classification})
					var missing *ErrMissingFacts
					if !errors.As(err, &missing) || len(missing.Facts) != 1 || missing.Facts[0] != "transaction_at" {
						t.Fatalf("fallback date accepted: %v", err)
					}
					must(tx.Rollback(ctx))
					at := time.Date(2026, 10, 3, 0, 0, 0, 0, time.FixedZone("WIB", 7*3600))
					tx, err = pool.Begin(ctx)
					must(err)
					defer tx.Rollback(ctx)
					_, err = ClassifyTransferReview(ctx, tx, TransferCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: f.original, Classification: classification, TransactionAt: &at})
					must(err)
					must(tx.Commit(ctx))
					var status, kind, provenance string
					var got time.Time
					must(pool.QueryRow(ctx, `SELECT t.status,t.type,t.transaction_at,p.metadata_json->>'date_source' FROM transaction t,transaction_proposal p WHERE t.id=$1 AND p.id=$2`, f.original, f.proposal).Scan(&status, &kind, &got, &provenance))
					if status != "CONFIRMED" || kind != "TRANSFER" || !got.Equal(at) || provenance != "USER" {
						t.Fatalf("status=%s type=%s dateMatches=%v provenance=%s", status, kind, got.Equal(at), provenance)
					}
				})
			}
		}},
		{"transfer-partial-classification-retains-and-revalidates-candidates", func(t *rdcT, app *rdaApp) {
			ctx, pool := app.ctx, app.pool
			for _, choice := range []struct{ classification, kind, purpose, wealthRole string }{
				{"EXPENSE", "EXPENSE", "GENERAL", ""},
				{"INVESTMENT_ACCOUNT", "TRANSFER", "INVESTMENT_CONTRIBUTION", "INVESTMENT"},
				{"ASSET_PURCHASE", "TRANSFER", "ASSET_PURCHASE", "OTHER"},
			} {
				choice := choice
				rdcSub(t, choice.classification, func(t *rdcT) {
					f := rdcSeedMergedScreenshot(t, ctx, pool, "partial-transfer")
					must := func(err error) {
						t.Helper()
						if err != nil {
							t.Fatal(err)
						}
					}
					_, err := pool.Exec(ctx, `UPDATE transaction SET type='UNCLASSIFIED',status='NEEDS_REVIEW',confirmed_at=NULL WHERE id=$1`, f.original)
					must(err)
					_, err = pool.Exec(ctx, `UPDATE transaction_proposal SET proposed_type='UNCLASSIFIED',proposal_status='NEEDS_REVIEW',metadata_json=metadata_json||'{"date_known":false}' WHERE id=$1`, f.proposal)
					must(err)
					_, err = pool.Exec(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'TRANSFER_CLASSIFICATION','OPEN','{"version":1,"reasonCode":"TRANSFER_CLASSIFICATION","missingFacts":["transfer_relationship","transaction_at"],"allowedActions":["CLASSIFY_TRANSFER","IGNORE"]}'::jsonb)`, f.household, f.original)
					must(err)
					var wealth, category string
					if choice.wealthRole != "" {
						must(pool.QueryRow(ctx, `INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Synthetic asset','ASSET','GOLD',$2) RETURNING id`, f.household, choice.wealthRole).Scan(&wealth))
					} else {
						category = f.category
					}
					tx, err := pool.Begin(ctx)
					must(err)
					defer tx.Rollback(ctx)
					partial, err := ClassifyTransferReview(ctx, tx, TransferCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: f.original, Classification: choice.classification, CategoryID: category, WealthAccountID: wealth})
					var missing *ErrMissingFacts
					if !errors.As(err, &missing) || len(missing.Facts) != 1 || missing.Facts[0] != "transaction_at" || partial.Status != "NEEDS_REVIEW" {
						t.Fatalf("partial status=%s err=%v", partial.Status, err)
					}
					must(tx.Commit(ctx))
					at := time.Date(2026, 10, 3, 0, 0, 0, 0, time.FixedZone("WIB", 7*3600))
					if wealth != "" {
						_, err = pool.Exec(ctx, `UPDATE wealth_account SET active=false WHERE id=$1`, wealth)
					} else {
						_, err = pool.Exec(ctx, `UPDATE category SET active=false WHERE id=$1`, category)
					}
					must(err)
					tx, err = pool.Begin(ctx)
					must(err)
					_, err = ConfirmTransactionReview(ctx, tx, ConfirmCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: f.original, TransactionAt: &at, ResolveReview: true})
					fact := "category"
					if wealth != "" {
						fact = "wealth_account"
					}
					if !errors.As(err, &missing) || len(missing.Facts) != 1 || missing.Facts[0] != fact {
						t.Fatalf("inactive candidate must be repairable: got %v; want missing %s", err, fact)
					}
					must(tx.Rollback(ctx))
					if wealth != "" {
						err = pool.QueryRow(ctx, `INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Synthetic replacement asset','ASSET','GOLD',$2) RETURNING id`, f.household, choice.wealthRole).Scan(&wealth)
					} else {
						err = pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Synthetic replacement','replacement') RETURNING id`, f.household).Scan(&category)
					}
					must(err)
					tx, err = pool.Begin(ctx)
					must(err)
					defer tx.Rollback(ctx)
					if wealth != "" {
						_, err = ClassifyTransferReview(ctx, tx, TransferCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: f.original, Classification: choice.classification, WealthAccountID: wealth, TransactionAt: &at})
					} else {
						_, err = ConfirmTransactionReview(ctx, tx, ConfirmCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: f.original, CategorySupplied: true, CategoryID: category, TransactionAt: &at, ResolveReview: true})
					}
					must(err)
					must(tx.Commit(ctx))
					var kind, status, purpose, gotWealth, gotCategory, proposalKind, proposalStatus, proposalChoice string
					must(pool.QueryRow(ctx, `SELECT t.type,t.status,t.purpose,COALESCE(t.related_wealth_account_id::text,''),COALESCE(t.category_id::text,''),p.proposed_type,p.proposal_status,p.metadata_json->>'transfer_classification' FROM transaction t,transaction_proposal p WHERE t.id=$1 AND p.id=$2`, f.original, f.proposal).Scan(&kind, &status, &purpose, &gotWealth, &gotCategory, &proposalKind, &proposalStatus, &proposalChoice))
					if kind != choice.kind || status != "CONFIRMED" || purpose != choice.purpose || gotWealth != wealth || gotCategory != category || proposalKind != choice.kind || proposalStatus != "ACCEPTED" || proposalChoice != choice.classification {
						t.Fatalf("transaction=%s/%s/%s wealthMatches=%v categoryMatches=%v proposal=%s/%s/%s", kind, status, purpose, gotWealth == wealth, gotCategory == category, proposalKind, proposalStatus, proposalChoice)
					}
				})
			}
		}},
	}
}

func init() {
	RegisterTear(rdcCaseDef("rdc-merge", rdcMergeCases(), 2, 10))
	RegisterTear(rdcCaseDef("rdc-review-facts", rdcReviewFactsCases(), 5, 10))
}
