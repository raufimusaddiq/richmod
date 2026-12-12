package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func tg8ReviewChainMerchantVoids(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name      string
		voided    bool
		unconfirm bool
		want      string
	}{
		{name: "confirmed transaction answers the question", want: "RESOLVED"},
		{name: "voided transaction resolves the question", voided: true, want: "RESOLVED"},
		{name: "unconfirmed transaction resolves the question", unconfirm: true, want: "RESOLVED"},
	} {
		func() {
			f := newAgentIntegrationFixture(t, "review-chain")
			defer f.pool.Close()
			var merchantID, categoryID, transactionID, itemID, requestID string
			mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Kopi','kopi') RETURNING id`, f.householdID).Scan(&categoryID))
			mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Warung') RETURNING id`, f.householdID).Scan(&merchantID))
			mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,merchant_id,category_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',15000,'IDR',now(),$2,$3,now()) RETURNING id`, f.householdID, merchantID, categoryID).Scan(&transactionID))
			mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, f.householdID, transactionID).Scan(&itemID))
			mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO review_request(review_item_id,household_id,transaction_id,review_type,telegram_chat_id,telegram_message_id,status) VALUES($1,$2,$3,'AMBIGUOUS_CATEGORY',$4,17,'OPEN') RETURNING id`, itemID, f.householdID, transactionID, f.chatID).Scan(&requestID))
			mustExecAgentTest(t, f, ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_CATEGORY')`, requestID)
			mustExecAgentTest(t, f, ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id,delivered_text) VALUES($1,$2,17,'Pilih kategori')`, requestID, f.chatID)
			mustExecAgentTest(t, f, ctx, `UPDATE review_item SET status='RESOLVED',resolved_at=now(),resolution_action='CONFIRM_REVIEW' WHERE id=$1`, itemID)
			mustExecAgentTest(t, f, ctx, `UPDATE review_conversation SET state='AWAITING_MERCHANT_DECISION' WHERE review_request_id=$1`, requestID)
			if tc.voided {
				mustExecAgentTest(t, f, ctx, `UPDATE transaction SET status='VOIDED',confirmed_at=NULL,voided_at=now() WHERE id=$1`, transactionID)
			}
			if tc.unconfirm {
				mustExecAgentTest(t, f, ctx, `UPDATE transaction SET status='NEEDS_REVIEW',confirmed_at=NULL WHERE id=$1`, transactionID)
			}
			payload, err := json.Marshal(callbackUpdate(f.chatID, 17, callbackRemember))
			mustAgentTest(t, err)
			mustAgentTest(t, NewProcessor(f.pool, nil).Process(ctx, f.seedSourceEvent(ctx, t, fmt.Sprintf("review-chain-%t-%t", tc.voided, tc.unconfirm), payload)))
			var state string
			mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT state FROM review_conversation WHERE review_request_id=$1`, requestID).Scan(&state))
			if state != tc.want {
				t.Fatalf("conversation=%s, want %s", state, tc.want)
			}
		}()
	}
}

func tg8ReviewChainRememberUnconfirmed(t *testing.T) {
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "review-chain-remember")
	defer f.pool.Close()
	var transactionID, itemID, requestID string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at) VALUES($1,'EXPENSE','NEEDS_REVIEW',15000,'IDR',now()) RETURNING id`, f.householdID).Scan(&transactionID))
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision,resolved_at,resolution_action) VALUES($1,$2,'AMBIGUOUS_CATEGORY','RESOLVED','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW"]}'::jsonb,now(),'CONFIRM_REVIEW') RETURNING id`, f.householdID, transactionID).Scan(&itemID))
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO review_request(review_item_id,household_id,transaction_id,review_type,telegram_chat_id,telegram_message_id,status,resolved_at) VALUES($1,$2,$3,'AMBIGUOUS_CATEGORY',$4,17,'RESOLVED',now()) RETURNING id`, itemID, f.householdID, transactionID, f.chatID).Scan(&requestID))
	mustExecAgentTest(t, f, ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_MERCHANT_DECISION')`, requestID)
	mustExecAgentTest(t, f, ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id,delivered_text) VALUES($1,$2,17,'Pilih merchant')`, requestID, f.chatID)
	card, found, err := NewProcessor(f.pool, nil).rememberCard(ctx, f.householdID, f.chatID)
	mustAgentTest(t, err)
	if found {
		t.Fatalf("rememberCard bound %+v to a transaction that is not CONFIRMED", card)
	}
}

func tg8ReviewChainReviveLive(t *testing.T) {
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "review-chain-revive-live")
	defer f.pool.Close()
	row := seedReviewChainRow(t, ctx, f, "CONFIRMED")
	mustExecAgentTest(t, f, ctx, `UPDATE review_request SET status='OPEN',expires_at=now()-interval '1 day' WHERE id=$1`, row.request)
	var recipientID string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id,delivery_status,card_expires_at) VALUES($1,$2,21,'EXPIRED',now()-interval '1 day') RETURNING id`, row.request, f.chatID).Scan(&recipientID))
	var revived bool
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT revive_review_card($1::uuid)`, recipientID).Scan(&revived))
	if !revived {
		t.Fatal("revive_review_card returned false for a live request past expiry")
	}
	var expiresInFuture bool
	var delivery string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT r.expires_at > now(), rr.delivery_status FROM review_request r JOIN review_request_recipient rr ON rr.review_request_id=r.id WHERE rr.id=$1`, recipientID).Scan(&expiresInFuture, &delivery))
	if !expiresInFuture {
		t.Fatal("revive_review_card left the live request past expiry")
	}
	if delivery != "SENT" {
		t.Fatalf("recipient=%s, want SENT", delivery)
	}
}

