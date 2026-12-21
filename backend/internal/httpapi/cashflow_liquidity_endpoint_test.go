package httpapi

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/services"
)

// GET /cashflow/summary carries a liquidity object. Fake data only.

const (
	cfLiqHTTPTickerA     = "FAKEA11"
	cfLiqHTTPTickerOther = "FAKEX11"
	cfLiqHTTPWindow      = 12
	cfLiqHTTPBalanceSQL  = `INSERT INTO position_snapshots(snapshot_date, ticker, asset_type, currency, quantity, avg_price, last_price, cost_basis_brl, market_value_brl, quote_status, captured_at) VALUES (?, ?, 'FAKE', 'BRL', 1, 1, 1, 1, ?, 'ok', '2026-01-01T00:00:00Z')`
)

func newLiquidityHandler(database *sql.DB, tickers []string, reserve *int64) http.Handler {
	cfg := config.Config{
		DefaultUserID: 1,
		AuthJWTSecret: testJWTSecret,
		AuthJWTExpiry: time.Hour,
		CORSOrigins:   []string{"http://localhost:3000"},
		PluggyItemIDs: []string{cashflowHTTPItem},
		Cashflow: config.CashflowConfig{
			LiquidityTickers: tickers,
			ReserveCents:     reserve,
		},
	}
	return New(services.New(database, cfg), cfg)
}

// seedLiquidityToday writes one configured row worth 700.00 and one unconfigured row on the
// current BRT day, so the balance is 70000 centavos whatever month it is.
func seedLiquidityToday(t *testing.T, database *sql.DB) string {
	t.Helper()
	day := time.Now().In(cashflowHTTPBRT).Format(cashflowHTTPDateLayout)
	if _, err := database.Exec(cfLiqHTTPBalanceSQL, day, cfLiqHTTPTickerA, 700.0); err != nil {
		t.Fatalf("seed configured snapshot: %v", err)
	}
	if _, err := database.Exec(cfLiqHTTPBalanceSQL, day, cfLiqHTTPTickerOther, 999.0); err != nil {
		t.Fatalf("seed unconfigured snapshot: %v", err)
	}
	return day
}

func decodeLiquidity(t *testing.T, body []byte) (map[string]json.RawMessage, map[string]json.RawMessage, map[string]json.RawMessage) {
	t.Helper()
	var top, liq, outputs map[string]json.RawMessage
	if err := json.Unmarshal(body, &top); err != nil {
		t.Fatalf("decode top level: %v", err)
	}
	if err := json.Unmarshal(top["liquidity"], &liq); err != nil {
		t.Fatalf("liquidity is not an object: %v", err)
	}
	if err := json.Unmarshal(top["outputs"], &outputs); err != nil {
		t.Fatalf("decode outputs: %v", err)
	}
	return top, liq, outputs
}

