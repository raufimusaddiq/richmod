package telegram

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type tgParityAct struct {
	Op     string `json:"op"`
	Choice string `json:"choice"`
	Race   bool   `json:"race"`
}

type tgParityApp struct {
	f   agentIntegrationFixture
	seq atomic.Int64
}

func tgParityProof(f agentIntegrationFixture, h *contractHarness) tearhost.Raw {
	messageID, _, _ := h.current()
	return tearhost.Raw(fmt.Sprintf(`{"household":%q,"chat":%d,"card":%d}`, f.householdID, f.chatID, messageID))
}

func tgParityIncome(t *testing.T, f agentIntegrationFixture, choice string) tearhost.Raw {
	h := newContractHarnessOn(t, f, "TRANSFER_CLASSIFICATION", withTransactionType("INCOME"))
	offered := strings.Join(h.dataAll("review:"), " ")
	for _, want := range []string{"review:income", "review:own", "review:household", "review:ignore"} {
		if !strings.Contains(offered, want) {
			panic(tearhost.Assert("parity-income-offers-"+want, "an income row did not offer "+want+": "+offered))
		}
	}
	for _, banned := range []string{"review:expense", "review:asset", "review:investment"} {
		if strings.Contains(offered, banned) {
			panic(tearhost.Assert("parity-income-hides-"+banned, "an income row offered "+banned))
		}
	}
	auditBefore := h.num(`SELECT count(*) FROM audit_log WHERE entity_id=$1 AND entity_type='transaction'`, h.txID)
	evidenceBefore := h.num(`SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1`, h.txID)
	h.tap("review:" + choice)
	var wantType, wantStatus, wantPurpose string
	switch choice {
	case "income":
		wantType, wantStatus = "INCOME", "CONFIRMED"
	case "own", "household":
		wantType, wantStatus, wantPurpose = "TRANSFER", "CONFIRMED", "INTERNAL_TRANSFER"
	case "ignore":
		wantType, wantStatus = "INCOME", "VOIDED"
	}
	status := h.str(`SELECT status FROM transaction WHERE id=$1`, h.txID)
	typ := h.str(`SELECT type FROM transaction WHERE id=$1`, h.txID)
	purpose := h.str(`SELECT COALESCE(purpose,'') FROM transaction WHERE id=$1`, h.txID)
	if status != wantStatus || typ != wantType || (wantPurpose != "" && purpose != wantPurpose) || (wantPurpose == "" && purpose == "INTERNAL_TRANSFER") {
		panic(tearhost.Assert("parity-income-"+choice, "transaction = "+typ+"/"+status+"/"+purpose))
	}
	h.wantItem("RESOLVED")
	if got := h.num(`SELECT count(*) FROM audit_log WHERE entity_id=$1 AND entity_type='transaction'`, h.txID); got != auditBefore+1 {
		panic(tearhost.Assert("parity-income-audit-once", fmt.Sprintf("the choice wrote %d audit rows", got-auditBefore)))
	}
	if choice == "ignore" {
		if h.str(`SELECT COALESCE(after_json->>'reason','') FROM audit_log WHERE entity_id=$1 AND action='REJECT_REVIEW' ORDER BY created_at DESC LIMIT 1`, h.txID) != "telegram_ignore" {
			panic(tearhost.Assert("parity-ignore-reason", "an ignored transfer was not recorded as telegram_ignore"))
		}
		if h.num(`SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1 AND metadata_json->>'classification'='REJECT'`, h.txID) != 1 || h.num(`SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1`, h.txID) != evidenceBefore+1 {
			panic(tearhost.Assert("parity-ignore-records-the-refusal", "ignoring an incoming transfer did not record exactly one refusal"))
		}
	}
	return tgParityProof(f, h)
}

