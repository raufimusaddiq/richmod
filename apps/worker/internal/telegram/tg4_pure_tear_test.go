package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/analyticscore"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type tg4PureAction struct {
	Case  string `json:"case"`
	Op    string `json:"op"`
	Pages int64  `json:"pages"`
	Bytes int64  `json:"bytes"`
	Size  int64  `json:"size"`
	Index int    `json:"index"`
}

func tg4PureChoices(cases []string) []tearhost.Choice {
	out := make([]tearhost.Choice, 0, len(cases)+2)
	for _, c := range cases {
		out = append(out, tearhost.Exact(map[string]any{"op": "case", "case": c}, 1))
	}
	out = append(out, tearhost.Exact(map[string]any{"op": "replay_all"}, 8))
	out = append(out, tearhost.Generated("tg4album", tearhost.GObject(
		tearhost.GenField{Name: "op", Gen: tearhost.GConst("album")},
		tearhost.GenField{Name: "pages", Gen: tearhost.GInt(0, 30)},
		tearhost.GenField{Name: "bytes", Gen: tearhost.GInt(0, 40000000)},
		tearhost.GenField{Name: "size", Gen: tearhost.GInt(0, 5000)},
	), 2))
	return out
}

func tg4PureDef(id string, cases []string, run func(string) error, album bool) tearhost.TestDef {
	return tearhost.TestDef{
		Info:    tearhost.TestInfo{ID: id, MaxSteps: 2, Hosts: []string{"app"}},
		Observe: func(any, tearhost.Ctx) tearhost.Raw { b, _ := json.Marshal(map[string]any{"ok": true}); return b },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			ch := tg4PureChoices(cases)
			if !album {
				ch = ch[:len(ch)-1]
			}
			return ch, nil
		},
		Act: func(_ *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a tg4PureAction
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			if a.Op == "album" {
				want := a.Pages >= 10 || a.Bytes+a.Size > 32<<20
				if err := tg4Fail("album_overflow", albumPageOverflow(int(a.Pages), a.Bytes, a.Size), want); err != nil {
					return nil, err
				}
				b, _ := json.Marshal(map[string]any{"ok": true})
				return b, nil
			}
			if a.Op == "replay_all" {
				for _, c := range cases {
					if err := run(c); err != nil {
						return nil, err
					}
				}
				b, _ := json.Marshal(map[string]any{"ok": true, "all": len(cases)})
				return b, nil
			}
			if err := run(a.Case); err != nil {
				return nil, err
			}
			b, _ := json.Marshal(map[string]any{"case": a.Case})
			return b, nil
		},
		Check: func(*tearhost.World) error { return nil },
	}
}

