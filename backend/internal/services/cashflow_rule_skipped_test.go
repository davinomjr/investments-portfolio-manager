package services

import (
	"reflect"
	"testing"

	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
)

// skipTestCategories are fake: one spending category, one income category, one spending seed name.
var skipTestCategories = struct{ spending, income map[string]bool }{
	spending: map[string]bool{"Groceries": true, "Bank Fees": true},
	income:   map[string]bool{"Salary": true},
}

func skipTestRules() []db.ResolvedCashflowRule {
	return []db.ResolvedCashflowRule{
		ruleTestRule("skip_shop", "fake skip shop", accountTypeBank, "", classGenericTransfer, ""),
		ruleTestRule("skip_any", "fake skip", accountTypeBank, "", classGenericTransfer, ""),
	}
}

func skipTestInput(id, acct, typ, source, status, date, desc string, o *cashflowOverride) cashflowInput {
	row := ruleTestRow(desc, typ, source, ruleTestCatSeedSpending)
	row.ID = id
	row.Date = date
	if status != "" {
		row.Status = status
	}
	return cashflowInput{
		Row:                row,
		AccountType:        acct,
		Override:           o,
		Classes:            ruleTestClasses(),
		Today:              "2026-05-20",
		SpendingCategories: skipTestCategories.spending,
		IncomeCategories:   skipTestCategories.income,
	}
}

// skipTestCounts classifies the inputs under the rules and returns the per-rule counts in rule order.
func skipTestCounts(rules []db.ResolvedCashflowRule, ins ...cashflowInput) []models.CashflowRuleCounts {
	seed := map[string]bool{}
	for n := range skipTestCategories.spending {
		seed[n] = true
	}
	for n := range skipTestCategories.income {
		seed[n] = true
	}
	for i := range ins {
		ins[i].Rules = rules
	}
	d := cashflowData{Classes: ruleTestClasses(), SeedCategories: seed, SpendingCategories: skipTestCategories.spending, IncomeCategories: skipTestCategories.income, Rules: rules, Inputs: ins}
	return d.cashflowRuleCounts(d.classifyAll())
}

func TestCashflowRuleSkippedCounts(t *testing.T) {
	rules := skipTestRules()
	cat := &cashflowOverride{Category: "Groceries"}
	kind := kindSpending
	cases := []struct {
		name string
		ins  []cashflowInput
		want []models.CashflowRuleCounts
	}{
		{
			name: "overlapping rules count a category-edited row once, under the first rule",
			ins: []cashflowInput{
				skipTestInput("both", accountTypeBank, txTypeDebit, "", "", "", "fake skip shop bread", cat),
				skipTestInput("second", accountTypeBank, txTypeDebit, "", "", "", "fake skip cafe", cat),
			},
			want: []models.CashflowRuleCounts{{ID: "skip_shop", Match: "fake skip shop", Skipped: 1}, {ID: "skip_any", Match: "fake skip", Skipped: 1}},
		},
		{
			name: "a kind-edited row counts in no rule",
			ins: []cashflowInput{
				skipTestInput("kind", accountTypeBank, txTypeDebit, "", "", "", "fake skip shop bread",
					&cashflowOverride{Category: "Groceries", Kind: &kind}),
			},
			want: []models.CashflowRuleCounts{{ID: "skip_shop", Match: "fake skip shop"}, {ID: "skip_any", Match: "fake skip"}},
		},
		{
			name: "identity rows count in no rule",
			ins: []cashflowInput{
				skipTestInput("salary", accountTypeBank, txTypeCredit, sourceSalary, "", "", "fake skip salary", cat),
				skipTestInput("provider_w", accountTypeBank, txTypeDebit, sourceProviderOut, "", "", "fake skip provider", cat),
				skipTestInput("own_account", accountTypeBank, txTypeDebit, sourceOwnConnected, "", "", "fake skip own", cat),
			},
			want: []models.CashflowRuleCounts{{ID: "skip_shop", Match: "fake skip shop"}, {ID: "skip_any", Match: "fake skip"}},
		},
		{
			name: "a committed row counts in no rule",
			ins: []cashflowInput{
				skipTestInput("future", accountTypeBank, txTypeDebit, "", txStatusPending, "2026-05-25", "fake skip shop bread", cat),
			},
			want: []models.CashflowRuleCounts{{ID: "skip_shop", Match: "fake skip shop"}, {ID: "skip_any", Match: "fake skip"}},
		},
		{
			name: "a vanished category is applied, not skipped",
			ins: []cashflowInput{
				skipTestInput("vanished", accountTypeBank, txTypeDebit, "", "", "", "fake skip shop bread",
					&cashflowOverride{Category: "Retired Tag"}),
			},
			want: []models.CashflowRuleCounts{{ID: "skip_shop", Match: "fake skip shop", Applied: 1, Changed: 1}, {ID: "skip_any", Match: "fake skip"}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := skipTestCounts(rules, c.ins...)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("counts = %+v, want %+v", got, c.want)
			}
		})
	}
}

