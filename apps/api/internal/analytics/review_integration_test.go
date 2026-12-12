package analytics

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/api/internal/auth"
	"github.com/raufimusaddiq/richmod/apps/api/internal/ledger"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/clock"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type reviewFixture struct {
	pool                                                 *pgxpool.Pool
	household, user, source, category, merchant, account string
}

func cycleReviewFixture(t *testing.T) reviewFixture {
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
	f := reviewFixture{pool: pool}
	stamp := testsupport.UniqueStamp()
	insert := func(target *string, sql string, args ...any) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	insert(&f.household, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("Cycle review %d", stamp))
	insert(&f.user, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Review member','unused') RETURNING id`, fmt.Sprintf("cycle-review-%d@example.test", stamp))
	insert(&f.source, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Fixture salary','fixture salary',true) RETURNING id`, f.household, f.user)
	insert(&f.category, `INSERT INTO category(household_id,name,slug) VALUES($1,'Dining','fixture-dining') RETURNING id`, f.household)
	insert(&f.merchant, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Fixture cafe') RETURNING id`, f.household)
	insert(&f.account, `INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Fixture savings','ASSET','BANK','SAVINGS') RETURNING id`, f.household)
	if _, err := pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, f.household, f.user); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f reviewFixture) anchor(t *testing.T, date string) {
	t.Helper()
	ctx := context.Background()
	var event, transaction string
	if err := f.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'SYSTEM',$2::text,($2::text::date::timestamp AT TIME ZONE 'Asia/Jakarta'),decode(md5($2::text),'hex'),'PROCESSED') RETURNING id`, f.household, date).Scan(&event); err != nil {
		t.Fatal(err)
	}
	if err := f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,created_by_user_id) VALUES($1,'INCOME','CONFIRMED',10000000,($2::date::timestamp AT TIME ZONE 'Asia/Jakarta'),now(),$3) RETURNING id`, f.household, date, f.user).Scan(&transaction); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO salary_event(household_id,salary_source_id,payroll_period,pay_date,net_pay,transaction_id,source_event_id,status) VALUES($1,$2,$3::date,$3::date,10000000,$4,$5,'CONFIRMED')`, f.household, f.source, date, transaction, event); err != nil {
		t.Fatal(err)
	}
}

func (f reviewFixture) transaction(t *testing.T, date, typ, status, amount string, categorized bool) string {
	t.Helper()
	var id string
	var category, merchant, account *string
	if categorized {
		category = &f.category
		merchant = &f.merchant
	}
	purpose := "GENERAL"
	if typ == "TRANSFER" {
		purpose = "SAVINGS_TRANSFER"
		account = &f.account
	}
	err := f.pool.QueryRow(context.Background(), `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,voided_at,category_id,merchant_id,created_by_user_id,purpose,related_wealth_account_id) VALUES($1,$2,$3,$4::numeric,($5::date::timestamp AT TIME ZONE 'Asia/Jakarta')+interval '10 hours',CASE WHEN $3='CONFIRMED' THEN now() ELSE NULL END,CASE WHEN $3='VOIDED' THEN now() END,$6,$7,$8,$9,$10) RETURNING id`, f.household, typ, status, amount, date, category, merchant, f.user, purpose, account).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (f reviewFixture) review(t *testing.T, query string) cycleReview {
	t.Helper()
	h := NewCycleHandler(f.pool, func() time.Time { return time.Date(2026, 9, 10, 12, 0, 0, 0, clock.HouseholdLocation()) })
	r := httptest.NewRequest(http.MethodGet, "/api/v1/analytics/cycle-review"+query, nil)
	r = r.WithContext(auth.ContextWithPrincipal(r.Context(), auth.Principal{UserID: f.user, Household: &auth.Membership{HouseholdID: f.household, Role: "OWNER"}}))
	w := httptest.NewRecorder()
	h.CycleReview(w, r)
	if w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("financial facts must not be cached as immutable closed-cycle data")
	}
	facts := cycleReview{PreviousCycleCashflow: []string{"missing"}}
	if err := json.Unmarshal(w.Body.Bytes(), &facts); err != nil {
		t.Fatal(err)
	}
	return facts
}

func TestCycleReviewRefundBaselinesDriversWealthAndIsolation(t *testing.T) {
	f := cycleReviewFixture(t)
	output := captureProductEvents(t)
	for _, date := range []string{"2026-05-01", "2026-06-01", "2026-07-01", "2026-08-01", "2026-09-01"} {
		f.anchor(t, date)
	}
	for i, amount := range []string{"1350000", "1500000", "700000", "1450000"} {
		f.transaction(t, fmt.Sprintf("2026-%02d-05", i+5), "EXPENSE", "CONFIRMED", amount, true)
	}
	f.transaction(t, "2026-08-06", "REFUND", "CONFIRMED", "50000", true)
	f.transaction(t, "2026-08-07", "TRANSFER", "CONFIRMED", "2000000", false)
	unresolved := f.transaction(t, "2026-08-08", "EXPENSE", "NEEDS_REVIEW", "7777777", true)
	if _, err := f.pool.Exec(context.Background(), `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'UNKNOWN_MERCHANT','OPEN','{"version":1,"reasonCode":"UNKNOWN_MERCHANT","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb)`, f.household, unresolved); err != nil {
		t.Fatal(err)
	}
	f.transaction(t, "2026-09-01", "EXPENSE", "CONFIRMED", "9999999", true)
	f.transaction(t, "2026-08-31", "EXPENSE", "VOIDED", "8888888", true)
	for i, item := range []struct{ at, value string }{{"2026-07-31T23:00:00+07:00", "20000000"}, {"2026-08-31T23:00:00+07:00", "30000000"}, {"2026-09-05T10:00:00+07:00", "99999999"}} {
		var snapshot string
		if err := f.pool.QueryRow(context.Background(), `INSERT INTO wealth_snapshot(household_id,observed_at,created_by_user_id) VALUES($1,$2::timestamptz,$3) RETURNING id`, f.household, item.at, f.user).Scan(&snapshot); err != nil {
			t.Fatal(err)
		}
		if _, err := f.pool.Exec(context.Background(), `INSERT INTO wealth_snapshot_item(snapshot_id,wealth_account_id,value_idr,source) VALUES($1,$2,$3::numeric,'MANUAL')`, snapshot, f.account, item.value); err != nil {
			t.Fatalf("snapshot %d: %v", i, err)
		}
	}
	facts := f.review(t, "?cycle_start=2026-08-01")
	if facts.Period.State != "CLOSED" || *facts.Period.End != "2026-09-01" || len(facts.Daily) != 31 {
		t.Fatalf("period=%+v days=%d", facts.Period, len(facts.Daily))
	}
	if facts.Cashflow.Expense != "1400000" || facts.Cashflow.Income != "10000000" || facts.Cashflow.Net != "8600000" || facts.Cashflow.Allocated != "2000000" || facts.Cashflow.Unallocated != "6600000" {
		t.Fatalf("cashflow=%+v", facts.Cashflow)
	}
	if !facts.Comparison.Median3Available || *facts.Comparison.Expense.Previous != "700000" || *facts.Comparison.Expense.Median != "1350000" {
		t.Fatalf("comparison=%+v", facts.Comparison)
	}
	if len(facts.Categories) != 1 || *facts.Categories[0].Contribution != "1.0000" || len(facts.Categories[0].Merchants) != 1 || len(facts.Categories[0].Transactions) != 2 {
		t.Fatalf("categories=%+v", facts.Categories)
	}
	if len(facts.Destinations) != 1 || facts.Destinations[0].Amount != "2000000" || len(facts.Members) != 1 {
		t.Fatalf("destinations=%+v members=%+v", facts.Destinations, facts.Members)
	}
	if facts.Wealth.Current.NetWorth != "30000000" || facts.Wealth.Previous.NetWorth != "20000000" || *facts.Wealth.Change != "10000000" || *facts.Wealth.Cashflow != "8600000" || *facts.Wealth.Other != "1400000" {
		t.Fatalf("wealth=%+v", facts.Wealth)
	}
	if len(facts.Quality) != 1 || facts.Quality[0].Kind != "OPEN_REVIEWS" || facts.Quality[0].Count != 1 {
		t.Fatalf("quality=%+v", facts.Quality)
	}
	other := cycleReviewFixture(t)
	other.anchor(t, "2026-08-01")
	other.anchor(t, "2026-09-01")
	other.transaction(t, "2026-08-05", "EXPENSE", "CONFIRMED", "44444444", true)
	isolated := f.review(t, "?cycle_start=2026-08-01")
	if isolated.Cashflow != facts.Cashflow || isolated.Wealth.Current.ID != facts.Wealth.Current.ID {
		t.Fatal("another household changed financial facts")
	}
	assertProductEvents(t, output, "CYCLE_REVIEW_OPENED", 2, "version", "period_kind", "period_state")
}

