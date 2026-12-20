package db

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// dumpRows returns every row of query as one line per row, with values
// formatted in a stable way, so two dumps compare equal only when the stored
// data is the same.
func dumpRows(t *testing.T, database *sql.DB, query string, args ...any) string {
	t.Helper()
	rows, err := database.Query(query, args...)
	if err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatalf("columns %q: %v", query, err)
	}
	var b strings.Builder
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("scan %q: %v", query, err)
		}
		for i, v := range vals {
			if bs, ok := v.([]byte); ok {
				v = string(bs)
			}
			fmt.Fprintf(&b, "%s=%v;", cols[i], v)
		}
		b.WriteString("\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows %q: %v", query, err)
	}
	return b.String()
}

func TestMigrateCashflowSchemaIsStableAcrossRuns(t *testing.T) {
	database := openMigrated(t)

	for _, table := range []string{"cashflow_categories", "cashflow_category_map", "cashflow_meta"} {
		var name string
		if err := database.QueryRow(`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&name); err != nil {
			t.Fatalf("table %s not found: %v", table, err)
		}
	}

	const schemaQuery = `SELECT type, name, COALESCE(sql, '') FROM sqlite_master ORDER BY type, name`
	const columnsQuery = `SELECT m.name, p.* FROM sqlite_master m JOIN pragma_table_info(m.name) p
		WHERE m.type = 'table' ORDER BY m.name, p.cid`

	schemaBefore := dumpRows(t, database, schemaQuery)
	columnsBefore := dumpRows(t, database, columnsQuery)

	if err := Migrate(database); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}

	if got := dumpRows(t, database, schemaQuery); got != schemaBefore {
		t.Errorf("sqlite_master changed after second Migrate\nbefore:\n%s\nafter:\n%s", schemaBefore, got)
	}
	if got := dumpRows(t, database, columnsQuery); got != columnsBefore {
		t.Errorf("table columns changed after second Migrate\nbefore:\n%s\nafter:\n%s", columnsBefore, got)
	}
}

func TestMigrateCashflowSchemaKeepsExistingRows(t *testing.T) {
	database := openMigrated(t)

	if _, err := database.Exec(`INSERT INTO accounts(id, item_id, type, synced_at, history_complete_at, history_first_complete_at)
		VALUES('acc-1', 'item-1', 'BANK', '2026-01-01T00:00:00Z', '2026-01-02T00:00:00Z', '2026-01-02T00:00:00Z')`); err != nil {
		t.Fatalf("insert account: %v", err)
	}
	if err := testfixture.InsertTransaction(t, database, testfixture.Row{
		ID:          "tx-1",
		AccountID:   "acc-1",
		Date:        "2026-01-03",
		Description: testfixture.Description("coffee"),
		Amount:      -12.5,
		Type:        "DEBIT",
		Status:      "POSTED",
		BillID:      "bill-1",
	}); err != nil {
		t.Fatalf("insert transaction: %v", err)
	}
	if _, err := database.Exec(`INSERT INTO transaction_overrides(transaction_id, category, updated_at)
		VALUES('tx-1', 'food', '2026-01-04T00:00:00Z')`); err != nil {
		t.Fatalf("insert override: %v", err)
	}

	const accountsQuery = `SELECT * FROM accounts ORDER BY id`
	const transactionsQuery = `SELECT * FROM transactions ORDER BY id`
	const overridesQuery = `SELECT * FROM transaction_overrides ORDER BY transaction_id`
	accountsBefore := dumpRows(t, database, accountsQuery)
	transactionsBefore := dumpRows(t, database, transactionsQuery)
	overridesBefore := dumpRows(t, database, overridesQuery)

	if err := Migrate(database); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}

	if got := dumpRows(t, database, accountsQuery); got != accountsBefore {
		t.Errorf("accounts changed\nbefore:\n%s\nafter:\n%s", accountsBefore, got)
	}
	if got := dumpRows(t, database, transactionsQuery); got != transactionsBefore {
		t.Errorf("transactions changed\nbefore:\n%s\nafter:\n%s", transactionsBefore, got)
	}
	if got := dumpRows(t, database, overridesQuery); got != overridesBefore {
		t.Errorf("transaction_overrides changed\nbefore:\n%s\nafter:\n%s", overridesBefore, got)
	}
}

func TestMigrateBackfillsHistoryFirstCompleteAt(t *testing.T) {
	database := openMigrated(t)

	const completeA = "2026-01-02T00:00:00Z"
	const completeB = "2026-02-02T00:00:00Z"
	const firstB = "2025-12-01T00:00:00Z"

	// A: history completed, first-complete unset. B: first-complete already
	// recorded with a different value. C: history never completed ('').
	for _, stmt := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO accounts(id, item_id, type, synced_at, history_complete_at, history_first_complete_at)
			VALUES('A', 'item-1', 'BANK', '2026-01-01T00:00:00Z', ?, NULL)`, []any{completeA}},
		{`INSERT INTO accounts(id, item_id, type, synced_at, history_complete_at, history_first_complete_at)
			VALUES('B', 'item-1', 'BANK', '2026-01-01T00:00:00Z', ?, ?)`, []any{completeB, firstB}},
		{`INSERT INTO accounts(id, item_id, type, synced_at, history_complete_at, history_first_complete_at)
			VALUES('C', 'item-1', 'BANK', '2026-01-01T00:00:00Z', '', NULL)`, nil},
	} {
		if _, err := database.Exec(stmt.query, stmt.args...); err != nil {
			t.Fatalf("insert account: %v", err)
		}
	}

	// The old state has no first-complete value yet, so the backfill
	// has to fill A from its history_complete_at.
	if _, err := database.Exec(`UPDATE accounts SET history_first_complete_at = NULL WHERE id = 'A'`); err != nil {
		t.Fatalf("reset A: %v", err)
	}
	if err := Migrate(database); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	wantFirst := map[string]sql.NullString{
		"A": {String: completeA, Valid: true},
		"B": {String: firstB, Valid: true},
		"C": {},
	}
	for id, want := range wantFirst {
		var got sql.NullString
		if err := database.QueryRow(`SELECT history_first_complete_at FROM accounts WHERE id = ?`, id).Scan(&got); err != nil {
			t.Fatalf("scan %s: %v", id, err)
		}
		if got != want {
			t.Errorf("account %s history_first_complete_at = %+v, want %+v", id, got, want)
		}
	}

	// Running again with A reset to NULL must refill it from the same value,
	// and must leave B and C alone.
	const accountsQuery = `SELECT * FROM accounts ORDER BY id`
	before := dumpRows(t, database, accountsQuery)
	if _, err := database.Exec(`UPDATE accounts SET history_first_complete_at = NULL WHERE id = 'A'`); err != nil {
		t.Fatalf("reset A again: %v", err)
	}
	if err := Migrate(database); err != nil {
		t.Fatalf("third Migrate: %v", err)
	}
	if got := dumpRows(t, database, accountsQuery); got != before {
		t.Errorf("accounts changed on re-run\nbefore:\n%s\nafter:\n%s", before, got)
	}
}

func TestMigrateTransactionOverrideCategoryStaysNotNull(t *testing.T) {
	database := openMigrated(t)

	_, err := database.Exec(`INSERT INTO transaction_overrides(transaction_id, category, updated_at)
		VALUES('tx-null', NULL, '2026-01-04T00:00:00Z')`)
	if err == nil {
		t.Error("insert with NULL category succeeded, want NOT NULL violation")
	}

	if _, err := database.Exec(`INSERT INTO transaction_overrides(transaction_id, category, month_offset, updated_at)
		VALUES('tx-offset', '', 1, '2026-01-04T00:00:00Z')`); err != nil {
		t.Fatalf("insert override with month_offset and empty category: %v", err)
	}
}
