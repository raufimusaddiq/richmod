package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

func tg3ResolveOracle(now time.Time, dateRef, explicit, local *string) (string, bool) {
	date := now
	if dateRef != nil {
		switch *dateRef {
		case "TODAY":
		case "YESTERDAY":
			date = date.AddDate(0, 0, -1)
		case "EXPLICIT":
			if explicit == nil {
				return "", false
			}
			parsed, err := time.ParseInLocation("2006-01-02", *explicit, now.Location())
			if err != nil {
				return "", false
			}
			date = parsed
		default:
			return "", false
		}
	}
	hour, minute := now.Hour(), now.Minute()
	if local != nil {
		value := strings.ToLower(strings.TrimSpace(*local))
		approx := map[string][2]int{
			"pagi": {9, 0}, "morning": {9, 0}, "siang": {13, 0}, "afternoon": {13, 0},
			"sore": {17, 0}, "evening": {17, 0}, "malam": {20, 0}, "night": {20, 0},
		}
		if hm, ok := approx[value]; ok {
			hour, minute = hm[0], hm[1]
		} else {
			parts := strings.FieldsFunc(value, func(r rune) bool { return r == ':' || r == '.' })
			if len(parts) != 2 {
				return "", false
			}
			h, err1 := strconv.Atoi(parts[0])
			m, err2 := strconv.Atoi(parts[1])
			if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 || len(parts[1]) != 2 {
				return "", false
			}
			hour, minute = h, m
		}
	}
	got := time.Date(date.Year(), date.Month(), date.Day(), hour, minute, 0, 0, now.Location())
	return got.Format("2006-01-02 15:04"), true
}

func tg3TimeCase(c string) (dateRef, explicit, local *string, now time.Time, want string, ok bool) {
	now = time.Date(2026, 9, 6, 18, 30, 0, 0, jakartaLocation())
	switch c {
	case "basic":
		d, l := "TODAY", "10:15"
		return &d, nil, &l, now, "2026-09-06 10:15", true
	case "invalid-clock":
		d, l := "TODAY", "25:99"
		return &d, nil, &l, now, "", false
	case "yesterday":
		d, l := "YESTERDAY", "09:05"
		return &d, nil, &l, now, "2026-09-05 09:05", true
	case "explicit":
		d, e, l := "EXPLICIT", "2026-01-31", "23:59"
		return &d, &e, &l, now, "2026-01-31 23:59", true
	case "explicit-missing":
		d := "EXPLICIT"
		return &d, nil, nil, now, "", false
	case "explicit-bad":
		d, e := "EXPLICIT", "31/01/2026"
		return &d, &e, nil, now, "", false
	case "approx-pagi":
		d, l := "TODAY", "pagi"
		return &d, nil, &l, now, "2026-09-06 09:00", true
	case "approx-malam":
		d, l := "TODAY", " MALAM "
		return &d, nil, &l, now, "2026-09-06 20:00", true
	case "dot-time":
		d, l := "TODAY", "7.05"
		return &d, nil, &l, now, "2026-09-06 07:05", true
	case "unknown-ref":
		d := "TOMORROW"
		return &d, nil, nil, now, "", false
	case "no-local":
		d := "TODAY"
		return &d, nil, nil, now, "2026-09-06 18:30", true
	case "bad-minute":
		d, l := "TODAY", "10:60"
		return &d, nil, &l, now, "", false
	}
	return nil, nil, nil, now, "", false
}

