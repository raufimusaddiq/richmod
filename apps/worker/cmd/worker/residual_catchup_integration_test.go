package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/residual"
)

func TestResidualCatchUpIsNotBlockedByAnotherHouseholdsSettledCycle(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	stamp := time.Now().UnixNano()
	seedCycle := func(label string) (household, endEvent string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("%s %d", label, stamp)).Scan(&household); err != nil {
			t.Fatal(err)
		}
		var source string
		if err := pool.QueryRow(ctx, `INSERT INTO salary_source(household_id,employer,normalized_employer,is_primary) VALUES($1,'PT Contoh','pt contoh',true) RETURNING id`, household).Scan(&source); err != nil {
			t.Fatal(err)
		}
		for i, payDate := range []string{"2026-08-25", "2026-09-25"} {
			var sourceEvent, transaction, event string
			if err := pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),'\x01','PROCESSED') RETURNING id`, household, fmt.Sprintf("residual-catchup-%d-%s-%d", stamp, label, i)).Scan(&sourceEvent); err != nil {
				t.Fatal(err)
			}
			if err := pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000000,'IDR',$2::date,now()) RETURNING id`, household, payDate).Scan(&transaction); err != nil {
				t.Fatal(err)
			}
			if err := pool.QueryRow(ctx, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,date_trunc('month',$3::date),$3::date,1000000,$4,'CONFIRMED',$5) RETURNING id`, source, household, payDate, transaction, sourceEvent).Scan(&event); err != nil {
				t.Fatal(err)
			}
			endEvent = event
		}
		return household, endEvent
	}
	householdA, endA := seedCycle("Residual A")
	householdB, endB := seedCycle("Residual B")
	if _, err := pool.Exec(ctx, `INSERT INTO job(type,household_id,status,payload_json,max_attempts,finished_at) VALUES('GENERATE_CYCLE_RESIDUAL_REVIEW',$1,'SUCCEEDED',jsonb_build_object('household_id',$1::uuid,'end_salary_event_id',$2::uuid),5,now())`, householdA, endA); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, residualCatchUpSQL, 10000); err != nil {
		t.Fatalf("catch-up failed: %v", err)
	}
	var jobsA, jobsB int
	if err := pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1),
		(SELECT count(*) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$2 AND status='PENDING' AND household_id=$3)`, endA, endB, householdB).Scan(&jobsA, &jobsB); err != nil {
		t.Fatal(err)
	}
	if jobsA != 1 || jobsB != 1 {
		t.Fatalf("jobs: household A=%d (want its one settled job), household B=%d (want one pending)", jobsA, jobsB)
	}
	if _, err := pool.Exec(ctx, residualCatchUpSQL, 10000); err != nil {
		t.Fatalf("second catch-up failed: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1`, endB).Scan(&jobsB); err != nil || jobsB != 1 {
		t.Fatalf("household B jobs after second pass = %d (%v)", jobsB, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE job SET status='FAILED',finished_at=now() WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1`, endB); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, residualCatchUpSQL, 10000); err != nil {
		t.Fatalf("catch-up after permanent failure failed: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1`, endB).Scan(&jobsB); err != nil || jobsB != 1 {
		t.Fatalf("household B jobs after a FAILED residual review = %d (%v), want no re-enqueue", jobsB, err)
	}
}

func TestPruneTerminalJobsKeepsResidualReviewsAndPrunesTheirDependents(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var household string
	if err := pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("Prune %d", time.Now().UnixNano())).Scan(&household); err != nil {
		t.Fatal(err)
	}
	var terminalJob, residualJob string
	if err := pool.QueryRow(ctx, `INSERT INTO job(type,household_id,status,payload_json,finished_at) VALUES('PROCESS_DOCUMENT',$1,'SUCCEEDED','{}',now()-interval '40 days') RETURNING id`, household).Scan(&terminalJob); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO job(type,household_id,status,payload_json,finished_at) VALUES('GENERATE_CYCLE_RESIDUAL_REVIEW',$1,'SUCCEEDED','{}',now()-interval '40 days') RETURNING id`, household).Scan(&residualJob); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO job_retry_log(job_id,attempt,lane,job_type,error_class) VALUES($1,1,'BACKGROUND','PROCESS_DOCUMENT','OTHER'),($2,1,'DETERMINISTIC','GENERATE_CYCLE_RESIDUAL_REVIEW','OTHER')`, terminalJob, residualJob); err != nil {
		t.Fatal(err)
	}
	var oldPhase, freshPhase string
	if err := pool.QueryRow(ctx, `INSERT INTO intelligence_phase_telemetry(capability,purpose,latency_ms,outcome,created_at) VALUES('GENERATIVE','OTHER_BOUNDED',1,'SUCCEEDED',now()-interval '40 days') RETURNING id`).Scan(&oldPhase); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO intelligence_phase_telemetry(capability,purpose,latency_ms,outcome,created_at) VALUES('GENERATIVE','OTHER_BOUNDED',1,'SUCCEEDED',now()) RETURNING id`).Scan(&freshPhase); err != nil {
		t.Fatal(err)
	}
	deleted, err := pruneTerminalJobs(ctx, pool, 10000)
	if err != nil {
		t.Fatal(err)
	}
	if deleted < 1 {
		t.Fatalf("pruned %d jobs, want the terminal job", deleted)
	}
	var terminalJobs, residualJobs, terminalLogs, residualLogs, oldPhases, freshPhases int
	if err := pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM job WHERE id=$1),
		(SELECT count(*) FROM job WHERE id=$2),
		(SELECT count(*) FROM job_retry_log WHERE job_id=$1),
		(SELECT count(*) FROM job_retry_log WHERE job_id=$2),
		(SELECT count(*) FROM intelligence_phase_telemetry WHERE id=$3),
		(SELECT count(*) FROM intelligence_phase_telemetry WHERE id=$4)`, terminalJob, residualJob, oldPhase, freshPhase).Scan(&terminalJobs, &residualJobs, &terminalLogs, &residualLogs, &oldPhases, &freshPhases); err != nil {
		t.Fatal(err)
	}
	if terminalJobs != 0 || terminalLogs != 0 {
		t.Fatalf("terminal job=%d retry logs=%d, want both pruned", terminalJobs, terminalLogs)
	}
	if residualJobs != 1 || residualLogs != 1 {
		t.Fatalf("residual job=%d retry logs=%d, want both retained", residualJobs, residualLogs)
	}
	if oldPhases != 0 || freshPhases != 1 {
		t.Fatalf("telemetry old=%d fresh=%d, want old pruned and fresh retained", oldPhases, freshPhases)
	}
}

