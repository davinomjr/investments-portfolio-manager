package services

import (
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
)

// A rule that takes a provider step 6 row changes it: without the rule the row is not counted, so the count is one.
func TestCashflowRuleCountsProviderStepSixChanged(t *testing.T) {
	rule := db.ResolvedCashflowRule{
		Rule:     config.CashflowRule{ID: "fake-shop", Match: provStepRuleText, AccountType: accountTypeBank},
		Class:    classSpending,
		Category: "Shopping",
	}
	in := provStepDollar(provStepRuleText, txTypeDebit, -4, -2000)
	in.Row.PluggyCategoryID = "fake-shop-category"
	in.Classes = map[string]cashflowClassEntry{"fake-shop-category": {Class: classSpending, Category: "Shopping"}}
	in.Rules = []db.ResolvedCashflowRule{rule}
	d := cashflowData{Rules: []db.ResolvedCashflowRule{rule}, SpendingCategories: map[string]bool{"Shopping": true}}
	rows := []cashflowClassified{{Input: in, Result: classifyCashflow(in)}}
	if rows[0].Result.RuleID != rule.Rule.ID {
		t.Fatalf("rule did not decide the row: %+v", rows[0].Result)
	}
	counts := d.cashflowRuleCounts(rows)
	if counts[0].Applied != 1 || counts[0].Changed != 1 {
		t.Errorf("counts applied %d changed %d, want 1 and 1", counts[0].Applied, counts[0].Changed)
	}
}
