package telegram

import (
	"context"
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
