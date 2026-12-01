package wealth

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestApplyObservationNeverRewritesATerminalObservation(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	stamp := time.Now().UnixNano()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	var household, user, wealth string
	must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("wealth-terminal-%d", stamp)).Scan(&household))
	must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("wealth-terminal-%d@example.test", stamp)).Scan(&user))
	must(pool.QueryRow(ctx, `INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Bend cash','ASSET','CASH','TRANSACTIONAL') RETURNING id`, household).Scan(&wealth))

	setup := func(t *testing.T, wealthStatus, observationStatus string) (string, string) {
		var source, observation, wealthObservation string
		next := time.Now().UnixNano()
		must(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'FINANCIAL_EMAIL',$2,now(),decode(md5($2),'hex'),'RECEIVED') RETURNING id`, household, fmt.Sprintf("wealth-terminal-%d", next)).Scan(&source))
		must(pool.QueryRow(ctx, `INSERT INTO financial_email_observation(household_id,source_event_id,ordinal,kind,facts_json,status) VALUES($1,$2,0,'WEALTH_VALUE','{}',$3) RETURNING id`, household, source, observationStatus).Scan(&observation))
		must(pool.QueryRow(ctx, `INSERT INTO wealth_observation(household_id,resolved_wealth_account_id,institution,account_hint,observed_value_idr,observed_date,financial_email_observation_id,status) VALUES($1,$2,'Bend','Bend cash',1000,'2026-03-02',$3,$4) RETURNING id`, household, wealth, observation, wealthStatus).Scan(&wealthObservation))
		return observation, wealthObservation
	}

	observationOf := func(id string) string {
		var status string
		must(pool.QueryRow(ctx, `SELECT status FROM financial_email_observation WHERE id=$1`, id).Scan(&status))
		return status
	}

	t.Run("terminal wealth observation is not applied again", func(t *testing.T) {
		observation, wealthObservation := setup(t, "APPLIED", "APPLIED")
		tx, err := pool.Begin(ctx)
		must(err)
		applied := applyObservation(httptest.NewRequest(http.MethodPost, "/", nil), tx, household, user, wealthObservation, []itemInput{{WealthAccountID: wealth, ValueIDR: "1000"}})
		must(tx.Rollback(ctx))
		if applied {
			t.Fatal("applyObservation rewrote a terminal wealth observation")
		}
		if got := observationOf(observation); got != "APPLIED" {
			t.Fatalf("observation status = %s, want APPLIED", got)
		}
	})

	t.Run("terminal financial observation is not applied again", func(t *testing.T) {
		observation, wealthObservation := setup(t, "PENDING", "IGNORED")
		tx, err := pool.Begin(ctx)
		must(err)
		if !applyObservation(httptest.NewRequest(http.MethodPost, "/", nil), tx, household, user, wealthObservation, []itemInput{{WealthAccountID: wealth, ValueIDR: "1000"}}) {
			t.Fatal("applyObservation refused a live wealth observation")
		}
		must(tx.Commit(ctx))
		if got := observationOf(observation); got != "IGNORED" {
			t.Fatalf("observation status = %s, want IGNORED", got)
		}
	})
}
