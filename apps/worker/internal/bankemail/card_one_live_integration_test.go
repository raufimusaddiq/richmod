package bankemail

import (
	"fmt"
	"testing"

	workerTelegram "github.com/raufimusaddiq/richmod/apps/worker/internal/telegram"
)

func TestBankContinuationKeepsOneLiveCardPerChat(t *testing.T) {
	w := newBankWalk(t)
	var transactionID, sourceID string
	w.must(w.pool.QueryRow(w.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at) VALUES($1,'EXPENSE','NEEDS_REVIEW',42000,now()) RETURNING id`, w.household).Scan(&transactionID))
	w.must(w.pool.QueryRow(w.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',$2,now(),$3,'PROCESSED') RETURNING id`, w.household, fmt.Sprintf("queued-card-%s", w.sourceID), []byte(w.sourceID)).Scan(&sourceID))
	_, err := w.pool.Exec(w.ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TEST')`, transactionID, sourceID)
	w.must(err)
	tx, err := w.pool.Begin(w.ctx)
	w.must(err)
	w.must(workerTelegram.EnqueueReviewRequest(w.ctx, tx, transactionID, "UNKNOWN_PURPOSE", w.chats[0], 0, "🟡 Perlu ditinjau\n\nNominal: Rp42.000"))
	w.must(tx.Commit(w.ctx))
	if queued := w.count(`SELECT count(*) FROM review_request_recipient rr JOIN review_request r ON r.id=rr.review_request_id WHERE r.transaction_id=$1 AND rr.delivery_status='QUEUED'`, transactionID); queued != 1 {
		t.Fatalf("the second card must wait behind the live bank card, queued=%d", queued)
	}
	w.queueFacts()
	w.runJob()
	cardID, _, _ := w.card(w.chats[0])
	w.wantText(cardID, "Ini bayar ke mana?")
	live := w.count(`SELECT review_card_live_count($1)`, w.chats[0])
	if live != 1 {
		t.Fatalf("%d live cards in one chat after the bank card continued in place", live)
	}
	if waiting := w.count(`SELECT count(*) FROM review_request_recipient WHERE telegram_chat_id=$1 AND delivery_status='QUEUED'`, w.chats[0]); waiting != 1 {
		t.Fatalf("the displaced card is not waiting, queued=%d", waiting)
	}
}