func tgParityDuplicate(t *testing.T, f agentIntegrationFixture, choice string) tearhost.Raw {
	h := newContractHarnessOn(t, f, "POSSIBLE_DUPLICATE", withCandidates(1))
	merge := h.dataFor("review:dupm:")
	if merge == "" || h.dataFor("review:dup:new") == "" {
		panic(tearhost.Assert("parity-duplicate-offers-both", "a duplicate card did not offer merge and new: "+strings.Join(h.dataAll("review:"), " ")))
	}
	target := h.str(`SELECT COALESCE(max(t2.id::text),'') FROM transaction t2 WHERE t2.household_id=$1 AND t2.status='CONFIRMED' AND t2.id<>$2`, h.f.householdID, h.txID)
	switch choice {
	case "merge":
		evidenceTotal := h.num(`SELECT count(*) FROM transaction_evidence WHERE transaction_id IN(SELECT id FROM transaction WHERE household_id=$1)`, h.f.householdID)
		h.tap(merge)
		if got := h.str(`SELECT status FROM transaction WHERE id=$1`, h.txID); got != "VOIDED" {
			panic(tearhost.Assert("parity-duplicate-merge-voids", "a merged duplicate is "+got))
		}
		h.wantItem("RESOLVED")
		if h.num(`SELECT count(*) FROM transaction_evidence WHERE transaction_id IN(SELECT id FROM transaction WHERE household_id=$1)`, h.f.householdID) < evidenceTotal {
			panic(tearhost.Assert("parity-duplicate-merge-keeps-evidence", "a merge deleted evidence"))
		}
		if h.str(`SELECT status FROM transaction WHERE id=$1`, target) != "CONFIRMED" {
			panic(tearhost.Assert("parity-duplicate-merge-keeps-target", "a merge changed the surviving transaction"))
		}
	case "new":
		h.tap("review:dup:new")
		if got := h.str(`SELECT status FROM transaction WHERE id=$1`, h.txID); got != "NEEDS_REVIEW" {
			panic(tearhost.Assert("parity-duplicate-new-keeps-review", "a new duplicate became "+got))
		}
		if h.dataFor("review:cat:") == "" {
			panic(tearhost.Assert("parity-duplicate-new-asks-category", "a new duplicate was not asked for a category"))
		}
		h.wantItemActive()
	case "ignore":
		h.tap("review:ignore")
		if got := h.str(`SELECT status FROM transaction WHERE id=$1`, h.txID); got != "VOIDED" {
			panic(tearhost.Assert("parity-duplicate-ignore-voids", "an ignored duplicate is "+got))
		}
		h.wantItem("RESOLVED")
	}
	return tgParityProof(f, h)
}

func tgParityRace(t *testing.T, f agentIntegrationFixture, merchantName string) tearhost.Raw {
	h := newContractHarnessOn(t, f, "AMBIGUOUS_CATEGORY", withSecondMember(), withMerchantName(merchantName))
	evidenceBefore := h.num(`SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1`, h.txID)
	auditBefore := h.num(`SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='RESOLVE_REVIEW'`, h.txID)
	h.answerTogether("Makan")
	if got := h.str(`SELECT status FROM transaction WHERE id=$1`, h.txID); got != "CONFIRMED" {
		panic(tearhost.Assert("parity-race-confirms", "two members answering left the transaction "+got))
	}
	if got := h.num(`SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1`, h.txID); got != evidenceBefore+1 {
		panic(tearhost.Assert("parity-race-one-evidence", "two members answering wrote more than one evidence row"))
	}
	if got := h.num(`SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='RESOLVE_REVIEW'`, h.txID); got != auditBefore+1 {
		panic(tearhost.Assert("parity-race-one-audit", "two members answering wrote more than one audit row"))
	}
	h.wantItem("RESOLVED")
	return tgParityProof(f, h)
}

func tgParityRun(w *tearhost.World, raw tearhost.Raw) (res tearhost.Raw, err error) {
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
	var act tgParityAct
	if e := json.Unmarshal(raw, &act); e != nil {
		return nil, e
	}
	app := w.App.(*tgParityApp)
	tg5Shim(func(t *testing.T) {
		switch act.Op {
		case "income":
			res = tgParityIncome(t, app.f, act.Choice)
		case "duplicate":
			res = tgParityDuplicate(t, app.f, act.Choice)
		case "race":
			res = tgParityRace(t, app.f, fmt.Sprintf("Toko Contoh %d", app.seq.Add(1)))
		}
	})
	return res, nil
}

func tgParityDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg-review-parity",
			Description: "incoming-transfer and duplicate cards settle exactly once with one attributed audit row, offer only the choices their kind allows, and survive two members answering together",
			MaxSteps:    6,
			Concurrency: 2,
			Hosts:       []string{"app"},
		},
		Open: func(tearhost.Ctx) (any, error) {
			app := &tgParityApp{}
			tg5Shim(func(t *testing.T) { app.f = newAgentIntegrationFixture(t, "tg-parity") })
			return app, nil
		},
		Close: func(app any) error {
			app.(*tgParityApp).f.pool.Close()
			return nil
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("income", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("income")},
					tearhost.GenField{Name: "choice", Gen: tearhost.GElement("income", "income", "own", "household", "ignore")},
					tearhost.GenField{Name: "race", Gen: tearhost.GConst(false)},
				), 4),
				tearhost.Generated("duplicate", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("duplicate")},
					tearhost.GenField{Name: "choice", Gen: tearhost.GElement("merge", "merge", "new", "ignore")},
					tearhost.GenField{Name: "race", Gen: tearhost.GConst(false)},
				), 4),
				tearhost.Generated("race", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("race")},
					tearhost.GenField{Name: "choice", Gen: tearhost.GConst("both")},
					tearhost.GenField{Name: "race", Gen: tearhost.GConst(true)},
				), 2),
			}, nil
		},
		Act:   tgParityRun,
		Round: tgParallelRound(tgParityRun),
	}
}

func init() { RegisterTear(tgParityDef()) }
