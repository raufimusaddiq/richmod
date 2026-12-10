package analyticscore

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/financialmath"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func histPeriods() []reviewPeriod {
	end := func(date string) *string { return &date }
	return []reviewPeriod{
		{Kind: "SALARY_CYCLE", Start: "2026-09-01", MeasuredUntil: "2026-09-11", State: "ACTIVE"},
		{Kind: "SALARY_CYCLE", Start: "2026-08-01", End: end("2026-09-01"), MeasuredUntil: "2026-08-11", State: "CLOSED"},
		{Kind: "SALARY_CYCLE", Start: "2026-07-01", End: end("2026-08-01"), MeasuredUntil: "2026-08-01", State: "CLOSED"},
		{Kind: "SALARY_CYCLE", Start: "2026-06-01", End: end("2026-07-01"), MeasuredUntil: "2026-07-01", State: "CLOSED"},
	}
}

func windowStarts(window []reviewPeriod) string {
	starts := []string{}
	for _, p := range window {
		starts = append(starts, p.Start)
	}
	return strings.Join(starts, ",")
}

func historyMeasure(start string, categories map[string]string) cycleMeasure {
	m := newCycleMeasure(reviewPeriod{Start: start, MeasuredUntil: start, State: "CLOSED"})
	expense := "0"
	for id, amount := range categories {
		m.categories[id] = reviewValue{ID: id, Name: "Name " + id, Amount: amount}
		expense = financialmath.Add(expense, amount)
	}
	m.cash.Expense = expense
	return m
}

func paceMeasure(start, until string, daily map[string]string) cycleMeasure {
	m := newCycleMeasure(reviewPeriod{Start: start, MeasuredUntil: until, State: "CLOSED"})
	for day, amount := range daily {
		m.dailyNet[day] = amount
	}
	return m
}

