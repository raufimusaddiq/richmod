package insight

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type bendInsightFixture struct {
	t               *testing.T
	ctx             context.Context
	pool            *pgxpool.Pool
	processor       *Processor
	household, user string
}

func newBendInsightFixture(t *testing.T) *bendInsightFixture {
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
	f := &bendInsightFixture{t: t, ctx: ctx, pool: pool, processor: NewProcessor(pool, nil)}
	stamp := time.Now().UnixNano()
	f.must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("bend insight %d", stamp)).Scan(&f.household))
	f.must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("bend-insight-%d@example.test", stamp)).Scan(&f.user))
	return f
}

func (f *bendInsightFixture) use(t *testing.T) { f.t = t }

func (f *bendInsightFixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *bendInsightFixture) insight(status string, old bool) string {
	f.t.Helper()
	var id string
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO insight(household_id,period,status,input_metrics_json,prompt_version,data_completeness,requested_by_user_id,created_at,completed_at) VALUES($1,'2026-03-01',$2,'{}',$3,1,$4,now()-make_interval(mins=>$5),CASE WHEN $2='SUCCEEDED' THEN now() END) RETURNING id`, f.household, status, promptVersion, f.user, map[bool]int{true: 20, false: 0}[old]).Scan(&id))
	return id
}

func (f *bendInsightFixture) job(insightID, status string) string {
	f.t.Helper()
	var id string
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO job(type,payload_json,max_attempts,status,locked_by) VALUES('GENERATE_INSIGHT',jsonb_build_object('insight_id',$1::uuid),3,$2,CASE WHEN $2='RUNNING' THEN 'bend' END) RETURNING id`, insightID, status).Scan(&id))
	return id
}

func (f *bendInsightFixture) drop(insightID, jobID string) {
	f.t.Helper()
	if jobID != "" {
		_, err := f.pool.Exec(f.ctx, `DELETE FROM job WHERE id=$1`, jobID)
		f.must(err)
	}
	_, err := f.pool.Exec(f.ctx, `DELETE FROM insight WHERE id=$1`, insightID)
	f.must(err)
}

func (f *bendInsightFixture) insightStatus(id string) string {
	f.t.Helper()
	var status string
	f.must(f.pool.QueryRow(f.ctx, `SELECT status FROM insight WHERE id=$1`, id).Scan(&status))
	return status
}

func (f *bendInsightFixture) jobStatus(id string) string {
	f.t.Helper()
	var status string
	f.must(f.pool.QueryRow(f.ctx, `SELECT status FROM job WHERE id=$1`, id).Scan(&status))
	return status
}

func insightFixtureRows(t *testing.T) [][3]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "verify", "bend", "insight", "fixture.txt"))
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

func (f *bendInsightFixture) apply(event, insightID, jobID string) {
	f.t.Helper()
	switch event {
	case "complete":
		f.must(f.processor.complete(f.ctx, insightID, f.household, "Bend rendered commentary", gateway.Metadata{}, nil))
	case "fail":
		f.must(f.processor.fail(f.ctx, insightID, f.household, "bend_reason"))
	case "claim":
		if jobID != "" {
			_, err := f.pool.Exec(f.ctx, `UPDATE job SET status='RUNNING',attempts=attempts+1,locked_at=now(),locked_by='bend',started_at=now(),finished_at=NULL,updated_at=now() WHERE id=$1 AND status='PENDING'`, jobID)
			f.must(err)
		}
	case "defer", "retry":
		if jobID != "" {
			_, err := f.pool.Exec(f.ctx, `UPDATE job SET status='PENDING',attempts=GREATEST(attempts-1,0),deferrals=deferrals+1,run_after=now()+interval '1 second',locked_at=NULL,locked_by=NULL,updated_at=now() WHERE id=$1 AND status='RUNNING' AND locked_by='bend'`, jobID)
			f.must(err)
		}
	case "job_succeed":
		if jobID != "" {
			_, err := f.pool.Exec(f.ctx, `UPDATE job SET status='SUCCEEDED',locked_at=NULL,locked_by=NULL,last_error=NULL,finished_at=now(),updated_at=now() WHERE id=$1 AND status='RUNNING' AND locked_by='bend'`, jobID)
			f.must(err)
		}
	case "final_fail":
		if jobID != "" {
			tx, err := f.pool.Begin(f.ctx)
			f.must(err)
			tag, err := tx.Exec(f.ctx, `UPDATE job SET status='FAILED',run_after=now(),locked_at=NULL,locked_by=NULL,last_error='bend',finished_at=now(),updated_at=now() WHERE id=$1 AND status='RUNNING' AND locked_by='bend'`, jobID)
			if err == nil && tag.RowsAffected() == 1 {
				err = f.processor.TerminalFailureTx(f.ctx, tx, insightID)
			}
			if err != nil {
				_ = tx.Rollback(f.ctx)
				f.must(err)
			}
			f.must(tx.Commit(f.ctx))
		}
	case "sweep":
		_, err := SweepOrphanedPending(f.ctx, f.pool)
		f.must(err)
	case "older":
		_, err := f.pool.Exec(f.ctx, `UPDATE insight SET created_at=now()-interval '20 minutes' WHERE id=$1`, insightID)
		f.must(err)
	default:
		f.t.Fatalf("unknown bend event %q", event)
	}
}

