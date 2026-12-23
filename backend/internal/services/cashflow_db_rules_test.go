package services

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
)

const cashflowTestStoreRuleSQL = `INSERT INTO cashflow_rules(id, position, "match", account_type, direction, class, category, move_type, revision, created_at)
	VALUES(?, ?, ?, ?, ?, ?, ?, '', 1, '2026-01-01T00:00:00Z')`

// cashflowTestStoreRules writes rules to cashflow_rules. The first listed gets the highest position, as the import orders them.
// It fails if the validator refuses any stored rule, so a test cannot pass with its rule silently skipped.
func cashflowTestStoreRules(t *testing.T, svc *Service, rules []config.CashflowRule) {
	t.Helper()
	for i, r := range rules {
		if _, err := svc.DB.ExecContext(context.Background(), cashflowTestStoreRuleSQL,
			r.ID, len(rules)-i, r.Match, r.AccountType, r.Direction, r.Class, r.Category); err != nil {
			t.Fatalf("store rule %s: %v", r.ID, err)
		}
	}
	if _, skipped, err := db.LoadCashflowRules(context.Background(), svc.DB); err != nil || len(skipped) != 0 {
		t.Fatalf("stored rules skipped = %+v, %v; want none", skipped, err)
	}
}

// cashflowTestVariableRule is the CASHFLOW_RULES wire shape, so the baseline rules go through the import.
type cashflowTestVariableRule struct {
	ID          string `json:"id"`
	Match       string `json:"match"`
	AccountType string `json:"account_type"`
	Direction   string `json:"direction,omitempty"`
	Class       string `json:"class,omitempty"`
	Category    string `json:"category,omitempty"`
}

// cashflowBaselineImport imports the baseline rules with db.ImportCashflowRules, as startup does.
func cashflowBaselineImport(t *testing.T, svc *Service) {
	t.Helper()
	var wire []cashflowTestVariableRule
	for _, r := range cashflowBaselineRules() {
		wire = append(wire, cashflowTestVariableRule{ID: r.ID, Match: r.Match, AccountType: string(r.AccountType),
			Direction: string(r.Direction), Class: r.Class, Category: r.Category})
	}
	raw, err := json.Marshal(wire)
	if err != nil {
		t.Fatalf("marshal baseline rules: %v", err)
	}
	n, err := db.ImportCashflowRules(svc.DB, string(raw))
	if err != nil || n != len(wire) {
		t.Fatalf("ImportCashflowRules = %d, %v; want %d, nil", n, err, len(wire))
	}
}

// cashflowBaselineExpected is the baseline with the listed exceptions applied.
func cashflowBaselineExpected(t *testing.T) []cashflowBaselineLine {
	t.Helper()
	want := readCashflowBaseline(t)
	for i := range want {
		if exc, ok := cashflowBaselineExceptions[want[i].ID]; ok {
			want[i] = exc
		}
	}
	return want
}

// TestCashflowBaselineMatchesFileFromDatabase runs the baseline rows through the imported rules in the table.
func TestCashflowBaselineMatchesFileFromDatabase(t *testing.T) {
	svc := cashflowBaselineSeedRows(t)
	cashflowBaselineImport(t, svc)
	d, rows := cashflowBaselineClassify(t, svc)
	cashflowBaselineCompare(t, cashflowBaselineLines(rows, d.SeedCategories), cashflowBaselineExpected(t))
}

// TestCashflowBaselineSkippedCountsMatchExceptions checks each rule's skipped number against its excepted rows.
// The excepted category-only edits are category_fits and category_misfit (ovl_any), ovl_cat_only (ovl_any) and
// edit_bill_groceries (bill_pay).
func TestCashflowBaselineSkippedCountsMatchExceptions(t *testing.T) {
	svc := cashflowBaselineSeedRows(t)
	cashflowBaselineImport(t, svc)
	s, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	want := map[string]int{"ovl_any": 3, "bill_pay": 1}
	got := map[string]int{}
	for _, c := range s.Rules {
		got[c.ID] = c.Skipped
	}
	if len(got) != len(cashflowBaselineRules()) {
		t.Fatalf("summary rules = %v, want one entry per baseline rule", got)
	}
	for _, r := range cashflowBaselineRules() {
		if got[r.ID] != want[r.ID] {
			t.Errorf("rule %s skipped = %d, want %d", r.ID, got[r.ID], want[r.ID])
		}
	}
}

// TestCashflowRulesReadErrorFailsSummary breaks the rules read. The summary must return the error, not numbers without rules.
func TestCashflowRulesReadErrorFailsSummary(t *testing.T) {
	svc := cashflowBaselineSeedRows(t)
	cashflowBaselineImport(t, svc)
	if _, err := svc.DB.ExecContext(context.Background(), `DROP TABLE cashflow_rules`); err != nil {
		t.Fatalf("drop cashflow_rules: %v", err)
	}
	if _, err := svc.CashflowSummary(context.Background()); err == nil {
		t.Fatal("CashflowSummary with no cashflow_rules table: err = nil, want an error")
	}
}

// TestCashflowPageRuleWinsOverImported puts a page rule above the imported ones. It wins where it matches and nowhere else.
func TestCashflowPageRuleWinsOverImported(t *testing.T) {
	svc := cashflowBaselineSeedRows(t)
	cashflowBaselineImport(t, svc)
	if _, err := svc.DB.ExecContext(context.Background(), `INSERT INTO cashflow_rules(id, position, "match", account_type, direction, class, category, move_type, revision, created_at)
		VALUES('page_shop', (SELECT MAX(position) + 1 FROM cashflow_rules), 'ovl shop', 'BANK', 'debit', '', 'Groceries', '', 1, '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("insert page rule: %v", err)
	}
	d, rows := cashflowBaselineClassify(t, svc)
	want := cashflowBaselineExpected(t)
	for i := range want {
		if want[i].ID == "overlap_shop" {
			want[i].RuleID = "page_shop"
		}
	}
	cashflowBaselineCompare(t, cashflowBaselineLines(rows, d.SeedCategories), want)
}

// TestCashflowRemovedCategorySkipsRule removes a seed category a stored rule names. The rule is skipped with a
// warning, an older rule applies to its rows, and the summary returns no error.
func TestCashflowRemovedCategorySkipsRule(t *testing.T) {
	svc := cashflowBaselineSeedRows(t)
	cashflowBaselineImport(t, svc)
	if _, err := svc.DB.ExecContext(context.Background(), `DELETE FROM cashflow_categories WHERE name = 'Groceries'`); err != nil {
		t.Fatalf("remove seed category: %v", err)
	}
	s, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	var warned bool
	for _, w := range s.Warnings {
		if w.Code == models.CashflowWarningRuleSkipped && strings.Contains(w.Message, "ovl shop") {
			warned = true
		}
	}
	if !warned {
		t.Errorf("no rule_skipped warning with the match text in %+v", s.Warnings)
	}
	_, rows := cashflowBaselineClassify(t, svc)
	var found bool
	for _, c := range rows {
		if c.Input.Row.ID != "overlap_shop" {
			continue
		}
		found = true
		if c.Result.RuleID != "ovl_any" {
			t.Errorf("overlap_shop rule = %q, want ovl_any", c.Result.RuleID)
		}
	}
	if !found {
		t.Fatal("overlap_shop row missing from the classified rows")
	}
}
