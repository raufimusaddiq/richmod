package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

var tg1StampOffset atomic.Int64

type tg1Picker struct {
	agentCalls int
	script     []string
	err        error
	tools      [][]gateway.ToolDefinition
	inputs     []any
}

func (g *tg1Picker) NativeToolCall(_ context.Context, _ string, _ string, input any, tools []gateway.ToolDefinition, _ ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	g.tools = append(g.tools, tools)
	g.inputs = append(g.inputs, input)
	if g.err != nil {
		return gateway.ToolCall{}, gateway.Metadata{}, g.err
	}
	option := "NONE"
	if len(g.script) >= len(g.tools) {
		option = g.script[len(g.tools)-1]
	}
	args, _ := json.Marshal(map[string]string{"option": option})
	return gateway.ToolCall{Name: tools[0].Name, Arguments: args}, gateway.Metadata{}, nil
}

func (g *tg1Picker) AgentTurn(context.Context, string, gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.agentCalls++
	return gateway.AgentResponse{Text: "Baik."}, nil
}

type tg1Harness struct {
	ctx           context.Context
	f             tg1Fixture
	p             *Processor
	picker        *tg1Picker
	kind          string
	txType        string
	reconcile     bool
	mergeSource   string
	chatB         int64
	reviewID      string
	txID          string
	itemID        string
	imageID       string
	caseID        string
	primary       bool
	otherPrimary  bool
	largeLeftover bool
	unlinked      bool
	knownAmount   bool
	knownTime     bool
	missingFacts  []string
	categorized   bool
	ev            tg1EvidenceSetup
	checked       map[string]bool
	markups       map[int64][]string
	texts         map[int64]string
}

type tg1Option func(*tg1Harness) error

func tg1WithExtraCategories(count int) tg1Option {
	return func(h *tg1Harness) error {
		for index := 1; index <= count; index++ {
			h.exec(`INSERT INTO category(household_id,name,slug,sort_order) VALUES($1,$2,$3,$4)`, h.f.householdID, fmt.Sprintf("Kategori %02d", index), fmt.Sprintf("kategori-%02d", index), 10+index)
		}
		return nil
	}
}

