# State machines

Every status column in Richmod is a state machine. This page lists them, the
legal moves, and **where each rule is enforced**, so the next writer does not
have to reverse-engineer it from scattered `UPDATE ... SET status=` statements.
Rule of thumb: a transition that must never happen is enforced in the database;
a transition that depends on business context is guarded by a `WHERE status IN
(...)` in the one function that owns it, and its row count is checked.

Every machine listed here has a Bend model under `verify/bend/`, and that model is the checked statement of its rules, so this page and the model change together (ADR-133).

Last audited: 2026-11 (see ADR-049 amendment, migrations 00097, 00098, 00100 and 00118; the `transaction.status` and `review_request_recipient.delivery_status` rows are model-checked in Bend, ADR-133).

## Enforced in the database

| Machine | Legal moves | Enforced by |
|---|---|---|
| `transaction.status` | NEEDS_REVIEW → CONFIRMED / VOIDED; CONFIRMED → VOIDED / NEEDS_REVIEW; VOIDED → NEEDS_REVIEW; anything else raises. Any → VOIDED is refused while the row is the target of an `ACTIVE` `reconciliation_merge` unless it is itself the source of an `ACTIVE` merge (`transaction_active_merge_target`). VOIDED → NEEDS_REVIEW is accepted only when, in the same database transaction, a `reconciliation_merge` with this row as source was set `REVERSED` (`reversed_at = now()`) and no `ACTIVE` merge has it as source (`transaction_revive_requires_merge_reversal`). The reversal and the revival must run in one database transaction, and the reversal must stamp `reversed_at = now()`. A writer that reverses in an earlier transaction or stamps `clock_timestamp()` is refused; today the only writer is the Unmerge handler. CONFIRMED → NEEDS_REVIEW is refused while a `CONFIRMED` `salary_event` points at the row (`transaction_confirmed_salary_event`) | trigger `transaction_status_transition` (00097, merge-target guard 00100, dead `PENDING` branch dropped 00102, revive and salary guards 00118); `transaction_status_check`; timestamp CHECKs |
| `reconciliation_merge` | on insert, re-activation or repoint to `ACTIVE`: the source has no `salary_event` of any status (`reconciliation_merge_source_without_salary`). This is a permanent block: a transaction that ever had a salary event, even a voided one, can never be merged as a source, because reversing such a merge would revive a row whose voided salary event no longer follows it. Further, the target is not `VOIDED` (`reconciliation_merge_target_not_voided`), and following `ACTIVE` merges from the target never reaches the source (`reconciliation_merge_acyclic`). At commit, the source of every `ACTIVE` merge is `VOIDED` (`reconciliation_merge_source_voided`, deferred), and a merge moved `ACTIVE` → `REVERSED` must leave its source out of `VOIDED` unless another `ACTIVE` merge has it as source (`reconciliation_merge_reversal_revives_source`, deferred) | trigger `reconciliation_merge_target`, constraint triggers `reconciliation_merge_source_voided` and `reconciliation_merge_reversal_revives_source` (00118) |
| `salary_event.status` | follows its transaction (VOIDED ⇄ CONFIRMED); on insert and on any change of `status` or `transaction_id`, a `CONFIRMED` event needs a `CONFIRMED` transaction (`salary_event_confirmed_transaction`), and no event may point at the source of an `ACTIVE` merge (`salary_event_not_on_merge_source`). Confirming the event again after a void advances `revision` (status trigger `transaction_salary_event_status`, `RecordSalaryEvent`'s VOIDED-only repoint) | triggers `transaction_salary_event_status` (00097, revision bump 00120), `salary_event_confirmed_transaction` (00118) |
| `review_item` → `review_request` → `review_conversation` | item RESOLVED closes its request; request RESOLVED/CANCELLED resolves its conversations (not EXPIRED); a transaction leaving `CONFIRMED` (`VOIDED` or `NEEDS_REVIEW`) resolves its `AWAITING_MERCHANT_DECISION` conversations | triggers `review_item_close_request`, `review_request_close_conversation` (00098), `transaction_void_resolve_merchant_conversation` (00119) |
| `review_request` card delivery | see `review_request_recipient` below | triggers/functions of 00079 and 00094 |
| `review_item.decision` | an item may never be (re)opened without a valid decision | trigger `review_item_require_decision` (00078) |
| `job.lane` | assigned from the type: INTERACTIVE / DETERMINISTIC / DEFAULT / BACKGROUND | trigger `enforce_job_lane` (00107) |

## Enforced in Go (single owner)

| Machine | States | Owner | Notes |
|---|---|---|---|
| `job.status` | PENDING → RUNNING → SUCCEEDED / FAILED; RUNNING → PENDING (retry, defer) | `apps/worker/internal/queue` | A lease has an owner: `Succeed`, `Defer` and the failure write require `locked_by`; running jobs renew the lease; a reclaim past `max_attempts` fails the job. Every job type that settles a row has a final-failure step (`terminalStep`, ADR-049 amendment). The lease and final-failure rules are model-checked in `verify/bend/job_queue` (ADR-133): a stale lease holder settles nothing, a reclaim past `max_attempts` fails the job and runs the final-failure step exactly once, and terminal states are absorbing; if the final-failure step itself errors the job still fails without it, as ADR-049 accepts. |
| `source_event.processing_status` | RECEIVED → PROCESSING → PROCESSED / NEEDS_REVIEW / IGNORED / FAILED | `reviewdomain.RefreshSourceLifecycle` derives it after every review transition; processors write the first outcome | `RefreshSourceLifecycle` keeps a FAILED source FAILED unless it gained accepted evidence. FAILED is set only when no fact exists at that moment (`apps/worker/internal/document/terminal.go:33-50`: no evidence, proposal, open review or other settled document; `apps/worker/internal/document/processor.go:448-456` refuses to overwrite a settled source). A later proposal, evidence link, observation or review cannot revive it: rejected facts or a pending review leave it FAILED. Only accepted evidence (CONFIRMED transaction evidence, ACCEPTED/MERGED proposal, APPLIED observation) or an explicit user ignore (`reviewdomain.IgnoreFailedSource`, `apps/api/internal/integrationaction/handler.go:97`, and document-review IGNORE, `apps/reviewdomain/document.go:44-48`) may move it. FAILED sources surface as Tindakan items (ADR-049). The Bend model in `verify/bend/source_lifecycle` proves this over every source, document and fact combination and over every modelled event. |
| `document.status` | RECEIVED → CLASSIFIED → EXTRACTED / NEEDS_REVIEW / FAILED | document processors; settled by `RefreshSourceLifecycle` | A downstream job (payslip, receipt, screenshot) that exhausts its attempts fails the document and, when nothing else came of the source, the source; the failure also settles every album page source and ignores historical `RESOLVED` review items. An `OTHER_FINANCIAL_DOCUMENT` is retained as evidence, settles `EXTRACTED`/`PROCESSED` with no review, and queues one Telegram notice that it was not recorded; a `NON_FINANCIAL_OR_UNSUPPORTED` image stays `CLASSIFIED` with an `IGNORED` source. An accepted `WEALTH_OBSERVATION` settles `EXTRACTED`. `EXTRACTED` means the extraction is readable in the document browser, not that a transaction was posted: an `IGNORED` source may keep an `EXTRACTED` document (dismissed wealth observation, document-review IGNORE) or a `CLASSIFIED` one (non-financial, payslip IGNORE), but an `IGNORED` source never has a `NEEDS_REVIEW` document. A Telegram album holds at most 10 pages and 32 MiB; an extra page is `IGNORED` and audited as `REJECT_ALBUM_PAGE_LIMIT` without a page row or a transaction. The Bend model proves the page-limit rule and the ignored-source/document rule. |
| `review_conversation.state` (Telegram step engine) | payslip: `AWAITING_DETAIL` (salary choice) → `AWAITING_DATE` (pay date) → `RESOLVED`; unreadable bank email: `AWAITING_AMOUNT` → `AWAITING_DATE` (time) → optional `AWAITING_BANK_ACCOUNT` → queued (`context_json.bank_pending.queued`), resolved later by the `COMPLETE_BANK_REVIEW` job; screenshot row without an amount: `AWAITING_AMOUNT` → (income only) `AWAITING_CONFIRMATION` → `RESOLVED`; transaction date, facts and purpose reviews: `AWAITING_DATE` / `AWAITING_PURPOSE` → merchant → category → `RESOLVED`; cycle residual: `AWAITING_DETAIL` → `AWAITING_CYCLE_ACCOUNT` ⇄ `AWAITING_CYCLE_AMOUNT`, back to `AWAITING_DETAIL` on Kembali or Batal | `apps/worker/internal/telegram/interaction_*.go`; every finish goes through `ResolvePayslipProposal`, `SetPayslipPolicy`, `ApplyCycleResidual`, `MarkCycleTransactionMissing`, `ResolveMissingAmountProposal`, `ApplyTransactionReviewFacts`/`ConfirmTransactionReview` or, for a bank email, the existing `COMPLETE_BANK_REVIEW` job | The step is derived from the review decision; the state only records which question the card asked. A cycle split keeps its pending allocations in `context_json.cycle_split`, resolves the review item first and writes `cycle_residual_allocation` only after that resolve, so a retried allocation reports the card as already settled instead of inserting again. Duplicate, financial-email, wealth-balance, document, receipt-mismatch and manual-correction cards (ADR-129 Stage E2) keep `AWAITING_DETAIL` for their question (`AWAITING_CONFIRMATION` for a recognised wealth account, `AWAITING_CATEGORY` for the category step of an evidence-link dispute, a receipt or a correction): a duplicate merges through `MergeDuplicateReview` or records as new through `ApplyTransactionReviewFacts` (DISTINCT) and `ConfirmTransactionReview`; an email card asks the funding then the wealth account through `ResolveFinancialEmailReview`; a balance goes through `ResolveWealthObservation`; a document's "Proses ulang" resolves the review with `REPROCESS_DOCUMENT`, queues `PROCESS_DOCUMENT` and marks `context_json.reprocess`, and the finished job continues the same message (`ContinueDocumentCard`, or a new review taking over its message ids). |
| `transaction_proposal.proposal_status` | PENDING / NEEDS_REVIEW → ACCEPTED / REJECTED / MERGED; REJECTED → NEEDS_REVIEW (reopen); MERGED → NEEDS_REVIEW (unmerge) | moves in lockstep with the guarded transaction update that caused it | A status write that reaches proposals through a transaction's active evidence rows only touches proposals still in PENDING / NEEDS_REVIEW, so confirming or rejecting a transaction never rewrites a MERGED proposal carried on a copied evidence row; unmerge reverses the merge and reopens only the MERGED proposals of the active evidence link. The reconciliation Bend model proves both rules. |
| `financial_email_observation.status` | PENDING → APPLIED / REVIEW / IGNORED | `reviewdomain` resolvers, each behind a locked review item | |
| `financial_email_preview.status` | PENDING → PROCESSING → SUCCEEDED / FAILED | financialemail processor | stays PROCESSING while the job retries; the job's final failure marks it FAILED. |
| `insight.status` | PENDING → SUCCEEDED / FAILED | insight processor | the job's final failure marks it FAILED; the worker sweep fails a PENDING row older than 15 minutes that no live job references. |
| `dashboard_account_invite` / `telegram_link_invite` | PENDING → CONSUMED / REVOKED / EXPIRED | `auth`, `household`, `telegram` intake, all under `FOR UPDATE` | An invite for a deactivated user is refused, not consumed. Linking Telegram holds the member row (`FOR SHARE`) so a concurrent removal cannot miss the new identity. |
| `telegram_pending_card_choice.status` | PENDING → RESOLVED | worker `processCardChoiceCallback` | the tap claims the choice and applies its answer in one transaction (the claim `UPDATE` locks the row), so a crash or failed apply rolls the claim back, the choice stays `PENDING`, and a second tap waits on the lock and finds it `RESOLVED`; expiry stays a read-time `expires_at` filter, and nothing sweeps an untouched pending row to `EXPIRED`. |
| `telegram_pending_action`, `telegram_pending_batch` | PENDING → CONFIRMED / CANCELLED | worker, behind `FOR UPDATE ... status='PENDING' AND expires_at>now()` | A correction staged before its transaction was voided is cancelled, not applied. |
| `review_request_recipient.delivery_status` | QUEUED / PENDING → SENT / FAILED / SKIPPED / EXPIRED | `admit_review_card`, `release_review_cards`, `expire_review_card_recipient` (SQL functions) | best-encoded machine; EXPIRED → SENT revival is intentional, and `revive_review_card` (00119) revives a copy only for a `PENDING_SEND`, `OPEN` or `EXPIRED` request, reopens an `EXPIRED` request and extends a live request whose `expires_at` has passed, so a `RESOLVED` or `CANCELLED` request and its card stay closed even with a past `expires_at`. One live card per chat (migration `00116`): a new card is `PENDING` only when no other card of that chat is `PENDING`/`SENT` on an active request and none is `QUEUED`; otherwise it waits `QUEUED` and the next release (request resolved, cancelled or expired, failed send, copy expiry) sends the oldest one. Cards are demoted by migration `00117` (`demote_other_live_review_cards`, `revive_review_card`): reviving an `EXPIRED` copy (a reply to the old card, or the assistant re-showing it) makes the old card win, and the chat's other live card goes back to `QUEUED` under the chat lock (a `SENT` copy loses its message binding and its message is retired with the "continued in the next message" note, a `PENDING` copy cancels its send job and keeps its payload), then is released again oldest-first once the revived card settles. A card whose send was already running when another card took the slot yields at bind: `BindDeliveredReviewMessage` (under the chat lock) demotes the just-bound card with the same function, so its late message is retired and it waits `QUEUED`. A reply to the retired message of a waiting card is answered deterministically ("waiting its turn") and changes nothing; once the card is released again its new message carries the same step and keyboard. Bank and document continuations never admit a card; they move the live message to the new request and take the live slot with the same demotion, so the chat ends with exactly one live card and any card the release trigger had just made `PENDING` is re-queued. The Bend model in `verify/bend/card_admission` proves for every event list that at most one send is in flight, that with no send in flight a chat has at most one live card and never a waiting card with nothing live, and that during a flight the only other live card is `SENT`, which the flight yields to at bind (ADR-133). |
| Telegram saved-card Ubah window (`review_conversation.context_json.ubah`) | `done` (button shown) → `chooser` → `category` / `date` → `done`; any state → closed (deadline) | worker `processUbahTap`, `ExpireUbahButton` | The window is ten minutes from the moment the card settles and is never extended. A tap inside the window edits the same message in place, and in `date` mode a typed date (reply to the card or plain message from the owner) is parsed with the original date step's bounds; a tap after it, or after the `EXPIRE_UBAH_BUTTON` job ran, removes the button, answers "Sudah lewat 10 menit. Ubah di aplikasi." and changes nothing. Changes go through `reviewdomain.CorrectConfirmedTransaction` and never create a transaction. |
| `push_outbox_delivery.status` | PENDING → SENT / FAILED / DEAD | push sender | |
| `email_ingress_address.status` | PROVISIONED → ACTIVE → DISABLED | emailingress service, under `FOR UPDATE`; partial unique index keeps one live address | |
| `financial_email_source.status` | DRAFT → ACTIVE → DISABLED | `settings/financial_email.go`, one writer | |

## Known dead or unreachable states

These are CHECK-constraint members nothing writes today. They are harmless;
remove them only together with a migration and the code that reads them.

- **Undoing a confirmation (`POST /api/v1/reviews/{reviewItemId}/reopen`, "Urungkan"):** a `RESOLVED` transaction review with `resolution_action = 'CONFIRM_REVIEW'` may move its `CONFIRMED` transaction back to `NEEDS_REVIEW` only when it is the transaction's latest review item, the type is `EXPENSE`/`INCOME`/`REFUND`, it is not the target of an `ACTIVE` `reconciliation_merge` (a confirmed row is never an active merge source, 00118) and no `salary_event` references it (`reviewdomain.ConfirmedReviewReopenable`, also what `GET /reviews/resolved` reports as `reopenable`). A category-asking review clears the chosen category; a fresh `OPEN` item is inserted, the resolved item stays as history, open cycle residuals and source lifecycle are refreshed. Anything else is voided, unmerged or corrected through its own path.
- `review_item` / `review_request`: `CANCELLED` is written (reject/duplicate), `review_item` `EXPIRED` and `CANCELLED` are not.
- `review_conversation`: `AWAITING_PURPOSE` (older transfer cards may still carry it; the engine ignores it and derives the first step from the decision).
- `salary_pending_choice`: the whole table (no producer, no reader since ADR-129 Stage F2 removed the assistant resolver). Do not revive without reconciling it with the pending-choice flow.
- `telegram_pending_*` `EXPIRED`: expiry is a read-time `expires_at` filter.
- `integration_action` `DISMISSED` / `EXPIRED`: never written. The Tindakan list reads only `status='OPEN'` (`apps/api/internal/integrationaction/handler.go`), `Resolve` and `AutoResolve` close an action only to `RESOLVED`, and `expires_at` is never set nor filtered. The CHECK members stay until a migration and their readers are retired.
- `document` `RECEIVED` after creation. `transaction.status = 'PENDING'` and `transaction.type = 'ADJUSTMENT'` were removed in migration `00102` (no producer ever wrote them).

## Frontend

Screens that load data follow ADR-019's addendum: a `useGuardedLoad` status
(`idle | loading | refreshing | error | ready`) with a request-id guard,
`useDrawerRecord` for drawers, and `useBusyMap` for per-action busy state. A
reload keeps rendered children mounted; every failed request says so and offers
a retry.

## Editing a transaction's details

`PATCH /api/v1/transactions/{id}` (session auth, household-scoped, owned by
`apps/api/internal/ledger/edit.go`) lets the household file an existing
transaction from the `/transactions` drawer ("Ubah"). Edits never change status.

- **Editable:** `categoryId` (UUID or `null`), `accountId` (UUID or `null`),
  `description` (required, max 500), `note` (max 2000, `null`/empty clears) and
  `merchantName` ("Tempat · Ubah"; trimmed, whitespace-collapsed, 1-160 chars, never
  `null`; see below).
- **Hand-entered only:** `amount` (positive whole IDR string) and `transactionDate`
  (`YYYY-MM-DD` in Jakarta, the original time of day is kept; not in the future, not older
  than 400 days). Allowed only when `reviewdomain.HandEnteredFactsLock` is empty: a confirmed
  income or expense with no wealth account, salary event or active merge whose evidence is all
  `WEB_MANUAL`, `TELEGRAM_TEXT` or `TELEGRAM_CALLBACK` source events (ADR-130). Otherwise 400
  `LOCKED_FIELD`; the detail read says which with `factsEditable` and `factsLockReason`
  (`NOT_CONFIRMED`, `TRANSFER`, `NOT_EDITABLE_TYPE`, `SALARY`, `MERGED`, `SOURCE_EVIDENCE`). The change runs through
  `reviewdomain.CorrectConfirmedTransaction` (same function as Telegram Ubah and the assistant),
  writes one `EDIT_TRANSACTION` audit row (actor `USER`) and refreshes open cycle residuals for the
  old and new date. Errors: 400 `INVALID_AMOUNT`, `INVALID_DATE`, `DATE_IN_FUTURE`, `DATE_TOO_OLD`.
- **Locked (400 `LOCKED_FIELD`):** transaction time of day (`transactionAt`), type, currency,
  status, purpose, related wealth account, `merchantId` (the raw canonical ID), evidence. Correcting these
  stays void + re-create so evidence integrity is preserved. Any other field is
  400 `UNKNOWN_FIELD`; an empty body is 400 `EMPTY_EDIT`.
- **Preconditions:** `If-Match: <updatedAt>` from the last read is required
  (428 `IF_MATCH_REQUIRED` if absent). A stale value is 409 `STALE_EDIT`; the row
  is locked `FOR UPDATE`, so two concurrent edits cannot both win.
- **Status:** allowed on `CONFIRMED`; `NEEDS_REVIEW` is 409
  `REVIEW_OPEN` (same boundary as confirm/void, even without a review item);
  `VOIDED` is 409 `TRANSACTION_VOIDED`. Another household's transaction is 404.
- **Review boundary (deterministic reject, no bypass):** while the transaction
  is `NEEDS_REVIEW` or has an `OPEN`/`PENDING_SEND` review item the edit is 409 `REVIEW_OPEN`
  ("selesaikan tinjauan dulu"); the review resolution path owns those facts.
  A `TRANSFER` keeps its source account and has no category, so `categoryId` and
  `accountId` and `merchantName` on a transfer are 409 `TRANSFER_FIELD_LOCKED`; its description and
  note remain editable.
- **Validation:** category and account must belong to the household and be
  active (400 `INVALID_CATEGORY` / `INVALID_ACCOUNT`). An unchanged current
  category/account is accepted even if deactivated since; only a change TO an
  inactive one is rejected, and the web form sends only changed fields. Categories carry no
  income/expense kind in the schema, so no type filter applies beyond the
  transfer rule above.
- **Merchant rename (`merchantName`):** under the same `FOR UPDATE` + `If-Match` +
  review-boundary + voided/transfer guards, Go resolves or creates the household
  `merchant` whose normalized name matches case-insensitively and sets
  `transaction.merchant_id` to it. The raw source name (`counterparty_name`, else the
  current merchant's name, else the description) is upserted into `merchant_alias`
  (`created_from_user_confirmation = true`, an existing `default_category_id` /
  `auto_apply` is kept) pointing at that merchant, so the next transaction carrying the
  same raw name resolves to the clean household name. `counterparty_name` is never
  rewritten: `GET /api/v1/transactions/{id}` returns both `merchantName` and the raw
  `counterpartyName`. Renaming to the identical merchant name is a no-op; a case-only rename (`GRAB` → `Grab`) updates the merchant name and is audited.
- **Audit:** a change writes exactly one `audit_log` row, action
  `UPDATE_DETAILS`, whose `before_json`/`after_json` hold only the changed
  fields. A rename adds a second row, action `UPDATE_MERCHANT_ALIAS` (entity `merchant_alias`,
  entity_id = the `merchant_alias` id), recording the raw name and the alias target before/after. A no-op edit writes nothing and leaves `updated_at` untouched.
- **Derived data:** analytics read the ledger live (no materialised category
  aggregates) and the cycle basis sums confirmed transactions household-wide,
  so a detail edit has no residual side effect: it never reopens a cycle review
  or creates a `review_item`.
- **Errors** return `{"error": "...", "code": "..."}`; the web app maps `code`
  to Indonesian copy and never shows the English text. No schema change.

## Voiding a transaction

`POST /api/v1/transactions/{id}/void` (`ledger/lifecycle.go`, `transition`) is the
web "Batalkan transaksi" action in the `/transactions` drawer. No transition is
added: `CONFIRMED` → `VOIDED` was already legal. There is no direct "confirm transaction" endpoint: a transaction is confirmed by its review or created `CONFIRMED`.

- **Allowed on** `CONFIRMED`. `NEEDS_REVIEW` or any open
  (`OPEN`/`PENDING_SEND`) review item is 409 ("resolve this transaction through the
  review endpoint"); the drawer then points to Tinjauan. The target of an `ACTIVE`
  `reconciliation_merge` is 409 `MERGE_TARGET` (reverse the merge first), so a merged
  real event can never end with no live transaction. This holds for **every** void path,
  not only this endpoint: the database trigger (00100) refuses the move, and each caller
  checks first with `reviewdomain.ActiveMergeTarget` and maps `ErrMergeTargetActive` to a
  clean refusal (web void/reject/transfer IGNORE → 409; Telegram reject, transfer IGNORE,
  evidence dispute and salary IGNORE → a plain Indonesian reply or `MERGE_TARGET_ACTIVE`
  tool status). The endpoint's check runs under the row lock and the merge flow locks its
  target `FOR UPDATE`, so they cannot race. The merge's own source void is allowed (the
  insert of the merge precedes it), as is voiding a transaction that is itself the source
  of an `ACTIVE` merge (chain X → A → B protects B). Reversal: `GET
  /api/v1/transactions/{id}` returns `activeMerges` (id, role `TARGET`/`SOURCE`, the
  other transaction's id/label/amount/time) and the drawer's "Pisahkan penggabungan"
  calls `POST /api/v1/reconciliation-merges/{id}/reverse`, after which the target can be
  voided. `VOIDED` again is 409 and writes nothing. Another household's transaction is 404.
- **Writes** (one DB transaction, row locked `FOR UPDATE`): `status='VOIDED'`,
  `voided_at`, `confirmed_at=NULL`, and an `audit_log` row `VOIDED` with the before/after
  status. Nothing is deleted; evidence, source events and proposals stay linked.
- **Side effects, all in that transaction:** `salary_event` follows through
  `transaction_salary_event_status`; voiding a salary detaches every open
  (`OPEN`/`PENDING_SEND`) residual case whose start or end salary event is that
  transaction: its review item resolves `NO_LONGER_APPLICABLE` with reason
  `SALARY_VOIDED` and an audited `RESOLVE_REVIEW` row, because the case bounds no
  longer describe a real cycle; already-resolved cases stay history. Re-marking a
  voided salary for the same period revives the event, advances `salary_event.revision`
  and enqueues one fresh `GENERATE_CYCLE_RESIDUAL_REVIEW` for that revision, which
  regenerates the case with the new pay date as `cycle_end` and raises a fresh review.
  Voiding a
  `CONFIRMED` transaction also re-runs `RefreshOpenCycleResiduals` for its cycle,
  so an open residual review shows the new basis (or closes as
  `NO_LONGER_APPLICABLE` when nothing is left to allocate).
  Every totals query (overview, daily, category/member/cycle analytics, wealth recap,
  savings destinations, cycle basis) counts `status='CONFIRMED'` only, so a voided row
  leaves them. Voiding does not touch a residual that was already resolved/allocated.
- **Authorization:** any member of the household may void; there is no role or source
  restriction.
- Un-voiding and Telegram void are not implemented.

## Marking a payslip income as salary

`POST /api/v1/transactions/{id}/mark-salary` (`ledger/lifecycle.go`, `MarkSalary` →
`reviewdomain.MarkPayslipIncomeAsSalary`) is the drawer's "Tandai sebagai gaji" action,
shown when `GET /api/v1/transactions/{id}` reports `canMarkSalary`. It repairs a payslip
income that was confirmed as ordinary income, so no `salary_event` exists.

- **Allowed on** a `CONFIRMED` `INCOME` backed by `PAYSLIP_IMAGE` evidence with a payslip
  extraction (employer and `YYYY-MM` period) and no `salary_event` for that transaction.
  Another household's transaction is 404; anything else not eligible is 422; a salary
  event already on the transaction, or a `CONFIRMED` one for the same source and period,
  is 409 `SALARY_RECORDED`.
- **Writes** (one DB transaction, household salary advisory lock, row locked
  `FOR UPDATE`): `RecordSalaryEvent` with the household policy (the source becomes
  primary only if none is), pay date = the transaction's Jakarta date; a primary result
  enqueues `GENERATE_CYCLE_RESIDUAL_REVIEW` carrying the event's `revision`; an
  `audit_log` row `MARK_PAYSLIP_SALARY` on
  the transaction with `salary_event_id`, `period` and `primary`. The transaction itself
  is unchanged.
