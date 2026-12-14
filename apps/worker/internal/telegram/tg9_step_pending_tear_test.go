package telegram

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func tg9StepKindName(k stepKind) string {
	switch k {
	case stepChoice:
		return "choice"
	case stepFact:
		return "fact"
	case stepConfirm:
		return "confirm"
	}
	return "none"
}

func tg9StepBinding(kind, review, phase string, hasMerchant bool) agentReviewBinding {
	state := map[string]string{
		"DETAIL": "AWAITING_DETAIL", "AMOUNT": "AWAITING_AMOUNT", "DATE": "AWAITING_DATE",
		"BANK_ACCOUNT": "AWAITING_BANK_ACCOUNT", "CONFIRMATION": "AWAITING_CONFIRMATION",
		"MERCHANT": "AWAITING_MERCHANT", "CATEGORY": "AWAITING_CATEGORY",
		"CYCLE_ACCOUNT": "AWAITING_CYCLE_ACCOUNT", "CYCLE_AMOUNT": "AWAITING_CYCLE_AMOUNT",
		"ASSET_WEALTH": "AWAITING_ASSET_WEALTH", "INVESTMENT": "AWAITING_INVESTMENT_ACCOUNT",
		"MERCHANT_DECISION": "AWAITING_MERCHANT_DECISION",
	}[phase]
	if review == "" {
		review = map[string]string{
			"payslip": "PAYSLIP_CONFIRMATION", "bank": bankReviewType, "cycle": cycleReviewType,
			"facts": "AMBIGUOUS_CATEGORY", "evidence": "FINANCIAL_EMAIL_FACTS", "screenshot": missingAmountReviewType,
		}[kind]
	}
	card := agentReviewBinding{ReviewType: review, ConversationState: state, TargetID: "x", ReviewRequestID: "r"}
	switch kind {
	case "payslip", "screenshot":
		card.Kind = cardKindProposal
	case "evidence":
		card.Kind = cardKindEvidence
	case "bank":
		card.Kind = "BANK_FACTS"
	case "cycle":
		card.Kind = "CYCLE_RESIDUAL"
	case "facts":
		card.Kind = "TRANSACTION"
	}
	if hasMerchant {
		card.MerchantID = "m1"
	}
	return card
}

