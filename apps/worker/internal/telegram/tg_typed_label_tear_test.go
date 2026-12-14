package telegram

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type tgLabelAct struct {
	Op   string `json:"op"`
	Word string `json:"word"`
}

type tgLabelApp struct {
	f agentIntegrationFixture
}

func tgLabelProof(f agentIntegrationFixture, cardID int64) tearhost.Raw {
	return tearhost.Raw(fmt.Sprintf(`{"household":%q,"chat":%d,"card":%d}`, f.householdID, f.chatID, cardID))
}

func tgLabelCase(t *testing.T, f agentIntegrationFixture, word string) tearhost.Raw {
	h := newContractHarnessOn(t, f, factsEmail)
	before := h.num(`SELECT count(*) FROM transaction WHERE household_id=$1`, h.f.householdID)
	messageID := h.currentMessage()
	label := strings.ToLower(strings.TrimSpace(word)) == "abaikan"
	h.question(messageID, word)
	calls := h.picker.agentCalls
	offeredResolve := false
	for _, tools := range h.picker.tools {
		for _, tool := range tools {
			if tool.Name == "resolve_review" {
				offeredResolve = true
			}
		}
	}
	retired := h.num(`SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND payload_json->>'message_id'=$1::text AND payload_json->>'chat_id'=$2::text`, fmt.Sprint(messageID), fmt.Sprint(h.f.chatID))
	if label {
		tgRestRequire("label-card-resolved", h.str(`SELECT ri.status FROM review_item ri WHERE ri.id=$1`, h.itemID) == "RESOLVED", "the typed %q label did not finish the card", word)
		tgRestRequire("label-request-closed", h.str(`SELECT status FROM review_request WHERE id=$1`, h.reviewID) == "RESOLVED", "the card projection is still %q", h.str(`SELECT status FROM review_request WHERE id=$1`, h.reviewID))
		tgRestRequire("label-no-assistant", calls == 0, "a typed label called the assistant %d times", calls)
		tgRestRequire("label-no-assistant-resolve", !offeredResolve, "the assistant was offered resolve_review while a card waited")
		tgRestRequire("label-buttons-retired", retired == 1, "a finished card queued %d retirements", retired)
		tgRestRequire("label-no-transaction", h.num(`SELECT count(*) FROM transaction WHERE household_id=$1`, h.f.householdID) == before, "a typed ignore recorded a transaction")
		tgRestRequire("label-answered-once", h.num(`SELECT count(*) FROM product_telemetry_event WHERE review_item_id=$1 AND action='ANSWERED' AND source_type='LABEL_TEXT'`, h.itemID) == 1, "a typed label was not counted as a label answer")
		return tgLabelProof(f, messageID)
	}
	tgRestRequire("label-other-keeps-card", h.str(`SELECT ri.status FROM review_item ri WHERE ri.id=$1`, h.itemID) != "RESOLVED", "the word %q finished the card", word)
	tgRestRequire("label-other-no-transaction", h.num(`SELECT count(*) FROM transaction WHERE household_id=$1`, h.f.householdID) == before, "the word %q recorded a transaction", word)
	tgRestRequire("label-other-no-retirement", retired == 0, "the word %q retired the card", word)
	return tgLabelProof(f, messageID)
}

func tgLabelRaceCase(t *testing.T, f agentIntegrationFixture) tearhost.Raw {
	h := newContractHarnessOn(t, f, factsEmail)
	messageID, _, _ := h.current()
	h.labelTogether("abaikan")
	status := h.str(`SELECT ri.status FROM review_item ri WHERE ri.id=$1`, h.itemID)
	reqStatus := h.str(`SELECT status FROM review_request WHERE id=$1`, h.reviewID)
	retired := h.num(`SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND payload_json->>'message_id'=$1::text AND payload_json->>'chat_id'=$2::text`, fmt.Sprint(messageID), fmt.Sprint(h.f.chatID))
	settled := h.num(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND COALESCE((payload_json->>'settled_card')::boolean,false) AND payload_json->>'review_request_id'=$1`, h.reviewID)
	answered := h.num(`SELECT count(*) FROM product_telemetry_event WHERE review_item_id=$1 AND action='ANSWERED' AND source_type='LABEL_TEXT'`, h.itemID)
	tgRestRequire("label-race-one-resolution", status == "RESOLVED" && reqStatus == "RESOLVED" && retired == 1 && settled == 1 && answered == 2 && h.picker.agentCalls == 1,
		"the raced labels left status=%q/%q retired=%d settled=%d answered=%d assistant=%d", status, reqStatus, retired, settled, answered, h.picker.agentCalls)
	return tgLabelProof(f, messageID)
}

func (h *contractHarness) currentMessage() int64 {
	messageID, _, _ := h.current()
	return messageID
}

func tgLabelRun(w *tearhost.World, raw tearhost.Raw) (res tearhost.Raw, err error) {
	defer func() {
		if r := recover(); r != nil {
			switch v := r.(type) {
			case *tearhost.Failure:
				err = v
			case tg5Fail:
				err = tearhost.Assert("harness-step", v.msg)
			default:
				panic(r)
			}
		}
	}()
	var act tgLabelAct
	if e := json.Unmarshal(raw, &act); e != nil {
		return nil, e
	}
	app := w.App.(*tgLabelApp)
	tg5Shim(func(t *testing.T) {
		switch act.Op {
		case "race":
			res = tgLabelRaceCase(t, app.f)
		default:
			res = tgLabelCase(t, app.f, act.Word)
		}
	})
	return res, nil
}

func tgLabelDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg-typed-label",
			Description: "typing the label of a waiting card finishes it exactly like the button: the card is resolved and retired, nothing is recorded and the assistant is never asked, and two labels racing on one card settle it once",
			MaxSteps:    6,
			Concurrency: 2,
			Hosts:       []string{"app"},
		},
		Open: func(tearhost.Ctx) (any, error) {
			app := &tgLabelApp{}
			tg5Shim(func(t *testing.T) { app.f = newAgentIntegrationFixture(t, "tg-label") })
			return app, nil
		},
		Close: func(app any) error {
			app.(*tgLabelApp).f.pool.Close()
			return nil
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("label", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("label")},
					tearhost.GenField{Name: "word", Gen: tearhost.GElement("abaikan", "abaikan", "Abaikan", "ya", "koreksi")},
				), 6),
				tearhost.Generated("race", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("race")},
					tearhost.GenField{Name: "word", Gen: tearhost.GConst("abaikan")},
				), 2),
			}, nil
		},
		Act:   tgLabelRun,
		Round: tgParallelRound(tgLabelRun),
	}
}

func init() { RegisterTear(tgLabelDef()) }
