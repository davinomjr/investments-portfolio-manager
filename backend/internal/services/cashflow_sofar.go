package services

import "time"

const (
	cashflowSoFarMonths = 3
	// A headline change inside this percent of |usual| is neutral, so small drift does not colour a card. It is a fixed product default (no settings screen), not derived from data.
	cashflowCardNeutralPct = 3
)

type cashflowSoFarMetric struct {
	Current int64
	// Usual is nil when there is no reference month to average.
	Usual *int64
	Delta cashflowDelta
}

type cashflowSoFar struct {
	Day         int
	Month       string
	MonthsUsed  int
	Income      cashflowSoFarMetric
	Spending    cashflowSoFarMetric
	Surplus     cashflowSoFarMetric
	InvestedNet cashflowSoFarMetric
	// Applied and redeemed are the real-investment totals through the same day cut as the net.
	InvestedAppliedCents, InvestedRedeemedCents int64
	// Income by source through the same day cut as Income.Current.
	SalaryCents, RSUCents, OtherIncomeCents int64
	Categories                              map[string]cashflowSoFarMetric
}

// thisMonthSoFar compares the current month up to today with its usual value: the mean of
// the last full months, each cut at the same day of the month.
func (d cashflowData) thisMonthSoFar(rows []cashflowClassified) cashflowSoFar {
	today, err := time.Parse(cashflowDayLayout, d.Today)
	if err != nil {
		return cashflowSoFar{Categories: map[string]cashflowSoFarMetric{}}
	}
	day := today.Day()
	month := cashflowMonthOf(d.Today)
	cur := cashflowMonthSummaries(cashflowRowsThrough(rows, month, day))[month]

	refs := d.fullMonths()
	refs = refs[len(refs)-min(len(refs), cashflowSoFarMonths):]
	n := int64(len(refs))

	var sumIncome, sumSpending, sumSurplus, sumInvested int64
	sumCats := map[string]int64{}
	for _, m := range refs {
		s := cashflowMonthSummaries(cashflowRowsThrough(rows, m, day))[m]
		sumIncome += s.IncomeCents
		sumSpending += s.SpendingCents
		sumSurplus += s.SurplusCents
		sumInvested += s.InvestedNetCents
		for c, v := range s.SpendingByCategory {
			sumCats[c] += v
		}
	}

	out := cashflowSoFar{
		Day:         day,
		Month:       month,
		MonthsUsed:  int(n),
		Income:      cashflowSoFarHeadline(cur.IncomeCents, sumIncome, n, true),
		Spending:    cashflowSoFarHeadline(cur.SpendingCents, sumSpending, n, false),
		Surplus:     cashflowSoFarHeadline(cur.SurplusCents, sumSurplus, n, true),
		InvestedNet: cashflowSoFarHeadline(cur.InvestedNetCents, sumInvested, n, true),
		// Both are the current month's own totals, so they match cur.InvestedNetCents.
		InvestedAppliedCents:  cur.InvestedAppliedCents,
		InvestedRedeemedCents: cur.InvestedRedeemedCents,
		SalaryCents:           cashflowSourceIncome(cur.IncomeByCategory, sourceSalary),
		RSUCents:              cashflowSourceIncome(cur.IncomeByCategory, sourceRSU),
		OtherIncomeCents:      cashflowSourceIncome(cur.IncomeByCategory, sourceOtherIncome),
		Categories:            map[string]cashflowSoFarMetric{},
	}
	cats := map[string]struct{}{}
	for c := range cur.SpendingByCategory {
		cats[c] = struct{}{}
	}
	for c := range sumCats {
		cats[c] = struct{}{}
	}
	for c := range cats {
		current := cur.SpendingByCategory[c]
		usual := cashflowRoundDiv(sumCats[c], n)
		// A category cancelled out by refunds has nothing to show on either side.
		if current == 0 && usual == 0 {
			continue
		}
		m := cashflowSoFarMetric{Current: current, Delta: cashflowCategoryDelta(current, usual)}
		if n > 0 {
			m.Usual = &usual
		}
		out.Categories[c] = m
	}
	return out
}

// cashflowSoFarHeadline builds one headline metric. The usual value is the rounded mean
// over n months, and it is nil when n is zero.
func cashflowSoFarHeadline(current, sum, n int64, higherIsGood bool) cashflowSoFarMetric {
	usual := cashflowRoundDiv(sum, n)
	m := cashflowSoFarMetric{Current: current, Delta: cashflowCardDelta(current, usual, higherIsGood)}
	if n > 0 {
		m.Usual = &usual
	}
	return m
}

// cashflowCardDelta compares a headline total with its usual value. A zero usual has no
// percentage, so it is reported as new and never coloured.
func cashflowCardDelta(value, usual int64, higherIsGood bool) cashflowDelta {
	if usual == 0 {
		return cashflowDelta{Flag: cashflowFlagNone, IsNew: true}
	}
	size := cashflowSoFarAbs(usual)
	diff := value - usual
	pct := float64(diff) * cashflowPctScale / float64(size)
	out := cashflowDelta{Flag: cashflowFlagNone, Pct: &pct}
	if cashflowSoFarAbs(diff)*cashflowPctScale <= size*cashflowCardNeutralPct {
		return out
	}
	if (diff > 0) == higherIsGood {
		out.Flag = cashflowFlagGood
	} else {
		out.Flag = cashflowFlagBad
	}
	return out
}

// cashflowRowsThrough keeps the rows effective in month on or before day. The day is the
// row's effective date, so a moved row is judged by its clamped day.
func cashflowRowsThrough(rows []cashflowClassified, month string, day int) []cashflowClassified {
	var out []cashflowClassified
	for _, r := range rows {
		if r.Result.EffectiveMonth != month || !cashflowEffectiveThrough(r, day) {
			continue
		}
		out = append(out, r)
	}
	return out
}

// cashflowEffectiveThrough reports whether a row's effective date falls on or before day of
// its month. A row with an unparseable date is never counted, so it never reaches a total.
func cashflowEffectiveThrough(r cashflowClassified, day int) bool {
	date, err := time.Parse(cashflowDayLayout, r.Result.EffectiveDate)
	return err == nil && date.Day() <= day
}

func cashflowSoFarAbs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
