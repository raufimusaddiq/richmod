package telegram

import (
	"fmt"
	"testing"
)

func sentCardCall(t *testing.T, fake *fakeTelegram, method string) fakeTelegramCall {
	t.Helper()
	calls := fake.recorded()
	for i := len(calls) - 1; i >= 0; i-- {
		if calls[i].Method == method {
			return calls[i]
		}
	}
	t.Fatalf("no %s call in %+v", method, calls)
	return fakeTelegramCall{}
}

func messageBot(t *testing.T, messageID int) (*Bot, *fakeTelegram) {
	return newFakeTelegram(t, func(method string) (int, string) {
		return 200, fmt.Sprintf(`{"ok":true,"result":{"message_id":%d}}`, messageID)
	})
}

func (f *deliveryFixture) positionRefreshJobs(t *testing.T, chat int64) []queuedSend {
	t.Helper()
	rows, err := f.pool.Query(f.ctx, `SELECT id::text,payload_json::text FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND status='PENDING' AND payload_json->>'refresh_position'='true' AND payload_json->>'chat_id'=$1::bigint::text`, chat)
	mustAgentTest(t, err)
	defer rows.Close()
	var out []queuedSend
	for rows.Next() {
		var id, raw string
		mustAgentTest(t, rows.Scan(&id, &raw))
		out = append(out, queuedSend{JobID: id, Payload: SendPayload{Text: raw}})
	}
	mustAgentTest(t, rows.Err())
	return out
}

type ubahScene struct {
	f         *cardFixture
	request   string
	item      string
	tx        string
	other     string
	messageID int64
}

func newUbahScene(t *testing.T) *ubahScene {
	t.Helper()
	f := newCardFixture(t)
	first := f.id(`INSERT INTO category(household_id,name,slug) VALUES($1,'Galon Isi Ulang','galon') RETURNING id`, f.household)
	other := f.id(`INSERT INTO category(household_id,name,slug) VALUES($1,'Makan Siang','makan-siang') RETURNING id`, f.household)
	merchant := f.id(`INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Tins Mart') RETURNING id`, f.household)
	transaction := f.id(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,merchant_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',23000,now(),$2) RETURNING id`, f.household, merchant)
	item := f.id(`INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","decisionClass":"EVIDENCE_GAP","missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, f.household, transaction)
	scene := &ubahScene{f: f, item: item, tx: transaction, other: other, messageID: 17}
	scene.request = f.bindCard(item, transaction, "AMBIGUOUS_CATEGORY", "AWAITING_CATEGORY", scene.messageID, "🟡 Kategori belum pasti")
	f.exec(`INSERT INTO review_request_message(household_id,review_request_id,recipient_id,telegram_chat_id,telegram_message_id) SELECT $1,review_request_id,id,telegram_chat_id,telegram_message_id FROM review_request_recipient WHERE review_request_id=$2`, f.household, scene.request)
	f.tap(17, "review:cat:"+first, "🟡 Kategori belum pasti")
	f.tap(17, "review:once", "question")
	return scene
}
