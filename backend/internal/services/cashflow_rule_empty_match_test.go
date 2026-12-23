package services

import (
	"testing"

	"investments-portfolio-manager/backend/internal/db"
)

// A rule with no match text must not match any row, whatever the description.
func TestCashflowRuleEmptyMatchMatchesNoRow(t *testing.T) {
	descriptions := []string{"FAKE TX: merchant m charge", "FAKE TX: transfer to fake person", "FAKE TX:    spaced"}
	for _, match := range []string{"", "   "} {
		for _, desc := range descriptions {
			rule := ruleTestRule("r-0c01", match, accountTypeBank, "", classSpending, "Groceries")
			in := cashflowInput{
				Row:         ruleTestRow(desc, txTypeDebit, "", ""),
				AccountType: accountTypeBank,
				Rules:       []db.ResolvedCashflowRule{rule},
			}
			if got, ok := cashflowRuleFor(in); ok {
				t.Fatalf("match %q matched description %q via rule %q", match, desc, got.Rule.ID)
			}
		}
	}
}

// Control for the empty-match case: the same row matches a rule with real text.
func TestCashflowRuleNonEmptyMatchStillMatches(t *testing.T) {
	rule := ruleTestRule("r-0c02", "merchant m", accountTypeBank, "", classSpending, "Groceries")
	in := cashflowInput{
		Row:         ruleTestRow("FAKE TX: merchant m charge", txTypeDebit, "", ""),
		AccountType: accountTypeBank,
		Rules:       []db.ResolvedCashflowRule{rule},
	}
	if got, ok := cashflowRuleFor(in); !ok || got.Rule.ID != "r-0c02" {
		t.Fatalf("rule = %q, %v; want r-0c02 matched", got.Rule.ID, ok)
	}
}
