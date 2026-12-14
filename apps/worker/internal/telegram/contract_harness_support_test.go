package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

var contractStampOffset atomic.Int64

type scriptedPicker struct {
	agentCalls int
	script     []string
	err        error
	tools      [][]gateway.ToolDefinition
	inputs     []any
}

func (g *scriptedPicker) NativeToolCall(_ context.Context, _ string, _ string, input any, tools []gateway.ToolDefinition, _ ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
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

func (g *scriptedPicker) AgentTurn(context.Context, string, gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.agentCalls++
	return gateway.AgentResponse{Text: "Baik."}, nil
}

type contractHarness struct {
	t             *testing.T
	ctx           context.Context
	f             agentIntegrationFixture
	p             *Processor
	picker        *scriptedPicker
	kind          string
	merchantName  string
	txType        string
	reconcile     bool
	mergeSource   string
	chatB         int64
	reviewID      string
	txID          string
	otherTxID     string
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
	ev            evidenceSetup
	checked       map[string]bool
}

type contractOption func(*contractHarness)

func withExtraCategories(count int) contractOption {
	return func(h *contractHarness) {
		for index := 1; index <= count; index++ {
			h.exec(`INSERT INTO category(household_id,name,slug,sort_order) VALUES($1,$2,$3,$4)`, h.f.householdID, fmt.Sprintf("Kategori %02d", index), fmt.Sprintf("kategori-%02d", index), 10+index)
		}
	}
}

func withSecondMember() contractOption {
	return func(h *contractHarness) {
		var userB string
		mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Member','unused') RETURNING id`, fmt.Sprintf("member-%d@example.test", h.chatB)).Scan(&userB))
		h.exec(`INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'MEMBER')`, h.f.householdID, userB)
		h.exec(`INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, h.chatB, h.f.householdID, userB)
	}
}

func withTransactionType(kind string) contractOption {
	return func(h *contractHarness) { h.txType = kind }
}

func withMerchantName(name string) contractOption {
	return func(h *contractHarness) { h.merchantName = name }
}

func withAssetAccounts(names ...string) contractOption {
	return func(h *contractHarness) {
		for _, name := range names {
			h.exec(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,$2,'ASSET','GOLD','OTHER')`, h.f.householdID, name)
		}
	}
}

func withAssetAccountAt(name, institution string) contractOption {
	return func(h *contractHarness) {
		h.exec(`INSERT INTO wealth_account(household_id,name,institution,side,wealth_type,usage_role) VALUES($1,$2,$3,'ASSET','GOLD','OTHER')`, h.f.householdID, name, institution)
	}
}

func withInvestmentAccounts(names ...string) contractOption {
	return func(h *contractHarness) {
		for _, name := range names {
			h.exec(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,$2,'ASSET','MUTUAL_FUND','INVESTMENT')`, h.f.householdID, name)
		}
	}
}

func withMergeCandidate() contractOption {
	return func(h *contractHarness) { h.reconcile = true }
}

func withActiveMergeTarget() contractOption {
	return func(h *contractHarness) {
		var duplicate string
		h.exec(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,voided_at) VALUES($1,'EXPENSE','VOIDED',25000,now(),now())`, h.f.householdID)
		mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT id::text FROM transaction WHERE household_id=$1 AND status='VOIDED'`, h.f.householdID).Scan(&duplicate))
		h.mergeSource = duplicate
	}
}

func newContractHarness(t *testing.T, kind string, options ...contractOption) *contractHarness {
	t.Helper()
	return newContractHarnessOn(t, newAgentIntegrationFixture(t, "contract"), kind, options...)
}

func newContractHarnessOn(t *testing.T, f agentIntegrationFixture, kind string, options ...contractOption) *contractHarness {
	t.Helper()
	ctx := context.Background()
	picker := &scriptedPicker{}
	h := &contractHarness{t: t, ctx: ctx, f: f, p: NewProcessor(f.pool, picker), picker: picker, kind: kind,
		merchantName: "Toko Contoh", txType: "EXPENSE",
		chatB: testsupport.UniqueStamp() + contractStampOffset.Add(1), checked: map[string]bool{}}
	h.seedCategories()
	for _, option := range options {
		option(h)
	}
	h.openReview()
	return h
}

func (h *contractHarness) seedCategories() {
	h.t.Helper()
	for index, row := range [][3]string{{"Makan", "makan"}, {"Transportasi", "transportasi"}, {"Belanja", "belanja"}} {
		h.exec(`INSERT INTO category(household_id,name,slug,sort_order) VALUES($1,$2,$3,$4) ON CONFLICT (household_id, slug) WHERE parent_id IS NULL DO NOTHING`, h.f.householdID, row[0], row[1], index+1)
	}
}

func (h *contractHarness) merchantID(name string) string {
	h.t.Helper()
	h.exec(`INSERT INTO merchant(household_id,normalized_name) VALUES($1,$2) ON CONFLICT DO NOTHING`, h.f.householdID, name)
	var id string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT id FROM merchant WHERE household_id=$1 AND normalized_name=$2`, h.f.householdID, name).Scan(&id))
	return id
}