func TestCycleReviewHistoryAvailabilityAndActiveElapsedDays(t *testing.T) {
	t.Parallel()
	f := cycleReviewFixture(t)
	fallback := f.review(t, "")
	if fallback.Period.Kind != "CALENDAR_MONTH" || fallback.Comparison.Previous != nil || fallback.Comparison.Median3Available {
		t.Fatalf("fallback=%+v", fallback)
	}
	f.anchor(t, "2026-08-01")
	noHistory := f.review(t, "")
	if noHistory.Comparison.EligibleCycles != 0 || noHistory.Comparison.Expense.Previous != nil || noHistory.PreviousCycleCashflow != nil {
		t.Fatalf("history=%+v", noHistory.Comparison)
	}
	f.anchor(t, "2026-09-01")
	f.anchor(t, "2026-10-01")
	f.transaction(t, "2026-08-05", "EXPENSE", "CONFIRMED", "1000", true)
	f.transaction(t, "2026-08-20", "EXPENSE", "CONFIRMED", "9000", true)
	f.transaction(t, "2026-09-05", "EXPENSE", "CONFIRMED", "1500", true)
	f.transaction(t, "2026-09-11", "EXPENSE", "CONFIRMED", "9999", true)
	active := f.review(t, "")
	if curve := active.PreviousCycleCashflow; len(curve) != 31 || curve[0] != "10000000" || curve[4] != "9999000" || curve[19] != "9990000" {
		t.Fatalf("expected the full previous cycle curve alongside the elapsed comparison, got %v", curve)
	}
	if active.Period.Start != "2026-09-01" || active.Period.End != nil || active.Period.State != "ACTIVE" || len(active.Daily) != 10 || active.Cashflow.Expense != "1500" {
		t.Fatalf("active=%+v", active)
	}
	if active.Comparison.Mode != "ELAPSED_DAYS" || active.Comparison.EligibleCycles != 1 || *active.Comparison.Expense.Previous != "1000" || active.Comparison.Median3Available {
		t.Fatalf("elapsed comparison=%+v", active.Comparison)
	}
	if active.Takeaways.Where != "Dining menghabiskan 100% pengeluaran siklus ini." || active.Takeaways.Pace != "Hari ke-10: Rp 1.500 · siklus lalu Rp 1.000 (10 hari)." {
		t.Fatalf("takeaways=%+v", active.Takeaways)
	}
	for _, cycle := range active.Cycles {
		if cycle.Start == "2026-08-01" && (cycle.MeasuredUntil != "2026-08-11" || active.Comparison.Previous == nil || cycle.MeasuredUntil != active.Comparison.Previous.MeasuredUntil) {
			t.Fatalf("cycle list cutoff=%+v previous=%+v", cycle, active.Comparison.Previous)
		}
	}
	var unchangedSnapshot string
	if err := f.pool.QueryRow(context.Background(), `INSERT INTO wealth_snapshot(household_id,observed_at,created_by_user_id) VALUES($1,'2026-08-31T08:00:00+07:00',$2) RETURNING id`, f.household, f.user).Scan(&unchangedSnapshot); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(context.Background(), `INSERT INTO wealth_snapshot_item(snapshot_id,wealth_account_id,value_idr,source) VALUES($1,$2,40000000,'MANUAL')`, unchangedSnapshot, f.account); err != nil {
		t.Fatal(err)
	}
	unchanged := f.review(t, "?cycle_start=2026-09-01")
	for _, blocker := range unchanged.Quality {
		if blocker.Kind == "WEALTH_SNAPSHOT_UNCHANGED" {
			t.Fatalf("a snapshot must never be reported as unchanged against itself: %+v", unchanged.Quality)
		}
	}
	if unchanged.Wealth.Current != nil || unchanged.Wealth.Previous == nil || unchanged.Wealth.Previous.ID != unchangedSnapshot || unchanged.Wealth.Change != nil || !hasBlocker(unchanged, "WEALTH_SNAPSHOT_BEFORE_CYCLE") {
		t.Fatalf("wealth=%+v quality=%+v", unchanged.Wealth, unchanged.Quality)
	}
	f.transaction(t, "2026-09-08", "EXPENSE", "CONFIRMED", "2500", false)
	quality := f.review(t, "")
	found := false
	for _, b := range quality.Quality {
		if b.Kind == "UNCATEGORIZED_EXPENSE" {
			found = b.Count == 1 && *b.Amount == "2500"
		}
	}
	if !found {
		t.Fatalf("uncategorized blocker=%+v", quality.Quality)
	}
}

