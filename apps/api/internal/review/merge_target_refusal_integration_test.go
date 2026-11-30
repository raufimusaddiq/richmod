package review

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/api/internal/auth"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func TestWebReviewRoutesRefuseActiveMergeTarget(t *testing.T) {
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
	defer pool.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	stamp := testsupport.UniqueStamp()
	var household, user, target, item, duplicate string
	must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("web merge target %d", stamp)).Scan(&household))
	must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("web-merge-target-%d@example.test", stamp)).Scan(&user))
	principal := auth.Principal{UserID: user, HouseholdID: household, HasHousehold: true}
	must(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,counterparty_name) VALUES($1,'EXPENSE','NEEDS_REVIEW',75000,now(),'Toko') RETURNING id`, household).Scan(&target))
	must(pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN','{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","allowedActions":["MERGE_EXISTING","CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, household, target).Scan(&item))
	must(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,counterparty_name,voided_at) VALUES($1,'EXPENSE','VOIDED',75000,now(),'Toko',now()) RETURNING id`, household).Scan(&duplicate))
	_, err = pool.Exec(ctx, `INSERT INTO reconciliation_merge(household_id,source_transaction_id,target_transaction_id,status,created_by_user_id) VALUES($1,$2,$3,'ACTIVE',$4)`, household, duplicate, target, user)
	must(err)
	h := NewHandler(pool)
	call := func(path, id, body string, handler http.HandlerFunc) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		r.SetPathValue("id", id)
		r = r.WithContext(auth.ContextWithPrincipal(r.Context(), principal))
		w := httptest.NewRecorder()
		handler(w, r)
		return w
	}
	snapshot := func() string {
		var s string
		must(pool.QueryRow(ctx, `SELECT t.status||'/'||ri.status||'/'||(SELECT count(*) FROM audit_log WHERE entity_id=t.id)::text FROM transaction t JOIN review_item ri ON ri.transaction_id=t.id WHERE t.id=$1`, target).Scan(&s))
		return s
	}
	before := snapshot()
	for name, w := range map[string]*httptest.ResponseRecorder{
		"resolve IGNORE":     call("/api/v1/reviews/"+item+"/resolve", item, `{"action":"IGNORE"}`, h.Resolve),
		"reject transaction": call("/api/v1/reviews/"+target+"/reject", target, ``, h.Reject),
	} {
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"code":"MERGE_TARGET"`) {
			t.Fatalf("%s: status=%d body=%s", name, w.Code, w.Body)
		}
		if after := snapshot(); after != before {
			t.Fatalf("%s mutated: %s -> %s", name, before, after)
		}
	}
}

func TestWebMergeRefusesASourceThatCarriesASalaryEvent(t *testing.T) {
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
	defer pool.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	stamp := testsupport.UniqueStamp()
	var household, user, source, target, sourceEvent, salarySource string
	must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("web merge salary %d", stamp)).Scan(&household))
	must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("web-merge-salary-%d@example.test", stamp)).Scan(&user))
	principal := auth.Principal{UserID: user, HouseholdID: household, HasHousehold: true}
	must(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,counterparty_name) VALUES($1,'INCOME','NEEDS_REVIEW',75000,now(),'Kantor') RETURNING id`, household).Scan(&source))
	must(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,counterparty_name,confirmed_at) VALUES($1,'INCOME','CONFIRMED',75000,now(),'Kantor',now()) RETURNING id`, household).Scan(&target))
	_, err = pool.Exec(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN','{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","allowedActions":["MERGE_EXISTING","CONFIRM_REVIEW","IGNORE"]}'::jsonb)`, household, source)
	must(err)
	must(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'PROCESSED') RETURNING id`, household, fmt.Sprintf("web-merge-salary-%d", stamp), []byte(fmt.Sprint(stamp))).Scan(&sourceEvent))
	must(pool.QueryRow(ctx, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Kantor','kantor',true) RETURNING id`, household, user).Scan(&salarySource))
	_, err = pool.Exec(ctx, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,currency,transaction_id,status,source_event_id) VALUES($1,$2,'2026-01-01',current_date,75000,'IDR',$3,'VOIDED',$4)`, salarySource, household, source, sourceEvent)
	must(err)
	r := httptest.NewRequest(http.MethodPost, "/api/v1/reviews/"+source+"/merge", strings.NewReader(`{"targetTransactionId":"`+target+`"}`))
	r.SetPathValue("id", source)
	r = r.WithContext(auth.ContextWithPrincipal(r.Context(), principal))
	w := httptest.NewRecorder()
	NewHandler(pool).Merge(w, r)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"code":"MERGE_SOURCE_SALARY"`) {
		t.Fatalf("merge of a salary transaction: status=%d body=%s", w.Code, w.Body)
	}
	var status string
	var merges int
	must(pool.QueryRow(ctx, `SELECT t.status,(SELECT count(*) FROM reconciliation_merge WHERE source_transaction_id=t.id) FROM transaction t WHERE t.id=$1`, source).Scan(&status, &merges))
	if status != "NEEDS_REVIEW" || merges != 0 {
		t.Fatalf("refused merge left status %s and %d merges", status, merges)
	}
}

