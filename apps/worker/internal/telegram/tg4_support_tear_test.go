package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/plainlabel"
)

type tg4Env struct {
	pool        *pgxpool.Pool
	householdID string
	userID      string
	sourceID    string
	chatID      int64
	update      telegramUpdate
	state       *agentState
	ctx         context.Context
}

func tg4DBURL() string { return os.Getenv("TEST_DATABASE_URL") }

func tg4NewEnv(ctx context.Context, trial testsupport.Trial) (*tg4Env, error) {
	url := tg4DBURL()
	if url == "" {
		url = "postgres://family_finance_test:test-only-password@127.0.0.1:55432/family_finance_test?sslmode=disable"
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 2
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	stamp := trial.Stamp
	if stamp == 0 {
		stamp = 1
	}
	chatID := stamp
	e := &tg4Env{pool: pool, chatID: chatID, ctx: ctx}
	if err := pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("tg4-%s", trial.Household)).Scan(&e.householdID); err != nil {
		pool.Close()
		return nil, err
	}
	if err := pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("tg4-%s-%d@example.test", trial.Prefix, time.Now().UnixNano())).Scan(&e.userID); err != nil {
		pool.Close()
		return nil, err
	}
	if _, err := pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, e.householdID, e.userID); err != nil {
		pool.Close()
		return nil, err
	}
	if _, err := pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, chatID, e.householdID, e.userID); err != nil {
		pool.Close()
		return nil, err
	}
	if err := pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED') RETURNING id`, e.householdID, fmt.Sprintf("tg4-src-%d", stamp), []byte(fmt.Sprintf("tg4-src-%d", stamp))).Scan(&e.sourceID); err != nil {
		pool.Close()
		return nil, err
	}
	e.update.Message.From.ID = chatID
	e.update.Message.Chat.ID = chatID
	e.update.Message.MessageID = 1
	e.state = &agentState{SourceEventID: e.sourceID, HouseholdID: e.householdID, Update: e.update, Now: time.Now().In(jakartaLocation()), ModelPhases: 1}
	return e, nil
}

func (e *tg4Env) close() error {
	if e.pool != nil {
		e.pool.Close()
	}
	return nil
}

func (e *tg4Env) count(query string, args ...any) (int, error) {
	var n int
	err := e.pool.QueryRow(e.ctx, query, args...).Scan(&n)
	return n, err
}

func (e *tg4Env) scan1(query string, args ...any) (string, error) {
	var s string
	err := e.pool.QueryRow(e.ctx, query, args...).Scan(&s)
	return s, err
}

func (e *tg4Env) lastReply() (string, error) {
	var text string
	err := e.pool.QueryRow(e.ctx, `SELECT COALESCE((SELECT payload_json->>'text' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND NOT payload_json ? 'review_request_id' ORDER BY created_at DESC,id DESC LIMIT 1),'')`, e.chatID).Scan(&text)
	return text, err
}

func (e *tg4Env) seedCategory(slug, name string) (string, error) {
	var id string
	err := e.pool.QueryRow(e.ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,$2,$3) RETURNING id`, e.householdID, name, slug).Scan(&id)
	return id, err
}

func (e *tg4Env) seedSourceEvent(label string, payload string) (string, error) {
	var id string
	if err := e.pool.QueryRow(e.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_CALLBACK',$2,now(),$3,'RECEIVED') RETURNING id`, e.householdID, label, []byte(payload)).Scan(&id); err != nil {
		return "", err
	}
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2)`, id, payload); err != nil {
		return "", err
	}
	return id, nil
}

var tg4TurnSeq atomic.Int64

func (e *tg4Env) runTurn(p *Processor, text string, replyTo int64) (string, error) {
	n := tg4TurnSeq.Add(1)
	update := e.update
	update.Message.Text = text
	update.Message.MessageID = 9000 + n
	if replyTo != 0 {
		update.Message.ReplyToMessage = replyToMessage(replyTo)
	}
	raw, err := json.Marshal(update)
	if err != nil {
		return "", err
	}
	stamp := testsupport.UniqueStamp()
	var sourceID string
	if err := e.pool.QueryRow(e.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED') RETURNING id`, e.householdID, fmt.Sprintf("tg4-turn-%d-%d", stamp, n), []byte(fmt.Sprintf("tg4-turn-%d-%d", stamp, n))).Scan(&sourceID); err != nil {
		return "", err
	}
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, sourceID, string(raw)); err != nil {
		return "", err
	}
	return sourceID, p.ProcessAgent(e.ctx, sourceID)
}

func (e *tg4Env) seedText(text string, messageID, replyTo int64) (string, error) {
	update := e.update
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
	if err := e.pool.QueryRow(e.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_message_id,telegram_chat_id) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED',$4,$5) RETURNING id`, e.householdID, fmt.Sprintf("tg4-seed-%d-%d", stamp, messageID), []byte(fmt.Sprintf("tg4-seed-%d-%d", stamp, messageID)), messageID, e.chatID).Scan(&sourceID); err != nil {
		return "", err
	}
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, sourceID, string(raw)); err != nil {
		return "", err
	}
	return sourceID, nil
}

