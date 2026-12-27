# CLAUDE.md — Investments Portfolio Manager

@AGENTS.md

This document provides guidance for AI assistants working in this repository. The git flow, PR rules and short list of rules live in `AGENTS.md` (imported above); this file keeps the detailed reference.

---

## Project Overview

A full-stack **Brazilian stock portfolio management application** that syncs holdings via Open Finance (Meu Pluggy) and IBKR Flex Query, shows allocation charts, runs Monte Carlo simulations, and shows FII metrics and cash flow.

**Tech stack:**

| Layer     | Technology                              |
|-----------|-----------------------------------------|
| Backend   | Go 1.24, pure-Go SQLite (`modernc.org/sqlite`) |
| Frontend  | Next.js 15, React 19, Tailwind CSS 3, TypeScript 5 |
| Worker    | Python (IBKR Flex Query import, stdlib only) |
| Database  | SQLite (WAL mode, single file `database/portfolio.db`) |
| CI/CD     | GitHub Actions (tests, build, issue summarization); Railway deploys `main` |

---

## Repository Layout

```
investments-portfolio-manager/
├── backend/                  # Go REST API
│   ├── cmd/api/main.go       # Entry point
│   └── internal/
│       ├── config/config.go  # Env-based config loading
│       ├── db/db.go          # SQLite open + schema migration
│       ├── httpapi/router.go # Route registration & JSON handlers
│       ├── models/models.go  # Shared response structs
│       └── services/
│           ├── service.go          # Core business logic
│           └── service_montecarlo_test.go
├── frontend/                 # Next.js dashboard
│   ├── app/
│   │   ├── layout.tsx        # Root layout + TopNav
│   │   ├── page.tsx          # Portfolio dashboard (SSR)
│   │   ├── fiis/page.tsx     # FII metrics view
│   │   ├── cashflow/page.tsx # Monthly cash flow review, search and per-row overrides
│   │   └── simulator/page.tsx
│   ├── components/           # All UI components
│   └── lib/
│       ├── api.ts            # Typed fetch wrappers for all API calls
│       └── asset-style.ts    # Asset-type colour/icon constants
├── worker/                   # Python IBKR worker (invoked by the backend)
│   └── app/
│       ├── main.py           # CLI entry point (import-ibkr)
│       ├── ibkr_extractor.py # IBKR Flex Web Service client
│       └── models.py         # Holding, ImportResult dataclasses
├── backend-python/           # Legacy Python backend (reference only — do not modify)
├── database/
│   └── init.sql              # Reference PostgreSQL DDL (schema is auto-migrated in Go)
├── simulator/                # Reserved — Monte Carlo engine (future)
├── Makefile                  # Developer convenience targets
└── README.md                 # User-facing project overview
```

---

## Development Workflows

### Running the full stack locally

```bash
# Backend (Go) — listens on 127.0.0.1:8000
make run backend

# Frontend (Next.js) — listens on localhost:3000
make run frontend

# Worker (one-off commands)
cd worker
python -m venv .venv && source .venv/bin/activate
pip install -e .
IBKR_FLEX_TOKEN=... IBKR_FLEX_QUERY_ID=... python -m app.main import-ibkr --json
```

### Phone check with fake data

Runs the dashboard, the cash flow form and the Rules page on a phone against a local API with fake data. The password is `fake-local-password`; it works only for the fake database.

```bash
make cashflow-fake-db                       # once; writes database/cashflow-fake.db and .env; refuses to overwrite
# In a fresh terminal, so no real credentials are exported in the shell:
(set -a; . database/cashflow-fake.env || exit 1; set +a; : "${DATABASE_URL:?unset}"; : "${AUTH_JWT_SECRET:?unset}"; cd backend && go run ./cmd/api)   # API on 127.0.0.1:8000; refuses to start without both
# In another terminal: the variables set inline override frontend/.env.local, which points at the real API.
(cd frontend && INTERNAL_API_BASE_URL=http://127.0.0.1:8000 NEXT_PUBLIC_API_BASE_URL=/api NEXT_PUBLIC_BASE_PATH= npx next dev -H 0.0.0.0 -p 3000)   # dashboard on all interfaces, port 3000
ipconfig getifaddr en0                      # the Mac's LAN address
```

