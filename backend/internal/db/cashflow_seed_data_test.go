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

func TestCashflowSeedMatchesLoadedTables(t *testing.T) {
	taxonomy := readPluggyCategoriesFixture(t)
	seed := parseCashflowSeedForData(t)
	database := openMigrated(t)

	wantClass := make(map[string]string, len(seed.Map))
	for _, r := range seed.Map {
		wantClass[r.ID] = r.Class
	}

	gotClass := make(map[string]string)
	rows, err := database.Query(`SELECT pluggy_category_id, class FROM cashflow_category_map`)
	if err != nil {
		t.Fatalf("query cashflow_category_map: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, class string
		if err := rows.Scan(&id, &class); err != nil {
			t.Fatalf("scan cashflow_category_map: %v", err)
		}
		if _, dup := gotClass[id]; dup {
			t.Errorf("cashflow_category_map has more than one row for id %s", id)
		}
		gotClass[id] = class
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate cashflow_category_map: %v", err)
	}

	taxonomyIDs := make(map[string]bool, len(taxonomy))
	var wrong []string
	for _, c := range taxonomy {
		taxonomyIDs[c.ID] = true
		if gotClass[c.ID] != wantClass[c.ID] || wantClass[c.ID] == "" {
			wrong = append(wrong, c.ID)
		}
	}
	if len(wrong) > 0 {
		sort.Strings(wrong)
		t.Errorf("%d taxonomy ids missing or with a different class in cashflow_category_map: %s", len(wrong), strings.Join(wrong, ", "))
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
// The same check also rejects 14-digit runs (CNPJ-sized numbers).
func TestCashflowSeedAndTaxonomyHaveNoLongDigitRuns(t *testing.T) {
	longRun := regexp.MustCompile(`\d{11}`)
	for _, path := range []string{"cashflow_seed.json", pluggyCategoriesFixture} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if loc := longRun.FindIndex(raw); loc != nil {
			t.Errorf("%s has a run of 11 or more digits at byte offset %d", path, loc[0])
		}
	}
}
