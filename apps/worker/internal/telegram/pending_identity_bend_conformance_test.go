package telegram

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func pendingIdentityRows(t *testing.T, kind string) [][]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "verify", "bend", "pending_identity", "fixture.txt"))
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

func TestPendingActionMatchesBendModel(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "pending-action")
	for _, fields := range pendingIdentityRows(t, "action") {
		if len(fields) != 10 {
			t.Fatalf("malformed action fixture row %q", strings.Join(fields, " "))
		}
		status, expired, txStatus := fields[1], fields[2] == "true", txStatusFromFixture(fields[3])
		cur, want := amountFromFixture(fields[4]), amountFromFixture(fields[5])
		expect := fixtureFields(t, fields, 6)
		label := fmt.Sprintf("%s expired=%t tx=%s cur=%s want=%s", status, expired, fields[3], fields[4], fields[5])
		t.Run(label, func(t *testing.T) {
			action := f.seedPendingAction(t, ctx, txStatus, status, cur, want, expired)
			t.Cleanup(func() {
				_, _ = f.pool.Exec(ctx, `DELETE FROM telegram_pending_action WHERE id=$1`, action)
			})
			f.confirmPending(t, ctx, action)
			if got := f.actionStatus(t, ctx, action); got != expect["confirm"] {
				t.Fatalf("after confirm status=%s want %s", got, expect["confirm"])
			}
			if got := f.actionAmount(t, ctx, action); got != amountFromFixture(expect["confirmCur"]) {
				t.Fatalf("after confirm amount=%s want %s", got, expect["confirmCur"])
			}
			f.confirmPending(t, ctx, action)
			if got := f.actionStatus(t, ctx, action); got != expect["confirmAgain"] {
				t.Fatalf("after second confirm status=%s want %s", got, expect["confirmAgain"])
			}

			if _, err := f.pool.Exec(ctx, `DELETE FROM telegram_pending_action WHERE id=$1`, action); err != nil {
				t.Fatal(err)
			}
			cancelled := f.seedPendingAction(t, ctx, txStatus, status, cur, want, expired)
			t.Cleanup(func() {
				_, _ = f.pool.Exec(ctx, `DELETE FROM telegram_pending_action WHERE id=$1`, cancelled)
			})
			f.cancelPending(t, ctx, cancelled)
			if got := f.actionStatus(t, ctx, cancelled); got != expect["cancel"] {
				t.Fatalf("after cancel status=%s want %s", got, expect["cancel"])
			}
		})
	}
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

func TestCardChoiceMatchesBendModel(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "pending-card")
	for _, fields := range pendingIdentityRows(t, "card") {
		if len(fields) != 12 {
			t.Fatalf("malformed card fixture row %q", strings.Join(fields, " "))
		}
		status, expired := fields[1], fields[2] == "true"
		expect := fixtureFields(t, fields, 4)
		label := fmt.Sprintf("%s expired=%t applied=%s", status, expired, fields[3])
		t.Run(label, func(t *testing.T) {
			attempt := f.seedCardChoice(t, ctx, status, expired)
			t.Cleanup(func() {
				_, _ = f.pool.Exec(ctx, `DELETE FROM telegram_pending_card_choice WHERE id=$1`, attempt)
			})
			if f.attemptCardChoice(t, ctx, attempt, true) > 1 {
				t.Fatal("one attempt claimed more than one row")
			}
			assertCardOutcome(t, f.cardStatus(t, ctx, attempt), expect, "attempt")

			failed := f.seedCardChoice(t, ctx, status, expired)
			t.Cleanup(func() {
				_, _ = f.pool.Exec(ctx, `DELETE FROM telegram_pending_card_choice WHERE id=$1`, failed)
			})
			f.attemptCardChoice(t, ctx, failed, false)
			assertCardOutcome(t, f.cardStatus(t, ctx, failed), expect, "fail")

			crashed := f.seedCardChoice(t, ctx, status, expired)
			t.Cleanup(func() {
				_, _ = f.pool.Exec(ctx, `DELETE FROM telegram_pending_card_choice WHERE id=$1`, crashed)
			})
			f.attemptCardChoice(t, ctx, crashed, false)
			assertCardOutcome(t, f.cardStatus(t, ctx, crashed), expect, "crash")

			twice := f.seedCardChoice(t, ctx, status, expired)
			t.Cleanup(func() {
				_, _ = f.pool.Exec(ctx, `DELETE FROM telegram_pending_card_choice WHERE id=$1`, twice)
			})
			f.attemptCardChoice(t, ctx, twice, true)
			if f.attemptCardChoice(t, ctx, twice, true) != 0 {
				t.Fatal("a second attempt claimed again")
			}
			assertCardOutcome(t, f.cardStatus(t, ctx, twice), expect, "attemptTwice")
		})
	}
}
