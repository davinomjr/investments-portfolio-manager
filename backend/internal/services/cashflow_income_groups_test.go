package services

import (
	"fmt"
	"testing"
)

// Fake income rows for November (a full month) and December (today is the 21st). Cents are the
// owner's cash effect. The December RSU row is posted on the 5th of January and moved back by
// one month. The December "Old category" row stands for an income edit whose category no longer
// exists: it belongs to no source group, so it lands in the other-categories group.
func cashflowIncomeGroupRows() []cashflowClassified {
	return []cashflowClassified{
		cashflowSoFarRow("2026-11-14", 0, bucketIncome, "", cashflowSummarySalary, 507000),
		cashflowSoFarRow("2026-11-02", 0, bucketIncome, "", cashflowSummaryRSU, 200000),
		cashflowSoFarRow("2026-11-20", 0, bucketIncome, "", cashflowSummaryOtherIncome, -2500),
		cashflowSoFarRow("2026-11-25", 0, bucketIncome, "", "Interest", 1000),
		cashflowSoFarRow("2026-12-03", 0, bucketIncome, "", cashflowSummarySalary, 900000),
		cashflowSoFarRow("2026-12-22", 0, bucketIncome, "", cashflowSummarySalary, 500000),
		cashflowSoFarRow("2026-12-10", 0, bucketIncome, "", cashflowSummaryRSU, 200000),
		cashflowSoFarRow("2027-01-05", -1, bucketIncome, "", cashflowSummaryRSU, 70000),
		cashflowSoFarRow("2026-12-15", 0, bucketIncome, "", cashflowSummaryOtherIncome, 10000),
		cashflowSoFarRow("2026-12-18", 0, bucketIncome, "", cashflowSummaryOtherIncome, -3000),
		cashflowSoFarRow("2026-12-12", 0, bucketIncome, "", "Interest", 4500),
		cashflowSoFarRow("2026-12-16", 0, bucketIncome, "", "Old category", 2000),
		cashflowSoFarRow("2026-12-08", 0, bucketSpending, "", "Groceries", -100),
	}
}

var cashflowIncomeGroupNames = []string{cashflowSummarySalary, cashflowSummaryRSU, cashflowSummaryOtherIncome}

// cashflowIncomeList sums the income rows of one category through a day cut, using the same
// filter the transaction list uses.
func cashflowIncomeList(d cashflowData, rows []cashflowClassified, month, category string, day int) int64 {
	items, _ := cashflowTransactionRows(d, rows, CashflowTransactionFilter{
		Month: month, Category: category, Bucket: string(bucketIncome), ThroughDay: day, PageSize: cashflowTxMaxPageSize,
	})
	var sum int64
	for _, it := range items {
		sum += it.Cents
	}
	return sum
}

// Hand-written expectations for This Month through day 21: the December source groups, the
// fourth group, and the figure they add up to.
func TestCashflowIncomeGroupTotalsThisMonth(t *testing.T) {
	data := cashflowSoFarData(cashflowSoFarToday, cashflowSoFarFirstAll)
	got := data.thisMonthSoFar(cashflowIncomeGroupRows())
	tests := []struct {
		name      string
		got, want int64
	}{
		{"salary through day 21", got.SalaryCents, 900000},
		{"rsu through day 21, includes the row moved back", got.RSUCents, 270000},
		{"other income, includes the negative row", got.OtherIncomeCents, 7000},
		{"figure", got.Income.Current, 1183500},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s = %d, want %d", tt.name, tt.got, tt.want)
		}
	}
}

// Hand-written expectations for a full month, read through the same summary the figure uses.
func TestCashflowIncomeGroupTotalsFullMonth(t *testing.T) {
	const month = "2026-11"
	s := cashflowMonthSummaries(cashflowIncomeGroupRows())[month]
	tests := []struct {
		name      string
		got, want int64
	}{
		{"salary", cashflowSourceIncome(s.IncomeByCategory, sourceSalary), 507000},
		{"rsu", cashflowSourceIncome(s.IncomeByCategory, sourceRSU), 200000},
		{"other income, negative row", cashflowSourceIncome(s.IncomeByCategory, sourceOtherIncome), -2500},
		{"figure", s.IncomeCents, 705500},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s = %d, want %d", tt.name, tt.got, tt.want)
		}
	}
}

// For November and December and every day cut, the group rows sum to the group totals, the
// fourth group is the rest of the figure, and the figure is the summary's own income.
func TestCashflowIncomeGroupsMatchRowList(t *testing.T) {
	data := cashflowSoFarData(cashflowSoFarToday, cashflowSoFarFirstAll)
	rows := cashflowIncomeGroupRows()
	for _, month := range []string{"2026-11", "2026-12"} {
		for day := 1; day <= 31; day++ {
			t.Run(fmt.Sprintf("%s day %d", month, day), func(t *testing.T) {
				figure := cashflowMonthSummaries(cashflowRowsThrough(rows, month, day))[month].IncomeCents
				var groups int64
				for _, name := range cashflowIncomeGroupNames {
					groups += cashflowIncomeList(data, rows, month, name, day)
				}
				other := cashflowIncomeList(data, rows, month, "Interest", day) +
					cashflowIncomeList(data, rows, month, "Old category", day)
				if groups+other != figure {
					t.Fatalf("groups %d + other %d = %d, want figure %d", groups, other, groups+other, figure)
				}
			})
		}
	}

	soFar := data.thisMonthSoFar(rows)
	list := map[string]int64{}
	for _, name := range cashflowIncomeGroupNames {
		list[name] = cashflowIncomeList(data, rows, soFar.Month, name, soFar.Day)
	}
	if list[cashflowSummarySalary] != soFar.SalaryCents || list[cashflowSummaryRSU] != soFar.RSUCents ||
		list[cashflowSummaryOtherIncome] != soFar.OtherIncomeCents {
		t.Fatalf("list groups %+v do not match This Month groups %d, %d, %d",
			list, soFar.SalaryCents, soFar.RSUCents, soFar.OtherIncomeCents)
	}
}
