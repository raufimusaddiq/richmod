package queue

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

const (
	modelJobType = "PROCESS_DOCUMENT"
	modelJobLane = "BACKGROUND"
	modelMaxTry  = 2
)

func modelFixturePath() string {
	return filepath.Join("..", "..", "..", "..", "verify", "bend", "job_queue", "fixture.txt")
}

func TestJobQueueMatchesTheBendModel(t *testing.T) {
	raw, err := os.ReadFile(modelFixturePath())
	if err != nil {
		t.Fatal(err)
	}
	q, pool := isolatedQueue(t)
	ctx := context.Background()
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 50 {
		t.Fatalf("only %d fixture sequences", len(lines))
	}
	for index, line := range lines {
		events, want, ok := strings.Cut(line, "|")
		if !ok {
			t.Fatalf("malformed fixture line %q", line)
		}
		t.Run(fmt.Sprintf("%02d-%s", index, events), func(t *testing.T) {
			lane := fmt.Sprintf("MODEL_%02d", index)
			id := fmt.Sprintf("40000000-0000-4000-8000-%012d", index+1)
			if _, err := pool.Exec(ctx, `DELETE FROM job WHERE id=$1`, id); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, `INSERT INTO job(id,type,lane,status,payload_json,attempts,max_attempts,run_after) VALUES($1,$2,$3,'PENDING','{}',0,$4,now())`, id, modelJobType, lane, modelMaxTry); err != nil {
				t.Fatal(err)
			}
			hookRuns := 0
			hook := func(context.Context, pgx.Tx) error {
				hookRuns++
				return nil
			}
			var current Job
			for _, event := range strings.Split(events, ",") {
				if event == "X" {
					if _, err := pool.Exec(ctx, `UPDATE job SET locked_at=now()-interval '10 minutes' WHERE id=$1 AND status='RUNNING'`, id); err != nil {
						t.Fatal(err)
					}
					continue
				}
				worker := "w" + event[1:]
				if event[0] == 'C' {
					if _, err := pool.Exec(ctx, `UPDATE job SET run_after=now() WHERE id=$1`, id); err != nil {
						t.Fatal(err)
					}
					claimed, found, err := q.Claim(ctx, worker, lane)
					if err != nil {
						t.Fatal(err)
					}
					if !found {
						continue
					}
					current = claimed
					if Exhausted(claimed) {
						expired := LeaseExpiredError{Attempts: claimed.Attempts, MaxAttempts: claimed.MaxAttempts}
						if err := q.FailWithHook(ctx, claimed, expired, hook); err != nil {
							t.Fatal(err)
						}
					}
					continue
				}
				actor := current
				actor.ID = id
				actor.Type = modelJobType
				actor.MaxAttempts = modelMaxTry
				actor.LockedBy = worker
				switch event[0] {
				case 'S':
					if err := q.Succeed(ctx, actor); err != nil {
						t.Fatal(err)
					}
				case 'F':
					if err := q.FailWithHook(ctx, actor, errors.New("model failure"), hook); err != nil {
						t.Fatal(err)
					}
				case 'D':
					if err := q.Defer(ctx, actor, errors.New("model defer")); err != nil {
						t.Fatal(err)
					}
				case 'R':
					if err := q.Release(ctx, actor); err != nil {
						t.Fatal(err)
					}
				case 'N':
					if _, err := pool.Exec(ctx, `UPDATE job SET locked_at=now() WHERE id=$1 AND status='RUNNING' AND locked_by=$2`, id, worker); err != nil {
						t.Fatal(err)
					}
				default:
					t.Fatalf("unknown fixture event %q", event)
				}
			}
			var status, owner string
			var attempts int
			var lease bool
			if err := pool.QueryRow(ctx, `SELECT status,attempts,COALESCE(locked_by,''),(locked_at IS NOT NULL AND locked_at>now()-interval '5 minutes') FROM job WHERE id=$1`, id).Scan(&status, &attempts, &owner, &lease); err != nil {
				t.Fatal(err)
			}
			ownerLabel := owner
			if ownerLabel == "" {
				ownerLabel = "-"
			}
			leaseLabel := "dead"
			if lease {
				leaseLabel = "live"
			}
			row := "open"
			if hookRuns > 0 || status == "SUCCEEDED" {
				row = "settled"
			}
			got := fmt.Sprintf("%s/%d/%s/%s/%d/%s", status, attempts, ownerLabel, leaseLabel, hookRuns, row)
			if got != want {
				t.Fatalf("model and SQL disagree after %s\nmodel: %s\nreal:  %s", events, want, got)
			}
		})
	}
}

