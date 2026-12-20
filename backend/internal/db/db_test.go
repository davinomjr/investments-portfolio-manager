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
			"history_complete_at", "history_first_complete_at",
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

// The column lists are exact on purpose: there is no column dedicated to
// documents, account numbers or owner identity, so adding any column here is a
// deliberate edit of this test, not an accident. description and
// description_raw are free text from the bank and can still carry names; those
// are covered by the privacy scan, not by this test.
func TestMigrateTransactionTablesHaveExactColumns(t *testing.T) {
	database := openMigrated(t)

	want := map[string][]string{
		"transactions": {
			"id", "account_id", "date", "purchase_date", "bill_post_date",
			"bill_forecast_month", "description", "description_raw", "amount",
			"amount_account_currency", "currency", "type", "status",
			"pluggy_category", "pluggy_category_id", "installment_number",
			"total_installments", "bill_id", "own_transfer", "payment_method",
			"payee_mcc", "operation_type", "updated_at", "synced_at", "source_class",
		},
		"transaction_overrides": {"transaction_id", "category", "updated_at", "month_offset", "kind", "reviewed"},
		"credit_card_bills": {
			"id", "account_id", "due_date", "closing_date", "total_amount",
			"minimum_payment", "currency", "updated_at", "synced_at",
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

func TestMigrateTransactionConstraints(t *testing.T) {
	database := openMigrated(t)

	if _, err := database.Exec(`INSERT INTO transactions(id, account_id, date, amount, type, status, synced_at)
		VALUES('tx-1','acc-1','2026-01-15',-10.5,'DEBIT','POSTED','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("insert minimal transactions row: %v", err)
	}
	// Optional columns Pluggy may omit must accept explicit NULL.
	if _, err := database.Exec(`INSERT INTO transactions(id, account_id, date, amount, type, status, synced_at,
		amount_account_currency, installment_number, total_installments, updated_at)
		VALUES('tx-2','acc-1','2026-01-15',-10.5,'DEBIT','POSTED','t',NULL,NULL,NULL,NULL)`); err != nil {
		t.Errorf("nullable transaction columns rejected NULL: %v", err)
	}
	// Defaults matter: sync relies on new rows getting own_transfer 0.
	var ownTransfer int
	var currency, purchaseDate, billID, description string
	if err := database.QueryRow(`SELECT own_transfer, currency, purchase_date, bill_id, description
		FROM transactions WHERE id='tx-1'`).Scan(&ownTransfer, &currency, &purchaseDate, &billID, &description); err != nil {
		t.Fatalf("read transaction defaults: %v", err)
	}
	if ownTransfer != 0 || currency != "BRL" || purchaseDate != "" || billID != "" || description != "" {
		t.Errorf("transaction defaults = %d,%q,%q,%q,%q; want 0,BRL and empty strings",
			ownTransfer, currency, purchaseDate, billID, description)
	}

	// Required columns must reject NULL; own_transfer is checked to 0/1. Each
	// statement has its own id and must fail with the expected message, so a
	// missing constraint can't hide behind a duplicate key or a typo.
	for _, c := range []struct{ stmt, want string }{
		{`INSERT INTO transactions(id, account_id, date, amount, type, status, synced_at) VALUES('x1',NULL,'2026-01-15',1,'DEBIT','POSTED','t')`, "transactions.account_id"},
		{`INSERT INTO transactions(id, account_id, date, amount, type, status, synced_at) VALUES('x2','acc-1',NULL,1,'DEBIT','POSTED','t')`, "transactions.date"},
		{`INSERT INTO transactions(id, account_id, date, amount, type, status, synced_at) VALUES('x3','acc-1','2026-01-15',NULL,'DEBIT','POSTED','t')`, "transactions.amount"},
		{`INSERT INTO transactions(id, account_id, date, amount, type, status, synced_at) VALUES('x4','acc-1','2026-01-15',1,NULL,'POSTED','t')`, "transactions.type"},
		{`INSERT INTO transactions(id, account_id, date, amount, type, status, synced_at) VALUES('x5','acc-1','2026-01-15',1,'DEBIT',NULL,'t')`, "transactions.status"},
		{`INSERT INTO transactions(id, account_id, date, amount, type, status, synced_at) VALUES('x6','acc-1','2026-01-15',1,'DEBIT','POSTED',NULL)`, "transactions.synced_at"},
		{`INSERT INTO transactions(id, account_id, date, amount, type, status, synced_at, own_transfer) VALUES('x7','acc-1','2026-01-15',1,'DEBIT','POSTED','t',2)`, "CHECK constraint failed"},
	} {
		_, err := database.Exec(c.stmt)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("stmt %q: got error %v, want one containing %q", c.stmt, err, c.want)
		}
	}

	if _, err := database.Exec(`INSERT INTO credit_card_bills(id, account_id, synced_at)
		VALUES('bill-1','acc-1','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("insert minimal credit_card_bills row: %v", err)
	}
	if _, err := database.Exec(`INSERT INTO credit_card_bills(id, account_id, synced_at, total_amount, minimum_payment, updated_at)
		VALUES('bill-2','acc-1','t',NULL,NULL,NULL)`); err != nil {
		t.Errorf("nullable bill columns rejected NULL: %v", err)
	}
	var dueDate, closingDate, billCurrency string
	if err := database.QueryRow(`SELECT due_date, closing_date, currency FROM credit_card_bills WHERE id='bill-1'`).
		Scan(&dueDate, &closingDate, &billCurrency); err != nil {
		t.Fatalf("read bill defaults: %v", err)
	}
	if dueDate != "" || closingDate != "" || billCurrency != "BRL" {
		t.Errorf("bill defaults = %q,%q,%q; want empty,empty,BRL", dueDate, closingDate, billCurrency)
	}
	for _, c := range []struct{ stmt, want string }{
		{`INSERT INTO credit_card_bills(id, account_id, synced_at) VALUES('x1',NULL,'t')`, "credit_card_bills.account_id"},
		{`INSERT INTO credit_card_bills(id, account_id, synced_at) VALUES('x2','acc-1',NULL)`, "credit_card_bills.synced_at"},
	} {
		_, err := database.Exec(c.stmt)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("stmt %q: got error %v, want one containing %q", c.stmt, err, c.want)
		}
	}

	// None of the three tables may have foreign keys (sync order is free).
	for _, table := range []string{"transactions", "transaction_overrides", "credit_card_bills"} {
		var n int
		if err := database.QueryRow(`SELECT count(*) FROM pragma_foreign_key_list(?)`, table).Scan(&n); err != nil {
			t.Fatalf("foreign_key_list %s: %v", table, err)
		}
		if n != 0 {
			t.Errorf("%s has %d foreign keys, want 0", table, n)
		}
	}
}

func TestMigrateTransactionOverridesHaveNoForeignKey(t *testing.T) {
	database := openMigrated(t)

	var fkCount int
	if err := database.QueryRow(`SELECT count(*) FROM pragma_foreign_key_list('transaction_overrides')`).Scan(&fkCount); err != nil {
		t.Fatalf("foreign_key_list scan: %v", err)
	}
	if fkCount != 0 {
		t.Errorf("transaction_overrides foreign keys = %d, want 0", fkCount)
	}

	if _, err := database.Exec(`INSERT INTO transactions(id, account_id, date, amount, type, status, synced_at)
		VALUES('tx-1','acc-1','2026-01-15',-10.5,'DEBIT','PENDING','t')`); err != nil {
		t.Fatalf("insert transaction: %v", err)
	}
	if _, err := database.Exec(`INSERT INTO transaction_overrides(transaction_id, category, updated_at)
		VALUES('tx-1','food','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("insert override: %v", err)
	}
	if _, err := database.Exec(`DELETE FROM transactions WHERE id='tx-1'`); err != nil {
		t.Fatalf("delete transaction: %v", err)
	}
	var overrideCount int
	if err := database.QueryRow(`SELECT count(*) FROM transaction_overrides WHERE transaction_id='tx-1'`).Scan(&overrideCount); err != nil {
		t.Fatalf("scan overrides after delete: %v", err)
	}
	if overrideCount != 1 {
		t.Errorf("overrides after deleting transaction = %d, want 1", overrideCount)
	}
	if _, err := database.Exec(`INSERT INTO transaction_overrides(transaction_id, category, updated_at)
		VALUES('no-such-tx','food','2026-01-01T00:00:00Z')`); err != nil {
		t.Errorf("override for nonexistent transaction rejected: %v", err)
	}
}

func TestMigrateTransactionIndexes(t *testing.T) {
	database := openMigrated(t)

	indexCols := func(index string) []string {
		t.Helper()
		var name string
		if err := database.QueryRow(`SELECT name FROM sqlite_master WHERE type='index' AND name=?`, index).Scan(&name); err != nil {
			t.Fatalf("index %s not found: %v", index, err)
		}
		rows, err := database.Query(`SELECT name FROM pragma_index_info(?) ORDER BY seqno`, index)
		if err != nil {
			t.Fatalf("pragma_index_info %s: %v", index, err)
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
			t.Fatalf("rows %s: %v", index, err)
		}
		return cols
	}

	want := map[string][]string{
		"idx_transactions_account_date": {"account_id", "date"},
		"idx_transactions_date":         {"date"},
		"idx_credit_card_bills_account": {"account_id"},
	}
	for index, cols := range want {
		if got := indexCols(index); strings.Join(got, ",") != strings.Join(cols, ",") {
			t.Errorf("%s columns = %v, want %v", index, got, cols)
		}
	}
}

func TestMigrateFixedIncomeLotsHaveExactColumns(t *testing.T) {
	database := openMigrated(t)

	want := []string{
		"id", "item_id", "position_ticker", "name", "subtype", "issuer",
		"issue_date", "due_date", "grace_period_date", "amount_original",
		"amount", "balance", "taxes", "taxes2", "rate", "rate_type",
		"fixed_annual_rate", "status", "updated_at", "synced_at",
	}
	rows, err := database.Query(`SELECT name FROM pragma_table_info('fixed_income_lots') ORDER BY cid`)
	if err != nil {
		t.Fatalf("table_info fixed_income_lots: %v", err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var col string
		if err := rows.Scan(&col); err != nil {
			t.Fatalf("scan column: %v", err)
		}
		got = append(got, col)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows fixed_income_lots: %v", err)
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("fixed_income_lots columns = %v, want %v", got, want)
	}
}

func TestMigrateFixedIncomeLotsConstraints(t *testing.T) {
	database := openMigrated(t)

	if _, err := database.Exec(`INSERT INTO fixed_income_lots(id, synced_at)
		VALUES('lot-1','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("insert minimal fixed_income_lots row: %v", err)
	}

	var itemID, positionTicker, name, subtype, issuer, issueDate, dueDate, gracePeriodDate, rateType, status string
	var amountOriginal, amount, balance, taxes, taxes2, rate, fixedAnnualRate sql.NullFloat64
	var updatedAt sql.NullString
	if err := database.QueryRow(`SELECT item_id, position_ticker, name, subtype, issuer, issue_date,
		due_date, grace_period_date, amount_original, amount, balance, taxes, taxes2, rate,
		rate_type, fixed_annual_rate, status, updated_at
		FROM fixed_income_lots WHERE id='lot-1'`).
		Scan(&itemID, &positionTicker, &name, &subtype, &issuer, &issueDate, &dueDate, &gracePeriodDate,
			&amountOriginal, &amount, &balance, &taxes, &taxes2, &rate, &rateType, &fixedAnnualRate,
			&status, &updatedAt); err != nil {
		t.Fatalf("read fixed_income_lots defaults: %v", err)
	}
	texts := map[string]string{
		"item_id": itemID, "position_ticker": positionTicker, "name": name,
		"subtype": subtype, "issuer": issuer, "issue_date": issueDate,
		"due_date": dueDate, "grace_period_date": gracePeriodDate,
		"rate_type": rateType, "status": status,
	}
	for col, v := range texts {
		if v != "" {
			t.Errorf("fixed_income_lots.%s default = %q, want empty", col, v)
		}
	}
	numerics := map[string]sql.NullFloat64{
		"amount_original": amountOriginal, "amount": amount, "balance": balance,
		"taxes": taxes, "taxes2": taxes2, "rate": rate, "fixed_annual_rate": fixedAnnualRate,
	}
	for col, v := range numerics {
		if v.Valid {
			t.Errorf("fixed_income_lots.%s default = %v, want NULL", col, v.Float64)
		}
	}
	if updatedAt.Valid {
		t.Errorf("fixed_income_lots.updated_at default = %q, want NULL", updatedAt.String)
	}

	// Pluggy sends null for many optional fields: those columns must accept it.
	if _, err := database.Exec(`INSERT INTO fixed_income_lots(id, synced_at,
		amount_original, amount, balance, taxes, taxes2, rate, fixed_annual_rate, updated_at)
		VALUES('lot-2','2026-01-01T00:00:00Z',NULL,NULL,NULL,NULL,NULL,NULL,NULL,NULL)`); err != nil {
		t.Errorf("nullable fixed_income_lots columns rejected NULL: %v", err)
	}

	if _, err := database.Exec(`INSERT INTO fixed_income_lots(id, synced_at)
		VALUES('lot-3',NULL)`); err == nil || !strings.Contains(err.Error(), "fixed_income_lots.synced_at") {
		t.Errorf("NULL synced_at: got error %v, want one containing %q", err, "fixed_income_lots.synced_at")
	}

	if _, err := database.Exec(`INSERT INTO fixed_income_lots(id, synced_at)
		VALUES('lot-1','2026-01-01T00:00:00Z')`); err == nil {
		t.Error("duplicate fixed_income_lots id accepted, want error")
	}

	var fkCount int
	if err := database.QueryRow(`SELECT count(*) FROM pragma_foreign_key_list('fixed_income_lots')`).Scan(&fkCount); err != nil {
		t.Fatalf("foreign_key_list fixed_income_lots: %v", err)
	}
	if fkCount != 0 {
		t.Errorf("fixed_income_lots has %d foreign keys, want 0", fkCount)
	}
}
