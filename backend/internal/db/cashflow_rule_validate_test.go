package db

import (
	"context"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

// storedRuleTest is a stored rule with fake text; the category names come from the seed.
func storedRuleTest(id string, acct config.RuleAccountType, dir config.RuleDirection, class, category string, move config.RuleMoveType) CashflowRule {
	return CashflowRule{
		ID:          id,
		Match:       "FAKE TX: needle",
		AccountType: string(acct),
		Direction:   string(dir),
		Class:       class,
		Category:    category,
		MoveType:    string(move),
	}
}

func TestValidateStoredCashflowRuleShapes(t *testing.T) {
	database := openMigrated(t)
	spend := seedCategoryOfKind(t, database, cashflowKindSpending)
	kinds, err := cashflowCategoryKinds(context.Background(), database)
	if err != nil {
		t.Fatal(err)
	}
	bank, credit := config.RuleAccountBank, config.RuleAccountCredit
	debit, creditDir := config.RuleDirectionDebit, config.RuleDirectionCredit
	tests := []struct {
		name string
		rule CashflowRule
	}{
		{name: "class on bank", rule: storedRuleTest("r-0a1b", bank, "", cashflowClassCardPayment, "", "")},
		{name: "category on card debit", rule: storedRuleTest("r-0a1c", credit, debit, "", spend, "")},
		{name: "card payment move on bank debit", rule: storedRuleTest("r-0a1d", bank, debit, cashflowClassCardPayment, "", config.MoveCardPayment)},
		{name: "card payment move on card credit", rule: storedRuleTest("r-0a1e", credit, creditDir, cashflowClassCardPayment, "", config.MoveCardPayment)},
		{name: "own transfer move on bank", rule: storedRuleTest("r-0a1f", bank, "", "same_person_transfer", "", config.MoveOwnTransfer)},
		{name: "investment move on bank", rule: storedRuleTest("r-0a20", bank, "", "investment_move", "", config.MoveInvestment)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, problem := ValidateStoredCashflowRule(tt.rule, kinds)
			if problem != "" {
				t.Fatalf("problem = %q, want none", problem)
			}
			if got.MoveType != tt.rule.MoveType || got.Rule.ID != tt.rule.ID {
				t.Fatalf("resolved = %+v, want move %q and id %q", got, tt.rule.MoveType, tt.rule.ID)
			}
		})
	}
}

func TestValidateStoredCashflowRuleRefusesInvalid(t *testing.T) {
	database := openMigrated(t)
	spend := seedCategoryOfKind(t, database, cashflowKindSpending)
	income := seedCategoryOfKind(t, database, cashflowKindIncome)
	kinds, err := cashflowCategoryKinds(context.Background(), database)
	if err != nil {
		t.Fatal(err)
	}
	bank, credit := config.RuleAccountBank, config.RuleAccountCredit
	debit, creditDir := config.RuleDirectionDebit, config.RuleDirectionCredit
	tests := []struct {
		name    string
		rule    CashflowRule
		problem string
	}{
		{name: "empty match", rule: func() CashflowRule {
			r := storedRuleTest("r-0b01", bank, "", cashflowClassCardPayment, "", "")
			r.Match = ""
			return r
		}(), problem: "match missing or under 3 characters"},
		{name: "unknown class", rule: storedRuleTest("r-0b02", bank, "", "nope_class", "", ""), problem: "unknown class"},
		{name: "unknown category", rule: storedRuleTest("r-0b03", bank, "", "", "Not A Category", ""), problem: "unknown category"},
		{name: "category does not fit class", rule: storedRuleTest("r-0b04", bank, "", cashflowKindIncome, spend, ""), problem: "category does not fit class"},
		{name: "card credit with a debit-only class", rule: storedRuleTest("r-0b05", credit, creditDir, "generic_transfer", "", ""), problem: "effect not allowed for account"},
		{name: "card debit with income category", rule: storedRuleTest("r-0b06", credit, debit, "", income, ""), problem: "effect not allowed for account"},
		{name: "card debit card payment move", rule: storedRuleTest("r-0b07", credit, debit, cashflowClassCardPayment, "", config.MoveCardPayment), problem: "effect not allowed for account"},
		{name: "card no direction card payment move", rule: storedRuleTest("r-0b08", credit, "", cashflowClassCardPayment, "", config.MoveCardPayment), problem: "effect not allowed for account"},
		{name: "card credit own transfer move", rule: storedRuleTest("r-0b09", credit, creditDir, "same_person_transfer", "", config.MoveOwnTransfer), problem: "effect not allowed for account"},
		{name: "card credit investment move", rule: storedRuleTest("r-0b0a", credit, creditDir, "investment_move", "", config.MoveInvestment), problem: "effect not allowed for account"},
		{name: "card debit investment move", rule: storedRuleTest("r-0b0b", credit, debit, "investment_move", "", config.MoveInvestment), problem: "effect not allowed for account"},
		{name: "unknown move type", rule: storedRuleTest("r-0b0c", bank, "", cashflowClassCardPayment, "", "refund"), problem: "invalid move type"},
		{name: "card payment move with other class", rule: storedRuleTest("r-0b0d", bank, "", "same_person_transfer", "", config.MoveCardPayment), problem: "move type does not match class"},
		{name: "own transfer move with no class", rule: storedRuleTest("r-0b0e", bank, "", "", "", config.MoveOwnTransfer), problem: "move type does not match class"},
		{name: "investment move with other class", rule: storedRuleTest("r-0b0f", bank, "", "same_person_transfer", "", config.MoveInvestment), problem: "move type does not match class"},
		{name: "investment move with empty class", rule: storedRuleTest("r-0b14", bank, "", "", "", config.MoveInvestment), problem: "move type does not match class"},
		{name: "move type with a category", rule: storedRuleTest("r-0b10", bank, "", "", spend, config.MoveInvestment), problem: "move type does not match class"},
		{name: "page id with upper hex", rule: storedRuleTest("r-0B10", bank, "", cashflowClassCardPayment, "", ""), problem: "id missing or invalid"},
		{name: "hyphen id that is not a page id", rule: storedRuleTest("a-b", bank, "", cashflowClassCardPayment, "", ""), problem: "id missing or invalid"},
		{name: "account type unset", rule: storedRuleTest("r-0b11", "", "", cashflowClassCardPayment, "", ""), problem: "account_type missing or invalid"},
		{name: "direction unknown", rule: storedRuleTest("r-0b12", bank, "both", cashflowClassCardPayment, "", ""), problem: "invalid direction"},
		{name: "no effect", rule: storedRuleTest("r-0b13", bank, "", "", "", ""), problem: "no effect: set class or category"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, problem := ValidateStoredCashflowRule(tt.rule, kinds)
			if problem != tt.problem {
				t.Fatalf("problem = %q, want %q", problem, tt.problem)
			}
			for _, leak := range []string{tt.rule.Match, spend, income} {
				if leak != "" && strings.Contains(problem, leak) {
					t.Fatalf("problem %q contains %q", problem, leak)
				}
			}
		})
	}
}