func tg4CreateReview(e *tg4Env, amount string, messageID int64) (string, string, error) {
	var transactionID, itemID, reviewID string
	if err := e.pool.QueryRow(e.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,description,created_by_user_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',$2,'IDR',now(),'binding test',$3) RETURNING id`, e.householdID, amount, e.userID).Scan(&transactionID); err != nil {
		return "", "", err
	}
	if err := e.pool.QueryRow(e.ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, e.householdID, transactionID).Scan(&itemID); err != nil {
		return "", "", err
	}
	if err := e.pool.QueryRow(e.ctx, `INSERT INTO review_request(household_id,review_item_id,transaction_id,review_type,status,telegram_chat_id) VALUES($1,$2,$3,'AMBIGUOUS_CATEGORY','OPEN',$4) RETURNING id`, e.householdID, itemID, transactionID, e.chatID).Scan(&reviewID); err != nil {
		return "", "", err
	}
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_CATEGORY')`, reviewID); err != nil {
		return "", "", err
	}
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,$3)`, reviewID, e.chatID, messageID); err != nil {
		return "", "", err
	}
	return reviewID, transactionID, nil
}

func tg4RequireCategoryStep(e *tg4Env, reviewID string) error {
	_, err := e.pool.Exec(e.ctx, `UPDATE review_item SET decision=jsonb_set(decision,'{missingFacts}','["category"]'::jsonb) WHERE id=(SELECT review_item_id FROM review_request WHERE id=$1)`, reviewID)
	return err
}

type tg4EvidenceSeed struct {
	documentID, sourceID, attachmentID, transactionID, reviewItemID string
}

func tg4SeedEvidence(e *tg4Env, label string, o evidenceSeedOptions) (tg4EvidenceSeed, error) {
	var s tg4EvidenceSeed
	stamp := testsupport.UniqueStamp()
	if err := e.pool.QueryRow(e.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_message_id,telegram_chat_id) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSED',NULLIF($4::bigint,0),CASE WHEN $4::bigint>0 THEN $5::bigint END) RETURNING id`, e.householdID, fmt.Sprintf("tg4-ev-%s-%d", label, stamp), []byte(fmt.Sprintf("tg4-ev-%s-%d", label, stamp)), o.messageID, e.chatID).Scan(&s.sourceID); err != nil {
		return s, err
	}
	payload, _ := json.Marshal(map[string]any{"caption": o.caption, "telegram_user_id": e.chatID})
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2)`, s.sourceID, string(payload)); err != nil {
		return s, err
	}
	if err := e.pool.QueryRow(e.ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',3,1,1,$3) RETURNING id`, e.householdID, []byte(fmt.Sprintf("tg4-hash-%s-%d", label, stamp)), fmt.Sprintf("tg4/%s-%d.jpg", label, stamp)).Scan(&s.attachmentID); err != nil {
		return s, err
	}
	if err := e.pool.QueryRow(e.ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'RECEIPT','EXTRACTED') RETURNING id`, e.householdID, s.sourceID, s.attachmentID).Scan(&s.documentID); err != nil {
		return s, err
	}
	if o.amount != "" {
		if _, err := e.pool.Exec(e.ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,transaction_at,merchant_raw,description,confidence,proposal_status) VALUES($1,$2,'EXPENSE',$3,now(),$4,'belanja',0.9,'NEEDS_REVIEW')`, e.householdID, s.sourceID, o.amount, o.merchant); err != nil {
			return s, err
		}
	}
	if o.linkTransaction {
		var categoryID string
		if err := e.pool.QueryRow(e.ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,$2,$3) RETURNING id`, e.householdID, "Dining "+label, "tg4-dining-"+label).Scan(&categoryID); err != nil {
			return s, err
		}
		if err := e.pool.QueryRow(e.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,category_id,created_by_user_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',$2,'IDR',now(),$3,$4,now()) RETURNING id`, e.householdID, o.amount, categoryID, e.userID).Scan(&s.transactionID); err != nil {
			return s, err
		}
		if _, err := e.pool.Exec(e.ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'RECEIPT_IMAGE')`, s.transactionID, s.sourceID); err != nil {
			return s, err
		}
	}
	return s, nil
}

func tg4LinkReceiptReview(e *tg4Env, ev tg4EvidenceSeed, cardMessageID int64) (string, error) {
	reviewID, transactionID, err := tg4CreateReview(e, "125000", cardMessageID)
	if err != nil {
		return "", err
	}
	_, err = e.pool.Exec(e.ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'RECEIPT_IMAGE')`, transactionID, ev.sourceID)
	return reviewID, err
}

type tg4Capturing struct {
	requests []gateway.AgentRequest
	script   []gateway.AgentResponse
	err      error
	respond  func(call int, request gateway.AgentRequest) gateway.AgentResponse
}

func (g *tg4Capturing) NativeToolCall(context.Context, string, string, any, []gateway.ToolDefinition, ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	return gateway.ToolCall{}, gateway.Metadata{}, fmt.Errorf("tg4 evidence turns use the conversational agent path")
}

func (g *tg4Capturing) AgentTurn(_ context.Context, _ string, request gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.requests = append(g.requests, request)
	if g.err != nil {
		return gateway.AgentResponse{}, g.err
	}
	if g.respond != nil {
		return g.respond(len(g.requests)-1, request), nil
	}
	if len(g.requests) <= len(g.script) {
		return g.script[len(g.requests)-1], nil
	}
	return gateway.AgentResponse{Text: "Baik."}, nil
}

func (g *tg4Capturing) turnContext(call int) (map[string]any, error) {
	if len(g.requests) <= call {
		return nil, fmt.Errorf("model called %d times, wanted call %d", len(g.requests), call)
	}
	content, _ := g.requests[call].Content.(map[string]any)
	turn, _ := content["turn_context"].(map[string]any)
	if turn == nil {
		return nil, fmt.Errorf("request %d has no turn_context", call)
	}
	return turn, nil
}

func (g *tg4Capturing) toolNames(call int) map[string]bool {
	names := map[string]bool{}
	if call < len(g.requests) {
		for _, tool := range g.requests[call].Tools {
			names[tool.Name] = true
		}
	}
	return names
}

func tg4Fail(name string, observed, expected any) error {
	return tearhost.ExpectEqual(name, observed, expected)
}

func tg4True(name string, cond bool) error {
	if !cond {
		return tearhost.Assert(name, "condition false")
	}
	return nil
}

func tg4Contains(name, hay, needle string) error {
	if !strings.Contains(hay, needle) {
		return tearhost.Assert(name, fmt.Sprintf("%q does not contain %q", hay, needle))
	}
	return nil
}

func tg4NotContains(name, hay, needle string) error {
	if strings.Contains(hay, needle) {
		return tearhost.Assert(name, fmt.Sprintf("%q contains forbidden %q", hay, needle))
	}
	return nil
}

var tg4MsgSeq atomic.Int64

func tg4NextMessageID() int64 { return 31000 + tg4MsgSeq.Add(1) }

func tg4InteractionSources(e *tg4Env, action string) ([]string, error) {
	rows, err := e.pool.Query(e.ctx, `SELECT COALESCE(source_type,'') FROM product_telemetry_event WHERE household_id=$1 AND event_type='INTERACTION' AND action=$2 ORDER BY occurred_at,id`, e.householdID, action)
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
	return out, rows.Err()
}

type tg4FakeBot struct {
	bot    *Bot
	server *httptest.Server
}

func tg4NewFakeBot(respond func(method string) (int, string)) (*tg4FakeBot, error) {
	fake := &tg4FakeBot{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&map[string]any{})
		status, response := http.StatusOK, `{"ok":true,"result":true}`
		if respond != nil {
			status, response = respond(strings.TrimPrefix(r.URL.Path, "/bottoken/"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(response))
	}))
	fake.server = server
	bot := NewBot("token")
	bot.base = server.URL
	fake.bot = bot
	return fake, nil
}

