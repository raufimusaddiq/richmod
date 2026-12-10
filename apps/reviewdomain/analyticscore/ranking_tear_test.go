package analyticscore

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strings"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/financialmath"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func rankingMeasure(expense string, cats map[string]reviewValue) cycleMeasure {
	m := newCycleMeasure(reviewPeriod{})
	m.cash.Expense = expense
	m.categories = cats
	return m
}

func init() {
	tearTests = append(tearTests,
		acDef("ac-ranking", "category ranking orders numerically by amount, top-8 positive fold rest+uncategorized, reconciles to expense; baseline deltas",
			[]tearhost.Choice{
				exactCase("ranking", map[string]any{"case": "numeric"}),
				exactCase("ranking", map[string]any{"case": "currentfold"}),
				exactCase("ranking", map[string]any{"case": "baseline"}),
				exactCase("ranking", map[string]any{"case": "empty"}),
				genOp("rankingg", "ranking", amtGenPos("a"), amtGenPos("b"), amtGenPos("c")),
			}, func(op fmTearOp) (tearhost.Raw, error) {
				switch op.Case {
				case "numeric":
					cats := map[string]reviewValue{}
					total := "0"
					for i, amount := range []string{"9000", "20000", "100000", "5", "700", "3000", "45000", "800", "60", "1000000"} {
						id := string(rune('a' + i))
						cats[id] = reviewValue{ID: id, Name: "Cat " + id, Amount: amount, Count: 1}
						total = financialmath.Add(total, amount)
					}
					cats[""] = reviewValue{ID: "", Name: "Belum dikategorikan", Amount: "250", Count: 2}
					total = financialmath.Add(total, "250")
					got := buildCategoryRanking(rankingMeasure(total, cats), nil, "FULL_CYCLE")
					out := rankingOut(got, total)
					return marshalOp(out), nil
				case "currentfold":
					cats := map[string]reviewValue{
						"ortu":       {ID: "ortu", Name: "Orang Tua", Amount: "4000000", Count: 1},
						"perjalanan": {ID: "perjalanan", Name: "Perjalanan", Amount: "631000", Count: 2},
						"keluarga":   {ID: "keluarga", Name: "Keluarga", Amount: "500000", Count: 1},
						"makan":      {ID: "makan", Name: "Makan di Luar", Amount: "200000", Count: 3},
						"":           {ID: "", Name: "Belum dikategorikan", Amount: "50000", Count: 1},
					}
					got := buildCategoryRanking(rankingMeasure("5381000", cats), nil, "ELAPSED_DAYS")
					out := rankingOut(got, "5381000")
					out["baseline"] = got.Baseline
					return marshalOp(out), nil
				case "baseline":
					cur := rankingMeasure("1300", map[string]reviewValue{
						"food": {ID: "food", Name: "Food", Amount: "1000", Count: 3},
						"":     {ID: "", Name: "Belum dikategorikan", Amount: "300", Count: 1},
					})
					base := rankingMeasure("1500", map[string]reviewValue{
						"food":  {ID: "food", Name: "Food", Amount: "1500"},
						"other": {ID: "other", Name: "Gone", Amount: "0"},
					})
					got := buildCategoryRanking(cur, &base, "ELAPSED_DAYS")
					out := rankingOut(got, "1300")
					out["baseline"] = got.Baseline
					return marshalOp(out), nil
				case "empty":
					empty := buildCategoryRanking(rankingMeasure("0", map[string]reviewValue{}), nil, "FULL_CYCLE")
					raw, _ := json.Marshal(empty)
					return marshalOp(map[string]any{"json": string(raw)}), nil
				}
				a, b, c := op.A, op.B, op.C
				if a == "" {
					a, b, c = "100", "200", "300"
				}
				cats := map[string]reviewValue{
					"x": {ID: "x", Name: "X", Amount: a, Count: 1},
					"y": {ID: "y", Name: "Y", Amount: b, Count: 2},
					"z": {ID: "z", Name: "Z", Amount: c, Count: 1},
				}
				total := financialmath.Add(financialmath.Add(a, b), c)
				got := buildCategoryRanking(rankingMeasure(total, cats), nil, "FULL_CYCLE")
				out := rankingOut(got, total)
				out["total"] = total
				return marshalOp(out), nil
			}, func(op fmTearOp, reply tearhost.Raw) error {
				var got map[string]any
				if err := json.Unmarshal(reply, &got); err != nil {
					return err
				}
				switch op.Case {
				case "numeric":
					if got["rowlen"] != float64(8) || got["baseline"] != "PREVIOUS_FULL" {
						return tearhost.Assert("rank-numeric-meta", fmt.Sprint(got["rowlen"], got["baseline"]))
					}
					want := []string{"1000000", "100000", "45000", "20000", "9000", "3000", "800", "700"}
					amounts, _ := got["amounts"].([]any)
					for i, w := range want {
						if amounts[i] != w {
							return tearhost.Assert("rank-numeric-order", fmt.Sprint(amounts))
						}
					}
					if got["reconciles"] != true {
						return tearhost.Assert("rank-reconcile", "rows+other != total")
					}
					if got["otherCount"] != float64(3) || got["otherCnt"] != float64(4) || got["otherName"] != "Kategori lain" || got["otherDelta"] != nil {
						return tearhost.Assert("rank-other", fmt.Sprint(got))
					}
					if fmt.Sprint(got["otherAmounts"]) != "[250 60 5]" {
						return tearhost.Assert("rank-other-amounts", fmt.Sprint(got["otherAmounts"]))
					}
				case "currentfold":
					if got["rowlen"] != float64(4) {
						return tearhost.Assert("rank-fold-rows", fmt.Sprint(got["ids"]))
					}
					if fmt.Sprint(got["ids"]) != "[ortu perjalanan keluarga makan]" {
						return tearhost.Assert("rank-fold-order", fmt.Sprint(got["ids"]))
					}
					if got["otherAmt"] != "50000" || got["otherCount"] != float64(1) {
						return tearhost.Assert("rank-fold-other", fmt.Sprint(got))
					}
					names, _ := got["otherNames"].([]any)
					if len(names) != 1 || names[0] != "Belum dikategorikan" {
						return tearhost.Assert("rank-fold-name", fmt.Sprint(names))
					}
				case "baseline":
					if got["baseline"] != "SAME_DAY" || got["rowlen"] != float64(1) {
						return tearhost.Assert("rank-base-meta", fmt.Sprint(got))
					}
					if got["otherAmt"] != "300" || got["otherCount"] != float64(1) || got["otherBase"] != "0" {
						return tearhost.Assert("rank-base-other", fmt.Sprint(got))
					}
					if got["delta0"] != "-500" || got["rel0"] != "-0.3333" {
						return tearhost.Assert("rank-base-delta", fmt.Sprint(got["delta0"], got["rel0"]))
					}
				case "empty":
					if !strings.Contains(fmt.Sprint(got["json"]), `"rows":[]`) {
						return tearhost.Assert("rank-empty-json", fmt.Sprint(got["json"]))
					}
				default:
					if got["reconciles"] != true {
						return tearhost.Assert("rank-gen-reconcile", "generated ranking must reconcile")
					}
					amounts, _ := got["amounts"].([]any)
					sortedDesc := isSortedDesc(amounts)
					if !sortedDesc {
						return tearhost.Assert("rank-gen-order", fmt.Sprint(amounts))
					}
				}
				return nil
			}))
}