func tg9StepDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg9-step-engine",
			Description: "stepForBinding over generated kind x phase x review bindings",
			MaxSteps:    10,
			Concurrency: 2,
			Hosts:       []string{"app"},
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			kinds := tearhost.GElement("payslip", "bank", "screenshot", "facts", "cycle", "evidence")
			phases := tearhost.GElement("DETAIL", "AMOUNT", "DATE", "BANK_ACCOUNT", "CONFIRMATION", "MERCHANT", "CATEGORY", "CYCLE_ACCOUNT", "CYCLE_AMOUNT", "ASSET_WEALTH", "INVESTMENT", "MERCHANT_DECISION")
			reviews := tearhost.GElement("PAYSLIP_CONFIRMATION", "", "UNKNOWN_MERCHANT", "AMBIGUOUS_CATEGORY", "CONFLICTING_EVIDENCE", "CYCLE_RESIDUAL_ALLOCATION")
			return []tearhost.Choice{
				tearhost.Generated("bind", tearhost.GObject(
					tearhost.GenField{Name: "kind", Gen: kinds},
					tearhost.GenField{Name: "phase", Gen: phases},
					tearhost.GenField{Name: "review", Gen: reviews},
					tearhost.GenField{Name: "merchant", Gen: tearhost.GBool()},
				), 3),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in struct {
				Kind     string `json:"kind"`
				Phase    string `json:"phase"`
				Review   string `json:"review"`
				Merchant bool   `json:"merchant"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			card := tg9StepBinding(in.Kind, in.Review, in.Phase, in.Merchant)
			rev := card.ReviewType
			step, has := stepForBinding(card)
			kindName, fact := tg9StepKindName(step.Kind), string(step.Fact)
			fail := func(name, msg string) (tearhost.Raw, error) { return nil, tearhost.Assert(name, msg) }
			if in.Phase == "MERCHANT_DECISION" && in.Kind == "facts" && engineOwnedType(rev) {
				if !has {
					return fail("reachable-step-defined", "MERCHANT_DECISION facts has=false")
				}
				if kindName != "confirm" {
					return fail("merchant-decision-is-confirm", fmt.Sprintf("step=%s fact=%s", kindName, fact))
				}
			}
			if in.Phase == "CATEGORY" && in.Kind == "facts" && engineOwnedType(rev) {
				if !has {
					return fail("reachable-step-defined", "CATEGORY facts has=false")
				}
				if rev == "UNKNOWN_MERCHANT" && !in.Merchant {
					if kindName != "fact" || fact != "merchant" {
						return fail("merchant-gate-beats-category", fmt.Sprintf("step=%s fact=%s", kindName, fact))
					}
				} else if kindName != "choice" {
					return fail("category-is-choice", fmt.Sprintf("step=%s fact=%s", kindName, fact))
				}
			}
			if in.Kind == "cycle" && rev == cycleReviewType && in.Phase == "CYCLE_ACCOUNT" {
				if !has {
					return fail("reachable-step-defined", "CYCLE_ACCOUNT cycle has=false")
				}
				if kindName != "choice" {
					return fail("cycle-account-is-choice", kindName)
				}
			}
			if in.Kind == "cycle" && rev == cycleReviewType && in.Phase == "CYCLE_AMOUNT" {
				if !has {
					return fail("reachable-step-defined", "CYCLE_AMOUNT cycle has=false")
				}
				if fact != "splitamount" {
					return fail("cycle-amount-is-split-fact", fact)
				}
			}
			switch {
			case in.Kind == "bank" && rev == bankReviewType && in.Phase == "DATE":
				if !has {
					return fail("reachable-step-defined", "bank DATE has=false")
				}
				if kindName != "fact" {
					return fail("bank-date-is-fact", kindName)
				}
			case in.Kind == "bank" && rev == bankReviewType && in.Phase == "BANK_ACCOUNT":
				if !has || kindName != "choice" || fact != "bankaccount" {
					return fail("bank-account-is-choice", fmt.Sprintf("has=%v step=%s fact=%s", has, kindName, fact))
				}
			case in.Kind == "bank" && rev == bankReviewType && in.Phase == "AMOUNT":
				if !has || kindName != "fact" || fact != "amount" {
					return fail("bank-amount-is-fact", fmt.Sprintf("has=%v step=%s fact=%s", has, kindName, fact))
				}
			case in.Kind == "facts" && engineOwnedType(rev) && in.Phase == "DATE":
				if !has || kindName != "fact" || fact != "date" {
					return fail("facts-date-is-fact", fmt.Sprintf("has=%v step=%s fact=%s", has, kindName, fact))
				}
			case in.Kind == "cycle" && rev == cycleReviewType && in.Phase == "DETAIL":
				if !has || kindName != "choice" || fact != "cycle" {
					return fail("cycle-detail-is-choice", fmt.Sprintf("has=%v step=%s fact=%s", has, kindName, fact))
				}
			case in.Kind == "bank" && rev == bankReviewType && in.Phase == "CONFIRMATION":
				if !has || kindName != "choice" || fact != "bankconfirm" {
					return fail("bank-confirmation-is-choice", fmt.Sprintf("has=%v step=%s fact=%s", has, kindName, fact))
				}
			case in.Kind == "screenshot" && rev == missingAmountReviewType && in.Phase == "CONFIRMATION":
				if !has || kindName != "choice" || fact != "proposalincome" {
					return fail("screenshot-confirmation-is-choice", fmt.Sprintf("has=%v step=%s fact=%s", has, kindName, fact))
				}
			case in.Kind == "screenshot" && rev == missingAmountReviewType && in.Phase != "CONFIRMATION":
				if !has || kindName != "fact" || fact != "amount" {
					return fail("screenshot-amount-is-fact", fmt.Sprintf("has=%v step=%s fact=%s phase=%s", has, kindName, fact, in.Phase))
				}
			case in.Kind == "payslip" && payslipReviewType(rev) && in.Phase == "DATE":
				if !has || kindName != "fact" || fact != "date" {
					return fail("payslip-date-is-fact", fmt.Sprintf("has=%v step=%s fact=%s", has, kindName, fact))
				}
			case in.Kind == "payslip" && payslipReviewType(rev) && in.Phase != "DATE":
				if !has || kindName != "choice" || fact != "salary" {
					return fail("payslip-otherwise-is-salary-choice", fmt.Sprintf("has=%v step=%s fact=%s phase=%s", has, kindName, fact, in.Phase))
				}
			case in.Kind == "facts" && in.Phase == "MERCHANT" && in.Review == "UNKNOWN_MERCHANT" && !in.Merchant:
				if !has || kindName != "fact" || fact != "merchant" {
					return fail("merchant-gate-without-merchant-is-fact", fmt.Sprintf("has=%v step=%s fact=%s", has, kindName, fact))
				}
			case in.Kind == "facts" && engineOwnedType(rev) && in.Phase == "ASSET_WEALTH":
				if !has {
					return fail("reachable-step-defined", "ASSET_WEALTH facts has=false")
				}
				if kindName != "choice" || fact != "asset" {
					return fail("asset-wealth-is-choice", fmt.Sprintf("step=%s fact=%s", kindName, fact))
				}
			case in.Kind == "facts" && engineOwnedType(rev) && in.Phase == "INVESTMENT":
				if !has {
					return fail("reachable-step-defined", "INVESTMENT facts has=false")
				}
				if kindName != "choice" || fact != "invest" {
					return fail("investment-is-choice", fmt.Sprintf("step=%s fact=%s", kindName, fact))
				}
			case in.Kind == "evidence":
				if !has || kindName != "choice" {
					return fail("evidence-is-choice", fmt.Sprintf("has=%v step=%s fact=%s", has, kindName, fact))
				}
			}
			out, _ := json.Marshal(map[string]any{"kind": in.Kind, "phase": in.Phase, "review": in.Review, "has": has, "step": kindName, "fact": fact})
			w.Send("app", raw)
			return out, nil
		},
	}
}

type tg9CycleApp struct {
	h *contractHarness
}

func tg9CycleOpen(_ tearhost.Ctx) (any, error) {
	var h *contractHarness
	tg5Shim(func(t *testing.T) { h = newContractHarness(t, cycleReviewType, withSavingsAccounts("A", "B")) })
	return &tg9CycleApp{h: h}, nil
}

func tg9CycleState(a *tg9CycleApp) string {
	h := a.h
	var state string
	tg9Must(h.f.pool.QueryRow(h.ctx, `SELECT state FROM review_conversation WHERE review_request_id=$1`, h.reviewID).Scan(&state))
	return state
}

func tg9CycleObserved(a *tg9CycleApp) (string, int64) {
	h := a.h
	state := tg9CycleState(a)
	if state == "RESOLVED" {
		rows, err := h.f.pool.Query(h.ctx, `SELECT amount_idr::bigint FROM cycle_residual_allocation WHERE cycle_residual_case_id=$1`, h.caseID)
		tg9Must(err)
		defer rows.Close()
		var total int64
		for rows.Next() {
			var amt int64
			tg9Must(rows.Scan(&amt))
			total += amt
		}
		tg9Must(rows.Err())
		return state, total
	}
	var raw []byte
	tg9Must(h.f.pool.QueryRow(h.ctx, `SELECT COALESCE(context_json->'cycle_split','{}'::jsonb) FROM review_conversation WHERE review_request_id=$1`, h.reviewID).Scan(&raw))
	var split cycleSplit
	tg9Must(json.Unmarshal(raw, &split))
	var total int64
	for _, al := range split.Allocations {
		v, _ := strconv.ParseInt(al.Amount, 10, 64)
		total += v
	}
	return state, total
}

func tg9CycleDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg9-step-cycle",
			Description: "cycle residual split settles exactly under generated choose/enter/back/cancel/all taps",
			MaxSteps:    10,
			Concurrency: 2,
			Hosts:       []string{"app"},
		},
		Open: tg9CycleOpen,
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("start-split", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("start-split")}), 1),
				tearhost.Generated("choose", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("choose")},
					tearhost.GenField{Name: "acct", Gen: tearhost.GElement("A", "B")},
				), 2),
				tearhost.Generated("enter", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("enter")},
					tearhost.GenField{Name: "amount", Gen: tearhost.GElement("1", "2", "3", "0", "999999")},
				), 2),
				tearhost.Generated("back", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("back")}), 1),
				tearhost.Generated("cancel", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("cancel")}), 1),
				tearhost.Generated("all", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("all")}), 2),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in struct {
				Op     string `json:"op"`
				Acct   string `json:"acct"`
				Amount string `json:"amount"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			a := w.App.(*tg9CycleApp)
			h := a.h
			state := tg9CycleState(a)
			tg5Shim(func(t *testing.T) {
				switch {
				case state == "RESOLVED":
				case in.Op == "start-split" && state == "AWAITING_DETAIL":
					h.tapLabel("Bagi ke beberapa akun")
				case in.Op == "choose" && state == "AWAITING_CYCLE_ACCOUNT":
					h.tapLabel(in.Acct)
				case in.Op == "enter" && state == "AWAITING_CYCLE_AMOUNT":
					h.reply(in.Amount)
				case in.Op == "all" && state == "AWAITING_CYCLE_AMOUNT":
					h.tapLabel("Semua sisa")
				case in.Op == "back" && (state == "AWAITING_CYCLE_ACCOUNT" || state == "AWAITING_CYCLE_AMOUNT"):
					h.tapLabel("Kembali")
				case in.Op == "cancel" && (state == "AWAITING_CYCLE_ACCOUNT" || state == "AWAITING_CYCLE_AMOUNT"):
					h.tapLabel("Batal")
				}
			})
			st2, total := tg9CycleObserved(a)
			if in.Op == "cancel" && (state == "AWAITING_CYCLE_ACCOUNT" || state == "AWAITING_CYCLE_AMOUNT") && total != 0 {
				return nil, tearhost.Assert("cancel-writes-no-allocations", fmt.Sprintf("total=%d state=%s", total, st2))
			}
			if st2 == "RESOLVED" && total != 1200000 {
				return nil, tearhost.Assert("settled-splits-are-exact", fmt.Sprintf("total=%d want 1200000", total))
			}
			if total > 1200000 {
				return nil, tearhost.Assert("split-never-exceeds-residual", fmt.Sprintf("total=%d", total))
			}
			out, _ := json.Marshal(map[string]any{"op": in.Op, "state": st2, "total": total})
			w.Send("app", raw)
			return out, nil
		},
		Check: func(w *tearhost.World) error {
			a := w.App.(*tg9CycleApp)
			st, total := tg9CycleObserved(a)
			if total > 1200000 {
				return tearhost.Assert("split-never-exceeds-residual", fmt.Sprintf("total=%d", total))
			}
			if st == "RESOLVED" && total != 1200000 {
				return tearhost.Assert("settled-splits-are-exact", fmt.Sprintf("total=%d", total))
			}
			return nil
		},
	}
}

