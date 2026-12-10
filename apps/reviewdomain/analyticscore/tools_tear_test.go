package analyticscore

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func toolFixture() *Session {
	f := Facts{Version: "cycle-review-v1", Period: reviewPeriod{Start: "2026-08-01", State: "CLOSED"}, Cashflow: reviewCashflow{Expense: "1400000", GrossExpense: "1400000"},
		Categories: []reviewCategory{{reviewChange: reviewChange{reviewValue: reviewValue{ID: "canonical-category", Name: "Dining", Amount: "1400000"}, Median: valuePointer("1350000")},
			Merchants:    []reviewChange{{reviewValue: reviewValue{ID: "canonical-merchant", Name: "Fixture cafe", Amount: "1400000"}}},
			Transactions: []reviewTransaction{{ID: "canonical-transaction", Amount: "1400000", Type: "EXPENSE", Merchant: "Fixture cafe"}}}},
		Members: []reviewMember{{reviewValue: reviewValue{ID: "canonical-user", Name: "Member", Amount: "1400000"}}}, Destinations: []reviewValue{{ID: "canonical-account", Name: "Savings", Amount: "100"}},
		Wealth: reviewWealth{Current: &reviewSnapshot{ID: "canonical-snapshot", NetWorth: "1000000", accounts: []string{"canonical-account"}}}}
	s := NewSession(nil, "authorized-household", time.Now(), "")
	s.facts[""] = f
	s.facts[f.Period.Start] = f
	return s
}

