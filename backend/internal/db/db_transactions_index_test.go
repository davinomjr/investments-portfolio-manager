package db

import (
	"database/sql"
	"strings"
	"testing"
)

const transactionsDateIDIndex = "idx_transactions_date_id"

// transactionsDateIDIndexCols returns the columns of idx_transactions_date_id
// in index order (comma-joined), failing the test if the index is missing.
func transactionsDateIDIndexCols(t *testing.T, database *sql.DB) string {
	t.Helper()
	var name string
	if err := database.QueryRow(`SELECT name FROM sqlite_master WHERE type='index' AND name=?`, transactionsDateIDIndex).Scan(&name); err != nil {
		t.Fatalf("index %s not found: %v", transactionsDateIDIndex, err)
	}
	rows, err := database.Query(`SELECT name FROM pragma_index_info(?) ORDER BY seqno`, transactionsDateIDIndex)
	if err != nil {
		t.Fatalf("pragma_index_info %s: %v", transactionsDateIDIndex, err)
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var col string
		if err := rows.Scan(&col); err != nil {
			t.Fatalf("scan index column: %v", err)
		}
		cols = append(cols, col)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows %s: %v", transactionsDateIDIndex, err)
	}
	return strings.Join(cols, ",")
}

func TestMigrateCreatesTransactionsDateIDIndex(t *testing.T) {
	const want = "date,id"

	t.Run("fresh migrate creates the index with date then id", func(t *testing.T) {
		database := openMigrated(t)
		if got := transactionsDateIDIndexCols(t, database); got != want {
			t.Errorf("%s columns = %q, want %q", transactionsDateIDIndex, got, want)
		}
	})

	t.Run("migrate twice is idempotent", func(t *testing.T) {
		database := openMigrated(t)
		if err := Migrate(database); err != nil {
			t.Fatalf("second Migrate: %v", err)
		}
		if got := transactionsDateIDIndexCols(t, database); got != want {
			t.Errorf("%s columns after second Migrate = %q, want %q", transactionsDateIDIndex, got, want)
		}
	})

	t.Run("upgrade from a schema without the index adds it", func(t *testing.T) {
		database := openMigrated(t)
		// A database created before this index existed: the transactions
		// table is there, the index is not.
		if _, err := database.Exec(`DROP INDEX ` + transactionsDateIDIndex); err != nil {
			t.Fatalf("drop index: %v", err)
		}
		var count int
		if err := database.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name=?`, transactionsDateIDIndex).Scan(&count); err != nil {
			t.Fatalf("count index: %v", err)
		}
		if count != 0 {
			t.Fatalf("index still present after DROP INDEX")
		}
		if err := Migrate(database); err != nil {
			t.Fatalf("Migrate on old schema: %v", err)
		}
		if got := transactionsDateIDIndexCols(t, database); got != want {
			t.Errorf("%s columns after upgrade = %q, want %q", transactionsDateIDIndex, got, want)
		}
	})
}
