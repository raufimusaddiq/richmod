package reviewdomain

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type bendCycleFixture struct {
	t               *testing.T
	ctx             context.Context
	pool            *pgxpool.Pool
	household, user string
}

func newBendCycleFixture(t *testing.T) *bendCycleFixture {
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
	f := &bendCycleFixture{t: t, ctx: ctx, pool: pool}
	stamp := testsupport.UniqueStamp()
	f.must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("bend cycle %d", stamp)).Scan(&f.household))
	f.must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("bend-cycle-%d@example.test", stamp)).Scan(&f.user))
	return f
}

func (f *bendCycleFixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *bendCycleFixture) id(sql string, args ...any) string {
	f.t.Helper()
	var id string
	f.must(f.pool.QueryRow(f.ctx, sql, args...).Scan(&id))
	return id
}

func (f *bendCycleFixture) source(kind string) string {
	f.t.Helper()
	stamp := fmt.Sprint(testsupport.UniqueStamp())
	return f.id(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,$2,$3,now(),$4,'PROCESSED') RETURNING id`, f.household, kind, stamp, []byte(stamp))
}

func (f *bendCycleFixture) wealthAccount(name string) string {
	f.t.Helper()
	return f.id(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,$2,'ASSET','BANK','SAVINGS') RETURNING id`, f.household, name)
}

