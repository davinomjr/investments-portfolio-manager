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

const (
	apiMinAccountsInScope = 2
	apiMonthsWanted       = 12
)

// apiSummaryFromEnv sets the printed lines, loads the config the way
// cmd/api/main.go does and returns the summary of the database at path, read at now.
func apiSummaryFromEnv(t *testing.T, path string, env []EnvVar, scenario Scenario, now time.Time) models.CashflowSummary {
	t.Helper()
	for _, e := range env {
		t.Setenv(e.Name, e.Value)
	}
	cfg := config.Load()
	cashflow, err := config.LoadCashflow()
	if err != nil {
		t.Fatalf("load cashflow env: %v", err)
	}
	cfg.Cashflow = cashflow

	database, err := db.OpenSQLite(path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()
	if err := Apply(context.Background(), database, scenario, now); err != nil {
		t.Fatalf("apply %s: %v", scenario, err)
	}

	svc := services.New(database, cfg)
	svc.SetClock(func() time.Time { return now })
	summary, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("cashflow summary: %v", err)
	}
	return summary
}

// The fixed day is the build day, the Apply time and the service clock, so the current month always holds fake spending.
func TestAPIEnvScopesFakeItems(t *testing.T) {
	path := filepath.Join(t.TempDir(), testDBFile)
	res := testBuild(t, path, testFixedToday)
	now := time.Date(2026, time.November, 10, 12, 0, 0, 0, brt)
	s := apiSummaryFromEnv(t, path, res.Env, ScenarioUnhealthy, now)

	if len(s.Months) != apiMonthsWanted {
		t.Fatalf("months = %d, want %d", len(s.Months), apiMonthsWanted)
	}
	for _, m := range s.Months {
		if m.AccountsInScope < apiMinAccountsInScope {
			t.Fatalf("month %s accounts_in_scope = %d, want at least %d", m.Month, m.AccountsInScope, apiMinAccountsInScope)
		}
	}
	if len(s.ThisMonth.Categories) == 0 {
		t.Fatal("this_month.categories is empty, want fake spending")
	}
	if !s.Status.Failed {
		t.Fatal("status.failed = false, want true")
	}
	found := false
	for _, item := range s.Status.UnhealthyItems {
		if item.Name == fakeBankName {
			found = true
		}
	}
	if !found {
		t.Fatalf("status.unhealthy_items = %+v, want an item named %q", s.Status.UnhealthyItems, fakeBankName)
	}
}

func TestAPIEnvHealthyHasNoConfigWarnings(t *testing.T) {
	path := filepath.Join(t.TempDir(), testDBFile)
	res := testBuild(t, path, testToday())
	s := apiSummaryFromEnv(t, path, res.Env, ScenarioHealthy, time.Now())

	if len(s.Warnings) != 0 {
		t.Fatalf("warnings = %+v, want none", s.Warnings)
	}
	if s.InvestedUnreliable {
		t.Fatal("invested_unreliable = true, want false")
	}
}

func TestAPIEnvOptionalLinesDropOnlyTheirOwn(t *testing.T) {
	path := filepath.Join(t.TempDir(), testDBFile)
	res := testBuild(t, path, testToday())

	cases := []struct {
		name        string
		noReserve   bool
		noLiquidity bool
		dropped     string
		kept        string
	}{
		{name: "no-reserve", noReserve: true, dropped: envReserve, kept: envLiquidityTickers},
		{name: "no-liquidity", noLiquidity: true, dropped: envLiquidityTickers, kept: envReserve},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			env := res.EnvOmitting(tt.noReserve, tt.noLiquidity)
			if len(env) != len(res.Env)-1 {
				t.Fatalf("dropped %d lines, want 1", len(res.Env)-len(env))
			}
			get := envGetter(env)
			if get(tt.dropped) != "" {
				t.Fatalf("%s still set, want dropped", tt.dropped)
			}
			if get(tt.kept) == "" {
				t.Fatalf("%s dropped, want kept", tt.kept)
			}
			if get(envItemIDs) == "" {
				t.Fatalf("%s dropped, want kept", envItemIDs)
			}
		})
	}
}
