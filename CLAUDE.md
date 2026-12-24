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

Managed automatically by Go migrations in `internal/db/db.go`. Tables:

| Table | Purpose |
|-------|---------|
| `assets` | Ticker, asset type (stock/FII/ETF…), currency |
| `positions` | Holdings: quantity, average price, broker, import source |
| `asset_metadata` | Company name, tax ID (CNPJ) |
| `import_jobs` | Async job tracking (status: pending/running/done/error) |
| `positions.avg_price_manual` | User-entered average price; `upsertHoldings` keeps it over the source's value |
| `dismissed_removed_positions` | Removed positions the user dismissed (ticker + dismissed snapshot date) |
| `position_snapshots` | One row per position per day (BRT), written after each successful sync; feeds the growth chart |
| `fixed_income_lots` | One row per Pluggy fixed-income/government-bond investment (incl. withdrawn), written on every successful Pluggy positions sync (a missing balance is stored as 0); never deleted for being missing from a response |
| `pluggy_items` | Pluggy items as last checked by the accounts sync: status, dates, and `health_error` (our own message, never a response body). When both are set, `health_error` overrides `status`: a failed check keeps the last good status and dates |
| `accounts` | Synced Pluggy bank and card accounts (no account number, owner or tax number is stored). `history_complete_at` is set once a full-history fetch finished and gates the windowed fetches |
| `transactions` | Synced Pluggy bank/card transactions (amounts and types as sent, dates in BRT, descriptions masked, `own_transfer` flag) |
| `transaction_overrides` | User category overrides, keyed by transaction id with no foreign key, so deleting a stale PENDING transaction never removes its override |
| `credit_card_bills` | Synced Pluggy credit-card bills (due and closing date in BRT) |
| `cashflow_categories` | Seed categories (name, kind spending or income), loaded from the embedded seed file; the loader replaces these rows on every start |
| `cashflow_category_map` | One row per Pluggy category id: its class from a closed set and, for spending and income, the owner category |
| `cashflow_owner_categories` | Categories the owner creates (name, created_at); always spending; the seed loader never touches them |
| `cashflow_category_kinds` | View over seed and owner categories, one row per name (seed kind wins); every reader of category names uses it, never the two tables directly |
| `cashflow_rules` | Owner description rules: position (higher wins), match, account type, direction, class, category, move type, revision; listed by position, then id |
| `cashflow_meta` | Key/value store for cash flow bookkeeping (a hash of the source configuration, never identifiers) |
| `cashflow_provider_activation` | One row (id 1) while the provider account is on: its item id, when it was turned on and when it became ready. Deleted on a start with it off; a new item id or a switch back on clears that item's `history_complete_at` |
| `fx_rates` | Daily dollar buy rates from the Central Bank PTAX service: `currency`, BRT `date`, `buy` as exact decimal text; a stored rate is never overwritten |
| `fx_rate_coverage` | Per currency, `first_day` asked for and `last_day` = the newest rate returned (never the day asked); the next fetch starts after it |

