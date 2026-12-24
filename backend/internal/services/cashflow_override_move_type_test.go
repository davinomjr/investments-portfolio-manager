package services

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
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
	if kind != kindMove || !moveType.Valid || moveType.String != string(config.MoveInvestment) {
		t.Fatalf("kind %q move_type %v, want move and investment", kind, moveType)
	}
}

// The upsert itself drops a type from any write whose kind is not move, even one that did not read the row.
func TestCashflowOverrideUpsertClearsMoveTypeForOtherKinds(t *testing.T) {
	svc, _ := cashflowWriteSetup(t)
	cashflowMoveTypeSeed(t, svc)
	ctx := context.Background()
	if _, err := svc.DB.ExecContext(ctx, cashflowOverrideUpsertSQL, cashflowWriteSpendID, "", cashflowWriteStamp, nil, kindSpending, nil, string(config.MoveInvestment)); err != nil {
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
	if !ok || in.Override == nil || in.Override.MoveType != string(config.MoveInvestment) {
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

// A stored type under a stored kind other than move is stale and never carried into a move.
// A stored type under a stored kind other than move is stale. A move written over it without a type
// is refused, so the stale type is never carried into a move, and the row stays as it was stored.
func TestCashflowOverrideMoveTypeStaleKindNotCarried(t *testing.T) {
	svc, _ := cashflowWriteSetup(t)
	ctx := context.Background()
	if _, err := svc.DB.ExecContext(ctx, `DELETE FROM transaction_overrides`); err != nil {
		t.Fatalf("reset overrides: %v", err)
	}
	if _, err := svc.DB.ExecContext(ctx, `INSERT INTO transaction_overrides(transaction_id, category, updated_at, kind, move_type) VALUES(?, '', ?, 'spending', 'investment')`, cashflowWriteSpendID, cashflowWriteStamp); err != nil {
		t.Fatalf("seed stale row: %v", err)
	}
	if _, err := svc.PatchCashflowOverride(ctx, cashflowWriteSpendID, cashflowWriteParse(t, `{"kind":"move"}`)); err == nil {
		t.Fatalf("untyped move over a stale type accepted")
	}
	kind, moveType := cashflowMoveTypeStored(t, svc)
	if kind != kindSpending || !moveType.Valid || moveType.String != string(config.MoveInvestment) {
		t.Fatalf("kind %q move_type %v after refused write, want spending and investment unchanged", kind, moveType)
	}
}

func TestCashflowResolveOverrideMoveType(t *testing.T) {
	ctx := ovrTestContext(kindSpending, testCatFood)
	ctx.MoveTypes = cashflowMoveTypesFor(accountTypeBank, txTypeDebit)
	typedMove := cashflowOverrideState{Kind: ovrPtr(kindMove), MoveType: config.MoveInvestment}
	tests := []struct {
		name         string
		cur          cashflowOverrideState
		patch        cashflowOverridePatch
		wantKind     string // "" means no kind
		wantMoveType config.RuleMoveType
		wantMonth    *int
	}{
		{
			name:     "move to spending drops the type",
			cur:      typedMove,
			patch:    cashflowOverridePatch{Kind: ovrSet(kindSpending)},
			wantKind: kindSpending,
		},
		{
			name:  "move to no kind drops the type",
			cur:   typedMove,
			patch: cashflowOverridePatch{Kind: ovrNull[string]()},
		},
		{
			name:         "stale spending with a type becomes move with the patched type",
			cur:          cashflowOverrideState{Kind: ovrPtr(kindSpending), MoveType: config.MoveInvestment},
			patch:        cashflowOverridePatch{Kind: ovrSet(kindMove), MoveType: ovrSet(config.MoveOwnTransfer)},
			wantKind:     kindMove,
			wantMoveType: config.MoveOwnTransfer,
		},
		{
			name:         "move with a month change keeps the type",
			cur:          typedMove,
			patch:        cashflowOverridePatch{MonthOffset: ovrSet(1)},
			wantKind:     kindMove,
			wantMoveType: config.MoveInvestment,
			wantMonth:    ovrPtr(1),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, _, err := cashflowResolveOverride(tc.cur, tc.patch, ctx)
			if err != nil {
				t.Fatalf("resolve: %v", err)
			}
			gotKind := ""
			if got.Kind != nil {
				gotKind = *got.Kind
			}
			if gotKind != tc.wantKind {
				t.Errorf("kind = %q, want %q", gotKind, tc.wantKind)
			}
			if got.MoveType != tc.wantMoveType {
				t.Errorf("move type = %q, want %q", got.MoveType, tc.wantMoveType)
			}
			if !intPtrEqual(got.MonthOffset, tc.wantMonth) {
				t.Errorf("month offset = %v, want %v", got.MonthOffset, tc.wantMonth)
			}
		})
	}
}