func tg1WithSecondMember() tg1Option {
	return func(h *tg1Harness) error {
		var userB string
		tg1Must(h.f.pool.QueryRow(h.ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Member','unused') RETURNING id`, fmt.Sprintf("member-%d@example.test", h.chatB)).Scan(&userB))
		h.exec(`INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'MEMBER')`, h.f.householdID, userB)
		h.exec(`INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, h.chatB, h.f.householdID, userB)
		return nil
	}
}

func tg1WithTransactionType(kind string) tg1Option {
	return func(h *tg1Harness) error { h.txType = kind; return nil }
}

func tg1WithAssetAccounts(names ...string) tg1Option {
	return func(h *tg1Harness) error {
		for _, name := range names {
			h.exec(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,$2,'ASSET','GOLD','OTHER')`, h.f.householdID, name)
		}
		return nil
	}
}

func tg1WithAssetAccountAt(name, institution string) tg1Option {
	return func(h *tg1Harness) error {
		h.exec(`INSERT INTO wealth_account(household_id,name,institution,side,wealth_type,usage_role) VALUES($1,$2,$3,'ASSET','GOLD','OTHER')`, h.f.householdID, name, institution)
		return nil
	}
}

func tg1WithInvestmentAccounts(names ...string) tg1Option {
	return func(h *tg1Harness) error {
		for _, name := range names {
			h.exec(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,$2,'ASSET','MUTUAL_FUND','INVESTMENT')`, h.f.householdID, name)
		}
		return nil
	}
}

func tg1WithMergeCandidate() tg1Option {
	return func(h *tg1Harness) error { h.reconcile = true; return nil }
}

func tg1WithActiveMergeTarget() tg1Option {
	return func(h *tg1Harness) error {
		var duplicate string
		h.exec(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,voided_at) VALUES($1,'EXPENSE','VOIDED',25000,now(),now())`, h.f.householdID)
		tg1Must(h.f.pool.QueryRow(h.ctx, `SELECT id::text FROM transaction WHERE household_id=$1 AND status='VOIDED'`, h.f.householdID).Scan(&duplicate))
		h.mergeSource = duplicate
		return nil
	}
}

func tg1WithRememberedMerchant() tg1Option {
	return func(h *tg1Harness) error {
		var merchantID, categoryID string
		tg1Must(h.f.pool.QueryRow(h.ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Warung Contoh') RETURNING id`, h.f.householdID).Scan(&merchantID))
		tg1Must(h.f.pool.QueryRow(h.ctx, `SELECT id FROM category WHERE household_id=$1 AND slug='makan'`, h.f.householdID).Scan(&categoryID))
		h.exec(`INSERT INTO merchant_alias(household_id,raw_name,normalized_merchant_id,default_category_id,auto_apply,created_from_user_confirmation) VALUES($1,'Warung Contoh',$2,$3,true,true)`, h.f.householdID, merchantID, categoryID)
		return nil
	}
}

func tg1NewHarness(kind string, options ...tg1Option) (*tg1Harness, error) {

	ctx := context.Background()
	f := tg1FixtureMust("contract")
	picker := &tg1Picker{}
	h := &tg1Harness{ctx: ctx, f: f, p: NewProcessor(f.pool, picker), picker: picker, kind: kind, txType: "EXPENSE",
		chatB: testsupport.UniqueStamp() + tg1StampOffset.Add(1), checked: map[string]bool{}, markups: map[int64][]string{}, texts: map[int64]string{}}
	for index, row := range [][3]string{{"Makan", "makan"}, {"Transportasi", "transportasi"}, {"Belanja", "belanja"}} {
		h.exec(`INSERT INTO category(household_id,name,slug,sort_order) VALUES($1,$2,$3,$4)`, f.householdID, row[0], row[1], index+1)
	}
	for _, option := range options {
		if err := option(h); err != nil {
			return nil, err
		}
	}
	h.openReview()
	return h, nil
}

func (h *tg1Harness) exec(sql string, args ...any) {

	_, err := h.f.pool.Exec(h.ctx, sql, args...)
	tg1Must(err)
}

func (h *tg1Harness) openReconciliation() {

	var account, candidate, source, item string
	tg1Must(h.f.pool.QueryRow(h.ctx, `INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Rekening Contoh','BANK','FULL_LEDGER') RETURNING id`, h.f.householdID).Scan(&account))
	tg1Must(h.f.pool.QueryRow(h.ctx, `INSERT INTO transaction(household_id,account_id,type,status,amount,transaction_at) VALUES($1,$2,'UNCLASSIFIED','NEEDS_REVIEW',500000,now()-interval '1 day') RETURNING id`, h.f.householdID, account).Scan(&candidate))
	tg1Must(h.f.pool.QueryRow(h.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, h.f.householdID, fmt.Sprintf("contract-xfer-%d", h.chatB), []byte("contract-xfer")).Scan(&source))
	h.exec(`INSERT INTO transfer_reconciliation_case(household_id,source_event_id,account_id,amount_idr,transaction_at,description,proposed_purpose,candidate_transaction_ids) VALUES($1,$2,$3,500000,now(),'ke tabungan','INTERNAL_TRANSFER',ARRAY[$4::uuid])`, h.f.householdID, source, account, candidate)
	tg1Must(h.f.pool.QueryRow(h.ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'TRANSFER_CLASSIFICATION','OPEN','{"version":1,"reasonCode":"TRANSFER_CLASSIFICATION","decisionClass":"EVIDENCE_GAP","missingFacts":["transfer_relationship"],"allowedActions":["CLASSIFY_TRANSFER","IGNORE"]}'::jsonb) RETURNING id`, h.f.householdID, source).Scan(&item))
	tx, err := h.f.pool.Begin(h.ctx)
	tg1Must(err)
	tg1Must(ProjectReviewItem(h.ctx, tx, h.f.householdID, item, 0, "", h.f.chatID))
	tg1Must(tx.Commit(h.ctx))
	tg1Must(h.f.pool.QueryRow(h.ctx, `SELECT id FROM review_request WHERE review_item_id=$1`, item).Scan(&h.reviewID))
	h.txID = candidate
	h.deliver()
}

func (h *tg1Harness) openReview() {

	if h.openEvidenceReview() {
		return
	}
	switch {
	case h.kind == "PAYSLIP_CONFIRMATION" || h.kind == "MISSING_PAY_DATE":
		h.itemID, h.imageID = h.seedPayslip(fmt.Sprint(h.chatB))
		h.project(h.itemID)
		return
	case h.kind == "CYCLE_RESIDUAL_ALLOCATION":
		h.openCycle()
		return
	case h.kind == "UNKNOWN_BANK_TEMPLATE":
		h.tg1OpenBank()
		return
	case h.kind == "MISSING_AMOUNT":
		h.tg1OpenProposalAmount()
		return
	}
	if h.reconcile {
		h.openReconciliation()
		return
	}
	merchant := ""
	if h.kind == "AMBIGUOUS_CATEGORY" {
		tg1Must(h.f.pool.QueryRow(h.ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Toko Contoh') RETURNING id`, h.f.householdID).Scan(&merchant))
	}
	tg1Must(h.f.pool.QueryRow(h.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,merchant_id,created_by_user_id) VALUES($1,$4,'NEEDS_REVIEW',25000,'IDR',now(),NULLIF($2,'')::uuid,$3) RETURNING id`, h.f.householdID, merchant, h.f.userID, h.txType).Scan(&h.txID))
	if h.kind == "MISSING_TRANSACTION_DATE" || h.categorized {
		h.exec(`UPDATE transaction SET category_id=(SELECT id FROM category WHERE household_id=$1 AND slug='makan') WHERE id=$2`, h.f.householdID, h.txID)
	}
	if h.mergeSource != "" {
		h.exec(`INSERT INTO reconciliation_merge(household_id,source_transaction_id,target_transaction_id,status,created_by_user_id) VALUES($1,$2,$3,'ACTIVE',$4)`, h.f.householdID, h.mergeSource, h.txID, h.f.userID)
	}
	facts := "Nominal: Rp25.000"
	if merchant != "" {
		facts += "\nMerchant: Toko Contoh"
	}
	tx, err := h.f.pool.Begin(h.ctx)
	tg1Must(err)
	var preset []reviewdec.Decision
	if len(h.missingFacts) > 0 {
		decision, _ := reviewdec.Preset(h.kind, "transaction", h.txID)
		decision.MissingFacts = h.missingFacts
		preset = append(preset, decision)
	}
	tg1Must(EnqueueReviewRequest(h.ctx, tx, h.txID, h.kind, h.f.chatID, 0, facts, preset...))
	tg1Must(tx.Commit(h.ctx))
	tg1Must(h.f.pool.QueryRow(h.ctx, `SELECT id FROM review_request WHERE transaction_id=$1`, h.txID).Scan(&h.reviewID))
	h.deliver()
}

func (h *tg1Harness) chats() []int64 { return []int64{h.f.chatID, h.chatB} }

func (h *tg1Harness) cardMessages() []int64 {
	rows, err := h.f.pool.Query(h.ctx, `SELECT telegram_message_id FROM review_request_recipient WHERE telegram_chat_id=ANY($1) AND telegram_message_id IS NOT NULL
		UNION SELECT telegram_message_id FROM review_request_message WHERE telegram_chat_id=ANY($1)`, h.chats())
	tg1Must(err)
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		tg1Must(rows.Scan(&id))
		out = append(out, id)
	}
	return out
}

func (h *tg1Harness) audit() {

	rows, err := h.f.pool.Query(h.ctx, `SELECT id::text,type,payload_json FROM job WHERE type IN ('SEND_TELEGRAM_MESSAGE','EDIT_TELEGRAM_MESSAGE') AND (payload_json->>'chat_id')::bigint=ANY($1) ORDER BY created_at,id`, h.chats())
	tg1Must(err)
	type queued struct {
		id, kind string
		payload  []byte
	}
	var fresh []queued
	for rows.Next() {
		var job queued
		tg1Must(rows.Scan(&job.id, &job.kind, &job.payload))
		if !h.checked[job.id] {
			fresh = append(fresh, job)
		}
	}
	rows.Close()
	cards := h.cardMessages()
	for _, job := range fresh {
		h.checked[job.id] = true
		var payload struct {
			ReviewRequestID string                `json:"review_request_id"`
			MessageID       int64                 `json:"message_id"`
			Text            string                `json:"text"`
			ReplyMarkup     *InlineKeyboardMarkup `json:"reply_markup"`
		}
		tg1Must(json.Unmarshal(job.payload, &payload))
		if problems := copyViolations(payload.Text); payload.Text != "" && len(problems) > 0 {
			tg1ContractFail("copy audit: %v in %q", problems, payload.Text)
		}
		if payload.ReplyMarkup != nil {
			for _, row := range payload.ReplyMarkup.InlineKeyboard {
				for _, button := range row {
					if problems := copyViolations(button.Text); len(problems) > 0 {
						tg1ContractFail("copy audit: %v in button %q", problems, button.Text)
					}
				}
			}
		}
		switch job.kind {
		case "SEND_TELEGRAM_MESSAGE":
			if payload.ReviewRequestID == "" {
				tg1ContractFail("a send without a bound card: %s", job.payload)
			}
		case "EDIT_TELEGRAM_MESSAGE":
			if !slices.Contains(cards, payload.MessageID) {
				tg1ContractFail("an edit of a message that is not a card of this review: %s (cards %v)", job.payload, cards)
			}
		}
	}
}

func (h *tg1Harness) absorb() {

	rows, err := h.f.pool.Query(h.ctx, `SELECT id::text FROM job WHERE type IN ('SEND_TELEGRAM_MESSAGE','EDIT_TELEGRAM_MESSAGE') AND (payload_json->>'chat_id')::bigint=ANY($1)`, h.chats())
	tg1Must(err)
	defer rows.Close()
	for rows.Next() {
		var id string
		tg1Must(rows.Scan(&id))
		h.checked[id] = true
	}
}

func (h *tg1Harness) openUbahDate() {

	h.tapLabel("Ubah")
	h.tapLabel("Tanggal")
}

func (h *tg1Harness) releaseLegacyQueue() {

	h.exec(`INSERT INTO job(type,payload_json,max_attempts) SELECT 'SEND_TELEGRAM_MESSAGE',queued_payload,8 FROM review_request_recipient WHERE delivery_status='QUEUED' AND queued_payload IS NOT NULL AND telegram_chat_id=ANY($1)`, h.chats())
	h.exec(`UPDATE review_request_recipient SET delivery_status='PENDING',queued_payload=NULL WHERE delivery_status='QUEUED' AND queued_payload IS NOT NULL AND telegram_chat_id=ANY($1)`, h.chats())
}

func (h *tg1Harness) deliver() {

	h.audit()
	h.releaseLegacyQueue()
	for {
		rows, err := h.f.pool.Query(h.ctx, `SELECT id::text,type,payload_json FROM job WHERE type IN ('SEND_TELEGRAM_MESSAGE','EDIT_TELEGRAM_MESSAGE','RETIRE_TELEGRAM_REVIEW_CARD') AND status='PENDING' AND (payload_json->>'chat_id')::bigint=ANY($1) ORDER BY created_at,id`, h.chats())
		tg1Must(err)
		type queued struct {
			id, kind string
			payload  []byte
		}
		var jobs []queued
		for rows.Next() {
			var job queued
			tg1Must(rows.Scan(&job.id, &job.kind, &job.payload))
			jobs = append(jobs, job)
		}
		rows.Close()
		if len(jobs) == 0 {
			return
		}
		for _, job := range jobs {
			h.deliverOne(job.id, job.kind, job.payload)
			h.exec(`UPDATE job SET status='SUCCEEDED',finished_at=now() WHERE id=$1`, job.id)
		}
	}
}

func (h *tg1Harness) deliverOne(jobID, kind string, raw []byte) {

	switch kind {
	case "SEND_TELEGRAM_MESSAGE":
		var payload SendPayload
		tg1Must(json.Unmarshal(raw, &payload))
		messageID := tg1NextMessageID()
		h.exec(`INSERT INTO telegram_outbound_delivery(job_id,household_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,$3,$4)`, jobID, h.f.householdID, payload.ChatID, messageID)
		if payload.ReviewRequestID != "" {
			if payload.SettledCard {
				tg1Must(h.p.markCardSettled(h.ctx, payload.ReviewRequestID, payload.ChatID, messageID))
			}
			tg1Must(h.p.BindReviewMessageAs(h.ctx, payload.ReviewRequestID, payload.ChatID, messageID, payload.Text, payload.AssistantShown))
			if payload.UbahUntil != "" {
				tg1Must(h.p.armUbahFromSend(h.ctx, payload, messageID))
			}
		}
		h.remember(messageID, payload.Text, payload.ReplyMarkup)
	case "EDIT_TELEGRAM_MESSAGE":
		var payload EditPayload
		tg1Must(json.Unmarshal(raw, &payload))
		tg1Must(h.p.RecordReviewCardText(h.ctx, payload.ChatID, payload.MessageID, payload.Text))
		h.remember(payload.MessageID, payload.Text, payload.ReplyMarkup)
	}
}

func (h *tg1Harness) remember(messageID int64, text string, markup *InlineKeyboardMarkup) {
	h.texts[messageID] = text
	h.markups[messageID] = nil
	if markup != nil {
		for _, row := range markup.InlineKeyboard {
			for _, button := range row {
				h.markups[messageID] = append(h.markups[messageID], button.Text+"|"+button.CallbackData)
			}
		}
	}
}

func (h *tg1Harness) card(chat int64) (int64, string, []string) {

	var messageID int64
	tg1Must(h.f.pool.QueryRow(h.ctx, `SELECT COALESCE(telegram_message_id,0) FROM review_request_recipient WHERE review_request_id=$1 AND telegram_chat_id=$2`, h.reviewID, chat).Scan(&messageID))
	return messageID, h.texts[messageID], h.markups[messageID]
}

func (h *tg1Harness) current() (int64, string, []string) { return h.card(h.f.chatID) }

func (h *tg1Harness) categoryID(name string) string {
	var id string
	tg1Must(h.f.pool.QueryRow(h.ctx, `SELECT id FROM category WHERE household_id=$1 AND name=$2`, h.f.householdID, name).Scan(&id))
	return id
}

func (h *tg1Harness) tapOn(chat, messageID int64, text, data string) {

	update := callbackUpdate(chat, messageID, data)
	update.CallbackQuery.Message.Text = text
	raw, err := json.Marshal(update)
	tg1Must(err)
	source := tg1SeedSourceE(h.ctx, h.f, fmt.Sprintf("contract-tap-%d", tg1NextMessageID()), raw)
	tg1Must(h.p.Process(h.ctx, source))
	h.deliver()
}

func (h *tg1Harness) tap(data string) {

	messageID, text, _ := h.current()
	h.tapOn(h.f.chatID, messageID, text, data)
}

func (h *tg1Harness) tapLabel(label string) {

	_, _, buttons := h.current()
	for _, button := range buttons {
		if strings.HasPrefix(button, label+"|") {
			h.tap(strings.TrimPrefix(button, label+"|"))
			return
		}
	}
	tg1ContractFail("no %q button on the card: %v", label, buttons)
}

func (h *tg1Harness) reply(text string) {

	messageID, _, _ := h.current()
	_, err := tg1SendTextE(h.ctx, h.f, h.p, text, messageID)
	tg1Must(err)
	h.deliver()
}

func (h *tg1Harness) replyTo(messageID int64, text string) {

	_, err := tg1SendTextE(h.ctx, h.f, h.p, text, messageID)
	tg1Must(err)
	h.deliver()
}

func (h *tg1Harness) wantNoButton(label string) {

	_, text, buttons := h.current()
	for _, button := range buttons {
		if strings.HasPrefix(button, label+"|") {
			tg1ContractFail("card offers %q:\n%s", label, text)
		}
	}
}

func (h *tg1Harness) wantType(typ, status string) {

	var gotType, gotStatus string
	tg1Must(h.f.pool.QueryRow(h.ctx, `SELECT type,status FROM transaction WHERE id=$1`, h.txID).Scan(&gotType, &gotStatus))
	if gotType != typ || gotStatus != status {
		tg1ContractFail("transaction = %s / %s, want %s / %s", gotType, gotStatus, typ, status)
	}
}

func (h *tg1Harness) plain(text string) {

	_, err := tg1SendTextE(h.ctx, h.f, h.p, text, 0)
	tg1Must(err)
	h.deliver()
}

func (h *tg1Harness) chat(text string) {

	h.audit()
	_, err := tg1SendTextE(h.ctx, h.f, h.p, text, 0)
	tg1Must(err)
	h.absorb()
}

func (h *tg1Harness) wantAssistantCalls(count int) {

	if h.picker.agentCalls != count {
		tg1ContractFail("assistant calls = %d, want %d", h.picker.agentCalls, count)
	}
}

func (h *tg1Harness) wantTurns(user, assistant string) {

	var gotUser, gotAssistant string
	tg1Must(h.f.pool.QueryRow(h.ctx, `SELECT COALESCE(max(message_text) FILTER (WHERE role='USER'),''),COALESCE(max(message_text) FILTER (WHERE role='ASSISTANT'),'') FROM telegram_conversation_turn WHERE household_id=$1 AND telegram_chat_id=$2 AND public_context_json->>'step_engine'='true' AND message_text ILIKE ANY(ARRAY[$3,$4])`, h.f.householdID, h.f.chatID, user, "%"+assistant+"%").Scan(&gotUser, &gotAssistant))
	if gotUser != user || !strings.Contains(gotAssistant, assistant) {
		tg1ContractFail("conversation turns = %q / %q, want %q / %q", gotUser, gotAssistant, user, assistant)
	}
}

func (h *tg1Harness) threadReply(text string) {

	messageID, _, _ := h.current()
	followUp := tg1NextMessageID()
	h.absorb()
	tg1SeedBotMessageE(h.ctx, h.f, "Catatan tambahan.", messageID, followUp)
	h.absorb()
	_, err := tg1SendTextE(h.ctx, h.f, h.p, text, followUp)
	tg1Must(err)
	h.deliver()
}

func (h *tg1Harness) fastLane(text string) bool {

	messageID, _, _ := h.current()
	source := tg1SeedTextE(h.ctx, h.f, text, tg1NextMessageID(), messageID)
	handedOff, err := h.p.ProcessCardAnswer(h.ctx, source)
	tg1Must(err)
	h.deliver()
	return handedOff
}

func (h *tg1Harness) wantCard(parts ...string) {

	_, text, _ := h.current()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			tg1ContractFail("card lacks %q:\n%s", part, text)
		}
	}
}

func (h *tg1Harness) wantButtons(labels ...string) {

	_, text, buttons := h.current()
	for _, label := range labels {
		found := false
		for _, button := range buttons {
			found = found || strings.HasPrefix(button, label+"|")
		}
		if !found {
			tg1ContractFail("card lacks the %q button: %v\n%s", label, buttons, text)
		}
	}
}

func (h *tg1Harness) wantNoButtons() {

	_, text, buttons := h.current()
	for _, button := range buttons {
		if button != "Ubah|"+callbackUbah {
			tg1ContractFail("a finished card still has buttons %v:\n%s", buttons, text)
		}
	}
}

func (h *tg1Harness) wantTransaction(status, merchant, category string) {

	var gotStatus, gotMerchant, gotCategory string
	tg1Must(h.f.pool.QueryRow(h.ctx, `SELECT t.status,COALESCE(m.normalized_name,''),COALESCE(c.name,'') FROM transaction t LEFT JOIN merchant m ON m.id=t.merchant_id LEFT JOIN category c ON c.id=t.category_id WHERE t.id=$1`, h.txID).Scan(&gotStatus, &gotMerchant, &gotCategory))
	if gotStatus != status || gotMerchant != merchant || gotCategory != category {
		tg1ContractFail("transaction = %s / %q / %q, want %s / %q / %q", gotStatus, gotMerchant, gotCategory, status, merchant, category)
	}
}

func (h *tg1Harness) wantAlias(want bool) {

	var count int
	tg1Must(h.f.pool.QueryRow(h.ctx, `SELECT count(*) FROM merchant_alias WHERE household_id=$1 AND auto_apply AND created_from_user_confirmation`, h.f.householdID).Scan(&count))
	if (count > 0) != want {
		tg1ContractFail("remembered merchant rules = %d, want present=%v", count, want)
	}
}

func (h *tg1Harness) wantItemActive() {

	var got string
	tg1Must(h.f.pool.QueryRow(h.ctx, `SELECT ri.status FROM review_item ri JOIN review_request r ON r.review_item_id=ri.id WHERE r.id=$1`, h.reviewID).Scan(&got))
	if got != "OPEN" && got != "PENDING_SEND" {
		tg1ContractFail("review item = %s, want it still active", got)
	}
}

func (h *tg1Harness) wantTransfer(typ, status, purpose, account string) {

	var gotType, gotStatus, gotPurpose, gotAccount, merchant string
	tg1Must(h.f.pool.QueryRow(h.ctx, `SELECT t.type,t.status,t.purpose,COALESCE(w.name,''),COALESCE(t.merchant_id::text,'') FROM transaction t LEFT JOIN wealth_account w ON w.id=t.related_wealth_account_id WHERE t.id=$1`, h.txID).Scan(&gotType, &gotStatus, &gotPurpose, &gotAccount, &merchant))
	if gotType != typ || gotStatus != status || gotPurpose != purpose || gotAccount != account || merchant != "" {
		tg1ContractFail("transaction = %s / %s / %s / %q / merchant %q, want %s / %s / %s / %q / none", gotType, gotStatus, gotPurpose, gotAccount, merchant, typ, status, purpose, account)
	}
	var merchantAliases int
	tg1Must(h.f.pool.QueryRow(h.ctx, `SELECT count(*) FROM merchant WHERE household_id=$1`, h.f.householdID).Scan(&merchantAliases))
	if merchantAliases != 0 {
		tg1ContractFail("an account name was saved as a merchant")
	}
}

func (h *tg1Harness) wantItem(status string) {

	var got string
	tg1Must(h.f.pool.QueryRow(h.ctx, `SELECT ri.status FROM review_item ri JOIN review_request r ON r.review_item_id=ri.id WHERE r.id=$1`, h.reviewID).Scan(&got))
	if got != status {
		tg1ContractFail("review item = %s, want %s", got, status)
	}
}

func (h *tg1Harness) wantModelCalls(count int) {

	if len(h.picker.tools) != count {
		tg1ContractFail("model calls = %d, want %d", len(h.picker.tools), count)
	}
}

func (h *tg1Harness) wantAnswered(sources ...string) {

	tg1WantInteractionE(h.ctx, h.f, interactionAnswered, sources...)
}

func (h *tg1Harness) wantJobs(sql string, want int, args ...any) {

	var got int
	tg1Must(h.f.pool.QueryRow(h.ctx, sql, args...).Scan(&got))
	if got != want {
		tg1ContractFail("%s = %d, want %d", sql, got, want)
	}
}

const (
	tg1PayslipHeldDecision     = `{"version":1,"reasonCode":"PAYSLIP_CONFIRMATION","decisionClass":"HUMAN_POLICY_CHOICE","interactionMode":"POLICY_CHOICE","knownFacts":{},"missingFacts":["salary_classification"],"allowedActions":["HOUSEHOLD_POLICY","ORDINARY_INCOME","IGNORE"],"whyNotAutoConfirm":"the payslip's gross pay, allowances and deductions do not add up to net pay","decisionSource":"DETERMINISTIC"}`
	tg1PayslipFirstDecision    = `{"version":1,"reasonCode":"MISSING_PAY_DATE","decisionClass":"HUMAN_POLICY_CHOICE","interactionMode":"POLICY_CHOICE","knownFacts":{},"missingFacts":["transaction_at","salary_classification"],"allowedActions":["SET_PAY_DATE","PRIMARY_SALARY","ORDINARY_INCOME","IGNORE"],"whyNotAutoConfirm":"pay date is absent and the first salary source requires household classification","decisionSource":"DETERMINISTIC"}`
	tg1PayslipDateOnlyDecision = `{"version":1,"reasonCode":"MISSING_PAY_DATE","decisionClass":"EVIDENCE_GAP","interactionMode":"SINGLE_FIELD","knownFacts":{},"missingFacts":["transaction_at"],"allowedActions":["SET_PAY_DATE","IGNORE"],"whyNotAutoConfirm":"the pay date is not present in the evidence","decisionSource":"DETERMINISTIC"}`
	tg1CycleDecision           = `{"version":1,"reasonCode":"CYCLE_RESIDUAL_ALLOCATION","decisionClass":"HUMAN_POLICY_CHOICE","missingFacts":["residual_allocation"],"allowedActions":["ALLOCATE_RETAINED_BALANCE","TRANSACTION_MISSING","LEAVE_UNALLOCATED"],"interactionMode":"POLICY_CHOICE"}`
	tg1CycleResidualFixture    = "1200000"
	tg1PayslipDonePrefix       = "✅ Tersimpan: Gaji · Rp8.500.000. Siklus baru mulai "
)

func tg1WithLargeLeftover() tg1Option {
	return func(h *tg1Harness) error { h.largeLeftover = true; return nil }
}

func tg1WithOtherPrimaryEmployer() tg1Option {
	return func(h *tg1Harness) error { h.otherPrimary = true; return nil }
}

func tg1WithPrimarySalary() tg1Option {
	return func(h *tg1Harness) error { h.primary = true; return nil }
}

func tg1WithSavingsAccounts(names ...string) tg1Option {
	return func(h *tg1Harness) error {
		for _, name := range names {
			h.exec(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,$2,'ASSET','DEPOSIT','SAVINGS')`, h.f.householdID, name)
		}
		return nil
	}
}

