package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func tg8OpenAgent(label string) (app any, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	if os.Getenv("TEST_DATABASE_URL") == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	return tg5MakeAgent(label), nil
}

func tg8PendingActionRow(t *testing.T, f agentIntegrationFixture, idx int) {
	ctx := context.Background()
	rows := pendingIdentityRows(t, "action")
	if idx < 0 || idx >= len(rows) {
		t.Fatalf("bad action row %d", idx)
	}
	fields := rows[idx]
	if len(fields) != 10 {
		t.Fatalf("malformed action fixture row %q", tg8JoinFields(fields))
	}
	status, expired, txStatus := fields[1], fields[2] == "true", txStatusFromFixture(fields[3])
	cur, want := amountFromFixture(fields[4]), amountFromFixture(fields[5])
	expect := fixtureFields(t, fields, 6)

	action := f.seedPendingAction(t, ctx, txStatus, status, cur, want, expired)
	defer func() { _, _ = f.pool.Exec(ctx, `DELETE FROM telegram_pending_action WHERE id=$1`, action) }()
	f.confirmPending(t, ctx, action)
	if got := f.actionStatus(t, ctx, action); got != expect["confirm"] {
		t.Fatalf("after confirm status=%s want %s", got, expect["confirm"])
	}
	if got := f.actionAmount(t, ctx, action); got != amountFromFixture(expect["confirmCur"]) {
		t.Fatalf("after confirm amount=%s want %s", got, amountFromFixture(expect["confirmCur"]))
	}
	f.confirmPending(t, ctx, action)
	if got := f.actionStatus(t, ctx, action); got != expect["confirmAgain"] {
		t.Fatalf("after second confirm status=%s want %s", got, expect["confirmAgain"])
	}

	if _, err := f.pool.Exec(ctx, `DELETE FROM telegram_pending_action WHERE id=$1`, action); err != nil {
		t.Fatal(err)
	}
	cancelled := f.seedPendingAction(t, ctx, txStatus, status, cur, want, expired)
	defer func() { _, _ = f.pool.Exec(ctx, `DELETE FROM telegram_pending_action WHERE id=$1`, cancelled) }()
	f.cancelPending(t, ctx, cancelled)
	if got := f.actionStatus(t, ctx, cancelled); got != expect["cancel"] {
		t.Fatalf("after cancel status=%s want %s", got, expect["cancel"])
	}
}

func tg8PendingCardRow(t *testing.T, f agentIntegrationFixture, idx int) {
	ctx := context.Background()
	rows := pendingIdentityRows(t, "card")
	if idx < 0 || idx >= len(rows) {
		t.Fatalf("bad card row %d", idx)
	}
	fields := rows[idx]
	if len(fields) != 12 {
		t.Fatalf("malformed card fixture row %q", tg8JoinFields(fields))
	}
	status, expired := fields[1], fields[2] == "true"
	expect := fixtureFields(t, fields, 4)

	attempt := f.seedCardChoice(t, ctx, status, expired)
	defer func() { _, _ = f.pool.Exec(ctx, `DELETE FROM telegram_pending_card_choice WHERE id=$1`, attempt) }()
	if f.attemptCardChoice(t, ctx, attempt, true) > 1 {
		t.Fatal("one attempt claimed more than one row")
	}
	assertCardOutcome(t, f.cardStatus(t, ctx, attempt), expect, "attempt")

	failed := f.seedCardChoice(t, ctx, status, expired)
	defer func() { _, _ = f.pool.Exec(ctx, `DELETE FROM telegram_pending_card_choice WHERE id=$1`, failed) }()
	f.attemptCardChoice(t, ctx, failed, false)
	assertCardOutcome(t, f.cardStatus(t, ctx, failed), expect, "fail")

	crashed := f.seedCardChoice(t, ctx, status, expired)
	defer func() { _, _ = f.pool.Exec(ctx, `DELETE FROM telegram_pending_card_choice WHERE id=$1`, crashed) }()
	f.attemptCardChoice(t, ctx, crashed, false)
	assertCardOutcome(t, f.cardStatus(t, ctx, crashed), expect, "crash")

	twice := f.seedCardChoice(t, ctx, status, expired)
	defer func() { _, _ = f.pool.Exec(ctx, `DELETE FROM telegram_pending_card_choice WHERE id=$1`, twice) }()
	f.attemptCardChoice(t, ctx, twice, true)
	if f.attemptCardChoice(t, ctx, twice, true) != 0 {
		t.Fatal("a second attempt claimed again")
	}
	assertCardOutcome(t, f.cardStatus(t, ctx, twice), expect, "attemptTwice")
}

func tg8JoinFields(fields []string) string {
	out := ""
	for i, field := range fields {
		if i > 0 {
			out += " "
		}
		out += field
	}
	return out
}

func tg8PendingIdentityDef() tearhost.TestDef {
	const actions, cards = 96, 6
	const total = actions + cards
	const chunks = 9
	return tearhost.TestDef{
		Info:  tearhost.TestInfo{ID: "tg8-pending-identity", MaxSteps: 1, Hosts: []string{"app"}},
		Open:  func(tearhost.Ctx) (any, error) { return tg8OpenAgent("tg8-pending") },
		Reply: func(*tearhost.World, tearhost.Sent, tearhost.Raw) error { return nil },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			out := make([]tearhost.Choice, 0, total+chunks)
			for i := 0; i < total; i++ {
				out = append(out, tearhost.Exact(map[string]any{"op": "row", "i": i}, 1))
			}
			for c := 0; c < chunks; c++ {
				out = append(out, tearhost.Exact(map[string]any{"op": "chunk", "i": c}, 20))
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
			f := w.App.(agentIntegrationFixture)
			one := func(i int) error {
				return tg8Run(func(t *testing.T) {
					if i < actions {
						tg8PendingActionRow(t, f, i)
						return
					}
					tg8PendingCardRow(t, f, i-actions)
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
	RegisterTear(tg8PendingIdentityDef())
}
