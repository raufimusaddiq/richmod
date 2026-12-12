package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func pendingIdentityRows(t *testing.T, kind string) [][]string {
	t.Helper()
	raw, err := testsupport.ReadGolden("pending_identity", "fixture.txt")
	if err != nil {
		t.Fatal(err)
	}
	var rows [][]string
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == kind {
			rows = append(rows, fields)
		}
	}
	return rows
}

func fixtureFields(t *testing.T, fields []string, start int) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, field := range fields[start:] {
		key, value, ok := strings.Cut(field, "=")
		if !ok {
			t.Fatalf("malformed fixture field %q", field)
		}
		out[key] = value
	}
	return out
}

func amountFromFixture(value string) string {
	if value == "TWO" {
		return "2000"
	}
	return "1000"
}

func txStatusFromFixture(value string) string {
	switch value {
	case "VOIDED":
		return "VOIDED"
	case "NEEDS_REVIEW":
		return "NEEDS_REVIEW"
	default:
		return "CONFIRMED"
	}
}

func (f agentIntegrationFixture) seedPendingAction(t *testing.T, ctx context.Context, txStatus, actionStatus, amount, proposed string, expired bool) string {
	t.Helper()
	var transactionID string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at,voided_at) VALUES($1,'EXPENSE',$2,$3::numeric,'IDR',now(),CASE WHEN $2='CONFIRMED' THEN now() END,CASE WHEN $2='VOIDED' THEN now() END) RETURNING id`, f.householdID, txStatus, amount).Scan(&transactionID))
	expiry := "now()+interval '1 hour'"
	if expired {
		expiry = "now()-interval '1 minute'"
	}
	var actionID string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO telegram_pending_action(household_id,telegram_user_id,telegram_chat_id,transaction_id,proposed_transaction_at,proposed_amount,status,expires_at) VALUES($1,$2,$3,$4,NULL,$5::numeric,$6::text,`+expiry+`) RETURNING id`, f.householdID, f.chatID, f.chatID, transactionID, proposed, actionStatus).Scan(&actionID))
	return actionID
}

func (f agentIntegrationFixture) actionStatus(t *testing.T, ctx context.Context, id string) string {
	t.Helper()
	var status string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT status FROM telegram_pending_action WHERE id=$1`, id).Scan(&status))
	return status
}

func (f agentIntegrationFixture) actionAmount(t *testing.T, ctx context.Context, id string) string {
	t.Helper()
	var amount string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT t.amount::text FROM telegram_pending_action a JOIN transaction t ON t.id=a.transaction_id WHERE a.id=$1`, id).Scan(&amount))
	return amount
}

func (f agentIntegrationFixture) confirmPending(t *testing.T, ctx context.Context, id string) {
	t.Helper()
	tx, err := f.pool.Begin(ctx)
	mustAgentTest(t, err)
	defer tx.Rollback(ctx)
	var actionID string
	err = tx.QueryRow(ctx, `SELECT id FROM telegram_pending_action WHERE household_id=$1 AND telegram_user_id=$2 AND telegram_chat_id=$3 AND id=$4 AND status='PENDING' AND expires_at>now() FOR UPDATE`, f.householdID, f.chatID, f.chatID, id).Scan(&actionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return
	}
	mustAgentTest(t, err)
	_, err = applyPendingCorrectionTx(ctx, tx, f.householdID, actionID, f.chatID)
	mustAgentTest(t, err)
	mustAgentTest(t, tx.Commit(ctx))
}

func (f agentIntegrationFixture) cancelPending(t *testing.T, ctx context.Context, id string) {
	t.Helper()
	var actionID string
	err := f.pool.QueryRow(ctx, `SELECT id FROM telegram_pending_action WHERE household_id=$1 AND telegram_user_id=$2 AND telegram_chat_id=$3 AND id=$4 AND status='PENDING' AND expires_at>now()`, f.householdID, f.chatID, f.chatID, id).Scan(&actionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return
	}
	mustAgentTest(t, err)
	_, err = f.pool.Exec(ctx, `UPDATE telegram_pending_action SET status='CANCELLED',resolved_at=now() WHERE id=$1`, actionID)
	mustAgentTest(t, err)
}

func (f agentIntegrationFixture) seedCardChoice(t *testing.T, ctx context.Context, status string, expired bool) string {
	t.Helper()
	if status == "CLAIMED" {
		status = "PENDING"
	}
	var source string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'PROCESSED') RETURNING id`, f.householdID, fmt.Sprintf("bend-card-%d", time.Now().UnixNano()), []byte(fmt.Sprintf("bend-card-%d", time.Now().UnixNano()))).Scan(&source))
	expiry := "now()+interval '1 hour'"
	if expired {
		expiry = "now()-interval '1 minute'"
	}
	var choice string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO telegram_pending_card_choice(household_id,telegram_user_id,telegram_chat_id,source_event_id,answer_field,answer_value,status,expires_at) VALUES($1,$2,$3,$4,'category_slug','fixture',$5::text,`+expiry+`) RETURNING id`, f.householdID, f.chatID, f.chatID, source, status).Scan(&choice))
	return choice
}

func dbCardStatus(model string) string {
	if model == "CLAIMED" {
		return "PENDING"
	}
	return model
}

func (f agentIntegrationFixture) attemptCardChoice(t *testing.T, ctx context.Context, id string, commit bool) int64 {
	t.Helper()
	tx, err := f.pool.Begin(ctx)
	mustAgentTest(t, err)
	tag, err := tx.Exec(ctx, `UPDATE telegram_pending_card_choice SET status='RESOLVED',resolved_at=now() WHERE id=$1 AND status='PENDING' AND expires_at>now()`, id)
	mustAgentTest(t, err)
	if commit {
		mustAgentTest(t, tx.Commit(ctx))
	} else {
		mustAgentTest(t, tx.Rollback(ctx))
	}
	return tag.RowsAffected()
}

func (f agentIntegrationFixture) cardStatus(t *testing.T, ctx context.Context, id string) string {
	t.Helper()
	var status string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT status FROM telegram_pending_card_choice WHERE id=$1`, id).Scan(&status))
	return status
}

func assertCardOutcome(t *testing.T, got string, expect map[string]string, key string) {
	t.Helper()
	want := dbCardStatus(expect[key])
	if got != want {
		t.Fatalf("after %s status=%s want %s", key, got, want)
	}
	if (got == "RESOLVED") != (expect[key+"Applied"] == "true") {
		t.Fatalf("after %s applied mismatch for %s", key, got)
	}
}