func tg4TimeoutsCase(c string) error {
	switch c {
	case "TestAgentTimeoutsCoverTheWholePhaseChain":
		limits := defaultAgentLimits
		if err := tg4True("model_call_headroom", limits.ModelCallTimeout >= 20*time.Second); err != nil {
			return err
		}
		chain := time.Duration(limits.MaxModelPhases) * limits.ModelCallTimeout
		if err := tg4True("turn_covers_chain", limits.TotalTurnTimeout >= chain); err != nil {
			return err
		}
		if err := tg4True("job_exceeds_turn", TextJobBudget > limits.TotalTurnTimeout); err != nil {
			return err
		}
		if err := tg4True("job_under_lease", TextJobBudget < 5*time.Minute); err != nil {
			return err
		}
		return tg4Fail("max_attempts", MaxModelTimeoutAttempts, 2)
	case "TestIsModelTimeoutKeysOnTheTypedSentinelNotMessageText":
		wrapped := fmt.Errorf("%w: %w", errModelPhase, fmt.Errorf("call chat completion gateway: %w", context.DeadlineExceeded))
		stringy := fmt.Errorf("%w: %w", errModelPhase, errors.New(`Post "http://router/v1/chat/completions": context deadline exceeded`))
		for i, e := range []error{wrapped, stringy} {
			if err := tg4Fail(fmt.Sprintf("is_timeout_true_%d", i), IsModelTimeout(e), true); err != nil {
				return err
			}
		}
		for i, e := range []error{nil, fmt.Errorf("%w: %w", errModelPhase, errors.New("connection refused")), fmt.Errorf("conversational read batch: %w", context.DeadlineExceeded), context.DeadlineExceeded, errors.New("conversational model phase: context deadline exceeded")} {
			if err := tg4Fail(fmt.Sprintf("is_timeout_false_%d", i), IsModelTimeout(e), false); err != nil {
				return err
			}
		}
		return nil
	case "TestAgentLoopReturnsARecognizableModelTimeout":
		err := (&Processor{}).runAgentLoop(context.Background(), timingOutModel{}, &agentState{})
		if err == nil {
			return tearhost.Assert("loop_timeout_nil", "expected error")
		}
		if err := tg4Fail("loop_is_timeout", IsModelTimeout(err), true); err != nil {
			return err
		}
		got := err.Error()
		if len(got) < 27 || got[:27] != "conversational model phase:" {
			return tearhost.Assert("loop_prefix", got)
		}
		return nil
	case "TestTerminalErrorIsPermanentAndKeepsItsCause":
		cause := fmt.Errorf("%w: %w", errModelPhase, context.DeadlineExceeded)
		wrapped := TerminalError(cause)
		var permanent interface{ Permanent() bool }
		if !errors.As(wrapped, &permanent) || !permanent.Permanent() {
			return tearhost.Assert("terminal_permanent", "not permanent")
		}
		if !errors.Is(wrapped, context.DeadlineExceeded) || !IsModelTimeout(wrapped) {
			return tearhost.Assert("terminal_cause", "cause lost")
		}
		if err := tg4Fail("terminal_message", wrapped.Error(), cause.Error()); err != nil {
			return err
		}
		return tg4Fail("terminal_nil", TerminalError(nil) == nil, true)
	case "TestAnExpiredCategoryRefBecomesAToolResultTheModelCanActOn":
		base := agentToolResult{CallID: "c1", Tool: "get_category_drivers", Class: agentToolRead, Status: "OK"}
		for i, e := range []error{analyticscore.ErrCategoryRefNotIssued, fmt.Errorf("read failed: %w", analyticscore.ErrCategoryRefNotIssued)} {
			result, ok := recoverableAnalyticsRead(base, e)
			if err := tg4Fail(fmt.Sprintf("recoverable_%d", i), ok, true); err != nil {
				return err
			}
			if err := tg4Fail(fmt.Sprintf("recoverable_status_%d", i), result.Status, "REFERENCE_NOT_ISSUED"); err != nil {
				return err
			}
			if err := tg4Fail(fmt.Sprintf("recoverable_call_%d", i), result.CallID, "c1"); err != nil {
				return err
			}
			if err := tg4Fail(fmt.Sprintf("recoverable_tool_%d", i), result.Tool, "get_category_drivers"); err != nil {
				return err
			}
			next, _ := result.Facts["next_step"].(string)
			if err := tg4Contains(fmt.Sprintf("recoverable_next_%d", i), next, "get_cycle_changes"); err != nil {
				return err
			}
		}
		for i, e := range []error{nil, errors.New("database unavailable"), context.DeadlineExceeded, errors.New("category_ref required")} {
			_, ok := recoverableAnalyticsRead(base, e)
			if err := tg4Fail(fmt.Sprintf("unrecoverable_%d", i), ok, false); err != nil {
				return err
			}
		}
		return nil
	case "TestTerminalTextFailurePreservesCause":
		_, slow := terminalTextFailureCopy(classifyTextFailure(fmt.Errorf("%w: %w", errModelPhase, context.DeadlineExceeded)))
		_, other := terminalTextFailureCopy(classifyTextFailure(errors.New("boom")))
		_, down := terminalTextFailureCopy(classifyTextFailure(fmt.Errorf("%w: %w", errModelPhase, &gateway.StatusError{StatusCode: 503})))
		if err := tg4Fail("reason_slow", slow, "TIMEOUT"); err != nil {
			return err
		}
		if err := tg4Fail("reason_other", other, "ERROR"); err != nil {
			return err
		}
		return tg4Fail("reason_down", down, "UNAVAILABLE")
	case "TestTextFailurePolicyBoundsRetriesByClass":
		timeout := fmt.Errorf("%w: %w", errModelPhase, context.DeadlineExceeded)
		down := fmt.Errorf("%w: %w", errModelPhase, &gateway.UnavailableError{Err: errors.New("connection refused")})
		rejected := fmt.Errorf("%w: %w", errModelPhase, &gateway.StatusError{StatusCode: 400})
		transient := errors.New("conn reset by peer")
		permanent := func(err error) bool {
			var p interface{ Permanent() bool }
			return errors.As(err, &p) && p.Permanent()
		}
		cases := []struct {
			err      error
			attempts int
			final    bool
		}{{timeout, 1, false}, {timeout, 2, true}, {down, 1, false}, {down, 2, true}, {&GatewayDeferral{Err: down}, 9, false}, {rejected, 1, true}, {transient, 1, false}, {transient, 4, false}}
		for i, cc := range cases {
			if err := tg4Fail(fmt.Sprintf("policy_%d", i), permanent(TextFailurePolicy(cc.err, cc.attempts)), cc.final); err != nil {
				return err
			}
		}
		return tg4Fail("policy_nil", TextFailurePolicy(nil, 1) == nil, true)
	}
	return fmt.Errorf("unknown tg4 timeouts case %s", c)
}