type residualCycleSeed struct {
	household, user, sourceEvent, salarySource, startEvent, endEvent, endTransaction string
}

func seedResidualCycle(t *testing.T, ctx context.Context, pool *pgxpool.Pool, label string) residualCycleSeed {
	t.Helper()
	s := residualCycleSeed{}
	stamp := time.Now().UnixNano()
	if err := pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("%s %d", label, stamp)).Scan(&s.household); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("residual-remark-%d-%s@test.invalid", stamp, strings.ToLower(label))).Scan(&s.user); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, s.household, s.user); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO salary_source(household_id,employer,normalized_employer,is_primary) VALUES($1,'PT Contoh','pt contoh',true) RETURNING id`, s.household).Scan(&s.salarySource); err != nil {
		t.Fatal(err)
	}
	insertSalary := func(period, payDate string) (event, transaction string) {
		if err := pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),'\x01','PROCESSED') RETURNING id`, s.household, fmt.Sprintf("residual-remark-%d-%s-%s", stamp, label, period)).Scan(&s.sourceEvent); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000000,'IDR',$2::date,now()) RETURNING id`, s.household, payDate).Scan(&transaction); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,date_trunc('month',$3::date),$3::date,1000000,$4,'CONFIRMED',$5) RETURNING id`, s.salarySource, s.household, payDate, transaction, s.sourceEvent).Scan(&event); err != nil {
			t.Fatal(err)
		}
		return event, transaction
	}
	s.startEvent, _ = insertSalary("2026-01", "2026-01-05")
	s.endEvent, s.endTransaction = insertSalary("2026-02", "2026-02-05")
	if _, err := pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',300000,'IDR','2026-01-15',now())`, s.household); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s residualCycleSeed) openReviews(t *testing.T, ctx context.Context, pool *pgxpool.Pool) int {
	t.Helper()
	var open int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM review_item ri JOIN cycle_residual_case c ON c.id=ri.cycle_residual_case_id WHERE c.household_id=$1 AND c.end_salary_event_id=$2 AND ri.status IN ('OPEN','PENDING_SEND')`, s.household, s.endEvent).Scan(&open); err != nil {
		t.Fatal(err)
	}
	return open
}

func (s residualCycleSeed) caseWindow(t *testing.T, ctx context.Context, pool *pgxpool.Pool) (string, string) {
	t.Helper()
	var start, end string
	if err := pool.QueryRow(ctx, `SELECT cycle_start::text,cycle_end::text FROM cycle_residual_case WHERE household_id=$1 AND end_salary_event_id=$2`, s.household, s.endEvent).Scan(&start, &end); err != nil {
		t.Fatal(err)
	}
	return start, end
}

func (s residualCycleSeed) revise(t *testing.T, ctx context.Context, pool *pgxpool.Pool, payDate string) {
	t.Helper()
	if _, err := pool.Exec(ctx, `UPDATE transaction SET status='VOIDED',voided_at=now(),confirmed_at=NULL,updated_at=now() WHERE id=$1`, s.endTransaction); err != nil {
		t.Fatal(err)
	}
	var replacement string
	if err := pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000000,'IDR',$2::date,now()) RETURNING id`, s.household, payDate).Scan(&replacement); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	salary, err := reviewdomain.RecordSalaryEvent(ctx, tx, reviewdomain.SalaryCommand{
		HouseholdID: s.household, UserID: s.user, Employer: "PT Contoh", Period: "2026-02",
		PayDate: payDate, NetPay: "1000000", Transaction: replacement, SourceEvent: s.sourceEvent,
	})
	if err != nil {
		t.Fatal(err)
	}
	if salary.SalaryEventID != s.endEvent || salary.SalaryEventRevision != 1 {
		t.Fatalf("repointed event=%s revision=%d, want %s and revision 1", salary.SalaryEventID, salary.SalaryEventRevision, s.endEvent)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func catchUpAndRun(t *testing.T, ctx context.Context, pool *pgxpool.Pool, seed residualCycleSeed) {
	t.Helper()
	if _, err := pool.Exec(ctx, residualCatchUpSQL, 10000); err != nil {
		t.Fatalf("catch-up failed: %v", err)
	}
	var pending int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND status='PENDING' AND payload_json->>'end_salary_event_id'=$1`, seed.endEvent).Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if pending == 0 {
		return
	}
	if _, err := pool.Exec(ctx, `UPDATE job SET status='RUNNING' WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND status='PENDING' AND payload_json->>'end_salary_event_id'=$1`, seed.endEvent); err != nil {
		t.Fatal(err)
	}
	if err := residual.New(pool).Generate(ctx, residual.Payload{HouseholdID: seed.household, EndSalaryEventID: seed.endEvent}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE job SET status='SUCCEEDED',finished_at=now() WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND status='RUNNING' AND payload_json->>'end_salary_event_id'=$1`, seed.endEvent); err != nil {
		t.Fatal(err)
	}
}

