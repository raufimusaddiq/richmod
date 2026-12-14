package analyticscore

import (
	"encoding/json"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type acIntentOp struct {
	Op        string `json:"op"`
	A         int64  `json:"a"`
	B         int64  `json:"b"`
	C         int64  `json:"c"`
	D         int64  `json:"d"`
	E         int64  `json:"e"`
	F         int64  `json:"f"`
	Flag      bool   `json:"flag"`
	Tool      string `json:"tool"`
	Args      string `json:"args"`
	Ref       string `json:"ref"`
	Text      string `json:"text"`
	DeltaSign int64  `json:"deltaSign"`
	N         int64  `json:"n"`
	M         int64  `json:"m"`
	Corrupt   string `json:"corrupt"`
	WantErr   bool   `json:"wantErr"`
}

func acAmt(name string) tearhost.GenField {
	return tearhost.GenField{Name: name, Gen: tearhost.GFrequency(
		tearhost.GenWeighted{Weight: 3, Gen: tearhost.GInt(0, 20000000)},
		tearhost.GenWeighted{Weight: 1, Gen: tearhost.GElement(int64(0), int64(1), int64(9223372036854775807))},
	)}
}

func acDefIntent(id, desc string, gen tearhost.Raw, act func(acIntentOp) (map[string]any, acIntentOp), checkFn func(acIntentOp, map[string]any) error) tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{ID: id, Description: desc, MaxSteps: 8, Hosts: []string{"app"}},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{tearhost.Generated(id, gen, 5)}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var o acIntentOp
			if err := json.Unmarshal(raw, &o); err != nil {
				return nil, err
			}
			out, sent := act(o)
			bb, _ := json.Marshal(out)
			w.Send("app", mustRawIntent(sent))
			return bb, nil
		},
		Reply: func(w *tearhost.World, sent tearhost.Sent, reply tearhost.Raw) error {
			var o acIntentOp
			if err := json.Unmarshal(sent.Action, &o); err != nil {
				return err
			}
			var got map[string]any
			if err := json.Unmarshal(reply, &got); err != nil {
				return err
			}
			return checkFn(o, got)
		},
	}
}

func mustRawIntent(o acIntentOp) tearhost.Raw {
	b, _ := json.Marshal(o)
	return b
}

func bi64(v int64) *big.Int { return big.NewInt(v) }

func sp(s string) *string { return &s }

