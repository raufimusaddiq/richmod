package analyticscore

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/clock"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/financialmath"
)

var ErrCycleNotFound = errors.New("confirmed salary cycle not found")

type reviewPeriod struct {
	Kind            string  `json:"kind"`
	Start           string  `json:"start"`
	End             *string `json:"end"`
	MeasuredUntil   string  `json:"measuredUntil"`
	State           string  `json:"state"`
	Configured      bool    `json:"configured"`
	ProvisionalDays int     `json:"provisionalDays,omitempty"`
}

type reviewCashflow struct {
	Income       string `json:"income"`
	GrossExpense string `json:"grossExpense"`
	Refund       string `json:"refund"`
	Expense      string `json:"expense"`
	Net          string `json:"netCashflow"`
	Allocated    string `json:"savingsAllocated"`
	Unallocated  string `json:"unallocatedSurplus"`
}

type reviewValue struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Amount string `json:"amount"`
	Count  int    `json:"count"`
}

type reviewChange struct {
	reviewValue
	Previous       *string `json:"previous"`
	Delta          *string `json:"deltaVsPrevious"`
	Relative       *string `json:"relativeDeltaVsPrevious"`
	Median         *string `json:"median3"`
	DeltaMedian    *string `json:"deltaVsMedian3"`
	RelativeMedian *string `json:"relativeDeltaVsMedian3"`
	Contribution   *string `json:"contributionToExpenseChange"`
	Share          *string `json:"shareOfExpense"`
	PreviousFull   *string `json:"previousFullCycle"`
	DeltaFull      *string `json:"deltaVsPreviousFullCycle"`
	RelativeFull   *string `json:"relativeDeltaVsPreviousFullCycle"`
}

type reviewCategory struct {
	reviewChange
	Merchants    []reviewChange      `json:"merchants"`
	Transactions []reviewTransaction `json:"transactions"`
}

type reviewTransaction struct {
	ID       string    `json:"id"`
	At       time.Time `json:"transactionAt"`
	Type     string    `json:"type"`
	Amount   string    `json:"amount"`
	Merchant string    `json:"merchant"`
}

type reviewBlocker struct {
	Kind   string  `json:"kind"`
	Count  int     `json:"count"`
	Amount *string `json:"amount,omitempty"`
	Scope  string  `json:"scope"`
	Impact string  `json:"impact"`
	Action string  `json:"action"`
}

type reviewSnapshot struct {
	ID       string    `json:"id"`
	At       time.Time `json:"observedAt"`
	NetWorth string    `json:"netWorth"`
	AgeDays  int       `json:"ageDays"`
	accounts []string
}

type reviewWealth struct {
	Current  *reviewSnapshot `json:"current"`
	Previous *reviewSnapshot `json:"previous"`
	Change   *string         `json:"netWorthChange"`
	Cashflow *string         `json:"confirmedCashflow"`
	Other    *string         `json:"valuationAndOtherChange"`
}

type historyCycle struct {
	Start                      string  `json:"start"`
	End                        *string `json:"end"`
	MeasuredUntil              string  `json:"measuredUntil"`
	State                      string  `json:"state"`
	Days                       int     `json:"days"`
	Income                     string  `json:"income"`
	GrossExpense               string  `json:"grossExpense"`
	Refund                     string  `json:"refund"`
	Expense                    string  `json:"expense"`
	AverageDailyExpenseRounded string  `json:"averageDailyExpenseRounded"`
	Net                        string  `json:"netCashflow"`
	SavingsAllocated           string  `json:"savingsAllocated"`
	ExpenseDelta               *string `json:"expenseDelta"`
}

type previousCycle struct {
	Start              string  `json:"start"`
	End                *string `json:"end"`
	Days               int     `json:"days"`
	Expense            string  `json:"expense"`
	Delta              *string `json:"deltaVsPreviousFullCycle"`
	Relative           *string `json:"relativeDeltaVsPreviousFullCycle"`
	SavingsAllocated   string  `json:"savingsAllocated"`
	UnallocatedSurplus string  `json:"unallocatedSurplus"`
}

type historyCategory struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Amounts         []string `json:"amounts"`
	DeltaVsPrevious *string  `json:"deltaVsPrevious"`
}

type historyOther struct {
	Amounts         []string `json:"amounts"`
	DeltaVsPrevious *string  `json:"deltaVsPrevious"`
}

type categoryMatrix struct {
	CycleStarts          []string          `json:"cycleStarts"`
	SelectedIndex        *int              `json:"selectedIndex"`
	Rows                 []historyCategory `json:"rows"`
	Other                historyOther      `json:"other"`
	Totals               []string          `json:"totals"`
	TotalDeltaVsPrevious *string           `json:"totalDeltaVsPrevious"`
}

type sameDayMatrix struct {
	ElapsedDays  int   `json:"elapsedDays"`
	MeasuredDays []int `json:"measuredDays"`
	categoryMatrix
}

type categoryHistory struct {
	categoryMatrix
	SameDay *sameDayMatrix `json:"sameDay"`
}

