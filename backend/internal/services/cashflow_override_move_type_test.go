package services

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
)

// Fake data only. The row is the seeded posted spending row from cashflowWriteSetup.

const (
	cashflowMoveTypeSeedSQL   = `INSERT INTO transaction_overrides(transaction_id, category, updated_at, kind, move_type) VALUES(?, '', ?, 'move', 'investment')`
	cashflowMoveTypeReadSQL   = `SELECT kind, move_type FROM transaction_overrides WHERE transaction_id = ?`
	cashflowMoveTypeUpdateSQL = `UPDATE transaction_overrides SET kind = ? WHERE transaction_id = ?`
)

func cashflowMoveTypeSeed(t *testing.T, svc *Service) {
	t.Helper()
	if _, err := svc.DB.ExecContext(context.Background(), `DELETE FROM transaction_overrides`); err != nil {
		t.Fatalf("reset overrides: %v", err)
	}
	if _, err := svc.DB.ExecContext(context.Background(), cashflowMoveTypeSeedSQL, cashflowWriteSpendID, cashflowWriteStamp); err != nil {
		t.Fatalf("seed typed move: %v", err)
	}
}

func cashflowMoveTypeStored(t *testing.T, svc *Service) (kind string, moveType sql.NullString) {
	t.Helper()
	if err := svc.DB.QueryRowContext(context.Background(), cashflowMoveTypeReadSQL, cashflowWriteSpendID).Scan(&kind, &moveType); err != nil {
		t.Fatalf("read stored move type: %v", err)
	}
	return kind, moveType
}

// A write that changes the kind away from move clears the stored type.
func TestCashflowOverrideMoveTypeClearedWhenKindLeavesMove(t *testing.T) {
	svc, cat := cashflowWriteSetup(t)
	cashflowMoveTypeSeed(t, svc)
	body := fmt.Sprintf(`{"kind":"spending","category":%q}`, cat)
	if _, err := svc.PatchCashflowOverride(context.Background(), cashflowWriteSpendID, cashflowWriteParse(t, body)); err != nil {
		t.Fatalf("patch: %v", err)
	}
	kind, moveType := cashflowMoveTypeStored(t, svc)
	if kind != kindSpending || moveType.Valid {
		t.Fatalf("kind %q move_type %v, want spending and NULL", kind, moveType)
	}
}

// A write that keeps kind move and does not mention move_type keeps the type.
func TestCashflowOverrideMoveTypeKeptWhileKindStaysMove(t *testing.T) {
	svc, _ := cashflowWriteSetup(t)
	cashflowMoveTypeSeed(t, svc)
	if _, err := svc.PatchCashflowOverride(context.Background(), cashflowWriteSpendID, cashflowWriteParse(t, `{"month_offset":1}`)); err != nil {
		t.Fatalf("patch: %v", err)
	}
	kind, moveType := cashflowMoveTypeStored(t, svc)
	if kind != kindMove || !moveType.Valid || moveType.String != moveTypeInvestment {
		t.Fatalf("kind %q move_type %v, want move and investment", kind, moveType)
	}
}

// The upsert itself drops a type from any write whose kind is not move, even one that did not read the row.
func TestCashflowOverrideUpsertClearsMoveTypeForOtherKinds(t *testing.T) {
	svc, _ := cashflowWriteSetup(t)
	cashflowMoveTypeSeed(t, svc)
	ctx := context.Background()
	if _, err := svc.DB.ExecContext(ctx, cashflowOverrideUpsertSQL, cashflowWriteSpendID, "", cashflowWriteStamp, nil, kindSpending, nil, moveTypeInvestment); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	kind, moveType := cashflowMoveTypeStored(t, svc)
	if kind != kindSpending || moveType.Valid {
		t.Fatalf("kind %q move_type %v, want spending and NULL", kind, moveType)
	}
}

// The loader reads a type only for a move override; a stale type under another kind is ignored.
func TestCashflowLoaderReadsMoveTypeOnlyForMove(t *testing.T) {
	svc, _ := cashflowWriteSetup(t)
	cashflowMoveTypeSeed(t, svc)
	ctx := context.Background()

	data, err := svc.loadCashflow(ctx)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	in, ok := cashflowFindInput(data, cashflowWriteSpendID)
	if !ok || in.Override == nil || in.Override.MoveType != moveTypeInvestment {
		t.Fatalf("loaded override %+v, want move type investment", in.Override)
	}

	if _, err := svc.DB.ExecContext(ctx, cashflowMoveTypeUpdateSQL, kindSpending, cashflowWriteSpendID); err != nil {
		t.Fatalf("set kind: %v", err)
	}
	data, err = svc.loadCashflow(ctx)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	in, ok = cashflowFindInput(data, cashflowWriteSpendID)
	if !ok || in.Override == nil || in.Override.MoveType != "" {
		t.Fatalf("loaded override %+v, want no move type under kind spending", in.Override)
	}
}