func tg8ReviewChainReviveClosed(t *testing.T) {
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "review-chain-revive")
	defer f.pool.Close()
	for i, tc := range []struct {
		name   string
		status string
	}{
		{name: "cancelled request stays cancelled", status: "CANCELLED"},
		{name: "resolved request stays resolved", status: "RESOLVED"},
	} {
		func() {
			row := seedReviewChainRow(t, ctx, f, "CONFIRMED")
			mustExecAgentTest(t, f, ctx, `UPDATE review_item SET status='RESOLVED',resolved_at=now() WHERE id=$1`, row.item)
			mustExecAgentTest(t, f, ctx, `UPDATE review_request SET status=$2,resolved_at=CASE WHEN $2='RESOLVED' THEN now() END,expires_at=now()-interval '1 day' WHERE id=$1`, row.request, tc.status)
			var recipientID string
			mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id,delivery_status,card_expires_at) VALUES($1,$2,$3,'EXPIRED',now()-interval '1 day') RETURNING id`, row.request, f.chatID, 20+i).Scan(&recipientID))
			var revived bool
			mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT revive_review_card($1::uuid)`, recipientID).Scan(&revived))
			var status, delivery string
			mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT status FROM review_request WHERE id=$1`, row.request).Scan(&status))
			mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT delivery_status FROM review_request_recipient WHERE id=$1`, recipientID).Scan(&delivery))
			if status != tc.status {
				t.Fatalf("request=%s after revival of an EXPIRED card, want %s", status, tc.status)
			}
			if delivery != "EXPIRED" || revived {
				t.Fatalf("revival of a closed request: delivery=%s revived=%v, want EXPIRED false", delivery, revived)
			}
		}()
	}
}

