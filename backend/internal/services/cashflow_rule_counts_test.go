package services

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/models"
)

// Fake needles only. Each one appears in the fixture's description text and nowhere else.
const (
	countsNeedleBill     = casesRuleBill
	countsNeedleMerchant = casesRuleMerchant
	countsNeedleOpening  = "opening card text"
)

// countsRules: the cases rules, a rule matching nothing, and a rule restating the seed
// (a card debit already spending in its seed category).
func countsRules() []config.CashflowRule {
	return append(casesRules(),
		config.CashflowRule{ID: "dead_rule", Match: "never appears text", AccountType: config.RuleAccountBank,
			Direction: config.RuleDirectionDebit, Class: classSpending},
		config.CashflowRule{ID: "restate_seed", Match: countsNeedleOpening, AccountType: config.RuleAccountCredit,
			Direction: config.RuleDirectionDebit, Class: classSpending},
	)
}

func TestCashflowRuleCountsAndWarnings(t *testing.T) {
	svc := casesSeed(t, casesRows, countsRules())
	s, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	rules := countsRules()
	if len(s.Rules) != len(rules) {
		t.Fatalf("rules has %d entries, want %d", len(s.Rules), len(rules))
	}
	// Counts run over all months and are reported in configured order.
	want := []models.CashflowRuleCounts{
		{ID: casesRuleBillID, Applied: 1, Changed: 1},
		{ID: casesRuleMerchantID, Applied: 2, Changed: 1}, // K06 is applied but not changed: its Groceries override fits spending with and without the rule.
		{ID: casesRuleGrocerID, Applied: 1, Changed: 0},   // K03's Salary override is not a usable category on a spending row, so with or without the rule the row is Groceries.
		{ID: "dead_rule", Applied: 0, Changed: 0},
		{ID: "restate_seed", Applied: 1, Changed: 0},
	}
	for i := range want {
		if s.Rules[i] != want[i] {
			t.Errorf("rules[%d] = %+v, want %+v", i, s.Rules[i], want[i])
		}
	}

	// A rule that matches nothing gets only the unmatched warning; one that matches but changes nothing gets only the unchanged one.
	var got []string
	for _, w := range s.Warnings {
		if w.Code == models.CashflowWarningRuleUnmatched || w.Code == models.CashflowWarningRuleUnchanged {
			got = append(got, string(w.Code)+" "+w.Message)
		}
	}
	wantWarnings := []string{
		"rule_unchanged Rule grocer_shop changes no rows.",
		"rule_unmatched Rule dead_rule matches no rows.",
		"rule_unchanged Rule restate_seed changes no rows.",
	}
	if !slices.Equal(got, wantWarnings) {
		t.Errorf("rule warnings = %q, want %q", got, wantWarnings)
	}
}

func TestCashflowRuleCountsNoRules(t *testing.T) {
	svc := casesSeed(t, casesRows, nil)
	s, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	if s.Rules == nil || len(s.Rules) != 0 {
		t.Errorf("rules = %#v, want empty non-nil slice", s.Rules)
	}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(raw), `"rules":[]`) {
		t.Errorf("summary JSON has no empty rules array")
	}
}

func TestCashflowRuleIDOnTransactions(t *testing.T) {
	svc := casesSeed(t, casesRows, countsRules())
	d, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("loadCashflow: %v", err)
	}
	want := map[string]string{
		"K00":  "",
		"K00c": "restate_seed",
		"K02":  casesRuleBillID,
		"K03":  casesRuleGrocerID,
		"K04":  casesRuleMerchantID,
		"K06":  casesRuleMerchantID,
	}
	seen := map[string]bool{}
	for _, row := range d.classifyAll() {
		id := row.Input.Row.ID
		w, ok := want[id]
		if !ok {
			continue
		}
		seen[id] = true
		view := cashflowTransactionView(row, cashflowAccount{})
		if w == "" {
			if view.RuleID != nil {
				t.Errorf("%s rule_id = %q, want null", id, *view.RuleID)
			}
			continue
		}
		if view.RuleID == nil || *view.RuleID != w {
			t.Errorf("%s rule_id = %v, want %q", id, view.RuleID, w)
		}
	}
	for id := range want {
		if !seen[id] {
			t.Errorf("expected row %s absent from the classified rows", id)
		}
	}
}

// cashflowSameOutcome compares bucket, sub, category and review reason; a change in any one counts.
func TestCashflowSameOutcome(t *testing.T) {
	base := cashflowResult{Bucket: bucketSpending, Sub: classSpending, Category: "Groceries"}
	cases := []struct {
		name string
		mut  func(*cashflowResult)
		same bool
	}{
		{"identical", func(*cashflowResult) {}, true},
		{"bucket only", func(r *cashflowResult) { r.Bucket = bucketMove }, false},
		{"sub only", func(r *cashflowResult) { r.Sub = subOtherManual }, false},
		{"category only", func(r *cashflowResult) { r.Category = "Subscriptions" }, false},
		{"review reason only", func(r *cashflowResult) { r.ReviewReason = reasonBankTransfers }, false},
		{"month and date only", func(r *cashflowResult) { r.EffectiveMonth, r.EffectiveDate = "2026-11", "2026-11-01" }, true},
		{"cents only", func(r *cashflowResult) { r.Cents = 999 }, true},
	}
	for _, c := range cases {
		other := base
		c.mut(&other)
		if got := cashflowSameOutcome(base, other); got != c.same {
			t.Errorf("%s: same = %v, want %v", c.name, got, c.same)
		}
	}
}

// A ruled row whose override category left the seed loses that override in effectiveInput,
// so the rule's own result is what counts toward changed.
func TestCashflowRuleCountsOffSeedOverrideDropped(t *testing.T) {
	const match = "fake offseed merchant"
	rule := ruleTestRule("offseed_rule", match, accountTypeBank, "", classGenericTransfer, "")
	row := ruleTestRow("Fake OffSeed Merchant", txTypeDebit, "", ruleTestCatSeedSpending)
	in := ruleTestInput(accountTypeBank, row, rule)
	in.Override = &cashflowOverride{Category: "Not In Seed"}
	d := cashflowData{
		Classes:            ruleTestClasses(),
		SeedCategories:     map[string]bool{"Groceries": true},
		SpendingCategories: map[string]bool{"Groceries": true},
		Rules:              in.Rules,
		Inputs:             []cashflowInput{in},
	}
	if eff := d.effectiveInput(in); eff.Override == nil || eff.Override.Category != "" {
		t.Fatalf("off-seed override not dropped: %+v", eff.Override)
	}
	rows := d.classifyAll()
	if len(rows) != 1 || rows[0].Result.RuleID != "offseed_rule" {
		t.Fatalf("row not decided by the rule: %+v", rows)
	}
	if rows[0].Result.Category == "Not In Seed" {
		t.Errorf("off-seed override leaked into the category")
	}
	got := d.cashflowRuleCounts(rows)
	if len(got) != 1 || got[0].Applied != 1 || got[0].Changed != 1 {
		t.Errorf("counts = %+v, want applied 1 changed 1", got)
	}
}