func (h *tg1Harness) seedPayslip(label string) (itemID, imageID string) {

	stamp := testsupport.UniqueStamp()
	var attachment, document, proposal string
	tg1Must(h.f.pool.QueryRow(h.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, h.f.householdID, fmt.Sprintf("contract-payslip-%s-%d", label, stamp), []byte(fmt.Sprint(stamp))).Scan(&imageID))
	tg1Must(h.f.pool.QueryRow(h.ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',100,10,10,$3) RETURNING id`, h.f.householdID, []byte(fmt.Sprint(stamp)), fmt.Sprintf("contract/%d.png", stamp)).Scan(&attachment))
	tg1Must(h.f.pool.QueryRow(h.ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'PAYSLIP','NEEDS_REVIEW') RETURNING id`, h.f.householdID, imageID, attachment).Scan(&document))
	tg1Must(h.f.pool.QueryRow(h.ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,currency,transaction_at,counterparty_raw,description,confidence,proposal_status,metadata_json) VALUES($1,$2,'INCOME',8500000,'IDR',now(),'PT Contoh','Penghasilan dari slip gaji',.99,'NEEDS_REVIEW',jsonb_build_object('period','2026-09','document_id',$3::uuid)) RETURNING id`, h.f.householdID, imageID, document).Scan(&proposal))
	decision, reviewType := tg1PayslipFirstDecision, "MISSING_PAY_DATE"
	switch {
	case h.kind == "PAYSLIP_CONFIRMATION":
		decision, reviewType = tg1PayslipHeldDecision, "PAYSLIP_CONFIRMATION"
		h.primary = true
	case h.primary:
		decision = tg1PayslipDateOnlyDecision
	}
	if h.primary {
		employer := "PT Contoh"
		if h.otherPrimary {
			employer = "PT Lain"
		}
		h.exec(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,$3,lower($3),true) ON CONFLICT DO NOTHING`, h.f.householdID, h.f.userID, employer)
	}
	tg1Must(h.f.pool.QueryRow(h.ctx, `INSERT INTO review_item(household_id,proposal_id,source_event_id,document_id,review_type,status,decision) VALUES($1,$2,$3,$4,$5,'OPEN',$6::jsonb) RETURNING id`, h.f.householdID, proposal, imageID, document, reviewType, decision).Scan(&itemID))
	return itemID, imageID
}

func (h *tg1Harness) project(itemID string) {

	tx, err := h.f.pool.Begin(h.ctx)
	tg1Must(err)
	tg1Must(ProjectReviewItem(h.ctx, tx, h.f.householdID, itemID, 0, "", h.f.chatID))
	tg1Must(tx.Commit(h.ctx))
	tg1Must(h.f.pool.QueryRow(h.ctx, `SELECT id FROM review_request WHERE review_item_id=$1`, itemID).Scan(&h.reviewID))
	h.deliver()
}

func (h *tg1Harness) openCycle() {

	var salarySource, source, start, end, caseID string
	tg1Must(h.f.pool.QueryRow(h.ctx, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'PT Contoh','pt contoh',true) RETURNING id`, h.f.householdID, h.f.userID).Scan(&salarySource))
	tg1Must(h.f.pool.QueryRow(h.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),'{}','PROCESSED') RETURNING id`, h.f.householdID, fmt.Sprintf("contract-cycle-%d", h.chatB)).Scan(&source))
	salary := func(period string) string {
		var paid, event string
		tg1Must(h.f.pool.QueryRow(h.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1,'2025-01-01',now()) RETURNING id`, h.f.householdID).Scan(&paid))
		tg1Must(h.f.pool.QueryRow(h.ctx, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,$3::date,$3::date,1,$4,'CONFIRMED',$5) RETURNING id`, salarySource, h.f.householdID, period, paid, source).Scan(&event))
		return event
	}
	income := tg1CycleResidualFixture
	if h.largeLeftover {
		income = "150000000"
	}
	start, end = salary("2026-08-25"), salary("2026-09-25")
	h.exec(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',$2::numeric,'2026-09-01T12:00:00+07:00',now())`, h.f.householdID, income)
	tg1Must(h.f.pool.QueryRow(h.ctx, `INSERT INTO cycle_residual_case(household_id,start_salary_event_id,end_salary_event_id,cycle_start,cycle_end,basis_income_idr,basis_expense_idr,basis_savings_idr,basis_residual_idr) VALUES($1,$2,$3,'2026-08-25','2026-09-25',$4::numeric,0,0,$4::numeric) RETURNING id`, h.f.householdID, start, end, income).Scan(&caseID))
	h.caseID = caseID
	tg1Must(h.f.pool.QueryRow(h.ctx, `INSERT INTO review_item(household_id,cycle_residual_case_id,review_type,status,decision) VALUES($1,$2,'CYCLE_RESIDUAL_ALLOCATION','PENDING_SEND',$3::jsonb) RETURNING id`, h.f.householdID, caseID, tg1CycleDecision).Scan(&h.itemID))
	h.project(h.itemID)
}

