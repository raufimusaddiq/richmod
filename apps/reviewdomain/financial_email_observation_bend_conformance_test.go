package reviewdomain

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type feBendFixture struct {
	t                                *testing.T
	ctx                              context.Context
	pool                             *pgxpool.Pool
	household, user, account, wealth string
}

func newFEBendFixture(t *testing.T, pool *pgxpool.Pool) *feBendFixture {
	t.Helper()
	ctx := context.Background()
	f := &feBendFixture{t: t, ctx: ctx, pool: pool}
	stamp := testsupport.UniqueStamp()
	f.must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("bend fe %d", stamp)).Scan(&f.household))
	f.must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("bend-fe-%d@example.test", stamp)).Scan(&f.user))
	f.must(pool.QueryRow(ctx, `INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Bend bank','BANK','FULL_LEDGER') RETURNING id`, f.household).Scan(&f.account))
	f.must(pool.QueryRow(ctx, `INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Bend wealth','ASSET','MUTUAL_FUND','INVESTMENT') RETURNING id`, f.household).Scan(&f.wealth))
	return f
}

func (f *feBendFixture) use(t *testing.T) { f.t = t }

func feDecision(reason string) string {
	actions := []string{"IGNORE"}
	switch reason {
	case "WEALTH_OBSERVATION_CONFIRMATION":
		actions = []string{"SET_WEALTH_ACCOUNT", "IGNORE"}
	case "FINANCIAL_EMAIL_RESOLUTION":
		actions = []string{"SET_FINANCIAL_EMAIL_ENTITIES", "IGNORE"}
	case "TRANSFER_CLASSIFICATION":
		actions = []string{"CONFIRM_NEW_TRANSFER", "IGNORE"}
	}
	return fmt.Sprintf(`{"version":1,"reasonCode":%q,"allowedActions":[%q,%q]}`, reason, actions[0], actions[1])
}

func (f *feBendFixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *feBendFixture) inTx(run func(pgx.Tx) error) {
	f.t.Helper()
	tx, err := f.pool.Begin(f.ctx)
	f.must(err)
	if err := run(tx); err != nil {
		_ = tx.Rollback(f.ctx)
		return
	}
	f.must(tx.Commit(f.ctx))
}

func feFixtureRows() [][3]string {
	raw, err := testsupport.ReadGolden("financial_email_observation", "fixture.txt")
	if err != nil {
		panic(err)
	}
	var rows [][3]string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) != 3 {
			panic(fmt.Sprintf("fixture row %q", line))
		}
		rows = append(rows, [3]string{parts[0], parts[1], parts[2]})
	}
	return rows
}

type feState struct {
	observation, wealth, item string
}

func (f *feBendFixture) build(from feState, event string) (obsID, wealthID, itemID, sourceID string) {
	f.t.Helper()
	kind := "WEALTH_VALUE"
	if event == "trx_review" || event == "trx_apply" || event == "trx_ignore" {
		kind = "CASH_MOVEMENT"
	}
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'FINANCIAL_EMAIL',$2,now(),decode(md5($2),'hex'),'RECEIVED') RETURNING id`, f.household, fmt.Sprint(testsupport.UniqueStamp())).Scan(&sourceID))
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO financial_email_observation(household_id,source_event_id,ordinal,kind,facts_json,status) VALUES($1,$2,0,$3,'{"funding_account_hint":"Bend bank","provider_account_hint":"Bend wealth","amount_idr":"1000","occurred_at":"2026-03-02T10:00:00+07:00","movement_type":"WITHDRAWAL"}',$4) RETURNING id`, f.household, sourceID, kind, from.observation).Scan(&obsID))
	if from.wealth != "NONE" {
		f.must(f.pool.QueryRow(f.ctx, `INSERT INTO wealth_observation(household_id,resolved_wealth_account_id,institution,account_hint,observed_value_idr,observed_date,financial_email_observation_id,status) VALUES($1,$2,'Bend','Bend wealth',1000,'2026-03-02',$3,$4) RETURNING id`, f.household, f.wealth, obsID, from.wealth).Scan(&wealthID))
	}
	if strings.HasPrefix(event, "reopen") {
		if event == "reopen_wealth" {
			f.must(f.pool.QueryRow(f.ctx, `INSERT INTO review_item(household_id,wealth_observation_id,review_type,status,decision,resolved_at) VALUES($1,$2,'WEALTH_OBSERVATION_CONFIRMATION','RESOLVED',$3::jsonb,now()) RETURNING id`, f.household, wealthID, feDecision("WEALTH_OBSERVATION_CONFIRMATION")).Scan(&itemID))
		} else {
			f.must(f.pool.QueryRow(f.ctx, `INSERT INTO review_item(household_id,financial_email_observation_id,review_type,status,decision,resolved_at) VALUES($1,$2,'FINANCIAL_EMAIL_RESOLUTION','RESOLVED',$3::jsonb,now()) RETURNING id`, f.household, obsID, feDecision("FINANCIAL_EMAIL_RESOLUTION")).Scan(&itemID))
		}
	}
	reviewType := map[string]string{"RESOLVE": "FINANCIAL_EMAIL_RESOLUTION", "TRANSFER": "TRANSFER_CLASSIFICATION", "WEALTH": "WEALTH_OBSERVATION_CONFIRMATION"}[from.item]
	if from.item != "NONE" && itemID == "" {
		f.must(f.pool.QueryRow(f.ctx, `INSERT INTO review_item(household_id,financial_email_observation_id,review_type,status,decision) VALUES($1,$2,$3,'OPEN',$4::jsonb) RETURNING id`, f.household, obsID, reviewType, feDecision(reviewType)).Scan(&itemID))
	}
	if reviewType == "TRANSFER_CLASSIFICATION" {
		_, err := f.pool.Exec(f.ctx, `INSERT INTO transfer_reconciliation_case(household_id,source_event_id,financial_email_observation_id,account_id,amount_idr,transaction_at,description,proposed_purpose,candidate_transaction_ids) VALUES($1,$2,$3,$4,1000,'2026-03-02T10:00:00+07:00','Bend transfer','INTERNAL_TRANSFER','{}')`, f.household, sourceID, obsID, f.account)
		f.must(err)
	}
	return obsID, wealthID, itemID, sourceID
}

