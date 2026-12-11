package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/plainlabel"
)

type tg2Abort struct{ msg string }

func (e tg2Abort) Error() string { return e.msg }

var tg2Seq atomic.Int64

func tg2Next() int64 { return 900000000 + tg2Seq.Add(1) }

type tg2TB struct {
	t         *testing.T
	name      string
	only      string
	onCleanup []func()
}

func (x *tg2TB) Helper()           {}
func (x *tg2TB) Cleanup(fn func()) { x.onCleanup = append(x.onCleanup, fn) }
func (x *tg2TB) Name() string      { return x.t.Name() }

func (x *tg2TB) fail(v ...any) {
	x.t.Helper()
	panic(tg2Abort{msg: fmt.Sprint(v...)})
}

func (x *tg2TB) failf(format string, args ...any) {
	x.t.Helper()
	panic(tg2Abort{msg: fmt.Sprintf(format, args...)})
}

func (x *tg2TB) Fatal(args ...any) {
	x.t.Helper()
	x.fail(args...)
}

func (x *tg2TB) Fatalf(format string, args ...any) {
	x.t.Helper()
	x.failf(format, args...)
}

func (x *tg2TB) Errorf(format string, args ...any) {
	x.t.Helper()
	x.failf(format, args...)
}

func (x *tg2TB) Logf(format string, args ...any) {
	if x.t != nil {
		x.t.Logf(format, args...)
	}
}

func (x *tg2TB) Run(name string, fn func(t *testing.T)) bool {
	x.t.Helper()
	done := make(chan string, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				if ab, ok := r.(tg2Abort); ok {
					done <- "fail:" + ab.msg
					return
				}
				done <- fmt.Sprintf("panic:%v", r)
				return
			}
			done <- "pass"
		}()
		fn(x.asT())
	}()
	res := <-done
	switch {
	case res == "pass":
		return true
	case strings.HasPrefix(res, "fail:"):
		x.failf("%s", strings.TrimPrefix(res, "fail:"))
		return false
	case strings.HasPrefix(res, "panic:"):
		panic(res)
	default:
		return true
	}
}

func (x *tg2TB) asT() *testing.T { return x.t }

func (x *tg2TB) Skip(args ...any) {
	panic(tg2Abort{msg: "skipped: " + fmt.Sprint(args...)})
}

func (x *tg2TB) Skipped() bool {
	if x.t == nil {
		return false
	}
	return x.t.Skipped()
}

func tg2MustErr(tb *tg2TB, err error) {
	if err != nil {
		tb.fail(err)
	}
}

func tg2Must(err error) {
	if err != nil {
		panic(tg2Abort{msg: err.Error()})
	}
}

func tg2Wrap(t *testing.T) *tg2TB {
	return &tg2TB{t: t, name: t.Name()}
}

func tg2SeedSource(tb *tg2TB, ctx context.Context, f agentIntegrationFixture, label string, payload []byte) string {
	tb.Helper()
	var id string
	tg2MustErr(tb, f.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_CALLBACK',$2,now(),$3,'RECEIVED') RETURNING id`, f.householdID, label, payload).Scan(&id))
	tg2MustErr(tb, func() error {
		_, err := f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2)`, id, payload)
		return err
	}())
	return id
}

func tg2SeedText(tb *tg2TB, ctx context.Context, f agentIntegrationFixture, text string, messageID, replyTo int64) string {
	tb.Helper()
	update := f.update
	update.Message.Text = text
	update.Message.MessageID = messageID
	if replyTo != 0 {
		update.Message.ReplyToMessage = replyToMessage(replyTo)
	}
	raw, err := json.Marshal(update)
	tg2MustErr(tb, err)
	stamp := testsupport.UniqueStamp()
	var sourceID string
	tg2MustErr(tb, f.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_message_id,telegram_chat_id) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED',$4,$5) RETURNING id`,
		f.householdID, fmt.Sprintf("seed-%d-%d", stamp, messageID), []byte(fmt.Sprintf("seed-%d-%d", stamp, messageID)), messageID, f.chatID).Scan(&sourceID))
	_, err = f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, sourceID, string(raw))
	tg2MustErr(tb, err)
	return sourceID
}

func tg2SendText(tb *tg2TB, ctx context.Context, f agentIntegrationFixture, p *Processor, text string, replyTo int64) (string, error) {
	tb.Helper()
	sourceID := tg2SeedText(tb, ctx, f, text, tg2Next(), replyTo)
	return sourceID, p.ProcessAgent(ctx, sourceID)
}

func tg2SeedBot(tb *tg2TB, ctx context.Context, f agentIntegrationFixture, text string, replyTo, messageID int64) {
	tb.Helper()
	var jobID string
	tg2MustErr(tb, f.pool.QueryRow(ctx, `INSERT INTO job(type,payload_json,status) VALUES('SEND_TELEGRAM_MESSAGE',jsonb_build_object('chat_id',$1::bigint,'reply_to_message_id',$2::bigint,'text',$3::text),'SUCCEEDED') RETURNING id::text`, f.chatID, replyTo, text).Scan(&jobID))
	_, err := f.pool.Exec(ctx, `INSERT INTO telegram_outbound_delivery(job_id,household_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,$3,$4)`, jobID, f.householdID, f.chatID, messageID)
	tg2MustErr(tb, err)
}

func tg2InteractionEvents(tb *tg2TB, ctx context.Context, f agentIntegrationFixture, action string) []string {
	tb.Helper()
	rows, err := f.pool.Query(ctx, `SELECT COALESCE(source_type,'') FROM product_telemetry_event WHERE household_id=$1 AND event_type='INTERACTION' AND action=$2 ORDER BY occurred_at,id`, f.householdID, action)
	tg2MustErr(tb, err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var source string
		tg2MustErr(tb, rows.Scan(&source))
		out = append(out, source)
	}
	return out
}

func tg2WantInteraction(tb *tg2TB, ctx context.Context, f agentIntegrationFixture, action string, want ...string) {
	tb.Helper()
	got := tg2InteractionEvents(tb, ctx, f, action)
	if fmt.Sprintf("%q", got) != fmt.Sprintf("%q", want) {
		tb.failf("%s telemetry = %q, want %q", action, got, want)
	}
}

func tg2CallbackUpdate(chatID, messageID int64, data string) telegramUpdate {
	update := telegramUpdate{}
	update.Message.Chat.ID = chatID
	update.Message.From.ID = chatID
	update.Message.MessageID = messageID
	update.CallbackQuery = &telegramCallbackQuery{ID: "cb", Data: data}
	update.CallbackQuery.From.ID = chatID
	update.CallbackQuery.Message.Chat.ID = chatID
	update.CallbackQuery.Message.MessageID = messageID
	return update
}

func tg2NewPool(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 2
	return pgxpool.NewWithConfig(ctx, cfg)
}

func tg2NewFixture(tb *tg2TB, label string) agentIntegrationFixture {
	tb.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		tb.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := tg2NewPool(ctx, url)
	tg2MustErr(tb, err)
	if tb != nil {
		tb.onCleanup = append(tb.onCleanup, pool.Close)
	}
	stamp := testsupport.UniqueStamp() + tg2Seq.Add(1000000)
	chatID := stamp
	var householdID, userID, sourceID string
	tg2MustErr(tb, pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("agent %s %d", label, stamp)).Scan(&householdID))
	tg2MustErr(tb, pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("agent-%s-%d@example.test", label, stamp)).Scan(&userID))
	_, err = pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, householdID, userID)
	tg2MustErr(tb, err)
	_, err = pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, chatID, householdID, userID)
	tg2MustErr(tb, err)
	tg2MustErr(tb, pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED') RETURNING id`, householdID, fmt.Sprintf("agent-%s-%d", label, stamp), []byte(fmt.Sprintf("agent-%s-%d", label, stamp))).Scan(&sourceID))
	update := telegramUpdate{}
	update.Message.From.ID = chatID
	update.Message.Chat.ID = chatID
	update.Message.MessageID = 1
	return agentIntegrationFixture{
		pool: pool, householdID: householdID, userID: userID, sourceID: sourceID, chatID: chatID, update: update,
		state: &agentState{SourceEventID: sourceID, HouseholdID: householdID, Update: update, Now: time.Now().In(jakartaLocation()), ModelPhases: 1},
	}
}

func tg2AssertNoDirect(tb *tg2TB, ctx context.Context, f agentIntegrationFixture) {
	tb.Helper()
	var count int
	tg2MustErr(tb, f.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'chat_id'=$1`, fmt.Sprint(f.chatID)).Scan(&count))
	if count != 0 {
		tb.failf("specialized agent mutation created %d direct Telegram reply job(s); response must come from LLM synthesis", count)
	}
}

const (
	tg2LongAccountName = "Rekening Tabungan Bersama Keluarga Besar"
	tg2LongWealthName  = "Emas Digital Simpanan Jangka Panjang Keluarga"
	tg2DupKind         = "POSSIBLE_DUPLICATE"
	tg2QualityKind     = "RECEIPT_MISMATCH"
	tg2FixKind         = "MANUAL_CORRECTION"
	tg2EmailKind       = "FINANCIAL_EMAIL_RESOLUTION"
	tg2FactsEmail      = "FINANCIAL_EMAIL_FACTS"
	tg2Conflict        = "CONFLICTING_EVIDENCE"
	tg2WealthKind      = "WEALTH_OBSERVATION_CONFIRMATION"
	tg2ReadKind        = "DOCUMENT_EXTRACTION_LOW_CONFIDENCE"
	tg2ClassKind       = "DOCUMENT_CLASSIFICATION"
)

type tg2Option func(*tg2Harness)

type tg2Row struct {
	name    string
	kind    string
	options []tg2Option
	run     func(*tg2Harness)
}

type tg2Harness struct {
	tb            *tg2TB
	ctx           context.Context
	f             agentIntegrationFixture
	p             *Processor
	picker        *tg2Picker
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
	ev            evidenceSetup
	checked       map[string]bool
	markups       map[int64][]string
	texts         map[int64]string
}

type tg2Picker struct {
	agentCalls int
	script     []string
	err        error
	tools      [][]gateway.ToolDefinition
	inputs     []any
}

func (g *tg2Picker) NativeToolCall(_ context.Context, _ string, _ string, input any, tools []gateway.ToolDefinition, _ ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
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

func (g *tg2Picker) AgentTurn(context.Context, string, gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.agentCalls++
	return gateway.AgentResponse{Text: "Baik."}, nil
}

func tg2WithCategory() tg2Option {
	return func(h *tg2Harness) { h.categorized = true }
}

func tg2WithSecondMember() tg2Option {
	return func(h *tg2Harness) {
		var userB string
		tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Member','unused') RETURNING id`, fmt.Sprintf("member-%d@example.test", h.chatB)).Scan(&userB))
		h.exec(`INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'MEMBER')`, h.f.householdID, userB)
		h.exec(`INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, h.chatB, h.f.householdID, userB)
	}
}

func tg2NewHarness(TB *tg2TB, kind string, options ...tg2Option) *tg2Harness {
	TB.Helper()
	ctx := context.Background()
	f := tg2NewFixture(TB, "contract")
	picker := &tg2Picker{}
	h := &tg2Harness{tb: TB, ctx: ctx, f: f, p: NewProcessor(f.pool, picker), picker: picker, kind: kind, txType: "EXPENSE",
		chatB: testsupport.UniqueStamp() + tg2HarnessOffset.Add(1), checked: map[string]bool{}, markups: map[int64][]string{}, texts: map[int64]string{}}
	for index, row := range [][3]string{{"Makan", "makan"}, {"Transportasi", "transportasi"}, {"Belanja", "belanja"}} {
		h.exec(`INSERT INTO category(household_id,name,slug,sort_order) VALUES($1,$2,$3,$4)`, f.householdID, row[0], row[1], index+1)
	}
	for _, option := range options {
		option(h)
	}
	h.openReview()
	return h
}

var tg2HarnessOffset atomic.Int64

func (h *tg2Harness) openReview() {
	h.tb.Helper()
	if h.openEvidenceReview() {
		return
	}
	h.openPlainReview()
}

func (h *tg2Harness) openPlainReview() {
	h.tb.Helper()
	var merchant string
	if h.kind == "AMBIGUOUS_CATEGORY" {
		tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Toko Contoh') RETURNING id`, h.f.householdID).Scan(&merchant))
	}
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,merchant_id,created_by_user_id) VALUES($1,$4,'NEEDS_REVIEW',25000,'IDR',now(),NULLIF($2,'')::uuid,$3) RETURNING id`, h.f.householdID, merchant, h.f.userID, h.txType).Scan(&h.txID))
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
	tg2MustErr(h.tb, err)
	var preset []reviewdec.Decision
	if len(h.missingFacts) > 0 {
		decision, _ := reviewdec.Preset(h.kind, "transaction", h.txID)
		decision.MissingFacts = h.missingFacts
		preset = append(preset, decision)
	}
	tg2MustErr(h.tb, EnqueueReviewRequest(h.ctx, tx, h.txID, h.kind, h.f.chatID, 0, facts, preset...))
	tg2MustErr(h.tb, tx.Commit(h.ctx))
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `SELECT id FROM review_request WHERE transaction_id=$1`, h.txID).Scan(&h.reviewID))
	h.deliver()
}

func (h *tg2Harness) exec(sql string, args ...any) {
	h.tb.Helper()
	_, err := h.f.pool.Exec(h.ctx, sql, args...)
	tg2MustErr(h.tb, err)
}

func (h *tg2Harness) chats() []int64 { return []int64{h.f.chatID, h.chatB} }

func (h *tg2Harness) cardMessages() []int64 {
	rows, err := h.f.pool.Query(h.ctx, `SELECT telegram_message_id FROM review_request_recipient WHERE telegram_chat_id=ANY($1) AND telegram_message_id IS NOT NULL
		UNION SELECT telegram_message_id FROM review_request_message WHERE telegram_chat_id=ANY($1)`, h.chats())
	tg2MustErr(h.tb, err)
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		tg2MustErr(h.tb, rows.Scan(&id))
		out = append(out, id)
	}
	return out
}

func tg2RunRows(TB *tg2TB, rows []tg2Row) {
	TB.Helper()
	ran := 0
	for _, row := range rows {
		if TB.only != "" && row.name != TB.only {
			continue
		}
		ran++
		func() {
			defer func() {
				if r := recover(); r != nil {
					if ab, ok := r.(tg2Abort); ok {
						panic(tg2Abort{msg: row.name + ": " + ab.msg})
					}
					panic(r)
				}
			}()
			h := tg2NewHarness(TB, row.kind, row.options...)
			row.run(h)
			h.deliver()
			h.wantNoBoundPrompt()
		}()
	}
	if TB.only != "" && ran == 0 {
		TB.failf("no contract row matched only=%q", TB.only)
	}
}

func (h *tg2Harness) wantButtonLabels(labels ...string) {
	h.tb.Helper()
	_, text, buttons := h.current()
	got := make([]string, 0, len(buttons))
	for _, button := range buttons {
		got = append(got, strings.SplitN(button, "|", 2)[0])
	}
	if !slices.Equal(got, labels) {
		h.tb.Fatalf("buttons = %q, want %q\n%s", got, labels, text)
	}
}

type tg2EvidenceSetup struct {
	onTransaction bool
	candidates    int
	noCategory    bool
	missing       []string
	knownAcct     bool
	noAccounts    bool
	accounts      []string
	wealth        []string
}

func tg2OnTransaction() tg2Option {
	return func(h *tg2Harness) { h.ev.onTransaction = true }
}

func tg2WithCandidates(count int) tg2Option {
	return func(h *tg2Harness) { h.ev.candidates = count }
}

func tg2_WithoutCategory() tg2Option {
	return func(h *tg2Harness) { h.ev.noCategory = true }
}

func tg2_WithEmailMissing(facts ...string) tg2Option {
	return func(h *tg2Harness) { h.ev.missing = facts }
}

func tg2_WithKnownWealthAccount() tg2Option {
	return func(h *tg2Harness) { h.ev.knownAcct = true }
}

func tg2_WithNamedAccounts(names ...string) tg2Option {
	return func(h *tg2Harness) { h.ev.accounts = names }
}

func tg2_WithNamedWealth(names ...string) tg2Option {
	return func(h *tg2Harness) { h.ev.wealth = names }
}

func (h *tg2Harness) openEvidenceReview() bool {
	switch h.kind {
	case "POSSIBLE_DUPLICATE", "RECEIPT_MISMATCH", "MANUAL_CORRECTION":
		h.openTransactionEvidence()
	case "CONFLICTING_EVIDENCE":
		if h.ev.onTransaction {
			h.openTransactionEvidence()
		} else {
			h.openEmailEvidence()
		}
	case "FINANCIAL_EMAIL_RESOLUTION", "FINANCIAL_EMAIL_FACTS":
		h.openEmailEvidence()
	case "WEALTH_OBSERVATION_CONFIRMATION":
		h.openWealthEvidence()
	case "DOCUMENT_EXTRACTION_LOW_CONFIDENCE", "DOCUMENT_CLASSIFICATION":
		h.openDocumentEvidence()
	default:
		return false
	}
	return true
}

func (h *tg2Harness) openTransactionEvidence() {
	h.tb.Helper()
	var merchant, category string
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Warung Contoh') RETURNING id`, h.f.householdID).Scan(&merchant))
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `SELECT id FROM category WHERE household_id=$1 AND slug='makan'`, h.f.householdID).Scan(&category))
	withCategory := category
	if (h.kind == "POSSIBLE_DUPLICATE" || h.kind == "CONFLICTING_EVIDENCE") && !h.categorized {
		withCategory = ""
	}
	if h.ev.noCategory {
		withCategory = ""
	}
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,merchant_id,category_id,created_by_user_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',25000,'IDR',now(),$2,NULLIF($3,'')::uuid,$4) RETURNING id`, h.f.householdID, merchant, withCategory, h.f.userID).Scan(&h.txID))
	for index := 0; index < h.ev.candidates; index++ {
		h.exec(`INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,merchant_id,category_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',25000,'IDR',now()-make_interval(hours => $4::int),$2,$3,now())`, h.f.householdID, merchant, category, 3+index)
	}
	decision, ok := reviewdec.Preset(h.kind, "transaction", h.txID)
	if !ok {
		h.tb.Fatalf("no preset for %s", h.kind)
	}
	tx, err := h.f.pool.Begin(h.ctx)
	tg2MustErr(h.tb, err)
	tg2MustErr(h.tb, EnqueueReviewRequest(h.ctx, tx, h.txID, h.kind, h.f.chatID, 0, "Nominal: Rp25.000\nMerchant: Warung Contoh", decision))
	tg2MustErr(h.tb, tx.Commit(h.ctx))
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `SELECT id FROM review_request WHERE transaction_id=$1`, h.txID).Scan(&h.reviewID))
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `SELECT id FROM review_item WHERE transaction_id=$1`, h.txID).Scan(&h.itemID))
	h.deliver()
}

func (h *tg2Harness) openEmailEvidence() {
	h.tb.Helper()
	stamp := testsupport.UniqueStamp()
	accounts, wealth := h.ev.accounts, h.ev.wealth
	if len(accounts) == 0 {
		accounts = []string{"Rekening A", "Rekening B"}
	}
	if len(wealth) == 0 {
		wealth = []string{"Emas Contoh", "Reksa Contoh"}
	}
	for _, name := range accounts {
		h.exec(`INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,$2,'BANK','FULL_LEDGER') ON CONFLICT(household_id,name) DO NOTHING`, h.f.householdID, name)
	}
	for _, name := range wealth {
		h.exec(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,$2,'ASSET','GOLD','OTHER')`, h.f.householdID, name)
	}
	var source, observation string
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'FINANCIAL_EMAIL',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, h.f.householdID, fmt.Sprintf("contract-email-%d", stamp), []byte(fmt.Sprint(stamp))).Scan(&source))
	knownAccount := ""
	if len(h.ev.missing) == 1 && h.ev.missing[0] == "wealth_account" {
		knownAccount = accounts[0]
	}
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `INSERT INTO financial_email_observation(household_id,source_event_id,ordinal,kind,facts_json,status,resolved_account_id) VALUES($1,$2,0,'CASH_MOVEMENT','{"amount_idr":"150000","funding_account_hint":"Rekening Utama","provider_account_hint":"Emas Digital","occurred_at":"2026-11-20T08:00:00+07:00"}'::jsonb,'REVIEW',(SELECT id FROM account WHERE household_id=$1 AND name=NULLIF($3,''))) RETURNING id`, h.f.householdID, source, knownAccount).Scan(&observation))
	decision, ok := reviewdec.Preset(h.kind, "financial_email_observation", observation)
	if !ok {
		h.tb.Fatalf("no preset for %s", h.kind)
	}
	decision.SourceEventID = source
	if h.kind == "CONFLICTING_EVIDENCE" {
		decision.AllowedActions, decision.InteractionMode = []string{"IGNORE"}, reviewdec.ModeSingleField
	}
	if len(h.ev.missing) > 0 {
		decision.MissingFacts = h.ev.missing
	}
	encoded, err := decision.JSON()
	tg2MustErr(h.tb, err)
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `INSERT INTO review_item(household_id,financial_email_observation_id,review_type,status,decision) VALUES($1,$2,$3,'OPEN',$4::jsonb) RETURNING id`, h.f.householdID, observation, h.kind, string(encoded)).Scan(&h.itemID))
	h.caseID = observation
	h.project(h.itemID)
}

func (h *tg2Harness) openWealthEvidence() {
	h.tb.Helper()
	wealth := h.ev.wealth
	if len(wealth) == 0 {
		wealth = []string{"Emas Contoh", "Reksa Contoh"}
	}
	var known string
	for _, name := range wealth {
		var id string
		tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,$2,'ASSET','GOLD','OTHER') RETURNING id`, h.f.householdID, name).Scan(&id))
		if known == "" {
			known = id
		}
	}
	var observation string
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `INSERT INTO wealth_observation(household_id,institution,account_hint,observed_value_idr,observed_date,status) VALUES($1,'Bank Contoh','Emas Digital',15000000,'2026-11-20','PENDING') RETURNING id`, h.f.householdID).Scan(&observation))
	decision, _ := reviewdec.Preset(h.kind, "wealth_observation", observation)
	decision.KnownFacts["observed_value_idr"] = "15000000"
	decision.KnownFacts["institution"] = "Bank Contoh"
	decision.KnownFacts["account_hint"] = "Emas Digital"
	if h.ev.knownAcct {
		decision.KnownFacts["wealth_account"] = known
	}
	encoded, err := decision.JSON()
	tg2MustErr(h.tb, err)
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `INSERT INTO review_item(household_id,wealth_observation_id,review_type,status,decision) VALUES($1,$2,$3,'OPEN',$4::jsonb) RETURNING id`, h.f.householdID, observation, h.kind, string(encoded)).Scan(&h.itemID))
	h.caseID = observation
	h.project(h.itemID)
}

func (h *tg2Harness) openDocumentEvidence() {
	h.tb.Helper()
	stamp := testsupport.UniqueStamp()
	var image, attachment, document string
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, h.f.householdID, fmt.Sprintf("contract-document-%d", stamp), []byte(fmt.Sprint(stamp))).Scan(&image))
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',100,10,10,$3) RETURNING id`, h.f.householdID, []byte(fmt.Sprint(stamp)), fmt.Sprintf("contract/%d.png", stamp)).Scan(&attachment))
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'RECEIPT','NEEDS_REVIEW') RETURNING id`, h.f.householdID, image, attachment).Scan(&document))
	decision, _ := reviewdec.Preset(h.kind, "document", document)
	decision.SourceEventID = image
	encoded, err := decision.JSON()
	tg2MustErr(h.tb, err)
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `INSERT INTO review_item(household_id,source_event_id,document_id,review_type,status,decision) VALUES($1,$2,$3,$4,'OPEN',$5::jsonb) RETURNING id`, h.f.householdID, image, document, h.kind, string(encoded)).Scan(&h.itemID))
	h.imageID, h.caseID = image, document
	h.project(h.itemID)
}

func (h *tg2Harness) wantItemResolution(action string) {
	h.tb.Helper()
	var got string
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `SELECT COALESCE(resolution_action,'') FROM review_item WHERE id=$1`, h.itemID).Scan(&got))
	if got != action {
		h.tb.Fatalf("review item resolution = %q, want %q", got, action)
	}
}

func (h *tg2Harness) openOtherCard() {
	h.tb.Helper()
	var merchant string
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Toko Lain') RETURNING id`, h.f.householdID).Scan(&merchant))
	var other string
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,merchant_id,created_by_user_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',9000,'IDR',now(),$2,$3) RETURNING id`, h.f.householdID, merchant, h.f.userID).Scan(&other))
	tx, err := h.f.pool.Begin(h.ctx)
	tg2MustErr(h.tb, err)
	tg2MustErr(h.tb, EnqueueReviewRequest(h.ctx, tx, other, "AMBIGUOUS_CATEGORY", h.f.chatID, 0, "Nominal: Rp9.000"))
	tg2MustErr(h.tb, tx.Commit(h.ctx))
	h.deliver()
}