On the phone (same Wi-Fi): `http://<LAN address>:3000/login`, then `/cashflow` and `/cashflow/rules`. The API stays on localhost: the phone reaches it through the Next server's `/api` proxy, so no CORS or auth setting changes. Do not use `make run backend` for this, because it also sources `backend/.env`. Stop both servers with Ctrl-C. macOS may ask to allow incoming connections for the Node process.

### Setup from scratch

```bash
make setup-backend    # go mod tidy
make setup-frontend   # npm install (inside frontend/)
```

### Running tests

```bash
# Backend unit tests
make test

# No frontend or worker tests exist yet
```

### Building

There is no explicit build step for development. For production:
- Backend: `go build ./cmd/api` → produces a single binary
- Frontend: `npm run build` inside `frontend/`

---

## Key Conventions

### Go (backend)

- **Package layout follows clean architecture**: config → db → models → services → httpapi. Layers only import downward.
- **All handlers live in `httpapi/router.go`**. A handler calls a `Service` method and writes JSON.
- **The `Service` struct** (in the `services` package) is the only layer that touches the database. SQL lives inside the `services` package (`service.go` and the feature files such as `history.go`, `quotes.go`, `pluggy_lots.go`) and `db.go`.
- **Error responses** always use `{"detail": "message"}` with an appropriate HTTP status code.
- **Async jobs**: POST endpoints that trigger long-running work return `202 Accepted` with a job ID immediately; clients poll `GET /portfolio/import-jobs/latest`.
- **CORS**: The CORS middleware (`router.go`) permits `http://localhost:3000` only. Update this if the frontend port changes.
- **Configuration via environment variables** (see `internal/config/config.go`):
  - `ADDR` (default `127.0.0.1:8000`)
  - `DATABASE_URL` (default `../database/portfolio.db`)
  - `WORKER_DIR`, `WORKER_PYTHON`, `WORKER_MODULE`
  - `DATA_CACHE_DIR`
  - `CASHFLOW_*` (all optional; comma separated lists, absent means off): `CASHFLOW_SALARY_ISPBS`, `CASHFLOW_PROVIDER_COMPANY_IDS` (14 digits each), `CASHFLOW_PROVIDER_ISPBS`, `CASHFLOW_MARKETPLACE_ISPBS`, `CASHFLOW_CONNECTED_ISPBS` (8 digits each), `CASHFLOW_LIQUIDITY_TICKERS`, `CASHFLOW_LIQUIDITY_MARKERS`, `CASHFLOW_RESERVE_BRL` (a number above zero, no default), the provider account trio `CASHFLOW_PROVIDER_ITEM_ID`, `CASHFLOW_PROVIDER_RSU_MARKERS` and `CASHFLOW_PROVIDER_BROKER_MARKERS` (all three or none: one or two stop startup naming only the missing variable; never in the source fingerprint; configured and listed holds the item out whole and shows warning `provider_item_not_ready` until it is ready, configured but not listed is off and shows warning `provider_item_not_listed`), and `CASHFLOW_RULES` (a JSON array of `{id, match, account_type, direction?, class?, category?}`; parsed and validated at startup, then imported once into `cashflow_rules` after migration; the page reads the stored rules on every request, newest first, and the first matching rule decides a row that no committed step, manual edit (a kind override, or a category that exists), income source, provider-W debit or own-account row has decided; keys are exact and null is rejected). The variable is read only by that import, so later edits to it change nothing. A malformed value does not stop startup: the import stores nothing and sets no marker, so the next start tries again, and `/cashflow` shows a red banner (`rules_import`) saying the rules are not applied; it names a rule number only for a validation failure, never for a database or parse error. The startup log gives the number of skipped stored rules, never their text. The log names the variable and the 1-based rule index, never the rule text. In `backend/.env` single-quote the whole value, because the Makefile sources the file through the shell: `CASHFLOW_RULES='[{"id":"..."}]'`. In Railway enter the raw JSON with no quotes. A malformed value in any other `CASHFLOW_*` variable stops startup with a message naming only the variable. Inside a single-quoted `backend/.env` value, write an apostrophe in a match as `\u0027` (the JSON escape), because the shell would end the quote at a literal one. Real values live in `.env` and Railway, never in the repo; check a change with a local start before setting Railway, because until the first successful import a malformed Railway value leaves production without the variable rules; after that, stored rules keep applying and the variable is read only by the import
