package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

var (
	tg6PoolOnce sync.Once
	tg6PoolInst *pgxpool.Pool
	tg6PoolErr  error
)

func tg6Pool() *pgxpool.Pool {
	tg6PoolOnce.Do(func() {
		url := os.Getenv("TEST_DATABASE_URL")
		if url == "" {
			tg6PoolErr = tg6Fail{"TEST_DATABASE_URL is not configured"}
			return
		}
		cfg, err := pgxpool.ParseConfig(url)
		if err != nil {
			tg6PoolErr = err
			return
		}
		cfg.MaxConns = 4
		tg6PoolInst, tg6PoolErr = pgxpool.NewWithConfig(context.Background(), cfg)
	})
	if tg6PoolErr != nil {
		panic(tg6PoolErr)
	}
	return tg6PoolInst
}

func tg6Stamp() int64 { return testsupport.UniqueStamp() }

func tg6MakeAgent(label string) agentIntegrationFixture {
	ctx := context.Background()
	pool := tg6Pool()
	stamp := tg6Stamp()
	chatID := stamp
	var householdID, userID, sourceID string
	tg6Chk(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("agent %s %d", label, stamp)).Scan(&householdID))
	tg6Chk(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("agent-%s-%d@example.test", label, stamp)).Scan(&userID))
	_, err := pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, householdID, userID)
	tg6Chk(err)
	_, err = pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, chatID, householdID, userID)
	tg6Chk(err)
	tg6Chk(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED') RETURNING id`, householdID, fmt.Sprintf("agent-%s-%d", label, stamp), []byte(fmt.Sprintf("agent-%s-%d", label, stamp))).Scan(&sourceID))
	update := telegramUpdate{}
	update.Message.From.ID = chatID
	update.Message.Chat.ID = chatID
	update.Message.MessageID = 1
	return agentIntegrationFixture{
		pool: pool, householdID: householdID, userID: userID, sourceID: sourceID, chatID: chatID, update: update,
		state: &agentState{SourceEventID: sourceID, HouseholdID: householdID, Update: update, Now: time.Now().In(jakartaLocation()), ModelPhases: 1},
	}
}

func tg6RunCleanups(t *testing.T) (failure any) {
	field := reflect.ValueOf(t).Elem().FieldByName("cleanups")
	if !field.IsValid() {
		return nil
	}
	cleanups := (*[]func())(unsafe.Pointer(field.UnsafeAddr()))
	for len(*cleanups) > 0 {
		fn := (*cleanups)[len(*cleanups)-1]
		*cleanups = (*cleanups)[:len(*cleanups)-1]
		func() {
			defer func() {
				if r := recover(); r != nil && failure == nil {
					failure = r
				}
			}()
			fn()
		}()
	}
	return failure
}

func tg6Shim(fn func(t *testing.T)) {
	tt := &testing.T{}
	done := make(chan any, 1)
	go func() {
		defer func() {
			failure := recover()
			if cleanupFailure := tg6RunCleanups(tt); failure == nil {
				failure = cleanupFailure
			}
			done <- failure
		}()
		fn(tt)
	}()
	if r := <-done; r != nil {
		panic(r)
	}
	if tt.Failed() {
		panic(tg6Fail{"subtest failed (see testing output)"})
	}
}

func tg6Count(ctx context.Context, f agentIntegrationFixture, query string, args ...any) int {
	n := 0
	tg6Chk(f.pool.QueryRow(ctx, query, args...).Scan(&n))
	return n
}

func tg6Turn(ctx context.Context, f agentIntegrationFixture, p *Processor, text string, replyTo int64) (string, error) {
	var out string
	var err error
	tg6Shim(func(t *testing.T) { out, err = runEvidenceTurn(t, ctx, f, p, text, replyTo) })
	return out, err
}

func tg6SendText(ctx context.Context, f agentIntegrationFixture, p *Processor, text string, replyTo int64) (string, error) {
	var out string
	var err error
	tg6Shim(func(t *testing.T) { out, err = sendText(t, ctx, f, p, text, replyTo) })
	return out, err
}

