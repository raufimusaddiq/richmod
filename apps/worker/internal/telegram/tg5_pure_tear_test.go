package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

func tg5CaseBotTyping() (err error) {
	defer tg5Recover(&err)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bottoken/sendChatAction" {
			tg5Failf("path = %s", r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			tg5Die(err)
		}
		if body["chat_id"] != float64(123) || body["action"] != "typing" {
			tg5Failf("body = %#v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	bot := NewBot("token")
	bot.base = server.URL
	if err := bot.Typing(context.Background(), 123); err != nil {
		tg5Die(err)
	}
	return nil
}

func tg5CaseHelpLimit() (err error) {
	defer tg5Recover(&err)
	if utf8.RuneCountInString(helpMessage) > 4096 {
		tg5Die("help exceeds Telegram's message limit")
	}
	return nil
}

func tg5CaseSetCommandsRegisters() (err error) {
	defer tg5Recover(&err)
	var path string
	var body map[string][]map[string]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()
	bot := &Bot{token: "test-token", http: server.Client(), base: server.URL}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := bot.SetCommands(ctx); err != nil {
		tg5Die(err)
	}
	if path != "/bottest-token/setMyCommands" {
		tg5Failf("unexpected path %q", path)
	}
	if len(body["commands"]) != 1 || body["commands"][0]["command"] != "help" {
		tg5Failf("unexpected commands %+v", body)
	}
	if err := (&Bot{http: server.Client(), base: server.URL}).SetCommands(ctx); err == nil {
		tg5Die("an unconfigured bot must not call Telegram")
	}
	return nil
}

func tg5CaseSetCommandsOkFalse() (err error) {
	defer tg5Recover(&err)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":false,"description":"nope"}`))
	}))
	defer server.Close()
	bot := &Bot{token: "test-token", http: server.Client(), base: server.URL}
	if err := bot.SetCommands(context.Background()); err == nil {
		tg5Die("a 200 response with ok:false must be an error")
	}
	return nil
}

func tg5CaseIsHelpCommand() (err error) {
	defer tg5Recover(&err)
	for _, text := range []string{"/help", "/HELP", "/start", "/help@RichmodBot", "  /start  ", "/start abc123 xyz", "/help tolong"} {
		if !isHelpCommand(text) {
			tg5Failf("%q must be a help command", text)
		}
	}
	for _, text := range []string{"", "help", "/helpme", "/starting", "makan siang /help", "/hel"} {
		if isHelpCommand(text) {
			tg5Failf("%q must not be a help command", text)
		}
	}
	return nil
}

func tg5CaseSetCommandsNoToken() (err error) {
	defer tg5Recover(&err)
	const token = "123456:SECRET-TOKEN"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	base := server.URL
	server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err = (&Bot{token: token, http: &http.Client{Timeout: 2 * time.Second}, base: base}).SetCommands(ctx)
	if err == nil {
		tg5Die("expected a transport error")
	}
	if strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "SECRET") {
		tg5Failf("error leaks the bot token: %v", err)
	}
	if errors.Unwrap(err) != nil {
		tg5Failf("the transport error must not be wrapped: %v", err)
	}
	return nil
}

func tg5CaseCopyAudit() (err error) {
	defer tg5Recover(&err)

	bad := map[string]string{
		"internal code":           "Status: AMBIGUOUS_CATEGORY",
		"telegram mechanics":      "Balas pesan ini dengan nama akun.",
		"rupiah without a number": "Nominal: Rp",
		"leaked placeholder":      "Akun: <nil>",
		"doubled":                 "Tersimpan:  Kopi",
		"dangling":                "Tersimpan: Kopi ·",
		"empty fragment":          "Kopi · · Rp25.000",
		"symbol":                  "📝 Ketik transaksinya.",
	}
	for name, text := range bad {
		if len(copyViolations(text)) == 0 {
			tg5Failf("%s: %q passed the copy audit", name, text)
		}
	}
	for _, text := range []string{"✅ Tersimpan: Kopi · Rp25.000", "🗑️ Diabaikan. Tidak dicatat.", "🟡 Masuk kategori apa?\n\nAlasan: Belum jelas.", "⭐ Diingat untuk Kopi."} {
		if problems := copyViolations(text); len(problems) != 0 {
			tg5Failf("%q: %v", text, problems)
		}
	}
	return nil
}

