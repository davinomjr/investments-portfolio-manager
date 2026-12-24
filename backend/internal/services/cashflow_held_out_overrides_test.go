package services

import (
	"context"
	"testing"
)

// A category named by an override of a held-out row is still in use: the delete must refuse it.
func TestCashflowHeldOutOverrideCategoryBlocksDelete(t *testing.T) {
	svc := goldSetUpWith(t, true)
	ctx := context.Background()
	const category = "Zoo"

	var brlRow string
	if err := svc.DB.QueryRowContext(ctx, `SELECT t.id FROM transactions t JOIN accounts a ON a.id = t.account_id
		WHERE a.id NOT LIKE 'gold-acc-foreign%' ORDER BY t.id LIMIT 1`).Scan(&brlRow); err != nil {
		t.Fatalf("find a BRL row: %v", err)
	}
	// Creating the owner category names it on a BRL row; clearing that row leaves the category existing and unused.
	if _, err := svc.PatchCashflowOverride(ctx, brlRow, CashflowOverridePatch{NewCategory: cashflowPatch[string]{Set: true, Value: category}}); err != nil {
		t.Fatalf("create owner category: %v", err)
	}
	if _, err := svc.PatchCashflowOverride(ctx, brlRow, CashflowOverridePatch{Category: cashflowPatch[string]{Set: true, Null: true}}); err != nil {
		t.Fatalf("clear category on BRL row: %v", err)
	}
	if err := svc.DeleteCashflowOwnerCategory(ctx, category); err != nil {
		t.Fatalf("delete with nothing using it: %v", err)
	}
	if _, err := svc.PatchCashflowOverride(ctx, brlRow, CashflowOverridePatch{NewCategory: cashflowPatch[string]{Set: true, Value: category}}); err != nil {
		t.Fatalf("recreate owner category: %v", err)
	}
	if _, err := svc.PatchCashflowOverride(ctx, brlRow, CashflowOverridePatch{Category: cashflowPatch[string]{Set: true, Null: true}}); err != nil {
		t.Fatalf("clear again: %v", err)
	}

	var foreignRow string
	if err := svc.DB.QueryRowContext(ctx, `SELECT t.id FROM transactions t JOIN accounts a ON a.id = t.account_id
		WHERE a.id = ? ORDER BY t.id LIMIT 1`, goldAccForeignUSD).Scan(&foreignRow); err != nil {
		t.Fatalf("find a held-out row: %v", err)
	}
	mustExecPrivacy(t, svc.DB, `INSERT INTO transaction_overrides(transaction_id, category, updated_at) VALUES(?, ?, '2026-12-01T00:00:00Z')`, foreignRow, category)

	if err := svc.DeleteCashflowOwnerCategory(ctx, category); err != errRuleCategoryUsed {
		t.Fatalf("delete with a held-out row using it: err = %v, want %v", err, errRuleCategoryUsed)
	}
}

// The not-in-seed count skips held-out rows, and still counts a BRL row with the same kind of override.
func TestCashflowOverrideNotInSeedCountSkipsHeldOut(t *testing.T) {
	svc := goldSetUpWith(t, true)
	ctx := context.Background()
	count := func() int {
		t.Helper()
		d, rows := cashflowBaselineClassify(t, svc)
		obs, err := svc.cashflowObservability(ctx, d, rows)
		if err != nil {
			t.Fatalf("observability: %v", err)
		}
		return obs.OverrideCategoriesNotInSeed
	}
	var brlRow, foreignRow string
	if err := svc.DB.QueryRowContext(ctx, `SELECT t.id FROM transactions t JOIN accounts a ON a.id = t.account_id
		WHERE a.id NOT LIKE 'gold-acc-foreign%' ORDER BY t.id LIMIT 1`).Scan(&brlRow); err != nil {
		t.Fatalf("find a BRL row: %v", err)
	}
	if err := svc.DB.QueryRowContext(ctx, `SELECT t.id FROM transactions t JOIN accounts a ON a.id = t.account_id
		WHERE a.id = ? ORDER BY t.id LIMIT 1`, goldAccForeignUSD).Scan(&foreignRow); err != nil {
		t.Fatalf("find a held-out row: %v", err)
	}

	before := count()
	mustExecPrivacy(t, svc.DB, `INSERT INTO transaction_overrides(transaction_id, category, updated_at) VALUES(?, 'Not In Seed', '2026-12-01T00:00:00Z')`, foreignRow)
	if got := count(); got != before {
		t.Errorf("held-out override moved the not-in-seed count from %d to %d", before, got)
	}
	mustExecPrivacy(t, svc.DB, `INSERT INTO transaction_overrides(transaction_id, category, updated_at) VALUES(?, 'Not In Seed', '2026-12-01T00:00:00Z')`, brlRow)
	if got := count(); got != before+1 {
		t.Errorf("BRL override moved the not-in-seed count from %d to %d, want %d", before, got, before+1)
	}
}
