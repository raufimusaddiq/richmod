package reviewdomain

import (
	"errors"
	"fmt"
	"testing"
)

type rdbSplitCase struct {
	name        string
	allocate    []CycleAllocation
	want        error
	written     int
	residualSum string
}

func rdbSplitCases() []rdbSplitCase {
	return []rdbSplitCase{
		{name: "two parts sum to residual", allocate: []CycleAllocation{{AmountIDR: "100000"}, {AmountIDR: "200000"}}, written: 2, residualSum: "300000"},
		{name: "same parts in reverse order", allocate: []CycleAllocation{{AmountIDR: "200000"}, {AmountIDR: "100000"}}, written: 2, residualSum: "300000"},
		{name: "one part equals residual", allocate: []CycleAllocation{{AmountIDR: "300000"}}, written: 1, residualSum: "300000"},
		{name: "three accounts sum to residual", allocate: []CycleAllocation{{AmountIDR: "100000"}, {AmountIDR: "50000"}, {AmountIDR: "150000"}}, written: 3, residualSum: "300000"},
		{name: "four accounts sum to residual", allocate: []CycleAllocation{{AmountIDR: "50000"}, {AmountIDR: "50000"}, {AmountIDR: "100000"}, {AmountIDR: "100000"}}, written: 4, residualSum: "300000"},
		{name: "four accounts with a zero part", allocate: []CycleAllocation{{AmountIDR: "0"}, {AmountIDR: "100000"}, {AmountIDR: "100000"}, {AmountIDR: "100000"}}, want: ErrCycleAllocationInvalid},
		{name: "repeated account", allocate: []CycleAllocation{{AmountIDR: "100000"}, {AmountIDR: "200000"}}, want: ErrCycleAllocationDuplicate},
		{name: "sum above residual", allocate: []CycleAllocation{{AmountIDR: "100000"}, {AmountIDR: "400000"}}, want: ErrCycleAllocationMismatch},
		{name: "zero part", allocate: []CycleAllocation{{AmountIDR: "0"}, {AmountIDR: "300000"}}, want: ErrCycleAllocationInvalid},
		{name: "no parts", allocate: nil, want: ErrCycleAllocationsRequired},
	}
}