func emptyMatrix() categoryMatrix {
	return categoryMatrix{CycleStarts: []string{}, Rows: []historyCategory{}, Other: historyOther{Amounts: []string{}}, Totals: []string{}}
}

func emptyCategoryHistory() categoryHistory {
	return categoryHistory{categoryMatrix: emptyMatrix()}
}

type merchantRankRow struct {
	reviewValue
	Kind     string  `json:"kind"`
	Previous *string `json:"previous"`
	Delta    *string `json:"deltaVsPrevious"`
	Share    *string `json:"shareOfExpense"`
}

type merchantRankOther struct {
	Amount        string  `json:"amount"`
	Count         int     `json:"count"`
	MerchantCount int     `json:"merchantCount"`
	Previous      *string `json:"previous"`
	Delta         *string `json:"deltaVsPrevious"`
}

type merchantRankTotal struct {
	Amount   string  `json:"amount"`
	Count    int     `json:"count"`
	Previous *string `json:"previous"`
	Delta    *string `json:"deltaVsPrevious"`
}

type merchantRanking struct {
	Mode  string            `json:"mode"`
	Rows  []merchantRankRow `json:"rows"`
	Other merchantRankOther `json:"other"`
	Total merchantRankTotal `json:"total"`
}

const merchantRankingRows = 6

type reviewMember struct {
	reviewValue
	Kind  string  `json:"kind"`
	Share *string `json:"shareOfExpense"`
}

type Facts struct {
	Version          string          `json:"version"`
	GeneratedAt      time.Time       `json:"generatedAt"`
	Period           reviewPeriod    `json:"period"`
	Cycles           []reviewPeriod  `json:"cycles"`
	History          []historyCycle  `json:"history"`
	PreviousCycle    *previousCycle  `json:"previousCycle"`
	CategoryHistory  categoryHistory `json:"categoryHistory"`
	Pace             paceBaselines   `json:"pace"`
	PreviousCashflow []string        `json:"-"`
	Comparison       struct {
		Mode              string        `json:"mode"`
		Previous          *reviewPeriod `json:"previous"`
		PreviousFullCycle *reviewPeriod `json:"previousFullCycle"`
		EligibleCycles    int           `json:"eligibleCycles"`
		Median3Available  bool          `json:"median3Available"`
		Expense           reviewChange  `json:"expense"`
		Income            reviewChange  `json:"income"`
		NetCashflow       reviewChange  `json:"netCashflow"`
	} `json:"comparison"`
	Cashflow      reviewCashflow      `json:"cashflow"`
	Daily         []map[string]string `json:"daily"`
	SpendingShape struct {
		Days           int     `json:"days"`
		Average        string  `json:"averageDailyExpense"`
		AverageRounded string  `json:"averageDailyExpenseRounded"`
		PeakDay        *string `json:"peakDay"`
		PeakExpense    string  `json:"peakExpense"`
		PeakShare      *string `json:"peakShareOfExpense"`
		ZeroDays       int     `json:"zeroSpendDays"`
	} `json:"spendingShape"`
	CategoryRanking categoryRanking  `json:"categoryRanking"`
	Categories      []reviewCategory `json:"categoryChanges"`
	Merchants       []reviewChange   `json:"merchantDrivers"`
	MerchantRanking merchantRanking  `json:"merchantRanking"`
	Members         []reviewMember   `json:"memberAttribution"`
	Destinations    []reviewValue    `json:"savingsDestinations"`
	Wealth          reviewWealth     `json:"wealth"`
	Quality         []reviewBlocker  `json:"dataQuality"`
	Takeaways       reviewTakeaways  `json:"takeaways"`
}

func (f Facts) Completeness() string {
	gross, _ := new(big.Int).SetString(f.Cashflow.GrossExpense, 10)
	if gross == nil {
		return "0.0000"
	}
	uncategorized := "0"
	reviews := 0
	for _, b := range f.Quality {
		if b.Kind == "OPEN_REVIEWS" {
			reviews += b.Count
		}
		if b.Kind == "UNCATEGORIZED_EXPENSE" && b.Amount != nil {
			uncategorized = *b.Amount
		}
	}
	if gross.Sign() <= 0 {
		if reviews > 0 {
			return "0.5000"
		}
		return "1.0000"
	}
	covered, _ := new(big.Int).SetString(financialmath.Subtract(gross.String(), uncategorized), 10)
	ratio := new(big.Rat).SetFrac(covered, gross)
	if reviews > 0 {
		ratio.Mul(ratio, big.NewRat(9, 10))
	}
	if ratio.Sign() < 0 {
		ratio.SetInt64(0)
	}
	if ratio.Cmp(big.NewRat(1, 1)) > 0 {
		ratio.SetInt64(1)
	}
	return ratio.FloatString(4)
}

type cycleMeasure struct {
	period                reviewPeriod
	cash                  reviewCashflow
	categories, merchants map[string]reviewValue
	categoryMerchants     map[string]map[string]reviewValue
	dailyNet              map[string]string
	dailyIncome           map[string]string
}

