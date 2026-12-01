package telegram

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

type stepEngineFlow struct {
	kind, reviewType, merchantID string
	reachable                    []string
}

var stepEngineFlows = map[string]stepEngineFlow{
	"payslip": {
		kind: cardKindProposal, reviewType: "PAYSLIP_CONFIRMATION",
		reachable: []string{"DETAIL", "DATE", "DONE"},
	},
	"bank": {
		kind: "BANK_FACTS", reviewType: bankReviewType,
		reachable: []string{"AMOUNT", "DATE", "BANK_ACCOUNT", "CONFIRMATION", "DONE", "QUEUED"},
	},
	"screenshot": {
		kind: cardKindProposal, reviewType: missingAmountReviewType,
		reachable: []string{"AMOUNT", "CONFIRMATION", "DONE"},
	},
	"facts": {
		kind: "TRANSACTION", reviewType: "UNKNOWN_MERCHANT", merchantID: "m1",
		reachable: []string{"DATE", "MERCHANT", "CATEGORY", "DONE"},
	},
	"cycle": {
		kind: "CYCLE_RESIDUAL", reviewType: cycleReviewType,
		reachable: []string{"DETAIL", "CYCLE_ACCOUNT", "CYCLE_AMOUNT", "DONE"},
	},
	"evidence": {
		kind: cardKindEvidence, reviewType: "CONFLICTING_EVIDENCE",
		reachable: []string{"DETAIL", "CONFIRMATION", "DONE"},
	},
}

var stepEnginePhases = map[string]string{
	"DETAIL":        "AWAITING_DETAIL",
	"AMOUNT":        "AWAITING_AMOUNT",
	"DATE":          "AWAITING_DATE",
	"BANK_ACCOUNT":  "AWAITING_BANK_ACCOUNT",
	"CONFIRMATION":  "AWAITING_CONFIRMATION",
	"MERCHANT":      "AWAITING_MERCHANT",
	"CATEGORY":      "AWAITING_CATEGORY",
	"CYCLE_ACCOUNT": "AWAITING_CYCLE_ACCOUNT",
	"CYCLE_AMOUNT":  "AWAITING_CYCLE_AMOUNT",
}

func stepEngineAsk(kind stepKind) string {
	switch kind {
	case stepChoice:
		return "choice"
	case stepFact:
		return "fact"
	case stepConfirm:
		return "confirm"
	}
	return "none"
}

func TestStepEngineBendTableMatchesGo(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "verify", "bend", "step_engine", "fixture.txt"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	table := lines
	replayed := 0
	for i, line := range lines {
		if strings.Count(line, " ") != 2 || strings.Contains(line, "|") {
			table = lines[:i]
			replayed = len(lines) - i
			break
		}
	}
	if len(table) != 66 {
		t.Fatalf("step table has %d rows, want 66", len(table))
	}
	if replayed != 12 {
		t.Fatalf("fixture replays %d rows, want 12", replayed)
	}
	ubah := 0
	for _, line := range lines[len(table):] {
		switch strings.SplitN(line, "|", 2)[0] {
		case "BEFORE", "AT", "AFTER":
			ubah++
		}
	}
	if ubah != 4 {
		t.Fatalf("fixture has %d ubah window rows, want 4", ubah)
	}
	compared, terminal, unreachable := 0, 0, 0
	for _, line := range table {
		fields := strings.Fields(line)
		if len(fields) != 3 {
			t.Fatalf("malformed step row %q", line)
		}
		flowName, phase, want := fields[0], fields[1], fields[2]
		flow, ok := stepEngineFlows[flowName]
		if !ok {
			t.Fatalf("no Go flow for %q", flowName)
		}
		if phase == "DONE" || phase == "QUEUED" {
			terminal++
			continue
		}
		state, ok := stepEnginePhases[phase]
		if !ok || !contains(flow.reachable, phase) {
			unreachable++
			continue
		}
		card := agentReviewBinding{
			Kind: flow.kind, ReviewType: flow.reviewType, ConversationState: state,
			MerchantID: flow.merchantID, TargetID: "x", ReviewRequestID: "r",
		}
		step, ok := stepForBinding(card)
		if !ok {
			t.Fatalf("%s %s has no Go step, model asks %q", flowName, phase, want)
		}
		if got := stepEngineAsk(step.Kind); got != want {
			t.Fatalf("%s %s: Go asks %q (kind=%q fact=%q state=%q), model asks %q", flowName, phase, got, step.Kind, step.Fact, step.State, want)
		}
		compared++
	}
	if compared != 16 {
		t.Fatalf("compared %d reachable steps, want 16", compared)
	}
	if terminal != 12 || unreachable != 38 {
		t.Fatalf("skipped terminal=%d unreachable=%d, want 12 and 38", terminal, unreachable)
	}
	t.Logf("compared %d steps; %d terminal rows have no card because exactAgentReviewBinding only returns OPEN requests; %d rows are unreachable in the model's own reachable() set; %d ubah window rows are replayed by TestUbahWindowMatchesBendModel", compared, terminal, unreachable, ubah)
}

