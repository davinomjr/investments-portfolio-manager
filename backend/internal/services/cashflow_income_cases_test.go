package services

import (
	"fmt"
	"testing"
)

// Fake rows for November. The dollar RSU row is already converted: the summary only sees its
// centavos. The committed row is a pending purchase dated after today and moved back into
// November; a committed row never counts as income, moved or not.
func cashflowIncomeCaseRows() []cashflowClassified {
	return []cashflowClassified{
		cashflowSoFarRow("2026-11-18", 0, bucketIncome, "", cashflowSummaryRSU, 45000),
		cashflowSoFarRow("2026-12-28", -1, bucketCommitted, "", cashflowSummarySalary, 300000),
	}
}

// Hand-written: the converted row is the whole of November's income, and the committed row
// adds nothing to any group or to the figure.
func TestCashflowIncomeGroupsConvertedAndCommittedMoved(t *testing.T) {
	const month = "2026-11"
	data := cashflowSoFarData(cashflowSoFarToday, cashflowSoFarFirstAll)
	rows := cashflowIncomeCaseRows()

	s := cashflowMonthSummaries(rows)[month]
	tests := []struct {
		name      string
		got, want int64
	}{
		{"salary", cashflowSourceIncome(s.IncomeByCategory, sourceSalary), 0},
		{"rsu, converted dollar row", cashflowSourceIncome(s.IncomeByCategory, sourceRSU), 45000},
		{"other income", cashflowSourceIncome(s.IncomeByCategory, sourceOtherIncome), 0},
		{"figure", s.IncomeCents, 45000},
		{"list of the moved committed row", cashflowIncomeList(data, rows, month, cashflowSummarySalary, 0), 0},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s = %d, want %d", tt.name, tt.got, tt.want)
		}
	}
}

// For every day cut of November, the income list groups add up to the figure.
func TestCashflowIncomeGroupsConvertedAndCommittedMovedEveryDay(t *testing.T) {
	const month = "2026-11"
	data := cashflowSoFarData(cashflowSoFarToday, cashflowSoFarFirstAll)
	rows := cashflowIncomeCaseRows()
	for day := 1; day <= 31; day++ {
		t.Run(fmt.Sprintf("day %d", day), func(t *testing.T) {
			figure := cashflowMonthSummaries(cashflowRowsThrough(rows, month, day))[month].IncomeCents
			var groups int64
			for _, name := range cashflowIncomeGroupNames {
				groups += cashflowIncomeList(data, rows, month, name, day)
			}
			if groups != figure {
				t.Fatalf("groups sum to %d, want figure %d", groups, figure)
			}
		})
	}
}
