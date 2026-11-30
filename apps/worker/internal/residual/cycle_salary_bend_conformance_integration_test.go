package residual

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type cycleFixture struct {
	t               *testing.T
	ctx             context.Context
	pool            *pgxpool.Pool
	household, user string
}

func newCycleFixture(t *testing.T) *cycleFixture {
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
	f := &cycleFixture{t: t, ctx: ctx, pool: pool}
	stamp := testsupport.UniqueStamp()
	f.must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("Cycle salary %d", stamp)).Scan(&f.household))
	f.must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("cycle-salary-%d@test.invalid", stamp)).Scan(&f.user))
	return f
}

func (f *cycleFixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *cycleFixture) id(sql string, args ...any) string {
	f.t.Helper()
	var id string
	f.must(f.pool.QueryRow(f.ctx, sql, args...).Scan(&id))
	return id
}

func (f *cycleFixture) source(kind string) string {
	f.t.Helper()
	stamp := fmt.Sprint(testsupport.UniqueStamp())
	return f.id(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,$2,$3,now(),$4,'PROCESSED') RETURNING id`, f.household, kind, stamp, []byte(stamp))
}

func (f *cycleFixture) incomeAt(date string, amount int) string {
	f.t.Helper()
	return f.id(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,purpose,confirmed_at) VALUES($1,'INCOME','CONFIRMED',$2,$3::date,'GENERAL',now()) RETURNING id`, f.household, amount, date)
}

