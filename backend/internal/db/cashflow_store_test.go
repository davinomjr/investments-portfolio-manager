package db

import (
	"context"
	"database/sql"
	"reflect"
	"testing"
)

// cashflowSeedReplaced adds Rent and Refunds and drops Groceries and Salary
// from the seed, so a reload changes cashflow_categories in both directions.
var cashflowSeedReplaced = cashflowSeedDoc(seedCatRent+","+seedCatRefunds,
	`{"id":"pluggy-rent","class":"spending","category":"Rent"},`+
		`{"id":"pluggy-refund","class":"income","category":"Refunds"}`)

// ownerStateDump covers everything the owner creates: owner categories, stored
// rules in their list order, and the move type on overrides.
func ownerStateDump(t *testing.T, database *sql.DB) string {
	t.Helper()
	rules, err := ListCashflowRules(context.Background(), database)
	if err != nil {
		t.Fatalf("ListCashflowRules: %v", err)
	}
	owners, err := ListCashflowOwnerCategories(database)
	if err != nil {
		t.Fatalf("ListCashflowOwnerCategories: %v", err)
	}
	var out string
	for _, name := range owners {
		out += "owner=" + name + ";\n"
	}
	for _, r := range rules {
		out += "rule=" + r.ID + ";" + r.Match + ";" + r.Category + ";" + r.MoveType + ";\n"
	}
	return out + dumpRows(t, database, `SELECT transaction_id, kind, move_type FROM transaction_overrides ORDER BY transaction_id`)
}

func TestOwnerStateSurvivesRestartAndSeedReload(t *testing.T) {
	database := openMigrated(t)
	if err := loadCashflowSeed(database, []byte(cashflowSeedFull)); err != nil {
		t.Fatalf("loadCashflowSeed: %v", err)
	}

	if err := InsertCashflowOwnerCategory(database, "Fake Owner Alpha", "2026-01-01T00:00:00Z"); err != nil {
		t.Fatalf("InsertCashflowOwnerCategory: %v", err)
	}
	if err := InsertCashflowOwnerCategory(database, "Fake Owner Beta", "2026-01-02T00:00:00Z"); err != nil {
		t.Fatalf("InsertCashflowOwnerCategory: %v", err)
	}
	// r-0003 and r-0004 share a position, so the id tie-break decides their order.
	if _, err := database.Exec(`INSERT INTO cashflow_rules(id, position, "match", account_type, direction, class, category, move_type, revision, created_at)
		VALUES('r-0001', 1, 'FAKE TX: low', 'BANK', '', '', 'Groceries', '', 1, '2026-01-01T00:00:00Z'),
		('r-0002', 5, 'FAKE TX: high', 'CREDIT', 'credit', 'card_payment', '', '', 2, '2026-01-03T00:00:00Z'),
		('r-0003', 3, 'FAKE TX: mid', 'BANK', 'debit', 'investment_move', '', 'investment', 1, '2026-01-04T00:00:00Z'),
		('r-0004', 3, 'FAKE TX: tied', 'BANK', '', '', 'Groceries', '', 1, '2026-01-04T00:00:00Z')`); err != nil {
		t.Fatalf("insert rules: %v", err)
	}
	wantRules := []CashflowRule{
		{ID: "r-0002", Position: 5, Match: "FAKE TX: high", AccountType: "CREDIT", Direction: "credit", Class: "card_payment", Revision: 2, CreatedAt: "2026-01-03T00:00:00Z"},
		{ID: "r-0003", Position: 3, Match: "FAKE TX: mid", AccountType: "BANK", Direction: "debit", Class: "investment_move", MoveType: "investment", Revision: 1, CreatedAt: "2026-01-04T00:00:00Z"},
		{ID: "r-0004", Position: 3, Match: "FAKE TX: tied", AccountType: "BANK", Category: "Groceries", Revision: 1, CreatedAt: "2026-01-04T00:00:00Z"},
		{ID: "r-0001", Position: 1, Match: "FAKE TX: low", AccountType: "BANK", Category: "Groceries", Revision: 1, CreatedAt: "2026-01-01T00:00:00Z"},
	}
	if got, err := ListCashflowRules(context.Background(), database); err != nil || !reflect.DeepEqual(got, wantRules) {
		t.Fatalf("ListCashflowRules = %+v, %v; want %+v", got, err, wantRules)
	}
	if _, err := database.Exec(`INSERT INTO transaction_overrides(transaction_id, category, updated_at, kind, move_type)
		VALUES('tx-move', '', '2026-01-05T00:00:00Z', 'move', 'investment')`); err != nil {
		t.Fatalf("insert override: %v", err)
	}

	before := ownerStateDump(t, database)
	for i := 0; i < 2; i++ {
		if err := Migrate(database); err != nil {
			t.Fatalf("Migrate run %d: %v", i+2, err)
		}
	}
	if got := ownerStateDump(t, database); got != before {
		t.Errorf("owner state changed after restarts\nbefore:\n%s\nafter:\n%s", before, got)
	}
	if got, err := ListCashflowRules(context.Background(), database); err != nil || !reflect.DeepEqual(got, wantRules) {
		t.Errorf("rules after restarts = %+v, %v; want %+v", got, err, wantRules)
	}

	categoriesBefore := cashflowCategoryDump(t, database)
	if err := loadCashflowSeed(database, []byte(cashflowSeedReplaced)); err != nil {
		t.Fatalf("loadCashflowSeed replaced: %v", err)
	}
	if got := cashflowCategoryDump(t, database); got == categoriesBefore {
		t.Fatal("seed reload did not change cashflow_categories; the test would prove nothing")
	}
	if got := ownerStateDump(t, database); got != before {
		t.Errorf("owner state changed after seed reload\nbefore:\n%s\nafter:\n%s", before, got)
	}
	if got, err := ListCashflowRules(context.Background(), database); err != nil || !reflect.DeepEqual(got, wantRules) {
		t.Errorf("rules after seed reload = %+v, %v; want %+v", got, err, wantRules)
	}
}

