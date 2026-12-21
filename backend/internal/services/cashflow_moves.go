package services

import "investments-portfolio-manager/backend/internal/models"

// Line keys are API values; their order is the order of the response.
const (
	cashflowMoveCardPayments    = "card_payments"
	cashflowMoveOwnTransfers    = "own_transfers"
	cashflowMoveIntoLiquidity   = "into_liquidity"
	cashflowMoveOutOfLiquidity  = "out_of_liquidity"
	cashflowMoveIntoInvestments = "into_investments"
	cashflowMoveInvestmentTaxes = "investment_taxes"
	cashflowMoveAutoSweeps      = "automatic_sweeps"
	cashflowMoveOtherManual     = "other_manual"
)

var cashflowMoveLineOrder = []string{
	cashflowMoveCardPayments,
	cashflowMoveOwnTransfers,
	cashflowMoveIntoLiquidity,
	cashflowMoveOutOfLiquidity,
	cashflowMoveIntoInvestments,
	cashflowMoveInvestmentTaxes,
	cashflowMoveAutoSweeps,
	cashflowMoveOtherManual,
}

// movesSection totals the money that only moved over the same full months the averages use.
// Card payments are counted on the bank side only, because the card credit is the same money.
// Sweeps and manual moves are gross, so a transfer in either direction adds its size.
func (d cashflowData) movesSection(rows []cashflowClassified) models.CashflowMoves {
	full := d.fullMonths()
	months := full[len(full)-min(len(full), cashflowAverageMonths):]
	index := make(map[string]int, len(months))
	for i, m := range months {
		index[m] = i
	}
	totals := make(map[string][]int64, len(cashflowMoveLineOrder))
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

// cashflowMoveAmount maps a move row to its line and the positive or signed amount it adds.
// A row whose sub has no line returns ok false.
func cashflowMoveAmount(r cashflowClassified) (string, int64, bool) {
	c := r.Result.Cents
	switch r.Result.Sub {
	case subCardPayment:
		if r.Input.AccountType == accountTypeBank {
			return cashflowMoveCardPayments, -c, true
		}
	case subOwnTransfer:
		if c < 0 {
			return cashflowMoveOwnTransfers, -c, true
		}
	case subLiquidityIn:
		return cashflowMoveIntoLiquidity, cashflowAbsCents(c), true
	case subLiquidityOut:
		return cashflowMoveOutOfLiquidity, cashflowAbsCents(c), true
	case subInvestmentIn:
		return cashflowMoveIntoInvestments, cashflowAbsCents(c), true
	case subInvestmentTax:
		return cashflowMoveInvestmentTaxes, -c, true
	case subAutomaticSweep:
		return cashflowMoveAutoSweeps, cashflowAbsCents(c), true
	case subOtherManual:
		return cashflowMoveOtherManual, cashflowAbsCents(c), true
	}
	return "", 0, false
}

func cashflowAbsCents(c int64) int64 {
	if c < 0 {
		return -c
	}
	return c
}
