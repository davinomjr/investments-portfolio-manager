package db

import (
	"encoding/json"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

const pluggyCategoriesFixture = "testdata/pluggy_categories.json"

type pluggyCategoryEntry struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func readPluggyCategoriesFixture(t *testing.T) []pluggyCategoryEntry {
	t.Helper()
	raw, err := os.ReadFile(pluggyCategoriesFixture)
	if err != nil {
		t.Fatalf("read %s: %v", pluggyCategoriesFixture, err)
	}
	var entries []pluggyCategoryEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatalf("parse %s: %v", pluggyCategoriesFixture, err)
	}
	if len(entries) == 0 {
		t.Fatalf("%s has zero entries", pluggyCategoriesFixture)
	}
	return entries
}

func parseCashflowSeedForData(t *testing.T) cashflowSeedFile {
	t.Helper()
	var seed cashflowSeedFile
	if err := json.Unmarshal(cashflowSeedJSON, &seed); err != nil {
		t.Fatalf("parse embedded cashflow seed: %v", err)
	}
	return seed
}

func TestCashflowSeedCoversTaxonomy(t *testing.T) {
	taxonomy := readPluggyCategoriesFixture(t)
	seed := parseCashflowSeedForData(t)

	classByID := make(map[string]string, len(seed.Map))
	for _, r := range seed.Map {
		classByID[r.ID] = r.Class
	}

	var missing, badClass []string
	for _, c := range taxonomy {
		class, ok := classByID[c.ID]
		if !ok {
			missing = append(missing, c.ID)
			continue
		}
		if !cashflowClasses[class] {
			badClass = append(badClass, c.ID)
		}
	}
	if len(missing) > 0 {
		t.Errorf("%d taxonomy ids missing from cashflow seed map: %s", len(missing), strings.Join(missing, ", "))
	}
	if len(badClass) > 0 {
		t.Errorf("%d taxonomy ids mapped to a class outside the closed set: %s", len(badClass), strings.Join(badClass, ", "))
	}
}

func TestCashflowSeedPinsDomainClasses(t *testing.T) {
	seed := parseCashflowSeedForData(t)
	byID := make(map[string]cashflowSeedMapRow, len(seed.Map))
	for _, r := range seed.Map {
		byID[r.ID] = r
	}

	pinned := []struct {
		id, class, category string
	}{
		{"05100000", "card_payment", ""},
		{"05020000", "cash_transfer", ""},
		{"05050000", "exchange", ""},
		{"03010000", "automatic_sweep", ""},
		{"03060000", "investment_income", ""},
		{"15010000", "investment_tax", ""},
		{"15020000", "investment_tax", ""},
		{"06010000", "generic_transfer", ""},
		{"01010000", "income", "Salary"},
		{"08090000", "spending", "Shopping"},
	}
	for _, p := range pinned {
		r, ok := byID[p.id]
		if !ok {
			t.Errorf("id %s missing from cashflow seed map", p.id)
			continue
		}
		if r.Class != p.class || r.Category != p.category {
			t.Errorf("id %s: got class %q category %q, want class %q category %q", p.id, r.Class, r.Category, p.class, p.category)
		}
	}

	for _, r := range seed.Map {
		switch {
		case strings.HasPrefix(r.ID, "04"):
			if r.Class != "same_person_transfer" {
				t.Errorf("id %s starts with 04 but has class %q, want same_person_transfer", r.ID, r.Class)
			}
		case strings.HasPrefix(r.ID, "05"):
			if r.ID == "05020000" || r.ID == "05050000" || r.ID == "05100000" {
				continue
			}
			if r.Class != "generic_transfer" {
				t.Errorf("id %s starts with 05 but has class %q, want generic_transfer", r.ID, r.Class)
			}
		case strings.HasPrefix(r.ID, "03"):
			if r.Class == "spending" || r.Class == "income" {
				t.Errorf("id %s starts with 03 but has class %q", r.ID, r.Class)
			}
		}
	}
}