func tg8ReviewChainSequence(t *testing.T, idx int) {
	ctx := context.Background()
	lines, err := tg8ReadSequences()
	if err != nil {
		t.Fatal(err)
	}
	if idx < 0 || idx >= len(lines) {
		t.Fatalf("bad sequence row %d", idx)
	}
	fields := strings.Fields(lines[idx])
	if len(fields) != 4 {
		t.Fatalf("malformed sequence line %q", lines[idx])
	}
	name, expected := fields[0], strings.Join(fields[1:], " ")
	f := newAgentIntegrationFixture(t, "review-chain-sequences")
	defer f.pool.Close()
	respunk := func(q string, args ...any) {
		mustExecAgentTest(t, f, ctx, q, args...)
	}
	row := seedReviewChainRow(t, ctx, f, "CONFIRMED")
	switch name {
	case "resolve":
		respunk(`UPDATE review_item SET status='RESOLVED',resolved_at=now() WHERE id=$1`, row.item)
	case "cancel":
		respunk(`UPDATE review_request SET status='CANCELLED' WHERE id=$1`, row.request)
		respunk(`UPDATE review_item SET status='RESOLVED',resolved_at=now() WHERE id=$1`, row.item)
	case "ask":
		respunk(`UPDATE review_item SET status='RESOLVED',resolved_at=now() WHERE id=$1`, row.item)
		respunk(`UPDATE review_conversation SET state='AWAITING_MERCHANT_DECISION' WHERE review_request_id=$1`, row.request)
	case "expire":
		respunk(`UPDATE review_request SET status='EXPIRED' WHERE id=$1`, row.request)
	case "revive-from-expired":
		respunk(`UPDATE review_request SET status='EXPIRED' WHERE id=$1`, row.request)
		respunk(`UPDATE review_request SET status='OPEN' WHERE id=$1`, row.request)
	case "reopen-project":
		respunk(`UPDATE review_item SET status='RESOLVED',resolved_at=now() WHERE id=$1`, row.item)
		respunk(`UPDATE review_conversation SET state='AWAITING_MERCHANT_DECISION' WHERE review_request_id=$1`, row.request)
		mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW"]}'::jsonb) RETURNING id`, f.householdID, row.transaction).Scan(&row.item))
		mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO review_request(review_item_id,household_id,transaction_id,review_type,status) VALUES($1,$2,$3,'AMBIGUOUS_CATEGORY','OPEN') RETURNING id`, row.item, f.householdID, row.transaction).Scan(&row.request))
		respunk(`INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_CATEGORY')`, row.request)
	case "ask-void-answer":
		respunk(`UPDATE review_item SET status='RESOLVED',resolved_at=now() WHERE id=$1`, row.item)
		respunk(`UPDATE review_conversation SET state='AWAITING_MERCHANT_DECISION' WHERE review_request_id=$1`, row.request)
		respunk(`UPDATE transaction SET status='VOIDED',confirmed_at=NULL,voided_at=now() WHERE id=$1`, row.transaction)
	default:
		t.Fatalf("no SQL replay for sequence %q", name)
	}
	if got := readReviewChainRow(t, ctx, f, row); got != expected {
		t.Fatalf("%s: sql=%q bend=%q", name, got, expected)
	}
}

func tg8ReadSequences() ([]string, error) {
	raw, err := testsupport.ReadGolden("review_chain", "sequences.txt")
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimSpace(string(raw)), "\n"), nil
}

var tg8ReviewChainCases = []struct {
	name string
	fn   func(*testing.T)
}{
	{"merchant-voids", tg8ReviewChainMerchantVoids},
	{"remember-unconfirmed", tg8ReviewChainRememberUnconfirmed},
	{"revive-live", tg8ReviewChainReviveLive},
	{"revive-closed", tg8ReviewChainReviveClosed},
}

func tg8ReviewChainCase(t *testing.T, name string) {
	for _, tc := range tg8ReviewChainCases {
		if tc.name == name {
			tc.fn(t)
			return
		}
	}
	t.Fatalf("unknown review chain case %q", name)
}

func tg8ReviewChainDef() tearhost.TestDef {
	sequences, err := tg8ReadSequences()
	if err != nil {
		panic(err)
	}
	total := len(tg8ReviewChainCases) + len(sequences)
	chunks := 3
	return tearhost.TestDef{
		Info:  tearhost.TestInfo{ID: "tg8-review-chain", MaxSteps: 1, Hosts: []string{"app"}},
		Reply: func(*tearhost.World, tearhost.Sent, tearhost.Raw) error { return nil },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			out := make([]tearhost.Choice, 0, total+chunks)
			for i := 0; i < total; i++ {
				out = append(out, tearhost.Exact(map[string]any{"op": "row", "i": i}, 1))
			}
			for c := 0; c < chunks; c++ {
				out = append(out, tearhost.Exact(map[string]any{"op": "chunk", "i": c}, 8))
			}
			return out, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in struct {
				Op string `json:"op"`
				I  int    `json:"i"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			one := func(i int) error {
				return tg8Run(func(t *testing.T) {
					if i < len(tg8ReviewChainCases) {
						tg8ReviewChainCase(t, tg8ReviewChainCases[i].name)
						return
					}
					tg8ReviewChainSequence(t, i-len(tg8ReviewChainCases))
				})
			}
			if in.Op == "chunk" {
				size := (total + chunks - 1) / chunks
				lo := in.I * size
				hi := lo + size
				if lo > total {
					lo = total
				}
				if hi > total {
					hi = total
				}
				for i := lo; i < hi; i++ {
					if err := one(i); err != nil {
						return nil, err
					}
				}
			} else {
				if err := one(in.I); err != nil {
					return nil, err
				}
			}
			w.Send("app", raw)
			return raw, nil
		},
	}
}

func init() {
	RegisterTear(tg8ReviewChainDef())
}