func tg6SeedEvidence(ctx context.Context, f agentIntegrationFixture, label string, o evidenceSeedOptions) evidenceSeed {
	var s evidenceSeed
	tg6Shim(func(t *testing.T) { s = seedEvidence(t, ctx, f, label, o) })
	return s
}

func tg6LinkReview(ctx context.Context, f agentIntegrationFixture, e evidenceSeed, cardMessageID int64) string {
	var id string
	tg6Shim(func(t *testing.T) { id = linkReceiptReview(t, ctx, f, e, cardMessageID) })
	return id
}

func tg6AgeEvidence(ctx context.Context, f agentIntegrationFixture, documentID string, minutes int) {
	tg6Shim(func(t *testing.T) { ageEvidence(t, ctx, f, documentID, minutes) })
}

func tg6CreateTxReview(ctx context.Context, f agentIntegrationFixture, amount string, messageID int64) (string, string) {
	var a, b string
	tg6Shim(func(t *testing.T) { a, b = createAgentTransactionReview(t, ctx, f, amount, messageID) })
	return a, b
}

type tg6Capture struct {
	requests []gateway.AgentRequest
	script   []gateway.AgentResponse
	err      error
	respond  func(call int, request gateway.AgentRequest) gateway.AgentResponse
}

func (*tg6Capture) NativeToolCall(context.Context, string, string, any, []gateway.ToolDefinition, ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	panic("evidence turns use the conversational agent path")
}