func (f *feBendFixture) wealthOf(obsID string) string {
	f.t.Helper()
	var status string
	err := f.pool.QueryRow(f.ctx, `SELECT status FROM wealth_observation WHERE financial_email_observation_id=$1`, obsID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "NONE"
	}
	f.must(err)
	return status
}

func (f *feBendFixture) observationOf(id string) string {
	f.t.Helper()
	var status string
	f.must(f.pool.QueryRow(f.ctx, `SELECT status FROM financial_email_observation WHERE id=$1`, id).Scan(&status))
	return status
}

func (f *feBendFixture) apply(event, obsID, wealthID, itemID, sourceID string) {
	f.t.Helper()
	switch event {
	case "worker_review":
		f.inTx(func(tx pgx.Tx) error {
			var status string
			if err := tx.QueryRow(f.ctx, `SELECT status FROM financial_email_observation WHERE id=$1 FOR UPDATE`, obsID).Scan(&status); err != nil {
				return err
			}
			if status != "PENDING" {
				return nil
			}
			if _, err := tx.Exec(f.ctx, `UPDATE financial_email_observation SET status='REVIEW' WHERE id=$1`, obsID); err != nil {
				return err
			}
			_, err := tx.Exec(f.ctx, `INSERT INTO review_item(household_id,financial_email_observation_id,review_type,status,decision) SELECT $1,$2,'FINANCIAL_EMAIL_RESOLUTION','PENDING_SEND',$3::jsonb WHERE NOT EXISTS (SELECT 1 FROM review_item WHERE financial_email_observation_id=$2 AND status IN ('PENDING_SEND','OPEN'))`, f.household, obsID, feDecision("FINANCIAL_EMAIL_RESOLUTION"))
			return err
		})
	case "worker_wealth":
		f.inTx(func(tx pgx.Tx) error {
			var status string
			if err := tx.QueryRow(f.ctx, `SELECT status FROM financial_email_observation WHERE id=$1 FOR UPDATE`, obsID).Scan(&status); err != nil {
				return err
			}
			if status != "PENDING" {
				return nil
			}
			var wealthOut string
			if err := tx.QueryRow(f.ctx, `INSERT INTO wealth_observation(household_id,resolved_wealth_account_id,institution,account_hint,observed_value_idr,observed_date,financial_email_observation_id) VALUES($1,$2,'','Bend wealth',1000,'2026-03-02',$3) ON CONFLICT(financial_email_observation_id) WHERE financial_email_observation_id IS NOT NULL DO UPDATE SET updated_at=now() RETURNING id`, f.household, f.wealth, obsID).Scan(&wealthOut); err != nil {
				return err
			}
			if _, err := tx.Exec(f.ctx, `UPDATE financial_email_observation SET wealth_observation_id=$2,status='REVIEW' WHERE id=$1`, obsID, wealthOut); err != nil {
				return err
			}
			_, err := tx.Exec(f.ctx, `INSERT INTO review_item(household_id,wealth_observation_id,financial_email_observation_id,review_type,status,decision) SELECT $1,$2,$3,'WEALTH_OBSERVATION_CONFIRMATION','OPEN',$4::jsonb WHERE NOT EXISTS (SELECT 1 FROM review_item WHERE financial_email_observation_id=$3 AND status IN ('OPEN','PENDING_SEND'))`, f.household, wealthOut, obsID, feDecision("WEALTH_OBSERVATION_CONFIRMATION"))
			return err
		})
	case "trx_review":
		f.inTx(func(tx pgx.Tx) error {
			var status string
			if err := tx.QueryRow(f.ctx, `SELECT status FROM financial_email_observation WHERE id=$1 FOR UPDATE`, obsID).Scan(&status); err != nil {
				return err
			}
			if status != "PENDING" {
				return nil
			}
			if _, err := tx.Exec(f.ctx, `UPDATE financial_email_observation SET status='REVIEW' WHERE id=$1`, obsID); err != nil {
				return err
			}
			if _, err := tx.Exec(f.ctx, `INSERT INTO transfer_reconciliation_case(household_id,source_event_id,financial_email_observation_id,account_id,amount_idr,transaction_at,description,proposed_purpose,candidate_transaction_ids) VALUES($1,$2,$3,$4,1000,'2026-03-02T10:00:00+07:00','Bend transfer','INTERNAL_TRANSFER','{}') ON CONFLICT(financial_email_observation_id) WHERE financial_email_observation_id IS NOT NULL DO UPDATE SET status='OPEN',updated_at=now()`, f.household, sourceID, obsID, f.account); err != nil {
				return err
			}
			_, err := tx.Exec(f.ctx, `INSERT INTO review_item(household_id,financial_email_observation_id,review_type,status,decision) SELECT $1,$2,'TRANSFER_CLASSIFICATION','PENDING_SEND',$3::jsonb WHERE NOT EXISTS (SELECT 1 FROM review_item WHERE financial_email_observation_id=$2 AND status IN ('PENDING_SEND','OPEN'))`, f.household, obsID, feDecision("TRANSFER_CLASSIFICATION"))
			return err
		})
	case "auto_apply":
		f.inTx(func(tx pgx.Tx) error {
			var status string
			if err := tx.QueryRow(f.ctx, `SELECT status FROM financial_email_observation WHERE id=$1 FOR UPDATE`, obsID).Scan(&status); err != nil {
				return err
			}
			if status != "PENDING" {
				return nil
			}
			var wealthOut string
			if err := tx.QueryRow(f.ctx, `INSERT INTO wealth_observation(household_id,resolved_wealth_account_id,institution,account_hint,observed_value_idr,observed_date,financial_email_observation_id,status) VALUES($1,$2,'','Bend wealth',1000,'2026-03-02',$3,'ACCEPTED') ON CONFLICT(financial_email_observation_id) WHERE financial_email_observation_id IS NOT NULL DO UPDATE SET updated_at=now(),status='ACCEPTED' RETURNING id`, f.household, f.wealth, obsID).Scan(&wealthOut); err != nil {
				return err
			}
			_, err := tx.Exec(f.ctx, `UPDATE financial_email_observation SET wealth_observation_id=$2,status='APPLIED' WHERE id=$1`, obsID, wealthOut)
			return err
		})
	case "worker_ignore":
		f.inTx(func(tx pgx.Tx) error {
			var status string
			if err := tx.QueryRow(f.ctx, `SELECT status FROM financial_email_observation WHERE id=$1 FOR UPDATE`, obsID).Scan(&status); err != nil {
				return err
			}
			if status != "PENDING" {
				return nil
			}
			_, err := tx.Exec(f.ctx, `UPDATE financial_email_observation SET status='IGNORED' WHERE id=$1`, obsID)
			return err
		})
	case "resolve_entities":
		f.inTx(func(tx pgx.Tx) error {
			_, err := ResolveFinancialEmailReview(f.ctx, tx, FinancialEmailCommand{HouseholdID: f.household, ObservationID: obsID, ReviewItemID: itemID, AccountID: f.account, WealthAccountID: f.wealth, ActorUserID: f.user})
			return err
		})
	case "review_ignore":
		f.inTx(func(tx pgx.Tx) error {
			_, err := ResolveFinancialEmailReview(f.ctx, tx, FinancialEmailCommand{HouseholdID: f.household, ObservationID: obsID, ReviewItemID: itemID, ActorUserID: f.user, Ignore: true})
			return err
		})
	case "wealth_apply_ui":
		if wealthID == "" {
			return
		}
		f.inTx(func(tx pgx.Tx) error {
			var accountID, value, financialObservationID string
			err := tx.QueryRow(f.ctx, `SELECT resolved_wealth_account_id::text,observed_value_idr::text,COALESCE(financial_email_observation_id::text,'') FROM wealth_observation WHERE id=$1 AND household_id=$2 AND status IN ('PENDING','ACCEPTED') FOR UPDATE`, wealthID, f.household).Scan(&accountID, &value, &financialObservationID)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			if _, err := tx.Exec(f.ctx, `UPDATE wealth_observation SET status='APPLIED',updated_at=now() WHERE id=$1`, wealthID); err != nil {
				return err
			}
			if financialObservationID != "" {
				if _, err := tx.Exec(f.ctx, `UPDATE financial_email_observation SET status='APPLIED',updated_at=now() WHERE id=$1 AND household_id=$2 AND status IN ('PENDING','REVIEW')`, financialObservationID, f.household); err != nil {
					return err
				}
			}
			_, err = tx.Exec(f.ctx, `UPDATE review_item SET status='RESOLVED',resolution_action='SNAPSHOT_CREATED',resolved_by_user_id=$2,resolved_at=now(),updated_at=now() WHERE wealth_observation_id=$1 AND status IN ('OPEN','PENDING_SEND')`, wealthID, f.user)
			return err
		})
	case "wealth_resolve":
		if wealthID == "" {
			return
		}
		f.inTx(func(tx pgx.Tx) error {
			err := ResolveWealthObservation(f.ctx, tx, WealthObservationCommand{HouseholdID: f.household, ObservationID: wealthID, WealthAccountID: f.wealth, ActorUserID: f.user})
			return err
		})
	case "wealth_dismiss":
		if wealthID == "" {
			return
		}
		f.inTx(func(tx pgx.Tx) error {
			err := DismissWealthObservation(f.ctx, tx, WealthObservationCommand{HouseholdID: f.household, ObservationID: wealthID, IgnoreFinancialEmail: true})
			return err
		})
	case "trx_apply", "trx_ignore":
		if itemID == "" {
			return
		}
		action := "CONFIRM_NEW_TRANSFER"
		if event == "trx_ignore" {
			action = "IGNORE"
		}
		f.inTx(func(tx pgx.Tx) error {
			_, err := ReconcileTransfer(f.ctx, tx, TransferReconciliationCommand{HouseholdID: f.household, ActorUserID: f.user, ReviewItemID: itemID, Action: action})
			return err
		})
	case "reopen_wealth", "reopen_financial":
		if itemID == "" {
			return
		}
		f.inTx(func(tx pgx.Tx) error {
			_, err := ReopenReview(f.ctx, tx, ReopenCommand{HouseholdID: f.household, ActorUserID: f.user, ReviewItemID: itemID})
			return err
		})
	default:
		f.t.Fatalf("unknown bend event %q", event)
	}
}

