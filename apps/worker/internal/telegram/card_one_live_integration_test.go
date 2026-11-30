package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

var liveCardMessageSeq atomic.Int64

type liveCardChat struct {
	t          *testing.T
	ctx        context.Context
	pool       *pgxpool.Pool
	processor  *Processor
	household  string
	user       string
	category   string
	chat       int64
	other      int64
	stamp      int64
	sources    int
	recipients []string
	requests   []string
	items      []string
}

func newLiveCardChat(t *testing.T) *liveCardChat {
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
	c := &liveCardChat{t: t, ctx: ctx, pool: pool, chat: stamp, other: stamp + 1, stamp: stamp}
	c.must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("Live card %d", stamp)).Scan(&c.household))
	c.must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Pemilik','unused') RETURNING id`, fmt.Sprintf("live-card-%d@example.test", stamp)).Scan(&c.user))
	_, err = pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, c.household, c.user)
	c.must(err)
	_, err = pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, c.chat, c.household, c.user)
	c.must(err)
	c.must(pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Makan','makan') RETURNING id`, c.household).Scan(&c.category))
	c.processor = NewProcessor(pool, boundReviewGateway{})
	return c
}

func (c *liveCardChat) must(err error) {
	c.t.Helper()
	if err != nil {
		c.t.Fatal(err)
	}
}

func (c *liveCardChat) transaction() string {
	c.t.Helper()
	c.sources++
	var transactionID, sourceID string
	c.must(c.pool.QueryRow(c.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at) VALUES($1,'EXPENSE','NEEDS_REVIEW',42000,now()) RETURNING id`, c.household).Scan(&transactionID))
	c.must(c.pool.QueryRow(c.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',$2,now(),$3,'PROCESSED') RETURNING id`, c.household, fmt.Sprintf("live-card-%d-%d", c.stamp, c.sources), []byte(fmt.Sprint(c.stamp, c.sources))).Scan(&sourceID))
	_, err := c.pool.Exec(c.ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TEST')`, transactionID, sourceID)
	c.must(err)
	return transactionID
}

func (c *liveCardChat) track(requestID string) {
	c.t.Helper()
	var recipientID, itemID string
	c.must(c.pool.QueryRow(c.ctx, `SELECT rr.id::text,r.review_item_id::text FROM review_request_recipient rr JOIN review_request r ON r.id=rr.review_request_id WHERE rr.review_request_id=$1 AND rr.telegram_chat_id=$2`, requestID, c.chat).Scan(&recipientID, &itemID))
	c.recipients = append(c.recipients, recipientID)
	c.requests = append(c.requests, requestID)
	c.items = append(c.items, itemID)
}

func (c *liveCardChat) admit() {
	c.t.Helper()
	transactionID := c.transaction()
	tx, err := c.pool.Begin(c.ctx)
	c.must(err)
	defer tx.Rollback(c.ctx)
	c.must(EnqueueReviewRequest(c.ctx, tx, transactionID, "UNKNOWN_PURPOSE", c.chat, 0, "🟡 Perlu ditinjau\n\nNominal: Rp42.000"))
	c.must(tx.Commit(c.ctx))
	var requestID string
	c.must(c.pool.QueryRow(c.ctx, `SELECT id::text FROM review_request WHERE transaction_id=$1`, transactionID).Scan(&requestID))
	c.track(requestID)
}

type liveCardRow struct {
	delivery string
	request  string
	message  bool
}

func (c *liveCardChat) row(i int) liveCardRow {
	c.t.Helper()
	var r liveCardRow
	c.must(c.pool.QueryRow(c.ctx, `SELECT rr.delivery_status,r.status,rr.telegram_message_id IS NOT NULL FROM review_request_recipient rr JOIN review_request r ON r.id=rr.review_request_id WHERE rr.id=$1`, c.recipients[i]).Scan(&r.delivery, &r.request, &r.message))
	return r
}

func activeRequest(status string) bool { return status == "PENDING_SEND" || status == "OPEN" }

func (c *liveCardChat) pendingSend(i int) (queuedSend, bool) {
	c.t.Helper()
	var id, raw string
	err := c.pool.QueryRow(c.ctx, `SELECT id::text,payload_json::text FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND status='PENDING' AND payload_json->>'review_request_id'=$1 AND payload_json->>'chat_id'=$2::bigint::text ORDER BY created_at DESC,id LIMIT 1`, c.requests[i], c.chat).Scan(&id, &raw)
	if err != nil {
		return queuedSend{}, false
	}
	payload, err := DecodeSendPayload(json.RawMessage(raw))
	c.must(err)
	return queuedSend{JobID: id, Payload: payload}, true
}

