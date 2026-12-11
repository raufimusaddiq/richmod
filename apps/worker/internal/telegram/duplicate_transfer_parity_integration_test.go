package telegram

import (
	"context"
	"encoding/json"
	"os"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func callbackUpdate(chatID, messageID int64, data string) telegramUpdate {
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

var _ = context.Background
var _ = json.Marshal
var _ = os.Getenv
var _ = testsupport.UniqueStamp
