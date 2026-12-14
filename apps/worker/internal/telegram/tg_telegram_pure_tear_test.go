package telegram

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type tgPureAct struct {
	Op      string   `json:"op"`
	HasChat bool     `json:"hasChat"`
	HasText bool     `json:"hasText"`
	HasMsg  bool     `json:"hasMsg"`
	HasSrc  bool     `json:"hasSrc"`
	HasFile bool     `json:"hasFile"`
	HasUser bool     `json:"hasUser"`
	Extra   bool     `json:"extra"`
	Unknown bool     `json:"unknown"`
	Broken  bool     `json:"broken"`
	Refresh bool     `json:"refresh"`
	Chat    int64    `json:"chat"`
	Message int64    `json:"message"`
	TgUser  int64    `json:"tgUser"`
	Text    string   `json:"text"`
	Source  string   `json:"source"`
	File    string   `json:"file"`
	User    string   `json:"user"`
	Status  int      `json:"status"`
	Desc    string   `json:"desc"`
	Prefix  string   `json:"prefix"`
	Shout   bool     `json:"shout"`
	Retry   int      `json:"retry"`
	Plain   bool     `json:"plain"`
	Words   []string `json:"words"`
	Sep     string   `json:"sep"`
	PadL    int      `json:"padL"`
	PadR    int      `json:"padR"`
	Limit   int      `json:"limit"`
	Month   int      `json:"month"`
	Day     int      `json:"day"`
	Hour    int      `json:"hour"`
	Minute  int      `json:"minute"`
	Pages   int      `json:"pages"`
	Bytes   int64    `json:"bytes"`
	Size    int64    `json:"size"`
}

const tgPureMarkup = `{"inline_keyboard":[[{"text":"A","callback_data":"review:a"}]]}`

func tgPureWrap(fields []string, broken bool) string {
	s := "{" + strings.Join(fields, ",") + "}"
	if broken && len(s) > 1 {
		s = s[:len(s)/2]
	}
	return s
}

func tgPureOptionalSend() []string {
	return []string{`"reply_to_message_id":7`, `"review_request_id":"r1"`, `"settled_card":true`, `"assistant_shown":true`, `"ubah_until":"2026-01-01"`, `"notice":true`, `"reply_markup":` + tgPureMarkup}
}

func tgPureOptionalEdit() []string {
	return []string{`"reply_markup":` + tgPureMarkup, `"review_request_id":"r1"`, `"outcome_request_id":"o1"`, `"outcome_revision":3`}
}

func tgPureOptionalImage() []string {
	return []string{`"file_name":"f.png"`, `"mime_type":"image/png"`, `"caption":"k"`, `"media_group_id":"g1"`, `"message_id":9`}
}

func tgPureSendCase(a tgPureAct) {
	fields := []string{}
	if a.HasChat {
		fields = append(fields, fmt.Sprintf(`"chat_id":%d`, a.Chat))
	}
	if a.HasText {
		fields = append(fields, fmt.Sprintf(`"text":%q`, a.Text))
	}
	if a.Extra {
		fields = append(fields, tgPureOptionalSend()...)
	}
	if a.Unknown {
		fields = append(fields, `"answer":"x"`)
	}
	raw := json.RawMessage(tgPureWrap(fields, a.Broken))
	got, err := DecodeSendPayload(raw)
	accepted := err == nil
	if a.HasChat && a.Chat != 0 && a.HasText && a.Text != "" && !a.Broken && a.Unknown && accepted {
		tgRestFail("payload-send-rejects-unknown", "%s was accepted", raw)
	}
	want := a.HasChat && a.Chat != 0 && a.HasText && a.Text != "" && !a.Unknown && !a.Broken
	if accepted != want {
		tgRestFail("payload-send-accepts", "%s accepted=%v, want %v", raw, accepted, want)
	}
	if !accepted {
		return
	}
	tgRestRequire("payload-send-roundtrip", got.ChatID == a.Chat && got.Text == a.Text, "send payload lost %+v from %s", got, raw)
	re, err2 := json.Marshal(got)
	tgRestMust(err2)
	again, err3 := DecodeSendPayload(re)
	tgRestRequire("payload-send-roundtrip", err3 == nil && reflect.DeepEqual(got, again), "re-decode of %s gave %+v / %v", re, again, err3)
}

