package telegram

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type cardFixture struct {
	t         *testing.T
	ctx       context.Context
	pool      *pgxpool.Pool
	household string
	user      string
	chat      int64
}

func newCardFixture(t *testing.T) *cardFixture {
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
	f := &cardFixture{t: t, ctx: ctx, pool: pool, chat: testsupport.UniqueStamp()}
	f.row(`INSERT INTO household(name) VALUES($1) RETURNING id`, []any{&f.household}, fmt.Sprintf("Cards %d", f.chat))
	f.row(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, []any{&f.user}, fmt.Sprintf("cards-%d@example.test", f.chat))
	f.exec(`INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, f.household, f.user)
	f.exec(`INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, f.chat, f.household, f.user)
	return f
}

func (f *cardFixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(f.ctx, sql, args...); err != nil {
		f.t.Fatalf("%v\n%s", err, sql)
	}
}

func (f *cardFixture) row(sql string, dest []any, args ...any) {
	f.t.Helper()
	if err := f.pool.QueryRow(f.ctx, sql, args...).Scan(dest...); err != nil {
		f.t.Fatalf("%v\n%s", err, sql)
	}
}

func (f *cardFixture) id(sql string, args ...any) string {
	f.t.Helper()
	var id string
	f.row(sql, []any{&id}, args...)
	return id
}

func (f *cardFixture) bindCard(itemID, transactionID, reviewType, state string, messageID int64, text string) string {
	f.t.Helper()
	request := f.id(`INSERT INTO review_request(household_id,review_item_id,transaction_id,review_type,status,telegram_chat_id) VALUES($1,$2,NULLIF($3,'')::uuid,$4,'OPEN',$5) RETURNING id`, f.household, itemID, transactionID, reviewType, f.chat)
	f.exec(`INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id,delivered_text) VALUES($1,$2,$3,$4)`, request, f.chat, messageID, text)
	f.exec(`INSERT INTO review_conversation(review_request_id,state) VALUES($1,$2)`, request, state)
	return request
}

func (f *cardFixture) tap(messageID int64, data, text string) {
	f.t.Helper()
	source := seedTelegramRaw(f.t, f.pool, f.household, "TELEGRAM_CALLBACK", map[string]any{"callback_query": map[string]any{
		"id": "cb", "data": data, "from": map[string]any{"id": f.chat},
		"message": map[string]any{"message_id": messageID, "text": text, "chat": map[string]any{"id": f.chat}},
	}})
	if err := NewProcessor(f.pool, nil).Process(f.ctx, source); err != nil {
		f.t.Fatalf("tap %s: %v", data, err)
	}
}

func (f *cardFixture) count(sql string, args ...any) int {
	f.t.Helper()
	var n int
	f.row(sql, []any{&n}, args...)
	return n
}

func (f *cardFixture) sendsToChat() int {
	return f.count(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1`, f.chat)
}

func (f *cardFixture) lastEdit(messageID int64) (string, string) {
	f.t.Helper()
	var text, markup string
	f.row(`SELECT payload_json->>'text',COALESCE(payload_json->'reply_markup','null'::jsonb)::text FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=$2 ORDER BY created_at DESC,id DESC LIMIT 1`, []any{&text, &markup}, f.chat, messageID)
	return text, markup
}

func categoryChooserMarkup(ctx context.Context, tx pgx.Tx, reviewID string, page int) *InlineKeyboardMarkup {
	chooser, err := loadCategoryPage(ctx, tx, reviewID, page)
	if err != nil {
		return nil
	}
	return &InlineKeyboardMarkup{InlineKeyboard: chooser.keyboard()}
}