func tg3CardCases() []struct {
	name, reviewType             string
	decision                     reviewdec.Decision
	wantState, context, wantMode string
	subject                      reviewSubject
} {
	return []struct {
		name, reviewType             string
		decision                     reviewdec.Decision
		wantState, context, wantMode string
		subject                      reviewSubject
	}{
		{"missing-amount", "MISSING_AMOUNT", reviewdec.Decision{ReasonCode: "MISSING_AMOUNT", MissingFacts: []string{"amount"}, AllowedActions: []string{"SET_AMOUNT", "IGNORE"}}, "AWAITING_AMOUNT", "Email bank", "step", reviewSubject{}},
		{"salary-classification", "PAYSLIP_CONFIRMATION", reviewdec.Decision{MissingFacts: []string{"salary_classification"}, AllowedActions: []string{"PRIMARY_SALARY", "ORDINARY_INCOME", "IGNORE"}}, "AWAITING_DETAIL", "Slip gaji", "step", reviewSubject{}},
		{"category-only", "UNKNOWN_MERCHANT", reviewdec.Decision{DecisionClass: reviewdec.ClassEvidenceGap, MissingFacts: []string{"category"}, AllowedActions: []string{"CONFIRM_REVIEW", "IGNORE"}, InteractionMode: reviewdec.ModeBoundedChoice}, "AWAITING_CATEGORY", "keep context", "step", reviewSubject{}},
		{"missing-date", "MISSING_TRANSACTION_DATE", reviewdec.Decision{MissingFacts: []string{"transaction_at"}, AllowedActions: []string{"SET_TRANSACTION_DATE", "IGNORE"}, InteractionMode: reviewdec.ModeSingleField}, "AWAITING_DATE", "Nominal: Rp18.502", "step", reviewSubject{TransactionType: "EXPENSE"}},
		{"compound-residual", "TRANSACTION_FACTS_MISSING", reviewdec.Decision{MissingFacts: []string{"category", "transaction_at"}, AllowedActions: []string{"CONFIRM_REVIEW", "SET_TRANSACTION_DATE", "IGNORE"}, InteractionMode: reviewdec.ModeSingleField}, "AWAITING_DATE", "Nominal: Rp18.502", "step", reviewSubject{TransactionType: "EXPENSE"}},
		{"unknown-purpose", "UNKNOWN_PURPOSE", reviewdec.Decision{MissingFacts: []string{"transaction_semantics"}, AllowedActions: []string{"CONFIRM_REVIEW", "IGNORE"}, InteractionMode: reviewdec.ModeSingleField}, "AWAITING_PURPOSE", "Nominal: Rp18.502", "step", reviewSubject{TransactionType: "EXPENSE"}},
		{"duplicate-conflict", "POSSIBLE_DUPLICATE", reviewdec.Decision{MissingFacts: []string{"duplicate_relationship"}, AllowedActions: []string{"MERGE_EXISTING", "CONFIRM_REVIEW", "IGNORE"}, InteractionMode: reviewdec.ModeBoundedChoice}, "AWAITING_DETAIL", "candidate exists", "step", reviewSubject{TransactionType: "EXPENSE"}},
		{"receipt-mismatch", "RECEIPT_MISMATCH", reviewdec.Decision{ReasonCode: "RECEIPT_MISMATCH", Consequence: reviewdec.QualitySignal, AllowedActions: []string{"CONFIRM_REVIEW", "IGNORE"}}, "AWAITING_DETAIL", "", "step", reviewSubject{TransactionType: "EXPENSE"}},
		{"no-decision", "SOMETHING_NEW", reviewdec.Decision{}, "AWAITING_DETAIL", "keep context", "step", reviewSubject{}},
	}
}

func tg3ProgressCheck(caseName string) error {
	switch caseName {
	case "sent-once":
		var sent atomic.Int32
		stop := startProgressNotice(20*time.Millisecond, func(context.Context) error { sent.Add(1); return nil })
		time.Sleep(120 * time.Millisecond)
		stop()
		if got := sent.Load(); got != 1 {
			return fmt.Errorf("a long turn must send exactly one notice, got %d", got)
		}
		time.Sleep(60 * time.Millisecond)
		if got := sent.Load(); got != 1 {
			return fmt.Errorf("the notice must never repeat, got %d", got)
		}
		return nil
	case "fast-silent":
		var sent atomic.Int32
		stop := startProgressNotice(80*time.Millisecond, func(context.Context) error { sent.Add(1); return nil })
		stop()
		time.Sleep(200 * time.Millisecond)
		if got := sent.Load(); got != 0 {
			return fmt.Errorf("a fast turn must stay silent, got %d notices", got)
		}
		return nil
	case "never-after-answer":
		var sent atomic.Int32
		started := make(chan struct{})
		release := make(chan struct{})
		stop := startProgressNotice(10*time.Millisecond, func(context.Context) error {
			close(started)
			<-release
			sent.Add(1)
			return nil
		})
		<-started
		done := make(chan struct{})
		go func() { stop(); close(done) }()
		select {
		case <-done:
			return errors.New("stop must wait for an in-flight notice so it cannot land after the answer")
		case <-time.After(60 * time.Millisecond):
		}
		close(release)
		<-done
		if got := sent.Load(); got != 1 {
			return fmt.Errorf("the in-flight notice completes before stop returns, got %d", got)
		}
		return nil
	case "survives-failure":
		stop := startProgressNotice(10*time.Millisecond, func(context.Context) error { return context.DeadlineExceeded })
		time.Sleep(60 * time.Millisecond)
		stop()
		return nil
	}
	return fmt.Errorf("unknown progress case %q", caseName)
}

