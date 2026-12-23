package services

import (
	"slices"

	"investments-portfolio-manager/backend/internal/config"
)

// errOverrideMoveType is the fixed 400 for a move type the row cannot take or a kind it does not fit.
const errOverrideMoveType cashflowOverrideError = "invalid override"

// cashflowMoveTypesFor lists the move types a row takes, in display order. A bank row takes all
// three; a card credit takes only card payment.
func cashflowMoveTypesFor(accountType, rowType string) []string {
	switch {
	case accountType == accountTypeBank:
		return []string{string(config.MoveCardPayment), string(config.MoveOwnTransfer), string(config.MoveInvestment)}
	case accountType == accountTypeCredit && rowType == txTypeCredit:
		return []string{string(config.MoveCardPayment)}
	}
	return []string{}
}

// cashflowCardPurchase reports a card debit, the one move row that may stay untyped.
func cashflowCardPurchase(accountType, rowType string) bool {
	return accountType == accountTypeCredit && rowType == txTypeDebit
}

// cashflowCheckMoveType validates the move type a patch leaves on a row. A patch that sets the
// kind or the type must leave a move that has a type, unless the row is a card purchase. A patch
// that touches neither is not held to a type, so an untyped move still takes a review or a month.
func cashflowCheckMoveType(p cashflowOverridePatch, resultKind *string, resultType string, ctx cashflowOverrideContext) error {
	isMove := resultKind != nil && *resultKind == kindMove
	if p.MoveType.Set && !p.MoveType.Null {
		if !isMove || !slices.Contains(ctx.MoveTypes, p.MoveType.Value) {
			return errOverrideMoveType
		}
	}
	if p.MoveType.Set && p.MoveType.Null && isMove && !ctx.CardPurchase {
		return errOverrideMoveType
	}
	if !(p.Kind.Set || p.MoveType.Set) || !isMove {
		return nil
	}
	if resultType == "" {
		if ctx.CardPurchase {
			return nil
		}
		return errOverrideMoveType
	}
	if !slices.Contains(ctx.MoveTypes, resultType) {
		return errOverrideMoveType
	}
	return nil
}