func (f *cycleFixture) expenseAt(date string, amount int) string {
	f.t.Helper()
	return f.id(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,purpose,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',$2,$3::date,'GENERAL',now()) RETURNING id`, f.household, amount, date)
}

func (f *cycleFixture) salaryEvent(sourceEvent, salarySource, period, payDate string, amount int) string {
	f.t.Helper()
	transactionID := f.incomeAt(payDate, amount)
	return f.id(`INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,$3::date,$4::date,$5,$6,'CONFIRMED',$7) RETURNING id`, salarySource, f.household, period+"-01", payDate, amount, transactionID, sourceEvent)
}

func (f *cycleFixture) salaryTransaction(eventID string) string {
	f.t.Helper()
	var transactionID string
	f.must(f.pool.QueryRow(f.ctx, `SELECT transaction_id FROM salary_event WHERE id=$1`, eventID).Scan(&transactionID))
	return transactionID
}

func (f *cycleFixture) caseForEndEvent(eventID string) (string, string, int) {
	f.t.Helper()
	var caseID, caseEnd string
	var open int
	f.must(f.pool.QueryRow(f.ctx, `SELECT id::text,cycle_end::text,(SELECT count(*) FROM review_item ri WHERE ri.cycle_residual_case_id=c.id AND ri.status IN ('OPEN','PENDING_SEND')) FROM cycle_residual_case c WHERE c.household_id=$1 AND c.end_salary_event_id=$2`, f.household, eventID).Scan(&caseID, &caseEnd, &open))
	return caseID, caseEnd, open
}

func (f *cycleFixture) generate(endSalaryEventID string) {
	f.t.Helper()
	f.must(New(f.pool).Generate(f.ctx, Payload{HouseholdID: f.household, EndSalaryEventID: endSalaryEventID}))
}

func (f *cycleFixture) enqueue(endSalaryEventID string) {
	f.t.Helper()
	_, err := f.pool.Exec(f.ctx, `INSERT INTO job(type,payload_json,max_attempts) VALUES('GENERATE_CYCLE_RESIDUAL_REVIEW',jsonb_build_object('household_id',$1::uuid,'end_salary_event_id',$2::uuid,'end_salary_event_revision',(SELECT revision FROM salary_event WHERE id=$2::uuid)),5) ON CONFLICT DO NOTHING`, f.household, endSalaryEventID)
	f.must(err)
}

func (f *cycleFixture) jobsFor(endSalaryEventID string) int {
	f.t.Helper()
	var n int
	f.must(f.pool.QueryRow(f.ctx, `SELECT count(*) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1`, endSalaryEventID).Scan(&n))
	return n
}

func (f *cycleFixture) voidSalaryEvent(eventID string) {
	f.t.Helper()
	tx, err := f.pool.Begin(f.ctx)
	f.must(err)
	defer tx.Rollback(f.ctx)
	transactionID := f.salaryTransaction(eventID)
	var occurredAt time.Time
	f.must(tx.QueryRow(f.ctx, `SELECT transaction_at FROM transaction WHERE id=$1`, transactionID).Scan(&occurredAt))
	if _, err := tx.Exec(f.ctx, `UPDATE transaction SET status='VOIDED',voided_at=now(),confirmed_at=NULL,updated_at=now() WHERE id=$1`, transactionID); err != nil {
		f.t.Fatal(err)
	}
	if err := reviewdomain.CloseCyclesForVoidedSalary(f.ctx, tx, f.household, transactionID, f.user); err != nil {
		f.t.Fatal(err)
	}
	if err := reviewdomain.RefreshOpenCycleResidualsFor(f.ctx, tx, f.household, occurredAt, f.user, reviewdomain.CycleReopenTransactionVoided); err != nil {
		f.t.Fatal(err)
	}
	f.must(tx.Commit(f.ctx))
}

func TestVoidedSalaryRemarkRaisesAFreshCycleReview(t *testing.T) {
	t.Parallel()
	f := newCycleFixture(t)
	source := f.source("TELEGRAM_TEXT")
	salarySource := f.id(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Acme','acme',true) RETURNING id`, f.household, f.user)
	f.salaryEvent(source, salarySource, "2026-01", "2026-01-05", 1000000)
	end := f.salaryEvent(source, salarySource, "2026-02", "2026-02-05", 1000000)
	f.expenseAt("2026-01-15", 300000)
	f.enqueue(end)
	if got := f.jobsFor(end); got != 1 {
		t.Fatalf("jobs after first salary = %d, want 1", got)
	}
	f.generate(end)
	if _, caseEnd, open := f.caseForEndEvent(end); caseEnd != "2026-02-05" || open != 1 {
		t.Fatalf("case end=%s open reviews=%d, want 2026-02-05 and 1", caseEnd, open)
	}
	if _, err := f.pool.Exec(f.ctx, `UPDATE job SET status='SUCCEEDED' WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1`, end); err != nil {
		t.Fatal(err)
	}

	f.voidSalaryEvent(end)
	if _, _, open := f.caseForEndEvent(end); open != 0 {
		t.Fatalf("open reviews after void = %d, want 0", open)
	}

	replacement := f.incomeAt("2026-02-07", 1000000)
	tx, err := f.pool.Begin(f.ctx)
	f.must(err)
	defer tx.Rollback(f.ctx)
	salary, err := reviewdomain.RecordSalaryEvent(f.ctx, tx, reviewdomain.SalaryCommand{
		HouseholdID: f.household, UserID: f.user, Employer: "Acme", Period: "2026-02",
		PayDate: "2026-02-07", NetPay: "1000000", Transaction: replacement, SourceEvent: source,
	})
	f.must(err)
	if salary.SalaryEventID != end || salary.SalaryEventRevision != 1 {
		t.Fatalf("repointed event=%s revision=%d, want %s and revision 1", salary.SalaryEventID, salary.SalaryEventRevision, end)
	}
	f.must(tx.Commit(f.ctx))

	f.enqueue(end)
	if got := f.jobsFor(end); got != 2 {
		t.Fatalf("jobs after re-mark = %d, want the succeeded job plus one fresh job", got)
	}
	var pending int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND status='PENDING' AND payload_json->>'end_salary_event_id'=$1 AND (payload_json->>'end_salary_event_revision')::int=1`, end).Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if pending != 1 {
		t.Fatalf("fresh pending jobs = %d, want exactly one", pending)
	}
	f.enqueue(end)
	if got := f.jobsFor(end); got != 2 {
		t.Fatalf("jobs after a repeated enqueue = %d, want the concurrent dedupe to hold", got)
	}
	f.generate(end)
	_, caseEnd, open := f.caseForEndEvent(end)
	if caseEnd != "2026-02-07" || open != 1 {
		t.Fatalf("regenerated case end=%s open reviews=%d, want 2026-02-07 and 1", caseEnd, open)
	}
}
