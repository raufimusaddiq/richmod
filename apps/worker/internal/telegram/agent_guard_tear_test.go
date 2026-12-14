package telegram

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

const tgAgentGuardFallback = "Maaf, jawabanku tadi tidak rapi jadi tidak kukirim. Coba tanyakan lagi, ya."

const tgAgentGuardUUID = "0f8fad5b-d9cb-469f-a165-70867728950e"

var tgGuardCodePattern = regexp.MustCompile(`[A-Z]+_[A-Z_]+`)

var tgGuardFragments = []string{
	"Pengeluaran bulan ini Rp54.000",
	"Transaksi Gorengan Rp5.000 tercatat",
	"Sisa siklus gaji aman terkendali",
	"Kartu tinjauan sudah kukirim ke chat ini",
	"Total pembayaran Rp18.500 untuk makan siang",
}

var tgGuardHazards = []string{
	tgAgentGuardUUID,
	"NEEDS_REVIEW",
	"<b>tekan</b> tombol",
	"Total %s rupiah",
	"<nil>",
	"null",
	`{"amount_idr":"5000"}`,
	"Silakan balas pesan ini dengan tombol di atas.",
	"   ",
}

type tgAgentGuardAction struct {
	Op         string                 `json:"op"`
	Fragments  []string               `json:"fragments"`
	Hazards    []string               `json:"hazards"`
	Calls      []tgAgentGuardCallSpec `json:"calls"`
	Offered    string                 `json:"offered"`
	SpentReads int                    `json:"spentReads"`
	SpentSide  bool                   `json:"spentSide"`
}

type tgAgentGuardCallSpec struct {
	Tool string `json:"tool"`
	Args string `json:"args"`
}

func tgAgentGuardChoices(*tearhost.World) ([]tearhost.Choice, error) {
	return []tearhost.Choice{
		tearhost.Generated("reply", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("reply")},
			tearhost.GenField{Name: "fragments", Gen: tearhost.GArray(tearhost.GElement(tgGenAny(tgGuardFragments)...), tgGenInt(0), tgGenInt(3))},
			tearhost.GenField{Name: "hazards", Gen: tearhost.GArray(tearhost.GElement(tgGenAny(tgGuardHazards)...), tgGenInt(0), tgGenInt(3))},
		), 4),
		tearhost.Generated("calls", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("calls")},
			tearhost.GenField{Name: "calls", Gen: tearhost.GArray(tearhost.GObject(
				tearhost.GenField{Name: "tool", Gen: tearhost.GElement("list_review_items", "record_transaction", "drop_tables")},
				tearhost.GenField{Name: "args", Gen: tearhost.GElement("good", "trailing", "negative")},
			), tgGenInt(0), tgGenInt(7))},
			tearhost.GenField{Name: "offered", Gen: tearhost.GElement("none", "reads", "sides")},
			tearhost.GenField{Name: "spentReads", Gen: tearhost.GInt(0, 8)},
			tearhost.GenField{Name: "spentSide", Gen: tearhost.GBool()},
		), 4),
	}, nil
}

func tgAgentGuardReply(fragments, hazards []string) {
	pieces := slices.Concat(fragments, hazards)
	text := strings.Join(pieces, " ")
	got, _ := guardReply(text, tgAgentGuardFallback)
	if got == "" || !hasLetters(got) {
		tgRestFail("guard-reply-never-empty", "%q -> %q", text, got)
	}
	if strings.Contains(got, tgAgentGuardUUID) {
		tgRestFail("guard-reply-no-raw-id", "%q -> %q", text, got)
	}
	if tgGuardCodePattern.MatchString(got) {
		tgRestFail("guard-reply-no-internal-code", "%q -> %q", text, got)
	}
	if strings.Contains(got, "<") || strings.Contains(got, ">") || strings.Count(got, "**")%2 == 1 || strings.Count(got, "`")%2 == 1 {
		tgRestFail("guard-reply-no-broken-markup", "%q -> %q", text, got)
	}
	if strings.Contains(got, "%") {
		tgRestFail("guard-reply-no-template-slot", "%q -> %q", text, got)
	}
	if strings.Contains(got, "<nil>") {
		tgRestFail("guard-reply-no-nil-slot", "%q -> %q", text, got)
	}
	if strings.Contains(got, "null") {
		tgRestFail("guard-reply-no-null-slot", "%q -> %q", text, got)
	}
	if slices.Contains(hazards, tgGuardHazards[6]) && got != tgAgentGuardFallback {
		tgRestFail("guard-reply-json-becomes-fallback", "%q -> %q", text, got)
	}
	if strings.TrimSpace(text) == "" && got != tgAgentGuardFallback {
		tgRestFail("guard-reply-blank-is-fallback", "%q -> %q", text, got)
	}
	if strings.Contains(strings.ToLower(got), "balas pesan ini") {
		tgRestFail("guard-reply-drops-telegram-mechanics", "%q -> %q", text, got)
	}
	if len(hazards) == 0 && len(fragments) > 0 && got != text {
		tgRestFail("guard-reply-keeps-clean-copy", "%q -> %q", text, got)
	}
}

