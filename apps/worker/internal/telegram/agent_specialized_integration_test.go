package telegram

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type agentIntegrationFixture struct {
	pool        *pgxpool.Pool
	householdID string
	userID      string
	sourceID    string
	chatID      int64
	update      telegramUpdate
	state       *agentState
}

func newAgentIntegrationFixture(t *testing.T, label string) agentIntegrationFixture {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	stamp := testsupport.UniqueStamp()
	chatID := stamp
	var householdID, userID, sourceID string
	mustAgentTest(t, pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("agent %s %d", label, stamp)).Scan(&householdID))
	mustAgentTest(t, pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("agent-%s-%d@example.test", label, stamp)).Scan(&userID))
	_, err = pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, householdID, userID)
	mustAgentTest(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, chatID, householdID, userID)
	mustAgentTest(t, err)
	mustAgentTest(t, pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED') RETURNING id`, householdID, fmt.Sprintf("agent-%s-%d", label, stamp), []byte(fmt.Sprintf("agent-%s-%d", label, stamp))).Scan(&sourceID))
	update := telegramUpdate{}
	update.Message.From.ID = chatID
	update.Message.Chat.ID = chatID
	update.Message.MessageID = 1
	return agentIntegrationFixture{
		pool: pool, householdID: householdID, userID: userID, sourceID: sourceID, chatID: chatID, update: update,
		state: &agentState{SourceEventID: sourceID, HouseholdID: householdID, Update: update, Now: time.Now().In(jakartaLocation()), ModelPhases: 1},
	}
}

func (f agentIntegrationFixture) seedSourceEvent(ctx context.Context, t *testing.T, label string, payload []byte) string {
	t.Helper()
	var id string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_CALLBACK',$2,now(),$3,'RECEIVED') RETURNING id`, f.householdID, label, payload).Scan(&id))
	mustAgentTest(t, func() error {
		_, err := f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2)`, id, payload)
		return err
	}())
	return id
}

func mustAgentTest(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func assertNoDirectTelegramReplyJob(t *testing.T, ctx context.Context, f agentIntegrationFixture) {
	t.Helper()
	var count int
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'chat_id'=$1`, fmt.Sprint(f.chatID)).Scan(&count))
	if count != 0 {
		t.Fatalf("specialized agent mutation created %d direct Telegram reply job(s); response must come from LLM synthesis", count)
	}
}
