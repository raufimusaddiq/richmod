# Integration action model sources

Statuses: `db/migrations/00043_integration_action_inbox.sql:7` allows OPEN, RESOLVED,
DISMISSED, EXPIRED; the unique dedupe index is at :22.

| Event | Transition | SQL or Go | Guard |
|---|---|---|---|
| sweep | none -> OPEN | apps/reviewdomain/failed_source.go:57-68, 86-99 | insert `ON CONFLICT (household_id,integration_type,action_type,dedupe_key) DO NOTHING`; the sweep selects `processing_status IN ('RECEIVED','PROCESSING','FAILED')`, no existing action, no live job, and `FAILED` or a `FAILED` job |
| user_resolve | OPEN -> RESOLVED, source -> IGNORED | apps/api/internal/integrationaction/handler.go:83-105 | `WHERE id=$1 AND household_id=$2 AND status='OPEN'`; `IgnoreFailedSource` guards `processing_status IN ('RECEIVED','PROCESSING','FAILED')` at failed_source.go:76 |
| auto_resolve | OPEN -> RESOLVED | handler.go:131-133 | `WHERE ... AND status='OPEN'` |
| source_refail | IGNORED -> FAILED | not a production statement | over-approximation: any later write that moves the source away from IGNORED |

No code writes DISMISSED or EXPIRED, and `expires_at` is never set on insert and never
filtered on read (handler.go:40 selects `status='OPEN'` only), so expiry is not a
read-time filter. The models therefore prove `no_event_expires_an_action` and
`no_event_dismisses_an_action`.
