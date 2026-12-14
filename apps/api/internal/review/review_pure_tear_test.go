package review

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type rpState struct{}

type rpAction struct {
	Op       string   `json:"op"`
	Decision string   `json:"decision"`
	Reason   string   `json:"reason"`
	Missing  []string `json:"missingFacts"`
	Date     bool     `json:"date"`
	Category bool     `json:"category"`
	Merchant bool     `json:"merchant"`
	Text     string   `json:"text"`
	Limit    int      `json:"limit"`
}

type rpReply struct {
	Op      string   `json:"op"`
	Missing []string `json:"missing,omitempty"`
}

func init() { RegisterTear(rpDef()) }

func rpDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID: "review-rules-gen", Description: "stored decision parsing and confirmation blockers over generated decisions",
			MaxSteps: 6, Hosts: []string{"app"},
		},
		NewState: func() any { return &rpState{} },
		Open:     func(ctx tearhost.Ctx) (any, error) { return &struct{}{}, nil },
		Close:    func(app any) error { return nil },
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			facts := []any{"category", "transaction_at", "merchant", "amount_idr", "account", "transfer_relationship", "wealth_account", "", "CATEGORY", " category ", "category"}
			missingGen := tearhost.GArray(tearhost.GElement(facts...), ptrInt(0), ptrInt(4))
			reasonGen := tearhost.GElement("AMBIGUOUS_CATEGORY", "UNKNOWN_MERCHANT", "", "x")
			decFields := []tearhost.GenField{
				{Name: "reason", Gen: reasonGen},
				{Name: "missingFacts", Gen: missingGen},
			}
			return []tearhost.Choice{
				tearhost.Generated("blockers", tearhost.GObject(append([]tearhost.GenField{
					{Name: "op", Gen: tearhost.GConst("blockers")},
					{Name: "date", Gen: tearhost.GBool()},
					{Name: "category", Gen: tearhost.GBool()},
					{Name: "merchant", Gen: tearhost.GBool()},
				}, decFields...)...), 3),
				tearhost.Generated("parse", tearhost.GObject(append([]tearhost.GenField{
					{Name: "op", Gen: tearhost.GConst("parse")},
				}, decFields...)...), 2),
				tearhost.Generated("clean", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("clean")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement("", "  x  ", "BCA", "VeryLongMerchantNameThatExceedsAnyReasonableLimitForAVendorNameXYZ")},
					tearhost.GenField{Name: "limit", Gen: tearhost.GElement(0, 1, 3, 80, 160, 500)},
				), 2),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act rpAction
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			rep := rpReply{Op: act.Op}
			decision := rpBuildDecision(act.Reason, act.Missing)
			switch act.Op {
			case "blockers":
				rep.Missing = confirmationBlockers([]byte(decision), act.Date, act.Category, act.Merchant)
			case "parse":
				st := proposalFacts([]byte(decision))
				rep.Missing = st.MissingFacts
			case "clean":
				v := act.Text
				got := clean(&v, act.Limit)
				rep.Missing = []string{got}
			}
			b, _ := json.Marshal(rep)
			return b, nil
		},
		Reply: func(w *tearhost.World, sent tearhost.Sent, raw tearhost.Raw) error {
			var act rpAction
			_ = json.Unmarshal(sent.Action, &act)
			var rep rpReply
			_ = json.Unmarshal(raw, &rep)
			decision := rpBuildDecision(act.Reason, act.Missing)
			stored := proposalFacts([]byte(decision))
			switch act.Op {
			case "blockers":
				for _, m := range rep.Missing {
					if m != "transaction_at" && m != "category" && m != "merchant" {
						return tearhost.Assert("blockers-only-residuals", fmt.Sprintf("blocker %q is not a resolvable residual", m))
					}
					supplied := map[string]bool{"transaction_at": act.Date, "category": act.Category, "merchant": act.Merchant}[m]
					if supplied {
						return tearhost.Assert("blockers-only-unsupplied", fmt.Sprintf("blocker %q was supplied", m))
					}
					if !containsStr(stored.MissingFacts, m) {
						return tearhost.Assert("blockers-subset-of-missing", fmt.Sprintf("blocker %q not in stored missingFacts %v", m, stored.MissingFacts))
					}
				}
				for _, f := range stored.MissingFacts {
					supplied, known := map[string]bool{"transaction_at": act.Date, "category": act.Category, "merchant": act.Merchant}[f]
					if known && !supplied && !containsStr(rep.Missing, f) {
						return tearhost.Assert("blockers-complete", fmt.Sprintf("missing blocker %q for %v", f, stored.MissingFacts))
					}
				}
			case "parse":
				if len(rep.Missing) != len(act.Missing) {
					return tearhost.Assert("parse-roundtrips-missing", fmt.Sprintf("generated missingFacts %v round-trip got %v", act.Missing, rep.Missing))
				}
				for i := range act.Missing {
					if rep.Missing[i] != act.Missing[i] {
						return tearhost.Assert("parse-roundtrips-missing", fmt.Sprintf("generated %v got %v", act.Missing, rep.Missing))
					}
				}
				if stored.ReasonCode != act.Reason {
					return tearhost.Assert("parse-roundtrips-reason", fmt.Sprintf("reason %q got %q", act.Reason, stored.ReasonCode))
				}
				empty := proposalFacts(nil)
				if empty.ReasonCode != "" || len(empty.MissingFacts) != 0 || len(empty.AllowedActions) != 0 {
					return tearhost.Assert("empty-decision-no-invention", "nil decision invented facts")
				}
				garbage := proposalFacts([]byte("not json"))
				if len(garbage.MissingFacts) != 0 {
					return tearhost.Assert("empty-decision-no-invention", "garbage decision invented missingFacts")
				}
			case "clean":
				got := ""
				if len(rep.Missing) > 0 {
					got = rep.Missing[0]
				}
				if strings.TrimSpace(got) != got {
					return tearhost.Assert("clean-trims", fmt.Sprintf("clean(%q,%d)=%q has outer space", act.Text, act.Limit, got))
				}
				trimmed := strings.TrimSpace(act.Text)
				if len([]rune(got)) > act.Limit {
					return tearhost.Assert("clean-length-within-limit", fmt.Sprintf("clean(%q,%d)=%q len=%d exceeds limit", act.Text, act.Limit, got, len([]rune(got))))
				}
				if !strings.HasPrefix(trimmed, got) {
					return tearhost.Assert("clean-prefix-of-trimmed", fmt.Sprintf("clean(%q,%d)=%q not prefix of %q", act.Text, act.Limit, got, trimmed))
				}
				if len([]rune(trimmed)) <= act.Limit && got != trimmed {
					return tearhost.Assert("clean-whole-when-fits", fmt.Sprintf("clean(%q,%d)=%q want whole %q", act.Text, act.Limit, got, trimmed))
				}
				if act.Limit == 0 && got != "" {
					return tearhost.Assert("clean-zero-empty", "limit 0 must yield empty")
				}
			}
			return nil
		},
		Check: func(w *tearhost.World) error { return nil },
	}
}

func rpBuildDecision(reason string, missing []string) string {
	if missing == nil {
		missing = []string{}
	}
	b, _ := json.Marshal(map[string]any{"reasonCode": reason, "missingFacts": missing})
	return string(b)
}

func ptrInt(v int) *int { return &v }

func containsStr(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
