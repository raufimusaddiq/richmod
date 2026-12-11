package telegram

import (
	"context"
	"fmt"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
)

func tg7CaseCreateContractOnce() error {
	return tg7Do(func(t *testing.T) {
		ctx := context.Background()
		f := tg7Agent(t, "review-contract")
		pool := f.pool
		var householdID, transactionID string
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("review contract %d", tg7StampNow())).Scan(&householdID))
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at) VALUES($1,'EXPENSE','NEEDS_REVIEW',54000,now()) RETURNING id`, householdID).Scan(&transactionID))
		create := func(status string, decisions ...reviewdec.Decision) (string, error) {
			tx, err := pool.Begin(ctx)
			if err != nil {
				return "", err
			}
			defer tx.Rollback(ctx)
			id, err := CreateTransactionReviewItem(ctx, tx, transactionID, "AMBIGUOUS_CATEGORY", status, decisions...)
			if err != nil {
				return "", err
			}
			return id, tx.Commit(ctx)
		}
		if _, err := create("OPEN", reviewdec.Decision{ReasonCode: "AMBIGUOUS_CATEGORY"}); err == nil {
			tg7Failf("a decision without allowedActions must be refused")
		}
		itemID, err := create("OPEN")
		tg7Chk(err)
		var status, reasonCode string
		var actions int
		tg7Chk(pool.QueryRow(ctx, `SELECT status,decision->>'reasonCode',jsonb_array_length(decision->'allowedActions') FROM review_item WHERE id=$1`, itemID).Scan(&status, &reasonCode, &actions))
		tg7Require(status == "OPEN" && reasonCode == "AMBIGUOUS_CATEGORY" && actions != 0, "item status=%s reasonCode=%s actions=%d; want OPEN with a complete preset decision", status, reasonCode, actions)
		var requests int
		tg7Chk(pool.QueryRow(ctx, `SELECT count(*) FROM review_request WHERE review_item_id=$1`, itemID).Scan(&requests))
		tg7Require(requests == 0, "a no-Telegram item must not create a projection: requests=%d", requests)
		override, ok := reviewdec.Preset("UNKNOWN_MERCHANT", "transaction", transactionID)
		tg7Require(ok, "no UNKNOWN_MERCHANT preset")
		again, err := create("PENDING_SEND", override)
		tg7Chk(err)
		tg7Require(again == itemID, "second create returned %s; want the active item %s", again, itemID)
		tg7Chk(pool.QueryRow(ctx, `SELECT status,decision->>'reasonCode' FROM review_item WHERE id=$1`, itemID).Scan(&status, &reasonCode))
		tg7Require(status == "OPEN" && reasonCode == "AMBIGUOUS_CATEGORY", "idempotent create overwrote the active item: status=%s reasonCode=%s", status, reasonCode)
		var active int
		tg7Chk(pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE transaction_id=$1 AND status IN ('OPEN','PENDING_SEND')`, transactionID).Scan(&active))
		tg7Require(active == 1, "active items=%d; want exactly one", active)
	})
}

func tg7CaseDecisionTrigger() error {
	return tg7Do(func(t *testing.T) {
		ctx := context.Background()
		f := tg7Agent(t, "review-trigger")
		pool := f.pool
		var householdID, sourceID string
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("review trigger %d", tg7StampNow())).Scan(&householdID))
		stamp := tg7StampNow()
		tg7Chk(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, householdID, fmt.Sprintf("review-trigger-%d", stamp), []byte(fmt.Sprint(stamp))).Scan(&sourceID))
		insert := func(decision any) (string, error) {
			var id string
			err := pool.QueryRow(ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,resolved_at,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','RESOLVED',now(),$3::jsonb) RETURNING id`, householdID, sourceID, decision).Scan(&id)
			return id, err
		}
		for name, decision := range map[string]any{
			"null":              nil,
			"empty":             `{}`,
			"blank reason":      `{"reasonCode":" ","allowedActions":["IGNORE"]}`,
			"no actions":        `{"reasonCode":"AMBIGUOUS_CATEGORY"}`,
			"empty actions":     `{"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":[]}`,
			"actions not array": `{"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":"IGNORE"}`,
		} {
			if _, err := insert(decision); err == nil {
				tg7Failf("%s: trigger accepted an incomplete decision", name)
			}
		}
		valid, err := insert(`{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}`)
		tg7Chk(err)
		if _, err := pool.Exec(ctx, `UPDATE review_item SET decision=NULL WHERE id=$1`, valid); err == nil {
			tg7Failf("trigger allowed erasing a stored decision")
		}
		_, err = pool.Exec(ctx, `UPDATE review_item SET decision=jsonb_set(decision,'{missingFacts}','["category"]'::jsonb) WHERE id=$1`, valid)
		tg7Require(err == nil, "a complete decision must stay editable: %v", err)
		legacy := ""
		execWithoutReviewDecisionTrigger(t, pool, `INSERT INTO review_item(household_id,source_event_id,review_type,status,resolved_at) VALUES($1,$2,'AMBIGUOUS_CATEGORY','RESOLVED',now())`, householdID, sourceID)
		tg7Chk(pool.QueryRow(ctx, `SELECT id FROM review_item WHERE source_event_id=$1 AND decision IS NULL`, sourceID).Scan(&legacy))
		_, err = pool.Exec(ctx, `UPDATE review_item SET resolution_action='IGNORE',decision=NULL WHERE id=$1`, legacy)
		tg7Require(err == nil, "a legacy NULL-decision row must stay updatable untouched: %v", err)
		if _, err := pool.Exec(ctx, `UPDATE review_item SET status='OPEN',resolved_at=NULL WHERE id=$1`, legacy); err == nil {
			tg7Failf("trigger allowed a legacy NULL-decision row to become active")
		}
	})
}