func TestCashflowSeedMatchesLoadedTables(t *testing.T) {
	taxonomy := readPluggyCategoriesFixture(t)
	seed := parseCashflowSeedForData(t)
	database := openMigrated(t)

	wantClass := make(map[string]string, len(seed.Map))
	wantOwner := make(map[string]string, len(seed.Map))
	for _, r := range seed.Map {
		wantClass[r.ID] = r.Class
		wantOwner[r.ID] = r.Category
	}

	gotClass := make(map[string]string)
	gotOwner := make(map[string]string)
	rows, err := database.Query(`SELECT pluggy_category_id, class, owner_category FROM cashflow_category_map`)
	if err != nil {
		t.Fatalf("query cashflow_category_map: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, class, owner string
		if err := rows.Scan(&id, &class, &owner); err != nil {
			t.Fatalf("scan cashflow_category_map: %v", err)
		}
		if _, dup := gotClass[id]; dup {
			t.Errorf("cashflow_category_map has more than one row for id %s", id)
		}
		gotClass[id] = class
		gotOwner[id] = owner
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate cashflow_category_map: %v", err)
	}

	taxonomyIDs := make(map[string]bool, len(taxonomy))
	var wrong, wrongOwner []string
	for _, c := range taxonomy {
		taxonomyIDs[c.ID] = true
		if gotClass[c.ID] != wantClass[c.ID] || wantClass[c.ID] == "" {
			wrong = append(wrong, c.ID)
		}
		if gotOwner[c.ID] != wantOwner[c.ID] {
			wrongOwner = append(wrongOwner, c.ID)
		}
	}
	if len(wrong) > 0 {
		sort.Strings(wrong)
		t.Errorf("%d taxonomy ids missing or with a different class in cashflow_category_map: %s", len(wrong), strings.Join(wrong, ", "))
	}
	if len(wrongOwner) > 0 {
		sort.Strings(wrongOwner)
		t.Errorf("%d taxonomy ids whose owner_category differs from the seed category: %s", len(wrongOwner), strings.Join(wrongOwner, ", "))
	}
	if len(gotClass) != len(taxonomyIDs) {
		t.Errorf("cashflow_category_map has %d rows, want one per taxonomy id (%d)", len(gotClass), len(taxonomyIDs))
	}

	var orphans []string
	ownerRows, err := database.Query(`SELECT m.pluggy_category_id FROM cashflow_category_map m
		WHERE m.class IN ('spending', 'income')
		AND (m.owner_category = '' OR m.owner_category NOT IN (SELECT name FROM cashflow_categories))`)
	if err != nil {
		t.Fatalf("query owner categories: %v", err)
	}
	defer ownerRows.Close()
	for ownerRows.Next() {
		var id string
		if err := ownerRows.Scan(&id); err != nil {
			t.Fatalf("scan owner category: %v", err)
		}
		orphans = append(orphans, id)
	}
	if err := ownerRows.Err(); err != nil {
		t.Fatalf("iterate owner categories: %v", err)
	}
	if len(orphans) > 0 {
		sort.Strings(orphans)
		t.Errorf("%d spending or income rows lack an owner category that exists in cashflow_categories: %s", len(orphans), strings.Join(orphans, ", "))
	}
}

// ids are at most 9 digits, so a run of 11 or more digits is never a valid id.
// Formatted CPF and CNPJ documents are rejected too, since they hide digits from the run check.
func TestCashflowSeedAndTaxonomyHaveNoLongDigitRuns(t *testing.T) {
	patterns := []struct {
		name string
		re   *regexp.Regexp
	}{
		{"run of 11 or more digits", regexp.MustCompile(`\d{11}`)},
		{"formatted CPF", regexp.MustCompile(`\d{3}\.\d{3}\.\d{3}-\d{2}`)},
		{"formatted CNPJ", regexp.MustCompile(`\d{2}\.\d{3}\.\d{3}/\d{4}-\d{2}`)},
	}
	for _, path := range []string{"cashflow_seed.json", pluggyCategoriesFixture} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		for _, p := range patterns {
			if loc := p.re.FindIndex(raw); loc != nil {
				t.Errorf("%s has a %s at byte offset %d", path, p.name, loc[0])
			}
		}
	}
}
