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
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

var tg1Months = [...]string{"Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"}

func tg1YesterdayLabel() (string, string) {
	day := time.Now().In(jakartaLocation()).AddDate(0, 0, -1)
	return day.Format("2") + " " + tg1Months[day.Month()-1], day.Format("01-02")
}

type tg1Fail struct{ msg string }

func (e tg1Fail) Error() string { return e.msg }

func tg1ContractFail(format string, args ...any) { panic(tg1Fail{fmt.Sprintf(format, args...)}) }
func tg1Must(err error) {
	if err != nil {
		panic(tg1Fail{err.Error()})
	}
}

func tg1Recover(fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			switch v := r.(type) {
			case tg1Fail:
				err = v
			case error:
				err = v
			default:
				err = fmt.Errorf("%v", v)
			}
		}
	}()
	return fn()
}

type tg1Fixture struct {
	pool        *pgxpool.Pool
	householdID string
	userID      string
	sourceID    string
	chatID      int64
	update      telegramUpdate
	state       *agentState
}
type tg1FakeCall struct {
	Method string
	Body   map[string]any
}
type tg1Fake struct {
	mu      sync.Mutex
	calls   []tg1FakeCall
	respond func(method string) (int, string)
}

func (f *tg1Fake) recorded() []tg1FakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]tg1FakeCall(nil), f.calls...)
}

func tg1NewBot(respond func(method string) (int, string)) (*Bot, *tg1Fake, func()) {
	fake := &tg1Fake{respond: respond}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := strings.TrimPrefix(r.URL.Path, "/bottoken/")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		fake.mu.Lock()
		fake.calls = append(fake.calls, tg1FakeCall{Method: method, Body: body})
		fake.mu.Unlock()
		status, response := http.StatusOK, `{"ok":true,"result":true}`
		if fake.respond != nil {
			status, response = fake.respond(method)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(response))
	}))
	bot := NewBot("token")
	bot.base = server.URL
	return bot, fake, server.Close
}

func tg1MakeFixture(label string) (tg1Fixture, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return tg1Fixture{}, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return tg1Fixture{}, err
	}
	stamp := testsupport.UniqueStamp()
	chatID := stamp
	var householdID, userID, sourceID string
	if err := pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("agent %s %d", label, stamp)).Scan(&householdID); err != nil {
		pool.Close()
		return tg1Fixture{}, err
	}
	if err := pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("agent-%s-%d@example.test", label, stamp)).Scan(&userID); err != nil {
		pool.Close()
		return tg1Fixture{}, err
	}
	if _, err := pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, householdID, userID); err != nil {
		pool.Close()
		return tg1Fixture{}, err
	}
	if _, err := pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, chatID, householdID, userID); err != nil {
		pool.Close()
		return tg1Fixture{}, err
	}
	if err := pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED') RETURNING id`, householdID, fmt.Sprintf("agent-%s-%d", label, stamp), []byte(fmt.Sprintf("agent-%s-%d", label, stamp))).Scan(&sourceID); err != nil {
		pool.Close()
		return tg1Fixture{}, err
	}
	update := telegramUpdate{}
	update.Message.From.ID = chatID
	update.Message.Chat.ID = chatID
	update.Message.MessageID = 1
	return tg1Fixture{pool: pool, householdID: householdID, userID: userID, sourceID: sourceID, chatID: chatID, update: update,
		state: &agentState{SourceEventID: sourceID, HouseholdID: householdID, Update: update, Now: time.Now().In(jakartaLocation()), ModelPhases: 1}}, nil
}