func (h *contractHarness) exec(sql string, args ...any) {
	h.t.Helper()
	_, err := h.f.pool.Exec(h.ctx, sql, args...)
	mustAgentTest(h.t, err)
}

func (h *contractHarness) openReconciliation() {
	h.t.Helper()
	var account, candidate, source, item string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Rekening Contoh','BANK','FULL_LEDGER') RETURNING id`, h.f.householdID).Scan(&account))
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO transaction(household_id,account_id,type,status,amount,transaction_at) VALUES($1,$2,'UNCLASSIFIED','NEEDS_REVIEW',500000,now()-interval '1 day') RETURNING id`, h.f.householdID, account).Scan(&candidate))
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, h.f.householdID, fmt.Sprintf("contract-xfer-%d", h.chatB), []byte("contract-xfer")).Scan(&source))
	h.exec(`INSERT INTO transfer_reconciliation_case(household_id,source_event_id,account_id,amount_idr,transaction_at,description,proposed_purpose,candidate_transaction_ids) VALUES($1,$2,$3,500000,now(),'ke tabungan','INTERNAL_TRANSFER',ARRAY[$4::uuid])`, h.f.householdID, source, account, candidate)
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'TRANSFER_CLASSIFICATION','OPEN','{"version":1,"reasonCode":"TRANSFER_CLASSIFICATION","decisionClass":"EVIDENCE_GAP","missingFacts":["transfer_relationship"],"allowedActions":["CLASSIFY_TRANSFER","IGNORE"]}'::jsonb) RETURNING id`, h.f.householdID, source).Scan(&item))
	tx, err := h.f.pool.Begin(h.ctx)
	mustAgentTest(h.t, err)
	mustAgentTest(h.t, ProjectReviewItem(h.ctx, tx, h.f.householdID, item, 0, "", h.f.chatID))
	mustAgentTest(h.t, tx.Commit(h.ctx))
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT id FROM review_request WHERE review_item_id=$1`, item).Scan(&h.reviewID))
	h.txID = candidate
	h.deliver()
}

func (h *contractHarness) openReview() {
	h.t.Helper()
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
		h.openBank()
		return
	case h.kind == "MISSING_AMOUNT":
		h.openProposalAmount()
		return
	}
	if h.reconcile {
		h.openReconciliation()
		return
	}
	merchant := ""
	if h.kind == "AMBIGUOUS_CATEGORY" {
		merchant = h.merchantID(h.merchantName)
	}
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,merchant_id,created_by_user_id) VALUES($1,$4,'NEEDS_REVIEW',25000,'IDR',now(),NULLIF($2,'')::uuid,$3) RETURNING id`, h.f.householdID, merchant, h.f.userID, h.txType).Scan(&h.txID))
	if h.kind == "MISSING_TRANSACTION_DATE" || h.categorized {
		h.exec(`UPDATE transaction SET category_id=(SELECT id FROM category WHERE household_id=$1 AND slug='makan') WHERE id=$2`, h.f.householdID, h.txID)
	}
	if h.mergeSource != "" {
		h.exec(`INSERT INTO reconciliation_merge(household_id,source_transaction_id,target_transaction_id,status,created_by_user_id) VALUES($1,$2,$3,'ACTIVE',$4)`, h.f.householdID, h.mergeSource, h.txID, h.f.userID)
	}
	facts := "Nominal: Rp25.000"
	if merchant != "" {
		facts += "\nMerchant: " + h.merchantName
	}
	tx, err := h.f.pool.Begin(h.ctx)
	mustAgentTest(h.t, err)
	var preset []reviewdec.Decision
	if len(h.missingFacts) > 0 {
		decision, _ := reviewdec.Preset(h.kind, "transaction", h.txID)
		decision.MissingFacts = h.missingFacts
		preset = append(preset, decision)
	}
	mustAgentTest(h.t, EnqueueReviewRequest(h.ctx, tx, h.txID, h.kind, h.f.chatID, 0, facts, preset...))
	mustAgentTest(h.t, tx.Commit(h.ctx))
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT id FROM review_request WHERE transaction_id=$1`, h.txID).Scan(&h.reviewID))
	h.deliver()
}

func (h *contractHarness) chats() []int64 { return []int64{h.f.chatID, h.chatB} }

func (h *contractHarness) cardMessages() []int64 {
	rows, err := h.f.pool.Query(h.ctx, `SELECT telegram_message_id FROM review_request_recipient WHERE telegram_chat_id=ANY($1) AND telegram_message_id IS NOT NULL
		UNION SELECT telegram_message_id FROM review_request_message WHERE telegram_chat_id=ANY($1)`, h.chats())
	mustAgentTest(h.t, err)
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		mustAgentTest(h.t, rows.Scan(&id))
		out = append(out, id)
	}
	return out
}

func (h *contractHarness) audit() {
	h.t.Helper()
	rows, err := h.f.pool.Query(h.ctx, `SELECT id::text,type,payload_json FROM job WHERE type IN ('SEND_TELEGRAM_MESSAGE','EDIT_TELEGRAM_MESSAGE') AND (payload_json->>'chat_id')::bigint=ANY($1) ORDER BY created_at,id`, h.chats())
	mustAgentTest(h.t, err)
	type queued struct {
		id, kind string
		payload  []byte
	}
	var fresh []queued
	for rows.Next() {
		var job queued
		mustAgentTest(h.t, rows.Scan(&job.id, &job.kind, &job.payload))
		if !h.checked[job.id] {
			fresh = append(fresh, job)
		}
	}
	rows.Close()
	cards := h.cardMessages()
	for _, job := range fresh {
		h.checked[job.id] = true
		var payload struct {
			ReviewRequestID  string                `json:"review_request_id"`
			ReplyToMessageID int64                 `json:"reply_to_message_id"`
			MessageID        int64                 `json:"message_id"`
			Text             string                `json:"text"`
			ReplyMarkup      *InlineKeyboardMarkup `json:"reply_markup"`
		}
		mustAgentTest(h.t, json.Unmarshal(job.payload, &payload))
		if problems := copyViolations(payload.Text); payload.Text != "" && len(problems) > 0 {
			h.t.Fatalf("copy audit: %v in %q", problems, payload.Text)
		}
		if payload.ReplyMarkup != nil {
			for _, row := range payload.ReplyMarkup.InlineKeyboard {
				for _, button := range row {
					if problems := copyViolations(button.Text); len(problems) > 0 {
						h.t.Fatalf("copy audit: %v in button %q", problems, button.Text)
					}
				}
			}
		}
		switch job.kind {
		case "SEND_TELEGRAM_MESSAGE":
			if payload.ReviewRequestID == "" && payload.ReplyToMessageID == 0 {
				h.t.Fatalf("a send without a bound card: %s", job.payload)
			}
		case "EDIT_TELEGRAM_MESSAGE":
			if !slices.Contains(cards, payload.MessageID) {
				h.t.Fatalf("an edit of a message that is not a card of this review: %s (cards %v)", job.payload, cards)
			}
		}
	}
}

func (h *contractHarness) absorb() {
	h.t.Helper()
	rows, err := h.f.pool.Query(h.ctx, `SELECT id::text FROM job WHERE type IN ('SEND_TELEGRAM_MESSAGE','EDIT_TELEGRAM_MESSAGE') AND (payload_json->>'chat_id')::bigint=ANY($1)`, h.chats())
	mustAgentTest(h.t, err)
	defer rows.Close()
	for rows.Next() {
		var id string
		mustAgentTest(h.t, rows.Scan(&id))
		h.checked[id] = true
	}
}

func (h *contractHarness) openUbahDate() {
	h.t.Helper()
	h.tapLabel("Ubah")
	h.tapLabel("Tanggal")
}

func (h *contractHarness) releaseLegacyQueue() {
	h.t.Helper()
	h.exec(`WITH src AS (
		SELECT id, queued_payload FROM review_request_recipient
		WHERE delivery_status='QUEUED' AND queued_payload IS NOT NULL AND telegram_chat_id=ANY($1)
		FOR UPDATE
	), ins AS (
		INSERT INTO job(type,payload_json,max_attempts)
		SELECT 'SEND_TELEGRAM_MESSAGE', src.queued_payload, 8 FROM src
		RETURNING 1
	)
	UPDATE review_request_recipient rr SET delivery_status='PENDING', queued_payload=NULL
	FROM src WHERE rr.id=src.id`, h.chats())
}

func (h *contractHarness) deliver() {
	h.t.Helper()
	h.audit()
	for {
		h.releaseLegacyQueue()
		rows, err := h.f.pool.Query(h.ctx, `UPDATE job SET status='RUNNING',locked_at=now()
			WHERE id IN (
				SELECT id FROM job
				WHERE status='PENDING' AND type IN ('SEND_TELEGRAM_MESSAGE','EDIT_TELEGRAM_MESSAGE','RETIRE_TELEGRAM_REVIEW_CARD') AND (payload_json->>'chat_id')::bigint=ANY($1)
				ORDER BY created_at,id
				FOR UPDATE SKIP LOCKED
			)
			RETURNING id::text,type,payload_json`, h.chats())
		mustAgentTest(h.t, err)
		type queued struct {
			id, kind string
			payload  []byte
		}
		var jobs []queued
		for rows.Next() {
			var job queued
			mustAgentTest(h.t, rows.Scan(&job.id, &job.kind, &job.payload))
			jobs = append(jobs, job)
		}
		rows.Close()
		if len(jobs) == 0 {
			break
		}
		for _, job := range jobs {
			h.deliverOne(job.id, job.kind, job.payload)
			h.exec(`UPDATE job SET status='SUCCEEDED',finished_at=now() WHERE id=$1`, job.id)
		}
	}
	for attempt := 0; attempt < 60; attempt++ {
		if h.num(`SELECT count(*) FROM job WHERE status='RUNNING' AND (payload_json->>'chat_id')::bigint=ANY($1)`, h.chats()) == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (h *contractHarness) deliverOne(jobID, kind string, raw []byte) {
	h.t.Helper()
	switch kind {
	case "SEND_TELEGRAM_MESSAGE":
		var payload SendPayload
		mustAgentTest(h.t, json.Unmarshal(raw, &payload))
		if open, err := h.p.ReviewProjectionOpen(h.ctx, payload.ReviewRequestID); err != nil {
			mustAgentTest(h.t, err)
		} else if !open {
			return
		}
		messageID := nextMessageID()
		h.exec(`INSERT INTO telegram_outbound_delivery(job_id,household_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,$3,$4)`, jobID, h.f.householdID, payload.ChatID, messageID)
		if payload.ReviewRequestID != "" {
			if payload.SettledCard {
				mustAgentTest(h.t, h.p.markCardSettled(h.ctx, payload.ReviewRequestID, payload.ChatID, messageID))
			}
			mustAgentTest(h.t, h.p.BindReviewMessageAs(h.ctx, payload.ReviewRequestID, payload.ChatID, messageID, payload.Text, payload.AssistantShown))
			if payload.UbahUntil != "" {
				mustAgentTest(h.t, h.p.armUbahFromSend(h.ctx, payload, messageID))
			}
		}
		h.remember(messageID, payload.Text, payload.ReplyMarkup)
	case "EDIT_TELEGRAM_MESSAGE":
		var payload EditPayload
		mustAgentTest(h.t, json.Unmarshal(raw, &payload))
		mustAgentTest(h.t, h.p.RecordReviewCardText(h.ctx, payload.ChatID, payload.MessageID, payload.Text))
		h.remember(payload.MessageID, payload.Text, payload.ReplyMarkup)
	case "RETIRE_TELEGRAM_REVIEW_CARD":
		var payload RetireCardPayload
		mustAgentTest(h.t, json.Unmarshal(raw, &payload))
		h.f.memu.Lock()
		text := h.f.texts[payload.MessageID]
		h.f.memu.Unlock()
		h.remember(payload.MessageID, text, nil)
	}
}

func (h *contractHarness) remember(messageID int64, text string, markup *InlineKeyboardMarkup) {
	if text == "" && markup == nil {
		return
	}
	h.f.memu.Lock()
	defer h.f.memu.Unlock()
	if text != "" || h.f.texts[messageID] == "" {
		h.f.texts[messageID] = text
	}
	h.f.markups[messageID] = nil
	if markup != nil {
		for _, row := range markup.InlineKeyboard {
			for _, button := range row {
				h.f.markups[messageID] = append(h.f.markups[messageID], button.Text+"|"+button.CallbackData)
			}
		}
	}
}

func (h *contractHarness) card(chat int64) (int64, string, []string) {
	h.t.Helper()
	var messageID int64
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT COALESCE(telegram_message_id,0) FROM review_request_recipient WHERE review_request_id=$1 AND telegram_chat_id=$2`, h.reviewID, chat).Scan(&messageID))
	h.f.memu.Lock()
	defer h.f.memu.Unlock()
	return messageID, h.f.texts[messageID], h.f.markups[messageID]
}