func TestStepEngineBendCycleReplaysOnTheRealSplit(t *testing.T) {
	t.Parallel()
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	for _, line := range stepEngineCycleLines(t) {
		t.Run(line, func(t *testing.T) {
			got := replayStepEngineCycle(t, line)
			if stepEngineCycleCanonical(got) != stepEngineCycleCanonical(line) {
				t.Fatalf("model and Go disagree\nmodel: %s\nreal:  %s", line, got)
			}
		})
	}
}

func stepEngineCycleCanonical(line string) string {
	parts := strings.Split(line, "|")
	if len(parts) != 5 {
		return line
	}
	slots := []string{parts[1], parts[2]}
	sort.Strings(slots)
	return strings.Join([]string{parts[0], slots[0], slots[1], parts[3], parts[4]}, "|")
}

func stepEngineCycleLines(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "verify", "bend", "step_engine", "fixture.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		phase, _, _ := strings.Cut(line, "|")
		switch phase {
		case "DETAIL", "ACCOUNT", "AMOUNT", "DONE":
			out = append(out, line)
		}
	}
	return out
}

var stepEngineCycleEvents = [][]string{
	{"choose:A", "enter:1"},
	{"choose:A", "enter:1", "choose:B", "all"},
	{"choose:A", "enter:3"},
	{"choose:A", "enter:2", "back", "choose:B", "all"},
	{"choose:A", "enter:2", "cancel"},
	{"all"},
	{"all"},
	{"choose:B", "enter:3", "cancel", "choose:A", "all"},
}

func stepEngineSlotAmount(slot string) int64 {
	if slot == "-" {
		return 0
	}
	_, amount, _ := strings.Cut(slot, ":")
	value, _ := strconv.ParseInt(amount, 10, 64)
	return value
}

func replayStepEngineCycle(t *testing.T, line string) string {
	t.Helper()
	parts := strings.Split(line, "|")
	if len(parts) != 5 {
		t.Fatalf("malformed cycle row %q", line)
	}
	var residual int64
	for _, slot := range parts[1:3] {
		residual += stepEngineSlotAmount(slot)
	}
	remaining, err := strconv.ParseInt(parts[3], 10, 64)
	if err != nil {
		t.Fatalf("malformed remainder in %q", line)
	}
	residual += remaining

	h := newContractHarness(t, cycleReviewType, withSavingsAccounts("A", "B"))
	h.exec(`UPDATE transaction SET amount=$2::numeric WHERE household_id=$1 AND type='INCOME' AND status='CONFIRMED' AND transaction_at >= '2026-08-25' AND transaction_at < '2026-09-25'`, h.f.householdID, residual)
	h.exec(`UPDATE cycle_residual_case SET basis_income_idr=$2::numeric,basis_expense_idr=0,basis_savings_idr=0,basis_residual_idr=$2::numeric WHERE id=$1`, h.caseID, residual)
	h.tapLabel("Bagi ke beberapa akun")

	index := -1
	for i, candidate := range stepEngineCycleLines(t) {
		if candidate == line {
			index = i
		}
	}
	if index < 0 || index >= len(stepEngineCycleEvents) {
		t.Fatalf("no event sequence for cycle row %q", line)
	}
	for _, event := range stepEngineCycleEvents[index] {
		replayStepEngineCycleEvent(t, h, event)
	}
	return stepEngineCycleObserved(t, h, residual)
}