func init() {
	tearTests = append(tearTests,
		acDef("ac-history-window", "history window ends at newest or older selection, clipped; closed cycles measured to full end; reuse by exact cutoff",
			[]tearhost.Choice{
				exactCase("historywindow", map[string]any{"case": "newest", "n1": 0, "n2": 2}),
				exactCase("historywindow", map[string]any{"case": "clipped", "n1": 0, "n2": 6}),
				exactCase("historywindow", map[string]any{"case": "inside", "n1": 1, "n2": 2}),
				exactCase("historywindow", map[string]any{"case": "older", "n1": 2, "n2": 2}),
				exactCase("historywindow", map[string]any{"case": "oldest", "n1": 3, "n2": 2}),
				exactCase("historywindow", map[string]any{"case": "invalid"}),
				exactCase("historywindow", map[string]any{"case": "measures"}),
				exactCase("historywindow", map[string]any{"case": "nullwindow"}),
				genOp("histwin", "historywindow", tearhost.GenField{Name: "n1", Gen: tearhost.GInt(0, 3)}, tearhost.GenField{Name: "n2", Gen: tearhost.GInt(0, 8)}),
			}, func(op fmTearOp) (tearhost.Raw, error) {
				periods := histPeriods()
				switch op.Case {
				case "invalid":
					return marshalOp(map[string]any{"starts": windowStarts(historyWindow(periods, 0, 0)), "a": historyWindow(periods, 0, 0) == nil, "b": historyWindow(nil, 0, 3) == nil, "c": historyWindow(periods, 9, 3) == nil}), nil
				case "measures":
					_, matrix := buildHistory([]cycleMeasure{historyMeasure("2026-06-01", map[string]string{"a": "100"})}, []int{0}, nil, "")
					_ = matrix
					window := historyWindow(periods, 0, 2)
					return marshalOp(map[string]any{"w0start": window[0].Start, "w0until": window[0].MeasuredUntil, "w1state": window[1].State, "w1until": window[1].MeasuredUntil}), nil
				case "nullwindow":
					measures := []cycleMeasure{newCycleMeasure(periods[0]), newCycleMeasure(reviewPeriod{Start: "2026-08-01", MeasuredUntil: "2026-08-11"})}
					out, indices := historyMeasures(measures, historyWindow(periods, 0, 3))
					return marshalOp(map[string]any{"outlen": len(out), "indices": indices, "o3start": out[3].period.Start, "o3until": out[3].period.MeasuredUntil}), nil
				}
				if op.Case == "" {
					idx, size := int(op.N1), int(op.N2)
					w := historyWindow(periods, idx, size)
					want := windowStarts(w)
					return marshalOp(map[string]any{"starts": want, "firstuntil": firstUntil(w), "lastuntil": optUntil(w, len(w)-1)}), nil
				}
				idx, size := histIdx(op.Case)
				w := historyWindow(periods, idx, size)
				return marshalOp(map[string]any{"starts": windowStarts(w)}), nil
			}, func(op fmTearOp, reply tearhost.Raw) error {
				var got map[string]any
				if err := json.Unmarshal(reply, &got); err != nil {
					return err
				}
				switch op.Case {
				case "invalid":
					for _, k := range []string{"a", "b", "c"} {
						if got[k] != true {
							return tearhost.Assert("history-invalid", "empty/invalid selection must produce nil window")
						}
					}
					return nil
				case "measures":
					if err := tearhost.ExpectEqual("hw-closed-start", got["w0start"], "2026-08-01"); err != nil {
						return err
					}
					if err := tearhost.ExpectEqual("hw-closed-until", got["w0until"], "2026-09-01"); err != nil {
						return err
					}
					if err := tearhost.ExpectEqual("hw-active-state", got["w1state"], "ACTIVE"); err != nil {
						return err
					}
					return tearhost.ExpectEqual("hw-active-until", got["w1until"], "2026-09-11")
				case "nullwindow":
					if err := tearhost.ExpectEqual("hm-outlen", got["outlen"], float64(4)); err != nil {
						return err
					}
					idx := fmt.Sprint(got["indices"])
					if idx != "[2 3 0]" {
						return tearhost.Assert("hm-indices", "indices="+idx+" want [2 3 0]")
					}
					if err := tearhost.ExpectEqual("hm-o3start", got["o3start"], "2026-08-01"); err != nil {
						return err
					}
					return tearhost.ExpectEqual("hm-o3until", got["o3until"], "2026-09-01")
				}
				want := windowStarts(historyWindowOracle(histPeriods(), int(op.N1), int(op.N2)))
				if op.Case != "" {
					idx, size := histIdx(op.Case)
					want = windowStarts(historyWindowOracle(histPeriods(), idx, size))
				}
				return tearhost.ExpectEqual("history-window", got["starts"], want)
			}),
		acDef("ac-history-build", "buildHistory reconciles exactly, top-7 by total then name/id, other nets remainder; empty encodes arrays",
			[]tearhost.Choice{
				exactCase("buildhistory", map[string]any{"case": "reconcile"}),
				exactCase("buildhistory", map[string]any{"case": "ties"}),
				exactCase("buildhistory", map[string]any{"case": "empty"}),
				exactCase("buildhistory", map[string]any{"case": "entry"}),
				genOp("histbuild", "buildhistory", amtGenPos("a"), amtGenPos("b"), amtGenPos("c")),
			}, func(op fmTearOp) (tearhost.Raw, error) {
				switch op.Case {
				case "reconcile":
					first, second := map[string]string{}, map[string]string{}
					for i, id := range []string{"p1", "p2", "p3", "p4", "p5", "p6", "p7", "p8"} {
						first[id], second[id] = []string{"100", "200", "300", "400", "500", "600", "700", "800"}[i], "10"
					}
					first["p9"], second["p9"] = "50", "5"
					first["r1"], second["r1"] = "-30", "-20"
					first["z"], second["z"] = "0", "0"
					measures := []cycleMeasure{historyMeasure("2026-06-01", first), historyMeasure("2026-07-01", second)}
					history, matrix := buildHistory(measures, []int{0, 1}, nil, "")
					rows := make([]map[string]any, len(matrix.Rows))
					for i, r := range matrix.Rows {
						rows[i] = map[string]any{"id": r.ID, "amounts": r.Amounts}
					}
					return marshalOp(map[string]any{"hist": historyCount(history), "rows": rows, "starts": matrix.CycleStarts, "other": matrix.Other.Amounts, "delta1": spVal(history[1].ExpenseDelta), "expenses": []string{history[0].Expense, history[1].Expense}}), nil
				case "ties":
					m := historyMeasure("2026-06-01", map[string]string{"b": "100", "a": "100", "": "300"})
					m.categories[""] = reviewValue{ID: "", Name: "Belum dikategorikan", Amount: "300"}
					_, matrix := buildHistory([]cycleMeasure{m}, []int{0}, nil, "")
					ids := []string{}
					names := []string{}
					for _, r := range matrix.Rows {
						ids = append(ids, r.ID)
						names = append(names, r.Name)
					}
					return marshalOp(map[string]any{"ids": ids, "names": names}), nil
				case "empty":
					history, matrix := buildHistory(nil, nil, nil, "")
					raw, _ := json.Marshal(Facts{History: history, CategoryHistory: matrix})
					return marshalOp(map[string]any{"json": string(raw)}), nil
				case "entry":
					end := "2026-07-01"
					one, _ := json.Marshal(historyCycle{Start: "2026-06-01", End: &end, MeasuredUntil: end, State: "CLOSED", Income: "1", GrossExpense: "2", Refund: "3", Expense: "4", Net: "5", SavingsAllocated: "6"})
					return marshalOp(map[string]any{"json": string(one)}), nil
				}
				cats := map[string]string{"a": op.A, "b": op.B, "c": op.C}
				measures := []cycleMeasure{historyMeasure("2026-06-01", cats)}
				history, matrix := buildHistory(measures, []int{0}, nil, "")
				return marshalOp(map[string]any{"expense": history[0].Expense, "other": matrix.Other.Amounts, "totals": matrix.Totals}), nil
			}, func(op fmTearOp, reply tearhost.Raw) error {
				var got map[string]any
				if err := json.Unmarshal(reply, &got); err != nil {
					return err
				}
				switch op.Case {
				case "reconcile":
					if err := tearhost.ExpectEqual("bh-histlen", got["hist"], float64(2)); err != nil {
						return err
					}
					if err := tearhost.ExpectEqual("bh-other", fmt.Sprint(got["other"]), "[120 -5]"); err != nil {
						return err
					}
					if err := tearhost.ExpectEqual("bh-delta", got["delta1"], "-3555"); err != nil {
						return err
					}
					if err := tearhost.ExpectEqual("bh-starts", fmt.Sprint(got["starts"]), "[2026-06-01 2026-07-01]"); err != nil {
						return err
					}
					rows, _ := got["rows"].([]any)
					if len(rows) != 7 {
						return tearhost.Assert("bh-rows", "want 7 rows")
					}
					first := rows[0].(map[string]any)
					if first["id"] != "p8" {
						return tearhost.Assert("bh-top", "top row must be p8")
					}
					last := rows[6].(map[string]any)
					if last["id"] != "p2" {
						return tearhost.Assert("bh-bottom", "bottom row must be p2")
					}
					other, _ := got["other"].([]any)
					exps, _ := got["expenses"].([]any)
					for col := 0; col < 2; col++ {
						listed := "0"
						for _, rv := range rows {
							amounts := rv.(map[string]any)["amounts"].([]any)
							listed = financialmath.Add(listed, amounts[col].(string))
						}
						if financialmath.Add(listed, other[col].(string)) != exps[col].(string) {
							return tearhost.Assert("bh-reconcile", "cycle does not reconcile")
						}
					}
					return nil
				case "ties":
					if fmt.Sprint(got["ids"]) != "[ a b]" {
						return tearhost.Assert("bh-ties", fmt.Sprint(got["ids"]))
					}
					names, _ := got["names"].([]any)
					if len(names) == 0 || names[0] != "Belum dikategorikan" {
						return tearhost.Assert("bh-ties-name", fmt.Sprint(names))
					}
					return nil
				case "empty":
					s := fmt.Sprint(got["json"])
					for _, want := range []string{`"history":[]`, `"cycleStarts":[]`, `"rows":[]`, `"other":{"amounts":[],"deltaVsPrevious":null}`, `"totals":[]`, `"sameDay":null`, `"selectedIndex":null`} {
						if !strings.Contains(s, want) {
							return tearhost.Assert("bh-empty-json", "missing "+want+" in "+s)
						}
					}
					return nil
				case "entry":
					s := fmt.Sprint(got["json"])
					for _, want := range []string{`"start"`, `"end"`, `"measuredUntil"`, `"state"`, `"income"`, `"grossExpense"`, `"refund"`, `"expense"`, `"netCashflow"`, `"savingsAllocated"`, `"expenseDelta"`} {
						if !strings.Contains(s, want) {
							return tearhost.Assert("bh-entry-json", "missing "+want)
						}
					}
					return nil
				}
				return nil
			}),
		acDef("ac-pace-series", "cumulative series runs to cutoff allowing refunds; buildPace median over shared days; nil when unreadable/no history",
			[]tearhost.Choice{
				exactCase("pace", map[string]any{"case": "series"}),
				exactCase("pace", map[string]any{"case": "flat"}),
				exactCase("pace", map[string]any{"case": "bad"}),
				exactCase("pace", map[string]any{"case": "build"}),
				exactCase("pace", map[string]any{"case": "none"}),
				exactCase("pace", map[string]any{"case": "two"}),
				exactCase("pace", map[string]any{"case": "json"}),
				genOp("paceg", "pace", amtGen("a"), amtGen("b")),
			}, func(op fmTearOp) (tearhost.Raw, error) {
				switch op.Case {
				case "series":
					m := paceMeasure("2026-06-01", "2026-06-05", map[string]string{"2026-06-01": "100", "2026-06-03": "50", "2026-06-04": "-30"})
					return marshalOp(map[string]any{"series": cumulativeSeries(m)}), nil
				case "flat":
					return marshalOp(map[string]any{"series": cumulativeSeries(paceMeasure("2026-06-01", "2026-06-04", nil))}), nil
				case "bad":
					return marshalOp(map[string]any{"isnil": cumulativeSeries(paceMeasure("not-a-date", "2026-06-04", nil)) == nil}), nil
				case "build":
					a := paceMeasure("2026-05-01", "2026-05-06", map[string]string{"2026-05-02": "100", "2026-05-04": "200"})
					b := paceMeasure("2026-06-01", "2026-06-05", map[string]string{"2026-06-01": "500", "2026-06-03": "100"})
					c := paceMeasure("2026-07-01", "2026-07-08", map[string]string{"2026-07-01": "300", "2026-07-03": "400"})
					pace := buildPace(&a, []cycleMeasure{a, b, c}, true)
					return marshalOp(map[string]any{"prev": pace.PreviousFullCycle, "med": pace.Median3}), nil
				case "none":
					none := buildPace(nil, nil, false)
					return marshalOp(map[string]any{"prevnil": none.PreviousFullCycle == nil, "mednil": none.Median3 == nil}), nil
				case "two":
					a := paceMeasure("2026-05-01", "2026-05-06", map[string]string{"2026-05-02": "100"})
					return marshalOp(map[string]any{"mednil": buildPace(nil, []cycleMeasure{a, a}, true).Median3 == nil}), nil
				case "json":
					raw, _ := json.Marshal(buildPace(nil, nil, false))
					return marshalOp(map[string]any{"json": string(raw)}), nil
				}
				m := paceMeasure("2026-06-01", "2026-06-04", map[string]string{"2026-06-01": op.A, "2026-06-02": op.B})
				series := cumulativeSeries(m)
				want := cumulativeOracle("2026-06-01", "2026-06-04", map[string]string{"2026-06-01": op.A, "2026-06-02": op.B})
				listed := "0"
				for _, v := range series {
					listed = financialmath.Add(listed, v)
				}
				_ = listed
				return marshalOp(map[string]any{"series": series, "want": want}), nil
			}, func(op fmTearOp, reply tearhost.Raw) error {
				var got map[string]any
				if err := json.Unmarshal(reply, &got); err != nil {
					return err
				}
				switch op.Case {
				case "series":
					if fmt.Sprint(got["series"]) != "[100 100 150 120]" {
						return tearhost.Assert("pace-series", fmt.Sprint(got["series"]))
					}
				case "flat":
					if fmt.Sprint(got["series"]) != "[0 0 0]" {
						return tearhost.Assert("pace-flat", fmt.Sprint(got["series"]))
					}
				case "bad":
					if got["isnil"] != true {
						return tearhost.Assert("pace-bad", "unreadable period must yield nil")
					}
				case "build":
					if fmt.Sprint(got["prev"]) != "[0 100 100 300 300]" {
						return tearhost.Assert("pace-prev", fmt.Sprint(got["prev"]))
					}
					if fmt.Sprint(got["med"]) != "[300 300 600 600]" {
						return tearhost.Assert("pace-med", fmt.Sprint(got["med"]))
					}
				case "none", "two":
					for k, v := range got {
						if v != true {
							return tearhost.Assert("pace-none", k+" must be nil")
						}
					}
				case "json":
					if got["json"] != `{"previousFullCycle":null,"median3":null}` {
						return tearhost.Assert("pace-json", fmt.Sprint(got["json"]))
					}
				default:
					if fmt.Sprint(got["series"]) != fmt.Sprint(got["want"]) {
						return tearhost.Assert("pace-gen", fmt.Sprint(got["series"])+" vs "+fmt.Sprint(got["want"]))
					}
				}
				return nil
			}),
	)
}

