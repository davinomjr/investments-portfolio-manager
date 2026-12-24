package services

import (
	"context"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

// Fake data only. Each case names a row shape by account type and row type.

type moveGateRow struct {
	name, accountType, rowType string
}

var (
	moveGateBankDebit    = moveGateRow{"bank debit", accountTypeBank, txTypeDebit}
	moveGateBankCredit   = moveGateRow{"bank credit", accountTypeBank, txTypeCredit}
	moveGateCardPurchase = moveGateRow{"card purchase", accountTypeCredit, txTypeDebit}
	moveGateCardCredit   = moveGateRow{"card credit", accountTypeCredit, txTypeCredit}
)

func moveGateCtx(row moveGateRow) cashflowOverrideContext {
	ctx := ovrTestContext(kindMove, "")
	ctx.MoveTypes = cashflowMoveTypesFor(row.accountType, row.rowType)
	ctx.CardPurchase = cashflowCardPurchase(row.accountType, row.rowType)
	return ctx
}

func moveGateTyped(move config.RuleMoveType) cashflowPatch[config.RuleMoveType] {
	return cashflowPatch[config.RuleMoveType]{Set: true, Value: move}
}

func moveGateNullType() cashflowPatch[config.RuleMoveType] {
	return cashflowPatch[config.RuleMoveType]{Set: true, Null: true}
}

// The valid types per row shape, and that a card purchase is the only row that takes an untyped move.
func TestCashflowMoveTypesPerRow(t *testing.T) {
	tests := []struct {
		row  moveGateRow
		want []string
		card bool
	}{
		{moveGateBankDebit, []string{"card_payment", "own_transfer", "investment"}, false},
		{moveGateBankCredit, []string{"card_payment", "own_transfer", "investment"}, false},
		{moveGateCardPurchase, []string{}, true},
		{moveGateCardCredit, []string{"card_payment"}, false},
	}
	for _, tc := range tests {
		t.Run(tc.row.name, func(t *testing.T) {
			got := cashflowMoveTypesFor(tc.row.accountType, tc.row.rowType)
			if len(got) != len(tc.want) {
				t.Fatalf("types %v, want %v", got, tc.want)
			}
			for i := range got {
				if string(got[i]) != tc.want[i] {
					t.Fatalf("types %v, want %v", got, tc.want)
				}
			}
			if cashflowCardPurchase(tc.row.accountType, tc.row.rowType) != tc.card {
				t.Fatalf("card purchase = %v, want %v", !tc.card, tc.card)
			}
		})
	}
}

// Every valid type is accepted on its row shape, and every other type is a 400.
func TestCashflowMoveTypeAcceptedPerRow(t *testing.T) {
	all := []config.RuleMoveType{config.MoveCardPayment, config.MoveOwnTransfer, config.MoveInvestment}
	rows := []moveGateRow{moveGateBankDebit, moveGateBankCredit, moveGateCardPurchase, moveGateCardCredit}
	for _, row := range rows {
		ctx := moveGateCtx(row)
		valid := map[string]bool{}
		for _, v := range ctx.MoveTypes {
			valid[string(v)] = true
		}
		for _, move := range all {
			t.Run(row.name+"/"+string(move), func(t *testing.T) {
				p := cashflowOverridePatch{Kind: ovrSet(kindMove), MoveType: moveGateTyped(move)}
				_, _, err := cashflowResolveOverride(cashflowOverrideState{}, p, ctx)
				if valid[string(move)] && err != nil {
					t.Fatalf("typed %s rejected on %s: %v", move, row.name, err)
				}
				if !valid[string(move)] && err != errOverrideBody {
					t.Fatalf("typed %s on %s: err %v, want invalid override", move, row.name, err)
				}
			})
		}
	}
}

// A write that sets kind move needs a type, except on a card purchase.
func TestCashflowMoveKindNeedsType(t *testing.T) {
	tests := []struct {
		name    string
		row     moveGateRow
		cur     cashflowOverrideState
		patch   cashflowOverridePatch
		wantErr bool
	}{
		{"bank untyped move refused", moveGateBankDebit, cashflowOverrideState{}, cashflowOverridePatch{Kind: ovrSet(kindMove)}, true},
		{"card credit untyped move refused", moveGateCardCredit, cashflowOverrideState{}, cashflowOverridePatch{Kind: ovrSet(kindMove)}, true},
		{"card purchase untyped move allowed", moveGateCardPurchase, cashflowOverrideState{}, cashflowOverridePatch{Kind: ovrSet(kindMove)}, false},
		{"card purchase typed move refused", moveGateCardPurchase, cashflowOverrideState{}, cashflowOverridePatch{Kind: ovrSet(kindMove), MoveType: moveGateTyped(config.MoveInvestment)}, true},
		{"bank typed move allowed", moveGateBankCredit, cashflowOverrideState{}, cashflowOverridePatch{Kind: ovrSet(kindMove), MoveType: moveGateTyped(config.MoveOwnTransfer)}, false},
		{"kind move again keeps a valid stored type", moveGateBankDebit, cashflowOverrideState{Kind: ovrPtr(kindMove), MoveType: config.MoveInvestment}, cashflowOverridePatch{Kind: ovrSet(kindMove)}, false},
		{"kind move again on a legacy untyped move refused", moveGateBankDebit, cashflowOverrideState{Kind: ovrPtr(kindMove)}, cashflowOverridePatch{Kind: ovrSet(kindMove)}, true},
		{"clearing the type of a bank move refused", moveGateBankDebit, cashflowOverrideState{Kind: ovrPtr(kindMove), MoveType: config.MoveInvestment}, cashflowOverridePatch{MoveType: moveGateNullType()}, true},
		{"clearing the type of a card purchase move allowed", moveGateCardPurchase, cashflowOverrideState{Kind: ovrPtr(kindMove)}, cashflowOverridePatch{MoveType: moveGateNullType()}, false},
		{"move_type with spending kind refused", moveGateBankDebit, cashflowOverrideState{}, cashflowOverridePatch{Kind: ovrSet(kindSpending), MoveType: moveGateTyped(config.MoveInvestment)}, true},
		{"move_type alone on a spending row refused", moveGateBankDebit, cashflowOverrideState{Kind: ovrPtr(kindSpending)}, cashflowOverridePatch{MoveType: moveGateTyped(config.MoveInvestment)}, true},
		{"move_type alone on an untyped move sets the type", moveGateBankDebit, cashflowOverrideState{Kind: ovrPtr(kindMove)}, cashflowOverridePatch{MoveType: moveGateTyped(config.MoveInvestment)}, false},
		{"move_type null with no kind allowed", moveGateBankDebit, cashflowOverrideState{Kind: ovrPtr(kindSpending)}, cashflowOverridePatch{MoveType: moveGateNullType()}, false},
		{"empty move_type refused", moveGateBankDebit, cashflowOverrideState{Kind: ovrPtr(kindMove)}, cashflowOverridePatch{MoveType: moveGateTyped("")}, true},
		{"unknown move_type refused", moveGateBankDebit, cashflowOverrideState{Kind: ovrPtr(kindMove)}, cashflowOverridePatch{MoveType: moveGateTyped("salary")}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := cashflowResolveOverride(tc.cur, tc.patch, moveGateCtx(tc.row))
			if tc.wantErr && err != errOverrideBody {
				t.Fatalf("err %v, want invalid override", err)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("err %v, want nil", err)
			}
		})
	}
}