- **SQLite only** (`modernc.org/sqlite` — pure Go, no CGO). Do not introduce CGO or Postgres dependencies without discussion.
- **Schema changes**: Add new `CREATE TABLE IF NOT EXISTS` or `ALTER TABLE` statements inside the migration function in `internal/db/db.go`. There is no external migration tool.
- **Test style**: Table-driven tests, mock HTTP servers via `net/http/httptest`. See `pluggy_test.go` for the established pattern.

### TypeScript / Next.js (frontend)

- **Data fetching is server-side** in `page.tsx` files using `async` components and `Promise.all()`.
- **Client components** (interactive UI) use `"use client"` and are placed in `components/`.
- **All API calls go through `lib/api.ts`**. Never call `fetch()` directly in a component; add a typed wrapper there instead.
- **Path alias**: `@/*` maps to the project root (configured in `tsconfig.json`).
- **Styling**: Tailwind utility classes with a custom palette — use the design tokens:
  - `ink` — primary dark background
  - `sand` — secondary/muted backgrounds
  - `clay` — accent / hover states
  - `pine` — success / positive
  - `gold` — warning / neutral highlight
  - Font: serif (Georgia) via Tailwind config
- **Dark theme throughout** — do not introduce light-mode-only colours.
- **No test suite exists yet** for the frontend. When adding tests, use Jest + React Testing Library (already installed as dev deps).
- **API proxy**: `next.config.ts` rewrites `/api/*` to the backend at `INTERNAL_API_BASE_URL`. Set `NEXT_PUBLIC_API_BASE_URL=/api` in `.env.local`.

### Python (worker)

- **Only job**: fetch IBKR positions from the Flex Web Service (plain HTTPS, no browser, no third-party dependencies).
- **Configuration via environment variables**: `IBKR_FLEX_TOKEN`, `IBKR_FLEX_QUERY_ID` (passed in by the backend).
- **CLI subcommand**: `import-ibkr`. Keep the CLI interface stable; the backend invokes the worker as a subprocess.
- **Output contract**: the worker writes JSON to stdout when called with `--json`. The Go backend reads this output — any change to the JSON schema must be reflected in `models.go`.

---

## Database Schema (SQLite)

See `docs/database.md`.

---

## API Endpoints (backend)

See `docs/api.md`.

---

## Important Files to Know

| File | Why it matters |
|------|---------------|
| `backend/internal/services/service.go` | Core logic for all features; start here for backend changes |
| `backend/internal/httpapi/router.go` | All HTTP routes and request/response wiring |
| `backend/internal/db/db.go` | Schema migrations; edit here to add tables/columns |
| `frontend/lib/api.ts` | Single source of truth for frontend↔backend API contract |
| `frontend/app/page.tsx` | Main dashboard — server-side data fetching entry point |
| `backend/internal/services/pluggy.go` | Open Finance sync and mapping of Pluggy investments to holdings |
| `Makefile` | Developer scripts — check here before writing new shell commands |

---

## What to Avoid

- **Do not modify `backend-python/`** — this is legacy reference code only.
- **Do not introduce CGO** in the Go backend; the SQLite driver is pure Go by design.
- **Do not hard-code localhost URLs** in source files; use environment variables or the Next.js proxy rewrite.
- **Do not commit secrets**: `.gitignore` excludes `.env`, `frontend/.env.local`, and the SQLite database. Never add these files to the repository.
- **Do not change the worker's stdout JSON schema** without updating `backend/internal/models/models.go` and the parsing code in `service.go`.
- **Do not add light-mode styles** without confirming the design direction — the UI is intentionally dark-themed.

---

## CI/CD

GitHub Actions workflows in `.github/workflows/`:
- `test.yml` (job `backend`): runs `make test` on pushes to `main` and on PRs.
- `go.yml` (job `build`): runs `go build ./...` and `go test ./...` in `backend/` on pushes to `main` and on PRs.
- `summary.yml`: auto-summarizes new issues using GitHub's AI inference action.

`backend` and `build` are required checks on `main`. CI does not run `go vet`. There is no deploy workflow: Railway deploys from `main` automatically.

