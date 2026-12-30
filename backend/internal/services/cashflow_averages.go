package services

import (
	"cmp"
	"slices"
)

const (
	cashflowAverageMonths = 6
	cashflowTopIncreases  = 3
	// Thresholds are percent of |avg|, compared as integers: (value-avg)*100 against 25*|avg|.
	cashflowPctScale     = 100
	cashflowBadAbovePct  = 25
	cashflowGoodBelowPct = 10
)

type cashflowAverages struct {
	MonthsUsed    int
	Months        []string
	SpendingCents *int64
	CategoryCents map[string]int64
}

// averageWindow is the last full months the averages and the moves section both use,
// at most cashflowAverageMonths of them, never the current month.
func (d cashflowData) averageWindow() []string {
	full := d.fullMonths()
	return full[len(full)-min(len(full), cashflowAverageMonths):]
}

// spendingAverages averages spending over the last full months, up to cashflowAverageMonths.
// A full month with no summary counts as zero spending.
func (d cashflowData) spendingAverages(summaries map[string]cashflowMonthSummary) cashflowAverages {
	return spendingAveragesOver(d.averageWindow(), summaries)
}

// spendingAveragesOver applies the page's averaging rules to any list of months.
func spendingAveragesOver(months []string, summaries map[string]cashflowMonthSummary) cashflowAverages {
	n := len(months)
	out := cashflowAverages{MonthsUsed: n, Months: months, CategoryCents: map[string]int64{}}
	if n == 0 {
		return out
	}
	var total int64
	sums := map[string]int64{}
	for _, m := range months {
		s := summaries[m]
		total += s.SpendingCents
		for c, v := range s.SpendingByCategory {
			sums[c] += v
		}
	}
	avg := cashflowRoundDiv(total, int64(n))
	out.SpendingCents = &avg
	for c, v := range sums {
		out.CategoryCents[c] = cashflowRoundDiv(v, int64(n))
	}
	return out
}

// cashflowRoundDiv divides by n, rounding half away from zero. Go's division truncates,
// so the remainder decides whether to step one centavo further from zero.
func cashflowRoundDiv(sum, n int64) int64 {
	if n <= 0 {
		return 0
	}
	q, r := sum/n, sum%n
	if r < 0 {
		r = -r
	}
	if r >= n-r {
		if sum < 0 {
			q--
		} else {
			q++
		}
	}
	return q
}

type cashflowFlag string

const (
	cashflowFlagNone cashflowFlag = "none"
	cashflowFlagBad  cashflowFlag = "bad"
	cashflowFlagGood cashflowFlag = "good"
)

type cashflowDelta struct {
	Flag  cashflowFlag
	IsNew bool
	// Pct is the difference in percent of |avg|. It is nil exactly when IsNew.
	Pct *float64
}

// cashflowCategoryDelta compares a month's value with its average. The thresholds scale
// with |avg| so negative averages (net refunds) flag the same way. A zero average has no
// percentage, so the category is reported as new and never flagged.
func cashflowCategoryDelta(valueCents, avgCents int64) cashflowDelta {
	if avgCents == 0 {
		return cashflowDelta{Flag: cashflowFlagNone, IsNew: true}
	}
	size := avgCents
	if size < 0 {
		size = -size
	}
	diff := valueCents - avgCents
	out := cashflowDelta{Flag: cashflowFlagNone}
	switch {
	case diff*cashflowPctScale > size*cashflowBadAbovePct:
		out.Flag = cashflowFlagBad
	case diff*cashflowPctScale < -size*cashflowGoodBelowPct:
		out.Flag = cashflowFlagGood
	}
	pct := float64(diff) * cashflowPctScale / float64(size)
	out.Pct = &pct
	return out
}

type cashflowIncrease struct {
	Category string
	Cents    int64
}

// cashflowBiggestIncreases returns the top categories by how far the last full month
// rose above their average. A category missing from one side counts as zero there.
// Ties go to the category name so the order is stable.
func cashflowBiggestIncreases(last map[string]int64, avg map[string]int64) []cashflowIncrease {
	cats := map[string]struct{}{}
	for c := range last {
		cats[c] = struct{}{}
	}
	for c := range avg {
		cats[c] = struct{}{}
	}
	var out []cashflowIncrease
	for c := range cats {
		if inc := last[c] - avg[c]; inc > 0 {
			out = append(out, cashflowIncrease{Category: c, Cents: inc})
		}
	}
	slices.SortFunc(out, func(a, b cashflowIncrease) int {
		if c := cmp.Compare(b.Cents, a.Cents); c != 0 {
			return c
		}
		return cmp.Compare(a.Category, b.Category)
	})
	if len(out) > cashflowTopIncreases {
		out = out[:cashflowTopIncreases]
	}
	return out
}