func (c *liveCardChat) finishJob(jobID, status string) {
	c.t.Helper()
	_, err := c.pool.Exec(c.ctx, `UPDATE job SET status=$2,finished_at=now() WHERE id=$1`, jobID, status)
	c.must(err)
}

func (c *liveCardChat) deliver(i int) {
	c.t.Helper()
	if c.row(i).delivery != "PENDING" {
		return
	}
	send, ok := c.pendingSend(i)
	if !ok {
		return
	}
	bot, _ := messageBot(c.t, int(70000+liveCardMessageSeq.Add(1)))
	c.must(c.processor.DeliverSend(c.ctx, bot, send.JobID, c.household, send.Payload))
	c.finishJob(send.JobID, "SUCCEEDED")
}

func (c *liveCardChat) closeRequest(i int) {
	c.t.Helper()
	if !activeRequest(c.row(i).request) {
		return
	}
	_, err := c.pool.Exec(c.ctx, `UPDATE review_item SET status='RESOLVED',resolved_at=now(),resolved_by_user_id=$2,resolution_action='TELEGRAM_CONFIRM' WHERE id=$1 AND status IN ('PENDING_SEND','OPEN')`, c.items[i], c.user)
	c.must(err)
	_, err = c.pool.Exec(c.ctx, `UPDATE review_request SET status='RESOLVED',resolved_at=now() WHERE id=$1 AND status IN ('PENDING_SEND','OPEN')`, c.requests[i])
	c.must(err)
}

func (c *liveCardChat) expireRequest(i int) {
	c.t.Helper()
	_, err := c.pool.Exec(c.ctx, `UPDATE review_request SET status='EXPIRED' WHERE id=$1 AND status IN ('PENDING_SEND','OPEN')`, c.requests[i])
	c.must(err)
}