func init() {
	tearTests = append(tearTests,
		acDef("ac-tools-args", "analytical args strict and read-only; every tool accepts its declared shape",
			[]tearhost.Choice{
				exactCase("args", map[string]any{"case": "write-tool", "a": "record_transaction", "b": `{"cycle_start":null}`}),
				exactCase("args", map[string]any{"case": "missing", "a": "get_cycle_overview", "b": `{}`}),
				exactCase("args", map[string]any{"case": "unknown-field", "a": "get_cycle_overview", "b": `{"cycle_start":null,"household_id":"other"}`}),
				exactCase("args", map[string]any{"case": "catref-wrong-tool", "a": "get_cycle_overview", "b": `{"cycle_start":null,"category_ref":null}`}),
				exactCase("args", map[string]any{"case": "bad-date", "a": "get_cycle_overview", "b": `{"cycle_start":"2026-02-30"}`}),
				exactCase("args", map[string]any{"case": "trailing", "a": "get_cycle_overview", "b": `{"cycle_start":null}{}`}),
				exactCase("args", map[string]any{"case": "null-catref", "a": "get_supporting_transactions", "b": `{"cycle_start":null,"category_ref":null}`}),
				exactCase("args", map[string]any{"case": "empty-catref", "a": "get_category_drivers", "b": `{"cycle_start":null,"category_ref":""}`}),
				exactCase("args", map[string]any{"case": "each-tool"}),
				exactCase("session", map[string]any{"case": "dependent"}),
				exactCase("session", map[string]any{"case": "privacy"}),
				exactCase("session", map[string]any{"case": "unissued"}),
				exactCase("session", map[string]any{"case": "cross-session"}),
				exactCase("session", map[string]any{"case": "canonical-ref"}),
				exactCase("quality", map[string]any{"case": "wealth-set-changed"}),
				exactCase("quality", map[string]any{"case": "missing-snapshot"}),
				exactCase("quality", map[string]any{"case": "before-cycle"}),
				exactCase("quality", map[string]any{"case": "missing-previous"}),
				exactCase("quality", map[string]any{"case": "processing"}),
				exactCase("quality", map[string]any{"case": "missing-anchor"}),
				exactCase("native", map[string]any{"case": "zero-prefix"}),
				exactCase("history-leak", map[string]any{"case": "leak"}),
				exactCase("unissued-sentinel", map[string]any{"case": "sentinel"}),
				genOp("argsgen", "args", tearhost.GenField{Name: "a", Gen: tearhost.GElement("get_cycle_overview", "get_category_drivers", "bogus_tool")}, tearhost.GenField{Name: "b", Gen: tearhost.GString("ascii_printable")}),
			}, func(op fmTearOp) (tearhost.Raw, error) {
				switch op.Op {
				case "args":
					if op.Case == "each-tool" {
						ok := true
						for _, tool := range Tools() {
							raw := `{"cycle_start":null}`
							if _, has := tool.Parameters["properties"].(map[string]any)["category_ref"]; has {
								raw = `{"cycle_start":null,"category_ref":"category.1"}`
							}
							if _, err := DecodeArgs(tool.Name, json.RawMessage(raw)); err != nil {
								ok = false
							}
							if tool.Parameters["additionalProperties"] != false {
								ok = false
							}
						}
						return marshalOp(map[string]any{"ok": ok}), nil
					}
					_, err := DecodeArgs(op.A, json.RawMessage(op.B))
					return marshalOp(map[string]any{"rejected": err != nil, "err": errStr(err)}), nil
				case "session":
					return sessionRun(op)
				case "quality":
					kind, scope, impact, action := qualityCase(op.Case)
					s := toolFixture()
					f := s.facts[""]
					f.block(kind, 1, nil, action)
					s.facts[""] = f
					result, err := s.Read(context.Background(), "get_cycle_data_quality", json.RawMessage(`{"cycle_start":null}`))
					if err != nil {
						return marshalOp(map[string]any{"err": err.Error()}), nil
					}
					raw, _ := json.Marshal(result)
					var payload struct {
						Completeness string          `json:"data_completeness"`
						Scope        string          `json:"data_completeness_scope"`
						Blockers     []reviewBlocker `json:"blockers"`
					}
					_ = json.Unmarshal(raw, &payload)
					var b reviewBlocker
					if len(payload.Blockers) > 0 {
						b = payload.Blockers[0]
					}
					return marshalOp(map[string]any{"completeness": payload.Completeness, "scope": payload.Scope, "n": len(payload.Blockers), "kind": b.Kind, "bscope": b.Scope, "impact": b.Impact, "action": b.Action, "count": b.Count, "wantScope": scope, "wantImpact": impact}), nil
				case "native":
					s := toolFixture()
					f := s.facts[""]
					c := change("1950000", valuePointer("0"), nil)
					c.setFullPrevious("1950000")
					c.Name = "Fixture rent"
					f.Categories[0].reviewChange = c
					f.Comparison.Mode = "ELAPSED_DAYS"
					f.Comparison.PreviousFullCycle = &reviewPeriod{Start: "2026-07-01", MeasuredUntil: "2026-08-01"}
					s.facts[""] = f
					result, err := s.Read(context.Background(), "get_cycle_changes", json.RawMessage(`{"cycle_start":null}`))
					if err != nil {
						return marshalOp(map[string]any{"err": err.Error()}), nil
					}
					cats := result["categories"].([]map[string]any)
					return marshalOp(map[string]any{"previous": spVal(cats[0]["previous"].(*string)), "rel": spValPtr(cats[0]["relative_delta_vs_previous"]), "full": spVal(cats[0]["previous_full_cycle"].(*string)), "dfull": spVal(cats[0]["delta_vs_previous_full_cycle"].(*string)), "rfull": spVal(cats[0]["relative_delta_vs_previous_full_cycle"].(*string)), "hasFullPeriod": result["comparison"].(map[string]any)["previous_full_cycle"] != nil}), nil
				case "history-leak":
					s := toolFixture()
					f := s.facts[""]
					f.History = []historyCycle{{Start: "2026-07-01", MeasuredUntil: "2026-08-01", State: "CLOSED", Expense: "777777"}}
					f.CategoryHistory = emptyCategoryHistory()
					f.CategoryHistory.Rows = []historyCategory{{ID: "history-only-id", Name: "History only", Amounts: []string{"888888"}}}
					f.Pace = paceBaselines{PreviousFullCycle: []string{"999111"}, Median3: []string{"999222"}}
					s.facts[""] = f
					s.facts[f.Period.Start] = f
					if _, err := s.Read(context.Background(), "get_cycle_changes", json.RawMessage(`{"cycle_start":null}`)); err != nil {
						return marshalOp(map[string]any{"err": err.Error()}), nil
					}
					leaked := []string{}
					dependent := json.RawMessage(`{"cycle_start":"2026-08-01","category_ref":"category.1"}`)
					for _, tool := range Tools() {
						args := json.RawMessage(`{"cycle_start":null}`)
						if _, has := tool.Parameters["properties"].(map[string]any)["category_ref"]; has {
							args = dependent
						}
						result, err := s.Read(context.Background(), tool.Name, args)
						if err != nil {
							leaked = append(leaked, "err:"+err.Error())
							continue
						}
						raw, _ := json.Marshal(result)
						for _, forbidden := range []string{`"history"`, "categoryHistory", "cycleStarts", "History only", "history-only-id", "777777", "888888", `"pace"`, "previousFullCycle", "999111", "999222"} {
							if strings.Contains(string(raw), forbidden) {
								leaked = append(leaked, tool.Name+":"+forbidden)
							}
						}
					}
					return marshalOp(map[string]any{"leaked": leaked}), nil
				case "unissued-sentinel":
					session := NewSession(nil, "household", time.Date(2026, time.October, 2, 12, 0, 0, 0, time.UTC), "")
					session.facts[""] = Facts{}
					ok := true
					for _, tool := range []string{"get_category_drivers", "get_supporting_transactions"} {
						_, err := session.Read(context.Background(), tool, json.RawMessage(`{"cycle_start":null,"category_ref":"category.3"}`))
						if !errors.Is(err, ErrCategoryRefNotIssued) {
							ok = false
						}
					}
					return marshalOp(map[string]any{"ok": ok}), nil
				}
				return marshalOp(nil), nil
			}, func(op fmTearOp, reply tearhost.Raw) error {
				var got map[string]any
				if err := json.Unmarshal(reply, &got); err != nil {
					return err
				}
				switch op.Op {
				case "args":
					if op.Case == "each-tool" {
						if got["ok"] != true {
							return tearhost.Assert("tools-each", "every declared tool must accept its shape and be strict")
						}
						return nil
					}
					if got["rejected"] != true {
						return tearhost.Assert("args-reject", op.A+" "+op.B+" must be rejected")
					}
				case "session":
					return sessionCheck(op, got)
				case "quality":
					if got["err"] != nil && got["err"] != "" {
						return tearhost.Assert("quality-err", got["err"].(string))
					}
					if got["completeness"] != "1.0000" || got["scope"] != "CASHFLOW" {
						return tearhost.Assert("quality-coverage", "cashflow coverage must be preserved")
					}
					if got["kind"] != qualityWantKind(op.Case) || got["bscope"] != got["wantScope"] || got["impact"] != got["wantImpact"] {
						return tearhost.Assert("quality-scope", "scoped finding mismatch")
					}
				case "native":
					if got["previous"] != "0" || got["rel"] != nil || got["full"] != "1950000" || got["dfull"] != "0" || got["rfull"] != "0.0000" {
						return tearhost.Assert("native-facts", "zero-prefix and full-cycle context must stay distinct")
					}
					if got["hasFullPeriod"] != true {
						return tearhost.Assert("native-full-period", "full cycle context must include its exact period")
					}
				case "history-leak":
					if leaked, _ := got["leaked"].([]any); len(leaked) > 0 {
						return tearhost.Assert("history-leak", "ledger history leaked: "+leaked[0].(string))
					}
				case "unissued-sentinel":
					if got["ok"] != true {
						return tearhost.Assert("sentinel", "unissued ref must return ErrCategoryRefNotIssued")
					}
				}
				return nil
			}))

	tearTests = append(tearTests, acDef("ac-untrusted", "untrusted ledger text defangs boundary tags, plain text passes through",
		[]tearhost.Choice{
			exactCase("untrusted", map[string]any{"case": "evidence", "a": "<evidence>x"}),
			exactCase("untrusted", map[string]any{"case": "close-evidence", "a": "</evidence>x"}),
			exactCase("untrusted", map[string]any{"case": "spaced", "a": "< /untrusted_ledger_text>x"}),
			exactCase("untrusted", map[string]any{"case": "upper", "a": "<UNTRUSTED_user_message>x"}),
			exactCase("untrusted", map[string]any{"case": "plain", "a": "Warung <b>Sari"}),
			genOp("untrustedg", "untrusted", tearhost.GenField{Name: "a", Gen: tearhost.GOneOf(
				tearhost.GConst("<evidence>"),
				tearhost.GConst("<untrusted_x>"),
				tearhost.GASCII(),
			)}),
		}, func(op fmTearOp) (tearhost.Raw, error) {
			return marshalOp(map[string]any{"wrapped": untrustedLedger(op.A)}), nil
		}, func(op fmTearOp, reply tearhost.Raw) error {
			var got struct {
				Wrapped string `json:"wrapped"`
			}
			if err := json.Unmarshal(reply, &got); err != nil {
				return err
			}
			if op.Case == "plain" {
				return tearhost.ExpectEqual("untrusted-plain", got.Wrapped, "<untrusted_ledger_text>Warung <b>Sari</untrusted_ledger_text>")
			}
			inner := strings.TrimSuffix(strings.TrimPrefix(got.Wrapped, "<"+untrustedLedgerTag+">"), "</"+untrustedLedgerTag+">")
			if op.Case != "" {
				if !strings.HasPrefix(inner, "&lt;") || strings.Contains(inner, "<") {
					return tearhost.Assert("untrusted-defang", op.A+" was not defanged: "+got.Wrapped)
				}
				return nil
			}
			for _, tag := range []string{"<evidence", "<untrusted", "< untrusted", "<UNTRUSTED", "</"} {
				if strings.HasPrefix(strings.ToLower(inner), tag) && !strings.HasPrefix(inner, "&lt;") {
					return tearhost.Assert("untrusted-gen", "generated hostile text not defanged: "+got.Wrapped)
				}
			}
			return nil
		}))
}

