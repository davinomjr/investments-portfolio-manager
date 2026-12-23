package db

import (
	"context"
	"database/sql"
	"fmt"
)

// cashflowQuerier is satisfied by *sql.DB and *sql.Tx, so callers can run
// these inside a transaction.
type cashflowQuerier interface {
	Query(query string, args ...any) (*sql.Rows, error)
	Exec(query string, args ...any) (sql.Result, error)
}

// cashflowContextQuerier is satisfied by *sql.DB and *sql.Tx for reads that take a context.
type cashflowContextQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// CashflowRule is one row of cashflow_rules. Empty strings mean unset, as stored.
type CashflowRule struct {
	ID          string
	Position    int
	Match       string
	AccountType string
	Direction   string
	Class       string
	Category    string
	MoveType    string
	Revision    int
	CreatedAt   string
}

const (
	cashflowListRulesSQL = `SELECT id, position, "match", account_type, direction, class, category, move_type, revision, created_at
		FROM cashflow_rules ORDER BY position DESC, id`
	cashflowInsertOwnerCategorySQL = `INSERT INTO cashflow_owner_categories(name, created_at) VALUES(?, ?)`
	cashflowListOwnerCategoriesSQL = `SELECT name FROM cashflow_owner_categories ORDER BY name`

	cashflowListRulesErr           = "list cashflow rules"
	cashflowInsertOwnerCategoryErr = "insert cashflow owner category"
	cashflowListOwnerCategoriesErr = "list cashflow owner categories"
)

// ListCashflowRules returns every stored rule, highest position first. Ties
// fall back to id so the order is the same on every call.
func ListCashflowRules(ctx context.Context, q cashflowContextQuerier) ([]CashflowRule, error) {
	rows, err := q.QueryContext(ctx, cashflowListRulesSQL)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", cashflowListRulesErr, err)
	}
	defer func() { _ = rows.Close() }()
	var out []CashflowRule
	for rows.Next() {
		var r CashflowRule
		if err := rows.Scan(&r.ID, &r.Position, &r.Match, &r.AccountType, &r.Direction,
			&r.Class, &r.Category, &r.MoveType, &r.Revision, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("%s: %w", cashflowListRulesErr, err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", cashflowListRulesErr, err)
	}
	return out, nil
}

// InsertCashflowOwnerCategory stores a category the owner created. createdAt is UTC RFC3339.
func InsertCashflowOwnerCategory(q cashflowQuerier, name, createdAt string) error {
	if _, err := q.Exec(cashflowInsertOwnerCategorySQL, name, createdAt); err != nil {
		return fmt.Errorf("%s: %w", cashflowInsertOwnerCategoryErr, err)
	}
	return nil
}

// ListCashflowOwnerCategories returns the owner category names in name order.
func ListCashflowOwnerCategories(q cashflowQuerier) ([]string, error) {
	rows, err := q.Query(cashflowListOwnerCategoriesSQL)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", cashflowListOwnerCategoriesErr, err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("%s: %w", cashflowListOwnerCategoriesErr, err)
		}
		out = append(out, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", cashflowListOwnerCategoriesErr, err)
	}
	return out, nil
}
