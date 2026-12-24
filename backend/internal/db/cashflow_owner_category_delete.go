package db

import (
	"context"
	"fmt"
)

const (
	cashflowOwnerCategoryStoredSQL = `SELECT 1 FROM cashflow_owner_categories WHERE name = ?`
	cashflowSeedCategoryStoredSQL  = `SELECT 1 FROM cashflow_categories WHERE name = ?`
	cashflowDeleteOwnerCategorySQL = `DELETE FROM cashflow_owner_categories WHERE name = ?`
	cashflowStoredNameErr          = "read cashflow category name"
	cashflowDeleteOwnerCategoryErr = "delete owner category"
)

// CashflowOwnerCategoryStored reports whether name is an owner category.
func CashflowOwnerCategoryStored(ctx context.Context, q cashflowContextQuerier, name string) (bool, error) {
	return cashflowNameStored(ctx, q, cashflowOwnerCategoryStoredSQL, name)
}

// CashflowSeedCategoryStored reports whether name is a seed category.
func CashflowSeedCategoryStored(ctx context.Context, q cashflowContextQuerier, name string) (bool, error) {
	return cashflowNameStored(ctx, q, cashflowSeedCategoryStoredSQL, name)
}

func cashflowNameStored(ctx context.Context, q cashflowContextQuerier, query, name string) (bool, error) {
	rows, err := q.QueryContext(ctx, query, name)
	if err != nil {
		return false, fmt.Errorf("%s: %w", cashflowStoredNameErr, err)
	}
	defer func() { _ = rows.Close() }()
	found := rows.Next()
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("%s: %w", cashflowStoredNameErr, err)
	}
	return found, nil
}

// DeleteCashflowOwnerCategory removes the owner category name and reports whether a row was removed.
// The caller checks that nothing names it, under the same write lock.
func DeleteCashflowOwnerCategory(q cashflowQuerier, name string) (bool, error) {
	res, err := q.Exec(cashflowDeleteOwnerCategorySQL, name)
	if err != nil {
		return false, fmt.Errorf("%s: %w", cashflowDeleteOwnerCategoryErr, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("%s: %w", cashflowDeleteOwnerCategoryErr, err)
	}
	return n > 0, nil
}