func newCycleMeasure(period reviewPeriod) cycleMeasure {
	return cycleMeasure{period: period, dailyNet: map[string]string{}, cash: reviewCashflow{Income: "0", GrossExpense: "0", Refund: "0", Expense: "0", Net: "0", Allocated: "0", Unallocated: "0"}, categories: map[string]reviewValue{}, merchants: map[string]reviewValue{}, categoryMerchants: map[string]map[string]reviewValue{}}
}

const (
	DefaultHistory       = 6
	MaxHistory           = 12
	historyTopCategories = 7
)

func Load(ctx context.Context, pool *pgxpool.Pool, household, selected string, now time.Time) (Facts, error) {
	return LoadWithHistory(ctx, pool, household, selected, now, 0)
}

func LoadWithHistory(ctx context.Context, pool *pgxpool.Pool, household, selected string, now time.Time, history int) (Facts, error) {
	return load(ctx, pool, household, selected, now, history, "")
}

func load(ctx context.Context, pool *pgxpool.Pool, household, selected string, now time.Time, history int, currentSourceEventID string) (Facts, error) {
	if history < 0 || history > MaxHistory {
		return Facts{}, errors.New("history must be 0 to 12")
	}
	if pool == nil {
		return Facts{}, errors.New("database pool required")
	}
	if household == "" {
		return Facts{}, errors.New("household required")
	}
	if selected != "" {
		if _, err := time.Parse("2006-01-02", selected); err != nil {
			return Facts{}, errors.New("cycle_start must be YYYY-MM-DD")
		}
	}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return Facts{}, err
	}
	defer tx.Rollback(ctx)
	now = now.In(clock.HouseholdLocation())
	periods, configured, err := reviewPeriods(ctx, tx, household, now)
	if err != nil {
		return Facts{}, err
	}
	if len(periods) > 0 {
		periods[0].ProvisionalDays = provisionalCycleDays(periods, 0)
	}
	facts := Facts{Version: "cycle-review-v1", GeneratedAt: now, Cycles: periods, History: []historyCycle{}, CategoryHistory: emptyCategoryHistory(), CategoryRanking: emptyCategoryRanking(), Daily: []map[string]string{}, Categories: []reviewCategory{}, Merchants: []reviewChange{}, MerchantRanking: emptyMerchantRanking(), Members: []reviewMember{}, Destinations: []reviewValue{}, Quality: []reviewBlocker{}}
	index := 0
	if selected != "" {
		index = -1
		for i, p := range periods {
			if p.Start == selected {
				index = i
				break
			}
		}
		if index < 0 {
			return facts, ErrCycleNotFound
		}
	}
	if len(periods) == 0 {
		if selected != "" {
			return facts, ErrCycleNotFound
		}
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, clock.HouseholdLocation())
		end := start.AddDate(0, 1, 0).Format("2006-01-02")
		periods = []reviewPeriod{{Kind: "CALENDAR_MONTH", Start: start.Format("2006-01-02"), End: &end, MeasuredUntil: now.AddDate(0, 0, 1).Format("2006-01-02"), State: "ACTIVE", Configured: configured}}
		facts.block("MISSING_SALARY_ANCHOR", 1, nil, "/settings")
	}
	facts.Period = periods[index]
	measures := []cycleMeasure{newCycleMeasure(facts.Period)}
	facts.Comparison.Mode = "FULL_CYCLE"
	if facts.Period.State == "ACTIVE" {
		facts.Comparison.Mode = "ELAPSED_DAYS"
	}
	for offset, p := range periods[index+1:] {
		if p.State != "CLOSED" {
			continue
		}
		if facts.Period.State == "ACTIVE" {
			p = sameDayPeriod(p, daysBetween(facts.Period.Start, facts.Period.MeasuredUntil))
			facts.Cycles[index+1+offset].MeasuredUntil = p.MeasuredUntil
		}
		measures = append(measures, newCycleMeasure(p))
		if len(measures) == 4 {
			break
		}
	}
	facts.Comparison.EligibleCycles = len(measures) - 1
	facts.Comparison.Median3Available = medianCohort(measures)
	if len(measures) > 1 {
		p := measures[1].period
		facts.Comparison.Previous = &p
	}
	historyCount, fullIndex := len(measures), -1
	if index+1 < len(periods) && periods[index+1].State == "CLOSED" {
		p := periods[index+1]
		p.MeasuredUntil = *p.End
		facts.Comparison.PreviousFullCycle = &p
		for i := 1; i < len(measures); i++ {
			if measures[i].period.Start == p.Start && measures[i].period.MeasuredUntil == p.MeasuredUntil {
				fullIndex = i
				break
			}
		}
		if fullIndex < 0 {
			fullIndex = len(measures)
			measures = append(measures, newCycleMeasure(p))
		}
	}
	var window, sameDay []int
	if history > 0 && facts.Period.Kind == "SALARY_CYCLE" {
		cycles := historyWindow(periods, index, history)
		measures, window = historyMeasures(measures, cycles)
		if facts.Period.State == "ACTIVE" {
			measures, sameDay = historyMeasures(measures, sameDayWindow(cycles, daysBetween(facts.Period.Start, facts.Period.MeasuredUntil)))
		}
	}
	if err := loadReviewMeasures(ctx, tx, household, measures, &facts); err != nil {
		return facts, err
	}
	for i := range measures {
		cash, err := financialmath.CalculateCashflow(measures[i].cash.Income, measures[i].cash.GrossExpense, measures[i].cash.Refund)
		if err != nil {
			return facts, err
		}
		measures[i].cash.Expense, measures[i].cash.Net = cash.NetExpense, cash.Surplus
		measures[i].cash.Unallocated = financialmath.Subtract(cash.Surplus, measures[i].cash.Allocated)
	}
	if len(window) > 0 {
		facts.History, facts.CategoryHistory = buildHistory(measures, window, sameDay, facts.Period.Start)
	}
	var full *cycleMeasure
	if fullIndex >= 0 {
		full = &measures[fullIndex]
	}
	if facts.Period.State == "ACTIVE" {
		facts.PreviousCycle = buildPreviousCycle(periods, index, measures, full)
	}
	measures = measures[:historyCount]
	facts.MerchantRanking = buildMerchantRanking(measures, facts.Comparison.Mode)
	facts.Pace = buildPace(full, measures[1:], facts.Comparison.Median3Available)
	if full != nil && facts.Period.State == "ACTIVE" {
		facts.PreviousCashflow = full.cumulativeCashflow(facts.Pace.PreviousFullCycle)
	}
	facts.Cashflow = measures[0].cash
	var rankBase *cycleMeasure
	if facts.Comparison.Mode == "ELAPSED_DAYS" {
		if len(measures) > 1 {
			rankBase = &measures[1]
		}
	} else {
		rankBase = full
	}
	facts.CategoryRanking = buildCategoryRanking(measures[0], rankBase, facts.Comparison.Mode)
	facts.Comparison.Expense = cashChange(measures, func(c reviewCashflow) string { return c.Expense }, full)
	facts.Comparison.Income = cashChange(measures, func(c reviewCashflow) string { return c.Income }, full)
	facts.Comparison.NetCashflow = cashChange(measures, func(c reviewCashflow) string { return c.Net }, full)
	state := facts.Period.State
	for _, c := range changes(measures, func(m cycleMeasure) map[string]reviewValue { return m.categories }, full, state) {
		category := reviewCategory{reviewChange: c, Merchants: []reviewChange{}, Transactions: []reviewTransaction{}}
		category.Merchants = changes(measures, func(m cycleMeasure) map[string]reviewValue { return m.categoryMerchants[c.ID] }, full, state)
		if len(category.Merchants) > 10 {
			category.Merchants = category.Merchants[:10]
		}
		facts.Categories = append(facts.Categories, category)
	}
	for _, m := range changes(measures, func(m cycleMeasure) map[string]reviewValue { return m.merchants }, full, state) {
		if delta := shownDelta(state, m.Delta, m.DeltaFull); delta != nil && compareAmounts(*delta, "0") != 0 {
			facts.Merchants = append(facts.Merchants, m)
		}
		if len(facts.Merchants) == 10 {
			break
		}
	}
	if err := loadReviewTransactions(ctx, tx, household, &facts); err != nil {
		return facts, err
	}
	if err := loadReviewQuality(ctx, tx, household, currentSourceEventID, &facts); err != nil {
		return facts, err
	}
	if err := loadReviewWealth(ctx, tx, household, now, &facts); err != nil {
		return facts, err
	}
	facts.Takeaways = buildTakeaways(facts)
	return facts, tx.Commit(ctx)
}

