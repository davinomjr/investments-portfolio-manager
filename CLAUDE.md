# CLAUDE.md — Investments Portfolio Manager

@AGENTS.md

This document provides guidance for AI assistants working in this repository. The git flow, PR rules and short list of rules live in `AGENTS.md` (imported above); this file keeps the detailed reference.

---

## Project Overview

A full-stack **Brazilian stock portfolio management application** that syncs holdings via Open Finance (Meu Pluggy) and IBKR Flex Query, shows allocation charts, runs Monte Carlo simulations, and surfaces quarterly earnings data.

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
│           ├── service.go          # Core business logic (~1000 lines)
│           ├── sentiment.go        # Sentiment analysis (~855 lines)
│           ├── sentiment_test.go   # Sentiment unit tests
│           └── service_montecarlo_test.go
├── frontend/                 # Next.js dashboard
│   ├── app/
│   │   ├── layout.tsx        # Root layout + TopNav
│   │   ├── page.tsx          # Portfolio dashboard (SSR)
│   │   ├── results/page.tsx  # Quarterly results view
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
- **The `Service` struct** (in the `services` package) is the only layer that touches the database. SQL lives inside the `services` package (`service.go` and the feature files such as `history.go`, `quotes.go`, `sentiment.go`, `pluggy_lots.go`) and `db.go`.
- **Error responses** always use `{"detail": "message"}` with an appropriate HTTP status code.
- **Async jobs**: POST endpoints that trigger long-running work return `202 Accepted` with a job ID immediately; clients poll `GET /portfolio/import-jobs/latest`.
- **CORS**: The CORS middleware (`router.go`) permits `http://localhost:3000` only. Update this if the frontend port changes.
- **Configuration via environment variables** (see `internal/config/config.go`):
  - `ADDR` (default `127.0.0.1:8000`)
  - `DATABASE_URL` (default `../database/portfolio.db`)
  - `WORKER_DIR`, `WORKER_PYTHON`, `WORKER_MODULE`
  - `DATA_CACHE_DIR`
  - `CVM_ITR_BASE_URL`
  - `SENTIMENT_*` flags (enable/disable and tune sentiment feature)
- **SQLite only** (`modernc.org/sqlite` — pure Go, no CGO). Do not introduce CGO or Postgres dependencies without discussion.
- **Schema changes**: Add new `CREATE TABLE IF NOT EXISTS` or `ALTER TABLE` statements inside the migration function in `internal/db/db.go`. There is no external migration tool.
- **Test style**: Table-driven tests, mock HTTP servers via `net/http/httptest`. See `sentiment_test.go` for the established pattern.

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

Managed automatically by Go migrations in `internal/db/db.go`. Tables:

| Table | Purpose |
|-------|---------|
| `assets` | Ticker, asset type (stock/FII/ETF…), currency |
| `positions` | Holdings: quantity, average price, broker, import source |
| `asset_metadata` | Company name, tax ID (CNPJ) |
| `import_jobs` | Async job tracking (status: pending/running/done/error) |
| `sentiment_snapshots` | Cached sentiment scores with TTL |
| `sentiment_sources` | Individual data points feeding a snapshot |
| `sentiment_refresh_log` | Audit trail for sentiment refreshes |
| `positions.avg_price_manual` | User-entered average price; `upsertHoldings` keeps it over the source's value |
| `dismissed_removed_positions` | Removed positions the user dismissed (ticker + dismissed snapshot date) |
| `position_snapshots` | One row per position per day (BRT), written after each successful sync; feeds the growth chart |
| `fixed_income_lots` | One row per Pluggy fixed-income/government-bond investment (incl. withdrawn), written on every successful Pluggy positions sync (a missing balance is stored as 0); never deleted for being missing from a response |
| `pluggy_items` | Pluggy items as last checked (created, filled by later PRs) |
| `accounts` | Pluggy accounts (created, filled by later PRs) |
| `transactions` | Pluggy bank/card transactions (created, filled by later PRs) |
| `transaction_overrides` | User category overrides for transactions (created, filled by later PRs) |
| `credit_card_bills` | Pluggy credit-card bills (created, filled by later PRs) |

Reference DDL for the original PostgreSQL design is in `database/init.sql` (not used at runtime).

---

