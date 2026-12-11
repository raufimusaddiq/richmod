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

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type fakeTelegramCall struct {
	Method string
	Body   map[string]any
}

type fakeTelegram struct {
	mu      sync.Mutex
	calls   []fakeTelegramCall
	respond func(method string) (int, string)
}

func newFakeTelegram(t *testing.T, respond func(method string) (int, string)) (*Bot, *fakeTelegram) {
	t.Helper()
	fake := &fakeTelegram{respond: respond}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := strings.TrimPrefix(r.URL.Path, "/bottoken/")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		fake.mu.Lock()
		fake.calls = append(fake.calls, fakeTelegramCall{Method: method, Body: body})
		fake.mu.Unlock()
		status, response := http.StatusOK, `{"ok":true,"result":true}`
		if fake.respond != nil {
			status, response = fake.respond(method)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(response))
	}))
	t.Cleanup(server.Close)
	bot := NewBot("token")
	bot.base = server.URL
	return bot, fake
}

func (f *fakeTelegram) recorded() []fakeTelegramCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeTelegramCall(nil), f.calls...)
}

type retireFixture struct {
	pool                   *pgxpool.Pool
	householdID, requestID string
	chatA, chatB, chatC    int64
	recipientA, recipientB string
}

func seedRetireFixture(t *testing.T) retireFixture {
	t.Helper()
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	stamp := testsupport.UniqueStamp()
	f := retireFixture{pool: pool, chatA: stamp, chatB: stamp + 1, chatC: stamp + 2}
	var transactionID, itemID string
	mustAgentTest(t, pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("Retire cards %d", stamp)).Scan(&f.householdID))
	mustAgentTest(t, pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at) VALUES($1,'EXPENSE','NEEDS_REVIEW',55000,now()) RETURNING id`, f.householdID).Scan(&transactionID))
	mustAgentTest(t, pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM"]}'::jsonb) RETURNING id`, f.householdID, transactionID).Scan(&itemID))
	mustAgentTest(t, pool.QueryRow(ctx, `INSERT INTO review_request(review_item_id,household_id,transaction_id,review_type,status) VALUES($1,$2,$3,'AMBIGUOUS_CATEGORY','OPEN') RETURNING id`, itemID, f.householdID, transactionID).Scan(&f.requestID))
	mustAgentTest(t, pool.QueryRow(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id,delivered_text) VALUES($1,$2,31,'🟡 Perlu ditinjau') RETURNING id`, f.requestID, f.chatA).Scan(&f.recipientA))
	mustAgentTest(t, pool.QueryRow(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,32) RETURNING id`, f.requestID, f.chatB).Scan(&f.recipientB))
	_, err = pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id) VALUES($1,$2)`, f.requestID, f.chatC)
	mustAgentTest(t, err)
	return f
}

func (f retireFixture) retireJobs(t *testing.T) []RetireCardPayload {
	t.Helper()
	rows, err := f.pool.Query(context.Background(), `SELECT payload_json::text,lane FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND payload_json->>'review_request_id'=$1 ORDER BY payload_json->>'message_id',created_at`, f.requestID)
	mustAgentTest(t, err)
	defer rows.Close()
	var payloads []RetireCardPayload
	for rows.Next() {
		var raw, lane string
		mustAgentTest(t, rows.Scan(&raw, &lane))
		if lane != "INTERACTIVE" {
			t.Fatalf("retire job lane=%s, want INTERACTIVE", lane)
		}
		payload, err := DecodeRetireCardPayload(json.RawMessage(raw))
		if err != nil {
			t.Fatalf("trigger payload does not decode: %v (%s)", err, raw)
		}
		payloads = append(payloads, payload)
	}
	mustAgentTest(t, rows.Err())
	return payloads
}