type paceBaselines struct {
	PreviousFullCycle []string `json:"previousFullCycle"`
	Median3           []string `json:"median3"`
}

func cumulativeSeries(m cycleMeasure) []string {
	start, startErr := time.ParseInLocation("2006-01-02", m.period.Start, clock.HouseholdLocation())
	end, endErr := time.ParseInLocation("2006-01-02", m.period.MeasuredUntil, clock.HouseholdLocation())
	if startErr != nil || endErr != nil {
		return nil
	}
	series := []string{}
	total := "0"
	for d := start; d.Before(end); d = d.AddDate(0, 0, 1) {
		if v, ok := m.dailyNet[d.Format("2006-01-02")]; ok {
			total = financialmath.Add(total, v)
		}
		series = append(series, total)
	}
	return series
}

func (m cycleMeasure) cumulativeCashflow(expenses []string) []string {
	start, err := time.ParseInLocation("2006-01-02", m.period.Start, clock.HouseholdLocation())
	if err != nil || len(expenses) == 0 {
		return nil
	}
	income := "0"
	series := make([]string, len(expenses))
	for i, expense := range expenses {
		if amount, ok := m.dailyIncome[start.AddDate(0, 0, i).Format("2006-01-02")]; ok {
			income = financialmath.Add(income, amount)
		}
		series[i] = financialmath.Subtract(income, expense)
	}
	return series
}

