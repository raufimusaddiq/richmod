package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type tg1PureOp struct {
	Want     *string `json:"want"`
	WantFin  *bool   `json:"want_fin"`
	WantRej  *bool   `json:"want_rej"`
	Op       string  `json:"op"`
	Text     string  `json:"text"`
	Amount   string  `json:"amount"`
	Merchant string  `json:"merchant"`
	Status   string  `json:"status"`
	Outcome  string  `json:"outcome"`
	Code     int     `json:"code"`
	Desc     string  `json:"desc"`
	Msg      string  `json:"msg"`
	From     string  `json:"from"`
	To       string  `json:"to"`
}

func tg1PureAct(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
	var op tg1PureOp
	var holder struct {
		Msg *string `json:"msg"`
	}
	_ = json.Unmarshal(raw, &holder)
	_ = json.Unmarshal(raw, &op)
	var out any
	switch op.Op {
	case "income":
		got := incomeReviewChoice(op.Text)
		want := tg1IncomeOracle(op.Text)
		if op.Want != nil {
			want = *op.Want
		}
		if got != want {
			return nil, fmt.Errorf("incomeReviewChoice(%q)=%q, want %q", op.Text, got, want)
		}
		out = map[string]any{"result": want, "got": got, "want": want}
	case "format":
		got := FormatIDR(op.Amount)
		want := tg1FormatOracle(op.Amount)
		if op.Want != nil {
			want = *op.Want
		}
		if got != want {
			return nil, fmt.Errorf("FormatIDR(%q)=%q, want %q", op.Amount, got, want)
		}
		out = map[string]any{"got": got, "want": want}
	case "question":
		got := ReviewQuestion(op.Amount, op.Merchant)
		if !strings.Contains(got, "Rp55.199") || !strings.Contains(got, "Merchant: PAMELLA DUA") {
			return nil, fmt.Errorf("ReviewQuestion(%q,%q)=%q, want Rp55.199 and Merchant: PAMELLA DUA", op.Amount, op.Merchant, got)
		}
		out = map[string]any{"got": got, "amount": op.Amount, "merchant": op.Merchant}
	case "range":
		from, _ := time.Parse(time.RFC3339, op.From)
		to, _ := time.Parse(time.RFC3339, op.To)
		r := assistantRange{From: from, To: to}
		if got := r.label(); got != "01 Agu 2026–31 Agu 2026" {
			return nil, fmt.Errorf("range label=%q, want %q", got, "01 Agu 2026–31 Agu 2026")
		}
		out = map[string]any{"got": r.label(), "want": "01 Agu 2026–31 Agu 2026"}
	case "replybind":
		var update telegramUpdate
		j := `{"message":{"message_id":22,"text":"belanja rumah tangga","reply_to_message":{"message_id":17},"from":{"id":719809965},"chat":{"id":719809965}}}`
		if err := json.Unmarshal([]byte(j), &update); err != nil {
			return nil, err
		}
		if update.Message.ReplyToMessage == nil || update.Message.ReplyToMessage.MessageID != 17 {
			return nil, fmt.Errorf("reply binding = %#v, want message 17", update.Message.ReplyToMessage)
		}
		out = map[string]any{"reply_to": update.Message.ReplyToMessage.MessageID, "want": int64(17)}
	case "decode-send":
		payload, err := DecodeSendPayload(json.RawMessage(`{"chat_id":719809965,"reply_to_message_id":22,"text":"review","review_request_id":"review-1"}`))
		if err != nil {
			return nil, err
		}
		if payload.ReviewRequestID != "review-1" {
			return nil, fmt.Errorf("review request ID = %q, want %q", payload.ReviewRequestID, "review-1")
		}
		out = map[string]any{"review_request_id": payload.ReviewRequestID}
	case "decode-inline":
		payload, err := DecodeSendPayload(json.RawMessage(`{"chat_id":719809965,"text":"review","reply_markup":{"inline_keyboard":[[{"text":"Household","callback_data":"review:household"}]]}}`))
		if err != nil {
			return nil, err
		}
		if payload.ReplyMarkup == nil || len(payload.ReplyMarkup.InlineKeyboard) == 0 || len(payload.ReplyMarkup.InlineKeyboard[0]) == 0 || payload.ReplyMarkup.InlineKeyboard[0][0].CallbackData != "review:household" {
			return nil, fmt.Errorf("markup=%#v, want callback review:household", payload.ReplyMarkup)
		}
		out = map[string]any{"callback_data": payload.ReplyMarkup.InlineKeyboard[0][0].CallbackData}
	case "editclass":
		var e error
		if op.Msg == "__transport__" {
			e = errors.New("edit Telegram message failed")
		} else {
			e = &APIError{StatusCode: op.Code, Description: op.Desc}
		}
		fin, rej := editFinished(e), editRejected(e)
		wantFin, wantRej := tg1EditFinishedOracle(op.Code, op.Desc), tg1EditRejectedOracle(op.Code, op.Desc)
		if op.WantFin != nil {
			wantFin = *op.WantFin
		}
		if op.WantRej != nil {
			wantRej = *op.WantRej
		}
		if fin != wantFin || rej != wantRej {
			return nil, fmt.Errorf("editclass finished=%v want=%v rejected=%v want=%v", fin, wantFin, rej, wantRej)
		}
		out = map[string]any{"finished": fin, "rejected": rej, "want_finished": tg1EditFinishedOracle(op.Code, op.Desc), "want_rejected": tg1EditRejectedOracle(op.Code, op.Desc)}
	case "editmarkup":
		bot, fake, closeFn := tg1NewBot(nil)
		defer closeFn()
		if err := bot.EditReplyMarkup(context.Background(), 7, 31); err != nil {
			return nil, err
		}
		calls := fake.recorded()
		if len(calls) != 1 || calls[0].Method != "editMessageReplyMarkup" {
			return nil, fmt.Errorf("calls = %+v, want one editMessageReplyMarkup", calls)
		}
		body := calls[0].Body
		if body["chat_id"] != float64(7) || body["message_id"] != float64(31) || body["text"] != nil {
			return nil, fmt.Errorf("body = %+v, want chat 7 message 31 and no text", body)
		}
		markup, _ := body["reply_markup"].(map[string]any)
		if keyboard, ok := markup["inline_keyboard"].([]any); !ok || len(keyboard) != 0 {
			return nil, fmt.Errorf("reply_markup = %+v, want an empty inline keyboard", body["reply_markup"])
		}
		out = map[string]any{"calls": calls, "body": body}
	case "botedit":
		bot, _, closeFn := tg1NewBot(func(string) (int, string) {
			return http.StatusBadRequest, `{"ok":false,"error_code":400,"description":"Bad Request: message is not modified"}`
		})
		defer closeFn()
		bot.token = "secret-token"
		err := bot.Edit(context.Background(), EditPayload{ChatID: 7, MessageID: 31, Text: "x"})
		var apiErr *APIError
		if err == nil {
			return nil, fmt.Errorf("botedit: expected error, got nil")
		}
		ok := errors.As(err, &apiErr)
		if !ok || apiErr.StatusCode != 400 || apiErr.Method != "editMessageText" {
			return nil, fmt.Errorf("botedit err = %#v, want APIError 400 editMessageText", err)
		}
		if !editFinished(err) {
			return nil, fmt.Errorf("botedit: not-modified edit must be finished: %v", err)
		}
		if strings.Contains(err.Error(), "secret-token") {
			return nil, fmt.Errorf("botedit: error leaks the bot token: %v", err)
		}
		out = map[string]any{"is_api": ok, "code": func() int {
			if apiErr != nil {
				return apiErr.StatusCode
			}
			return 0
		}(), "method": func() string {
			if apiErr != nil {
				return apiErr.Method
			}
			return ""
		}(), "finished": editFinished(err), "leaks": err != nil && strings.Contains(err.Error(), "secret-token")}
	case "retire":
		good := `{"review_request_id":"r","recipient_id":"p","chat_id":7,"message_id":31,"status":"RESOLVED"}`
		payload, err := DecodeRetireCardPayload([]byte(good))
		bads := []string{`{"review_request_id":"r","recipient_id":"p","chat_id":7,"status":"RESOLVED"}`, `{"review_request_id":"r","chat_id":7,"message_id":31}`, `{"review_request_id":"r","recipient_id":"p","chat_id":7,"message_id":31,"text":"x"}`}
		if err != nil || payload.MessageID != 31 || payload.Status != "RESOLVED" {
			return nil, fmt.Errorf("retire payload=%+v err=%v, want message 31 RESOLVED", payload, err)
		}
		rejected := 0
		for _, b := range bads {
			if _, e := DecodeRetireCardPayload([]byte(b)); e != nil {
				rejected++
			}
		}
		if rejected != len(bads) {
			return nil, fmt.Errorf("retire: rejected %d of %d bad payloads", rejected, len(bads))
		}
		out = map[string]any{"message_id": payload.MessageID, "status": payload.Status, "err_nil": err == nil, "rejected": rejected}
	case "closure":
		got := reviewClosureNote(op.Status, op.Outcome)
		want := tg1ClosureOracle(op.Status, op.Outcome)
		if op.Want != nil {
			want = *op.Want
		}
		if got != want {
			return nil, fmt.Errorf("reviewClosureNote(%q)=%q, want %q", op.Status, got, want)
		}
		out = map[string]any{"note": got, "want_note": want}
	case "boundary":
		found := false
		for _, tool := range NativeFinanceTools(nil, false, false) {
			if tool.Name == "resolve_review" {
				found = true
			}
		}
		if found {
			return nil, fmt.Errorf("boundary: assistant can still answer a review card (resolve_review present)")
		}
		out = map[string]any{"has_resolve_review": found}
	case "grammar":
		v, err := tg1GrammarCheck()
		if err != nil {
			return nil, err
		}
		if found, _ := v["found"].(int); found < 30 {
			return nil, fmt.Errorf("grammar: scanned only %d callback literals, want >= 30", found)
		}
		if bad, _ := v["bad"].([]string); len(bad) > 0 {
			return nil, fmt.Errorf("grammar: callbacks not admitted by ingress: %v", bad)
		}
		out = v
	default:
		return nil, fmt.Errorf("unknown op %q", op.Op)
	}
	b, _ := json.Marshal(out)
	w.Send("app", raw)
	return b, nil
}

