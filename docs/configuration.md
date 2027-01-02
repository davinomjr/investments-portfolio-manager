# Backend configuration

Environment variables, read in `internal/config/config.go`:

- `ADDR` (default `127.0.0.1:8000`)
- `DATABASE_URL` (default `../database/portfolio.db`)
- `WORKER_DIR`, `WORKER_PYTHON`, `WORKER_MODULE`
- `DATA_CACHE_DIR`
- `AUTH_JWT_SECRET` (required, at least 32 bytes): the API refuses to start when it is missing or shorter, before it creates the cache folder or opens the database. The value is used exactly as set, spaces included. Create one with `openssl rand -hex 32` (64 characters). Changing it signs out every session and forgets every known device. Fake data made before this rule has a short secret: remove `database/cashflow-fake.db` and `database/cashflow-fake.env`, then run `make cashflow-fake-db` again.
- `AUTH_COOKIE_SECURE` (default on): the session and device cookies carry `Secure`. Only `false`, `0`, `no` or `off` turn it off; unset and any other value, including a typo, keep it on. Some browsers refuse `Secure` cookies from `http://` even on localhost, so the setting is for local development over plain HTTP only. Never set it in production. `make cashflow-fake-db` writes `false` into the env file.
- `CASHFLOW_*` (all optional; comma separated lists, absent means off): `CASHFLOW_SALARY_ISPBS`, `CASHFLOW_PROVIDER_COMPANY_IDS` (14 digits each), `CASHFLOW_PROVIDER_ISPBS`, `CASHFLOW_MARKETPLACE_ISPBS`, `CASHFLOW_CONNECTED_ISPBS` (8 digits each), `CASHFLOW_LIQUIDITY_TICKERS`, `CASHFLOW_LIQUIDITY_MARKERS`, `CASHFLOW_RESERVE_BRL` (a number above zero, no default), the provider account trio `CASHFLOW_PROVIDER_ITEM_ID`, `CASHFLOW_PROVIDER_RSU_MARKERS` and `CASHFLOW_PROVIDER_BROKER_MARKERS` (all three or none: one or two stop startup naming only the missing variable; never in the source fingerprint; configured and listed holds the item out whole and shows warning `provider_item_not_ready` until it is ready, configured but not listed is off and shows warning `provider_item_not_listed`), and `CASHFLOW_RULES` (a JSON array of `{id, match, account_type, direction?, class?, category?}`; parsed and validated at startup, then imported once into `cashflow_rules` after migration; the page reads the stored rules on every request, newest first, and the first matching rule decides a row that no committed step, manual edit (a kind override, or a category that exists), income source, provider-W debit or own-account row has decided; keys are exact and null is rejected). The variable is read only by that import, so later edits to it change nothing. A malformed value does not stop startup: the import stores nothing and sets no marker, so the next start tries again, and `/cashflow` shows a red banner (`rules_import`) saying the rules are not applied; it names a rule number only for a validation failure, never for a database or parse error. The startup log gives the number of skipped stored rules, never their text. The log names the variable and the 1-based rule index, never the rule text. In `backend/.env` single-quote the whole value, because the Makefile sources the file through the shell: `CASHFLOW_RULES='[{"id":"..."}]'`. In Railway enter the raw JSON with no quotes. A malformed value in any other `CASHFLOW_*` variable stops startup with a message naming only the variable. Inside a single-quoted `backend/.env` value, write an apostrophe in a match as `\u0027` (the JSON escape), because the shell would end the quote at a literal one. Real values live in `.env` and Railway, never in the repo; check a change with a local start before setting Railway, because until the first successful import a malformed Railway value leaves production without the variable rules; after that, stored rules keep applying and the variable is read only by the import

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

### MCP connector key (`MCP_KEY_SHA256`)

The connector at `/mcp` is off until this variable holds the SHA-256 of a key, as 64 hex characters. Unset or malformed, every method gets 404; a malformed value logs one line naming the variable, never its value, and startup goes on.

