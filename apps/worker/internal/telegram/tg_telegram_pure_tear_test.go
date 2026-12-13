package telegram

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type tgPureAct struct {
	Op    string `json:"op"`
	Kind  string `json:"kind"`
	Limit int    `json:"limit"`
	Hour  int    `json:"hour"`
	Day   int    `json:"day"`
}

func tgPureSendCase(kind string) {
	valid := SendPayload{ChatID: -100, ReplyToMessageID: 7, Text: "Halo", ReviewRequestID: "r", SettledCard: true, AssistantShown: true, UbahUntil: "2026-01-01", ReplyMarkup: &InlineKeyboardMarkup{InlineKeyboard: [][]InlineKeyboardButton{{{Text: "A", CallbackData: "review:a"}}}}}
	encoded, err := json.Marshal(valid)
	tgRestMust(err)
	switch kind {
	case "valid":
		got, err := DecodeSendPayload(json.RawMessage(fmt.Sprintf(`{"chat_id":-100,"reply_to_message_id":7,"text":"Halo","review_request_id":"r","settled_card":true,"assistant_shown":true,"ubah_until":"2026-01-01","reply_markup":{"inline_keyboard":[[{"text":"A","callback_data":"review:a"}]]}}`)))
		tgRestRequire("payload-send-roundtrip", err == nil && got.Text == "Halo" && got.ChatID == -100 && got.ReplyToMessageID == 7, "a valid send payload was read as %+v / %v", got, err)
		return
	case "no-chat":
		_, err = DecodeSendPayload(json.RawMessage(`{"text":"Halo"}`))
	case "no-text":
		_, err = DecodeSendPayload(json.RawMessage(`{"chat_id":1}`))
	case "unknown-field":
		_, err = DecodeSendPayload(json.RawMessage(`{"chat_id":1,"text":"Halo","answer":"x"}`))
	case "broken":
		_, err = DecodeSendPayload(json.RawMessage(`{"chat_id":`))
	}
	_ = encoded
	tgRestRequire("payload-send-rejects-"+kind, err != nil, "a %s send payload was accepted", kind)
}

func tgPureEditCase(kind string) {
	switch kind {
	case "valid":
		got, err := DecodeEditPayload(json.RawMessage(`{"chat_id":5,"message_id":9,"text":"Baru","review_request_id":"r"}`))
		tgRestRequire("payload-edit-roundtrip", err == nil && got.ChatID == 5 && got.MessageID == 9 && got.Text == "Baru", "a valid edit payload was read as %+v / %v", got, err)
		return
	case "refresh-position":
		got, err := DecodeEditPayload(json.RawMessage(`{"chat_id":5,"message_id":9,"refresh_position":true}`))
		tgRestRequire("payload-edit-refresh-position", err == nil && got.RefreshPosition, "a position refresh was refused: %v", err)
		return
	case "no-chat":
		_, err := DecodeEditPayload(json.RawMessage(`{"message_id":9,"text":"Baru"}`))
		tgRestRequire("payload-edit-rejects-no-chat", err != nil, "an edit without a chat was accepted")
	case "no-message":
		_, err := DecodeEditPayload(json.RawMessage(`{"chat_id":5,"text":"Baru"}`))
		tgRestRequire("payload-edit-rejects-no-message", err != nil, "an edit without a message was accepted")
	case "no-text":
		_, err := DecodeEditPayload(json.RawMessage(`{"chat_id":5,"message_id":9}`))
		tgRestRequire("payload-edit-rejects-no-text", err != nil, "an edit without text was accepted")
	case "unknown-field":
		_, err := DecodeEditPayload(json.RawMessage(`{"chat_id":5,"message_id":9,"text":"Baru","tone":"x"}`))
		tgRestRequire("payload-edit-rejects-unknown", err != nil, "an edit with an unknown field was accepted")
	}
}