func tg1GrammarCheck() (map[string]any, error) {
	samples := reviewdomain.TelegramCallbackSamples()
	hasPrefix := func(prefix string) bool {
		for _, sample := range samples {
			if strings.HasPrefix(sample, prefix) {
				return true
			}
		}
		return false
	}
	dir, err := tg1PackageDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	fset := token.NewFileSet()
	found := 0
	bad := []string{}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, dir+"/"+name, nil, 0)
		if err != nil {
			return nil, err
		}
		ast.Inspect(file, func(node ast.Node) bool {
			literal, ok := node.(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				return true
			}
			value, err := strconv.Unquote(literal.Value)
			if err != nil || !(strings.HasPrefix(value, "review:") || strings.HasPrefix(value, "pending:")) {
				return true
			}
			found++
			value = strings.ReplaceAll(value, "%d", "1")
			where := fset.Position(literal.Pos()).String()
			switch {
			case reviewdomain.ValidTelegramCallback(value):
			case value == "review:" || value == "pending:":
			case strings.HasSuffix(value, ":") && hasPrefix(value):
			default:
				bad = append(bad, where+": "+value)
			}
			return true
		})
	}
	return map[string]any{"found": found, "bad": bad}, nil
}

func tg1PackageDir() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("runtime.Caller failed")
	}
	return filepath.Dir(file), nil
}