func (f *tg4FakeBot) close() { f.server.Close() }

type tg4PoolApp struct {
	pool       *pgxpool.Pool
	ctx        context.Context
	tearCtx    tearhost.Ctx
	hasTearCtx bool
}

func tg4OpenPoolCtx(tearCtx tearhost.Ctx) (*tg4PoolApp, error) {
	url := tg4DBURL()
	if url == "" {
		url = "postgres://family_finance_test:test-only-password@127.0.0.1:55432/family_finance_test?sslmode=disable"
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 2
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		return nil, err
	}
	return &tg4PoolApp{pool: pool, ctx: context.Background(), tearCtx: tearCtx, hasTearCtx: true}, nil
}

func tg4OpenPool() (*tg4PoolApp, error) {
	return tg4OpenPoolCtx(tearhost.Ctx{})
}

func tg4TrialFor(app *tg4PoolApp, label string) testsupport.Trial {
	return testsupport.NewTrial(app.tearCtx, label)
}

func (a *tg4PoolApp) close() error {
	if a.pool != nil {
		a.pool.Close()
	}
	return nil
}

type tg4Picker struct {
	agentCalls int
	script     []string
	err        error
	tools      [][]gateway.ToolDefinition
	inputs     []any
}

func (g *tg4Picker) NativeToolCall(_ context.Context, _ string, _ string, input any, tools []gateway.ToolDefinition, _ ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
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

func (g *tg4Picker) AgentTurn(context.Context, string, gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.agentCalls++
	return gateway.AgentResponse{Text: "Baik."}, nil
}

var tg4MechanicsPattern = regexp.MustCompile(`(?i)\b(balas|membalas|reply|klik|ketuk|tap|tekan|menekan|swipe)\b`)
var tg4BareRupiahPattern = regexp.MustCompile(`\bRp(?:[^0-9]|$)`)
var tg4EmptyJoinPattern = regexp.MustCompile(`·\s*·|^\s*·|·\s*$|:\s*·|·\s*:`)
var tg4LeakedValuePattern = regexp.MustCompile(`<nil>|%!|%[sdvq]\b|\bnull\b|\bundefined\b|\{\{`)

var tg4AllowedSymbols = map[rune]bool{'✅': true, '🗑': true, '⏳': true, '⭐': true, '🟡': true, '️': true}

func tg4CopySymbol(r rune) bool {
	return r >= 0x1F000 || (r >= 0x2300 && r <= 0x23FF) || (r >= 0x2600 && r <= 0x27BF) || (r >= 0x2B00 && r <= 0x2BFF) || (r >= 0x2190 && r <= 0x21FF && r != 0x2192)
}

func tg4CopyViolations(text string) []string {
	var problems []string
	add := func(reason string) { problems = append(problems, reason) }
	if plainlabel.UpperCodePattern.MatchString(text) || uuidPattern.MatchString(text) {
		add("internal code")
	}
	if tg4MechanicsPattern.MatchString(text) {
		add("telegram mechanics")
	}
	if tg4BareRupiahPattern.MatchString(text) {
		add("rupiah without a number")
	}
	if tg4LeakedValuePattern.MatchString(text) {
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
		if tg4EmptyJoinPattern.MatchString(line) {
			add("empty fragment around a separator")
			break
		}
	}
	for _, r := range text {
		if tg4CopySymbol(r) && !tg4AllowedSymbols[r] {
			add("symbol outside the fixed set: " + string(r))
			break
		}
	}
	return problems
}

type tg4Harness struct {
	ctx          context.Context
	f            *tg4Env
	p            *Processor
	picker       *tg4Picker
	kind         string
	txType       string
	reconcile    bool
	mergeSource  string
	chatB        int64
	reviewID     string
	txID         string
	itemID       string
	imageID      string
	checked      map[string]bool
	markups      map[int64][]string
	texts        map[int64]string
	evCats       bool
	secondMember bool
	assetNames   []string
	assetAt      [2]string
	assetMode    int
}

func (h *tg4Harness) exec(sql string, args ...any) error {
	_, err := h.f.pool.Exec(h.ctx, sql, args...)
	return err
}

func (h *tg4Harness) chats() []int64 { return []int64{h.f.chatID, h.chatB} }

func (h *tg4Harness) cardMessages() ([]int64, error) {
	rows, err := h.f.pool.Query(h.ctx, `SELECT telegram_message_id FROM review_request_recipient WHERE telegram_chat_id=ANY($1) AND telegram_message_id IS NOT NULL
		UNION SELECT telegram_message_id FROM review_request_message WHERE telegram_chat_id=ANY($1)`, h.chats())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (h *tg4Harness) audit() error {
	rows, err := h.f.pool.Query(h.ctx, `SELECT id::text,type,payload_json FROM job WHERE type IN ('SEND_TELEGRAM_MESSAGE','EDIT_TELEGRAM_MESSAGE') AND (payload_json->>'chat_id')::bigint=ANY($1) ORDER BY created_at,id`, h.chats())
	if err != nil {
		return err
	}
	type queued struct {
		id, kind string
		payload  []byte
	}
	var fresh []queued
	for rows.Next() {
		var job queued
		if err := rows.Scan(&job.id, &job.kind, &job.payload); err != nil {
			return err
		}
		if !h.checked[job.id] {
			fresh = append(fresh, job)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	cards, err := h.cardMessages()
	if err != nil {
		return err
	}
	for _, job := range fresh {
		h.checked[job.id] = true
		var payload struct {
			ReviewRequestID string                `json:"review_request_id"`
			MessageID       int64                 `json:"message_id"`
			Text            string                `json:"text"`
			ReplyMarkup     *InlineKeyboardMarkup `json:"reply_markup"`
		}
		if err := json.Unmarshal(job.payload, &payload); err != nil {
			return err
		}
		if problems := tg4CopyViolations(payload.Text); payload.Text != "" && len(problems) > 0 {
			return fmt.Errorf("copy audit: %v in %q", problems, payload.Text)
		}
		if payload.ReplyMarkup != nil {
			for _, row := range payload.ReplyMarkup.InlineKeyboard {
				for _, button := range row {
					if problems := tg4CopyViolations(button.Text); len(problems) > 0 {
						return fmt.Errorf("copy audit: %v in button %q", problems, button.Text)
					}
				}
			}
		}
		switch job.kind {
		case "SEND_TELEGRAM_MESSAGE":
			if payload.ReviewRequestID == "" {
				return fmt.Errorf("a send without a bound card: %s", job.payload)
			}
		case "EDIT_TELEGRAM_MESSAGE":
			found := false
			for _, c := range cards {
				if c == payload.MessageID {
					found = true
				}
			}
			if !found {
				return fmt.Errorf("an edit of a message that is not a card: %s (cards %v)", job.payload, cards)
			}
		}
	}
	return nil
}

func (h *tg4Harness) absorb() error {
	rows, err := h.f.pool.Query(h.ctx, `SELECT id::text FROM job WHERE type IN ('SEND_TELEGRAM_MESSAGE','EDIT_TELEGRAM_MESSAGE') AND (payload_json->>'chat_id')::bigint=ANY($1)`, h.chats())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		h.checked[id] = true
	}
	return rows.Err()
}

func (h *tg4Harness) releaseLegacyQueue() error {
	if err := h.exec(`INSERT INTO job(type,payload_json,max_attempts) SELECT 'SEND_TELEGRAM_MESSAGE',queued_payload,8 FROM review_request_recipient WHERE delivery_status='QUEUED' AND queued_payload IS NOT NULL AND telegram_chat_id=ANY($1)`, h.chats()); err != nil {
		return err
	}
	return h.exec(`UPDATE review_request_recipient SET delivery_status='PENDING',queued_payload=NULL WHERE delivery_status='QUEUED' AND queued_payload IS NOT NULL AND telegram_chat_id=ANY($1)`, h.chats())
}

func (h *tg4Harness) deliver() error {
	if err := h.audit(); err != nil {
		return err
	}
	if err := h.releaseLegacyQueue(); err != nil {
		return err
	}
	for {
		rows, err := h.f.pool.Query(h.ctx, `SELECT id::text,type,payload_json FROM job WHERE type IN ('SEND_TELEGRAM_MESSAGE','EDIT_TELEGRAM_MESSAGE','RETIRE_TELEGRAM_REVIEW_CARD') AND status='PENDING' AND (payload_json->>'chat_id')::bigint=ANY($1) ORDER BY created_at,id`, h.chats())
		if err != nil {
			return err
		}
		type queued struct {
			id, kind string
			payload  []byte
		}
		var jobs []queued
		for rows.Next() {
			var job queued
			if err := rows.Scan(&job.id, &job.kind, &job.payload); err != nil {
				rows.Close()
				return err
			}
			jobs = append(jobs, job)
		}
		rows.Close()
		if len(jobs) == 0 {
			return nil
		}
		for _, job := range jobs {
			if err := h.deliverOne(job.id, job.kind, job.payload); err != nil {
				return err
			}
			if err := h.exec(`UPDATE job SET status='SUCCEEDED',finished_at=now() WHERE id=$1`, job.id); err != nil {
				return err
			}
		}
	}
}

func (h *tg4Harness) deliverOne(jobID, kind string, raw []byte) error {
	switch kind {
	case "SEND_TELEGRAM_MESSAGE":
		var payload SendPayload
		if err := json.Unmarshal(raw, &payload); err != nil {
			return err
		}
		messageID := tg4NextMessageID()
		if err := h.exec(`INSERT INTO telegram_outbound_delivery(job_id,household_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,$3,$4)`, jobID, h.f.householdID, payload.ChatID, messageID); err != nil {
			return err
		}
		if payload.ReviewRequestID != "" {
			if payload.SettledCard {
				if err := h.p.markCardSettled(h.ctx, payload.ReviewRequestID, payload.ChatID, messageID); err != nil {
					return err
				}
			}
			if err := h.p.BindReviewMessageAs(h.ctx, payload.ReviewRequestID, payload.ChatID, messageID, payload.Text, payload.AssistantShown); err != nil {
				return err
			}
			if payload.UbahUntil != "" {
				if err := h.p.armUbahFromSend(h.ctx, payload, messageID); err != nil {
					return err
				}
			}
		}
		h.remember(messageID, payload.Text, payload.ReplyMarkup)
	case "EDIT_TELEGRAM_MESSAGE":
		var payload EditPayload
		if err := json.Unmarshal(raw, &payload); err != nil {
			return err
		}
		if err := h.p.RecordReviewCardText(h.ctx, payload.ChatID, payload.MessageID, payload.Text); err != nil {
			return err
		}
		h.remember(payload.MessageID, payload.Text, payload.ReplyMarkup)
	}
	return nil
}

func (h *tg4Harness) remember(messageID int64, text string, markup *InlineKeyboardMarkup) {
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

func (h *tg4Harness) card(chat int64) (int64, string, []string, error) {
	var messageID int64
	err := h.f.pool.QueryRow(h.ctx, `SELECT COALESCE(telegram_message_id,0) FROM review_request_recipient WHERE review_request_id=$1 AND telegram_chat_id=$2`, h.reviewID, chat).Scan(&messageID)
	if err != nil {
		return 0, "", nil, err
	}
	return messageID, h.texts[messageID], h.markups[messageID], nil
}

func (h *tg4Harness) current() (int64, string, []string, error) { return h.card(h.f.chatID) }

func (h *tg4Harness) seedBotMessage(text string, replyTo, messageID int64) error {
	var jobID string
	if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO job(type,payload_json,status) VALUES('SEND_TELEGRAM_MESSAGE',jsonb_build_object('chat_id',$1::bigint,'reply_to_message_id',$2::bigint,'text',$3::text),'SUCCEEDED') RETURNING id::text`, h.f.chatID, replyTo, text).Scan(&jobID); err != nil {
		return err
	}
	_, err := h.f.pool.Exec(h.ctx, `INSERT INTO telegram_outbound_delivery(job_id,household_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,$3,$4)`, jobID, h.f.householdID, h.f.chatID, messageID)
	return err
}

func (h *tg4Harness) sendAndProcess(text string, replyTo int64) error {
	sourceID, err := h.f.seedText(text, tg4NextMessageID(), replyTo)
	if err != nil {
		return err
	}
	return h.p.ProcessAgent(h.ctx, sourceID)
}

func (h *tg4Harness) tapOn(chat, messageID int64, text, data string) error {
	update := callbackUpdate(chat, messageID, data)
	update.CallbackQuery.Message.Text = text
	raw, err := json.Marshal(update)
	if err != nil {
		return err
	}
	source, err := h.f.seedSourceEvent(fmt.Sprintf("tg4-tap-%d", tg4NextMessageID()), string(raw))
	if err != nil {
		return err
	}
	if err := h.p.Process(h.ctx, source); err != nil {
		return err
	}
	return h.deliver()
}

func (h *tg4Harness) tap(data string) error {
	messageID, text, _, err := h.current()
	if err != nil {
		return err
	}
	return h.tapOn(h.f.chatID, messageID, text, data)
}

func (h *tg4Harness) tapLabel(label string) error {
	_, _, buttons, err := h.current()
	if err != nil {
		return err
	}
	for _, button := range buttons {
		if strings.HasPrefix(button, label+"|") {
			return h.tap(strings.TrimPrefix(button, label+"|"))
		}
	}
	return fmt.Errorf("no %q button on the card: %v", label, buttons)
}

func (h *tg4Harness) reply(text string) error {
	messageID, _, _, err := h.current()
	if err != nil {
		return err
	}
	if err := h.sendAndProcess(text, messageID); err != nil {
		return err
	}
	return h.deliver()
}

func (h *tg4Harness) threadReply(text string) error {
	messageID, _, _, err := h.current()
	if err != nil {
		return err
	}
	followUp := tg4NextMessageID()
	if err := h.absorb(); err != nil {
		return err
	}
	if err := h.seedBotMessage("Catatan tambahan.", messageID, followUp); err != nil {
		return err
	}
	if err := h.absorb(); err != nil {
		return err
	}
	if err := h.sendAndProcess(text, followUp); err != nil {
		return err
	}
	return h.deliver()
}

func (h *tg4Harness) chat(text string) error {
	if err := h.audit(); err != nil {
		return err
	}
	if err := h.sendAndProcess(text, 0); err != nil {
		return err
	}
	return h.absorb()
}

func (h *tg4Harness) wantCard(parts ...string) error {
	_, text, _, err := h.current()
	if err != nil {
		return err
	}
	for _, part := range parts {
		if !strings.Contains(text, part) {
			return fmt.Errorf("card lacks %q:\n%s", part, text)
		}
	}
	return nil
}

func (h *tg4Harness) wantButtons(labels ...string) error {
	_, text, buttons, err := h.current()
	if err != nil {
		return err
	}
	for _, label := range labels {
		found := false
		for _, button := range buttons {
			found = found || strings.HasPrefix(button, label+"|")
		}
		if !found {
			return fmt.Errorf("card lacks the %q button: %v\n%s", label, buttons, text)
		}
	}
	return nil
}

func (h *tg4Harness) wantType(typ, status string) error {
	var gotType, gotStatus string
	if err := h.f.pool.QueryRow(h.ctx, `SELECT type,status FROM transaction WHERE id=$1`, h.txID).Scan(&gotType, &gotStatus); err != nil {
		return err
	}
	if gotType != typ || gotStatus != status {
		return fmt.Errorf("transaction = %s / %s, want %s / %s", gotType, gotStatus, typ, status)
	}
	return nil
}

func (h *tg4Harness) wantTransaction(status, merchant, category string) error {
	var gotStatus, gotMerchant, gotCategory string
	if err := h.f.pool.QueryRow(h.ctx, `SELECT t.status,COALESCE(m.normalized_name,''),COALESCE(c.name,'') FROM transaction t LEFT JOIN merchant m ON m.id=t.merchant_id LEFT JOIN category c ON c.id=t.category_id WHERE t.id=$1`, h.txID).Scan(&gotStatus, &gotMerchant, &gotCategory); err != nil {
		return err
	}
	if gotStatus != status || gotMerchant != merchant || gotCategory != category {
		return fmt.Errorf("transaction = %s / %q / %q, want %s / %q / %q", gotStatus, gotMerchant, gotCategory, status, merchant, category)
	}
	return nil
}

func (h *tg4Harness) wantItemActive() error {
	var got string
	if err := h.f.pool.QueryRow(h.ctx, `SELECT ri.status FROM review_item ri JOIN review_request r ON r.review_item_id=ri.id WHERE r.id=$1`, h.reviewID).Scan(&got); err != nil {
		return err
	}
	if got != "OPEN" && got != "PENDING_SEND" {
		return fmt.Errorf("review item = %s, want it still active", got)
	}
	return nil
}

func (h *tg4Harness) wantTransfer(typ, status, purpose, account string) error {
	var gotType, gotStatus, gotPurpose, gotAccount, merchant string
	if err := h.f.pool.QueryRow(h.ctx, `SELECT t.type,t.status,t.purpose,COALESCE(w.name,''),COALESCE(t.merchant_id::text,'') FROM transaction t LEFT JOIN wealth_account w ON w.id=t.related_wealth_account_id WHERE t.id=$1`, h.txID).Scan(&gotType, &gotStatus, &gotPurpose, &gotAccount, &merchant); err != nil {
		return err
	}
	if gotType != typ || gotStatus != status || gotPurpose != purpose || gotAccount != account || merchant != "" {
		return fmt.Errorf("transaction = %s / %s / %s / %q / merchant %q, want %s / %s / %s / %q / none", gotType, gotStatus, gotPurpose, gotAccount, merchant, typ, status, purpose, account)
	}
	var merchantCount int
	if err := h.f.pool.QueryRow(h.ctx, `SELECT count(*) FROM merchant WHERE household_id=$1`, h.f.householdID).Scan(&merchantCount); err != nil {
		return err
	}
	if merchantCount != 0 {
		return fmt.Errorf("an account name was saved as a merchant")
	}
	return nil
}

func (h *tg4Harness) wantItem(status string) error {
	var got string
	if err := h.f.pool.QueryRow(h.ctx, `SELECT ri.status FROM review_item ri JOIN review_request r ON r.review_item_id=ri.id WHERE r.id=$1`, h.reviewID).Scan(&got); err != nil {
		return err
	}
	if got != status {
		return fmt.Errorf("review item = %s, want %s", got, status)
	}
	return nil
}

func (h *tg4Harness) wantJobs(sql string, want int, args ...any) error {
	var got int
	if err := h.f.pool.QueryRow(h.ctx, sql, args...).Scan(&got); err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("%s = %d, want %d", sql, got, want)
	}
	return nil
}

func (h *tg4Harness) wantAnswered(sources ...string) error {
	got, err := tg4InteractionSources(h.f, interactionAnswered)
	if err != nil {
		return err
	}
	if fmt.Sprintf("%q", got) != fmt.Sprintf("%q", sources) {
		return fmt.Errorf("%s telemetry = %q, want %q", interactionAnswered, got, sources)
	}
	return nil
}

func (h *tg4Harness) wantNoBoundPrompt() error {
	return h.wantJobs(`SELECT count(*) FROM job WHERE type IN ('SEND_TELEGRAM_MESSAGE','EDIT_TELEGRAM_MESSAGE') AND payload_json->>'text' LIKE '%Balas pesan ini%' AND (payload_json->>'chat_id')::bigint=ANY($1)`, 0, h.chats())
}

func (h *tg4Harness) openReview() error {
	switch {
	case h.kind == "PAYSLIP_CONFIRMATION" || h.kind == "MISSING_PAY_DATE":
		item, image, err := h.seedPayslip(fmt.Sprint(h.chatB))
		if err != nil {
			return err
		}
		h.itemID, h.imageID = item, image
		return h.project(h.itemID)
	case h.kind == "CYCLE_RESIDUAL_ALLOCATION":
		return h.openCycle()
	case h.kind == "UNKNOWN_BANK_TEMPLATE":
		return h.openBank()
	case h.kind == "MISSING_AMOUNT":
		return h.openProposalAmount()
	}
	if h.reconcile {
		return h.openReconciliation()
	}
	return h.openOrdinary()
}

func (h *tg4Harness) openOrdinary() error {
	merchant := ""
	if h.kind == "AMBIGUOUS_CATEGORY" {
		if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Toko Contoh') RETURNING id`, h.f.householdID).Scan(&merchant); err != nil {
			return err
		}
	}
	if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,merchant_id,created_by_user_id) VALUES($1,$4,'NEEDS_REVIEW',25000,'IDR',now(),NULLIF($2,'')::uuid,$3) RETURNING id`, h.f.householdID, merchant, h.f.userID, h.txType).Scan(&h.txID); err != nil {
		return err
	}
	facts := "Nominal: Rp25.000"
	if merchant != "" {
		facts += "\nMerchant: Toko Contoh"
	}
	tx, err := h.f.pool.Begin(h.ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(h.ctx)
	if err := EnqueueReviewRequest(h.ctx, tx, h.txID, h.kind, h.f.chatID, 0, facts); err != nil {
		return err
	}
	if err := tx.Commit(h.ctx); err != nil {
		return err
	}
	if err := h.f.pool.QueryRow(h.ctx, `SELECT id FROM review_request WHERE transaction_id=$1`, h.txID).Scan(&h.reviewID); err != nil {
		return err
	}
	return h.deliver()
}

func (h *tg4Harness) openReconciliation() error {
	var account, candidate, source, item string
	if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Rekening Contoh','BANK','FULL_LEDGER') RETURNING id`, h.f.householdID).Scan(&account); err != nil {
		return err
	}
	if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO transaction(household_id,account_id,type,status,amount,transaction_at) VALUES($1,$2,'UNCLASSIFIED','NEEDS_REVIEW',500000,now()-interval '1 day') RETURNING id`, h.f.householdID, account).Scan(&candidate); err != nil {
		return err
	}
	if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, h.f.householdID, fmt.Sprintf("tg4-xfer-%d", h.chatB), []byte("tg4-xfer")).Scan(&source); err != nil {
		return err
	}
	if err := h.exec(`INSERT INTO transfer_reconciliation_case(household_id,source_event_id,account_id,amount_idr,transaction_at,description,proposed_purpose,candidate_transaction_ids) VALUES($1,$2,$3,500000,now(),'ke tabungan','INTERNAL_TRANSFER',ARRAY[$4::uuid])`, h.f.householdID, source, account, candidate); err != nil {
		return err
	}
	if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'TRANSFER_CLASSIFICATION','OPEN','{"version":1,"reasonCode":"TRANSFER_CLASSIFICATION","decisionClass":"EVIDENCE_GAP","missingFacts":["transfer_relationship"],"allowedActions":["CLASSIFY_TRANSFER","IGNORE"]}'::jsonb) RETURNING id`, h.f.householdID, source).Scan(&item); err != nil {
		return err
	}
	tx, err := h.f.pool.Begin(h.ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(h.ctx)
	if err := ProjectReviewItem(h.ctx, tx, h.f.householdID, item, 0, "", h.f.chatID); err != nil {
		return err
	}
	if err := tx.Commit(h.ctx); err != nil {
		return err
	}
	if err := h.f.pool.QueryRow(h.ctx, `SELECT id FROM review_request WHERE review_item_id=$1`, item).Scan(&h.reviewID); err != nil {
		return err
	}
	h.txID = candidate
	return h.deliver()
}