func tg9PendingSeed(a *tg9App, txStatus, actionStatus, cur, want string, expired bool) string {
	ctx := a.ctx
	var txID string
	tg9Must(a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at,voided_at) VALUES($1,'EXPENSE',$2,$3::numeric,'IDR',now(),CASE WHEN $2='CONFIRMED' THEN now() END,CASE WHEN $2='VOIDED' THEN now() END) RETURNING id`, a.household, txStatus, cur).Scan(&txID))
	expiry := "now()+interval '1 hour'"
	if expired {
		expiry = "now()-interval '1 minute'"
	}
	var actionID string
	tg9Must(a.pool.QueryRow(ctx, `INSERT INTO telegram_pending_action(household_id,telegram_user_id,telegram_chat_id,transaction_id,proposed_transaction_at,proposed_amount,status,expires_at) VALUES($1,$2,$3,$4,now(),$5::numeric,$6::text,`+expiry+`) RETURNING id`, a.household, a.chat, a.chat, txID, want, actionStatus).Scan(&actionID))
	return actionID
}

func tg9ActionStatus(a *tg9App, id string) (string, string) {
	var status, amount string
	tg9Must(a.pool.QueryRow(a.ctx, `SELECT a.status,t.amount::text FROM telegram_pending_action a JOIN transaction t ON t.id=a.transaction_id WHERE a.id=$1`, id).Scan(&status, &amount))
	return status, amount
}

func tg9RetireCountSuffix(a *tg9App, chat, msg int64, suffix string) int {
	var n int
	tg9Must(a.pool.QueryRow(a.ctx, `SELECT count(*) FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=$2 AND payload_json->>'text' LIKE '%'||$3||'%'`, chat, msg, suffix).Scan(&n))
	return n
}

var tg9PendingMsgSeq int64

func tg9PendingTap(a *tg9App, actionID string, confirm bool) int64 {
	ctx := a.ctx
	var token string
	tg9Must(a.pool.QueryRow(ctx, `SELECT confirmation_token::text FROM telegram_pending_action WHERE id=$1`, actionID).Scan(&token))
	msgID := int64(900000 + atomic.AddInt64(&tg9PendingMsgSeq, 1))
	upd := telegramUpdate{}
	upd.Message.From.ID, upd.Message.Chat.ID = a.chat, a.chat
	upd.CallbackQuery = &telegramCallbackQuery{ID: "cb"}
	upd.CallbackQuery.From.ID = a.chat
	upd.CallbackQuery.Message.Chat.ID = a.chat
	upd.CallbackQuery.Message.MessageID = msgID
	upd.CallbackQuery.Message.Text = "Ubah transaksi?"
	data := callbackPendingActionNo + ":" + token
	if confirm {
		data = callbackPendingActionYes + ":" + token
	}
	var srcID string
	tg9Must(a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_CALLBACK',$2,now(),$3,'RECEIVED') RETURNING id`, a.household, fmt.Sprintf("tg9-pend-%d", time.Now().UnixNano()), []byte(fmt.Sprint(time.Now().UnixNano()))).Scan(&srcID))
	_, err := NewProcessor(a.pool, nil).processPendingConfirmCallback(ctx, srcID, a.household, upd, data)
	tg9Must(err)
	return msgID
}

