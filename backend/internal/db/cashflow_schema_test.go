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
		// D: history_complete_at never set (NULL), so it must stay NULL.
		{`INSERT INTO accounts(id, item_id, type, synced_at, history_complete_at, history_first_complete_at)
			VALUES('D', 'item-1', 'BANK', '2026-01-01T00:00:00Z', NULL, NULL)`, nil},
	} {
		if _, err := database.Exec(stmt.query, stmt.args...); err != nil {
			t.Fatalf("insert account: %v", err)
		}
	}

	// A starts with a NULL first-complete value, so this run must fill it.
	if err := Migrate(database); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	wantFirst := map[string]sql.NullString{
		"A": {String: completeA, Valid: true},
		"B": {String: firstB, Valid: true},
		"C": {},
		"D": {},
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

	// Reset A to the pre-backfill state, then re-run: the backfill must
	// refill A from its history_complete_at and leave every other row as it was.
	const accountsQuery = `SELECT * FROM accounts ORDER BY id`
	before := dumpRows(t, database, accountsQuery)
	if _, err := database.Exec(`UPDATE accounts SET history_first_complete_at = NULL WHERE id = 'A'`); err != nil {
		t.Fatalf("reset A: %v", err)
	}
	var resetFirst sql.NullString
	if err := database.QueryRow(`SELECT history_first_complete_at FROM accounts WHERE id = 'A'`).Scan(&resetFirst); err != nil {
		t.Fatalf("scan reset A: %v", err)
	}
	if resetFirst.Valid {
		t.Fatalf("reset did not clear A: history_first_complete_at = %q", resetFirst.String)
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

// Pre-cashflow DDL for the three tables that gain columns. Copied from the
// schema before the cash flow change, so Migrate runs against tables that
// already hold rows, as it does in production.
const (
	oldAccountsDDL = `CREATE TABLE accounts (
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
	);`
	oldTransactionsDDL = `CREATE TABLE transactions (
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
	);`
	oldTransactionOverridesDDL = `CREATE TABLE transaction_overrides (
		transaction_id TEXT PRIMARY KEY,
		category TEXT NOT NULL,
		updated_at TEXT NOT NULL
	);`
)

const (
	oldAccountsCols             = "id, item_id, type, subtype, name, marketing_name, currency, balance, credit_limit, available_credit_limit, balance_due_date, balance_close_date, minimum_payment, updated_at, synced_at, history_complete_at"
	oldTransactionsCols         = "id, account_id, date, purchase_date, bill_post_date, bill_forecast_month, description, description_raw, amount, amount_account_currency, currency, type, status, pluggy_category, pluggy_category_id, installment_number, total_installments, bill_id, own_transfer, payment_method, payee_mcc, operation_type, updated_at, synced_at"
	oldTransactionOverridesCols = "transaction_id, category, updated_at"
)

func TestMigrateUpgradesPopulatedOldTables(t *testing.T) {
	database := openMigrated(t)

	// Migrate's earlier statements need the rest of the schema, so start from a
	// migrated file, drop the three tables and recreate them with the old DDL.
	// Nothing references these tables, so the drop has no cascade.
	for _, table := range []string{"transactions", "transaction_overrides", "accounts"} {
		if _, err := database.Exec(`DROP TABLE ` + table); err != nil {
			t.Fatalf("drop %s: %v", table, err)
		}
	}
	for _, ddl := range []string{oldAccountsDDL, oldTransactionsDDL, oldTransactionOverridesDDL} {
		if _, err := database.Exec(ddl); err != nil {
			t.Fatalf("create old table: %v", err)
		}
	}

	const completeA = "2026-01-02T00:00:00Z"
	for _, stmt := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO accounts(id, item_id, type, synced_at, history_complete_at)
			VALUES('acc-a', 'item-1', 'BANK', '2026-01-01T00:00:00Z', ?)`, []any{completeA}},
		{`INSERT INTO accounts(id, item_id, type, synced_at, history_complete_at)
			VALUES('acc-b', 'item-1', 'BANK', '2026-01-01T00:00:00Z', NULL)`, nil},
		{`INSERT INTO accounts(id, item_id, type, synced_at, history_complete_at)
			VALUES('acc-c', 'item-1', 'BANK', '2026-01-01T00:00:00Z', '')`, nil},
		{`INSERT INTO transaction_overrides(transaction_id, category, updated_at)
			VALUES('tx-1', 'food', '2026-01-04T00:00:00Z')`, nil},
	} {
		if _, err := database.Exec(stmt.query, stmt.args...); err != nil {
			t.Fatalf("insert old row: %v", err)
		}
	}
	for _, r := range []testfixture.Row{
		{ID: "tx-1", AccountID: "acc-a", Date: "2026-01-03", Description: testfixture.Description("coffee"), Amount: -12.5, Type: "DEBIT", Status: "POSTED", BillID: "bill-1"},
		{ID: "tx-2", AccountID: "acc-a", Date: "2026-01-05", Description: testfixture.Description("salary"), Amount: 1000, Type: "CREDIT", Status: "POSTED"},
	} {
		if err := testfixture.InsertTransaction(t, database, r); err != nil {
			t.Fatalf("insert transaction %s: %v", r.ID, err)
		}
	}

	accountsQuery := `SELECT ` + oldAccountsCols + ` FROM accounts ORDER BY id`
	transactionsQuery := `SELECT ` + oldTransactionsCols + ` FROM transactions ORDER BY id`
	overridesQuery := `SELECT ` + oldTransactionOverridesCols + ` FROM transaction_overrides ORDER BY transaction_id`
	accountsBefore := dumpRows(t, database, accountsQuery)
	transactionsBefore := dumpRows(t, database, transactionsQuery)
	overridesBefore := dumpRows(t, database, overridesQuery)

	if err := Migrate(database); err != nil {
		t.Fatalf("Migrate on populated old tables: %v", err)
	}

	if got := dumpRows(t, database, accountsQuery); got != accountsBefore {
		t.Errorf("old account columns changed\nbefore:\n%s\nafter:\n%s", accountsBefore, got)
	}
	if got := dumpRows(t, database, transactionsQuery); got != transactionsBefore {
		t.Errorf("old transaction columns changed\nbefore:\n%s\nafter:\n%s", transactionsBefore, got)
	}
	if got := dumpRows(t, database, overridesQuery); got != overridesBefore {
		t.Errorf("old override columns changed\nbefore:\n%s\nafter:\n%s", overridesBefore, got)
	}

	rows, err := database.Query(`SELECT id, source_class FROM transactions ORDER BY id`)
	if err != nil {
		t.Fatalf("query source_class: %v", err)
	}
	var txCount int
	for rows.Next() {
		var id, class string
		if err := rows.Scan(&id, &class); err != nil {
			t.Fatalf("scan source_class: %v", err)
		}
		if class != "" {
			t.Errorf("transaction %s source_class = %q, want ''", id, class)
		}
		txCount++
	}
	rows.Close()
	if txCount != 2 {
		t.Errorf("transactions checked = %d, want 2", txCount)
	}

	var monthOffsetNull, kindNull, reviewedNull bool
	if err := database.QueryRow(`SELECT month_offset IS NULL, kind IS NULL, reviewed IS NULL
		FROM transaction_overrides WHERE transaction_id = 'tx-1'`).Scan(&monthOffsetNull, &kindNull, &reviewedNull); err != nil {
		t.Fatalf("scan override new columns: %v", err)
	}
	if !monthOffsetNull || !kindNull || !reviewedNull {
		t.Errorf("override new columns not NULL: month_offset=%v kind=%v reviewed=%v",
			monthOffsetNull, kindNull, reviewedNull)
	}

	wantFirst := map[string]sql.NullString{
		"acc-a": {String: completeA, Valid: true},
		"acc-b": {},
		"acc-c": {},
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
}

func TestCashflowCategoryMapClassCheck(t *testing.T) {
	database := openMigrated(t)

	validClasses := []string{
		"spending", "income", "card_payment", "cash_transfer", "generic_transfer",
		"same_person_transfer", "exchange", "investment_move", "automatic_sweep",
		"investment_income", "investment_tax",
	}
	for i, class := range validClasses {
		_, err := database.Exec(`INSERT INTO cashflow_category_map(pluggy_category_id, class) VALUES(?, ?)`,
			fmt.Sprintf("valid-%d", i), class)
		if err != nil {
			t.Errorf("class %q: insert failed: %v", class, err)
		}
	}

	_, err := database.Exec(`INSERT INTO cashflow_category_map(pluggy_category_id, class) VALUES('bogus-id', 'bogus')`)
	if err == nil {
		t.Error("class 'bogus': insert succeeded, want CHECK violation")
	}
}