func buildPace(previousFull *cycleMeasure, eligible []cycleMeasure, medianAvailable bool) paceBaselines {
	var pace paceBaselines
	if previousFull != nil {
		pace.PreviousFullCycle = cumulativeSeries(*previousFull)
	}
	if medianAvailable && len(eligible) == 3 {
		series := [][]string{cumulativeSeries(eligible[0]), cumulativeSeries(eligible[1]), cumulativeSeries(eligible[2])}
		shared := min(len(series[0]), len(series[1]), len(series[2]))
		for i := 0; i < shared; i++ {
			pace.Median3 = append(pace.Median3, *median3([]string{series[0][i], series[1][i], series[2][i]}))
		}
	}
	return pace
}

func historyWindow(periods []reviewPeriod, index, n int) []reviewPeriod {
	if n <= 0 || index < 0 || index >= len(periods) {
		return nil
	}
	from := 0
	if index >= n {
		from = index
	}
	to := from + n
	if to > len(periods) {
		to = len(periods)
	}
	window := make([]reviewPeriod, 0, to-from)
	for i := to - 1; i >= from; i-- {
		p := periods[i]
		if p.State == "CLOSED" && p.End != nil {
			p.MeasuredUntil = *p.End
		}
		window = append(window, p)
	}
	return window
}

func historyMeasures(measures []cycleMeasure, window []reviewPeriod) ([]cycleMeasure, []int) {
	seen := map[string]int{}
	for i, m := range measures {
		seen[m.period.Start+"|"+m.period.MeasuredUntil] = i
	}
	indices := make([]int, 0, len(window))
	for _, p := range window {
		key := p.Start + "|" + p.MeasuredUntil
		i, ok := seen[key]
		if !ok {
			measures = append(measures, newCycleMeasure(p))
			i = len(measures) - 1
			seen[key] = i
		}
		indices = append(indices, i)
	}
	return measures, indices
}

func sameDayWindow(window []reviewPeriod, elapsed int) []reviewPeriod {
	out := make([]reviewPeriod, 0, len(window))
	for _, p := range window {
		out = append(out, sameDayPeriod(p, elapsed))
	}
	return out
}

func sameDayPeriod(p reviewPeriod, elapsed int) reviewPeriod {
	if p.State != "CLOSED" || p.End == nil {
		return p
	}
	start, err := time.ParseInLocation("2006-01-02", p.Start, clock.HouseholdLocation())
	if err != nil {
		return p
	}
	end, err := time.ParseInLocation("2006-01-02", *p.End, clock.HouseholdLocation())
	if err != nil {
		return p
	}
	p.MeasuredUntil = SameDayEnd(start, end, elapsed).Format("2006-01-02")
	return p
}

func SameDayEnd(start, end time.Time, elapsed int) time.Time {
	if cut := start.AddDate(0, 0, elapsed); cut.Before(end) {
		return cut
	}
	return end
}

func (f Facts) PreviousDays() int {
	if f.Comparison.Previous == nil {
		return 0
	}
	return daysBetween(f.Comparison.Previous.Start, f.Comparison.Previous.MeasuredUntil)
}