func tg4SinglePassCase(c string) error {
	proc := &Processor{}
	jk := jakartaLocation()
	base := func() validatedExtraction {
		return validatedExtraction{Type: "EXPENSE", Amount: "25000", Merchant: "Indomaret", CategorySlug: "dining", DateProvenance: "USER_STATED", TransactionAt: time.Date(2026, 9, 24, 12, 30, 0, 0, jk)}
	}
	ctx := context.Background()
	switch c {
	case "TestDirectAcceptanceNeedsNoReplay":
		d, err := proc.semanticDecisionForRecord(ctx, newRecordState("indomaret 25rb hari ini"), base(), []string{"dining", "transport"}, false)
		if err != nil {
			return err
		}
		if err := tg4Fail("direct_allowed", d.decisionAllowed(), true); err != nil {
			return err
		}
		return tg4Fail("direct_source", d.DecisionSource, "GENERATIVE_EXTRACTION")
	case "TestCategoryResidualIsRecordedAndNotConfirmed":
		v := base()
		v.Merchant = "Warung Bu Tini"
		v.CategorySlug = ""
		st := newRecordState("warung bu tini 25rb hari ini")
		d, err := proc.semanticDecisionForRecord(ctx, st, v, []string{"food-drink", "transport"}, false)
		if err != nil {
			return err
		}
		if err := tg4Fail("residual_not_allowed", d.decisionAllowed(), false); err != nil {
			return err
		}
		if err := tg4Fail("residual_dims", fmt.Sprint(st.ResidualDimensions), "[category]"); err != nil {
			return err
		}
		return tg4Fail("residual_source", d.DecisionSource, "GENERATIVE_EXTRACTION")
	case "TestTypedSemanticDateDoesNotNeedLexicalProof":
		v := base()
		v.Merchant = "Kopi"
		v.TransactionAt = time.Date(2026, 9, 24, 12, 0, 0, 0, jk)
		d, err := proc.semanticDecisionForRecord(ctx, newRecordState("barusan beli kopi 25k"), v, []string{"dining", "transport"}, false)
		if err != nil {
			return err
		}
		return tg4Fail("typed_date_allowed", d.decisionAllowed(), true)
	case "TestSelfDeclaredAmbiguousExtractionCannotDirectConfirm":
		v := base()
		v.Ambiguous = true
		d, err := proc.semanticDecisionForRecord(ctx, newRecordState("indomaret 25rb hari ini"), v, []string{"dining"}, false)
		if err != nil {
			return err
		}
		return tg4Fail("ambiguous_not_allowed", d.decisionAllowed(), false)
	case "TestPostGenerativeAutoConfirmSwitchParksReview":
		p2 := &Processor{}
		p2.SetPostGenerativeAutoConfirm(false)
		d, err := p2.semanticDecisionForRecord(ctx, newRecordState("indomaret 25rb hari ini"), base(), []string{"dining", "transport"}, false)
		if err != nil {
			return err
		}
		return tg4Fail("switch_not_allowed", d.decisionAllowed(), false)
	case "TestModelAmountMustAppearInUserText":
		v := base()
		v.Amount = "15000000"
		v.Merchant = "PLN"
		d, err := proc.semanticDecisionForRecord(ctx, newRecordState("bayar listrik 1,5jt"), v, []string{"dining"}, false)
		if err != nil {
			return err
		}
		if err := tg4Fail("amount_supported", d.AmountSupported, false); err != nil {
			return err
		}
		return tg4Fail("amount_not_allowed", d.decisionAllowed(), false)
	case "TestAmountFromPreviousUserTurnCounts":
		v := base()
		v.Merchant = "Kopi Kenangan"
		v.TransactionAt = time.Date(2026, 9, 23, 15, 0, 0, 0, jk)
		st := newRecordState("kemarin")
		st.TurnContext = map[string]any{"recent_turns": []PublicTurn{{Role: "USER", Text: untrustedUser("kopi kenangan 25rb")}, {Role: "ASSISTANT", Text: "Tanggalnya kapan?"}}}
		d, err := proc.semanticDecisionForRecord(ctx, st, v, []string{"dining"}, false)
		if err != nil {
			return err
		}
		if err := tg4Fail("prev_amount_supported", d.AmountSupported, true); err != nil {
			return err
		}
		return tg4Fail("prev_amount_allowed", d.decisionAllowed(), true)
	case "TestModelDateAfterTodayStaysInReview":
		v := base()
		v.Merchant = "Sepatu"
		v.TransactionAt = time.Date(2026, 9, 25, 12, 0, 0, 0, jk)
		d, err := proc.semanticDecisionForRecord(ctx, newRecordState("sepatu 25rb 25 Desember"), v, []string{"dining"}, false)
		if err != nil {
			return err
		}
		if err := tg4Fail("future_date_supported", d.DateSupported, false); err != nil {
			return err
		}
		return tg4Fail("future_not_allowed", d.decisionAllowed(), false)
	}
	return fmt.Errorf("unknown tg4 single-pass case %s", c)
}

