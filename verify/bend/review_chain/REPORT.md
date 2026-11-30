# review_chain: item, request and conversation closing chain

## 1. Model

One world is one review item/request/conversation chain: `World{item, decision, request, conv, txLive}`.

- Item: `OPEN`, `PENDING_SEND`, `RESOLVED`, `CANCELLED`, `EXPIRED` (`db/migrations/00021_universal_review_items.sql:17`).
- Request: `PENDING_SEND`, `OPEN`, `RESOLVED`, `EXPIRED`, `CANCELLED` (`review_request_status_check`).
- Conversation: `RESOLVED`, `AWAITING_MERCHANT_DECISION`, and one `AWAITING` state for the twelve other awaiting states (`db/migrations/00110_review_conversation_fact_states.sql:3-18`).
- Decision: null or present. The real contract also checks `reasonCode` and a non-empty `allowedActions` array (`db/migrations/00078_review_decision_required.sql`); the model only tracks presence.
- `txLive` is the transaction still being `CONFIRMED`.

Events and guards in `MODEL.bend`:

| event | guard | source | enforced by |
| --- | --- | --- | --- |
| resolve | item `OPEN`/`PENDING_SEND` | `apps/reviewdomain/resolve.go:19,25` | Go callers; item insert/update writes `RESOLVED` |
| | item `RESOLVED` closes the request (from `PENDING_SEND`, `OPEN`, `EXPIRED`) | `db/migrations/00098_review_lane_status_cascade.sql:17` | DB trigger |
| cancel | request `PENDING_SEND`/`OPEN`; item becomes `RESOLVED`, conversations closed explicitly | `apps/reviewdomain/reject.go:37-41`, `duplicate.go:119-123` | Go |
| expire | request `PENDING_SEND`/`OPEN`, card sent and past expiry | `db/migrations/00094_telegram_card_delivery.sql:195-208` | DB function |
| revive | request `EXPIRED` (and, in Go, item `OPEN`/`PENDING_SEND`) | `db/migrations/00117_one_live_card_revival.sql:119-121`; `review_binding.go:40`; `agent_show_card.go:106` | DB for request state; item guard Go-only |
| step / ask merchant | request live for `step`; item live for `ask`, which resolves item and request and parks the conversation at `AWAITING_MERCHANT_DECISION` | `apps/worker/internal/telegram/interaction_step.go:339`, `interaction_engine.go:93` | Go |
| answer merchant | conversation `AWAITING_MERCHANT_DECISION` and transaction `CONFIRMED` | `interaction_engine.go:93`, `apps/worker/internal/telegram/review.go:53` | Go |
| reopen | item `RESOLVED`, inserts a new `OPEN` item for the same transaction | `apps/reviewdomain/reopen.go:59-66`, `:249-250`, `reopen_confirmed.go:78` | Go, plus the partial unique index below |
| project | item live, request not live, new request `OPEN`, conversation waiting | `apps/reviewdomain/reopen.go` `EnqueueReviewProjection`, worker projection | Go |
| void | transaction `CONFIRMED` to `VOIDED` | `apps/api/internal/ledger/lifecycle.go:388` | Go |

The model collapses item identity per transaction, so reopen is modelled as the same item becoming `OPEN` again. In the code reopen always inserts a fresh item.

## 2. Laws

`bend PROOF.bend --verdict` prints `ALL PROOFS CHECK` for all 19 laws. One mutation check: dropping the `item_live` guard from `go_project` makes the proof fail at `L.all_states_checked` (counterexample item `RESOLVED` with request `RESOLVED`).

| law | result |
| --- | --- |
| and_left, and_right, implies_elim | PROVEN (helpers) |
| all_states_checked, event_checked | PROVEN (brute force over 5 item x 2 decision x 5 request x 4 conversation x 2 transaction = 400 worlds x 10 events) |
| fresh_world_ok, step_preserves_invariant, run_preserves_invariant, reachable_invariant | PROVEN |
| live_conversation_has_live_request | PROVEN for the `AWAITING` states; `AWAITING_MERCHANT_DECISION` is deliberately outside the invariant and is the subject of finding F1 |
| item_and_request_agree | PROVEN |
| live_item_has_decision | PROVEN in the model; DB-enforced by `review_item_require_decision` (00078) |
| expired_request_has_live_item | PROVEN in the model; DB-enforced by the close trigger (00098:17) and by `review_item_check` |
| no_dead_item_status | PROVEN: item `CANCELLED` and `EXPIRED` are unreachable; the only writer is the 00083 rollback |
| only_reopen_revives_an_item | PROVEN over all reachable states |
| merchant_question_is_asked_after_resolution | PROVEN: the exception state is reachable |
| void_after_merchant_question_leaves_it_open | PROVEN |
| answer_after_void_is_ignored | PROVEN |
| db_revive_keeps_invariant | PROVEN in the model, but the SQL function is broader than the model (finding F2) |