func (h *tg1Harness) wantButtonLabels(labels ...string) {

	_, text, buttons := h.current()
	got := make([]string, 0, len(buttons))
	for _, button := range buttons {
		got = append(got, strings.SplitN(button, "|", 2)[0])
	}
	if !slices.Equal(got, labels) {
		tg1ContractFail("buttons = %q, want %q\n%s", got, labels, text)
	}
}

func (h *tg1Harness) wantSalary(status, amount, monthDay string, count int) {

	var got int
	var gotStatus, gotAmount, gotDay string
	tg1Must(h.f.pool.QueryRow(h.ctx, `SELECT count(*),COALESCE(max(t.status),''),COALESCE(max(t.amount::text),''),COALESCE(max(to_char(t.transaction_at AT TIME ZONE 'Asia/Jakarta','MM-DD')),'')
		FROM transaction t JOIN transaction_evidence e ON e.transaction_id=t.id AND e.evidence_type='PAYSLIP_IMAGE' AND e.source_event_id=$1`, h.imageID).Scan(&got, &gotStatus, &gotAmount, &gotDay))
	if got != count || (count > 0 && (gotStatus != status || gotAmount != amount || (monthDay != "" && gotDay != monthDay))) {
		tg1ContractFail("payslip transactions = %d / %s / %s / %s, want %d / %s / %s / %s", got, gotStatus, gotAmount, gotDay, count, status, amount, monthDay)
	}
}