type tg9PendingIn struct {
	Op           string `json:"op"`
	TxStatus     string `json:"txStatus"`
	ActionStatus string `json:"actionStatus"`
	Expired      bool   `json:"expired"`
	Cur          string `json:"cur"`
	Want         string `json:"want"`
}

func tg9PendingOne(a *tg9App, in tg9PendingIn, check bool) (tearhost.Raw, error) {
	actionID := tg9PendingSeed(a, in.TxStatus, in.ActionStatus, in.Cur, in.Want, in.Expired)
	defer func() { _, _ = a.pool.Exec(a.ctx, `DELETE FROM telegram_pending_action WHERE id=$1`, actionID) }()
	eligible := in.ActionStatus == "PENDING" && !in.Expired
	if in.Op == "confirm" {
		msgID := tg9PendingTap(a, actionID, true)
		gotStatus, gotAmount := tg9ActionStatus(a, actionID)
		if check && eligible {
			if n := tg9RetireCountSuffix(a, a.chat, msgID, "Dikonfirmasi."); n != 1 {
				return nil, tearhost.Assert("confirm-retires-buttons", fmt.Sprintf("retire jobs=%d want 1", n))
			}
			var markup string
			tg9Must(a.pool.QueryRow(a.ctx, `SELECT COALESCE(payload_json->'reply_markup','null'::jsonb)::text FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=$2 AND payload_json->>'text' LIKE '%Dikonfirmasi.%' ORDER BY created_at DESC LIMIT 1`, a.chat, msgID).Scan(&markup))
			if strings.ReplaceAll(markup, " ", "") != `{"inline_keyboard":[]}` {
				return nil, tearhost.Assert("confirm-retires-buttons", fmt.Sprintf("markup=%s want empty keyboard", markup))
			}
		}
		if check && !eligible {
			if n := tg9RetireCountSuffix(a, a.chat, msgID, "Tidak lagi berlaku."); n != 1 {
				return nil, tearhost.Assert("inert-tap-retires-buttons", fmt.Sprintf("stale-retire jobs=%d want 1", n))
			}
		}
		if check {
			if eligible && in.TxStatus == "CONFIRMED" {
				if gotStatus != "CONFIRMED" || gotAmount != in.Want {
					return nil, tearhost.Assert("confirm-applies", fmt.Sprintf("status=%s amount=%s want CONFIRMED/%s tx=%s", gotStatus, gotAmount, in.Want, in.TxStatus))
				}
			} else if eligible && in.TxStatus != "CONFIRMED" {
				if gotStatus != "CANCELLED" || gotAmount != in.Cur {
					return nil, tearhost.Assert("confirm-on-unconfirmed-cancels-no-change", fmt.Sprintf("status=%s amount=%s want CANCELLED/%s tx=%s", gotStatus, gotAmount, in.Cur, in.TxStatus))
				}
			} else {
				if gotStatus != in.ActionStatus || gotAmount != in.Cur {
					return nil, tearhost.Assert("settled-or-expired-inert", fmt.Sprintf("status=%s amount=%s want %s/%s", gotStatus, gotAmount, in.ActionStatus, in.Cur))
				}
			}
		}
		tg9PendingTap(a, actionID, true)
		s2, a2 := tg9ActionStatus(a, actionID)
		if check && (s2 != gotStatus || a2 != gotAmount) {
			return nil, tearhost.Assert("double-confirm-idempotent", fmt.Sprintf("%s/%s -> %s/%s", gotStatus, gotAmount, s2, a2))
		}
	} else {
		msgID := tg9PendingTap(a, actionID, false)
		gotStatus, gotAmount := tg9ActionStatus(a, actionID)
		if check {
			if eligible {
				if gotStatus != "CANCELLED" || gotAmount != in.Cur {
					return nil, tearhost.Assert("cancel-cancels-no-change", fmt.Sprintf("status=%s amount=%s", gotStatus, gotAmount))
				}
				if n := tg9RetireCountSuffix(a, a.chat, msgID, "Dibatalkan."); n != 1 {
					return nil, tearhost.Assert("cancel-retires-buttons", fmt.Sprintf("retire jobs=%d want 1", n))
				}
			} else if gotStatus != in.ActionStatus || gotAmount != in.Cur {
				return nil, tearhost.Assert("settled-or-expired-inert", fmt.Sprintf("cancel status=%s amount=%s want %s/%s", gotStatus, gotAmount, in.ActionStatus, in.Cur))
			}
		}
	}
	out, _ := json.Marshal(map[string]any{"op": in.Op})
	return out, nil
}

