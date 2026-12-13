package analytics

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/api/internal/auth"
	"github.com/raufimusaddiq/richmod/apps/api/internal/financialperiod"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/analyticscore"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/clock"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/financialmath"
)

type Handler struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

func NewHandler(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool, now: time.Now} }

func (h *Handler) Overview(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok || !p.HasHousehold {
		writeJSON(w, 403, map[string]string{"error": "household membership required"})
		return
	}
	household := p.HouseholdID
	now := cycleNow(h)()
	period, err := financialperiod.Current(r.Context(), h.pool, household, now)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "unable to resolve overview period"})
		return
	}
	var income, expense, refund, savingsAllocated string
	var review, confirmedCount int
	err = h.pool.QueryRow(r.Context(), `SELECT COALESCE(sum(amount) FILTER(WHERE type='INCOME' AND status='CONFIRMED'),0)::text,COALESCE(sum(amount) FILTER(WHERE type='EXPENSE' AND status='CONFIRMED'),0)::text,COALESCE(sum(amount) FILTER(WHERE type='REFUND' AND status='CONFIRMED'),0)::text,COALESCE(sum(amount) FILTER(WHERE type='TRANSFER' AND status='CONFIRMED' AND purpose IN ('SAVINGS_TRANSFER','INVESTMENT_CONTRIBUTION','ASSET_PURCHASE')),0)::text,(SELECT count(*) FROM transaction WHERE household_id=$1 AND status='NEEDS_REVIEW'),count(*) FILTER(WHERE status='CONFIRMED' AND type IN ('INCOME','EXPENSE','REFUND','TRANSFER'))::int FROM transaction WHERE household_id=$1 AND transaction_at >= $2 AND transaction_at < $3`, household, period.Start, period.End).Scan(&income, &expense, &refund, &savingsAllocated, &review, &confirmedCount)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "unable to calculate overview"})
		return
	}
	cashflow, err := financialmath.CalculateCashflow(income, expense, refund)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "unable to calculate overview"})
		return
	}
	expense, net := cashflow.NetExpense, cashflow.Surplus
	unallocatedSurplus := subtract(net, savingsAllocated)
	var savings, savingsAllocationRate any = nil, nil
	if value, ok := ratio(net, income); ok {
		savings = value
	}
	if value, ok := ratio(savingsAllocated, income); ok {
		savingsAllocationRate = value
	}
	comparison, err := h.spendingComparison(r.Context(), household, period, now, expense)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "unable to calculate overview"})
		return
	}
	writeJSON(w, 200, map[string]any{
		"period": period.Start.Format("2006-01-02"), "periodKind": period.Kind, "periodStart": period.Start.Format("2006-01-02"), "periodEnd": period.End.Format("2006-01-02"),
		"currency": "IDR", "income": income, "expense": expense, "netCashflow": net, "savingsRate": savings, "savingsAllocated": savingsAllocated, "savingsAllocationRate": savingsAllocationRate,
		"unallocatedSurplus": unallocatedSurplus, "reviewCount": review, "confirmedCount": confirmedCount,
		"previousExpense": comparison.previousExpense, "previousDays": comparison.previousDays, "elapsedDays": comparison.elapsedDays, "expenseDelta": comparison.expenseDelta,
		"previousCycleCashflow": comparison.previousCycleCashflow,
	})
}

type spendingComparison struct {
	previousExpense, previousDays, elapsedDays, expenseDelta any
	previousCycleCashflow                                    []string
}

func (h *Handler) spendingComparison(ctx context.Context, household string, period financialperiod.CurrentPeriod, now time.Time, expense string) (spendingComparison, error) {
	if period.Kind == "CURRENT_CYCLE" {
		facts, err := analyticscore.Load(ctx, h.pool, household, "", now)
		if err != nil || facts.Comparison.Previous == nil {
			return spendingComparison{}, err
		}
		result := spendingComparison{previousExpense: facts.Comparison.Expense.Previous, previousDays: facts.PreviousDays(), elapsedDays: facts.SpendingShape.Days, expenseDelta: facts.Comparison.Expense.Delta}
		if facts.Period.Start == period.Start.Format("2006-01-02") {
			result.previousCycleCashflow = facts.PreviousCashflow
		}
		return result, nil
	}
	start := period.Start.AddDate(0, -1, 0)
	elapsed := now.In(clock.HouseholdLocation()).Day()
	end := analyticscore.SameDayEnd(start, period.Start, elapsed)
	var hasRows bool
	var gross, refund string
	if err := h.pool.QueryRow(ctx, `SELECT count(*) > 0,COALESCE(sum(amount) FILTER(WHERE type='EXPENSE' AND transaction_at < $4),0)::text,COALESCE(sum(amount) FILTER(WHERE type='REFUND' AND transaction_at < $4),0)::text FROM transaction WHERE household_id=$1 AND status='CONFIRMED' AND type IN ('INCOME','EXPENSE','REFUND') AND transaction_at >= $2 AND transaction_at < $3`, household, start, period.Start, end).Scan(&hasRows, &gross, &refund); err != nil || !hasRows {
		return spendingComparison{}, err
	}
	previous := subtract(gross, refund)
	return spendingComparison{previousExpense: previous, previousDays: daysBetween(start, end), elapsedDays: elapsed, expenseDelta: subtract(expense, previous)}, nil
}

func daysBetween(start, end time.Time) int {
	return int(end.Sub(start).Round(24*time.Hour) / (24 * time.Hour))
}

func subtract(a, b string) string {
	return financialmath.Subtract(a, b)
}
func ratio(n, d string) (string, bool) {
	return financialmath.Ratio(n, d)
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
