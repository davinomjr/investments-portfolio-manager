package services

import (
	"context"
	"strconv"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/models"
)

// Fake tickers and values only.

const (
	cfLiqTickerA = "FAKEA11"
	cfLiqTickerB = "FAKEB11"
	cfLiqOther   = "FAKEX11"
	cfLiqToday   = "2026-12-21"
	cfLiqCurrent = "2026-12"
	cfLiqAverage = 10000
	cfLiqClock   = "2026-12-21T12:00:00Z"
	cfLiqSeedSQL = `INSERT INTO position_snapshots(snapshot_date, ticker, asset_type, currency, quantity, avg_price, last_price, cost_basis_brl, market_value_brl, quote_status, captured_at) VALUES (?, ?, 'FAKE', 'BRL', 1, 1, 1, 1, ?, 'ok', '2026-01-01T00:00:00Z')`
)

var cfLiqTickers = []string{cfLiqTickerA, cfLiqTickerB}

func cfLiqRow(date, ticker string, value float64) cashflowSnapshotRow {
	return cashflowSnapshotRow{SnapshotDate: date, Ticker: ticker, MarketValueBRL: value}
}

// cfLiqBaseRows gives a balance of 70000 centavos on 2026-12-18 across both fake tickers.
func cfLiqBaseRows() []cashflowSnapshotRow {
	return []cashflowSnapshotRow{
		cfLiqRow("2026-12-18", cfLiqTickerA, 500),
		cfLiqRow("2026-12-18", cfLiqTickerB, 200),
	}
}

// cfLiqValue formats an optional centavo value for failure messages.
func cfLiqValue(v *int64) string {
	if v == nil {
		return "nil"
	}
	return strconv.FormatInt(*v, 10)
}

func cfLiqDeref(t *testing.T, name string, v *int64) int64 {
	t.Helper()
	if v == nil {
		t.Fatalf("%s is nil", name)
	}
	return *v
}

func TestCashflowLiquidityIdentities(t *testing.T) {
	cases := []struct {
		name                                      string
		setting                                   int64
		wantEmergency, wantAvailable, wantMissing int64
	}{
		{name: "liquidity above setting", setting: 50000, wantEmergency: 50000, wantAvailable: 20000, wantMissing: 0},
		{name: "liquidity equal to setting", setting: 70000, wantEmergency: 70000, wantAvailable: 0, wantMissing: 0},
		{name: "liquidity below setting", setting: 100000, wantEmergency: 70000, wantAvailable: 0, wantMissing: 30000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setting := tc.setting
			liq := cashflowLiquidityModel(cfLiqBaseRows(), cfLiqTickers, &setting, ptrInt64(cfLiqAverage), cfLiqToday)
			balance := cfLiqDeref(t, "balance", liq.BalanceCents)
			emergency := cfLiqDeref(t, "emergency", liq.EmergencyReserveCents)
			available := cfLiqDeref(t, "available", liq.AvailableCents)
			missing := cfLiqDeref(t, "missing", liq.MissingCents)
			if emergency != tc.wantEmergency || available != tc.wantAvailable || missing != tc.wantMissing {
				t.Fatalf("emergency/available/missing = %d/%d/%d, want %d/%d/%d",
					emergency, available, missing, tc.wantEmergency, tc.wantAvailable, tc.wantMissing)
			}
			if balance >= setting {
				if emergency+available != balance {
					t.Errorf("emergency %d + available %d != balance %d", emergency, available, balance)
				}
			} else if emergency+missing != setting {
				t.Errorf("emergency %d + missing %d != setting %d", emergency, missing, setting)
			}
		})
	}
}

func TestCashflowLiquidityReserveAbsentKeepsBalance(t *testing.T) {
	liq := cashflowLiquidityModel(cfLiqBaseRows(), cfLiqTickers, nil, ptrInt64(cfLiqAverage), cfLiqToday)
	if !liq.Configured {
		t.Fatal("configured = false, want true")
	}
	if got := cfLiqDeref(t, "balance", liq.BalanceCents); got != 70000 {
		t.Errorf("balance = %d, want 70000", got)
	}
	for name, v := range map[string]*int64{
		"reserve_setting":   liq.ReserveSettingCents,
		"emergency_reserve": liq.EmergencyReserveCents,
		"available":         liq.AvailableCents,
		"missing":           liq.MissingCents,
	} {
		if v != nil {
			t.Errorf("%s = %d, want nil", name, *v)
		}
	}
	if liq.CoverageMonths != nil {
		t.Errorf("coverage_months = %v, want nil", *liq.CoverageMonths)
	}
}

