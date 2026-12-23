package services

import (
	"slices"

	"investments-portfolio-manager/backend/internal/config"
)

// cashflowMoveTypesFor lists the move types a row takes, in display order. A bank row takes all
// three; a card credit takes only card payment.
func cashflowMoveTypesFor(accountType, rowType string) []config.RuleMoveType {
	switch {
	case accountType == accountTypeBank:
		return []config.RuleMoveType{config.MoveCardPayment, config.MoveOwnTransfer, config.MoveInvestment}
	case accountType == accountTypeCredit && rowType == txTypeCredit:
		return []config.RuleMoveType{config.MoveCardPayment}
	}
	return []config.RuleMoveType{}
}

// cashflowMoveTypeNames is cashflowMoveTypesFor as the strings the response carries.
func cashflowMoveTypeNames(accountType, rowType string) []string {
	types := cashflowMoveTypesFor(accountType, rowType)
	names := make([]string, 0, len(types))
	for _, t := range types {
		names = append(names, string(t))
	}
	return names
}

// cashflowCardPurchase reports a card debit, the one move row that may stay untyped.
func cashflowCardPurchase(accountType, rowType string) bool {
	return accountType == accountTypeCredit && rowType == txTypeDebit
}

// cashflowCheckMoveType validates the move type a patch leaves on a row. A patch that sets the
// kind or the type must leave a move that has a type, unless the row is a card purchase. A patch
// that touches neither is not held to a type, so an untyped move still takes a review or a month.
func cashflowCheckMoveType(p cashflowOverridePatch, resultKind *string, resultType config.RuleMoveType, ctx cashflowOverrideContext) error {
	isMove := resultKind != nil && *resultKind == kindMove
	if p.MoveType.Set && !p.MoveType.Null {
		if !isMove || !slices.Contains(ctx.MoveTypes, p.MoveType.Value) {
			return errOverrideBody
		}
	}
	if !(p.Kind.Set || p.MoveType.Set) || !isMove {
		return nil
	}
	if resultType == "" {
		if ctx.CardPurchase {
			return nil
		}
		return errOverrideBody
	}
	if !slices.Contains(ctx.MoveTypes, resultType) {
		return errOverrideBody
	}
	return nil
}
