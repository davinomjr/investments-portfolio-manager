package services

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"investments-portfolio-manager/backend/internal/db"
)

// ErrCashflowCategoryNotFound is returned for a name that is not an owner category. Seed categories
// answer it too, so a seed category can never be deleted.
var ErrCashflowCategoryNotFound = errors.New("category not found")

// ParseCashflowCategoryDelete decodes a DELETE body that names the owner category. Unknown and repeated
// keys, a missing name and a blank name are refused with the fixed name text.
func ParseCashflowCategoryDelete(body []byte) (string, error) {
	top, err := cashflowStrictObject(body, "name")
	if err != nil {
		return "", errRuleCategoryName
	}
	name, err := cashflowRequiredString(top, "name")
	if err != nil {
		return "", errRuleCategoryName
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errRuleCategoryName
	}
	return name, nil
}

// DeleteCashflowOwnerCategory removes an owner category when no override of an existing transaction and no
// stored rule names it. The checks and the delete run under the write lock, so a save that names the
// category cannot land between them.
func (s *Service) DeleteCashflowOwnerCategory(ctx context.Context, name string) error {
	_, err := runCashflowLockedWrite(s, ctx, func(lockCtx context.Context, conn *sql.Conn) (struct{}, error) {
		return struct{}{}, s.deleteCashflowOwnerCategoryLocked(lockCtx, conn, name)
	})
	return err
}

// deleteCashflowOwnerCategoryLocked holds the write lock. A seed name is refused as not found even when an
// owner row carries it, because the seed still provides that name.
func (s *Service) deleteCashflowOwnerCategoryLocked(ctx context.Context, conn *sql.Conn, name string) error {
	owner, err := db.CashflowOwnerCategoryStored(ctx, conn, name)
	if err != nil {
		return err
	}
	seed, err := db.CashflowSeedCategoryStored(ctx, conn, name)
	if err != nil {
		return err
	}
	if !owner || seed {
		return ErrCashflowCategoryNotFound
	}
	inUse, err := db.CashflowCategoriesInUse(ctx, conn)
	if err != nil {
		return err
	}
	if inUse[name] {
		return errRuleCategoryUsed
	}
	if err := s.cashflowRuleStep(cashflowRuleStepCategoryDelete); err != nil {
		return err
	}
	deleted, err := db.DeleteCashflowOwnerCategory(db.CashflowLockedConn{Ctx: ctx, Conn: conn}, name)
	if err != nil {
		return err
	}
	if !deleted {
		return ErrCashflowCategoryNotFound
	}
	return nil
}
