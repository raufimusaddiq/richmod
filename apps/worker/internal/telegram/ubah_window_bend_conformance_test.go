package telegram

import (
	"context"
	"strings"
	"testing"
	"time"
)

func ubahBoundaryTap(t *testing.T, p *Processor, f *cardFixture, messageID int64, data, text string) bool {
	t.Helper()
	source := seedTelegramRaw(t, f.pool, f.household, "TELEGRAM_CALLBACK", map[string]any{"callback_query": map[string]any{
		"id": "cb", "data": data, "from": map[string]any{"id": f.chat},
		"message": map[string]any{"message_id": messageID, "text": text, "chat": map[string]any{"id": f.chat}},
	}})
	update := telegramUpdate{}
	update.CallbackQuery = &telegramCallbackQuery{ID: "cb", Data: data}
	update.CallbackQuery.From.ID = f.chat
	update.CallbackQuery.Message.MessageID = messageID
	update.CallbackQuery.Message.Text = text
	update.CallbackQuery.Message.Chat.ID = f.chat
	handled, err := p.processUbahTap(context.Background(), source, f.household, update)
	if err != nil {
		t.Fatalf("tap %s: %v", data, err)
	}
	return handled
}

func ubahUntil(t *testing.T, f *cardFixture, request string) time.Time {
	t.Helper()
	var raw string
	f.row(`SELECT context_json->'ubah'->>'until' FROM review_conversation WHERE review_request_id=$1`, []any{&raw}, request)
	at, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		t.Fatalf("ubah until %q: %v", raw, err)
	}
	return at
}

func TestUbahWindowMatchesBendModel(t *testing.T) {
	s := newUbahScene(t)
	f := s.f
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, jakartaLocation())
	until := base.Add(10 * time.Minute)
	f.exec(`UPDATE review_conversation SET context_json=jsonb_set(context_json,'{ubah,until}',to_jsonb($2::text)) WHERE review_request_id=$1`, s.request, until.UTC().Format(time.RFC3339Nano))
	var before string
	f.row(`SELECT category_id::text FROM transaction WHERE id=$1`, []any{&before}, s.tx)
	editsBefore := f.count(`SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, s.tx)

	p := NewProcessor(f.pool, nil)
	p.now = func() time.Time { return base }
	text, _ := f.lastEdit(17)
	if !ubahBoundaryTap(t, p, f, 17, callbackUbah, text) {
		t.Fatal("an in-window tap must be handled")
	}
	text, _ = f.lastEdit(17)
	if !ubahBoundaryTap(t, p, f, 17, callbackUbahCategory, text) {
		t.Fatal("the category chooser must be handled")
	}
	text, _ = f.lastEdit(17)
	if !ubahBoundaryTap(t, p, f, 17, callbackCategory+s.other, text) {
		t.Fatal("the category tap must be handled")
	}
	var after string
	f.row(`SELECT category_id::text FROM transaction WHERE id=$1`, []any{&after}, s.tx)
	if after != s.other || f.count(`SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, s.tx) != editsBefore+1 {
		t.Fatalf("in-window edit must change the transaction once: %s -> %s", before, after)
	}
	if got := ubahUntil(t, f, s.request); !got.Equal(until) {
		t.Fatalf("a tap must never extend the window: until %s -> %s", until, got)
	}

	text, _ = f.lastEdit(17)
	p.now = func() time.Time { return until }
	if !ubahBoundaryTap(t, p, f, 17, callbackUbah, text) {
		t.Fatal("a tap at the deadline must be handled")
	}
	var closed string
	f.row(`SELECT COALESCE(context_json->'ubah'->>'closed','false') FROM review_conversation WHERE review_request_id=$1`, []any{&closed}, s.request)
	if closed != "true" {
		t.Fatalf("a tap at the deadline must close the window, closed=%s", closed)
	}
	if got := ubahUntil(t, f, s.request); !got.Equal(until) {
		t.Fatalf("a tap at the deadline must not extend it: %s -> %s", until, got)
	}
	text, _ = f.lastEdit(17)
	before = after
	p.now = func() time.Time { return until.Add(time.Second) }
	if !ubahBoundaryTap(t, p, f, 17, callbackCategory+s.other, text) {
		t.Fatal("a tap after the deadline must be handled")
	}
	f.row(`SELECT category_id::text FROM transaction WHERE id=$1`, []any{&after}, s.tx)
	if after != before || f.count(`SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, s.tx) != editsBefore+1 {
		t.Fatal("a closed-window tap must change nothing")
	}
	if _, markup := f.lastEdit(17); strings.Contains(markup, "review:") {
		t.Fatalf("the closed card must lose its Ubah button: %s", markup)
	}
}
