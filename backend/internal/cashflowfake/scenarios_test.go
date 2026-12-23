package cashflowfake

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/services"
)

const testJobCountSQL = `SELECT COUNT(*) FROM import_jobs`

// scenarioStatus builds a database, applies the scenario and reads the
// cash flow status the summary reports for it.
func scenarioStatus(t *testing.T, scenario Scenario) models.CashflowStatus {
	t.Helper()
	path := filepath.Join(t.TempDir(), testDBFile)
	res := testBuild(t, path, testToday())
	database, err := db.OpenSQLite(path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	// The summary reads the real clock, so a job stamped at midnight would
	// fall outside its running window. The stamps must use the real time.
	if err := Apply(context.Background(), database, scenario, time.Now()); err != nil {
		t.Fatalf("apply %s: %v", scenario, err)
	}
	cashflow, err := config.LoadCashflowFrom(envGetter(res.Env))
	if err != nil {
		t.Fatalf("load cashflow env: %v", err)
	}
	cfg := config.Config{DefaultUserID: 1, PluggyItemIDs: buildConfig().PluggyItemIDs, Cashflow: cashflow}
	summary, err := services.New(database, cfg).CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("cashflow summary: %v", err)
	}
	return summary.Status
}

func TestApplyScenarioStatus(t *testing.T) {
	tests := []struct {
		name     string
		scenario Scenario
		check    func(t *testing.T, s models.CashflowStatus)
	}{
		{name: "healthy", scenario: ScenarioHealthy, check: func(t *testing.T, s models.CashflowStatus) {
			if s.Syncing || s.Stale || s.Failed {
				t.Fatalf("syncing=%v stale=%v failed=%v, want all false", s.Syncing, s.Stale, s.Failed)
			}
			if len(s.UnhealthyItems) != 0 {
				t.Fatalf("unhealthy_items = %+v, want none", s.UnhealthyItems)
			}
		}},
		{name: "failed", scenario: ScenarioFailed, check: func(t *testing.T, s models.CashflowStatus) {
			if !s.Failed {
				t.Fatalf("failed = false, want true")
			}
			if s.LastTerminal == nil || s.LastTerminal.Status != jobFailed {
				t.Fatalf("last_terminal = %+v, want status %q", s.LastTerminal, jobFailed)
			}
		}},
		{name: "running", scenario: ScenarioRunning, check: func(t *testing.T, s models.CashflowStatus) {
			if !s.Syncing {
				t.Fatalf("syncing = false, want true")
			}
			if s.LastTerminal == nil || s.LastTerminal.Status != jobCompleted {
				t.Fatalf("last_terminal = %+v, want status %q", s.LastTerminal, jobCompleted)
			}
		}},
		{name: "stale", scenario: ScenarioStale, check: func(t *testing.T, s models.CashflowStatus) {
			if !s.Stale {
				t.Fatalf("stale = false, want true")
			}
		}},
		{name: "unhealthy", scenario: ScenarioUnhealthy, check: func(t *testing.T, s models.CashflowStatus) {
			if len(s.UnhealthyItems) != 1 || s.UnhealthyItems[0].Name != fakeBankName {
				t.Fatalf("unhealthy_items = %+v, want one item named %q", s.UnhealthyItems, fakeBankName)
			}
			if !s.Failed {
				t.Fatalf("failed = false, want true (a unit with a login error fails its sync)")
			}
		}},
		{name: "item-only", scenario: ScenarioItemOnly, check: func(t *testing.T, s models.CashflowStatus) {
			if s.Failed {
				t.Fatalf("failed = true, want false (the accounts job completed)")
			}
			if s.Stale {
				t.Fatalf("stale = true, want false (the accounts job is fresh)")
			}
			if len(s.UnhealthyItems) != 1 || s.UnhealthyItems[0].Name != fakeBankName {
				t.Fatalf("unhealthy_items = %+v, want one item named %q", s.UnhealthyItems, fakeBankName)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.check(t, scenarioStatus(t, tt.scenario))
		})
	}
}

func TestApplyUnknownScenarioChangesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), testDBFile)
	testBuild(t, path, testToday())
	database, err := db.OpenSQLite(path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	count := func() int {
		var n int
		if err := database.QueryRow(testJobCountSQL).Scan(&n); err != nil {
			t.Fatalf("count jobs: %v", err)
		}
		return n
	}
	before := count()
	err = Apply(context.Background(), database, Scenario("bogus"), time.Now())
	if err == nil || err.Error() != errUnknownScenario {
		t.Fatalf("error = %v, want %q", err, errUnknownScenario)
	}
	if after := count(); after != before {
		t.Fatalf("job rows = %d, want %d", after, before)
	}
}

func TestApplyRecoversPanic(t *testing.T) {
	// A nil database makes the first write panic. Apply must return the
	// fixed error instead of letting the panic reach the command.
	day, err := ParseToday(testFixedToday)
	if err != nil {
		t.Fatalf("parse today: %v", err)
	}
	err = Apply(context.Background(), nil, ScenarioFailed, day)
	if err == nil || err.Error() != errApplyFailed {
		t.Fatalf("error = %v, want %q", err, errApplyFailed)
	}
}

func TestParseScenario(t *testing.T) {
	if _, err := ParseScenario("bogus"); err == nil || err.Error() != errUnknownScenario {
		t.Fatalf("error = %v, want %q", err, errUnknownScenario)
	}
	got, err := ParseScenario(string(ScenarioStale))
	if err != nil || got != ScenarioStale {
		t.Fatalf("got %q, %v; want %q", got, err, ScenarioStale)
	}
}