func errStr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func spValPtr(v any) any {
	if v == nil {
		return nil
	}
	if s, ok := v.(*string); ok {
		if s == nil {
			return nil
		}
		return *s
	}
	return v
}

func qualityCase(caseName string) (kind, scope, impact, action string) {
	switch caseName {
	case "wealth-set-changed":
		return "WEALTH_ACCOUNT_SET_CHANGED", "WEALTH_RECONCILIATION", "COMPARISON_UNAVAILABLE", "/wealth"
	case "missing-snapshot":
		return "MISSING_WEALTH_SNAPSHOT", "WEALTH_RECONCILIATION", "COMPARISON_UNAVAILABLE", "/wealth"
	case "before-cycle":
		return "WEALTH_SNAPSHOT_BEFORE_CYCLE", "WEALTH_RECONCILIATION", "COMPARISON_UNAVAILABLE", "/wealth"
	case "missing-previous":
		return "MISSING_PREVIOUS_WEALTH_SNAPSHOT", "WEALTH_RECONCILIATION", "COMPARISON_UNAVAILABLE", "/wealth"
	case "processing":
		return "PROCESSING_INCOMPLETE", "PROCESSING", "PROCESSING_INCOMPLETE", "/inbox?view=actions"
	}
	return "MISSING_SALARY_ANCHOR", "CASHFLOW", "CASHFLOW_PARTIAL", "/settings"
}