---

## Branching, Commits & Pull Requests

See the "Git flow" section of `AGENTS.md`. PR descriptions follow `.github/pull_request_template.md` (`### What`, `### Why`, `### Testing`). PR titles start with an uppercase letter; commit messages stay imperative and lowercase.

---

## Production Deployment (Railway)

### Services

Two Railway services in one project, both deploying from the `main` branch of this repo.

| Service | Role | Dockerfile |
|---------|------|------------|
| `investments-portfolio-manager` | Backend + Worker | `Dockerfile` (root) |
| `frontend` | Next.js frontend | `frontend/Dockerfile` |

**Critical**: the frontend service must have its **Root Directory set to `frontend/`** in Railway settings. Without this, Railway uses the root `railway.toml` and builds the backend binary instead.

### Backend env vars (Railway)

```
DATABASE_URL=/data/portfolio.db
ADDR=         # do NOT set — backend reads Railway's injected PORT via railwayAddr() in config.go
AUTH_PASSWORD=<bcrypt hash>
AUTH_JWT_SECRET=<secret>
IBKR_FLEX_TOKEN=<token>
IBKR_FLEX_QUERY_ID=<query id>
CORS_ORIGINS=https://davinomjr.com,https://frontend-production-1e40.up.railway.app
PLUGGY_CLIENT_ID=<dashboard.pluggy.ai app client id>
PLUGGY_CLIENT_SECRET=<app client secret>
PLUGGY_ITEM_IDS=<MeuPluggy item id(s), comma-separated>
SYNC_TIMES=08:00,20:00      # optional daily BRT times for the built-in Pluggy + IBKR scheduler; unset = manual/trigger only
CASHFLOW_*=<see Configuration above>   # optional cash flow settings; set only after a local start with the same values succeeds
```

### Open Finance sync (Pluggy)

The only source for Brazilian holdings (the B3 browser sync was removed). The user connects brokers at meu.pluggy.ai; a dashboard.pluggy.ai app connects to them through the **MeuPluggy connector (id 200)**. On the free plan items can only be created through the Pluggy Connect widget, and `GET /v2/items` lists an app's items. Equities come back without cost basis (`amountOriginal` null), so the closing price is used as the average price unless the user sets one manually. Treasury bonds are mapped to `TD<INDEXER><YEAR>` tickers so quotes and history keep working. Other fixed income (CDB, RDB, LCI, LCA…) becomes asset type `fixed_income`, held as **one unit per product + issuer**: all deposits/maturities of e.g. "CDB - NU FINANCEIRA" are summed (cost = Σ `amountOriginal` or balance, value = Σ current `balance`). Rows from earlier mappings that the sync no longer reports (legacy `other` fixed income, per-deposit `fixed_income` tickers prefixed by the grouped ticker) are replaced automatically, without showing in "Recently removed". Pluggy's unit prices are stored in `asset_quotes` on import (`HoldingPayload.LastPrice`); they value assets without a market quote (`fixed_income`, `fund`) and are the fallback for the rest.

**Removal rule:** a Pluggy sync never deletes a position just because it is missing from the response. It removes a position only when Pluggy marks it `TOTAL_WITHDRAWAL` **and** that investment has a `SELL` transaction in the last 60 days. Open Finance feeds have reported held Tesouro bonds as withdrawn with no sale. Kept, unconfirmed and skipped positions are listed in the job detail, and anything removed can be restored from the dashboard's "Recently removed" card.

### Accounts, transactions and bills sync (Pluggy)

A second job, `pluggy_accounts` (`runPluggyAccountsJob`, started by the scheduler or by `POST /portfolio/import-pluggy-accounts`), syncs accounts, transactions and credit-card bills into SQLite (fixed-income lots are written by the positions sync). It is independent of the positions sync: it writes its own `import_jobs` rows, and a failure in one never blocks the other. Services files: `pluggy_accounts.go` (item health), `pluggy_accounts_sync.go` (accounts, own documents), `own_transfer.go`, `pluggy_transactions.go` (cursor), `pluggy_transactions_mapping.go` (mapping, masking, upsert), `pluggy_transactions_window.go` (window, PENDING cleanup), `pluggy_bills_sync.go`, `pluggy_accounts_job.go` (the job), and `pluggy_accounts_read.go` / `pluggy_transactions_read.go` (the read endpoints).

