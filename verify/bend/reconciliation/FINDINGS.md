# T-8 findings: proposals, evidence links and duplicate reconciliation

Model, laws and proofs live beside this note. `node generate_proof.mjs && bend PROOF.bend --verdict` prints `ALL PROOFS CHECK`.

## Model

Six flat state fields in one `World`: proposal status, proposal evidence link status, transaction A, transaction B, active reconciliation merge (source A or B), and the copied-evidence link status. Two transaction slots keep the merge relation explicit; `mirror` swaps them so the one-live and shape laws are checked in both merge directions.

Events: `ProcessCreate|ProcessMerge|ProcessReview|ProcessAmbiguous`, `ConfirmA|B`, `RejectA|B`, `AcceptProposal`, `RejectProposal`, `ReopenRejected`, `MergeA|B`, `UnmergeA|B`, `Reprocess` (16).

Guards taken from the code:

| Transition | Source | DB or Go |
| --- | --- | --- |
| source transaction must be `NEEDS_REVIEW` | `apps/reviewdomain/duplicate.go:46` | Go |
| merge target `CONFIRMED`, or `NEEDS_REVIEW` carrying `prior_match_transaction_ids` | `apps/reviewdomain/duplicate.go:55` | Go |
| same type and currency, amount equality or carried prior match, 72h window | `apps/reviewdomain/duplicate.go:62-65,30` | Go |
| active merge inserts and evidence copy, source voided, proposal `MERGED` | `apps/reviewdomain/duplicate.go:74,102,109,113,116` | Go |
| target of an active merge cannot be voided | `db/migrations/00118_transaction_status_db_guards.sql` | DB |
| voided source revives only through a reversed merge in the same database transaction | `db/migrations/00118_transaction_status_db_guards.sql` | DB |
| confirm/reject set `ACCEPTED`/`REJECTED` only through an `ACTIVE` evidence link on that transaction | `apps/reviewdomain/confirm.go:141,145`, `reject.go:34` | Go |
| reject is blocked while the transaction is an active merge target | `apps/reviewdomain/reject.go`, `ActiveMergeTarget` | Go |
| reopen `REJECTED -> NEEDS_REVIEW` (proposal subject only) | `apps/reviewdomain/reopen.go:177` | Go |
| unmerge reverses copied evidence and reopens the `MERGED` proposal | `apps/api/internal/review/handler.go:695-712` | Go |
| worker matching: exact amount/type/currency, 72h window, merchant equality class, strong score 0.90 unique, runner-up ceiling 0.80 | `apps/reviewdomain/ledger_match.go:36-120` | Go |

## Laws

Proven by `--verdict` over all 2 592 worlds and all 16 events:

- `none_stays_flat`: an absent proposal has no evidence, transactions, merge or copy.
- `evidence_tracks_status`: `ACCEPTED` and `MERGED` proposals have an active evidence link.
- `accepted_has_transaction`: `ACCEPTED` always names a transaction.
- `merged_shape`: a `MERGED` proposal is one of: merge source voided into a confirmed target with an active copy; merge source voided in the other direction; or a direct link onto a confirmed target.
- `merge_one_live`: an active merge leaves exactly one live transaction.
- `matching_verdicts`: from a fresh source, create builds a confirmed transaction, merge links a confirmed candidate, review and ambiguous both build a `NEEDS_REVIEW` transaction and never a silent create or merge.
- `process_idempotent`: processing the same source verdict twice equals processing it once.
- `mirror_symmetry`: the invariant is symmetric under swapping the two merge slots.
- `reachable_invariant`: every sequence from the fresh world keeps the invariant.

## Finding

**CONFIRMED BUG (not fixed here).** Confirming a `NEEDS_REVIEW` merge target flips the merge source's proposal from `MERGED` to `ACCEPTED`.

Repro: `TestMergeTargetConfirmationMustNotAcceptSourceProposal` in `apps/reviewdomain/recon_bug_probe_test.go` (skipped with the bug id). Steps: two `NEEDS_REVIEW` INCOME transactions; source proposal `NEEDS_REVIEW` with evidence `proposal_id`; source review item carrying `knownFacts.prior_match_transaction_ids` for the target; `MergeDuplicateReview(source, target)` (allowed by `duplicate.go:55`); then `ConfirmTransactionReview(target)`.

Cause: `MergeDuplicateReview` copies the source evidence to the target, keeping its `metadata_json.proposal_id` (`duplicate.go:102`). `ConfirmTransactionReview` then updates every proposal named by an `ACTIVE` evidence row on the target (`confirm.go:141,145`), so it rewrites the source proposal too. `law_link_implies_merged` fails on this state: an active merge exists while the source proposal is `ACCEPTED`.

Consequence: `Unmerge` only reopens proposals whose status is `MERGED` (`handler.go:712`). After this confirmation the source proposal is `ACCEPTED`, so unmerge revives the source transaction but leaves its proposal `ACCEPTED`. Evidence itself is never deleted; only the proposal status is corrupted.

Classification: CONFIRMED BUG. The transaction stays consistent (DB guards hold); the proposal status and the unmerge reopen are wrong.

## Conformance

`apps/reviewdomain/reconciliation_model_integration_test.go`, against throwaway `postgres:17.4-alpine` migrated to 00119:

- `TestReconciliationEventsMatchSQL`: every event once from an applicable pre-state plus no-op rows, comparing the six-field snapshot after each step.
- `TestReconciliationSequencesMatchSQL`: nine Bend-generated sequences, full state compared after every step.
- `TestReconciliationMatchingDecision`: `FindLedgerMatches`/`StrongLedgerMatch` classify create, merge, weak candidate (review) and two strong candidates (ambiguous).

All pass.

## Mutation

Dropping `tx_cf(b)` from `guard_merge_a` (allowing a voided merge target) makes `bend PROOF.bend` fail at `L.all_states_checked`, because `merge_one_live` then admits a merge with no live target. Restored afterwards.