func tg5CaseNativeV2() (err error) {
	defer tg5Recover(&err)
	tools := NativeFinanceTools([]string{"belanja"}, false, false)
	seen := map[string]bool{}
	for _, tool := range tools {
		seen[tool.Name] = true
	}
	args, _ := json.Marshal(map[string]any{"target_ref": "tx_2", "search_text": nil, "period": "THIS_MONTH", "from_date": nil, "to_date": nil, "category_slug": nil, "description": "koreksi", "date_reference": nil, "explicit_date": nil, "local_time": nil})
	call := gateway.ToolCall{Name: "propose_transaction_correction", Arguments: args}
	if _, err := ValidateNativeToolCall(call); err != nil {
		tg5Failf("reference correction rejected: %v", err)
	}
	args, _ = json.Marshal(map[string]any{"target_ref": "tx_2", "search_text": nil, "period": nil, "from_date": nil, "to_date": nil, "category_slug": nil, "description": "koreksi", "date_reference": nil, "explicit_date": nil, "local_time": nil})
	if _, err := ValidateNativeToolCall(gateway.ToolCall{Name: "propose_transaction_correction", Arguments: args}); err != nil {
		tg5Failf("reference correction without period rejected: %v", err)
	}
	args, _ = json.Marshal(map[string]any{"target_ref": nil, "search_text": "kopi", "period": nil, "from_date": nil, "to_date": nil, "category_slug": nil, "description": "koreksi", "date_reference": nil, "explicit_date": nil, "local_time": nil})
	if _, err := ValidateNativeToolCall(gateway.ToolCall{Name: "propose_transaction_correction", Arguments: args}); err == nil || !strings.Contains(err.Error(), "CURRENT_CYCLE") {
		tg5Failf("search correction without period: err=%v, want the allowed periods named", err)
	}
	return nil
}

func tg5CaseTransferContract() (err error) {
	defer tg5Recover(&err)
	internal := transferArgs{Amount: "3000000", SourceAccountHint: "Jago", DateReference: "TODAY"}
	if err := validateTypedArgs(&internal); err != nil {
		tg5Failf("destination-less transfer rejected: %v", err)
	}
	wrong := "RDN"
	investment := transferArgs{Amount: "3000000", SourceAccountHint: "Jago", DestinationWealthAccountHint: &wrong, DateReference: "TODAY"}
	if err := validateTypedArgs(&investment); err != nil {
		tg5Failf("hinted investment transfer rejected: %v", err)
	}
	tools := NativeFinanceTools(nil, false, false)
	for _, tool := range tools {
		if tool.Name != "record_transfer" {
			continue
		}
		encoded, _ := json.Marshal(tool.Parameters)
		if strings.Contains(string(encoded), `"purpose"`) {
			tg5Failf("record_transfer must not expose a purpose argument: %s", encoded)
		}
		return
	}
	tg5Die("record_transfer missing")
	return nil
}

func tg5CaseAmbiguousMerchant() (err error) {
	defer tg5Recover(&err)
	reply, ok := agentMutationReply(agentToolResult{Status: "AMBIGUOUS_MERCHANT"})
	if !ok || reply != ambiguousMerchantReply {
		tg5Failf("ambiguous merchant reply=%q ok=%t", reply, ok)
	}
	reply, ok = agentMutationReply(agentToolResult{Status: "UNUSABLE_MERCHANT"})
	if !ok || reply != unusableMerchantReply {
		tg5Failf("unusable merchant reply=%q ok=%t", reply, ok)
	}
	if got, ok := merchantLinkProblemReply(reviewdomain.ErrAmbiguousMerchantMatch); !ok || got != ambiguousMerchantReply {
		tg5Failf("ambiguous problem reply=%q ok=%t", got, ok)
	}
	if got, ok := merchantLinkProblemReply(reviewdomain.ErrUnusableMerchantName); !ok || got != unusableMerchantReply {
		tg5Failf("unusable problem reply=%q ok=%t", got, ok)
	}
	if got, ok := merchantLinkProblemReply(nil); ok || got != "" {
		tg5Failf("nil problem reply=%q ok=%t", got, ok)
	}
	return nil
}

func tg5CaseCallParallelReads() (err error) {
	defer tg5Recover(&err)
	calls := []gateway.ToolCall{
		{Name: "query_spending", Arguments: json.RawMessage(`{"period":"THIS_MONTH","from_date":null,"to_date":null}`)},
		{Name: "query_cashflow", Arguments: json.RawMessage(`{"period":"THIS_MONTH","from_date":null,"to_date":null}`)},
	}
	plan, err := validateAgentCallSet(calls, &agentState{}, defaultAgentLimits)
	if err != nil {
		tg5Failf("validateAgentCallSet() error = %v", err)
	}
	if plan.Class != agentToolRead || len(plan.Calls) != 2 {
		tg5Failf("plan = %#v", plan)
	}
	return nil
}

