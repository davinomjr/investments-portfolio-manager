package services

import (
	"reflect"
	"testing"
	"time"
)

// Whenever a provisional row changes a figure, the flag of the tool that sends it is set.
func FuzzConnectorProvisionalCoversFigures(f *testing.F) {
	for _, offset := range []int{-9, 0, 7, 20, 75, 200, 330, 420, 500, 700} {
		for bucket := range 6 {
			f.Add(offset, uint8(bucket), uint8(bucket), int64(-1234), true)
			f.Add(offset, uint8(bucket), uint8(bucket), int64(-1234), false)
		}
	}
	f.Fuzz(func(t *testing.T, daysAgo int, bucket, sub uint8, cents int64, oldGap bool) {
		today := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
		date := today.AddDate(0, 0, -(daysAgo % 800)).Format(cashflowDayLayout)
		buckets := []cashflowBucket{bucketIncome, bucketSpending, bucketMove, bucketInvestmentIncome, bucketNotCounted, bucketCommitted}
		subs := []string{subInvestmentIn, subInvestmentOut, subLiquidityIn, subLiquidityOut, subOwnTransfer, subCardPayment}
		d := cashflowData{Today: today.Format(cashflowDayLayout), Accounts: []cashflowAccount{{FirstDate: "2025-01-01", HistoryFirstCompleteAt: cfSumFirstDone}}}
		// An unfinished account leaves only the months before it full.
		if oldGap {
			d.Accounts = append(d.Accounts, cashflowAccount{FirstDate: "2025-09-01"})
		}
		rows := []cashflowClassified{{
			Input: cashflowInput{Row: cashflowRow{Date: date, Conversion: &cashflowConversion{HasRate: true, Provisional: true}}},
			Result: cashflowResult{Bucket: buckets[int(bucket)%len(buckets)], Sub: subs[int(sub)%len(subs)], Category: "Fake",
				Cents: cents % 1_000_000, EffectiveDate: date, EffectiveMonth: date[:7]},
		}}
		figures := func(rows []cashflowClassified) (overview, spending, commitments []any) {
			s := assembleCashflowSummary(d, rows)
			review := d.reviewAverage(cashflowMonthSummaries(rows))
			for _, m := range s.Months {
				overview = append(overview, m.IncomeCents, m.SpendingCents, m.InvestedNetCents, m.IntoLiquidityNetCents)
			}
			now := s.ThisMonth
			for _, c := range []*int64{&now.Income.CurrentCents, now.Income.UsualCents, &now.Spending.CurrentCents, now.Spending.UsualCents,
				&now.InvestedNet.CurrentCents, now.InvestedNet.UsualCents, s.Outputs.AverageMonthlySpendingCents} {
				overview = append(overview, orZero(c))
			}
			// A category listed with zero is the same figure as one not listed.
			sums := map[string]int64{}
			for _, c := range s.Categories.Categories {
				sums["average "+c.Category] += c.AverageCents
				for _, m := range c.Months {
					sums[m.Month+c.Category] += m.Cents
				}
			}
			for _, c := range now.Categories {
				sums["now "+c.Category] += c.CurrentCents
			}
			if review != nil {
				overview = append(overview, orZero(review.TotalCents))
				for name, v := range review.CategoriesCents {
					sums["review "+name] += v
				}
			}
			for name, v := range sums {
				if v == 0 {
					delete(sums, name)
				}
			}
			var committed int64
			if s.Committed.DueNow != nil {
				committed = s.Committed.DueNow.Cents
			}
			for _, m := range s.Committed.Months {
				committed += m.Cents
			}
			return overview, []any{sums}, []any{committed}
		}
		o, s, c := d.connectorProvisional(rows, d.reviewAverage(cashflowMonthSummaries(rows)))
		withO, withS, withC := figures(rows)
		noO, noS, noC := figures(nil)
		for _, tool := range []struct {
			name          string
			with, without []any
			flag          bool
		}{{"overview", withO, noO, o}, {"spending", withS, noS, s}, {"commitments", withC, noC, c}} {
			if !tool.flag && !reflect.DeepEqual(tool.with, tool.without) {
				t.Errorf("%s: a %s row on %s changes a figure and is not flagged", tool.name, rows[0].Result.Bucket, date)
			}
		}
	})
}

func orZero(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}