func tg4RenderCase(c string) error {
	widget := "00000000-0000-0000-0000-000000000000"
	switch c {
	case "TestEveryTelegramReviewKindIsOwnedByTheEngine":
		for _, rt := range reviewdec.TelegramReasons() {
			decision, ok := reviewdec.Preset(rt, "transaction", widget)
			if rt == missingAmountReviewType {
				decision, ok = reviewdec.Decision{ReasonCode: rt, MissingFacts: []string{"amount"}, AllowedActions: []string{"SET_AMOUNT", "IGNORE"}}, true
			}
			if !ok {
				return tearhost.Assert("engine_preset_"+rt, "no preset")
			}
			if err := tg4Fail("engine_owned_"+rt, engineOwnedType(rt), true); err != nil {
				return err
			}
			if _, ok := deriveStep(decision, rt, "context", guardSubject(rt)); !ok {
				return tearhost.Assert("engine_step_"+rt, "no step")
			}
		}
		return nil
	case "TestTransactionDatePromptAsksOneThingWithoutAFormat":
		decision, _ := reviewdec.Preset("MISSING_TRANSACTION_DATE", "transaction", widget)
		card := buildReviewCard(decision, "MISSING_TRANSACTION_DATE", "", reviewSubject{TransactionType: "EXPENSE"})
		if err := tg4Fail("date_mode", card.Mode, "step"); err != nil {
			return err
		}
		if err := tg4Contains("date_ask", card.Text(), transactionDateAsk); err != nil {
			return err
		}
		return tg4NotContains("date_no_format", card.Text(), "YYYY-MM-DD")
	case "TestPayslipReviewTypesCanProject":
		for _, kind := range []string{"PAYSLIP_CONFIRMATION", "MISSING_PAY_DATE"} {
			if err := tg4Fail("payslip_project_"+kind, TelegramCompletableReviewType(kind), true); err != nil {
				return err
			}
		}
		return nil
	case "TestActiveReasonsArePresetBacked":
		for _, rt := range producibleReviewTypes {
			if _, ok := reviewdec.Preset(rt, "transaction", widget); !ok {
				return tearhost.Assert("preset_"+rt, "no preset")
			}
		}
		return nil
	case "TestEveryOrdinaryAllowedActionHasATelegramLane":
		lanes := telegramReviewLanes()
		caps := map[string]bool{"IGNORE": true}
		for _, action := range reviewdomain.TelegramCompleteActions() {
			caps[action] = true
			if !lanes[action] {
				return tearhost.Assert("lane_"+action, "completable but no lane")
			}
		}
		for _, rt := range producibleReviewTypes {
			decision, ok := reviewdec.Preset(rt, "transaction", widget)
			if !ok {
				continue
			}
			for _, action := range decision.AllowedActions {
				if !caps[action] || !lanes[action] {
					return tearhost.Assert("lane_"+rt+"_"+action, "no capability")
				}
			}
		}
		return nil
	case "TestEveryProducedReviewTypeIsTelegramCompletable":
		for _, rt := range producibleReviewTypes {
			if err := tg4Fail("completable_"+rt, TelegramCompletableReviewType(rt), true); err != nil {
				return err
			}
		}
		return nil
	case "TestUnregisteredProducerFailsTheGate":
		const unreg = "TEST_ONLY_UNREGISTERED_REVIEW"
		for _, rt := range producibleReviewTypes {
			if rt == unreg {
				return tearhost.Assert("unreg_registered", unreg)
			}
		}
		if err := tg4Fail("unreg_completable", TelegramCompletableReviewType(unreg), false); err != nil {
			return err
		}
		_, ok := reviewdec.Preset(unreg, "transaction", widget)
		return tg4Fail("unreg_preset", ok, false)
	case "TestUnregisteredOrdinaryActionFailsTheGate":
		const dead = "TEST_ONLY_DEAD_END_ACTION"
		decision, ok := reviewdec.Preset("AMBIGUOUS_CATEGORY", "transaction", widget)
		if !ok {
			return tearhost.Assert("dead_preset", "lost preset")
		}
		decision.AllowedActions = append(append([]string(nil), decision.AllowedActions...), dead)
		lanes := telegramReviewLanes()
		rejected := false
		for _, action := range decision.AllowedActions {
			if !lanes[action] {
				rejected = action == dead
			}
		}
		return tg4Fail("dead_rejected", rejected, true)
	case "TestSuppliedContextIsKeptOnTheCard":
		for _, rt := range producibleReviewTypes {
			decision, ok := reviewdec.Preset(rt, "source_event", widget)
			if !ok {
				continue
			}
			card := buildReviewCard(decision, rt, "bespoke prompt", reviewSubject{})
			if card.State == "" {
				return tearhost.Assert("ctx_state_"+rt, "empty state")
			}
			if err := tg4Contains("ctx_prompt_"+rt, card.Text(), "bespoke prompt"); err != nil {
				return err
			}
		}
		return nil
	case "TestBankFactsCapability":
		return tg4Fail("bank_facts", TelegramCompletableReviewType("UNKNOWN_BANK_TEMPLATE"), true)
	case "TestEmptySummaryCardShowsItsTitleOnce":
		decision, ok := reviewdec.Preset("MISSING_TRANSACTION_DATE", "transaction", widget)
		if !ok {
			return tearhost.Assert("empty_preset", "no preset")
		}
		card := buildReviewCard(decision, "MISSING_TRANSACTION_DATE", "", reviewSubject{TransactionType: "EXPENSE"})
		if err := tg4Fail("empty_state", card.State, "AWAITING_DATE"); err != nil {
			return err
		}
		count := strings.Count(card.Text(), "🟡 "+transactionDateAsk)
		return tg4Fail("empty_title_once", count, 1)
	case "TestBankAccountChooserPaginatesBeyondEightItems":
		accounts := make([]reviewdomain.BankAccountChoice, 12)
		for i := range accounts {
			accounts[i] = reviewdomain.BankAccountChoice{ID: fmt.Sprintf("acc-%d", i), Name: fmt.Sprintf("Account %d", i)}
		}
		p0 := bankAccountChoicesMarkup(accounts, 0)
		if err := tg4Fail("page0_rows", len(p0.InlineKeyboard), 9); err != nil {
			return err
		}
		if err := tg4Fail("page0_first", p0.InlineKeyboard[0][0].CallbackData, "review:bank:acc-0"); err != nil {
			return err
		}
		if err := tg4Fail("page0_last", p0.InlineKeyboard[7][0].CallbackData, "review:bank:acc-7"); err != nil {
			return err
		}
		if err := tg4Fail("page0_pager_len", len(p0.InlineKeyboard[8]), 1); err != nil {
			return err
		}
		if err := tg4Fail("page0_pager", p0.InlineKeyboard[8][0].CallbackData, "review:bankpage:1"); err != nil {
			return err
		}
		p1 := bankAccountChoicesMarkup(accounts, 1)
		if err := tg4Fail("page1_rows", len(p1.InlineKeyboard), 5); err != nil {
			return err
		}
		if err := tg4Fail("page1_first", p1.InlineKeyboard[0][0].CallbackData, "review:bank:acc-8"); err != nil {
			return err
		}
		if err := tg4Fail("page1_last", p1.InlineKeyboard[3][0].CallbackData, "review:bank:acc-11"); err != nil {
			return err
		}
		if err := tg4Fail("page1_pager_len", len(p1.InlineKeyboard[4]), 1); err != nil {
			return err
		}
		if err := tg4Fail("page1_pager", p1.InlineKeyboard[4][0].CallbackData, "review:bankpage:0"); err != nil {
			return err
		}
		return nil
	}
	return fmt.Errorf("unknown tg4 render case %s", c)
}

