package db

import (
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"testing"
)

const importPageRuleSQL = `INSERT INTO cashflow_rules(id, position, "match", account_type, direction, class, category, move_type, revision, created_at)
	VALUES(?, ?, 'FAKE TX page', 'BANK', '', '', 'Groceries', '', 1, '2026-01-01T00:00:00Z')`

// importNeedles are fake values that must never appear in an import error.
var importNeedles = []string{"FAKE TX", "Fake Category", "a_1", "a_2", "a_3", "Groceries", "fake_class"}

func importMarkerSet(t *testing.T, database *sql.DB) bool {
	t.Helper()
	var n int
	if err := database.QueryRow(`SELECT COUNT(*) FROM cashflow_meta WHERE key = 'rules_imported'`).Scan(&n); err != nil {
		t.Fatalf("count marker: %v", err)
	}
	return n == 1
}

func importRules(t *testing.T, database *sql.DB) []CashflowRule {
	t.Helper()
	rules, err := ListCashflowRules(database)
	if err != nil {
		t.Fatalf("ListCashflowRules: %v", err)
	}
	return rules
}

func TestImportCashflowRulesOrderAndPositions(t *testing.T) {
	database := openMigrated(t)
	if _, err := database.Exec(importPageRuleSQL, "r-0a1b", 7); err != nil {
		t.Fatalf("insert page rule: %v", err)
	}
	raw := `[{"id":"a_1","match":"FAKE TX one","account_type":"BANK","category":"Groceries"},` +
		`{"id":"a_2","match":"FAKE TX two","account_type":"BANK","class":"investment_move","direction":"debit"},` +
		`{"id":"a_3","match":"FAKE TX three","account_type":"BANK","class":"card_payment"}]`

	n, err := ImportCashflowRules(database, raw)
	if err != nil {
		t.Fatalf("ImportCashflowRules: %v", err)
	}
	if n != 3 {
		t.Fatalf("imported %d, want 3", n)
	}
	got := importRules(t, database)
	wantPositions := map[string]int{"r-0a1b": 7, "a_1": 6, "a_2": 5, "a_3": 4}
	var ids []string
	for _, r := range got {
		ids = append(ids, r.ID)
		if r.Position != wantPositions[r.ID] {
			t.Errorf("rule %s position = %d, want %d", r.ID, r.Position, wantPositions[r.ID])
		}
	}
	if want := []string{"r-0a1b", "a_1", "a_2", "a_3"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("list order = %v, want %v", ids, want)
	}
	if got[2].Class != "investment_move" || got[2].Direction != "debit" {
		t.Errorf("a_2 class/direction = %q/%q, want investment_move/debit", got[2].Class, got[2].Direction)
	}
	if !importMarkerSet(t, database) {
		t.Error("rules_imported marker not set after a successful import")
	}
}

func TestImportCashflowRulesKeepsMatchBytes(t *testing.T) {
	database := openMigrated(t)
	raw := `[{"id":"a_1","match":"FAKE TX trailing ","account_type":"BANK","category":"Groceries"},` +
		`{"id":"a_2","match":"FAKE TX café","account_type":"BANK","category":"Groceries"}]`
	if _, err := ImportCashflowRules(database, raw); err != nil {
		t.Fatalf("ImportCashflowRules: %v", err)
	}
	got := importRules(t, database)
	want := map[string]string{"a_1": "FAKE TX trailing ", "a_2": "FAKE TX café"}
	if len(got) != 2 {
		t.Fatalf("stored %d rules, want 2", len(got))
	}
	for _, r := range got {
		if r.Match != want[r.ID] {
			t.Errorf("rule %s match = %q, want %q", r.ID, r.Match, want[r.ID])
		}
	}
}

func TestImportCashflowRulesSecondRunDoesNothing(t *testing.T) {
	database := openMigrated(t)
	first := `[{"id":"a_1","match":"FAKE TX one","account_type":"BANK","category":"Groceries"},` +
		`{"id":"a_2","match":"FAKE TX two","account_type":"BANK","category":"Salary"}]`
	if _, err := ImportCashflowRules(database, first); err != nil {
		t.Fatalf("first import: %v", err)
	}
	if _, err := database.Exec(`UPDATE cashflow_rules SET "match" = 'FAKE TX edited' WHERE id = 'a_1'`); err != nil {
		t.Fatalf("edit rule: %v", err)
	}
	if _, err := database.Exec(`DELETE FROM cashflow_rules WHERE id = 'a_2'`); err != nil {
		t.Fatalf("delete rule: %v", err)
	}
	before := importRules(t, database)

	changed := `[{"id":"b_1","match":"FAKE TX other","account_type":"BANK","category":"Groceries"}]`
	n, err := ImportCashflowRules(database, changed)
	if err != nil || n != 0 {
		t.Fatalf("second import = %d, %v; want 0, nil", n, err)
	}
	if after := importRules(t, database); !reflect.DeepEqual(before, after) {
		t.Errorf("second import changed rules:\nbefore %+v\nafter  %+v", before, after)
	}

	if _, err := database.Exec(`DELETE FROM cashflow_rules`); err != nil {
		t.Fatalf("delete all: %v", err)
	}
	if n, err := ImportCashflowRules(database, first); err != nil || n != 0 {
		t.Fatalf("import after deleting all = %d, %v; want 0, nil", n, err)
	}
	if rules := importRules(t, database); len(rules) != 0 {
		t.Errorf("rules after deleting all = %d, want 0", len(rules))
	}
}