func tgPureImageCase(kind string) {
	switch kind {
	case "valid":
		got, err := DecodeImagePayload(json.RawMessage(`{"source_event_id":"s","file_id":"f","user_id":"u","telegram_user_id":4,"media_group_id":"g"}`))
		tgRestRequire("payload-image-roundtrip", err == nil && got.SourceEventID == "s" && got.MediaGroupID == "g", "a valid image payload was read as %+v / %v", got, err)
		return
	case "no-source":
		_, err := DecodeImagePayload(json.RawMessage(`{"file_id":"f","user_id":"u","telegram_user_id":4}`))
		tgRestRequire("payload-image-rejects-no-source", err != nil, "an image payload without a source was accepted")
	case "no-file":
		_, err := DecodeImagePayload(json.RawMessage(`{"source_event_id":"s","user_id":"u","telegram_user_id":4}`))
		tgRestRequire("payload-image-rejects-no-file", err != nil, "an image payload without a file was accepted")
	case "no-user":
		_, err := DecodeImagePayload(json.RawMessage(`{"source_event_id":"s","file_id":"f","user_id":"u"}`))
		tgRestRequire("payload-image-rejects-no-telegram-user", err != nil, "an image payload without a Telegram user was accepted")
	case "unknown-field":
		_, err := DecodeImagePayload(json.RawMessage(`{"source_event_id":"s","file_id":"f","user_id":"u","telegram_user_id":4,"caption_v2":"x"}`))
		tgRestRequire("payload-image-rejects-unknown", err != nil, "an image payload with an unknown field was accepted")
	}
}

func tgPureErrorCase(kind string) {
	switch kind {
	case "permanent":
		for _, status := range []int{400, 401, 403, 404, 429, 500, 502} {
			got := (&APIError{StatusCode: status}).Permanent()
			want := status == http.StatusBadRequest || status == http.StatusForbidden
			tgRestRequire("error-permanent-status", got == want, "status %d permanent=%v", status, got)
		}
		tgRestRequire("error-retry-after-429", (&APIError{StatusCode: 429, RetryAfterSeconds: 3}).RetryAfter() == 3*time.Second, "a 429 retry hint was lost")
		tgRestRequire("error-retry-after-500", (&APIError{StatusCode: 500, RetryAfterSeconds: 3}).RetryAfter() == 0, "a 500 carried a retry hint")
		tgRestRequire("error-retry-after-absent", (&APIError{StatusCode: 429}).RetryAfter() == 0, "a 429 without a hint invented one")
	case "classes":
		cases := []struct {
			status int
			desc   string
			finish bool
			same   bool
			away   bool
		}{
			{400, "Bad Request: message is not modified", true, true, false},
			{400, "Bad Request: message to edit not found", true, false, false},
			{400, "Bad Request: message can't be edited", true, false, false},
			{400, "Bad Request: chat not found", true, false, true},
			{400, "Bad Request: message_id_invalid", true, false, false},
			{403, "Forbidden: bot was blocked by the user", true, false, true},
			{404, "Not Found", false, false, false},
			{500, "Internal Server Error", false, false, false},
		}
		for _, c := range cases {
			err := &APIError{Method: "editMessageText", StatusCode: c.status, Description: c.desc}
			if editFinished(err) != c.finish {
				tgRestFail("edit-classify-finished", "%d %q finished=%v", c.status, c.desc, editFinished(err))
			}
			if editNotModified(err) != c.same {
				tgRestFail("edit-classify-notmodified", "%d %q notModified=%v", c.status, c.desc, editNotModified(err))
			}
			if editUnreachable(err) != c.away {
				tgRestFail("edit-classify-unreachable", "%d %q unreachable=%v", c.status, c.desc, editUnreachable(err))
			}
		}
		tgRestRequire("edit-classify-rejected", editRejected(&APIError{StatusCode: 400}) && !editRejected(&APIError{StatusCode: 429}) && !editRejected(&APIError{StatusCode: 500}), "the edit rejection classes are wrong")
		tgRestRequire("edit-classify-plain", !editFinished(fmt.Errorf("boom")) && !editUnreachable(fmt.Errorf("boom")) && !editRejected(fmt.Errorf("boom")), "a non-Telegram error was classified")
	}
}

func tgPureCleanCase(kind string, limit int) {
	var input string
	switch kind {
	case "plain":
		input = "  Halo dunia  "
	case "unicode":
		input = "  ✅ Tersimpan: Warung · Rp25.000  "
	case "long":
		input = strings.Repeat("é", limit+37)
	case "empty":
		input = "   "
	}
	got := clean(input, limit)
	if runs := []rune(got); len(runs) > limit {
		tgRestFail("clean-bounded", "clean(%d runes, %d) produced %d runes", len([]rune(input)), limit, len(runs))
	}
	if got != strings.TrimSpace(got) {
		tgRestFail("clean-trimmed", "clean left %q", got)
	}
	if clean(got, limit) != got {
		tgRestFail("clean-idempotent", "clean is not idempotent on %q", got)
	}
	if strings.Contains(got, "  ") {
		tgRestFail("clean-no-double-space", "clean left %q", got)
	}
}