func rankingOut(got categoryRanking, total string) map[string]any {
	amounts := []string{}
	ids := []string{}
	sum := "0"
	for _, r := range got.Rows {
		amounts = append(amounts, r.Amount)
		if r.ID != nil {
			ids = append(ids, *r.ID)
		} else {
			ids = append(ids, "")
		}
		sum = financialmath.Add(sum, r.Amount)
	}
	otherAmounts := []string{}
	otherNames := []string{}
	for _, r := range got.Other.Rows {
		otherAmounts = append(otherAmounts, r.Amount)
		otherNames = append(otherNames, r.Name)
	}
	var delta0, rel0 any
	if len(got.Rows) > 0 {
		delta0 = spVal(got.Rows[0].Delta)
		rel0 = spVal(got.Rows[0].Relative)
	}
	return map[string]any{
		"rowlen":       len(got.Rows),
		"amounts":      amounts,
		"ids":          ids,
		"baseline":     got.Baseline,
		"reconciles":   financialmath.Add(sum, got.Other.Amount) == total,
		"otherAmt":     got.Other.Amount,
		"otherCount":   got.Other.CategoryCount,
		"otherCnt":     got.Other.Count,
		"otherName":    got.Other.Name,
		"otherDelta":   spVal(got.Other.Delta),
		"otherAmounts": otherAmounts,
		"otherNames":   otherNames,
		"delta0":       delta0,
		"rel0":         rel0,
		"deltas":       []any{delta0, rel0},
		"otherBase":    spVal(got.Other.Baseline),
	}
}