func TestCashflowCategoryKindsHasOneRowPerNameSeedWins(t *testing.T) {
	database := openMigrated(t)
	if err := loadCashflowSeed(database, []byte(cashflowSeedFull)); err != nil {
		t.Fatalf("loadCashflowSeed: %v", err)
	}
	for _, name := range []string{"Fake Owner Pantry", "Groceries", "Salary"} {
		if err := InsertCashflowOwnerCategory(database, name, "2026-01-01T00:00:00Z"); err != nil {
			t.Fatalf("InsertCashflowOwnerCategory %s: %v", name, err)
		}
	}

	const kindsQuery = `SELECT name, kind FROM cashflow_category_kinds ORDER BY name`
	want := "name=Fake Owner Pantry;kind=spending;\n" +
		"name=Groceries;kind=spending;\n" +
		"name=Salary;kind=income;\n"
	if got := dumpRows(t, database, kindsQuery); got != want {
		t.Errorf("cashflow_category_kinds = %q, want %q", got, want)
	}
	if got := cashflowCategoryDump(t, database); got != "name=Groceries;kind=spending;\nname=Salary;kind=income;\n" {
		t.Errorf("seed table changed by owner inserts: %q", got)
	}
}

func TestOrphanOverrideCountSkipsOwnerCategories(t *testing.T) {
	database := openMigrated(t)
	if err := loadCashflowSeed(database, []byte(cashflowSeedFull)); err != nil {
		t.Fatalf("loadCashflowSeed: %v", err)
	}
	if err := InsertCashflowOwnerCategory(database, "Fake Owner Pantry", "2026-01-01T00:00:00Z"); err != nil {
		t.Fatalf("InsertCashflowOwnerCategory: %v", err)
	}
	insertTransactionOverride(t, database, "tx-owner", "Fake Owner Pantry")
	insertTransactionOverride(t, database, "tx-seed", "Groceries")
	insertTransactionOverride(t, database, "tx-unknown", "fake-unknown-category")
	insertTransactionOverride(t, database, "tx-blank", "")

	var orphans int
	if err := database.QueryRow(cashflowCountOrphanOverrides).Scan(&orphans); err != nil {
		t.Fatalf("count orphan overrides: %v", err)
	}
	if orphans != 1 {
		t.Errorf("orphan overrides = %d, want 1 (only the unknown name)", orphans)
	}
}

func TestMigrateAddsOwnerStateToOldSchemaDB(t *testing.T) {
	database := openMigrated(t)

	for _, table := range []string{"transaction_overrides", "cashflow_rules", "cashflow_owner_categories"} {
		if _, err := database.Exec(`DROP TABLE ` + table); err != nil {
			t.Fatalf("drop %s: %v", table, err)
		}
	}
	if _, err := database.Exec(oldTransactionOverridesDDL); err != nil {
		t.Fatalf("create old transaction_overrides: %v", err)
	}
	if _, err := database.Exec(`INSERT INTO transaction_overrides(transaction_id, category, updated_at)
		VALUES('tx-old', 'food', '2026-01-04T00:00:00Z')`); err != nil {
		t.Fatalf("insert old override: %v", err)
	}

	if err := Migrate(database); err != nil {
		t.Fatalf("Migrate on old schema: %v", err)
	}

	for _, table := range []string{"cashflow_rules", "cashflow_owner_categories"} {
		var name string
		if err := database.QueryRow(`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&name); err != nil {
			t.Errorf("table %s not created: %v", table, err)
		}
	}

	var hasMoveType int
	if err := database.QueryRow(`SELECT count(*) FROM pragma_table_info('transaction_overrides') WHERE name = 'move_type'`).Scan(&hasMoveType); err != nil {
		t.Fatalf("pragma_table_info: %v", err)
	}
	if hasMoveType != 1 {
		t.Fatal("transaction_overrides.move_type not added")
	}

	var category string
	var moveType sql.NullString
	if err := database.QueryRow(`SELECT category, move_type FROM transaction_overrides WHERE transaction_id = 'tx-old'`).Scan(&category, &moveType); err != nil {
		t.Fatalf("read old override: %v", err)
	}
	if category != "food" || moveType.Valid {
		t.Errorf("old override = (%q, %+v), want (\"food\", NULL)", category, moveType)
	}

	if rules, err := ListCashflowRules(context.Background(), database); err != nil || len(rules) != 0 {
		t.Errorf("ListCashflowRules on new table = %v, %v; want empty, nil", rules, err)
	}
	if owners, err := ListCashflowOwnerCategories(database); err != nil || len(owners) != 0 {
		t.Errorf("ListCashflowOwnerCategories on new table = %v, %v; want empty, nil", owners, err)
	}
}
