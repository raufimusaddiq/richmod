package telegram

import (
	"context"
	"testing"
)

func tg7CaseNewExpenseGeneralCatalog() error {
	return tg7Do(func(t *testing.T) {
		ctx := context.Background()
		f := tg7Agent(t, "review-chat-new-expense")
		var categoryID string
		tg7Chk(f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Dining','dining') RETURNING id`, f.householdID).Scan(&categoryID))
		general := agentFinanceTools([]string{"dining"}, false, false)
		review := &agentReviewBinding{Kind: "TRANSACTION", TargetID: "target", ReviewRequestID: "review"}
		filtered, scope := applyAgentWorkflowToolPolicy(general, f.update, review)
		tg7Require(scope == agentWorkflowGeneral, "scope=%s; an open review must not own a new-transaction turn", scope)
		if side := sideEffectNames(filtered); !side["record_transaction"] {
			tg7Failf("record_transaction must stay available, got %v", side)
		}
	})
}