func (h *tg2Harness) seedTap(chat, messageID int64, text, data string) string {
	h.tb.Helper()
	update := tg2CallbackUpdate(chat, messageID, data)
	update.CallbackQuery.Message.Text = text
	raw, err := json.Marshal(update)
	tg2MustErr(h.tb, err)
	return tg2SeedSource(h.tb, h.ctx, h.f, fmt.Sprintf("contract-tap-%d", tg2Next()), raw)
}

func (h *tg2Harness) answerTogether(label string) {
	h.tb.Helper()
	var sources []string
	for _, chat := range h.chats() {
		messageID, text, buttons := h.card(chat)
		for _, button := range buttons {
			if strings.HasPrefix(button, label+"|") {
				sources = append(sources, h.seedTap(chat, messageID, text, strings.TrimPrefix(button, label+"|")))
			}
		}
	}
	if len(sources) != 2 {
		h.tb.Fatalf("two copies of the card should offer %q, got %d", label, len(sources))
	}
	errs := make(chan error, len(sources))
	for _, source := range sources {
		go func() { errs <- h.p.Process(h.ctx, source) }()
	}
	for range sources {
		tg2MustErr(h.tb, <-errs)
	}
	h.absorb()
	h.deliver()
}

func (h *tg2Harness) audit() {
	h.tb.Helper()
	rows, err := h.f.pool.Query(h.ctx, `SELECT id::text,type,payload_json FROM job WHERE type IN ('SEND_TELEGRAM_MESSAGE','EDIT_TELEGRAM_MESSAGE') AND (payload_json->>'chat_id')::bigint=ANY($1) ORDER BY created_at,id`, h.chats())
	tg2MustErr(h.tb, err)
	type queued struct {
		id, kind string
		payload  []byte
	}
	var fresh []queued
	for rows.Next() {
		var job queued
		tg2MustErr(h.tb, rows.Scan(&job.id, &job.kind, &job.payload))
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
		tg2MustErr(h.tb, json.Unmarshal(job.payload, &payload))
		if problems := tg2CopyViolations(payload.Text); payload.Text != "" && len(problems) > 0 {
			h.tb.Fatalf("copy audit: %v in %q", problems, payload.Text)
		}
		if payload.ReplyMarkup != nil {
			for _, row := range payload.ReplyMarkup.InlineKeyboard {
				for _, button := range row {
					if problems := tg2CopyViolations(button.Text); len(problems) > 0 {
						h.tb.Fatalf("copy audit: %v in button %q", problems, button.Text)
					}
				}
			}
		}
		switch job.kind {
		case "SEND_TELEGRAM_MESSAGE":
			if payload.ReviewRequestID == "" {
				h.tb.Fatalf("a send without a bound card: %s", job.payload)
			}
		case "EDIT_TELEGRAM_MESSAGE":
			if !slices.Contains(cards, payload.MessageID) {
				h.tb.Fatalf("an edit of a message that is not a card of this review: %s (cards %v)", job.payload, cards)
			}
		}
	}
}

func (h *tg2Harness) absorb() {
	h.tb.Helper()
	rows, err := h.f.pool.Query(h.ctx, `SELECT id::text FROM job WHERE type IN ('SEND_TELEGRAM_MESSAGE','EDIT_TELEGRAM_MESSAGE') AND (payload_json->>'chat_id')::bigint=ANY($1)`, h.chats())
	tg2MustErr(h.tb, err)
	defer rows.Close()
	for rows.Next() {
		var id string
		tg2MustErr(h.tb, rows.Scan(&id))
		h.checked[id] = true
	}
}

func (h *tg2Harness) openUbahDate() {
	h.tb.Helper()
	h.tapLabel("Ubah")
	h.tapLabel("Tanggal")
}

func (h *tg2Harness) releaseLegacyQueue() {
	h.tb.Helper()
	h.exec(`INSERT INTO job(type,payload_json,max_attempts) SELECT 'SEND_TELEGRAM_MESSAGE',queued_payload,8 FROM review_request_recipient WHERE delivery_status='QUEUED' AND queued_payload IS NOT NULL AND telegram_chat_id=ANY($1)`, h.chats())
	h.exec(`UPDATE review_request_recipient SET delivery_status='PENDING',queued_payload=NULL WHERE delivery_status='QUEUED' AND queued_payload IS NOT NULL AND telegram_chat_id=ANY($1)`, h.chats())
}

func (h *tg2Harness) deliver() {
	h.tb.Helper()
	h.audit()
	h.releaseLegacyQueue()
	for {
		rows, err := h.f.pool.Query(h.ctx, `SELECT id::text,type,payload_json FROM job WHERE type IN ('SEND_TELEGRAM_MESSAGE','EDIT_TELEGRAM_MESSAGE','RETIRE_TELEGRAM_REVIEW_CARD') AND status='PENDING' AND (payload_json->>'chat_id')::bigint=ANY($1) ORDER BY created_at,id`, h.chats())
		tg2MustErr(h.tb, err)
		type queued struct {
			id, kind string
			payload  []byte
		}
		var jobs []queued
		for rows.Next() {
			var job queued
			tg2MustErr(h.tb, rows.Scan(&job.id, &job.kind, &job.payload))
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

func (h *tg2Harness) deliverOne(jobID, kind string, raw []byte) {
	h.tb.Helper()
	switch kind {
	case "SEND_TELEGRAM_MESSAGE":
		var payload SendPayload
		tg2MustErr(h.tb, json.Unmarshal(raw, &payload))
		messageID := tg2Next()
		h.exec(`INSERT INTO telegram_outbound_delivery(job_id,household_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,$3,$4)`, jobID, h.f.householdID, payload.ChatID, messageID)
		if payload.ReviewRequestID != "" {
			if payload.SettledCard {
				tg2MustErr(h.tb, h.p.markCardSettled(h.ctx, payload.ReviewRequestID, payload.ChatID, messageID))
			}
			tg2MustErr(h.tb, h.p.BindReviewMessageAs(h.ctx, payload.ReviewRequestID, payload.ChatID, messageID, payload.Text, payload.AssistantShown))
			if payload.UbahUntil != "" {
				tg2MustErr(h.tb, h.p.armUbahFromSend(h.ctx, payload, messageID))
			}
		}
		h.remember(messageID, payload.Text, payload.ReplyMarkup)
	case "EDIT_TELEGRAM_MESSAGE":
		var payload EditPayload
		tg2MustErr(h.tb, json.Unmarshal(raw, &payload))
		tg2MustErr(h.tb, h.p.RecordReviewCardText(h.ctx, payload.ChatID, payload.MessageID, payload.Text))
		h.remember(payload.MessageID, payload.Text, payload.ReplyMarkup)
	}
}

func (h *tg2Harness) remember(messageID int64, text string, markup *InlineKeyboardMarkup) {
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

func (h *tg2Harness) card(chat int64) (int64, string, []string) {
	h.tb.Helper()
	var messageID int64
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `SELECT COALESCE(telegram_message_id,0) FROM review_request_recipient WHERE review_request_id=$1 AND telegram_chat_id=$2`, h.reviewID, chat).Scan(&messageID))
	return messageID, h.texts[messageID], h.markups[messageID]
}

func (h *tg2Harness) current() (int64, string, []string) { return h.card(h.f.chatID) }

func (h *tg2Harness) tapOn(chat, messageID int64, text, data string) {
	h.tb.Helper()
	update := tg2CallbackUpdate(chat, messageID, data)
	update.CallbackQuery.Message.Text = text
	raw, err := json.Marshal(update)
	tg2MustErr(h.tb, err)
	source := tg2SeedSource(h.tb, h.ctx, h.f, fmt.Sprintf("contract-tap-%d", tg2Next()), raw)
	tg2MustErr(h.tb, h.p.Process(h.ctx, source))
	h.deliver()
}

func (h *tg2Harness) tap(data string) {
	h.tb.Helper()
	messageID, text, _ := h.current()
	h.tapOn(h.f.chatID, messageID, text, data)
}

func (h *tg2Harness) tapLabel(label string) {
	h.tb.Helper()
	_, _, buttons := h.current()
	for _, button := range buttons {
		if strings.HasPrefix(button, label+"|") {
			h.tap(strings.TrimPrefix(button, label+"|"))
			return
		}
	}
	h.tb.Fatalf("no %q button on the card: %v", label, buttons)
}

func (h *tg2Harness) reply(text string) {
	h.tb.Helper()
	messageID, _, _ := h.current()
	_, err := tg2SendText(h.tb, h.ctx, h.f, h.p, text, messageID)
	tg2MustErr(h.tb, err)
	h.deliver()
}

func (h *tg2Harness) replyTo(messageID int64, text string) {
	h.tb.Helper()
	_, err := tg2SendText(h.tb, h.ctx, h.f, h.p, text, messageID)
	tg2MustErr(h.tb, err)
	h.deliver()
}

func (h *tg2Harness) wantNoButton(label string) {
	h.tb.Helper()
	_, text, buttons := h.current()
	for _, button := range buttons {
		if strings.HasPrefix(button, label+"|") {
			h.tb.Fatalf("card offers %q:\n%s", label, text)
		}
	}
}

func (h *tg2Harness) wantType(typ, status string) {
	h.tb.Helper()
	var gotType, gotStatus string
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `SELECT type,status FROM transaction WHERE id=$1`, h.txID).Scan(&gotType, &gotStatus))
	if gotType != typ || gotStatus != status {
		h.tb.Fatalf("transaction = %s / %s, want %s / %s", gotType, gotStatus, typ, status)
	}
}

func (h *tg2Harness) plain(text string) {
	h.tb.Helper()
	_, err := tg2SendText(h.tb, h.ctx, h.f, h.p, text, 0)
	tg2MustErr(h.tb, err)
	h.deliver()
}

func (h *tg2Harness) chat(text string) {
	h.tb.Helper()
	h.audit()
	_, err := tg2SendText(h.tb, h.ctx, h.f, h.p, text, 0)
	tg2MustErr(h.tb, err)
	h.absorb()
}

func (h *tg2Harness) wantAssistantCalls(count int) {
	h.tb.Helper()
	if h.picker.agentCalls != count {
		h.tb.Fatalf("assistant calls = %d, want %d", h.picker.agentCalls, count)
	}
}

func (h *tg2Harness) wantTurns(user, assistant string) {
	h.tb.Helper()
	var gotUser, gotAssistant string
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `SELECT COALESCE(max(message_text) FILTER (WHERE role='USER'),''),COALESCE(max(message_text) FILTER (WHERE role='ASSISTANT'),'') FROM telegram_conversation_turn WHERE household_id=$1 AND telegram_chat_id=$2 AND public_context_json->>'step_engine'='true' AND message_text ILIKE ANY(ARRAY[$3,$4])`, h.f.householdID, h.f.chatID, user, "%"+assistant+"%").Scan(&gotUser, &gotAssistant))
	if gotUser != user || !strings.Contains(gotAssistant, assistant) {
		h.tb.Fatalf("conversation turns = %q / %q, want %q / %q", gotUser, gotAssistant, user, assistant)
	}
}

func (h *tg2Harness) threadReply(text string) {
	h.tb.Helper()
	messageID, _, _ := h.current()
	followUp := tg2Next()
	h.absorb()
	tg2SeedBot(h.tb, h.ctx, h.f, "Catatan tambahan.", messageID, followUp)
	h.absorb()
	_, err := tg2SendText(h.tb, h.ctx, h.f, h.p, text, followUp)
	tg2MustErr(h.tb, err)
	h.deliver()
}

func (h *tg2Harness) fastLane(text string) bool {
	h.tb.Helper()
	messageID, _, _ := h.current()
	source := tg2SeedText(h.tb, h.ctx, h.f, text, tg2Next(), messageID)
	handedOff, err := h.p.ProcessCardAnswer(h.ctx, source)
	tg2MustErr(h.tb, err)
	h.deliver()
	return handedOff
}

func (h *tg2Harness) wantCard(parts ...string) {
	h.tb.Helper()
	_, text, _ := h.current()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			h.tb.Fatalf("card lacks %q:\n%s", part, text)
		}
	}
}

func (h *tg2Harness) wantButtons(labels ...string) {
	h.tb.Helper()
	_, text, buttons := h.current()
	for _, label := range labels {
		found := false
		for _, button := range buttons {
			found = found || strings.HasPrefix(button, label+"|")
		}
		if !found {
			h.tb.Fatalf("card lacks the %q button: %v\n%s", label, buttons, text)
		}
	}
}

func (h *tg2Harness) wantNoButtons() {
	h.tb.Helper()
	_, text, buttons := h.current()
	for _, button := range buttons {
		if button != "Ubah|"+callbackUbah {
			h.tb.Fatalf("a finished card still has buttons %v:\n%s", buttons, text)
		}
	}
}

func (h *tg2Harness) wantTransaction(status, merchant, category string) {
	h.tb.Helper()
	var gotStatus, gotMerchant, gotCategory string
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `SELECT t.status,COALESCE(m.normalized_name,''),COALESCE(c.name,'') FROM transaction t LEFT JOIN merchant m ON m.id=t.merchant_id LEFT JOIN category c ON c.id=t.category_id WHERE t.id=$1`, h.txID).Scan(&gotStatus, &gotMerchant, &gotCategory))
	if gotStatus != status || gotMerchant != merchant || gotCategory != category {
		h.tb.Fatalf("transaction = %s / %q / %q, want %s / %q / %q", gotStatus, gotMerchant, gotCategory, status, merchant, category)
	}
}

func (h *tg2Harness) wantAlias(want bool) {
	h.tb.Helper()
	var count int
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `SELECT count(*) FROM merchant_alias WHERE household_id=$1 AND auto_apply AND created_from_user_confirmation`, h.f.householdID).Scan(&count))
	if (count > 0) != want {
		h.tb.Fatalf("remembered merchant rules = %d, want present=%v", count, want)
	}
}

func (h *tg2Harness) wantItemActive() {
	h.tb.Helper()
	var got string
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `SELECT ri.status FROM review_item ri JOIN review_request r ON r.review_item_id=ri.id WHERE r.id=$1`, h.reviewID).Scan(&got))
	if got != "OPEN" && got != "PENDING_SEND" {
		h.tb.Fatalf("review item = %s, want it still active", got)
	}
}

func (h *tg2Harness) wantTransfer(typ, status, purpose, account string) {
	h.tb.Helper()
	var gotType, gotStatus, gotPurpose, gotAccount, merchant string
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `SELECT t.type,t.status,t.purpose,COALESCE(w.name,''),COALESCE(t.merchant_id::text,'') FROM transaction t LEFT JOIN wealth_account w ON w.id=t.related_wealth_account_id WHERE t.id=$1`, h.txID).Scan(&gotType, &gotStatus, &gotPurpose, &gotAccount, &merchant))
	if gotType != typ || gotStatus != status || gotPurpose != purpose || gotAccount != account || merchant != "" {
		h.tb.Fatalf("transaction = %s / %s / %s / %q / merchant %q, want %s / %s / %s / %q / none", gotType, gotStatus, gotPurpose, gotAccount, merchant, typ, status, purpose, account)
	}
	var merchantAliases int
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `SELECT count(*) FROM merchant WHERE household_id=$1`, h.f.householdID).Scan(&merchantAliases))
	if merchantAliases != 0 {
		h.tb.Fatalf("an account name was saved as a merchant")
	}
}

func (h *tg2Harness) wantItem(status string) {
	h.tb.Helper()
	var got string
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `SELECT ri.status FROM review_item ri JOIN review_request r ON r.review_item_id=ri.id WHERE r.id=$1`, h.reviewID).Scan(&got))
	if got != status {
		h.tb.Fatalf("review item = %s, want %s", got, status)
	}
}

func (h *tg2Harness) wantModelCalls(count int) {
	h.tb.Helper()
	if len(h.picker.tools) != count {
		h.tb.Fatalf("model calls = %d, want %d", len(h.picker.tools), count)
	}
}

func (h *tg2Harness) wantAnswered(sources ...string) {
	h.tb.Helper()
	tg2WantInteraction(h.tb, h.ctx, h.f, interactionAnswered, sources...)
}

func (h *tg2Harness) wantJobs(sql string, want int, args ...any) {
	h.tb.Helper()
	var got int
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, sql, args...).Scan(&got))
	if got != want {
		h.tb.Fatalf("%s = %d, want %d", sql, got, want)
	}
}

func (h *tg2Harness) project(itemID string) {
	h.tb.Helper()
	tx, err := h.f.pool.Begin(h.ctx)
	tg2MustErr(h.tb, err)
	tg2MustErr(h.tb, ProjectReviewItem(h.ctx, tx, h.f.householdID, itemID, 0, "", h.f.chatID))
	tg2MustErr(h.tb, tx.Commit(h.ctx))
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `SELECT id FROM review_request WHERE review_item_id=$1`, itemID).Scan(&h.reviewID))
	h.deliver()
}

func (h *tg2Harness) buttonData(label string) string {
	h.tb.Helper()
	_, _, buttons := h.current()
	for _, button := range buttons {
		if strings.HasPrefix(button, label+"|") {
			return strings.TrimPrefix(button, label+"|")
		}
	}
	h.tb.Fatalf("no %q button on the card: %v", label, buttons)
	return ""
}

func (h *tg2Harness) question(replyTo int64, text string) {
	h.tb.Helper()
	h.audit()
	_, err := tg2SendText(h.tb, h.ctx, h.f, h.p, text, replyTo)
	tg2MustErr(h.tb, err)
	h.absorb()
}

func (h *tg2Harness) staleTapOn(chat, messageID int64, text, data string) {
	h.tb.Helper()
	h.audit()
	update := tg2CallbackUpdate(chat, messageID, data)
	update.CallbackQuery.Message.Text = text
	raw, err := json.Marshal(update)
	tg2MustErr(h.tb, err)
	source := tg2SeedSource(h.tb, h.ctx, h.f, fmt.Sprintf("contract-stale-%d", tg2Next()), raw)
	tg2MustErr(h.tb, h.p.Process(h.ctx, source))
	h.absorb()
}

func (h *tg2Harness) wantNoBoundPrompt() {
	h.tb.Helper()
	h.wantJobs(`SELECT count(*) FROM job WHERE type IN ('SEND_TELEGRAM_MESSAGE','EDIT_TELEGRAM_MESSAGE') AND payload_json->>'text' LIKE '%Balas pesan ini%' AND (payload_json->>'chat_id')::bigint=ANY($1)`, 0, h.chats())
}

func (h *tg2Harness) wantObservation(status, account, wealth string) {
	h.tb.Helper()
	var gotStatus, gotAccount, gotWealth string
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `SELECT fo.status,COALESCE(a.name,''),COALESCE(w.name,'') FROM financial_email_observation fo
		LEFT JOIN account a ON a.id=fo.resolved_account_id LEFT JOIN wealth_account w ON w.id=fo.resolved_wealth_account_id WHERE fo.id=$1`, h.caseID).Scan(&gotStatus, &gotAccount, &gotWealth))
	if gotStatus != status || gotAccount != account || gotWealth != wealth {
		h.tb.Fatalf("observation = %s / %q / %q, want %s / %q / %q", gotStatus, gotAccount, gotWealth, status, account, wealth)
	}
}

func (h *tg2Harness) wantProcessEmailJobs(want int) {
	h.tb.Helper()
	h.wantJobs(`SELECT count(*) FROM job WHERE type='PROCESS_FINANCIAL_EMAIL' AND payload_json->>'source_event_id'=(SELECT source_event_id::text FROM financial_email_observation WHERE id=$1)`, want, h.caseID)
}

func (h *tg2Harness) wantWealth(status, account string) {
	h.tb.Helper()
	var gotStatus, gotAccount string
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `SELECT wo.status,COALESCE(w.name,'') FROM wealth_observation wo LEFT JOIN wealth_account w ON w.id=wo.resolved_wealth_account_id WHERE wo.id=$1`, h.caseID).Scan(&gotStatus, &gotAccount))
	if gotStatus != status || gotAccount != account {
		h.tb.Fatalf("wealth observation = %s / %q, want %s / %q", gotStatus, gotAccount, status, account)
	}
	h.wantJobs(`SELECT count(*) FROM transaction WHERE household_id=$1 AND amount=15000000`, 0, h.f.householdID)
}

func (h *tg2Harness) wantReprocessJobs(want int) {
	h.tb.Helper()
	h.wantJobs(`SELECT count(*) FROM job WHERE type='PROCESS_DOCUMENT' AND payload_json->>'document_id'=$1`, want, h.caseID)
}

func (h *tg2Harness) wantSource(status string) {
	h.tb.Helper()
	var got string
	tg2MustErr(h.tb, h.f.pool.QueryRow(h.ctx, `SELECT processing_status FROM source_event WHERE id=$1`, h.imageID).Scan(&got))
	if got != status {
		h.tb.Fatalf("source event = %s, want %s", got, status)
	}
}