func TestResidualCatchUpDoesNotReenqueueAnUnchangedSalaryEvent(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	seed := seedResidualCycle(t, ctx, pool, "Unchanged")
	catchUpAndRun(t, ctx, pool, seed)
	if seed.openReviews(t, ctx, pool) != 1 {
		t.Fatalf("open reviews after the first cycle = %d, want 1", seed.openReviews(t, ctx, pool))
	}
	for i := 0; i < 2; i++ {
		if _, err := pool.Exec(ctx, residualCatchUpSQL, 10000); err != nil {
			t.Fatalf("repeated catch-up %d failed: %v", i, err)
		}
	}
	var jobs int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1`, seed.endEvent).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if jobs != 1 {
		t.Fatalf("jobs for an unchanged event = %d, want the single succeeded job", jobs)
	}
	if seed.openReviews(t, ctx, pool) != 1 {
		t.Fatalf("an unchanged event raised a second review")
	}
}

func TestResidualJobIndexTreatsMissingRevisionAsZero(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	event := fmt.Sprintf("index-revision-%d", time.Now().UnixNano())
	enqueue := func(payload string) int64 {
		t.Helper()
		tag, err := pool.Exec(ctx, `INSERT INTO job(type,status,payload_json,max_attempts) VALUES('GENERATE_CYCLE_RESIDUAL_REVIEW','SUCCEEDED',$1::jsonb,5) ON CONFLICT DO NOTHING`, payload)
		if err != nil {
			t.Fatal(err)
		}
		return tag.RowsAffected()
	}
	if got := enqueue(fmt.Sprintf(`{"end_salary_event_id":%q}`, event)); got != 1 {
		t.Fatalf("legacy job inserted=%d, want 1", got)
	}
	if got := enqueue(fmt.Sprintf(`{"end_salary_event_id":%q,"end_salary_event_revision":0}`, event)); got != 0 {
		t.Fatalf("legacy job did not block revision 0: inserted=%d, want 0", got)
	}
	if got := enqueue(fmt.Sprintf(`{"end_salary_event_id":%q,"end_salary_event_revision":1}`, event)); got != 1 {
		t.Fatalf("legacy job blocked revision 1: inserted=%d, want 1", got)
	}
}

func TestResidualCatchUpDoesNotReenqueueWithCaseAndLegacySucceededJob(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	seed := seedResidualCycle(t, ctx, pool, "LegacyJob")
	catchUpAndRun(t, ctx, pool, seed)
	var cases int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM cycle_residual_case WHERE household_id=$1 AND end_salary_event_id=$2`, seed.household, seed.endEvent).Scan(&cases); err != nil {
		t.Fatal(err)
	}
	if cases != 1 {
		t.Fatalf("cycle cases=%d, want the seeded case", cases)
	}
	if _, err := pool.Exec(ctx, `UPDATE job SET payload_json=payload_json-'end_salary_event_revision' WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1`, seed.endEvent); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, residualCatchUpSQL, 10000); err != nil {
		t.Fatalf("catch-up failed: %v", err)
	}
	var jobs int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1`, seed.endEvent).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if jobs != 1 {
		t.Fatalf("jobs with a case and a legacy succeeded job=%d, want no re-enqueue", jobs)
	}
}

func deleteResidualJobs(t *testing.T, ctx context.Context, pool *pgxpool.Pool, event string) {
	t.Helper()
	if _, err := pool.Exec(ctx, `DELETE FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1`, event); err != nil {
		t.Fatal(err)
	}
}

func residualJobRevisions(t *testing.T, ctx context.Context, pool *pgxpool.Pool, event string) []int {
	t.Helper()
	rows, err := pool.Query(ctx, `SELECT COALESCE((payload_json->>'end_salary_event_revision')::int,0) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1 ORDER BY 1`, event)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var revisions []int
	for rows.Next() {
		var revision int
		if err := rows.Scan(&revision); err != nil {
			t.Fatal(err)
		}
		revisions = append(revisions, revision)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return revisions
}

func TestResidualCatchUpSkipsUnremarkedEventWithACaseAndNoJob(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	seed := seedResidualCycle(t, ctx, pool, "ProductionShape")
	catchUpAndRun(t, ctx, pool, seed)
	if _, err := pool.Exec(ctx, `UPDATE review_item SET status='RESOLVED',resolved_at=now(),resolution_action='ALLOCATE_RETAINED_BALANCE' WHERE cycle_residual_case_id IN (SELECT id FROM cycle_residual_case WHERE household_id=$1 AND end_salary_event_id=$2) AND status IN ('OPEN','PENDING_SEND')`, seed.household, seed.endEvent); err != nil {
		t.Fatal(err)
	}
	deleteResidualJobs(t, ctx, pool, seed.endEvent)
	if _, err := pool.Exec(ctx, residualCatchUpSQL, 10000); err != nil {
		t.Fatalf("catch-up failed: %v", err)
	}
	if got := residualJobRevisions(t, ctx, pool, seed.endEvent); len(got) != 0 {
		t.Fatalf("jobs for a revision 0 event that already has a case = %v, want none", got)
	}
	if got := seed.openReviews(t, ctx, pool); got != 0 {
		t.Fatalf("open reviews after the sweep = %d, want none", got)
	}
}

func TestResidualCatchUpEnqueuesARemarkedEventOncePerRevision(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	seed := seedResidualCycle(t, ctx, pool, "RemarkRevision")
	catchUpAndRun(t, ctx, pool, seed)
	seed.revise(t, ctx, pool, "2026-02-07")
	deleteResidualJobs(t, ctx, pool, seed.endEvent)
	var cases int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM cycle_residual_case WHERE household_id=$1 AND end_salary_event_id=$2`, seed.household, seed.endEvent).Scan(&cases); err != nil {
		t.Fatal(err)
	}
	if cases != 1 {
		t.Fatalf("cycle cases after the re-mark = %d, want the older case retained", cases)
	}
	if _, err := pool.Exec(ctx, residualCatchUpSQL, 10000); err != nil {
		t.Fatalf("catch-up failed: %v", err)
	}
	if got := residualJobRevisions(t, ctx, pool, seed.endEvent); len(got) != 1 || got[0] != 1 {
		t.Fatalf("jobs after the re-mark = %v, want exactly one at revision 1", got)
	}
	if _, err := pool.Exec(ctx, residualCatchUpSQL, 10000); err != nil {
		t.Fatalf("second catch-up failed: %v", err)
	}
	if got := residualJobRevisions(t, ctx, pool, seed.endEvent); len(got) != 1 || got[0] != 1 {
		t.Fatalf("jobs after the second sweep = %v, want exactly one at revision 1", got)
	}
}

