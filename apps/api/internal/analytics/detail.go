package analytics

import (
	"context"
	"fmt"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/raufimusaddiq/richmod/apps/api/internal/auth"
	"github.com/raufimusaddiq/richmod/apps/api/internal/financialperiod"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/clock"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/financialmath"
)

type monthlyValue struct {
	Period  string `json:"period"`
	Income  string `json:"income"`
	Expense string `json:"expense"`
	Refund  string `json:"refund"`
	Net     string `json:"netCashflow"`
}

func (h *Handler) Cashflow(w http.ResponseWriter, r *http.Request) {
	household, ok := analyticsHousehold(w, r)
	if !ok {
		return
	}
	start, end, err := h.analyticsRange(household, r)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	rows, err := h.monthly(r.Context(), household, start, end)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "unable to calculate cashflow"})
		return
	}
	writeJSON(w, 200, rows)
}

func (h *Handler) monthly(ctx context.Context, household string, start, end time.Time) ([]monthlyValue, error) {
	rows, err := h.pool.Query(ctx, `
		WITH months AS (SELECT generate_series(
			date_trunc('month',$2::timestamptz AT TIME ZONE 'Asia/Jakarta'),
			date_trunc('month',($3::timestamptz-interval '1 microsecond') AT TIME ZONE 'Asia/Jakarta'),interval '1 month') AS month)
		SELECT to_char(months.month,'YYYY-MM'),
		       COALESCE(sum(t.amount) FILTER(WHERE t.type='INCOME'),0)::text,
		       COALESCE(sum(CASE WHEN t.type='EXPENSE' THEN t.amount WHEN t.type='REFUND' THEN -t.amount ELSE 0 END),0)::text,
		       COALESCE(sum(t.amount) FILTER(WHERE t.type='REFUND'),0)::text
		FROM months LEFT JOIN transaction t ON t.household_id=$1 AND t.status='CONFIRMED'
		 AND t.transaction_at>=GREATEST(months.month AT TIME ZONE 'Asia/Jakarta',$2::timestamptz)
		 AND t.transaction_at<LEAST((months.month+interval '1 month') AT TIME ZONE 'Asia/Jakarta',$3::timestamptz)
		GROUP BY months.month ORDER BY months.month`, household, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]monthlyValue, 0, 12)
	for rows.Next() {
		var value monthlyValue
		if err := rows.Scan(&value.Period, &value.Income, &value.Expense, &value.Refund); err != nil {
			return nil, err
		}
		value.Net = subtract(value.Income, value.Expense)
		result = append(result, value)
	}
	return result, rows.Err()
}

type rangeSummaryValue struct {
	Income                       string  `json:"income"`
	Expense                      string  `json:"expense"`
	Refund                       string  `json:"refund"`
	NetCashflow                  string  `json:"netCashflow"`
	Months                       int     `json:"months"`
	AverageMonthlyExpenseRounded string  `json:"averageMonthlyExpenseRounded"`
	PeakMonth                    *string `json:"peakMonth"`
	PeakMonthExpense             *string `json:"peakMonthExpense"`
}

func (h *Handler) RangeSummary(w http.ResponseWriter, r *http.Request) {
	household, ok := analyticsHousehold(w, r)
	if !ok {
		return
	}
	start, end, err := h.analyticsRange(household, r)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	rows, err := h.monthly(r.Context(), household, start, end)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "unable to calculate range summary"})
		return
	}
	summary := rangeSummaryValue{Income: "0", Expense: "0", Refund: "0", AverageMonthlyExpenseRounded: "0"}
	firstActive := -1
	for index, row := range rows {
		summary.Income = add(summary.Income, row.Income)
		summary.Expense = add(summary.Expense, row.Expense)
		summary.Refund = add(summary.Refund, row.Refund)
		if firstActive < 0 && (row.Income != "0" || row.Expense != "0" || row.Refund != "0") {
			firstActive = index
		}
	}
	summary.NetCashflow = subtract(summary.Income, summary.Expense)
	if firstActive < 0 {
		writeJSON(w, 200, summary)
		return
	}
	summary.Months = len(rows) - firstActive
	summary.AverageMonthlyExpenseRounded = roundedAverage(summary.Expense, summary.Months)
	peak := firstActive
	for index := firstActive + 1; index < len(rows); index++ {
		if compareAmounts(rows[index].Expense, rows[peak].Expense) > 0 {
			peak = index
		}
	}
	summary.PeakMonth = &rows[peak].Period
	summary.PeakMonthExpense = &rows[peak].Expense
	writeJSON(w, 200, summary)
}