func TestEveryJobTypeMapsToTheLaneTheDatabaseAssigns(t *testing.T) {
	_, pool := isolatedQueue(t)
	ctx := context.Background()
	var present bool
	if err := pool.QueryRow(ctx, `SELECT to_regprocedure('public.enforce_job_lane()') IS NOT NULL`).Scan(&present); err != nil {
		t.Fatal(err)
	}
	if !present {
		t.Skip("enforce_job_lane is not installed")
	}
	if _, err := pool.Exec(ctx, `CREATE TRIGGER job_model_lane BEFORE INSERT OR UPDATE OF type,lane ON job FOR EACH ROW EXECUTE FUNCTION public.enforce_job_lane()`); err != nil {
		t.Fatal(err)
	}
	for _, jobType := range []string{
		"PROCESS_TELEGRAM_TEXT", "PROCESS_TELEGRAM_CARD_ANSWER", "PROCESS_TELEGRAM_CALLBACK",
		"SEND_TELEGRAM_MESSAGE", "EDIT_TELEGRAM_MESSAGE", "RETIRE_TELEGRAM_REVIEW_CARD", "EXPIRE_UBAH_BUTTON",
		"COMPLETE_BANK_REVIEW", "FETCH_TELEGRAM_IMAGE", "GENERATE_CYCLE_RESIDUAL_REVIEW", "PROJECT_TELEGRAM_REVIEW",
		"PROCESS_DOCUMENT", "PROCESS_PAYSLIP", "PROCESS_RECEIPT", "PROCESS_TRANSACTION_SCREENSHOT",
		"GENERATE_INSIGHT", "PROCESS_BANK_EMAIL", "PROCESS_FINANCIAL_EMAIL", "PROCESS_FINANCIAL_EMAIL_PREVIEW",
	} {
		var lane string
		if err := pool.QueryRow(ctx, `INSERT INTO job(type,payload_json,status) VALUES($1,'{}','PENDING') RETURNING lane`, jobType).Scan(&lane); err != nil {
			t.Fatal(err)
		}
		if want := classifyLane(jobType); lane != want {
			t.Errorf("%s lane = %s, go classifies it as %s", jobType, lane, want)
		}
	}
}

func TestReclaimPastMaxAttemptsRunsTheFinalFailureHookOnce(t *testing.T) {
	q, pool := isolatedQueue(t)
	ctx := context.Background()
	id := "50000000-0000-4000-8000-000000000001"
	if _, err := pool.Exec(ctx, `INSERT INTO job(id,type,lane,status,payload_json,attempts,max_attempts,locked_at,locked_by) VALUES($1,$2,$3,'RUNNING','{}',$4,$4,now()-interval '10 minutes','dead')`, id, modelJobType, modelJobLane, modelMaxTry); err != nil {
		t.Fatal(err)
	}
	job, found, err := q.Claim(ctx, "w2", modelJobLane)
	if err != nil || !found {
		t.Fatalf("claim = %v %v", found, err)
	}
	if !Exhausted(job) {
		t.Fatalf("attempts=%d max=%d should be exhausted", job.Attempts, job.MaxAttempts)
	}
	hooks := 0
	hook := func(context.Context, pgx.Tx) error {
		hooks++
		return nil
	}
	if err := q.FailWithHook(ctx, job, LeaseExpiredError{Attempts: job.Attempts, MaxAttempts: job.MaxAttempts}, hook); err != nil {
		t.Fatal(err)
	}
	if hooks != 1 {
		t.Fatalf("final failure hook ran %d times, want exactly 1", hooks)
	}
	if err := q.FailWithHook(ctx, job, errors.New("stale failure"), hook); err != nil {
		t.Fatal(err)
	}
	if hooks != 1 {
		t.Fatalf("a stale settle ran the final failure hook again (%d)", hooks)
	}
	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM job WHERE id=$1`, id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "FAILED" {
		t.Fatalf("status = %s, want FAILED", status)
	}
}
