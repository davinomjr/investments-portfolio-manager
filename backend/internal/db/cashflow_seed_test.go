package db

import (
	"bytes"
	"database/sql"
	"log"
	"testing"
)

const (
	seedCatGroceries = `{"name":"Groceries","kind":"spending"}`
	seedCatSalary    = `{"name":"Salary","kind":"income"}`
	seedCatRent      = `{"name":"Rent","kind":"spending"}`

	seedMapGroceries = `{"id":"pluggy-groceries","class":"spending","category":"Groceries"}`
	seedMapSalary    = `{"id":"pluggy-salary","class":"income","category":"Salary"}`
	seedMapCard      = `{"id":"pluggy-card","class":"card_payment","category":""}`
)

func cashflowSeedDoc(categories, mapRows string) string {
	return `{"categories":[` + categories + `],"map":[` + mapRows + `]}`
}

// cashflowSeedFull and cashflowSeedSmall are test fixtures built in the test,
// never the embedded file, so the placeholder content can change freely.
var (
	cashflowSeedFull  = cashflowSeedDoc(seedCatGroceries+","+seedCatSalary, seedMapGroceries+","+seedMapSalary+","+seedMapCard)
	cashflowSeedSmall = cashflowSeedDoc(seedCatGroceries, seedMapGroceries)
)

func cashflowCategoryDump(t *testing.T, database *sql.DB) string {
	t.Helper()
	return dumpRows(t, database, `SELECT name, kind FROM cashflow_categories ORDER BY name`)
}

func cashflowMapDump(t *testing.T, database *sql.DB) string {
	t.Helper()
	return dumpRows(t, database, `SELECT pluggy_category_id, class, owner_category FROM cashflow_category_map ORDER BY pluggy_category_id`)
}

func insertTransactionOverride(t *testing.T, database *sql.DB, txID, category string) {
	t.Helper()
	if _, err := database.Exec(
		`INSERT INTO transaction_overrides(transaction_id, category, updated_at) VALUES(?, ?, '2026-01-01T00:00:00Z')`,
		txID, category,
	); err != nil {
		t.Fatalf("insert override %s: %v", txID, err)
	}
}

func TestLoadCashflowSeedLoadsRows(t *testing.T) {
	database := openMigrated(t)

	if err := loadCashflowSeed(database, []byte(cashflowSeedFull)); err != nil {
		t.Fatalf("loadCashflowSeed: %v", err)
	}

	wantCategories := "name=Groceries;kind=spending;\nname=Salary;kind=income;\n"
	if got := cashflowCategoryDump(t, database); got != wantCategories {
		t.Errorf("categories = %q, want %q", got, wantCategories)
	}
	wantMap := "pluggy_category_id=pluggy-card;class=card_payment;owner_category=;\n" +
		"pluggy_category_id=pluggy-groceries;class=spending;owner_category=Groceries;\n" +
		"pluggy_category_id=pluggy-salary;class=income;owner_category=Salary;\n"
	if got := cashflowMapDump(t, database); got != wantMap {
		t.Errorf("map = %q, want %q", got, wantMap)
	}
}

func TestLoadCashflowSeedRejectsInvalidSeedWithoutWriting(t *testing.T) {
	cases := []struct {
		name string
		seed string
	}{
		{"bad json", `{"categories":[`},
		{"unknown class", cashflowSeedDoc(seedCatGroceries+","+seedCatRent,
			seedMapGroceries+`,{"id":"pluggy-x","class":"bogus","category":""}`)},
		{"spending class with empty category", cashflowSeedDoc(seedCatGroceries+","+seedCatRent,
			seedMapGroceries+`,{"id":"pluggy-x","class":"spending","category":""}`)},
		{"spending class with income-kind category", cashflowSeedDoc(seedCatGroceries+","+seedCatSalary+","+seedCatRent,
			seedMapGroceries+`,{"id":"pluggy-x","class":"spending","category":"Salary"}`)},
		{"spending class with unknown category", cashflowSeedDoc(seedCatGroceries+","+seedCatRent,
			seedMapGroceries+`,{"id":"pluggy-x","class":"spending","category":"Nope"}`)},
		{"income class with spending-kind category", cashflowSeedDoc(seedCatGroceries+","+seedCatSalary+","+seedCatRent,
			seedMapGroceries+`,{"id":"pluggy-x","class":"income","category":"Groceries"}`)},
		{"income class with empty category", cashflowSeedDoc(seedCatGroceries+","+seedCatSalary+","+seedCatRent,
			seedMapGroceries+`,{"id":"pluggy-x","class":"income","category":""}`)},
		{"non-spending class with a category", cashflowSeedDoc(seedCatGroceries+","+seedCatRent,
			seedMapGroceries+`,{"id":"pluggy-x","class":"card_payment","category":"Groceries"}`)},
		{"duplicate id", cashflowSeedDoc(seedCatGroceries+","+seedCatRent,
			seedMapGroceries+`,{"id":"pluggy-groceries","class":"card_payment","category":""}`)},
		{"duplicate name", cashflowSeedDoc(seedCatGroceries+","+seedCatRent+","+`{"name":"Groceries","kind":"income"}`,
			seedMapGroceries)},
		{"empty id", cashflowSeedDoc(seedCatGroceries+","+seedCatRent,
			seedMapGroceries+`,{"id":"","class":"card_payment","category":""}`)},
		{"empty category name", cashflowSeedDoc(seedCatGroceries+","+seedCatRent+","+`{"name":"","kind":"spending"}`,
			seedMapGroceries)},
		{"bad kind", cashflowSeedDoc(seedCatGroceries+","+seedCatRent+","+`{"name":"Other","kind":"transfer"}`,
			seedMapGroceries)},
	}

	database := openMigrated(t)
	if err := loadCashflowSeed(database, []byte(cashflowSeedFull)); err != nil {
		t.Fatalf("seed load: %v", err)
	}
	wantCategories := cashflowCategoryDump(t, database)
	wantMap := cashflowMapDump(t, database)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := loadCashflowSeed(database, []byte(tc.seed)); err == nil {
				t.Fatal("loadCashflowSeed: want error, got nil")
			}
			if got := cashflowCategoryDump(t, database); got != wantCategories {
				t.Errorf("categories changed after rejected seed:\n%s\nwant:\n%s", got, wantCategories)
			}
			if got := cashflowMapDump(t, database); got != wantMap {
				t.Errorf("map changed after rejected seed:\n%s\nwant:\n%s", got, wantMap)
			}
		})
	}
}