func tg9PendingDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg9-pending-identity",
			Description: "pending action confirm/cancel over generated tx/status/expiry/amount mixes; single-use, identity-bound",
			MaxSteps:    10,
			Concurrency: 2,
			Hosts:       []string{"app"},
		},
		Open: tg9Open,
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			gen := func(op string) tearhost.Choice {
				return tearhost.Generated(op, tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst(op)},
					tearhost.GenField{Name: "txStatus", Gen: tearhost.GElement("CONFIRMED", "VOIDED", "NEEDS_REVIEW")},
					tearhost.GenField{Name: "actionStatus", Gen: tearhost.GElement("PENDING", "CONFIRMED", "CANCELLED", "EXPIRED")},
					tearhost.GenField{Name: "expired", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "cur", Gen: tearhost.GElement("1000", "2000")},
					tearhost.GenField{Name: "want", Gen: tearhost.GElement("1000", "2000", "3000")},
				), 2)
			}
			return []tearhost.Choice{gen("confirm"), gen("cancel")}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in tg9PendingIn
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			out, err := tg9PendingOne(w.App.(*tg9App), in, true)
			if err != nil {
				return nil, err
			}
			w.Send("app", raw)
			return out, nil
		},
		Round: func(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
			outs := make([]tearhost.Raw, len(raws))
			var wg sync.WaitGroup
			var mu sync.Mutex
			errs := make([]error, len(raws))
			for i, raw := range raws {
				wg.Add(1)
				go func(j int, r tearhost.Raw) {
					defer wg.Done()
					var in tg9PendingIn
					if err := json.Unmarshal(r, &in); err != nil {
						errs[j] = err
						return
					}
					mu.Lock()
					outs[j], errs[j] = tg9PendingOne(w.App.(*tg9App), in, false)
					mu.Unlock()
				}(i, raw)
			}
			wg.Wait()
			for _, e := range errs {
				if e != nil {
					return nil, e
				}
			}
			for _, raw := range raws {
				w.Send("app", raw)
			}
			return outs, nil
		},
	}
}

var tg9CardChoiceMsgSeq int64