func rdbSplitAccounts(t *testing.T, f *bendCycleFixture) []string {
	names := []string{"A", "B", "C", "D"}
	out := make([]string, len(names))
	for i, name := range names {
		out[i] = f.id(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,$2,'ASSET','BANK','SAVINGS') RETURNING id`, f.household, name)
	}
	return out
}

func rdbSplitRun(t *testing.T, app *rdaApp, index int, tc rdbSplitCase) {
	f := newBendCycleFixture(t, app.pool)
	source := f.source("TELEGRAM_TEXT")
	event := func(salarySource, date string) string {
		transactionID := f.id(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,purpose,confirmed_at) VALUES($1,'INCOME','CONFIRMED',300000,$2::date,'GENERAL',now()) RETURNING id`, f.household, date)
		return f.id(`INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,$3::date,$3::date,300000,$4,'CONFIRMED',$5) RETURNING id`, salarySource, f.household, date, transactionID, source)
	}
	accounts := rdbSplitAccounts(t, f)
	allocate := make([]CycleAllocation, len(tc.allocate))
	for i, a := range tc.allocate {
		allocate[i] = CycleAllocation{WealthAccountID: accounts[i%len(accounts)], AmountIDR: a.AmountIDR}
	}
	switch tc.name {
	case "repeated account":
		allocate[1].WealthAccountID = allocate[0].WealthAccountID
	case "same parts in reverse order":
		allocate = []CycleAllocation{{WealthAccountID: accounts[1], AmountIDR: "200000"}, {WealthAccountID: accounts[0], AmountIDR: "100000"}}
	case "four accounts sum to residual", "four accounts with a zero part":
		allocate = allocate[:4]
	}
	month := 1 + index
	startDate := fmt.Sprintf("2026-%02d-01", month)
	endDate := fmt.Sprintf("2026-%02d-01", month+1)
	salarySource := f.id(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,$3,$4,false) RETURNING id`, f.household, f.user, fmt.Sprintf("Test %d", index), fmt.Sprintf("test-%d", index))
	start, end := event(salarySource, startDate), event(salarySource, "2030-01-01")
	fresh := f.id(`INSERT INTO cycle_residual_case(household_id,start_salary_event_id,end_salary_event_id,cycle_start,cycle_end,basis_income_idr,basis_expense_idr,basis_savings_idr,basis_residual_idr) VALUES($1,$2,$3,$4::date,$5::date,300000,0,0,300000) RETURNING id`, f.household, start, end, startDate, endDate)
	freshItem := f.id(`INSERT INTO review_item(household_id,cycle_residual_case_id,review_type,status,decision) VALUES($1,$2,'CYCLE_RESIDUAL_ALLOCATION','OPEN','{"version":1,"reasonCode":"CYCLE_RESIDUAL_ALLOCATION","allowedActions":["ALLOCATE_RETAINED_BALANCE"]}'::jsonb) RETURNING id`, f.household, fresh)
	tx, err := f.pool.Begin(f.ctx)
	f.must(err)
	defer tx.Rollback(f.ctx)
	_, err = ApplyCycleResidual(f.ctx, tx, CycleResidualCommand{
		HouseholdID: f.household, CaseID: fresh, ReviewItemID: freshItem, ActorUserID: f.user, Action: "ALLOCATE_RETAINED_BALANCE",
		Allocations: allocate,
	})
	if tc.want != nil {
		if !errors.Is(err, tc.want) {
			t.Fatalf("ApplyCycleResidual error = %v, want %v", err, tc.want)
		}
		var written int
		f.must(f.pool.QueryRow(f.ctx, `SELECT count(*) FROM cycle_residual_allocation WHERE cycle_residual_case_id=$1`, fresh).Scan(&written))
		if written != 0 {
			t.Fatalf("allocations written on rejected split = %d, want 0", written)
		}
		return
	}
	if err != nil {
		t.Fatalf("ApplyCycleResidual error = %v", err)
	}
	if err := tx.Commit(f.ctx); err != nil {
		t.Fatal(err)
	}
	var written int
	var sum string
	f.must(f.pool.QueryRow(f.ctx, `SELECT count(*),COALESCE(sum(amount_idr),0)::text FROM cycle_residual_allocation WHERE cycle_residual_case_id=$1`, fresh).Scan(&written, &sum))
	if written != tc.written || sum != tc.residualSum {
		t.Fatalf("written=%d sum=%s, want %d rows summing %s", written, sum, tc.written, tc.residualSum)
	}
	retry, err := f.pool.Begin(f.ctx)
	f.must(err)
	defer retry.Rollback(f.ctx)
	if _, err := ApplyCycleResidual(f.ctx, retry, CycleResidualCommand{
		HouseholdID: f.household, CaseID: fresh, ReviewItemID: freshItem, ActorUserID: f.user, Action: "ALLOCATE_RETAINED_BALANCE",
		Allocations: allocate,
	}); err == nil {
		t.Fatal("retry succeeded, want a refused second allocation")
	}
	var afterRetry int
	f.must(f.pool.QueryRow(f.ctx, `SELECT count(*) FROM cycle_residual_allocation WHERE cycle_residual_case_id=$1`, fresh).Scan(&afterRetry))
	if afterRetry != written {
		t.Fatalf("retry duplicated allocations: %d, want %d", afterRetry, written)
	}
}

func rdbSecondAllocationCase(t *testing.T, app *rdaApp) {
	f := newBendCycleFixture(t, app.pool)
	source := f.source("TELEGRAM_TEXT")
	salarySource := f.id(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Test','test',true) RETURNING id`, f.household, f.user)
	event := func(date string) string {
		transactionID := f.id(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,purpose,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000000,$2::date,'GENERAL',now()) RETURNING id`, f.household, date)
		return f.id(`INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,$3::date,$3::date,1000000,$4,'CONFIRMED',$5) RETURNING id`, salarySource, f.household, date, transactionID, source)
	}
	start, end := event("2026-01-01"), event("2026-02-01")
	caseID := f.id(`INSERT INTO cycle_residual_case(household_id,start_salary_event_id,end_salary_event_id,cycle_start,cycle_end,basis_income_idr,basis_expense_idr,basis_savings_idr,basis_residual_idr) VALUES($1,$2,$3,'2026-01-01','2026-02-01',1000000,0,0,1000000) RETURNING id`, f.household, start, end)
	itemID := f.id(`INSERT INTO review_item(household_id,cycle_residual_case_id,review_type,status,decision) VALUES($1,$2,'CYCLE_RESIDUAL_ALLOCATION','OPEN','{"version":1,"reasonCode":"CYCLE_RESIDUAL_ALLOCATION","allowedActions":["ALLOCATE_RETAINED_BALANCE","TRANSACTION_MISSING","LEAVE_UNALLOCATED"]}'::jsonb) RETURNING id`, f.household, caseID)
	first := f.id(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Tambahan','ASSET','BANK','SAVINGS') RETURNING id`, f.household)
	second := f.id(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Cadangan','ASSET','BANK','SAVINGS') RETURNING id`, f.household)
	allocate := func(account string) error {
		tx, err := f.pool.Begin(f.ctx)
		f.must(err)
		defer tx.Rollback(f.ctx)
		_, err = ApplyCycleResidual(f.ctx, tx, CycleResidualCommand{
			HouseholdID: f.household, CaseID: caseID, ReviewItemID: itemID, ActorUserID: f.user, Action: "ALLOCATE_RETAINED_BALANCE",
			Allocations: []CycleAllocation{{WealthAccountID: account, AmountIDR: "1000000"}},
		})
		if err != nil {
			return err
		}
		return tx.Commit(f.ctx)
	}
	f.must(allocate(first))
	if err := allocate(first); !errors.Is(err, ErrCycleCaseNotFound) {
		t.Fatalf("same-account retry error = %v, want ErrCycleCaseNotFound", err)
	}
	if err := allocate(second); !errors.Is(err, ErrCycleCaseNotFound) {
		t.Fatalf("second allocation error = %v, want ErrCycleCaseNotFound", err)
	}
	var allocations int
	f.must(f.pool.QueryRow(f.ctx, `SELECT count(*) FROM cycle_residual_allocation WHERE cycle_residual_case_id=$1`, caseID).Scan(&allocations))
	if allocations != 1 {
		t.Fatalf("allocations = %d, want 1", allocations)
	}
}

func rdbCycleSplitCases() []rdbCase {
	splits := rdbSplitCases()
	cases := make([]rdbCase, 0, len(splits)+1)
	for i, tc := range splits {
		i, tc := i, tc
		cases = append(cases, rdbCase{
			name: "split/" + tc.name,
			run: func(t *testing.T, app *rdaApp) {
				rdbSplitRun(t, app, i, tc)
			},
		})
	}
	cases = append(cases, rdbCase{"second-allocation", rdbSecondAllocationCase})
	return cases
}

func init() {
	RegisterTear(rdbCaseDef("rdb-cycle-split", rdbCycleSplitCases(), 5))
}