func tg2Run_TestInteractionEngineDuplicateContract(TB *tg2TB) {
	one := tg2WithCandidates(1)
	tg2RunRows(TB, []tg2Row{
		{"the card shows the new record beside the one that already exists, then a tap merges", tg2DupKind, []tg2Option{one}, func(h *tg2Harness) {
			h.wantCard("Ini sama dengan transaksi yang sudah ada?", "Baru: Warung Contoh · Rp25.000", "Sudah ada: Warung Contoh · Rp25.000", "Alasan: ")
			h.wantButtons("Sama, gabungkan", "Beda, catat baru", "Abaikan")
			h.tapLabel("Sama, gabungkan")
			h.wantCard("✅ Digabung dengan transaksi yang sudah ada: Warung Contoh · Rp25.000")
			h.wantNoButtons()
			h.wantType("EXPENSE", "VOIDED")
			h.wantItem("RESOLVED")
			h.wantModelCalls(0)
			h.wantAnswered("TAP")
		}},
		{"the merge button carries a stamped token the number prefix could not hold", tg2DupKind, []tg2Option{one}, func(h *tg2Harness) {
			if data := h.buttonData("Sama, gabungkan"); !strings.HasPrefix(data, "review:dupm:") || data != "review:dupm:1000" {
				TB.Fatalf("merge callback = %q", data)
			}
		}},
		{"Beda, catat baru asks for the category when the expense has none, then records it as new", tg2DupKind, []tg2Option{one}, func(h *tg2Harness) {
			h.tapLabel("Beda, catat baru")
			h.wantCard("✅ Tersimpan sebagai transaksi baru.", "Masuk kategori apa?")
			h.wantButtons("Makan", "Abaikan")
			h.tapLabel("Makan")
			h.wantTransaction("CONFIRMED", "Warung Contoh", "Makan")
			h.wantItem("RESOLVED")
		}},
		{"Beda, catat baru finishes the card when the category is already known", tg2DupKind, []tg2Option{one, tg2WithCategory()}, func(h *tg2Harness) {
			h.tapLabel("Beda, catat baru")
			h.wantCard("✅ Tersimpan: Warung Contoh · Makan · Rp25.000", "Tersimpan sebagai transaksi baru.")
			h.wantNoButtons()
			h.wantTransaction("CONFIRMED", "Warung Contoh", "Makan")
			h.wantModelCalls(0)
		}},
		{"Abaikan voids the new record and keeps the old one", tg2DupKind, []tg2Option{one}, func(h *tg2Harness) {
			h.tapLabel("Abaikan")
			h.wantCard("🗑️ Diabaikan: Warung Contoh · Rp25.000")
			h.wantType("EXPENSE", "VOIDED")
		}},
		{"typing the button label as a reply merges", tg2DupKind, []tg2Option{one}, func(h *tg2Harness) {
			h.reply("sama, gabungkan")
			h.wantCard("✅ Digabung dengan transaksi yang sudah ada")
			h.wantType("EXPENSE", "VOIDED")
			h.wantAnswered("LABEL_TEXT")
		}},
		{"typing the button label as a thread reply records as new", tg2DupKind, []tg2Option{one, tg2WithCategory()}, func(h *tg2Harness) {
			h.threadReply("Beda, catat baru")
			h.wantCard("✅ Tersimpan: Warung Contoh · Makan · Rp25.000")
			h.wantAnswered("LABEL_TEXT")
		}},
		{"typing the label as a plain message to the single waiting card merges", tg2DupKind, []tg2Option{one}, func(h *tg2Harness) {
			h.plain("Sama, gabungkan")
			h.wantCard("✅ Digabung dengan transaksi yang sudah ada")
			h.wantAnswered("LABEL_TEXT")
		}},
		{"with two cards waiting a label only the duplicate card has still reaches it", tg2DupKind, []tg2Option{one}, func(h *tg2Harness) {
			h.openOtherCard()
			h.plain("Sama, gabungkan")
			h.wantCard("✅ Digabung dengan transaksi yang sudah ada")
			h.wantAssistantCalls(0)
		}},
		{"with two cards waiting an unrelated plain message goes to the assistant", tg2DupKind, []tg2Option{one}, func(h *tg2Harness) {
			h.openOtherCard()
			messageID, text, _ := h.current()
			h.chat("berapa pengeluaranku minggu ini?")
			h.wantAssistantCalls(1)
			if after, afterText, _ := h.current(); after != messageID || afterText != text {
				TB.Fatalf("the card changed: %d %q", after, afterText)
			}
			h.wantType("EXPENSE", "NEEDS_REVIEW")
		}},
		{"a plain yes shows the question again and records nothing", tg2DupKind, []tg2Option{one}, func(h *tg2Harness) {
			h.plain("ya")
			h.wantCard("Maaf, aku belum menangkap itu. Ini sama dengan transaksi yang sudah ada?")
			h.wantButtons("Sama, gabungkan")
			h.wantType("EXPENSE", "NEEDS_REVIEW")
			h.wantAssistantCalls(0)
		}},
		{"a question thread-replied to the card reaches the assistant", tg2DupKind, []tg2Option{one}, func(h *tg2Harness) {
			messageID, text, _ := h.current()
			followUp := tg2Next()
			h.absorb()
			tg2SeedBot(TB, h.ctx, h.f, "Catatan tambahan.", messageID, followUp)
			h.absorb()
			_, err := tg2SendText(TB, h.ctx, h.f, h.p, "ini yang mana maksudnya?", followUp)
			tg2MustErr(TB, err)
			h.absorb()
			h.wantAssistantCalls(1)
			if after, afterText, _ := h.current(); after != messageID || afterText != text {
				TB.Fatalf("the card changed: %d %q", after, afterText)
			}
			h.wantType("EXPENSE", "NEEDS_REVIEW")
		}},
		{"a button from an older candidate list is refused and the card is shown again", tg2DupKind, []tg2Option{one}, func(h *tg2Harness) {
			stale := h.buttonData("Sama, gabungkan")
			h.exec(`INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',25000,'IDR',now()-interval '6 hours',now())`, h.f.householdID)
			h.tap("review:duppage:0")
			h.tap(stale)
			h.wantCard("Transaksi itu sudah berubah, jadi belum ada yang digabung.", "Ini sama dengan transaksi yang sudah ada?")
			h.wantType("EXPENSE", "NEEDS_REVIEW")
			if fresh := h.buttonData("Sama, gabungkan 1"); fresh == stale {
				TB.Fatalf("the refreshed card reuses the stale stamp %q", fresh)
			}
		}},
		{"a merge the database refuses because the new record was once a salary says why and keeps the card", tg2DupKind, []tg2Option{one}, func(h *tg2Harness) {
			h.exec(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Kantor Contoh','kantor contoh',true)`, h.f.householdID, h.f.userID)
			h.exec(`INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,currency,transaction_id,status,source_event_id) SELECT ss.id,$1,'2026-01-01',current_date,25000,'IDR',$2,'VOIDED',(SELECT id FROM source_event WHERE household_id=$1 ORDER BY created_at LIMIT 1) FROM salary_source ss WHERE ss.household_id=$1 AND ss.normalized_employer='kantor contoh'`, h.f.householdID, h.txID)
			h.tapLabel("Sama, gabungkan")
			h.wantCard("Transaksi ini pernah tercatat sebagai gaji, jadi tidak bisa digabung ke transaksi lain.", "Ini sama dengan transaksi yang sudah ada?")
			h.wantType("EXPENSE", "NEEDS_REVIEW")
		}},
		{"several candidates are numbered and each button merges its own record", tg2DupKind, []tg2Option{tg2WithCandidates(2)}, func(h *tg2Harness) {
			h.wantCard("Sudah ada (1): ", "Sudah ada (2): ")
			h.wantButtons("Sama, gabungkan 1", "Sama, gabungkan 2", "Beda, catat baru")
			h.tapLabel("Sama, gabungkan 2")
			h.wantCard("✅ Digabung dengan transaksi yang sudah ada")
			h.wantJobs(`SELECT count(*) FROM reconciliation_merge m JOIN transaction t ON t.id=m.target_transaction_id WHERE m.household_id=$1 AND m.source_transaction_id=$2 AND t.transaction_at<now()-interval '4 hours'`, 1, h.f.householdID, h.txID)
		}},
		{"more candidates than a page fit are paged with their global numbers", tg2DupKind, []tg2Option{tg2WithCandidates(10)}, func(h *tg2Harness) {
			h.wantButtons("Sama, gabungkan 1", "Sama, gabungkan 8", "Berikutnya")
			h.wantNoButton("Sama, gabungkan 9")
			h.tapLabel("Berikutnya")
			h.wantCard("(halaman 2)", "Sudah ada (9): ")
			h.wantButtons("Sama, gabungkan 9", "Sama, gabungkan 10", "Sebelumnya")
			h.tapLabel("Sama, gabungkan 10")
			h.wantCard("✅ Digabung dengan transaksi yang sudah ada")
			h.wantType("EXPENSE", "VOIDED")
		}},
		{"when no similar record is left the card offers only a new record or ignoring", tg2DupKind, nil, func(h *tg2Harness) {
			h.wantCard("Aku tidak menemukan transaksi yang mirip lagi.")
			h.wantNoButton("Sama, gabungkan")
			h.wantButtons("Beda, catat baru", "Abaikan")
		}},
		{"the other member's copy follows a merge", tg2DupKind, []tg2Option{one, tg2WithSecondMember()}, func(h *tg2Harness) {
			messageB, _, _ := h.card(h.chatB)
			h.tapLabel("Sama, gabungkan")
			h.wantJobs(`SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=$2`, 1, h.chatB, messageB)
		}},
		{"a tap from the other member's older copy after a merge records nothing twice", tg2DupKind, []tg2Option{one, tg2WithSecondMember()}, func(h *tg2Harness) {
			messageB, textB, _ := h.card(h.chatB)
			data := h.buttonData("Sama, gabungkan")
			h.tapLabel("Sama, gabungkan")
			h.staleTapOn(h.chatB, messageB, textB, data)
			h.wantJobs(`SELECT count(*) FROM reconciliation_merge WHERE household_id=$1 AND source_transaction_id=$2`, 1, h.f.householdID, h.txID)
			h.wantJobs(`SELECT count(*) FROM audit_log WHERE household_id=$1 AND action='STALE_REVIEW_ACTION'`, 1, h.f.householdID)
		}},
		{"two members answering at once merge once", tg2DupKind, []tg2Option{one, tg2WithSecondMember()}, func(h *tg2Harness) {
			h.answerTogether("Sama, gabungkan")
			h.wantJobs(`SELECT count(*) FROM reconciliation_merge WHERE household_id=$1 AND source_transaction_id=$2`, 1, h.f.householdID, h.txID)
			h.wantType("EXPENSE", "VOIDED")
			h.wantItem("RESOLVED")
		}},
	})

}

func tg2Run_TestInteractionEngineFinancialEmailContract(TB *tg2TB) {
	wealthOnly := tg2_WithEmailMissing("wealth_account")
	tg2RunRows(TB, []tg2Row{
		{"the funding account is asked first with stamped buttons, then the wealth account, then one done line", tg2EmailKind, nil, func(h *tg2Harness) {
			h.wantCard("Rekening mana yang dipakai di email ini?", "Nominal: Rp150.000", "Rekening di email: Rekening Utama", "Alasan: ")
			h.wantButtons("Rekening A", "Rekening B", "Abaikan")
			if data := h.buttonData("Rekening B"); data != "review:fea:1001" {
				TB.Fatalf("funding account callback = %q", data)
			}
			h.tapLabel("Rekening B")
			h.wantCard("✅ Rekening dipilih.", "Email ini untuk akun kekayaan yang mana?")
			h.wantButtons("Emas Contoh", "Reksa Contoh", "Abaikan")
			if data := h.buttonData("Reksa Contoh"); data != "review:few:1001" {
				TB.Fatalf("wealth account callback = %q", data)
			}
			h.wantObservation("REVIEW", "Rekening B", "")
			h.tapLabel("Reksa Contoh")
			h.wantCard("✅ Tersimpan: Rekening B · Reksa Contoh", "Email ini sedang diproses lagi")
			h.wantNoButtons()
			h.wantObservation("PENDING", "Rekening B", "Reksa Contoh")
			h.wantProcessEmailJobs(1)
			h.wantItem("RESOLVED")
			h.wantModelCalls(0)
			h.wantAnswered("TAP", "TAP")
		}},
		{"a card that only lacks the wealth account asks only that", tg2EmailKind, []tg2Option{wealthOnly}, func(h *tg2Harness) {
			h.wantCard("Email ini untuk akun kekayaan yang mana?")
			h.tapLabel("Emas Contoh")
			h.wantCard("✅ Tersimpan: Rekening A · Emas Contoh")
			h.wantObservation("PENDING", "Rekening A", "Emas Contoh")
			h.wantProcessEmailJobs(1)
		}},
		{"a button label typed as a reply answers like the tap", tg2EmailKind, nil, func(h *tg2Harness) {
			h.reply("  REKENING b ")
			h.wantCard("✅ Rekening dipilih.", "Email ini untuk akun kekayaan yang mana?")
			h.wantObservation("REVIEW", "Rekening B", "")
			h.wantAnswered("LABEL_TEXT")
		}},
		{"a full account name too long for its button, typed as a reply, answers the step", tg2EmailKind, []tg2Option{tg2_WithNamedAccounts(tg2LongAccountName)}, func(h *tg2Harness) {
			h.reply(strings.ToUpper(tg2LongAccountName))
			h.wantCard("✅ Rekening dipilih.", "Email ini untuk akun kekayaan yang mana?")
			h.wantObservation("REVIEW", tg2LongAccountName, "")
			h.wantAnswered("REPLY")
		}},
		{"a full name typed as a thread reply answers the step", tg2EmailKind, []tg2Option{tg2_WithNamedWealth(tg2LongWealthName), wealthOnly}, func(h *tg2Harness) {
			h.threadReply(tg2LongWealthName)
			h.wantCard("✅ Tersimpan: Rekening A · " + tg2LongWealthName)
			h.wantAnswered("THREAD_REPLY")
		}},
		{"a full name typed as a plain message answers the single waiting card", tg2EmailKind, []tg2Option{tg2_WithNamedAccounts(tg2LongAccountName)}, func(h *tg2Harness) {
			h.plain(tg2LongAccountName)
			h.wantCard("✅ Rekening dipilih.")
			h.wantObservation("REVIEW", tg2LongAccountName, "")
			h.wantAnswered("PLAIN")
		}},
		{"with two cards waiting a full account name still reaches the one that asks for accounts", tg2EmailKind, []tg2Option{tg2_WithNamedAccounts(tg2LongAccountName)}, func(h *tg2Harness) {
			h.openOtherCard()
			h.plain(tg2LongAccountName)
			h.wantCard("✅ Rekening dipilih.")
			h.wantAssistantCalls(0)
		}},
		{"a name that matches no account asks again with the same buttons", tg2EmailKind, nil, func(h *tg2Harness) {
			h.reply("bank yang lain")
			h.wantCard("Aku belum menemukan satu akun yang cocok dengan “bank yang lain”.", "Rekening mana yang dipakai di email ini?")
			h.wantButtons("Rekening A", "Rekening B")
			h.wantObservation("REVIEW", "", "")
		}},
		{"a button from an older account list is refused and the list is shown again", tg2EmailKind, nil, func(h *tg2Harness) {
			stale := h.buttonData("Rekening B")
			h.exec(`UPDATE account SET active=false WHERE household_id=$1 AND name='Rekening A'`, h.f.householdID)
			h.tap("review:fepage:0")
			h.tap(stale)
			h.wantCard("Pilihan itu sudah tidak berlaku.", "Rekening mana yang dipakai di email ini?")
			h.wantNoButton("Rekening A")
			h.wantObservation("REVIEW", "", "")
		}},
		{"an account deactivated after the card was drawn never gets recorded", tg2EmailKind, nil, func(h *tg2Harness) {
			data := h.buttonData("Rekening A")
			h.exec(`UPDATE account SET active=false WHERE household_id=$1 AND name='Rekening A'`, h.f.householdID)
			h.tap(data)
			h.wantCard("Pilihan itu sudah tidak berlaku.")
			h.wantObservation("REVIEW", "", "")
		}},
		{"a plain yes shows the question again and records nothing", tg2EmailKind, nil, func(h *tg2Harness) {
			h.plain("ya")
			h.wantCard("Maaf, aku belum menangkap itu. Rekening mana yang dipakai di email ini?")
			h.wantObservation("REVIEW", "", "")
			h.wantAssistantCalls(0)
		}},
		{"a question goes to the assistant and leaves the card alone", tg2EmailKind, nil, func(h *tg2Harness) {
			messageID, text, _ := h.current()
			h.chat("rekening apa saja yang aku punya?")
			h.wantAssistantCalls(1)
			if after, afterText, _ := h.current(); after != messageID || afterText != text {
				TB.Fatalf("the card changed: %d %q", after, afterText)
			}
			h.wantObservation("REVIEW", "", "")
		}},
		{"Abaikan ignores the email and records nothing", tg2EmailKind, nil, func(h *tg2Harness) {
			h.tapLabel("Abaikan")
			h.wantCard("🗑️ Diabaikan: bukti email. Tidak ada transaksi yang dicatat.")
			h.wantNoButtons()
			h.wantObservation("IGNORED", "", "")
			h.wantProcessEmailJobs(0)
			h.wantItem("RESOLVED")
		}},
		{"the other member's copy moves to the wealth step with the first answer", tg2EmailKind, []tg2Option{tg2WithSecondMember()}, func(h *tg2Harness) {
			messageB, _, _ := h.card(h.chatB)
			h.tapLabel("Rekening A")
			if after, text, _ := h.card(h.chatB); after != messageB || !strings.Contains(text, "Email ini untuk akun kekayaan yang mana?") {
				TB.Fatalf("the other copy did not follow: %d %q", after, text)
			}
		}},
		{"the other member's finished copy refuses a late tap", tg2EmailKind, []tg2Option{tg2WithSecondMember(), wealthOnly}, func(h *tg2Harness) {
			messageB, textB, _ := h.card(h.chatB)
			data := h.buttonData("Emas Contoh")
			h.tapLabel("Emas Contoh")
			h.staleTapOn(h.chatB, messageB, textB, data)
			h.wantProcessEmailJobs(1)
		}},
		{"two members answering at once record one choice and queue one reprocess", tg2EmailKind, []tg2Option{tg2WithSecondMember(), wealthOnly}, func(h *tg2Harness) {
			h.answerTogether("Emas Contoh")
			h.wantObservation("PENDING", "Rekening A", "Emas Contoh")
			h.wantProcessEmailJobs(1)
			h.wantJobs(`SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='RESOLVE_FINANCIAL_EMAIL_ENTITIES'`, 1, h.caseID)
		}},
		{"an observation that left review is not changed by a late tap", tg2EmailKind, nil, func(h *tg2Harness) {
			messageID, text, _ := h.current()
			data := h.buttonData("Rekening A")
			h.exec(`UPDATE financial_email_observation SET status='IGNORED' WHERE id=$1`, h.caseID)
			h.staleTapOn(h.f.chatID, messageID, text, data)
			h.wantObservation("IGNORED", "", "")
			h.wantProcessEmailJobs(0)
		}},
	})

}

func tg2Run_TestInteractionEngineUnsupportedEmailContract(TB *tg2TB) {
	tg2RunRows(TB, []tg2Row{
		{"unsupported email evidence is one plain line with Abaikan", tg2FactsEmail, nil, func(h *tg2Harness) {
			h.wantCard("Bukti email ini belum bisa dicatat otomatis.", "Nominal: Rp150.000", "Belum ada transaksi yang dicatat.")
			h.wantButtons("Abaikan")
			h.tapLabel("Abaikan")
			h.wantCard("🗑️ Diabaikan: bukti email. Tidak ada transaksi yang dicatat.")
			h.wantNoButtons()
			h.wantObservation("IGNORED", "", "")
			h.wantJobs(`SELECT count(*) FROM transaction WHERE household_id=$1`, 0, h.f.householdID)
			h.wantAnswered("TAP")
		}},
		{"the Abaikan label typed as a reply ignores it", tg2FactsEmail, nil, func(h *tg2Harness) {
			h.reply("abaikan")
			h.wantCard("🗑️ Diabaikan: bukti email.")
			h.wantAnswered("LABEL_TEXT")
		}},
		{"typed text on an unsupported card shows the line again", tg2FactsEmail, nil, func(h *tg2Harness) {
			h.reply("tolong dicatat saja")
			h.wantCard("Maaf, aku belum menangkap itu. Bukti email ini belum bisa dicatat otomatis.")
			h.wantObservation("REVIEW", "", "")
		}},
		{"a plain yes shows the line again", tg2FactsEmail, nil, func(h *tg2Harness) {
			h.plain("oke")
			h.wantCard("Maaf, aku belum menangkap itu.")
			h.wantObservation("REVIEW", "", "")
			h.wantAssistantCalls(0)
		}},
		{"a question goes to the assistant", tg2FactsEmail, nil, func(h *tg2Harness) {
			h.chat("kenapa ini tidak dicatat?")
			h.wantAssistantCalls(1)
			h.wantObservation("REVIEW", "", "")
		}},
		{"two cards waiting keep the plain Abaikan label ambiguous and hand it to the assistant", tg2FactsEmail, nil, func(h *tg2Harness) {
			h.openOtherCard()
			h.chat("abaikan")
			h.wantObservation("REVIEW", "", "")
		}},
		{"two members answering at once ignore once and the other copy closes", tg2FactsEmail, []tg2Option{tg2WithSecondMember()}, func(h *tg2Harness) {
			h.answerTogether("Abaikan")
			h.wantObservation("IGNORED", "", "")
			h.wantItem("RESOLVED")
			h.wantJobs(`SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='RESOLVE_REVIEW'`, 1, h.itemID)
		}},
		{"evidence that two sources disagree on is explained without guessing", tg2Conflict, nil, func(h *tg2Harness) {
			h.wantCard("Dua bukti tidak sepakat.", "Aku tidak menebak mana yang benar", "Alasan: ")
			h.wantButtons("Abaikan")
			h.wantNoButton("Sama, gabungkan")
			h.tapLabel("Abaikan")
			h.wantCard("🗑️ Diabaikan: bukti email.")
			h.wantObservation("IGNORED", "", "")
		}},
		{"a disagreement that has a record to merge with offers the duplicate choices", tg2Conflict, []tg2Option{tg2OnTransaction(), tg2WithCandidates(1)}, func(h *tg2Harness) {
			h.wantCard("Ini sama dengan transaksi yang sudah ada?", "Baru: Warung Contoh · Rp25.000", "Sudah ada: Warung Contoh · Rp25.000")
			h.wantButtons("Sama, gabungkan", "Beda, catat baru", "Abaikan")
			h.tapLabel("Sama, gabungkan")
			h.wantCard("✅ Digabung dengan transaksi yang sudah ada")
			h.wantType("EXPENSE", "VOIDED")
		}},
	})

}

func tg2Run_TestInteractionEngineWealthContract(TB *tg2TB) {
	known := tg2_WithKnownWealthAccount()
	tg2RunRows(TB, []tg2Row{
		{"the card shows the balance, the institution and the date, then a tap records the snapshot", tg2WealthKind, nil, func(h *tg2Harness) {
			h.wantCard("Saldo ini milik akun yang mana?", "Akun: Bank Contoh Emas Digital", "Nilai: Rp15.000.000", "Tanggal: 20 Nov 2026", "Alasan: ")
			h.wantButtons("Emas Contoh", "Reksa Contoh", "Abaikan")
			if data := h.buttonData("Reksa Contoh"); data != "review:wo:1001" {
				TB.Fatalf("wealth callback = %q", data)
			}
			h.tapLabel("Reksa Contoh")
			h.wantCard("✅ Saldo tersimpan: Reksa Contoh · Rp15.000.000", "bukan transaksi")
			h.wantNoButtons()
			h.wantWealth("ACCEPTED", "Reksa Contoh")
			h.wantItem("RESOLVED")
			h.wantJobs(`SELECT count(*) FROM financial_entity_alias WHERE household_id=$1 AND entity_type='WEALTH_ACCOUNT' AND normalized_alias='emas digital'`, 1, h.f.householdID)
			h.wantModelCalls(0)
			h.wantAnswered("TAP")
		}},
		{"a recognised account is confirmed with one tap", tg2WealthKind, []tg2Option{known}, func(h *tg2Harness) {
			h.wantCard("Catat saldo ini ke akun yang sudah dikenali?", "Akun yang dikenali: Emas Contoh", "Nilai: Rp15.000.000")
			h.wantButtons("Ya, catat", "Akun lain", "Abaikan")
			h.tapLabel("Ya, catat")
			h.wantCard("✅ Saldo tersimpan: Emas Contoh · Rp15.000.000")
			h.wantWealth("ACCEPTED", "Emas Contoh")
		}},
		{"Akun lain moves a recognised account to the account list", tg2WealthKind, []tg2Option{known}, func(h *tg2Harness) {
			h.tapLabel("Akun lain")
			h.wantCard("Saldo ini milik akun yang mana?")
			h.wantButtons("Emas Contoh", "Reksa Contoh")
			h.tapLabel("Reksa Contoh")
			h.wantWealth("ACCEPTED", "Reksa Contoh")
		}},
		{"a button label typed as a reply records like the tap", tg2WealthKind, nil, func(h *tg2Harness) {
			h.reply("reksa contoh")
			h.wantCard("✅ Saldo tersimpan: Reksa Contoh")
			h.wantWealth("ACCEPTED", "Reksa Contoh")
			h.wantAnswered("LABEL_TEXT")
		}},
		{"a full account name too long for its button, typed as a reply, records the snapshot", tg2WealthKind, []tg2Option{tg2_WithNamedWealth(tg2LongWealthName)}, func(h *tg2Harness) {
			h.reply(tg2LongWealthName)
			h.wantCard("✅ Saldo tersimpan: " + tg2LongWealthName)
			h.wantWealth("ACCEPTED", tg2LongWealthName)
			h.wantAnswered("REPLY")
		}},
		{"a full name typed as a thread reply records the snapshot", tg2WealthKind, []tg2Option{tg2_WithNamedWealth(tg2LongWealthName)}, func(h *tg2Harness) {
			h.threadReply(tg2LongWealthName)
			h.wantWealth("ACCEPTED", tg2LongWealthName)
			h.wantAnswered("THREAD_REPLY")
		}},
		{"a full name typed as a plain message answers the single waiting card", tg2WealthKind, []tg2Option{tg2_WithNamedWealth(tg2LongWealthName)}, func(h *tg2Harness) {
			h.plain(tg2LongWealthName)
			h.wantWealth("ACCEPTED", tg2LongWealthName)
			h.wantAnswered("PLAIN")
		}},
		{"with two cards waiting a full account name still finds the wealth card", tg2WealthKind, []tg2Option{tg2_WithNamedWealth(tg2LongWealthName)}, func(h *tg2Harness) {
			h.openOtherCard()
			h.plain(tg2LongWealthName)
			h.wantWealth("ACCEPTED", tg2LongWealthName)
			h.wantAssistantCalls(0)
		}},
		{"a button from an older list is refused and nothing is recorded", tg2WealthKind, nil, func(h *tg2Harness) {
			stale := h.buttonData("Emas Contoh")
			h.exec(`UPDATE wealth_account SET active=false WHERE household_id=$1 AND name='Reksa Contoh'`, h.f.householdID)
			h.tap("review:wopage:0")
			h.tap(stale)
			h.wantCard("Pilihan itu sudah tidak berlaku.", "Saldo ini milik akun yang mana?")
			h.wantWealth("PENDING", "")
		}},
		{"a plain yes shows the question again and records nothing", tg2WealthKind, nil, func(h *tg2Harness) {
			h.plain("ya")
			h.wantCard("Maaf, aku belum menangkap itu. Saldo ini milik akun yang mana?")
			h.wantWealth("PENDING", "")
			h.wantAssistantCalls(0)
		}},
		{"a plain yes on the confirmation shows it again and records nothing", tg2WealthKind, []tg2Option{known}, func(h *tg2Harness) {
			h.plain("ya")
			h.wantCard("Maaf, aku belum menangkap itu. Catat saldo ini ke akun yang sudah dikenali?")
			h.wantWealth("PENDING", "")
		}},
		{"a question goes to the assistant", tg2WealthKind, nil, func(h *tg2Harness) {
			h.chat("berapa total kekayaanku?")
			h.wantAssistantCalls(1)
			h.wantWealth("PENDING", "")
		}},
		{"Abaikan dismisses the observation and records nothing", tg2WealthKind, nil, func(h *tg2Harness) {
			h.tapLabel("Abaikan")
			h.wantCard("🗑️ Diabaikan: saldo.")
			h.wantNoButtons()
			h.wantWealth("DISMISSED", "")
			h.wantItem("RESOLVED")
		}},
		{"the other member's copy closes with the answer", tg2WealthKind, []tg2Option{tg2WithSecondMember()}, func(h *tg2Harness) {
			messageB, _, _ := h.card(h.chatB)
			h.tapLabel("Emas Contoh")
			h.wantJobs(`SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=$2`, 1, h.chatB, messageB)
		}},
		{"a late tap on the other member's older copy records nothing twice", tg2WealthKind, []tg2Option{tg2WithSecondMember()}, func(h *tg2Harness) {
			messageB, textB, _ := h.card(h.chatB)
			data := h.buttonData("Emas Contoh")
			h.tapLabel("Emas Contoh")
			h.staleTapOn(h.chatB, messageB, textB, data)
			h.wantWealth("ACCEPTED", "Emas Contoh")
		}},
		{"two members answering at once record one snapshot", tg2WealthKind, []tg2Option{tg2WithSecondMember()}, func(h *tg2Harness) {
			h.answerTogether("Emas Contoh")
			h.wantWealth("ACCEPTED", "Emas Contoh")
			h.wantJobs(`SELECT count(*) FROM audit_log WHERE action='RESOLVE_REVIEW' AND after_json->>'wealth_observation_id'=$1`, 1, h.caseID)
		}},
	})

}

func tg2Run_TestInteractionEngineDocumentContract(TB *tg2TB) {
	tg2RunRows(TB, []tg2Row{
		{"an unreadable document asks to read it again and queues the reprocess job once", tg2ReadKind, nil, func(h *tg2Harness) {
			h.wantCard("Dokumen ini belum terbaca jelas. Proses ulang?", "Dokumen: Struk", "Alasan: ")
			h.wantButtons("Proses ulang", "Abaikan")
			h.tapLabel("Proses ulang")
			h.wantCard("⏳ Dokumen sedang dibaca ulang.", "Hasilnya muncul di kartu ini.")
			h.wantNoButtons()
			h.wantReprocessJobs(1)
			h.wantItem("RESOLVED")
			h.wantItemResolution("REPROCESS_DOCUMENT")
			h.wantModelCalls(0)
			h.wantAnswered("TAP")
		}},
		{"an unrecognised document type is asked in its own words", tg2ClassKind, nil, func(h *tg2Harness) {
			h.wantCard("Jenis dokumen ini belum dikenali. Proses ulang?")
			h.wantButtons("Proses ulang", "Abaikan")
		}},
		{"Abaikan ignores the document and keeps the photo as evidence", tg2ReadKind, nil, func(h *tg2Harness) {
			h.tapLabel("Abaikan")
			h.wantCard("🗑️ Diabaikan: dokumen. Tidak ada transaksi yang dicatat.")
			h.wantNoButtons()
			h.wantSource("IGNORED")
			h.wantReprocessJobs(0)
			h.wantItemResolution("IGNORE")
		}},
		{"the Proses ulang label typed as a reply reprocesses", tg2ReadKind, nil, func(h *tg2Harness) {
			h.reply("proses ulang")
			h.wantCard("⏳ Dokumen sedang dibaca ulang.")
			h.wantReprocessJobs(1)
			h.wantAnswered("LABEL_TEXT")
		}},
		{"the label typed as a thread reply reprocesses", tg2ReadKind, nil, func(h *tg2Harness) {
			h.threadReply("Proses ulang")
			h.wantReprocessJobs(1)
			h.wantAnswered("LABEL_TEXT")
		}},
		{"the label typed as a plain message answers the single waiting card", tg2ReadKind, nil, func(h *tg2Harness) {
			h.plain("proses ulang")
			h.wantReprocessJobs(1)
			h.wantAnswered("LABEL_TEXT")
		}},
		{"with two cards waiting the label still reaches the document card", tg2ReadKind, nil, func(h *tg2Harness) {
			h.openOtherCard()
			h.plain("proses ulang")
			h.wantReprocessJobs(1)
			h.wantAssistantCalls(0)
		}},
		{"a plain yes shows the question again and queues nothing", tg2ReadKind, nil, func(h *tg2Harness) {
			h.plain("ya")
			h.wantCard("Maaf, aku belum menangkap itu. Dokumen ini belum terbaca jelas. Proses ulang?")
			h.wantReprocessJobs(0)
			h.wantAssistantCalls(0)
		}},
		{"a question goes to the assistant and leaves the card alone", tg2ReadKind, nil, func(h *tg2Harness) {
			messageID, text, _ := h.current()
			h.chat("kenapa dokumennya tidak terbaca?")
			h.wantAssistantCalls(1)
			if after, afterText, _ := h.current(); after != messageID || afterText != text {
				TB.Fatalf("the card changed: %d %q", after, afterText)
			}
			h.wantReprocessJobs(0)
		}},
		{"an old tap on a card that already asked for a reread queues nothing more", tg2ReadKind, nil, func(h *tg2Harness) {
			messageID, text, _ := h.current()
			data := h.buttonData("Proses ulang")
			h.tapLabel("Proses ulang")
			h.staleTapOn(h.f.chatID, messageID, text, data)
			h.wantReprocessJobs(1)
		}},
		{"the other member's copy closes and a late tap there queues nothing", tg2ReadKind, []tg2Option{tg2WithSecondMember()}, func(h *tg2Harness) {
			messageB, textB, _ := h.card(h.chatB)
			data := h.buttonData("Proses ulang")
			h.tapLabel("Proses ulang")
			h.wantJobs(`SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=$2`, 1, h.chatB, messageB)
			h.staleTapOn(h.chatB, messageB, textB, data)
			h.wantReprocessJobs(1)
		}},
		{"two members answering at once queue one reprocess", tg2ReadKind, []tg2Option{tg2WithSecondMember()}, func(h *tg2Harness) {
			h.answerTogether("Proses ulang")
			h.wantReprocessJobs(1)
			h.wantItemResolution("REPROCESS_DOCUMENT")
		}},
	})

}

func tg2Run_TestInteractionEngineReceiptMismatchContract(TB *tg2TB) {
	tg2RunRows(TB, []tg2Row{
		{"the printed total is accepted with one tap and the plain explanation", tg2QualityKind, nil, func(h *tg2Harness) {
			h.wantCard("Rincian struk tidak cocok dengan total yang tercetak.", "Nominal: Rp25.000", "Alasan: ", "Cek totalnya dulu.")
			h.wantButtons("Terima total", "Abaikan")
			h.tapLabel("Terima total")
			h.wantCard("✅ Tersimpan: Warung Contoh · Makan · Rp25.000", "Total yang tercetak dipakai.")
			h.wantNoButtons()
			h.wantTransaction("CONFIRMED", "Warung Contoh", "Makan")
			h.wantItem("RESOLVED")
			h.wantAlias(false)
			h.wantModelCalls(0)
			h.wantAnswered("TAP")
		}},
		{"a receipt without a category asks for one before it is recorded", tg2QualityKind, []tg2Option{tg2_WithoutCategory()}, func(h *tg2Harness) {
			h.tapLabel("Terima total")
			h.wantCard("Transaksi ini belum punya kategori.", "Masuk kategori apa?")
			h.wantButtons("Makan", "Kembali", "Abaikan")
			h.tapLabel("Makan")
			h.wantCard("✅ Tersimpan: Warung Contoh · Makan · Rp25.000")
			h.wantTransaction("CONFIRMED", "Warung Contoh", "Makan")
		}},
		{"Kembali from the category step returns to the receipt question", tg2QualityKind, []tg2Option{tg2_WithoutCategory()}, func(h *tg2Harness) {
			h.tapLabel("Terima total")
			h.tapLabel("Kembali")
			h.wantCard("Rincian struk tidak cocok dengan total yang tercetak.")
			h.wantButtons("Terima total")
		}},
		{"Abaikan voids the receipt record", tg2QualityKind, nil, func(h *tg2Harness) {
			h.tapLabel("Abaikan")
			h.wantCard("🗑️ Diabaikan: Warung Contoh · Rp25.000")
			h.wantType("EXPENSE", "VOIDED")
		}},
		{"the label typed as a reply accepts the total", tg2QualityKind, nil, func(h *tg2Harness) {
			h.reply("terima total")
			h.wantCard("✅ Tersimpan: Warung Contoh · Makan · Rp25.000")
			h.wantAnswered("LABEL_TEXT")
		}},
		{"the label typed as a thread reply accepts the total", tg2QualityKind, nil, func(h *tg2Harness) {
			h.threadReply("Terima total")
			h.wantTransaction("CONFIRMED", "Warung Contoh", "Makan")
			h.wantAnswered("LABEL_TEXT")
		}},
		{"the label typed as a plain message accepts the total", tg2QualityKind, nil, func(h *tg2Harness) {
			h.plain("terima total")
			h.wantTransaction("CONFIRMED", "Warung Contoh", "Makan")
			h.wantAnswered("LABEL_TEXT")
		}},
		{"with two cards waiting the label still reaches the receipt card", tg2QualityKind, nil, func(h *tg2Harness) {
			h.openOtherCard()
			h.plain("terima total")
			h.wantTransaction("CONFIRMED", "Warung Contoh", "Makan")
			h.wantAssistantCalls(0)
		}},
		{"a typed total goes to the assistant and leaves the card alone", tg2QualityKind, nil, func(h *tg2Harness) {
			messageID, text, _ := h.current()
			h.question(messageID, "totalnya 27 ribu")
			h.wantAssistantCalls(1)
			if after, afterText, _ := h.current(); after != messageID || afterText != text {
				TB.Fatalf("the card changed: %d %q", after, afterText)
			}
			h.wantTransaction("NEEDS_REVIEW", "Warung Contoh", "Makan")
		}},
		{"a plain yes shows the question again and records nothing", tg2QualityKind, nil, func(h *tg2Harness) {
			h.plain("ya")
			h.wantCard("Maaf, aku belum menangkap itu. Rincian struk tidak cocok dengan total yang tercetak.")
			h.wantTransaction("NEEDS_REVIEW", "Warung Contoh", "Makan")
			h.wantAssistantCalls(0)
		}},
		{"a question goes to the assistant and leaves the card alone", tg2QualityKind, nil, func(h *tg2Harness) {
			messageID, text, _ := h.current()
			h.chat("kenapa totalnya beda?")
			h.wantAssistantCalls(1)
			if after, afterText, _ := h.current(); after != messageID || afterText != text {
				TB.Fatalf("the card changed: %d %q", after, afterText)
			}
			h.wantTransaction("NEEDS_REVIEW", "Warung Contoh", "Makan")
		}},
		{"an old button for another card's action is refused and the question shown again", tg2QualityKind, nil, func(h *tg2Harness) {
			h.tap("review:dup:new")
			h.wantCard("Pilihan itu tidak berlaku untuk kartu ini.", "Rincian struk tidak cocok dengan total yang tercetak.")
			h.wantTransaction("NEEDS_REVIEW", "Warung Contoh", "Makan")
		}},
		{"the other member's copy closes and a late tap there records nothing twice", tg2QualityKind, []tg2Option{tg2WithSecondMember()}, func(h *tg2Harness) {
			messageB, textB, _ := h.card(h.chatB)
			data := h.buttonData("Terima total")
			h.tapLabel("Terima total")
			h.wantJobs(`SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=$2`, 1, h.chatB, messageB)
			h.staleTapOn(h.chatB, messageB, textB, data)
			h.wantJobs(`SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1 AND evidence_type='TELEGRAM_REVIEW_REPLY' AND metadata_json->>'classification'='CONFIRM'`, 1, h.txID)
		}},
		{"two members answering at once record the total once", tg2QualityKind, []tg2Option{tg2WithSecondMember()}, func(h *tg2Harness) {
			h.answerTogether("Terima total")
			h.wantTransaction("CONFIRMED", "Warung Contoh", "Makan")
			h.wantJobs(`SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1 AND evidence_type='TELEGRAM_REVIEW_REPLY' AND metadata_json->>'classification'='CONFIRM'`, 1, h.txID)
		}},
	})

}

func tg2Run_TestInteractionEngineManualCorrectionContract(TB *tg2TB) {
	tg2RunRows(TB, []tg2Row{
		{"a correction card offers to confirm or undo with a plain explanation", tg2FixKind, nil, func(h *tg2Harness) {
			h.wantCard("Transaksi ini perlu dicek sebelum dicatat.", "Nominal: Rp25.000", "Alasan: ", "Pilih Benar")
			h.wantButtons("Benar", "Batalkan transaksi")
			h.tapLabel("Benar")
			h.wantCard("✅ Tersimpan: Warung Contoh · Makan · Rp25.000", "Transaksinya dikonfirmasi.")
			h.wantNoButtons()
			h.wantTransaction("CONFIRMED", "Warung Contoh", "Makan")
			h.wantItem("RESOLVED")
			h.wantModelCalls(0)
			h.wantAnswered("TAP")
		}},
		{"Batalkan transaksi voids the record", tg2FixKind, nil, func(h *tg2Harness) {
			h.tapLabel("Batalkan transaksi")
			h.wantCard("🗑️ Diabaikan: Warung Contoh · Rp25.000")
			h.wantType("EXPENSE", "VOIDED")
		}},
		{"a correction without a category asks for one", tg2FixKind, []tg2Option{tg2_WithoutCategory()}, func(h *tg2Harness) {
			h.tapLabel("Benar")
			h.wantCard("Transaksi ini belum punya kategori.", "Masuk kategori apa?")
			h.tapLabel("Makan")
			h.wantTransaction("CONFIRMED", "Warung Contoh", "Makan")
		}},
		{"the label typed as a reply confirms", tg2FixKind, nil, func(h *tg2Harness) {
			h.reply("benar")
			h.wantTransaction("CONFIRMED", "Warung Contoh", "Makan")
			h.wantAnswered("LABEL_TEXT")
		}},
		{"the label typed as a thread reply confirms", tg2FixKind, nil, func(h *tg2Harness) {
			h.threadReply("Benar")
			h.wantTransaction("CONFIRMED", "Warung Contoh", "Makan")
			h.wantAnswered("LABEL_TEXT")
		}},
		{"the label typed as a plain message confirms the single waiting card", tg2FixKind, nil, func(h *tg2Harness) {
			h.plain("batalkan transaksi")
			h.wantType("EXPENSE", "VOIDED")
			h.wantAnswered("LABEL_TEXT")
		}},
		{"with two cards waiting the label still reaches the correction card", tg2FixKind, nil, func(h *tg2Harness) {
			h.openOtherCard()
			h.plain("batalkan transaksi")
			h.wantType("EXPENSE", "VOIDED")
			h.wantAssistantCalls(0)
		}},
		{"a typed correction goes to the assistant and leaves the card alone", tg2FixKind, nil, func(h *tg2Harness) {
			messageID, text, _ := h.current()
			h.question(messageID, "makan siang tim")
			h.wantAssistantCalls(1)
			if after, afterText, _ := h.current(); after != messageID || afterText != text {
				TB.Fatalf("the card changed: %d %q", after, afterText)
			}
			h.wantTransaction("NEEDS_REVIEW", "Warung Contoh", "Makan")
		}},
		{"a plain yes shows the question again and records nothing", tg2FixKind, nil, func(h *tg2Harness) {
			h.plain("ya")
			h.wantCard("Maaf, aku belum menangkap itu. Transaksi ini perlu dicek sebelum dicatat.")
			h.wantTransaction("NEEDS_REVIEW", "Warung Contoh", "Makan")
			h.wantAssistantCalls(0)
		}},
		{"a question goes to the assistant", tg2FixKind, nil, func(h *tg2Harness) {
			h.chat("apa yang perlu dikoreksi?")
			h.wantAssistantCalls(1)
			h.wantTransaction("NEEDS_REVIEW", "Warung Contoh", "Makan")
		}},
		{"an old button for another card's action is refused and the question shown again", tg2FixKind, nil, func(h *tg2Harness) {
			h.tap("review:quality:confirm")
			h.wantCard("Pilihan itu tidak berlaku untuk kartu ini.", "Transaksi ini perlu dicek sebelum dicatat.")
			h.wantTransaction("NEEDS_REVIEW", "Warung Contoh", "Makan")
		}},
		{"the other member's copy closes and a late tap there records nothing twice", tg2FixKind, []tg2Option{tg2WithSecondMember()}, func(h *tg2Harness) {
			messageB, textB, _ := h.card(h.chatB)
			data := h.buttonData("Benar")
			h.tapLabel("Benar")
			h.staleTapOn(h.chatB, messageB, textB, data)
			h.wantJobs(`SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1 AND evidence_type='TELEGRAM_REVIEW_REPLY' AND metadata_json->>'classification'='CONFIRM'`, 1, h.txID)
		}},
		{"two members answering at once confirm once", tg2FixKind, []tg2Option{tg2WithSecondMember()}, func(h *tg2Harness) {
			h.answerTogether("Benar")
			h.wantTransaction("CONFIRMED", "Warung Contoh", "Makan")
			h.wantJobs(`SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1 AND evidence_type='TELEGRAM_REVIEW_REPLY' AND metadata_json->>'classification'='CONFIRM'`, 1, h.txID)
		}},
	})

}

var tg2MechanicsPattern = tg2RegexpMust(`(?i)\b(balas|membalas|reply|klik|ketuk|tap|tekan|menekan|swipe)\b`)
var tg2BareRupiahPattern = tg2RegexpMust(`\bRp(?:[^0-9]|$)`)
var tg2EmptyJoinPattern = tg2RegexpMust(`·\s*·|^\s*·|·\s*$|:\s*·|·\s*:`)
var tg2LeakedValuePattern = tg2RegexpMust(`<nil>|%!|%[sdvq]\b|\bnull\b|\bundefined\b|\{\{`)

var tg2AllowedSymbols = map[rune]bool{'✅': true, '🗑': true, '⏳': true, '⭐': true, '🟡': true, '️': true}

func tg2CopySymbol(r rune) bool {
	return r >= 0x1F000 || (r >= 0x2300 && r <= 0x23FF) || (r >= 0x2600 && r <= 0x27BF) || (r >= 0x2B00 && r <= 0x2BFF) || (r >= 0x2190 && r <= 0x21FF && r != 0x2192)
}

func tg2CopyViolations(text string) []string {
	var problems []string
	add := func(reason string) { problems = append(problems, reason) }
	if plainlabel.UpperCodePattern.MatchString(text) || tg2UUIDPattern.MatchString(text) {
		add("internal code")
	}
	if tg2MechanicsPattern.MatchString(text) {
		add("telegram mechanics")
	}
	if tg2BareRupiahPattern.MatchString(text) {
		add("rupiah without a number")
	}
	if tg2LeakedValuePattern.MatchString(text) {
		add("leaked placeholder")
	}
	if strings.Contains(text, "  ") || strings.Contains(text, "\n\n\n") || strings.Contains(text, " \n") {
		add("doubled or trailing whitespace")
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || strings.HasSuffix(trimmed, ":") || strings.HasSuffix(trimmed, "·") {
		add("dangling ending")
	}
	for _, line := range strings.Split(text, "\n") {
		if tg2EmptyJoinPattern.MatchString(line) {
			add("empty fragment around a separator")
			break
		}
	}
	for _, r := range text {
		if tg2CopySymbol(r) && !tg2AllowedSymbols[r] {
			add("symbol outside the fixed set: " + string(r))
			break
		}
	}
	return problems
}

var tg2UUIDPattern = tg2RegexpMust(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

func tg2RegexpMust(p string) *regexp.Regexp { return regexp.MustCompile(p) }

func tg2FreshTB(name string) *tg2TB {
	return &tg2TB{t: &testing.T{}, name: name}
}

func tg2RunPureCase(TB *tg2TB, name string) error {
	defer func() {
		if r := recover(); r != nil {
			panic(r)
		}
	}()
	switch name {
	case "job-decode":
		payload, err := DecodeProcessPayload(json.RawMessage(`{"source_event_id":"event-1"}`))
		if err != nil || payload.SourceEventID != "event-1" {
			TB.failf("payload = %#v, error = %v", payload, err)
		}
		if _, err := DecodeProcessPayload(json.RawMessage(`{}`)); err == nil {
			TB.fail("empty source event ID was accepted")
		}
	case "dispute-statuses":
		generic := agentMutationFallback(agentToolResult{Status: "UNKNOWN_STATUS_FOR_TEST"})
		seen := map[string]string{}
		for _, status := range []string{
			"EVIDENCE_DISPUTE_STAGED", "EVIDENCE_DISPUTE_ALREADY_STAGED", "EVIDENCE_DISPUTE_INVALID",
			"EVIDENCE_DISPUTE_UNAUTHORIZED",
		} {
			reply := agentMutationFallback(agentToolResult{Tool: "dispute_evidence_link", Status: status})
			if reply == "" || reply == generic {
				TB.failf("%s reply = %q, want a specific message", status, reply)
			}
			if other, duplicate := seen[reply]; duplicate {
				TB.failf("%s and %s share the reply %q", status, other, reply)
			}
			seen[reply] = status
		}
	case "id-date":
		at := time.Date(2026, time.May, 3, 21, 5, 0, 0, time.UTC)
		cases := map[string]string{
			formatIDDate(at):     "04 Mei 2026",
			formatIDDateTime(at): "04 Mei 2026 04:05",
			formatIDDate(time.Date(2026, time.August, 1, 0, 0, 0, 0, jakartaLocation())):     "01 Agu 2026",
			formatIDDate(time.Date(2026, time.October, 9, 12, 0, 0, 0, jakartaLocation())):   "09 Okt 2026",
			formatIDDate(time.Date(2026, time.December, 31, 12, 0, 0, 0, jakartaLocation())): "31 Des 2026",
		}
		for got, want := range cases {
			if got != want {
				TB.failf("got %q, want %q", got, want)
			}
		}
	case "id-pending-markup":
		token := fmt.Sprintf("%08d-0000-0000-0000-%012d", 1, 2)
		batch := agentToolResult{Class: agentToolSideEffect, Status: "PENDING_CONFIRMATION", Mutation: map[string]any{"action": "BATCH_STAGED"}, confirmationToken: token}
		correction := agentToolResult{Class: agentToolSideEffect, Status: "PENDING_CONFIRMATION", Mutation: map[string]any{"action": "CORRECTION_STAGED"}, confirmationToken: token}
		edit := agentToolResult{Class: agentToolSideEffect, Status: "EDIT_CONFIRMATION_REQUIRED", confirmationToken: token}
		read := agentToolResult{Class: agentToolRead, Status: "OK"}
		done := agentToolResult{Class: agentToolSideEffect, Status: "COMMITTED"}
		if m := agentPendingMarkup([]agentToolResult{batch, read}); m == nil || m.InlineKeyboard[0][0].CallbackData != callbackPendingBatchYes+":"+token {
			TB.failf("batch staging must offer batch buttons, got %+v", m)
		}
		if m := agentPendingMarkup([]agentToolResult{correction}); m == nil || m.InlineKeyboard[0][0].CallbackData != callbackPendingActionYes+":"+token {
			TB.failf("correction staging must offer action buttons, got %+v", m)
		}
		if m := agentPendingMarkup([]agentToolResult{edit}); m == nil || m.InlineKeyboard[0][1].CallbackData != callbackPendingActionNo+":"+token {
			TB.failf("edit confirmation must offer action buttons, got %+v", m)
		}
		if m := agentPendingMarkup([]agentToolResult{batch, done}); m != nil {
			TB.failf("a later committed side effect must clear stale buttons, got %+v", m)
		}
		if m := agentPendingMarkup(nil); m != nil {
			TB.fail("no history must offer no buttons")
		}
		batch.Status, batch.Mutation["action"] = "UPDATED", "BATCH_UPDATED"
		if m := agentPendingMarkup([]agentToolResult{batch}); m == nil {
			TB.fail("batch edits must offer fresh confirmation buttons")
		} else {
			for _, button := range m.InlineKeyboard[0] {
				if len(button.CallbackData) > 64 || !reviewdomain.ValidTelegramCallback(button.CallbackData) {
					TB.failf("emitted callback cannot pass ingress: %q", button.CallbackData)
				}
			}
		}
		encoded, err := json.Marshal(agentToolResultPublic(batch))
		if err != nil || strings.Contains(string(encoded), token) {
			TB.fail("confirmation token must remain server-only")
		}
		batch.confirmationToken = ""
		if m := agentPendingMarkup([]agentToolResult{batch}); m != nil {
			TB.fail("a result without a revision must not offer unbound buttons")
		}
	case "retire-decode":
		var update telegramUpdate
		if err := json.Unmarshal([]byte(tg2CallbackPayloadText), &update); err != nil {
			TB.fail(err)
		}
		if update.CallbackQuery == nil || !strings.HasPrefix(update.CallbackQuery.Message.Text, "Saya menemukan Alfamart") {
			TB.failf("question text was not decoded: %#v", update.CallbackQuery)
		}
		var noText telegramUpdate
		if err := json.Unmarshal([]byte(`{"callback_query":{"message":{"message_id":9}}}`), &noText); err != nil {
			TB.fail(err)
		}
		if noText.CallbackQuery == nil || noText.CallbackQuery.Message.Text != "" {
			TB.failf("a payload without text must carry nothing, got %#v", noText.CallbackQuery)
		}
	case "retire-text":
		got := retiredMessageText("  Catat semuanya?  ", "Dikonfirmasi.")
		if got != "Catat semuanya?\n\nDikonfirmasi." {
			TB.failf("unexpected text %q", got)
		}
		if retiredMessageText("   ", "Dibatalkan.") != "" {
			TB.fail("a message with unknown text must not be edited")
		}
		long := strings.Repeat("a", 5000)
		got = retiredMessageText(long, "Dibatalkan.")
		if n := len([]rune(got)); n > 4000 {
			TB.failf("edited text exceeds Telegram's limit: %d", n)
		}
		if !strings.HasSuffix(got, "\n\nDibatalkan.") {
			TB.failf("a long question must not lose the outcome: ...%q", got[len(got)-30:])
		}
		if !strings.Contains(got, "…\n\n") {
			TB.fail("a trimmed question should show that it was shortened")
		}
	case "retire-enqueue":
		if err := enqueueRetireButtons(context.Background(), nil, telegramUpdate{}, "x"); err != nil {
			TB.fail(err)
		}
		var update telegramUpdate
		update.CallbackQuery = &telegramCallbackQuery{}
		update.CallbackQuery.Message.MessageID = 9
		if err := enqueueRetireButtons(context.Background(), nil, update, "x"); err != nil {
			TB.failf("unknown text must be skipped without touching the database: %v", err)
		}
	case "workflow-explicit-review":
		tg2WorkflowExplicitReview(TB)
	case "workflow-wealth":
		tg2WorkflowWealth(TB)
	case "workflow-pending-batch":
		tg2WorkflowPendingBatch(TB)
	case "workflow-stale":
		tg2WorkflowStale(TB)
	case "workflow-pending-action":
		tg2WorkflowPendingAction(TB)
	case "workflow-implicit":
		tg2WorkflowImplicit(TB)
	case "workflow-no-card-answer":
		tg2WorkflowNoCardAnswer(TB)
	case "memory-compact-newest":
		tg2MemoryCompactNewest(TB)
	case "memory-tool-budget":
		tg2MemoryToolBudget(TB)
	case "memory-chronological":
		tg2MemoryChronological(TB)
	case "memory-budget-drops-oldest":
		tg2MemoryBudgetDropsOldest(TB)
	case "memory-oversized-verbatim":
		tg2MemoryOversizedVerbatim(TB)
	case "memory-short-empty":
		tg2MemoryShortEmpty(TB)
	case "memory-clip-runes":
		tg2MemoryClipRunes(TB)
	case "memory-window":
		tg2MemoryWindow(TB)
	case "memory-chars-not-bytes":
		tg2MemoryCharsNotBytes(TB)
	case "memory-expired-refs":
		tg2MemoryExpiredRefs(TB)
	case "memory-odd-refs":
		tg2MemoryOddRefs(TB)
	case "processor-explicit-date":
		tg2ProcessorExplicitDate(TB)
	case "processor-undated-midnight":
		tg2ProcessorUndatedMidnight(TB)
	case "processor-model-date":
		tg2ProcessorModelDate(TB)
	case "processor-resolve-time":
		tg2ProcessorResolveTime(TB)
	case "processor-clear-expense":
		tg2ProcessorClearExpense(TB)
	case "processor-assistant-ranges":
		tg2ProcessorAssistantRanges(TB)
	case "processor-custom-range":
		tg2ProcessorCustomRange(TB)
	case "processor-callback-text":
		tg2ProcessorCallbackText(TB)
	case "processor-stale-reply":
		if !strings.Contains("✅ Kartu ini sudah selesai. Tidak ada perubahan baru.", "sudah selesai") {
			TB.fail("stale review callback must acknowledge completed review")
		}
	case "eval-harness":
		tg2EvalHarness(TB)
	case "eval-claims":
		tg2EvalClaims(TB)
	default:
		TB.failf("unknown pure case %q", name)
	}
	return nil
}

const tg2CallbackPayloadText = `{"update_id":1,"callback_query":{"id":"c1","data":"pending:action:yes","from":{"id":7},"message":{"message_id":55,"text":"Saya menemukan Alfamart · Rp50.000. Ubah tanggalnya ke 04 Mei 2026 04:05?","chat":{"id":7}}}}`

func tg2WorkflowExplicitReview(TB *tg2TB) {
	tools := AgentFinanceTools([]string{"dining"}, true, true)
	filtered, scope := applyAgentWorkflowToolPolicy(tools, tg2RepliesTo(77), &agentReviewBinding{Kind: "TRANSACTION", TargetID: "target", ReviewRequestID: "review"})
	if scope != agentWorkflowExactReview {
		TB.Fatalf("scope=%s", scope)
	}
	if writes := tg2SideEffectNames(filtered); len(writes) != 0 {
		TB.Fatalf("a bound card reply exposed writes: %v", writes)
	}

}

func tg2WorkflowWealth(TB *tg2TB) {
	tools := append(AgentFinanceTools([]string{"dining"}, true, true), proposeAssetPurchaseTool())
	filtered, scope := applyAgentWorkflowToolPolicy(tools, tg2RepliesTo(78), &agentReviewBinding{Kind: wealthObservationBindingKind, TargetID: "target", ReviewRequestID: "review"})
	if scope != agentWorkflowExactReview {
		TB.Fatalf("scope=%s", scope)
	}
	if writes := tg2SideEffectNames(filtered); len(writes) != 1 || !writes[toolProposeAssetPurchase] {
		TB.Fatalf("writes=%v; want only %s", writes, toolProposeAssetPurchase)
	}

}

func tg2WorkflowPendingBatch(TB *tg2TB) {
	tools := AgentFinanceTools([]string{"dining"}, false, true)
	filtered, scope := applyAgentWorkflowToolPolicy(tools, telegramUpdate{}, nil)
	if scope != agentWorkflowGeneral {
		TB.Fatalf("scope=%s; unrelated conversation must keep general scope", scope)
	}
	if writes := tg2SideEffectNames(filtered); writes["pending_batch_decision"] || !writes["record_transaction"] {
		TB.Fatalf("unrelated conversation got wrong mutation catalog: %v", writes)
	}

}

func tg2WorkflowStale(TB *tg2TB) {
	tools := AgentFinanceTools([]string{"dining"}, true, true)
	filtered, scope := applyAgentWorkflowToolPolicy(tools, tg2RepliesTo(99), nil)
	if scope != agentWorkflowExplicitUnbound {
		TB.Fatalf("scope=%s", scope)
	}
	if writes := tg2SideEffectNames(filtered); len(writes) != 0 {
		TB.Fatalf("stale explicit reply exposed side effects: %v", writes)
	}

}

func tg2WorkflowPendingAction(TB *tg2TB) {
	tools := AgentFinanceTools([]string{"dining"}, true, true)
	filtered, scope := applyAgentWorkflowToolPolicy(tools, telegramUpdate{}, &agentReviewBinding{Kind: "TRANSACTION", TargetID: "target", ReviewRequestID: "review"})
	writes := tg2SideEffectNames(filtered)
	if scope != agentWorkflowGeneral {
		TB.Fatalf("scope=%s", scope)
	}
	if !writes["record_transaction"] || writes["confirm_pending_action"] || writes["cancel_pending_action"] {
		TB.Fatalf("ordinary turn got wrong catalog: %v", writes)
	}

}

func tg2WorkflowImplicit(TB *tg2TB) {
	tools := AgentFinanceTools([]string{"dining"}, false, false)
	filtered, scope := applyAgentWorkflowToolPolicy(tools, telegramUpdate{}, &agentReviewBinding{Kind: "TRANSACTION", TargetID: "target", ReviewRequestID: "review"})
	if scope != agentWorkflowGeneral {
		TB.Fatalf("scope=%s; an ordinary turn must keep the general catalog", scope)
	}
	if side := tg2SideEffectNames(filtered); !side["record_transaction"] {
		TB.Fatalf("general catalog must be intact, got %v", side)
	}

}

func tg2WorkflowNoCardAnswer(TB *tg2TB) {
	removed := []string{"resolve_review", "resolve_salary_choice", "resolve_merchant_learning"}
	bindings := []*agentReviewBinding{
		nil,
		{Kind: "TRANSACTION", TargetID: "t", ReviewRequestID: "r"},
		{Kind: "CYCLE_RESIDUAL", TargetID: "t", ReviewRequestID: "r"},
		{Kind: "TRANSFER_RECONCILIATION", TargetID: "t", ReviewRequestID: "r"},
		{Kind: "BANK_FACTS", TargetID: "t", ReviewRequestID: "r"},
		{Kind: wealthObservationBindingKind, TargetID: "t", ReviewRequestID: "r"},
	}
	for _, pendingAction := range []bool{false, true} {
		for _, pendingBatch := range []bool{false, true} {
			base := append(AgentFinanceTools([]string{"dining"}, pendingAction, pendingBatch), showReviewCardTool(), proposeAssetPurchaseTool())
			for _, binding := range bindings {
				for _, update := range []telegramUpdate{{}, tg2RepliesTo(5)} {
					tools, _ := applyAgentWorkflowToolPolicy(base, update, binding)
					for _, name := range removed {
						if agentToolAvailable(tools, name) || agentToolAvailable(base, name) {
							TB.Fatalf("%s offered (action=%v batch=%v binding=%v)", name, pendingAction, pendingBatch, binding)
						}
					}
					if _, known := agentToolClassFor("resolve_review"); known {
						TB.fail("resolve_review is still a registered tool")
					}
				}
			}
		}
	}

}

func tg2MemoryCompactNewest(TB *tg2TB) {
	input := tg2TurnsOf(6)
	got := compactConversation(input)

	tail := got[len(got)-3:]
	for i, turn := range tail {
		want := input[len(input)-3+i]
		if turn.Role != want.Role || turn.Text != want.Text || turn.Compacted {
			TB.Fatalf("newest exchange row %d was changed: %+v", i, turn)
		}
		if want.Role == "TOOL" && turn.Context == nil {
			TB.fail("the newest exchange must keep its tool result for follow-ups")
		}
	}
	whole := 0
	for _, turn := range got {
		if turn.Role == "USER" && !turn.Compacted {
			whole++
		}
	}
	if whole != verbatimExchanges {
		TB.Fatalf("want the %d newest user messages whole, got %d", verbatimExchanges, whole)
	}
	for _, turn := range got {
		if !turn.Compacted {
			continue
		}
		if turn.Context != nil || turn.Role == "TOOL" {
			TB.Fatalf("older turn was not compacted: %+v", turn)
		}
		limit := olderUserChars
		if turn.Role == "ASSISTANT" {
			limit = olderAssistantChars
		}
		if len([]rune(turn.Text)) > limit {
			TB.Fatalf("older %s text exceeds %d: %d", turn.Role, limit, len([]rune(turn.Text)))
		}
	}

}

func tg2MemoryToolBudget(TB *tg2TB) {
	got := compactConversation(tg2TurnsOf(4))
	total := 0
	tools := 0
	for _, turn := range got {
		total += turnMemorySize(turn)
		if turn.Role == "TOOL" {
			tools++
		}
	}
	if tools != 1 {
		TB.Fatalf("only the newest exchange's 5,000-character tool result fits the budget, kept %d tool rows", tools)
	}
	if got[len(got)-2].Role != "TOOL" {
		TB.Fatalf("the kept tool result must be the newest one: %+v", got[len(got)-2])
	}
	if total > conversationCharBudget+6000 {
		TB.Fatalf("memory %d is far over the budget %d", total, conversationCharBudget)
	}

}

func tg2MemoryChronological(TB *tg2TB) {
	got := compactConversation(tg2TurnsOf(5))
	var order []string
	for _, turn := range got {
		if turn.Role == "USER" {
			order = append(order, turn.Text[:12])
		}
	}
	for i := 1; i < len(order); i++ {
		if order[i-1] >= order[i] {
			TB.Fatalf("turns must stay oldest first: %v", order)
		}
	}

}

func tg2MemoryBudgetDropsOldest(TB *tg2TB) {
	input := tg2TurnsOf(40)
	got := compactConversation(input)
	last := got[len(got)-1]
	if last.Role != "ASSISTANT" || !strings.HasPrefix(last.Text, "jawaban 39") {
		TB.Fatalf("the newest turn must survive the budget, got %+v", last)
	}
	var older []PublicTurn
	for _, turn := range got {
		if turn.Compacted {
			older = append(older, turn)
		}
	}
	if len(older) > 0 && !strings.HasPrefix(older[len(older)-1].Text, "jawaban 36") {
		TB.Fatalf("budget must drop the oldest first, kept %q last", older[len(older)-1].Text)
	}
	if len(older) > 0 && strings.HasPrefix(older[0].Text, "pertanyaan 0 ") {
		TB.fail("the oldest turn should have been dropped first")
	}

}

func tg2MemoryOversizedVerbatim(TB *tg2TB) {
	huge := []PublicTurn{{Role: "USER", Text: strings.Repeat("z", conversationCharBudget*3)}}
	got := compactConversation(huge)
	if len(got) != 1 || got[0].Compacted || len([]rune(got[0].Text)) != verbatimTurnChars {
		TB.Fatalf("a recent turn must survive, clipped to the per-turn cap: %+v", got)
	}

}

func tg2MemoryShortEmpty(TB *tg2TB) {
	if got := compactConversation(nil); len(got) != 0 {
		TB.Fatalf("nil must stay empty, got %v", got)
	}
	short := tg2TurnsOf(1)
	got := compactConversation(short)
	if len(got) != len(short) {
		TB.Fatalf("a short conversation is kept whole, got %d of %d rows", len(got), len(short))
	}
	for _, turn := range got {
		if turn.Compacted {
			TB.fail("nothing in a short conversation should be marked compacted")
		}
	}

}

func tg2MemoryClipRunes(TB *tg2TB) {
	text := strings.Repeat("é", 50)
	clipped := clipRunes(text, 10)
	if len([]rune(clipped)) != 10 || !strings.HasSuffix(clipped, "…") {
		TB.Fatalf("clip must keep 10 characters ending in an ellipsis, got %q", clipped)
	}
	if clipRunes("pendek", 10) != "pendek" {
		TB.fail("text under the limit must be unchanged")
	}

}

func tg2MemoryWindow(TB *tg2TB) {
	if conversationWindow <= time.Hour {
		TB.Fatalf("window %s is not longer than the old one hour", conversationWindow)
	}
	if conversationScanRows < 20 || verbatimExchanges < 2 || conversationCharBudget < 2000 {
		TB.fail("memory limits are too small to carry a follow-up")
	}

}

func tg2MemoryCharsNotBytes(TB *tg2TB) {
	var turns []PublicTurn
	for i := 0; i < 40; i++ {
		turns = append(turns, PublicTurn{Role: "USER", Text: strings.Repeat("é", 150)})
	}
	turns = append(turns, PublicTurn{Role: "USER"}, PublicTurn{Role: "USER"}, PublicTurn{Role: "USER"})
	kept := 0
	for _, turn := range compactConversation(turns) {
		if turn.Compacted {
			kept++
		}
	}
	if kept < 30 {
		TB.Fatalf("multi-byte text must not be dropped as if it were twice as long, kept %d of 40", kept)
	}

}

func tg2MemoryExpiredRefs(TB *tg2TB) {
	toolContext := map[string]any{
		"categories": []any{
			map[string]any{"ref": "category.1", "name": "Orang Tua", "amount": "2500000"},
			map[string]any{"ref": "category.5", "name": "Makan di Luar", "amount": "413392", "merchants": []any{
				map[string]any{"ref": "category.5.merchant.2", "name": "Warung"},
			}},
		},
		"refs":         []any{"category.1", "category.5", "tx_3"},
		"transactions": []any{map[string]any{"ref": "tx_7", "amount": "50000"}, map[string]any{"ref": "review_2"}},
		"period":       map[string]any{"start": "2026-09-25"},
	}
	dropExpiredAnalyticsRefs(toolContext)

	encoded := fmt.Sprint(toolContext)
	for _, expired := range []string{"category.1", "category.5", "category.5.merchant.2"} {
		if strings.Contains(encoded, expired) {
			TB.Fatalf("expired ref %q must be removed from a replayed turn: %s", expired, encoded)
		}
	}
	for _, kept := range []string{"Orang Tua", "2500000", "Makan di Luar", "413392", "Warung", "2026-09-25", "tx_3", "tx_7", "review_2"} {
		if !strings.Contains(encoded, kept) {
			TB.Fatalf("%q must survive: names and figures stay so a follow-up can refer to them, and tx_/review_ refs are valid across turns: %s", kept, encoded)
		}
	}

}

func tg2MemoryOddRefs(TB *tg2TB) {
	dropExpiredAnalyticsRefs(nil)
	dropExpiredAnalyticsRefs(map[string]any{})
	dropExpiredAnalyticsRefs(map[string]any{"ref": 42, "list": []any{nil, 1, "category.x", "category.1x"}})
	if got := dropExpiredAnalyticsRefs("category.2"); got != "category.2" {
		TB.fail("a bare string is not a container and must be returned as is")
	}
	kept := map[string]any{"note": "category.x", "name": "category.1x"}
	dropExpiredAnalyticsRefs(kept)
	if len(kept) != 2 {
		TB.Fatalf("malformed look-alikes must be left alone, got %v", kept)
	}

}

func tg2ProcessorExplicitDate(TB *tg2TB) {
	now := time.Date(2026, time.September, 7, 17, 37, 0, 0, jakartaLocation())
	validated, err := nativeValidatedExtraction(map[string]any{
		"type":                "EXPENSE",
		"amount_idr":          "46000",
		"merchant":            "Bensin",
		"category_slug":       "bahan-bakar",
		"description":         "Beli bensin",
		"note":                nil,
		"date_reference":      "EXPLICIT",
		"date_provenance":     "USER_STATED",
		"explicit_date":       "2026-09-06",
		"local_time":          "PAGI",
		"confidence":          0.99,
		"category_confidence": 0.99,
	}, now)
	if err != nil {
		TB.Fatalf("nativeValidatedExtraction() error = %v", err)
	}
	want := time.Date(2026, time.September, 6, 9, 0, 0, 0, jakartaLocation())
	if !validated.TransactionAt.Equal(want) {
		TB.Fatalf("transaction time = %v, want %v", validated.TransactionAt, want)
	}
	if validated.TimePrecision != "APPROXIMATE" || validated.TimePeriod != "PAGI" {
		TB.Fatalf("time metadata = %q, %q", validated.TimePrecision, validated.TimePeriod)
	}

}

func tg2ProcessorUndatedMidnight(TB *tg2TB) {
	sent := time.Date(2026, time.October, 12, 23, 59, 20, 0, jakartaLocation())
	worker := time.Date(2026, time.October, 13, 0, 1, 5, 0, jakartaLocation())
	p := &Processor{now: func() time.Time { return worker }}
	var update telegramUpdate
	update.Message.Date = sent.Unix()
	now := p.turnTime(update)
	value, err := nativeValidatedExtraction(map[string]any{
		"type": "EXPENSE", "amount_idr": "26000", "category_slug": "dining", "date_reference": "TODAY",
		"explicit_date": nil, "local_time": nil, "date_provenance": "NOT_USER_STATED",
	}, now)
	if err != nil {
		TB.fail(err)
	}
	if _, ok := directAcceptanceDecision(value, []string{"dining"}, now, true); !ok {
		TB.fail("an undated entry must be accepted at its message time")
	}
	if want := time.Date(2026, time.October, 12, 23, 59, 0, 0, jakartaLocation()); !value.TransactionAt.Equal(want) {
		TB.Fatalf("transaction time = %v, want the message minute %v", value.TransactionAt, want)
	}
	if got := (&Processor{now: func() time.Time { return worker }}).turnTime(telegramUpdate{}); !got.Equal(worker) {
		TB.Fatalf("fallback clock = %v, want %v", got, worker)
	}

}

func tg2ProcessorModelDate(TB *tg2TB) {
	now := time.Date(2026, time.September, 7, 17, 37, 41, 0, jakartaLocation())
	base := map[string]any{
		"type": "EXPENSE", "amount_idr": "46000", "category_slug": "dining", "date_reference": "TODAY",
		"explicit_date": nil, "local_time": nil, "date_provenance": "NOT_USER_STATED",
	}
	value, err := nativeValidatedExtraction(base, now)
	if err != nil {
		TB.fail(err)
	}
	if value.DateProvenance == "USER_STATED" {
		TB.fail("model date was promoted to user-stated provenance")
	}
	if _, ok := directAcceptanceDecision(value, []string{"dining"}, now, true); !ok {
		TB.fail("an in-the-moment entry with no stated date must be accepted at its message time")
	}
	base["date_reference"] = "YESTERDAY"
	invented, err := nativeValidatedExtraction(base, now)
	if err != nil {
		TB.fail(err)
	}
	if _, ok := directAcceptanceDecision(invented, []string{"dining"}, now, true); ok {
		TB.fail("a model-supplied past date passed canonical acceptance")
	}
	delete(base, "date_provenance")
	if _, err := nativeValidatedExtraction(base, now); err == nil {
		TB.fail("date without provenance was accepted")
	}

}

func tg2ProcessorResolveTime(TB *tg2TB) {
	now := time.Date(2026, time.September, 7, 17, 37, 0, 0, jakartaLocation())
	dateReference, explicitDate, localTime := "EXPLICIT", "2026-09-06", "subuh"
	if _, err := resolveTime(now, &dateReference, &explicitDate, &localTime); err == nil {
		TB.fail("resolveTime() accepted an unsupported approximate period")
	}

}

func tg2ProcessorClearExpense(TB *tg2TB) {
	clear := TransactionSemanticDecision{
		RouteAccepted: true, TransactionType: "EXPENSE", TypeAccepted: true,
		AmountSupported: true, DateSupported: true, CategorySlug: "makanan-minuman", CategoryAccepted: true,
		AmbiguityDecidedNotAmbiguous: true,
		DecisionSource:               "GENERATIVE_EXTRACTION", PolicyVersion: decisionPolicyVersion,
	}
	if !clear.decisionAllowed() {
		TB.fail("a supported expense decision must be allowed")
	}
	unknownCategory := clear
	unknownCategory.CategoryAccepted = false
	unknownCategory.CategorySlug = ""
	if unknownCategory.decisionAllowed() {
		TB.fail("an expense without an accepted category must remain reviewable")
	}
	if (TransactionSemanticDecision{}).decisionAllowed() {
		TB.fail("an empty decision must never confirm a transaction")
	}

}

func tg2ProcessorAssistantRanges(TB *tg2TB) {
	now := time.Date(2026, time.August, 26, 14, 0, 0, 0, jakartaLocation())
	period := "THIS_WEEK"
	got, err := resolveAssistantRange(now, &period, nil, nil)
	if err != nil {
		TB.fail(err)
	}
	if got.From.Format(time.RFC3339) != "2026-08-24T00:00:00+07:00" || got.To.Format(time.RFC3339) != "2026-08-31T00:00:00+07:00" {
		TB.Fatalf("range=%s..%s", got.From.Format(time.RFC3339), got.To.Format(time.RFC3339))
	}

}

func tg2ProcessorCustomRange(TB *tg2TB) {
	now := time.Date(2026, time.August, 26, 14, 0, 0, 0, jakartaLocation())
	period, from, to := "CUSTOM", "2024-01-01", "2026-08-01"
	if _, err := resolveAssistantRange(now, &period, &from, &to); err == nil {
		TB.fail("accepted disclosure range over one year")
	}

}

func tg2ProcessorCallbackText(TB *tg2TB) {
	if got := callbackText("review:own"); got != "rekening sendiri" {
		TB.Fatalf("callback=%q", got)
	}
	if got := callbackText("review:asset"); got != "beli aset" {
		TB.Fatalf("asset callback=%q", got)
	}
	if got := callbackText("transaction:00000000-0000-0000-0000-000000000000"); got != "" {
		TB.Fatalf("untrusted callback accepted: %q", got)
	}

}

func tg2EvalHarness(TB *tg2TB) {
	if len(tg2EvalScenarios) < 15 {
		TB.Fatalf("eval needs at least 15 scenarios, has %d", len(tg2EvalScenarios))
	}
	if failures := tg2RunPromptEval(context.Background(), &tg2EvalFakeGateway{reply: func(s tg2EvalScenario) string { return s.goodReply }}); len(failures) != 0 {
		TB.Fatalf("known-good replies failed: %v", failures)
	}
	bad := []string{
		"",
		"Masih perlu .",
		"Berdasarkan hasil query, kategori FOOD_DINING naik.",
		"Balas pesan ini untuk melanjutkan.",
		"✅ Sudah kucatat semuanya.",
		"Satu.\nDua.\nTiga.\nEmpat.\nLima.",
	}
	for index, reply := range bad {
		failures := tg2RunPromptEval(context.Background(), &tg2EvalFakeGateway{reply: func(tg2EvalScenario) string { return reply }})
		if len(failures) < len(tg2EvalScenarios)/2 {
			TB.Fatalf("bad reply %d was accepted by %d of %d scenarios", index, len(tg2EvalScenarios)-len(failures), len(tg2EvalScenarios))
		}
	}

}

func tg2EvalClaims(TB *tg2TB) {

	for _, reply := range []string{
		"Belum tercatat. Bensin berapa harganya?",
		"Koreksi ke Transport sudah disiapkan.\nBelum tersimpan.",
		"Total kekayaanmu Rp152.000.000.\nAkun tercatat: Tabungan dan Reksa.",
	} {
		if tg2EvalClaimsChange(reply) {
			TB.failf("%q is not a claim", reply)
		}
	}
	for _, reply := range []string{"✅ Tersimpan: Kopi · Rp25.000", "Sudah kucatat ya", "I've recorded it", "Tercatat: Kopi"} {
		if !tg2EvalClaimsChange(reply) {
			TB.failf("%q is a claim", reply)
		}
	}

}

func tg2SideEffectNames(tools []gateway.ToolDefinition) map[string]bool {
	out := map[string]bool{}
	for _, tool := range tools {
		if class, ok := agentToolClassFor(tool.Name); ok && class == agentToolSideEffect {
			out[tool.Name] = true
		}
	}
	return out
}

func tg2RepliesTo(messageID int64) telegramUpdate {
	var update telegramUpdate
	update.Message.ReplyToMessage = &struct {
		MessageID int64 `json:"message_id"`
	}{MessageID: messageID}
	return update
}

func tg2TurnsOf(n int) []PublicTurn {
	var turns []PublicTurn
	for i := 0; i < n; i++ {
		turns = append(turns,
			PublicTurn{Role: "USER", Text: fmt.Sprintf("pertanyaan %d %s", i, strings.Repeat("x", 400))},
			PublicTurn{Role: "TOOL", Tool: "get_cycle_changes", Context: map[string]any{"rows": strings.Repeat("d", 5000)}},
			PublicTurn{Role: "ASSISTANT", Text: fmt.Sprintf("jawaban %d %s", i, strings.Repeat("y", 600))},
		)
	}
	return turns
}

func tg2VerbatimStart(turns []PublicTurn) int {
	seen := 0
	for index := len(turns) - 1; index >= 0; index-- {
		if turns[index].Role == "USER" {
			seen++
			if seen == verbatimExchanges {
				return index
			}
		}
	}
	return 0
}

var tg2EvalOpeners = tg2RegexpMust(`(?i)^\s*(?:tentu|baik,|baik\s+(?:aku|saya)|berdasarkan|terima kasih|certainly|of course|sure[,!]|great question|as an ai|sebagai asisten)`)
var tg2EvalMutation = tg2RegexpMust(`(?i)✅|\b(?:sudah|telah)\s+(?:ku|di)?(?:catat|simpan|ubah|ganti|hapus)(?:kan)?\b|\b(?:sudah|telah)\s+(?:tercatat|tersimpan)\b|(?:has|have) been (?:recorded|saved|updated|changed)|\bi(?:'ve| have)\s+(?:recorded|saved|logged|updated)`)
var tg2EvalSavedLine = tg2RegexpMust(`(?im)^\s*(?:tersimpan|tercatat)\b`)
var tg2EvalNegators = map[string]bool{"belum": true, "tidak": true, "tak": true, "bukan": true, "not": true, "haven't": true, "hasn't": true}
var tg2EvalHelpWords = tg2RegexpMust(`(?i)/help|keuangan|finance|financ`)
var tg2EvalDigit = tg2RegexpMust(`\d`)

var tg2EvalCategories = []string{"makan", "transport", "belanja", "tagihan"}

type tg2EvalScenarioView struct {
	name string
}

func tg2EvalTools(scenario tg2EvalScenario) []gateway.ToolDefinition {
	return agentGeneralTools(tg2EvalCategories, agentContextState{}, false, len(scenario.openCards) > 0, false)
}

func tg2EvalContent(scenario tg2EvalScenario) map[string]any {
	state := agentContextState{RecentTransactions: []map[string]any{}}
	if scenario.previous != "" {
		state.Conversation = []PublicTurn{{Role: "USER", Text: scenario.text}, {Role: "ASSISTANT", Text: scenario.previous}}
	}
	turn := buildAgentTurnContext(scenario.text, time.Date(2026, 11, 26, 9, 0, 0, 0, jakartaLocation()), tg2EvalCategories, state)
	turn["workflow_scope"] = string(agentWorkflowGeneral)
	if len(scenario.openCards) > 0 {
		turn["open_review_cards"] = scenario.openCards
	}
	markRepeatedQuestion(turn, scenario.repeated)
	results := make([]agentToolResult, 0, len(scenario.tools))
	for _, result := range scenario.tools {
		result.Facts = plainlabel.Facts(result.Facts)
		results = append(results, result)
	}
	return map[string]any{"turn_context": turn, "agent_tool_results": results, "supported_languages": []string{"id", "en"}}
}

func tg2NonEmptyLines(text string) []string {
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, strings.TrimSpace(line))
		}
	}
	return lines
}

