package plainlabel

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func init() {
	RegisterTear(plainlabelDef())
}

var upperCodeTok = regexp.MustCompile(`^[A-Z][A-Z0-9_]{2,}$`)

type plState struct {
	Seen int `json:"seen"`
}

type plAction struct {
	Op    string `json:"op"`
	Code  string `json:"code"`
	Code2 string `json:"code2"`
}

type plReply struct {
	Op     string   `json:"op"`
	Code   string   `json:"code"`
	Out    any      `json:"out,omitempty"`
	Label  string   `json:"label,omitempty"`
	Found  bool     `json:"found"`
	Leaves []string `json:"leaves,omitempty"`
	Idem   bool     `json:"idem"`
}

var plCodes = []any{
	"SALARY_CYCLE", "EXPENSE", "TRANSFER_CLASSIFICATION", "WEALTH_OBSERVATION_CONFIRMATION",
	"NEEDS_REVIEW", "CONFIRMED", "SOME_NEW_REASON", "BRAND_NEW_CODE_X", "FOO", "IDR",
	"25000", "abc", "", "AB", "lower_case",
}

type plTyped struct {
	Kind    string `json:"kind"`
	Purpose string `json:"purpose"`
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
			Description: "internal codes never reach the user as codes; plain values pass through; typed structs rewritten",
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
					"typed":  []plTyped{{Kind: a.Code, Purpose: a.Code2}, {Kind: "SOME_NEW_REASON", Purpose: "ASSET_PURCHASE"}},
					"amount": "25000",
				})
				reply.Out = out
				plLeaves(out, &reply.Leaves)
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
			isCode := func(s string) bool {
				return len(s) >= 3 && upperCodeTok.MatchString(s)
			}
			switch a.Op {
			case "fact":
				for _, leaf := range r.Leaves {
					for _, tok := range strings.FieldsFunc(leaf, func(r rune) bool { return r == ' ' || r == ',' || r == '.' }) {
						if !isCode(tok) {
							continue
						}
						_, known := labels[tok]
						if known || strings.Contains(tok, "_") {
							return tearhost.Assert("known-code-never-leaks", "code-shaped token survived Facts: "+tok+" from "+a.Code)
						}
					}
				}
				out, _ := r.Out.(map[string]any)
				if out == nil || out["amount"] != "25000" {
					return tearhost.Assert("plain-value-passthrough", "amount changed by Facts")
				}
				if !r.Idem {
					return tearhost.Assert("facts-idempotent", "Facts(Facts(x)) != Facts(x)")
				}
			case "value":
				s, _ := r.Out.(string)
				if isCode(a.Code) {
					if _, known := labels[a.Code]; !known && !strings.Contains(a.Code, "_") && s != a.Code {
						return tearhost.Mismatch("single-word-unknown-passthrough", a.Code, s)
					}
					if _, known := labels[a.Code]; known && isCode(s) {
						return tearhost.Assert("value-rewrites-code", "known code survived Value: "+s)
					}
					if strings.Contains(a.Code, "_") && isCode(s) {
						return tearhost.Assert("value-rewrites-code", "underscored code survived Value: "+s)
					}
					if strings.Contains(a.Code, "_") && s != strings.ToLower(strings.ReplaceAll(a.Code, "_", " ")) {
						if _, known := labels[a.Code]; !known {
							return tearhost.Mismatch("value-humanizes-unknown", strings.ToLower(strings.ReplaceAll(a.Code, "_", " ")), s)
						}
					}
				} else if s != a.Code {
					return tearhost.Mismatch("plain-value-passthrough", a.Code, s)
				}
			case "label":
				if r.Found {
					for _, tok := range strings.FieldsFunc(r.Label, func(c rune) bool { return c == ' ' }) {
						if isCode(tok) {
							return tearhost.Assert("label-is-plain", "label still code-shaped: "+r.Label)
						}
					}
					if r.Label == "" {
						return tearhost.Assert("label-found-nonempty", "Label found but empty for "+a.Code)
					}
				}
				if !isCode(a.Code) && r.Found && len(a.Code) < 3 {
					return tearhost.Assert("label-short-codes", "short code reported found")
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
