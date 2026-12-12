package reviewdomain

import (
	"context"
	"fmt"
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

func newBendCycleFixture(t *testing.T, pool *pgxpool.Pool) *bendCycleFixture {
	t.Helper()
	ctx := context.Background()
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

func fixtureCycleLines() []string {
	raw, err := testsupport.ReadGolden("cycle_salary", "fixture.txt")
	if err != nil {
		panic(err)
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