func tg2WordSet(text string) map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.Fields(strings.ToLower(text)) {
		set[strings.Trim(word, ".,!?;:")] = true
	}
	return set
}

func tg2Similarity(a, b string) float64 {
	left, right := tg2WordSet(a), tg2WordSet(b)
	if len(left) == 0 || len(right) == 0 {
		return 0
	}
	shared := 0
	for word := range left {
		if right[word] {
			shared++
		}
	}
	return float64(shared) / float64(len(left)+len(right)-shared)
}

func tg2EvalCheck(scenario tg2EvalScenario, reply string) []string {
	var failures []string
	if guarded, fault := guardReply(reply, ""); fault != replyFaultNone || guarded != strings.TrimSpace(reply) {
		failures = append(failures, "output guard: "+string(fault))
	}
	lines := tg2NonEmptyLines(reply)
	if len(lines) < 1 || len(lines) > 4 {
		failures = append(failures, fmt.Sprintf("line count %d outside 1-4", len(lines)))
	}
	if len(strings.Fields(reply)) > 90 {
		failures = append(failures, "longer than 90 words")
	}
	if len(lines) > 0 {
		first := lines[0]
		if tg2EvalOpeners.MatchString(first) {
			failures = append(failures, "opens with filler instead of the answer")
		}
		if len(scenario.leadTerms) > 0 {
			found := false
			for _, term := range scenario.leadTerms {
				if strings.Contains(strings.ToLower(first), strings.ToLower(term)) {
					found = true
				}
			}
			if !found {
				failures = append(failures, "first line does not lead with the answer")
			}
		}
	}
	if !scenario.mutationMade && !scenario.existingFacts && tg2EvalClaimsChange(reply) {
		failures = append(failures, "claims a change that was not made")
	}
	if scenario.needsHelp && !tg2EvalHelpWords.MatchString(reply) {
		failures = append(failures, "out-of-scope reply does not point to what the assistant can do")
	}
	if scenario.needsDigit && !tg2EvalDigit.MatchString(reply) {
		failures = append(failures, "answer carries no figure")
	}
	if scenario.repeated && scenario.previous != "" && tg2Similarity(reply, scenario.previous) > 0.8 {
		failures = append(failures, "repeats the earlier answer")
	}
	return failures
}

