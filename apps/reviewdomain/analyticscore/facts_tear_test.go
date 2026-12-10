package analyticscore

import (
	"encoding/json"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/clock"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/financialmath"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func acDef(id, desc string, choices []tearhost.Choice, act func(fmTearOp) (tearhost.Raw, error), check func(fmTearOp, tearhost.Raw) error) tearhost.TestDef {
	return tearhost.TestDef{
		Info:    tearhost.TestInfo{ID: id, Description: desc, MaxSteps: 10, Hosts: []string{"app"}},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) { return choices, nil },
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			op, err := decodeFmOp(raw)
			if err != nil {
				return nil, err
			}
			out, err := act(op)
			if err != nil {
				return nil, err
			}
			w.Send("app", raw)
			return out, nil
		},
		Reply: func(w *tearhost.World, sent tearhost.Sent, reply tearhost.Raw) error {
			op, err := decodeFmOp(sent.Action)
			if err != nil {
				return err
			}
			return check(op, reply)
		},
	}
}

type fmTearOp struct {
	Op         string
	Case       string
	A, B, C, D string
	N1, N2, N3 int64
	Strs       []string
	Flag       bool
	Wants      []string
}

func decodeFmOp(raw tearhost.Raw) (fmTearOp, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return fmTearOp{}, err
	}
	var op fmTearOp
	for k, v := range m {
		switch k {
		case "op", "case":
			var s string
			_ = json.Unmarshal(v, &s)
			if k == "op" {
				op.Op = s
			} else {
				op.Case = s
			}
		case "a", "b", "c", "d":
			var s string
			if json.Unmarshal(v, &s) == nil {
				switch k {
				case "a":
					op.A = s
				case "b":
					op.B = s
				case "c":
					op.C = s
				case "d":
					op.D = s
				}
			} else {
				switch k {
				case "a":
					op.A = string(v)
				case "b":
					op.B = string(v)
				case "c":
					op.C = string(v)
				case "d":
					op.D = string(v)
				}
			}
		case "n1", "n2", "n3":
			var n int64
			_ = json.Unmarshal(v, &n)
			switch k {
			case "n1":
				op.N1 = n
			case "n2":
				op.N2 = n
			case "n3":
				op.N3 = n
			}
		case "strs":
			_ = json.Unmarshal(v, &op.Strs)
		case "flag":
			_ = json.Unmarshal(v, &op.Flag)
		}
	}
	return op, nil
}