func tg9CardChoiceSeed(a *tg9App, status string, expired bool) (choice, token, txID string, msgID int64) {
	ctx := a.ctx
	_, errCat := a.pool.Exec(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Makan','makan') ON CONFLICT DO NOTHING`, a.household)
	tg9Must(errCat)
	tg9Must(a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,description,created_by_user_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',36500,'IDR',now(),'binding test',$2) RETURNING id`, a.household, a.user).Scan(&txID))
	var itemID, reqID string
	tg9Must(a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, a.household, txID).Scan(&itemID))
	tg9Must(a.pool.QueryRow(ctx, `INSERT INTO review_request(household_id,review_item_id,transaction_id,review_type,status,telegram_chat_id) VALUES($1,$2,$3,'AMBIGUOUS_CATEGORY','OPEN',$4) RETURNING id`, a.household, itemID, txID, a.chat).Scan(&reqID))
	_, err := a.pool.Exec(ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_CATEGORY')`, reqID)
	tg9Must(err)
	realTx := txID
	msgID = int64(960000 + atomic.AddInt64(&tg9CardChoiceMsgSeq, 1))
	_, errRec := a.pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id,delivery_status) VALUES($1,$2,$3,'SENT')`, reqID, a.chat, msgID)
	tg9Must(errRec)
	var src string
	stamp := time.Now().UnixNano()
	tg9Must(a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'PROCESSED') RETURNING id`, a.household, fmt.Sprintf("tg9-cc-src-%d", stamp), []byte(fmt.Sprintf("src%d", stamp))).Scan(&src))
	expiry := "now()+interval '1 hour'"
	if expired {
		expiry = "now()-interval '1 minute'"
	}
	tg9Must(a.pool.QueryRow(ctx, `INSERT INTO telegram_pending_card_choice(household_id,telegram_user_id,telegram_chat_id,source_event_id,answer_field,answer_value,status,expires_at) VALUES($1,$2,$3,$4,'category_slug','makan',$5::text,`+expiry+`) RETURNING id`, a.household, a.chat, a.chat, src, status).Scan(&choice))
	tg9Must(a.pool.QueryRow(ctx, `INSERT INTO telegram_pending_card_choice_option(choice_id,position,review_request_id) VALUES($1,1,$2) RETURNING token::text`, choice, reqID).Scan(&token))
	return choice, token, realTx, msgID
}

func tg9CardChoiceTap(a *tg9App, token string, cardMsgID, tapMsgID int64) error {
	ctx := a.ctx
	var srcID string
	tg9Must(a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_CALLBACK',$2,now(),$3,'RECEIVED') RETURNING id`, a.household, fmt.Sprintf("tg9-cc-tap-%d-%d", time.Now().UnixNano(), tapMsgID), []byte(fmt.Sprintf("tap%d", tapMsgID))).Scan(&srcID))
	upd := telegramUpdate{}
	upd.Message.From.ID, upd.Message.Chat.ID, upd.Message.MessageID = a.chat, a.chat, tapMsgID
	upd.CallbackQuery = &telegramCallbackQuery{ID: "cb"}
	upd.CallbackQuery.From.ID = a.chat
	upd.CallbackQuery.Message.Chat.ID = a.chat
	upd.CallbackQuery.Message.MessageID = cardMsgID
	upd.CallbackQuery.Message.Text = "Pilih kategori"
	_, err := NewProcessor(a.pool, nil).processCardChoiceCallback(ctx, srcID, a.household, upd, callbackPendingCardPrefix+token)
	return err
}

func tg9CardChoiceRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*tg9App)
	var in struct {
		Status  string `json:"status"`
		Expired bool   `json:"expired"`
	}
	if err := json.Unmarshal(raws[0], &in); err != nil {
		return nil, err
	}
	ctx := a.ctx
	choice, token, txID, cardMsgID := tg9CardChoiceSeed(a, in.Status, in.Expired)
	defer func() {
		_, _ = a.pool.Exec(ctx, `DELETE FROM telegram_pending_card_choice WHERE id=$1`, choice)
		_, _ = a.pool.Exec(ctx, `DELETE FROM review_request WHERE household_id=$1 AND transaction_id=$2`, a.household, txID)
		_, _ = a.pool.Exec(ctx, `DELETE FROM review_item WHERE household_id=$1 AND transaction_id=$2`, a.household, txID)
		_, _ = a.pool.Exec(ctx, `DELETE FROM transaction WHERE id=$1`, txID)
	}()
	var wg sync.WaitGroup
	errs := make([]error, len(raws))
	start := make(chan struct{})
	for i := range raws {
		wg.Add(1)
		go func(j int) {
			defer wg.Done()
			<-start
			errs[j] = tg9CardChoiceTap(a, token, cardMsgID, int64(950000+j))
		}(i)
	}
	close(start)
	wg.Wait()
	for _, e := range errs {
		if e != nil {
			return nil, e
		}
	}
	wantApplied := int64(0)
	if in.Status == "PENDING" && !in.Expired {
		wantApplied = 1
	}
	var gotStatus, txStatus, slug string
	tg9Must(a.pool.QueryRow(ctx, `SELECT status FROM telegram_pending_card_choice WHERE id=$1`, choice).Scan(&gotStatus))
	tg9Must(a.pool.QueryRow(ctx, `SELECT t.status,COALESCE(c.slug,'') FROM transaction t LEFT JOIN category c ON c.id=t.category_id WHERE t.id=$1`, txID).Scan(&txStatus, &slug))
	applied := int64(0)
	if txStatus == "CONFIRMED" && slug == "makan" {
		applied = 1
	}
	if applied != wantApplied {
		return nil, tearhost.Assert("cardchoice-applies-once", fmt.Sprintf("applied=%d want %d tx=%s slug=%s choice=%s gen=%s expired=%v", applied, wantApplied, txStatus, slug, gotStatus, in.Status, in.Expired))
	}
	wantStatus := in.Status
	if wantApplied == 1 {
		wantStatus = "RESOLVED"
	}
	if gotStatus != wantStatus {
		return nil, tearhost.Assert("cardchoice-final-status", fmt.Sprintf("status=%s want %s", gotStatus, wantStatus))
	}
	if wantApplied == 1 {
		if n := tg9RetireCountSuffix(a, a.chat, cardMsgID, "Sudah dipilih."); n != 1 {
			return nil, tearhost.Assert("cardchoice-retires-buttons", fmt.Sprintf("retire jobs=%d want 1", n))
		}
		var ev, au int
		tg9Must(a.pool.QueryRow(ctx, `SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1 AND evidence_type='TELEGRAM_REVIEW_REPLY'`, txID).Scan(&ev))
		tg9Must(a.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='RESOLVE_REVIEW'`, txID).Scan(&au))
		if ev != 1 || au != 1 {
			return nil, tearhost.Assert("cardchoice-applies-once-writes", fmt.Sprintf("evidence=%d audit=%d want 1/1", ev, au))
		}
		if err := tg9CardChoiceTap(a, token, cardMsgID, 955555); err != nil {
			return nil, err
		}
		var ev2, au2 int
		tg9Must(a.pool.QueryRow(ctx, `SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1 AND evidence_type='TELEGRAM_REVIEW_REPLY'`, txID).Scan(&ev2))
		tg9Must(a.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='RESOLVE_REVIEW'`, txID).Scan(&au2))
		if ev2 != 1 || au2 != 1 {
			return nil, tearhost.Assert("cardchoice-second-tap-stale", fmt.Sprintf("after stale tap evidence=%d audit=%d want 1/1", ev2, au2))
		}
	}
	outs := make([]tearhost.Raw, len(raws))
	for i := range raws {
		outs[i] = raws[i]
		w.Send("app", raws[i])
	}
	return outs, nil
}

