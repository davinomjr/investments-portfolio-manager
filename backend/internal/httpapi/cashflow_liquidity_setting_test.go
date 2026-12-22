package httpapi

import (
	"encoding/json"
	"testing"
)

// GET /cashflow/summary with tickers configured, no snapshot yet and a reserve set. Fake data only.

func TestCashflowSummaryLiquiditySettingWithoutSnapshots(t *testing.T) {
	database := newTestDB(t)
	reserve := int64(50000)

	rec := getCashflowSummary(t, newLiquidityHandler(database, []string{cfLiqHTTPTickerA}, &reserve), true)
	cashflowSummaryOK(t, rec)

	var top map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &top); err != nil {
		t.Fatalf("decode top level: %v", err)
	}
	var liq map[string]json.RawMessage
	if err := json.Unmarshal(top["liquidity"], &liq); err != nil {
		t.Fatalf("liquidity is not an object: %v", err)
	}
	if string(liq["configured"]) != "true" {
		t.Errorf("configured = %s, want true", liq["configured"])
	}
	if string(liq["reserve_setting_cents"]) != "50000" {
		t.Errorf("reserve_setting_cents = %s, want 50000", liq["reserve_setting_cents"])
	}
	for _, k := range []string{"as_of_date", "balance_cents", "emergency_reserve_cents", "available_cents", "missing_cents", "coverage_months"} {
		if v := string(liq[k]); v != "null" {
			t.Errorf("%s = %s, want null without a snapshot", k, v)
		}
	}
}
