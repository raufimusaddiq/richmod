package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type tg5Fail struct{ msg string }

func (e tg5Fail) Error() string { return e.msg }

func tg5Failf(format string, args ...any) { panic(tg5Fail{fmt.Sprintf(format, args...)}) }

func tg5Die(args ...any) { panic(tg5Fail{fmt.Sprint(args...)}) }

func tg5Chk(err error) {
	if err != nil {
		panic(tg5Fail{err.Error()})
	}
}

func tg5Recover(err *error) {
	if r := recover(); r != nil {
		switch v := r.(type) {
		case tg5Fail:
			*err = v
		case error:
			*err = v
		default:
			*err = fmt.Errorf("%v", r)
		}
	}
}

func tg5Shim(fn func(t *testing.T)) {
	tt := &testing.T{}
	done := make(chan any, 1)
	go func() {
		defer func() { done <- recover() }()
		fn(tt)
	}()
	if r := <-done; r != nil {
		panic(r)
	}
	if tt.Failed() {
		panic(tg5Fail{"subtest failed (see testing output)"})
	}
}

func tg5Run(name string, fn func(t *testing.T)) {
	tg5Shim(fn)
}

func tg5EvidenceTurn(ctx context.Context, f agentIntegrationFixture, p *Processor, text string, replyTo int64) (string, error) {
	var out string
	var err error
	tg5Shim(func(t *testing.T) { out, err = runEvidenceTurn(t, ctx, f, p, text, replyTo) })
	return out, err
}

func tg5SendText(ctx context.Context, f agentIntegrationFixture, p *Processor, text string, replyTo int64) (string, error) {
	var out string
	var err error
	tg5Shim(func(t *testing.T) { out, err = sendText(t, ctx, f, p, text, replyTo) })
	return out, err
}

func tg5MerchantLearning(ctx context.Context, f agentIntegrationFixture, messageID int64, merchantName string) (string, string) {
	var a, b string
	tg5Shim(func(t *testing.T) { a, b = createMerchantLearningReview(t, ctx, f, messageID, merchantName) })
	return a, b
}

func tg5Stamp() int64 { return testsupport.UniqueStamp() }

var (
	tg5PoolOnce sync.Once
	tg5PoolInst *pgxpool.Pool
	tg5PoolErr  error
)

func tg5Pool() *pgxpool.Pool {
	tg5PoolOnce.Do(func() {
		url := os.Getenv("TEST_DATABASE_URL")
		if url == "" {
			tg5PoolErr = tg5Fail{"TEST_DATABASE_URL is not configured"}
			return
		}
		cfg, err := pgxpool.ParseConfig(url)
		if err != nil {
			tg5PoolErr = err
			return
		}
		cfg.MaxConns = 4
		tg5PoolInst, tg5PoolErr = pgxpool.NewWithConfig(context.Background(), cfg)
	})
	if tg5PoolErr != nil {
		panic(tg5PoolErr)
	}
	return tg5PoolInst
}

func tg5AgentFixture(label string) agentIntegrationFixture {
	return tg5MakeAgent(label)
}

func tg5MakeAgent(label string) agentIntegrationFixture {
	ctx := context.Background()
	pool := tg5Pool()
	stamp := tg5Stamp()
	chatID := stamp
	var householdID, userID, sourceID string
	tg5Chk(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("agent %s %d", label, stamp)).Scan(&householdID))
	tg5Chk(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("agent-%s-%d@example.test", label, stamp)).Scan(&userID))
	_, err := pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, householdID, userID)
	tg5Chk(err)
	_, err = pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, chatID, householdID, userID)
	tg5Chk(err)
	tg5Chk(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED') RETURNING id`, householdID, fmt.Sprintf("agent-%s-%d", label, stamp), []byte(fmt.Sprintf("agent-%s-%d", label, stamp))).Scan(&sourceID))
	update := telegramUpdate{}
	update.Message.From.ID = chatID
	update.Message.Chat.ID = chatID
	update.Message.MessageID = 1
	return agentIntegrationFixture{
		pool: pool, householdID: householdID, userID: userID, sourceID: sourceID, chatID: chatID, update: update,
		state: &agentState{SourceEventID: sourceID, HouseholdID: householdID, Update: update, Now: time.Now().In(jakartaLocation()), ModelPhases: 1},
	}
}