func tgPureDateCase(hour, day int) {
	stamp := time.Date(2026, time.Month(day%12+1), day%28+1, hour, 34, 0, 0, time.UTC)
	local := stamp.In(jakartaLocation())
	date := formatIDDate(stamp)
	parts := strings.Fields(date)
	tgRestRequire("date-shape", len(parts) == 3, "formatIDDate gave %q", date)
	tgRestRequire("date-day", parts[0] == fmt.Sprintf("%02d", local.Day()), "formatIDDate day %q, want %02d", parts[0], local.Day())
	tgRestRequire("date-year", parts[2] == fmt.Sprintf("%04d", local.Year()), "formatIDDate year %q", parts[2])
	tgRestRequire("date-month-indonesian", parts[1] == indonesianMonths[local.Month()-1], "formatIDDate month %q, want %q", parts[1], indonesianMonths[local.Month()-1])
	clock := formatIDDateTime(stamp)
	tgRestRequire("date-time-appended", strings.HasPrefix(clock, date) && strings.HasSuffix(clock, fmt.Sprintf("%02d:%02d", local.Hour(), local.Minute())), "formatIDDateTime gave %q for %q", clock, date)
}

func tgPureAlbumCase(kind string) {
	var pages int
	var bytes int64
	switch kind {
	case "under":
		pages, bytes = 9, 32<<20-1
	case "page-cap":
		pages, bytes = MaxAlbumPages, 0
	case "byte-cap":
		pages, bytes = 1, MaxAlbumBytes
	}
	want := pages >= MaxAlbumPages || bytes+1 > MaxAlbumBytes
	got := albumPageOverflow(pages, bytes, 1)
	tgRestRequire("album-cap-"+kind, got == want, "albumPageOverflow(%d,%d,1)=%v, want %v", pages, bytes, got, want)
}

func tgTelegramPureDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg-telegram-pure",
			Description: "Telegram payload decoding, API error classes, bounded user copy, Indonesian dates and the album cap hold for generated edge inputs",
			MaxSteps:    10,
			Concurrency: 2,
			Hosts:       []string{"app"},
		},
		Open: func(tearhost.Ctx) (any, error) { return &struct{}{}, nil },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("send", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("send")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("valid", "valid", "no-chat", "no-text", "unknown-field", "broken")},
				), 3),
				tearhost.Generated("edit", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("edit")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("valid", "valid", "refresh-position", "no-chat", "no-message", "no-text", "unknown-field")},
				), 3),
				tearhost.Generated("image", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("image")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("valid", "valid", "no-source", "no-file", "no-user", "unknown-field")},
				), 3),
				tearhost.Generated("error", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("error")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("permanent", "permanent", "classes")},
				), 3),
				tearhost.Generated("clean", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("clean")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("plain", "unicode", "long", "empty")},
					tearhost.GenField{Name: "limit", Gen: tearhost.GInt(1, 4000)},
				), 3),
				tearhost.Generated("date", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("date")},
					tearhost.GenField{Name: "hour", Gen: tearhost.GInt(0, 23)},
					tearhost.GenField{Name: "day", Gen: tearhost.GInt(1, 28)},
				), 3),
				tearhost.Generated("album", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("album")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("under", "under", "page-cap", "byte-cap")},
				), 2),
			}, nil
		},
		Act: func(_ *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act tgPureAct
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			switch act.Op {
			case "send":
				tgPureSendCase(act.Kind)
			case "edit":
				tgPureEditCase(act.Kind)
			case "image":
				tgPureImageCase(act.Kind)
			case "error":
				tgPureErrorCase(act.Kind)
			case "clean":
				tgPureCleanCase(act.Kind, act.Limit)
			case "date":
				tgPureDateCase(act.Hour, act.Day)
			case "album":
				tgPureAlbumCase(act.Kind)
			}
			return tearhost.Raw(`{"ok":true}`), nil
		},
	}
}

func init() { RegisterTear(tgTelegramPureDef()) }