## API Endpoints (backend)

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/portfolio` | Aggregated portfolio summary |
| `GET` | `/positions` | All current positions |
| `GET` | `/portfolio/history` | Daily portfolio value, invested amount, and value by asset type (`?days=N` optional) |
| `GET` | `/portfolio/import-jobs/latest` | Latest import job status |
| `POST` | `/portfolio/import-ibkr` | IBKR Flex Query sync (202) |
| `GET` | `/portfolio/monte-carlo` | Run Monte Carlo simulation |
| `GET` | `/portfolio/sentiment` | Sentiment analysis snapshot |
| `GET` | `/portfolio/results` | Quarterly earnings results |
| `POST` | `/portfolio/import-pluggy` | Open Finance sync via Meu Pluggy (202); also removes leftover `source='b3'` positions |
| `POST` | `/portfolio/import-pluggy-accounts` | Pluggy accounts, transactions and bills sync (202 + job; 400 not configured; 409 while a `pluggy_accounts` job is running and younger than 5 min) |
| `GET` | `/portfolio/pluggy/preview` | Mapped Pluggy holdings without writing (`?raw=1` adds the raw API payload) |
| `GET` | `/accounts` | Synced Pluggy accounts of configured items (`?all=1` exactly also includes items no longer configured; each account has a `configured` flag; empty dates and missing amounts are `null`) |
| `GET` | `/transactions` | Synced Pluggy transactions of configured items (`?all=1` exactly also includes items no longer configured). Query: `from`/`to` inclusive BRT `YYYY-MM-DD`; `account_id` exact; `category` exact, matches the effective category (override, else Pluggy category); `status` POSTED or PENDING (case-insensitive); `page` ≥ 1 (default 1); `page_size` ≥ 1 (default 100, clamped to 500). Returns `{items,total,page,page_size}`, sorted by date DESC, id DESC; `total` counts all matching rows. An invalid or empty parameter, or `from` after `to`, returns 400. Amounts are as stored: bank and card DEBIT have opposite signs (bank DEBIT is negative, card DEBIT is positive) |
| `PATCH` | `/positions/{ticker}/avg-price` | Set a manual average price that syncs keep (`{"avg_price": null}` clears it) |
| `GET` | `/positions/removed` | Positions held in a daily snapshot within the last 14 days that are no longer held |
| `POST` | `/positions/{ticker}/restore` | Re-create a removed position from its latest snapshot (204; 404 no snapshot; 409 still held) |
| `POST` | `/positions/{ticker}/dismiss-removed` | Hide a removed position from the list (204; 404 if not listed); it reappears only if removed again later |
| `DELETE` | `/positions/{ticker}` | Remove a held position on request (204; 404); also hidden from "Recently removed". A sync that still reports it adds it back |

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
```

### Open Finance sync (Pluggy)

The only source for Brazilian holdings (the B3 browser sync was removed). The user connects brokers at meu.pluggy.ai; a dashboard.pluggy.ai app connects to them through the **MeuPluggy connector (id 200)**. On the free plan items can only be created through the Pluggy Connect widget, and `GET /v2/items` lists an app's items. Equities come back without cost basis (`amountOriginal` null), so the closing price is used as the average price unless the user sets one manually. Treasury bonds are mapped to `TD<INDEXER><YEAR>` tickers so quotes and history keep working. Other fixed income (CDB, RDB, LCI, LCA…) becomes asset type `fixed_income`, held as **one unit per product + issuer**: all deposits/maturities of e.g. "CDB - NU FINANCEIRA" are summed (cost = Σ `amountOriginal` or balance, value = Σ current `balance`). Rows from earlier mappings that the sync no longer reports (legacy `other` fixed income, per-deposit `fixed_income` tickers prefixed by the grouped ticker) are replaced automatically, without showing in "Recently removed". Pluggy's unit prices are stored in `asset_quotes` on import (`HoldingPayload.LastPrice`); they value assets without a market quote (`fixed_income`, `fund`) and are the fallback for the rest.

**Removal rule:** a Pluggy sync never deletes a position just because it is missing from the response. It removes a position only when Pluggy marks it `TOTAL_WITHDRAWAL` **and** that investment has a `SELL` transaction in the last 60 days. Open Finance feeds have reported held Tesouro bonds as withdrawn with no sale. Kept, unconfirmed and skipped positions are listed in the job detail, and anything removed can be restored from the dashboard's "Recently removed" card.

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
