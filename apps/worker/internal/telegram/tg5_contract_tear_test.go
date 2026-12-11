package telegram

import (
	"context"
	"encoding/json"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

func tg5CaseAssistantNeverAnswers() (err error) { return tg5CaseAssistantNeverRow(0) }

func tg5CaseAssistantNeverRow(idx int) (err error) {
	defer tg5Recover(&err)
	rows := []contractRow{
		{"a typed correction on a card cannot be confirmed by an assistant tool call", fixKind, nil, func(h *contractHarness) {
			gw := h.answerer("resolve_review", `{"action":"CONFIRM","candidate_ref":null,"source_account_hint":null,"wealth_account_hint":null,"category_slug":null,"merchant":null,"description":null,"pay_date":null,"amount_idr":null,"transaction_at":null,"allocations":[]}`)
			messageID, _, _ := h.current()
			h.question(messageID, "makan siang tim")
			if gw.agentCalls == 0 || gw.offered("resolve_review") {
				tg5Failf("the assistant did not run, or was offered resolve_review (calls=%d)", gw.agentCalls)
			}
			h.wantItemActive()
			h.wantTransaction("NEEDS_REVIEW", "Warung Contoh", "Makan")
		}},
		{"a typed correction on a card cannot be ignored by an assistant tool call", fixKind, nil, func(h *contractHarness) {
			h.answerer("resolve_review", `{"action":"IGNORE","candidate_ref":null,"source_account_hint":null,"wealth_account_hint":null,"category_slug":null,"merchant":null,"description":null,"pay_date":null,"amount_idr":null,"transaction_at":null,"allocations":[]}`)
			messageID, _, _ := h.current()
			h.question(messageID, "makan siang tim")
			h.wantItemActive()
			h.wantTransaction("NEEDS_REVIEW", "Warung Contoh", "Makan")
		}},
		{"a typed email-facts reply cannot be ignored by an assistant tool call", factsEmail, nil, func(h *contractHarness) {
			h.answerer("resolve_review", `{"action":"IGNORE","candidate_ref":null,"source_account_hint":null,"wealth_account_hint":null,"category_slug":null,"merchant":null,"description":null,"pay_date":null,"amount_idr":null,"transaction_at":null,"allocations":[]}`)
			messageID, _, _ := h.current()
			h.question(messageID, "kayaknya ini email lama deh")
			h.wantItemActive()
		}},
		{"the word abaikan typed as a reply finishes the card through the engine without the assistant", factsEmail, nil, func(h *contractHarness) {
			h.reply("abaikan")
			h.wantAssistantCalls(0)
			h.wantNoButtons()
		}},
		{"the word abaikan typed as a plain message finishes the single waiting card without the assistant", factsEmail, nil, func(h *contractHarness) {
			h.plain("abaikan")
			h.wantAssistantCalls(0)
			h.wantNoButtons()
		}},
	}
	if idx < 0 || idx >= len(rows) {
		return tg5FailAny("bad never row")
	}
	tg5RunContractRows(rows[idx : idx+1])
	return nil
}

func tg5FailAny(msg string) error { return tg5Fail{msg} }

func tg5CaseAssistantShowsWaiting() (err error) {
	defer tg5Recover(&err)
	tg5RunContractRows([]contractRow{
		{"plain words about a waiting correction card show it and change nothing", fixKind, nil, func(h *contractHarness) {
			gw := h.assistant(`{"card_ref":"k1","step":null}`)
			h.ask("mana kartu koreksi yang tadi?")
			if !gw.offered(0) {
				tg5Die("show_review_card was not offered for the correction card")
			}
			if got := gw.outcome(h.t); got != "card_shown" {
				tg5Failf("tool outcome = %q", got)
			}
			h.wantItemActive()
			h.wantTransaction("NEEDS_REVIEW", "Warung Contoh", "Makan")
		}},
	})
	return nil
}

func tg5CaseAssistantPayslip() (err error) {
	defer tg5Recover(&err)

	ctx := context.Background()
	f := tg5AgentFixture("no-salary-tool")
	var transactionID string
	tg5Chk(f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,created_by_user_id,confirmed_at) VALUES($1,'INCOME','CONFIRMED',8500000,'IDR',now(),'PT Contoh',$2,now()) RETURNING id`, f.householdID, f.userID).Scan(&transactionID))
	_, err = f.pool.Exec(ctx, `INSERT INTO salary_pending_choice(household_id,telegram_user_id,telegram_chat_id,transaction_id,employer,payroll_period,pay_date,status) VALUES($1,$2,$3,$4,'PT Contoh','2026-09-01','2026-09-01','PENDING')`, f.householdID, f.chatID, f.chatID, transactionID)
	tg5Chk(err)
	model := &capturingGateway{respond: func(call int, request gateway.AgentRequest) gateway.AgentResponse {
		if call == 0 {
			return gateway.AgentResponse{ToolCalls: []gateway.ToolCall{{CallID: "salary", Name: "resolve_salary_choice", Arguments: json.RawMessage(`{"choice":"PRIMARY"}`)}}}
		}
		return gateway.AgentResponse{Text: "Belum bisa kujawab dari sini."}
	}}
	_, err = tg5EvidenceTurn(ctx, f, NewProcessor(f.pool, model), "gaji utama ya", 0)
	tg5Chk(err)
	if model.toolNames(0)["resolve_salary_choice"] {
		tg5Die("the assistant was offered the salary choice tool")
	}
	var status string
	tg5Chk(f.pool.QueryRow(ctx, `SELECT status FROM salary_pending_choice WHERE transaction_id=$1`, transactionID).Scan(&status))
	if status != "PENDING" || tg5Count(f.pool, ctx, `SELECT count(*) FROM salary_source WHERE household_id=$1`, f.householdID) != 0 {
		tg5Failf("the assistant answered the payslip: choice=%s", status)
	}
	return nil
}

func tg5CaseMerchantLearningReply() (err error) {
	defer tg5Recover(&err)

	ctx := context.Background()
	f := tg5AgentFixture("learning-reply")
	reviewID, _ := tg5MerchantLearning(ctx, f, 301, "merchantx")
	_, err2 := f.pool.Exec(ctx, `UPDATE review_request_recipient SET merchant_learning_message_id=302 WHERE review_request_id=$1`, reviewID)
	tg5Chk(err2)
	model := &callingGateway{scriptedPicker: &scriptedPicker{}, call: gateway.ToolCall{CallID: "learn", Name: "resolve_merchant_learning", Arguments: json.RawMessage(`{"remember":true}`)}}
	_, err = tg5SendText(ctx, f, NewProcessor(f.pool, model), "ya", 302)
	tg5Chk(err)
	if model.agentCalls != 0 {
		tg5Failf("the assistant was asked to answer the learning question (%d calls)", model.agentCalls)
	}
	var autoApply bool
	tg5Chk(f.pool.QueryRow(ctx, `SELECT COALESCE(bool_or(auto_apply),false) FROM merchant_alias WHERE household_id=$1`, f.householdID).Scan(&autoApply))
	if !autoApply {
		tg5Die("the user's own yes did not save the merchant rule")
	}
	return nil
}