func (h *tg4Harness) seedPayslip(label string) (string, string, error) {
	stamp := testsupport.UniqueStamp()
	var imageID, attachment, document, proposal, itemID string
	if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, h.f.householdID, fmt.Sprintf("tg4-payslip-%s-%d", label, stamp), []byte(fmt.Sprint(stamp))).Scan(&imageID); err != nil {
		return "", "", err
	}
	if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',100,10,10,$3) RETURNING id`, h.f.householdID, []byte(fmt.Sprint(stamp)), fmt.Sprintf("tg4/%d.png", stamp)).Scan(&attachment); err != nil {
		return "", "", err
	}
	if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'PAYSLIP','NEEDS_REVIEW') RETURNING id`, h.f.householdID, imageID, attachment).Scan(&document); err != nil {
		return "", "", err
	}
	if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,currency,transaction_at,counterparty_raw,description,confidence,proposal_status,metadata_json) VALUES($1,$2,'INCOME',8500000,'IDR',now(),'PT Contoh','Penghasilan dari slip gaji',.99,'NEEDS_REVIEW',jsonb_build_object('period','2026-09','document_id',$3::uuid)) RETURNING id`, h.f.householdID, imageID, document).Scan(&proposal); err != nil {
		return "", "", err
	}
	decision, reviewType := payslipFirstDecision, "MISSING_PAY_DATE"
	if h.kind == "PAYSLIP_CONFIRMATION" {
		decision, reviewType = payslipHeldDecision, "PAYSLIP_CONFIRMATION"
	}
	if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO review_item(household_id,proposal_id,source_event_id,document_id,review_type,status,decision) VALUES($1,$2,$3,$4,$5,'OPEN',$6::jsonb) RETURNING id`, h.f.householdID, proposal, imageID, document, reviewType, decision).Scan(&itemID); err != nil {
		return "", "", err
	}
	return itemID, imageID, nil
}

func (h *tg4Harness) project(itemID string) error {
	tx, err := h.f.pool.Begin(h.ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(h.ctx)
	if err := ProjectReviewItem(h.ctx, tx, h.f.householdID, itemID, 0, "", h.f.chatID); err != nil {
		return err
	}
	if err := tx.Commit(h.ctx); err != nil {
		return err
	}
	if err := h.f.pool.QueryRow(h.ctx, `SELECT id FROM review_request WHERE review_item_id=$1`, itemID).Scan(&h.reviewID); err != nil {
		return err
	}
	return h.deliver()
}

func (h *tg4Harness) openCycle() error {
	var salarySource, source, caseID string
	if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'PT Contoh','pt contoh',true) RETURNING id`, h.f.householdID, h.f.userID).Scan(&salarySource); err != nil {
		return err
	}
	if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),'{}','PROCESSED') RETURNING id`, h.f.householdID, fmt.Sprintf("tg4-cycle-%d", h.chatB)).Scan(&source); err != nil {
		return err
	}
	salary := func(period string) (string, error) {
		var paid, event string
		if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1,'2025-01-01',now()) RETURNING id`, h.f.householdID).Scan(&paid); err != nil {
			return "", err
		}
		if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,$3::date,$3::date,1,$4,'CONFIRMED',$5) RETURNING id`, salarySource, h.f.householdID, period, paid, source).Scan(&event); err != nil {
			return "", err
		}
		return event, nil
	}
	start, err := salary("2026-08-25")
	if err != nil {
		return err
	}
	end, err := salary("2026-09-25")
	if err != nil {
		return err
	}
	income := cycleResidualFixture
	if err := h.exec(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',$2::numeric,'2026-09-01T12:00:00+07:00',now())`, h.f.householdID, income); err != nil {
		return err
	}
	if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO cycle_residual_case(household_id,start_salary_event_id,end_salary_event_id,cycle_start,cycle_end,basis_income_idr,basis_expense_idr,basis_savings_idr,basis_residual_idr) VALUES($1,$2,$3,'2026-08-25','2026-09-25',$4::numeric,0,0,$4::numeric) RETURNING id`, h.f.householdID, start, end, income).Scan(&caseID); err != nil {
		return err
	}
	if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO review_item(household_id,cycle_residual_case_id,review_type,status,decision) VALUES($1,$2,'CYCLE_RESIDUAL_ALLOCATION','PENDING_SEND',$3::jsonb) RETURNING id`, h.f.householdID, caseID, cycleDecision).Scan(&h.itemID); err != nil {
		return err
	}
	return h.project(h.itemID)
}