func (g *tg6Capture) AgentTurn(_ context.Context, _ string, request gateway.AgentRequest) (gateway.AgentResponse, error) {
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

func (g *tg6Capture) turnContext(call int) map[string]any {
	if len(g.requests) <= call {
		tg6Dief("the model was called %d times, wanted call %d", len(g.requests), call)
	}
	content, _ := g.requests[call].Content.(map[string]any)
	turn, _ := content["turn_context"].(map[string]any)
	if turn == nil {
		tg6Dief("model request %d has no turn_context: %#v", call, g.requests[call].Content)
	}
	return turn
}

func (g *tg6Capture) toolNames(call int) map[string]bool {
	names := map[string]bool{}
	for _, tool := range g.requests[call].Tools {
		names[tool.Name] = true
	}
	return names
}

func tg6EvidenceCase(name string) error {
	ctx := context.Background()
	return tg6Recover(func() error {
		switch name {
		case "reply-upload":
			f := tg6MakeAgent("turn-reply")
			a := tg6SeedEvidence(ctx, f, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101, linkTransaction: true})
			tg6SeedEvidence(ctx, f, "b", evidenceSeedOptions{amount: "83000", merchant: "Gacoan", messageID: 102})
			model := &tg6Capture{}
			p := NewProcessor(f.pool, model)
			_, err := tg6Turn(ctx, f, p, "makan", 101)
			tg6Chk(err)
			turn := model.turnContext(0)
			bound, _ := turn["bound_evidence"].(map[string]any)
			raw, _ := json.Marshal(turn)
			if bound == nil || !tg6ContainsStr(string(raw), "Mirota") || tg6ContainsStr(string(raw), "Gacoan") {
				return fmt.Errorf("the model was not shown exactly receipt A: %s", raw)
			}
			for _, id := range []string{a.documentID, a.sourceID, a.transactionID, f.householdID, f.userID} {
				if tg6ContainsStr(string(raw), id) {
					return fmt.Errorf("the model-visible turn leaks a canonical id: %s", raw)
				}
			}
			if turn["explicit_reply_unbound"] != nil || turn["evidence_ambiguous"] != nil || turn["recent_evidence"] != nil {
				return fmt.Errorf("an exact reply carried unbound/ambiguity state: %v", turn)
			}
			if text, _ := turn["current_user_text"].(string); !tg6ContainsStr(text, "<untrusted_user_message>makan</untrusted_user_message>") {
				return fmt.Errorf("current_user_text = %q", text)
			}
			tools := model.toolNames(0)
			if !tools["propose_transaction_correction"] || tools["record_transaction"] || tools["resolve_review"] || !tools["get_evidence_context"] {
				return fmt.Errorf("evidence-bound tool catalog = %v", tools)
			}
			return nil
		case "recent-unique":
			f := tg6MakeAgent("turn-recent")
			tg6SeedEvidence(ctx, f, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101, linkTransaction: true})
			model := &tg6Capture{}
			p := NewProcessor(f.pool, model)
			_, err := tg6Turn(ctx, f, p, "masukin ke makan aja", 0)
			tg6Chk(err)
			turn := model.turnContext(0)
			bound, _ := turn["bound_evidence"].(map[string]any)
			if bound == nil || bound["binding"] != evidenceBindingImmediate {
				return fmt.Errorf("bound_evidence = %v, want an IMMEDIATE binding", turn["bound_evidence"])
			}
			if model.toolNames(0)["resolve_review"] {
				return fmt.Errorf("an inferred evidence binding exposed a review mutation tool")
			}
			return nil
		case "two-recent":
			f := tg6MakeAgent("turn-ambiguous")
			tg6SeedEvidence(ctx, f, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101})
			tg6SeedEvidence(ctx, f, "b", evidenceSeedOptions{amount: "83000", merchant: "Gacoan", messageID: 102})
			model := &tg6Capture{}
			p := NewProcessor(f.pool, model)
			_, err := tg6Turn(ctx, f, p, "yang ini makan", 0)
			tg6Chk(err)
			turn := model.turnContext(0)
			candidates, _ := turn["recent_evidence"].([]map[string]any)
			if turn["bound_evidence"] != nil || turn["evidence_ambiguous"] != true || len(candidates) != 2 {
				return fmt.Errorf("ambiguous turn bound_evidence=%v ambiguous=%v candidates=%d", turn["bound_evidence"], turn["evidence_ambiguous"], len(candidates))
			}
			return nil
		case "bare-amount":
			f := tg6MakeAgent("turn-bare-amount")
			tg6SeedEvidence(ctx, f, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101, linkTransaction: true})
			model := &tg6Capture{}
			p := NewProcessor(f.pool, model)
			before := tg6Count(ctx, f, `SELECT count(*) FROM transaction WHERE household_id=$1`, f.householdID)
			_, err := tg6Turn(ctx, f, p, "nominalnya 125 ribu", 0)
			tg6Chk(err)
			if after := tg6Count(ctx, f, `SELECT count(*) FROM transaction WHERE household_id=$1`, f.householdID); after != before {
				return fmt.Errorf("a bare amount after a receipt created %d new transactions", after-before)
			}
			if len(model.requests) == 0 || model.turnContext(0)["bound_evidence"] == nil {
				return fmt.Errorf("the turn did not reach the agent with the bound evidence")
			}
			return nil
		case "natural-reply-101":
			return tg6NaturalReviewCase(ctx, 101)
		case "natural-reply-0":
			return tg6NaturalReviewCase(ctx, 0)
		case "model-failure":
			f := tg6MakeAgent("turn-failure")
			tg6SeedEvidence(ctx, f, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101, linkTransaction: true})
			model := &tg6Capture{err: fmt.Errorf("provider unavailable")}
			p := NewProcessor(f.pool, model)
			state := `SELECT (SELECT count(*) FROM transaction WHERE household_id=$1)+(SELECT count(*) FROM review_item WHERE household_id=$1)`
			before := tg6Count(ctx, f, state, f.householdID)
			_, _ = tg6Turn(ctx, f, p, "makan", 101)
			if after := tg6Count(ctx, f, state, f.householdID); after != before {
				return fmt.Errorf("a model failure changed ledger/review state: %d -> %d", before, after)
			}
			return nil
		case "dup-same-merchant":
			return tg6DupGuardCase(ctx, "Mirota", 0, 0)
		case "dup-variant-merchant":
			return tg6DupGuardCase(ctx, "mirota swalayan", 0, 0)
		case "dup-no-merchant":
			return tg6DupGuardCase(ctx, nil, 0, 0)
		case "dup-other-merchant":
			return tg6DupGuardCase(ctx, "Gacoan", 0, 1)
		case "dup-old-receipt":
			return tg6DupGuardCase(ctx, "Mirota", 30, 1)
		case "fresh-guard":
			f := tg6MakeAgent("turn-fresh")
			a := tg6SeedEvidence(ctx, f, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101})
			p := NewProcessor(f.pool, nil)
			fresh := func(user int64) []string {
				candidates, err := p.recentEvidenceCandidates(ctx, f.householdID, f.chatID, user)
				tg6Chk(err)
				return freshEvidenceDocuments(candidates)
			}
			if len(fresh(f.chatID)) != 1 {
				return fmt.Errorf("evidence from the last minute is not fresh")
			}
			tg6AgeEvidence(ctx, f, a.documentID, 30)
			if len(fresh(f.chatID)) != 0 {
				return fmt.Errorf("evidence from 30 minutes ago still suppresses the fast path")
			}
			tg6AgeEvidence(ctx, f, a.documentID, 0)
			if len(fresh(f.chatID+9)) != 0 {
				return fmt.Errorf("another user's evidence counted as fresh")
			}
			return nil
		case "standalone-untouched":
			f := tg6MakeAgent("standalone-untouched")
			reviewID, transactionID := tg6CreateTxReview(ctx, f, "36500", 842)
			model := &tg6Capture{}
			p := NewProcessor(f.pool, model)
			_, err := tg6Turn(ctx, f, p, "grab", 0)
			tg6Chk(err)
			if len(model.requests) == 0 {
				return fmt.Errorf("the turn did not reach the agent")
			}
			var reviewStatus, transactionStatus string
			tg6Chk(f.pool.QueryRow(ctx, `SELECT r.status,t.status FROM review_request r JOIN transaction t ON t.id=r.transaction_id WHERE r.id=$1 AND t.id=$2`, reviewID, transactionID).Scan(&reviewStatus, &transactionStatus))
			if reviewStatus != "OPEN" || transactionStatus != "NEEDS_REVIEW" {
				return fmt.Errorf("a turn with no resolving tool call changed review=%s transaction=%s", reviewStatus, transactionStatus)
			}
			return nil
		case "guard-telemetry":
			f := tg6MakeAgent("guard-broken")
			p := NewProcessor(f.pool, &tg6Capture{script: []gateway.AgentResponse{{Text: "Masih perlu ."}}})
			_, err := tg6SendText(ctx, f, p, "Kenapa bulan ini boros", 0)
			tg6Chk(err)
			var reply string
			tg6Chk(f.pool.QueryRow(ctx, `SELECT payload_json->>'text' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 ORDER BY created_at DESC,id DESC LIMIT 1`, f.chatID).Scan(&reply))
			if reply != replyFallbackMessage {
				return fmt.Errorf("broken model text was sent: %q", reply)
			}
			var source string
			tg6Chk(f.pool.QueryRow(ctx, `SELECT decision_source FROM product_telemetry_event WHERE household_id=$1 AND event_type='INTERACTION' AND action='REPLY_REPAIRED'`, f.householdID).Scan(&source))
			if source != string(replyFaultBroken) {
				return fmt.Errorf("decision_source = %q", source)
			}
			return nil
		}
		return fmt.Errorf("unknown evidence case %q", name)
	})
}

