package services

import (
	"cmp"
	"math"
	"slices"
)

const (
	cashflowAverageMonths = 6
	cashflowTopIncreases  = 3
	// Percentages are compared as integers: value*100 against average*125 or average*90.
	cashflowPctScale     = 100
	cashflowBadAbovePct  = 125
	cashflowGoodBelowPct = 90
)

type cashflowAverages struct {
	MonthsUsed    int
	Months        []string
	SpendingCents *int64
	CategoryCents map[string]int64
}

// spendingAverages averages spending over the last full months, up to cashflowAverageMonths.
// A full month with no summary counts as zero spending.
func (d cashflowData) spendingAverages(summaries map[string]cashflowMonthSummary) cashflowAverages {
	full := d.fullMonths()
	n := min(len(full), cashflowAverageMonths)
	months := full[len(full)-n:]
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
	// Pct is the difference in percent of the average's size. Nil when IsNew.
	Pct *float64
}

// cashflowCategoryDelta compares a month's value with its average. A zero average has no
// percentage, so the category is reported as new and never flagged.
func cashflowCategoryDelta(valueCents, avgCents int64) cashflowDelta {
	if avgCents == 0 {
		return cashflowDelta{Flag: cashflowFlagNone, IsNew: true}
	}
	out := cashflowDelta{Flag: cashflowFlagNone}
	switch {
	case valueCents*cashflowPctScale > avgCents*cashflowBadAbovePct:
		out.Flag = cashflowFlagBad
	case valueCents*cashflowPctScale < avgCents*cashflowGoodBelowPct:
		out.Flag = cashflowFlagGood
	}
	pct := float64(valueCents-avgCents) * cashflowPctScale / math.Abs(float64(avgCents))
	out.Pct = &pct
	return out
}

type cashflowIncrease struct {
	Category string
	Cents    int64
}

// cashflowBiggestIncreases returns the top categories by how far the last full month
// rose above their average. Ties go to the category name so the order is stable.
func cashflowBiggestIncreases(last map[string]int64, avg map[string]int64) []cashflowIncrease {
	var out []cashflowIncrease
	for c, v := range last {
		if inc := v - avg[c]; inc > 0 {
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
