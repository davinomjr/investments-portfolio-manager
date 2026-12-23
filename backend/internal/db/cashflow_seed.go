package db

import (
	"bytes"
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
)

const (
	cashflowKindSpending = "spending"
	cashflowKindIncome   = "income"

	cashflowClassCardPayment  = "card_payment"
	cashflowClassCashTransfer = "cash_transfer"

	cashflowUpsertCategorySQL    = `INSERT INTO cashflow_categories(name, kind) VALUES(?, ?) ON CONFLICT(name) DO UPDATE SET kind = excluded.kind`
	cashflowUpsertCategoryMapSQL = `INSERT INTO cashflow_category_map(pluggy_category_id, class, owner_category) VALUES(?, ?, ?) ON CONFLICT(pluggy_category_id) DO UPDATE SET class = excluded.class, owner_category = excluded.owner_category`
	cashflowDeleteCategoriesSQL  = `DELETE FROM cashflow_categories WHERE name NOT IN (SELECT value FROM json_each(?))`
	cashflowDeleteCategoryMapSQL = `DELETE FROM cashflow_category_map WHERE pluggy_category_id NOT IN (SELECT value FROM json_each(?))`
	cashflowCountOrphanOverrides = `SELECT COUNT(*) FROM transaction_overrides WHERE category <> '' AND category NOT IN (SELECT name FROM cashflow_category_kinds)`
)

//go:embed cashflow_seed.json
var cashflowSeedJSON []byte

type cashflowSeedFile struct {
	Categories []cashflowSeedCategory `json:"categories"`
	Map        []cashflowSeedMapRow   `json:"map"`
}

type cashflowSeedCategory struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type cashflowSeedMapRow struct {
	ID       string `json:"id"`
	Class    string `json:"class"`
	Category string `json:"category"`
}

// Must match the CHECK constraint on cashflow_category_map.class.
var cashflowClasses = map[string]bool{
	cashflowKindSpending:      true,
	cashflowKindIncome:        true,
	cashflowClassCardPayment:  true,
	cashflowClassCashTransfer: true,
	"generic_transfer":        true,
	"same_person_transfer":    true,
	"exchange":                true,
	"investment_move":         true,
	"automatic_sweep":         true,
	"investment_income":       true,
	"investment_tax":          true,
}

// validateCashflowSeed reports the first problem by index only. Messages never
// include file values, so they are safe to log.
func validateCashflowSeed(seed *cashflowSeedFile) error {
	kinds := make(map[string]string, len(seed.Categories))
	for i, c := range seed.Categories {
		if c.Name == "" {
			return fmt.Errorf("cashflow seed: categories[%d]: name is empty", i)
		}
		if _, dup := kinds[c.Name]; dup {
			return fmt.Errorf("cashflow seed: categories[%d]: duplicate name", i)
		}
		if c.Kind != cashflowKindSpending && c.Kind != cashflowKindIncome {
			return fmt.Errorf("cashflow seed: categories[%d]: kind must be spending or income", i)
		}
		kinds[c.Name] = c.Kind
	}

	ids := make(map[string]bool, len(seed.Map))
	for i, r := range seed.Map {
		if r.ID == "" {
			return fmt.Errorf("cashflow seed: map[%d]: id is empty", i)
		}
		if ids[r.ID] {
			return fmt.Errorf("cashflow seed: map[%d]: duplicate id", i)
		}
		ids[r.ID] = true
		if !cashflowClasses[r.Class] {
			return fmt.Errorf("cashflow seed: map[%d]: unknown class", i)
		}
		switch r.Class {
		case cashflowKindSpending:
			if r.Category == "" {
				return fmt.Errorf("cashflow seed: map[%d]: spending row needs a category", i)
			}
			if kinds[r.Category] != cashflowKindSpending {
				return fmt.Errorf("cashflow seed: map[%d]: spending row needs a spending category", i)
			}
		case cashflowKindIncome:
			if r.Category == "" {
				return fmt.Errorf("cashflow seed: map[%d]: income row needs a category", i)
			}
			if kinds[r.Category] != cashflowKindIncome {
				return fmt.Errorf("cashflow seed: map[%d]: income row needs an income category", i)
			}
		default:
			if r.Category != "" {
				return fmt.Errorf("cashflow seed: map[%d]: category must be empty for this class", i)
			}
		}
	}
	return nil
}

// loadCashflowSeed replaces the cashflow categories and class map with the
// seed in one transaction. Validation runs before anything is written.
func loadCashflowSeed(database *sql.DB, data []byte) error {
	var seed cashflowSeedFile
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&seed); err != nil {
		return fmt.Errorf("cashflow seed: invalid JSON")
	}
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("cashflow seed: invalid JSON")
	}
	if len(seed.Categories) == 0 || len(seed.Map) == 0 {
		return fmt.Errorf("cashflow seed: categories and map must not be empty")
	}
	if err := validateCashflowSeed(&seed); err != nil {
		return err
	}

	tx, err := database.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// A nil slice marshals to null, and NOT IN (NULL) deletes nothing.
	names := make([]string, 0, len(seed.Categories))
	for _, c := range seed.Categories {
		if _, err := tx.Exec(cashflowUpsertCategorySQL, c.Name, c.Kind); err != nil {
			return err
		}
		names = append(names, c.Name)
	}
	ids := make([]string, 0, len(seed.Map))
	for _, r := range seed.Map {
		if _, err := tx.Exec(cashflowUpsertCategoryMapSQL, r.ID, r.Class, r.Category); err != nil {
			return err
		}
		ids = append(ids, r.ID)
	}

	namesJSON, err := json.Marshal(names)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(cashflowDeleteCategoriesSQL, string(namesJSON)); err != nil {
		return err
	}
	idsJSON, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(cashflowDeleteCategoryMapSQL, string(idsJSON)); err != nil {
		return err
	}

	var orphans int
	if err := tx.QueryRow(cashflowCountOrphanOverrides).Scan(&orphans); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	log.Printf("cashflow: %d overrides name a category that is not in the seed", orphans)
	return nil
}
