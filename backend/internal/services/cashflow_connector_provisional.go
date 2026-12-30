package services

import (
	"slices"
	"time"

	"investments-portfolio-manager/backend/internal/models"
)

// cashflowRateProvisional is true for a row whose reais amount may still change.
func cashflowRateProvisional(r cashflowClassified) bool {
	c := r.Input.Row.Conversion
	return !r.Result.NoAmount && c != nil && c.HasRate && c.Provisional
}

// connectorProvisional says which results return or total an amount from a provisional row. Each
// follows the months, days and buckets behind that tool's figures, so change them together.
// Card bill totals and the liquidity balance are stored values, so no row feeds them.
func (d cashflowData) connectorProvisional(rows []cashflowClassified, review *models.ReviewAverage) (overview, spending, commitments bool) {
	current := cashflowMonthOf(d.Today)
	if current == "" {
		return false, false, false
	}
	// A day that does not parse has already given an empty current month above.
	today, _ := time.Parse(cashflowDayLayout, d.Today)
	windowStart := cashflowAddMonths(current, -(cashflowSummaryWindowMonths - 1))
	average := d.averageWindow()
	// The usual values can reach full months older than the 12 listed ones.
	full := d.fullMonths()
	usual := full[len(full)-min(len(full), cashflowSoFarMonths):]
	var reviewed []string
	if review != nil {
		reviewed = review.MonthsAveraged
	}
	for _, r := range rows {
		if !cashflowRateProvisional(r) {
			continue
		}
		month := r.Result.EffectiveMonth
		if r.Result.Bucket == bucketCommitted {
			commitments = commitments || month != ""
			continue
		}
		feeds := cashflowFeedsFigure(r.Result)
		averaged := r.Result.Bucket == bucketSpending &&
			(slices.Contains(average, month) || slices.Contains(reviewed, month))
		through := cashflowEffectiveThrough(r, today.Day())
		overview = overview || averaged ||
			(feeds && month >= windowStart && month <= current) ||
			(feeds && through && slices.Contains(usual, month))
		spending = spending || averaged || (r.Result.Bucket == bucketSpending && month == current && through)
	}
	return overview, spending, commitments
}

// cashflowFeedsFigure is false for what these tools send no amount of: investment income, rows not
// counted yet and moves between own accounts.
func cashflowFeedsFigure(res cashflowResult) bool {
	switch res.Bucket {
	case bucketIncome, bucketSpending:
		return true
	case bucketMove:
		return res.Sub == subInvestmentIn || res.Sub == subInvestmentOut ||
			res.Sub == subLiquidityIn || res.Sub == subLiquidityOut
	}
	return false
}