func (h *contractHarness) current() (int64, string, []string) { return h.card(h.f.chatID) }

func (h *contractHarness) categoryID(name string) string {
	var id string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT id FROM category WHERE household_id=$1 AND name=$2`, h.f.householdID, name).Scan(&id))
	return id
}

func (h *contractHarness) tapOn(chat, messageID int64, text, data string) {
	h.t.Helper()
	update := callbackUpdate(chat, messageID, data)
	update.CallbackQuery.Message.Text = text
	raw, err := json.Marshal(update)
	mustAgentTest(h.t, err)
	source := h.f.seedSourceEvent(h.ctx, h.t, fmt.Sprintf("contract-tap-%d", nextMessageID()), raw)
	mustAgentTest(h.t, h.p.Process(h.ctx, source))
	h.deliver()
}

func (h *contractHarness) tap(data string) {
	h.t.Helper()
	h.deliver()
	messageID, text, _ := h.current()
	h.tapOn(h.f.chatID, messageID, text, data)
}

func (h *contractHarness) tapLabel(label string) {
	h.t.Helper()
	h.deliver()
	_, _, buttons := h.current()
	for _, button := range buttons {
		if strings.HasPrefix(button, label+"|") {
			h.tap(strings.TrimPrefix(button, label+"|"))
			return
		}
	}
	h.t.Fatalf("no %q button on the card: %v", label, buttons)
}

func (h *contractHarness) reply(text string) {
	h.t.Helper()
	h.deliver()
	messageID, _, _ := h.current()
	_, err := sendText(h.t, h.ctx, h.f, h.p, text, messageID)
	mustAgentTest(h.t, err)
	h.deliver()
}

func (h *contractHarness) replyTo(messageID int64, text string) {
	h.t.Helper()
	h.deliver()
	_, err := sendText(h.t, h.ctx, h.f, h.p, text, messageID)
	mustAgentTest(h.t, err)
	h.deliver()
}

func (h *contractHarness) labelTogether(word string) {
	h.t.Helper()
	messageID, _, _ := h.current()
	errs := make(chan error, 2)
	start := make(chan struct{})
	for range 2 {
		source := seedText(h.t, h.ctx, h.f, word, nextMessageID(), messageID)
		go func(source string) {
			<-start
			errs <- h.p.ProcessAgent(h.ctx, source)
		}(source)
	}
	close(start)
	for range 2 {
		mustAgentTest(h.t, <-errs)
	}
	h.deliver()
}

func (h *contractHarness) wantNoButton(label string) {
	h.t.Helper()
	_, text, buttons := h.current()
	for _, button := range buttons {
		if strings.HasPrefix(button, label+"|") {
			h.t.Fatalf("card offers %q:\n%s", label, text)
		}
	}
}

func (h *contractHarness) wantType(typ, status string) {
	h.t.Helper()
	var gotType, gotStatus string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT type,status FROM transaction WHERE id=$1`, h.txID).Scan(&gotType, &gotStatus))
	if gotType != typ || gotStatus != status {
		h.t.Fatalf("transaction = %s / %s, want %s / %s", gotType, gotStatus, typ, status)
	}
}