func (c *liveCardChat) expireCopy(i int) {
	c.t.Helper()
	r := c.row(i)
	if r.delivery != "SENT" || !activeRequest(r.request) {
		return
	}
	_, err := c.pool.Exec(c.ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,delivery_status,card_expires_at) VALUES($1,$2,'SENT',now()+interval '7 days') ON CONFLICT (review_request_id,telegram_chat_id) DO NOTHING`, c.requests[i], c.other)
	c.must(err)
	_, err = c.pool.Exec(c.ctx, `UPDATE review_request_recipient SET card_expires_at=now()-interval '1 minute' WHERE id=$1`, c.recipients[i])
	c.must(err)
	var done bool
	c.must(c.pool.QueryRow(c.ctx, `SELECT expire_review_card_recipient($1::uuid)`, c.recipients[i]).Scan(&done))
	if !done {
		c.t.Fatalf("copy %d did not expire", i)
	}
}

func (c *liveCardChat) renew(i int) {
	c.t.Helper()
	var messageID int64
	c.must(c.pool.QueryRow(c.ctx, `SELECT COALESCE(telegram_message_id,0) FROM review_request_recipient WHERE id=$1`, c.recipients[i]).Scan(&messageID))
	if messageID == 0 {
		return
	}
	reply := telegramUpdate{}
	reply.Message.Chat.ID, reply.Message.From.ID, reply.Message.MessageID = c.chat, c.chat, 80000+liveCardMessageSeq.Add(1)
	reply.Message.ReplyToMessage = &struct {
		MessageID int64 `json:"message_id"`
	}{MessageID: messageID}
	c.must(c.processor.renewExpiredReviewProjection(c.ctx, c.household, reply))
}

func (c *liveCardChat) continueInPlace(i int) {
	c.t.Helper()
	r := c.row(i)
	if r.delivery != "SENT" || r.request != "OPEN" {
		return
	}
	transactionID := c.transaction()
	tx, err := c.pool.Begin(c.ctx)
	c.must(err)
	defer tx.Rollback(c.ctx)
	_, err = tx.Exec(c.ctx, `UPDATE review_item SET status='RESOLVED',resolved_at=now(),resolution_action='COMPLETE_BANK_FACTS',updated_at=now() WHERE id=$1 AND status IN ('OPEN','PENDING_SEND')`, c.items[i])
	c.must(err)
	_, err = tx.Exec(c.ctx, `UPDATE review_request SET status='RESOLVED',resolved_at=now() WHERE review_item_id=$1 AND status IN ('PENDING_SEND','OPEN')`, c.items[i])
	c.must(err)
	_, _, copies, err := loadCardCopies(c.ctx, tx, c.items[i])
	c.must(err)
	itemID, err := CreateTransactionReviewItem(c.ctx, tx, transactionID, "UNKNOWN_PURPOSE", "OPEN")
	c.must(err)
	var requestID string
	c.must(tx.QueryRow(c.ctx, `INSERT INTO review_request(review_item_id,household_id,transaction_id,review_type,status) VALUES($1,$2,$3,'UNKNOWN_PURPOSE','OPEN') RETURNING id::text`, itemID, c.household, transactionID).Scan(&requestID))
	c.must(moveCardsToRequest(c.ctx, tx, c.requests[i], requestID, copies, "🟡 Perlu ditinjau", nil))
	c.must(tx.Commit(c.ctx))
	c.track(requestID)
}

func (c *liveCardChat) apply(event string) {
	c.t.Helper()
	if event == "A" {
		c.admit()
		return
	}
	i, err := strconv.Atoi(event[1:])
	c.must(err)
	if i >= len(c.recipients) {
		return
	}
	switch event[0] {
	case 'D':
		c.deliver(i)
	case 'C':
		c.closeRequest(i)
	case 'X':
		c.expireRequest(i)
	case 'Y':
		c.expireCopy(i)
	case 'R':
		c.renew(i)
	case 'B':
		c.continueInPlace(i)
	default:
		c.t.Fatalf("unknown event %q", event)
	}
}

func (c *liveCardChat) liveCards() int {
	c.t.Helper()
	var n int
	c.must(c.pool.QueryRow(c.ctx, `SELECT review_card_live_count($1)`, c.chat).Scan(&n))
	return n
}

func (c *liveCardChat) waitingCards() int {
	c.t.Helper()
	var n int
	c.must(c.pool.QueryRow(c.ctx, `SELECT count(*) FROM review_request_recipient rr JOIN review_request r ON r.id=rr.review_request_id JOIN review_item ri ON ri.id=r.review_item_id WHERE rr.telegram_chat_id=$1 AND rr.delivery_status='QUEUED' AND r.status IN ('PENDING_SEND','OPEN','EXPIRED') AND ri.status IN ('PENDING_SEND','OPEN')`, c.chat).Scan(&n))
	return n
}

func (c *liveCardChat) wantOrderlyChat(events string) {
	c.t.Helper()
	live, waiting := c.liveCards(), c.waitingCards()
	if live > 1 || (live == 0 && waiting > 0) {
		c.t.Fatalf("after %s the chat has %d live and %d waiting cards", events, live, waiting)
	}
}

func TestRevivedCardKeepsOneLiveCardPerChat(t *testing.T) {
	for _, events := range []string{
		"A,D0,Y0,A,D1,R0",
		"A,D0,X0,A,R0",
		"A,D0,A,B0",
	} {
		t.Run(events, func(t *testing.T) {
			c := newLiveCardChat(t)
			for _, event := range strings.Split(events, ",") {
				c.apply(event)
			}
			c.wantOrderlyChat(events)
		})
	}
}

func TestShowCardRenewalKeepsOneLiveCardPerChat(t *testing.T) {
	c := newLiveCardChat(t)
	for _, event := range []string{"A", "D0", "X0", "A"} {
		c.apply(event)
	}
	tx, err := c.pool.Begin(c.ctx)
	c.must(err)
	defer tx.Rollback(c.ctx)
	c.must(renewShownProjection(c.ctx, tx, c.requests[0], c.recipients[0], c.chat))
	c.must(tx.Commit(c.ctx))
	c.wantOrderlyChat("the assistant re-showed an expired card")
	if got := c.row(0).delivery; got != "SENT" {
		t.Fatalf("the re-shown card is %s, want SENT", got)
	}
}

func TestDemotedCardIsReleasedAgainAfterTheRevivedCardSettles(t *testing.T) {
	c := newLiveCardChat(t)
	for _, event := range []string{"A", "D0", "Y0", "A", "D1", "R0"} {
		c.apply(event)
	}
	if got := c.row(0).delivery; got != "SENT" {
		t.Fatalf("the replied-to card is %s, want SENT", got)
	}
	demoted := c.row(1)
	if demoted.delivery != "QUEUED" || demoted.message {
		t.Fatalf("the displaced card is %+v, want QUEUED without a message", demoted)
	}
	var retired int
	c.must(c.pool.QueryRow(c.ctx, `SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND status='PENDING' AND payload_json->>'review_request_id'=$1 AND (payload_json->>'superseded')::boolean`, c.requests[1]).Scan(&retired))
	if retired != 1 {
		t.Fatalf("the displaced message has %d retirement jobs, want 1", retired)
	}
	c.apply("C0")
	if got := c.row(1).delivery; got != "PENDING" {
		t.Fatalf("the displaced card is %s after the revived card settled, want PENDING", got)
	}
	c.apply("D1")
	after := c.row(1)
	if after.delivery != "SENT" || !after.message {
		t.Fatalf("the displaced card is %+v after delivery, want SENT with a message", after)
	}
	c.wantOrderlyChat("the displaced card was delivered again")
}
