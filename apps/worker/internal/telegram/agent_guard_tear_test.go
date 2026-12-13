package telegram

import (
	"encoding/json"
	"strings"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

const tgAgentGuardFallback = "Maaf, jawabanku tadi tidak rapi jadi tidak kukirim. Coba tanyakan lagi, ya."

const tgAgentGuardUUID = "0f8fad5b-d9cb-469f-a165-70867728950e"

type tgAgentGuardAction struct {
	Op   string `json:"op"`
	Case string `json:"case"`
}

func tgAgentGuardChoices(*tearhost.World) ([]tearhost.Choice, error) {
	return []tearhost.Choice{
		tearhost.Generated("reply", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("reply")},
			tearhost.GenField{Name: "case", Gen: tearhost.GElement(
				"normal", "uuid", "json", "mechanics", "empty", "spaces", "markup", "code", "nil", "template",
			)},
		), 4),
		tearhost.Generated("calls", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("calls")},
			tearhost.GenField{Name: "case", Gen: tearhost.GElement(
				"mixed", "manyreads", "twoside", "unknown", "unavailable", "trailing", "valid-read", "valid-side", "bad-amount",
			)},
		), 4),
	}, nil
}

func tgAgentGuardReply(caseName string) {
	text, wanted := "", ""
	switch caseName {
	case "normal":
		text = "Pengeluaran bulan ini Rp54.000."
		wanted = text
	case "uuid":
		text = "Detail transaksi " + tgAgentGuardUUID + " sudah kukirim."
	case "json":
		text = `{"amount_idr":"5000","merchant":"Gorengan"}`
	case "mechanics":
		text = "Silakan balas pesan ini dengan tombol di atas."
	case "empty":
		text = ""
	case "spaces":
		text = "   \n  "
	case "markup":
		text = "<b>Halo</b> **dunia"
	case "code":
		text = "Status NEEDS_REVIEW untuk transaksi ini."
	case "nil":
		text = "<nil>"
	case "template":
		text = "Total %s dan sisanya null ."
	}
	got, _ := guardReply(text, tgAgentGuardFallback)
	if got == "" || !hasLetters(got) {
		panic(tearhost.Assert("guard-reply-never-empty", text+" -> "+got))
	}
	switch caseName {
	case "normal":
		if got != wanted {
			panic(tearhost.Assert("guard-reply-keeps-clean-copy", text+" -> "+got))
		}
	case "uuid":
		if strings.Contains(got, tgAgentGuardUUID) {
			panic(tearhost.Assert("guard-reply-no-raw-id", got))
		}
	case "json":
		if got != tgAgentGuardFallback {
			panic(tearhost.Assert("guard-reply-json-becomes-fallback", got))
		}
	case "mechanics":
		if strings.Contains(strings.ToLower(got), "balas pesan ini") {
			panic(tearhost.Assert("guard-reply-drops-telegram-mechanics", got))
		}
	case "empty", "spaces":
		if got != tgAgentGuardFallback {
			panic(tearhost.Assert("guard-reply-empty-is-fallback", got))
		}
	case "markup":
		if strings.Contains(got, "<") || strings.Contains(got, ">") || strings.Contains(got, "**") {
			panic(tearhost.Assert("guard-reply-no-broken-markup", got))
		}
	case "code":
		if strings.Contains(got, "NEEDS_REVIEW") {
			panic(tearhost.Assert("guard-reply-no-internal-code", got))
		}
	case "nil":
		if strings.Contains(got, "<nil>") {
			panic(tearhost.Assert("guard-reply-no-nil-slot", got))
		}
	case "template":
		if strings.Contains(got, "%s") {
			panic(tearhost.Assert("guard-reply-no-template-slot", got))
		}
	}
}

func tgAgentGuardCalls(caseName string) {
	read := func(name, args string) gateway.ToolCall {
		return gateway.ToolCall{ResponseID: "resp", CallID: "call_" + name, Name: name, Arguments: []byte(args)}
	}
	state := &agentState{}
	var calls []gateway.ToolCall
	wantErr := false
	switch caseName {
	case "mixed":
		calls = []gateway.ToolCall{read("list_review_items", `{}`), read("record_transaction", tgAgentRecordArgs)}
		wantErr = true
	case "manyreads":
		for index := 0; index < 6; index++ {
			calls = append(calls, gateway.ToolCall{ResponseID: "resp", CallID: "call_" + strings.Repeat("x", index+1), Name: "list_review_items", Arguments: []byte(`{}`)})
		}
		wantErr = true
	case "twoside":
		calls = []gateway.ToolCall{read("record_transaction", tgAgentRecordArgs), read("record_transaction", tgAgentRecordArgs)}
		wantErr = true
	case "unknown":
		calls = []gateway.ToolCall{read("drop_tables", `{}`)}
		wantErr = true
	case "unavailable":
		state.Tools = []gateway.ToolDefinition{{Name: "list_review_items"}}
		calls = []gateway.ToolCall{read("record_transaction", tgAgentRecordArgs)}
		wantErr = true
	case "trailing":
		calls = []gateway.ToolCall{read("record_transaction", tgAgentRecordArgs+` {"x":1}`)}
		wantErr = true
	case "bad-amount":
		calls = []gateway.ToolCall{read("record_transaction", strings.Replace(tgAgentRecordArgs, `"5000"`, `"-5"`, 1))}
		wantErr = true
	case "valid-read":
		calls = []gateway.ToolCall{read("list_review_items", `{}`)}
	case "valid-side":
		calls = []gateway.ToolCall{read("record_transaction", tgAgentRecordArgs)}
	}
	plan, err := validateAgentCallSet(calls, state, defaultAgentLimits)
	if wantErr {
		if err == nil {
			panic(tearhost.Assert("guard-calls-rejects-"+caseName, "the call set was accepted"))
		}
		return
	}
	if err != nil {
		panic(tearhost.Assert("guard-calls-accepts-"+caseName, err.Error()))
	}
	want := agentToolRead
	if caseName == "valid-side" {
		want = agentToolSideEffect
	}
	if plan.Class != want || len(plan.Calls) != 1 {
		panic(tearhost.Assert("guard-calls-plan-"+caseName, string(plan.Class)))
	}
}

func tgAgentGuardAct(_ *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
	var act tgAgentGuardAction
	if err := json.Unmarshal(raw, &act); err != nil {
		return nil, err
	}
	if act.Op == "reply" {
		tgAgentGuardReply(act.Case)
	} else {
		tgAgentGuardCalls(act.Case)
	}
	return tearhost.Raw(`{"ok":true}`), nil
}

func tgAgentGuardDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID: "tg-agent-guard", Description: "untrusted model output: reply guard strips ids, json, codes and mechanics; tool call sets are shape-checked",
			MaxSteps: 12, Concurrency: 2, Hosts: []string{"app"},
		},
		Open:    func(tearhost.Ctx) (any, error) { return &struct{}{}, nil },
		Choices: tgAgentGuardChoices,
		Act:     tgAgentGuardAct,
	}
}

func init() {
	RegisterTear(tgAgentGuardDef())
}