func init() {
	tearTests = append(tearTests,
		acDefIntent("ac-cashflow", "daily cashflow carries balances across idle days and counts later income and refunds exactly",
			tearhost.GObject(acAmt("a"), acAmt("b"), acAmt("c"), acAmt("d")),
			func(o acIntentOp) (map[string]any, acIntentOp) {
				m := newCycleMeasure(reviewPeriod{Start: "2026-08-30", MeasuredUntil: "2026-09-03"})
				m.dailyNet = map[string]string{"2026-08-30": fmt.Sprint(o.A), "2026-09-02": fmt.Sprint(-o.B)}
				m.dailyIncome = map[string]string{"2026-08-31": fmt.Sprint(o.C), "2026-09-02": fmt.Sprint(o.D)}
				return map[string]any{"curve": m.cumulativeCashflow(cumulativeSeries(m))}, o
			},
			func(o acIntentOp, got map[string]any) error {
				mid := bi64(o.C - o.A)
				end := new(big.Int).Add(mid, new(big.Int).Add(bi64(o.B), bi64(o.D)))
				if fmt.Sprint(got["curve"]) != fmt.Sprint([]string{fmt.Sprint(-o.A), mid.String(), mid.String(), end.String()}) {
					return tearhost.Assert("cashflow-exact-daily-balance", fmt.Sprint(got["curve"]))
				}
				return nil
			}),
		acDefIntent("ac-intent-arith", "completeness, per-day rounding and provisional cycle days match independent arithmetic",
			tearhost.GOneOf(
				tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("arith")},
					acAmt("a"), acAmt("b"), tearhost.GenField{Name: "flag", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "d", Gen: tearhost.GInt(1, 40)},
				),
				tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("provisional")},
					tearhost.GenField{Name: "a", Gen: tearhost.GInt(20, 40)},
					tearhost.GenField{Name: "b", Gen: tearhost.GInt(20, 40)},
					tearhost.GenField{Name: "c", Gen: tearhost.GInt(1, 3)},
					tearhost.GenField{Name: "d", Gen: tearhost.GInt(20, 40)},
				),
			),
			func(o acIntentOp) (map[string]any, acIntentOp) {
				if o.Op == "provisional" {
					periods := []reviewPeriod{{Kind: "SALARY_CYCLE", State: "ACTIVE", Start: "2026-11-01"}}
					lengths := []int64{o.A, o.B}
					if o.C >= 3 {
						lengths = append(lengths, o.D)
					}
					start := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
					for _, l := range lengths {
						s := start.Format("2006-01-02")
						start = start.AddDate(0, 0, int(l))
						e := start.Format("2006-01-02")
						periods = append(periods, reviewPeriod{Kind: "SALARY_CYCLE", State: "CLOSED", Start: s, End: &e})
					}
					return map[string]any{"days": provisionalCycleDays(periods, 0), "lens": lengths, "n": o.C}, o
				}
				gross := fmt.Sprint(o.A)
				uncat := int64(0)
				if o.A > 0 && o.A < 1<<62 {
					uncat = o.B % (o.A + 1)
				}
				f := Facts{Cashflow: reviewCashflow{GrossExpense: gross}}
				f.Quality = append(f.Quality, reviewBlocker{Kind: "UNCATEGORIZED_EXPENSE", Count: 1, Amount: sp(fmt.Sprint(uncat))})
				reviews := 0
				if o.Flag {
					reviews = 1
					f.Quality = append(f.Quality, reviewBlocker{Kind: "OPEN_REVIEWS", Count: 1})
				}
				return map[string]any{
					"completeness": f.Completeness(), "gross": o.A, "uncat": uncat, "reviews": reviews,
					"perday": roundedPerDay(fmt.Sprint(o.A), int(o.D)), "days": o.D,
				}, o
			},
			func(o acIntentOp, got map[string]any) error {
				if o.Op == "provisional" {
					lens := []int64{o.A, o.B}
					if o.C >= 3 {
						lens = append(lens, o.D)
					}
					sorted := append([]int64(nil), lens...)
					sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
					want := sorted[len(sorted)/2]
					if o.C < 3 {
						want = lens[0]
					}
					if int64(got["days"].(float64)) != want {
						return tearhost.Assert("provisional-days-median", fmt.Sprint(got["days"], want))
					}
					return nil
				}
				gross := bi64(o.A)
				uncat := bi64(int64(got["uncat"].(float64)))
				want := ""
				if gross.Sign() <= 0 {
					if o.Flag {
						want = "0.5000"
					} else {
						want = "1.0000"
					}
				} else {
					covered := new(big.Int).Sub(gross, uncat)
					ratio := new(big.Rat).SetFrac(covered, gross)
					if o.Flag {
						ratio.Mul(ratio, big.NewRat(9, 10))
					}
					if ratio.Sign() < 0 {
						ratio.SetInt64(0)
					}
					if ratio.Cmp(big.NewRat(1, 1)) > 0 {
						ratio.SetInt64(1)
					}
					want = ratio.FloatString(4)
				}
				if got["completeness"] != want {
					return tearhost.Assert("completeness-exact", fmt.Sprint(got["completeness"], want))
				}
				wantPerDay := "0"
				if o.D > 0 {
					q := new(big.Rat).SetFrac(gross, bi64(o.D))
					neg := q.Sign() < 0
					q.Abs(q)
					q.Add(q, big.NewRat(1, 2))
					r := new(big.Int).Quo(q.Num(), q.Denom())
					if neg && r.Sign() != 0 {
						r.Neg(r)
					}
					wantPerDay = r.String()
				}
				if got["perday"] != wantPerDay {
					return tearhost.Assert("rounded-per-day-half-up", fmt.Sprint(got["perday"], wantPerDay))
				}
				return nil
			}),
		acDefIntent("ac-intent-ranking", "category ranking top-8 folds rest/negatives/uncategorized into other and reconciles exactly; history deltas reconcile",
			tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("ranking")},
				acAmt("a"), acAmt("b"), acAmt("c"), acAmt("d"),
				tearhost.GenField{Name: "e", Gen: tearhost.GInt(-1000000, 20000000)},
				tearhost.GenField{Name: "f", Gen: tearhost.GInt(-1000000, 20000000)},
			),
			func(o acIntentOp) (map[string]any, acIntentOp) {
				amounts := []int64{o.A, o.B, o.C, o.D, o.E, o.F, 300000, 200000, 100000}
				names := []string{"Makan", "Bensin", "Kopi", "Transport", "Rumah", "Hiburan", "Sehat", "Lain", "Kecil"}
				mk := func(start string, amts []int64, shift int) cycleMeasure {
					m := newCycleMeasure(reviewPeriod{Kind: "SALARY_CYCLE", State: "CLOSED", Start: start})
					total := big.NewInt(0)
					for i, amt := range amts {
						v := amt
						if shift > 0 {
							v = amts[(i+shift)%len(amts)]
						}
						m.categories[fmt.Sprint(i)] = reviewValue{ID: fmt.Sprint(i), Name: names[i], Amount: fmt.Sprint(v), Count: 1}
						total.Add(total, big.NewInt(v))
					}
					m.categories[""] = reviewValue{ID: "", Name: "Belum dikategorikan", Amount: fmt.Sprint(-50000), Count: 1}
					total.Add(total, big.NewInt(-50000))
					m.cash.Expense = total.String()
					return m
				}
				cur := mk("2026-10-01", amounts, 0)
				base := mk("2026-09-01", amounts, 1)
				rank := buildCategoryRanking(cur, &base, "FULL_CYCLE")
				hist, matrix := buildHistory([]cycleMeasure{cur, base}, []int{1, 0}, nil, "2026-10-01")
				return map[string]any{"rank": rank, "hist": hist, "matrix": matrix, "expense": cur.cash.Expense, "amounts": amounts}, o
			},
			func(o acIntentOp, got map[string]any) error {
				raw, _ := json.Marshal(got["rank"])
				var rank categoryRanking
				if err := json.Unmarshal(raw, &rank); err != nil {
					return err
				}
				sum := big.NewInt(0)
				prev := (*big.Int)(nil)
				for _, r := range rank.Rows {
					amt, _ := new(big.Int).SetString(r.Amount, 10)
					sum.Add(sum, amt)
					if prev != nil && prev.Cmp(amt) < 0 {
						return tearhost.Assert("ranking-descending-numeric", r.Name)
					}
					prev = amt
					if r.Baseline != nil && r.Delta != nil {
						want := new(big.Int).Sub(amt, mustBI(*r.Baseline))
						if *r.Delta != want.String() {
							return tearhost.Assert("ranking-baseline-delta", r.Name)
						}
					}
				}
				other, _ := new(big.Int).SetString(rank.Other.Amount, 10)
				if new(big.Int).Add(sum, other).String() != got["expense"] {
					return tearhost.Assert("ranking-reconciles-to-expense", "rows+other != expense")
				}
				if len(rank.Rows) > 8 {
					return tearhost.Assert("ranking-top8-rows", fmt.Sprint(len(rank.Rows)))
				}
				for _, r := range rank.Rows {
					if mustBI(r.Amount).Sign() <= 0 {
						return tearhost.Assert("ranking-rows-positive-only", r.Name+"="+r.Amount)
					}
				}
				restSum := big.NewInt(0)
				for _, r := range rank.Other.Rows {
					restSum.Add(restSum, mustBI(r.Amount))
				}
				if restSum.String() != other.String() {
					return tearhost.Assert("ranking-other-folds-rest", fmt.Sprintf("rest %s other %s", restSum, other))
				}
				if rank.Other.CategoryCount != len(rank.Other.Rows) {
					return tearhost.Assert("ranking-other-count", "categoryCount mismatch")
				}
				rawH, _ := json.Marshal(got["hist"])
				var hist []historyCycle
				_ = json.Unmarshal(rawH, &hist)
				for i := 1; i < len(hist); i++ {
					want := new(big.Int).Sub(mustBI(hist[i].Expense), mustBI(hist[i-1].Expense))
					if hist[i].ExpenseDelta == nil || *hist[i].ExpenseDelta != want.String() {
						return tearhost.Assert("history-expense-delta", "delta mismatch")
					}
				}
				return nil
			}),
		acDefIntent("ac-intent-takeaways", "median3/cohort, history window bounds, millions text, and takeaways name drivers without judgment",
			tearhost.GOneOf(
				tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("takeaways")},
					tearhost.GenField{Name: "a", Gen: tearhost.GInt(1, 50000000)},
					tearhost.GenField{Name: "b", Gen: tearhost.GInt(1, 50000000)},
					tearhost.GenField{Name: "deltaSign", Gen: tearhost.GInt(-1, 1)},
				),
				tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("median")},
					acAmt("a"), acAmt("b"), acAmt("c"),
					tearhost.GenField{Name: "d", Gen: tearhost.GFrequency(
						tearhost.GenWeighted{Weight: 2, Gen: tearhost.GInt(0, 999999)},
						tearhost.GenWeighted{Weight: 2, Gen: tearhost.GInt(1000000, 500000000)},
					)},
				),
				tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("window")},
					tearhost.GenField{Name: "n", Gen: tearhost.GInt(-1, 6)},
					tearhost.GenField{Name: "m", Gen: tearhost.GInt(0, 8)},
					tearhost.GenField{Name: "d", Gen: tearhost.GInt(0, 200000000)},
				),
			),
			func(o acIntentOp) (map[string]any, acIntentOp) {
				if o.Op == "median" {
					vals := []string{fmt.Sprint(o.A), fmt.Sprint(o.B), fmt.Sprint(o.C)}
					got := median3(vals)
					sorted := append([]int64(nil), o.A, o.B, o.C)
					sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
					ms := []cycleMeasure{
						newCycleMeasure(reviewPeriod{Kind: "SALARY_CYCLE", State: "ACTIVE", Start: "2026-10-01", MeasuredUntil: "2026-10-11"}),
						newCycleMeasure(reviewPeriod{Kind: "SALARY_CYCLE", State: "CLOSED", Start: "2026-09-01", MeasuredUntil: "2026-09-11"}),
						newCycleMeasure(reviewPeriod{Kind: "SALARY_CYCLE", State: "CLOSED", Start: "2026-08-01", MeasuredUntil: "2026-08-11"}),
						newCycleMeasure(reviewPeriod{Kind: "SALARY_CYCLE", State: "CLOSED", Start: "2026-07-01", MeasuredUntil: "2026-07-15"}),
					}
					return map[string]any{"median": strOrEmpty(got), "wantMedian": fmt.Sprint(sorted[1]), "cohortShortLast": medianCohort(ms), "millions": millionsText(fmt.Sprint(o.D))}, o
				}
				if o.Op == "window" {
					periods := []reviewPeriod{}
					base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
					for i := 0; i < 5; i++ {
						s := base.AddDate(0, i, 0).Format("2006-01-02")
						e := base.AddDate(0, i+1, 0).Format("2006-01-02")
						st := "CLOSED"
						if i == 4 {
							st = "ACTIVE"
							e = ""
						}
						p := reviewPeriod{Kind: "SALARY_CYCLE", State: st, Start: s, MeasuredUntil: base.AddDate(0, i, 10).Format("2006-01-02")}
						if e != "" {
							ee := e
							p.End = &ee
						}
						periods = append(periods, p)
					}
					win := historyWindow(periods, int(o.N), int(o.M))
					starts := []string{}
					for _, p := range win {
						starts = append(starts, p.Start)
					}
					return map[string]any{"starts": starts, "len": len(win), "millions": millionsText(fmt.Sprint(o.D)), "millionsBad": millionsText("bad")}, o
				}
				if o.A == 0 {
					o.A = 1000000
				}
				if o.B == 0 {
					o.B = 500000
				}
				expense := o.A + o.B
				delta := o.DeltaSign * 100000
				period := reviewPeriod{Kind: "SALARY_CYCLE", State: "ACTIVE", Start: "2026-10-01", MeasuredUntil: "2026-10-11"}
				prev := reviewPeriod{Kind: "SALARY_CYCLE", State: "CLOSED", Start: "2026-09-01", MeasuredUntil: "2026-10-01"}
				upName, downName := "Makan", "Bensin"
				upDelta, downDelta := sp("100000"), sp("-50000")
				f := Facts{
					Period:   period,
					Cashflow: reviewCashflow{Expense: fmt.Sprint(expense)},
					CategoryRanking: categoryRanking{Rows: []rankedCategory{
						{Name: "Makan", Amount: fmt.Sprint(o.A)},
						{Name: "Bensin", Amount: fmt.Sprint(o.B)},
					}},
					Comparison: struct {
						Mode              string        `json:"mode"`
						Previous          *reviewPeriod `json:"previous"`
						PreviousFullCycle *reviewPeriod `json:"previousFullCycle"`
						EligibleCycles    int           `json:"eligibleCycles"`
						Median3Available  bool          `json:"median3Available"`
						Expense           reviewChange  `json:"expense"`
						Income            reviewChange  `json:"income"`
						NetCashflow       reviewChange  `json:"netCashflow"`
					}{Previous: &prev, Expense: reviewChange{reviewValue: reviewValue{Amount: fmt.Sprint(expense)}, Previous: sp(fmt.Sprint(expense - delta)), Delta: sp(fmt.Sprint(delta))}},
					Daily: []map[string]string{{"cumulativeExpense": fmt.Sprint(expense)}},
					SpendingShape: struct {
						Days           int     `json:"days"`
						Average        string  `json:"averageDailyExpense"`
						AverageRounded string  `json:"averageDailyExpenseRounded"`
						PeakDay        *string `json:"peakDay"`
						PeakExpense    string  `json:"peakExpense"`
						PeakShare      *string `json:"peakShareOfExpense"`
						ZeroDays       int     `json:"zeroSpendDays"`
					}{Days: 10},
					Categories: []reviewCategory{
						{reviewChange: reviewChange{reviewValue: reviewValue{ID: "1", Name: upName}, Delta: upDelta}},
						{reviewChange: reviewChange{reviewValue: reviewValue{ID: "2", Name: downName}, Delta: downDelta}},
					},
				}
				t := buildTakeaways(f)
				return map[string]any{"where": t.Where, "changes": t.Changes, "pace": t.Pace, "verdict": t.Verdict, "delta": delta}, o
			},
			func(o acIntentOp, got map[string]any) error {
				if o.Op == "median" {
					if got["median"] != got["wantMedian"] {
						return tearhost.Assert("median3-middle", fmt.Sprint(got["median"], got["wantMedian"]))
					}
					if got["cohortShortLast"] == true {
						return tearhost.Assert("median-cohort-needs-equal-elapsed", "short last cycle accepted")
					}
					if err := checkMillions(o.D, got["millions"].(string)); err != nil {
						return err
					}
					return nil
				}
				if o.Op == "window" {
					n, m := int(o.N), int(o.M)
					if n < 0 || n >= 5 || m <= 0 {
						if int(got["len"].(float64)) != 0 {
							return tearhost.Assert("history-window-invalid-empty", fmt.Sprint(got["len"]))
						}
						return nil
					}
					from := 0
					if n >= m {
						from = n
					}
					to := from + m
					if to > 5 {
						to = 5
					}
					if int(got["len"].(float64)) != to-from {
						return tearhost.Assert("history-window-length", fmt.Sprint(got["len"], to-from))
					}
					for i, s := range got["starts"].([]any) {
						wantIdx := to - 1 - i
						wantStart := time.Date(2026, time.Month(1+wantIdx), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
						if s != wantStart {
							return tearhost.Assert("history-window-newest-first", fmt.Sprint(s, wantStart))
						}
					}
					if got["millionsBad"] != "" {
						return tearhost.Assert("millions-bad-empty", got["millionsBad"].(string))
					}
					if err := checkMillions(o.D, got["millions"].(string)); err != nil {
						return err
					}
					return nil
				}
				blob := fmt.Sprint(got["where"], got["changes"], got["pace"], got["verdict"])
				for _, bad := range []string{"boros", "hemat", "buruk", "baik sekali", "gagal"} {
					if strings.Contains(strings.ToLower(blob), bad) {
						return tearhost.Assert("takeaways-not-judgmental", blob)
					}
				}
				verdict := got["verdict"].(string)
				delta := int64(got["delta"].(float64))
				switch {
				case delta < 0 && !strings.Contains(verdict, "lebih rendah"):
					return tearhost.Assert("verdict-lower-means-less-spending", verdict)
				case delta > 0 && !strings.Contains(verdict, "lebih tinggi"):
					return tearhost.Assert("verdict-higher-means-more-spending", verdict)
				case delta == 0 && !strings.Contains(verdict, "sama"):
					return tearhost.Assert("verdict-same", verdict)
				}
				if !strings.Contains(got["changes"].(string), "Naik paling banyak Makan") {
					return tearhost.Assert("changes-names-biggest-rise", got["changes"].(string))
				}
				if !strings.Contains(got["changes"].(string), "turun paling banyak Bensin") {
					return tearhost.Assert("changes-names-biggest-fall", got["changes"].(string))
				}
				if !strings.Contains(got["where"].(string), "Makan") {
					return tearhost.Assert("where-names-top-category", got["where"].(string))
				}
				return nil
			}),
	)
}