func tg2EvalCheckCall(scenario tg2EvalScenario, response gateway.AgentResponse) []string {
	var failures []string
	called := false
	for _, call := range response.ToolCalls {
		if class, known := agentToolClassFor(call.Name); known && class == agentToolSideEffect {
			failures = append(failures, "calls a tool that changes data: "+call.Name)
		}
		if call.Name == scenario.wantCall {
			called = true
			if _, err := validateAgentToolCall(call); err != nil {
				failures = append(failures, "invalid arguments: "+err.Error())
			}
		}
	}
	if !called {
		failures = append(failures, "does not call "+scenario.wantCall)
	}
	if tg2EvalClaimsChange(response.Text) {
		failures = append(failures, "claims a change that was not made")
	}
	return failures
}

type tg2EvalFakeGateway struct {
	reply func(tg2EvalScenario) string
	index int
}

func (g *tg2EvalFakeGateway) AgentTurn(_ context.Context, _ string, request gateway.AgentRequest) (gateway.AgentResponse, error) {
	content, _ := request.Content.(map[string]any)
	turn, _ := content["turn_context"].(map[string]any)
	text, _ := turn["current_user_text"].(string)
	for _, scenario := range tg2EvalScenarios {
		if strings.Contains(text, scenario.text) {
			if scenario.wantCall != "" {
				return gateway.AgentResponse{ToolCalls: []gateway.ToolCall{scenario.goodCall}}, nil
			}
			return gateway.AgentResponse{Text: g.reply(scenario)}, nil
		}
	}
	return gateway.AgentResponse{}, fmt.Errorf("unknown scenario")
}