func roundedAverage(total string, months int) string {
	value, ok := new(big.Int).SetString(total, 10)
	if !ok || months <= 0 {
		return "0"
	}
	rat := new(big.Rat).SetFrac(value, big.NewInt(int64(months)))
	quotient, remainder := new(big.Int), new(big.Int)
	quotient.QuoRem(rat.Num(), rat.Denom(), remainder)
	if new(big.Int).Lsh(new(big.Int).Abs(remainder), 1).Cmp(rat.Denom()) >= 0 {
		if rat.Sign() < 0 {
			quotient.Sub(quotient, big.NewInt(1))
		} else {
			quotient.Add(quotient, big.NewInt(1))
		}
	}
	return quotient.String()
}

func compareAmounts(left, right string) int {
	l, lOK := new(big.Int).SetString(left, 10)
	r, rOK := new(big.Int).SetString(right, 10)
	if !lOK || !rOK {
		return 0
	}
	return l.Cmp(r)
}

type rankedValue struct {
	ID     *string `json:"id"`
	Name   string  `json:"name"`
	Amount string  `json:"amount"`
	Share  string  `json:"share"`
}

func (h *Handler) Categories(w http.ResponseWriter, r *http.Request) {
	household, ok := analyticsHousehold(w, r)
	if !ok {
		return
	}
	windowKind, cycles := "CALENDAR_MONTHS", 0
	var start, end time.Time
	var err error
	if strings.TrimSpace(r.URL.Query().Get("period")) == "last_3_cycles" {
		local := h.now().In(clock.HouseholdLocation())
		current := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, clock.HouseholdLocation())
		start, end, cycles, err = h.lastCycles(r.Context(), household, local, 3, current)
		if cycles > 0 {
			windowKind = "SALARY_CYCLES"
		}
	} else {
		start, end, err = h.analyticsRange(household, r)
	}
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	rows, err := h.pool.Query(r.Context(), `SELECT c.id,COALESCE(c.name,'Belum dikategorikan'),sum(CASE WHEN t.type='EXPENSE' THEN t.amount WHEN t.type='REFUND' THEN -t.amount ELSE 0 END)::text FROM transaction t LEFT JOIN category c ON c.id=t.category_id AND c.household_id=t.household_id WHERE t.household_id=$1 AND t.status='CONFIRMED' AND t.type IN ('EXPENSE','REFUND') AND t.transaction_at >= $2 AND t.transaction_at < $3 GROUP BY c.id,c.name HAVING sum(CASE WHEN t.type='EXPENSE' THEN t.amount WHEN t.type='REFUND' THEN -t.amount ELSE 0 END)<>0 ORDER BY sum(CASE WHEN t.type='EXPENSE' THEN t.amount WHEN t.type='REFUND' THEN -t.amount ELSE 0 END) DESC, c.id ASC NULLS LAST`, household, start, end)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "unable to calculate category spending"})
		return
	}
	defer rows.Close()
	w.Header().Set("X-Window-Start", start.Format("2006-01-02"))
	w.Header().Set("X-Window-End", end.AddDate(0, 0, -1).Format("2006-01-02"))
	w.Header().Set("X-Window-Kind", windowKind)
	w.Header().Set("X-Window-Cycles", strconv.Itoa(cycles))
	result := make([]rankedValue, 0)
	total := "0"
	for rows.Next() {
		var value rankedValue
		if err := rows.Scan(&value.ID, &value.Name, &value.Amount); err != nil {
			writeJSON(w, 500, map[string]string{"error": "unable to calculate category spending"})
			return
		}
		total = add(total, value.Amount)
		result = append(result, value)
	}
	if rows.Err() != nil {
		writeJSON(w, 500, map[string]string{"error": "unable to calculate category spending"})
		return
	}
	for index := range result {
		result[index].Share, _ = ratio(result[index].Amount, total)
	}
	writeJSON(w, 200, result)
}