func (h *contractHarness) plain(text string) {
	h.t.Helper()
	_, err := sendText(h.t, h.ctx, h.f, h.p, text, 0)
	mustAgentTest(h.t, err)
	h.deliver()
}

func (h *contractHarness) chat(text string) {
	h.t.Helper()
	h.audit()
	_, err := sendText(h.t, h.ctx, h.f, h.p, text, 0)
	mustAgentTest(h.t, err)
	h.absorb()
}

func (h *contractHarness) wantAssistantCalls(count int) {
	h.t.Helper()
	if h.picker.agentCalls != count {
		h.t.Fatalf("assistant calls = %d, want %d", h.picker.agentCalls, count)
	}
}

func (h *contractHarness) wantTurns(user, assistant string) {
	h.t.Helper()
	var gotUser, gotAssistant string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT COALESCE(max(message_text) FILTER (WHERE role='USER'),''),COALESCE(max(message_text) FILTER (WHERE role='ASSISTANT'),'') FROM telegram_conversation_turn WHERE household_id=$1 AND telegram_chat_id=$2 AND public_context_json->>'step_engine'='true' AND message_text ILIKE ANY(ARRAY[$3,$4])`, h.f.householdID, h.f.chatID, user, "%"+assistant+"%").Scan(&gotUser, &gotAssistant))
	if gotUser != user || !strings.Contains(gotAssistant, assistant) {
		h.t.Fatalf("conversation turns = %q / %q, want %q / %q", gotUser, gotAssistant, user, assistant)
	}
}

func (h *contractHarness) threadReply(text string) {
	h.t.Helper()
	messageID, _, _ := h.current()
	followUp := nextMessageID()
	h.absorb()
	seedBotMessage(h.t, h.ctx, h.f, "Catatan tambahan.", messageID, followUp)
	h.absorb()
	_, err := sendText(h.t, h.ctx, h.f, h.p, text, followUp)
	mustAgentTest(h.t, err)
	h.deliver()
}

func (h *contractHarness) fastLane(text string) bool {
	h.t.Helper()
	messageID, _, _ := h.current()
	source := seedText(h.t, h.ctx, h.f, text, nextMessageID(), messageID)
	handedOff, err := h.p.ProcessCardAnswer(h.ctx, source)
	mustAgentTest(h.t, err)
	h.deliver()
	return handedOff
}

func (h *contractHarness) wantCard(parts ...string) {
	h.t.Helper()
	_, text, _ := h.current()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			h.t.Fatalf("card lacks %q:\n%s", part, text)
		}
	}
}

func (h *contractHarness) wantButtons(labels ...string) {
	h.t.Helper()
	_, text, buttons := h.current()
	for _, label := range labels {
		found := false
		for _, button := range buttons {
			found = found || strings.HasPrefix(button, label+"|")
		}
		if !found {
			h.t.Fatalf("card lacks the %q button: %v\n%s", label, buttons, text)
		}
	}
}

func (h *contractHarness) wantNoButtons() {
	h.t.Helper()
	_, text, buttons := h.current()
	for _, button := range buttons {
		if button != "Ubah|"+callbackUbah {
			h.t.Fatalf("a finished card still has buttons %v:\n%s", buttons, text)
		}
	}
}

func (h *contractHarness) wantAlias(want bool) {
	h.t.Helper()
	var count int
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT count(*) FROM merchant_alias WHERE household_id=$1 AND auto_apply AND created_from_user_confirmation`, h.f.householdID).Scan(&count))
	if (count > 0) != want {
		h.t.Fatalf("remembered merchant rules = %d, want present=%v", count, want)
	}
}