func tg5Card() *cardFixture {
	ctx := context.Background()
	pool := tg5Pool()
	f := &cardFixture{t: &testing.T{}, ctx: ctx, pool: pool, chat: tg5Stamp()}
	f.tg5Row(`INSERT INTO household(name) VALUES($1) RETURNING id`, []any{&f.household}, fmt.Sprintf("Cards %d", f.chat))
	f.tg5Row(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, []any{&f.user}, fmt.Sprintf("cards-%d@example.test", f.chat))
	f.tg5Exec(`INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, f.household, f.user)
	f.tg5Exec(`INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, f.chat, f.household, f.user)
	return f
}

func (f *cardFixture) tg5Exec(sql string, args ...any) {
	_, err := f.pool.Exec(f.ctx, sql, args...)
	tg5Chk(err)
}

func (f *cardFixture) tg5Row(sql string, dest []any, args ...any) {
	tg5Chk(f.pool.QueryRow(f.ctx, sql, args...).Scan(dest...))
}

func (f *cardFixture) tg5Id(sql string, args ...any) string {
	var id string
	f.tg5Row(sql, []any{&id}, args...)
	return id
}

func (f *cardFixture) tg5BindCard(itemID, transactionID, reviewType, state string, messageID int64, text string) string {
	request := f.tg5Id(`INSERT INTO review_request(household_id,review_item_id,transaction_id,review_type,status,telegram_chat_id) VALUES($1,$2,NULLIF($3,'')::uuid,$4,'OPEN',$5) RETURNING id`, f.household, itemID, transactionID, reviewType, f.chat)
	f.tg5Exec(`INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id,delivered_text) VALUES($1,$2,$3,$4)`, request, f.chat, messageID, text)
	f.tg5Exec(`INSERT INTO review_conversation(review_request_id,state) VALUES($1,$2)`, request, state)
	return request
}

func (f *cardFixture) tg5Tap(messageID int64, data, text string) {
	source := tg5SeedRaw(f.pool, f.household, "TELEGRAM_CALLBACK", map[string]any{"callback_query": map[string]any{
		"id": "cb", "data": data, "from": map[string]any{"id": f.chat},
		"message": map[string]any{"message_id": messageID, "text": text, "chat": map[string]any{"id": f.chat}},
	}})
	if err := NewProcessor(f.pool, nil).Process(f.ctx, source); err != nil {
		tg5Failf("tap %s: %v", data, err)
	}
}

func (f *cardFixture) tg5Count(sql string, args ...any) int {
	var n int
	f.tg5Row(sql, []any{&n}, args...)
	return n
}

func (f *cardFixture) tg5SendsToChat() int {
	return f.tg5Count(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1`, f.chat)
}

func (f *cardFixture) tg5LastEdit(messageID int64) (string, string) {
	var text, markup string
	f.tg5Row(`SELECT payload_json->>'text',COALESCE(payload_json->'reply_markup','null'::jsonb)::text FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=$2 ORDER BY created_at DESC,id DESC LIMIT 1`, []any{&text, &markup}, f.chat, messageID)
	return text, markup
}

func (f *terminalFixture) tg5Event(id int64) string {
	return tg5SeedRaw(f.pool, f.householdID, "TELEGRAM_TEXT", map[string]any{
		"update_id": f.stamp + id,
		"message": map[string]any{
			"message_id": id, "text": "jelaskan analisis bulan ini",
			"from": map[string]any{"id": f.chatID}, "chat": map[string]any{"id": f.chatID},
		},
	})
}

func (f *terminalFixture) tg5EventStatus(id string) string {
	var status string
	tg5Chk(f.pool.QueryRow(f.ctx, `SELECT processing_status FROM source_event WHERE id=$1`, id).Scan(&status))
	return status
}

func (f *terminalFixture) tg5JobStatus(id string) string {
	var status string
	tg5Chk(f.pool.QueryRow(f.ctx, `SELECT status FROM job WHERE id=$1`, id).Scan(&status))
	return status
}

func (f *terminalFixture) tg5Replies() int {
	var count int
	tg5Chk(f.pool.QueryRow(f.ctx, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'chat_id'=$1 AND payload_json->>'text'=$2`,
		fmt.Sprint(f.chatID), terminalTextFailureMessage).Scan(&count))
	return count
}