// A patch that touches neither kind nor type is not held to a type: review and month still work on an untyped move.
func TestCashflowUntypedMoveStillReviewedAndMonthed(t *testing.T) {
	untyped := cashflowOverrideState{Kind: ovrPtr(kindMove)}
	tests := []struct {
		name  string
		patch cashflowOverridePatch
	}{
		{"mark reviewed", cashflowOverridePatch{Reviewed: cashflowPatch[bool]{Set: true, Value: true}}},
		{"month change", cashflowOverridePatch{MonthOffset: ovrSet(1)}},
		{"un-review", cashflowOverridePatch{Reviewed: cashflowPatch[bool]{Set: true, Null: true}}},
	}
	for _, row := range []moveGateRow{moveGateBankDebit, moveGateCardPurchase} {
		for _, tc := range tests {
			t.Run(row.name+"/"+tc.name, func(t *testing.T) {
				got, _, err := cashflowResolveOverride(untyped, tc.patch, moveGateCtx(row))
				if err != nil {
					t.Fatalf("err %v, want nil", err)
				}
				if got.Kind == nil || *got.Kind != kindMove || got.MoveType != "" {
					t.Fatalf("state %+v, want untyped move", got)
				}
			})
		}
	}
}

// A rejected typed write stores nothing; an accepted one returns the stored type and the row's valid types.
func TestCashflowMoveTypeWriteAndResponse(t *testing.T) {
	svc, _ := cashflowWriteSetup(t)
	cashflowMoveTypeSeed(t, svc)
	ctx := context.Background()
	if _, err := svc.DB.ExecContext(ctx, `DELETE FROM transaction_overrides`); err != nil {
		t.Fatalf("reset overrides: %v", err)
	}

	if _, err := svc.PatchCashflowOverride(ctx, cashflowWriteSpendID, cashflowWriteParse(t, `{"kind":"move"}`)); err == nil {
		t.Fatalf("untyped move on a bank row accepted")
	}
	var n int
	if err := svc.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM transaction_overrides`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rows after rejected write = %d (%v), want 0", n, err)
	}

	item, err := svc.PatchCashflowOverride(ctx, cashflowWriteSpendID, cashflowWriteParse(t, `{"kind":"move","move_type":"investment"}`))
	if err != nil {
		t.Fatalf("typed move: %v", err)
	}
	if item.Override == nil || item.Override.MoveType == nil || *item.Override.MoveType != "investment" {
		t.Fatalf("override move_type = %+v, want investment", item.Override)
	}
	if want := []string{"card_payment", "own_transfer", "investment"}; len(item.MoveTypes) != len(want) || item.CardPurchase {
		t.Fatalf("move types %v card purchase %v, want %v and false", item.MoveTypes, item.CardPurchase, want)
	}
}

// A typed patch marks the row reviewed like other writes; an explicit reviewed:false still wins, and
// clearing a type is not a write that marks.
func TestCashflowMoveTypeWriteMarksReviewed(t *testing.T) {
	move := cashflowOverrideState{Kind: ovrPtr(kindMove)}
	tests := []struct {
		name         string
		row          moveGateRow
		cur          cashflowOverrideState
		patch        cashflowOverridePatch
		wantReviewed bool
	}{
		{"typed patch alone marks reviewed", moveGateBankDebit, move, cashflowOverridePatch{MoveType: moveGateTyped(config.MoveInvestment)}, true},
		{"typed patch with reviewed false stays unreviewed", moveGateBankDebit, move, cashflowOverridePatch{MoveType: moveGateTyped(config.MoveInvestment), Reviewed: cashflowPatch[bool]{Set: true, Value: false}}, false},
		{"clearing a card purchase type does not mark", moveGateCardPurchase, move, cashflowOverridePatch{MoveType: moveGateNullType()}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, _, err := cashflowResolveOverride(tc.cur, tc.patch, moveGateCtx(tc.row))
			if err != nil {
				t.Fatalf("err %v, want nil", err)
			}
			marked := got.Reviewed != nil && *got.Reviewed
			if marked != tc.wantReviewed {
				t.Fatalf("reviewed = %v, want %v", marked, tc.wantReviewed)
			}
		})
	}
}