func (h *contractHarness) wantItemActive() {
	h.t.Helper()
	var got string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT ri.status FROM review_item ri JOIN review_request r ON r.review_item_id=ri.id WHERE r.id=$1`, h.reviewID).Scan(&got))
	if got != "OPEN" && got != "PENDING_SEND" {
		h.t.Fatalf("review item = %s, want it still active", got)
	}
}

func (h *contractHarness) wantTransfer(typ, status, purpose, account string) {
	h.t.Helper()
	var gotType, gotStatus, gotPurpose, gotAccount, merchant string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT t.type,t.status,t.purpose,COALESCE(w.name,''),COALESCE(t.merchant_id::text,'') FROM transaction t LEFT JOIN wealth_account w ON w.id=t.related_wealth_account_id WHERE t.id=$1`, h.txID).Scan(&gotType, &gotStatus, &gotPurpose, &gotAccount, &merchant))
	if gotType != typ || gotStatus != status || gotPurpose != purpose || gotAccount != account || merchant != "" {
		h.t.Fatalf("transaction = %s / %s / %s / %q / merchant %q, want %s / %s / %s / %q / none", gotType, gotStatus, gotPurpose, gotAccount, merchant, typ, status, purpose, account)
	}
	var merchantAliases int
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT count(*) FROM merchant WHERE household_id=$1`, h.f.householdID).Scan(&merchantAliases))
	if merchantAliases != 0 {
		h.t.Fatalf("an account name was saved as a merchant")
	}
}

func (h *contractHarness) wantItem(status string) {
	h.t.Helper()
	var got string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT ri.status FROM review_item ri JOIN review_request r ON r.review_item_id=ri.id WHERE r.id=$1`, h.reviewID).Scan(&got))
	if got != status {
		h.t.Fatalf("review item = %s, want %s", got, status)
	}
}