**Flow.** One run stamp (UTC RFC3339, whole seconds) is written to `synced_at` on every row of the run. Phase 1, for each configured item: check its health (`GET /items/{id}`), then sync its accounts. Phase 2, for each account: sync transactions, and for credit accounts also bills.
- An unhealthy item, or any failed unit (an item, an account's transactions, an account's bills), makes the whole job `failed` (the dashboard badge turns red) but the healthy units are still written. `completed` means everything synced. A failed scheduled or catch-up run is retried once by the scheduler 30 minutes later; a run started with the POST endpoint is not retried.
- A failed `GET /items/{id}` (request error, non-200, timeout) updates only `health_error` and `checked_at`, so the last good `status`, `last_updated_at` and `consent_expires_at` stay; a later good response clears `health_error`. Anything that reads `pluggy_items` must let `health_error` override `status`.
- After phase 2, the dollar rates that dollar rows of non-BRL accounts need are fetched from the Central Bank's PTAX `CotacaoDolarPeriodo` (own 15 s timeout, dates only, from 7 days before the first such row to today BRT; no request without such a row). A failure adds `exchange rates not updated` to the job detail and never fails the job.
- The job detail names accounts by type, subtype and the last 4 characters of the id (items as `item ...<suffix>`), never by name, and never contains a document, a description, a URL or a response body. An auth failure is the fixed text `Pluggy auth failed`. The final job update uses `context.WithoutCancel`, so a timeout never leaves a job `running`.

**Transactions window.** An account is fetched in full (no `dateFrom`) until `accounts.history_complete_at` is set. After that, `dateFrom` is the earlier of today (BRT) minus 60 days and the oldest stored PENDING date of the account, with no `dateTo`. The pages are upserted in one database transaction per account. Only when the whole fetch succeeded, the same transaction deletes that account's PENDING rows with `synced_at < runAt` (and `date >= dateFrom` on a windowed run). POSTED rows are never deleted. After a mid-cursor failure the pages already read are kept, nothing is deleted and `history_complete_at` is not changed. A full fetch that succeeds but returns nothing (for example an item still `UPDATING`) deletes the account's PENDING rows and sets `history_complete_at`, so later runs fetch only the window; this is a known limit. The provider item is the exception: its full fetch sets `history_complete_at` only when Pluggy says its transactions were updated (`transactions_updated`).

**Cursor rules.** `next` must start with `?` and is only appended to the transactions endpoint, so the host cannot change; `accountId` and `dateFrom` are re-added if missing and a `next` carrying a different or duplicate value is rejected. A repeated `next` or more than 200 pages is an error. Errors carry the endpoint and status only, never a body.

**Sign conventions.** Amounts and types are stored as Pluggy sends them, and the two kinds differ: a **bank** DEBIT is negative and a CREDIT is positive, while a **card** DEBIT is positive and a CREDIT is negative. Nothing is flipped; the API returns them as stored.

**Dates and empty values.** `transactions.date`, `purchase_date` and the bill dates are BRT `YYYY-MM-DD` (`03:00Z` is the same day, `02:59Z` the previous one). `synced_at` is UTC RFC3339 with whole seconds, because the PENDING cleanup compares it as text. A missing transaction or account `currencyCode` is stored as `''` (not `BRL`) on sync, and the upsert updates it on refetch. Everything that reads `transactions.currency` or `accounts.currency` treats `''` as `BRL`: the cashflow loader, `/transactions` and `/accounts`. The cashflow observability reports `rows_without_currency` (omitted when zero) for the rows read that way. A configured item with any account whose currency is neither `''` nor `BRL` is held out whole, except the ready provider item (`ActiveItem`), whose dollar rows take reais from their stored rate and have `cents: null` until a rate exists (`loadCashflowScope`, the one decision): its rows, accounts, bills and override counts are in no figure, list, search, review, rule or write target (writes answer `transaction not found`), and the summary warns `foreign_account_held_out` with the account count. Conservation excludes it with its own `NOT EXISTS` in the raw sums SQL. Bills and positions still default to `BRL` on sync. A row with no amount in reais (a foreign-currency row in a BRL account with no account-currency amount, or any row in a non-BRL account that is not a reais row) has `cents: null` in the transaction API, is in no sum, search or rule, is listed under the `no_reais_amount` review reason, and is counted in `rows_without_reais_amount` (omitted when zero). In a non-BRL account a reais row uses its own amount, never the account amount; conservation applies the same rule in its own SQL. Absent Pluggy text values are stored as `''` in NOT NULL text columns and, for some nullable date columns, as `''` too, so anything that reads these columns treats `''` as absent (the endpoints return `null` for the empty date columns and `bill_id`; other text fields come back as `""`). Absent optional amounts (`amount_account_currency`, account and bill amounts) are NULL, a missing lot `balance` is stored as 0, and a stored `0` stays `0`. A transaction with no `amount` or an unparsable date, or a bill with an unparsable date, is not skipped like a record without an id: it fails that account's whole write for the run and the account counts as a failed unit (this repeats on every run until Pluggy sends valid data).

