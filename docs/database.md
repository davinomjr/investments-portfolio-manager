# Database schema (SQLite)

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
