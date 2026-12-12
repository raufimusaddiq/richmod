package reviewdomain

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func rdaTransactionStatusCases() []rdaCase {
	var cases []rdaCase
	for i, row := range rdaLines("transaction_status", "fixture.txt") {
		cases = append(cases, rdaCase{fmt.Sprintf("fixture/%02d %s", i, row), func(t *testing.T, app *rdaApp) {
			f := newStatusModelFixture(t, "bend trigger conformance", app)
			f.conformanceRow(row)
		}})
	}
	cases = append(cases, rdaCase{"guard/machine-and-salary-sync", rdaGuardMachineAndSalary})
	cases = append(cases, rdaCase{"database/merge-cycle", func(t *testing.T, app *rdaApp) {
		f := newStatusModelFixture(t, "bend guard cycle", app)
		a, b := f.transaction("NEEDS_REVIEW", "EXPENSE"), f.transaction("NEEDS_REVIEW", "EXPENSE")
		err := f.inTx(func(tx pgx.Tx) error {
			if err := f.mergeIn(tx, a, b, "ACTIVE", 0); err != nil {
				return err
			}
			return f.mergeIn(tx, b, a, "ACTIVE", 0)
		})
		if !refusedBy(err, "reconciliation_merge_acyclic") {
			t.Fatalf("closing a merge cycle: %v", err)
		}
	}})
	cases = append(cases, rdaCase{"database/merge-voided-target", func(t *testing.T, app *rdaApp) {
		f := newStatusModelFixture(t, "bend guard voided target", app)
		a, b := f.transaction("NEEDS_REVIEW", "EXPENSE"), f.transaction("VOIDED", "EXPENSE")
		if err := f.mergeIn(f.pool, a, b, "ACTIVE", 0); !refusedBy(err, "reconciliation_merge_target_not_voided") {
			t.Fatalf("merge into voided target: %v", err)
		}
	}})
	cases = append(cases, rdaCase{"database/active-merge-source-unvoided", func(t *testing.T, app *rdaApp) {
		f := newStatusModelFixture(t, "bend guard source voided", app)
		a, b := f.transaction("NEEDS_REVIEW", "EXPENSE"), f.transaction("CONFIRMED", "EXPENSE")
		if err := f.mergeIn(f.pool, a, b, "ACTIVE", 0); !refusedBy(err, "reconciliation_merge_source_voided") {
			t.Fatalf("unvoided merge source committed: %v", err)
		}
	}})
	cases = append(cases, rdaCase{"database/confirmed-salary-moved-to-review", func(t *testing.T, app *rdaApp) {
		f := newStatusModelFixture(t, "bend guard salary reopen", app)
		a := f.transaction("CONFIRMED", "INCOME")
		f.must(f.salaryEvent(a, "2026-01"))
		if err := f.rawStatus(a, "NEEDS_REVIEW"); !refusedBy(err, "transaction_confirmed_salary_event") || f.status(a) != "CONFIRMED" {
			t.Fatalf("reopen salary transaction: %v, status %s", err, f.status(a))
		}
	}})
	cases = append(cases, rdaCase{"database/voided-row-revived", func(t *testing.T, app *rdaApp) {
		f := newStatusModelFixture(t, "bend guard revive", app)
		a := f.transaction("CONFIRMED", "EXPENSE")
		f.must(f.rawStatus(a, "VOIDED"))
		if err := f.rawStatus(a, "NEEDS_REVIEW"); !refusedBy(err, "transaction_revive_requires_merge_reversal") || f.status(a) != "VOIDED" {
			t.Fatalf("revive without reversal: %v, status %s", err, f.status(a))
		}
	}})
	cases = append(cases, rdaCase{"database/salary-event-unconfirmed", func(t *testing.T, app *rdaApp) {
		f := newStatusModelFixture(t, "bend guard salary insert", app)
		a := f.transaction("NEEDS_REVIEW", "INCOME")
		if err := f.salaryEvent(a, "2026-02"); !refusedBy(err, "salary_event_confirmed_transaction") {
			t.Fatalf("salary insert: %v", err)
		}
	}})
	cases = append(cases, rdaCase{"database/merge-reversed-without-reviving", func(t *testing.T, app *rdaApp) {
		f := newStatusModelFixture(t, "bend guard reversal", app)
		a, b := f.transaction("NEEDS_REVIEW", "EXPENSE"), f.transaction("CONFIRMED", "EXPENSE")
		f.must(f.inTx(func(tx pgx.Tx) error {
			if err := f.mergeIn(tx, a, b, "ACTIVE", 0); err != nil {
				return err
			}
			return f.rawStatusIn(tx, a, "VOIDED")
		}))
		_, err := f.pool.Exec(f.ctx, `UPDATE reconciliation_merge SET status='REVERSED',reversed_at=now() WHERE source_transaction_id=$1 AND status='ACTIVE'`, a)
		if !refusedBy(err, "reconciliation_merge_reversal_revives_source") || f.status(a) != "VOIDED" {
			t.Fatalf("reversal without revival: %v, status %s", err, f.status(a))
		}
	}})
	cases = append(cases, rdaCase{"database/merge-salary-transaction", func(t *testing.T, app *rdaApp) {
		f := newStatusModelFixture(t, "bend guard salary source", app)
		a, b := f.transaction("CONFIRMED", "INCOME"), f.transaction("CONFIRMED", "INCOME")
		f.must(f.salaryEvent(a, "2026-04"))
		err := f.inTx(func(tx pgx.Tx) error {
			if err := f.mergeIn(tx, a, b, "ACTIVE", 0); err != nil {
				return err
			}
			return f.rawStatusIn(tx, a, "VOIDED")
		})
		if !refusedBy(err, "reconciliation_merge_source_without_salary") {
			t.Fatalf("salary source merge: %v", err)
		}
	}})
	cases = append(cases, rdaCase{"database/salary-event-on-merge-source", func(t *testing.T, app *rdaApp) {
		f := newStatusModelFixture(t, "bend guard salary on source", app)
		a, b := f.transaction("NEEDS_REVIEW", "INCOME"), f.transaction("CONFIRMED", "INCOME")
		f.must(f.inTx(func(tx pgx.Tx) error {
			if err := f.mergeIn(tx, a, b, "ACTIVE", 0); err != nil {
				return err
			}
			return f.rawStatusIn(tx, a, "VOIDED")
		}))
		if err := f.salaryEventIn(f.pool, a, "2026-05", "VOIDED"); !refusedBy(err, "salary_event_not_on_merge_source") {
			t.Fatalf("salary on merge source: %v", err)
		}
	}})
	cases = append(cases, rdaCase{"go/merge-refuses-cycle", func(t *testing.T, app *rdaApp) {
		f := newStatusModelFixture(t, "bend go cycle", app)
		a, b := f.transaction("NEEDS_REVIEW", "EXPENSE"), f.transaction("NEEDS_REVIEW", "EXPENSE")
		itemA := f.priorMatchReview(a, b)
		itemB := f.priorMatchReview(b, a)
		f.must(f.inTx(func(tx pgx.Tx) error {
			_, err := MergeDuplicateReview(f.ctx, tx, DuplicateCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: a, TargetTransactionID: b, ReviewItemID: itemA})
			return err
		}))
		err := f.inTx(func(tx pgx.Tx) error {
			_, err := MergeDuplicateReview(f.ctx, tx, DuplicateCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: b, TargetTransactionID: a, ReviewItemID: itemB})
			return err
		})
		if !errors.Is(err, ErrDuplicateTargetInvalid) {
			t.Fatalf("closing merge cycle: %v", err)
		}
		if f.status(a) != "VOIDED" || f.status(b) != "NEEDS_REVIEW" {
			t.Fatalf("a %s b %s", f.status(a), f.status(b))
		}
	}})
	cases = append(cases, rdaCase{"go/merge-refuses-voided-target", func(t *testing.T, app *rdaApp) {
		f := newStatusModelFixture(t, "bend go voided target", app)
		a, b := f.transaction("NEEDS_REVIEW", "EXPENSE"), f.transaction("VOIDED", "EXPENSE")
		item := f.priorMatchReview(a, b)
		err := f.inTx(func(tx pgx.Tx) error {
			_, err := MergeDuplicateReview(f.ctx, tx, DuplicateCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: a, TargetTransactionID: b, ReviewItemID: item})
			return err
		})
		if !errors.Is(err, ErrDuplicateTargetInvalid) || f.status(a) != "NEEDS_REVIEW" {
			t.Fatalf("err %v status %s", err, f.status(a))
		}
	}})
	cases = append(cases, rdaCase{"go/reopen-refuses-salary", func(t *testing.T, app *rdaApp) {
		f := newStatusModelFixture(t, "bend go salary reopen", app)
		salary, plain := f.transaction("CONFIRMED", "INCOME"), f.transaction("CONFIRMED", "INCOME")
		f.must(f.salaryEvent(salary, "2026-03"))
		salaryItem, plainItem := f.resolvedConfirmReview(salary), f.resolvedConfirmReview(plain)
		err := f.inTx(func(tx pgx.Tx) error {
			_, err := ReopenReview(f.ctx, tx, ReopenCommand{HouseholdID: f.household, ActorUserID: f.user, ReviewItemID: salaryItem})
			return err
		})
		if !errors.Is(err, ErrReopenNotReversible) || f.status(salary) != "CONFIRMED" || f.salaryStatus(salary) != "CONFIRMED" {
			t.Fatalf("salary reopen err %v status %s", err, f.status(salary))
		}
		f.must(f.inTx(func(tx pgx.Tx) error {
			_, err := ReopenReview(f.ctx, tx, ReopenCommand{HouseholdID: f.household, ActorUserID: f.user, ReviewItemID: plainItem})
			return err
		}))
		if f.status(plain) != "NEEDS_REVIEW" {
			t.Fatalf("plain reopen left %s", f.status(plain))
		}
	}})
	cases = append(cases, rdaCase{"go/reopen-does-not-revive-voided", func(t *testing.T, app *rdaApp) {
		f := newStatusModelFixture(t, "bend go revive", app)
		a := f.transaction("CONFIRMED", "EXPENSE")
		item := f.resolvedConfirmReview(a)
		f.must(f.rawStatus(a, "VOIDED"))
		err := f.inTx(func(tx pgx.Tx) error {
			_, err := ReopenReview(f.ctx, tx, ReopenCommand{HouseholdID: f.household, ActorUserID: f.user, ReviewItemID: item})
			return err
		})
		if !errors.Is(err, ErrReopenNotReversible) || f.status(a) != "VOIDED" {
			t.Fatalf("err %v status %s", err, f.status(a))
		}
	}})
	cases = append(cases, rdaCase{"go/salary-mark-refuses-unconfirmed", func(t *testing.T, app *rdaApp) {
		f := newStatusModelFixture(t, "bend go salary mark", app)
		a := f.transaction("NEEDS_REVIEW", "INCOME")
		err := f.inTx(func(tx pgx.Tx) error {
			_, err := MarkPayslipIncomeAsSalary(f.ctx, tx, MarkSalaryCommand{HouseholdID: f.household, UserID: f.user, TransactionID: a})
			return err
		})
		if !errors.Is(err, ErrSalaryMarkIneligible) {
			t.Fatalf("mark %v", err)
		}
	}})
	return cases
}