func tg4DeliveryCase(c string) error {
	switch c {
	case "TestSendClassifiesTelegramRejections":
		cases := []struct {
			status     int
			body       string
			permanent  bool
			retryAfter time.Duration
		}{
			{http.StatusBadRequest, `{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`, true, 0},
			{http.StatusForbidden, `{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`, true, 0},
			{http.StatusTooManyRequests, `{"ok":false,"error_code":429,"description":"Too Many Requests: retry after 17","parameters":{"retry_after":17}}`, false, 17 * time.Second},
			{http.StatusBadGateway, `{"ok":false,"description":"Bad Gateway"}`, false, 0},
			{http.StatusUnauthorized, `{"ok":false,"description":"Unauthorized"}`, false, 0},
		}
		for i, tc := range cases {
			tc := tc
			fake, err := tg4NewFakeBot(func(string) (int, string) { return tc.status, tc.body })
			if err != nil {
				return err
			}
			_, sendErr := fake.bot.Send(context.Background(), SendPayload{ChatID: 1, Text: "halo"})
			fake.close()
			var apiErr *APIError
			if !errors.As(sendErr, &apiErr) {
				return tearhost.Assert(fmt.Sprintf("send_class_%d", i), fmt.Sprint(sendErr))
			}
			if err := tg4Fail(fmt.Sprintf("send_status_%d", i), apiErr.StatusCode, tc.status); err != nil {
				return err
			}
			if err := tg4Fail(fmt.Sprintf("send_perm_%d", i), apiErr.Permanent(), tc.permanent); err != nil {
				return err
			}
			if err := tg4Fail(fmt.Sprintf("send_retry_%d", i), apiErr.RetryAfter(), tc.retryAfter); err != nil {
				return err
			}
			if strings.Contains(sendErr.Error(), "token") {
				return tearhost.Assert(fmt.Sprintf("send_leak_%d", i), sendErr.Error())
			}
			if err := tg4True(fmt.Sprintf("send_desc_%d", i), apiErr.Description != ""); err != nil {
				return err
			}
		}
		return nil
	case "TestEditOutcomeClassification":
		notModified := &APIError{StatusCode: 400, Description: "Bad Request: message is not modified: specified new message content and reply markup are exactly the same"}
		if err := tg4Fail("edit_notmod", editNotModified(notModified), true); err != nil {
			return err
		}
		if err := tg4Fail("edit_notmod_unreach", editUnreachable(notModified), false); err != nil {
			return err
		}
		if err := tg4Fail("edit_blocked", editUnreachable(&APIError{StatusCode: 403, Description: "Forbidden: bot was blocked by the user"}), true); err != nil {
			return err
		}
		cannotEdit := &APIError{StatusCode: 400, Description: "Bad Request: message can't be edited"}
		if err := tg4Fail("edit_cannot_notmod", editNotModified(cannotEdit), false); err != nil {
			return err
		}
		if err := tg4Fail("edit_cannot_unreach", editUnreachable(cannotEdit), false); err != nil {
			return err
		}
		if err := tg4Fail("edit_cannot_rejected", editRejected(cannotEdit), true); err != nil {
			return err
		}
		if err := tg4Fail("edit_429_rejected", editRejected(&APIError{StatusCode: 429}), false); err != nil {
			return err
		}
		return tg4Fail("edit_transport_rejected", editRejected(errors.New("edit Telegram message failed")), false)
	case "TestDescribeReviewOutcome":
		cases := []struct{ status, action, resolver, category, transaction, want string }{
			{"OPEN", "", "", "", "NEEDS_REVIEW", ""},
			{"RESOLVED", "TELEGRAM_CONFIRM", "Rina", "Makan", "CONFIRMED", "disimpan sebagai Makan oleh Rina"},
			{"RESOLVED", "IGNORE", "Budi", "", "IGNORED", "diabaikan oleh Budi"},
			{"RESOLVED", "NO_LONGER_APPLICABLE", "Budi", "", "CONFIRMED", "ditutup otomatis karena tidak lagi berlaku"},
			{"RESOLVED", "SET_WEALTH_ACCOUNT", "", "", "", "diselesaikan"},
			{"CANCELLED", "", "", "", "", "ditutup"},
		}
		for i, tc := range cases {
			if err := tg4Fail(fmt.Sprintf("describe_%d", i), describeReviewOutcome(tc.status, tc.action, tc.resolver, tc.category, tc.transaction), tc.want); err != nil {
				return err
			}
		}
		if err := tg4Fail("closure_resolved", reviewClosureNote("RESOLVED", "disimpan sebagai Makan oleh Rina"), "✅ Kartu ini sudah selesai: disimpan sebagai Makan oleh Rina."); err != nil {
			return err
		}
		return tg4Contains("closure_expired", reviewClosureNote("EXPIRED", ""), "Kotak Tinjauan")
	}
	return fmt.Errorf("unknown tg4 delivery case %s", c)
}