func buildHistory(measures []cycleMeasure, window, sameDay []int, selectedStart string) ([]historyCycle, categoryHistory) {
	history := make([]historyCycle, 0, len(window))
	totals, names := map[string]string{}, map[string]string{}
	selected := -1
	for pos, i := range window {
		m := measures[i]
		if m.period.Start == selectedStart {
			selected = pos
		}
		days := daysBetween(m.period.Start, m.period.MeasuredUntil)
		history = append(history, historyCycle{
			Start: m.period.Start, End: m.period.End, MeasuredUntil: m.period.MeasuredUntil, State: m.period.State, Days: days,
			Income: m.cash.Income, GrossExpense: m.cash.GrossExpense, Refund: m.cash.Refund, Expense: m.cash.Expense,
			AverageDailyExpenseRounded: roundedPerDay(m.cash.Expense, days), Net: m.cash.Net, SavingsAllocated: m.cash.Allocated,
		})
		for id, v := range m.categories {
			if _, ok := totals[id]; !ok {
				totals[id], names[id] = "0", v.Name
			}
			totals[id] = financialmath.Add(totals[id], v.Amount)
		}
	}
	for i := 1; i < len(history); i++ {
		history[i].ExpenseDelta = valuePointer(financialmath.Subtract(history[i].Expense, history[i-1].Expense))
	}
	ids := make([]string, 0, len(totals))
	for id, total := range totals {
		if compareAmounts(total, "0") != 0 {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(a, b int) bool {
		if c := compareAmounts(totals[ids[a]], totals[ids[b]]); c != 0 {
			return c > 0
		}
		if names[ids[a]] != names[ids[b]] {
			return names[ids[a]] < names[ids[b]]
		}
		return ids[a] < ids[b]
	})
	if len(ids) > historyTopCategories {
		ids = ids[:historyTopCategories]
	}
	matrix := categoryHistory{categoryMatrix: buildMatrix(measures, window, ids, names, selected)}
	if len(sameDay) == len(window) && len(window) > 0 && selected >= 0 {
		cut := measures[sameDay[selected]].period
		days := make([]int, 0, len(sameDay))
		for _, i := range sameDay {
			days = append(days, daysBetween(measures[i].period.Start, measures[i].period.MeasuredUntil))
		}
		matrix.SameDay = &sameDayMatrix{ElapsedDays: daysBetween(cut.Start, cut.MeasuredUntil), MeasuredDays: days, categoryMatrix: buildMatrix(measures, sameDay, ids, names, selected)}
	}
	return history, matrix
}

func buildMatrix(measures []cycleMeasure, idxs []int, ids []string, names map[string]string, selected int) categoryMatrix {
	matrix := emptyMatrix()
	for _, id := range ids {
		matrix.Rows = append(matrix.Rows, historyCategory{ID: id, Name: names[id], Amounts: make([]string, 0, len(idxs))})
	}
	for _, i := range idxs {
		m := measures[i]
		matrix.CycleStarts = append(matrix.CycleStarts, m.period.Start)
		listed := "0"
		for r, id := range ids {
			amount := "0"
			if v, ok := m.categories[id]; ok {
				amount = v.Amount
			}
			matrix.Rows[r].Amounts = append(matrix.Rows[r].Amounts, amount)
			listed = financialmath.Add(listed, amount)
		}
		matrix.Other.Amounts = append(matrix.Other.Amounts, financialmath.Subtract(m.cash.Expense, listed))
		matrix.Totals = append(matrix.Totals, m.cash.Expense)
	}
	if selected >= 0 && selected < len(idxs) {
		matrix.SelectedIndex = &selected
	}
	if selected > 0 && selected < len(idxs) {
		delta := func(a []string) *string { return valuePointer(financialmath.Subtract(a[selected], a[selected-1])) }
		for r := range matrix.Rows {
			matrix.Rows[r].DeltaVsPrevious = delta(matrix.Rows[r].Amounts)
		}
		matrix.Other.DeltaVsPrevious = delta(matrix.Other.Amounts)
		matrix.TotalDeltaVsPrevious = delta(matrix.Totals)
	}
	return matrix
}

func provisionalCycleDays(periods []reviewPeriod, index int) int {
	if index < 0 || index >= len(periods) {
		return 0
	}
	current := periods[index]
	if current.Kind != "SALARY_CYCLE" || current.State != "ACTIVE" {
		return 0
	}
	closed := make([]int, 0, 3)
	for _, p := range periods[index+1:] {
		if p.Kind != "SALARY_CYCLE" || p.State != "CLOSED" || p.End == nil {
			continue
		}
		if d := daysBetween(p.Start, *p.End); d > 0 {
			closed = append(closed, d)
			if len(closed) == 3 {
				break
			}
		}
	}
	if len(closed) == 0 {
		return 0
	}
	if len(closed) < 3 {
		return closed[0]
	}
	sorted := []int{closed[0], closed[1], closed[2]}
	sort.Ints(sorted)
	return sorted[1]
}

func emptyMerchantRanking() merchantRanking {
	return merchantRanking{Rows: []merchantRankRow{}, Other: merchantRankOther{Amount: "0"}, Total: merchantRankTotal{Amount: "0"}}
}

const noMerchantName = "Tanpa merchant"

func merchantKind(v reviewValue) string {
	switch {
	case v.ID != "":
		return "MERCHANT"
	case v.Name == noMerchantName:
		return "NONE"
	}
	return "COUNTERPARTY"
}

func buildMerchantRanking(measures []cycleMeasure, mode string) merchantRanking {
	ranking := emptyMerchantRanking()
	ranking.Mode = mode
	current := measures[0]
	var previous *cycleMeasure
	if len(measures) > 1 {
		previous = &measures[1]
	}
	type entry struct {
		key string
		v   reviewValue
	}
	entries := make([]entry, 0, len(current.merchants))
	totalCount := 0
	for key, v := range current.merchants {
		entries = append(entries, entry{key, v})
		totalCount += v.Count
	}
	sort.Slice(entries, func(i, j int) bool {
		if c := compareAmounts(entries[i].v.Amount, entries[j].v.Amount); c != 0 {
			return c > 0
		}
		if entries[i].v.Name != entries[j].v.Name {
			return entries[i].v.Name < entries[j].v.Name
		}
		return entries[i].key < entries[j].key
	})
	ranking.Total = merchantRankTotal{Amount: current.cash.Expense, Count: totalCount}
	if previous != nil {
		ranking.Total.Previous = valuePointer(previous.cash.Expense)
		ranking.Total.Delta = valuePointer(financialmath.Subtract(current.cash.Expense, previous.cash.Expense))
	}
	listed, listedPrevious, listedCount := "0", "0", 0
	for _, e := range entries {
		if len(ranking.Rows) == merchantRankingRows || compareAmounts(e.v.Amount, "0") <= 0 {
			break
		}
		row := merchantRankRow{reviewValue: e.v, Kind: merchantKind(e.v), Share: positiveRatio(e.v.Amount, current.cash.Expense)}
		if previous != nil {
			prior := "0"
			if v, ok := previous.merchants[e.key]; ok {
				prior = v.Amount
			}
			row.Previous = valuePointer(prior)
			row.Delta = valuePointer(financialmath.Subtract(e.v.Amount, prior))
			listedPrevious = financialmath.Add(listedPrevious, prior)
		}
		ranking.Rows = append(ranking.Rows, row)
		listed = financialmath.Add(listed, e.v.Amount)
		listedCount += e.v.Count
	}
	ranking.Other = merchantRankOther{Amount: financialmath.Subtract(current.cash.Expense, listed), Count: totalCount - listedCount, MerchantCount: len(entries) - len(ranking.Rows)}
	if previous != nil {
		ranking.Other.Previous = valuePointer(financialmath.Subtract(previous.cash.Expense, listedPrevious))
		ranking.Other.Delta = valuePointer(financialmath.Subtract(ranking.Other.Amount, *ranking.Other.Previous))
	}
	return ranking
}

func (f *Facts) block(kind string, count int, amount *string, action string) {
	if count > 0 {
		scope, impact := "CASHFLOW", "CASHFLOW_PARTIAL"
		switch kind {
		case "PROCESSING_INCOMPLETE":
			scope, impact = "PROCESSING", "PROCESSING_INCOMPLETE"
		case "MISSING_WEALTH_SNAPSHOT", "WEALTH_SNAPSHOT_BEFORE_CYCLE", "MISSING_PREVIOUS_WEALTH_SNAPSHOT", "WEALTH_ACCOUNT_SET_CHANGED":
			scope, impact = "WEALTH_RECONCILIATION", "COMPARISON_UNAVAILABLE"
		}
		f.Quality = append(f.Quality, reviewBlocker{Kind: kind, Count: count, Amount: amount, Scope: scope, Impact: impact, Action: action})
	}
}

func daysBetween(start, end string) int {
	a, _ := time.Parse("2006-01-02", start)
	b, _ := time.Parse("2006-01-02", end)
	return int(b.Sub(a).Hours() / 24)
}

func valuePointer(s string) *string { return &s }

func change(current string, previous, median *string) reviewChange {
	c := reviewChange{reviewValue: reviewValue{Amount: current}, Previous: previous, Median: median}
	if previous != nil {
		c.Delta = valuePointer(financialmath.Subtract(current, *previous))
		c.Relative = positiveRatio(*c.Delta, *previous)
	}
	if median != nil {
		c.DeltaMedian = valuePointer(financialmath.Subtract(current, *median))
		c.RelativeMedian = positiveRatio(*c.DeltaMedian, *median)
	}
	return c
}

func positiveRatio(n, d string) *string {
	if v, ok := financialmath.Ratio(n, d); ok {
		return &v
	}
	return nil
}

func median3(values []string) *string {
	if len(values) != 3 {
		return nil
	}
	copyValues := append([]string(nil), values...)
	sort.Slice(copyValues, func(i, j int) bool {
		a, _ := new(big.Int).SetString(copyValues[i], 10)
		b, _ := new(big.Int).SetString(copyValues[j], 10)
		return a.Cmp(b) < 0
	})
	return &copyValues[1]
}

func cashChange(measures []cycleMeasure, amount func(reviewCashflow) string, full *cycleMeasure) reviewChange {
	var previous *string
	history := []string{}
	for _, m := range measures[1:] {
		history = append(history, amount(m.cash))
	}
	if len(history) > 0 {
		previous = &history[0]
	}
	c := change(amount(measures[0].cash), previous, medianFor(measures, history))
	if full != nil {
		c.setFullPrevious(amount(full.cash))
	}
	return c
}

func (c *reviewChange) setFullPrevious(amount string) {
	c.PreviousFull = valuePointer(amount)
	c.DeltaFull = valuePointer(financialmath.Subtract(c.Amount, amount))
	c.RelativeFull = positiveRatio(*c.DeltaFull, amount)
}

func shownDelta(state string, delta, deltaFull *string) *string {
	if state != "ACTIVE" && deltaFull != nil {
		return deltaFull
	}
	return delta
}

func amountMagnitude(raw string) *big.Int {
	n, ok := new(big.Int).SetString(raw, 10)
	if !ok {
		return new(big.Int)
	}
	return n.Abs(n)
}

func changes(measures []cycleMeasure, values func(cycleMeasure) map[string]reviewValue, full *cycleMeasure, state string) []reviewChange {
	names := map[string]reviewValue{}
	if full != nil {
		for id, v := range values(*full) {
			names[id] = v
		}
	}
	for i := len(measures) - 1; i >= 0; i-- {
		for id, v := range values(measures[i]) {
			names[id] = v
		}
	}
	out := []reviewChange{}
	for id, name := range names {
		current, ok := values(measures[0])[id]
		if !ok {
			current = reviewValue{ID: name.ID, Name: name.Name, Amount: "0"}
		}
		history := []string{}
		for _, m := range measures[1:] {
			v, ok := values(m)[id]
			if !ok {
				v.Amount = "0"
			}
			history = append(history, v.Amount)
		}
		var previous *string
		if len(history) > 0 {
			previous = &history[0]
		}
		c := change(current.Amount, previous, medianFor(measures, history))
		c.reviewValue = current
		if full != nil {
			amount := "0"
			if v, ok := values(*full)[id]; ok {
				amount = v.Amount
			}
			c.setFullPrevious(amount)
		}
		c.Share = positiveRatio(current.Amount, measures[0].cash.Expense)
		if c.Delta != nil {
			den, _ := new(big.Int).SetString(financialmath.Subtract(measures[0].cash.Expense, measures[1].cash.Expense), 10)
			if den.Sign() != 0 {
				num, _ := new(big.Int).SetString(*c.Delta, 10)
				c.Contribution = valuePointer(new(big.Rat).SetFrac(num, den).FloatString(4))
			}
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		dx, dy := shownDelta(state, out[i].Delta, out[i].DeltaFull), shownDelta(state, out[j].Delta, out[j].DeltaFull)
		if (dx == nil) != (dy == nil) {
			return dx != nil
		}
		if dx != nil {
			x, y := amountMagnitude(*dx), amountMagnitude(*dy)
			xZero, yZero := x.Sign() == 0, y.Sign() == 0
			if xZero != yZero {
				return !xZero
			}
			if c := x.Cmp(y); c != 0 {
				return c > 0
			}
		} else if c := amountMagnitude(out[i].Amount).Cmp(amountMagnitude(out[j].Amount)); c != 0 {
			return c > 0
		}
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func buildPreviousCycle(periods []reviewPeriod, index int, measures []cycleMeasure, full *cycleMeasure) *previousCycle {
	if full == nil {
		return nil
	}
	out := &previousCycle{
		Start:              full.period.Start,
		End:                full.period.End,
		Days:               daysBetween(full.period.Start, full.period.MeasuredUntil),
		Expense:            full.cash.Expense,
		SavingsAllocated:   full.cash.Allocated,
		UnallocatedSurplus: full.cash.Unallocated,
	}
	if index+2 < len(periods) && periods[index+2].State == "CLOSED" && periods[index+2].End != nil {
		prior := periods[index+2]
		for _, m := range measures {
			if m.period.Start == prior.Start && m.period.MeasuredUntil == *prior.End {
				out.Delta, out.Relative = deltaPair(out.Expense, m.cash.Expense)
				break
			}
		}
	}
	return out
}

func compareAmounts(a, b string) int {
	x, _ := new(big.Int).SetString(a, 10)
	y, _ := new(big.Int).SetString(b, 10)
	return x.Cmp(y)
}

func amountPerDay(amount string, days int) string {
	if days == 0 {
		return "0"
	}
	x, _ := new(big.Int).SetString(amount, 10)
	return new(big.Rat).SetFrac(x, big.NewInt(int64(days))).FloatString(2)
}

func orderedValues(values map[string]reviewValue) []reviewValue {
	out := []reviewValue{}
	for _, v := range values {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func orderedMembers(values map[string]reviewValue) []reviewMember {
	out := make([]reviewMember, 0, len(values))
	total := big.NewInt(0)
	shares := true
	for _, v := range values {
		kind := "MEMBER"
		if v.ID == "" {
			kind = "AUTOMATIC"
		}
		out = append(out, reviewMember{reviewValue: v, Kind: kind})
		amount, _ := new(big.Int).SetString(v.Amount, 10)
		if amount.Sign() < 0 {
			shares = false
		}
		total.Add(total, amount)
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i].Kind == "AUTOMATIC") != (out[j].Kind == "AUTOMATIC") {
			return out[i].Kind == "AUTOMATIC"
		}
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID < out[j].ID
	})
	if !shares || total.Sign() <= 0 {
		return out
	}
	const scale = 10000
	basis, remainders := make([]int64, len(out)), make([]*big.Int, len(out))
	assigned := int64(0)
	for i, m := range out {
		amount, _ := new(big.Int).SetString(m.Amount, 10)
		quotient, remainder := new(big.Int).QuoRem(new(big.Int).Mul(amount, big.NewInt(scale)), total, new(big.Int))
		basis[i], remainders[i] = quotient.Int64(), remainder
		assigned += basis[i]
	}
	order := make([]int, len(out))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return remainders[order[a]].Cmp(remainders[order[b]]) > 0 })
	for k := int64(0); k < scale-assigned; k++ {
		basis[order[k]]++
	}
	for i := range out {
		out[i].Share = valuePointer(fmt.Sprintf("%d.%04d", basis[i]/scale, basis[i]%scale))
	}
	return out
}

func memberValues(members []reviewMember) []reviewValue {
	out := make([]reviewValue, 0, len(members))
	for _, m := range members {
		out = append(out, m.reviewValue)
	}
	return out
}

func medianCohort(measures []cycleMeasure) bool {
	if len(measures) != 4 {
		return false
	}
	if measures[0].period.State != "ACTIVE" {
		return true
	}
	want := daysBetween(measures[0].period.Start, measures[0].period.MeasuredUntil)
	for _, m := range measures[1:] {
		if daysBetween(m.period.Start, m.period.MeasuredUntil) != want {
			return false
		}
	}
	return true
}

func medianFor(measures []cycleMeasure, history []string) *string {
	if !medianCohort(measures) {
		return nil
	}
	return median3(history)
}