func tg5Term() *terminalFixture {
	ctx := context.Background()
	pool := tg5Pool()
	stamp := tg5Stamp()
	f := &terminalFixture{t: &testing.T{}, pool: pool, ctx: ctx, stamp: stamp, chatID: stamp%1_000_000_000 + 7_000_000_000}
	tg5Chk(pool.QueryRow(ctx, "INSERT INTO household(name) VALUES($1) RETURNING id", fmt.Sprintf("Terminal text %d", stamp)).Scan(&f.householdID))
	return f
}

func tg5MemberPool() *pgxpool.Pool { return tg5Pool() }

func tg5Access(pool *pgxpool.Pool) accessFixture {
	ctx := context.Background()
	stamp := tg5Stamp()
	idx := 0
	var f accessFixture
	for _, target := range []*string{&f.household, &f.otherHousehold} {
		idx++
		tg5Chk(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("Member access %d-%d", stamp, idx)).Scan(target))
	}
	tg5Chk(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Member','x') RETURNING id`, fmt.Sprintf("member-access-%d@example.test", stamp)).Scan(&f.user))
	f.telegramID = stamp%8_000_000_000 + 11
	_, err := pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'MEMBER')`, f.household, f.user)
	tg5Chk(err)
	_, err = pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, f.telegramID, f.household, f.user)
	tg5Chk(err)
	return f
}

func tg5DeliveryFixtureT() *deliveryFixture { return tg5MakeDelivery() }

func tg5MakeDelivery() *deliveryFixture {
	ctx := context.Background()
	pool := tg5Pool()
	stamp := tg5Stamp()
	f := &deliveryFixture{pool: pool, ctx: ctx, stamp: stamp, chatA: stamp, chatB: stamp + 1}
	tg5Chk(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("Delivery %d", stamp)).Scan(&f.householdID))
	tg5Chk(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Rina','unused') RETURNING id`, fmt.Sprintf("delivery-a-%d@example.test", stamp)).Scan(&f.userA))
	tg5Chk(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Budi','unused') RETURNING id`, fmt.Sprintf("delivery-b-%d@example.test", stamp)).Scan(&f.userB))
	_, err := pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER'),($1,$3,'MEMBER')`, f.householdID, f.userA, f.userB)
	tg5Chk(err)
	_, err = pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3),($4,$2,$5)`, f.chatA, f.householdID, f.userA, f.chatB, f.userB)
	tg5Chk(err)
	tg5Chk(pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Makan','makan') RETURNING id`, f.householdID).Scan(&f.categoryID))
	f.processor = NewProcessor(pool, boundReviewGateway{})
	return f
}

func tg5SeedRaw(pool *pgxpool.Pool, householdID, kind string, payload map[string]any) string {
	raw, err := json.Marshal(payload)
	tg5Chk(err)
	var sourceID string
	tg5Chk(pool.QueryRow(context.Background(), "INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,$2,$3,now(),$4,'RECEIVED') RETURNING id", householdID, kind, fmt.Sprintf("%s-%d", kind, tg5Stamp()), raw).Scan(&sourceID))
	_, err = pool.Exec(context.Background(), "INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)", sourceID, string(raw))
	tg5Chk(err)
	return sourceID
}

func tg5Count(pool *pgxpool.Pool, ctx context.Context, query string, args ...any) int {
	var n int
	tg5Chk(pool.QueryRow(ctx, query, args...).Scan(&n))
	return n
}

func tg5NewFake() (*Bot, *tg5Fake) { return tg5NewBotFake(nil) }

type tg5Fake struct {
	mu      sync.Mutex
	calls   []tg5Call
	respond func(method string) (int, string)
	server  *httptest.Server
}

type tg5Call struct {
	Method string
	Body   map[string]any
}

