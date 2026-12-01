package financialemail

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestWorkerNeverRewritesATerminalObservation(t *testing.T) {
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
	p := NewProcessor(pool, nil)
	stamp := time.Now().UnixNano()
	var household, source, observation string
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("worker-terminal-%d", stamp)).Scan(&household))
	must(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'FINANCIAL_EMAIL',$2,now(),decode(md5($2),'hex'),'RECEIVED') RETURNING id`, household, fmt.Sprintf("worker-terminal-%d", stamp)).Scan(&source))
	must(pool.QueryRow(ctx, `INSERT INTO financial_email_observation(household_id,source_event_id,ordinal,kind,facts_json,status) VALUES($1,$2,0,'CASH_MOVEMENT','{}','APPLIED') RETURNING id`, household, source).Scan(&observation))

	cases := map[string]func(pgx.Tx) error{
		"review": func(tx pgx.Tx) error {
			return p.review(ctx, tx, household, source, observation)
		},
		"conflicting review": func(tx pgx.Tx) error {
			return p.conflictingReferenceReview(ctx, tx, household, source, observation)
		},
		"resolution review": func(tx pgx.Tx) error {
			return p.resolutionReview(ctx, tx, household, source, observation, "", "", nil, "")
		},
		"reconciliation review": func(tx pgx.Tx) error {
			return p.reconcileReview(ctx, tx, household, source, observation, "", "", time.Now(), "", "", nil)
		},
	}

	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if err := run(tx); err != nil {
				_ = tx.Rollback(ctx)
				t.Fatal(err)
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			var status string
			must(pool.QueryRow(ctx, `SELECT status FROM financial_email_observation WHERE id=$1`, observation).Scan(&status))
			if status != "APPLIED" {
				t.Fatalf("observation status = %s, want APPLIED", status)
			}
		})
	}
}