func tg4AlbumCase(c string) error {
	cases := []struct {
		name      string
		pages     int
		pageBytes int64
		size      int64
		want      bool
	}{
		{"first page", 0, 0, 1024, false},
		{"ninth page", 8, 1024, 1024, false},
		{"tenth page", 9, 1024, 1024, false},
		{"eleventh page", 10, 1024, 1024, true},
		{"far beyond limit", 25, 1024, 1024, true},
		{"bytes stay within budget", 3, MaxAlbumBytes - 1024, 1024, false},
		{"bytes exceed budget", 3, MaxAlbumBytes, 1, true},
		{"page limit before byte limit", 10, 0, 1, true},
	}
	for i, tc := range cases {
		if err := tg4Fail(fmt.Sprintf("album_%d", i), albumPageOverflow(tc.pages, tc.pageBytes, tc.size), tc.want); err != nil {
			return err
		}
	}
	return nil
}

func tg4AnalyticsCase(c string) error {
	catalog := map[string]bool{}
	for _, tool := range AgentFinanceTools(nil, false, false) {
		catalog[tool.Name] = true
	}
	for _, tool := range analyticscore.Tools() {
		class, known := agentToolClassFor(tool.Name)
		if !known || class != agentToolRead {
			return tearhost.Assert("analytics_class_"+tool.Name, fmt.Sprint(class, known))
		}
		if !catalog[tool.Name] {
			return tearhost.Assert("analytics_catalog_"+tool.Name, "missing")
		}
		raw := `{"cycle_start":"2026-08-01"}`
		if _, ok := tool.Parameters["properties"].(map[string]any)["category_ref"]; ok {
			raw = `{"cycle_start":"2026-08-01","category_ref":"category.1"}`
		}
		if _, err := ValidateNativeToolCall(gateway.ToolCall{Name: tool.Name, Arguments: json.RawMessage(raw)}); err != nil {
			return tearhost.Assert("analytics_valid_"+tool.Name, err.Error())
		}
	}
	if _, err := ValidateNativeToolCall(gateway.ToolCall{Name: "get_cycle_overview", Arguments: json.RawMessage(`{"cycle_start":"2026-08-01","household_id":"other"}`)}); err == nil {
		return tearhost.Assert("analytics_unknown_arg", "accepted")
	}
	if _, err := ValidateNativeToolCall(gateway.ToolCall{Name: "execute_sql", Arguments: json.RawMessage(`{"cycle_start":null}`)}); err == nil {
		return tearhost.Assert("analytics_unexposed", "accepted")
	}
	return tg4Fail("analytics_mutation", analyticscore.IsRead("record_transaction"), false)
}

