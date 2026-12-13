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
	Mode string `json:"mode"`
}

func tgLabelCase(t *testing.T, word, mode string) {
	h := newContractHarness(t, factsEmail)
	defer h.f.pool.Close()
	before := h.num(`SELECT count(*) FROM transaction WHERE household_id=$1`, h.f.householdID)
	messageID := h.currentMessage()
	label := strings.ToLower(strings.TrimSpace(word)) == "abaikan"
	if mode == "reply" {
		h.question(messageID, word)
	} else {
		h.chat(word)
	}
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
		tgRestRequire("label-answered-once", h.num(`SELECT count(*) FROM product_telemetry_event WHERE household_id=$1 AND action='ANSWERED' AND source_type='LABEL_TEXT'`, h.f.householdID) == 1, "a typed label was not counted as a label answer")
		return
	}
	tgRestRequire("label-other-keeps-card", h.str(`SELECT ri.status FROM review_item ri WHERE ri.id=$1`, h.itemID) != "RESOLVED", "the word %q finished the card", word)
	tgRestRequire("label-other-no-transaction", h.num(`SELECT count(*) FROM transaction WHERE household_id=$1`, h.f.householdID) == before, "the word %q recorded a transaction", word)
	tgRestRequire("label-other-no-retirement", retired == 0, "the word %q retired the card", word)
}

func (h *contractHarness) currentMessage() int64 {
	messageID, _, _ := h.current()
	return messageID
}

func tgLabelDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg-typed-label",
			Description: "typing the label of a waiting card finishes it exactly like the button: the card is resolved and retired, nothing is recorded and the assistant is never asked",
			MaxSteps:    6,
			Concurrency: 2,
			Hosts:       []string{"app"},
		},
		Open: func(tearhost.Ctx) (any, error) { return &struct{}{}, nil },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("label", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("label")},
					tearhost.GenField{Name: "word", Gen: tearhost.GElement("abaikan", "abaikan", "Abaikan", "ya", "koreksi")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GElement("plain", "plain", "reply")},
				), 6),
			}, nil
		},
		Act: func(_ *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act tgLabelAct
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			tg5Shim(func(t *testing.T) { tgLabelCase(t, act.Word, act.Mode) })
			return tearhost.Raw(`{"ok":true}`), nil
		},
	}
}

func init() { RegisterTear(tgLabelDef()) }
