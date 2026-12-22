package services

import "investments-portfolio-manager/backend/internal/models"

// cashflowMoveLineOrder is the order the response lists the lines in.
var cashflowMoveLineOrder = []models.CashflowMoveLineKey{
	models.CashflowMoveCardPayments,
	models.CashflowMoveOwnTransfers,
	models.CashflowMoveIntoLiquidity,
	models.CashflowMoveOutOfLiquidity,
	models.CashflowMoveIntoInvestments,
	models.CashflowMoveOutOfInvestments,
	models.CashflowMoveInvestmentTaxes,
	models.CashflowMoveAutoSweeps,
	models.CashflowMoveOtherManual,
}

// movesSection totals the money that only moved over the same full months the averages use.
// Card payments are counted on the bank side only, because the card credit is the same money.
// Sweeps and manual moves are gross, so a transfer in either direction adds its size.
func (d cashflowData) movesSection(rows []cashflowClassified) models.CashflowMoves {
	months := d.averageWindow()
	index := make(map[string]int, len(months))
	for i, m := range months {
		index[m] = i
	}
	totals := make(map[models.CashflowMoveLineKey][]int64, len(cashflowMoveLineOrder))
	for _, line := range cashflowMoveLineOrder {
		totals[line] = make([]int64, len(months))
	}
	for _, r := range rows {
		if r.Result.Bucket != bucketMove {
			continue
		}
		i, inWindow := index[r.Result.EffectiveMonth]
		if !inWindow {
			continue
		}
		if line, cents, ok := cashflowMoveAmount(r); ok {
			totals[line][i] += cents
		}
	}
	out := models.CashflowMoves{Months: append([]string{}, months...), Lines: make([]models.CashflowMoveLine, 0, len(cashflowMoveLineOrder))}
	for _, line := range cashflowMoveLineOrder {
		out.Lines = append(out.Lines, models.CashflowMoveLine{Line: line, Cents: totals[line]})
	}
	return out
}

// cashflowMoveAmount maps a move row to its line and the amount it adds to that line.
// A row whose sub has no line returns ok false.
func cashflowMoveAmount(r cashflowClassified) (models.CashflowMoveLineKey, int64, bool) {
	c := r.Result.Cents
	switch r.Result.Sub {
	case subCardPayment:
		if r.Input.AccountType == accountTypeBank {
			return models.CashflowMoveCardPayments, -c, true
		}
	case subOwnTransfer:
		if c < 0 {
			return models.CashflowMoveOwnTransfers, -c, true
		}
	case subLiquidityIn:
		return models.CashflowMoveIntoLiquidity, cashflowAbsCents(c), true
	case subLiquidityOut:
		return models.CashflowMoveOutOfLiquidity, cashflowAbsCents(c), true
	case subInvestmentIn:
		return models.CashflowMoveIntoInvestments, cashflowAbsCents(c), true
	case subInvestmentOut:
		return models.CashflowMoveOutOfInvestments, cashflowAbsCents(c), true
	case subInvestmentTax:
		return models.CashflowMoveInvestmentTaxes, -c, true
	case subAutomaticSweep:
		return models.CashflowMoveAutoSweeps, cashflowAbsCents(c), true
	case subOtherManual:
		return models.CashflowMoveOtherManual, cashflowAbsCents(c), true
	}
	return "", 0, false
}

func cashflowAbsCents(c int64) int64 {
	if c < 0 {
		return -c
	}
	return c
}
