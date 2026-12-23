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

// rulesScenarioSummary builds the database, applies the rules scenario and
// reads the summary with the CASHFLOW_RULES setting the command prints.
func rulesScenarioSummary(t *testing.T) (models.CashflowSummary, config.CashflowConfig) {
	t.Helper()
	path := filepath.Join(t.TempDir(), testDBFile)
	res := testBuild(t, path, testToday())
	database, err := db.OpenSQLite(path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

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
	svc := services.New(database, cfg)
	summary, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("cashflow summary: %v", err)
	}
	return summary, cashflow
}

func TestRulesScenarioResolvesAndCounts(t *testing.T) {
	s, cashflow := rulesScenarioSummary(t)
	if len(cashflow.Rules) != 3 {
		t.Fatalf("rules loaded = %d, want 3", len(cashflow.Rules))
	}
	want := map[string]struct{ applied, changed bool }{
		"subscriptions": {true, true},
		"bill_debit":    {true, true},
		"no_match":      {false, false},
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

func TestRulesScenarioZeroMatchWarning(t *testing.T) {
	s, _ := rulesScenarioSummary(t)
	found := false
	for _, w := range s.Warnings {
		if w.Code == models.CashflowWarningRuleUnmatched {
			found = true
			if !strings.Contains(w.Message, "FAKE UNUSED MARKER") {
				t.Fatalf("warning %q lacks the match text", w.Message)
			}
		}
	}
	if !found {
		t.Fatalf("no %s warning for the unmatched rule", models.CashflowWarningRuleUnmatched)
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