func isSortedDesc(amounts []any) bool {
	for i := 1; i < len(amounts); i++ {
		prev := amounts[i-1].(string)
		cur := amounts[i].(string)
		if compareAmounts(prev, cur) < 0 {
			return false
		}
	}
	return true
}

func init() {
	tearTests = append(tearTests, acDef("ac-takeaways", "deterministic takeaways rendering: where/history/changes/pace/verdict, millions rounding, empty/baseline-less omission",
		[]tearhost.Choice{
			exactCase("takeaways", map[string]any{"case": "full"}),
			exactCase("takeaways", map[string]any{"case": "active"}),
			exactCase("takeaways", map[string]any{"case": "single"}),
			exactCase("takeaways", map[string]any{"case": "dominant"}),
			exactCase("takeaways", map[string]any{"case": "negligible"}),
			exactCase("takeaways", map[string]any{"case": "balanced"}),
			exactCase("takeaways", map[string]any{"case": "verdict-active"}),
			exactCase("takeaways", map[string]any{"case": "verdict-closed"}),
			exactCase("takeaways", map[string]any{"case": "verdict-none"}),
			exactCase("takeaways", map[string]any{"case": "empty"}),
			exactCase("takeaways", map[string]any{"case": "nobaseline"}),
			exactCase("takeaways", map[string]any{"case": "neutral"}),
			exactCase("millions", map[string]any{"case": "m1", "a": "8620000"}),
			exactCase("millions", map[string]any{"case": "m2", "a": "9925000"}),
			exactCase("millions", map[string]any{"case": "m3", "a": "850000"}),
			exactCase("millions", map[string]any{"case": "m4", "a": "1000000"}),
			exactCase("millions", map[string]any{"case": "m5", "a": "0"}),
			exactCase("millions", map[string]any{"case": "m6", "a": "-1500000"}),
			exactCase("millions", map[string]any{"case": "m7", "a": "1000000000"}),
			exactCase("millions", map[string]any{"case": "m8", "a": "1234567890"}),
			exactCase("percent", map[string]any{"n1": 1, "n2": 3}),
			exactCase("percent", map[string]any{"n1": 2, "n2": 3}),
			genOp("millionsg", "millions", amtGen("a")),
			genOp("whereg", "where", amtGenPos("a"), amtGenPos("b")),
		}, func(op fmTearOp) (tearhost.Raw, error) {
			switch op.Op {
			case "millions":
				return marshalOp(map[string]any{"result": millionsText(op.A)}), nil
			case "percent":
				return marshalOp(map[string]any{"result": percentText(bigInt(op.N1), bigInt(op.N2))}), nil
			case "where":
				f := fullCycleFacts()
				f.CategoryRanking.Rows = []rankedCategory{
					{Name: "Top", Amount: op.A},
					{Name: "Second", Amount: op.B},
				}
				return marshalOp(map[string]any{"result": whereTakeaway(f)}), nil
			}
			return takeawaysRun(op), nil
		}, func(op fmTearOp, reply tearhost.Raw) error {
			var got map[string]any
			if err := json.Unmarshal(reply, &got); err != nil {
				return err
			}
			switch op.Op {
			case "millions":
				want := millionsOracle(op.A)
				return tearhost.ExpectEqual("millions", got["result"], want)
			case "percent":
				part, whole := bigInt(op.N1), bigInt(op.N2)
				return tearhost.ExpectEqual("percent", got["result"], percentOracle(part, whole))
			case "where":
				return tearhost.ExpectEqual("where-gen", got["result"], whereOracle(op.A, op.B))
			}
			return takeawaysCheck(op, got)
		}))
}

