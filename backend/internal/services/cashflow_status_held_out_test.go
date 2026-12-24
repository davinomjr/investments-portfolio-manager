package services

import (
	"context"
	"testing"
)

// A held-out item that is unhealthy is listed, but its old update time does not move the date the figures stop at.
func TestCashflowHeldOutUnhealthyItemDoesNotMoveDataStopsAt(t *testing.T) {
	svc := goldSetUpWith(t, true)
	ctx := context.Background()
	mustExecPrivacy(t, svc.DB, `UPDATE pluggy_items SET status = 'OUTDATED', last_updated_at = '2026-10-01T00:00:00Z' WHERE item_id = ?`, goldItemForeign)

	state, err := svc.providerStateOn(ctx, svc.DB)
	if err != nil {
		t.Fatalf("provider state: %v", err)
	}
	items, earliest, err := svc.cashflowUnhealthyItems(ctx, state)
	if err != nil {
		t.Fatalf("cashflowUnhealthyItems: %v", err)
	}
	if len(items) != 1 {
		t.Errorf("unhealthy items = %d, want the held-out item listed", len(items))
	}
	if earliest != "" {
		t.Errorf("data stops at %q from a held-out item, want none", earliest)
	}
}

// A held-out item repeated in the configured list is read once, so its accounts are counted once.
func TestCashflowRepeatedHeldOutItemCountsAccountsOnce(t *testing.T) {
	svc := goldSetUpWith(t, true)
	ctx := context.Background()
	var accounts int
	if err := svc.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM accounts WHERE item_id = ?`, goldItemForeign).Scan(&accounts); err != nil {
		t.Fatalf("count accounts: %v", err)
	}
	data := cashflowData{}
	scope, err := loadCashflowScope(ctx, svc.DB, []string{goldItemForeign, goldItemForeign}, &data)
	if err != nil {
		t.Fatalf("loadCashflowScope: %v", err)
	}
	if len(scope) != 0 || len(data.HeldOutItems) != 1 {
		t.Errorf("scope = %v, held out = %v: want one held-out item, nothing read", scope, data.HeldOutItems)
	}
	if data.HeldOutAccounts != accounts {
		t.Errorf("held-out accounts = %d, want %d", data.HeldOutAccounts, accounts)
	}
}

// Writes to a held-out reais account are refused the same as the dollar account, and nothing is stored.
func TestCashflowHeldOutReaisAccountRowRefusedAndUnwritten(t *testing.T) {
	svc := goldSetUpWith(t, true)
	ctx := context.Background()
	var rowID string
	if err := svc.DB.QueryRowContext(ctx, `SELECT id FROM transactions WHERE account_id = ? ORDER BY id LIMIT 1`, goldAccForeignBRL).Scan(&rowID); err != nil {
		t.Fatalf("find a held-out reais row: %v", err)
	}
	var before int
	if err := svc.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM transaction_overrides`).Scan(&before); err != nil {
		t.Fatalf("count overrides: %v", err)
	}
	p := CashflowOverridePatch{Kind: cashflowPatch[string]{Set: true, Value: kindIncome}}
	if _, err := svc.PatchCashflowOverride(ctx, rowID, p); err != ErrCashflowTransactionNotFound {
		t.Fatalf("override on held-out reais row: err = %v, want %v", err, ErrCashflowTransactionNotFound)
	}
	var after int
	if err := svc.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM transaction_overrides`).Scan(&after); err != nil {
		t.Fatalf("count overrides: %v", err)
	}
	if after != before {
		t.Errorf("overrides %d -> %d after a refused write", before, after)
	}
}