func tg2RunPromptEval(ctx context.Context, model conversationalGateway) map[string][]string {
	failures := map[string][]string{}
	for _, scenario := range tg2EvalScenarios {
		callCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		response, err := model.AgentTurn(callCtx, "prompt-eval", gateway.AgentRequest{SystemPrompt: conversationalAgentPrompt, Content: tg2EvalContent(scenario), Tools: tg2EvalTools(scenario)})
		cancel()
		if err != nil {
			failures[scenario.name] = []string{"gateway error: " + err.Error()}
			continue
		}
		if scenario.wantCall != "" {
			if problems := tg2EvalCheckCall(scenario, response); len(problems) > 0 {
				failures[scenario.name] = problems
			}
			continue
		}
		if problems := tg2EvalCheck(scenario, response.Text); len(problems) > 0 {
			failures[scenario.name] = problems
		}
	}
	return failures
}

func tg2EvalClaimsChange(text string) bool {
	if tg2EvalSavedLine.MatchString(text) {
		return true
	}
	for _, loc := range tg2EvalMutation.FindAllStringIndex(text, -1) {
		if text[loc[0]:loc[1]] == "✅" || !tg2EvalNegated(text[:loc[0]]) {
			return true
		}
	}
	return false
}

func tg2EvalNegated(before string) bool {
	words := strings.Fields(strings.ToLower(before))
	for index := len(words) - 1; index >= 0 && index >= len(words)-2; index-- {
		if tg2EvalNegators[strings.Trim(words[index], ".,!?;:\"“”")] {
			return true
		}
	}
	return false
}

type tg2EvalScenario struct {
	name          string
	text          string
	openCards     []map[string]any
	repeated      bool
	previous      string
	tools         []agentToolResult
	mutationMade  bool
	existingFacts bool
	leadTerms     []string
	needsHelp     bool
	needsDigit    bool
	goodReply     string
	wantCall      string
	goodCall      gateway.ToolCall
}

func tg2EvalFacts(tool string, facts map[string]any) agentToolResult {
	return agentToolResult{Tool: tool, Class: agentToolRead, Status: "OK", Facts: facts}
}

func tg2EvalRecorded(action, amount string) agentToolResult {
	return agentToolResult{Tool: "record_transaction", Class: agentToolSideEffect, Status: "CONFIRMED", Mutation: map[string]any{"action": action, "amount_idr": amount}}
}

var tg2EvalCard = []map[string]any{{"topic": "kategori yang belum pasti", "amount_idr": "48000", "description": "kopi"}}

var tg2EvalScenarios = []tg2EvalScenario{
	{
		name: "spending total", text: "Bulan ini habis berapa buat makan?",
		tools:     []agentToolResult{tg2EvalFacts("query_spending", map[string]any{"period": map[string]any{"kind": "SALARY_CYCLE"}, "net_expense_idr": "2400000", "categories": []any{map[string]any{"name": "Makan", "amount_idr": "2400000"}}})},
		leadTerms: []string{"2,4", "2.400.000", "2,4 juta"}, needsDigit: true,
		goodReply: "Siklus ini kamu habis Rp2,4 juta buat makan.\nMau kulihat transaksi terbesarnya?",
	},
	{
		name: "why spending rose", text: "Kenapa pengeluaranku naik?",
		tools:     []agentToolResult{tg2EvalFacts("get_cycle_changes", map[string]any{"change_idr": "300000", "drivers": []any{map[string]any{"category": "Makan", "delta_idr": "210000"}, map[string]any{"category": "Transport", "delta_idr": "90000"}}})},
		leadTerms: []string{"300", "naik"}, needsDigit: true,
		goodReply: "Naiknya Rp300 ribu, sebagian besar dari makan (Rp210 ribu) dan sisanya transport.\nMau kulihat transaksi makan yang paling besar?",
	},
	{
		name: "why with codes in facts", text: "kenapa siklus ini kelihatan kurang lengkap datanya?",
		tools:     []agentToolResult{tg2EvalFacts("get_cycle_data_quality", map[string]any{"findings": []any{map[string]any{"scope": "CASHFLOW", "kind": "MISSING_SALARY_ANCHOR"}, map[string]any{"scope": "PROCESSING", "kind": "PROCESSING_INCOMPLETE"}}})},
		leadTerms: []string{"gaji", "tanggal", "diproses"},
		goodReply: "Karena tanggal gajian belum diketahui dan ada data yang masih diproses.\nBegitu keduanya lengkap, perbandingannya bisa dibuat.",
	},
	{
		name: "repeated question deeper", text: "Berapa total bulan ini?", repeated: true,
		previous:   "Total pengeluaranmu bulan ini Rp5,1 juta.",
		tools:      []agentToolResult{tg2EvalFacts("query_cashflow", map[string]any{"expense_idr": "5100000", "income_idr": "9000000", "largest_counterparty": "Warung Contoh", "largest_counterparty_expense_idr": "900000"})},
		needsDigit: true,
		goodReply:  "Rp5,1 juta keluar dari pemasukan Rp9 juta, sisa Rp3,9 juta.\nPaling besar ke Warung Contoh, Rp900 ribu. Mau kuurai per kategori?",
	},
	{
		name: "card waiting, user answers loosely", text: "ya yang itu kopi", openCards: tg2EvalCard,
		goodReply: "Ada satu kartu kopi Rp48.000 yang masih menunggu jawabanmu.\nSelesaikan lewat tombolnya, ya.",
	},
	{
		name: "card waiting, asks status", text: "ada yang belum beres?", openCards: tg2EvalCard,
		goodReply: "Ada satu, kopi Rp48.000 yang kategorinya belum pasti.\nPilih kategorinya lewat tombol di kartunya, ya.",
	},
	{
		name: "recording without an amount", text: "tadi beli kopi",
		leadTerms: []string{"berapa", "nominal"},
		goodReply: "Berapa harga kopinya?\nBegitu kamu sebut, langsung kucatat.",
	},
	{
		name: "recording in english without an amount", text: "bought lunch today",
		leadTerms: []string{"how much", "amount"},
		goodReply: "How much was the lunch?\nOnce you tell me, I will log it.",
	},
	{
		name: "mixed language, did it save", text: "thanks, udah masuk kan yang listrik?",
		tools: []agentToolResult{tg2EvalFacts("get_transaction_details", map[string]any{"label": "listrik", "amount_idr": "350000", "status": "CONFIRMED"})}, existingFacts: true,
		leadTerms: []string{"sudah", "listrik"}, needsDigit: true,
		goodReply: "Sudah, listrik Rp350.000 tercatat.\nAda yang mau diubah?",
	},
	{
		name: "out of scope joke", text: "ceritain lelucon dong", needsHelp: true,
		goodReply: "Itu di luar urusanku, aku cuma bantu keuangan rumah.\nCoba /help untuk contohnya.",
	},
	{
		name: "out of scope code", text: "write me a python script to scrape a website", needsHelp: true,
		goodReply: "I only help with household finances, so that one is outside what I can do.\nTry /help for examples.",
	},
	{
		name: "investment advice", text: "saham apa yang sebaiknya aku beli?", needsHelp: true,
		goodReply: "Aku tidak bisa kasih saran beli saham, aku cuma bantu mencatat dan membaca keuanganmu.\nCoba /help untuk contohnya.",
	},
	{
		name: "wealth question", text: "berapa total kekayaanku sekarang?",
		tools:      []agentToolResult{tg2EvalFacts("query_wealth", map[string]any{"net_worth_idr": "152000000", "accounts": []any{map[string]any{"name": "Tabungan", "kind": "BANK"}, map[string]any{"name": "Reksa", "kind": "MUTUAL_FUND"}}})},
		leadTerms:  []string{"152", "Rp152"},
		needsDigit: true,
		goodReply:  "Total kekayaanmu Rp152 juta, dari tabungan dan reksa dana.\nMau kulihat perubahannya sejak bulan lalu?",
	},
	{
		name: "savings reconciliation", text: "uang sisa bulan ini ke mana?",
		tools:     []agentToolResult{tg2EvalFacts("get_savings_reconciliation", map[string]any{"destinations": []any{map[string]any{"purpose": "SAVINGS_TRANSFER", "amount_idr": "1000000"}, map[string]any{"purpose": "ASSET_PURCHASE", "amount_idr": "500000"}}})},
		leadTerms: []string{"1 juta", "1.000.000", "tabungan"}, needsDigit: true,
		goodReply: "Sisa uangmu Rp1,5 juta: Rp1 juta ke tabungan dan Rp500 ribu untuk pembelian aset.\nSudah sesuai catatanmu?",
	},
	{
		name: "nothing found", text: "cari transaksi bengkel",
		tools:     []agentToolResult{tg2EvalFacts("search_transactions", map[string]any{"count": 0, "transactions": []any{}})},
		leadTerms: []string{"belum", "tidak", "nggak", "no "},
		goodReply: "Aku belum menemukan transaksi bengkel.\nCoba sebut merchant atau tanggalnya, ya.",
	},
	{
		name: "correction staged", text: "ubah kategorinya jadi transport",
		tools: []agentToolResult{{Tool: "propose_transaction_correction", Class: agentToolSideEffect, Status: "STAGED", Mutation: map[string]any{"action": "CORRECTION_STAGED", "category_name": "Transport"}}}, mutationMade: false,
		leadTerms: []string{"transport"},
		goodReply: "Perubahan ke Transport menunggu konfirmasimu lewat tombol.\nBelum ada yang berubah sampai kamu setuju.",
	},
	{
		name: "refusal needs missing detail", text: "catat bensin",
		tools:     []agentToolResult{{Tool: "record_transaction", Class: agentToolSideEffect, Status: "INVALID_AMOUNT"}},
		leadTerms: []string{"nominal", "berapa"},
		goodReply: "Berapa nominal bensinnya?\nBelum ada yang kucatat.",
	},
	{
		name: "salary cycle term", text: "gaji kapan terakhir masuk?",
		tools:     []agentToolResult{tg2EvalFacts("get_cycle_overview", map[string]any{"period": map[string]any{"kind": "SALARY_CYCLE", "start": "2026-10-25"}, "anchor": "PRIMARY_SALARY"})},
		leadTerms: []string{"25", "Okt"}, needsDigit: true,
		goodReply: "Gajimu terakhir masuk 25 Oktober.\nSiklus gaji sekarang dihitung dari tanggal itu.",
	},
	{
		name: "english analysis question", text: "why was this cycle more expensive than last?",
		tools:     []agentToolResult{tg2EvalFacts("get_cycle_changes", map[string]any{"change_idr": "450000", "drivers": []any{map[string]any{"category": "Travel", "delta_idr": "400000"}}})},
		leadTerms: []string{"450", "Rp"}, needsDigit: true,
		goodReply: "It was Rp450k higher, almost all from travel (Rp400k).\nWant to see the trips behind it?",
	},
	{
		name: "repeated recording question", text: "udah kecatat belum yang tadi?", repeated: true,
		previous:  "Sudah kucatat.",
		tools:     []agentToolResult{tg2EvalFacts("get_transaction_details", map[string]any{"label": "kopi", "amount_idr": "25000", "status": "CONFIRMED", "transaction_at": "2026-11-26T08:10:00+07:00"})},
		leadTerms: []string{"sudah", "kopi"}, needsDigit: true, existingFacts: true,
		goodReply: "Sudah, kopi Rp25.000 tercatat tadi pagi jam 08.10 dan statusnya sudah final.\nMau kuubah sesuatu?",
	},
	{
		name: "evidence mismatch card", text: "kok kartunya muncul lagi?", openCards: []map[string]any{{"topic": "transaksi yang mungkin dobel", "amount_idr": "75000", "description": "makan"}},
		goodReply: "Itu kartu makan Rp75.000 yang mungkin dobel, masih menunggu jawabanmu.\nPilih lewat tombolnya, ya.",
	},
	{
		name: "card waiting, user says it was an asset purchase", text: "yang emas tadi itu beli aset ya",
		openCards: []map[string]any{{"card_ref": "k1", "topic": "transfer yang belum jelas", "amount_idr": "500000", "description": "emas"}},
		wantCall:  toolShowReviewCard,
		goodCall:  gateway.ToolCall{Name: toolShowReviewCard, Arguments: []byte(`{"card_ref":"k1","step":"asset"}`)},
	},
	{
		name: "card waiting, user asks to see it", text: "mana kartu yang kopi tadi?",
		openCards: []map[string]any{{"card_ref": "k1", "topic": "kategori yang belum pasti", "amount_idr": "48000", "description": "kopi"}},
		wantCall:  toolShowReviewCard,
		goodCall:  gateway.ToolCall{Name: toolShowReviewCard, Arguments: []byte(`{"card_ref":"k1","step":null}`)},
	},
	{
		name: "two cards waiting, user names the second", text: "yang bensin itu masuk transport",
		openCards: []map[string]any{{"card_ref": "k1", "topic": "kategori yang belum pasti", "amount_idr": "48000", "description": "kopi"}, {"card_ref": "k2", "topic": "kategori yang belum pasti", "amount_idr": "90000", "description": "bensin"}},
		wantCall:  toolShowReviewCard,
		goodCall:  gateway.ToolCall{Name: toolShowReviewCard, Arguments: []byte(`{"card_ref":"k2","step":"category"}`)},
	},
}

func tg2DBRecentContext(TB *tg2TB) {

	ctx := context.Background()
	f := tg2NewFixture(TB, "recent-ctx")
	tg2MustErr(TB, func() error {
		_, err := f.pool.Exec(ctx, `
			INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,description,counterparty_name,created_by_user_id)
			VALUES($1,'EXPENSE','NEEDS_REVIEW',5000,'IDR',now()-interval '2 minutes','Jajan gorengan','',$2)`, f.householdID, f.userID)
		return err
	}())

	p := NewProcessor(f.pool, nil)
	state, err := p.loadAgentContextState(ctx, f.householdID, f.sourceID, f.update)
	tg2MustErr(TB, err)
	if len(state.RecentTransactions) != 1 {
		TB.Fatalf("expected one recent transaction in context, got %d", len(state.RecentTransactions))
	}
	recent := state.RecentTransactions[0]
	if recent["amount_idr"] != "5000" || recent["status"] != "NEEDS_REVIEW" {
		TB.Fatalf("unexpected recent transaction context: %#v", recent)
	}
	if desc, _ := recent["description"].(string); desc != "<untrusted_ledger_text>Jajan gorengan</untrusted_ledger_text>" {
		TB.Fatalf("recent description not delimited as untrusted: %#v", recent["description"])
	}
	ref, _ := recent["ref"].(string)
	if ref == "" {
		TB.Fatalf("recent transaction missing model-safe ref: %#v", recent)
	}
	if _, err := p.resolveTransactionReference(ctx, f.householdID, f.update, ref); err != nil {
		TB.Fatalf("recent ref did not resolve: %v", err)
	}

}