func (h *contractHarness) wantModelCalls(count int) {
	h.t.Helper()
	if len(h.picker.tools) != count {
		h.t.Fatalf("model calls = %d, want %d", len(h.picker.tools), count)
	}
}

func (h *contractHarness) wantAnswered(sources ...string) {
	h.t.Helper()
	wantInteraction(h.t, h.ctx, h.f, interactionAnswered, sources...)
}

func (h *contractHarness) wantJobs(sql string, want int, args ...any) {
	h.t.Helper()
	var got int
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, sql, args...).Scan(&got))
	if got != want {
		h.t.Fatalf("%s = %d, want %d", sql, got, want)
	}
}

const (
	payslipHeldDecision     = `{"version":1,"reasonCode":"PAYSLIP_CONFIRMATION","decisionClass":"HUMAN_POLICY_CHOICE","interactionMode":"POLICY_CHOICE","knownFacts":{},"missingFacts":["salary_classification"],"allowedActions":["HOUSEHOLD_POLICY","ORDINARY_INCOME","IGNORE"],"whyNotAutoConfirm":"the payslip's gross pay, allowances and deductions do not add up to net pay","decisionSource":"DETERMINISTIC"}`
	payslipFirstDecision    = `{"version":1,"reasonCode":"MISSING_PAY_DATE","decisionClass":"HUMAN_POLICY_CHOICE","interactionMode":"POLICY_CHOICE","knownFacts":{},"missingFacts":["transaction_at","salary_classification"],"allowedActions":["SET_PAY_DATE","PRIMARY_SALARY","ORDINARY_INCOME","IGNORE"],"whyNotAutoConfirm":"pay date is absent and the first salary source requires household classification","decisionSource":"DETERMINISTIC"}`
	payslipDateOnlyDecision = `{"version":1,"reasonCode":"MISSING_PAY_DATE","decisionClass":"EVIDENCE_GAP","interactionMode":"SINGLE_FIELD","knownFacts":{},"missingFacts":["transaction_at"],"allowedActions":["SET_PAY_DATE","IGNORE"],"whyNotAutoConfirm":"the pay date is not present in the evidence","decisionSource":"DETERMINISTIC"}`
	cycleDecision           = `{"version":1,"reasonCode":"CYCLE_RESIDUAL_ALLOCATION","decisionClass":"HUMAN_POLICY_CHOICE","missingFacts":["residual_allocation"],"allowedActions":["ALLOCATE_RETAINED_BALANCE","TRANSACTION_MISSING","LEAVE_UNALLOCATED"],"interactionMode":"POLICY_CHOICE"}`
	cycleResidualFixture    = "1200000"
	payslipDoneSalaryPrefix = "✅ Tersimpan: Gaji · Rp8.500.000. Siklus baru mulai "
)

