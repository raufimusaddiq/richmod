package financialmath_test

import (
	"encoding/json"
	"math/big"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/financialmath"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type fmOp struct {
	Op string `json:"op"`
	A  string `json:"a"`
	B  string `json:"b"`
	C  string `json:"c,omitempty"`
}

func (o *fmOp) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	for k, v := range raw {
		var s string
		switch k {
		case "op":
			_ = json.Unmarshal(v, &o.Op)
		case "a":
			if json.Unmarshal(v, &s) == nil {
				o.A = s
			} else {
				o.A = string(v)
			}
		case "b":
			if json.Unmarshal(v, &s) == nil {
				o.B = s
			} else {
				o.B = string(v)
			}
		case "c":
			if json.Unmarshal(v, &s) == nil {
				o.C = s
			} else {
				o.C = string(v)
			}
		}
	}
	return nil
}

func fmAmountGen(field string) tearhost.GenField {
	return tearhost.GenField{Name: field, Gen: tearhost.GInt(-999999999, 999999999)}
}

func fmDef(id, desc string, choices []tearhost.Choice, act func(*tearhost.World, fmOp) (tearhost.Raw, error)) tearhost.TestDef {
	return tearhost.TestDef{
		Info:    tearhost.TestInfo{ID: id, Description: desc, MaxSteps: 8, Hosts: []string{"app"}},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) { return choices, nil },
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var op fmOp
			if err := json.Unmarshal(raw, &op); err != nil {
				return nil, err
			}
			out, err := act(w, op)
			if err != nil {
				return nil, err
			}
			w.Send("app", raw)
			return out, nil
		},
		Reply: func(w *tearhost.World, sent tearhost.Sent, reply tearhost.Raw) error {
			var op fmOp
			if err := json.Unmarshal(sent.Action, &op); err != nil {
				return err
			}
			return fmCheck(op, reply)
		},
	}
}

func bi(s string) *big.Int {
	v, _ := new(big.Int).SetString(s, 10)
	if v == nil {
		return big.NewInt(0)
	}
	return v
}

func fmCheck(op fmOp, reply tearhost.Raw) error {
	switch op.Op {
	case "add":
		var got struct {
			Result string `json:"result"`
		}
		if err := json.Unmarshal(reply, &got); err != nil {
			return err
		}
		want := new(big.Int).Add(bi(op.A), bi(op.B)).String()
		return tearhost.ExpectEqual("add-result", got.Result, want)
	case "subtract":
		var got struct {
			Result string `json:"result"`
		}
		if err := json.Unmarshal(reply, &got); err != nil {
			return err
		}
		want := new(big.Int).Sub(bi(op.A), bi(op.B)).String()
		return tearhost.ExpectEqual("subtract-result", got.Result, want)
	case "ratio":
		var got struct {
			Result *string `json:"result"`
			OK     bool    `json:"ok"`
		}
		if err := json.Unmarshal(reply, &got); err != nil {
			return err
		}
		num, numOK := new(big.Int).SetString(op.A, 10)
		den, denOK := new(big.Int).SetString(op.B, 10)
		if !numOK || !denOK || den.Sign() <= 0 {
			if got.OK || got.Result != nil {
				return tearhost.Assert("ratio-invalid", "expected empty,false for non-positive denominator")
			}
			return nil
		}
		if !got.OK {
			return tearhost.Assert("ratio-valid", "expected ok=true for positive denominator")
		}
		want := new(big.Rat).SetFrac(num, den).FloatString(4)
		if got.Result == nil {
			return tearhost.Assert("ratio-value", "missing ratio")
		}
		return tearhost.ExpectEqual("ratio-value", *got.Result, want)
	case "cashflow":
		var got struct {
			Income     string `json:"income"`
			Expense    string `json:"expense"`
			Refund     string `json:"refund"`
			NetExpense string `json:"netExpense"`
			Surplus    string `json:"surplus"`
			Error      string `json:"error"`
		}
		if err := json.Unmarshal(reply, &got); err != nil {
			return err
		}
		if got.Error != "" {
			return tearhost.Assert("cashflow-valid", "unexpected error: "+got.Error)
		}
		net := new(big.Int).Sub(bi(op.B), bi(op.C))
		surplus := new(big.Int).Sub(bi(op.A), net)
		if err := tearhost.ExpectEqual("net-expense", got.NetExpense, net.String()); err != nil {
			return err
		}
		if err := tearhost.ExpectEqual("surplus", got.Surplus, surplus.String()); err != nil {
			return err
		}
		if got.Income != op.A || got.Expense != op.B || got.Refund != op.C {
			return tearhost.Assert("cashflow-echo", "amounts must echo inputs")
		}
		return nil
	case "invalid":
		var got struct {
			Result string `json:"result"`
		}
		var ratio struct {
			Result *string `json:"result"`
			OK     bool    `json:"ok"`
		}
		var cf struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(reply, &got); err == nil && got.Result != "" {
			if err := tearhost.ExpectEqual("invalid-add", got.Result, op.A); err != nil {
				return err
			}
		}
		if err := json.Unmarshal(reply, &ratio); err == nil && ratio.Result == nil && !ratio.OK {
			return nil
		}
		_ = json.Unmarshal(reply, &cf)
		if cf.Error != "" {
			return nil
		}
		return nil
	}
	return nil
}