- Create the key: `openssl rand -hex 32`. Keep the key in your password manager; the server never stores it.
- Hash it without putting the key in the shell history: `read -rs KEY`, then `printf '%s' "$KEY" | shasum -a 256 | cut -d' ' -f1`, then `unset KEY`. Use `printf`, not `echo`: the trailing newline from `echo` gives a hash that never matches.
- Put the hash in `MCP_KEY_SHA256` in Railway. Changing or removing it needs a redeploy, and the change takes effect when the redeploy finishes.
- Replace the key every 6 months, or at once after a suspected leak.
- In claude.ai, the connector may need to be removed and added again after a key change. If its form does not add `Bearer ` for you, type `Bearer ` before the key.
### MCP tools

Every tool is read-only. Each section lists the tool's arguments; a default of `none` means the argument has none, so leave it out for the first page. `next` is the value a result gives when more rows follow: pass it back with the same other arguments.

At most two tool calls run at once across all tools; a call that waits 60 seconds for a free place gets the time-limit answer without running.

#### `check_connection`

Takes no arguments. Returns the status and today's date in Brazil time.

#### `get_cash_flow_overview`

Takes no arguments. Returns this month so far, the last 12 months (income by source, spending, surplus, savings rate, invested, liquidity), the page's average spending and the review average spending with the months each uses, the emergency reserve, and the sync status with the date the data stops at. A month with `full` false is incomplete.

#### `get_spending_by_category`

Takes no arguments. Returns each of the last 6 full months by category, the page's average, the review average and this month so far.

#### `get_commitments`

| Argument | Default | Meaning |
|---|---|---|
| `next` | none | The `next` value of an earlier result, to get the following rows. |

#### `list_transactions`

Every argument is optional and filters combine. A result lists transactions, newest first, with totals.

| Argument | Default | Meaning |
|---|---|---|
| `month` | none; with no `month`, `from` or `to`, every stored month is covered | The month a row counts in (`YYYY-MM`). Cannot be used with `from` or `to`. |
| `from` | none | The first effective date to include (`YYYY-MM-DD`, included). |
| `to` | none | The last effective date to include (`YYYY-MM-DD`, included). |
| `category` | none | A category name, exactly as the rows show it. |
| `bucket` | none | One of `income`, `spending`, `move`, `investment_income`, `not_counted_yet`, `committed`. |
| `account` | none | An account or card name, exactly as the rows show it. |
| `min_amount` | none | A minimum in reais that ignores the sign, so it finds money out and in. `0` is the same as leaving it out. |
| `text` | none | Words that every row must match, by part of a word, ignoring case and accents. At most 20 words and 200 bytes. |
| `next` | none | The `next` value of an earlier result, to get the following rows. |

#### `get_positions`

A fund, fixed income or other holding's ticker is built from its name: one with no usable name, or with no asset row, shows `UNNAMED`, or `UNNAMED (n)` when there are several.

| Argument | Default | Meaning |
|---|---|---|
| `next` | none | The `next` value of an earlier result, to get the following rows. |

#### `get_fixed_income_lots`

| Argument | Default | Meaning |
|---|---|---|
| `next` | none | The `next` value of an earlier result, to get the following rows. |

#### `get_portfolio_history`

A fund, fixed income or other holding's ticker is built from its name: one with no usable name, or with no asset row, shows `UNNAMED`, or `UNNAMED (n)` when there are several.

| Argument | Default | Meaning |
|---|---|---|
| `from` | the first day of the month 11 months before the month of `to` | The first day to include (`YYYY-MM-DD`, included). |
| `to` | today in Brazil time | The last day to include (`YYYY-MM-DD`, included). |
| `interval` | `monthly` | `monthly` gives the last stored day of each month in the range; `daily` gives every stored day. |
| `next` | none | The `next` value of an earlier result, to get the following rows. |