func fixtureCycleLines(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile("../../verify/bend/cycle_salary/fixture.txt")
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

var cyclePhases = map[string]string{
	"B": "2025-12-31T23:59:59+07:00",
	"S": "2026-01-01T00:00:00+07:00",
	"I": "2026-01-15T12:00:00+07:00",
	"E": "2026-02-01T00:00:00+07:00",
	"A": "2026-02-01T00:00:01+07:00",
}

type cycleSpec struct {
	kind, status, phase, amount string
}

func parseCycleSpecs(t *testing.T, spec string) []cycleSpec {
	t.Helper()
	var specs []cycleSpec
	for _, token := range strings.Split(spec, ",") {
		parts := strings.Split(token, ":")
		if len(parts) != 4 {
			t.Fatalf("cycle spec token %q", token)
		}
		specs = append(specs, cycleSpec{parts[0], parts[1], parts[2], parts[3]})
	}
	return specs
}

var cycleKinds = map[string]struct{ kind, purpose string }{
	"I": {"INCOME", "GENERAL"},
	"E": {"EXPENSE", "GENERAL"},
	"R": {"REFUND", "GENERAL"},
	"S": {"TRANSFER", "SAVINGS_TRANSFER"},
	"V": {"TRANSFER", "INVESTMENT_CONTRIBUTION"},
	"A": {"TRANSFER", "ASSET_PURCHASE"},
	"D": {"TRANSFER", "DEBT_PRINCIPAL_PAYMENT"},
	"T": {"TRANSFER", "INTERNAL_TRANSFER"},
	"J": {"ADJUSTMENT", "GENERAL"},
	"U": {"UNCLASSIFIED", "GENERAL"},
}

var cycleStatuses = map[string]string{
	"C": "CONFIRMED",
	"X": "VOIDED",
	"N": "NEEDS_REVIEW",
	"P": "PENDING",
}

func (f *bendCycleFixture) insertCycleTransactions(t *testing.T, spec string, wealthAccount string) {
	t.Helper()
	for _, s := range parseCycleSpecs(t, spec) {
		kind, ok := cycleKinds[s.kind]
		if !ok {
			t.Fatalf("unknown kind %q", s.kind)
		}
		status, ok := cycleStatuses[s.status]
		if !ok {
			t.Fatalf("unknown status %q", s.status)
		}
		at, ok := cyclePhases[s.phase]
		if !ok {
			t.Fatalf("unknown phase %q", s.phase)
		}
		var related any
		if kind.purpose == "SAVINGS_TRANSFER" || kind.purpose == "INVESTMENT_CONTRIBUTION" || kind.purpose == "ASSET_PURCHASE" || kind.purpose == "DEBT_PRINCIPAL_PAYMENT" {
			related = wealthAccount
		}
		var confirmed any
		if status == "CONFIRMED" {
			confirmed = at
		}
		f.must(func() error {
			_, err := f.pool.Exec(f.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,purpose,related_wealth_account_id,confirmed_at,voided_at) VALUES($1,$2,$3,$4::numeric,$5::timestamptz,$6,$7,$8::timestamptz,CASE WHEN $3='VOIDED' THEN $5::timestamptz END)`, f.household, kind.kind, status, s.amount, at, kind.purpose, related, confirmed)
			return err
		}())
	}
}

func (f *bendCycleFixture) salaryEventAt(sourceEvent, salarySource, period, payDate string) string {
	f.t.Helper()
	transactionID := f.id(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,purpose,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000000,$2::date,'GENERAL',now()) RETURNING id`, f.household, payDate)
	return f.id(`INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,$3::date,$4::date,1000000,$5,'CONFIRMED',$6) RETURNING id`, salarySource, f.household, period+"-01", payDate, transactionID, sourceEvent)
}

func (f *bendCycleFixture) cycleCase(startEvent, endEvent string) string {
	f.t.Helper()
	return f.id(`INSERT INTO cycle_residual_case(household_id,start_salary_event_id,end_salary_event_id,cycle_start,cycle_end,basis_income_idr,basis_expense_idr,basis_savings_idr,basis_residual_idr) VALUES($1,$2,$3,'2026-01-01','2026-02-01',1,0,0,1) RETURNING id`, f.household, startEvent, endEvent)
}

func (f *bendCycleFixture) reviewItem(caseID, status string) string {
	f.t.Helper()
	return f.id(`INSERT INTO review_item(household_id,cycle_residual_case_id,review_type,status,decision,resolved_at) VALUES($1,$2,'CYCLE_RESIDUAL_ALLOCATION',$3,'{"version":1,"reasonCode":"CYCLE_RESIDUAL_ALLOCATION","allowedActions":["ALLOCATE_RETAINED_BALANCE","TRANSACTION_MISSING","LEAVE_UNALLOCATED"]}'::jsonb,CASE WHEN $3='RESOLVED' THEN now() END) RETURNING id`, f.household, caseID, status)
}

func TestCycleBasisMatchesBendFixture(t *testing.T) {
	t.Parallel()
	f := newBendCycleFixture(t)
	source := f.source("TELEGRAM_TEXT")
	salarySource := f.id(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Acme','acme',true) RETURNING id`, f.household, f.user)
	start := f.salaryEventAt(source, salarySource, "2025-11", "2025-11-05")
	end := f.salaryEventAt(source, salarySource, "2026-03", "2026-03-05")
	caseID := f.cycleCase(start, end)
	account := f.wealthAccount("Savings")
	for _, line := range fixtureCycleLines(t) {
		parts := strings.Split(line, "|")
		if parts[0] != "basis" || len(parts) != 3 {
			continue
		}
		t.Run(strings.ReplaceAll(parts[1], ",", " "), func(t *testing.T) {
			f.insertCycleTransactions(t, parts[1], account)
			var oldIncome, oldExpense, oldSavings, oldResidual, income, expense, savings, residual string
			f.must(f.pool.QueryRow(f.ctx, cycleBasisSQL, caseID, f.household).Scan(&oldIncome, &oldExpense, &oldSavings, &oldResidual, &income, &expense, &savings, &residual))
			got := strings.Join([]string{income, expense, savings, residual}, ",")
			if got != parts[2] {
				t.Fatalf("basis = %s, want %s", got, parts[2])
			}
			f.must(func() error {
				_, err := f.pool.Exec(f.ctx, `DELETE FROM transaction WHERE household_id=$1 AND confirmed_at IS NOT NULL AND transaction_at >= '2025-12-01' AND transaction_at < '2026-03-01'`, f.household)
				return err
			}())
		})
	}
}

func TestCycleAllocationsMatchBendFixture(t *testing.T) {
	t.Parallel()
	for _, line := range fixtureCycleLines(t) {
		parts := strings.Split(line, "|")
		if parts[0] != "alloc" || len(parts) != 7 {
			continue
		}
		t.Run(line, func(t *testing.T) {
			residual, err1 := strconv.Atoi(parts[1])
			_, err2 := strconv.Atoi(parts[2])
			_, err3 := strconv.Atoi(parts[3])
			want, err4 := strconv.Atoi(parts[6])
			if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
				t.Fatalf("bad alloc fixture %q", line)
			}
			if residual <= 0 {
				if want != 0 {
					t.Fatalf("zero residual wrote %d", want)
				}
				return
			}
			f := newBendCycleFixture(t)
			source := f.source("TELEGRAM_TEXT")
			salarySource := f.id(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Acme','acme',true) RETURNING id`, f.household, f.user)
			start := f.salaryEventAt(source, salarySource, "2025-11", "2025-11-05")
			end := f.salaryEventAt(source, salarySource, "2026-03", "2026-03-05")
			first := f.wealthAccount("First")
			second := f.wealthAccount("Second")
			caseID := f.id(`INSERT INTO cycle_residual_case(household_id,start_salary_event_id,end_salary_event_id,cycle_start,cycle_end,basis_income_idr,basis_expense_idr,basis_savings_idr,basis_residual_idr) VALUES($1,$2,$3,'2026-01-01','2026-02-01',$4,0,0,$4) RETURNING id`, f.household, start, end, residual)
			itemStatus := "OPEN"
			if parts[5] == "RESOLVED" {
				itemStatus = "RESOLVED"
			}
			item := f.reviewItem(caseID, itemStatus)
			f.id(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,purpose,confirmed_at) VALUES($1,'INCOME','CONFIRMED',$2,'2026-01-15','GENERAL',now()) RETURNING id`, f.household, residual)
			allocations := []CycleAllocation{{WealthAccountID: first, AmountIDR: parts[2]}}
			secondAccount := second
			if parts[4] == "1" {
				secondAccount = first
			}
			allocations = append(allocations, CycleAllocation{WealthAccountID: secondAccount, AmountIDR: parts[3]})
			tx, err := f.pool.Begin(f.ctx)
			f.must(err)
			defer tx.Rollback(f.ctx)
			_, err = ApplyCycleResidual(f.ctx, tx, CycleResidualCommand{HouseholdID: f.household, CaseID: caseID, ReviewItemID: item, ActorUserID: f.user, Action: "ALLOCATE_RETAINED_BALANCE", Allocations: allocations})
			if err != nil && want != 0 {
				t.Fatalf("ApplyCycleResidual error = %v", err)
			}
			if err == nil {
				f.must(tx.Commit(f.ctx))
			}
			var written int
			f.must(f.pool.QueryRow(f.ctx, `SELECT COALESCE(sum(amount_idr),0)::int FROM cycle_residual_allocation WHERE cycle_residual_case_id=$1`, caseID).Scan(&written))
			if written != want {
				t.Fatalf("written = %d, want %d (%s)", written, want, line)
			}
		})
	}
}

func TestCycleSalaryTransitionsMatchBendFixture(t *testing.T) {
	t.Parallel()
	for _, line := range fixtureCycleLines(t) {
		parts := strings.Split(line, "|")
		if parts[0] != "repoint" || len(parts) != 4 {
			continue
		}
		t.Run(line, func(t *testing.T) {
			f := newBendCycleFixture(t)
			source := f.source("TELEGRAM_TEXT")
			salarySource := f.id(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Acme','acme',true) RETURNING id`, f.household, f.user)
			var oldTx *string
			if parts[1] != "NONE" {
				status := "CONFIRMED"
				if strings.HasPrefix(parts[1], "VOIDED") {
					status = "VOIDED"
				}
				transactionID := f.id(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,purpose,confirmed_at,voided_at) VALUES($1,'INCOME',$2,1000000,'2026-04-01','GENERAL',CASE WHEN $2='CONFIRMED' THEN now() END,CASE WHEN $2='VOIDED' THEN now() END) RETURNING id`, f.household, status)
				oldTx = &transactionID
				f.id(`INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,'2026-04-01','2026-04-01',1000000,$3,$4,$5) RETURNING id`, salarySource, f.household, transactionID, status, source)
			}
			newTx := f.id(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,purpose,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000000,'2026-04-03','GENERAL',now()) RETURNING id`, f.household)
			tx, err := f.pool.Begin(f.ctx)
			f.must(err)
			defer tx.Rollback(f.ctx)
			_, err = RecordSalaryEvent(f.ctx, tx, SalaryCommand{HouseholdID: f.household, UserID: f.user, Employer: "Acme", Period: "2026-04", PayDate: "2026-04-03", NetPay: "1000000", Transaction: newTx, SourceEvent: source})
			f.must(err)
			f.must(tx.Commit(f.ctx))
			var got string
			f.must(f.pool.QueryRow(f.ctx, `SELECT transaction_id::text FROM salary_event WHERE salary_source_id=$1 AND payroll_period='2026-04-01'`, salarySource).Scan(&got))
			want := newTx
			if strings.HasSuffix(parts[3], "OLD") && oldTx != nil {
				want = *oldTx
			}
			if got != want {
				t.Fatalf("event transaction = %s, want %s (%s)", got, want, line)
			}
		})
	}
}

func TestVoidSalaryClosesCyclesMatchesBendFixture(t *testing.T) {
	t.Parallel()
	for _, line := range fixtureCycleLines(t) {
		parts := strings.Split(line, "|")
		if parts[0] != "void" || len(parts) != 4 {
			continue
		}
		t.Run(line, func(t *testing.T) {
			f := newBendCycleFixture(t)
			source := f.source("TELEGRAM_TEXT")
			salarySource := f.id(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Acme','acme',true) RETURNING id`, f.household, f.user)
			start := f.salaryEventAt(source, salarySource, "2026-01", "2026-01-05")
			end := f.salaryEventAt(source, salarySource, "2026-02", "2026-02-05")
			caseID := f.cycleCase(start, end)
			itemStatus := "OPEN"
			if parts[2] == "RESOLVED" {
				itemStatus = "RESOLVED"
			}
			item := f.reviewItem(caseID, itemStatus)
			boundTransaction := f.id(`SELECT transaction_id::text FROM salary_event WHERE id=$1`, end)
			if parts[1] != "1" {
				boundTransaction = f.id(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,purpose,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1,'2026-01-20','GENERAL',now()) RETURNING id`, f.household)
			}
			tx, err := f.pool.Begin(f.ctx)
			f.must(err)
			defer tx.Rollback(f.ctx)
			f.must(CloseCyclesForVoidedSalary(f.ctx, tx, f.household, boundTransaction, f.user))
			f.must(tx.Commit(f.ctx))
			var got string
			f.must(f.pool.QueryRow(f.ctx, `SELECT status FROM review_item WHERE id=$1`, item).Scan(&got))
			if got != parts[3] {
				t.Fatalf("review item = %s, want %s (%s)", got, parts[3], line)
			}
		})
	}
}