func TestImportCashflowRulesEmptyValueSetsNoMarker(t *testing.T) {
	database := openMigrated(t)
	for _, raw := range []string{"", "   ", "[]", " [ ] "} {
		n, err := ImportCashflowRules(database, raw)
		if err != nil || n != 0 {
			t.Errorf("import %q = %d, %v; want 0, nil", raw, n, err)
		}
		if importMarkerSet(t, database) {
			t.Errorf("import %q set the marker", raw)
		}
	}
	// Rules added to the variable later still import.
	n, err := ImportCashflowRules(database, `[{"id":"a_1","match":"FAKE TX one","account_type":"BANK","category":"Groceries"}]`)
	if err != nil || n != 1 {
		t.Fatalf("import after empty values = %d, %v; want 1, nil", n, err)
	}
}

func TestImportCashflowRulesBadValuesStoreNothing(t *testing.T) {
	valid := `{"id":"a_1","match":"FAKE TX one","account_type":"BANK","category":"Groceries"}`
	tests := []struct {
		name    string
		raw     string
		index   int
		message string
	}{
		{"malformed element", `[{"id":"a_1"`, 1, "CASHFLOW_RULES rule 1: malformed JSON"},
		{"not an array", `{"id":"a_1"}`, 0, "CASHFLOW_RULES: malformed JSON"},
		{"unknown key on rule 2", `[` + valid + `,{"id":"a_2","match":"FAKE TX two","account_type":"BANK","category":"Groceries","extra":"x"}]`, 2, "CASHFLOW_RULES rule 2: unknown key"},
		{"match under 3 on rule 2", `[` + valid + `,{"id":"a_2","match":"ab","account_type":"BANK","category":"Groceries"}]`, 2, "CASHFLOW_RULES rule 2: match missing or under 3 characters"},
		{"duplicate id on rule 2", `[` + valid + `,{"id":"a_1","match":"FAKE TX two","account_type":"BANK","category":"Groceries"}]`, 2, "CASHFLOW_RULES rule 2: duplicate id"},
		{"unknown category on rule 2", `[` + valid + `,{"id":"a_2","match":"FAKE TX two","account_type":"BANK","category":"Fake Category"}]`, 2, "CASHFLOW_RULES rule 2: unknown category"},
		{"category does not fit class", `[{"id":"a_1","match":"FAKE TX one","account_type":"BANK","class":"investment_move","category":"Groceries"}]`, 1, "CASHFLOW_RULES rule 1: category does not fit class"},
		{"unknown class", `[{"id":"a_1","match":"FAKE TX one","account_type":"BANK","class":"fake_class"}]`, 1, "CASHFLOW_RULES rule 1: unknown class"},
		{"bad account type", `[{"id":"a_1","match":"FAKE TX one","account_type":"NOPE","category":"Groceries"}]`, 1, "CASHFLOW_RULES rule 1: account_type missing or invalid"},
		{"effect not allowed on credit", `[{"id":"a_1","match":"FAKE TX one","account_type":"CREDIT","direction":"debit","class":"card_payment"}]`, 1, "CASHFLOW_RULES rule 1: effect not allowed for account"},
		{"no effect", `[{"id":"a_1","match":"FAKE TX one","account_type":"BANK"}]`, 1, "CASHFLOW_RULES rule 1: no effect: set class or category"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			database := openMigrated(t)
			n, err := ImportCashflowRules(database, tt.raw)
			if err == nil {
				t.Fatalf("imported %d rules, want an error", n)
			}
			var importErr *CashflowImportError
			if !errors.As(err, &importErr) {
				t.Fatalf("error %T is not a CashflowImportError", err)
			}
			if importErr.Rule != tt.index || importErr.Database {
				t.Errorf("Rule = %d, Database = %v; want %d, false", importErr.Rule, importErr.Database, tt.index)
			}
			if msg := err.Error(); msg != tt.message {
				t.Errorf("message = %q, want %q", msg, tt.message)
			}
			for _, needle := range importNeedles {
				if strings.Contains(err.Error(), needle) {
					t.Errorf("message %q contains %q", err.Error(), needle)
				}
			}
			if rules := importRules(t, database); len(rules) != 0 {
				t.Errorf("stored %d rules after a failed import, want 0", len(rules))
			}
			if importMarkerSet(t, database) {
				t.Error("marker set after a failed import")
			}
		})
	}
}

func TestImportCashflowRulesDatabaseErrorRollsBack(t *testing.T) {
	database := openMigrated(t)
	// A page rule already holds id a_2, so the second insert fails on the primary key after a_1 was written.
	if _, err := database.Exec(importPageRuleSQL, "a_2", 100); err != nil {
		t.Fatalf("insert colliding rule: %v", err)
	}
	raw := `[{"id":"a_1","match":"FAKE TX one","account_type":"BANK","category":"Groceries"},` +
		`{"id":"a_2","match":"FAKE TX two","account_type":"BANK","category":"Groceries"},` +
		`{"id":"a_3","match":"FAKE TX three","account_type":"BANK","category":"Groceries"}]`

	n, err := ImportCashflowRules(database, raw)
	if err == nil {
		t.Fatalf("imported %d rules, want a database error", n)
	}
	var importErr *CashflowImportError
	if !errors.As(err, &importErr) || !importErr.Database || importErr.Rule != 0 {
		t.Fatalf("error = %v, want a database error with no rule index", err)
	}
	if msg := err.Error(); msg != "CASHFLOW_RULES import: database error" {
		t.Errorf("message = %q", msg)
	}
	for _, needle := range importNeedles {
		if strings.Contains(err.Error(), needle) {
			t.Errorf("message contains %q", needle)
		}
	}
	rules := importRules(t, database)
	if len(rules) != 1 || rules[0].ID != "a_2" || rules[0].Match != "FAKE TX page" {
		t.Errorf("rules after rollback = %+v, want only the colliding page rule", rules)
	}
	if importMarkerSet(t, database) {
		t.Error("marker set after a database error")
	}
}