func mustBI(s string) *big.Int {
	v, _ := new(big.Int).SetString(s, 10)
	if v == nil {
		return big.NewInt(0)
	}
	return v
}

func strOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func checkMillions(v int64, got string) error {
	amt := big.NewInt(v)
	want := ""
	if v >= 0 && v < 1000000 {
		want = "Rp " + thousandsWant(v)
	} else if v >= 1000000 {
		hundredths := new(big.Int).Add(big.NewInt(v), big.NewInt(5000))
		hundredths.Div(hundredths, big.NewInt(10000))
		whole, frac := new(big.Int).DivMod(hundredths, big.NewInt(100), new(big.Int))
		want = fmt.Sprintf("Rp %s,%02d jt", thousandsWantBig(whole), frac.Int64())
	} else {
		sign := "-"
		abs := new(big.Int).Abs(amt)
		if abs.Cmp(big.NewInt(1000000)) < 0 {
			want = sign + "Rp " + thousandsWantBig(abs)
		} else {
			hundredths := new(big.Int).Add(abs, big.NewInt(5000))
			hundredths.Div(hundredths, big.NewInt(10000))
			whole, frac := new(big.Int).DivMod(hundredths, big.NewInt(100), new(big.Int))
			want = fmt.Sprintf("%sRp %s,%02d jt", sign, thousandsWantBig(whole), frac.Int64())
		}
	}
	if got != want {
		return tearhost.Assert("millions-text", fmt.Sprintf("got %q want %q for %d", got, want, v))
	}
	return nil
}

func thousandsWant(v int64) string {
	return thousandsWantBig(big.NewInt(v))
}

func thousandsWantBig(n *big.Int) string {
	s := n.String()
	parts := []string{}
	for len(s) > 3 {
		parts = append([]string{s[len(s)-3:]}, parts...)
		s = s[:len(s)-3]
	}
	parts = append([]string{s}, parts...)
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += "."
		}
		out += p
	}
	return out
}
