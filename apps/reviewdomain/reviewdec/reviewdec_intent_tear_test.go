package reviewdec

import (
	"encoding/json"
	"strings"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type rdOp struct {
	Op          string `json:"op"`
	Reason      string `json:"reason"`
	HasPrimary  bool   `json:"hasPrimary"`
	Conflicting bool   `json:"conflicting"`
	BelowFloor  bool   `json:"belowFloor"`
	ArithCheck  bool   `json:"arithCheck"`
	ArithOK     bool   `json:"arithOK"`
	Mutate      bool   `json:"mutate"`
	Variant     int64  `json:"variant"`
	Why         string `json:"why"`
	ReasonCode  string `json:"reasonCode"`
}

func init() {
	RegisterTear(
		rdPresetDef(),
		rdPolicyDef(),
		rdValidateDef(),
		rdWhyDef(),
	)
}

func rdValidateDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{ID: "reviewdec-validate", Description: "incomplete decisions refused, complete decisions encode", MaxSteps: 6, Hosts: []string{"app"}},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{tearhost.Generated("validate", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("validate")},
				tearhost.GenField{Name: "variant", Gen: tearhost.GInt(0, 5)},
			), 5)}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var o rdOp
			if err := json.Unmarshal(raw, &o); err != nil {
				return nil, err
			}
			var d Decision
			switch o.Variant {
			case 1:
				d = Decision{AllowedActions: []string{"IGNORE"}}
			case 2:
				d = Decision{ReasonCode: "AMBIGUOUS_CATEGORY"}
			case 3:
				d = Decision{ReasonCode: "AMBIGUOUS_CATEGORY", AllowedActions: []string{}}
			case 4:
				d = Decision{ReasonCode: "AMBIGUOUS_CATEGORY", AllowedActions: []string{"IGNORE"}}
			default:
				d = Decision{}
			}
			verr := d.Validate()
			bb, jerr := d.JSON()
			out, _ := json.Marshal(map[string]any{"variant": o.Variant, "validateErr": errStr(verr), "jsonErr": errStr(jerr), "encoded": string(bb)})
			w.Send("app", raw)
			return out, nil
		},
		Reply: func(w *tearhost.World, sent tearhost.Sent, reply tearhost.Raw) error {
			var o rdOp
			_ = json.Unmarshal(sent.Action, &o)
			var got struct {
				Variant     int64  `json:"variant"`
				ValidateErr string `json:"validateErr"`
				JSONErr     string `json:"jsonErr"`
			}
			if err := json.Unmarshal(reply, &got); err != nil {
				return err
			}
			complete := o.Variant == 4
			if complete {
				if got.ValidateErr != "" || got.JSONErr != "" {
					return tearhost.Assert("validate-accepts-complete", "complete decision refused")
				}
				return nil
			}
			if got.ValidateErr == "" || got.JSONErr == "" {
				return tearhost.Assert("validate-refuses-incomplete", "variant accepted")
			}
			switch o.Variant {
			case 0, 1:
				if !strings.Contains(got.ValidateErr, "reasonCode") {
					return tearhost.Assert("validate-refuses-empty-reason", got.ValidateErr)
				}
			case 2, 3:
				if !strings.Contains(got.ValidateErr, "allowedActions") {
					return tearhost.Assert("validate-refuses-empty-actions", got.ValidateErr)
				}
			}
			return nil
		},
	}
}

func rdWhyDef() tearhost.TestDef {
	translations := map[string]string{
		"the bounded category decision did not reach a confident, well-separated choice":                              "Kategori belum cukup yakin untuk dipilih otomatis.",
		"no supported merchant-to-category mapping or decisive category ruling was available":                         "Belum ada kategori tersimpan untuk merchant ini.",
		"own-account versus expense is a human policy choice the evidence cannot decide":                              "Bukti tidak bisa membedakan transfer ke rekening sendiri dan pengeluaran.",
		"the email did not clearly support an ordinary spending classification":                                       "Email tidak jelas menunjukkan pengeluaran biasa.",
		"the screenshot does not show an amount":                                                                      "Nominal tidak terlihat di screenshot.",
		"evidence cannot separate income from an own-account or household transfer on a screenshot row":               "Screenshot tidak bisa membedakan penghasilan dan transfer sendiri.",
		"the image and the bounded plane named different categories":                                                  "Gambar dan penilaian kategori menunjuk kategori berbeda.",
		"the household disputes a previous screenshot link; explicit human button confirmation is required":           "Tautan screenshot sebelumnya dibantah, jadi perlu konfirmasi lewat tombol.",
		"the provider email points to a different funding account than the canonical account already selected":        "Email menunjuk rekening sumber yang berbeda dari yang sudah dipilih.",
		"pay date is absent and the first salary source requires household classification":                            "Tanggal pembayaran tidak ada dan jenis gaji pertama perlu dipilih.",
		"a salary for this payroll period is already recorded with different facts":                                   "Gaji untuk periode ini sudah tercatat dengan angka berbeda.",
		"the payslip was not read confidently enough to record automatically":                                         "Slip gaji belum terbaca cukup yakin untuk dicatat otomatis.",
		"the payslip's gross pay, allowances and deductions do not add up to net pay":                                 "Gaji kotor, tunjangan, dan potongan di slip tidak cocok dengan gaji bersih.",
		"the payslip's layout cannot be checked arithmetically and its net pay differs from the last recorded salary": "Susunan slip tidak bisa dicek otomatis dan gaji bersihnya berbeda dari gaji terakhir.",
		"the payslip needs confirmation before it is recorded as salary":                                              "Slip gaji perlu dikonfirmasi sebelum dicatat sebagai gaji.",
	}
	return tearhost.TestDef{
		Info: tearhost.TestInfo{ID: "reviewdec-why", Description: "WhyLine returns Indonesian for every translated why, kind fallback, empty unknown", MaxSteps: 8, Hosts: []string{"app"}},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			whys := make([]any, 0, len(translations)+3)
			for k := range translations {
				whys = append(whys, k)
			}
			whys = append(whys, "", "totally unknown why", "the payslip needs confirmation before it is recorded as salary")
			rcs := []any{"", "AMBIGUOUS_CATEGORY", "CYCLE_RESIDUAL_ALLOCATION", "NOPE"}
			return []tearhost.Choice{tearhost.Generated("why", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("why")},
				tearhost.GenField{Name: "why", Gen: tearhost.GElement(whys...)},
				tearhost.GenField{Name: "reasonCode", Gen: tearhost.GElement(rcs...)},
			), 5)}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var o rdOp
			if err := json.Unmarshal(raw, &o); err != nil {
				return nil, err
			}
			line := WhyLine(Decision{WhyNotAuto: o.Why, ReasonCode: o.ReasonCode})
			out, _ := json.Marshal(map[string]any{"line": line, "why": o.Why, "reasonCode": o.ReasonCode})
			w.Send("app", raw)
			return out, nil
		},
		Reply: func(w *tearhost.World, sent tearhost.Sent, reply tearhost.Raw) error {
			var o rdOp
			_ = json.Unmarshal(sent.Action, &o)
			var got struct {
				Line string `json:"line"`
			}
			if err := json.Unmarshal(reply, &got); err != nil {
				return err
			}
			if want, ok := translations[o.Why]; ok {
				if got.Line != want {
					return tearhost.Assert("whyline-translated-exact", got.Line+" want "+want)
				}
				return nil
			}
			d, ok := Preset(o.ReasonCode, "t", "s")
			want := ""
			if ok {
				if l := WhyLine(d); l != "" {
					want = l
				}
			}
			if got.Line != want {
				return tearhost.Assert("whyline-kind-fallback-or-empty", got.Line+" want "+want+" rc="+o.ReasonCode)
			}
			return nil
		},
	}
}

func rdPresetDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{ID: "reviewdec-preset", Description: "every active reason yields a complete validating preset; unknown/incomplete refused", MaxSteps: 8, Hosts: []string{"app"}},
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
				out["subjectType"] = decision.Subject.Type
				out["subjectID"] = decision.Subject.ID
				out["evidenceRefs"] = decision.EvidenceRefs
				out["whyd"] = WhyLine(decision)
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
				OK           bool           `json:"ok"`
				JSONErr      string         `json:"jsonErr"`
				Encoded      string         `json:"encoded"`
				Actions      []string       `json:"actions"`
				Missing      []string       `json:"missing"`
				Class        string         `json:"class"`
				Mode         string         `json:"mode"`
				Why          string         `json:"why"`
				KnownNil     map[string]any `json:"knownNil"`
				Source       string         `json:"source"`
				Version      int            `json:"version"`
				Choices      []Choice       `json:"choices"`
				SubjectType  string         `json:"subjectType"`
				SubjectID    string         `json:"subjectID"`
				EvidenceRefs []EvidenceRef  `json:"evidenceRefs"`
				WhyD         string         `json:"whyd"`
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
			if got.SubjectType != "transaction" || got.SubjectID != "subj-1" {
				return tearhost.Assert("preset-subject-copied", o.Reason)
			}
			if len(got.EvidenceRefs) != 1 || got.EvidenceRefs[0].Kind != "transaction" || got.EvidenceRefs[0].ID != "subj-1" {
				return tearhost.Assert("preset-evidence-ref-is-subject", o.Reason)
			}
			if o.Reason == "MISSING_TRANSACTION_DATE" || o.Reason == "TRANSACTION_FACTS_MISSING" {
				if len(got.Choices) == 0 {
					return tearhost.Assert("preset-choices-copied", o.Reason)
				}
				for _, c := range got.Choices {
					if c.Key == "" || c.Label == "" {
						return tearhost.Assert("preset-choices-copied", o.Reason)
					}
				}
			}
			if got.WhyD == "" {
				return tearhost.Assert("preset-whyline-indonesian", o.Reason)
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
				d2, _ := Preset(o.Reason, "transaction", "subj-1")
				if len(d2.Choices) > 0 {
					d2.Choices[0].Key = "X_MUTATED"
					d3, _ := Preset(o.Reason, "transaction", "subj-1")
					if len(d3.Choices) > 0 && d3.Choices[0].Key == "X_MUTATED" {
						return tearhost.Assert("preset-choices-cloned", o.Reason)
					}
				}
			}
			return nil
		},
	}
}

func rdPolicyDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{ID: "reviewdec-payslip-policy", Description: "payslip policy branches on primary/conflict/arithmetic; idempotent; input unmutated", MaxSteps: 10, Hosts: []string{"app"}},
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
				"whyLine":      WhyLine(got),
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
						if got.WhyLine == "" || !strings.Contains(got.WhyLine, "Gaji untuk periode ini") {
							return tearhost.Assert("policy-conflict-whyline", got.WhyLine)
						}
					} else {
						if !contains(got.Actions, "HOUSEHOLD_POLICY") {
							return tearhost.Assert("policy-primary-offers-household", strings.Join(got.Actions, ","))
						}
						if !heldMarkerOK(o, got.Why) {
							return tearhost.Assert("policy-held-reason-priority", got.Why)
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

func heldMarkerOK(o rdOp, why string) bool {
	switch {
	case o.BelowFloor:
		return strings.Contains(why, "not read confidently")
	case !o.ArithCheck:
		return strings.Contains(why, "cannot be checked arithmetically")
	case !o.ArithOK:
		return strings.Contains(why, "do not add up")
	}
	return strings.Contains(why, "needs confirmation")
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