type tg3MultiPhaseGateway struct {
	requests  []gateway.AgentRequest
	responses []gateway.AgentResponse
	stopErr   error
}

func (g *tg3MultiPhaseGateway) AgentTurn(_ context.Context, _ string, request gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.requests = append(g.requests, request)
	index := len(g.requests) - 1
	if index >= len(g.responses) {
		return gateway.AgentResponse{}, g.stopErr
	}
	return g.responses[index], nil
}

func tg3ReadHistoryCheck() error {
	stopErr := errors.New("stop after capturing third phase")
	argsThisMonth := map[string]any{"period": "THIS_MONTH", "from_date": nil, "to_date": nil}
	argsLastMonth := map[string]any{"period": "LAST_MONTH", "from_date": nil, "to_date": nil}
	rawThisMonth, err := json.Marshal(argsThisMonth)
	if err != nil {
		return err
	}
	rawLastMonth, err := json.Marshal(argsLastMonth)
	if err != nil {
		return err
	}
	model := &tg3MultiPhaseGateway{
		stopErr: stopErr,
		responses: []gateway.AgentResponse{
			{ResponseID: "resp-1", ToolCalls: []gateway.ToolCall{{CallID: "call-1", Name: "query_spending", Arguments: rawThisMonth}}},
			{ResponseID: "resp-2", ToolCalls: []gateway.ToolCall{{CallID: "call-2", Name: "query_spending", Arguments: rawLastMonth}}},
		},
	}
	state := &agentState{
		SourceEventID: "src-1",
		HouseholdID:   "hh-1",
		Now:           time.Date(2026, 11, 24, 10, 0, 0, 0, jakartaLocation()),
		Tools:         []gateway.ToolDefinition{{Name: "query_spending"}},
		TurnContext:   map[string]any{"current_user_text": "bandingkan pengeluaran bulan ini dan bulan lalu"},
		ReadCache: map[string]agentToolResult{
			readCacheKey("query_spending", argsThisMonth): {Tool: "query_spending", Class: agentToolRead, Status: "OK", Facts: map[string]any{"total": "100000"}},
			readCacheKey("query_spending", argsLastMonth): {Tool: "query_spending", Class: agentToolRead, Status: "OK", Facts: map[string]any{"total": "120000"}},
		},
	}
	p := &Processor{}
	if err := p.runAgentLoop(context.Background(), model, state); !errors.Is(err, stopErr) {
		return fmt.Errorf("err = %v, want %v", err, stopErr)
	}
	if len(model.requests) != 3 {
		return fmt.Errorf("requests = %d, want 3", len(model.requests))
	}
	if len(model.requests[1].ReadHistory) != 0 || len(model.requests[1].PreviousToolCalls) != 1 || model.requests[1].PreviousToolCalls[0].CallID != "call-1" {
		return fmt.Errorf("phase 2 continuation mismatch: %+v", model.requests[1])
	}
	third := model.requests[2]
	if len(third.ReadHistory) != 1 || len(third.ReadHistory[0].ToolCalls) != 1 || third.ReadHistory[0].ToolCalls[0].CallID != "call-1" {
		return fmt.Errorf("phase 3 missing phase 1 in ReadHistory: %+v", third.ReadHistory)
	}
	if len(third.PreviousToolCalls) != 1 || third.PreviousToolCalls[0].CallID != "call-2" || len(third.ToolOutputs) != 1 || third.ToolOutputs[0].CallID != "call-2" {
		return fmt.Errorf("phase 3 missing phase 2 continuation: calls=%+v outputs=%+v", third.PreviousToolCalls, third.ToolOutputs)
	}
	return nil
}

