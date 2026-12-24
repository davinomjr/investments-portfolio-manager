package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

func OpenSQLite(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	database, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	database.SetMaxOpenConns(1)
	pragmas := []string{
		"PRAGMA foreign_keys = ON;",
		"PRAGMA journal_mode = WAL;",
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA synchronous = NORMAL;",
	}
	for _, stmt := range pragmas {
		if _, err := database.Exec(stmt); err != nil {
			_ = database.Close()
			return nil, fmt.Errorf("sqlite pragma failed: %w", err)
		}
	}
	return database, nil
}

func Migrate(database *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS assets (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			ticker TEXT NOT NULL UNIQUE,
			asset_type TEXT NOT NULL,
			currency TEXT NOT NULL DEFAULT 'BRL'
		);`,
		`CREATE TABLE IF NOT EXISTS positions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			user_id INTEGER NOT NULL,
			asset_id INTEGER NOT NULL,
			quantity REAL NOT NULL,
			avg_price REAL NOT NULL,
			broker TEXT,
			source TEXT NOT NULL DEFAULT 'b3',
			last_updated TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(user_id, asset_id),
			FOREIGN KEY(asset_id) REFERENCES assets(id)
		);`,
		`CREATE TABLE IF NOT EXISTS asset_metadata (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			asset_id INTEGER NOT NULL UNIQUE,
			company_name TEXT,
			tax_id TEXT,
			last_updated TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY(asset_id) REFERENCES assets(id)
		);`,
		`CREATE TABLE IF NOT EXISTS import_jobs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			source TEXT NOT NULL DEFAULT 'b3',
			status TEXT NOT NULL DEFAULT 'queued',
			detail TEXT,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		);`,
		`ALTER TABLE positions ADD COLUMN hidden INTEGER NOT NULL DEFAULT 0;`,
		// User-entered average price; when set, syncs keep it instead of the
		// source's value (Open Finance doesn't report cost basis for equities).
		`ALTER TABLE positions ADD COLUMN avg_price_manual REAL;`,
		`CREATE TABLE IF NOT EXISTS asset_quotes (
			asset_id INTEGER PRIMARY KEY,
			last_price REAL NOT NULL,
			previous_close REAL,
			currency TEXT NOT NULL DEFAULT 'BRL',
			fetched_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY(asset_id) REFERENCES assets(id) ON DELETE CASCADE
		);`,
		// Removed positions the user chose not to restore. last_seen is the
		// snapshot date that was dismissed; a later removal shows again.
		`CREATE TABLE IF NOT EXISTS dismissed_removed_positions (
			ticker TEXT PRIMARY KEY,
			last_seen TEXT NOT NULL,
			dismissed_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS position_snapshots (
			snapshot_date TEXT NOT NULL,
			ticker TEXT NOT NULL,
			asset_type TEXT NOT NULL,
			currency TEXT NOT NULL DEFAULT 'BRL',
			quantity REAL NOT NULL,
			avg_price REAL NOT NULL,
			last_price REAL,
			cost_basis_brl REAL NOT NULL,
			market_value_brl REAL NOT NULL,
			quote_status TEXT NOT NULL,
			captured_at TEXT NOT NULL,
			PRIMARY KEY(snapshot_date, ticker)
		);`,
		// Open Finance items as last checked by the accounts sync. health_error
		// is our own message (status codes), never a response body. Nullable
		// columns, health_error included, are written '' when absent, so readers
		// treat '' as absent.
		`CREATE TABLE IF NOT EXISTS pluggy_items (
			item_id TEXT PRIMARY KEY,
			connector_name TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT '',
			execution_status TEXT NOT NULL DEFAULT '',
			last_updated_at TEXT,
			consent_expires_at TEXT,
			next_auto_sync_at TEXT,
			health_error TEXT,
			checked_at TEXT NOT NULL
		);`,
		// No number/owner/tax number on purpose: the repo is public and those
		// are personal data.
		// currency defaults to 'BRL'; the sync stores '' when Pluggy sends none, and readers read '' as BRL.
		// balance_due_date, balance_close_date and updated_at are written '' when
		// absent; balance, credit_limit, available_credit_limit and minimum_payment are NULL.
		// history_complete_at is set by the transactions sync, never this upsert.
		`CREATE TABLE IF NOT EXISTS accounts (
			id TEXT PRIMARY KEY,
			item_id TEXT NOT NULL,
			type TEXT NOT NULL,
			subtype TEXT NOT NULL DEFAULT '',
			name TEXT NOT NULL DEFAULT '',
			marketing_name TEXT NOT NULL DEFAULT '',
			currency TEXT NOT NULL DEFAULT 'BRL',
			balance REAL,
			credit_limit REAL,
			available_credit_limit REAL,
			balance_due_date TEXT,
			balance_close_date TEXT,
			minimum_payment REAL,
			updated_at TEXT,
			synced_at TEXT NOT NULL,
			history_complete_at TEXT
		);`,
		`CREATE INDEX IF NOT EXISTS idx_accounts_item ON accounts(item_id);`,
		// Transactions synced from Pluggy. No foreign key on account_id so
		// sync order doesn't matter; date is BRT YYYY-MM-DD, updated_at is
		// Pluggy's time and synced_at is our run stamp: UTC RFC3339 with whole
		// seconds, because the PENDING cleanup compares it as text.
		// Optional text columns hold '' when Pluggy sends none; readers treat '' as absent.
		// updated_at, amount_account_currency and the installment counts: NULL when absent.
		`CREATE TABLE IF NOT EXISTS transactions (
			id TEXT PRIMARY KEY,
			account_id TEXT NOT NULL,
			date TEXT NOT NULL,
			purchase_date TEXT NOT NULL DEFAULT '',
			bill_post_date TEXT NOT NULL DEFAULT '',
			bill_forecast_month TEXT NOT NULL DEFAULT '',
			description TEXT NOT NULL DEFAULT '',
			description_raw TEXT NOT NULL DEFAULT '',
			amount REAL NOT NULL,
			amount_account_currency REAL,
			currency TEXT NOT NULL DEFAULT 'BRL',
			type TEXT NOT NULL,
			status TEXT NOT NULL,
			pluggy_category TEXT NOT NULL DEFAULT '',
			pluggy_category_id TEXT NOT NULL DEFAULT '',
			installment_number INTEGER,
			total_installments INTEGER,
			bill_id TEXT NOT NULL DEFAULT '',
			own_transfer INTEGER NOT NULL DEFAULT 0 CHECK (own_transfer IN (0,1)),
			payment_method TEXT NOT NULL DEFAULT '',
			payee_mcc TEXT NOT NULL DEFAULT '',
			operation_type TEXT NOT NULL DEFAULT '',
			updated_at TEXT,
			synced_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_transactions_account_date ON transactions(account_id, date);`,
		`CREATE INDEX IF NOT EXISTS idx_transactions_date ON transactions(date);`,
		// Removes the sort for GET /transactions' ORDER BY date DESC, id DESC when all=1
		// (no item scope). The default scope uses idx_transactions_account_date and sorts.
		`CREATE INDEX IF NOT EXISTS idx_transactions_date_id ON transactions(date, id);`,
		// User category overrides. No foreign key (and no cascade) to
		// transactions: deleting a stale PENDING transaction must never
		// delete its override.
		`CREATE TABLE IF NOT EXISTS transaction_overrides (
			transaction_id TEXT PRIMARY KEY,
			category TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		// Card bills. due_date and closing_date are BRT YYYY-MM-DD, like
		// transactions.date, and '' when absent. synced_at is UTC RFC3339 with
		// whole seconds. updated_at, total_amount and minimum_payment are NULL when absent.
		`CREATE TABLE IF NOT EXISTS credit_card_bills (
			id TEXT PRIMARY KEY,
			account_id TEXT NOT NULL,
			due_date TEXT NOT NULL DEFAULT '',
			closing_date TEXT NOT NULL DEFAULT '',
			total_amount REAL,
			minimum_payment REAL,
			currency TEXT NOT NULL DEFAULT 'BRL',
			updated_at TEXT,
			synced_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_credit_card_bills_account ON credit_card_bills(account_id);`,
		// Fixed-income lots as last synced from Pluggy: one row per investment id,
		// never deleted when missing from a response. No FK on item_id, so sync order is free.
		// Text columns are NOT NULL DEFAULT '' (sync models use plain strings): never bind NULL.
		// Exceptions: updated_at is NULL when Pluggy sends nothing; balance is 0, not NULL.
		// Dates are the strings Pluggy sends; synced_at is UTC RFC3339 with whole seconds.
		// amount_original, amount, taxes, taxes2, rate and fixed_annual_rate are NULL when absent.
		`CREATE TABLE IF NOT EXISTS fixed_income_lots (
			id TEXT PRIMARY KEY,
			item_id TEXT NOT NULL DEFAULT '',
			position_ticker TEXT NOT NULL DEFAULT '',
			name TEXT NOT NULL DEFAULT '',
			subtype TEXT NOT NULL DEFAULT '',
			issuer TEXT NOT NULL DEFAULT '',
			issue_date TEXT NOT NULL DEFAULT '',
			due_date TEXT NOT NULL DEFAULT '',
			grace_period_date TEXT NOT NULL DEFAULT '',
			amount_original REAL,
			amount REAL,
			balance REAL,
			taxes REAL,
			taxes2 REAL,
			rate REAL,
			rate_type TEXT NOT NULL DEFAULT '',
			fixed_annual_rate REAL,
			status TEXT NOT NULL DEFAULT '',
			updated_at TEXT,
			synced_at TEXT NOT NULL
		);`,
		// Cash flow. Additive only: no table rebuilds.
		`ALTER TABLE transactions ADD COLUMN source_class TEXT NOT NULL DEFAULT '';`,
		// Filled at startup only where still NULL, from history_complete_at.
		// After that, sync owns this column; startup never overwrites it.
		`ALTER TABLE accounts ADD COLUMN history_first_complete_at TEXT;`,
		`UPDATE accounts SET history_first_complete_at = history_complete_at
			WHERE history_first_complete_at IS NULL
			AND history_complete_at IS NOT NULL AND history_complete_at <> '';`,
		// transaction_overrides.category stays NOT NULL on purpose: '' means
		// unset. Rebuilding the table to relax it is not done here.
		`ALTER TABLE transaction_overrides ADD COLUMN month_offset INTEGER;`,
		`ALTER TABLE transaction_overrides ADD COLUMN kind TEXT;`,
		`ALTER TABLE transaction_overrides ADD COLUMN reviewed INTEGER;`,
		`CREATE TABLE IF NOT EXISTS cashflow_categories (
			name TEXT PRIMARY KEY,
			kind TEXT NOT NULL CHECK (kind IN ('spending','income'))
		);`,
		`CREATE TABLE IF NOT EXISTS cashflow_category_map (
			pluggy_category_id TEXT PRIMARY KEY,
			class TEXT NOT NULL CHECK (class IN ('spending','income','card_payment','cash_transfer','generic_transfer','same_person_transfer','exchange','investment_move','automatic_sweep','investment_income','investment_tax')),
			owner_category TEXT NOT NULL DEFAULT ''
		);`,
		`CREATE TABLE IF NOT EXISTS cashflow_meta (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		);`,
		// Owner categories live apart from cashflow_categories, which the seed
		// loader deletes down to its own names on every start.
		`CREATE TABLE IF NOT EXISTS cashflow_owner_categories (
			name TEXT PRIMARY KEY,
			created_at TEXT NOT NULL
		);`,
		// Higher position wins. Later changes to this table are ALTER TABLE only.
		`CREATE TABLE IF NOT EXISTS cashflow_rules (
			id TEXT PRIMARY KEY,
			position INTEGER NOT NULL,
			"match" TEXT NOT NULL,
			account_type TEXT NOT NULL,
			direction TEXT NOT NULL DEFAULT '',
			class TEXT NOT NULL DEFAULT '',
			category TEXT NOT NULL DEFAULT '',
			move_type TEXT NOT NULL DEFAULT '',
			revision INTEGER NOT NULL,
			created_at TEXT NOT NULL
		);`,
		// NULL = untyped. Read only when kind = 'move'.
		`ALTER TABLE transaction_overrides ADD COLUMN move_type TEXT;`,
		// Every reader of category names uses this view, so the seed's kind wins
		// for a name in both tables. Owner categories are always spending.
		// CREATE VIEW IF NOT EXISTS keeps the old definition, so a change here
		// needs DROP VIEW before CREATE VIEW.
		`CREATE VIEW IF NOT EXISTS cashflow_category_kinds AS
			SELECT name, kind FROM cashflow_categories
			UNION ALL
			SELECT name, 'spending' FROM cashflow_owner_categories
			WHERE name NOT IN (SELECT name FROM cashflow_categories);`,
		// Daily buy rates as exact decimal text, never overwritten. Dates are BRT YYYY-MM-DD.
		`CREATE TABLE IF NOT EXISTS fx_rates (
			currency TEXT NOT NULL,
			date TEXT NOT NULL,
			buy TEXT NOT NULL,
			PRIMARY KEY (currency, date)
		);`,
		// Days covered by the fetches. last_day is the newest rate returned, never the day asked for.
		`CREATE TABLE IF NOT EXISTS fx_rate_coverage (
			currency TEXT PRIMARY KEY,
			first_day TEXT NOT NULL,
			last_day TEXT NOT NULL
		);`,
		// One row while the provider account is on: the item it applies to, and when it was turned on and became ready.
		`CREATE TABLE IF NOT EXISTS cashflow_provider_activation (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			item_id TEXT NOT NULL,
			activated_at TEXT NOT NULL,
			ready_at TEXT
		);`,
		// Set when a transactions fetch of the account succeeded, full or windowed. Read only for the provider item.
		`ALTER TABLE accounts ADD COLUMN last_complete_fetch_at TEXT;`,
		// 1 when the item's last execution collected its transactions (UPDATED, and for PARTIAL_SUCCESS the
		// transactions product updated). A completed history is marked only on such a run.
		`ALTER TABLE pluggy_items ADD COLUMN transactions_updated INTEGER NOT NULL DEFAULT 0;`,
	}
	for _, stmt := range stmts {
		if _, err := database.Exec(stmt); err != nil {
			if strings.Contains(stmt, "ALTER TABLE") && strings.Contains(err.Error(), "duplicate column name") {
				continue
			}
			return err
		}
	}
	return loadCashflowSeed(database, cashflowSeedJSON)
}
