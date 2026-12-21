package services

// cashflowMonthSummary is one effective month of realized cash flow. Spending is a
// positive magnitude, so refunds reduce it; investment and liquidity moves are split
// by direction. LeftInAccountsCents is what the split leaves over, and it may be negative.
type cashflowMonthSummary struct {
	Month                                                 string
	IncomeCents                                           int64
	IncomeByCategory                                      map[string]int64
	SpendingCents                                         int64
	SpendingByCategory                                    map[string]int64
	InvestmentIncomeCents                                 int64
	SurplusCents                                          int64
	SavingsRate                                           *float64
	InvestedAppliedCents, InvestedRedeemedCents           int64
	InvestedNetCents                                      int64
	IntoLiquidityAppliedCents, IntoLiquidityRedeemedCents int64
	IntoLiquidityNetCents, LeftInAccountsCents            int64
}

// cashflowMonthSummaries groups the realized rows by effective month. A month with only
// committed rows still gets an entry, with every amount at zero.
func cashflowMonthSummaries(rows []cashflowClassified) map[string]cashflowMonthSummary {
	out := map[string]cashflowMonthSummary{}
	for _, r := range rows {
		month := r.Result.EffectiveMonth
		// An unparseable date has no month. Bucket totals keep such rows under the empty
		// month on purpose; conservation is what covers them there.
		if month == "" {
			continue
		}
		s, ok := out[month]
		if !ok {
			s = newCashflowMonthSummary(month)
		}
		cashflowAddToSummary(&s, r.Result)
		out[month] = s
	}
	for month, s := range out {
		cashflowFinishSummary(&s)
		out[month] = s
	}
	return out
}

func newCashflowMonthSummary(month string) cashflowMonthSummary {
	return cashflowMonthSummary{
		Month:              month,
		IncomeByCategory:   map[string]int64{},
		SpendingByCategory: map[string]int64{},
	}
}

// cashflowAddToSummary accumulates one row. Committed rows are skipped, and so are
// buckets that have no line item here, such as sweeps and transfers.
func cashflowAddToSummary(s *cashflowMonthSummary, res cashflowResult) {
	switch res.Bucket {
	case bucketIncome:
		s.IncomeCents += res.Cents
		s.IncomeByCategory[res.Category] += res.Cents
	case bucketSpending:
		s.SpendingCents -= res.Cents
		s.SpendingByCategory[res.Category] -= res.Cents
	case bucketInvestmentIncome:
		s.InvestmentIncomeCents += res.Cents
	case bucketMove:
		switch res.Sub {
		case subInvestmentIn:
			s.InvestedAppliedCents -= res.Cents
		case subInvestmentOut:
			s.InvestedRedeemedCents += res.Cents
		case subLiquidityIn:
			s.IntoLiquidityAppliedCents -= res.Cents
		case subLiquidityOut:
			s.IntoLiquidityRedeemedCents += res.Cents
		}
	}
}

// cashflowFinishSummary derives the totals that depend on the accumulated lines.
// The savings rate is nil without positive income, because a ratio then means nothing.
func cashflowFinishSummary(s *cashflowMonthSummary) {
	s.SurplusCents = s.IncomeCents - s.SpendingCents
	s.InvestedNetCents = s.InvestedAppliedCents - s.InvestedRedeemedCents
	s.IntoLiquidityNetCents = s.IntoLiquidityAppliedCents - s.IntoLiquidityRedeemedCents
	s.LeftInAccountsCents = s.SurplusCents - s.InvestedNetCents - s.IntoLiquidityNetCents
	s.SavingsRate = nil
	if s.IncomeCents > 0 {
		rate := float64(s.SurplusCents) / float64(s.IncomeCents)
		s.SavingsRate = &rate
	}
}
