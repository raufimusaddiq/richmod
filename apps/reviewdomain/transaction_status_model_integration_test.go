package reviewdomain

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type statusModelQuerier interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type statusModelFixture struct {
	t         *testing.T
	ctx       context.Context
	pool      *pgxpool.Pool
	household string
	user      string
}

func newStatusModelFixture(t *testing.T, label string) *statusModelFixture {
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
	f := &statusModelFixture{t: t, ctx: ctx, pool: pool}
	stamp := testsupport.UniqueStamp()
	f.must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("%s %d", label, stamp)).Scan(&f.household))
	f.must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("%s-%d@example.test", strings.ReplaceAll(label, " ", "-"), stamp)).Scan(&f.user))
	_, err = pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, f.household, f.user)
	f.must(err)
	return f
}

func (f *statusModelFixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *statusModelFixture) transaction(status, kind string) string {
	f.t.Helper()
	return f.transactionIn(f.pool, status, kind)
}

func (f *statusModelFixture) transactionIn(q statusModelQuerier, status, kind string) string {
	f.t.Helper()
	var id string
	f.must(q.QueryRow(f.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,confirmed_at,voided_at) VALUES($1,$3,$2,10000,'IDR',now(),'Fixture shop',CASE WHEN $2='CONFIRMED' THEN now() END,CASE WHEN $2='VOIDED' THEN now() END) RETURNING id`, f.household, status, kind).Scan(&id))
	return id
}

func (f *statusModelFixture) mergeIn(q statusModelQuerier, source, target, status string, reversedDaysAgo int) error {
	_, err := q.Exec(f.ctx, `INSERT INTO reconciliation_merge(household_id,source_transaction_id,target_transaction_id,status,created_by_user_id,reversed_at) VALUES($1,$2,$3,$4,$5,CASE WHEN $4='REVERSED' THEN now()-make_interval(days=>$6) END)`, f.household, source, target, status, f.user, reversedDaysAgo)
	return err
}

func (f *statusModelFixture) rawStatus(id, to string) error {
	return f.rawStatusIn(f.pool, id, to)
}

func (f *statusModelFixture) rawStatusIn(q statusModelQuerier, id, to string) error {
	_, err := q.Exec(f.ctx, `UPDATE transaction SET status=$2,confirmed_at=CASE WHEN $2='CONFIRMED' THEN now() END,voided_at=CASE WHEN $2='VOIDED' THEN now() END,updated_at=now() WHERE id=$1`, id, to)
	return err
}

func (f *statusModelFixture) status(id string) string {
	f.t.Helper()
	var s string
	f.must(f.pool.QueryRow(f.ctx, `SELECT status FROM transaction WHERE id=$1`, id).Scan(&s))
	return s
}

func (f *statusModelFixture) inTx(run func(pgx.Tx) error) error {
	tx, err := f.pool.Begin(f.ctx)
	f.must(err)
	defer tx.Rollback(f.ctx)
	if err := run(tx); err != nil {
		return err
	}
	return tx.Commit(f.ctx)
}

func (f *statusModelFixture) salaryEvent(transaction, period string) error {
	f.t.Helper()
	return f.salaryEventIn(f.pool, transaction, period, "CONFIRMED")
}

func (f *statusModelFixture) salaryEventIn(q statusModelQuerier, transaction, period, status string) error {
	f.t.Helper()
	var source, salarySource string
	f.must(q.QueryRow(f.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'PROCESSED') RETURNING id`, f.household, "salary-"+transaction, []byte(transaction)).Scan(&source))
	f.must(q.QueryRow(f.ctx, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Fixture employer','fixture employer',true) ON CONFLICT (household_id,normalized_employer) WHERE active DO UPDATE SET updated_at=now() RETURNING id`, f.household, f.user).Scan(&salarySource))
	_, err := q.Exec(f.ctx, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,currency,transaction_id,status,source_event_id) VALUES($1,$2,to_date($3,'YYYY-MM'),current_date,10000,'IDR',$4,$6,$5)`, salarySource, f.household, period, transaction, source, status)
	return err
}

func (f *statusModelFixture) salaryStatus(transaction string) string {
	f.t.Helper()
	var s string
	f.must(f.pool.QueryRow(f.ctx, `SELECT status FROM salary_event WHERE transaction_id=$1`, transaction).Scan(&s))
	return s
}

func (f *statusModelFixture) resolvedConfirmReview(transaction string) string {
	f.t.Helper()
	var item string
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN','{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","allowedActions":["MERGE_EXISTING","CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, f.household, transaction).Scan(&item))
	_, err := f.pool.Exec(f.ctx, `UPDATE review_item SET status='RESOLVED',resolution_action='CONFIRM_REVIEW',resolved_at=now() WHERE id=$1`, item)
	f.must(err)
	return item
}

func (f *statusModelFixture) priorMatchReview(source string, prior ...string) string {
	f.t.Helper()
	var item string
	decision := fmt.Sprintf(`{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","allowedActions":["MERGE_EXISTING","CONFIRM_REVIEW","IGNORE"],"knownFacts":{"prior_match_transaction_ids":["%s"]}}`, strings.Join(prior, `","`))
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN',$3::jsonb) RETURNING id`, f.household, source, decision).Scan(&item))
	return item
}

func refusedBy(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		return false
	}
	if constraint == "" {
		return strings.Contains(pgErr.Message, "illegal transaction status transition")
	}
	return pgErr.ConstraintName == constraint
}

func triggerRefusal(err error) bool {
	for _, constraint := range []string{"", "transaction_active_merge_target", "transaction_revive_requires_merge_reversal", "transaction_confirmed_salary_event"} {
		if refusedBy(err, constraint) {
			return true
		}
	}
	return false
}

func (f *statusModelFixture) conformanceRow(row string) {
	f.t.Helper()
	fields := strings.Fields(row)
	if len(fields) != 4 {
		f.t.Fatalf("bad fixture row %q", row)
	}
	from, to, role, want := fields[0], fields[1], fields[2], fields[3]
	tx, err := f.pool.Begin(f.ctx)
	f.must(err)
	defer tx.Rollback(f.ctx)
	subject := f.transactionIn(tx, from, "INCOME")
	others := map[string]string{}
	for _, status := range []string{"NEEDS_REVIEW", "CONFIRMED", "VOIDED"} {
		others[status] = f.transactionIn(tx, status, "INCOME")
	}
	other := func(status string) string { return others[status] }
	_, err = tx.Exec(f.ctx, `SET LOCAL session_replication_role = replica`)
	f.must(err)
	switch role {
	case "target":
		f.must(f.mergeIn(tx, other("VOIDED"), subject, "ACTIVE", 0))
	case "source":
		f.must(f.mergeIn(tx, subject, other("CONFIRMED"), "ACTIVE", 0))
	case "both":
		f.must(f.mergeIn(tx, other("VOIDED"), subject, "ACTIVE", 0))
		f.must(f.mergeIn(tx, subject, other("CONFIRMED"), "ACTIVE", 0))
	case "reversed":
		f.must(f.mergeIn(tx, other("NEEDS_REVIEW"), subject, "REVERSED", 1))
		f.must(f.mergeIn(tx, subject, other("CONFIRMED"), "REVERSED", 1))
	case "reversing":
		f.must(f.mergeIn(tx, subject, other("CONFIRMED"), "REVERSED", 0))
	case "salary":
		status := "VOIDED"
		if from == "CONFIRMED" {
			status = "CONFIRMED"
		}
		f.must(f.salaryEventIn(tx, subject, "2026-01", status))
	case "none":
	default:
		f.t.Fatalf("unknown role %q", role)
	}
	_, err = tx.Exec(f.ctx, `SET LOCAL session_replication_role = origin`)
	f.must(err)
	_, err = tx.Exec(f.ctx, `SAVEPOINT attempt`)
	f.must(err)
	got, wantStatus := "accept", to
	if err := f.rawStatusIn(tx, subject, to); err != nil {
		if !triggerRefusal(err) {
			f.t.Fatalf("%s: unexpected error %v", row, err)
		}
		got, wantStatus = "refuse", from
		_, err = tx.Exec(f.ctx, `ROLLBACK TO SAVEPOINT attempt`)
		f.must(err)
	}
	if got != want {
		f.t.Errorf("%s %s %s: database says %s, Bend model says %s", from, to, role, got, want)
	}
	var status string
	f.must(tx.QueryRow(f.ctx, `SELECT status FROM transaction WHERE id=$1`, subject).Scan(&status))
	if status != wantStatus {
		f.t.Errorf("%s: status %s after attempt, want %s", row, status, wantStatus)
	}
}

func TestTransactionStatusTriggerMatchesBendModel(t *testing.T) {
	t.Parallel()
	f := newStatusModelFixture(t, "bend trigger conformance")
	raw, err := os.ReadFile(filepath.Join("..", "..", "verify", "bend", "transaction_status", "trigger_fixture.txt"))
	f.must(err)
	rows := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(rows) != 63 {
		t.Fatalf("fixture has %d rows, want 63", len(rows))
	}
	for _, row := range rows {
		f.conformanceRow(row)
	}
}

func TestDatabaseRefusesGapsFoundByBendModel(t *testing.T) {
	t.Parallel()
	t.Run("merge cycle", func(t *testing.T) {
		f := newStatusModelFixture(t, "bend guard cycle")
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
	})
	t.Run("merge into a voided target", func(t *testing.T) {
		f := newStatusModelFixture(t, "bend guard voided target")
		a, b := f.transaction("NEEDS_REVIEW", "EXPENSE"), f.transaction("VOIDED", "EXPENSE")
		if err := f.mergeIn(f.pool, a, b, "ACTIVE", 0); !refusedBy(err, "reconciliation_merge_target_not_voided") {
			t.Fatalf("merge into voided target: %v", err)
		}
	})
	t.Run("active merge source left unvoided", func(t *testing.T) {
		f := newStatusModelFixture(t, "bend guard source voided")
		a, b := f.transaction("NEEDS_REVIEW", "EXPENSE"), f.transaction("CONFIRMED", "EXPENSE")
		if err := f.mergeIn(f.pool, a, b, "ACTIVE", 0); !refusedBy(err, "reconciliation_merge_source_voided") {
			t.Fatalf("unvoided merge source committed: %v", err)
		}
	})
	t.Run("confirmed salary transaction moved to review", func(t *testing.T) {
		f := newStatusModelFixture(t, "bend guard salary reopen")
		a := f.transaction("CONFIRMED", "INCOME")
		f.must(f.salaryEvent(a, "2026-01"))
		if err := f.rawStatus(a, "NEEDS_REVIEW"); !refusedBy(err, "transaction_confirmed_salary_event") || f.status(a) != "CONFIRMED" {
			t.Fatalf("reopen salary transaction: %v, status %s", err, f.status(a))
		}
	})
	t.Run("voided row revived without a merge reversal", func(t *testing.T) {
		f := newStatusModelFixture(t, "bend guard revive")
		a := f.transaction("CONFIRMED", "EXPENSE")
		f.must(f.rawStatus(a, "VOIDED"))
		if err := f.rawStatus(a, "NEEDS_REVIEW"); !refusedBy(err, "transaction_revive_requires_merge_reversal") || f.status(a) != "VOIDED" {
			t.Fatalf("revive without reversal: %v, status %s", err, f.status(a))
		}
	})
	t.Run("confirmed salary event on an unconfirmed transaction", func(t *testing.T) {
		f := newStatusModelFixture(t, "bend guard salary insert")
		a := f.transaction("NEEDS_REVIEW", "INCOME")
		if err := f.salaryEvent(a, "2026-02"); !refusedBy(err, "salary_event_confirmed_transaction") {
			t.Fatalf("salary insert: %v", err)
		}
	})
	t.Run("merge reversed without reviving its source", func(t *testing.T) {
		f := newStatusModelFixture(t, "bend guard reversal")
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
	})
	t.Run("merge of a transaction with a salary event", func(t *testing.T) {
		f := newStatusModelFixture(t, "bend guard salary source")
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
	})
	t.Run("salary event on an active merge source", func(t *testing.T) {
		f := newStatusModelFixture(t, "bend guard salary on source")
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
	})
}

func TestGoPathsCloseDatabaseGapsFoundByBendModel(t *testing.T) {
	t.Parallel()
	t.Run("merge refuses a voided target and so cannot close a cycle", func(t *testing.T) {
		f := newStatusModelFixture(t, "bend go cycle")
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
	})
	t.Run("merge refuses an already voided target", func(t *testing.T) {
		f := newStatusModelFixture(t, "bend go voided target")
		a, b := f.transaction("NEEDS_REVIEW", "EXPENSE"), f.transaction("VOIDED", "EXPENSE")
		item := f.priorMatchReview(a, b)
		err := f.inTx(func(tx pgx.Tx) error {
			_, err := MergeDuplicateReview(f.ctx, tx, DuplicateCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: a, TargetTransactionID: b, ReviewItemID: item})
			return err
		})
		if !errors.Is(err, ErrDuplicateTargetInvalid) || f.status(a) != "NEEDS_REVIEW" {
			t.Fatalf("err %v status %s", err, f.status(a))
		}
	})
	t.Run("reopen refuses a salary transaction but not a plain one", func(t *testing.T) {
		f := newStatusModelFixture(t, "bend go salary reopen")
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
	})
	t.Run("reopen does not revive a voided transaction", func(t *testing.T) {
		f := newStatusModelFixture(t, "bend go revive")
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
	})
	t.Run("salary mark refuses an unconfirmed transaction", func(t *testing.T) {
		f := newStatusModelFixture(t, "bend go salary mark")
		a := f.transaction("NEEDS_REVIEW", "INCOME")
		err := f.inTx(func(tx pgx.Tx) error {
			_, err := MarkPayslipIncomeAsSalary(f.ctx, tx, MarkSalaryCommand{HouseholdID: f.household, UserID: f.user, TransactionID: a})
			return err
		})
		if !errors.Is(err, ErrSalaryMarkIneligible) {
			t.Fatalf("mark %v", err)
		}
	})
}