func (f tg1Fixture) seedSourceEventE(ctx context.Context, label string, payload []byte) (string, error) {
	var id string
	if err := f.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_CALLBACK',$2,now(),$3,'RECEIVED') RETURNING id`, f.householdID, label, payload).Scan(&id); err != nil {
		return "", err
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2)`, id, payload); err != nil {
		return "", err
	}
	return id, nil
}

func tg1SeedText(ctx context.Context, f tg1Fixture, text string, messageID, replyTo int64) (string, error) {
	update := f.update
	update.Message.Text = text
	update.Message.MessageID = messageID
	if replyTo != 0 {
		update.Message.ReplyToMessage = replyToMessage(replyTo)
	}
	raw, err := json.Marshal(update)
	if err != nil {
		return "", err
	}
	stamp := testsupport.UniqueStamp()
	var sourceID string
	if err := f.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_message_id,telegram_chat_id) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED',$4,$5) RETURNING id`,
		f.householdID, fmt.Sprintf("seed-%d-%d", stamp, messageID), []byte(fmt.Sprintf("seed-%d-%d", stamp, messageID)), messageID, f.chatID).Scan(&sourceID); err != nil {
		return "", err
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, sourceID, string(raw)); err != nil {
		return "", err
	}
	return sourceID, nil
}

func tg1SendText(ctx context.Context, f tg1Fixture, p *Processor, text string, replyTo int64) (string, error) {
	sourceID, err := tg1SeedText(ctx, f, text, tg1NextMessageID(), replyTo)
	if err != nil {
		return "", err
	}
	return sourceID, p.ProcessAgent(ctx, sourceID)
}

var tg1MsgSeq atomic.Int64

func tg1NextMessageID() int64 { return 20000 + tg1MsgSeq.Add(1) }

func tg1SeedCallback(ctx context.Context, f tg1Fixture, label string, payload []byte) string {
	id, err := f.seedSourceEventE(ctx, label, payload)
	tg1Must(err)
	return id
}

func tg1SeedBotMessage(ctx context.Context, f tg1Fixture, text string, replyTo, messageID int64) error {
	var jobID string
	if err := f.pool.QueryRow(ctx, `INSERT INTO job(type,payload_json,status) VALUES('SEND_TELEGRAM_MESSAGE',jsonb_build_object('chat_id',$1::bigint,'reply_to_message_id',$2::bigint,'text',$3::text),'SUCCEEDED') RETURNING id::text`, f.chatID, replyTo, text).Scan(&jobID); err != nil {
		return err
	}
	_, err := f.pool.Exec(ctx, `INSERT INTO telegram_outbound_delivery(job_id,household_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,$3,$4)`, jobID, f.householdID, f.chatID, messageID)
	return err
}

func tg1InteractionEvents(ctx context.Context, f tg1Fixture, action string) ([]string, error) {
	rows, err := f.pool.Query(ctx, `SELECT COALESCE(source_type,'') FROM product_telemetry_event WHERE household_id=$1 AND event_type='INTERACTION' AND action=$2 ORDER BY occurred_at,id`, f.householdID, action)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var source string
		if err := rows.Scan(&source); err != nil {
			return nil, err
		}
		out = append(out, source)
	}
	return out, nil
}

func tg1WantInteraction(ctx context.Context, f tg1Fixture, action string, want ...string) {
	got, err := tg1InteractionEvents(ctx, f, action)
	tg1Must(err)
	if fmt.Sprintf("%q", got) != fmt.Sprintf("%q", want) {
		tg1ContractFail("%s telemetry = %q, want %q", action, got, want)
	}
}

func tg1FixtureMust(label string) tg1Fixture {
	f, err := tg1MakeFixture(label)
	tg1Must(err)
	return f
}
func tg1SendTextE(ctx context.Context, f tg1Fixture, p *Processor, text string, replyTo int64) (string, error) {
	return tg1SendText(ctx, f, p, text, replyTo)
}
func tg1SeedBotMessageE(ctx context.Context, f tg1Fixture, text string, replyTo, messageID int64) {
	tg1Must(tg1SeedBotMessage(ctx, f, text, replyTo, messageID))
}
func tg1WantInteractionE(ctx context.Context, f tg1Fixture, action string, want ...string) {
	tg1WantInteraction(ctx, f, action, want...)
}
func tg1SeedSourceE(ctx context.Context, f tg1Fixture, label string, payload []byte) string {
	id, err := f.seedSourceEventE(ctx, label, payload)
	tg1Must(err)
	return id
}
func tg1SeedTextE(ctx context.Context, f tg1Fixture, text string, messageID, replyTo int64) string {
	id, err := tg1SeedText(ctx, f, text, messageID, replyTo)
	tg1Must(err)
	return id
}
