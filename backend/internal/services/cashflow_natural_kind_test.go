package services

import "testing"

// Fake data only. The natural kind is the row's bucket with the owner's kind override and
// the committed hold-out removed, so every row view carries the same value.
func TestCashflowTransactionViewNaturalKind(t *testing.T) {
	const today = "2026-05-15"
	tests := []struct {
		name  string
		input cashflowInput
		want  string
	}{
		{
			name:  "mapped spending row",
			input: cashflowInput{Row: cashflowSrcRow("2026-05-10", "DEBIT", "POSTED", "", -10), AccountType: "BANK", Classes: cashflowSrcMapping("spending", "Groceries")},
			want:  kindSpending,
		},
		{
			name: "kind override does not change the natural kind",
			input: cashflowInput{
				Row:         cashflowSrcRow("2026-05-10", "DEBIT", "POSTED", "", -10),
				AccountType: "BANK",
				Classes:     cashflowSrcMapping("spending", "Groceries"),
				Override:    &cashflowOverride{Kind: cashflowSrcPtr(kindMove)},
			},
			want: kindSpending,
		},
		{
			name: "future pending row keeps its natural kind",
			input: cashflowInput{
				Row:         cashflowSrcRow("2026-05-16", "DEBIT", "PENDING", "", -10),
				AccountType: "BANK",
				Classes:     cashflowSrcMapping("spending", "Groceries"),
				Today:       today,
			},
			want: kindSpending,
		},
		{
			name:  "salary credit is income",
			input: cashflowInput{Row: cashflowSrcRow("2026-05-10", "CREDIT", "POSTED", "salary", 1000), AccountType: "BANK"},
			want:  kindIncome,
		},
		{
			name:  "card payment is a move",
			input: cashflowInput{Row: cashflowSrcRow("2026-05-10", "CREDIT", "POSTED", "", 300), AccountType: accountTypeCredit, Classes: cashflowSrcMapping(classCardPayment, "Card payment")},
			want:  kindMove,
		},
		{
			name:  "investment income class",
			input: cashflowInput{Row: cashflowSrcRow("2026-05-10", "CREDIT", "POSTED", "", 20), AccountType: "BANK", Classes: cashflowSrcMapping(classInvestmentIncome, "Yield")},
			want:  kindInvestmentIncome,
		},
		{
			name:  "exchange row is not counted yet",
			input: cashflowInput{Row: cashflowSrcRow("2026-05-10", "DEBIT", "POSTED", "", -10), AccountType: "BANK", Classes: cashflowSrcMapping(classExchange, "Exchange")},
			want:  "",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := tc.input
			view := cashflowTransactionView(cashflowClassified{Input: in, Result: classifyCashflow(in)}, cashflowAccount{})
			if view.NaturalKind != tc.want {
				t.Fatalf("natural_kind = %q, want %q", view.NaturalKind, tc.want)
			}
		})
	}
}