func (h *tg1Harness) wantResolution(action string) {

	var status, got string
	tg1Must(h.f.pool.QueryRow(h.ctx, `SELECT status,COALESCE(resolution_action,'') FROM review_item WHERE id=$1`, h.itemID).Scan(&status, &got))
	if status != "RESOLVED" || got != action {
		tg1ContractFail("review item = %s / %s, want RESOLVED / %s", status, got, action)
	}
}

func (h *tg1Harness) wantAllocations(want ...string) {

	rows, err := h.f.pool.Query(h.ctx, `SELECT w.name||' '||a.amount_idr::text FROM cycle_residual_allocation a JOIN wealth_account w ON w.id=a.wealth_account_id WHERE a.cycle_residual_case_id=$1 ORDER BY w.name`, h.caseID)
	tg1Must(err)
	defer rows.Close()
	var got []string
	for rows.Next() {
		var line string
		tg1Must(rows.Scan(&line))
		got = append(got, line)
	}
	if !slices.Equal(got, want) {
		tg1ContractFail("allocations = %q, want %q", got, want)
	}
}

func (h *tg1Harness) buttonData(label string) string {

	_, _, buttons := h.current()
	for _, button := range buttons {
		if strings.HasPrefix(button, label+"|") {
			return strings.TrimPrefix(button, label+"|")
		}
	}
	tg1ContractFail("no %q button on the card: %v", label, buttons)
	return ""
}

