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
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

func tgRestFail(name, format string, args ...any) {
	panic(tearhost.Assert(name, fmt.Sprintf(format, args...)))
}

func tgRestRequire(name string, cond bool, format string, args ...any) {
	if !cond {
		tgRestFail(name, format, args...)
	}
}

func tgRestMust(err error) {
	if err != nil {
		panic(err)
	}
}

type tgRestModel struct {
	mu    sync.Mutex
	calls map[string]int
	tools [][]gateway.ToolDefinition
}

func (m *tgRestModel) NativeToolCall(_ context.Context, _ string, _ string, _ any, tools []gateway.ToolDefinition, _ ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	m.mu.Lock()
	m.tools = append(m.tools, tools)
	m.mu.Unlock()
	args, _ := json.Marshal(map[string]string{"option": "NONE"})
	return gateway.ToolCall{CallID: "rest-call", Name: tools[0].Name, Arguments: args}, gateway.Metadata{}, nil
}

func (m *tgRestModel) AgentTurn(_ context.Context, source string, _ gateway.AgentRequest) (gateway.AgentResponse, error) {
	m.mu.Lock()
	m.calls[source]++
	m.mu.Unlock()
	return gateway.AgentResponse{ResponseID: "rest", Text: "Baik, sudah kucatat."}, nil
}

func (m *tgRestModel) count(source string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls[source]
}

func (m *tgRestModel) total() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	sum := 0
	for _, n := range m.calls {
		sum += n
	}
	return sum + len(m.tools)
}

var (
	tgRestPoolOnce sync.Once
	tgRestPoolInst *pgxpool.Pool
	tgRestPoolErr  error
)

func tgRestPool() *pgxpool.Pool {
	tgRestPoolOnce.Do(func() {
		url := os.Getenv("TEST_DATABASE_URL")
		if url == "" {
			tgRestPoolErr = fmt.Errorf("TEST_DATABASE_URL is not configured")
			return
		}
		cfg, err := pgxpool.ParseConfig(url)
		if err != nil {
			tgRestPoolErr = err
			return
		}
		cfg.MaxConns = 12
		tgRestPoolInst, tgRestPoolErr = pgxpool.NewWithConfig(context.Background(), cfg)
	})
	if tgRestPoolErr != nil {
		panic(tgRestPoolErr)
	}
	return tgRestPoolInst
}

type tgRestApp struct {
	ctx       context.Context
	pool      *pgxpool.Pool
	household string
	user      string
	chat      int64
	stamp     int64
	seq       atomic.Int64
	model     *tgRestModel
	p         *Processor
}

func tgRestNewApp(label string) (*tgRestApp, error) {
	ctx := context.Background()
	stamp := testsupport.UniqueStamp()
	a := &tgRestApp{ctx: ctx, pool: tgRestPool(), chat: stamp, stamp: stamp, model: &tgRestModel{calls: map[string]int{}}}
	if err := a.pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("rest %s %d", label, stamp)).Scan(&a.household); err != nil {
		return nil, err
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Pemilik','unused') RETURNING id`, fmt.Sprintf("rest-%s-%d@example.test", label, stamp)).Scan(&a.user); err != nil {
		return nil, err
	}
	if _, err := a.pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, a.household, a.user); err != nil {
		return nil, err
	}
	if _, err := a.pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, a.chat, a.household, a.user); err != nil {
		return nil, err
	}
	a.p = NewProcessor(a.pool, a.model)
	return a, nil
}

func (a *tgRestApp) close() error {
	return nil
}

func (a *tgRestApp) nextMessage() int64 { return a.seq.Add(1) }