func tgPureEditCase(a tgPureAct) {
	fields := []string{}
	if a.HasChat {
		fields = append(fields, fmt.Sprintf(`"chat_id":%d`, a.Chat))
	}
	if a.HasMsg {
		fields = append(fields, fmt.Sprintf(`"message_id":%d`, a.Message))
	}
	if a.HasText {
		fields = append(fields, fmt.Sprintf(`"text":%q`, a.Text))
	}
	if a.Extra {
		fields = append(fields, tgPureOptionalEdit()...)
	}
	if a.Refresh {
		fields = append(fields, `"refresh_position":true`)
	}
	if a.Unknown {
		fields = append(fields, `"tone":"x"`)
	}
	raw := json.RawMessage(tgPureWrap(fields, a.Broken))
	got, err := DecodeEditPayload(raw)
	accepted := err == nil
	haveText := a.HasText && a.Text != ""
	if a.HasChat && a.Chat != 0 && a.HasMsg && a.Message != 0 && !a.Broken && a.Unknown && accepted {
		tgRestFail("payload-edit-rejects-unknown", "%s was accepted", raw)
	}
	want := a.HasChat && a.Chat != 0 && a.HasMsg && a.Message != 0 && (haveText || a.Refresh) && !a.Unknown && !a.Broken
	if accepted != want {
		tgRestFail("payload-edit-accepts", "%s accepted=%v, want %v", raw, accepted, want)
	}
	if !accepted {
		return
	}
	if !haveText {
		tgRestRequire("payload-edit-refresh-position", got.RefreshPosition, "a refresh-only edit lost its position flag: %s", raw)
	}
	tgRestRequire("payload-edit-roundtrip", got.ChatID == a.Chat && got.MessageID == a.Message && (haveText == false || got.Text == a.Text), "edit payload lost %+v from %s", got, raw)
	re, err2 := json.Marshal(got)
	tgRestMust(err2)
	again, err3 := DecodeEditPayload(re)
	tgRestRequire("payload-edit-roundtrip", err3 == nil && reflect.DeepEqual(got, again), "re-decode of %s gave %+v / %v", re, again, err3)
}

func tgPureImageCase(a tgPureAct) {
	fields := []string{}
	if a.HasSrc {
		fields = append(fields, fmt.Sprintf(`"source_event_id":%q`, a.Source))
	}
	if a.HasFile {
		fields = append(fields, fmt.Sprintf(`"file_id":%q`, a.File))
	}
	if a.HasUser {
		fields = append(fields, fmt.Sprintf(`"user_id":%q`, a.User), fmt.Sprintf(`"telegram_user_id":%d`, a.TgUser))
	}
	if a.Extra {
		fields = append(fields, tgPureOptionalImage()...)
	}
	if a.Unknown {
		fields = append(fields, `"caption_v2":"x"`)
	}
	raw := json.RawMessage(tgPureWrap(fields, a.Broken))
	got, err := DecodeImagePayload(raw)
	accepted := err == nil
	if a.HasSrc && a.Source != "" && a.HasFile && a.File != "" && a.HasUser && a.User != "" && a.TgUser != 0 && !a.Broken && a.Unknown && accepted {
		tgRestFail("payload-image-rejects-unknown", "%s was accepted", raw)
	}
	want := a.HasSrc && a.Source != "" && a.HasFile && a.File != "" && a.HasUser && a.User != "" && a.TgUser != 0 && !a.Unknown && !a.Broken
	if accepted != want {
		tgRestFail("payload-image-accepts", "%s accepted=%v, want %v", raw, accepted, want)
	}
	if !accepted {
		return
	}
	tgRestRequire("payload-image-roundtrip", got.SourceEventID == a.Source && got.FileID == a.File && got.UserID == a.User && got.TelegramUserID == a.TgUser, "image payload lost %+v from %s", got, raw)
	re, err2 := json.Marshal(got)
	tgRestMust(err2)
	again, err3 := DecodeImagePayload(re)
	tgRestRequire("payload-image-roundtrip", err3 == nil && reflect.DeepEqual(got, again), "re-decode of %s gave %+v / %v", re, again, err3)
}

