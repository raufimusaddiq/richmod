package financialmath_test

import (
	"encoding/json"
	"math/big"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/financialmath"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type fmIntentOp struct {
	Op  string          `json:"op"`
	A   json.RawMessage `json:"a"`
	B   json.RawMessage `json:"b"`
	C   json.RawMessage `json:"c"`
	Bad int             `json:"bad"`
}

func fmText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(raw)
}

var fmAmounts = []any{"1", "0", "-1", "9223372036854775807", "9223372036854775808", "99999999999999999999999999999", "25000", "bad", "", "1.5", "01", " 7", "--3"}

func fmIntentDef(id, desc, op string) tearhost.TestDef {
	amount := func(name string) tearhost.GenField {
		return tearhost.GenField{Name: name, Gen: tearhost.GFrequency(
			tearhost.GenWeighted{Weight: 3, Gen: tearhost.GElement(fmAmounts...)},
			tearhost.GenWeighted{Weight: 4, Gen: tearhost.GInt(-999999999, 999999999)},
			tearhost.GenWeighted{Weight: 1, Gen: tearhost.GElement("bad", "", "1.5")},
		)}
	}
	fields := []tearhost.GenField{
		{Name: "op", Gen: tearhost.GConst(op)},
		amount("a"), amount("b"),
	}
	if op == "cashflow" {
		fields = append(fields, amount("c"))
	}
	return tearhost.TestDef{
		Info:    tearhost.TestInfo{ID: id, Description: desc, MaxSteps: 6, Hosts: []string{"app"}},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{tearhost.Generated(op, tearhost.GObject(fields...), 5)}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var o fmIntentOp
			if err := json.Unmarshal(raw, &o); err != nil {
				return nil, err
			}
			o.Bad = 0
			a, b, c := fmText(o.A), fmText(o.B), fmText(o.C)
			out := map[string]any{}
			switch op {
			case "add":
				out["result"] = financialmath.Add(a, b)
			case "subtract":
				out["result"] = financialmath.Subtract(a, b)
			case "ratio":
				r, ok := financialmath.Ratio(a, b)
				out["ok"] = ok
				if ok {
					out["result"] = r
				}
			case "cashflow":
				v, err := financialmath.CalculateCashflow(a, b, c)
				if err != nil {
					out["error"] = err.Error()
				} else {
					out = map[string]any{"income": v.Income, "expense": v.Expense, "refund": v.Refund, "netExpense": v.NetExpense, "surplus": v.Surplus}
				}
			}
			out["a"], out["b"], out["c"] = a, b, c
			bb, _ := json.Marshal(out)
			w.Send("app", raw)
			return bb, nil
		},
		Reply: func(w *tearhost.World, sent tearhost.Sent, reply tearhost.Raw) error {
			var got struct {
				Result     *string `json:"result"`
				OK         bool    `json:"ok"`
				Income     string  `json:"income"`
				Expense    string  `json:"expense"`
				Refund     string  `json:"refund"`
				NetExpense string  `json:"netExpense"`
				Surplus    string  `json:"surplus"`
				Error      string  `json:"error"`
				A          string  `json:"a"`
				B          string  `json:"b"`
				C          string  `json:"c"`
			}
			if err := json.Unmarshal(reply, &got); err != nil {
				return err
			}
			parse := func(s string) (*big.Int, bool) { return new(big.Int).SetString(s, 10) }
			pa, aok := parse(got.A)
			pb, bok := parse(got.B)
			pc, cok := parse(got.C)
			if !aok {
				pa = big.NewInt(0)
			}
			if !bok {
				pb = big.NewInt(0)
			}
			switch op {
			case "add":
				if got.Result == nil {
					return tearhost.Assert("add-present", "add returned no result")
				}
				return tearhost.ExpectEqual("add-exact", *got.Result, new(big.Int).Add(pa, pb).String())
			case "subtract":
				if got.Result == nil {
					return tearhost.Assert("subtract-present", "subtract returned no result")
				}
				return tearhost.ExpectEqual("subtract-exact", *got.Result, new(big.Int).Sub(pa, pb).String())
			case "ratio":
				if !bok || pb.Sign() <= 0 {
					if got.OK || got.Result != nil {
						return tearhost.Assert("ratio-unavailable-for-bad-denominator", got.A+"/"+got.B)
					}
					return nil
				}
				if !aok {
					if got.OK {
						return tearhost.Assert("ratio-unavailable-for-bad-numerator", got.A)
					}
					return nil
				}
				if !got.OK || got.Result == nil {
					return tearhost.Assert("ratio-available", got.A+"/"+got.B)
				}
				return tearhost.ExpectEqual("ratio-exact", *got.Result, new(big.Rat).SetFrac(pa, pb).FloatString(4))
			case "cashflow":
				if got.Error != "" {
					if aok && bok && cok {
						return tearhost.Assert("cashflow-accepts-valid", got.Error)
					}
					return nil
				}
				if !aok || !bok || !cok {
					return tearhost.Assert("cashflow-rejects-invalid", got.A+"/"+got.B+"/"+got.C)
				}
				if got.Income != got.A || got.Expense != got.B || got.Refund != got.C {
					return tearhost.Assert("cashflow-echoes-inputs", "amounts mutated")
				}
				net := new(big.Int).Sub(pb, pc)
				if err := tearhost.ExpectEqual("cashflow-net-expense", got.NetExpense, net.String()); err != nil {
					return err
				}
				return tearhost.ExpectEqual("cashflow-surplus", got.Surplus, new(big.Int).Sub(pa, net).String())
			}
			return nil
		},
	}
}

func init() {
	tearTests = append(tearTests,
		fmIntentDef("fm-add-subtract", "exact integer add/subtract never loses precision; unparseable degrades to zero", "add"),
		fmIntentDef("fm-subtract-exact", "exact integer subtract", "subtract"),
		fmIntentDef("fm-ratio", "ratio exact to 4dp only for parseable inputs with positive denominator", "ratio"),
		fmIntentDef("fm-cashflow", "net expense = expense-refund and surplus = income-net, exact; invalid amounts error", "cashflow"),
	)
}