func TestCashflowSummaryLiquidityKeysAndValues(t *testing.T) {
	database := newTestDB(t)
	day := seedLiquidityToday(t, database)
	reserve := int64(50000)

	rec := getCashflowSummary(t, newLiquidityHandler(database, []string{cfLiqHTTPTickerA}, &reserve), true)
	summary := cashflowSummaryOK(t, rec)
	_, liq, outputs := decodeLiquidity(t, rec.Body.Bytes())

	for _, k := range []string{"configured", "as_of_date", "balance_cents", "reserve_setting_cents", "emergency_reserve_cents", "available_cents", "missing_cents", "coverage_months", "history"} {
		if _, ok := liq[k]; !ok {
			t.Errorf("liquidity lacks key %q", k)
		}
	}
	for _, k := range []string{"liquidity_balance_cents", "reserve_setting_cents", "emergency_reserve_cents", "reserve_coverage_months"} {
		if _, ok := outputs[k]; !ok {
			t.Errorf("outputs lacks key %q", k)
		}
	}
	if !summary.Liquidity.Configured {
		t.Error("configured = false, want true")
	}
	if summary.Liquidity.AsOfDate == nil || *summary.Liquidity.AsOfDate != day {
		t.Errorf("as_of_date = %v, want %s", summary.Liquidity.AsOfDate, day)
	}
	if summary.Liquidity.BalanceCents == nil || *summary.Liquidity.BalanceCents != 70000 {
		t.Errorf("balance_cents = %v, want 70000", summary.Liquidity.BalanceCents)
	}
	if summary.Liquidity.EmergencyReserveCents == nil || *summary.Liquidity.EmergencyReserveCents != 50000 {
		t.Errorf("emergency_reserve_cents = %v, want 50000", summary.Liquidity.EmergencyReserveCents)
	}
	if summary.Liquidity.AvailableCents == nil || *summary.Liquidity.AvailableCents != 20000 {
		t.Errorf("available_cents = %v, want 20000", summary.Liquidity.AvailableCents)
	}
	if summary.Liquidity.CoverageMonths != nil {
		t.Errorf("coverage_months = %v, want null without a full month", *summary.Liquidity.CoverageMonths)
	}
	if len(summary.Liquidity.History) != cfLiqHTTPWindow {
		t.Fatalf("history has %d entries, want %d", len(summary.Liquidity.History), cfLiqHTTPWindow)
	}
	if last := summary.Liquidity.History[cfLiqHTTPWindow-1].Month; last != summary.Months[len(summary.Months)-1].Month {
		t.Errorf("last history month = %q, want the current month %q", last, summary.Months[len(summary.Months)-1].Month)
	}
	if summary.Outputs.LiquidityBalanceCents == nil || *summary.Outputs.LiquidityBalanceCents != 70000 {
		t.Errorf("outputs liquidity_balance_cents = %v, want 70000", summary.Outputs.LiquidityBalanceCents)
	}
	if summary.Outputs.ReserveSettingCents != nil {
		t.Errorf("outputs reserve_setting_cents = %d, want null without a full month", *summary.Outputs.ReserveSettingCents)
	}
}

func TestCashflowSummaryLiquidityNullsWithoutReserveOrTickers(t *testing.T) {
	cases := []struct {
		name    string
		tickers []string
		reserve *int64
		wantCfg bool
	}{
		{name: "reserve absent", tickers: []string{cfLiqHTTPTickerA}, reserve: nil, wantCfg: true},
		{name: "tickers absent", tickers: nil, reserve: nil, wantCfg: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			database := newTestDB(t)
			seedLiquidityToday(t, database)

			rec := getCashflowSummary(t, newLiquidityHandler(database, tc.tickers, tc.reserve), true)
			summary := cashflowSummaryOK(t, rec)
			_, liq, outputs := decodeLiquidity(t, rec.Body.Bytes())

			if summary.Liquidity.Configured != tc.wantCfg {
				t.Errorf("configured = %v, want %v", summary.Liquidity.Configured, tc.wantCfg)
			}
			for _, k := range []string{"reserve_setting_cents", "emergency_reserve_cents", "available_cents", "missing_cents", "coverage_months"} {
				if v, ok := liq[k]; !ok || string(v) != "null" {
					t.Errorf("liquidity %q = %s (present %v), want null", k, v, ok)
				}
			}
			for _, k := range []string{"reserve_setting_cents", "emergency_reserve_cents", "reserve_coverage_months"} {
				if v, ok := outputs[k]; !ok || string(v) != "null" {
					t.Errorf("outputs %q = %s (present %v), want null", k, v, ok)
				}
			}
			if !tc.wantCfg {
				if v := string(liq["balance_cents"]); v != "null" {
					t.Errorf("liquidity balance_cents = %s, want null", v)
				}
				if v := string(outputs["liquidity_balance_cents"]); v != "null" {
					t.Errorf("outputs liquidity_balance_cents = %s, want null", v)
				}
			}
			if len(summary.Liquidity.History) != cfLiqHTTPWindow {
				t.Errorf("history has %d entries, want %d", len(summary.Liquidity.History), cfLiqHTTPWindow)
			}
		})
	}
}
