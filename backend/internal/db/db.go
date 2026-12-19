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
		`CREATE TABLE IF NOT EXISTS sentiment_snapshots (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			asset_id INTEGER NOT NULL UNIQUE,
			status TEXT NOT NULL,
			score REAL,
			label TEXT,
			confidence REAL,
			trend TEXT,
			source_count INTEGER NOT NULL DEFAULT 0,
			window_start TEXT,
			window_end TEXT,
			last_refreshed_at TEXT,
			expires_at TEXT,
			last_error TEXT,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY(asset_id) REFERENCES assets(id)
		);`,
		`CREATE TABLE IF NOT EXISTS sentiment_sources (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			snapshot_id INTEGER NOT NULL,
			source_type TEXT NOT NULL,
			provider TEXT NOT NULL,
			title TEXT NOT NULL,
			url TEXT NOT NULL,
			published_at TEXT,
			language TEXT,
			excerpt TEXT,
			ticker TEXT NOT NULL,
			company_name TEXT,
			sentiment_score REAL,
			weight REAL NOT NULL,
			signal_tags TEXT,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY(snapshot_id) REFERENCES sentiment_snapshots(id)
		);`,
		`CREATE TABLE IF NOT EXISTS sentiment_refresh_log (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			asset_id INTEGER NOT NULL,
			started_at TEXT NOT NULL,
			finished_at TEXT,
			status TEXT NOT NULL,
			sources_found INTEGER NOT NULL DEFAULT 0,
			error TEXT,
			FOREIGN KEY(asset_id) REFERENCES assets(id)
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
		// is our own message (status codes), never a response body.
		// connector_name, status and execution_status are NOT NULL DEFAULT ''.
		// last_updated_at, consent_expires_at, next_auto_sync_at and health_error
		// are nullable, but the sync never writes NULL there: an absent Pluggy
		// value, and health_error on a healthy check, is stored as '' (the
		// models use plain strings, and a JSON null decodes to ""). No reader
		// of this table exists yet; readers must treat '' as absent. checked_at
		// is NOT NULL. The DEFAULT only applies when a column is left out of an
		// INSERT, so never bind an explicit NULL.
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
		// are personal data. item_id has no foreign key so sync order doesn't
		// matter. subtype, name and marketing_name are NOT NULL DEFAULT ''.
		// currency is NOT NULL DEFAULT 'BRL' and the sync binds 'BRL' when
		// Pluggy sends none. balance_due_date, balance_close_date and updated_at are
		// nullable, but the accounts sync writes '' (not NULL) when Pluggy sends
		// none, and GET /accounts maps '' to absent. balance, credit_limit,
		// available_credit_limit and minimum_payment are NULL when absent.
		// history_complete_at is set by the transactions sync only once a full
		// history fetch finished with every page OK; until then each sync
		// fetches the full history again. The accounts upsert never writes it,
		// so it stays NULL until then.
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
		// seconds, because the PENDING cleanup compares it as text. The optional
		// text columns (purchase_date, bill_post_date, bill_forecast_month,
		// description, description_raw, pluggy_category, pluggy_category_id,
		// bill_id, payment_method, payee_mcc, operation_type) are NOT NULL
		// DEFAULT '' and bound '' when Pluggy sends none; updated_at is nullable
		// and bound NULL when empty. amount_account_currency, installment_number
		// and total_installments are NULL when absent. GET /transactions maps ''
		// and NULL to absent for purchase_date, bill_post_date,
		// bill_forecast_month, bill_id and updated_at.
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
		// Serves GET /transactions' ORDER BY date DESC, id DESC when no item
		// scope is applied (all=1): the planner then scans this index in order
		// and drops the temp B-tree sort. The default configured-items scope
		// still uses idx_transactions_account_date and sorts.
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
		// transactions.date, and '' when Pluggy sends none (NOT NULL DEFAULT
		// ''). synced_at is UTC RFC3339 with whole seconds, the same format as
		// transactions.synced_at. total_amount and minimum_payment are NULL when
		// absent; updated_at is nullable and bound NULL when empty.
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
	}
	for _, stmt := range stmts {
		if _, err := database.Exec(stmt); err != nil {
			if strings.Contains(stmt, "ALTER TABLE") && strings.Contains(err.Error(), "duplicate column name") {
				continue
			}
			return err
		}
	}
	return nil
}
