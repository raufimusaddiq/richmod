# AGENTS.md

Priority when requirements conflict:
1. Latest explicit user instruction.
2. Current repository behavior and state.
3. Current project documentation.

## Financial & domain invariants
- PostgreSQL is canonical financial state; Go owns all financial state transitions, exact integer IDR arithmetic, deterministic validation, authorization, target binding, and reconciliation.
- AI model output is untrusted and must pass deterministic Go validation before mutating state; AI models must never read or write PostgreSQL directly, and deterministic flows must keep working if the AI gateway is unavailable.
- Ambiguity goes to Review Inbox instead of being guessed. Preserve source evidence and audit history; deduplication links evidence instead of deleting it. Merchant category learning is opt-in (explicit confirmation only).
- V1 covers household income and expense tracking plus manual snapshot-level wealth observations (bank, cash, e-wallet, mutual fund, gold, brokerage, deposit, crypto, loan/liability), savings intent classification, and salary-cycle residual metadata. Non-goals: live NAV/price feeds, broker/wallet sync, per-security positions, cost basis, P&L, TWR, XIRR, investment advice, historical savings inference, or converting residuals into synthetic transactions.

## User-facing voice & UI rules
- Web and Telegram copy use Indonesian with one name per concept (`akun kekayaan`, `Kotak Tinjauan`, `tinjauan`, `keluarga`, `siklus gaji` / `sisa siklus gaji`). Never expose internal English domain terms or canonical IDs to users or AI models.
- Spending-change direction reserves `--income` (▼ `lebih rendah`) for lower spending and `--expense` (▲ `lebih tinggi`) for higher spending, never judgmental copy. Keep Telegram emoji usage restrained (0–2).

## Testing & workflow
- Tear prerequisites: `bun install --frozen-lockfile --ignore-scripts` in `verify/tear` and `apps/web`; `test:e2e` also needs its headless Chromium shell once: `cd apps/web && bun run install:e2e-browser`; DB-backed Go tear hosts need `TEST_DATABASE_URL` pointing at a disposable PostgreSQL, never production.
- Test behavior proportional to risk: one test per behavior, extend existing files before adding new ones, never regex-test application source text.
- Before finishing any change, run `node scripts/tear-touched.mjs --strict --run` (or the commands it prints; `--strict` fails on a touched Go package with no tear model, so add one or explain in the PR) for what you touched, and put those commands, run counts and seeds in the PR description. A failure shrinks to a replay token; put the token in the fix commit.
- Per layer: `bun run --cwd verify/tear test:go <pkgs> --runs 10` for Go packages, `bun run --cwd apps/web test` plus `test:tear` for web unit, `test:e2e` for web e2e (10-run development default; the pre-PR gate is two 25-run seed batches, `bun run --cwd apps/web test:e2e:gate:1` then `test:e2e:gate:2`, run as separate commands so each stays under the 15-minute remote cap), `bun run --cwd verify/tear test:infra` for infra, `test:repo` for scripts.
- Code comments are banned (`node scripts/check-comments.mjs`); record any non-obvious *why* in the commit body, PR description, or a GitHub issue.
- Use a dedicated branch and linked worktree for repo changes, open a PR to protected `main`, and run `node scripts/check-comments.mjs` and `node scripts/check-repo-invariants.mjs` before finishing.