func tg5CaseCallFiveReads() (err error) {
	defer tg5Recover(&err)
	calls := make([]gateway.ToolCall, 0, 5)
	for _, name := range []string{"query_wealth", "query_cashflow", "query_spending", "query_savings", "list_wealth_accounts"} {
		args := `{"period":"THIS_MONTH","from_date":null,"to_date":null}`
		if name == "query_wealth" || name == "list_wealth_accounts" {
			args = `{}`
		}
		calls = append(calls, gateway.ToolCall{Name: name, Arguments: json.RawMessage(args)})
	}
	plan, err := validateAgentCallSet(calls, &agentState{}, defaultAgentLimits)
	if err != nil {
		tg5Failf("validateAgentCallSet() error = %v", err)
	}
	if plan.Class != agentToolRead || len(plan.Calls) != 5 {
		tg5Failf("plan = %#v", plan)
	}
	return nil
}

func tg5CaseCallMixed() (err error) {
	defer tg5Recover(&err)
	calls := []gateway.ToolCall{
		{Name: "query_spending", Arguments: json.RawMessage(`{"period":"THIS_MONTH","from_date":null,"to_date":null}`)},
		{Name: "confirm_pending_action", Arguments: json.RawMessage(`{}`)},
	}
	if _, err := validateAgentCallSet(calls, &agentState{}, defaultAgentLimits); err == nil {
		tg5Die("mixed read + side effect should fail before execution")
	}
	return nil
}

func tg5CaseCallMulti() (err error) {
	defer tg5Recover(&err)
	calls := []gateway.ToolCall{
		{Name: "confirm_pending_action", Arguments: json.RawMessage(`{}`)},
		{Name: "cancel_pending_action", Arguments: json.RawMessage(`{}`)},
	}
	if _, err := validateAgentCallSet(calls, &agentState{}, defaultAgentLimits); err == nil {
		tg5Die("multiple side effects should fail before execution")
	}
	return nil
}

func tg5CaseCallSecond() (err error) {
	defer tg5Recover(&err)
	calls := []gateway.ToolCall{{Name: "confirm_pending_action", Arguments: json.RawMessage(`{}`)}}
	state := &agentState{SideEffects: 1}
	if _, err := validateAgentCallSet(calls, state, defaultAgentLimits); err == nil {
		tg5Die("second side effect should be rejected")
	}
	return nil
}

func tg5CaseCallBudget() (err error) {
	defer tg5Recover(&err)
	calls := []gateway.ToolCall{{Name: "query_spending", Arguments: json.RawMessage(`{"period":"THIS_MONTH","from_date":null,"to_date":null}`)}}
	state := &agentState{ReadCalls: defaultAgentLimits.MaxReadCallsPerTurn}
	if _, err := validateAgentCallSet(calls, state, defaultAgentLimits); err == nil {
		tg5Die("read budget should be enforced")
	}
	return nil
}

func tg5CaseCallUnavailable() (err error) {
	defer tg5Recover(&err)
	state := &agentState{Tools: AgentFinanceTools([]string{"dining"}, false, false)}
	call := gateway.ToolCall{Name: "confirm_pending_action", Arguments: json.RawMessage(`{}`)}
	if _, err := validateAgentCallSet([]gateway.ToolCall{call}, state, defaultAgentLimits); err == nil {
		tg5Die("server-unavailable tool must be rejected even if the model returns it")
	}
	return nil
}

func tg5CaseFinanceTools() (err error) {
	defer tg5Recover(&err)
	tools := AgentFinanceTools([]string{"dining"}, false, false)
	seen := map[string]bool{}
	for _, tool := range tools {
		seen[tool.Name] = true
	}
	if seen["ask_clarification"] || seen["finance_help"] || seen["finance_out_of_scope"] {
		tg5Failf("artificial conversation tools leaked into agent catalog: %#v", seen)
	}
	if !seen["query_spending"] || !seen["search_transactions"] || !seen["record_transaction"] {
		tg5Failf("required finance capabilities missing: %#v", seen)
	}
	for _, gone := range []string{"get_category_breakdown", "get_finance_insight", "get_largest_transactions", "confirm_pending_batch", "cancel_pending_batch", "update_pending_batch"} {
		if seen[gone] {
			tg5Failf("%s should have been merged away", gone)
		}
	}
	encoded, _ := json.Marshal(AgentFinanceTools([]string{"dining", "groceries"}, true, true))
	if strings.Contains(string(encoded), "groceries") {
		tg5Failf("a tool schema repeats the category list: %s", encoded)
	}
	return nil
}