func TestInsightTransitionsMatchBendFixture(t *testing.T) {
	f := newBendInsightFixture(t)
	for _, row := range insightFixtureRows(t) {
		from, event, want := strings.Fields(row[0]), row[1], row[2]
		t.Run(strings.ReplaceAll(row[0]+" "+event, " ", "_"), func(t *testing.T) {
			f.use(t)
			id := f.insight(from[0], from[2] == "OLD")
			jobID := ""
			if from[1] != "NONE" {
				jobID = f.job(id, from[1])
			}
			defer f.drop(id, jobID)
			f.apply(event, id, jobID)
			got := []string{f.insightStatus(id)}
			if jobID != "" {
				got = append(got, f.jobStatus(jobID))
			}
			assertInsightRow(t, row[0], event, want, got)
		})
	}
}

func assertInsightRow(t *testing.T, from, event, want string, got []string) {
	t.Helper()
	fields := strings.Fields(want)
	if got[0] != fields[0] {
		t.Fatalf("from %q event %q: insight status = %s, want %s", from, event, got[0], fields[0])
	}
	if len(fields) == 3 && len(got) == 2 && got[1] != fields[1] {
		t.Fatalf("from %q event %q: job status = %s, want %s", from, event, got[1], fields[1])
	}
}

func TestOrphanedInsightSweepMatchesBendModel(t *testing.T) {
	f := newBendInsightFixture(t)
	type probe struct {
		name, status, job, want string
		old                     bool
	}
	for _, p := range []probe{
		{"old orphan", "PENDING", "", "FAILED", true},
		{"fresh orphan", "PENDING", "", "PENDING", false},
		{"old running", "PENDING", "RUNNING", "PENDING", true},
		{"old queued", "PENDING", "PENDING", "PENDING", true},
		{"old succeeded job", "PENDING", "SUCCEEDED", "FAILED", true},
		{"old failed job", "PENDING", "FAILED", "FAILED", true},
		{"old succeeded insight", "SUCCEEDED", "", "SUCCEEDED", true},
		{"old failed insight", "FAILED", "", "FAILED", true},
	} {
		t.Run(p.name, func(t *testing.T) {
			f.use(t)
			id := f.insight(p.status, p.old)
			jobID := ""
			if p.job != "" {
				jobID = f.job(id, p.job)
			}
			defer f.drop(id, jobID)
			before := int64(0)
			f.must(f.pool.QueryRow(f.ctx, `SELECT count(*) FROM audit_log WHERE action='FAIL_INSIGHT' AND entity_type='insight' AND entity_id=$1`, id).Scan(&before))
			_, err := SweepOrphanedPending(f.ctx, f.pool)
			f.must(err)
			if got := f.insightStatus(id); got != p.want {
				t.Fatalf("insight status = %s, want %s", got, p.want)
			}
			var after int64
			f.must(f.pool.QueryRow(f.ctx, `SELECT count(*) FROM audit_log WHERE action='FAIL_INSIGHT' AND entity_type='insight' AND entity_id=$1`, id).Scan(&after))
			if p.want == "FAILED" && p.status == "PENDING" && after != before+1 {
				t.Fatalf("sweep wrote %d audit rows, want 1", after-before)
			}
			if p.status != "PENDING" && after != before {
				t.Fatalf("sweep audited a terminal insight")
			}
		})
	}
}