func wantStr(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func biOf(s string) *big.Int {
	n, _ := new(big.Int).SetString(s, 10)
	if n == nil {
		return big.NewInt(0)
	}
	return n
}

func spVal(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

func marshalOp(v any) tearhost.Raw {
	b, _ := json.Marshal(v)
	return b
}

func amtGen(field string) tearhost.GenField {
	return tearhost.GenField{Name: field, Gen: tearhost.GInt(-100000000, 100000000)}
}

func amtGenPos(field string) tearhost.GenField {
	return tearhost.GenField{Name: field, Gen: tearhost.GInt(0, 10000000)}
}

func exactCase(op string, m map[string]any) tearhost.Choice {
	m["op"] = op
	return tearhost.Exact(m, 1)
}

func genOp(name, op string, fields ...tearhost.GenField) tearhost.Choice {
	all := append([]tearhost.GenField{{Name: "op", Gen: tearhost.GConst(op)}}, fields...)
	return tearhost.Generated(name, tearhost.GObject(all...), 3)
}

func init() {
	tearTests = append(tearTests,
		acDef("ac-arithmetic", "exact integer arithmetic, ratios, completeness, per-day rounding over generated amounts",
			[]tearhost.Choice{
				exactCase("completeness", map[string]any{"case": "gross", "a": "1000000", "b": "250000", "flag": false}),
				exactCase("completeness", map[string]any{"case": "gross-reviews", "a": "1000000", "b": "250000", "flag": true}),
				exactCase("completeness", map[string]any{"case": "empty-reviews", "a": "0", "flag": true}),
				exactCase("completeness", map[string]any{"case": "empty", "a": "0", "flag": false}),
				exactCase("ratio", map[string]any{"case": "zero-den", "a": "1000", "b": "0"}),
				exactCase("ratio", map[string]any{"case": "tiny-den", "a": "1000", "b": "1"}),
				exactCase("perday", map[string]any{"case": "7-2", "a": "7", "n1": 2}),
				exactCase("perday", map[string]any{"case": "5-2", "a": "5", "n1": 2}),
				exactCase("perday", map[string]any{"case": "1000-3", "a": "1000", "n1": 3}),
				exactCase("perday", map[string]any{"case": "2000-3", "a": "2000", "n1": 3}),
				exactCase("perday", map[string]any{"case": "zero", "a": "0", "n1": 5}),
				exactCase("perday", map[string]any{"case": "nodays", "a": "10", "n1": 0}),
				exactCase("perday", map[string]any{"case": "neg", "a": "-5", "n1": 2}),
				genOp("perdayn", "perday", amtGen("a"), tearhost.GenField{Name: "n1", Gen: tearhost.GInt(0, 40)}),
				genOp("completenessn", "completeness", tearhost.GenField{Name: "a", Gen: tearhost.GInt(0, 20000000)}, tearhost.GenField{Name: "b", Gen: tearhost.GInt(0, 5000000)}, tearhost.GenField{Name: "flag", Gen: tearhost.GBool()}),
				genOp("ration", "ratio", amtGen("a"), tearhost.GenField{Name: "b", Gen: tearhost.GInt(-100, 100000)}),
				genOp("changn", "change", amtGen("a"), tearhost.GenField{Name: "b", Gen: tearhost.GInt(-1000000, 2000000)}, tearhost.GenField{Name: "c", Gen: tearhost.GInt(-1000000, 2000000)}),
			}, func(op fmTearOp) (tearhost.Raw, error) {
				switch op.Op {
				case "completeness":
					f := Facts{Cashflow: reviewCashflow{GrossExpense: op.A}}
					if op.Case == "gross" || op.Case == "gross-reviews" {
						f.Quality = []reviewBlocker{{Kind: "UNCATEGORIZED_EXPENSE", Amount: valuePointer(op.B)}}
					}
					if op.Flag {
						f.Quality = append(f.Quality, reviewBlocker{Kind: "OPEN_REVIEWS", Count: 2})
					}
					return marshalOp(map[string]any{"result": f.Completeness()}), nil
				case "ratio":
					return marshalOp(map[string]any{"result": spVal(positiveRatio(op.A, op.B))}), nil
				case "perday":
					return marshalOp(map[string]any{"result": roundedPerDay(op.A, int(op.N1))}), nil
				case "change":
					prev, med := op.B, op.C
					c := change(op.A, &prev, &med)
					return marshalOp(map[string]any{"amount": c.Amount, "delta": spVal(c.Delta), "relative": spVal(c.Relative), "deltaMedian": spVal(c.DeltaMedian), "relativeMedian": spVal(c.RelativeMedian)}), nil
				}
				return marshalOp(nil), nil
			}, func(op fmTearOp, reply tearhost.Raw) error {
				var got map[string]any
				if err := json.Unmarshal(reply, &got); err != nil {
					return err
				}
				switch op.Op {
				case "completeness":
					want := completenessOracle(op)
					return tearhost.ExpectEqual("completeness", got["result"], want)
				case "ratio":
					if op.Case == "zero-den" {
						if got["result"] != nil {
							return tearhost.Assert("ratio-zero-den", "zero denominator must yield null")
						}
						return nil
					}
					den := biOf(op.B)
					if den.Sign() <= 0 {
						if got["result"] != nil {
							return tearhost.Assert("ratio-den", "non-positive denominator must yield null")
						}
						return nil
					}
					want, ok := financialmath.Ratio(op.A, op.B)
					if !ok {
						return tearhost.Assert("ratio-oracle", "oracle disagrees")
					}
					return tearhost.ExpectEqual("ratio", got["result"], want)
				case "perday":
					return tearhost.ExpectEqual("perday", got["result"], roundedPerDayOracle(op.A, int(op.N1)))
				case "change":
					wantDelta := new(big.Int).Sub(biOf(op.A), biOf(op.B)).String()
					if err := tearhost.ExpectEqual("change-delta", got["delta"], wantDelta); err != nil {
						return err
					}
					wantMed := new(big.Int).Sub(biOf(op.A), biOf(op.C)).String()
					return tearhost.ExpectEqual("change-delta-median", got["deltaMedian"], wantMed)
				}
				return nil
			}),
		acDef("ac-median-compare", "median3 picks middle; cashChange uses completed history only; ratio keeps tiny denominators, shown delta respects state",
			[]tearhost.Choice{
				exactCase("median3", map[string]any{"case": "middle", "strs": []string{"1400000", "700000", "1350000"}}),
				exactCase("median3", map[string]any{"case": "short", "strs": []string{"1", "2"}}),
				exactCase("tiny", map[string]any{"case": "tiny-den", "a": "1001", "b": "1"}),
				exactCase("cashchange", map[string]any{"case": "pinned", "a": "1400000", "b": "700000", "c": "1500000", "d": "1350000"}),
				genOp("mediann", "median3", amtGen("a"), amtGen("b"), amtGen("c")),
				genOp("cashchangen", "cashchange", amtGen("a"), amtGen("b"), amtGen("c"), amtGen("d")),
				genOp("shownn", "shown", amtGen("a"), amtGen("b"), tearhost.GenField{Name: "flag", Gen: tearhost.GBool()}),
			}, func(op fmTearOp) (tearhost.Raw, error) {
				switch op.Op {
				case "median3":
					var vals []string
					if op.Case == "middle" {
						vals = []string{"1400000", "700000", "1350000"}
					} else if op.Case == "short" {
						vals = []string{"1", "2"}
					} else {
						vals = opMedianVals(op)
					}
					return marshalOp(map[string]any{"result": spVal(median3(vals))}), nil
				case "tiny":
					prev := "1"
					c := change("1001", &prev, nil)
					return marshalOp(map[string]any{"amount": c.Amount, "delta": spVal(c.Delta), "relative": spVal(c.Relative), "previous": spVal(c.Previous)}), nil
				case "cashchange":
					amt := []string{op.A, op.B, op.C, op.D}
					if op.Case == "pinned" {
						amt = []string{"1400000", "700000", "1500000", "1350000"}
					}
					measures := make([]cycleMeasure, 4)
					for i, v := range amt {
						measures[i].cash.Expense = v
						measures[i].period.State = "CLOSED"
					}
					full := cycleMeasure{cash: reviewCashflow{Expense: "9000000"}}
					if op.Case != "pinned" {
						full.cash.Expense = "9000000"
					}
					c := cashChange(measures, func(cf reviewCashflow) string { return cf.Expense }, &full)
					return marshalOp(map[string]any{"previous": spVal(c.Previous), "median": spVal(c.Median), "previousFull": spVal(c.PreviousFull), "deltaFull": spVal(c.DeltaFull)}), nil
				case "shown":
					st := "CLOSED"
					if op.Flag {
						st = "ACTIVE"
					}
					d, df := op.A, op.B
					return marshalOp(map[string]any{"result": spVal(shownDelta(st, &d, &df))}), nil
				}
				return marshalOp(nil), nil
			}, func(op fmTearOp, reply tearhost.Raw) error {
				var got map[string]any
				if err := json.Unmarshal(reply, &got); err != nil {
					return err
				}
				switch op.Op {
				case "median3":
					if op.Case == "short" {
						if got["result"] != nil {
							return tearhost.Assert("median-short", "insufficient history must not expose a median")
						}
						return nil
					}
					vals := opMedianVals(op)
					if op.Case == "middle" {
						vals = []string{"1400000", "700000", "1350000"}
					}
					sorted := append([]string(nil), vals...)
					sort.Slice(sorted, func(i, j int) bool { return biOf(sorted[i]).Cmp(biOf(sorted[j])) < 0 })
					return tearhost.ExpectEqual("median3", got["result"], sorted[1])
				case "tiny":
					if err := tearhost.ExpectEqual("tiny-previous", got["previous"], "1"); err != nil {
						return err
					}
					if err := tearhost.ExpectEqual("tiny-delta", got["delta"], "1000"); err != nil {
						return err
					}
					return tearhost.ExpectEqual("tiny-relative", got["relative"], "1000.0000")
				case "cashchange":
					amt := []string{op.A, op.B, op.C, op.D}
					if err := tearhost.ExpectEqual("cashchange-previous", got["previous"], amt[1]); err != nil {
						return err
					}
					sorted := append([]string(nil), amt[1:]...)
					sort.Slice(sorted, func(i, j int) bool { return biOf(sorted[i]).Cmp(biOf(sorted[j])) < 0 })
					if err := tearhost.ExpectEqual("cashchange-median", got["median"], sorted[1]); err != nil {
						return err
					}
					return tearhost.ExpectEqual("cashchange-full", got["previousFull"], "9000000")
				case "shown":
					st := "CLOSED"
					if op.Flag {
						st = "ACTIVE"
					}
					want := op.A
					if st != "ACTIVE" {
						want = op.B
					}
					return tearhost.ExpectEqual("shown-delta", got["result"], want)
				}
				return nil
			}),
	)
}

func completenessOracle(op fmTearOp) string {
	gross := biOf(op.A)
	reviews := op.Flag
	if gross.Sign() <= 0 {
		if reviews {
			return "0.5000"
		}
		return "1.0000"
	}
	uncat := "0"
	if op.Case == "gross" || op.Case == "gross-reviews" {
		uncat = op.B
	}
	covered := new(big.Int).Sub(gross, biOf(uncat))
	ratio := new(big.Rat).SetFrac(covered, gross)
	if reviews {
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

func roundedPerDayOracle(amount string, days int) string {
	n, ok := new(big.Int).SetString(amount, 10)
	if !ok || days <= 0 {
		return "0"
	}
	q := new(big.Rat).SetFrac(n, big.NewInt(int64(days)))
	neg := q.Sign() < 0
	q.Abs(q)
	q.Add(q, big.NewRat(1, 2))
	r := new(big.Int).Quo(q.Num(), q.Denom())
	if neg && r.Sign() != 0 {
		r.Neg(r)
	}
	return r.String()
}

func opMedianVals(op fmTearOp) []string {
	return []string{op.A, op.B, op.C}
}

func init() {
	tearTests = append(tearTests, acDef("ac-provisional", "provisional cycle days: median of last 3 closed, most recent if fewer, 0 otherwise; closed JSON omits field",
		[]tearhost.Choice{
			exactCase("provisional", map[string]any{"case": "three"}),
			exactCase("provisional", map[string]any{"case": "closed-index"}),
			exactCase("provisional", map[string]any{"case": "one"}),
			exactCase("provisional", map[string]any{"case": "two"}),
			exactCase("provisional", map[string]any{"case": "none"}),
			exactCase("provisional", map[string]any{"case": "calendar"}),
			genOp("provn", "provisional", tearhost.GenField{Name: "n1", Gen: tearhost.GInt(20, 40)}, tearhost.GenField{Name: "n2", Gen: tearhost.GInt(20, 40)}, tearhost.GenField{Name: "n3", Gen: tearhost.GInt(20, 40)}),
		}, func(op fmTearOp) (tearhost.Raw, error) {
			periods, idx := provFixture(op)
			got := provisionalCycleDays(periods, idx)
			var raw []byte
			if len(periods) > 1 {
				raw, _ = json.Marshal(periods[1])
			} else {
				raw, _ = json.Marshal(periods[0])
			}
			return marshalOp(map[string]any{"result": got, "json": string(raw)}), nil
		}, func(op fmTearOp, reply tearhost.Raw) error {
			var got struct {
				Result int64  `json:"result"`
				JSON   string `json:"json"`
			}
			if err := json.Unmarshal(reply, &got); err != nil {
				return err
			}
			periods, idx := provFixture(op)
			want := provisionalOracle(periods, idx)
			if err := tearhost.ExpectEqual("provisional-days", got.Result, int64(want)); err != nil {
				return err
			}
			if idx == 1 && strings.Contains(got.JSON, "provisionalDays") {
				return tearhost.Assert("provisional-json", "closed cycle JSON must omit provisionalDays: "+got.JSON)
			}
			return nil
		}))
}

func provFixture(op fmTearOp) ([]reviewPeriod, int) {
	end := func(date string) *string { return &date }
	switch op.Case {
	case "three":
		return []reviewPeriod{
			{Kind: "SALARY_CYCLE", Start: "2026-10-01", State: "ACTIVE"},
			{Kind: "SALARY_CYCLE", Start: "2026-08-30", End: end("2026-10-01"), State: "CLOSED"},
			{Kind: "SALARY_CYCLE", Start: "2026-08-02", End: end("2026-08-30"), State: "CLOSED"},
			{Kind: "SALARY_CYCLE", Start: "2026-07-03", End: end("2026-08-02"), State: "CLOSED"},
		}, 0
	case "closed-index":
		return []reviewPeriod{
			{Kind: "SALARY_CYCLE", Start: "2026-10-01", State: "ACTIVE"},
			{Kind: "SALARY_CYCLE", Start: "2026-08-30", End: end("2026-10-01"), State: "CLOSED"},
		}, 1
	case "one":
		return []reviewPeriod{
			{Kind: "SALARY_CYCLE", Start: "2026-10-01", State: "ACTIVE"},
			{Kind: "SALARY_CYCLE", Start: "2026-09-02", End: end("2026-10-01"), State: "CLOSED"},
		}, 0
	case "two":
		return []reviewPeriod{
			{Kind: "SALARY_CYCLE", Start: "2026-10-01", State: "ACTIVE"},
			{Kind: "SALARY_CYCLE", Start: "2026-08-31", End: end("2026-10-01"), State: "CLOSED"},
			{Kind: "SALARY_CYCLE", Start: "2026-08-03", End: end("2026-08-31"), State: "CLOSED"},
		}, 0
	case "none":
		return []reviewPeriod{{Kind: "SALARY_CYCLE", Start: "2026-10-01", State: "ACTIVE"}}, 0
	case "calendar":
		return []reviewPeriod{{Kind: "CALENDAR_MONTH", Start: "2026-10-01", End: end("2026-11-01"), State: "ACTIVE"}}, 0
	}
	periods := []reviewPeriod{{Kind: "SALARY_CYCLE", Start: "2026-10-01", State: "ACTIVE"}}
	cur := "2026-10-01"
	for _, d := range []int64{op.N1, op.N2, op.N3} {
		start := shiftDate(cur, -int(d))
		periods = append(periods, reviewPeriod{Kind: "SALARY_CYCLE", Start: start, End: end(cur), State: "CLOSED"})
		cur = start
	}
	return periods, 0
}

func provisionalOracle(periods []reviewPeriod, index int) int {
	if index < 0 || index >= len(periods) {
		return 0
	}
	current := periods[index]
	if current.Kind != "SALARY_CYCLE" || current.State != "ACTIVE" {
		return 0
	}
	closed := []int{}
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
	sorted := append([]int(nil), closed...)
	sort.Ints(sorted)
	return sorted[1]
}

func shiftDate(date string, days int) string {
	t, err := time.ParseInLocation("2006-01-02", date, clock.HouseholdLocation())
	if err != nil {
		return date
	}
	return t.AddDate(0, 0, days).Format("2006-01-02")
}

func parseDate(date string) (time.Time, error) {
	return time.ParseInLocation("2006-01-02", date, clock.HouseholdLocation())
}