Law 4's second half (at most one open item per transaction) is not modelled; the database enforces it with `review_item_active_transaction_unique` (`00029_review_llm_cycle_contracts.sql:7`, plus the proposal, source and document variants) and the reopen insert repeats the `NOT EXISTS` guard (`reopen.go:249-250`).

## 3. Findings

### F1 CONFIRMED BUG: merchant question is orphaned when its transaction is voided

Sequence: confirm a review that asks for the merchant, so the item and request are `RESOLVED` and the conversation is `AWAITING_MERCHANT_DECISION`; void the `CONFIRMED` transaction from the ledger.

- `review_request_close_conversation` skips `AWAITING_MERCHANT_DECISION` (`00098:26,34-39`).
- Every merchant-answer path requires `t.status='CONFIRMED'` (`interaction_engine.go:93`, `review.go:53`), so the Remember/Ignore callback is not bound and nothing else moves the conversation to `RESOLVED`.
- `VoidTransaction` (`apps/api/internal/ledger/lifecycle.go:388`) updates only the transaction; `reject` and `duplicate` resolve conversations only for requests they cancel, and a resolved transaction is not theirs to cancel.

Result: the conversation stays live forever on a resolved request; the user's reply is no longer routed to merchant learning. Reproduced on SQL by `TestReviewChainMerchantQuestionOutlivesItsTransaction` (case `voided transaction leaves the question open`).

### F2 Go-only guard gap (UNREACHABLE IN PRACTICE): revive reopens more than `EXPIRED`

`revive_review_card` reopens `WHERE status='EXPIRED' OR expires_at <= now()` (`00117:119-121`), with no item-status condition.

- A `RESOLVED` request with a past `expires_at` raises `review_request_check` because `resolved_at` stays set; confirmed on SQL.
- A `CANCELLED` request with a past `expires_at` is silently reopened to `OPEN` while its item stays `RESOLVED`; confirmed on SQL. That breaks `item_and_request_agree`.

Both callers guard it: `renewExpiredReviewProjection` selects `r.status IN ('OPEN','EXPIRED')` and `ri.status IN ('OPEN','PENDING_SEND')` (`review_binding.go:40`), and `agentShowReviewCard` renews only when the item is open and the request is `EXPIRED` or `OPEN` past expiry (`agent_show_card.go:106`). No reachable path calls the function with a cancelled request, so this is a defence-in-depth gap rather than a live defect; the fix belongs in the function.

## 4. Conformance

`TestReviewChainBendSequencesMatchSQL` replays the seven sequences in `sequences.txt` (emitted by `verify/bend/review_chain/SEQUENCES.bend`) on real PostgreSQL: resolve, cancel, ask, expire, revive-from-expired, reopen-project, ask-void-answer. It seeds one row, replays each sequence with the SQL the production code runs, and compares the resulting `item/request/conversation` triple against the Bend output. All seven match. The conversation is normalised to `RESOLVED`, `AWAITING_MERCHANT_DECISION` or `AWAITING` because the model collapses the twelve awaiting states.

## 5. Bend experience

- The fixture table and the invariant proofs were cheap; the expensive part is the hand-written proof generator, because Bend has no tactics and equality proofs are affine.
- Brute force is still the right tool at this size (400 worlds, 10 events); the invariant induction is generated mechanically.
- Model choices that cost time: constructor-name clashes with `Base`, `+` parameters needing `List<&2,T>`, strict match order, and rewrites going `b` to `a`.
- One law needs care: `db_revive_keeps_invariant` only proves the model's version of revival; the SQL function is broader and is covered by F2 instead.

## 6. Branch

Branch `rig/T-1`. No container or volume left behind (`richmod-bend-reviewchain-*` removed).