// Production identity on the baseline dataset. The file records each row's result before the
// manual-edit change, so its rule ids are the "before" applied counts. For every rule, before minus
// now is its skipped count, and the rows that lost a rule are exactly the skipped rows.
func TestCashflowRuleSkippedBaselineIdentity(t *testing.T) {
	svc := cashflowBaselineSeedRows(t)
	cashflowBaselineSetRules(t, svc, cashflowBaselineRules())
	d, rows := cashflowBaselineClassify(t, svc)
	now := d.cashflowRuleCounts(rows)

	before := map[string]int{}
	ruledBefore := map[string]string{}
	for _, line := range readCashflowBaseline(t) {
		if line.RuleID != "" {
			before[line.RuleID]++
			ruledBefore[line.ID] = line.RuleID
		}
	}
	wantSkipped := map[string]int{"bill_pay": 1, "ovl_any": 3}
	for _, c := range now {
		if before[c.ID]-c.Applied != c.Skipped {
			t.Errorf("rule %s: applied before %d minus now %d, skipped = %d", c.ID, before[c.ID], c.Applied, c.Skipped)
		}
		if c.Skipped != wantSkipped[c.ID] {
			t.Errorf("rule %s skipped = %d, want %d", c.ID, c.Skipped, wantSkipped[c.ID])
		}
	}

	// Changed before: the recorded result differs from the row's classification without rules.
	// The no-rule path is the same before and after this change, so it is computed from the
	// current classifier; the recorded result comes from the file.
	oldChanged := map[string]int{}
	inputs := map[string]cashflowInput{}
	for _, in := range d.Inputs {
		inputs[in.Row.ID] = in
	}
	for _, line := range readCashflowBaseline(t) {
		if line.RuleID == "" {
			continue
		}
		in := d.effectiveInput(inputs[line.ID])
		in.Rules = nil
		recorded := cashflowResult{Bucket: cashflowBucket(line.Bucket), Sub: line.Sub, Category: line.Category, ReviewReason: line.ReviewReason}
		if !cashflowSameOutcome(classifyCashflowNoRule(in), recorded) {
			oldChanged[line.RuleID]++
		}
	}
	for _, c := range now {
		// A row that was changed and is now skipped leaves Changed; no other row can.
		if drop := oldChanged[c.ID] - c.Changed; drop < 0 || drop > c.Skipped {
			t.Errorf("rule %s: changed before %d minus now %d = %d, want between 0 and skipped %d",
				c.ID, oldChanged[c.ID], c.Changed, drop, c.Skipped)
		}
	}

	lost := map[string]bool{}
	for _, c := range rows {
		id := c.Input.Row.ID
		if was := ruledBefore[id]; was != "" && c.Result.RuleID == "" {
			lost[id] = true
		}
		if was := ruledBefore[id]; was != "" && c.Result.RuleID != "" && c.Result.RuleID != was {
			t.Errorf("row %s moved from rule %s to rule %s", id, was, c.Result.RuleID)
		}
	}
	wantLost := map[string]bool{"category_fits": true, "category_misfit": true, "edit_bill_groceries": true, "ovl_cat_only": true}
	if !reflect.DeepEqual(lost, wantLost) {
		t.Errorf("rows that lost a rule = %v, want %v", lost, wantLost)
	}
}

// Only a stored rule the validator refuses warns. A rule that matches nothing or changes nothing does not
// (the Rules page shows it), so the warning list is empty when no stored rule is invalid.
func TestCashflowRuleWarningsSkipped(t *testing.T) {
	cases := []struct {
		name    string
		skipped []db.SkippedCashflowRule
		want    []models.CashflowWarning
	}{
		{"no invalid rule", nil, []models.CashflowWarning{}},
		{
			"invalid rule names its match text",
			[]db.SkippedCashflowRule{{Match: "fake bad text", Problem: "fake problem"}},
			[]models.CashflowWarning{{Code: models.CashflowWarningRuleSkipped, Message: `Rule "fake bad text" is not applied: fake problem.`}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := cashflowSkippedRuleWarnings(c.skipped)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("warnings = %+v, want %+v", got, c.want)
			}
		})
	}
}