func (h *tg4Harness) openBank() error {
	stamp := testsupport.UniqueStamp()
	var listener, source string
	account := ""
	for _, name := range []string{"Rekening A", "Rekening B"} {
		var id string
		if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,$2,'BANK','FULL_LEDGER') ON CONFLICT(household_id,name) DO UPDATE SET name=excluded.name RETURNING id`, h.f.householdID, name).Scan(&id); err != nil {
			return err
		}
		if account == "" {
			account = id
		}
	}
	if err := h.f.pool.QueryRow(h.ctx, `SELECT COALESCE((SELECT id::text FROM bank_email_listener WHERE household_id=$1 AND sender_address='notifikasi@bank.example.test'),'')`, h.f.householdID).Scan(&listener); err != nil {
		return err
	}
	if listener == "" {
		if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO bank_email_listener(household_id,bank_name,sender_address,account_id,created_by_user_id) VALUES($1,'Bank Contoh','notifikasi@bank.example.test',NULLIF($2,'')::uuid,$3) RETURNING id`, h.f.householdID, account, h.f.userID).Scan(&listener); err != nil {
			return err
		}
	}
	if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, h.f.householdID, fmt.Sprintf("tg4-bank-%d", stamp), []byte(fmt.Sprint(stamp))).Scan(&source); err != nil {
		return err
	}
	if err := h.exec(`INSERT INTO bank_email_event(source_event_id,listener_id,observed_sender,message_id,subject,email_date,body) VALUES($1,$2,'notifikasi@bank.example.test',$3,E'Info  rekening\nbaru','',  'isi email')`, source, listener, fmt.Sprintf("tg4msg-%d", stamp)); err != nil {
		return err
	}
	return h.finishBank(source)
}