func TestUnmergeReopensTheSourceProposalAfterTheTargetIsConfirmed(t *testing.T) {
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
	defer pool.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	stamp := testsupport.UniqueStamp()
	var household, user string
	must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("unmerge after confirm %d", stamp)).Scan(&household))
	must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("unmerge-after-confirm-%d@example.test", stamp)).Scan(&user))
	_, err = pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, household, user)
	must(err)
	stage := func(key string) (string, string) {
		t.Helper()
		var event string
		must(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSED') RETURNING id`, household, fmt.Sprintf("%s-%d", key, stamp), []byte(fmt.Sprintf("%s-%d", key, stamp))).Scan(&event))
		var transactionID string
		must(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at) VALUES($1,'INCOME','NEEDS_REVIEW',10000,'IDR',now()) RETURNING id`, household).Scan(&transactionID))
		var proposalID string
		must(pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,currency,transaction_at,confidence,proposal_status) VALUES($1,$2,'INCOME',10000,'IDR',now(),0.9,'NEEDS_REVIEW') RETURNING id`, household, event).Scan(&proposalID))
		_, err := pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'TRANSACTION_SCREENSHOT',jsonb_build_object('proposal_id',$3::text))`, transactionID, event, proposalID)
		must(err)
		return transactionID, proposalID
	}
	source, sourceProposal := stage("source")
	target, _ := stage("target")
	decision := fmt.Sprintf(`{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","allowedActions":["MERGE_EXISTING","CONFIRM_REVIEW","IGNORE"],"knownFacts":{"prior_match_transaction_ids":["%s"]}}`, target)
	var item string
	must(pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN',$3::jsonb) RETURNING id`, household, source, decision).Scan(&item))
	tx, err := pool.Begin(ctx)
	must(err)
	merge, err := reviewdomain.MergeDuplicateReview(ctx, tx, reviewdomain.DuplicateCommand{HouseholdID: household, ActorUserID: user, TransactionID: source, TargetTransactionID: target, ReviewItemID: item})
	if err != nil {
		tx.Rollback(ctx)
		t.Fatalf("merge: %v", err)
	}
	must(tx.Commit(ctx))
	tx, err = pool.Begin(ctx)
	must(err)
	if _, err := reviewdomain.ConfirmTransactionReview(ctx, tx, reviewdomain.ConfirmCommand{HouseholdID: household, ActorUserID: user, TransactionID: target, Action: "CONFIRM_REVIEW", ResolveReview: true}); err != nil {
		tx.Rollback(ctx)
		t.Fatalf("confirm target: %v", err)
	}
	must(tx.Commit(ctx))
	r := httptest.NewRequest(http.MethodPost, "/api/v1/reconciliation-merges/"+merge.MergeID+"/unmerge", nil)
	r.SetPathValue("id", merge.MergeID)
	r = r.WithContext(auth.ContextWithPrincipal(r.Context(), auth.Principal{UserID: user, HouseholdID: household, HasHousehold: true}))
	w := httptest.NewRecorder()
	NewHandler(pool).Unmerge(w, r)
	if w.Code != http.StatusNoContent {
		t.Fatalf("unmerge: status=%d body=%s", w.Code, w.Body)
	}
	var transactionStatus, proposalStatus string
	must(pool.QueryRow(ctx, `SELECT t.status,p.proposal_status FROM transaction t JOIN transaction_proposal p ON p.id=$2 WHERE t.id=$1`, source, sourceProposal).Scan(&transactionStatus, &proposalStatus))
	if transactionStatus != "NEEDS_REVIEW" || proposalStatus != "NEEDS_REVIEW" {
		t.Fatalf("unmerge left source=%s proposal=%s", transactionStatus, proposalStatus)
	}
}