func tg4CardStepsCase(c string) error {
	for _, rt := range reviewdec.TelegramReasons() {
		for _, kind := range bindingKindsFor(rt) {
			for _, state := range conversationStatesFor(kind, rt) {
				card := agentReviewBinding{Kind: kind, ReviewType: rt, ConversationState: state, TargetID: "x", ReviewRequestID: "r"}
				if _, ok := stepForBinding(card); !ok {
					return tearhost.Assert("step_"+rt+"_"+kind+"_"+state, "no step")
				}
			}
		}
	}
	return nil
}

func init() {
	tearTests = append(tearTests,
		tg4PureDef("tg4-timeouts", []string{"TestAgentTimeoutsCoverTheWholePhaseChain", "TestIsModelTimeoutKeysOnTheTypedSentinelNotMessageText", "TestAgentLoopReturnsARecognizableModelTimeout", "TestTerminalErrorIsPermanentAndKeepsItsCause", "TestAnExpiredCategoryRefBecomesAToolResultTheModelCanActOn", "TestTerminalTextFailurePreservesCause", "TestTextFailurePolicyBoundsRetriesByClass"}, tg4TimeoutsCase, false),
		tg4PureDef("tg4-singlepass", []string{"TestDirectAcceptanceNeedsNoReplay", "TestCategoryResidualIsRecordedAndNotConfirmed", "TestTypedSemanticDateDoesNotNeedLexicalProof", "TestSelfDeclaredAmbiguousExtractionCannotDirectConfirm", "TestPostGenerativeAutoConfirmSwitchParksReview", "TestModelAmountMustAppearInUserText", "TestAmountFromPreviousUserTurnCounts", "TestModelDateAfterTodayStaysInReview"}, tg4SinglePassCase, false),
		tg4PureDef("tg4-render", []string{"TestEveryTelegramReviewKindIsOwnedByTheEngine", "TestTransactionDatePromptAsksOneThingWithoutAFormat", "TestPayslipReviewTypesCanProject", "TestActiveReasonsArePresetBacked", "TestEveryOrdinaryAllowedActionHasATelegramLane", "TestEveryProducedReviewTypeIsTelegramCompletable", "TestUnregisteredProducerFailsTheGate", "TestUnregisteredOrdinaryActionFailsTheGate", "TestSuppliedContextIsKeptOnTheCard", "TestBankFactsCapability", "TestEmptySummaryCardShowsItsTitleOnce", "TestBankAccountChooserPaginatesBeyondEightItems"}, tg4RenderCase, false),
		tg4PureDef("tg4-delivery", []string{"TestSendClassifiesTelegramRejections", "TestEditOutcomeClassification", "TestDescribeReviewOutcome"}, tg4DeliveryCase, false),
		tg4PureDef("tg4-album", []string{"TestAlbumPageOverflow"}, tg4AlbumCase, true),
		tg4PureDef("tg4-analytics", []string{"TestTelegramExposesSharedAnalyticalReadTools"}, tg4AnalyticsCase, false),
		tg4PureDef("tg4-cardsteps", []string{"TestEveryTelegramReviewKindHasAStepInEveryStateTheEngineLeavesItIn"}, tg4CardStepsCase, false),
	)
}