func (h *tg4Harness) finishBank(source string) error {
	output := `{"kind":"OTHER"}`
	if err := h.exec(`INSERT INTO bank_email_extraction(source_event_id,listener_id,protocol,tool_schema_version,output_json,validation_status) VALUES($1,(SELECT id FROM bank_email_listener WHERE household_id=$2 AND sender_address='notifikasi@bank.example.test'),'native_tool','v1',$3::jsonb,'VALID')`, source, h.f.householdID, output); err != nil {
		return err
	}
	decision, _ := reviewdec.Preset("UNKNOWN_BANK_TEMPLATE", "source_event", source)
	encoded, err := decision.JSON()
	if err != nil {
		return err
	}
	if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'UNKNOWN_BANK_TEMPLATE','OPEN',$3::jsonb) RETURNING id`, h.f.householdID, source, string(encoded)).Scan(&h.itemID); err != nil {
		return err
	}
	return h.project(h.itemID)
}

func (h *tg4Harness) openProposalAmount() error {
	stamp := testsupport.UniqueStamp()
	var image, attachment, document, proposal, category string
	if err := h.f.pool.QueryRow(h.ctx, `SELECT id FROM category WHERE household_id=$1 AND slug='makan'`, h.f.householdID).Scan(&category); err != nil {
		return err
	}
	if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, h.f.householdID, fmt.Sprintf("tg4-amount-%d", stamp), []byte(fmt.Sprint(stamp))).Scan(&image); err != nil {
		return err
	}
	if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',100,10,10,$3) RETURNING id`, h.f.householdID, []byte(fmt.Sprint(stamp)), fmt.Sprintf("tg4/%d.png", stamp)).Scan(&attachment); err != nil {
		return err
	}
	if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'BANK_TRANSACTION_SCREENSHOT','NEEDS_REVIEW') RETURNING id`, h.f.householdID, image, attachment).Scan(&document); err != nil {
		return err
	}
	candidate := ""
	if h.txType != "INCOME" {
		candidate = category
	}
	if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,merchant_raw,category_candidate_id,confidence,proposal_status,metadata_json) VALUES($1,$2,'row-001',$3,NULL,'IDR',now()-interval '2 hours','Toko Contoh',NULLIF($4,'')::uuid,.9,'NEEDS_REVIEW',jsonb_build_object('document_id',$5::uuid,'row_index',0,'date_known',true,'direction','OUT')) RETURNING id`, h.f.householdID, image, h.txType, candidate, document).Scan(&proposal); err != nil {
		return err
	}
	decision := `{"version":1,"reasonCode":"MISSING_AMOUNT","decisionClass":"EVIDENCE_GAP","interactionMode":"SINGLE_FIELD","knownFacts":{},"missingFacts":["amount"],"allowedActions":["SET_AMOUNT","IGNORE"]}`
	if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO review_item(household_id,proposal_id,source_event_id,document_id,review_type,status,decision) VALUES($1,$2,'MISSING_AMOUNT','OPEN',$3::jsonb) RETURNING id`, h.f.householdID, proposal, image, document, decision).Scan(&h.itemID); err != nil {
		return err
	}
	return h.project(h.itemID)
}

func tg4NewHarness(trial testsupport.Trial, kind string, opts ...func(*tg4Harness)) (*tg4Harness, error) {
	ctx := context.Background()
	f, err := tg4NewEnv(ctx, trial)
	if err != nil {
		return nil, err
	}
	picker := &tg4Picker{}
	h := &tg4Harness{ctx: ctx, f: f, p: NewProcessor(f.pool, picker), picker: picker, kind: kind, txType: "EXPENSE", checked: map[string]bool{}, markups: map[int64][]string{}, texts: map[int64]string{}}
	h.chatB = trial.Stamp + 777777
	for idx, row := range [][3]string{{"Makan", "makan", "1"}, {"Transportasi", "transportasi", "2"}, {"Belanja", "belanja", "3"}} {
		if _, err := h.f.pool.Exec(ctx, `INSERT INTO category(household_id,name,slug,sort_order) VALUES($1,$2,$3,$4)`, f.householdID, row[0], row[1], idx+1); err != nil {
			return nil, err
		}
	}
	for _, opt := range opts {
		opt(h)
	}
	if err := h.applyOptions(); err != nil {
		return nil, err
	}
	if err := h.openReview(); err != nil {
		return nil, err
	}
	return h, nil
}

func tg4Fail2(name string, err error) error {
	if err != nil {
		return tearhost.Assert(name, err.Error())
	}
	return nil
}

type tg4ShowCard struct {
	*tg4Picker
	args     string
	before   func()
	requests []gateway.AgentRequest
}

func (g *tg4ShowCard) AgentTurn(_ context.Context, _ string, request gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.agentCalls++
	g.requests = append(g.requests, request)
	if len(request.ToolOutputs) == 0 {
		if g.before != nil {
			g.before()
		}
		return gateway.AgentResponse{ResponseID: "show", ToolCalls: []gateway.ToolCall{{CallID: "call-show", Name: toolShowReviewCard, Arguments: []byte(g.args)}}}, nil
	}
	return gateway.AgentResponse{Text: "Kartunya ada di chat, tinggal ketuk."}, nil
}

func (g *tg4ShowCard) offered(phase int) bool {
	if phase >= len(g.requests) {
		return false
	}
	for _, tool := range g.requests[phase].Tools {
		if tool.Name == toolShowReviewCard {
			return true
		}
	}
	return false
}

func (g *tg4ShowCard) outcome() string {
	for _, request := range g.requests {
		for _, output := range request.ToolOutputs {
			encoded, err := json.Marshal(output.Output)
			if err != nil {
				continue
			}
			var decoded struct {
				Facts map[string]any `json:"facts"`
			}
			if err := json.Unmarshal(encoded, &decoded); err != nil {
				continue
			}
			if value, _ := decoded.Facts["outcome"].(string); value != "" {
				if hint, _ := decoded.Facts["step_hint"].(string); hint != "" {
					return value + "/" + hint
				}
				return value
			}
		}
	}
	return ""
}

func (h *tg4Harness) assistant(args string) *tg4ShowCard {
	gw := &tg4ShowCard{tg4Picker: h.picker, args: args}
	h.p = NewProcessor(h.f.pool, gw)
	return gw
}

func (h *tg4Harness) ask(text string) error {
	if err := h.chat(text); err != nil {
		return err
	}
	return h.deliver()
}

func (h *tg4Harness) shownCopies() (int, error) {
	var count int
	err := h.f.pool.QueryRow(h.ctx, `SELECT count(*) FROM review_request_message WHERE review_request_id=$1 AND assistant_shown`, h.reviewID).Scan(&count)
	return count, err
}

func (h *tg4Harness) wantShownJobs(want int) error {
	return h.wantJobs(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'assistant_shown'='true' AND (payload_json->>'chat_id')::bigint=ANY($1)`, want, h.chats())
}