func withLargeLeftover() contractOption {
	return func(h *contractHarness) { h.largeLeftover = true }
}

func withOtherPrimaryEmployer() contractOption {
	return func(h *contractHarness) { h.otherPrimary = true }
}

func withPrimarySalary() contractOption {
	return func(h *contractHarness) { h.primary = true }
}

func withSavingsAccounts(names ...string) contractOption {
	return func(h *contractHarness) {
		for _, name := range names {
			h.exec(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,$2,'ASSET','DEPOSIT','SAVINGS')`, h.f.householdID, name)
		}
	}
}

func (h *contractHarness) seedPayslip(label string) (itemID, imageID string) {
	h.t.Helper()
	stamp := testsupport.UniqueStamp()
	var attachment, document, proposal string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, h.f.householdID, fmt.Sprintf("contract-payslip-%s-%d", label, stamp), []byte(fmt.Sprint(stamp))).Scan(&imageID))
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',100,10,10,$3) RETURNING id`, h.f.householdID, []byte(fmt.Sprint(stamp)), fmt.Sprintf("contract/%d.png", stamp)).Scan(&attachment))
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'PAYSLIP','NEEDS_REVIEW') RETURNING id`, h.f.householdID, imageID, attachment).Scan(&document))
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,currency,transaction_at,counterparty_raw,description,confidence,proposal_status,metadata_json) VALUES($1,$2,'INCOME',8500000,'IDR',now(),'PT Contoh','Penghasilan dari slip gaji',.99,'NEEDS_REVIEW',jsonb_build_object('period','2026-09','document_id',$3::uuid)) RETURNING id`, h.f.householdID, imageID, document).Scan(&proposal))
	decision, reviewType := payslipFirstDecision, "MISSING_PAY_DATE"
	switch {
	case h.kind == "PAYSLIP_CONFIRMATION":
		decision, reviewType = payslipHeldDecision, "PAYSLIP_CONFIRMATION"
		h.primary = true
	case h.primary:
		decision = payslipDateOnlyDecision
	}
	if h.primary {
		employer := "PT Contoh"
		if h.otherPrimary {
			employer = "PT Lain"
		}
		h.exec(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,$3,lower($3),true) ON CONFLICT DO NOTHING`, h.f.householdID, h.f.userID, employer)
	}
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO review_item(household_id,proposal_id,source_event_id,document_id,review_type,status,decision) VALUES($1,$2,$3,$4,$5,'OPEN',$6::jsonb) RETURNING id`, h.f.householdID, proposal, imageID, document, reviewType, decision).Scan(&itemID))
	return itemID, imageID
}

func (h *contractHarness) project(itemID string) {
	h.t.Helper()
	tx, err := h.f.pool.Begin(h.ctx)
	mustAgentTest(h.t, err)
	mustAgentTest(h.t, ProjectReviewItem(h.ctx, tx, h.f.householdID, itemID, 0, "", h.f.chatID))
	mustAgentTest(h.t, tx.Commit(h.ctx))
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT id FROM review_request WHERE review_item_id=$1`, itemID).Scan(&h.reviewID))
	h.deliver()
}

func (h *contractHarness) openCycle() {
	h.t.Helper()
	var salarySource, source, start, end, caseID string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'PT Contoh','pt contoh',true) RETURNING id`, h.f.householdID, h.f.userID).Scan(&salarySource))
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),'{}','PROCESSED') RETURNING id`, h.f.householdID, fmt.Sprintf("contract-cycle-%d", h.chatB)).Scan(&source))
	salary := func(period string) string {
		var paid, event string
		mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1,'2025-01-01',now()) RETURNING id`, h.f.householdID).Scan(&paid))
		mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,$3::date,$3::date,1,$4,'CONFIRMED',$5) RETURNING id`, salarySource, h.f.householdID, period, paid, source).Scan(&event))
		return event
	}
	income := cycleResidualFixture
	if h.largeLeftover {
		income = "150000000"
	}
	start, end = salary("2026-08-25"), salary("2026-09-25")
	h.exec(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',$2::numeric,'2026-09-01T12:00:00+07:00',now())`, h.f.householdID, income)
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO cycle_residual_case(household_id,start_salary_event_id,end_salary_event_id,cycle_start,cycle_end,basis_income_idr,basis_expense_idr,basis_savings_idr,basis_residual_idr) VALUES($1,$2,$3,'2026-08-25','2026-09-25',$4::numeric,0,0,$4::numeric) RETURNING id`, h.f.householdID, start, end, income).Scan(&caseID))
	h.caseID = caseID
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO review_item(household_id,cycle_residual_case_id,review_type,status,decision) VALUES($1,$2,'CYCLE_RESIDUAL_ALLOCATION','PENDING_SEND',$3::jsonb) RETURNING id`, h.f.householdID, caseID, cycleDecision).Scan(&h.itemID))
	h.project(h.itemID)
}

