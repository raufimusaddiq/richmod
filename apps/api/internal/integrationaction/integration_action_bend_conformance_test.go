package integrationaction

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
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
)

type iaBendFixture struct {
	t         *testing.T
	ctx       context.Context
	pool      *pgxpool.Pool
	household string
	user      string
}

func newIABendFixture(t *testing.T) *iaBendFixture {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	f := &iaBendFixture{t: t, ctx: ctx, pool: pool}
	stamp := time.Now().UnixNano()
	f.must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("bend ia %d", stamp)).Scan(&f.household))
	f.must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("bend-ia-%d@example.test", stamp)).Scan(&f.user))
	return f
}

func (f *iaBendFixture) use(t *testing.T) { f.t = t }

func (f *iaBendFixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *iaBendFixture) inTx(run func(pgx.Tx) error) {
	f.t.Helper()
	tx, err := f.pool.Begin(f.ctx)
	f.must(err)
	if err := run(tx); err != nil {
		_ = tx.Rollback(f.ctx)
		return
	}
	f.must(tx.Commit(f.ctx))
}

func iaFixtureRows(t *testing.T) [][3]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "verify", "bend", "integration_action", "fixture.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var rows [][3]string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) != 3 {
			t.Fatalf("fixture row %q", line)
		}
		rows = append(rows, [3]string{parts[0], parts[1], parts[2]})
	}
	return rows
}

func (f *iaBendFixture) source(status string) string {
	f.t.Helper()
	var id string
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,'2026-03-01T00:00:00+07:00',decode(md5($2),'hex'),$3) RETURNING id`, f.household, fmt.Sprint(time.Now().UnixNano()), status).Scan(&id))
	_, err := f.pool.Exec(f.ctx, `INSERT INTO job(type,payload_json,max_attempts,status) VALUES('PROCESS_TELEGRAM_TEXT',jsonb_build_object('source_event_id',$1::uuid),3,'FAILED')`, id)
	f.must(err)
	return id
}

func (f *iaBendFixture) action(sourceID, status string) {
	f.t.Helper()
	if status == "NONE" {
		return
	}
	_, err := f.pool.Exec(f.ctx, `INSERT INTO integration_action(household_id,integration_type,action_type,status,title,description,dedupe_key,metadata_json) VALUES($1,$2,$3,$4,'Bend action','Bend description',$5,jsonb_build_object('source_event_id',$5::text))`, f.household, reviewdomain.FailedSourceIntegrationType, reviewdomain.FailedSourceActionType, status, sourceID)
	f.must(err)
}

func (f *iaBendFixture) actionStatus(sourceID string) string {
	f.t.Helper()
	var status string
	err := f.pool.QueryRow(f.ctx, `SELECT status FROM integration_action WHERE household_id=$1 AND integration_type=$2 AND action_type=$3 AND dedupe_key=$4`, f.household, reviewdomain.FailedSourceIntegrationType, reviewdomain.FailedSourceActionType, sourceID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "NONE"
	}
	f.must(err)
	return status
}

func (f *iaBendFixture) sourceStatus(sourceID string) string {
	f.t.Helper()
	var status string
	f.must(f.pool.QueryRow(f.ctx, `SELECT processing_status FROM source_event WHERE id=$1`, sourceID).Scan(&status))
	return status
}

func (f *iaBendFixture) apply(event, sourceID string) {
	f.t.Helper()
	switch event {
	case "sweep":
		_, err := reviewdomain.SweepFailedSources(f.ctx, f.pool, 1000)
		f.must(err)
		_, err = f.pool.Exec(f.ctx, `DELETE FROM job WHERE payload_json->>'source_event_id'=$1::text`, sourceID)
		f.must(err)
	case "user_resolve":
		f.inTx(func(tx pgx.Tx) error {
			var title, actionType, sourceEventID string
			err := tx.QueryRow(f.ctx, `UPDATE integration_action SET status='RESOLVED',resolved_at=now(),resolved_by_user_id=$3,updated_at=now() WHERE household_id=$1 AND integration_type=$2 AND dedupe_key=$4 AND action_type=$5 AND status='OPEN' RETURNING title,action_type,COALESCE(metadata_json->>'source_event_id','')`, f.household, reviewdomain.FailedSourceIntegrationType, f.user, sourceID, reviewdomain.FailedSourceActionType).Scan(&title, &actionType, &sourceEventID)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			if actionType == reviewdomain.FailedSourceActionType {
				if _, err := reviewdomain.IgnoreFailedSource(f.ctx, tx, f.household, sourceEventID); err != nil {
					return err
				}
			}
			return nil
		})
	case "auto_resolve":
		f.inTx(func(tx pgx.Tx) error {
			_, err := AutoResolve(f.ctx, tx, f.household, reviewdomain.FailedSourceIntegrationType, reviewdomain.FailedSourceActionType, "bend")
			return err
		})
	case "source_refail":
		_, err := f.pool.Exec(f.ctx, `UPDATE source_event SET processing_status='FAILED' WHERE id=$1 AND household_id=$2 AND processing_status='IGNORED'`, sourceID, f.household)
		f.must(err)
	default:
		f.t.Fatalf("unknown bend event %q", event)
	}
}

func TestIntegrationActionTransitionsMatchBendFixture(t *testing.T) {
	f := newIABendFixture(t)
	for _, row := range iaFixtureRows(t) {
		from := strings.Fields(row[0])
		want := strings.Fields(row[2])
		t.Run(strings.NewReplacer(" ", "_", "|", "_").Replace(row[0]+"|"+row[1]), func(t *testing.T) {
			f.use(t)
			sourceID := f.source(from[1])
			f.action(sourceID, from[0])
			f.apply(row[1], sourceID)
			if got := f.actionStatus(sourceID); got != want[0] {
				t.Fatalf("action status = %s, want %s", got, want[0])
			}
			if got := f.sourceStatus(sourceID); got != want[1] {
				t.Fatalf("source status = %s, want %s", got, want[1])
			}
		})
	}
}