func (h *tg1Harness) question(replyTo int64, text string) {

	h.audit()
	_, err := tg1SendTextE(h.ctx, h.f, h.p, text, replyTo)
	tg1Must(err)
	h.absorb()
}

func (h *tg1Harness) staleTapOn(chat, messageID int64, text, data string) {

	h.audit()
	update := callbackUpdate(chat, messageID, data)
	update.CallbackQuery.Message.Text = text
	raw, err := json.Marshal(update)
	tg1Must(err)
	source := tg1SeedSourceE(h.ctx, h.f, fmt.Sprintf("contract-stale-%d", tg1NextMessageID()), raw)
	tg1Must(h.p.Process(h.ctx, source))
	h.absorb()
}

func (h *tg1Harness) wantNoBoundPrompt() {

	h.wantJobs(`SELECT count(*) FROM job WHERE type IN ('SEND_TELEGRAM_MESSAGE','EDIT_TELEGRAM_MESSAGE') AND payload_json->>'text' LIKE '%Balas pesan ini%' AND (payload_json->>'chat_id')::bigint=ANY($1)`, 0, h.chats())
}

var tg1Months = [...]string{"Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"}

func tg1YesterdayLabel() (string, string) {
	day := time.Now().In(jakartaLocation()).AddDate(0, 0, -1)
	return day.Format("2") + " " + tg1Months[day.Month()-1], day.Format("01-02")
}