func TestCycleReviewAuthAndInvalidSelection(t *testing.T) {
	f := cycleReviewFixture(t)
	output := captureProductEvents(t)
	f.anchor(t, "2026-09-01")
	h := NewHandler(f.pool)
	for _, item := range []struct {
		query     string
		principal bool
		status    int
	}{{"", false, 403}, {"?cycle_start=invalid", true, 400}, {"?cycle_start=2026-08-01", true, 404}, {"?cycle_start=2026-10-01", true, 404}} {
		r := httptest.NewRequest("GET", "/api/v1/analytics/cycle-review"+item.query, nil)
		if item.principal {
			r = r.WithContext(auth.ContextWithPrincipal(r.Context(), auth.Principal{HouseholdID: f.household, HasHousehold: true}))
		}
		w := httptest.NewRecorder()
		h.CycleReview(w, r)
		if w.Code != item.status {
			t.Fatalf("query=%s got=%d want=%d body=%s", item.query, w.Code, item.status, w.Body.String())
		}
	}
	assertProductEvents(t, output, "CYCLE_REVIEW_OPENED", 0)
}

func TestClosedCycleRecomputesAfterHistoricalCorrection(t *testing.T) {
	t.Parallel()
	f := cycleReviewFixture(t)
	for _, date := range []string{"2026-06-01", "2026-07-01", "2026-08-01", "2026-09-01"} {
		f.anchor(t, date)
	}
	previous := f.transaction(t, "2026-07-05", "EXPENSE", "CONFIRMED", "1000", true)
	current := f.transaction(t, "2026-08-05", "EXPENSE", "CONFIRMED", "1500", true)
	before := f.review(t, "?cycle_start=2026-08-01")
	if before.Cashflow.Expense != "1500" || *before.Comparison.Expense.Previous != "1000" {
		t.Fatalf("initial facts=%+v", before.Comparison)
	}
	if _, err := f.pool.Exec(context.Background(), `UPDATE transaction SET amount=amount+500 WHERE id=$1 OR id=$2`, previous, current); err != nil {
		t.Fatal(err)
	}
	after := f.review(t, "?cycle_start=2026-08-01")
	if after.Period.State != "CLOSED" || after.Cashflow.Expense != "2000" || *after.Comparison.Expense.Previous != "1500" || after.Categories[0].Amount != "2000" {
		t.Fatal("closed-cycle correction did not invalidate totals/baseline/drivers")
	}
}