func TestCashflowLiquidityOutputsReserveGating(t *testing.T) {
	setting := int64(50000)
	cases := []struct {
		name    string
		reserve *int64
		average *int64
		want    bool
	}{
		{name: "reserve and average", reserve: &setting, average: ptrInt64(cfLiqAverage), want: true},
		{name: "reserve without full month", reserve: &setting, average: nil, want: false},
		{name: "reserve with zero average", reserve: &setting, average: ptrInt64(0), want: false},
		{name: "reserve with negative average", reserve: &setting, average: ptrInt64(-cfLiqAverage), want: false},
		{name: "no reserve", reserve: nil, average: ptrInt64(cfLiqAverage), want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			liq := cashflowLiquidityModel(cfLiqBaseRows(), cfLiqTickers, tc.reserve, tc.average, cfLiqToday)
			out := models.CashflowOutputs{AverageMonthlySpendingCents: tc.average}
			applyCashflowLiquidityOutputs(&out, liq, tc.reserve)
			if got := cfLiqDeref(t, "liquidity_balance", out.LiquidityBalanceCents); got != 70000 {
				t.Errorf("liquidity_balance = %d, want 70000", got)
			}
			if tc.want {
				if out.ReserveSettingCents == nil || out.EmergencyReserveCents == nil || out.ReserveCoverageMonths == nil {
					t.Fatalf("reserve outputs = %v/%v/%v, want all set",
						out.ReserveSettingCents, out.EmergencyReserveCents, out.ReserveCoverageMonths)
				}
				return
			}
			if out.ReserveSettingCents != nil || out.EmergencyReserveCents != nil || out.ReserveCoverageMonths != nil {
				t.Errorf("reserve outputs set, want nil")
			}
		})
	}
}

func TestCashflowLiquidityNotConfigured(t *testing.T) {
	setting := int64(50000)
	rows := []cashflowSnapshotRow{cfLiqRow("2026-12-18", cfLiqOther, 999)}
	cases := []struct {
		name    string
		tickers []string
		rows    []cashflowSnapshotRow
	}{
		{name: "no tickers configured", tickers: nil, rows: rows},
		{name: "tickers configured but no snapshots", tickers: cfLiqTickers, rows: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			liq := cashflowLiquidityModel(tc.rows, tc.tickers, &setting, ptrInt64(cfLiqAverage), cfLiqToday)
			if liq.Configured != (len(tc.tickers) > 0) {
				t.Errorf("configured = %v, want %v", liq.Configured, len(tc.tickers) > 0)
			}
			if liq.BalanceCents != nil || liq.AsOfDate != nil || liq.EmergencyReserveCents != nil || liq.CoverageMonths != nil {
				t.Errorf("balance/as_of/emergency/coverage not all nil: %+v", liq)
			}
			if len(liq.History) != cashflowSummaryWindowMonths {
				t.Fatalf("history has %d entries, want %d", len(liq.History), cashflowSummaryWindowMonths)
			}
			for _, h := range liq.History {
				if h.BalanceCents != nil {
					t.Errorf("history %s = %d, want nil", h.Month, *h.BalanceCents)
				}
			}
		})
	}
}

func TestCashflowLiquidityCoverageUsesEmergencyReserve(t *testing.T) {
	cases := []struct {
		name    string
		rows    []cashflowSnapshotRow
		setting int64
		average *int64
		want    *float64
	}{
		{name: "liquidity half the setting", rows: []cashflowSnapshotRow{cfLiqRow("2026-12-18", cfLiqTickerA, 500)}, setting: 100000, average: ptrInt64(cfLiqAverage), want: ptrFloat(5)},
		{name: "liquidity equal to setting", rows: []cashflowSnapshotRow{cfLiqRow("2026-12-18", cfLiqTickerA, 1000)}, setting: 100000, average: ptrInt64(cfLiqAverage), want: ptrFloat(10)},
		{name: "liquidity above setting caps at setting", rows: []cashflowSnapshotRow{cfLiqRow("2026-12-18", cfLiqTickerA, 2000)}, setting: 100000, average: ptrInt64(cfLiqAverage), want: ptrFloat(10)},
		{name: "zero average", rows: cfLiqBaseRows(), setting: 50000, average: ptrInt64(0), want: nil},
		{name: "negative average", rows: cfLiqBaseRows(), setting: 50000, average: ptrInt64(-cfLiqAverage), want: nil},
		{name: "no full month", rows: cfLiqBaseRows(), setting: 50000, average: nil, want: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setting := tc.setting
			liq := cashflowLiquidityModel(tc.rows, cfLiqTickers, &setting, tc.average, cfLiqToday)
			switch {
			case tc.want == nil && liq.CoverageMonths != nil:
				t.Errorf("coverage = %v, want nil", *liq.CoverageMonths)
			case tc.want != nil && liq.CoverageMonths == nil:
				t.Errorf("coverage = nil, want %v", *tc.want)
			case tc.want != nil && *liq.CoverageMonths != *tc.want:
				t.Errorf("coverage = %v, want %v", *liq.CoverageMonths, *tc.want)
			}
		})
	}
}