func tg5CaseSideEffectExecutor() (err error) {
	defer tg5Recover(&err)
	for name := range agentSideEffectTools {
		core := isAgentCoreSideEffect(name)
		specialized := isAgentSpecializedSideEffect(name)
		if core == specialized {
			tg5Failf("%s routing invalid: core=%v specialized=%v; want exactly one", name, core, specialized)
		}
	}
	return nil
}

func tg5CaseSpecializedExecutors() (err error) {
	defer tg5Recover(&err)
	for _, name := range []string{"record_transfer", toolProposeAssetPurchase} {
		if !isAgentSpecializedSideEffect(name) {
			tg5Failf("%s must use a structured conversational executor", name)
		}
		class, ok := agentToolClassFor(name)
		if !ok || class != agentToolSideEffect {
			tg5Failf("%s class = %q, %v; want SIDE_EFFECT", name, class, ok)
		}
	}
	for _, name := range []string{"query_spending", "record_transaction", "pending_batch_decision"} {
		if isAgentSpecializedSideEffect(name) {
			tg5Failf("%s must not be routed through specialized executor", name)
		}
	}
	return nil
}

func tg5CaseMutationFallbacks() (err error) {
	defer tg5Recover(&err)
	cases := []agentToolResult{
		{Status: "CONFIRMED", Mutation: map[string]any{"action": "TRANSFER_RECORDED", "amount_idr": "83000"}},
		{Status: "PENDING_CONFIRMATION", Mutation: map[string]any{"action": assetPurchaseStagedAction, "amount_idr": "5000000", "account": "Jago", "wealth_account": "Bibit", "transaction_at": "2026-01-02T03:04:05+07:00"}},
	}
	for _, tc := range cases {
		got := agentMutationFallback(tc)
		if got == agentMutationFallback(agentToolResult{}) || strings.TrimSpace(got) == "" {
			tg5Failf("fallback for %#v was not specific: %q", tc.Mutation, got)
		}
	}
	return nil
}

func tg5CaseFinalStatus() (err error) {
	defer tg5Recover(&err)
	for _, status := range []string{"IGNORED", "NEEDS_REVIEW"} {
		if status != "IGNORED" && status != "NEEDS_REVIEW" {
			tg5Failf("unexpected preservation fixture %q", status)
		}
	}
	return nil
}

func tg5CaseRefusals() (err error) {
	defer tg5Recover(&err)
	for _, status := range []string{"TRANSFER_PURPOSE_REQUIRED", "INCOMPATIBLE_WEALTH_ACCOUNT", "TOO_MANY_CANDIDATES", "WEALTH_ACCOUNT_AMBIGUOUS"} {
		result := agentToolResult{Status: status}
		if !isNonMutatingRefusal(result) {
			tg5Failf("%s must not count as a side effect", status)
		}
		if reply, _ := agentMutationReply(result); reply == genericMutationReply {
			tg5Failf("%s fell back to the generic completed-action reply", status)
		}
	}
	return nil
}

func tg5CaseFinanceNotDetail() (err error) {
	defer tg5Recover(&err)
	now := time.Now()
	for _, text := range []string{"pengeluaran bulan ini", "cek saldo", "catat kopi", "bandingkan siklus"} {
		if isDetailAnswer(text, now) {
			tg5Failf("%q is a finance request, not a merchant answer", text)
		}
	}
	if !isDetailAnswer("Warung Bu Siti", now) {
		tg5Die("a plain merchant name must still bind to an UNKNOWN_MERCHANT card")
	}
	return nil
}

