package cashflowfake

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/services"
)

// rulesScenarioService builds the database, applies the rules scenario and
// loads the service with the CASHFLOW_RULES setting the command prints.
func rulesScenarioService(t *testing.T) (*services.Service, config.CashflowConfig) {
	t.Helper()
	path := filepath.Join(t.TempDir(), testDBFile)
	res := testBuild(t, path, testToday())
	database, err := db.OpenSQLite(path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	now, err := ParseToday(testToday())
	if err != nil {
		t.Fatalf("parse today: %v", err)
	}
	if err := Apply(context.Background(), database, ScenarioRules, now); err != nil {
		t.Fatalf("apply rules: %v", err)
	}
	env := append(append([]EnvVar{}, res.Env...), ScenarioEnv(ScenarioRules)...)
	cashflow, err := config.LoadCashflowFrom(envGetter(env))
	if err != nil {
		t.Fatalf("load cashflow env: %v", err)
	}
	if n, err := db.ImportCashflowRules(database, rulesJSON); err != nil || n != len(cashflow.Rules) {
		t.Fatalf("import rules = %d, %v; want %d, nil", n, err, len(cashflow.Rules))
	}
	cfg := config.Config{DefaultUserID: 1, PluggyItemIDs: buildConfig().PluggyItemIDs, Cashflow: cashflow}
	return services.New(database, cfg), cashflow
}

// rulesScenarioSummary reads the cash flow summary of the rules scenario.
func rulesScenarioSummary(t *testing.T) (models.CashflowSummary, config.CashflowConfig) {
	t.Helper()
	svc, cashflow := rulesScenarioService(t)
	summary, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("cashflow summary: %v", err)
	}
	return summary, cashflow
}

func TestRulesScenarioResolvesAndCounts(t *testing.T) {
	s, cashflow := rulesScenarioSummary(t)
	if len(cashflow.Rules) != 11 {
		t.Fatalf("rules loaded = %d, want 11", len(cashflow.Rules))
	}
	want := map[string]struct{ applied, changed bool }{
		"subscriptions":   {true, true},
		"bill_debit":      {true, true},
		"no_match":        {false, false},
		"duplicate_newer": {true, false},
		"duplicate_older": {false, false},
		"kind_edit":       {false, false},
		"category_edit":   {false, false},
		"protected_own":   {false, false},
		"future_only":     {false, false},
		"mix_newer":       {true, false},
		"mix":             {false, false},
	}
	if len(s.Rules) != len(want) {
		t.Fatalf("summary rules = %d, want %d", len(s.Rules), len(want))
	}
	for _, c := range s.Rules {
		w, ok := want[c.ID]
		if !ok {
			t.Fatalf("unexpected rule id %q in summary", c.ID)
		}
		if (c.Applied > 0) != w.applied || (c.Changed > 0) != w.changed {
			t.Fatalf("rule %s applied=%d changed=%d, want applied>0 %v changed>0 %v", c.ID, c.Applied, c.Changed, w.applied, w.changed)
		}
	}
}

func TestRulesScenarioFacts(t *testing.T) {
	svc, _ := rulesScenarioService(t)
	list, err := svc.CashflowRulesList(context.Background())
	if err != nil {
		t.Fatalf("rules list: %v", err)
	}
	type facts struct {
		fits, decided, edited, protected, future, newer int
		notNeeded                                       bool
	}
	want := map[string]facts{
		"subscriptions":   {fits: 1, decided: 1},
		"bill_debit":      {fits: 1, decided: 1},
		"no_match":        {},
		"duplicate_newer": {fits: 1, decided: 1, notNeeded: true},
		"duplicate_older": {fits: 1, newer: 1},
		"kind_edit":       {fits: 1, edited: 1},
		"category_edit":   {fits: 1, edited: 1},
		"protected_own":   {fits: 1, protected: 1},
		"future_only":     {fits: 1, future: 1},
		"mix_newer":       {fits: 4, decided: 1, edited: 1, protected: 1, future: 1},
		"mix":             {fits: 4, edited: 1, protected: 1, future: 1, newer: 1},
	}
	seen := map[string]bool{}
	for _, r := range list.Rules {
		if r.ID == invalidRuleID {
			if r.InvalidReason == nil || r.Facts != nil {
				t.Fatalf("invalid rule: reason %v facts %v, want a reason and no facts", r.InvalidReason, r.Facts)
			}
			seen[r.ID] = true
			continue
		}
		w, ok := want[r.ID]
		if !ok {
			t.Fatalf("unexpected rule id %q in rules list", r.ID)
		}
		if r.Facts == nil {
			t.Fatalf("rule %s has no facts", r.ID)
		}
		got := facts{
			fits: r.Facts.Fits, decided: r.Facts.Decided, edited: r.Facts.Edited,
			protected: r.Facts.Protected, future: r.Facts.Future, newer: r.Facts.Newer,
			notNeeded: r.Facts.NotNeeded,
		}
		if got != w {
			t.Fatalf("rule %s facts = %+v, want %+v", r.ID, got, w)
		}
		seen[r.ID] = true
	}
	if len(seen) != len(want)+1 {
		t.Fatalf("rules list covered %d ids, want %d", len(seen), len(want)+1)
	}
}

// The unmatched rule stays in the summary with zero counts, and it raises no warning.
func TestRulesScenarioZeroMatchNoWarning(t *testing.T) {
	s, _ := rulesScenarioSummary(t)
	found := false
	for _, c := range s.Rules {
		if c.ID == "no_match" && c.Applied == 0 && c.Changed == 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("no zero-count entry for the unmatched rule")
	}
	for _, w := range s.Warnings {
		if strings.Contains(w.Message, "FAKE UNUSED MARKER") {
			t.Fatalf("unexpected warning for the unmatched rule: %s %q", w.Code, w.Message)
		}
	}
}

func TestScenarioEnvOnlyForRules(t *testing.T) {
	for _, s := range []Scenario{ScenarioHealthy, ScenarioReview, ScenarioDueNow} {
		if env := ScenarioEnv(s); env != nil {
			t.Fatalf("ScenarioEnv(%s) = %v, want nil", s, env)
		}
	}
	if _, err := ParseScenario("rules"); err != nil {
		t.Fatalf("ParseScenario(rules): %v", err)
	}
}
