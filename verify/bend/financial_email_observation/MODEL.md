# Financial email observation model sources

Statuses: `db/migrations/00048_financial_email_sources.sql:66` (PENDING, APPLIED, REVIEW, IGNORED).
Wealth observation statuses: db/migrations/00047_wealth_observation_review.sql:3.

| Event | Transition | SQL or Go | Guard |
|---|---|---|---|
| worker_review | PENDING -> REVIEW | apps/worker/internal/financialemail/processor.go:293,346 | Go `if status != "PENDING"` on the row locked by the upsert at :291 |
| worker_wealth | PENDING -> REVIEW, W NONE->PENDING | processor.go:377-391 | same PENDING check; review_item insert at :411 |
| trx_review | PENDING -> REVIEW | processor.go:700-712 | same PENDING check |
| auto_apply | PENDING -> APPLIED, W -> ACCEPTED | processor.go:322-325 | PENDING check; the upsert forces `status='ACCEPTED'` at :322 |
| worker_ignore | PENDING -> IGNORED | processor.go:299 | PENDING check |
| resolve_entities | REVIEW -> PENDING | apps/reviewdomain/financial_email.go:51,91; :116,130 | `FOR UPDATE ... fo.status='REVIEW'` at :116 and :51; SQL guard at :91 is NOT status guarded |
| review_ignore | REVIEW -> IGNORED | financial_email.go:116-127 | `FOR UPDATE OF ri,fo` with `fo.status='REVIEW'`; the write at :124 is not status guarded |
| wealth_apply_ui | APPLIED | apps/api/internal/wealth/handler.go:819,836 | wealth_observation `FOR UPDATE status IN ('PENDING','ACCEPTED')`; the observation write at :836 is NOT status guarded |
| wealth_resolve | ACCEPTED, observation APPLIED if REVIEW/PENDING | apps/reviewdomain/wealth.go:41-58 | wealth `status='PENDING'`; observation `status IN ('PENDING','REVIEW')` at :55 |
| wealth_dismiss | DISMISSED, observation IGNORED | wealth.go:110-121 | wealth `status='PENDING'`; the observation write at :119 is NOT status guarded |
| trx_apply | APPLIED | apps/reviewdomain/transfer_reconciliation.go:24-26,106 | review_item+case `FOR UPDATE` and `trc.status='OPEN'`; the observation write at :106 is NOT status guarded |
| trx_ignore | IGNORED | transfer_reconciliation.go:115 | `ri`+`trc` locks; observation `AND status='REVIEW'` |
| reopen_wealth | W -> PENDING, APPLIED/IGNORED -> REVIEW | apps/reviewdomain/reopen.go:140-152 | wealth `status IN ('ACCEPTED','DISMISSED')`; observation `transaction_id IS NULL AND status IN ('APPLIED','IGNORED')` |
| reopen_financial | IGNORED/REVIEW -> REVIEW | reopen.go:155-176 | observation `transaction_id IS NULL AND status IN ('IGNORED','REVIEW')` |

`inv` in MODEL.bend lists the invariants the guards only imply indirectly: a terminal
observation never has a PENDING wealth observation, an APPLIED wealth observation implies
an APPLIED observation, a DISMISSED wealth observation implies an IGNORED observation, and
an observation is REVIEW only while a review item exists.