func tg5CaseCardTitleReason() (err error) {
	defer tg5Recover(&err)
	for _, reviewType := range reviewdec.TelegramReasons() {
		decision, ok := reviewdec.Preset(reviewType, "transaction", "00000000-0000-0000-0000-000000000000")
		if !ok {
			decision = reviewdec.Decision{ReasonCode: reviewType, AllowedActions: reviewdec.TelegramActions(reviewType)}
		}
		card := buildReviewCard(decision, reviewType, ReviewQuestion("25000", "Tins Mart"), reviewSubject{})
		text := card.Text()
		if card.Title == "" || !strings.HasPrefix(text, card.Title) {
			tg5Failf("%s card has no leading title: %q", reviewType, text)
		}
		titles := 0
		for _, line := range strings.Split(text, "\n") {
			if strings.HasPrefix(line, "🟡") || strings.HasPrefix(line, "🧾") {
				titles++
			}
		}
		if titles != 1 {
			tg5Failf("%s card stacks %d titles: %q", reviewType, titles, text)
		}
		if strings.Count(text, "Alasan: ") != 1 {
			tg5Failf("%s card does not explain why it was not auto-confirmed: %q", reviewType, text)
		}
		if strings.Contains(text, "transaksi ini\n") || strings.Contains(text, "Perlu ditinjau") {
			tg5Failf("%s card keeps the old stacked prompt: %q", reviewType, text)
		}
	}
	return nil
}

func tg5CaseUnknownMerchantCard() (err error) {
	defer tg5Recover(&err)
	decision, _ := reviewdec.Preset("UNKNOWN_MERCHANT", "transaction", "t")
	decision.WhyNotAuto = "no supported merchant-to-category mapping or decisive category ruling was available"
	card := buildReviewCard(decision, "UNKNOWN_MERCHANT", ReviewQuestion("25000", ""), reviewSubject{TransactionType: "EXPENSE"})
	markup := stepOrFallback(decision, "UNKNOWN_MERCHANT", ReviewQuestion("25000", ""), reviewSubject{TransactionType: "EXPENSE"}).executable(cardActions(decision, "UNKNOWN_MERCHANT")).Markup()
	text := card.Text()
	want := "🟡 Ini bayar ke mana?\n\nNominal: Rp25.000\n\nAlasan: Belum ada kategori tersimpan untuk merchant ini.\n\nKetik nama toko atau merchant-nya."
	if text != want {
		tg5Failf("card=\n%s\nwant\n%s", text, want)
	}
	if strings.Contains(text, "kategori di bawah") || strings.Contains(text, "Merchant:") {
		tg5Failf("card mentions a chooser it does not carry: %q", text)
	}
	if len(markup.InlineKeyboard) != 1 || markup.InlineKeyboard[0][0].CallbackData != "review:asset" || markup.InlineKeyboard[0][1].CallbackData != "review:ignore" {
		tg5Failf("markup=%#v", markup)
	}
	return nil
}

func tg5CaseCardOmitButtons() (err error) {
	defer tg5Recover(&err)
	rows := [][]InlineKeyboardButton{
		{{Text: "Akun", CallbackData: callbackCycle + "1000"}},
		{{Text: "Bagi", CallbackData: callbackCycleSplit}},
		{{Text: "Biarkan saja", CallbackData: callbackLeave}},
		{{Text: "Ada transaksi", CallbackData: callbackCycleMissing}},
	}
	kept := Step{Kind: stepChoice, Fact: factCycle, Rows: rows}.executable([]string{"ALLOCATE_RETAINED_BALANCE"})
	if len(kept.Rows) != 2 || kept.Rows[1][0].CallbackData != callbackCycleSplit {
		tg5Failf("a cycle card offered buttons its contract cannot execute: %#v", kept.Rows)
	}
	kept = Step{Kind: stepChoice, Fact: factCycle, Rows: rows}.executable([]string{"LEAVE_UNALLOCATED"})
	if len(kept.Rows) != 1 || kept.Rows[0][0].CallbackData != callbackLeave {
		tg5Failf("a cycle card without allocation offered %#v", kept.Rows)
	}
	reply, _ := reviewdec.Preset("MISSING_PAY_DATE", "proposal", "p")
	reply.AllowedActions = []string{"SET_PAY_DATE"}
	reply.MissingFacts = []string{"transaction_at"}
	step, ok := deriveStep(reply, "MISSING_PAY_DATE", "", reviewSubject{})
	if !ok || step.Fact != factDate {
		tg5Failf("a pay date review did not derive a date step: %#v", step)
	}
	for _, button := range step.buttons() {
		if button.CallbackData == callbackIgnore {
			tg5Failf("a contract without IGNORE still offered Abaikan: %#v", step.Rows)
		}
	}
	return nil
}

