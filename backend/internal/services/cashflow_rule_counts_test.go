package services

import (
	"context"
	"encoding/json"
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

// countsRules: two rules that change a row (bill, merchant), one that matches nothing, and one
// that restates the seed (a card debit already spending in its seed category).
func countsRules() []config.CashflowRule {
	return append(casesRules(),
		config.CashflowRule{ID: "dead_rule", Match: "never appears text", AccountType: config.RuleAccountBank,
			Direction: config.RuleDirectionDebit, Class: classSpending},
		config.CashflowRule{ID: "restate_seed", Match: countsNeedleOpening, AccountType: config.RuleAccountCredit,
			Direction: config.RuleDirectionDebit, Class: classSpending},
	)
}

func countsFind(t *testing.T, list []cashflowRuleCountsView, id string) cashflowRuleCountsView {
	t.Helper()
	for _, c := range list {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("no rule %s in summary", id)
	return cashflowRuleCountsView{}
}

type cashflowRuleCountsView struct {
	ID               string
	Applied, Changed int
}

func TestCashflowRuleCountsAndWarnings(t *testing.T) {
	svc := casesSeed(t, casesRows, countsRules())
	s, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	var list []cashflowRuleCountsView
	for _, c := range s.Rules {
		list = append(list, cashflowRuleCountsView{ID: c.ID, Applied: c.Applied, Changed: c.Changed})
	}
	if len(list) != len(countsRules()) {
		t.Fatalf("rules has %d entries, want %d", len(list), len(countsRules()))
	}
	for i, r := range countsRules() {
		if list[i].ID != r.ID {
			t.Errorf("rules[%d] = %q, want %q (configured order)", i, list[i].ID, r.ID)
		}
	}
	// Counts run over all months: K00c (October) is applied by restate_seed, K02 by the bill rule.
	cases := []struct {
		id               string
		applied, changed int
	}{
		{casesRuleBillID, 1, 1},
		// K06 is applied but not changed: its Groceries override fits spending with and without the rule.
		{casesRuleMerchantID, 2, 1},
		{"dead_rule", 0, 0},
		{"restate_seed", 1, 0},
	}
	for _, c := range cases {
		got := countsFind(t, list, c.id)
		if got.Applied != c.applied || got.Changed != c.changed {
			t.Errorf("%s: applied=%d changed=%d, want applied=%d changed=%d", c.id, got.Applied, got.Changed, c.applied, c.changed)
		}
	}

	warned := map[string]bool{}
	for _, w := range s.Warnings {
		if w.Code == models.CashflowWarningRuleUnmatched || w.Code == models.CashflowWarningRuleUnchanged {
			warned[string(w.Code)+" "+w.Message] = true
		}
	}
	for _, want := range []string{
		"rule_unmatched Rule dead_rule matches no rows.",
		"rule_unchanged Rule dead_rule changes no rows.",
		"rule_unchanged Rule restate_seed changes no rows.",
	} {
		if !warned[want] {
			t.Errorf("missing warning %q", want)
		}
	}
	for k := range warned {
		if strings.Contains(k, casesRuleBillID) && strings.Contains(k, "rule_unchanged") {
			t.Errorf("unexpected warning for a rule that changes rows: %q", k)
		}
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
	ctx := context.Background()
	d, err := svc.loadCashflow(ctx)
	if err != nil {
		t.Fatalf("loadCashflow: %v", err)
	}
	want := map[string]string{"K00": "", "K02": casesRuleBillID, "K04": casesRuleMerchantID}
	for _, row := range d.classifyAll() {
		w, ok := want[row.Input.Row.ID]
		if !ok {
			continue
		}
		view := cashflowTransactionView(row, cashflowAccount{})
		if w == "" {
			if view.RuleID != nil {
				t.Errorf("%s rule_id = %q, want null", row.Input.Row.ID, *view.RuleID)
			}
			continue
		}
		if view.RuleID == nil || *view.RuleID != w {
			t.Errorf("%s rule_id = %v, want %q", row.Input.Row.ID, view.RuleID, w)
		}
	}
}

// Privacy: the summary JSON, including the rules field, carries no match text.
func TestCashflowRuleCountsPrivacy(t *testing.T) {
	svc := casesSeed(t, casesRows, countsRules())
	s, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, needle := range []string{countsNeedleBill, countsNeedleMerchant, countsNeedleOpening, "never appears text"} {
		if strings.Contains(string(raw), needle) {
			t.Errorf("summary JSON contains match text")
		}
	}
}

// Mutation check: counting changed against the post-rule result must fail this test.
func TestCashflowRuleCountsChangedUsesSeed(t *testing.T) {
	svc := casesSeed(t, casesRows, countsRules())
	d, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("loadCashflow: %v", err)
	}
	rows := d.classifyAll()
	for _, c := range d.cashflowRuleCounts(rows) {
		if c.ID == casesRuleBillID && c.Changed != 1 {
			t.Errorf("%s changed=%d, want 1", c.ID, c.Changed)
		}
	}
}