func (h *Handler) Merchants(w http.ResponseWriter, r *http.Request) {
	household, ok := analyticsHousehold(w, r)
	if !ok {
		return
	}
	start, end, err := h.analyticsRange(household, r)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	rows, err := h.pool.Query(r.Context(), `WITH resolved AS (
		SELECT t.type,t.amount,COALESCE(t.merchant_id,al.merchant_id) AS merchant_id,regexp_replace(btrim(COALESCE(t.counterparty_name,'')),'[[:space:]]+',' ','g') AS cp
		FROM transaction t LEFT JOIN LATERAL (
			SELECT min(a.normalized_merchant_id::text)::uuid AS merchant_id FROM merchant_alias a
			WHERE t.merchant_id IS NULL AND a.household_id=t.household_id AND lower(regexp_replace(btrim(a.raw_name),'[[:space:]]+',' ','g'))=lower(regexp_replace(btrim(COALESCE(t.counterparty_name,'')),'[[:space:]]+',' ','g'))
			HAVING count(DISTINCT a.normalized_merchant_id)=1
		) al ON true
		WHERE t.household_id=$1 AND t.status='CONFIRMED' AND t.type IN ('EXPENSE','REFUND') AND t.transaction_at >= $2 AND t.transaction_at < $3
	), merchants AS (
		SELECT m.id,COALESCE(m.normalized_name,NULLIF(min(r.cp),''),'Tanpa merchant') AS merchant_name,
		sum(CASE WHEN r.type='EXPENSE' THEN r.amount WHEN r.type='REFUND' THEN -r.amount ELSE 0 END) AS total
		FROM resolved r LEFT JOIN merchant m ON m.id=r.merchant_id AND m.household_id=$1
		GROUP BY m.id,m.normalized_name,CASE WHEN m.id IS NULL THEN lower(r.cp) END
	) SELECT id,merchant_name,total::text AS amount_text,(SELECT COALESCE(sum(total) FILTER (WHERE total>0),0)::text FROM merchants)
	FROM merchants WHERE total>0 ORDER BY merchants.total DESC,merchant_name,id LIMIT 10`, household, start, end)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "unable to calculate merchant spending"})
		return
	}
	defer rows.Close()
	result := make([]rankedValue, 0)
	total := "0"
	for rows.Next() {
		var value rankedValue
		if err := rows.Scan(&value.ID, &value.Name, &value.Amount, &total); err != nil {
			writeJSON(w, 500, map[string]string{"error": "unable to calculate merchant spending"})
			return
		}
		result = append(result, value)
	}
	if rows.Err() != nil {
		writeJSON(w, 500, map[string]string{"error": "unable to calculate merchant spending"})
		return
	}
	for index := range result {
		result[index].Share, _ = ratio(result[index].Amount, total)
	}
	writeJSON(w, 200, result)
}

func (h *Handler) Members(w http.ResponseWriter, r *http.Request) {
	household, ok := analyticsHousehold(w, r)
	if !ok {
		return
	}
	start, end, err := h.analyticsRange(household, r)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	rows, err := h.pool.Query(r.Context(), `SELECT u.id,COALESCE(u.display_name,'Otomatis / rumah tangga'),sum(CASE WHEN t.type='EXPENSE' THEN t.amount WHEN t.type='REFUND' THEN -t.amount ELSE 0 END)::text FROM transaction t LEFT JOIN household_member hm ON hm.user_id=t.created_by_user_id AND hm.household_id=t.household_id LEFT JOIN "user" u ON u.id=hm.user_id WHERE t.household_id=$1 AND t.status='CONFIRMED' AND t.type IN ('EXPENSE','REFUND') AND t.transaction_at >= $2 AND t.transaction_at < $3 GROUP BY u.id,u.display_name HAVING sum(CASE WHEN t.type='EXPENSE' THEN t.amount WHEN t.type='REFUND' THEN -t.amount ELSE 0 END)<>0 ORDER BY sum(CASE WHEN t.type='EXPENSE' THEN t.amount WHEN t.type='REFUND' THEN -t.amount ELSE 0 END) DESC`, household, start, end)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "unable to calculate member spending"})
		return
	}
	defer rows.Close()
	result := make([]rankedValue, 0)
	total := "0"
	for rows.Next() {
		var value rankedValue
		if err := rows.Scan(&value.ID, &value.Name, &value.Amount); err != nil {
			writeJSON(w, 500, map[string]string{"error": "unable to calculate member spending"})
			return
		}
		total = add(total, value.Amount)
		result = append(result, value)
	}
	if rows.Err() != nil {
		writeJSON(w, 500, map[string]string{"error": "unable to calculate member spending"})
		return
	}
	for index := range result {
		result[index].Share, _ = ratio(result[index].Amount, total)
	}
	writeJSON(w, 200, result)
}