func stepEngineScan(t *testing.T, h *contractHarness, dest []any, sql string, args ...any) {
	t.Helper()
	mustAgentTest(t, h.f.pool.QueryRow(h.ctx, sql, args...).Scan(dest...))
}

func stepEngineCycleState(t *testing.T, h *contractHarness) string {
	t.Helper()
	var state string
	stepEngineScan(t, h, []any{&state}, `SELECT state FROM review_conversation WHERE review_request_id=$1`, h.reviewID)
	return state
}

func replayStepEngineCycleEvent(t *testing.T, h *contractHarness, event string) {
	t.Helper()
	state := stepEngineCycleState(t, h)
	if state == "RESOLVED" || state == "AWAITING_DETAIL" {
		return
	}
	switch {
	case strings.HasPrefix(event, "choose:") && state == "AWAITING_CYCLE_ACCOUNT":
		h.tapLabel(strings.TrimPrefix(event, "choose:"))
	case strings.HasPrefix(event, "enter:") && state == "AWAITING_CYCLE_AMOUNT":
		h.reply(strings.TrimPrefix(event, "enter:"))
	case event == "all" && state == "AWAITING_CYCLE_AMOUNT":
		h.tapLabel("Semua sisa")
	case event == "back" && (state == "AWAITING_CYCLE_ACCOUNT" || state == "AWAITING_CYCLE_AMOUNT"):
		h.tapLabel("Kembali")
	case event == "cancel" && (state == "AWAITING_CYCLE_ACCOUNT" || state == "AWAITING_CYCLE_AMOUNT"):
		h.tapLabel("Batal")
	}
}

func stepEngineCycleObserved(t *testing.T, h *contractHarness, residual int64) string {
	t.Helper()
	state := stepEngineCycleState(t, h)
	if state == "RESOLVED" {
		rows, err := h.f.pool.Query(h.ctx, `SELECT w.name||':'||a.amount_idr::text FROM cycle_residual_allocation a JOIN wealth_account w ON w.id=a.wealth_account_id WHERE a.cycle_residual_case_id=$1 ORDER BY a.created_at,a.id`, h.caseID)
		mustAgentTest(t, err)
		defer rows.Close()
		var slots []string
		for rows.Next() {
			var slot string
			mustAgentTest(t, rows.Scan(&slot))
			slots = append(slots, slot)
		}
		mustAgentTest(t, rows.Err())
		return "DONE|" + stepEngineSlotOrDash(slots, 0) + "|" + stepEngineSlotOrDash(slots, 1) + "|0|-"
	}
	phase := map[string]string{"AWAITING_DETAIL": "DETAIL", "AWAITING_CYCLE_ACCOUNT": "ACCOUNT", "AWAITING_CYCLE_AMOUNT": "AMOUNT"}[state]
	if phase == "" {
		t.Fatalf("unexpected cycle state %q", state)
	}
	var raw []byte
	stepEngineScan(t, h, []any{&raw}, `SELECT COALESCE(context_json->'cycle_split','{}'::jsonb) FROM review_conversation WHERE review_request_id=$1`, h.reviewID)
	var split cycleSplit
	mustAgentTest(t, json.Unmarshal(raw, &split))
	names := map[string]string{}
	for _, allocation := range split.Allocations {
		var name string
		stepEngineScan(t, h, []any{&name}, `SELECT name FROM wealth_account WHERE id=$1`, allocation.AccountID)
		names[allocation.AccountID] = name
	}
	var slots []string
	var used int64
	for _, allocation := range split.Allocations {
		amount, _ := strconv.ParseInt(allocation.Amount, 10, 64)
		used += amount
		slots = append(slots, fmt.Sprintf("%s:%d", names[allocation.AccountID], amount))
	}
	pending := "-"
	if split.Pending != "" {
		var name string
		stepEngineScan(t, h, []any{&name}, `SELECT name FROM wealth_account WHERE id=$1`, split.Pending)
		pending = name
	}
	return fmt.Sprintf("%s|%s|%s|%d|%s", phase, stepEngineSlotOrDash(slots, 0), stepEngineSlotOrDash(slots, 1), residual-used, pending)
}

func stepEngineSlotOrDash(slots []string, index int) string {
	if index >= len(slots) {
		return "-"
	}
	return slots[index]
}
