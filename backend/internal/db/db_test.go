package db

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func openMigrated(t *testing.T) *sql.DB {
	t.Helper()
	database, err := OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := Migrate(database); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	return database
}

func TestOpenSQLiteCreatesFile(t *testing.T) {
	dir := t.TempDir()
	database, err := OpenSQLite(filepath.Join(dir, "sub", "test.db"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer database.Close()
	if err := database.Ping(); err != nil {
		t.Fatalf("ping: %v", err)
	}
}

func TestOpenSQLitePragmas(t *testing.T) {
	database, err := OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer database.Close()

	checks := []struct {
		pragma string
		want   string
	}{
		{"PRAGMA foreign_keys;", "1"},
		{"PRAGMA journal_mode;", "wal"},
	}
	for _, c := range checks {
		var val string
		if err := database.QueryRow(c.pragma).Scan(&val); err != nil {
			t.Fatalf("%s scan: %v", c.pragma, err)
		}
		if val != c.want {
			t.Errorf("%s = %q, want %q", c.pragma, val, c.want)
		}
	}
}

func TestMigrateCreatesAllTables(t *testing.T) {
	database := openMigrated(t)

	tables := []string{
		"assets",
		"positions",
		"asset_metadata",
		"import_jobs",
		"sentiment_snapshots",
		"sentiment_sources",
		"sentiment_refresh_log",
	}
	for _, table := range tables {
		var name string
		err := database.QueryRow(
			`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, table,
		).Scan(&name)
		if err != nil {
			t.Errorf("table %q not found: %v", table, err)
		}
	}
}

func TestMigrateCreatesPluggyAccountTables(t *testing.T) {
	database := openMigrated(t)

	if _, err := database.Exec(
		`INSERT INTO pluggy_items(item_id, status, checked_at) VALUES('item-1','UPDATED','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("insert pluggy_items: %v", err)
	}
	if _, err := database.Exec(
		`INSERT INTO accounts(id, item_id, type, synced_at) VALUES('acc-1','item-1','BANK','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("insert accounts: %v", err)
	}

	var historyComplete sql.NullString
	if err := database.QueryRow(`SELECT history_complete_at FROM accounts WHERE id='acc-1'`).Scan(&historyComplete); err != nil {
		t.Fatalf("scan history_complete_at: %v", err)
	}
	if historyComplete.Valid {
		t.Errorf("history_complete_at should default to NULL, got %q", historyComplete.String)
	}

	// Pluggy sends null for many optional fields: those columns must accept it.
	if _, err := database.Exec(`INSERT INTO accounts(
		id, item_id, type, synced_at, balance, credit_limit, available_credit_limit,
		balance_due_date, balance_close_date, minimum_payment, updated_at, history_complete_at
	) VALUES('acc-2','item-1','CREDIT','2026-01-01T00:00:00Z',NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL)`); err != nil {
		t.Errorf("nullable account columns rejected NULL: %v", err)
	}

	// Required columns must reject NULL.
	for _, stmt := range []string{
		`INSERT INTO accounts(id, item_id, type, synced_at) VALUES('x',NULL,'BANK','t')`,
		`INSERT INTO accounts(id, item_id, type, synced_at) VALUES('x','item-1',NULL,'t')`,
		`INSERT INTO accounts(id, item_id, type, synced_at) VALUES('x','item-1','BANK',NULL)`,
		`INSERT INTO pluggy_items(item_id, checked_at) VALUES('x',NULL)`,
	} {
		if _, err := database.Exec(stmt); err == nil {
			t.Errorf("expected NOT NULL violation for %q", stmt)
		}
	}
}

// The column lists are exact on purpose: personal data (account number, owner,
// tax number, documents) must have no column to land in, so adding any column
// here is a deliberate edit of this test, not an accident.
func TestPluggyAccountTablesHaveExactColumns(t *testing.T) {
	database := openMigrated(t)

	want := map[string][]string{
		"pluggy_items": {
			"item_id", "connector_name", "status", "execution_status", "last_updated_at",
			"consent_expires_at", "next_auto_sync_at", "health_error", "checked_at",
		},
		"accounts": {
			"id", "item_id", "type", "subtype", "name", "marketing_name", "currency",
			"balance", "credit_limit", "available_credit_limit", "balance_due_date",
			"balance_close_date", "minimum_payment", "updated_at", "synced_at",
			"history_complete_at",
		},
	}
	for table, cols := range want {
		rows, err := database.Query(`SELECT name FROM pragma_table_info(?) ORDER BY cid`, table)
		if err != nil {
			t.Fatalf("table_info %s: %v", table, err)
		}
		var got []string
		for rows.Next() {
			var col string
			if err := rows.Scan(&col); err != nil {
				t.Fatalf("scan column: %v", err)
			}
			got = append(got, col)
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("rows %s: %v", table, err)
		}
		rows.Close()
		if strings.Join(got, ",") != strings.Join(cols, ",") {
			t.Errorf("%s columns = %v, want %v", table, got, cols)
		}
	}
}

func TestMigrateIsIdempotent(t *testing.T) {
	database := openMigrated(t)
	if err := Migrate(database); err != nil {
		t.Fatalf("second Migrate call returned error: %v", err)
	}
}

func TestMigratePositionsHasHiddenColumn(t *testing.T) {
	database := openMigrated(t)

	_, err := database.Exec(
		`INSERT INTO assets(ticker, asset_type) VALUES('TEST','stock')`)
	if err != nil {
		t.Fatalf("insert asset: %v", err)
	}
	_, err = database.Exec(
		`INSERT INTO positions(user_id, asset_id, quantity, avg_price, hidden) VALUES(1,1,10,50,1)`)
	if err != nil {
		t.Fatalf("insert position with hidden column: %v", err)
	}

	var hidden int
	if err := database.QueryRow(`SELECT hidden FROM positions WHERE asset_id=1`).Scan(&hidden); err != nil {
		t.Fatalf("scan hidden: %v", err)
	}
	if hidden != 1 {
		t.Errorf("hidden: got %d, want 1", hidden)
	}
}

func TestMigrateForeignKeyEnforced(t *testing.T) {
	database := openMigrated(t)

	_, err := database.Exec(
		`INSERT INTO positions(user_id, asset_id, quantity, avg_price) VALUES(1, 9999, 10, 50)`)
	if err == nil {
		t.Error("expected foreign key violation, got nil")
	}
}