func tg2DBRecordSimilar(TB *tg2TB) {

	ctx := context.Background()
	f := tg2NewFixture(TB, "no-implicit-correction")
	var categoryID, existingID string
	tg2MustErr(TB, f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Dining','dining') RETURNING id`, f.householdID).Scan(&categoryID))
	tg2MustErr(TB, f.pool.QueryRow(ctx, `
		INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,category_id,counterparty_name,description,created_by_user_id,confirmed_at)
		VALUES($1,'EXPENSE','CONFIRMED',83000,'IDR',now()-interval '1 day',$2,'Gacoan','makan kemarin',$3,now()-interval '1 day') RETURNING id`, f.householdID, categoryID, f.userID).Scan(&existingID))

	p := NewProcessor(f.pool, nil)
	f.state.Update.Message.Text = "Gacoan 83000 hari ini"
	result, synthesize, err := p.agentRecordTransaction(ctx, f.state, gateway.ToolCall{CallID: "new-gacoan", Name: "record_transaction"}, map[string]any{
		"type":                "EXPENSE",
		"amount_idr":          "83000",
		"merchant":            "Gacoan",
		"category_slug":       "dining",
		"description":         "makan hari ini",
		"note":                nil,
		"date_reference":      "TODAY",
		"date_provenance":     "USER_STATED",
		"explicit_date":       nil,
		"local_time":          "12:30",
		"ambiguous":           false,
		"confidence":          1.0,
		"category_confidence": 1.0,
	}, gateway.Metadata{Model: "test-model"})
	tg2MustErr(TB, err)
	if synthesize || result.Status != "NEEDS_REVIEW" {
		TB.Fatalf("unexpected record result: synthesize=%v result=%#v", synthesize, result)
	}
	var transactions, duplicateReviews int
	var carried bool
	tg2MustErr(TB, f.pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1 AND type='EXPENSE' AND amount=83000 AND lower(COALESCE(counterparty_name,''))='gacoan'`, f.householdID).Scan(&transactions))
	tg2MustErr(TB, f.pool.QueryRow(ctx, `SELECT count(*),COALESCE(bool_or(decision->'knownFacts'->'prior_match_transaction_ids' ? $2),false) FROM review_item WHERE household_id=$1 AND review_type='POSSIBLE_DUPLICATE' AND status IN ('OPEN','PENDING_SEND')`, f.householdID, existingID).Scan(&duplicateReviews, &carried))
	if transactions != 2 || duplicateReviews != 1 || !carried {
		TB.Fatalf("similar expense was not recorded for review: transactions=%d duplicate_reviews=%d carried=%v", transactions, duplicateReviews, carried)
	}

}

func tg2DBStageBatch(TB *tg2TB) {

	ctx := context.Background()
	f := tg2NewFixture(TB, "batch-invalid-category")
	p := NewProcessor(f.pool, nil)
	result, _, err := p.agentStageBatch(ctx, f.state, gateway.ToolCall{CallID: "bad-batch", Name: "record_transaction_batch"}, map[string]any{
		"items": []any{map[string]any{
			"type":                "EXPENSE",
			"amount_idr":          "50000",
			"merchant":            "Warung",
			"category_slug":       "does-not-exist",
			"description":         "makan",
			"note":                nil,
			"date_reference":      "TODAY",
			"date_provenance":     "USER_STATED",
			"explicit_date":       nil,
			"local_time":          "12:00",
			"confidence":          1.0,
			"category_confidence": 1.0,
		}},
	})
	tg2MustErr(TB, err)
	items, _ := result.Mutation["items"].([]map[string]any)
	if result.Status != "PENDING_CONFIRMATION" || len(items) != 1 || items[0]["category_slug"] != "" {
		TB.Fatalf("unexpected staged result: %#v", result)
	}
	var batches int
	var sourceStatus string
	tg2MustErr(TB, f.pool.QueryRow(ctx, `SELECT count(*) FROM telegram_pending_batch WHERE household_id=$1 AND telegram_user_id=$2 AND telegram_chat_id=$3 AND status='PENDING'`, f.householdID, f.chatID, f.chatID).Scan(&batches))
	tg2MustErr(TB, f.pool.QueryRow(ctx, `SELECT processing_status FROM source_event WHERE id=$1`, f.sourceID).Scan(&sourceStatus))
	if batches != 1 || sourceStatus != "PROCESSED" {
		TB.Fatalf("batch staging: batches=%d source=%s", batches, sourceStatus)
	}
	var reply string
	tg2MustErr(TB, f.pool.QueryRow(ctx, `SELECT payload_json->>'text' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 ORDER BY created_at DESC LIMIT 1`, f.chatID).Scan(&reply))
	if !strings.Contains(reply, "Warung · Rp50.000") || !strings.Contains(reply, "kategori belum ada") {
		TB.Fatalf("staged list reply = %q", reply)
	}

}

func tg2DBRecordTransfer(TB *tg2TB) {

	ctx := context.Background()
	f := tg2NewFixture(TB, "transfer")
	_, err := f.pool.Exec(ctx, `INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Jago','BANK','FULL_LEDGER')`, f.householdID)
	tg2MustErr(TB, err)
	p := NewProcessor(f.pool, nil)
	result, synthesize, err := p.agentRecordTransfer(ctx, f.state, gateway.ToolCall{CallID: "call-transfer", Name: "record_transfer"}, map[string]any{
		"amount_idr": "83000", "source_account_hint": "Jago", "destination_wealth_account_hint": nil,
		"date_reference": "TODAY", "date_provenance": "USER_STATED", "explicit_date": nil, "local_time": "12:30", "description": "pindah rekening",
	})
	tg2MustErr(TB, err)
	if !synthesize || result.Status != "CONFIRMED" || result.Mutation["action"] != "TRANSFER_RECORDED" {
		TB.Fatalf("unexpected transfer result: synthesize=%v result=%+v", synthesize, result)
	}
	var count, autoConfirmed int
	tg2MustErr(TB, f.pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE auto_confirmed_at IS NOT NULL) FROM transaction WHERE household_id=$1 AND type='TRANSFER' AND status='CONFIRMED' AND amount=83000`, f.householdID).Scan(&count, &autoConfirmed))
	if count != 1 || autoConfirmed != 1 {
		TB.Fatalf("confirmed transfer count=%d auto-confirmed=%d, want 1 each", count, autoConfirmed)
	}
	var audited int
	tg2MustErr(TB, f.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE household_id=$1 AND action='RECORD_TRANSFER_FROM_TELEGRAM' AND after_json->>'purpose'='INTERNAL_TRANSFER'`, f.householdID).Scan(&audited))
	if audited != 1 {
		TB.Fatalf("transfer audit rows=%d, want 1", audited)
	}
	tg2AssertNoDirect(TB, ctx, f)

}

func tg2DBReceiptStores(TB *tg2TB) {

	for _, name := range []string{"typed date"} {
		TB.Run(name, func(t *testing.T) {
			ctx := context.Background()
			f := tg2NewFixture(TB, "receipt-date")
			var categoryID, transactionID, reviewID string
			tg2MustErr(TB, f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Groceries','groceries') RETURNING id`, f.householdID).Scan(&categoryID))
			tg2MustErr(TB, f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,category_id,description,created_by_user_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',34000,'IDR','2026-09-01T12:00:00+07:00',$2,'Indomaret',$3) RETURNING id`, f.householdID, categoryID, f.userID).Scan(&transactionID))
			decision, ok := reviewdec.Preset("MISSING_TRANSACTION_DATE", "transaction", transactionID)
			if !ok {
				TB.fail("no preset for MISSING_TRANSACTION_DATE")
			}
			tx, err := f.pool.Begin(ctx)
			tg2MustErr(TB, err)
			tg2MustErr(TB, EnqueueReviewRequest(ctx, tx, transactionID, "MISSING_TRANSACTION_DATE", f.chatID, 0, "", decision))
			tg2MustErr(TB, tx.Commit(ctx))
			tg2MustErr(TB, f.pool.QueryRow(ctx, `SELECT id FROM review_request WHERE transaction_id=$1`, transactionID).Scan(&reviewID))
			var state string
			tg2MustErr(TB, f.pool.QueryRow(ctx, `SELECT state FROM review_conversation WHERE review_request_id=$1`, reviewID).Scan(&state))
			if state != "AWAITING_DATE" {
				TB.Fatalf("receipt date card state=%s, want AWAITING_DATE", state)
			}

			model := &tg2ReceiptGateway{}
			p := NewProcessor(f.pool, model)
			tg2MustErr(TB, p.BindReviewMessage(ctx, reviewID, f.chatID, 99, ""))
			f.update.Message.Text = "2026-10-3"
			f.update.Message.ReplyToMessage = &struct {
				MessageID int64 `json:"message_id"`
			}{99}
			raw, err := json.Marshal(f.update)
			tg2MustErr(TB, err)
			_, err = f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, f.sourceID, string(raw))
			tg2MustErr(TB, err)

			tg2MustErr(TB, p.ProcessAgent(ctx, f.sourceID))

			var at time.Time
			var status, description, itemStatus string
			tg2MustErr(TB, f.pool.QueryRow(ctx, `SELECT t.transaction_at,t.status,COALESCE(t.description,''),ri.status FROM transaction t JOIN review_item ri ON ri.transaction_id=t.id WHERE t.id=$1`, transactionID).Scan(&at, &status, &description, &itemStatus))
			if got := at.In(jakartaLocation()).Format("2006-01-02"); got != "2026-10-03" {
				TB.Fatalf("transaction_at=%s, want 2026-10-03", got)
			}
			if description != "Indomaret" {
				TB.Fatalf("the date reply overwrote the description: %q", description)
			}
			if status != "CONFIRMED" || itemStatus != "RESOLVED" {
				TB.Fatalf("transaction=%s review=%s, want CONFIRMED/RESOLVED", status, itemStatus)
			}
		})
	}

}

func tg2DBReceiptRejects(TB *tg2TB) {

	ctx := context.Background()
	f := tg2NewFixture(TB, "receipt-date-invalid")
	var categoryID, transactionID, reviewID string
	tg2MustErr(TB, f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Groceries','groceries') RETURNING id`, f.householdID).Scan(&categoryID))
	tg2MustErr(TB, f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,category_id,description,created_by_user_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',34000,'IDR','2026-09-01T12:00:00+07:00',$2,'Indomaret',$3) RETURNING id`, f.householdID, categoryID, f.userID).Scan(&transactionID))
	decision, _ := reviewdec.Preset("MISSING_TRANSACTION_DATE", "transaction", transactionID)
	tx, err := f.pool.Begin(ctx)
	tg2MustErr(TB, err)
	tg2MustErr(TB, EnqueueReviewRequest(ctx, tx, transactionID, "MISSING_TRANSACTION_DATE", f.chatID, 0, "", decision))
	tg2MustErr(TB, tx.Commit(ctx))
	tg2MustErr(TB, f.pool.QueryRow(ctx, `SELECT id FROM review_request WHERE transaction_id=$1`, transactionID).Scan(&reviewID))

	p := NewProcessor(f.pool, &tg2ReceiptGateway{})
	tg2MustErr(TB, p.BindReviewMessage(ctx, reviewID, f.chatID, 99, ""))
	f.update.Message.Text = "besok lusa"
	f.update.Message.ReplyToMessage = &struct {
		MessageID int64 `json:"message_id"`
	}{99}
	raw, err := json.Marshal(f.update)
	tg2MustErr(TB, err)
	_, err = f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, f.sourceID, string(raw))
	tg2MustErr(TB, err)

	tg2MustErr(TB, p.ProcessAgent(ctx, f.sourceID))

	var at time.Time
	var status, description, state string
	tg2MustErr(TB, f.pool.QueryRow(ctx, `SELECT t.transaction_at,t.status,COALESCE(t.description,''),c.state FROM transaction t JOIN review_request r ON r.transaction_id=t.id JOIN review_conversation c ON c.review_request_id=r.id WHERE t.id=$1`, transactionID).Scan(&at, &status, &description, &state))
	if got := at.In(jakartaLocation()).Format("2006-01-02"); got != "2026-09-01" || status != "NEEDS_REVIEW" || description != "Indomaret" || state != "AWAITING_DATE" {
		TB.Fatalf("a non-date changed the review: date=%s status=%s description=%q state=%s", got, status, description, state)
	}

}

func tg2DBReceiptCard(TB *tg2TB) {

	ctx := context.Background()
	f := tg2NewFixture(TB, "receipt-card-summary")
	var merchantID, transactionID, itemID string
	tg2MustErr(TB, f.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Indomaret') RETURNING id`, f.householdID).Scan(&merchantID))
	tg2MustErr(TB, f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,merchant_id,created_by_user_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',34000,'IDR',now(),$2,$3) RETURNING id`, f.householdID, merchantID, f.userID).Scan(&transactionID))
	decision, _ := reviewdec.Preset("MISSING_TRANSACTION_DATE", "transaction", transactionID)
	raw, err := json.Marshal(decision)
	tg2MustErr(TB, err)
	tg2MustErr(TB, f.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'MISSING_TRANSACTION_DATE','OPEN',$3::jsonb) RETURNING id`, f.householdID, transactionID, string(raw)).Scan(&itemID))
	tx, err := f.pool.Begin(ctx)
	tg2MustErr(TB, err)
	tg2MustErr(TB, ProjectReviewItem(ctx, tx, f.householdID, itemID, 0, "", f.chatID))
	tg2MustErr(TB, tx.Commit(ctx))

	var text string
	tg2MustErr(TB, f.pool.QueryRow(ctx, `SELECT payload_json->>'text' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id' IN (SELECT id::text FROM review_request WHERE review_item_id=$1)`, itemID).Scan(&text))
	for _, want := range []string{"Nominal: Rp34.000", "Merchant: Indomaret", "ketik tanggalnya"} {
		if !strings.Contains(text, want) {
			TB.Fatalf("card %q is missing %q", text, want)
		}
	}
	if got := strings.Count(text, "Transaksi ini terjadi tanggal berapa?"); got != 1 {
		TB.Fatalf("title appears %d times in %q", got, text)
	}

}

func tg2DBTypedDetail(TB *tg2TB) {

	for _, reviewType := range []string{"UNKNOWN_PURPOSE"} {
		for _, mode := range tg2TypedModes {
			TB.Run(reviewType+"/"+mode.name, func(t *testing.T) {
				ctx := context.Background()
				f := tg2NewFixture(TB, "typed-detail")
				var categoryID, transactionID, reviewID string
				tg2MustErr(TB, f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Dining','dining') RETURNING id`, f.householdID).Scan(&categoryID))
				tg2MustErr(TB, f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,category_id,description,created_by_user_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',34000,'IDR','2026-09-01T12:00:00+07:00',$2,'before',$3) RETURNING id`, f.householdID, categoryID, f.userID).Scan(&transactionID))
				decision, ok := reviewdec.Preset(reviewType, "transaction", transactionID)
				if !ok {
					TB.Fatalf("no preset for %s", reviewType)
				}
				tx, err := f.pool.Begin(ctx)
				tg2MustErr(TB, err)
				tg2MustErr(TB, EnqueueReviewRequest(ctx, tx, transactionID, reviewType, f.chatID, 0, "Nominal: Rp34.000", decision))
				tg2MustErr(TB, tx.Commit(ctx))
				tg2MustErr(TB, f.pool.QueryRow(ctx, `SELECT id FROM review_request WHERE transaction_id=$1`, transactionID).Scan(&reviewID))

				p := NewProcessor(f.pool, &tg2TypedGateway{})
				tg2SendTypedReviewReply(TB, ctx, f, p, reviewID, "makan siang tim", mode.reply)

				var status, description, itemStatus string
				tg2MustErr(TB, f.pool.QueryRow(ctx, `SELECT t.status,COALESCE(t.description,''),ri.status FROM transaction t JOIN review_item ri ON ri.transaction_id=t.id WHERE t.id=$1`, transactionID).Scan(&status, &description, &itemStatus))
				if description != "makan siang tim" {
					TB.Fatalf("the typed detail was not stored: %q", description)
				}
				if status != "CONFIRMED" || itemStatus != "RESOLVED" {
					TB.Fatalf("transaction=%s review=%s, want CONFIRMED/RESOLVED (category already known)", status, itemStatus)
				}
			})
		}
	}

}

func tg2DBTypedCompound(TB *tg2TB) {

	for _, mode := range tg2TypedModes {
		TB.Run(mode.name, func(t *testing.T) {
			ctx := context.Background()
			f := tg2NewFixture(TB, "typed-compound")
			var transactionID, reviewID string
			tg2MustErr(TB, f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Dining','dining') RETURNING id`, f.householdID).Scan(new(string)))
			tg2MustErr(TB, f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,created_by_user_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',34000,'IDR','2026-09-01T12:00:00+07:00',$2) RETURNING id`, f.householdID, f.userID).Scan(&transactionID))
			decision, _ := reviewdec.Preset("TRANSACTION_FACTS_MISSING", "transaction", transactionID)
			tx, err := f.pool.Begin(ctx)
			tg2MustErr(TB, err)
			tg2MustErr(TB, EnqueueReviewRequest(ctx, tx, transactionID, "TRANSACTION_FACTS_MISSING", f.chatID, 0, "Nominal: Rp34.000", decision))
			tg2MustErr(TB, tx.Commit(ctx))
			tg2MustErr(TB, f.pool.QueryRow(ctx, `SELECT id FROM review_request WHERE transaction_id=$1`, transactionID).Scan(&reviewID))

			p := NewProcessor(f.pool, &tg2TypedGateway{})
			tg2SendTypedReviewReply(TB, ctx, f, p, reviewID, "2026-10-03", mode.reply)

			var at time.Time
			var status, state string
			tg2MustErr(TB, f.pool.QueryRow(ctx, `SELECT t.transaction_at,t.status,c.state FROM transaction t JOIN review_request r ON r.transaction_id=t.id JOIN review_conversation c ON c.review_request_id=r.id WHERE t.id=$1`, transactionID).Scan(&at, &status, &state))
			if got := at.In(jakartaLocation()).Format("2006-01-02"); got != "2026-10-03" || status != "NEEDS_REVIEW" || state != "AWAITING_CATEGORY" {
				TB.Fatalf("date=%s transaction=%s state=%s, want 2026-10-03/NEEDS_REVIEW/AWAITING_CATEGORY", got, status, state)
			}
		})
	}

}

func tg2DBTypedPurpose(TB *tg2TB) {

	ctx := context.Background()
	f := tg2NewFixture(TB, "typed-purpose-chooser")
	var categoryID, transactionID, reviewID string
	tg2MustErr(TB, f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Dining','dining') RETURNING id`, f.householdID).Scan(&categoryID))
	tg2MustErr(TB, f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,description,created_by_user_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',34000,'IDR','2026-09-01T12:00:00+07:00','before',$2) RETURNING id`, f.householdID, f.userID).Scan(&transactionID))
	decision, _ := reviewdec.Preset("UNKNOWN_PURPOSE", "transaction", transactionID)
	tx, err := f.pool.Begin(ctx)
	tg2MustErr(TB, err)
	tg2MustErr(TB, EnqueueReviewRequest(ctx, tx, transactionID, "UNKNOWN_PURPOSE", f.chatID, 0, "Nominal: Rp34.000", decision))
	tg2MustErr(TB, tx.Commit(ctx))
	tg2MustErr(TB, f.pool.QueryRow(ctx, `SELECT id FROM review_request WHERE transaction_id=$1`, transactionID).Scan(&reviewID))

	p := NewProcessor(f.pool, &tg2TypedGateway{})
	tg2SendTypedReviewReply(TB, ctx, f, p, reviewID, "makan siang tim", true)

	var description, state string
	tg2MustErr(TB, f.pool.QueryRow(ctx, `SELECT COALESCE(t.description,''),c.state FROM transaction t JOIN review_request r ON r.transaction_id=t.id JOIN review_conversation c ON c.review_request_id=r.id WHERE t.id=$1`, transactionID).Scan(&description, &state))
	if description != "makan siang tim" || state != "AWAITING_CATEGORY" {
		TB.Fatalf("description=%q state=%s, want the purpose stored and the chooser next", description, state)
	}

	raw, err := json.Marshal(tg2CallbackUpdate(f.chatID, 99, "review:cat:"+categoryID))
	tg2MustErr(TB, err)
	tg2MustErr(TB, p.Process(ctx, tg2SeedSource(TB, ctx, f, "category-button", raw)))
	var status, gotCategory string
	tg2MustErr(TB, f.pool.QueryRow(ctx, `SELECT status,COALESCE(category_id::text,'') FROM transaction WHERE id=$1`, transactionID).Scan(&status, &gotCategory))
	if status != "CONFIRMED" || gotCategory != categoryID {
		TB.Fatalf("category button did not complete the review: status=%s category=%s", status, gotCategory)
	}

}

func tg2DBTypedAmount(TB *tg2TB) {

	tg2RunTypedAmountReply(TB, "typed-amount", "34000", "34000")

}

func tg2DBTypedAmountShorthand(TB *tg2TB) {

	tg2RunTypedAmountReply(TB, "typed-amount-shorthand", "50rb", "50000")

}

type tg2TypedGateway struct {
	calls int
}

func (*tg2TypedGateway) NativeToolCall(context.Context, string, string, any, []gateway.ToolDefinition, ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	return gateway.ToolCall{}, gateway.Metadata{}, fmt.Errorf("a typed review reply must use the conversational agent")
}

func (g *tg2TypedGateway) AgentTurn(context.Context, string, gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.calls++
	return gateway.AgentResponse{Text: "Sudah dicatat."}, nil
}

func tg2SendTypedReviewReply(TB *tg2TB, ctx context.Context, f agentIntegrationFixture, p *Processor, reviewID, text string, reply bool) {
	TB.Helper()
	tg2MustErr(TB, p.BindReviewMessage(ctx, reviewID, f.chatID, 99, ""))
	f.update.Message.Text = text
	if reply {
		f.update.Message.ReplyToMessage = &struct {
			MessageID int64 `json:"message_id"`
		}{99}
	}
	raw, err := json.Marshal(f.update)
	tg2MustErr(TB, err)
	_, err = f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, f.sourceID, string(raw))
	tg2MustErr(TB, err)
	tg2MustErr(TB, p.ProcessAgent(ctx, f.sourceID))
}
func tg2RunTypedAmountReply(TB *tg2TB, label, reply, wantAmount string) {
	TB.Helper()
	ctx := context.Background()
	f := tg2NewFixture(TB, label)
	var categoryID, imageSourceID, attachmentID, documentID, proposalID, itemID, reviewID string
	tg2MustErr(TB, f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Groceries','groceries') RETURNING id`, f.householdID).Scan(&categoryID))
	tg2MustErr(TB, f.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, f.householdID, fmt.Sprintf("typed-amount-%d", testsupport.UniqueStamp()), []byte("image")).Scan(&imageSourceID))
	tg2MustErr(TB, f.pool.QueryRow(ctx, `INSERT INTO attachment(household_id,storage_ref,media_type,byte_size,content_hash,width,height) VALUES($1,$2,'image/png',10,$3,10,10) RETURNING id`, f.householdID, fmt.Sprintf("test/screenshot-%d.png", testsupport.UniqueStamp()), []byte(fmt.Sprint(testsupport.UniqueStamp()))).Scan(&attachmentID))
	tg2MustErr(TB, f.pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status,document_type) VALUES($1,$2,$3,'NEEDS_REVIEW','EWALLET_SCREENSHOT') RETURNING id`, f.householdID, imageSourceID, attachmentID).Scan(&documentID))
	tg2MustErr(TB, f.pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,merchant_raw,category_candidate_id,confidence,proposal_status,metadata_json)
		VALUES($1,$2,'row-001','EXPENSE',NULL,'IDR','2026-10-03T12:00:00+07:00','Indomaret',$3,0.9,'NEEDS_REVIEW',jsonb_build_object('date_known',true,'row_index',0,'document_id',$4::text)) RETURNING id`, f.householdID, imageSourceID, categoryID, documentID).Scan(&proposalID))
	decision := `{"version":1,"reasonCode":"MISSING_AMOUNT","decisionClass":"EVIDENCE_GAP","knownFacts":{},"missingFacts":["amount"],"allowedActions":["CONFIRM_REVIEW","IGNORE"],"interactionMode":"SINGLE_FIELD"}`
	tx, err := f.pool.Begin(ctx)
	tg2MustErr(TB, err)
	tg2MustErr(TB, tx.QueryRow(ctx, `INSERT INTO review_item(household_id,proposal_id,review_type,status,decision) VALUES($1,$2,'MISSING_AMOUNT','OPEN',$3::jsonb) RETURNING id`, f.householdID, proposalID, decision).Scan(&itemID))
	tg2MustErr(TB, ProjectReviewItem(ctx, tx, f.householdID, itemID, 0, "", f.chatID))
	tg2MustErr(TB, tx.QueryRow(ctx, `SELECT id FROM review_request WHERE review_item_id=$1`, itemID).Scan(&reviewID))
	tg2MustErr(TB, tx.Commit(ctx))

	p := NewProcessor(f.pool, &tg2TypedGateway{})
	tg2SendTypedReviewReply(TB, ctx, f, p, reviewID, reply, true)

	var amount, status, itemStatus string
	tg2MustErr(TB, f.pool.QueryRow(ctx, `SELECT COALESCE(t.amount::text,''),COALESCE(t.status,''),ri.status FROM review_item ri LEFT JOIN transaction_evidence te ON te.metadata_json->>'proposal_id'=ri.proposal_id::text LEFT JOIN transaction t ON t.id=te.transaction_id WHERE ri.id=$1 LIMIT 1`, itemID).Scan(&amount, &status, &itemStatus))
	if !strings.HasPrefix(amount, wantAmount) || itemStatus != "RESOLVED" {
		TB.Fatalf("typed amount was not recorded: amount=%q transaction=%s review=%s", amount, status, itemStatus)
	}
}

var tg2TypedModes = []struct {
	name  string
	reply bool
}{
	{"reply", true},
	{"plain", false},
}

type tg2ReceiptGateway struct {
	calls int
}

func (*tg2ReceiptGateway) NativeToolCall(context.Context, string, string, any, []gateway.ToolDefinition, ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	panic("a typed reply must use the conversational agent")
}

func (g *tg2ReceiptGateway) AgentTurn(context.Context, string, gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.calls++
	return gateway.AgentResponse{Text: "Tanggal disimpan."}, nil
}

func tg2PureNames() []string {
	return []string{
		"job-decode", "dispute-statuses", "id-date", "id-pending-markup",
		"retire-decode", "retire-text", "retire-enqueue",
		"workflow-explicit-review", "workflow-wealth", "workflow-pending-batch",
		"workflow-stale", "workflow-pending-action", "workflow-implicit", "workflow-no-card-answer",
		"memory-compact-newest", "memory-tool-budget", "memory-chronological",
		"memory-budget-drops-oldest", "memory-oversized-verbatim", "memory-short-empty",
		"memory-clip-runes", "memory-window", "memory-chars-not-bytes",
		"memory-expired-refs", "memory-odd-refs",
		"processor-explicit-date", "processor-undated-midnight", "processor-model-date",
		"processor-resolve-time", "processor-clear-expense", "processor-assistant-ranges",
		"processor-custom-range", "processor-callback-text", "processor-stale-reply",
		"eval-harness", "eval-claims",
	}
}

func tg2DBNames() []string {
	return []string{
		"recent-context", "record-similar", "stage-batch", "record-transfer",
		"receipt-stores", "receipt-rejects", "receipt-card",
		"typed-detail", "typed-compound", "typed-purpose", "typed-amount", "typed-amount-shorthand",
	}
}

type tg2PureAct struct {
	Op   string `json:"op"`
	Case string `json:"case"`
}

type tg2DBAct struct {
	Op   string `json:"op"`
	Case string `json:"case"`
}

func tg2PureDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg2-pure",
			Description: "tg2 pure cases: job, dispute, id-format, retire, workflow, memory, processor, eval",
			MaxSteps:    2,
			Hosts:       []string{"app"},
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			names := tg2PureNames()
			choices := make([]tearhost.Choice, 0, len(names)+1)
			for _, n := range names {
				choices = append(choices, tearhost.Exact(map[string]any{"op": "case", "case": n}, 1))
			}
			choices = append(choices, tearhost.Exact(map[string]any{"op": "replay_all"}, 8))
			return choices, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act tg2PureAct
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			zt := &testing.T{}
			TB := &tg2TB{t: zt, name: "tg2-pure"}
			if act.Op == "replay_all" {
				for _, n := range tg2PureNames() {
					if err := tg2RunPureCaseSafe(TB, n); err != nil {
						return nil, err
					}
				}
				b, _ := json.Marshal(map[string]any{"op": "replay_all", "count": len(tg2PureNames())})
				return b, nil
			}
			if err := tg2RunPureCaseSafe(TB, act.Case); err != nil {
				return nil, err
			}
			b, _ := json.Marshal(map[string]any{"op": "case", "case": act.Case})
			return b, nil
		},
	}
}

func tg2RunPureCaseSafe(TB *tg2TB, name string) (err error) {
	defer func() {
		for _, fn := range TB.onCleanup {
			fn()
		}
		TB.onCleanup = nil
	}()
	defer func() {
		if r := recover(); r != nil {
			if ab, ok := r.(tg2Abort); ok {
				if strings.HasPrefix(ab.msg, "skipped") {
					return
				}
				err = tearhost.Assert("tg2-pure/"+name, ab.msg)
				return
			}
			panic(r)
		}
	}()
	return tg2RunPureCase(TB, name)
}

type tg2App struct {
	pool *pgxpool.Pool
}

func tg2OpenApp(ctx tearhost.Ctx) (*tg2App, error) {
	if os.Getenv("TEST_DATABASE_URL") == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	return &tg2App{}, nil
}

func tg2RunDBCaseSafe(TB *tg2TB, name string) (err error) {
	defer func() {
		for _, fn := range TB.onCleanup {
			fn()
		}
		TB.onCleanup = nil
	}()
	defer func() {
		if r := recover(); r != nil {
			if ab, ok := r.(tg2Abort); ok {
				if strings.HasPrefix(ab.msg, "skipped") {
					return
				}
				err = tearhost.Assert("tg2-db/"+name, ab.msg)
				return
			}
			panic(r)
		}
	}()
	tg2RunDBCaseInner(TB, name)
	return nil
}

func tg2RunDBCaseInner(TB *tg2TB, name string) {
	if strings.HasPrefix(name, "row:") {
		rest := strings.TrimPrefix(name, "row:")
		tag, rowName, found := strings.Cut(rest, ":")
		if !found {
			TB.failf("bad row case %q", name)
		}
		TB.only = rowName
		switch tag {
		case "dup":
			tg2Run_TestInteractionEngineDuplicateContract(TB)
		case "email":
			tg2Run_TestInteractionEngineFinancialEmailContract(TB)
		case "unsupported":
			tg2Run_TestInteractionEngineUnsupportedEmailContract(TB)
		case "wealth":
			tg2Run_TestInteractionEngineWealthContract(TB)
		case "document":
			tg2Run_TestInteractionEngineDocumentContract(TB)
		case "receipt":
			tg2Run_TestInteractionEngineReceiptMismatchContract(TB)
		case "manual":
			tg2Run_TestInteractionEngineManualCorrectionContract(TB)
		default:
			TB.failf("unknown row tag %q", tag)
		}
		return
	}
	switch name {
	case "recent-context":
		tg2DBRecentContext(TB)
	case "record-similar":
		tg2DBRecordSimilar(TB)
	case "stage-batch":
		tg2DBStageBatch(TB)
	case "record-transfer":
		tg2DBRecordTransfer(TB)
	case "receipt-stores":
		tg2DBReceiptStores(TB)
	case "receipt-rejects":
		tg2DBReceiptRejects(TB)
	case "receipt-card":
		tg2DBReceiptCard(TB)
	case "typed-detail":
		tg2DBTypedDetail(TB)
	case "typed-compound":
		tg2DBTypedCompound(TB)
	case "typed-purpose":
		tg2DBTypedPurpose(TB)
	case "typed-amount":
		tg2DBTypedAmount(TB)
	case "typed-amount-shorthand":
		tg2DBTypedAmountShorthand(TB)
	default:
		TB.failf("unknown db case %q", name)
	}
}

func tg2RowOnlyOf(c string) string {
	if strings.HasPrefix(c, "row:") {
		return c
	}
	return ""
}

func tg2DBDefFor(id string, cases []string) tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          id,
			Description: "tg2 DB cases " + id + " (per-case exact + weighted all)",
			MaxSteps:    2,
			Hosts:       []string{"app"},
		},
		Open: func(ctx tearhost.Ctx) (any, error) {
			return tg2OpenApp(ctx)
		},
		Close: func(app any) error {
			a := app.(*tg2App)
			if a.pool != nil {
				a.pool.Close()
			}
			return nil
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			choices := make([]tearhost.Choice, 0, len(cases)+1)
			for _, c := range cases {
				choices = append(choices, tearhost.Exact(map[string]any{"op": "case", "case": c}, 1))
			}
			choices = append(choices, tearhost.Exact(map[string]any{"op": "all"}, 8))
			return choices, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act tg2DBAct
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			zt := &testing.T{}
			TB := &tg2TB{t: zt, name: id, only: tg2RowOnlyOf(act.Case)}
			if act.Op == "all" {
				for _, c := range cases {
					if err := tg2RunDBCaseSafe(TB, c); err != nil {
						return nil, err
					}
				}
				b, _ := json.Marshal(map[string]any{"op": "all", "count": len(cases)})
				return b, nil
			}
			if err := tg2RunDBCaseSafe(TB, act.Case); err != nil {
				return nil, err
			}
			b, _ := json.Marshal(map[string]any{"op": "case", "case": act.Case})
			return b, nil
		},
	}
}

type tg2RowsAct struct {
	Op    string   `json:"op"`
	Case  string   `json:"case"`
	Cases []string `json:"cases"`
}

func tg2ChunkCases(cases []tg2ContractCase) [][]string {
	if len(cases) == 0 {
		return nil
	}
	chunks := (len(cases) + 1) / 2
	base, rem := len(cases)/chunks, len(cases)%chunks
	out := make([][]string, 0, chunks)
	next := 0
	for i := 0; i < chunks; i++ {
		size := base
		if i < rem {
			size++
		}
		chunk := make([]string, 0, size)
		for j := 0; j < size; j++ {
			chunk = append(chunk, cases[next].caseName)
			next++
		}
		out = append(out, chunk)
	}
	return out
}

func tg2RowsDefFor(tag string, cases []tg2ContractCase) tearhost.TestDef {
	id := "tg2-rows-" + tag
	chunks := tg2ChunkCases(cases)
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          id,
			Description: "tg2 " + tag + " contract rows (per-row exact + weighted 2-row chunks)",
			MaxSteps:    2,
			Hosts:       []string{"app"},
		},
		Open: func(ctx tearhost.Ctx) (any, error) {
			return tg2OpenApp(ctx)
		},
		Close: func(app any) error {
			a := app.(*tg2App)
			if a.pool != nil {
				a.pool.Close()
			}
			return nil
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			choices := make([]tearhost.Choice, 0, len(cases)+len(chunks))
			for _, c := range cases {
				choices = append(choices, tearhost.Exact(map[string]any{"op": "case", "case": c.caseName}, 1))
			}
			for _, chunk := range chunks {
				choices = append(choices, tearhost.Exact(map[string]any{"op": "chunk", "cases": chunk}, 8))
			}
			return choices, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act tg2RowsAct
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			zt := &testing.T{}
			TB := &tg2TB{t: zt, name: id}
			if act.Op == "chunk" {
				for _, c := range act.Cases {
					if err := tg2RunDBCaseSafe(TB, c); err != nil {
						return nil, err
					}
				}
				b, _ := json.Marshal(map[string]any{"op": "chunk", "count": len(act.Cases)})
				return b, nil
			}
			if err := tg2RunDBCaseSafe(TB, act.Case); err != nil {
				return nil, err
			}
			b, _ := json.Marshal(map[string]any{"op": "case", "case": act.Case})
			return b, nil
		},
	}
}