func tg5NewBotFake(respond func(method string) (int, string)) (*Bot, *tg5Fake) {
	fake := &tg5Fake{respond: respond}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := strings.TrimPrefix(r.URL.Path, "/bottoken/")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		fake.mu.Lock()
		fake.calls = append(fake.calls, tg5Call{Method: method, Body: body})
		fake.mu.Unlock()
		status, response := http.StatusOK, `{"ok":true,"result":true}`
		if fake.respond != nil {
			status, response = fake.respond(method)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(response))
	}))
	fake.server = server
	bot := NewBot("token")
	bot.base = server.URL
	return bot, fake
}

func (f *tg5Fake) recorded() []tg5Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]tg5Call(nil), f.calls...)
}

func (f *tg5Fake) close() {
	if f.server != nil {
		f.server.Close()
	}
}

func tg5MessageBot(messageID int) (*Bot, *tg5Fake) {
	return tg5NewBotFake(func(method string) (int, string) {
		return 200, fmt.Sprintf(`{"ok":true,"result":{"message_id":%d}}`, messageID)
	})
}

func tg5LastCall(fake *tg5Fake, method string) tg5Call {
	calls := fake.recorded()
	for i := len(calls) - 1; i >= 0; i-- {
		if calls[i].Method == method {
			return calls[i]
		}
	}
	tg5Failf("no %s call in %+v", method, calls)
	return tg5Call{}
}

func tg5RunContractRows(rows []contractRow) {
	for _, row := range rows {
		tg5ContractRow(row.kind, row.options, row.run)
	}
}

func tg5ContractRow(kind string, options []contractOption, run func(*contractHarness)) {
	h := tg5NewHarness(kind, options...)
	tg5Shim(func(t *testing.T) {
		h.t = t
		run(h)
		h.deliver()
		h.wantNoBoundPrompt()
	})
}

func tg5NewHarness(kind string, options ...contractOption) *contractHarness {
	var out *contractHarness
	tg5Shim(func(t *testing.T) {
		ctx := context.Background()
		f := tg5MakeAgent("contract")
		picker := &scriptedPicker{}
		h := &contractHarness{t: t, ctx: ctx, f: f, p: NewProcessor(f.pool, picker), picker: picker, kind: kind, txType: "EXPENSE",
			chatB: tg5Stamp() + contractStampOffset.Add(1), checked: map[string]bool{}, markups: map[int64][]string{}, texts: map[int64]string{}}
		for index, row := range [][3]string{{"Makan", "makan"}, {"Transportasi", "transportasi"}, {"Belanja", "belanja"}} {
			h.exec(`INSERT INTO category(household_id,name,slug,sort_order) VALUES($1,$2,$3,$4)`, f.householdID, row[0], row[1], index+1)
		}
		for _, option := range options {
			option(h)
		}
		h.openReview()
		out = h
	})
	return out
}

func (f *deliveryFixture) tg5Transaction(sourceType string) string {
	var out string
	tg5Shim(func(t *testing.T) { out = f.transaction(t, sourceType) })
	return out
}
func (f *deliveryFixture) tg5Enqueue(transactionID string, chat, replyTo int64) string {
	var out string
	tg5Shim(func(t *testing.T) { out = f.enqueue(t, transactionID, chat, replyTo) })
	return out
}
func (f *deliveryFixture) tg5Sends(requestID string, chat int64) []queuedSend {
	var out []queuedSend
	tg5Shim(func(t *testing.T) { out = f.sends(t, requestID, chat) })
	return out
}
func (f *deliveryFixture) tg5DeliveryStatus(requestID string, chat int64) string {
	var out string
	tg5Shim(func(t *testing.T) { out = f.deliveryStatus(t, requestID, chat) })
	return out
}
func (f *deliveryFixture) tg5Resolve(requestID string) {
	tg5Shim(func(t *testing.T) { f.resolve(t, requestID) })
}