func TestCashflowLiquidityHistoryPicksLastDayOnOrBeforeMonthEnd(t *testing.T) {
	rows := []cashflowSnapshotRow{
		cfLiqRow("2026-03-05", cfLiqTickerA, 100),
		cfLiqRow("2026-03-20", cfLiqTickerA, 150),
		cfLiqRow("2026-03-20", cfLiqTickerB, 50),
		cfLiqRow("2026-03-25", cfLiqOther, 999),
		cfLiqRow("2026-04-02", cfLiqTickerA, 210),
		cfLiqRow("2026-12-18", cfLiqTickerA, 400),
	}
	liq := cashflowLiquidityModel(rows, cfLiqTickers, nil, nil, cfLiqToday)
	if len(liq.History) != cashflowSummaryWindowMonths {
		t.Fatalf("history has %d entries, want %d", len(liq.History), cashflowSummaryWindowMonths)
	}
	if last := liq.History[len(liq.History)-1].Month; last != cfLiqCurrent {
		t.Errorf("last history month = %q, want %q", last, cfLiqCurrent)
	}
	want := map[string]*int64{
		"2026-01": nil,
		"2026-02": nil,
		"2026-03": ptrInt64(20000),
		"2026-04": ptrInt64(21000),
		"2026-05": ptrInt64(21000),
		"2026-11": ptrInt64(21000),
		"2026-12": ptrInt64(40000),
	}
	got := map[string]*int64{}
	for _, h := range liq.History {
		got[h.Month] = h.BalanceCents
	}
	for month, w := range want {
		g := got[month]
		switch {
		case w == nil && g != nil:
			t.Errorf("history %s = %d, want nil", month, *g)
		case w != nil && (g == nil || *g != *w):
			t.Errorf("history %s = %s, want %d", month, cfLiqValue(g), *w)
		}
	}
	if liq.AsOfDate == nil || *liq.AsOfDate != "2026-12-18" {
		t.Errorf("as_of_date = %v, want 2026-12-18", liq.AsOfDate)
	}
}

func TestCashflowLiquidityCentavoRoundingPerRow(t *testing.T) {
	rows := []cashflowSnapshotRow{
		cfLiqRow("2026-12-18", cfLiqTickerA, 0.005),
		cfLiqRow("2026-12-18", cfLiqTickerB, 0.005),
	}
	liq := cashflowLiquidityModel(rows, cfLiqTickers, nil, nil, cfLiqToday)
	if got := cfLiqDeref(t, "balance", liq.BalanceCents); got != 2 {
		t.Errorf("balance = %d, want 2 (each row rounds to a centavo before summing)", got)
	}
	one := cashflowLiquidityModel([]cashflowSnapshotRow{cfLiqRow("2026-12-18", cfLiqTickerA, 1.005)}, cfLiqTickers, nil, nil, cfLiqToday)
	if got := cfLiqDeref(t, "balance", one.BalanceCents); got != 101 {
		t.Errorf("balance = %d, want 101", got)
	}
}

func TestCashflowSummaryLiquidityFromSnapshots(t *testing.T) {
	svc := newTestServiceWithConfig(t, config.Config{
		DefaultUserID: 1,
		Cashflow: config.CashflowConfig{
			LiquidityTickers: cfLiqTickers,
			ReserveCents:     ptrInt64(50000),
		},
	})
	clock, err := time.Parse(time.RFC3339, cfLiqClock)
	if err != nil {
		t.Fatalf("parse clock: %v", err)
	}
	txWindowClock(svc, clock)
	seedCfLiqSnapshot(t, svc, "2026-12-18", cfLiqTickerA, 400)
	seedCfLiqSnapshot(t, svc, "2026-12-18", cfLiqOther, 999)

	summary, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	if got := cfLiqDeref(t, "liquidity.balance", summary.Liquidity.BalanceCents); got != 40000 {
		t.Errorf("liquidity balance = %d, want 40000 (unconfigured ticker must be ignored)", got)
	}
	if got := cfLiqDeref(t, "outputs.liquidity_balance", summary.Outputs.LiquidityBalanceCents); got != 40000 {
		t.Errorf("outputs liquidity balance = %d, want 40000", got)
	}
	if got := cfLiqDeref(t, "liquidity.reserve_setting", summary.Liquidity.ReserveSettingCents); got != 50000 {
		t.Errorf("liquidity reserve setting = %d, want 50000", got)
	}
	if summary.Outputs.ReserveSettingCents != nil {
		t.Errorf("outputs reserve setting = %d, want nil without a full month", *summary.Outputs.ReserveSettingCents)
	}
}

func seedCfLiqSnapshot(t *testing.T, s *Service, date, ticker string, value float64) {
	t.Helper()
	if _, err := s.DB.Exec(cfLiqSeedSQL, date, ticker, value); err != nil {
		t.Fatalf("seed snapshot %s %s: %v", date, ticker, err)
	}
}