func tg9CardChoiceDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg9-pending-cardchoice",
			Description: "pending card choice claim is atomic: exactly one concurrent tap applies",
			MaxSteps:    4,
			Concurrency: 2,
			Hosts:       []string{"app"},
		},
		Open: tg9Open,
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("tap", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("tap")},
					tearhost.GenField{Name: "status", Gen: tearhost.GElement("PENDING", "RESOLVED")},
					tearhost.GenField{Name: "expired", Gen: tearhost.GBool()},
				), 2),
			}, nil
		},
		Round: tg9CardChoiceRound,
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			outs, err := tg9CardChoiceRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return outs[0], nil
		},
	}
}

func tg9UbahDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg9-ubah-window",
			Description: "ubah window: generated offset around deadline never extends window, post-deadline tap changes nothing",
			MaxSteps:    6,
			Concurrency: 2,
			Hosts:       []string{"app"},
		},
		Open: tg9Open,
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("tap", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("tap")},
					tearhost.GenField{Name: "offsetSec", Gen: tearhost.GElement(-60, 0, 1, 300)},
				), 3),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in struct {
				OffsetSec int `json:"offsetSec"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			if err := tg9UbahRun(in.OffsetSec); err != nil {
				return nil, err
			}
			out, _ := json.Marshal(map[string]any{"offset": in.OffsetSec})
			w.Send("app", raw)
			return out, nil
		},
		Round: func(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
			outs := make([]tearhost.Raw, len(raws))
			for i, raw := range raws {
				var in struct {
					OffsetSec int `json:"offsetSec"`
				}
				if err := json.Unmarshal(raw, &in); err != nil {
					return nil, err
				}
				if err := tg9UbahRun(in.OffsetSec); err != nil {
					return nil, err
				}
				out, _ := json.Marshal(map[string]any{"offset": in.OffsetSec})
				outs[i] = out
				w.Send("app", raw)
			}
			return outs, nil
		},
	}
}

func tg9UbahRun(offsetSec int) (err error) {
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(error); ok {
				err = e
			} else {
				err = fmt.Errorf("%v", r)
			}
		}
	}()
	appAny, oerr := tg9Open(tearhost.Ctx{})
	tg9Must(oerr)
	a := appAny.(*tg9App)
	ctx := a.ctx
	qid := func(sql string, args ...any) string {
		var id string
		tg9Must(a.pool.QueryRow(ctx, sql, args...).Scan(&id))
		return id
	}
	exec := func(sql string, args ...any) {
		_, e := a.pool.Exec(ctx, sql, args...)
		tg9Must(e)
	}
	other := qid(`INSERT INTO category(household_id,name,slug) VALUES($1,'Makan Siang','makan-siang') RETURNING id`, a.household)
	first := qid(`INSERT INTO category(household_id,name,slug) VALUES($1,'Galon Isi Ulang','galon') RETURNING id`, a.household)
	merchant := qid(`INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Tins Mart') RETURNING id`, a.household)
	transaction := qid(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,merchant_id,category_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',23000,now(),$2,$3,now()) RETURNING id`, a.household, merchant, first)
	item := qid(`INSERT INTO review_item(household_id,transaction_id,review_type,status,resolved_at,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','RESOLVED',now(),'{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","decisionClass":"EVIDENCE_GAP","missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, a.household, transaction)
	request := qid(`INSERT INTO review_request(household_id,review_item_id,transaction_id,review_type,status,telegram_chat_id) VALUES($1,$2,$3,'AMBIGUOUS_CATEGORY','OPEN',$4) RETURNING id`, a.household, item, transaction, a.chat)
	exec(`INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id,delivered_text) VALUES($1,$2,17,'done')`, request, a.chat)
	exec(`INSERT INTO review_conversation(review_request_id,state) VALUES($1,'RESOLVED')`, request)
	exec(`INSERT INTO review_request_message(household_id,review_request_id,recipient_id,telegram_chat_id,telegram_message_id) SELECT $1,review_request_id,id,telegram_chat_id,telegram_message_id FROM review_request_recipient WHERE review_request_id=$2`, a.household, request)
	exec(`INSERT INTO job(type,lane,payload_json) VALUES('EDIT_TELEGRAM_MESSAGE','INTERACTIVE',jsonb_build_object('chat_id',$1::bigint,'message_id',17::bigint,'text','done','reply_markup','{"inline_keyboard":[[{"text":"Ubah","callback_data":"review:ubah"}]]}'::jsonb))`, a.chat)
	until := time.Now().In(jakartaLocation()).Add(39 * time.Minute)
	stateJSON, _ := json.Marshal(ubahState{ChatID: a.chat, MessageID: 17, Until: until.UTC(), UserID: a.user, Mode: "done"})
	exec(`UPDATE review_conversation SET context_json=jsonb_set(context_json,'{ubah}',$2::jsonb) WHERE review_request_id=$1`, request, string(stateJSON))
	nowAt := until.Add(time.Duration(offsetSec) * time.Second)
	var before string
	tg9Must(a.pool.QueryRow(ctx, `SELECT category_id::text FROM transaction WHERE id=$1`, transaction).Scan(&before))
	var editsBefore int
	tg9Must(a.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, transaction).Scan(&editsBefore))
	f := &cardFixture{t: new(testing.T), ctx: ctx, pool: a.pool, household: a.household, user: a.user, chat: a.chat}
	p := NewProcessor(a.pool, nil)
	p.now = func() time.Time { return nowAt }
	tt := new(testing.T)
	var text string
	tg9Must(a.pool.QueryRow(ctx, `SELECT payload_json->>'text' FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=17 ORDER BY created_at DESC,id DESC LIMIT 1`, a.chat).Scan(&text))
	if !ubahBoundaryTap(tt, p, f, 17, callbackUbah, text) {
		panic(fmt.Sprintf("tap must be handled offset=%d until=%s now=%s", offsetSec, until, nowAt))
	}
	if offsetSec < 0 {
		tg9Must(a.pool.QueryRow(ctx, `SELECT payload_json->>'text' FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=17 ORDER BY created_at DESC,id DESC LIMIT 1`, a.chat).Scan(&text))
		if !ubahBoundaryTap(tt, p, f, 17, callbackUbahCategory, text) {
			panic("category chooser must be handled")
		}
		tg9Must(a.pool.QueryRow(ctx, `SELECT payload_json->>'text' FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=17 ORDER BY created_at DESC,id DESC LIMIT 1`, a.chat).Scan(&text))
		if !ubahBoundaryTap(tt, p, f, 17, callbackCategory+other, text) {
			panic("category tap must be handled")
		}
		var after string
		tg9Must(a.pool.QueryRow(ctx, `SELECT category_id::text FROM transaction WHERE id=$1`, transaction).Scan(&after))
		var editsAfter int
		tg9Must(a.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, transaction).Scan(&editsAfter))
		if after != other || editsAfter != editsBefore+1 {
			panic(fmt.Sprintf("in-window edit must change once: %s -> %s edits %d -> %d", before, after, editsBefore, editsAfter))
		}
	} else {
		var after string
		tg9Must(a.pool.QueryRow(ctx, `SELECT category_id::text FROM transaction WHERE id=$1`, transaction).Scan(&after))
		var editsAfter int
		tg9Must(a.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, transaction).Scan(&editsAfter))
		if after != before || editsAfter != editsBefore {
			panic(fmt.Sprintf("at/after-deadline tap must change nothing: %s -> %s edits %d -> %d", before, after, editsBefore, editsAfter))
		}
		var closed string
		tg9Must(a.pool.QueryRow(ctx, `SELECT COALESCE(context_json->'ubah'->>'closed','false') FROM review_conversation WHERE review_request_id=$1`, request).Scan(&closed))
		if closed != "true" {
			panic(fmt.Sprintf("tap at/after deadline must close window, closed=%s", closed))
		}
		if offsetSec > 0 {
			var markup string
			tg9Must(a.pool.QueryRow(ctx, `SELECT COALESCE(payload_json->'reply_markup','null'::jsonb)::text FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=17 ORDER BY created_at DESC,id DESC LIMIT 1`, a.chat).Scan(&markup))
			if strings.Contains(markup, "review:") {
				panic(fmt.Sprintf("closed card must lose Ubah button: %s", markup))
			}
		}
	}
	var rawUntil string
	tg9Must(a.pool.QueryRow(ctx, `SELECT context_json->'ubah'->>'until' FROM review_conversation WHERE review_request_id=$1`, request).Scan(&rawUntil))
	parsed, perr := time.Parse(time.RFC3339Nano, rawUntil)
	tg9Must(perr)
	if !parsed.Equal(until) {
		panic(fmt.Sprintf("tap must never extend window: %s -> %s", until, parsed))
	}
	return nil
}

func containsStr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func init() {
	RegisterTear(tg9StepDef(), tg9CycleDef(), tg9PendingDef(), tg9CardChoiceDef(), tg9UbahDef())
}