func tg5SeedEvidence(ctx context.Context, f agentIntegrationFixture, label string, o evidenceSeedOptions) evidenceSeed {
	var s evidenceSeed
	stamp := tg5Stamp()
	tg5Chk(f.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_message_id,telegram_chat_id) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSED',NULLIF($4::bigint,0),CASE WHEN $4::bigint>0 THEN $5::bigint END) RETURNING id`,
		f.householdID, fmt.Sprintf("ev-%s-%d", label, stamp), []byte(fmt.Sprintf("ev-%s-%d", label, stamp)), o.messageID, f.chatID).Scan(&s.sourceID))
	payload, _ := json.Marshal(map[string]any{"caption": o.caption, "telegram_user_id": f.chatID})
	_, err := f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2)`, s.sourceID, string(payload))
	tg5Chk(err)
	tg5Chk(f.pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',3,1,1,$3) RETURNING id`,
		f.householdID, []byte(fmt.Sprintf("hash-%s-%d", label, stamp)), fmt.Sprintf("test/%s-%d.jpg", label, stamp)).Scan(&s.attachmentID))
	tg5Chk(f.pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'RECEIPT','EXTRACTED') RETURNING id`,
		f.householdID, s.sourceID, s.attachmentID).Scan(&s.documentID))
	if o.amount != "" {
		_, err = f.pool.Exec(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,transaction_at,merchant_raw,description,confidence,proposal_status) VALUES($1,$2,'EXPENSE',$3,now(),$4,'belanja',0.9,'NEEDS_REVIEW')`,
			f.householdID, s.sourceID, o.amount, o.merchant)
		tg5Chk(err)
	}
	if o.linkTransaction {
		var categoryID string
		tg5Chk(f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,$2,$3) RETURNING id`, f.householdID, "Dining "+label, "dining-"+label).Scan(&categoryID))
		tg5Chk(f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,category_id,created_by_user_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',$2,'IDR',now(),$3,$4,now()) RETURNING id`,
			f.householdID, o.amount, categoryID, f.userID).Scan(&s.transactionID))
		_, err = f.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'RECEIPT_IMAGE')`, s.transactionID, s.sourceID)
		tg5Chk(err)
	}
	if o.openReview {
		decision := `{"version":1,"reasonCode":"MISSING_TRANSACTION_DATE","missingFacts":["transaction_at"],"allowedActions":["SET_DATE","IGNORE"],"knownFacts":{},"decisionClass":"HUMAN_FACT","decisionSource":"GO","decisionPolicyVersion":"t","whyNotAutoConfirm":"t","interactionMode":"FREE_TEXT","subject":{"type":"document","id":"x"}}`
		tg5Chk(f.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,document_id,source_event_id,review_type,status,decision) VALUES($1,$2,$3,'MISSING_TRANSACTION_DATE','OPEN',$4::jsonb) RETURNING id`,
			f.householdID, s.documentID, s.sourceID, decision).Scan(&s.reviewItemID))
	}
	return s
}

func tg5UbahScene() *ubahScene {
	f := tg5Card()
	first := f.tg5Id(`INSERT INTO category(household_id,name,slug) VALUES($1,'Galon Isi Ulang','galon') RETURNING id`, f.household)
	other := f.tg5Id(`INSERT INTO category(household_id,name,slug) VALUES($1,'Makan Siang','makan-siang') RETURNING id`, f.household)
	merchant := f.tg5Id(`INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Tins Mart') RETURNING id`, f.household)
	transaction := f.tg5Id(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,merchant_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',23000,now(),$2) RETURNING id`, f.household, merchant)
	item := f.tg5Id(`INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","decisionClass":"EVIDENCE_GAP","missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, f.household, transaction)
	scene := &ubahScene{f: f, item: item, tx: transaction, other: other, messageID: 17}
	scene.request = f.tg5BindCard(item, transaction, "AMBIGUOUS_CATEGORY", "AWAITING_CATEGORY", scene.messageID, "🟡 Kategori belum pasti")
	f.tg5Exec(`INSERT INTO review_request_message(household_id,review_request_id,recipient_id,telegram_chat_id,telegram_message_id) SELECT $1,review_request_id,id,telegram_chat_id,telegram_message_id FROM review_request_recipient WHERE review_request_id=$2`, f.household, scene.request)
	f.tg5Tap(17, "review:cat:"+first, "🟡 Kategori belum pasti")
	f.tg5Tap(17, "review:once", "question")
	return scene
}

func (f *deliveryFixture) tg5PositionRefreshJobs(chat int64) []queuedSend {
	var out []queuedSend
	tg5Shim(func(t *testing.T) { out = f.positionRefreshJobs(t, chat) })
	return out
}