func tg3PureDef(id string, cases []string, run func(caseName string) error) tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{ID: id, MaxSteps: 12, Hosts: []string{"app"}},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			out := make([]tearhost.Choice, 0, len(cases)+1)
			for _, c := range cases {
				out = append(out, tearhost.Exact(map[string]any{"op": "case", "case": c}, 1))
			}
			out = append(out, tearhost.Exact(map[string]any{"op": "all"}, 8))
			return out, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in struct {
				Op   string `json:"op"`
				Case string `json:"case"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			if in.Op == "all" {
				for _, c := range cases {
					if err := run(c); err != nil {
						return nil, err
					}
				}
				w.Send("app", raw)
				b, err := json.Marshal(map[string]any{"op": "all", "count": len(cases)})
				if err != nil {
					return nil, err
				}
				return b, nil
			}
			if err := run(in.Case); err != nil {
				return nil, err
			}
			w.Send("app", raw)
			b, err := json.Marshal(map[string]any{"op": "case", "case": in.Case})
			if err != nil {
				return nil, err
			}
			return b, nil
		},
		Reply: func(_ *tearhost.World, _ tearhost.Sent, _ tearhost.Raw) error { return nil },
		Check: func(_ *tearhost.World) error { return nil },
	}
}

func init() {
	timeCases := []string{"basic", "invalid-clock", "yesterday", "explicit", "explicit-missing", "explicit-bad", "approx-pagi", "approx-malam", "dot-time", "unknown-ref", "no-local", "bad-minute"}
	tearTests = append(tearTests, tg3PureDef("tg3-transfer-time", timeCases, func(caseName string) error {
		dateRef, explicit, local, now, want, ok := tg3TimeCase(caseName)
		got, err := resolveTime(now, dateRef, explicit, local)
		if !ok {
			if err == nil {
				return fmt.Errorf("%s: invalid local time accepted", caseName)
			}
			return nil
		}
		if err != nil {
			return err
		}
		return tearhost.ExpectEqual("transfer-time/"+caseName, got.Format("2006-01-02 15:04"), want)
	}))
	tearTests = append(tearTests, tearhost.TestDef{
		Info: tearhost.TestInfo{ID: "tg3-transfer-time-prop", MaxSteps: 12, Hosts: []string{"app"}},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("timeprop", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("prop")},
					tearhost.GenField{Name: "ref", Gen: tearhost.GElement("TODAY", "YESTERDAY", "EXPLICIT", "BOGUS")},
					tearhost.GenField{Name: "hour", Gen: tearhost.GInt(-2, 30)},
					tearhost.GenField{Name: "minute", Gen: tearhost.GInt(-5, 70)},
					tearhost.GenField{Name: "explicit_day", Gen: tearhost.GInt(1, 28)},
				), 4),
				tearhost.Exact(map[string]any{"op": "case", "case": "basic"}, 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in struct {
				Op          string `json:"op"`
				Case        string `json:"case"`
				Ref         string `json:"ref"`
				Hour        int    `json:"hour"`
				Minute      int    `json:"minute"`
				ExplicitDay int    `json:"explicit_day"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			w.Send("app", raw)
			if in.Op == "case" {
				dateRef, explicit, local, now, want, ok := tg3TimeCase(in.Case)
				got, err := resolveTime(now, dateRef, explicit, local)
				if !ok {
					if err == nil {
						return nil, fmt.Errorf("invalid accepted")
					}
					b, err := json.Marshal(map[string]any{"ok": false})
					if err != nil {
						return nil, err
					}
					return b, nil
				}
				if err != nil {
					return nil, err
				}
				if err := tearhost.ExpectEqual("prop-basic", got.Format("2006-01-02 15:04"), want); err != nil {
					return nil, err
				}
				b, err := json.Marshal(map[string]any{"ok": true})
				if err != nil {
					return nil, err
				}
				return b, nil
			}
			now := time.Date(2026, 9, 6, 18, 30, 0, 0, jakartaLocation())
			local := fmt.Sprintf("%02d:%02d", in.Hour, in.Minute)
			ref := in.Ref
			var explicit *string
			if in.ExplicitDay >= 1 && in.ExplicitDay <= 28 {
				e := fmt.Sprintf("2026-09-%02d", in.ExplicitDay)
				explicit = &e
			}
			want, ok := tg3ResolveOracle(now, &ref, explicit, &local)
			got, err := resolveTime(now, &ref, explicit, &local)
			if !ok {
				if err == nil {
					return nil, fmt.Errorf("oracle rejects ref=%q local=%q explicit=%v but prod accepted %s", ref, local, explicit, got)
				}
				b, err := json.Marshal(map[string]any{"ok": false})
				if err != nil {
					return nil, err
				}
				return b, nil
			}
			if err != nil {
				return nil, fmt.Errorf("oracle accepts ref=%q local=%q but prod err %v", ref, local, err)
			}
			if err := tearhost.ExpectEqual("transfer-time-prop", got.Format("2006-01-02 15:04"), want); err != nil {
				return nil, err
			}
			b, err := json.Marshal(map[string]any{"ok": true})
			if err != nil {
				return nil, err
			}
			return b, nil
		},
		Reply: func(_ *tearhost.World, _ tearhost.Sent, _ tearhost.Raw) error { return nil },
		Check: func(_ *tearhost.World) error { return nil },
	})
	cardCases := tg3CardCases()
	cardNames := make([]string, 0, len(cardCases)+6)
	for _, c := range cardCases {
		cardNames = append(cardNames, c.name)
	}
	cardExtra := []string{"mutation-CONFIRMED", "mutation-NEEDS_REVIEW", "terminal-TIMEOUT", "terminal-UNAVAILABLE", "terminal-ERROR", "markup-ignore-only"}
	cardNames = append(cardNames, cardExtra...)
	tearTests = append(tearTests, tg3PureDef("tg3-review-render", cardNames, func(caseName string) error {
		for _, tc := range cardCases {
			if tc.name != caseName {
				continue
			}
			card := buildReviewCard(tc.decision, tc.reviewType, tc.context, tc.subject)
			if err := tearhost.ExpectEqual("review-render-state/"+caseName, card.State, tc.wantState); err != nil {
				return err
			}
			if err := tearhost.ExpectEqual("review-render-mode/"+caseName, card.Mode, tc.wantMode); err != nil {
				return err
			}
			message := card.Text()
			if strings.TrimSpace(message) == "" {
				return fmt.Errorf("%s: empty render", caseName)
			}
			if tc.context != "" && !strings.Contains(message, tc.context) {
				return fmt.Errorf("%s: rendered card lost its context: %q", caseName, message)
			}
			return nil
		}
		switch caseName {
		case "mutation-CONFIRMED", "mutation-NEEDS_REVIEW":
			status := strings.TrimPrefix(caseName, "mutation-")
			message := agentMutationFallback(agentToolResult{Status: status, Mutation: map[string]any{"action": "TRANSACTION_RECORDED", "amount_idr": "55199"}})
			if !strings.Contains(message, "Rp55.199") {
				return fmt.Errorf("%s: mutation fallback lost amount: %q", caseName, message)
			}
			if status == "NEEDS_REVIEW" && strings.Contains(message, "✅") {
				return fmt.Errorf("%s: mutation fallback claimed pending success: %q", caseName, message)
			}
			return nil
		case "terminal-TIMEOUT", "terminal-UNAVAILABLE", "terminal-ERROR":
			class := textFailureClass(strings.TrimPrefix(caseName, "terminal-"))
			message, reason := terminalTextFailureCopy(class)
			if strings.TrimSpace(message) == "" || strings.Contains(message, "✅") {
				return fmt.Errorf("%s: terminal failure missing message or claimed success: %q", caseName, message)
			}
			if strings.TrimSpace(reason) == "" {
				return fmt.Errorf("%s: terminal failure missing reason", caseName)
			}
			return nil
		case "markup-ignore-only":
			decision, ok := reviewdec.Preset("MISSING_TRANSACTION_DATE", "transaction", "t")
			if !ok {
				return fmt.Errorf("preset MISSING_TRANSACTION_DATE not found")
			}
			markup := stepOrFallback(decision, "MISSING_TRANSACTION_DATE", "", reviewSubject{}).executable(cardActions(decision, "MISSING_TRANSACTION_DATE")).Markup()
			if markup == nil || len(markup.InlineKeyboard) != 1 || len(markup.InlineKeyboard[0]) != 1 || markup.InlineKeyboard[0][0].CallbackData != "review:ignore" {
				return fmt.Errorf("markup=%#v", markup)
			}
			return nil
		}
		return fmt.Errorf("unknown review-render case %q", caseName)
	}))
	tearTests = append(tearTests, tg3PureDef("tg3-progress-notice", []string{"sent-once", "fast-silent", "never-after-answer", "survives-failure"}, tg3ProgressCheck))
	tearTests = append(tearTests, tg3PureDef("tg3-agent-read-history", []string{"phases"}, func(caseName string) error {
		if caseName != "phases" {
			return fmt.Errorf("unknown read-history case %q", caseName)
		}
		return tg3ReadHistoryCheck()
	}))
}
