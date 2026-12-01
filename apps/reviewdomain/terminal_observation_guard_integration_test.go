package reviewdomain

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestTerminalFinancialObservationIsNotRewritten(t *testing.T) {	f := newFEBendFixture(t)

	cases := []struct {
		name  string
		from  feState
		event string
		run   func(t *testing.T, obsID, wealthID, itemID string) error
		want  string
	}{
		{
			name:  "wealth resolve keeps an ignored observation",
			from:  feState{"IGNORED", "PENDING", "NONE"},
			event: "wealth_resolve",
			run: func(t *testing.T, obsID, wealthID, itemID string) error {
				return f.inTxErr(func(tx pgx.Tx) error {
					return ResolveWealthObservation(f.ctx, tx, WealthObservationCommand{HouseholdID: f.household, ObservationID: wealthID, WealthAccountID: f.wealth, ActorUserID: f.user})
				})
			},
			want: "IGNORED",
		},
		{
			name:  "wealth dismiss keeps an applied observation",
			from:  feState{"APPLIED", "PENDING", "NONE"},
			event: "wealth_dismiss",
			run: func(t *testing.T, obsID, wealthID, itemID string) error {
				return f.inTxErr(func(tx pgx.Tx) error {
					return DismissWealthObservation(f.ctx, tx, WealthObservationCommand{HouseholdID: f.household, ObservationID: wealthID, IgnoreFinancialEmail: true})
				})
			},
			want: "APPLIED",
		},
		{
			name:  "transfer apply keeps an applied observation",
			from:  feState{"APPLIED", "NONE", "TRANSFER"},
			event: "trx_apply",
			run: func(t *testing.T, obsID, wealthID, itemID string) error {
				return f.inTxErr(func(tx pgx.Tx) error {
					_, err := ReconcileTransfer(f.ctx, tx, TransferReconciliationCommand{HouseholdID: f.household, ActorUserID: f.user, ReviewItemID: itemID, Action: "CONFIRM_NEW_TRANSFER"})
					return err
				})
			},
			want: "APPLIED",
		},
		{
			name:  "transfer ignore keeps an applied observation",
			from:  feState{"APPLIED", "NONE", "TRANSFER"},
			event: "trx_ignore",
			run: func(t *testing.T, obsID, wealthID, itemID string) error {
				return f.inTxErr(func(tx pgx.Tx) error {
					_, err := ReconcileTransfer(f.ctx, tx, TransferReconciliationCommand{HouseholdID: f.household, ActorUserID: f.user, ReviewItemID: itemID, Action: "IGNORE"})
					return err
				})
			},
			want: "APPLIED",
		},
		{
			name:  "review resolve refuses a terminal observation",
			from:  feState{"APPLIED", "NONE", "RESOLVE"},
			event: "resolve_entities",
			run: func(t *testing.T, obsID, wealthID, itemID string) error {
				return f.inTxErr(func(tx pgx.Tx) error {
					_, err := ResolveFinancialEmailReview(f.ctx, tx, FinancialEmailCommand{HouseholdID: f.household, ObservationID: obsID, ReviewItemID: itemID, AccountID: f.account, WealthAccountID: f.wealth, ActorUserID: f.user})
					if !errors.Is(err, ErrFinancialObservationUnavailable) {
						t.Fatalf("resolve error = %v, want %v", err, ErrFinancialObservationUnavailable)
					}
					return nil
				})
			},
			want: "APPLIED",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f.use(t)
			obsID, wealthID, itemID, _ := f.build(c.from, c.event)
			if err := c.run(t, obsID, wealthID, itemID); err != nil {
				t.Fatal(err)
			}
			if got := f.observationOf(obsID); got != c.want {
				t.Fatalf("observation status = %s, want %s", got, c.want)
			}
		})
	}
}

func (f *feBendFixture) inTxErr(run func(pgx.Tx) error) error {
	tx, err := f.pool.Begin(f.ctx)
	if err != nil {
		return err
	}
	if err := run(tx); err != nil {
		_ = tx.Rollback(f.ctx)
		return err
	}
	return tx.Commit(f.ctx)
}
