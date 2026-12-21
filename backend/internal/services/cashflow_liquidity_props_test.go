package services

import (
	"math/rand"
	"testing"
)

// Fake ticker and values only. The fixed seed keeps the 200 pairs reproducible.

const (
	cfLiqPropSeed  = 20260621
	cfLiqPropPairs = 200
	cfLiqPropMax   = 10000000 // centavos, so balances and settings span R$0 to R$100000
)

func TestCashflowLiquidityReserveIdentitiesProperty(t *testing.T) {
	rng := rand.New(rand.NewSource(cfLiqPropSeed))
	for i := range cfLiqPropPairs {
		balance := rng.Int63n(cfLiqPropMax + 1)
		setting := rng.Int63n(cfLiqPropMax) + 1
		rows := []cashflowSnapshotRow{cfLiqRow("2026-12-18", cfLiqTickerA, float64(balance)/100)}
		liq := cashflowLiquidityModel(rows, cfLiqTickers, &setting, ptrInt64(cfLiqAverage), cfLiqToday)

		got := cfLiqDeref(t, "balance", liq.BalanceCents)
		if got != balance {
			t.Fatalf("pair %d: balance = %d, want %d", i, got, balance)
		}
		emergency := cfLiqDeref(t, "emergency", liq.EmergencyReserveCents)
		available := cfLiqDeref(t, "available", liq.AvailableCents)
		missing := cfLiqDeref(t, "missing", liq.MissingCents)
		if balance >= setting {
			if emergency+available != balance {
				t.Fatalf("pair %d (balance %d, setting %d): emergency %d + available %d != balance", i, balance, setting, emergency, available)
			}
			if missing != 0 {
				t.Fatalf("pair %d (balance %d, setting %d): missing = %d, want 0", i, balance, setting, missing)
			}
		} else {
			if emergency+missing != setting {
				t.Fatalf("pair %d (balance %d, setting %d): emergency %d + missing %d != setting", i, balance, setting, emergency, missing)
			}
			if available != 0 {
				t.Fatalf("pair %d (balance %d, setting %d): available = %d, want 0", i, balance, setting, available)
			}
		}
	}
}
