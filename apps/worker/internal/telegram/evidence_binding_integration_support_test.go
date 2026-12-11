package telegram

import (
	"context"
	"testing"
)

func replyUpdate(update telegramUpdate, messageID int64) telegramUpdate {
	update.Message.ReplyToMessage = &struct {
		MessageID int64 `json:"message_id"`
	}{MessageID: messageID}
	return update
}

type seedExpect struct{ documentID, amount string }

func linkReceiptReview(t *testing.T, ctx context.Context, f agentIntegrationFixture, e evidenceSeed, cardMessageID int64) (reviewID string) {
	t.Helper()
	review, transactionID := createAgentTransactionReview(t, ctx, f, "125000", cardMessageID)
	_, err := f.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'RECEIPT_IMAGE')`, transactionID, e.sourceID)
	mustAgentTest(t, err)
	return review
}