func (h *Handler) analyticsRange(household string, r *http.Request) (time.Time, time.Time, error) {
	local := h.now().In(clock.HouseholdLocation())
	current := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, clock.HouseholdLocation())
	period := strings.TrimSpace(r.URL.Query().Get("period"))
	if period == "current_cycle" {
		cycle, err := financialperiod.Current(r.Context(), h.pool, household, local)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
		return cycle.Start, cycle.End, nil
	}
	if period != "" && period != "calendar" && period != "custom" {
		return time.Time{}, time.Time{}, fmt.Errorf("period must be current_cycle, calendar, or custom")
	}
	from, to := strings.TrimSpace(r.URL.Query().Get("from")), strings.TrimSpace(r.URL.Query().Get("to"))
	if from != "" || to != "" {
		if from == "" || to == "" {
			return time.Time{}, time.Time{}, fmt.Errorf("from and to months are both required")
		}
		start, err := time.ParseInLocation("2006-01", from, clock.HouseholdLocation())
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid from month")
		}
		last, err := time.ParseInLocation("2006-01", to, clock.HouseholdLocation())
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid to month")
		}
		end := last.AddDate(0, 1, 0)
		if !start.Before(end) || end.After(current.AddDate(0, 2, 0)) || monthsBetween(start, end) > 24 {
			return time.Time{}, time.Time{}, fmt.Errorf("custom range must span 1 to 24 months")
		}
		return start, end, nil
	}
	months := 6
	if raw := strings.TrimSpace(r.URL.Query().Get("range")); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || (value != 3 && value != 6 && value != 12) {
			return time.Time{}, time.Time{}, fmt.Errorf("range must be 3, 6, or 12 months")
		}
		months = value
	}
	return current.AddDate(0, -(months - 1), 0), current.AddDate(0, 1, 0), nil
}

func (h *Handler) lastCycles(ctx context.Context, household string, local time.Time, n int, currentMonth time.Time) (time.Time, time.Time, int, error) {
	var anchor *string
	var found int
	if err := h.pool.QueryRow(ctx, `SELECT min(pay_date)::text,count(*)::int FROM (
		SELECT DISTINCT se.pay_date FROM salary_event se JOIN salary_source ss ON ss.id=se.salary_source_id AND ss.household_id=se.household_id
		WHERE se.household_id=$1 AND ss.active AND ss.is_primary AND se.status='CONFIRMED' AND se.pay_date<=$2::date ORDER BY se.pay_date DESC LIMIT $3
	) recent`, household, local.Format("2006-01-02"), n).Scan(&anchor, &found); err != nil {
		return time.Time{}, time.Time{}, 0, err
	}
	end := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, clock.HouseholdLocation()).AddDate(0, 0, 1)
	if anchor == nil {
		return currentMonth.AddDate(0, -(n - 1), 0), currentMonth.AddDate(0, 1, 0), 0, nil
	}
	start, err := time.ParseInLocation("2006-01-02", *anchor, clock.HouseholdLocation())
	return start, end, found, err
}

func monthsBetween(start, end time.Time) int {
	return (end.Year()-start.Year())*12 + int(end.Month()-start.Month())
}

func analyticsHousehold(w http.ResponseWriter, r *http.Request) (string, bool) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok || !p.HasHousehold {
		writeJSON(w, 403, map[string]string{"error": "household membership required"})
		return "", false
	}
	return p.HouseholdID, true
}

func add(left, right string) string {
	return financialmath.Add(left, right)
}
