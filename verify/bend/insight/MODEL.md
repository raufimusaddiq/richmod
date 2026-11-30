# Insight model sources

| Transition | SQL or Go | Guard |
|---|---|---|
| create PENDING | apps/api/internal/insight/handler.go:155-160 | row insert, job in same transaction |
| worker reads state | apps/worker/internal/insight/processor.go:113-120 | returns nil when `status != 'PENDING'` |
| complete | processor.go:257 | `WHERE id=$1 AND household_id=$6 AND status='PENDING'` |
| fail | processor.go:276 | `WHERE id=$1 AND household_id=$2 AND status='PENDING'` |
| terminal job failure | processor.go:293 | `WHERE id=$1 AND status='PENDING'` |
| orphan sweep | processor.go:296-305 | `status='PENDING' AND created_at<now()-interval '15 minutes' AND NOT EXISTS (job PENDING/RUNNING for insight_id)` |
| job claim | apps/worker/internal/queue/queue.go:58-66 | `status='PENDING'` |
| job retry / defer / release | queue.go:249, 165, 325 | retry and defer and release all leave `status='PENDING'` |
| final job failure marks FAILED | apps/worker/cmd/worker/main.go:418-423 | `Final(job, err)` then `TerminalFailureTx` |
| schema | db/migrations/00011_insights.sql:8-17 | status enum, `(status='SUCCEEDED') = (completed_at IS NOT NULL)` |

`complete` and `fail` are Go-only guards on row status; the sweep guard is SQL. The
sweep's time bound is `created_at` + 15 minutes, independent of the job lease.