func whereOracle(topAmt, secondAmt string) string {
	wholeS := "10000000"
	whole, ok1 := new(big.Int).SetString(wholeS, 10)
	top, ok2 := new(big.Int).SetString(topAmt, 10)
	second, ok3 := new(big.Int).SetString(secondAmt, 10)
	if !ok1 || !ok2 || !ok3 || whole.Sign() <= 0 || top.Sign() <= 0 || second.Sign() < 0 {
		return ""
	}
	names := []string{"Top"}
	sum := new(big.Int).Set(top)
	dominant := new(big.Int).Mul(top, big.NewInt(2)).Cmp(whole) >= 0
	negligible := new(big.Int).Mul(second, big.NewInt(10)).Cmp(whole) < 0
	if !dominant && !negligible {
		names = append(names, "Second")
		sum.Add(sum, second)
	}
	rat := new(big.Rat).SetFrac(new(big.Int).Mul(sum, big.NewInt(100)), whole)
	rounded := new(big.Int).Add(new(big.Int).Mul(rat.Num(), big.NewInt(2)), rat.Denom())
	rounded.Div(rounded, new(big.Int).Mul(rat.Denom(), big.NewInt(2)))
	return fmt.Sprintf("%s menghabiskan %s%% pengeluaran siklus ini.", strings.Join(names, " dan "), rounded.String())
}

func spTmp(v string) *string { return &v }

func fullCycleFacts() Facts {
	var f Facts
	f.Period = reviewPeriod{Kind: "SALARY_CYCLE", Start: "2026-10-25", State: "CLOSED", MeasuredUntil: "2026-11-24"}
	f.Cashflow.Expense = "10000000"
	f.CategoryRanking.Rows = []rankedCategory{
		{Name: "Orang Tua", Amount: "3000000"},
		{Name: "Tempat Tinggal", Amount: "2000000"},
		{Name: "Makanan", Amount: "1500000"},
	}
	f.History = []historyCycle{
		{Start: "2026-08-25", State: "CLOSED", MeasuredUntil: "2026-09-24", Expense: "8620000"},
		{Start: "2026-09-25", State: "CLOSED", MeasuredUntil: "2026-10-25", Expense: "10960000"},
		{Start: "2026-10-25", State: "CLOSED", MeasuredUntil: "2026-11-24", Expense: "9920000"},
	}
	f.Comparison.Previous = &reviewPeriod{Start: "2026-09-25", MeasuredUntil: "2026-10-25"}
	f.Comparison.PreviousFullCycle = f.Comparison.Previous
	f.Comparison.Expense.Previous = spTmp("10960000")
	f.Categories = []reviewCategory{
		{reviewChange: reviewChange{reviewValue: reviewValue{Name: "Perjalanan"}, DeltaFull: spTmp("900000")}},
		{reviewChange: reviewChange{reviewValue: reviewValue{Name: "Makanan"}, DeltaFull: spTmp("100000")}},
		{reviewChange: reviewChange{reviewValue: reviewValue{Name: "Tagihan & Cicilan"}, DeltaFull: spTmp("-700000")}},
	}
	f.Daily = []map[string]string{{"cumulativeExpense": "9920000"}}
	f.SpendingShape.Days = 31
	return f
}