func tg1IncomeOracle(text string) string {
	normalized := strings.ToLower(strings.Join(strings.Fields(text), " "))
	normalized = strings.Trim(normalized, " .,!?")
	switch normalized {
	case "penghasilan", "pemasukan", "income":
		return "CONFIRM"
	case "transfer sendiri", "transfer":
		return "REJECT"
	}
	return ""
}

func tg1FormatOracle(value string) string {
	neg := strings.HasPrefix(value, "-")
	v := strings.TrimPrefix(value, "-")
	var parts []string
	for len(v) > 3 {
		parts = append([]string{v[len(v)-3:]}, parts...)
		v = v[:len(v)-3]
	}
	parts = append([]string{v}, parts...)
	s := strings.Join(parts, ".")
	if neg {
		return "-" + s
	}
	return s
}

func tg1EditFinishedOracle(code int, desc string) bool {
	if code == 403 {
		return true
	}
	d := strings.ToLower(desc)
	for _, s := range []string{"message is not modified", "message to edit not found", "message can't be edited", "message_id_invalid", "chat not found", "bot was blocked", "user is deactivated"} {
		if strings.Contains(d, s) {
			return true
		}
	}
	return false
}

func tg1EditRejectedOracle(code int, desc string) bool {
	if desc == "__transport__" {
		return false
	}
	return code >= 400 && code < 500 && code != 429
}

func tg1ClosureOracle(status, outcome string) string {
	switch status {
	case "RESOLVED":
		if outcome != "" {
			return "✅ Kartu ini sudah selesai: " + outcome + "."
		}
		return "✅ Kartu ini sudah selesai."
	case "CANCELLED":
		return "Kartu ini sudah ditutup."
	case "EXPIRED":
		return "⏳ Kartu ini sudah kedaluwarsa. Kamu masih bisa menyelesaikannya di " + reviewInboxName + " di aplikasi."
	}
	return ""
}

