package telegram

import (
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type tgLearnAct struct {
	History string `json:"history"`
}

type tgLearnApp struct {
	f   agentIntegrationFixture
	seq atomic.Int64
}

func tgLearnHistory(h *contractHarness, history, merchantName, merchant, chosen, other string) {
	if history == "none" {
		return
	}
	switch history {
	case "alias":
		h.exec(`INSERT INTO merchant_alias(household_id,raw_name,normalized_merchant_id,default_category_id,auto_apply,created_from_user_confirmation) VALUES($1,$2,$3,$4,true,true)`, h.f.householdID, merchantName, merchant, chosen)
	case "same":
		h.exec(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,merchant_id,category_id,confirmed_at,auto_confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',25000,now()-interval '3 days',$2,$3,now(),now())`, h.f.householdID, merchant, chosen)
	case "other-manual":
		h.exec(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,merchant_id,category_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',31000,now()-interval '3 days',$2,$3,now())`, h.f.householdID, merchant, other)
	case "other-auto":
		h.exec(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,merchant_id,category_id,confirmed_at,auto_confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',31000,now()-interval '3 days',$2,$3,now(),now())`, h.f.householdID, merchant, other)
	case "other-auto-corrected":
		var historyID string
		mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,merchant_id,category_id,confirmed_at,auto_confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',31000,now()-interval '3 days',$2,$3,now(),now()) RETURNING id`, h.f.householdID, merchant, other).Scan(&historyID))
		h.exec(`INSERT INTO product_telemetry_event(household_id,transaction_id,event_type,action,changed_fields) VALUES($1,$2,'AUTO_CONFIRM_CORRECTION','CATEGORY_CHANGED',ARRAY['category'])`, h.f.householdID, historyID)
	}
}

func tgLearnAsk(history string) bool {
	return history == "none" || history == "same" || history == "other-auto"
}

func tgLearnCase(t *testing.T, f agentIntegrationFixture, history, merchantName string) tearhost.Raw {
	h := newContractHarnessOn(t, f, "AMBIGUOUS_CATEGORY", withMerchantName(merchantName))
	merchant := h.str(`SELECT COALESCE(merchant_id::text,'') FROM transaction WHERE id=$1`, h.txID)
	chosen := h.categoryID("Makan")
	other := h.categoryID("Transportasi")
	tgLearnHistory(h, history, merchantName, merchant, chosen, other)
	evidenceBefore := h.num(`SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1`, h.txID)
	auditBefore := h.num(`SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='RESOLVE_REVIEW'`, h.txID)
	h.tap(callbackCategory + chosen)
	state := h.str(`SELECT COALESCE(c.state,'') FROM review_conversation c WHERE c.review_request_id=$1`, h.reviewID)
	if tgLearnAsk(history) != (state == "AWAITING_MERCHANT_DECISION") {
		panic(tearhost.Assert("learning-question-follows-history", fmt.Sprintf("history %q left the conversation %q", history, state)))
	}
	tgRestRequire("learning-category-applies", h.str(`SELECT status FROM transaction WHERE id=$1`, h.txID) == "CONFIRMED", "the category answer did not confirm the transaction")
	tgRestRequire("learning-evidence-once", h.num(`SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1`, h.txID) == evidenceBefore+1, "the category answer did not record exactly one evidence row")
	tgRestRequire("learning-audit-once", h.num(`SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='RESOLVE_REVIEW'`, h.txID) == auditBefore+1, "the category answer did not record exactly one audit row")
	actor := h.str(`SELECT COALESCE(actor_id::text,'') FROM audit_log WHERE entity_id=$1 AND action='RESOLVE_REVIEW' ORDER BY created_at DESC LIMIT 1`, h.txID)
	tgRestRequire("learning-audit-attributed", actor == h.f.userID, "the resolution was attributed to %q, want %q", actor, h.f.userID)
	messageID, _, _ := h.current()
	return tearhost.Raw(fmt.Sprintf(`{"household":%q,"chat":%d,"card":%d,"merchant":%q}`, f.householdID, f.chatID, messageID, merchantName))
}

func tgLearnRun(w *tearhost.World, raw tearhost.Raw) (res tearhost.Raw, err error) {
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
	var act tgLearnAct
	if e := json.Unmarshal(raw, &act); e != nil {
		return nil, e
	}
	app := w.App.(*tgLearnApp)
	merchantName := fmt.Sprintf("Toko Contoh %d", app.seq.Add(1))
	tg5Shim(func(t *testing.T) {
		res = tgLearnCase(t, app.f, act.History, merchantName)
	})
	return res, nil
}

func tgLearnDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg-merchant-learning",
			Description: "merchant learning: the remember question follows the household's history and never repeats an auto-applied rule, and the answer is settled and audited once for its actor",
			MaxSteps:    6,
			Concurrency: 2,
			Hosts:       []string{"app"},
		},
		Open: func(tearhost.Ctx) (any, error) {
			app := &tgLearnApp{}
			tg5Shim(func(t *testing.T) { app.f = newAgentIntegrationFixture(t, "tg-learn") })
			return app, nil
		},
		Close: func(app any) error {
			app.(*tgLearnApp).f.pool.Close()
			return nil
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("category", tearhost.GObject(
					tearhost.GenField{Name: "history", Gen: tearhost.GElement("none", "none", "same", "other-manual", "other-auto", "other-auto-corrected", "alias")},
				), 6),
			}, nil
		},
		Act:   tgLearnRun,
		Round: tgParallelRound(tgLearnRun),
	}
}

func init() { RegisterTear(tgLearnDef()) }