func TestCycleReviewHistorySeriesWindowAndReconciliation(t *testing.T) {
	t.Parallel()
	f := cycleReviewFixture(t)
	for _, date := range []string{"2026-06-01", "2026-07-01", "2026-08-01", "2026-09-01"} {
		f.anchor(t, date)
	}
	f.transaction(t, "2026-06-05", "EXPENSE", "CONFIRMED", "1000", true)
	f.transaction(t, "2026-06-06", "EXPENSE", "CONFIRMED", "400", false)
	f.transaction(t, "2026-07-05", "EXPENSE", "CONFIRMED", "2000", true)
	f.transaction(t, "2026-07-06", "REFUND", "CONFIRMED", "500", true)
	f.transaction(t, "2026-08-05", "EXPENSE", "CONFIRMED", "1500", true)
	f.transaction(t, "2026-08-06", "TRANSFER", "CONFIRMED", "700", false)
	f.transaction(t, "2026-09-05", "EXPENSE", "CONFIRMED", "900", true)
	f.transaction(t, "2026-09-12", "EXPENSE", "CONFIRMED", "9999", true)

	review := f.review(t, "")
	if len(review.History) != 4 {
		t.Fatalf("default window should hold every cycle (<=6): %+v", review.History)
	}
	for i, start := range []string{"2026-06-01", "2026-07-01", "2026-08-01", "2026-09-01"} {
		if review.History[i].Start != start || review.CategoryHistory.CycleStarts[i] != start {
			t.Fatalf("history must be ascending and match the matrix columns: %+v %v", review.History, review.CategoryHistory.CycleStarts)
		}
	}
	closed, refunded, saved, active := review.History[0], review.History[1], review.History[2], review.History[3]
	if closed.ExpenseDelta != nil || *refunded.ExpenseDelta != "100" || *saved.ExpenseDelta != "0" || *active.ExpenseDelta != "-600" {
		t.Fatalf("expense deltas must follow the preceding entry: %+v", review.History)
	}
	if closed.State != "CLOSED" || *closed.End != "2026-07-01" || closed.MeasuredUntil != "2026-07-01" || closed.Income != "10000000" || closed.GrossExpense != "1400" || closed.Expense != "1400" || closed.Refund != "0" {
		t.Fatalf("closed=%+v", closed)
	}
	if refunded.GrossExpense != "2000" || refunded.Refund != "500" || refunded.Expense != "1500" {
		t.Fatalf("refund must reduce expense, not income: %+v", refunded)
	}
	if saved.SavingsAllocated != "700" || saved.Expense != "1500" {
		t.Fatalf("transfers are savings, never expense: %+v", saved)
	}
	if active.State != "ACTIVE" || active.End != nil || active.MeasuredUntil != "2026-09-11" || active.Expense != "900" {
		t.Fatalf("active cycle is measured to its cutoff only: %+v", active)
	}
	rows := map[string][]string{}
	for _, row := range review.CategoryHistory.Rows {
		rows[row.Name] = row.Amounts
	}
	if got := fmt.Sprint(rows["Dining"]); got != "[1000 1500 1500 900]" || fmt.Sprint(rows["Belum dikategorikan"]) != "[400 0 0 0]" {
		t.Fatalf("matrix rows=%v", rows)
	}
	for i, cycle := range review.History {
		listed := "0"
		for _, row := range review.CategoryHistory.Rows {
			listed = add(listed, row.Amounts[i])
		}
		if add(listed, review.CategoryHistory.Other.Amounts[i]) != cycle.Expense {
			t.Fatalf("column %d does not reconcile to net expense: listed=%s other=%s expense=%s", i, listed, review.CategoryHistory.Other.Amounts[i], cycle.Expense)
		}
	}

	if got := f.review(t, "?history=2").History; len(got) != 2 || got[0].Start != "2026-08-01" || got[1].Start != "2026-09-01" {
		t.Fatalf("newest window=%+v", got)
	}
	older := f.review(t, "?cycle_start=2026-07-01&history=2")
	if older.Period.Start != "2026-07-01" || len(older.History) != 2 || older.History[0].Start != "2026-06-01" || older.History[1].Start != "2026-07-01" {
		t.Fatalf("an older selection must end the window at itself: %+v", older.History)
	}
	inside := f.review(t, "?cycle_start=2026-08-01&history=2")
	if len(inside.History) != 2 || inside.History[0].Start != "2026-08-01" || inside.History[1].Start != "2026-09-01" {
		t.Fatalf("a selection inside the newest window keeps it: %+v", inside.History)
	}
	if f.review(t, "?history=1").Cashflow != review.Cashflow {
		t.Fatal("history must not change the selected cycle's facts")
	}
}

