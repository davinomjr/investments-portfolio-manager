package services

import (
	"testing"

	"investments-portfolio-manager/backend/internal/models"
)

// provDoubleOverride is a manual override with a kind and, for a move, an optional type.
func provDoubleOverride(kind, moveType string) *cashflowOverride {
	k := kind
	return &cashflowOverride{Kind: &k, MoveType: moveType}
}

// provDoubleSide is a bank row of the owner's account that the active provider account turns into an own transfer.
func provDoubleSide(typ, sourceClass string, amount float64, override *cashflowOverride) cashflowInput {
	row := provWarnRow("2026-12-21", "fake provider side", typ, defaultCurrency, amount)
	row.SourceClass = sourceClass
	return cashflowInput{Row: row, AccountType: accountTypeBank, AccountCurrency: defaultCurrency, Override: override, Today: provWarnToday, ProviderActive: true}
}

func TestCashflowProviderDoubleCountRow(t *testing.T) {
	cases := []struct {
		name string
		in   cashflowInput
		want bool
	}{
		{name: "income kind on a provider credit counts twice", in: provDoubleSide(txTypeCredit, sourceRSU, 100, provDoubleOverride(kindIncome, "")), want: true},
		{name: "spending kind on a provider credit counts twice", in: provDoubleSide(txTypeCredit, sourceRSU, 100, provDoubleOverride(kindSpending, "")), want: true},
		{name: "investment move on a provider credit counts twice", in: provDoubleSide(txTypeCredit, sourceRSU, 100, provDoubleOverride(kindMove, "investment")), want: true},
		{name: "income kind on a provider-out debit counts twice", in: provDoubleSide(txTypeDebit, sourceProviderOut, -100, provDoubleOverride(kindIncome, "")), want: true},
		{name: "investment move on a provider-out debit counts twice", in: provDoubleSide(txTypeDebit, sourceProviderOut, -100, provDoubleOverride(kindMove, "investment")), want: true},
		{name: "own transfer move is the allowed kind", in: provDoubleSide(txTypeCredit, sourceRSU, 100, provDoubleOverride(kindMove, subOwnTransfer)), want: false},
		{name: "untyped move is the allowed kind", in: provDoubleSide(txTypeDebit, sourceProviderOut, -100, provDoubleOverride(kindMove, "")), want: false},
		{name: "category-only edit is not counted", in: provDoubleSide(txTypeCredit, sourceRSU, 100, &cashflowOverride{Category: "fake category"}), want: false},
		{name: "no override is not counted", in: provDoubleSide(txTypeCredit, sourceRSU, 100, nil), want: false},
		{name: "a bank row that is not a provider side row is not counted", in: provDoubleSide(txTypeDebit, "", -100, provDoubleOverride(kindSpending, "")), want: false},
		{name: "an inactive provider account is not counted", in: func() cashflowInput {
			in := provDoubleSide(txTypeCredit, sourceRSU, 100, provDoubleOverride(kindIncome, ""))
			in.ProviderActive = false
			return in
		}(), want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := providerDoubleCountRow(tc.in); got != tc.want {
				t.Fatalf("double count = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCashflowProviderDoubleCountWarningMatchesFilter(t *testing.T) {
	rows := []cashflowClassified{
		{Input: provDoubleSide(txTypeCredit, sourceRSU, 100, provDoubleOverride(kindIncome, ""))},
		{Input: provDoubleSide(txTypeDebit, sourceProviderOut, -50, provDoubleOverride(kindMove, "investment"))},
		{Input: provDoubleSide(txTypeCredit, sourceRSU, 70, provDoubleOverride(kindMove, subOwnTransfer))},
		{Input: provDoubleSide(txTypeCredit, sourceRSU, 30, &cashflowOverride{Category: "fake category"})},
	}
	d, _ := provWarnData()
	warnings := cashflowProviderWarnings(d, rows)
	var count int
	for _, w := range warnings {
		if w.Code == models.CashflowWarningProviderDoubleCount {
			if w.Count == nil {
				t.Fatal("double count warning has no count")
			}
			count = *w.Count
		}
	}
	if count != 2 {
		t.Fatalf("warning count = %d, want 2", count)
	}
	_, total := cashflowTransactionRows(d, rows, CashflowTransactionFilter{DoubleCount: true, Page: 1, PageSize: 100})
	if total != count {
		t.Fatalf("filter total = %d, warning count = %d", total, count)
	}
}
