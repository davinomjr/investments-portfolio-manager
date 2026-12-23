package db

import (
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

// TestCashflowRuleEditableShapes pins which stored shapes the transaction form can express. The kinds map
// holds fake owner names, so no real category appears in a fixture.
func TestCashflowRuleEditableShapes(t *testing.T) {
	kinds := map[string]string{
		"FAKE SPENDING": cashflowKindSpending,
		"FAKE INCOME":   cashflowKindIncome,
	}
	tests := []struct {
		name string
		f    config.RuleFields
		want bool
	}{
		{name: "bank spending both directions", f: config.RuleFields{AccountType: config.RuleAccountBank, Category: "FAKE SPENDING"}, want: true},
		{name: "card spending money out", f: config.RuleFields{AccountType: config.RuleAccountCredit, Direction: config.RuleDirectionDebit, Category: "FAKE SPENDING"}, want: true},
		{name: "card spending money in", f: config.RuleFields{AccountType: config.RuleAccountCredit, Direction: config.RuleDirectionCredit, Category: "FAKE SPENDING"}, want: true},
		{name: "bank income money in", f: config.RuleFields{AccountType: config.RuleAccountBank, Direction: config.RuleDirectionCredit, Category: "FAKE INCOME"}, want: true},
		{name: "bank income any direction", f: config.RuleFields{AccountType: config.RuleAccountBank, Category: "FAKE INCOME"}, want: false},
		{name: "card income", f: config.RuleFields{AccountType: config.RuleAccountCredit, Direction: config.RuleDirectionCredit, Category: "FAKE INCOME"}, want: false},
		{name: "card payment on card money in", f: config.RuleFields{AccountType: config.RuleAccountCredit, Direction: config.RuleDirectionCredit, Class: "card_payment"}, want: true},
		{name: "card payment on card money out", f: config.RuleFields{AccountType: config.RuleAccountCredit, Direction: config.RuleDirectionDebit, Class: "card_payment"}, want: false},
		{name: "card payment on bank", f: config.RuleFields{AccountType: config.RuleAccountBank, Direction: config.RuleDirectionDebit, Class: "card_payment"}, want: true},
		{name: "own transfer on bank", f: config.RuleFields{AccountType: config.RuleAccountBank, Class: "same_person_transfer"}, want: true},
		{name: "own transfer on card", f: config.RuleFields{AccountType: config.RuleAccountCredit, Class: "same_person_transfer"}, want: false},
		{name: "investment on bank", f: config.RuleFields{AccountType: config.RuleAccountBank, Class: "investment_move", MoveType: config.MoveInvestment}, want: true},
		{name: "investment on card", f: config.RuleFields{AccountType: config.RuleAccountCredit, Class: "investment_move", MoveType: config.MoveInvestment}, want: false},
		{name: "investment income on bank", f: config.RuleFields{AccountType: config.RuleAccountBank, Class: "investment_income"}, want: true},
		{name: "investment income on card", f: config.RuleFields{AccountType: config.RuleAccountCredit, Class: "investment_income"}, want: false},
		{name: "own transfer move type on bank", f: config.RuleFields{AccountType: config.RuleAccountBank, Class: "same_person_transfer", MoveType: config.MoveOwnTransfer}, want: true},
		{name: "own transfer move type on card", f: config.RuleFields{AccountType: config.RuleAccountCredit, Class: "same_person_transfer", MoveType: config.MoveOwnTransfer}, want: false},
		{name: "card payment move type on bank money out", f: config.RuleFields{AccountType: config.RuleAccountBank, Direction: config.RuleDirectionDebit, Class: "card_payment", MoveType: config.MoveCardPayment}, want: true},
		{name: "card payment move type on card money in", f: config.RuleFields{AccountType: config.RuleAccountCredit, Direction: config.RuleDirectionCredit, Class: "card_payment", MoveType: config.MoveCardPayment}, want: true},
		{name: "card payment move type on card money out", f: config.RuleFields{AccountType: config.RuleAccountCredit, Direction: config.RuleDirectionDebit, Class: "card_payment", MoveType: config.MoveCardPayment}, want: false},
		{name: "investment move with a category", f: config.RuleFields{AccountType: config.RuleAccountBank, Class: "investment_move", MoveType: config.MoveInvestment, Category: "FAKE SPENDING"}, want: false},
		{name: "unknown direction", f: config.RuleFields{AccountType: config.RuleAccountBank, Direction: "FAKE", Category: "FAKE SPENDING"}, want: false},
		{name: "bare investment move class", f: config.RuleFields{AccountType: config.RuleAccountBank, Class: "investment_move"}, want: false},
		{name: "exchange class", f: config.RuleFields{AccountType: config.RuleAccountBank, Class: "exchange"}, want: false},
		{name: "category missing from seed", f: config.RuleFields{AccountType: config.RuleAccountBank, Category: "FAKE GONE"}, want: false},
		{name: "category with a class it does not fit", f: config.RuleFields{AccountType: config.RuleAccountBank, Class: "generic_transfer", Category: "FAKE SPENDING"}, want: false},
		{name: "unknown account type", f: config.RuleFields{AccountType: "FAKE", Category: "FAKE SPENDING"}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CashflowRuleEditable(tt.f, kinds); got != tt.want {
				t.Fatalf("CashflowRuleEditable = %v, want %v", got, tt.want)
			}
		})
	}
}
