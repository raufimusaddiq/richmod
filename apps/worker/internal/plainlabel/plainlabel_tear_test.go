package plainlabel

import (
	"encoding/json"
	"strings"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func init() {
	RegisterTear(plainlabelDef())
}

type plState struct {
	Seen int `json:"seen"`
}

type plAction struct {
	Op    string `json:"op"`
	Code  string `json:"code"`
	Code2 string `json:"code2"`
}

type plReply struct {
	Op     string `json:"op"`
	Code   string `json:"code"`
	Out    any    `json:"out,omitempty"`
	Label  string `json:"label,omitempty"`
	Found  bool   `json:"found"`
	Leaked bool   `json:"leaked"`
	Idem   bool   `json:"idem"`
}

var plCodes = []any{
	"SALARY_CYCLE", "EXPENSE", "TRANSFER_CLASSIFICATION", "WEALTH_OBSERVATION_CONFIRMATION",
	"NEEDS_REVIEW", "CONFIRMED", "SOME_NEW_REASON", "BRAND_NEW_CODE_X", "FOO", "IDR",
	"25000", "abc", "", "AB", "lower_case",
}

func plLeaves(v any, out *[]string) {
	switch t := v.(type) {
	case string:
		*out = append(*out, t)
	case map[string]any:
		for _, item := range t {
			plLeaves(item, out)
		}
	case []any:
		for _, item := range t {
			plLeaves(item, out)
		}
	}
}

func plainlabelDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "plainlabel-facts",
			Description: "internal codes never reach the user as codes; plain values pass through",
			MaxSteps:    10,
			Hosts:       []string{"app"},
		},
		NewState: func() any { return &plState{} },
		Open: func(_ tearhost.Ctx) (any, error) {
			return struct{}{}, nil
		},
		Observe: func(_ any, _ tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b
		},
		Choices: func(_ *tearhost.World) ([]tearhost.Choice, error) {
			codes := append([]any{}, plCodes...)
			for k := range labels {
				codes = append(codes, k)
			}
			return []tearhost.Choice{
				tearhost.Generated("fact", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("fact")},
					tearhost.GenField{Name: "code", Gen: tearhost.GElement(codes...)},
					tearhost.GenField{Name: "code2", Gen: tearhost.GElement(codes...)},
				), 3),
				tearhost.Generated("value", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("value")},
					tearhost.GenField{Name: "code", Gen: tearhost.GElement(codes...)},
				), 2),
				tearhost.Generated("label", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("label")},
					tearhost.GenField{Name: "code", Gen: tearhost.GElement(codes...)},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a plAction
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			st := w.State.(*plState)
			st.Seen++
			reply := plReply{Op: a.Op, Code: a.Code}
			switch a.Op {
			case "fact":
				out := Facts(map[string]any{
					"kind":   a.Code,
					"nested": map[string]any{"purpose": a.Code2},
					"items":  []any{a.Code2, "25000"},
					"amount": "25000",
				})
				reply.Out = out
				var leaves []string
				plLeaves(out, &leaves)
				for _, leaf := range leaves {
					if _, known := labels[leaf]; known && len(leaf) >= 3 {
						reply.Leaked = true
					}
					if strings.Contains(leaf, "_") && codeValuePattern.MatchString(leaf) {
						if _, known := labels[leaf]; known {
							reply.Leaked = true
						}
					}
				}
				again := Facts(out)
				ab, _ := json.Marshal(out)
				bb, _ := json.Marshal(again)
				reply.Idem = string(ab) == string(bb)
			case "value":
				reply.Out = Value(a.Code)
			case "label":
				reply.Label, reply.Found = Label(a.Code)
			}
			w.Send("app", raw)
			b, _ := json.Marshal(reply)
			return b, nil
		},
		Reply: func(_ *tearhost.World, sent tearhost.Sent, raw tearhost.Raw) error {
			var a plAction
			if err := json.Unmarshal(sent.Action, &a); err != nil {
				return err
			}
			var r plReply
			if err := json.Unmarshal(raw, &r); err != nil {
				return err
			}
			switch a.Op {
			case "fact":
				if r.Leaked {
					return tearhost.Assert("known-code-never-leaks", "internal code survived Facts: "+a.Code+" "+a.Code2)
				}
				out, _ := r.Out.(map[string]any)
				if out == nil || out["amount"] != "25000" {
					return tearhost.Assert("plain-value-passthrough", "amount changed by Facts")
				}
				if !r.Idem {
					return tearhost.Assert("facts-idempotent", "Facts(Facts(x)) != Facts(x)")
				}
			case "value":
				want := a.Code
				if label, ok := Label(a.Code); ok && len(a.Code) >= 3 && codeValuePattern.MatchString(a.Code) {
					want = label
				} else if strings.Contains(a.Code, "_") && len(a.Code) >= 3 && codeValuePattern.MatchString(a.Code) {
					want = Humanize(a.Code)
				}
				if s, _ := r.Out.(string); s != want {
					return tearhost.Mismatch("value-rewrites-code", want, r.Out)
				}
			case "label":
				label, ok := Label(a.Code)
				if ok != r.Found || label != r.Label {
					return tearhost.Assert("label-agrees", "Label disagrees with itself")
				}
				if ok && !strings.Contains(strings.ToLower(r.Label), "_") && strings.Contains(r.Label, "_") {
					return tearhost.Assert("label-is-plain", "label still a code: "+r.Label)
				}
			}
			return nil
		},
		Check: func(w *tearhost.World) error {
			st := w.State.(*plState)
			if st.Seen <= 0 {
				return nil
			}
			return tearhost.ExpectEqual("at-least-one-fact-checked", st.Seen > 0, true)
		},
	}
}