func TestCycleReviewPaceCurvesComeFromServedDailyNetExpense(t *testing.T) {
	t.Parallel()
	f := cycleReviewFixture(t)
	for _, date := range []string{"2026-06-01", "2026-07-01", "2026-08-01", "2026-09-01"} {
		f.anchor(t, date)
	}
	f.transaction(t, "2026-06-05", "EXPENSE", "CONFIRMED", "1000", true)
	f.transaction(t, "2026-07-05", "EXPENSE", "CONFIRMED", "2000", true)
	f.transaction(t, "2026-07-06", "REFUND", "CONFIRMED", "500", true)
	f.transaction(t, "2026-08-05", "EXPENSE", "CONFIRMED", "1500", true)
	f.transaction(t, "2026-09-05", "EXPENSE", "CONFIRMED", "900", true)

	active := f.review(t, "")
	previous, median := active.Pace.PreviousFullCycle, active.Pace.Median3
	if len(previous) != 31 || previous[3] != "0" || previous[4] != "1500" || previous[30] != "1500" {
		t.Fatalf("the previous cycle is served in full: len=%d %v", len(previous), previous)
	}
	if len(median) != 10 || median[3] != "0" || median[4] != "1500" || median[5] != "1500" || median[9] != "1500" {
		t.Fatalf("an active review's median covers only the elapsed days: len=%d %v", len(median), median)
	}

	closed := f.review(t, "?cycle_start=2026-08-01")
	if closed.Pace.Median3 != nil {
		t.Fatalf("two earlier cycles are not a median: %v", closed.Pace.Median3)
	}
	if got := closed.Pace.PreviousFullCycle; len(got) != 31 || got[4] != "2000" || got[5] != "1500" || got[30] != "1500" {
		t.Fatalf("refunds reduce the running total: %v", got)
	}
	if first := f.review(t, "?cycle_start=2026-06-01"); first.Pace.PreviousFullCycle != nil || first.Pace.Median3 != nil {
		t.Fatalf("the first cycle has no history to compare: %+v", first.Pace)
	}
}

