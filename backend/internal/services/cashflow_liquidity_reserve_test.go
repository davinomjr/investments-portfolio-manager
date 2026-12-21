package services

import "testing"

// Fake tickers and values only.

func TestCashflowLiquidityReserveSetWithoutSnapshots(t *testing.T) {
	setting := int64(50000)
	liq := cashflowLiquidityModel(nil, cfLiqTickers, &setting, ptrInt64(cfLiqAverage), cfLiqToday)
	if !liq.Configured {
		t.Fatal("configured = false, want true")
	}
	if got := cfLiqDeref(t, "reserve_setting", liq.ReserveSettingCents); got != 50000 {
		t.Errorf("reserve_setting = %d, want 50000", got)
	}
	for name, v := range map[string]*int64{
		"balance":           liq.BalanceCents,
		"emergency_reserve": liq.EmergencyReserveCents,
		"available":         liq.AvailableCents,
		"missing":           liq.MissingCents,
	} {
		if v != nil {
			t.Errorf("%s = %d, want nil", name, *v)
		}
	}
	if liq.AsOfDate != nil || liq.CoverageMonths != nil {
		t.Errorf("as_of_date = %v, coverage = %v, want nil", liq.AsOfDate, liq.CoverageMonths)
	}
}

func TestCashflowLiquidityNotConfiguredKeepsSettingNull(t *testing.T) {
	setting := int64(50000)
	liq := cashflowLiquidityModel(nil, nil, &setting, ptrInt64(cfLiqAverage), cfLiqToday)
	if liq.Configured || liq.ReserveSettingCents != nil {
		t.Errorf("configured = %v, reserve_setting = %v; want false and nil", liq.Configured, liq.ReserveSettingCents)
	}
}