func (a *tgRestApp) addMember() int64 {
	chat, user := a.stamp+1, ""
	tgRestMust(a.pool.QueryRow(a.ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Anggota','unused') RETURNING id`, fmt.Sprintf("rest-member-%d@example.test", a.stamp)).Scan(&user))
	tgRestMust(a.exec(`INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'MEMBER')`, a.household, user))
	tgRestMust(a.exec(`INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, chat, a.household, user))
	return chat
}

func (a *tgRestApp) exec(sql string, args ...any) error {
	_, err := a.pool.Exec(a.ctx, sql, args...)
	return err
}

func (a *tgRestApp) str(sql string, args ...any) string {
	var out string
	if err := a.pool.QueryRow(a.ctx, sql, args...).Scan(&out); err != nil {
		return ""
	}
	return out
}

func (a *tgRestApp) num(sql string, args ...any) int {
	var out int
	if err := a.pool.QueryRow(a.ctx, sql, args...).Scan(&out); err != nil {
		return -1
	}
	return out
}

func (a *tgRestApp) sourceStatus(sourceID string) string {
	return a.str(`SELECT processing_status FROM source_event WHERE id=$1`, sourceID)
}

func (a *tgRestApp) seedSource(chat, messageID int64, sourceType string, payload any, mediaGroup string) string {
	raw, err := json.Marshal(payload)
	tgRestMust(err)
	stamp := testsupport.UniqueStamp()
	var sourceID string
	tgRestMust(a.pool.QueryRow(a.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_message_id,telegram_chat_id,telegram_media_group_id) VALUES($1,$2,$3,now(),$4,'RECEIVED',NULLIF($5::bigint,0),NULLIF($6::bigint,0),NULLIF($7,'')) RETURNING id`,
		a.household, sourceType, fmt.Sprintf("%s-%d", sourceType, stamp), []byte(fmt.Sprintf("%s-%d", sourceType, stamp)), messageID, chat, mediaGroup).Scan(&sourceID))
	tgRestMust(a.exec(`INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, sourceID, string(raw)))
	return sourceID
}

func tgRestText(chat, messageID, replyTo int64, text string) telegramUpdate {
	update := telegramUpdate{}
	update.Message.MessageID = messageID
	update.Message.Text = text
	update.Message.From.ID = chat
	update.Message.Chat.ID = chat
	if replyTo != 0 {
		update.Message.ReplyToMessage = replyToMessage(replyTo)
	}
	return update
}

func tgRestTap(chat, messageID int64, data, text string) telegramUpdate {
	update := tgRestText(chat, messageID, messageID, text)
	update.CallbackQuery = &telegramCallbackQuery{ID: fmt.Sprintf("cb-%d-%d", chat, messageID), Data: data}
	update.CallbackQuery.From.ID = chat
	update.CallbackQuery.Message.Chat.ID = chat
	update.CallbackQuery.Message.MessageID = messageID
	update.CallbackQuery.Message.Text = text
	return update
}

func (a *tgRestApp) replyTexts(chat, messageID int64) []string {
	rows, err := a.pool.Query(a.ctx, `SELECT payload_json->>'text' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'reply_to_message_id')::bigint=$1 AND (payload_json->>'chat_id')::bigint=$2 ORDER BY created_at,id`, messageID, chat)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var text string
		if rows.Scan(&text) == nil {
			out = append(out, text)
		}
	}
	return out
}

type tgRestQueued struct {
	JobID   string
	Payload SendPayload
}

func (a *tgRestApp) pendingSend(reviewID string, chat int64) (tgRestQueued, bool) {
	var id, raw string
	err := a.pool.QueryRow(a.ctx, `SELECT id::text,payload_json::text FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND status IN ('PENDING','RUNNING') AND payload_json->>'review_request_id'=$1 AND (payload_json->>'chat_id')::bigint=$2 ORDER BY created_at DESC,id DESC LIMIT 1`, reviewID, chat).Scan(&id, &raw)
	if err != nil {
		return tgRestQueued{}, false
	}
	payload, err := DecodeSendPayload(json.RawMessage(raw))
	if err != nil {
		return tgRestQueued{}, false
	}
	return tgRestQueued{JobID: id, Payload: payload}, true
}

type tgRestBot struct {
	mu         sync.Mutex
	calls      []string
	sendStatus int
	sendDesc   string
	editStatus int
	editDesc   string
	nextID     atomic.Int64
	fileBody   []byte
	server     *httptest.Server
	bot        *Bot
}

func tgRestNewBot() *tgRestBot {
	fake := &tgRestBot{}
	fake.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := r.URL.Path
		fake.mu.Lock()
		fake.calls = append(fake.calls, method)
		sendStatus, sendDesc := fake.sendStatus, fake.sendDesc
		editStatus, editDesc := fake.editStatus, fake.editDesc
		body := fake.fileBody
		fake.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Query().Get("file_id") != "":
			_, _ = w.Write([]byte(fmt.Sprintf(`{"ok":true,"result":{"file_path":"documents/image.png","file_size":%d}}`, len(body))))
		case method == "/file/bottoken/documents/image.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(body)
		case method == "/bottoken/sendMessage":
			if sendStatus >= 300 {
				w.WriteHeader(sendStatus)
				_, _ = w.Write([]byte(fmt.Sprintf(`{"ok":false,"description":%q}`, sendDesc)))
				return
			}
			_, _ = w.Write([]byte(fmt.Sprintf(`{"ok":true,"result":{"message_id":%d}}`, 50000+fake.nextID.Add(1))))
		case method == "/bottoken/editMessageText":
			if editStatus >= 300 {
				w.WriteHeader(editStatus)
				_, _ = w.Write([]byte(fmt.Sprintf(`{"ok":false,"description":%q}`, editDesc)))
				return
			}
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		case method == "/bottoken/editMessageReplyMarkup":
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		case method == "/bottoken/sendChatAction":
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		default:
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		}
	}))
	fake.bot = NewBot("token")
	fake.bot.base = fake.server.URL
	return fake
}

func (f *tgRestBot) setSend(status int, desc string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sendStatus, f.sendDesc = status, desc
}

func (f *tgRestBot) setEdit(status int, desc string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.editStatus, f.editDesc = status, desc
}

func (f *tgRestBot) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = nil
}

func (f *tgRestBot) count(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, call := range f.calls {
		if call == "/bottoken/"+method || call == method {
			n++
		}
	}
	return n
}

func (f *tgRestBot) close() { f.server.Close() }

func (h *contractHarness) str(sql string, args ...any) string {
	h.t.Helper()
	var out string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, sql, args...).Scan(&out))
	return out
}

func (h *contractHarness) num(sql string, args ...any) int {
	h.t.Helper()
	var out int
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, sql, args...).Scan(&out))
	return out
}

func (h *contractHarness) dataFor(prefix string) string {
	h.t.Helper()
	for _, data := range h.dataAll(prefix) {
		return data
	}
	return ""
}

func (h *contractHarness) dataAll(prefix string) []string {
	h.t.Helper()
	_, _, buttons := h.current()
	var out []string
	for _, button := range buttons {
		index := strings.LastIndex(button, "|")
		if index < 0 {
			continue
		}
		data := button[index+1:]
		if strings.HasPrefix(data, prefix) {
			out = append(out, data)
		}
	}
	return out
}

type queuedSend struct {
	JobID   string
	Payload SendPayload
}

func seedTelegramRaw(t *testing.T, pool *pgxpool.Pool, householdID, kind string, payload map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(payload)
	mustAgentTest(t, err)
	stamp := testsupport.UniqueStamp()
	var id string
	mustAgentTest(t, pool.QueryRow(context.Background(), `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,$2,$3,now(),$4,'RECEIVED') RETURNING id`, householdID, kind, fmt.Sprintf("raw-%d", stamp), []byte(fmt.Sprint(stamp))).Scan(&id))
	_, err = pool.Exec(context.Background(), `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, id, string(raw))
	mustAgentTest(t, err)
	return id
}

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