Cash flow also adds `accounts.last_complete_fetch_at` (set on every successful transactions fetch, full or windowed; for the provider account only, a value older than the 60-day window forces a full fetch), `transactions.source_class` (the income source class derived at sync time, `''` when unknown), `accounts.history_first_complete_at` (first completed full-history fetch, never cleared; filled from `history_complete_at` at startup where it is still NULL) and the nullable override columns `month_offset`, `kind`, `reviewed` and `move_type` (NULL when untyped). `transaction_overrides.category` stays `NOT NULL`, with `''` meaning not set.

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
| `GET` | `/fiis/latest-results` | Metrics for held FIIs (Fundamentus scrape plus quotes) |
| `POST` | `/portfolio/import-pluggy` | Open Finance sync via Meu Pluggy (202); also removes leftover `source='b3'` positions |
| `POST` | `/portfolio/import-pluggy-accounts` | Pluggy accounts, transactions and bills sync (202 + job; 400 not configured; 409 while a `pluggy_accounts` job is running and younger than 5 min) |
| `GET` | `/portfolio/pluggy/preview` | Mapped Pluggy holdings without writing (`?raw=1` adds the raw API payload) |
| `GET` | `/accounts` | Synced Pluggy accounts of configured items (`?all=1` exactly also includes items no longer configured; each account has a `configured` flag; empty dates and missing amounts are `null`) |
| `GET` | `/transactions` | Synced Pluggy transactions of configured items (`?all=1` exactly also includes items no longer configured). Query: `from`/`to` inclusive BRT `YYYY-MM-DD`; `account_id` exact; `category` exact, matches the effective category (override, else Pluggy category); `status` POSTED or PENDING (case-insensitive); `page` ≥ 1 (default 1); `page_size` ≥ 1 (default 100, clamped to 500). Returns `{items,total,page,page_size}`, sorted by date DESC, id DESC; `total` counts all matching rows. An invalid or empty parameter, or `from` after `to`, returns 400. Amounts are as stored: bank and card DEBIT have opposite signs (bank DEBIT is negative, card DEBIT is positive) |
| `GET` | `/cashflow/summary` | Authenticated cash flow summary of configured items (sync and item status, this month so far (with `invested_applied_cents` and `invested_redeemed_cents`, the real-investment applications and redemptions through the same day cut as `invested_net`, so applied minus redeemed equals it), `salary_cents`, `rsu_cents` and `other_income_cents` (the income figure's three source groups through the same day cut; the rest of the income figure is other categories), 12 months, month review, category trends, committed rows, liquidity and reserve, card bills, review counts, moves, warnings, observability counts, outputs for the investment plan, `override_categories` (the spending and income category names an override may use), and `rules`: per stored description rule in newest-first order, `id`, `match` (its text, authenticated responses only), `applied`, `changed` and `skipped` (rows the rule would decide but for a category-only edit) row counts over all months; `rules_import` (`failed`, and `rule`: the 1-based rule that failed validation at startup, 0 when none is named), which drives the red banner on `/cashflow` when the startup import of `CASHFLOW_RULES` failed; warnings name a rule by its match text, never its id; the only rule warning is `rule_skipped` for a stored rule the validator refuses, so a rule that matches or changes no rows gets none, and the Rules page shows why; while the provider account is active, the provider warnings `provider_rsu_stale` (no RSU marker match for 100 days, also when none ever matched), `provider_rate_missing` (rows without a rate), `provider_conversion_unmatched` (conversions older than 5 days with no bank credit of the same amount within 5 days, one credit each, only inside bank history) and `provider_double_count` (provider-side bank rows whose manual kind is not an own transfer or an untyped move) carry counts only, never ids, markers, descriptions or amounts); money as integer centavos (`_cents` fields); the response fails with a fixed-text 500 if conservation breaks |
| `GET` | `/cashflow/transactions` | Authenticated row-level cash flow drill-down, filters `month` (YYYY-MM), `rule_id` (the rows that stored rule decides, in every month; an empty value is 400 `invalid rule_id`, an unknown id is 404 `rule not found`, a skipped rule decides no rows), `category`, `bucket`, `through_day` (1 to 31, effective day up to it), `double_count` (only `1`: the rows the `provider_double_count` warning counts, in every month; any other value is 400 `invalid double_count`), `sub` (one of the move or investment subs the classifier returns: own_transfer, other_manual, card_payment, investment_tax, automatic_sweep, liquidity_in, liquidity_out, investment_in, investment_out; anything else, empty included, is 400 `invalid sub`), paging `page` and `page_size` (default 100, max 500); an invalid or empty parameter gives 400; `month` filters on the effective month; order is date descending; items carry the classification, any override `natural_kind` (the kind without the owner's override and without description rules) and `rule_id` (the id of the description rule that decided the row, or null), `rule_match` (that rule's match text, or null, shown in the row tag); each item also carries `move_types` (the move types the row can take, from `card_payment`, `own_transfer`, `investment`; empty when none), `card_purchase` (true for a card debit, the only move that may stay untyped) and `override.move_type` (the stored type, or null when untyped); money as integer centavos; a dollar row of the provider account also carries `dollar_cents` (its dollar amount, signed, even without a rate), `rate` (the stored buy rate, absent when none) and `rate_provisional` (true until a rate dated on or after its day is stored), all absent otherwise |
| `GET` | `/cashflow/rules` | Authenticated list for the Rules page: `rules`, newest first, each with `id`, `match` (authenticated responses only), `account_type`, `direction`, `class`, `category`, `move_type`, `count` and `last_match_date` over all months, `revision`, `editable` (the form can express it), `invalid_reason` (a fixed reason when the validator skips the rule, else null) and `facts` (null for an invalid rule; else integers `fits`, `decided`, `edited`, `protected`, `future`, `newer` over all months, where `fits` = `decided` + the four below: rows the rule matches by account type, direction and text; each row it does not decide counts once, under the first of `edited` (by hand), `protected` (income source or own account), `future` (dated after today) or `newer` (a newer rule decides it)), and `not_needed` (boolean: the rule decides at least one row and removing only this rule gives every row it decides, and every committed row it fits compared as posted, the same bucket, sub, category and review reason); `owner_categories` (`name`, `in_use`); `imported` and `rules_import` (the startup import status). A failed read is a 500 with fixed text |
| `POST` | `/cashflow/rules` | Authenticated create of a page rule (201 with `rule` and `counts`). Body: `match`, `account_type`, optional `direction`, `result` (`class`, `category`, `move_type`), optional `new_category`, `transaction_id` and `month_offset` (-1 to 1, only with `transaction_id`; absent keeps the row's offset, 0 or null clears it). Unknown and repeated keys are 400. One SQL transaction under `BEGIN IMMEDIATE`: the category, the rule (newest), and with `transaction_id` the row's category, kind, move type and `reviewed` cleared and the month offset set. With `transaction_id` the new rule must take the row, or 400 and nothing is written. A row with a reason (the preview's `transaction_reason`) is refused with 400 "rule does not apply to this transaction" before the rule is checked; a wrong account type or direction is "invalid rule". Fixed texts: "invalid rule", "invalid category name" (400), "category already exists" (409), "rule does not apply to this transaction" (400), "transaction not found" (404). The result shapes are those the form offers (`CashflowRuleEditable`). Match text is in the body only |
| `POST` | `/cashflow/rules/preview` | Authenticated preview of a create, an edit or a delete (optional `page` and `page_size` query, default 100, max 500). The body is the create body, or with `rule_id` an edit (the create fields without `transaction_id` or `month_offset`; the rule keeps its place), or `{"rule_id"}` alone for a delete. No `revision`: the save checks it, the preview does not. Writes nothing and takes no write lock. Returns `matches` and `total` (rows of the account type the match text reaches; for a delete, the rows the rule decides), `changed` and `changed_months`, `keep_manual_edit` (matching rows a kind or existing category keeps), `transaction_decided` (null without `transaction_id`; false means the save would be refused, and then `changed`, `changed_months`, `months` and the rows' `changed` are zero or false), `months` (per changed month: spending, Invested and Into Liquidity before and after, in integer centavos), `rows` (rows the draft text matches, newest first, with `changed`, `manual_edit`, and the outcome before and after (each outcome has `bucket`, `sub` (the move or investment type, else empty), `category` and `month`); a row an edit or delete releases is counted in `changed` but not listed), `overlap` (create and edit, all zero when the save would be refused: `also_matched_older_rows` counts rows the saved rule decides that an older rule also matches, `also_matched_older_rules` the distinct older rules that match them; `newer_rules_win` and `newer_rules_win_rows` count the newer rules that decide rows it reaches, and those rows, which are not counted as changing) and `delete` (delete only: `to_original` and `to_older_rule`, the rows the rule decides that go back to no rule or to an older one; manual edits stay). The draft is classified with the same function as the page: the named row loses its manual edit and takes the draft month offset, and a new category counts as stored. Refusals match the save (400 "invalid rule", "invalid category name"; 409 "category already exists"; 404 "transaction not found", "rule not found"); match text is in the body only. With `transaction_id` a create preview may omit `match` and `result`. When the row cannot take the draft (income source, own account, a row whose own description is under 3 characters, card purchase given a move, no result) it answers 200 with `transaction_reason` (the fixed text; the save refuses with "rule does not apply to this transaction"); when the draft resolves, its matching rows are still counted, without applying it. A typed text under 3 characters is "invalid rule", not a reason. A draft with no text gets `suggested_match` (the description piece matching the fewest rows of its account type and direction, counted after folding; never logged), except on a row with a too-short description, which gets no suggestion; match text is in the body only, never in a URL or a log |
| `PUT` | `/cashflow/rules/{id}` | Authenticated edit of a stored rule. Body: the create fields (`match`, `account_type`, optional `direction`, `result`, optional `new_category`) and a required integer `revision`; unknown and repeated keys are 400. The rule keeps its position. 200 with the rule and its counts. 409 `rule changed` for a stale revision, 404 `rule not found`, and 400 `invalid rule` for an invalid field or a stored rule the form cannot express (such rules are view and delete only), with nothing written. Match text is in the body only |
| `DELETE` | `/cashflow/rules/{id}` | Authenticated delete of any stored rule, including one the validator skips. Body: a required integer `revision` (missing or invalid is 400 `invalid rule`). 204 with no body; 409 `rule changed` for a stale revision, 404 `rule not found`. Rows it decided return to their classification without it, or to an older matching rule; manual edits stay |
| `GET` | `/cashflow/search` | Authenticated search across all months, required `q` (not blank, at most 200 decoded UTF-8 bytes and 20 terms; otherwise 400 `invalid q`, never echoed); terms are whitespace-separated and all must match: a folded description fragment, or a whole-reais amount in pt-BR shape (`4350`, `4.350`, `4.350,10`) against the BRL amount of either sign; paging `page` and `page_size` (default 100, max 500); order is date descending; items are the transaction fields as on `/cashflow/transactions` |
| `GET` | `/cashflow/review` | Authenticated To Review queue, optional `reason` (bank_transfers, uncategorized, exchange, own_account_elsewhere; absent is the whole queue; empty or unknown gives 400), paging `page` and `page_size` (default 100, max 500); `total` for a reason equals `review.by_reason[reason]` of the summary; items are the transaction fields plus `reason` (the queue reason, the rule reason without the kind override, which is what the filter matches; the transaction's `review_reason` is its current reason); order is date descending |
| `DELETE` | `/cashflow/categories` | Authenticated delete of an owner category. Body: `name` (required, never in the URL; a blank, missing or extra key is 400 `invalid category name`). Seed categories and names that are not owner categories answer 404 `category not found`. 409 `category is in use` while any override of an existing transaction or any stored rule, skipped ones included, names it; overrides of vanished transactions do not count. The in-use check and the delete run under `BEGIN IMMEDIATE` (204, no body) |
| `PATCH` | `/transactions/{id}/override` | Authenticated partial update of one transaction's owner override: an absent field is unchanged, `null` clears it; fields `category`, `new_category` (spending only, a new owner category stored in the same SQL transaction as the override; 409 "category already exists", 400 "invalid category name", never with a different `category`; a refused patch creates nothing), `month_offset` (-1, 0 or 1), `kind` (spending, income, move, investment_income), `reviewed` (true or null; false un-reviews), `move_type` (card_payment, own_transfer or investment; null clears it). A move needs a type unless the row is a card debit, and a type is valid only on a move the row takes: own_transfer and investment on a bank row, card_payment on a bank row or a card credit. 400 with a fixed `detail` for an invalid value, a category that does not fit the kind, a move type the patch or row does not allow (`invalid override`), or a body that is not a JSON object of these keys (over 4 KiB included); 404 for an unknown id; a write that clears every field removes the row; returns the transaction, `override` null when removed. A not-counted row stays in To Review until it has a kind; `reviewed: true` also drops a stored category that no longer fits, unless a description rule would then decide the row (400 "reviewed needs a kind", nothing written) |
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