var tgPureFinishPhrases = []string{"message is not modified", "message to edit not found", "message can't be edited", "message_id_invalid", "chat not found", "bot was blocked", "user is deactivated"}

var tgPureAwayPhrases = []string{"chat not found", "bot was blocked", "user is deactivated"}

func tgPureContainsAny(lower string, phrases []string) bool {
	for _, phrase := range phrases {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

func tgPureErrorCase(a tgPureAct) {
	desc := a.Desc
	if a.Shout {
		desc = strings.ToUpper(desc)
	}
	full := a.Prefix + desc
	lower := strings.ToLower(full)
	var err error
	if a.Plain {
		err = fmt.Errorf("boom: %s", full)
	} else {
		err = &APIError{Method: "editMessageText", StatusCode: a.Status, Description: full, RetryAfterSeconds: a.Retry}
	}
	if api, ok := err.(*APIError); ok {
		permanent := api.Permanent()
		tgRestRequire("error-permanent-status", permanent == (a.Status == 400 || a.Status == 403), "status %d permanent=%v", a.Status, permanent)
		retry := api.RetryAfter()
		wantRetry := time.Duration(0)
		if a.Status == 429 && a.Retry > 0 {
			wantRetry = time.Duration(a.Retry) * time.Second
		}
		tgRestRequire("error-retry-after", retry == wantRetry, "status %d retry %d gave %v", a.Status, a.Retry, retry)
	}
	finished := !a.Plain && (a.Status == 403 || tgPureContainsAny(lower, tgPureFinishPhrases))
	notModified := !a.Plain && strings.Contains(lower, "message is not modified")
	unreachable := !a.Plain && (a.Status == 403 || tgPureContainsAny(lower, tgPureAwayPhrases))
	rejected := !a.Plain && a.Status >= 400 && a.Status < 500 && a.Status != 429
	if got := editFinished(err); got != finished {
		tgRestFail("edit-classify-finished", "%q finished=%v, want %v", full, got, finished)
	}
	if got := editNotModified(err); got != notModified {
		tgRestFail("edit-classify-notmodified", "%q notModified=%v, want %v", full, got, notModified)
	}
	if got := editUnreachable(err); got != unreachable {
		tgRestFail("edit-classify-unreachable", "%q unreachable=%v, want %v", full, got, unreachable)
	}
	if got := editRejected(err); got != rejected {
		tgRestFail("edit-classify-rejected", "%q rejected=%v, want %v", full, got, rejected)
	}
	if a.Plain {
		tgRestRequire("edit-classify-plain", !editFinished(err) && !editNotModified(err) && !editUnreachable(err) && !editRejected(err), "a non-Telegram error %q was classified", full)
	}
}

func tgPureCleanCase(a tgPureAct) {
	input := strings.Repeat(" ", a.PadL) + strings.Join(a.Words, a.Sep) + strings.Repeat(" ", a.PadR)
	got := clean(input, a.Limit)
	tgRestRequire("clean-bounded", len([]rune(got)) <= a.Limit, "clean(%q, %d) gave %d runes", input, a.Limit, len([]rune(got)))
	tgRestRequire("clean-trimmed", got == strings.TrimSpace(got), "clean left %q", got)
	tgRestRequire("clean-idempotent", clean(got, a.Limit) == got, "clean is not idempotent on %q", got)
	tgRestRequire("clean-no-double-space", !strings.Contains(got, "  "), "clean left %q from %q", got, input)
}

func tgPureDateCase(a tgPureAct) {
	stamp := time.Date(2026, time.Month(a.Month), a.Day, a.Hour, a.Minute, 0, 0, time.UTC)
	local := stamp.In(jakartaLocation())
	date := formatIDDate(stamp)
	parts := strings.Fields(date)
	tgRestRequire("date-shape", len(parts) == 3, "formatIDDate gave %q", date)
	tgRestRequire("date-day", parts[0] == fmt.Sprintf("%02d", local.Day()), "formatIDDate day %q, want %02d", parts[0], local.Day())
	tgRestRequire("date-year", parts[2] == fmt.Sprintf("%04d", local.Year()), "formatIDDate year %q", parts[2])
	tgRestRequire("date-month-indonesian", parts[1] == contractMonths[local.Month()-1], "formatIDDate month %q, want %q", parts[1], contractMonths[local.Month()-1])
	clock := formatIDDateTime(stamp)
	tgRestRequire("date-time-appended", strings.HasPrefix(clock, date) && strings.HasSuffix(clock, fmt.Sprintf("%02d:%02d", local.Hour(), local.Minute())), "formatIDDateTime gave %q for %q", clock, date)
}

const tgPureAlbumPages = 10

var tgPureAlbumBytes int64 = 32 << 20

func tgPureAlbumCase(a tgPureAct) {
	want := a.Pages >= tgPureAlbumPages || a.Bytes+a.Size > tgPureAlbumBytes
	got := albumPageOverflow(a.Pages, a.Bytes, a.Size)
	tgRestRequire("album-cap", got == want, "albumPageOverflow(%d,%d,%d)=%v, want %v", a.Pages, a.Bytes, a.Size, got, want)
}

func tgTelegramPureChoices(*tearhost.World) ([]tearhost.Choice, error) {
	return []tearhost.Choice{
		tearhost.Generated("send", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("send")},
			tearhost.GenField{Name: "hasChat", Gen: tearhost.GBool()},
			tearhost.GenField{Name: "chat", Gen: tearhost.GInt(-300, 300)},
			tearhost.GenField{Name: "hasText", Gen: tearhost.GBool()},
			tearhost.GenField{Name: "text", Gen: tearhost.GElement("Halo", "", "Rp54.000")},
			tearhost.GenField{Name: "extra", Gen: tearhost.GBool()},
			tearhost.GenField{Name: "unknown", Gen: tearhost.GBool()},
			tearhost.GenField{Name: "broken", Gen: tearhost.GBool()},
		), 3),
		tearhost.Generated("edit", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("edit")},
			tearhost.GenField{Name: "hasChat", Gen: tearhost.GBool()},
			tearhost.GenField{Name: "chat", Gen: tearhost.GInt(-300, 300)},
			tearhost.GenField{Name: "hasMsg", Gen: tearhost.GBool()},
			tearhost.GenField{Name: "message", Gen: tearhost.GInt(-50, 50)},
			tearhost.GenField{Name: "hasText", Gen: tearhost.GBool()},
			tearhost.GenField{Name: "text", Gen: tearhost.GElement("Baru", "", "Kartu")},
			tearhost.GenField{Name: "extra", Gen: tearhost.GBool()},
			tearhost.GenField{Name: "refresh", Gen: tearhost.GBool()},
			tearhost.GenField{Name: "unknown", Gen: tearhost.GBool()},
			tearhost.GenField{Name: "broken", Gen: tearhost.GBool()},
		), 3),
		tearhost.Generated("image", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("image")},
			tearhost.GenField{Name: "hasSrc", Gen: tearhost.GBool()},
			tearhost.GenField{Name: "source", Gen: tearhost.GElement("s1", "", "src-2")},
			tearhost.GenField{Name: "hasFile", Gen: tearhost.GBool()},
			tearhost.GenField{Name: "file", Gen: tearhost.GElement("f1", "", "file-2")},
			tearhost.GenField{Name: "hasUser", Gen: tearhost.GBool()},
			tearhost.GenField{Name: "user", Gen: tearhost.GElement("u1", "", "user-2")},
			tearhost.GenField{Name: "tgUser", Gen: tearhost.GInt(-5, 5)},
			tearhost.GenField{Name: "extra", Gen: tearhost.GBool()},
			tearhost.GenField{Name: "unknown", Gen: tearhost.GBool()},
			tearhost.GenField{Name: "broken", Gen: tearhost.GBool()},
		), 3),
		tearhost.Generated("error", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("error")},
			tearhost.GenField{Name: "status", Gen: tearhost.GElement(400, 401, 403, 404, 429, 500, 502)},
			tearhost.GenField{Name: "desc", Gen: tearhost.GElement(
				"message is not modified", "message to edit not found", "message can't be edited",
				"chat not found", "bot was blocked by the user", "user is deactivated", "message_id_invalid", "Bad Gateway",
			)},
			tearhost.GenField{Name: "prefix", Gen: tearhost.GElement("", "Bad Request: ", "Forbidden: ")},
			tearhost.GenField{Name: "shout", Gen: tearhost.GBool()},
			tearhost.GenField{Name: "retry", Gen: tearhost.GInt(0, 5)},
			tearhost.GenField{Name: "plain", Gen: tearhost.GBool()},
		), 3),
		tearhost.Generated("clean", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("clean")},
			tearhost.GenField{Name: "words", Gen: tearhost.GArray(
				tearhost.GOneOf(tearhost.GStringWith("alphanumeric", tgGenInt(1), tgGenInt(4)), tearhost.GElement("✅", "é", "·")),
				tgGenInt(1), tgGenInt(3),
			)},
			tearhost.GenField{Name: "sep", Gen: tearhost.GElement(" ", "  ")},
			tearhost.GenField{Name: "padL", Gen: tearhost.GInt(0, 3)},
			tearhost.GenField{Name: "padR", Gen: tearhost.GInt(0, 3)},
			tearhost.GenField{Name: "limit", Gen: tearhost.GInt(1, 60)},
		), 3),
		tearhost.Generated("date", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("date")},
			tearhost.GenField{Name: "month", Gen: tearhost.GInt(1, 12)},
			tearhost.GenField{Name: "day", Gen: tearhost.GInt(1, 28)},
			tearhost.GenField{Name: "hour", Gen: tearhost.GInt(0, 23)},
			tearhost.GenField{Name: "minute", Gen: tearhost.GInt(0, 59)},
		), 3),
		tearhost.Generated("album", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("album")},
			tearhost.GenField{Name: "pages", Gen: tearhost.GInt(0, 12)},
			tearhost.GenField{Name: "bytes", Gen: tearhost.GInt(int64(tgPureAlbumBytes)-2, int64(tgPureAlbumBytes)+2)},
			tearhost.GenField{Name: "size", Gen: tearhost.GInt(0, 2)},
		), 2),
	}, nil
}