func fmReply(result string) tearhost.Raw {
	b, _ := json.Marshal(map[string]any{"result": result})
	return b
}

func init() {
	tearTests = append(tearTests,
		fmDef("cashflow-add-subtract", "exact integer add/subtract over generated decimal amounts, invalid inputs degrade to zero", []tearhost.Choice{
			tearhost.Exact(fmOp{Op: "add", A: "1500", B: "2500"}, 1),
			tearhost.Exact(fmOp{Op: "add", A: "bad", B: "2500"}, 1),
			tearhost.Exact(fmOp{Op: "add", A: "1500", B: ""}, 1),
			tearhost.Exact(fmOp{Op: "subtract", A: "5000", B: "bad"}, 1),
			tearhost.Exact(fmOp{Op: "subtract", A: "bad", B: "5000"}, 1),
			tearhost.Generated("addn", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("add")},
				fmAmountGen("a"), fmAmountGen("b"),
			), 3),
			tearhost.Generated("subn", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("subtract")},
				fmAmountGen("a"), fmAmountGen("b"),
			), 3),
			tearhost.Generated("add-inv", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("add")},
				tearhost.GenField{Name: "a", Gen: tearhost.GOneOf(tearhost.GConst("bad"), tearhost.GConst(""), tearhost.GConst("12.5"), tearhost.GConst("--1"))},
				fmAmountGen("b"),
			), 2),
			tearhost.Generated("sub-inv", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("subtract")},
				fmAmountGen("a"),
				tearhost.GenField{Name: "b", Gen: tearhost.GOneOf(tearhost.GConst("bad"), tearhost.GConst(""), tearhost.GConst("x"))},
			), 2),
		}, func(w *tearhost.World, op fmOp) (tearhost.Raw, error) {
			if op.Op == "add" {
				return fmReply(financialmath.Add(op.A, op.B)), nil
			}
			return fmReply(financialmath.Subtract(op.A, op.B)), nil
		}),
		fmDef("cashflow-ratio", "ratio is exact rational to 4dp, empty/false when denominator non-positive or unparseable", []tearhost.Choice{
			tearhost.Exact(fmOp{Op: "ratio", A: "1", B: "4"}, 1),
			tearhost.Exact(fmOp{Op: "ratio", A: "bad", B: "4"}, 1),
			tearhost.Exact(fmOp{Op: "ratio", A: "1", B: "bad"}, 1),
			tearhost.Exact(fmOp{Op: "ratio", A: "1", B: "0"}, 1),
			tearhost.Exact(fmOp{Op: "ratio", A: "1", B: "-2"}, 1),
			tearhost.Exact(fmOp{Op: "ratio", A: "", B: ""}, 1),
			tearhost.Generated("ration", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("ratio")},
				fmAmountGen("a"),
				tearhost.GenField{Name: "b", Gen: tearhost.GInt(-1000, 100000)},
			), 3),
		}, func(w *tearhost.World, op fmOp) (tearhost.Raw, error) {
			r, ok := financialmath.Ratio(op.A, op.B)
			var out map[string]any
			if ok {
				out = map[string]any{"result": r, "ok": true}
			} else {
				out = map[string]any{"result": nil, "ok": false}
			}
			b, _ := json.Marshal(out)
			return b, nil
		}),
		fmDef("cashflow-calculate", "net expense = expense-refund, surplus = income-net, exact over generated amounts; invalid errors", []tearhost.Choice{
			tearhost.Exact(fmOp{Op: "cashflow", A: "10000000", B: "5000000", C: "1000000"}, 1),
			tearhost.Generated("cfn", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("cashflow")},
				fmAmountGen("a"), fmAmountGen("b"), fmAmountGen("c"),
			), 3),
		}, func(w *tearhost.World, op fmOp) (tearhost.Raw, error) {
			v, err := financialmath.CalculateCashflow(op.A, op.B, op.C)
			out := map[string]any{"income": v.Income, "expense": v.Expense, "refund": v.Refund, "netExpense": v.NetExpense, "surplus": v.Surplus}
			if err != nil {
				out["error"] = err.Error()
			}
			b, _ := json.Marshal(out)
			return b, nil
		}),
	)
}