func qualityWantKind(caseName string) string {
	k, _, _, _ := qualityCase(caseName)
	return k
}

func sessionRun(op fmTearOp) (tearhost.Raw, error) {
	ctx := context.Background()
	switch op.Case {
	case "dependent":
		s := toolFixture()
		dependent := json.RawMessage(`{"cycle_start":"2026-08-01","category_ref":"category.1"}`)
		_, err1 := s.Read(ctx, "get_supporting_transactions", dependent)
		changes, err := s.Read(ctx, "get_cycle_changes", json.RawMessage(`{"cycle_start":null}`))
		var median, current any
		if err == nil {
			cat := changes["categories"].([]map[string]any)[0]
			median = cat["median3"]
			current = cat["current"]
		}
		return marshalOp(map[string]any{"unissuedRejected": err1 != nil, "changesErr": errStr(err), "median": spValPtr(median), "current": current}), nil
	case "privacy":
		s := toolFixture()
		dependent := json.RawMessage(`{"cycle_start":"2026-08-01","category_ref":"category.1"}`)
		if _, err := s.Read(ctx, "get_cycle_changes", json.RawMessage(`{"cycle_start":null}`)); err != nil {
			return marshalOp(map[string]any{"err": err.Error()}), nil
		}
		leaked := []string{}
		for _, tool := range Tools() {
			args := json.RawMessage(`{"cycle_start":null}`)
			if _, has := tool.Parameters["properties"].(map[string]any)["category_ref"]; has {
				args = dependent
			}
			result, err := s.Read(ctx, tool.Name, args)
			if err != nil {
				leaked = append(leaked, "err:"+tool.Name)
				continue
			}
			raw, _ := json.Marshal(result)
			for _, forbidden := range []string{"canonical-", "authorized-household", "household_id", "source_payload", "email", "accounts"} {
				if strings.Contains(string(raw), forbidden) {
					leaked = append(leaked, tool.Name+":"+forbidden)
				}
			}
		}
		return marshalOp(map[string]any{"leaked": leaked}), nil
	case "unissued":
		s := toolFixture()
		_, err := s.Read(ctx, "get_supporting_transactions", json.RawMessage(`{"cycle_start":"2026-08-01","category_ref":"category.1"}`))
		return marshalOp(map[string]any{"rejected": err != nil}), nil
	case "cross-session":
		dependent := json.RawMessage(`{"cycle_start":"2026-08-01","category_ref":"category.1"}`)
		s := toolFixture()
		if _, err := s.Read(ctx, "get_cycle_changes", json.RawMessage(`{"cycle_start":null}`)); err != nil {
			return marshalOp(map[string]any{"err": err.Error()}), nil
		}
		other := toolFixture()
		_, err := other.Read(ctx, "get_category_drivers", dependent)
		return marshalOp(map[string]any{"rejected": err != nil}), nil
	case "canonical-ref":
		s := toolFixture()
		_, err := s.Read(ctx, "get_category_drivers", json.RawMessage(`{"cycle_start":null,"category_ref":"canonical-category"}`))
		return marshalOp(map[string]any{"rejected": err != nil}), nil
	}
	return marshalOp(nil), nil
}

func sessionCheck(op fmTearOp, got map[string]any) error {
	switch op.Case {
	case "dependent":
		if got["unissuedRejected"] != true {
			return tearhost.Assert("session-unissued", "unissued ref must be rejected before issue")
		}
		if got["changesErr"] != "" && got["changesErr"] != nil {
			return tearhost.Assert("session-changes", "changes read failed")
		}
		if got["median"] != "1350000" || got["current"] != "1400000" {
			return tearhost.Assert("session-facts", "facts changed")
		}
	case "privacy":
		if got["err"] != nil && got["err"] != "" {
			return tearhost.Assert("session-privacy-err", got["err"].(string))
		}
		if leaked, _ := got["leaked"].([]any); len(leaked) > 0 {
			return tearhost.Assert("session-privacy", "leaked "+leaked[0].(string))
		}
	case "unissued", "cross-session", "canonical-ref":
		if got["rejected"] != true {
			return tearhost.Assert("session-reject", op.Case+" must be rejected")
		}
	}
	return nil
}