func rdaGuardMachineAndSalary(t *testing.T, app *rdaApp) {
	ctx := app.ctx
	pool := app.pool
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	f := rdaSeedMergedScreenshot(t, ctx, pool, "status-machine")
	if _, err := pool.Exec(ctx, `UPDATE transaction SET status='PENDING',confirmed_at=NULL WHERE id=$1`, f.original); err == nil {
		t.Fatal("a confirmed transaction went back to pending")
	}
	var salarySource, salaryEvent string
	stamp := fmt.Sprintf("%d", testsupport.UniqueStamp())
	must(pool.QueryRow(ctx, `INSERT INTO salary_source(household_id,employer,normalized_employer,is_primary) VALUES($1,'Acme '||$2,'acme '||$2,true) RETURNING id::text`, f.household, stamp).Scan(&salarySource))
	must(pool.QueryRow(ctx, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,'2026-10-01','2026-10-25',7500,$3,'CONFIRMED',$4) RETURNING id::text`, salarySource, f.household, f.original, f.source).Scan(&salaryEvent))
	_, err := pool.Exec(ctx, `UPDATE transaction SET status='VOIDED',confirmed_at=NULL,voided_at=now() WHERE id=$1`, f.original)
	must(err)
	var status string
	must(pool.QueryRow(ctx, `SELECT status FROM salary_event WHERE id=$1`, salaryEvent).Scan(&status))
	if status != "VOIDED" {
		t.Fatalf("salary event status = %s after its transaction was voided", status)
	}
	if _, err := pool.Exec(ctx, `UPDATE transaction SET status='CONFIRMED',confirmed_at=now(),voided_at=NULL WHERE id=$1`, f.original); err == nil {
		t.Fatal("a voided transaction was confirmed again")
	}
	var reviewed, reviewedSalary string
	must(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at) VALUES($1,'INCOME','NEEDS_REVIEW',7500,'IDR',now()) RETURNING id::text`, f.household).Scan(&reviewed))
	must(pool.QueryRow(ctx, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,'2026-11-01','2026-11-25',7500,$3,'VOIDED',$4) RETURNING id::text`, salarySource, f.household, reviewed, f.source).Scan(&reviewedSalary))
	_, err = pool.Exec(ctx, `UPDATE transaction SET status='CONFIRMED',confirmed_at=now() WHERE id=$1`, reviewed)
	must(err)
	must(pool.QueryRow(ctx, `SELECT status FROM salary_event WHERE id=$1`, reviewedSalary).Scan(&status))
	if status != "CONFIRMED" {
		t.Fatalf("salary event status = %s after its transaction was confirmed", status)
	}
}

func init() {
	RegisterTear(rdaGoldenDef("rda-transaction-status", rdaTransactionStatusCases(), 6))
}