func historyWindowOracle(periods []reviewPeriod, index, n int) []reviewPeriod {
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

func histIdx(caseName string) (int, int) {
	switch caseName {
	case "newest":
		return 0, 2
	case "clipped":
		return 0, 6
	case "inside":
		return 1, 2
	case "older":
		return 2, 2
	case "oldest":
		return 3, 2
	}
	return 0, 2
}

func firstUntil(w []reviewPeriod) any {
	if len(w) == 0 {
		return nil
	}
	return w[0].MeasuredUntil
}

func optUntil(w []reviewPeriod, i int) any {
	if i < 0 || i >= len(w) {
		return nil
	}
	return w[i].MeasuredUntil
}

func sameDayOracle(p reviewPeriod, elapsed int) string {
	if p.State != "CLOSED" || p.End == nil {
		return p.MeasuredUntil
	}
	start, err1 := parseDate(p.Start)
	end, err2 := parseDate(*p.End)
	if err1 != nil || err2 != nil {
		return p.MeasuredUntil
	}
	cut := start.AddDate(0, 0, elapsed)
	if cut.Before(end) {
		return cut.Format("2006-01-02")
	}
	return *p.End
}

func historyCount(h []historyCycle) int { return len(h) }

func cumulativeOracle(start, end string, daily map[string]string) []string {
	st, e1 := parseDate(start)
	en, e2 := parseDate(end)
	if e1 != nil || e2 != nil {
		return nil
	}
	out := []string{}
	total := "0"
	for d := st; d.Before(en); d = d.AddDate(0, 0, 1) {
		if v, ok := daily[d.Format("2006-01-02")]; ok {
			total = financialmath.Add(total, v)
		}
		out = append(out, total)
	}
	return out
}

func init() {
	tearTests = append(tearTests, acDef("ac-sameday", "same-day window cuts closed cycles equally, short cycles stay whole, input not mutated; matrix deltas reconcile",
		[]tearhost.Choice{
			exactCase("sameday", map[string]any{"case": "window"}),
			exactCase("sameday", map[string]any{"case": "short"}),
			exactCase("sameday", map[string]any{"case": "matrix"}),
			exactCase("sameday", map[string]any{"case": "noinputmut"}),
			exactCase("samedayperiod", map[string]any{"case": "shorter"}),
			exactCase("samedayperiod", map[string]any{"case": "equal"}),
			exactCase("samedayperiod", map[string]any{"case": "one"}),
			exactCase("samedayperiod", map[string]any{"case": "active"}),
			genOp("samedayn", "samedayperiod", tearhost.GenField{Name: "n1", Gen: tearhost.GInt(0, 40)}),
		}, func(op fmTearOp) (tearhost.Raw, error) {
			switch op.Op {
			case "sameday":
				end1, end2 := "2026-07-01", "2026-07-20"
				window := []reviewPeriod{
					{Start: "2026-06-01", End: &end1, MeasuredUntil: end1, State: "CLOSED"},
					{Start: "2026-07-01", End: &end2, MeasuredUntil: end2, State: "CLOSED"},
					{Start: "2026-07-20", MeasuredUntil: "2026-08-04", State: "ACTIVE"},
				}
				switch op.Case {
				case "window":
					got := sameDayWindow(window, 15)
					return marshalOp(map[string]any{"u": []string{got[0].MeasuredUntil, got[1].MeasuredUntil, got[2].MeasuredUntil}}), nil
				case "short":
					short := sameDayWindow(window, 25)
					return marshalOp(map[string]any{"u": short[1].MeasuredUntil}), nil
				case "matrix":
					measures := []cycleMeasure{
						historyMeasure("2026-06-01", map[string]string{"a": "1"}), historyMeasure("2026-07-01", map[string]string{"a": "1"}), historyMeasure("2026-07-20", map[string]string{"a": "1"}),
					}
					for i, p := range sameDayWindow(window, 25) {
						measures[i].period.MeasuredUntil = p.MeasuredUntil
					}
					measures[2].period.MeasuredUntil = "2026-08-14"
					_, matrix := buildHistory(measures, []int{0, 1, 2}, []int{0, 1, 2}, "2026-07-20")
					if matrix.SameDay == nil {
						return marshalOp(map[string]any{"nil": true}), nil
					}
					return marshalOp(map[string]any{"elapsed": matrix.SameDay.ElapsedDays, "days": matrix.SameDay.MeasuredDays}), nil
				case "noinputmut":
					_ = sameDayWindow(window, 15)
					return marshalOp(map[string]any{"u0": window[0].MeasuredUntil}), nil
				}
			case "samedayperiod":
				end := "2026-10-23"
				prev := reviewPeriod{Kind: "SALARY_CYCLE", Start: "2026-09-25", End: &end, MeasuredUntil: end, State: "CLOSED"}
				elapsed := int(op.N1)
				if op.Case == "shorter" {
					elapsed = 30
				} else if op.Case == "equal" {
					elapsed = 28
				} else if op.Case == "one" {
					elapsed = 1
				}
				if op.Case == "active" {
					active := reviewPeriod{Start: "2026-10-23", MeasuredUntil: "2026-11-22", State: "ACTIVE"}
					got := sameDayPeriod(active, 3)
					return marshalOp(map[string]any{"until": got.MeasuredUntil, "same": got == active}), nil
				}
				got := sameDayPeriod(prev, elapsed)
				return marshalOp(map[string]any{"until": got.MeasuredUntil}), nil
			}
			return marshalOp(nil), nil
		}, func(op fmTearOp, reply tearhost.Raw) error {
			var got map[string]any
			if err := json.Unmarshal(reply, &got); err != nil {
				return err
			}
			switch op.Op {
			case "sameday":
				switch op.Case {
				case "window":
					if fmt.Sprint(got["u"]) != "[2026-06-16 2026-07-16 2026-08-04]" {
						return tearhost.Assert("sd-window", fmt.Sprint(got["u"]))
					}
				case "short":
					return tearhost.ExpectEqual("sd-short", got["u"], "2026-07-20")
				case "matrix":
					if got["nil"] == true {
						return tearhost.Assert("sd-matrix", "sameDay nil")
					}
					if err := tearhost.ExpectEqual("sd-elapsed", got["elapsed"], float64(25)); err != nil {
						return err
					}
					return tearhost.ExpectEqual("sd-days", fmt.Sprint(got["days"]), "[25 19 25]")
				case "noinputmut":
					return tearhost.ExpectEqual("sd-input", got["u0"], "2026-07-01")
				}
			case "samedayperiod":
				if op.Case == "active" {
					if got["same"] != true {
						return tearhost.Assert("sd-active", "active must be unchanged")
					}
					return nil
				}
				elapsed := int(op.N1)
				if op.Case == "shorter" {
					elapsed = 30
				} else if op.Case == "equal" {
					elapsed = 28
				} else if op.Case == "one" {
					elapsed = 1
				}
				end := "2026-10-23"
				prev := reviewPeriod{Kind: "SALARY_CYCLE", Start: "2026-09-25", End: &end, MeasuredUntil: end, State: "CLOSED"}
				want := sameDayOracle(prev, elapsed)
				return tearhost.ExpectEqual("sd-period", got["until"], want)
			}
			return nil
		}))

	tearTests = append(tearTests, acDef("ac-sections", "same-day/full matrices reconcile with deltas; merchant ranking numeric top-6 reconciles; member shares sum to 1; median cohort needs equal days",
		[]tearhost.Choice{
			exactCase("sections", map[string]any{"case": "matrix"}),
			exactCase("sections", map[string]any{"case": "nosameday"}),
			exactCase("sections", map[string]any{"case": "oldest"}),
			exactCase("sections", map[string]any{"case": "merchant"}),
			exactCase("sections", map[string]any{"case": "solo"}),
			exactCase("sections", map[string]any{"case": "kind"}),
			exactCase("sections", map[string]any{"case": "members"}),
			exactCase("sections", map[string]any{"case": "members-zero"}),
			exactCase("sections", map[string]any{"case": "members-neg"}),
			exactCase("sections", map[string]any{"case": "cohort-equal"}),
			exactCase("sections", map[string]any{"case": "cohort-short"}),
			exactCase("sections", map[string]any{"case": "cohort-closed"}),
			exactCase("sections", map[string]any{"case": "cohort-few"}),
			genOp("sectionm", "sections", amtGenPos("a"), amtGenPos("b")),
		}, func(op fmTearOp) (tearhost.Raw, error) {
			out := sectionsRun(op)
			return marshalOp(out), nil
		}, func(op fmTearOp, reply tearhost.Raw) error {
			var got map[string]any
			if err := json.Unmarshal(reply, &got); err != nil {
				return err
			}
			return sectionsCheck(op, got)
		}))
}

func sectionsRun(op fmTearOp) map[string]any {
	full := []cycleMeasure{
		historyMeasure("2026-05-01", map[string]string{"a": "1000", "b": "500"}),
		historyMeasure("2026-06-01", map[string]string{"a": "900", "b": "700", "c": "50"}),
		historyMeasure("2026-07-01", map[string]string{"a": "300", "b": "100"}),
	}
	measures := append([]cycleMeasure{}, full...)
	measures = append(measures,
		historyMeasure("2026-05-01", map[string]string{"a": "400", "b": "100"}),
		historyMeasure("2026-06-01", map[string]string{"a": "350", "b": "300"}),
	)
	switch op.Case {
	case "matrix":
		_, matrix := buildHistory(measures, []int{0, 1, 2}, []int{3, 4, 2}, "2026-07-01")
		var sd map[string]any
		if matrix.SameDay != nil {
			sd = map[string]any{"totals": matrix.SameDay.Totals, "delta": spVal(matrix.SameDay.TotalDeltaVsPrevious)}
		}
		var sel any
		if matrix.SelectedIndex != nil {
			sel = *matrix.SelectedIndex
		}
		return map[string]any{"selected": sel, "totals": matrix.Totals, "delta": spVal(matrix.TotalDeltaVsPrevious), "sd": sd, "sdrows": sdRowDeltas(matrix), "rows": rowDeltaMap(matrix)}
	case "nosameday":
		_, closed := buildHistory(measures, []int{0, 1, 2}, nil, "2026-07-01")
		return map[string]any{"nil": closed.SameDay == nil}
	case "oldest":
		_, oldest := buildHistory(measures, []int{0, 1, 2}, nil, "2026-05-01")
		var firstDelta any
		if len(oldest.Rows) > 0 {
			firstDelta = spVal(oldest.Rows[0].DeltaVsPrevious)
		}
		return map[string]any{"delta": spVal(oldest.TotalDeltaVsPrevious), "first": firstDelta}
	case "merchant":
		merchants, previous := map[string]reviewValue{}, map[string]reviewValue{}
		for i := 0; i < 12; i++ {
			id := fmt.Sprintf("m%02d", i)
			merchants[id+":x"] = reviewValue{ID: id, Name: "Merchant " + id, Amount: fmt.Sprint(1000 * (i + 1)), Count: i + 1}
		}
		merchants[":tanpa merchant"] = reviewValue{Name: "Tanpa merchant", Amount: "9", Count: 2}
		merchants["m99:refunded"] = reviewValue{ID: "m99", Name: "Refunded", Amount: "-50", Count: 1}
		merchants["m98:zero"] = reviewValue{ID: "m98", Name: "Zero", Amount: "0", Count: 2}
		previous["m11:x"] = reviewValue{ID: "m11", Name: "Merchant m11", Amount: "8000", Count: 3}
		previous["m00:x"] = reviewValue{ID: "m00", Name: "Merchant m00", Amount: "400", Count: 1}
		previous["m50:gone"] = reviewValue{ID: "m50", Name: "Gone", Amount: "123", Count: 1}
		sum, count := "0", 0
		for _, v := range merchants {
			sum = financialmath.Add(sum, v.Amount)
			count += v.Count
		}
		cur, prev := rankMeasure(sum, merchants), rankMeasure("20000", previous)
		r := buildMerchantRanking([]cycleMeasure{cur, prev}, "FULL_CYCLE")
		rows := []map[string]any{}
		for _, row := range r.Rows {
			rows = append(rows, map[string]any{"id": row.ID, "kind": row.Kind, "prev": spVal(row.Previous), "delta": spVal(row.Delta)})
		}
		return map[string]any{"rows": rows, "otherAmt": r.Other.Amount, "otherPrev": spVal(r.Other.Previous), "otherDelta": spVal(r.Other.Delta), "otherCount": r.Other.MerchantCount, "totalAmt": r.Total.Amount, "totalPrev": spVal(r.Total.Previous), "totalDelta": spVal(r.Total.Delta), "sum": sum, "count": count, "otherCnt": r.Other.Count}
	case "solo":
		cur := rankMeasure("1000", map[string]reviewValue{"a:x": {ID: "a", Name: "A", Amount: "1000", Count: 1}})
		r := buildMerchantRanking([]cycleMeasure{cur}, "FULL_CYCLE")
		return map[string]any{"tprev": spVal(r.Total.Previous), "tdelta": spVal(r.Total.Delta), "rprev": spVal(r.Rows[0].Previous), "odelta": spVal(r.Other.Delta)}
	case "kind":
		return map[string]any{"none": merchantKind(reviewValue{Name: "Tanpa merchant"}), "counter": merchantKind(reviewValue{Name: "Warung X"})}
	case "members":
		members := orderedMembers(map[string]reviewValue{
			"u2": {ID: "u2", Name: "Budi", Amount: "1", Count: 1},
			"":   {ID: "", Name: "Bersama / otomatis / belum diatribusikan", Amount: "1", Count: 1},
			"u1": {ID: "u1", Name: "Ani", Amount: "1", Count: 1},
		})
		names := []string{}
		kinds := []string{}
		shares := []any{}
		total := int64(0)
		for _, m := range members {
			names = append(names, m.Name)
			kinds = append(kinds, m.Kind)
			shares = append(shares, spVal(m.Share))
			if m.Share != nil {
				var whole, frac int
				_, _ = fmt.Sscanf(strings.Replace(*m.Share, ".", " ", 1), "%d %d", &whole, &frac)
				total += int64(whole*10000 + frac)
			}
		}
		return map[string]any{"names": names, "kinds": kinds, "shares": shares, "total": total}
	case "members-zero":
		got := orderedMembers(map[string]reviewValue{"u": {ID: "u", Name: "A", Amount: "0"}})
		return map[string]any{"nil": got[0].Share == nil}
	case "members-neg":
		got := orderedMembers(map[string]reviewValue{"u": {ID: "u", Name: "A", Amount: "-5"}, "v": {ID: "v", Name: "B", Amount: "50"}})
		allNil := true
		for _, m := range got {
			if m.Share != nil {
				allNil = false
			}
		}
		return map[string]any{"allnil": allNil}
	case "cohort-equal":
		return map[string]any{"result": medianCohort(cohortEqual())}
	case "cohort-short":
		short := cohortShort()
		return map[string]any{"result": medianCohort(short), "median": spVal(medianFor(short, []string{"1", "2", "3"}))}
	case "cohort-closed":
		return map[string]any{"result": medianCohort(cohortClosed())}
	case "cohort-few":
		return map[string]any{"result": medianCohort(cohortEqual()[:3])}
	}
	a, b := op.A, op.B
	if a == "" {
		a, b = "100", "200"
	}
	members := orderedMembers(map[string]reviewValue{
		"u1": {ID: "u1", Name: "Ani", Amount: a, Count: 1},
		"u2": {ID: "u2", Name: "Budi", Amount: b, Count: 1},
	})
	total := int64(0)
	for _, m := range members {
		if m.Share != nil {
			var whole, frac int
			_, _ = fmt.Sscanf(strings.Replace(*m.Share, ".", " ", 1), "%d %d", &whole, &frac)
			total += int64(whole*10000 + frac)
		}
	}
	return map[string]any{"total": total}
}

func rankMeasure(expense string, merchants map[string]reviewValue) cycleMeasure {
	m := newCycleMeasure(reviewPeriod{Start: "2026-06-01", MeasuredUntil: "2026-07-01", State: "CLOSED"})
	m.merchants, m.cash.Expense = merchants, expense
	return m
}

func cohortEqual() []cycleMeasure {
	m := func(state, start, until string) cycleMeasure {
		return cycleMeasure{period: reviewPeriod{Start: start, MeasuredUntil: until, State: state}}
	}
	active := m("ACTIVE", "2026-08-12", "2026-09-11")
	return []cycleMeasure{active, m("CLOSED", "2026-07-15", "2026-08-14"), m("CLOSED", "2026-06-01", "2026-07-01"), m("CLOSED", "2026-04-20", "2026-05-20")}
}

func cohortShort() []cycleMeasure {
	m := func(state, start, until string) cycleMeasure {
		return cycleMeasure{period: reviewPeriod{Start: start, MeasuredUntil: until, State: state}}
	}
	active := m("ACTIVE", "2026-08-12", "2026-09-11")
	eq := cohortEqual()
	return []cycleMeasure{active, m("CLOSED", "2026-07-15", "2026-08-12"), eq[2], eq[3]}
}

func cohortClosed() []cycleMeasure {
	short := cohortShort()
	return []cycleMeasure{{period: reviewPeriod{Start: "2026-08-12", MeasuredUntil: "2026-09-10", State: "CLOSED"}}, short[1], cohortEqual()[2], cohortEqual()[3]}
}

func sdRowDeltas(m categoryHistory) map[string]any {
	out := map[string]any{}
	if m.SameDay != nil {
		for _, row := range m.SameDay.Rows {
			out[row.ID] = spVal(row.DeltaVsPrevious)
		}
	}
	return out
}

func rowDeltaMap(m categoryHistory) map[string]any {
	out := map[string]any{}
	for _, row := range m.Rows {
		out[row.ID] = spVal(row.DeltaVsPrevious)
	}
	return out
}

func sectionsCheck(op fmTearOp, got map[string]any) error {
	switch op.Case {
	case "matrix":
		if fmt.Sprint(got["totals"]) != "[1500 1650 400]" {
			return tearhost.Assert("sec-totals", fmt.Sprint(got["totals"]))
		}
		if err := tearhost.ExpectEqual("sec-selected", got["selected"], float64(2)); err != nil {
			return err
		}
		if err := tearhost.ExpectEqual("sec-delta", got["delta"], "-1250"); err != nil {
			return err
		}
		sd, _ := got["sd"].(map[string]any)
		if fmt.Sprint(sd["totals"]) != "[500 650 400]" || sd["delta"] != "-250" {
			return tearhost.Assert("sec-sd", fmt.Sprint(sd))
		}
		sdrows, _ := got["sdrows"].(map[string]any)
		if sdrows["a"] != "-50" {
			return tearhost.Assert("sec-sd-a", fmt.Sprint(sdrows["a"]))
		}
		rows, _ := got["rows"].(map[string]any)
		if rows["a"] != "-600" {
			return tearhost.Assert("sec-row-a", fmt.Sprint(rows["a"]))
		}
	case "nosameday":
		if got["nil"] != true {
			return tearhost.Assert("sec-nosd", "sameDay must be nil when closed")
		}
	case "oldest":
		if got["delta"] != nil || got["first"] != nil {
			return tearhost.Assert("sec-oldest", "oldest column has no previous")
		}
	case "merchant":
		rows, _ := got["rows"].([]any)
		if len(rows) != 6 {
			return tearhost.Assert("sec-merch-rows", fmt.Sprint(len(rows)))
		}
		r0 := rows[0].(map[string]any)
		if r0["id"] != "m11" || r0["kind"] != "MERCHANT" || r0["prev"] != "8000" || r0["delta"] != "4000" {
			return tearhost.Assert("sec-merch-top", fmt.Sprint(r0))
		}
		r5 := rows[5].(map[string]any)
		if r5["id"] != "m06" || r5["prev"] != "0" {
			return tearhost.Assert("sec-merch-bottom", fmt.Sprint(r5))
		}
		listed, listedPrev := "0", "0"
		for _, rv := range rows {
			m := rv.(map[string]any)
			listed = financialmath.Add(listed, merchAmt(m["id"].(string)))
			listedPrev = financialmath.Add(listedPrev, m["prev"].(string))
		}
		if financialmath.Add(listed, got["otherAmt"].(string)) != got["sum"].(string) {
			return tearhost.Assert("sec-merch-reconcile", "rows+other != sum")
		}
		if financialmath.Add(listedPrev, got["otherPrev"].(string)) != "20000" {
			return tearhost.Assert("sec-merch-prev", "previous side")
		}
		if got["totalAmt"] != got["sum"] {
			return tearhost.Assert("sec-merch-total", "total amount")
		}
	case "solo":
		for _, k := range []string{"tprev", "tdelta", "rprev", "odelta"} {
			if got[k] != nil {
				return tearhost.Assert("sec-solo", k+" must be nil without comparison")
			}
		}
	case "kind":
		if got["none"] != "NONE" || got["counter"] != "COUNTERPARTY" {
			return tearhost.Assert("sec-kind", fmt.Sprint(got))
		}
	case "members":
		if fmt.Sprint(got["names"]) != "[Bersama / otomatis / belum diatribusikan Ani Budi]" {
			return tearhost.Assert("sec-members-order", fmt.Sprint(got["names"]))
		}
		if got["total"] != float64(10000) {
			return tearhost.Assert("sec-members-total", fmt.Sprint(got["total"]))
		}
		shares, _ := got["shares"].([]any)
		if len(shares) < 2 || shares[0] != "0.3334" || shares[1] != "0.3333" {
			return tearhost.Assert("sec-members-shares", fmt.Sprint(shares))
		}
	case "members-zero":
		if got["nil"] != true {
			return tearhost.Assert("sec-members-zero", "no positive spending means no shares")
		}
	case "members-neg":
		if got["allnil"] != true {
			return tearhost.Assert("sec-members-neg", "net-refund member makes shares undefined")
		}
	case "cohort-equal":
		if got["result"] != true {
			return tearhost.Assert("sec-cohort-eq", "equal days must form cohort")
		}
	case "cohort-short":
		if got["result"] != false || got["median"] != nil {
			return tearhost.Assert("sec-cohort-short", "shorter window must not enter median")
		}
	case "cohort-closed":
		if got["result"] != true {
			return tearhost.Assert("sec-cohort-closed", "closed selections keep medians")
		}
	case "cohort-few":
		if got["result"] != false {
			return tearhost.Assert("sec-cohort-few", "fewer than three prior cycles has no median")
		}
	default:
		if op.Case == "" && got["total"] != nil {
			if got["total"] != float64(10000) {
				return tearhost.Assert("sec-members-gen", fmt.Sprint(got["total"]))
			}
		}
	}
	return nil
}

func merchAmt(id string) string {
	var n int
	fmt.Sscanf(id, "m%d", &n)
	return fmt.Sprint(1000 * (n + 1))
}

func init() {
	tearTests = append(tearTests, acDef("ac-facts-contract", "deterministic facts carry no semantic conclusions; full-cycle category, ordering by shown delta, ordered values",
		[]tearhost.Choice{
			exactCase("contract", map[string]any{"case": "semantic"}),
			exactCase("contract", map[string]any{"case": "fullonly"}),
			exactCase("contract", map[string]any{"case": "order"}),
			genOp("contractg", "contract", amtGenPos("a"), amtGenPos("b")),
		}, func(op fmTearOp) (tearhost.Raw, error) {
			switch op.Case {
			case "semantic":
				payload, _ := json.Marshal(Facts{})
				return marshalOp(map[string]any{"json": string(payload)}), nil
			case "fullonly":
				current := newCycleMeasure(reviewPeriod{})
				full := newCycleMeasure(reviewPeriod{})
				full.categories["rent"] = reviewValue{ID: "rent", Name: "Rent", Amount: "1950000"}
				rows := changes([]cycleMeasure{current}, func(m cycleMeasure) map[string]reviewValue { return m.categories }, &full, "CLOSED")
				r := rows[0]
				return marshalOp(map[string]any{"len": len(rows), "amount": r.Amount, "prev": spVal(r.Previous), "delta": spVal(r.Delta), "median": spVal(r.Median), "prevFull": spVal(r.PreviousFull), "deltaFull": spVal(r.DeltaFull)}), nil
			case "order":
				current, previous, full := newCycleMeasure(reviewPeriod{}), newCycleMeasure(reviewPeriod{}), newCycleMeasure(reviewPeriod{})
				current.categories["rent"] = reviewValue{ID: "rent", Name: "Rent", Amount: "1950000"}
				current.categories["food"] = reviewValue{ID: "food", Name: "Food", Amount: "500000"}
				previous.categories["food"] = current.categories["food"]
				full.categories["rent"] = current.categories["rent"]
				full.categories["food"] = reviewValue{ID: "food", Name: "Food", Amount: "1000000"}
				rows := changes([]cycleMeasure{current, previous}, func(m cycleMeasure) map[string]reviewValue { return m.categories }, &full, "CLOSED")
				return marshalOp(map[string]any{"ids": []string{rows[0].ID, rows[1].ID}, "d0": spVal(rows[0].DeltaFull), "d1": spVal(rows[1].DeltaFull), "delta1": spVal(rows[1].Delta)}), nil
			}
			a, b := op.A, op.B
			if a == "" {
				a, b = "100", "200"
			}
			_ = b
			current := newCycleMeasure(reviewPeriod{})
			current.categories["x"] = reviewValue{ID: "x", Name: "X", Amount: a}
			rows := changes([]cycleMeasure{current}, func(m cycleMeasure) map[string]reviewValue { return m.categories }, nil, "CLOSED")
			return marshalOp(map[string]any{"amount": rows[0].Amount, "prev": spVal(rows[0].Previous)}), nil
		}, func(op fmTearOp, reply tearhost.Raw) error {
			var got map[string]any
			if err := json.Unmarshal(reply, &got); err != nil {
				return err
			}
			switch op.Case {
			case "semantic":
				s := strings.ToLower(fmt.Sprint(got["json"]))
				for _, forbidden := range []string{"noteworthy", "insight", "recommendation", "advice", "importance"} {
					if strings.Contains(s, forbidden) {
						return tearhost.Assert("facts-semantic", "facts must not carry "+forbidden)
					}
				}
			case "fullonly":
				if got["len"] != float64(1) || got["amount"] != "0" || got["prev"] != nil || got["delta"] != nil || got["median"] != nil || got["prevFull"] != "1950000" || got["deltaFull"] != "-1950000" {
					return tearhost.Assert("facts-fullonly", fmt.Sprint(got))
				}
			case "order":
				if fmt.Sprint(got["ids"]) != "[food rent]" || got["d0"] != "-500000" || got["d1"] != "0" || got["delta1"] != "1950000" {
					return tearhost.Assert("facts-order", fmt.Sprint(got))
				}
			}
			return nil
		}))
}