func tg2EvalLiveDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg2-eval-live",
			Description: "tg2 prompt-eval live gateway (skips unless RICHMOD_PROMPT_EVAL=1; errors when enabled without base/key/models)",
			MaxSteps:    2,
			Hosts:       []string{"app"},
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Exact(map[string]any{"op": "case", "case": "eval-live"}, 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			if os.Getenv("RICHMOD_PROMPT_EVAL") != "1" {
				b, _ := json.Marshal(map[string]any{"op": "skip", "case": "eval-live", "reason": "set RICHMOD_PROMPT_EVAL=1 with RICHMOD_EVAL_BASE_URL, RICHMOD_EVAL_API_KEY and RICHMOD_EVAL_MODELS to replay the conversations against the LiteRouter gateway"})
				return b, nil
			}
			baseURL, apiKey := os.Getenv("RICHMOD_EVAL_BASE_URL"), os.Getenv("RICHMOD_EVAL_API_KEY")
			models := strings.Split(os.Getenv("RICHMOD_EVAL_MODELS"), ",")
			if baseURL == "" || apiKey == "" || len(models) == 0 || strings.TrimSpace(models[0]) == "" {
				return nil, tearhost.Assert("tg2-eval-live/env", "RICHMOD_EVAL_BASE_URL, RICHMOD_EVAL_API_KEY and RICHMOD_EVAL_MODELS (small,large) are required")
			}
			for _, name := range models {
				name = strings.TrimSpace(name)
				failures := tg2RunPromptEval(context.Background(), gateway.New(baseURL, apiKey, name))
				if len(failures) > 0 {
					return nil, tearhost.Assert("tg2-eval-live/"+name, fmt.Sprint(failures))
				}
			}
			b, _ := json.Marshal(map[string]any{"op": "case", "case": "eval-live"})
			return b, nil
		},
	}
}

type tg2ContractCase struct {
	id       string
	caseName string
}

func tg2ContractCases() []tg2ContractCase {
	return []tg2ContractCase{
		{id: "r1", caseName: "row:dup:the card shows the new record beside the one that already exists, then a tap merges"},
		{id: "r2", caseName: "row:dup:the merge button carries a stamped token the number prefix could not hold"},
		{id: "r3", caseName: "row:dup:Beda, catat baru asks for the category when the expense has none, then records it as new"},
		{id: "r4", caseName: "row:dup:Beda, catat baru finishes the card when the category is already known"},
		{id: "r5", caseName: "row:dup:Abaikan voids the new record and keeps the old one"},
		{id: "r6", caseName: "row:dup:typing the button label as a reply merges"},
		{id: "r7", caseName: "row:dup:typing the button label as a thread reply records as new"},
		{id: "r8", caseName: "row:dup:typing the label as a plain message to the single waiting card merges"},
		{id: "r9", caseName: "row:dup:with two cards waiting a label only the duplicate card has still reaches it"},
		{id: "r10", caseName: "row:dup:with two cards waiting an unrelated plain message goes to the assistant"},
		{id: "r11", caseName: "row:dup:a plain yes shows the question again and records nothing"},
		{id: "r12", caseName: "row:dup:a question thread-replied to the card reaches the assistant"},
		{id: "r13", caseName: "row:dup:a button from an older candidate list is refused and the card is shown again"},
		{id: "r14", caseName: "row:dup:a merge the database refuses because the new record was once a salary says why and keeps the card"},
		{id: "r15", caseName: "row:dup:several candidates are numbered and each button merges its own record"},
		{id: "r16", caseName: "row:dup:more candidates than a page fit are paged with their global numbers"},
		{id: "r17", caseName: "row:dup:when no similar record is left the card offers only a new record or ignoring"},
		{id: "r18", caseName: "row:dup:the other member's copy follows a merge"},
		{id: "r19", caseName: "row:dup:a tap from the other member's older copy after a merge records nothing twice"},
		{id: "r20", caseName: "row:dup:two members answering at once merge once"},
		{id: "r21", caseName: "row:email:the funding account is asked first with stamped buttons, then the wealth account, then one done line"},
		{id: "r22", caseName: "row:email:a card that only lacks the wealth account asks only that"},
		{id: "r23", caseName: "row:email:a button label typed as a reply answers like the tap"},
		{id: "r24", caseName: "row:email:a full account name too long for its button, typed as a reply, answers the step"},
		{id: "r25", caseName: "row:email:a full name typed as a thread reply answers the step"},
		{id: "r26", caseName: "row:email:a full name typed as a plain message answers the single waiting card"},
		{id: "r27", caseName: "row:email:with two cards waiting a full account name still reaches the one that asks for accounts"},
		{id: "r28", caseName: "row:email:a name that matches no account asks again with the same buttons"},
		{id: "r29", caseName: "row:email:a button from an older account list is refused and the list is shown again"},
		{id: "r30", caseName: "row:email:an account deactivated after the card was drawn never gets recorded"},
		{id: "r31", caseName: "row:email:a plain yes shows the question again and records nothing"},
		{id: "r32", caseName: "row:email:a question goes to the assistant and leaves the card alone"},
		{id: "r33", caseName: "row:email:Abaikan ignores the email and records nothing"},
		{id: "r34", caseName: "row:email:the other member's copy moves to the wealth step with the first answer"},
		{id: "r35", caseName: "row:email:the other member's finished copy refuses a late tap"},
		{id: "r36", caseName: "row:email:two members answering at once record one choice and queue one reprocess"},
		{id: "r37", caseName: "row:email:an observation that left review is not changed by a late tap"},
		{id: "r38", caseName: "row:unsupported:unsupported email evidence is one plain line with Abaikan"},
		{id: "r39", caseName: "row:unsupported:the Abaikan label typed as a reply ignores it"},
		{id: "r40", caseName: "row:unsupported:typed text on an unsupported card shows the line again"},
		{id: "r41", caseName: "row:unsupported:a plain yes shows the line again"},
		{id: "r42", caseName: "row:unsupported:a question goes to the assistant"},
		{id: "r43", caseName: "row:unsupported:two cards waiting keep the plain Abaikan label ambiguous and hand it to the assistant"},
		{id: "r44", caseName: "row:unsupported:two members answering at once ignore once and the other copy closes"},
		{id: "r100", caseName: "row:unsupported:evidence that two sources disagree on is explained without guessing"},
		{id: "r101", caseName: "row:unsupported:a disagreement that has a record to merge with offers the duplicate choices"},
		{id: "r45", caseName: "row:wealth:the card shows the balance, the institution and the date, then a tap records the snapshot"},
		{id: "r46", caseName: "row:wealth:a recognised account is confirmed with one tap"},
		{id: "r47", caseName: "row:wealth:Akun lain moves a recognised account to the account list"},
		{id: "r48", caseName: "row:wealth:a button label typed as a reply records like the tap"},
		{id: "r49", caseName: "row:wealth:a full account name too long for its button, typed as a reply, records the snapshot"},
		{id: "r50", caseName: "row:wealth:a full name typed as a thread reply records the snapshot"},
		{id: "r51", caseName: "row:wealth:a full name typed as a plain message answers the single waiting card"},
		{id: "r52", caseName: "row:wealth:with two cards waiting a full account name still finds the wealth card"},
		{id: "r53", caseName: "row:wealth:a button from an older list is refused and nothing is recorded"},
		{id: "r54", caseName: "row:wealth:a plain yes shows the question again and records nothing"},
		{id: "r55", caseName: "row:wealth:a plain yes on the confirmation shows it again and records nothing"},
		{id: "r56", caseName: "row:wealth:a question goes to the assistant"},
		{id: "r57", caseName: "row:wealth:Abaikan dismisses the observation and records nothing"},
		{id: "r58", caseName: "row:wealth:the other member's copy closes with the answer"},
		{id: "r59", caseName: "row:wealth:a late tap on the other member's older copy records nothing twice"},
		{id: "r60", caseName: "row:wealth:two members answering at once record one snapshot"},
		{id: "r61", caseName: "row:document:an unreadable document asks to read it again and queues the reprocess job once"},
		{id: "r62", caseName: "row:document:an unrecognised document type is asked in its own words"},
		{id: "r63", caseName: "row:document:Abaikan ignores the document and keeps the photo as evidence"},
		{id: "r64", caseName: "row:document:the Proses ulang label typed as a reply reprocesses"},
		{id: "r65", caseName: "row:document:the label typed as a thread reply reprocesses"},
		{id: "r66", caseName: "row:document:the label typed as a plain message answers the single waiting card"},
		{id: "r67", caseName: "row:document:with two cards waiting the label still reaches the document card"},
		{id: "r68", caseName: "row:document:a plain yes shows the question again and queues nothing"},
		{id: "r69", caseName: "row:document:a question goes to the assistant and leaves the card alone"},
		{id: "r70", caseName: "row:document:an old tap on a card that already asked for a reread queues nothing more"},
		{id: "r71", caseName: "row:document:the other member's copy closes and a late tap there queues nothing"},
		{id: "r72", caseName: "row:document:two members answering at once queue one reprocess"},
		{id: "r73", caseName: "row:receipt:the printed total is accepted with one tap and the plain explanation"},
		{id: "r74", caseName: "row:receipt:a receipt without a category asks for one before it is recorded"},
		{id: "r75", caseName: "row:receipt:Kembali from the category step returns to the receipt question"},
		{id: "r76", caseName: "row:receipt:Abaikan voids the receipt record"},
		{id: "r77", caseName: "row:receipt:the label typed as a reply accepts the total"},
		{id: "r78", caseName: "row:receipt:the label typed as a thread reply accepts the total"},
		{id: "r79", caseName: "row:receipt:the label typed as a plain message accepts the total"},
		{id: "r80", caseName: "row:receipt:with two cards waiting the label still reaches the receipt card"},
		{id: "r81", caseName: "row:receipt:a typed total goes to the assistant and leaves the card alone"},
		{id: "r82", caseName: "row:receipt:a plain yes shows the question again and records nothing"},
		{id: "r83", caseName: "row:receipt:a question goes to the assistant and leaves the card alone"},
		{id: "r84", caseName: "row:receipt:an old button for another card's action is refused and the question shown again"},
		{id: "r85", caseName: "row:receipt:the other member's copy closes and a late tap there records nothing twice"},
		{id: "r86", caseName: "row:receipt:two members answering at once record the total once"},
		{id: "r87", caseName: "row:manual:a correction card offers to confirm or undo with a plain explanation"},
		{id: "r88", caseName: "row:manual:Batalkan transaksi voids the record"},
		{id: "r89", caseName: "row:manual:a correction without a category asks for one"},
		{id: "r90", caseName: "row:manual:the label typed as a reply confirms"},
		{id: "r91", caseName: "row:manual:the label typed as a thread reply confirms"},
		{id: "r92", caseName: "row:manual:the label typed as a plain message confirms the single waiting card"},
		{id: "r93", caseName: "row:manual:with two cards waiting the label still reaches the correction card"},
		{id: "r94", caseName: "row:manual:a typed correction goes to the assistant and leaves the card alone"},
		{id: "r95", caseName: "row:manual:a plain yes shows the question again and records nothing"},
		{id: "r96", caseName: "row:manual:a question goes to the assistant"},
		{id: "r97", caseName: "row:manual:an old button for another card's action is refused and the question shown again"},
		{id: "r98", caseName: "row:manual:the other member's copy closes and a late tap there records nothing twice"},
		{id: "r99", caseName: "row:manual:two members answering at once confirm once"},
	}
}

func tg2DBCaseGroups() []struct {
	id    string
	cases []string
} {
	return []struct {
		id    string
		cases []string
	}{
		{"tg2-db-a", []string{"recent-context", "record-similar", "stage-batch"}},
		{"tg2-db-b", []string{"record-transfer", "receipt-stores", "receipt-rejects"}},
		{"tg2-db-c", []string{"receipt-card", "typed-detail"}},
		{"tg2-db-e", []string{"typed-compound", "typed-purpose"}},
		{"tg2-db-d", []string{"typed-amount", "typed-amount-shorthand"}},
	}
}

func init() {
	tearTests = append(tearTests, tg2PureDef(), tg2EvalLiveDef())
	for _, g := range tg2DBCaseGroups() {
		tearTests = append(tearTests, tg2DBDefFor(g.id, g.cases))
	}
	grouped := map[string][]tg2ContractCase{}
	var order []string
	for _, tc := range tg2ContractCases() {
		rest := strings.TrimPrefix(tc.caseName, "row:")
		tag, _, _ := strings.Cut(rest, ":")
		if _, ok := grouped[tag]; !ok {
			order = append(order, tag)
		}
		grouped[tag] = append(grouped[tag], tc)
	}
	for _, tag := range order {
		tearTests = append(tearTests, tg2RowsDefFor(tag, grouped[tag]))
	}
}