func tg1PureDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{ID: "tg1-pure", MaxSteps: 10, Hosts: []string{"app"}},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			var ch []tearhost.Choice
			for _, c := range tg1PureCases() {
				ch = append(ch, tearhost.Exact(c, 1))
			}
			ch = append(ch, tearhost.Generated("tg1-income-gen", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("income")},
				tearhost.GenField{Name: "text", Gen: tearhost.GString("ascii_printable")},
			), 2))
			ch = append(ch, tearhost.Generated("tg1-format-gen", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("format")},
				tearhost.GenField{Name: "amount", Gen: tearhost.GString("alphanumeric")},
			), 2))
			ch = append(ch, tearhost.Exact(map[string]any{"op": "pure-all"}, 16))
			return ch, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var probe struct {
				Op string `json:"op"`
			}
			_ = json.Unmarshal(raw, &probe)
			if probe.Op == "pure-all" {
				for _, c := range tg1PureCases() {
					b, _ := json.Marshal(c)
					if _, err := tg1PureAct(w, b); err != nil {
						return nil, err
					}
				}
				b, _ := json.Marshal(map[string]any{"op": "pure-all", "count": len(tg1PureCases())})
				return b, nil
			}
			return tg1PureAct(w, raw)
		},
		Reply: func(w *tearhost.World, sent tearhost.Sent, reply tearhost.Raw) error {
			var got map[string]any
			if err := json.Unmarshal(reply, &got); err != nil {
				return err
			}
			for _, pair := range [][2]string{{"got", "want"}, {"result", "want"}, {"finished", "want_finished"}, {"rejected", "want_rejected"}} {
				if v, ok := got[pair[0]]; ok {
					if want, has := got[pair[1]]; has && fmt.Sprint(v) != fmt.Sprint(want) {
						return tearhost.Mismatch("pure", want, v)
					}
				}
			}
			return nil
		},
	}
}

func tg1PureCases() []map[string]any {
	return []map[string]any{
		{"op": "income", "text": "penghasilan", "want": "CONFIRM"},
		{"op": "income", "text": " Penghasilan! ", "want": "CONFIRM"},
		{"op": "income", "text": "pemasukan", "want": "CONFIRM"},
		{"op": "income", "text": "transfer sendiri", "want": "REJECT"},
		{"op": "income", "text": "Transfer.", "want": "REJECT"},
		{"op": "income", "text": "ini tidak termasuk penghasilan", "want": ""},
		{"op": "income", "text": "ini bukan transfer, ini gaji", "want": ""},
		{"op": "income", "text": "penghasilan atau transfer sendiri?", "want": ""},
		{"op": "income", "text": "bukan penghasilan", "want": ""},
		{"op": "income", "text": "mungkin transfer sendiri deh", "want": ""},
		{"op": "income", "text": "", "want": ""},
		{"op": "format", "amount": "-125000", "want": "-125.000"},
		{"op": "format", "amount": "55199", "want": "55.199"},
		{"op": "format", "amount": "1000", "want": "1.000"},
		{"op": "format", "amount": "100", "want": "100"},
		{"op": "question", "amount": "55199", "merchant": "PAMELLA DUA"},
		{"op": "range", "from": "2026-08-01T00:00:00+07:00", "to": "2026-09-01T00:00:00+07:00"},
		{"op": "replybind"},
		{"op": "decode-send"},
		{"op": "decode-inline"},
		{"op": "editclass", "code": 400, "desc": "Bad Request: message is not modified: specified new message content and reply markup are exactly the same", "want_fin": true, "want_rej": true},
		{"op": "editclass", "code": 400, "desc": "Bad Request: message to edit not found", "want_fin": true, "want_rej": true},
		{"op": "editclass", "code": 400, "desc": "Bad Request: message can't be edited", "want_fin": true, "want_rej": true},
		{"op": "editclass", "code": 403, "desc": "Forbidden: bot was blocked by the user", "want_fin": true, "want_rej": true},
		{"op": "editclass", "code": 400, "desc": "Bad Request: can't parse entities", "want_fin": false, "want_rej": true},
		{"op": "editclass", "code": 429, "desc": "Too Many Requests: retry after 3", "want_fin": false, "want_rej": false},
		{"op": "editclass", "code": 502, "desc": "", "want_fin": false, "want_rej": false},
		{"op": "editclass", "msg": "__transport__", "code": 0, "desc": "", "want_fin": false, "want_rej": false},
		{"op": "editmarkup"},
		{"op": "botedit"},
		{"op": "retire"},
		{"op": "closure", "status": "RESOLVED", "want": "✅ Kartu ini sudah selesai."},
		{"op": "closure", "status": "CANCELLED", "want": "Kartu ini sudah ditutup."},
		{"op": "closure", "status": "EXPIRED", "want": "⏳ Kartu ini sudah kedaluwarsa. Kamu masih bisa menyelesaikannya di Kotak Tinjauan di aplikasi."},
		{"op": "closure", "status": "OPEN", "want": ""},
		{"op": "closure", "status": "PENDING_SEND", "want": ""},
		{"op": "closure", "status": ""},
		{"op": "boundary"},
		{"op": "grammar"},
	}
}

func init() { RegisterTear(tg1PureDef()) }