func TestResidualCatchUpEnqueuesACycleWithoutACaseOnce(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	seed := seedResidualCycle(t, ctx, pool, "NoCase")
	for i := 0; i < 2; i++ {
		if _, err := pool.Exec(ctx, residualCatchUpSQL, 10000); err != nil {
			t.Fatalf("catch-up %d failed: %v", i, err)
		}
	}
	if got := residualJobRevisions(t, ctx, pool, seed.endEvent); len(got) != 1 || got[0] != 0 {
		t.Fatalf("jobs for a revision 0 event with no case = %v, want exactly one at revision 0", got)
	}
}

func TestResidualCatchUpKeepsALegacyJobWithoutRevisionCurrent(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	seed := seedResidualCycle(t, ctx, pool, "LegacyOnly")
	if _, err := pool.Exec(ctx, `INSERT INTO job(type,household_id,status,payload_json,max_attempts,finished_at) VALUES('GENERATE_CYCLE_RESIDUAL_REVIEW',$1,'SUCCEEDED',jsonb_build_object('household_id',$1::uuid,'end_salary_event_id',$2::uuid),5,now())`, seed.household, seed.endEvent); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, residualCatchUpSQL, 10000); err != nil {
		t.Fatalf("catch-up failed: %v", err)
	}
	if got := residualJobRevisions(t, ctx, pool, seed.endEvent); len(got) != 1 || got[0] != 0 {
		t.Fatalf("jobs with a legacy job and no case = %v, want no new job", got)
	}
}