func rdbFECase(t *testing.T, f *feBendFixture, row [3]string) {
	from := strings.Fields(row[0])
	want := strings.Fields(row[2])
	state := feState{from[0], from[1], from[2]}
	if unreachableKindCoupling(row[1], state.wealth) {
		return
	}
	wantWealth := ""
	if len(want) == 3 {
		wantWealth = want[1]
	}
	obsID, wealthID, itemID, sourceID := f.build(state, row[1])
	f.apply(row[1], obsID, wealthID, itemID, sourceID)
	if got := f.observationOf(obsID); got != want[0] {
		t.Fatalf("observation status = %s, want %s", got, want[0])
	}
	if gotWealth := f.wealthOf(obsID); gotWealth != wantWealth {
		t.Fatalf("wealth observation = %s, want %s", gotWealth, wantWealth)
	}
}

func unreachableKindCoupling(event, wealth string) bool {
	switch event {
	case "reopen_wealth":
		return wealth == "NONE"
	case "reopen_financial":
		return wealth != "NONE"
	}
	return false
}

type rdbTerminalCase struct {
	name  string
	from  feState
	event string
	run   func(t *testing.T, obsID, wealthID, itemID string) error
	want  string
}

func rdbTerminalCases(f *feBendFixture) []rdbTerminalCase {
	cases := []rdbTerminalCase{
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
	return cases
}

func rdbRunTerminalCase(t *testing.T, f *feBendFixture, c rdbTerminalCase) {
	obsID, wealthID, itemID, _ := f.build(c.from, c.event)
	if err := c.run(t, obsID, wealthID, itemID); err != nil {
		t.Fatal(err)
	}
	if got := f.observationOf(obsID); got != c.want {
		t.Fatalf("observation status = %s, want %s", got, c.want)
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