func (h *tg4Harness) wantAssistantAnswers(want int) error {
	return h.wantJobs(`SELECT count(*) FROM product_telemetry_event WHERE household_id=$1 AND event_type='INTERACTION' AND action='ANSWERED' AND decision_source='ASSISTANT_CARD'`, want, h.f.householdID)
}

func tg4WithAssetAccounts(names ...string) func(*tg4Harness) {
	return func(h *tg4Harness) {
		h.assetNames = append([]string(nil), names...)
		h.assetMode = 1
	}
}

func tg4WithAssetAccountAt(name, institution string) func(*tg4Harness) {
	return func(h *tg4Harness) {
		h.assetAt = [2]string{name, institution}
		h.assetMode = 2
	}
}

func tg4WithTxType(kind string) func(*tg4Harness) {
	return func(h *tg4Harness) { h.txType = kind }
}

func tg4WithSecondMember() func(*tg4Harness) {
	return func(h *tg4Harness) { h.secondMember = true }
}

func (h *tg4Harness) applyOptions() error {
	if h.secondMember {
		var userB string
		if err := h.f.pool.QueryRow(h.ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Member','unused') RETURNING id`, fmt.Sprintf("tg4-member-%d@example.test", h.chatB)).Scan(&userB); err != nil {
			return err
		}
		if err := h.exec(`INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'MEMBER')`, h.f.householdID, userB); err != nil {
			return err
		}
		if err := h.exec(`INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, h.chatB, h.f.householdID, userB); err != nil {
			return err
		}
	}
	if h.assetMode == 1 {
		for _, name := range h.assetNames {
			if err := h.exec(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,$2,'ASSET','GOLD','OTHER')`, h.f.householdID, name); err != nil {
				return err
			}
		}
	}
	if h.assetMode == 2 {
		if err := h.exec(`INSERT INTO wealth_account(household_id,name,institution,side,wealth_type,usage_role) VALUES($1,$2,$3,'ASSET','GOLD','OTHER')`, h.f.householdID, h.assetAt[0], h.assetAt[1]); err != nil {
			return err
		}
	}
	return nil
}
