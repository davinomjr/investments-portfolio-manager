package cashflowfake

import (
	"context"
	"path/filepath"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/services"
)

const (
	testLiquidityMonths = 12
	testBlankMonths     = 2
)

// liquiditySummary starts the service with exactly the given environment lines,
// read through the same config path the API uses, and returns its summary.
func liquiditySummary(t *testing.T, path string, env []EnvVar) models.CashflowSummary {
	t.Helper()
	for _, e := range env {
		t.Setenv(e.Name, e.Value)
	}
	cashflow, err := config.LoadCashflow()
	if err != nil {
		t.Fatalf("load cashflow env: %v", err)
	}
	database, err := db.OpenSQLite(path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	summary, err := services.New(database, config.Config{DefaultUserID: 1, Cashflow: cashflow}).CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("cashflow summary: %v", err)
	}
	return summary
}

func TestLiquidityHistoryFromFakeData(t *testing.T) {
	path := filepath.Join(t.TempDir(), testDBFile)
	res := testBuild(t, path, testToday())
	liq := liquiditySummary(t, path, res.Env).Liquidity

	if !liq.Configured {
		t.Fatal("liquidity.configured = false, want true")
	}
	if liq.BalanceCents == nil {
		t.Fatal("liquidity.balance_cents = nil, want a value")
	}
	if len(liq.History) != testLiquidityMonths {
		t.Fatalf("history = %d months, want %d", len(liq.History), testLiquidityMonths)
	}
	for i, m := range liq.History {
		if i < testBlankMonths && m.BalanceCents != nil {
			t.Fatalf("history[%d] (%s) = %d, want null: no snapshot yet", i, m.Month, *m.BalanceCents)
		}
		if i >= testBlankMonths && m.BalanceCents == nil {
			t.Fatalf("history[%d] (%s) = null, want a value", i, m.Month)
		}
	}

	if liq.ReserveSettingCents == nil {
		t.Fatal("reserve setting = nil, want the fake target")
	}
	if *liq.ReserveSettingCents != fakeReserveCents {
		t.Fatalf("reserve setting = %d, want %d", *liq.ReserveSettingCents, fakeReserveCents)
	}

	below, atOrAbove := 0, 0
	for _, m := range liq.History {
		if m.BalanceCents == nil {
			continue
		}
		if *m.BalanceCents < fakeReserveCents {
			below++
		} else {
			atOrAbove++
		}
	}
	if below == 0 || atOrAbove == 0 {
		t.Fatalf("months below reserve = %d, at or above = %d; want both kinds", below, atOrAbove)
	}
}

func TestLiquidityWithoutReserve(t *testing.T) {
	path := filepath.Join(t.TempDir(), testDBFile)
	res := testBuild(t, path, testToday())
	summary := liquiditySummary(t, path, res.EnvWithout(EnvReserve))

	if summary.Liquidity.BalanceCents == nil {
		t.Fatal("liquidity.balance_cents = nil, want a value without a reserve")
	}
	if summary.Liquidity.ReserveSettingCents != nil {
		t.Fatalf("reserve setting = %d, want null", *summary.Liquidity.ReserveSettingCents)
	}
	if summary.Liquidity.EmergencyReserveCents != nil {
		t.Fatal("emergency reserve set, want null without a reserve")
	}
	if summary.Outputs.ReserveSettingCents != nil {
		t.Fatal("outputs reserve setting set, want null without a reserve")
	}
}

func TestLiquidityWithoutTickers(t *testing.T) {
	path := filepath.Join(t.TempDir(), testDBFile)
	res := testBuild(t, path, testToday())
	liq := liquiditySummary(t, path, res.EnvWithout(EnvLiquidityTickers)).Liquidity

	if liq.Configured {
		t.Fatal("liquidity.configured = true, want false without tickers")
	}
	if liq.BalanceCents != nil {
		t.Fatalf("liquidity.balance_cents = %d, want null without tickers", *liq.BalanceCents)
	}
}