func tg6ContainsStr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func tg6NaturalReviewCase(ctx context.Context, replyTo int64) error {
	f := tg6MakeAgent("turn-review")
	a := tg6SeedEvidence(ctx, f, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101})
	reviewID := tg6LinkReview(ctx, f, a, 301)
	var transactionID string
	tg6Chk(f.pool.QueryRow(ctx, `SELECT transaction_id FROM review_request WHERE id=$1`, reviewID).Scan(&transactionID))
	tg6Chk(f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Makan','makan') RETURNING id`, f.householdID).Scan(new(string)))
	_, err := f.pool.Exec(ctx, `UPDATE review_request_recipient SET delivery_status='SENT' WHERE review_request_id=$1`, reviewID)
	tg6Chk(err)
	model := &tg6Capture{script: []gateway.AgentResponse{
		{ResponseID: "show", ToolCalls: []gateway.ToolCall{{CallID: "c1", Name: toolShowReviewCard, Arguments: json.RawMessage(`{"card_ref":"k1","step":"category"}`)}}},
		{Text: "Kartunya sudah kukirim, tinggal diketuk."},
	}}
	p := NewProcessor(f.pool, model)
	before := tg6Count(ctx, f, `SELECT count(*) FROM transaction WHERE household_id=$1`, f.householdID)
	_, err = tg6Turn(ctx, f, p, "masukin ke makan aja", replyTo)
	tg6Chk(err)
	names := model.toolNames(0)
	if !names[toolShowReviewCard] || names["resolve_review"] {
		return fmt.Errorf("the card was not offered as a card: tools=%v", names)
	}
	var status string
	var category *string
	tg6Chk(f.pool.QueryRow(ctx, `SELECT status,category_id::text FROM transaction WHERE id=$1`, transactionID).Scan(&status, &category))
	if status != "NEEDS_REVIEW" || category != nil {
		return fmt.Errorf("the assistant answered the card: status=%s category=%v", status, category)
	}
	if after := tg6Count(ctx, f, `SELECT count(*) FROM transaction WHERE household_id=$1`, f.householdID); after != before {
		return fmt.Errorf("the turn created a second transaction: %d -> %d", before, after)
	}
	if n := tg6Count(ctx, f, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'assistant_shown'='true' AND payload_json->>'review_request_id'=$1`, reviewID); n != 1 {
		return fmt.Errorf("shown card jobs = %d, want 1", n)
	}
	return nil
}

func tg6DupGuardCase(ctx context.Context, merchant any, ageMinutes, wantExtra int) error {
	f := tg6MakeAgent("turn-dup")
	a := tg6SeedEvidence(ctx, f, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101, linkTransaction: true})
	_, err := f.pool.Exec(ctx, "UPDATE transaction SET counterparty_name='Mirota' WHERE id=$1", a.transactionID)
	tg6Chk(err)
	if ageMinutes > 0 {
		tg6AgeEvidence(ctx, f, a.documentID, ageMinutes)
	}
	args, _ := json.Marshal(map[string]any{
		"type": "EXPENSE", "amount_idr": "125000", "merchant": merchant, "category_slug": "dining-a",
		"description": "nominalnya 125 ribu", "note": nil, "date_reference": "TODAY", "date_provenance": "USER_STATED",
		"explicit_date": nil, "local_time": "12:30", "ambiguous": false, "confidence": 1.0, "category_confidence": 1.0,
	})
	model := &tg6Capture{respond: func(call int, request gateway.AgentRequest) gateway.AgentResponse {
		if call == 0 {
			return gateway.AgentResponse{ToolCalls: []gateway.ToolCall{{CallID: "again", Name: "record_transaction", Arguments: args}}}
		}
		return gateway.AgentResponse{Text: "Sudah dicatat."}
	}}
	p := NewProcessor(f.pool, model)
	candidates, err := p.recentEvidenceCandidates(ctx, f.householdID, f.chatID, f.chatID)
	tg6Chk(err)
	merchantStr := ""
	if merchant != nil {
		merchantStr = fmt.Sprint(merchant)
	}
	guard := p.evidenceAlreadyRecorded(ctx, f.householdID, freshEvidenceDocuments(candidates), "EXPENSE", "125000", merchantStr)
	wantGuard := ageMinutes == 0 && merchantStr != "Gacoan"
	if merchant != nil && guard != wantGuard {
		return fmt.Errorf("evidenceAlreadyRecorded = %v, want %v", guard, wantGuard)
	}
	live := "SELECT count(*) FROM transaction WHERE household_id=$1 AND status IN ('CONFIRMED','NEEDS_REVIEW')"
	before := tg6Count(ctx, f, live, f.householdID)
	_, _ = tg6Turn(ctx, f, p, "nominalnya 125 ribu", 0)
	if extra := tg6Count(ctx, f, live, f.householdID) - before; extra != wantExtra {
		return fmt.Errorf("%d extra live transaction(s), want %d", extra, wantExtra)
	}
	return nil
}

type tg6AssetScene struct {
	f         agentIntegrationFixture
	p         *Processor
	obsID     string
	reviewID  string
	binding   *agentReviewBinding
	accountID string
	wealthID  string
}

func tg6NewAssetScene(label string, messageID int64) tg6AssetScene {
	ctx := context.Background()
	f := tg6MakeAgent(label)
	s := tg6AssetScene{f: f, p: NewProcessor(f.pool, nil)}
	tg6Chk(f.pool.QueryRow(ctx, `INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Jago','BANK','FULL_LEDGER') RETURNING id`, f.householdID).Scan(&s.accountID))
	tg6Chk(f.pool.QueryRow(ctx, `INSERT INTO wealth_account(household_id,name,institution,side,wealth_type,usage_role) VALUES($1,'Bibit','Bibit','ASSET','MUTUAL_FUND','INVESTMENT') RETURNING id`, f.householdID).Scan(&s.wealthID))
	var itemID string
	tg6Chk(f.pool.QueryRow(ctx, `INSERT INTO wealth_observation(household_id,institution,account_hint,observed_value_idr,status) VALUES($1,'Test Bank','Investasi',5000000,'PENDING') RETURNING id`, f.householdID).Scan(&s.obsID))
	tg6Chk(f.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,wealth_observation_id,review_type,status,decision) VALUES($1,$2,'WEALTH_OBSERVATION_CONFIRMATION','OPEN','{"version":1,"reasonCode":"WEALTH_OBSERVATION_CONFIRMATION","allowedActions":["SET_WEALTH_ACCOUNT","IGNORE"]}'::jsonb) RETURNING id`, f.householdID, s.obsID).Scan(&itemID))
	tg6Chk(f.pool.QueryRow(ctx, `INSERT INTO review_request(household_id,review_item_id,review_type,status,telegram_chat_id) VALUES($1,$2,'WEALTH_OBSERVATION_CONFIRMATION','OPEN',$3) RETURNING id`, f.householdID, itemID, f.chatID).Scan(&s.reviewID))
	_, err := f.pool.Exec(ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_DETAIL')`, s.reviewID)
	tg6Chk(err)
	_, err = f.pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,$3)`, s.reviewID, f.chatID, messageID)
	tg6Chk(err)
	binding, err := s.p.exactAgentReviewBinding(ctx, f.householdID, f.chatID, messageID)
	tg6Chk(err)
	if binding == nil || binding.TargetID != s.obsID {
		tg6Dief("binding=%#v", binding)
	}
	s.binding = binding
	return s
}

func (s tg6AssetScene) state() *agentState {
	state := *s.f.state
	state.ReviewBinding = s.binding
	state.Now = time.Now().In(jakartaLocation())
	state.Update.Message.ReplyToMessage = &struct {
		MessageID int64 `json:"message_id"`
	}{MessageID: s.binding.TelegramMessageID}
	return &state
}

func (s tg6AssetScene) propose(state *agentState) agentToolResult {
	args := map[string]any{"source_account_hint": "Jago", "wealth_account_hint": "Bibit", "date_reference": "TODAY", "explicit_date": nil, "local_time": "09:30"}
	result, _, err := s.p.agentProposeAssetPurchase(context.Background(), state, gateway.ToolCall{CallID: "asset-purchase", Name: toolProposeAssetPurchase}, args)
	tg6Chk(err)
	return result
}

func (s tg6AssetScene) confirm(yes bool, token string) bool {
	handled, err := s.p.processPendingAssetPurchase(context.Background(), s.f.householdID, s.f.update, s.f.sourceID, yes, token)
	tg6Chk(err)
	return handled
}

func (s tg6AssetScene) wantUntouched() error {
	ctx := context.Background()
	var transactions int
	var observation, review string
	tg6Chk(s.f.pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1 AND purpose='ASSET_PURCHASE'`, s.f.householdID).Scan(&transactions))
	tg6Chk(s.f.pool.QueryRow(ctx, `SELECT wo.status,r.status FROM wealth_observation wo,review_request r WHERE wo.id=$1 AND r.id=$2`, s.obsID, s.reviewID).Scan(&observation, &review))
	if transactions != 0 || observation != "PENDING" || review != "OPEN" {
		return fmt.Errorf("asset purchase leaked: transactions=%d observation=%s review=%s", transactions, observation, review)
	}
	return nil
}