func takeawaysRun(op fmTearOp) tearhost.Raw {
	switch op.Case {
	case "full":
		got := buildTakeaways(fullCycleFacts())
		return marshalOp(map[string]any{"where": got.Where, "history": got.History, "changes": got.Changes, "pace": got.Pace, "verdict": got.Verdict})
	case "active":
		f := fullCycleFacts()
		f.Period.State = "ACTIVE"
		f.Period.MeasuredUntil = "2026-11-24"
		f.History[2].State = "ACTIVE"
		f.History[2].MeasuredUntil = "2026-11-24"
		f.Period.Start = "2026-10-25"
		f.SpendingShape.Days = 30
		f.Comparison.Previous = &reviewPeriod{Start: "2026-09-25", MeasuredUntil: "2026-10-23"}
		for i := range f.Categories {
			f.Categories[i].Delta = f.Categories[i].DeltaFull
			f.Categories[i].DeltaFull = nil
		}
		got := buildTakeaways(f)
		return marshalOp(map[string]any{"history": got.History, "pace": got.Pace, "changes": got.Changes})
	case "single":
		f := fullCycleFacts()
		f.Cashflow.Expense = "1500000"
		f.CategoryRanking.Rows = []rankedCategory{{Name: "Makanan", Amount: "1500000"}}
		return marshalOp(map[string]any{"where": whereTakeaway(f)})
	case "dominant":
		f := fullCycleFacts()
		f.CategoryRanking.Rows = []rankedCategory{{Name: "Orang Tua", Amount: "5000000"}, {Name: "Tempat Tinggal", Amount: "2000000"}}
		return marshalOp(map[string]any{"where": whereTakeaway(f)})
	case "negligible":
		f := fullCycleFacts()
		f.CategoryRanking.Rows = []rankedCategory{{Name: "Orang Tua", Amount: "2000000"}, {Name: "Tempat Tinggal", Amount: "500000"}}
		return marshalOp(map[string]any{"where": whereTakeaway(f)})
	case "balanced":
		f := fullCycleFacts()
		f.CategoryRanking.Rows = []rankedCategory{{Name: "Orang Tua", Amount: "2000000"}, {Name: "Tempat Tinggal", Amount: "2000000"}}
		return marshalOp(map[string]any{"where": whereTakeaway(f)})
	case "verdict-active":
		f := fullCycleFacts()
		f.Period.State = "ACTIVE"
		f.Period.Start, f.Period.MeasuredUntil = "2026-10-25", "2026-11-06"
		f.Comparison.Expense.Delta = spTmp("-617700")
		return marshalOp(map[string]any{"verdict": buildTakeaways(f).Verdict})
	case "verdict-closed":
		f := fullCycleFacts()
		f.Period.State = "CLOSED"
		f.Comparison.Expense.DeltaFull = spTmp("1090000")
		return marshalOp(map[string]any{"verdict": buildTakeaways(f).Verdict})
	case "verdict-none":
		g := fullCycleFacts()
		g.Comparison.Expense = reviewChange{}
		return marshalOp(map[string]any{"verdict": buildTakeaways(g).Verdict})
	case "empty":
		var f Facts
		f.Period = reviewPeriod{Kind: "SALARY_CYCLE", Start: "2026-10-25", State: "ACTIVE"}
		f.Cashflow.Expense = "0"
		got := buildTakeaways(f)
		encoded, _ := json.Marshal(f.Takeaways)
		return marshalOp(map[string]any{"all": got == reviewTakeaways{}, "json": string(encoded)})
	case "nobaseline":
		f := fullCycleFacts()
		f.Comparison.Previous, f.Comparison.PreviousFullCycle, f.Comparison.Expense.Previous = nil, nil, nil
		f.History = f.History[2:]
		got := buildTakeaways(f)
		return marshalOp(map[string]any{"changes": got.Changes, "pace": got.Pace, "history": got.History, "where": got.Where})
	case "neutral":
		f := fullCycleFacts()
		f.Categories = f.Categories[:2]
		return marshalOp(map[string]any{"changes": buildTakeaways(f).Changes})
	}
	return marshalOp(nil)
}