func TestCycleRemarkMatchesBendFixture(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	raw, err := os.ReadFile("../../../../verify/bend/cycle_salary/fixture.txt")
	if err != nil {
		t.Fatal(err)
	}
	fixtureDate := func(value string) string {
		d, err := time.Parse("20060102", value)
		if err != nil {
			t.Fatalf("bad fixture date %q: %v", value, err)
		}
		return d.Format("2006-01-02")
	}
	for _, line := range strings.Split(string(raw), "\n") {
		parts := strings.Split(strings.TrimSpace(line), "|")
		switch {
		case parts[0] == "remark" && len(parts) == 4:
			t.Run(line, func(t *testing.T) {
				seed := seedResidualCycle(t, ctx, pool, "Remark")
				catchUpAndRun(t, ctx, pool, seed)
				superseded := parts[2] == "DONE:SUPERSEDED" || parts[2] == "NONE"
				switch parts[2] {
				case "NONE":
					if _, err := pool.Exec(ctx, `DELETE FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1`, seed.endEvent); err != nil {
						t.Fatal(err)
					}
				case "PENDING":
					if _, err := pool.Exec(ctx, `UPDATE job SET status='PENDING',finished_at=NULL WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1`, seed.endEvent); err != nil {
						t.Fatal(err)
					}
				default:
					if _, err := pool.Exec(ctx, `UPDATE job SET status='SUCCEEDED' WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1`, seed.endEvent); err != nil {
						t.Fatal(err)
					}
				}
				if parts[1] == "RESOLVED" {
					if _, err := pool.Exec(ctx, `UPDATE review_item SET status='RESOLVED',resolved_at=now(),resolution_action='NO_LONGER_APPLICABLE' WHERE cycle_residual_case_id IN (SELECT id FROM cycle_residual_case WHERE household_id=$1 AND end_salary_event_id=$2) AND status IN ('OPEN','PENDING_SEND')`, seed.household, seed.endEvent); err != nil {
						t.Fatal(err)
					}
				}
				if superseded {
					seed.revise(t, ctx, pool, "2026-02-07")
				}
				catchUpAndRun(t, ctx, pool, seed)
				want := 0
				if parts[3] == "OPEN" {
					want = 1
				}
				if got := seed.openReviews(t, ctx, pool); got != want {
					t.Fatalf("open reviews = %d, want %d (%s)", got, want, line)
				}
			})
		case parts[0] == "window" && len(parts) == 5:
			t.Run(line, func(t *testing.T) {
				seed := seedResidualCycle(t, ctx, pool, "Window")
				catchUpAndRun(t, ctx, pool, seed)
				if _, err := pool.Exec(ctx, `UPDATE job SET status='SUCCEEDED' WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1`, seed.endEvent); err != nil {
					t.Fatal(err)
				}
				if _, err := pool.Exec(ctx, `UPDATE review_item SET status='RESOLVED',resolved_at=now(),resolution_action='NO_LONGER_APPLICABLE' WHERE cycle_residual_case_id IN (SELECT id FROM cycle_residual_case WHERE household_id=$1 AND end_salary_event_id=$2) AND status IN ('OPEN','PENDING_SEND')`, seed.household, seed.endEvent); err != nil {
					t.Fatal(err)
				}
				payDate := fixtureDate(parts[2])
				seed.revise(t, ctx, pool, payDate)
				catchUpAndRun(t, ctx, pool, seed)
				wantEnd := fixtureDate(parts[3])
				if _, gotEnd := seed.caseWindow(t, ctx, pool); gotEnd != wantEnd {
					t.Fatalf("cycle end = %s, want the refreshed window end %s (%s)", gotEnd, wantEnd, line)
				}
			})
		}
	}
}