func (s tg6AssetScene) tg6InsertTransfer(typ, status string) {
	ctx := context.Background()
	var at string
	tg6Chk(s.f.pool.QueryRow(ctx, `SELECT context_json->'asset_purchase'->>'transaction_at' FROM review_conversation WHERE review_request_id=$1`, s.reviewID).Scan(&at))
	_, err := s.f.pool.Exec(ctx, `INSERT INTO transaction(household_id,account_id,type,status,amount,currency,transaction_at,created_by_user_id) VALUES($1,$2,$3,$4,5000000,'IDR',$5::timestamptz,$6)`, s.f.householdID, s.accountID, typ, status, at, s.f.userID)
	tg6Chk(err)
}

func tg6AssetCase(name string) error {
	ctx := context.Background()
	return tg6Recover(func() error {
		switch name {
		case "confirm":
			s := tg6NewAssetScene("asset-purchase-confirm", 701)
			result := s.propose(s.state())
			if result.Status != "PENDING_CONFIRMATION" || result.confirmationToken == "" {
				return fmt.Errorf("proposal result = %#v", result)
			}
			if err := s.wantUntouched(); err != nil {
				return err
			}
			if markup := agentPendingMarkup([]agentToolResult{result}); markup == nil || len(markup.InlineKeyboard[0]) != 2 {
				return fmt.Errorf("proposal has no Ya/Batal buttons: %#v", markup)
			}
			if !s.confirm(true, result.confirmationToken) {
				return fmt.Errorf("confirm tap was not handled")
			}
			var transactions int
			var observation, review, source string
			tg6Chk(s.f.pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1 AND account_id=$2 AND type='TRANSFER' AND status='CONFIRMED' AND purpose='ASSET_PURCHASE' AND related_wealth_account_id=$3 AND amount=5000000`, s.f.householdID, s.accountID, s.wealthID).Scan(&transactions))
			tg6Chk(s.f.pool.QueryRow(ctx, `SELECT wo.status,r.status,s.processing_status FROM wealth_observation wo,review_request r,source_event s WHERE wo.id=$1 AND r.id=$2 AND s.id=$3`, s.obsID, s.reviewID, s.f.sourceID).Scan(&observation, &review, &source))
			if transactions != 1 || observation != "DISMISSED" || review != "RESOLVED" || source != "PROCESSED" {
				return fmt.Errorf("inconsistent outcome transactions=%d observation=%s review=%s source=%s", transactions, observation, review, source)
			}
			if s.confirm(true, result.confirmationToken) {
				return fmt.Errorf("a used token confirmed a second time")
			}
			return nil
		case "cancel":
			s := tg6NewAssetScene("asset-purchase-cancel", 702)
			result := s.propose(s.state())
			if !s.confirm(false, result.confirmationToken) {
				return fmt.Errorf("cancel tap was not handled")
			}
			if err := s.wantUntouched(); err != nil {
				return err
			}
			if s.confirm(true, result.confirmationToken) {
				return fmt.Errorf("a cancelled proposal confirmed")
			}
			if err := s.wantUntouched(); err != nil {
				return err
			}
			stale := tg6NewAssetScene("asset-purchase-inactive", 705)
			staged := stale.propose(stale.state())
			_, err := stale.f.pool.Exec(ctx, `UPDATE account SET active=false WHERE id=$1`, stale.accountID)
			tg6Chk(err)
			if !stale.confirm(true, staged.confirmationToken) {
				return fmt.Errorf("confirm tap was not handled")
			}
			if err := stale.wantUntouched(); err != nil {
				return err
			}
			otherChat := tg6NewAssetScene("asset-purchase-chat", 703)
			state := otherChat.state()
			state.Update.Message.Chat.ID = otherChat.f.chatID + 999
			if got := otherChat.propose(state); got.Status != "STALE_REVIEW_BINDING" {
				return fmt.Errorf("proposal from another chat = %#v", got)
			}
			return otherChat.wantUntouched()
		case "rollback":
			s := tg6NewAssetScene("asset-purchase-rollback", 704)
			result := s.propose(s.state())
			s.f.sourceID = "00000000-0000-0000-0000-000000000000"
			handled, err := s.p.processPendingAssetPurchase(ctx, s.f.householdID, s.f.update, s.f.sourceID, true, result.confirmationToken)
			if err == nil || !handled {
				return fmt.Errorf("expected the evidence write to fail, handled=%v err=%v", handled, err)
			}
			return s.wantUntouched()
		case "two-similar":
			s := tg6NewAssetScene("asset-purchase-two-similar", 706)
			result := s.propose(s.state())
			s.tg6InsertTransfer("TRANSFER", "NEEDS_REVIEW")
			s.tg6InsertTransfer("UNCLASSIFIED", "NEEDS_REVIEW")
			if !s.confirm(true, result.confirmationToken) {
				return fmt.Errorf("confirm tap was not handled")
			}
			if err := s.wantUntouched(); err != nil {
				return err
			}
			if outcome := assetPurchaseOutcomeMessage("TRANSFER_RECONCILIATION_REQUIRED", assetPurchaseProposal{}); !tg6ContainsStr(outcome, "Kartu saldonya masih menunggu") {
				return fmt.Errorf("the refusal gives no next step: %q", outcome)
			}
			return nil
		case "reuse":
			s := tg6NewAssetScene("asset-purchase-reuse", 707)
			result := s.propose(s.state())
			s.tg6InsertTransfer("UNCLASSIFIED", "NEEDS_REVIEW")
			if !s.confirm(true, result.confirmationToken) {
				return fmt.Errorf("confirm tap was not handled")
			}
			var transactions int
			tg6Chk(s.f.pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1 AND account_id=$2`, s.f.householdID, s.accountID).Scan(&transactions))
			if transactions != 1 {
				return fmt.Errorf("a new transaction was created beside the existing row: %d", transactions)
			}
			var reply string
			tg6Chk(s.f.pool.QueryRow(ctx, `SELECT payload_json->>'text' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 ORDER BY created_at DESC LIMIT 1`, s.f.chatID).Scan(&reply))
			if !tg6ContainsStr(reply, "transaksi yang sudah ada") {
				return fmt.Errorf("outcome does not say the existing row was used: %q", reply)
			}
			return nil
		case "stage-transfer":
			f := tg6MakeAgent("transfer-stage-binding")
			var accountID string
			tg6Chk(f.pool.QueryRow(ctx, `INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Stage Account','BANK','FULL_LEDGER') RETURNING id`, f.householdID).Scan(&accountID))
			p := NewProcessor(f.pool, nil)
			intent := transferReconciliationIntent{accountID: accountID, amount: "125000", at: time.Now().In(jakartaLocation()), description: "transfer review", purpose: "INTERNAL_TRANSFER"}
			result, synthesize, err := p.agentStageTransferReview(ctx, f.state, gateway.ToolCall{CallID: "stage-transfer", Name: "record_transfer"}, intent, nil, "POSSIBLE_DUPLICATE")
			tg6Chk(err)
			if !synthesize || result.Status != "NEEDS_REVIEW" {
				return fmt.Errorf("unexpected staged result: synthesize=%v result=%#v", synthesize, result)
			}
			var requests, recipients int
			tg6Chk(f.pool.QueryRow(ctx, `SELECT count(*) FROM review_request r JOIN review_item ri ON ri.id=r.review_item_id WHERE ri.source_event_id=$1 AND r.household_id=$2 AND r.status='OPEN'`, f.sourceID, f.householdID).Scan(&requests))
			tg6Chk(f.pool.QueryRow(ctx, `SELECT count(*) FROM review_request_recipient rr JOIN review_request r ON r.id=rr.review_request_id JOIN review_item ri ON ri.id=r.review_item_id WHERE ri.source_event_id=$1 AND rr.telegram_chat_id=$2`, f.sourceID, f.chatID).Scan(&recipients))
			if requests != 1 || recipients != 1 {
				return fmt.Errorf("staged review plumbing requests=%d recipients=%d; want 1/1", requests, recipients)
			}
			return nil
		}
		return fmt.Errorf("unknown asset case %q", name)
	})
}