type tg1Fail struct{ msg string }

func (e tg1Fail) Error() string { return e.msg }

func tg1ContractFail(format string, args ...any) { panic(tg1Fail{fmt.Sprintf(format, args...)}) }
func tg1Must(err error) {
	if err != nil {
		panic(tg1Fail{err.Error()})
	}
}

func tg1Recover(fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			switch v := r.(type) {
			case tg1Fail:
				err = v
			case error:
				err = v
			default:
				err = fmt.Errorf("%v", v)
			}
		}
	}()
	return fn()
}

type tg1Fixture struct {
	pool        *pgxpool.Pool
	householdID string
	userID      string
	sourceID    string
	chatID      int64
	update      telegramUpdate
	state       *agentState
}
type tg1FakeCall struct {
	Method string
	Body   map[string]any
}
type tg1Fake struct {
	mu      sync.Mutex
	calls   []tg1FakeCall
	respond func(method string) (int, string)
}

func (f *tg1Fake) recorded() []tg1FakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]tg1FakeCall(nil), f.calls...)
}

func tg1NewBot(respond func(method string) (int, string)) (*Bot, *tg1Fake, func()) {
	fake := &tg1Fake{respond: respond}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := strings.TrimPrefix(r.URL.Path, "/bottoken/")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		fake.mu.Lock()
		fake.calls = append(fake.calls, tg1FakeCall{Method: method, Body: body})
		fake.mu.Unlock()
		status, response := http.StatusOK, `{"ok":true,"result":true}`
		if fake.respond != nil {
			status, response = fake.respond(method)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(response))
	}))
	bot := NewBot("token")
	bot.base = server.URL
	return bot, fake, server.Close
}