func (h *contractHarness) wantButtonLabels(labels ...string) {
	h.t.Helper()
	_, text, buttons := h.current()
	got := make([]string, 0, len(buttons))
	for _, button := range buttons {
		got = append(got, strings.SplitN(button, "|", 2)[0])
	}
	if !slices.Equal(got, labels) {
		h.t.Fatalf("buttons = %q, want %q\n%s", got, labels, text)
	}
}

func (h *contractHarness) wantSalary(status, amount, monthDay string, count int) {
	h.t.Helper()
	var got int
	var gotStatus, gotAmount, gotDay string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT count(*),COALESCE(max(t.status),''),COALESCE(max(t.amount::text),''),COALESCE(max(to_char(t.transaction_at AT TIME ZONE 'Asia/Jakarta','MM-DD')),'')
		FROM transaction t JOIN transaction_evidence e ON e.transaction_id=t.id AND e.evidence_type='PAYSLIP_IMAGE' AND e.source_event_id=$1`, h.imageID).Scan(&got, &gotStatus, &gotAmount, &gotDay))
	if got != count || (count > 0 && (gotStatus != status || gotAmount != amount || (monthDay != "" && gotDay != monthDay))) {
		h.t.Fatalf("payslip transactions = %d / %s / %s / %s, want %d / %s / %s / %s", got, gotStatus, gotAmount, gotDay, count, status, amount, monthDay)
	}
}

func (h *contractHarness) wantResolution(action string) {
	h.t.Helper()
	var status, got string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT status,COALESCE(resolution_action,'') FROM review_item WHERE id=$1`, h.itemID).Scan(&status, &got))
	if status != "RESOLVED" || got != action {
		h.t.Fatalf("review item = %s / %s, want RESOLVED / %s", status, got, action)
	}
}

func (h *contractHarness) wantAllocations(want ...string) {
	h.t.Helper()
	rows, err := h.f.pool.Query(h.ctx, `SELECT w.name||' '||a.amount_idr::text FROM cycle_residual_allocation a JOIN wealth_account w ON w.id=a.wealth_account_id WHERE a.cycle_residual_case_id=$1 ORDER BY w.name`, h.caseID)
	mustAgentTest(h.t, err)
	defer rows.Close()
	var got []string
	for rows.Next() {
		var line string
		mustAgentTest(h.t, rows.Scan(&line))
		got = append(got, line)
	}
	if !slices.Equal(got, want) {
		h.t.Fatalf("allocations = %q, want %q", got, want)
	}
}

func (h *contractHarness) buttonData(label string) string {
	h.t.Helper()
	_, _, buttons := h.current()
	for _, button := range buttons {
		if strings.HasPrefix(button, label+"|") {
			return strings.TrimPrefix(button, label+"|")
		}
	}
	h.t.Fatalf("no %q button on the card: %v", label, buttons)
	return ""
}

func (h *contractHarness) question(replyTo int64, text string) {
	h.t.Helper()
	h.audit()
	_, err := sendText(h.t, h.ctx, h.f, h.p, text, replyTo)
	mustAgentTest(h.t, err)
	h.absorb()
}

func (h *contractHarness) staleTapOn(chat, messageID int64, text, data string) {
	h.t.Helper()
	h.audit()
	update := callbackUpdate(chat, messageID, data)
	update.CallbackQuery.Message.Text = text
	raw, err := json.Marshal(update)
	mustAgentTest(h.t, err)
	source := h.f.seedSourceEvent(h.ctx, h.t, fmt.Sprintf("contract-stale-%d", nextMessageID()), raw)
	mustAgentTest(h.t, h.p.Process(h.ctx, source))
	h.absorb()
}

func (h *contractHarness) wantNoBoundPrompt() {
	h.t.Helper()
	h.wantJobs(`SELECT count(*) FROM job WHERE type IN ('SEND_TELEGRAM_MESSAGE','EDIT_TELEGRAM_MESSAGE') AND payload_json->>'text' LIKE '%Balas pesan ini%' AND (payload_json->>'chat_id')::bigint=ANY($1)`, 0, h.chats())
}

var contractMonths = [...]string{"Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"}

func yesterdayLabel() (string, string) {
	day := time.Now().In(jakartaLocation()).AddDate(0, 0, -1)
	return day.Format("2") + " " + contractMonths[day.Month()-1], day.Format("01-02")
}

func runContractRows(t *testing.T, rows []contractRow) {
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			h := newContractHarness(t, row.kind, row.options...)
			row.run(h)
			h.deliver()
			h.wantNoBoundPrompt()
		})
	}
}

type contractRow struct {
	name    string
	kind    string
	options []contractOption
	run     func(*contractHarness)
}