**Own transfers.** `own_transfer` is 1 when the counterparty's document (11 digits once `.`, `-`, `/` and spaces are removed; any other character, such as a mask, means no match) is in the owner's own set: the counterparty is the receiver for a DEBIT and the payer for a CREDIT; it is also 1 when both sides are present and both are the owner's. Masked values, CNPJs and other lengths never match (false negatives). The own set comes in memory from the bank accounts' `taxNumber` (and `/identity` only when that set is empty) and is never stored. When the set is empty (and at least one item was healthy) the job detail says `own documents unavailable`, a stored `own_transfer` is left untouched, and new rows get 0.

**Privacy: no document numbers are stored.** The repo is public and the data is personal. Account `number`, `owner` and `taxNumber`, and the payer and receiver documents, are never stored, logged or put in a job detail. Free text is masked before it is stored: in `description` and `description_raw`, an 11-digit CPF-like match (3-3-3-2 groups, each gap empty or one of `.`, `-` or a space, no digit directly before or after) becomes `***.***.***-**` (or 11 asterisks when it has no separator); partly masked values stay; 11-digit phone numbers are masked too (accepted false positive). A bare run of exactly 14 digits that starts with `000` (a zero-padded CPF) becomes 14 asterisks. Other 14-digit runs (CNPJ-like), formatted CNPJs and runs of 10 or 12+ digits are left alone, and other padded shapes are not covered; a bare CNPJ that starts with `000` (a bank's, for example) is masked too, an accepted false positive. The privacy test (`pluggy_accounts_privacy_test.go`) runs the whole job against a fake Pluggy full of fake CPFs and scans every column of every table, the job details and the logs, with no exclusions.

**Records without an id are skipped** (accounts, transactions, bills, fixed-income lots) because an empty id would collide on the primary key. Accounts, transactions and bills are counted in the job detail ("skipped without id"); lots are counted in the log only.

**Overrides.** A manual category lives in `transaction_overrides`. The transactions endpoint matches `category` on the effective category, `COALESCE(NULLIF(override, ''), pluggy_category)`. If a PENDING transaction reposts as POSTED under a new id, its override stays attached to the old id (accepted for now).

**Manual edits beat rules.** A row whose override sets a kind, or a category that exists (seed or owner), takes no description rule, whatever the category fits. A vanished category, a month offset or `reviewed` alone does not block a rule. A kind or category edit is validated without rules; an edit that leaves neither is validated with the rules as built. `natural_kind` is computed without rules.

### Cash flow rules rollout and rollback

- The migration is additive. The first start imports `CASHFLOW_RULES` into `cashflow_rules`; after that the variable is not read.
- Keep `CASHFLOW_RULES` unchanged in Railway while a rollback is still possible. An older binary reads it as its only rule source, so deleting it early makes a rollback run with no rules.
- Delete the variable only when the owner's before and after rule counts match, a second restart gives the same counts, and the owner no longer wants to roll back past this release.
- Local and production databases are separate; each imports its own variable once.
- `TestRollbackKeepsCashflowData` (in `backend/cmd/api`) runs an old API binary on a fake database written by this tree, then rolls forward, and fails if rules, owner categories or overrides change. It is skipped unless `CASHFLOW_ROLLBACK_OLD_BIN` names a built old binary:
  ```bash
  mkdir -p "$DIR/old" && git archive <sha> backend | tar -x -C "$DIR/old"
  (cd "$DIR/old/backend" && go build -o "$DIR/api-old" ./cmd/api)
  (cd backend && CASHFLOW_ROLLBACK_OLD_BIN="$DIR/api-old" go test -count=1 -v -run TestRollbackKeepsCashflowData ./cmd/api)
  ```
  Use a `$DIR` outside the repo, for example under `$TMPDIR`.

### Sync scheduler

`services/scheduler.go` runs every configured source (Pluggy, then Pluggy accounts, then IBKR) at the `SYNC_TIMES` BRT times. The Pluggy accounts source (`pluggy_accounts`, 5 min timeout) writes its own `import_jobs` rows with source `pluggy_accounts`, separate from the `pluggy` rows, so a failure in one never changes the other. One minute after startup it catches up any source whose last completed `import_jobs` row is older than 12h (so deploys never skip a day), skips a source that already has a recent `running` job, and retries a failed source once after 30 minutes. Sources without credentials are ignored.

Scheduler consequence of the Pluggy accounts source: while one item stays unhealthy, every scheduled run of `pluggy_accounts` ends `failed`, so each run is followed by one retry 30 minutes later and a catch-up after each restart. This is bounded (about double the API calls for that source, no loop).

The backend binds to Railway's injected `PORT` env var via `railwayAddr()` in `backend/internal/config/config.go`. Never hardcode `ADDR` — it breaks the healthcheck.

### Frontend env vars (Railway)

```
INTERNAL_API_BASE_URL=http://investments-portfolio-manager.railway.internal:8080
NEXT_PUBLIC_API_BASE_URL=/api
NEXT_PUBLIC_BASE_PATH=/investments
NODE_ENV=production
```

**`NEXT_PUBLIC_*` vars are baked in at build time.** The `frontend/Dockerfile` declares `ARG NEXT_PUBLIC_BASE_PATH` so Railway passes it during `npm run build`. After changing any `NEXT_PUBLIC_*` var, trigger a full redeploy — a restart alone is not enough.

### SQLite persistence

A Railway Volume is mounted at `/data` on the backend service. Without it, the database is wiped on every redeploy.

### Custom domain: davinomjr.com/investments

Traffic flow:
```
Browser → davinomjr.com/investments/*
  → Cloudflare Worker (investments-proxy)
  → frontend-production-1e40.up.railway.app/investments/*
  → Next.js middleware proxies /api/* to backend via private network
  → Backend at investments-portfolio-manager.railway.internal:8080
```

Cloudflare also has a `www → non-www` redirect rule so `www.davinomjr.com` redirects to `davinomjr.com`.

### basePath pattern

The frontend is deployed with `basePath: "/investments"` (set via `NEXT_PUBLIC_BASE_PATH` in `next.config.ts`).

**Any client-side `fetch()` call must prefix the path with `process.env.NEXT_PUBLIC_BASE_PATH ?? ""`.**
Without this, the browser resolves `/api/...` against the domain root and hits GitHub Pages instead of Next.js, returning 405.

Files with this pattern applied:
- `frontend/app/login/page.tsx`
- `frontend/components/top-nav.tsx`
- `frontend/components/sync-panel.tsx`
- `frontend/lib/api.ts`

Server-side fetches (in `lib/api.ts` `serverFetch`) use `INTERNAL_API_BASE_URL` directly — no basePath prefix needed there.

### Generating bcrypt passwords

Always use Go:
```bash
cat > /tmp/hashpw.go << 'EOF'
package main
import ("fmt"; "os"; "golang.org/x/crypto/bcrypt")
func main() { h, _ := bcrypt.GenerateFromPassword([]byte(os.Args[1]), 12); fmt.Println(string(h)) }
EOF
go run /tmp/hashpw.go 'yourpassword'
```
Paste the output into Railway Variables **without quotes**.

### Debugging

Also see `~/.claude/projects/-Users-davinomjr-dev-investments-portfolio-manager/memory/feedback_dont_pivot_away.md`: once the user commits to a hard debugging path, stick with it — don't unsolicited-recommend pivoting to an easier alternative.
