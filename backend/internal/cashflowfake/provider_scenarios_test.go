package cashflowfake

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/services"
)

// providerScenarioSummary builds the database, applies a provider scenario and reads the summary the API would
// serve with the scenario's environment.
func providerScenarioSummary(t *testing.T, s Scenario) models.CashflowSummary {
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
	if err := Apply(context.Background(), database, s, now); err != nil {
		t.Fatalf("apply %s: %v", s, err)
	}
	cashflow, err := config.LoadCashflowFrom(envGetter(EnvFor(res, s, false, false)))
	if err != nil {
		t.Fatalf("load cashflow env: %v", err)
	}
	ids := buildConfig().PluggyItemIDs
	if providerScenario(s) {
		ids = append(ids, fakeItemProvider)
	}
	cfg := config.Config{DefaultUserID: 1, PluggyItemIDs: ids, Cashflow: cashflow}
	summary, err := services.New(database, cfg).CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("cashflow summary %s: %v", s, err)
	}
	return summary
}

// warningCount returns the count of the warning with code, and whether it is present.
func warningCount(s models.CashflowSummary, code models.CashflowWarningCode) (int, bool) {
	for _, w := range s.Warnings {
		if w.Code != code {
			continue
		}
		if w.Count == nil {
			return 0, true
		}
		return *w.Count, true
	}
	return 0, false
}

// providerSeededRows are the ids a scenario with provider rows seeds, in id order.
var providerSeededRows = []string{"fake-tx-provider-broker", "fake-tx-provider-in", "fake-tx-provider-rsu"}

// providerScenarioRowIDs returns the ids of the stored provider rows after the scenario is applied. A scenario
// that seeds nothing returns nil, so a scenario that adds no rows fails the comparison.
func providerScenarioRowIDs(t *testing.T, s Scenario) []string {
	t.Helper()
	path := filepath.Join(t.TempDir(), testDBFile)
	testBuild(t, path, testToday())
	database, err := db.OpenSQLite(path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()
	now, err := ParseToday(testToday())
	if err != nil {
		t.Fatalf("parse today: %v", err)
	}
	if err := Apply(context.Background(), database, s, now); err != nil {
		t.Fatalf("apply %s: %v", s, err)
	}
	rows, err := database.Query(`SELECT id FROM transactions WHERE id LIKE 'fake-tx-provider-%' ORDER BY id`)
	if err != nil {
		t.Fatalf("read provider rows: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan provider row: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("provider rows: %v", err)
	}
	return ids
}

func TestProviderScenarioStates(t *testing.T) {
	tests := []struct {
		name      string
		scenario  Scenario
		rows      []string // provider rows the scenario seeds; nil when it seeds none
		notReady  bool
		rateCount int // provider_rate_missing count; 0 means absent
		double    int // provider_double_count count; 0 means absent
	}{
		{name: "off is the baseline", scenario: ScenarioProviderOff},
		{name: "not ready", scenario: ScenarioProviderNotReady, notReady: true},
		{name: "ready", scenario: ScenarioProviderReady, rows: providerSeededRows},
		{name: "missing rate", scenario: ScenarioProviderMissingRate, rows: providerSeededRows, rateCount: 2},
		{name: "warned edit", scenario: ScenarioProviderWarned, rows: providerSeededRows, double: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := providerScenarioRowIDs(t, tt.scenario); !slices.Equal(got, tt.rows) {
				t.Errorf("provider rows = %v, want %v", got, tt.rows)
			}
			s := providerScenarioSummary(t, tt.scenario)
			if _, notReady := warningCount(s, models.CashflowWarningProviderNotReady); notReady != tt.notReady {
				t.Errorf("not-ready warning present = %v, want %v", notReady, tt.notReady)
			}
			n, rate := warningCount(s, models.CashflowWarningProviderRateMissing)
			if rate != (tt.rateCount > 0) || n != tt.rateCount {
				t.Errorf("rate-missing warning = (%d, %v), want count %d", n, rate, tt.rateCount)
			}
			n, double := warningCount(s, models.CashflowWarningProviderDoubleCount)
			if double != (tt.double > 0) || n != tt.double {
				t.Errorf("double-count warning = (%d, %v), want count %d", n, double, tt.double)
			}
		})
	}
}

func TestProviderEnvOnlyForProviderScenarios(t *testing.T) {
	for _, s := range []Scenario{ScenarioHealthy, ScenarioRules, ScenarioInvested, ScenarioProviderOff} {
		if env := ProviderEnv(s); env != nil {
			t.Fatalf("ProviderEnv(%s) = %v, want nil", s, env)
		}
	}
	for _, s := range []Scenario{ScenarioProviderNotReady, ScenarioProviderReady, ScenarioProviderMissingRate, ScenarioProviderWarned} {
		if env := ProviderEnv(s); len(env) != 4 {
			t.Fatalf("ProviderEnv(%s) has %d settings, want 4", s, len(env))
		}
	}
}