func TestLoadCashflowSeedDeletesRowsRemovedFromFile(t *testing.T) {
	database := openMigrated(t)

	if err := loadCashflowSeed(database, []byte(cashflowSeedFull)); err != nil {
		t.Fatalf("first load: %v", err)
	}
	if err := loadCashflowSeed(database, []byte(cashflowSeedSmall)); err != nil {
		t.Fatalf("second load: %v", err)
	}

	if got, want := cashflowCategoryDump(t, database), "name=Groceries;kind=spending;\n"; got != want {
		t.Errorf("categories = %q, want %q", got, want)
	}
	if got, want := cashflowMapDump(t, database), "pluggy_category_id=pluggy-groceries;class=spending;owner_category=Groceries;\n"; got != want {
		t.Errorf("map = %q, want %q", got, want)
	}
}

func TestLoadCashflowSeedLeavesTransactionOverridesUntouched(t *testing.T) {
	database := openMigrated(t)
	if _, err := database.Exec(`INSERT INTO transaction_overrides(transaction_id, category, updated_at, month_offset, kind, reviewed)
		VALUES ('tx-1', 'Groceries', '2026-01-01T00:00:00Z', NULL, NULL, NULL),
		       ('tx-2', 'Dining', '2026-01-02T00:00:00Z', 1, 'spending', 1)`); err != nil {
		t.Fatalf("insert overrides: %v", err)
	}
	const overridesQuery = `SELECT * FROM transaction_overrides ORDER BY transaction_id`
	before := dumpRows(t, database, overridesQuery)

	if err := loadCashflowSeed(database, []byte(cashflowSeedFull)); err != nil {
		t.Fatalf("first load: %v", err)
	}
	if err := loadCashflowSeed(database, []byte(cashflowSeedSmall)); err != nil {
		t.Fatalf("second load: %v", err)
	}

	if after := dumpRows(t, database, overridesQuery); after != before {
		t.Errorf("transaction_overrides changed:\n%s\nwant:\n%s", after, before)
	}
}

func TestLoadCashflowSeedLogsOnlyOverrideCount(t *testing.T) {
	database := openMigrated(t)
	if err := loadCashflowSeed(database, []byte(cashflowSeedSmall)); err != nil {
		t.Fatalf("seed load: %v", err)
	}
	insertTransactionOverride(t, database, "tx-1", "Groceries")
	insertTransactionOverride(t, database, "tx-2", "Dining")
	insertTransactionOverride(t, database, "tx-3", "")

	var buf bytes.Buffer
	prevOut, prevFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	t.Cleanup(func() {
		log.SetOutput(prevOut)
		log.SetFlags(prevFlags)
	})

	if err := loadCashflowSeed(database, []byte(cashflowSeedSmall)); err != nil {
		t.Fatalf("reload: %v", err)
	}

	const want = "cashflow: 1 overrides name a category that is not in the seed\n"
	if got := buf.String(); got != want {
		t.Errorf("log output = %q, want %q", got, want)
	}
}

func TestMigrateLoadsEmbeddedSeedAndCanRunAgain(t *testing.T) {
	database := openMigrated(t)
	if err := Migrate(database); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
}
