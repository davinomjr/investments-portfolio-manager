package services

import (
	"fmt"
	"testing"
	"time"
)

// The fake rows for one current month. Cents are the owner's cash effect: a purchase is
// negative, a refund positive. The last two rows are dated after the cutoff used below, one
// by its own date and one by a move into the month.
func cashflowThroughFixture() cashflowData {
	return cashflowSoFarData("2026-12-21", "2026-08-01")
}

func cashflowThroughRows() []cashflowClassified {
	return []cashflowClassified{
		cashflowSoFarRow("2026-12-05", 0, bucketSpending, "", "Food", -3000),
		cashflowSoFarRow("2026-12-10", 0, bucketSpending, "", "Food", 500),
		cashflowSoFarRow("2026-12-02", 0, bucketSpending, "", "Groceries", -100),
		cashflowSoFarRow("2026-11-03", 1, bucketSpending, "", "Food", -200),
		cashflowSoFarRow("2026-12-25", 0, bucketSpending, "", "Food", -4000),
		cashflowSoFarRow("2026-11-25", 1, bucketSpending, "", "Food", -700),
		cashflowSoFarRow("2026-12-03", 0, bucketIncome, "", "Salary", 900000),
	}
}

// Displayed spending is the negated cash effect, so the rows listed for a category sum to the
// same figure as the This Month category total.
func TestCashflowThroughDaySumsToThisMonthTotal(t *testing.T) {
	data := cashflowThroughFixture()
	rows := cashflowThroughRows()
	soFar := data.thisMonthSoFar(rows)
	for day := 1; day <= 31; day++ {
		t.Run(fmt.Sprintf("day %d", day), func(t *testing.T) {
			items, _ := cashflowTransactionRows(data, rows, CashflowTransactionFilter{
				Month: soFar.Month, Category: "Food", Bucket: string(bucketSpending), ThroughDay: day, PageSize: cashflowTxMaxPageSize,
			})
			var displayed int64
			for _, it := range items {
				displayed += -it.Cents
			}
			if want := cashflowThroughSum(rows, "Food", day); displayed != want {
				t.Fatalf("day %d: rows sum to %d, want %d", day, displayed, want)
			}
		})
	}
}

// The current-day list must match the This Month total exactly, with the later rows left out.
func TestCashflowThroughDayAtTodayMatchesSoFar(t *testing.T) {
	data := cashflowThroughFixture()
	rows := cashflowThroughRows()
	soFar := data.thisMonthSoFar(rows)
	items, total := cashflowTransactionRows(data, rows, CashflowTransactionFilter{
		Month: soFar.Month, Category: "Food", Bucket: string(bucketSpending), ThroughDay: soFar.Day, PageSize: cashflowTxMaxPageSize,
	})
	var displayed int64
	for _, it := range items {
		displayed += -it.Cents
	}
	if displayed != soFar.Categories["Food"].Current {
		t.Fatalf("rows sum to %d, want This Month current %d", displayed, soFar.Categories["Food"].Current)
	}
	if total != 3 {
		t.Fatalf("total = %d, want 3: the purchase, the refund and the early move-in; the later purchase and later move-in are out", total)
	}
}

// A zero cutoff keeps the whole month, so the unfiltered list is larger than the cut one.
func TestCashflowThroughDayZeroIsNoCutoff(t *testing.T) {
	data := cashflowThroughFixture()
	rows := cashflowThroughRows()
	_, all := cashflowTransactionRows(data, rows, CashflowTransactionFilter{Month: "2026-12", Category: "Food", PageSize: cashflowTxMaxPageSize})
	_, cut := cashflowTransactionRows(data, rows, CashflowTransactionFilter{Month: "2026-12", Category: "Food", ThroughDay: 21, PageSize: cashflowTxMaxPageSize})
	if all != 5 || cut != 3 {
		t.Fatalf("all = %d, cut = %d; want 5 and 3", all, cut)
	}
}

// cashflowThroughSum is the independent expectation: the category's spending for rows whose
// effective day is on or before day, computed without the filter under test.
func cashflowThroughSum(rows []cashflowClassified, category string, day int) int64 {
	var sum int64
	for _, r := range rows {
		res := r.Result
		if res.Bucket != bucketSpending || res.Category != category || res.EffectiveMonth != "2026-12" {
			continue
		}
		if dayOf(res.EffectiveDate) <= day {
			sum -= res.Cents
		}
	}
	return sum
}

func dayOf(date string) int {
	d, err := time.Parse(cashflowDayLayout, date)
	if err != nil {
		return 0
	}
	return d.Day()
}