func tg1MakeFixture(label string) (tg1Fixture, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return tg1Fixture{}, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return tg1Fixture{}, err
	}
	stamp := testsupport.UniqueStamp()
	chatID := stamp
	var householdID, userID, sourceID string
	if err := pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("agent %s %d", label, stamp)).Scan(&householdID); err != nil {
		pool.Close()
		return tg1Fixture{}, err
	}
	if err := pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("agent-%s-%d@example.test", label, stamp)).Scan(&userID); err != nil {
		pool.Close()
		return tg1Fixture{}, err
	}
	if _, err := pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, householdID, userID); err != nil {
		pool.Close()
		return tg1Fixture{}, err
	}
	if _, err := pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, chatID, householdID, userID); err != nil {
		pool.Close()
		return tg1Fixture{}, err
	}
	if err := pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED') RETURNING id`, householdID, fmt.Sprintf("agent-%s-%d", label, stamp), []byte(fmt.Sprintf("agent-%s-%d", label, stamp))).Scan(&sourceID); err != nil {
		pool.Close()
		return tg1Fixture{}, err
	}
	update := telegramUpdate{}
	update.Message.From.ID = chatID
	update.Message.Chat.ID = chatID
	update.Message.MessageID = 1
	return tg1Fixture{pool: pool, householdID: householdID, userID: userID, sourceID: sourceID, chatID: chatID, update: update,
		state: &agentState{SourceEventID: sourceID, HouseholdID: householdID, Update: update, Now: time.Now().In(jakartaLocation()), ModelPhases: 1}}, nil
}

func (f tg1Fixture) seedSourceEventE(ctx context.Context, label string, payload []byte) (string, error) {
	var id string
	if err := f.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_CALLBACK',$2,now(),$3,'RECEIVED') RETURNING id`, f.householdID, label, payload).Scan(&id); err != nil {
		return "", err
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2)`, id, payload); err != nil {
		return "", err
	}
	return id, nil
}

func tg1SeedText(ctx context.Context, f tg1Fixture, text string, messageID, replyTo int64) (string, error) {
	update := f.update
	update.Message.Text = text
	update.Message.MessageID = messageID
	if replyTo != 0 {
		update.Message.ReplyToMessage = replyToMessage(replyTo)
	}
	raw, err := json.Marshal(update)
	if err != nil {
		return "", err
	}
	stamp := testsupport.UniqueStamp()
	var sourceID string
	if err := f.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_message_id,telegram_chat_id) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED',$4,$5) RETURNING id`,
		f.householdID, fmt.Sprintf("seed-%d-%d", stamp, messageID), []byte(fmt.Sprintf("seed-%d-%d", stamp, messageID)), messageID, f.chatID).Scan(&sourceID); err != nil {
		return "", err
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, sourceID, string(raw)); err != nil {
		return "", err
	}
	return sourceID, nil
}

func tg1SendText(ctx context.Context, f tg1Fixture, p *Processor, text string, replyTo int64) (string, error) {
	sourceID, err := tg1SeedText(ctx, f, text, tg1NextMessageID(), replyTo)
	if err != nil {
		return "", err
	}
	return sourceID, p.ProcessAgent(ctx, sourceID)
}

var tg1MsgSeq atomic.Int64

func tg1NextMessageID() int64 { return 20000 + tg1MsgSeq.Add(1) }

func tg1SeedCallback(ctx context.Context, f tg1Fixture, label string, payload []byte) string {
	id, err := f.seedSourceEventE(ctx, label, payload)
	tg1Must(err)
	return id
}

func tg1SeedBotMessage(ctx context.Context, f tg1Fixture, text string, replyTo, messageID int64) error {
	var jobID string
	if err := f.pool.QueryRow(ctx, `INSERT INTO job(type,payload_json,status) VALUES('SEND_TELEGRAM_MESSAGE',jsonb_build_object('chat_id',$1::bigint,'reply_to_message_id',$2::bigint,'text',$3::text),'SUCCEEDED') RETURNING id::text`, f.chatID, replyTo, text).Scan(&jobID); err != nil {
		return err
	}
	_, err := f.pool.Exec(ctx, `INSERT INTO telegram_outbound_delivery(job_id,household_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,$3,$4)`, jobID, f.householdID, f.chatID, messageID)
	return err
}

func tg1InteractionEvents(ctx context.Context, f tg1Fixture, action string) ([]string, error) {
	rows, err := f.pool.Query(ctx, `SELECT COALESCE(source_type,'') FROM product_telemetry_event WHERE household_id=$1 AND event_type='INTERACTION' AND action=$2 ORDER BY occurred_at,id`, f.householdID, action)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var source string
		if err := rows.Scan(&source); err != nil {
			return nil, err
		}
		out = append(out, source)
	}
	return out, nil
}

func tg1WantInteraction(ctx context.Context, f tg1Fixture, action string, want ...string) {
	got, err := tg1InteractionEvents(ctx, f, action)
	tg1Must(err)
	if fmt.Sprintf("%q", got) != fmt.Sprintf("%q", want) {
		tg1ContractFail("%s telemetry = %q, want %q", action, got, want)
	}
}

func tg1FixtureMust(label string) tg1Fixture {
	f, err := tg1MakeFixture(label)
	tg1Must(err)
	return f
}
func tg1SendTextE(ctx context.Context, f tg1Fixture, p *Processor, text string, replyTo int64) (string, error) {
	return tg1SendText(ctx, f, p, text, replyTo)
}
func tg1SeedBotMessageE(ctx context.Context, f tg1Fixture, text string, replyTo, messageID int64) {
	tg1Must(tg1SeedBotMessage(ctx, f, text, replyTo, messageID))
}
func tg1WantInteractionE(ctx context.Context, f tg1Fixture, action string, want ...string) {
	tg1WantInteraction(ctx, f, action, want...)
}
func tg1SeedSourceE(ctx context.Context, f tg1Fixture, label string, payload []byte) string {
	id, err := f.seedSourceEventE(ctx, label, payload)
	tg1Must(err)
	return id
}
func tg1SeedTextE(ctx context.Context, f tg1Fixture, text string, messageID, replyTo int64) string {
	id, err := tg1SeedText(ctx, f, text, messageID, replyTo)
	tg1Must(err)
	return id
}

func (h *tg1Harness) openEvidenceReview() bool { return false }

type tg1EvidenceSetup struct{}

const tg1ContractDone = "✅ Tersimpan: Warung Contoh · Makan · Rp25.000"

func (h *tg1Harness) tg1OpenBank()           { tg1ContractFail("bank kind not in tg1 scope") }
func (h *tg1Harness) tg1OpenProposalAmount() { tg1ContractFail("amount kind not in tg1 scope") }