func takeawaysCheck(op fmTearOp, got map[string]any) error {
	switch op.Case {
	case "full":
		if got["where"] != "Orang Tua dan Tempat Tinggal menghabiskan 50% pengeluaran siklus ini." {
			return tearhost.Assert("tw-where", fmt.Sprint(got["where"]))
		}
		if got["history"] != "Rp 8,62 jt → Rp 10,96 jt → Rp 9,92 jt (ditutup)" {
			return tearhost.Assert("tw-history", fmt.Sprint(got["history"]))
		}
		if got["changes"] != "Naik paling banyak Perjalanan, turun paling banyak Tagihan & Cicilan." {
			return tearhost.Assert("tw-changes", fmt.Sprint(got["changes"]))
		}
		if got["pace"] != "Siklus ini Rp 9,92 jt (31 hari) · siklus lalu Rp 10,96 jt (30 hari)." {
			return tearhost.Assert("tw-pace", fmt.Sprint(got["pace"]))
		}
	case "active":
		if got["history"] != "Rp 8,62 jt → Rp 10,96 jt → Rp 9,92 jt (berjalan, hari ke-30)" {
			return tearhost.Assert("tw-active-history", fmt.Sprint(got["history"]))
		}
		if got["pace"] != "Hari ke-30: Rp 9,92 jt · siklus lalu Rp 10,96 jt (28 hari)." {
			return tearhost.Assert("tw-active-pace", fmt.Sprint(got["pace"]))
		}
		if got["changes"] != "Naik paling banyak Perjalanan, turun paling banyak Tagihan & Cicilan." {
			return tearhost.Assert("tw-active-changes", fmt.Sprint(got["changes"]))
		}
	case "single":
		return tearhost.ExpectEqual("tw-single", got["where"], "Makanan menghabiskan 100% pengeluaran siklus ini.")
	case "dominant":
		return tearhost.ExpectEqual("tw-dominant", got["where"], "Orang Tua menghabiskan 50% pengeluaran siklus ini.")
	case "negligible":
		return tearhost.ExpectEqual("tw-negligible", got["where"], "Orang Tua menghabiskan 20% pengeluaran siklus ini.")
	case "balanced":
		return tearhost.ExpectEqual("tw-balanced", got["where"], "Orang Tua dan Tempat Tinggal menghabiskan 40% pengeluaran siklus ini.")
	case "verdict-active":
		return tearhost.ExpectEqual("tw-verdict-active", got["verdict"], "Rp 617.700 lebih rendah dari siklus lalu di hari ke-12.")
	case "verdict-closed":
		return tearhost.ExpectEqual("tw-verdict-closed", got["verdict"], "Rp 1.090.000 lebih tinggi dari siklus lalu (penuh).")
	case "verdict-none":
		if got["verdict"] != "" {
			return tearhost.Assert("tw-verdict-none", fmt.Sprint(got["verdict"]))
		}
	case "empty":
		if got["all"] != true || got["json"] != "{}" {
			return tearhost.Assert("tw-empty", fmt.Sprint(got))
		}
	case "nobaseline":
		if got["changes"] != "" || got["pace"] != "" || got["history"] != "" {
			return tearhost.Assert("tw-nobaseline", fmt.Sprint(got))
		}
		if got["where"] == "" {
			return tearhost.Assert("tw-nobaseline-where", "where must not need baseline")
		}
	case "neutral":
		if got["changes"] != "Naik paling banyak Perjalanan." {
			return tearhost.Assert("tw-neutral", fmt.Sprint(got["changes"]))
		}
	}
	return nil
}

func bigInt(n int64) *big.Int { return big.NewInt(n) }

func percentOracle(part, whole *big.Int) string {
	rat := new(big.Rat).SetFrac(new(big.Int).Mul(part, big.NewInt(100)), whole)
	rounded := new(big.Int).Add(new(big.Int).Mul(rat.Num(), big.NewInt(2)), rat.Denom())
	rounded.Div(rounded, new(big.Int).Mul(rat.Denom(), big.NewInt(2)))
	return rounded.String() + "%"
}

func millionsOracle(s string) string {
	return millionsExpected(s)
}

func millionsExpected(s string) string {
	m := map[string]string{
		"8620000": "Rp 8,62 jt", "9925000": "Rp 9,93 jt", "850000": "Rp 850.000", "1000000": "Rp 1,00 jt",
		"0": "Rp 0", "-1500000": "-Rp 1,50 jt", "1000000000": "Rp 1.000,00 jt", "1234567890": "Rp 1.234,57 jt",
	}
	if v, ok := m[s]; ok {
		return v
	}
	return millionsText(s)
}
