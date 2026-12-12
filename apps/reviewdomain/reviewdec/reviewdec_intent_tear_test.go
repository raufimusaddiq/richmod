package reviewdec

import (
	"encoding/json"
	"strings"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type rdOp struct {
	Op       string `json:"op"`
	Reason   string `json:"reason"`
	HasPrimary bool `json:"hasPrimary"`
	Conflicting bool `json:"conflicting"`
	BelowFloor  bool `json:"belowFloor"`
	ArithCheck  bool `json:"arithCheck"`
	ArithOK     bool `json:"arithOK"`
	Mutate   bool   `json:"mutate"`
}

func init() {
	RegisterTear(
		rdPresetDef(),
		rdPolicyDef(),
	)
}

func rdPresetDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:    tearhost.TestInfo{ID: "reviewdec-preset", Description: "every active reason yields a complete validating preset; unknown/incomplete refused", MaxSteps: 8, Hosts: []string{"app"}},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			reasons := ActiveReasons()
			vals := make([]any, len(reasons))
			for i, r := range reasons {
				vals[i] = r
			}
			return []tearhost.Choice{tearhost.Generated("preset", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("preset")},
				tearhost.GenField{Name: "reason", Gen: tearhost.GFrequency(
					tearhost.GenWeighted{Weight: 4, Gen: tearhost.GElement(vals...)},
					tearhost.GenWeighted{Weight: 1, Gen: tearhost.GElement("", "UNKNOWN_REASON", "MISSING_AMOUNT")},
				)},
				tearhost.GenField{Name: "mutate", Gen: tearhost.GBool()},
			), 5)}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var o rdOp
			if err := json.Unmarshal(raw, &o); err != nil {
				return nil, err
			}
			decision, ok := Preset(o.Reason, "transaction", "subj-1")
			out := map[string]any{"ok": ok, "reason": o.Reason, "mutate": o.Mutate}
			if ok {
				bb, jerr := decision.JSON()
				out["jsonErr"] = errStr(jerr)
				out["encoded"] = string(bb)
				out["actions"] = decision.AllowedActions
				out["missing"] = decision.MissingFacts
				out["class"] = decision.DecisionClass
				out["mode"] = decision.InteractionMode
				out["why"] = decision.WhyNotAuto
				out["whyd"] = WhyLine(decision)
				out["knownNil"] = decision.KnownFacts
				out["source"] = decision.DecisionSource
				out["version"] = decision.Version
				out["choices"] = decision.Choices
				if o.Mutate && len(decision.AllowedActions) > 0 {
					decision.AllowedActions[0] = "X_MUTATED"
				}
			}
			bb, _ := json.Marshal(out)
			w.Send("app", raw)
			return bb, nil
		},
		Reply: func(w *tearhost.World, sent tearhost.Sent, reply tearhost.Raw) error {
			var o rdOp
			_ = json.Unmarshal(sent.Action, &o)
			active := map[string]bool{}
			for _, r := range ActiveReasons() {
				active[r] = true
			}
			var got struct {
				OK       bool             `json:"ok"`
				JSONErr  string           `json:"jsonErr"`
				Encoded  string           `json:"encoded"`
				Actions  []string         `json:"actions"`
				Missing  []string         `json:"missing"`
				Class    string           `json:"class"`
				Mode     string           `json:"mode"`
				Why      string           `json:"why"`
				KnownNil map[string]any   `json:"knownNil"`
				Source   string           `json:"source"`
				Version  int              `json:"version"`
				Choices  []Choice         `json:"choices"`
			}
			if err := json.Unmarshal(reply, &got); err != nil {
				return err
			}
			if !active[o.Reason] {
				if got.OK {
					return tearhost.Assert("preset-refuses-unknown-or-inactive", o.Reason)
				}
				return nil
			}
			if !got.OK {
				return tearhost.Assert("preset-exists-for-active", o.Reason)
			}
			if got.JSONErr != "" {
				return tearhost.Assert("preset-encodes", got.JSONErr)
			}
			if got.Class == "" || got.Mode == "" || got.Why == "" || len(got.Actions) == 0 {
				return tearhost.Assert("preset-complete", o.Reason)
			}
			if got.Version != Version || got.Source != SourceDeterministic {
				return tearhost.Assert("preset-metadata", o.Reason)
			}
			if o.Reason == "UNKNOWN_MERCHANT" {
				if v, present := got.KnownNil["merchant"]; !present || v != nil {
					return tearhost.Assert("preset-known-nil-merchant", o.Reason)
				}
			}
			if o.Mutate {
				again, _ := Preset(o.Reason, "transaction", "subj-1")
				if len(again.AllowedActions) > 0 && again.AllowedActions[0] == "X_MUTATED" {
					return tearhost.Assert("preset-lookup-clones", o.Reason)
				}
				inbox := InboxActions(o.Reason)
				if len(inbox) > 0 {
					inbox[0] = "X_MUTATED"
					if InboxActions(o.Reason)[0] == "X_MUTATED" {
						return tearhost.Assert("inbox-lookup-clones", o.Reason)
					}
				}
			}
			return nil
		},
	}
}

func rdPolicyDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:    tearhost.TestInfo{ID: "reviewdec-payslip-policy", Description: "payslip policy branches on primary/conflict/arithmetic; idempotent; input unmutated", MaxSteps: 10, Hosts: []string{"app"}},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{tearhost.Generated("policy", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("policy")},
				tearhost.GenField{Name: "reason", Gen: tearhost.GElement("MISSING_PAY_DATE", "PAYSLIP_CONFIRMATION", "AMBIGUOUS_CATEGORY")},
				tearhost.GenField{Name: "hasPrimary", Gen: tearhost.GBool()},
				tearhost.GenField{Name: "conflicting", Gen: tearhost.GFrequency(tearhost.GenWeighted{Weight: 3, Gen: tearhost.GConst(false)}, tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst(true)})},
				tearhost.GenField{Name: "belowFloor", Gen: tearhost.GBool()},
				tearhost.GenField{Name: "arithCheck", Gen: tearhost.GBool()},
				tearhost.GenField{Name: "arithOK", Gen: tearhost.GBool()},
				tearhost.GenField{Name: "mutate", Gen: tearhost.GBool()},
			), 5)}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var o rdOp
			if err := json.Unmarshal(raw, &o); err != nil {
				return nil, err
			}
			base, _ := Preset(o.Reason, "proposal", "id")
			in := base
			prov := map[string]any{}
			if o.Conflicting {
				prov["conflictingSalaryEvent"] = true
			}
			if o.BelowFloor {
				prov["extractionBelowAutoConfirmFloor"] = true
			}
			if !o.ArithCheck {
				prov["arithmeticCheckable"] = false
			}
			if !o.ArithOK {
				prov["arithmeticOK"] = false
			}
			in.Provenance = prov
			beforeActions := append([]string(nil), in.AllowedActions...)
			beforeMissing := append([]string(nil), in.MissingFacts...)
			got := PayslipPolicy(in, o.Reason, o.HasPrimary)
			again := PayslipPolicy(got, o.Reason, o.HasPrimary)
			out := map[string]any{
				"reason": o.Reason, "hasPrimary": o.HasPrimary, "conflicting": o.Conflicting,
				"belowFloor": o.BelowFloor, "arithCheck": o.ArithCheck, "arithOK": o.ArithOK,
				"actions": got.AllowedActions, "missing": got.MissingFacts, "class": got.DecisionClass, "mode": got.InteractionMode, "why": got.WhyNotAuto,
				"againActions": again.AllowedActions, "againMissing": again.MissingFacts,
				"inputMutated": !equalStrings(in.AllowedActions, beforeActions) || !equalStrings(in.MissingFacts, beforeMissing),
				"whyLine": WhyLine(got),
			}
			bb, _ := json.Marshal(out)
			w.Send("app", raw)
			return bb, nil
		},
		Reply: func(w *tearhost.World, sent tearhost.Sent, reply tearhost.Raw) error {
			var o rdOp
			_ = json.Unmarshal(sent.Action, &o)
			var got struct {
				Actions      []string `json:"actions"`
				Missing      []string `json:"missing"`
				Class        string   `json:"class"`
				Mode         string   `json:"mode"`
				Why          string   `json:"why"`
				AgainActions []string `json:"againActions"`
				AgainMissing []string `json:"againMissing"`
				InputMutated bool     `json:"inputMutated"`
				WhyLine      string   `json:"whyLine"`
			}
			if err := json.Unmarshal(reply, &got); err != nil {
				return err
			}
			if got.InputMutated {
				return tearhost.Assert("policy-input-unmutated", o.Reason)
			}
			if !equalStrings(got.AgainActions, got.Actions) || !equalStrings(got.AgainMissing, got.Missing) {
				return tearhost.Assert("policy-idempotent", o.Reason)
			}
			switch o.Reason {
			case "MISSING_PAY_DATE":
				if !o.HasPrimary {
					if !contains(got.Actions, "PRIMARY_SALARY") || !contains(got.Actions, "ORDINARY_INCOME") || !contains(got.Missing, "salary_classification") || got.Class != ClassHumanPolicyChoice || got.Mode != ModePolicyChoice {
						return tearhost.Assert("policy-first-salary-offers-classification", strings.Join(got.Actions, ","))
					}
				} else {
					if contains(got.Missing, "salary_classification") || contains(got.Actions, "PRIMARY_SALARY") || got.Class != ClassEvidenceGap {
						return tearhost.Assert("policy-known-primary-date-only", strings.Join(got.Actions, ","))
					}
				}
			case "PAYSLIP_CONFIRMATION":
				if o.HasPrimary {
					if o.Conflicting {
						if contains(got.Actions, "HOUSEHOLD_POLICY") || !contains(got.Actions, "ORDINARY_INCOME") {
							return tearhost.Assert("policy-conflict-no-salary-offer", strings.Join(got.Actions, ","))
						}
						if !strings.Contains(got.Why, "different facts") {
							return tearhost.Assert("policy-conflict-reason", got.Why)
						}
					} else {
						if !contains(got.Actions, "HOUSEHOLD_POLICY") {
							return tearhost.Assert("policy-primary-offers-household", strings.Join(got.Actions, ","))
						}
						wantWhy := heldWant(o)
						if got.Why != wantWhy {
							return tearhost.Assert("policy-held-reason-priority", got.Why+" want "+wantWhy)
						}
						if got.WhyLine == "" {
							return tearhost.Assert("policy-whyline-translated", got.Why)
						}
					}
				} else {
					base, _ := Preset("PAYSLIP_CONFIRMATION", "proposal", "id")
					if !equalStrings(got.Actions, base.AllowedActions) {
						return tearhost.Assert("policy-first-salary-unchanged", strings.Join(got.Actions, ","))
					}
				}
			}
			return nil
		},
	}
}

func heldWant(o rdOp) string {
	switch {
	case o.Conflicting:
		return "a salary for this payroll period is already recorded with different facts"
	case o.BelowFloor:
		return "the payslip was not read confidently enough to record automatically"
	case !o.ArithCheck:
		return "the payslip's layout cannot be checked arithmetically and its net pay differs from the last recorded salary"
	case !o.ArithOK:
		return "the payslip's gross pay, allowances and deductions do not add up to net pay"
	}
	return "the payslip needs confirmation before it is recorded as salary"
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func errStr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