func TestCycleReviewMerchantDriversMergeAliasAndShowTanpaMerchant(t *testing.T) {
	t.Parallel()
	f := cycleReviewFixture(t)
	ctx := context.Background()
	f.anchor(t, "2026-07-01")
	f.anchor(t, "2026-08-01")
	f.anchor(t, "2026-09-01")
	var payee string
	if err := f.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Orang Tua Payee') RETURNING id`, f.household).Scan(&payee); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO merchant_alias(household_id,raw_name,normalized_merchant_id) VALUES($1,'Orang Tua Payee',$2)`, f.household, payee); err != nil {
		t.Fatal(err)
	}
	insert := func(amount, day string, merchant *string, counterparty *string) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,merchant_id,counterparty_name,created_by_user_id,purpose) VALUES($1,'EXPENSE','CONFIRMED',$2::numeric,($3::date::timestamp AT TIME ZONE 'Asia/Jakarta'),now(),$4,$5,$6,'GENERAL')`, f.household, amount, day, merchant, counterparty, f.user); err != nil {
			t.Fatal(err)
		}
	}
	alias := "ORANG  tua payee"
	insert("3000000", "2026-08-05", &payee, nil)
	insert("2500000", "2026-08-06", nil, &alias)
	insert("1586492", "2026-08-07", nil, nil)
	facts := f.review(t, "?cycle_start=2026-08-01")
	var parents, anonymous int
	var parentsAmount, parentsID string
	for _, m := range facts.Merchants {
		switch m.Name {
		case "Orang Tua Payee":
			parents++
			parentsAmount, parentsID = m.Amount, m.ID
		case "Tanpa merchant":
			anonymous++
			if m.ID != "" || m.Amount != "1586492" {
				t.Fatalf("Tanpa merchant row=%+v", m)
			}
		}
	}
	if parents != 1 || anonymous != 1 || parentsAmount != "5500000" || parentsID != payee || len(facts.Merchants) != 2 {
		t.Fatalf("drivers=%+v", facts.Merchants)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/transactions?merchantId="+parentsID+"&type=SPENDING", nil)
	request = request.WithContext(auth.ContextWithPrincipal(request.Context(), auth.Principal{UserID: f.user, Household: &auth.Membership{HouseholdID: f.household, Role: "OWNER"}}))
	response := httptest.NewRecorder()
	ledger.NewHandler(f.pool).ListTransactions(response, request)
	if response.Code != 200 {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var rows []struct {
		Amount string `json:"amount"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	var drill int
	for _, r := range rows {
		var n int
		fmt.Sscan(r.Amount, &n)
		drill += n
	}
	if len(rows) != 2 || fmt.Sprint(drill) != parentsAmount {
		t.Fatalf("drill-down rows=%d total=%d, driver row=%s", len(rows), drill, parentsAmount)
	}
}