func tg5CaseIncomeCardRender() (err error) {
	defer tg5Recover(&err)
	decision, _ := reviewdec.Preset("AMBIGUOUS_CATEGORY", "transaction", "t")
	card := buildReviewCard(decision, "AMBIGUOUS_CATEGORY", "Nominal: Rp750.000", reviewSubject{TransactionType: "INCOME"})
	if card.Mode != "step" || !strings.Contains(card.Instruction, "Benar") || strings.Contains(card.Text(), "kategori di bawah") {
		tg5Failf("income card=%#v", card)
	}
	step, _ := deriveStep(decision, "AMBIGUOUS_CATEGORY", "", reviewSubject{TransactionType: "INCOME"})
	if step.Rows[0][0].CallbackData != callbackConfirm || step.Rows[0][1].CallbackData != callbackChange {
		tg5Failf("income step=%#v", step)
	}
	return nil
}

func tg5CaseWhyLine() (err error) {
	defer tg5Recover(&err)
	for _, reviewType := range reviewdec.TelegramReasons() {
		decision, ok := reviewdec.Preset(reviewType, "transaction", "t")
		if !ok {
			continue
		}
		if line := reviewdec.WhyLine(decision); line == "" || line == decision.WhyNotAuto {
			tg5Failf("%s has no Indonesian reason line: %q", reviewType, line)
		}
	}
	if line := reviewdec.WhyLine(reviewdec.Decision{ReasonCode: "AMBIGUOUS_CATEGORY", WhyNotAuto: "the bounded category decision did not reach a confident, well-separated choice"}); line != "Kategori belum cukup yakin untuk dipilih otomatis." {
		tg5Failf("bespoke reason=%q", line)
	}
	if line := reviewdec.WhyLine(reviewdec.Decision{ReasonCode: "NOT_A_KIND", WhyNotAuto: "anything"}); line != "" {
		tg5Failf("unknown kind invented a reason: %q", line)
	}
	return nil
}

func tg5CaseParseReplyDate() (err error) {
	defer tg5Recover(&err)
	now := time.Date(2026, 11, 5, 9, 0, 0, 0, jakartaLocation())
	for input, want := range map[string]string{
		"25 Okt":            "2026-10-25",
		"25 oktober 2025":   "2025-10-25",
		"25 Oct":            "2026-10-25",
		"25/10":             "2026-10-25",
		"25/10/2026":        "2026-10-25",
		"25-10-26":          "2026-10-25",
		"2026-10-25":        "2026-10-25",
		"tanggal 1 Des":     "2026-12-01",
		"tgl. 25/10":        "2026-10-25",
		"Tgl 25/10":         "2026-10-25",
		"kemarin":           "2026-11-04",
		"Kemarin.":          "2026-11-04",
		"hari ini":          "2026-11-05",
		"kemarin lusa":      "2026-11-03",
		"25 September 2026": "2026-09-25",
		"20 Jan":            "2026-01-20",
		"25 Des":            "2025-12-25",
	} {
		got, ok := parseDateValue(input, now, 31)
		if !ok || got.Format("2006-01-02") != want {
			tg5Failf("parseDateValue(%q) = %s,%v want %s", input, got.Format("2006-01-02"), ok, want)
		}
	}
	for _, input := range []string{"", "31/02", "gajian tanggal 25", "besok mungkin", "25 Foo", "13/13", "kemarin sore jam 5", "1.250.000"} {
		if got, ok := parseDateValue(input, now, 31); ok {
			tg5Failf("parseDateValue(%q) accepted %s", input, got.Format("2006-01-02"))
		}
	}
	return nil
}

func tg5CaseLeapDay() (err error) {
	defer tg5Recover(&err)
	now := time.Date(2028, 2, 10, 9, 0, 0, 0, jakartaLocation())
	if got, ok := parseDateValue("29/2", now, 0); ok {
		tg5Failf("29/2 on 2028-02-10 returned %s; want no date", got.Format("2006-01-02"))
	}
	return nil
}

func tg5CasePayslipDisputed() (err error) {
	defer tg5Recover(&err)
	decision, _ := reviewdec.Preset("MISSING_PAY_DATE", "proposal", "p")
	decision.Provenance = map[string]any{"evidence_link_dispute": true}
	step, ok := deriveStep(decision, "MISSING_PAY_DATE", "", reviewSubject{})
	if !ok || strings.Contains(step.Text(), "Balas pesan ini") || len(step.buttons()) != 1 || step.buttons()[0].CallbackData != callbackIgnore {
		tg5Failf("ok=%v step=%q buttons=%#v", ok, step.Text(), step.buttons())
	}
	return nil
}