func tgGuardArgs(tool, mode string) string {
	if tool == "record_transaction" {
		switch mode {
		case "good":
			return tgAgentRecordArgs
		case "trailing":
			return tgAgentRecordArgs + ` {"x":1}`
		default:
			return strings.Replace(tgAgentRecordArgs, `"5000"`, `"-5"`, 1)
		}
	}
	switch mode {
	case "good":
		return `{}`
	case "trailing":
		return `{} {"x":1}`
	default:
		return `{"n":-1}`
	}
}

func tgGuardCallPlan(calls []tgAgentGuardCallSpec, offered string, spentReads, spentSide int) bool {
	if len(calls) == 0 {
		return false
	}
	reads, sides := 0, 0
	for _, call := range calls {
		switch call.Tool {
		case "list_review_items":
			reads++
			if offered == "sides" {
				return false
			}
		case "record_transaction":
			sides++
			if offered == "reads" {
				return false
			}
		default:
			return false
		}
		if call.Args != "good" {
			return false
		}
	}
	if sides > 1 {
		return false
	}
	if sides == 1 {
		return len(calls) == 1 && spentSide == 0
	}
	return reads <= 5 && spentReads+reads <= 8
}

func tgAgentGuardCalls(a tgAgentGuardAction) {
	state := &agentState{ReadCalls: a.SpentReads, SideEffects: 0}
	if a.SpentSide {
		state.SideEffects = 1
	}
	switch a.Offered {
	case "reads":
		state.Tools = []gateway.ToolDefinition{{Name: "list_review_items"}}
	case "sides":
		state.Tools = []gateway.ToolDefinition{{Name: "record_transaction"}}
	}
	var calls []gateway.ToolCall
	for index, spec := range a.Calls {
		calls = append(calls, gateway.ToolCall{ResponseID: "resp", CallID: fmt.Sprintf("call_%d", index), Name: spec.Tool, Arguments: []byte(tgGuardArgs(spec.Tool, spec.Args))})
	}
	plan, err := validateAgentCallSet(calls, state, defaultAgentLimits)
	summary := fmt.Sprintf("%+v offered=%s spentReads=%d spentSide=%v err=%v", a.Calls, a.Offered, a.SpentReads, a.SpentSide, err)
	if !tgGuardCallPlan(a.Calls, a.Offered, a.SpentReads, state.SideEffects) {
		if err == nil {
			tgRestFail("guard-calls-rejects", "the call set was accepted: %s", summary)
		}
		return
	}
	if err != nil {
		tgRestFail("guard-calls-accepts", "the call set was refused: %s", summary)
	}
	wantClass := "READ"
	for _, call := range a.Calls {
		if call.Tool == "record_transaction" {
			wantClass = "SIDE_EFFECT"
		}
	}
	if string(plan.Class) != wantClass || len(plan.Calls) != len(a.Calls) {
		tgRestFail("guard-calls-plan", "plan = %s/%d calls, want %s/%d: %s", plan.Class, len(plan.Calls), wantClass, len(a.Calls), summary)
	}
}

func tgAgentGuardAct(_ *tearhost.World, raw tearhost.Raw) (res tearhost.Raw, err error) {
	defer func() {
		if r := recover(); r != nil {
			if f, ok := r.(*tearhost.Failure); ok {
				err = f
				return
			}
			panic(r)
		}
	}()
	var act tgAgentGuardAction
	if e := json.Unmarshal(raw, &act); e != nil {
		return nil, e
	}
	if act.Op == "reply" {
		tgAgentGuardReply(act.Fragments, act.Hazards)
	} else {
		tgAgentGuardCalls(act)
	}
	return tearhost.Raw(`{"ok":true}`), nil
}

func tgAgentGuardDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID: "tg-agent-guard", Description: "untrusted model output: reply guard strips ids, json, codes and mechanics; tool call sets are shape-checked",
			MaxSteps: 12, Hosts: []string{"app"},
		},
		Open:    func(tearhost.Ctx) (any, error) { return &struct{}{}, nil },
		Choices: tgAgentGuardChoices,
		Act:     tgAgentGuardAct,
	}
}

func init() {
	RegisterTear(tgAgentGuardDef())
}
