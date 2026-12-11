package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type deliveryFixture struct {
	pool                   *pgxpool.Pool
	householdID            string
	userA, userB           string
	chatA, chatB           int64
	processor              *Processor
	categoryID             string
	ctx                    context.Context
	stamp                  int64
	transactionSourceCount int
}

func seedDeliveryFixture(t *testing.T) *deliveryFixture {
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
	stamp := testsupport.UniqueStamp()
	f := &deliveryFixture{pool: pool, ctx: ctx, stamp: stamp, chatA: stamp, chatB: stamp + 1}
	mustAgentTest(t, pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("Delivery %d", stamp)).Scan(&f.householdID))
	mustAgentTest(t, pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Rina','unused') RETURNING id`, fmt.Sprintf("delivery-a-%d@example.test", stamp)).Scan(&f.userA))
	mustAgentTest(t, pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Budi','unused') RETURNING id`, fmt.Sprintf("delivery-b-%d@example.test", stamp)).Scan(&f.userB))
	_, err = pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER'),($1,$3,'MEMBER')`, f.householdID, f.userA, f.userB)
	mustAgentTest(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3),($4,$2,$5)`, f.chatA, f.householdID, f.userA, f.chatB, f.userB)
	mustAgentTest(t, err)
	mustAgentTest(t, pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Makan','makan') RETURNING id`, f.householdID).Scan(&f.categoryID))
	f.processor = NewProcessor(pool, boundReviewGateway{})
	return f
}

func (f *deliveryFixture) transaction(t *testing.T, sourceType string) string {
	t.Helper()
	f.transactionSourceCount++
	var transactionID, sourceID string
	mustAgentTest(t, f.pool.QueryRow(f.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,created_by_user_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',42000,now(),CASE WHEN $2 LIKE 'TELEGRAM%' THEN $3::uuid END) RETURNING id`, f.householdID, sourceType, f.userA).Scan(&transactionID))
	mustAgentTest(t, f.pool.QueryRow(f.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,$2,$3,now(),$4,'PROCESSED') RETURNING id`, f.householdID, sourceType, fmt.Sprintf("delivery-%d-%d", f.stamp, f.transactionSourceCount), []byte(fmt.Sprint(f.stamp, f.transactionSourceCount))).Scan(&sourceID))
	_, err := f.pool.Exec(f.ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TEST')`, transactionID, sourceID)
	mustAgentTest(t, err)
	return transactionID
}

func (f *deliveryFixture) enqueue(t *testing.T, transactionID string, chat, replyTo int64) string {
	t.Helper()
	tx, err := f.pool.Begin(f.ctx)
	mustAgentTest(t, err)
	defer tx.Rollback(f.ctx)
	mustAgentTest(t, EnqueueReviewRequest(f.ctx, tx, transactionID, "UNKNOWN_PURPOSE", chat, replyTo, "🟡 Perlu ditinjau\n\nNominal: Rp42.000"))
	mustAgentTest(t, tx.Commit(f.ctx))
	var requestID string
	mustAgentTest(t, f.pool.QueryRow(f.ctx, `SELECT id FROM review_request WHERE transaction_id=$1`, transactionID).Scan(&requestID))
	return requestID
}

type queuedSend struct {
	JobID   string
	Payload SendPayload
}

func (f *deliveryFixture) sends(t *testing.T, requestID string, chat int64) []queuedSend {
	t.Helper()
	rows, err := f.pool.Query(f.ctx, `SELECT id,payload_json::text FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id'=$1 AND payload_json->>'chat_id'=$2::bigint::text ORDER BY created_at,id`, requestID, chat)
	mustAgentTest(t, err)
	defer rows.Close()
	var out []queuedSend
	for rows.Next() {
		var id, raw string
		mustAgentTest(t, rows.Scan(&id, &raw))
		payload, err := DecodeSendPayload(json.RawMessage(raw))
		if err != nil {
			t.Fatalf("queued card payload does not decode: %v (%s)", err, raw)
		}
		out = append(out, queuedSend{JobID: id, Payload: payload})
	}
	mustAgentTest(t, rows.Err())
	return out
}

func (f *deliveryFixture) deliveryStatus(t *testing.T, requestID string, chat int64) string {
	t.Helper()
	var status string
	mustAgentTest(t, f.pool.QueryRow(f.ctx, `SELECT delivery_status FROM review_request_recipient WHERE review_request_id=$1 AND telegram_chat_id=$2`, requestID, chat).Scan(&status))
	return status
}

func (f *deliveryFixture) resolve(t *testing.T, requestID string) {
	t.Helper()
	_, err := f.pool.Exec(f.ctx, `WITH item AS (UPDATE review_item ri SET status='RESOLVED',resolved_at=now(),resolved_by_user_id=$2,resolution_action='TELEGRAM_CONFIRM' FROM review_request r WHERE r.id=$1 AND ri.id=r.review_item_id RETURNING ri.transaction_id)
		UPDATE transaction SET status='CONFIRMED',confirmed_at=now(),category_id=$3 WHERE id IN (SELECT transaction_id FROM item)`, requestID, f.userA, f.categoryID)
	mustAgentTest(t, err)
	_, err = f.pool.Exec(f.ctx, `UPDATE review_request SET status='RESOLVED',resolved_at=now() WHERE id=$1`, requestID)
	mustAgentTest(t, err)
}