func (f reviewFixture) snapshot(t *testing.T, at, value string) string {
	t.Helper()
	var id string
	if err := f.pool.QueryRow(context.Background(), `INSERT INTO wealth_snapshot(household_id,observed_at,created_by_user_id) VALUES($1,$2::timestamptz,$3) RETURNING id`, f.household, at, f.user).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(context.Background(), `INSERT INTO wealth_snapshot_item(snapshot_id,wealth_account_id,value_idr,source) VALUES($1,$2,$3::numeric,'MANUAL')`, id, f.account, value); err != nil {
		t.Fatal(err)
	}
	return id
}

func hasBlocker(facts cycleReview, kind string) bool {
	for _, b := range facts.Quality {
		if b.Kind == kind {
			return true
		}
	}
	return false
}

func TestCycleReviewWealthUsesCycleBoundaries(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) reviewFixture {
		f := cycleReviewFixture(t)
		f.anchor(t, "2026-07-25")
		f.anchor(t, "2026-08-23")
		return f
	}
	t.Run("no snapshot inside the cycle gives no delta", func(t *testing.T) {
		f := setup(t)
		f.snapshot(t, "2026-07-25T00:31:00+07:00", "115941203")
		f.snapshot(t, "2026-08-09T20:02:00+07:00", "125913093")
		lastBefore := f.snapshot(t, "2026-08-22T14:53:00+07:00", "123135095")
		facts := f.review(t, "?cycle_start=2026-08-23")
		if facts.Wealth.Change != nil || facts.Wealth.Cashflow != nil || facts.Wealth.Other != nil || facts.Wealth.Current != nil || facts.Wealth.Previous == nil || facts.Wealth.Previous.ID != lastBefore {
			t.Fatalf("wealth=%+v", facts.Wealth)
		}
		if !hasBlocker(facts, "WEALTH_SNAPSHOT_BEFORE_CYCLE") {
			t.Fatalf("quality=%+v", facts.Quality)
		}
	})
	t.Run("closed cycle compares last in-cycle snapshot with the opening baseline", func(t *testing.T) {
		f := setup(t)
		opening := f.snapshot(t, "2026-07-25T00:31:00+07:00", "115941203")
		f.snapshot(t, "2026-08-09T20:02:00+07:00", "125913093")
		last := f.snapshot(t, "2026-08-22T14:53:00+07:00", "123135095")
		facts := f.review(t, "?cycle_start=2026-07-25")
		if facts.Wealth.Previous == nil || facts.Wealth.Previous.ID != opening || facts.Wealth.Current == nil || facts.Wealth.Current.ID != last {
			t.Fatalf("wealth=%+v", facts.Wealth)
		}
		if facts.Wealth.Change == nil || *facts.Wealth.Change != "7193892" {
			t.Fatalf("change=%v", facts.Wealth.Change)
		}
	})
	t.Run("snapshot exactly at cycle start is the baseline, not in-cycle", func(t *testing.T) {
		f := setup(t)
		atStart := f.snapshot(t, "2026-07-25T00:00:00+07:00", "100")
		inside := f.snapshot(t, "2026-08-01T09:00:00+07:00", "250")
		facts := f.review(t, "?cycle_start=2026-07-25")
		if facts.Wealth.Previous == nil || facts.Wealth.Previous.ID != atStart || facts.Wealth.Current == nil || facts.Wealth.Current.ID != inside || *facts.Wealth.Change != "150" {
			t.Fatalf("wealth=%+v", facts.Wealth)
		}
		only := setup(t)
		only.snapshot(t, "2026-07-25T00:00:00+07:00", "100")
		facts = only.review(t, "?cycle_start=2026-07-25")
		if facts.Wealth.Change != nil || !hasBlocker(facts, "WEALTH_SNAPSHOT_BEFORE_CYCLE") {
			t.Fatalf("a baseline alone is not an in-cycle observation: %+v %+v", facts.Wealth, facts.Quality)
		}
	})
	t.Run("request on the start day shows a start-day snapshot as the latest observation", func(t *testing.T) {
		f := cycleReviewFixture(t)
		f.anchor(t, "2026-08-23")
		f.anchor(t, "2026-09-10")
		today := f.snapshot(t, "2026-09-10T08:00:00+07:00", "500")
		facts := f.review(t, "?cycle_start=2026-09-10")
		if facts.Wealth.Current != nil || facts.Wealth.Change != nil || facts.Wealth.Previous == nil || facts.Wealth.Previous.ID != today {
			t.Fatalf("a start-day snapshot is the baseline until the cycle has an observation window: %+v", facts.Wealth)
		}
		if !hasBlocker(facts, "WEALTH_SNAPSHOT_BEFORE_CYCLE") || hasBlocker(facts, "MISSING_WEALTH_SNAPSHOT") {
			t.Fatalf("quality=%+v", facts.Quality)
		}
	})
	t.Run("multiple in-cycle snapshots use the newest", func(t *testing.T) {
		f := setup(t)
		f.snapshot(t, "2026-07-20T09:00:00+07:00", "100")
		f.snapshot(t, "2026-07-28T09:00:00+07:00", "300")
		newest := f.snapshot(t, "2026-08-05T09:00:00+07:00", "400")
		facts := f.review(t, "?cycle_start=2026-07-25")
		if facts.Wealth.Current == nil || facts.Wealth.Current.ID != newest || *facts.Wealth.Change != "300" {
			t.Fatalf("wealth=%+v", facts.Wealth)
		}
	})
	t.Run("no snapshot at or before start", func(t *testing.T) {
		f := setup(t)
		f.snapshot(t, "2026-08-05T09:00:00+07:00", "400")
		facts := f.review(t, "?cycle_start=2026-07-25")
		if facts.Wealth.Current == nil || facts.Wealth.Previous != nil || facts.Wealth.Change != nil || !hasBlocker(facts, "MISSING_PREVIOUS_WEALTH_SNAPSHOT") {
			t.Fatalf("wealth=%+v quality=%+v", facts.Wealth, facts.Quality)
		}
	})
}
