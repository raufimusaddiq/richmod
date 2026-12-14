<div align="center">

<img src="docs/assets/brand/richmod-full-logo.svg" alt="Richmod" width="680" />

# Richmod

Self-hosted household finance: email, Telegram and documents go into one ledger, and anything uncertain goes to a human.

![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)
![Bun](https://img.shields.io/badge/Bun-1.4-black?logo=bun)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-17-4169E1?logo=postgresql&logoColor=white)

</div>

| Beranda | Perlu dicek | Phone |
| --- | --- | --- |
| ![Beranda: salary-cycle balance, cycle comparison and daily spending](docs/assets/dashboard.png) | ![Perlu dicek: one-tap, history-ranked category answers](docs/assets/review-inbox.png) | ![Beranda on a phone with the floating add button](docs/assets/dashboard-mobile.png) |

| Laporan · Arus kas | Laporan · Kekayaan | Transaksi (tablet) |
| --- | --- | --- |
| ![Laporan Arus kas: cycle KPIs, takeaways and category breakdown](docs/assets/analytics.png) | ![Laporan Kekayaan: net worth, what changed and composition](docs/assets/wealth.png) | ![Transaksi: day-grouped ledger on a tablet](docs/assets/transactions-tablet.png) |

The screenshots use synthetic data and are regenerated via `apps/web/scripts/capture-readme.mjs`.

## How it works

```mermaid
flowchart LR
    E[Financial email] --> G[Go context + deterministic rules]
    T[Telegram] --> G
    D[Documents] --> G

    G -->|needs extraction, vision or reasoning| M[Generative model via LiteRouter]
    G -->|deterministic| P[Go validation + policy]
    M --> P

    P -->|clear| L[(PostgreSQL ledger)]
    P -->|ambiguous| R[Review Inbox]

    R -->|human decision| L
    L --> A[Analytics + household views]
```

Go owns exact facts, arithmetic, authorization, target binding, reconciliation and all financial state. Generative models via LiteRouter are used only for extraction, vision, reasoning and prose, and every model output passes deterministic Go validation before touching state. No model reads or writes the database.

Email arrives through Cloudflare Email Routing; see the [Cloudflare email ingress runbook](docs/runbooks/cloudflare-email-ingress.md).

## What it does

- Takes forwarded bank and provider notification emails through a household-scoped address, without bank credentials.
- Records transactions, answers questions and resolves reviews over Telegram.
- Reads receipts, payslips, invoices, screenshots and transfer proofs through one document pipeline.
- Sends ambiguous facts to **Perlu dicek** instead of guessing. Each card asks one question with history-ranked one-tap answers, an inline **Urungkan** to reopen a decision, and opt-in merchant learning ("Ingat untuk ...").
- Gives four permanent places (**Beranda**, **Transaksi**, **Laporan** with *Arus kas* and *Kekayaan* tabs, and **Keluarga**), plus **Perlu dicek** when something waits and a global **+ Catat** sheet for fast entry and multi-image upload.
- Shows a day-grouped ledger with inline merchant alias rename and an audited source timeline.
- Computes salary-cycle analytics, takeaway sentences and a direction-safe category palette in Go, and records Wealth snapshots of assets, liabilities and net worth over time.
- Keeps source evidence attached to each decision so the ledger stays auditable.

## Safety rules

- PostgreSQL is the canonical state, and Go owns every financial mutation.
- Money is stored as PostgreSQL `NUMERIC`, never floating point.
- Every mutation is household-scoped and audited.
- Deduplication links evidence and never deletes it.
- Model output is untrusted and passes deterministic validation first.
- Ambiguity goes to review, not to a guess.
- Webhooks and jobs are idempotent.
- Deterministic features keep working when the AI gateway is down.
- Merchant learning is opt-in: one correction does not create a permanent rule.
- Richmod authenticates only to LiteRouter and never stores upstream provider credentials.

## Run it

```bash
cp .env.example .env    # replace every placeholder
docker compose up --build
```

Health checks are `http://localhost:8080/healthz` and `http://localhost:8080/readyz`. The same `api` service serves the web app at `http://localhost:8080`.

Create the first owner once. The password goes in on standard input so it stays out of shell history:

```bash
printf '%s\n' 'use-a-unique-12-plus-character-password' \
  | docker compose exec -T api /bootstrap \
      --email owner@example.com \
      --name 'Owner Name' \
      --household 'My Household'
```

Further households are added by a Super Admin or with `/bootstrap --new-household`; see "Adding another household" in the [production deployment runbook](docs/runbooks/production-deployment.md).

## Develop

```bash
(cd verify/tear && bun install --frozen-lockfile --ignore-scripts)
(cd apps/web && bun install --frozen-lockfile --ignore-scripts)
(cd apps/web && bun run install:e2e-browser)  # browser for test:e2e
node scripts/tear-touched.mjs --strict --run
node scripts/check-comments.mjs
(cd apps/web && bun run build)
go vet ./apps/api/... ./apps/worker/... ./apps/reviewdomain/...
```

`tear-touched` prints and runs the per-layer tear commands for what you touched: `bun run --cwd verify/tear test:go <pkgs> --runs 10` for Go packages, `bun run --cwd apps/web test`, `test:tear` and `test:e2e` for web, `test:infra` and `test:repo` for infra and scripts (the full list is in [AGENTS.md](AGENTS.md)). The pre-PR e2e gate is two 25-run seed batches, `bun run --cwd apps/web test:e2e:gate:1` then `test:e2e:gate:2`, run as separate commands so each stays under the 15-minute remote cap. `go test ./...` is not a test command here: it only vets compile, because every tear host skips outside tear. A failure shrinks to a replay token: rerun it with the printed command and put the token in the fix commit. Go DB-backed tear hosts need `TEST_DATABASE_URL` pointing at a disposable PostgreSQL, never production. Changes require a dedicated feature branch, linked worktree, and pull request to protected `main`.

## Scope

V1 covers household income and expense tracking plus additive Wealth observations, savings intent classification and salary-cycle residual reconciliation. Transactions are the cashflow ledger, Wealth snapshots are point-in-time observations, and residuals are review metadata rather than transactions.

Wealth is manual and snapshot-level. It does not do live price feeds, broker or wallet sync, per-security positions, cost basis, P&L, TWR, XIRR, investment advice, historical savings inference or automatic residual-to-transaction conversion.

The latest release is [v0.beta](https://github.com/raufimusaddiq/richmod/releases/tag/v0.beta).

## Docs

See [AGENTS.md](AGENTS.md) and [SECURITY.md](SECURITY.md).