func tgTelegramPureAct(w *tearhost.World, raw tearhost.Raw) (res tearhost.Raw, err error) {
	defer func() {
		if r := recover(); r != nil {
			if f, ok := r.(*tearhost.Failure); ok {
				err = f
				return
			}
			panic(r)
		}
	}()
	var act tgPureAct
	if e := json.Unmarshal(raw, &act); e != nil {
		return nil, e
	}
	switch act.Op {
	case "send":
		tgPureSendCase(act)
	case "edit":
		tgPureEditCase(act)
	case "image":
		tgPureImageCase(act)
	case "error":
		tgPureErrorCase(act)
	case "clean":
		tgPureCleanCase(act)
	case "date":
		tgPureDateCase(act)
	case "album":
		tgPureAlbumCase(act)
	}
	return tearhost.Raw(`{"ok":true}`), nil
}

func tgTelegramPureDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg-telegram-pure",
			Description: "Telegram payload decoding, API error classes, bounded user copy, Indonesian dates and the album cap hold for generated edge inputs",
			MaxSteps:    10,
			Hosts:       []string{"app"},
		},
		Open:    func(tearhost.Ctx) (any, error) { return &struct{}{}, nil },
		Choices: tgTelegramPureChoices,
		Act:     tgTelegramPureAct,
	}
}

func init() { RegisterTear(tgTelegramPureDef()) }
