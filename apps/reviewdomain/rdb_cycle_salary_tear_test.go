package reviewdomain

import (
	"strconv"
	"strings"
	"testing"
)

func rdbCycleSalarySetup(t *testing.T, app *rdaApp) (*bendCycleFixture, string, string) {
	f := newBendCycleFixture(t, app.pool)
	source := f.source("TELEGRAM_TEXT")
	salarySource := f.id(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Acme','acme',true) RETURNING id`, f.household, f.user)
	return f, source, salarySource
}

func rdbCycleSalaryCases() []rdbCase {
	var cases []rdbCase
	for _, line := range fixtureCycleLines() {
		parts := strings.Split(line, "|")
		switch {
		case parts[0] == "basis" && len(parts) == 3:
			spec, want := parts[1], parts[2]
			cases = append(cases, rdbCase{
				name: "basis/" + strings.ReplaceAll(spec, ",", " "),
				run: func(t *testing.T, app *rdaApp) {
					f, source, salarySource := rdbCycleSalarySetup(t, app)
					start := f.salaryEventAt(source, salarySource, "2025-11", "2025-11-05")
					end := f.salaryEventAt(source, salarySource, "2026-03", "2026-03-05")
					caseID := f.cycleCase(start, end)
					account := f.wealthAccount("Savings")
					f.insertCycleTransactions(t, spec, account)
					var oldIncome, oldExpense, oldSavings, oldResidual, income, expense, savings, residual string
					f.must(f.pool.QueryRow(f.ctx, cycleBasisSQL, caseID, f.household).Scan(&oldIncome, &oldExpense, &oldSavings, &oldResidual, &income, &expense, &savings, &residual))
					if got := strings.Join([]string{income, expense, savings, residual}, ","); got != want {
						t.Fatalf("basis = %s, want %s", got, want)
					}
				},
			})
		case parts[0] == "alloc" && len(parts) == 7:
			line := line
			cases = append(cases, rdbCase{
				name: "alloc/" + line,
				run: func(t *testing.T, app *rdaApp) {
					rdbCycleAllocCase(t, app, line)
				},
			})
		case parts[0] == "repoint" && len(parts) == 4:
			line := line
			cases = append(cases, rdbCase{
				name: "repoint/" + line,
				run: func(t *testing.T, app *rdaApp) {
					rdbCycleRepointCase(t, app, line)
				},
			})
		case parts[0] == "void" && len(parts) == 4:
			line := line
			cases = append(cases, rdbCase{
				name: "void/" + line,
				run: func(t *testing.T, app *rdaApp) {
					rdbCycleVoidCase(t, app, line)
				},
			})
		}
	}
	return cases
}

func rdbCycleAllocCase(t *testing.T, app *rdaApp, line string) {
	parts := strings.Split(line, "|")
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
	f, source, salarySource := rdbCycleSalarySetup(t, app)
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
}

func rdbCycleRepointCase(t *testing.T, app *rdaApp, line string) {
	parts := strings.Split(line, "|")
	f, source, salarySource := rdbCycleSalarySetup(t, app)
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
}

func rdbCycleVoidCase(t *testing.T, app *rdaApp, line string) {
	parts := strings.Split(line, "|")
	f, source, salarySource := rdbCycleSalarySetup(t, app)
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
}

func init() {
	RegisterTear(rdbCaseDef("rdb-cycle-salary", rdbCycleSalaryCases(), 50))
}
