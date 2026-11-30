package reviewdomain

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func TestConfirmingMergeTargetKeepsSourceProposalMerged(t *testing.T) {
	t.Parallel()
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
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	stamp := testsupport.UniqueStamp()
	var house, user string
	must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("merge target proposal %d", stamp)).Scan(&house))
	must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("merge-target-%d@example.test", stamp)).Scan(&user))
	_, err = pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, house, user)
	must(err)

	stage := func(tx, at string) (string, string, string) {
		t.Helper()
		var event string
		must(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSED') RETURNING id`, house, fmt.Sprintf("%s-%d", at, stamp), []byte(fmt.Sprintf("%s-%d", at, stamp))).Scan(&event))
		var transactionID string
		must(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at) VALUES($1,'INCOME','NEEDS_REVIEW',10000,'IDR',now()) RETURNING id`, house).Scan(&transactionID))
		var proposalID string
		must(pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,currency,transaction_at,confidence,proposal_status) VALUES($1,$2,'INCOME',10000,'IDR',now(),0.9,'NEEDS_REVIEW') RETURNING id`, house, event).Scan(&proposalID))
		_, err := pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'TRANSACTION_SCREENSHOT',jsonb_build_object('proposal_id',$3::text))`, transactionID, event, proposalID)
		must(err)
		return transactionID, proposalID, event
	}
	source, sourceProposal, _ := stage("source", "source")
	target, targetProposal, _ := stage("target", "target")
	decision := fmt.Sprintf(`{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","allowedActions":["MERGE_EXISTING","CONFIRM_REVIEW","IGNORE"],"knownFacts":{"prior_match_transaction_ids":["%s"]}}`, target)
	var item string
	must(pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN',$3::jsonb) RETURNING id`, house, source, decision).Scan(&item))

	tx, err := pool.Begin(ctx)
	must(err)
	if _, err := MergeDuplicateReview(ctx, tx, DuplicateCommand{HouseholdID: house, ActorUserID: user, TransactionID: source, TargetTransactionID: target, ReviewItemID: item}); err != nil {
		tx.Rollback(ctx)
		t.Fatalf("merge: %v", err)
	}
	must(tx.Commit(ctx))

	tx, err = pool.Begin(ctx)
	must(err)
	if _, err := ConfirmTransactionReview(ctx, tx, ConfirmCommand{HouseholdID: house, ActorUserID: user, TransactionID: target, Action: "CONFIRM_REVIEW", ResolveReview: true}); err != nil {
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
}
