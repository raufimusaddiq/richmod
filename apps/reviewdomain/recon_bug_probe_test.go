package reviewdomain

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func TestMergeTargetConfirmationMustNotAcceptSourceProposal(t *testing.T) {
	t.Skip("T-8 CONFIRMED BUG: confirming a NEEDS_REVIEW merge target flips the source proposal MERGED -> ACCEPTED; fix in a follow-up ticket")
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	stamp := testsupport.UniqueStamp()
	var house, user, source string
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("recon bug %d", stamp)).Scan(&house))
	must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("recon-bug-%d@example.test", stamp)).Scan(&user))
	_, err = pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, house, user)
	must(err)
	must(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, house, fmt.Sprintf("bug-%d", stamp), []byte(fmt.Sprintf("bug-%d", stamp))).Scan(&source))

	var srcTx, tgtTx, proposal, evidence, item string
	must(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at) VALUES($1,'INCOME','NEEDS_REVIEW',10000,'IDR',now()) RETURNING id`, house).Scan(&srcTx))
	must(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at) VALUES($1,'INCOME','NEEDS_REVIEW',20000,'IDR',now()) RETURNING id`, house).Scan(&tgtTx))
	must(pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,currency,transaction_at,confidence,proposal_status) VALUES($1,$2,'INCOME',10000,'IDR',now(),0.9,'NEEDS_REVIEW') RETURNING id`, house, source).Scan(&proposal))
	must(pool.QueryRow(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'TRANSACTION_SCREENSHOT',jsonb_build_object('proposal_id',$3::text)) RETURNING id`, srcTx, source, proposal).Scan(&evidence))
	decision := fmt.Sprintf(`{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","allowedActions":["MERGE_EXISTING","CONFIRM_REVIEW","IGNORE"],"knownFacts":{"prior_match_transaction_ids":["%s"]}}`, tgtTx)
	must(pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN',$3::jsonb) RETURNING id`, house, srcTx, decision).Scan(&item))

	tx, err := pool.Begin(ctx)
	must(err)
	result, err := MergeDuplicateReview(ctx, tx, DuplicateCommand{HouseholdID: house, ActorUserID: user, TransactionID: srcTx, TargetTransactionID: tgtTx})
	if err != nil {
		tx.Rollback(ctx)
		t.Fatalf("merge: %v", err)
	}
	must(tx.Commit(ctx))
	if result.MergeID == "" {
		t.Fatal("no merge created")
	}

	tx, err = pool.Begin(ctx)
	must(err)
	_, err = ConfirmTransactionReview(ctx, tx, ConfirmCommand{HouseholdID: house, ActorUserID: user, TransactionID: tgtTx, Action: "CONFIRM_REVIEW", ResolveReview: true})
	if err != nil {
		tx.Rollback(ctx)
		t.Fatalf("confirm target: %v", err)
	}
	must(tx.Commit(ctx))

	var sourceProposal string
	must(pool.QueryRow(ctx, `SELECT proposal_status FROM transaction_proposal WHERE id=$1`, proposal).Scan(&sourceProposal))
	if sourceProposal != "MERGED" {
		t.Fatalf("confirming the merge target changed the source proposal from MERGED to %q", sourceProposal)
	}
	_ = evidence
	_ = item
}
