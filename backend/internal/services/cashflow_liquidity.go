package services

import (
	"context"

	"investments-portfolio-manager/backend/internal/models"
)

// cashflowSnapshotsSQL is completed with one placeholder per configured ticker.
const cashflowSnapshotsSQL = `SELECT snapshot_date, ticker, market_value_brl FROM position_snapshots WHERE ticker IN (`

// cashflowSnapshotRow is one position snapshot for a configured ticker. Market value is in
// BRL as a float because that is how it is stored; it is converted to centavos per row.
type cashflowSnapshotRow struct {
	SnapshotDate   string
	Ticker         string
	MarketValueBRL float64
}

// loadCashflowSnapshots reads the snapshot rows of the configured liquidity tickers.
// Without tickers there is nothing to read.
func (s *Service) loadCashflowSnapshots(ctx context.Context) ([]cashflowSnapshotRow, error) {
	tickers := s.Config.Cashflow.LiquidityTickers
	if len(tickers) == 0 {
		return nil, nil
	}
	placeholders, args := cashflowInScope(tickers)
	rows, err := s.DB.QueryContext(ctx, cashflowSnapshotsSQL+placeholders+")", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []cashflowSnapshotRow
	for rows.Next() {
		var r cashflowSnapshotRow
		if err := rows.Scan(&r.SnapshotDate, &r.Ticker, &r.MarketValueBRL); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// cashflowLiquidityModel is pure. Balance is the configured tickers' total on the latest
// snapshot day. Each month's history value is the total on the last snapshot day on or
// before that month's end, and the current month ends today. Nothing is reconstructed,
// so a month with no earlier snapshot is null.
func cashflowLiquidityModel(rows []cashflowSnapshotRow, tickers []string, reserve, average *int64, today string) models.CashflowLiquidity {
	configured := make(map[string]struct{}, len(tickers))
	for _, t := range tickers {
		configured[t] = struct{}{}
	}
	days := map[string]int64{}
	for _, r := range rows {
		if _, ok := configured[r.Ticker]; !ok {
			continue
		}
		days[r.SnapshotDate] += cashflowCentavos(r.MarketValueBRL)
	}

	out := models.CashflowLiquidity{
		Configured: len(tickers) > 0,
		History:    cashflowLiquidityHistory(days, today),
	}
	// The setting is a configuration value, so it shows even before the first snapshot.
	if reserve != nil && out.Configured {
		setting := *reserve
		out.ReserveSettingCents = &setting
	}
	latest := ""
	for d := range days {
		if d > latest {
			latest = d
		}
	}
	if latest == "" {
		return out
	}
	balance := days[latest]
	out.AsOfDate = &latest
	out.BalanceCents = &balance
	if reserve == nil {
		return out
	}

	// Coverage uses the emergency part only, so it falls when liquidity falls below the setting.
	setting := *reserve
	emergency := min(balance, setting)
	available := max(balance-setting, 0)
	missing := max(setting-balance, 0)
	out.EmergencyReserveCents = &emergency
	out.AvailableCents = &available
	out.MissingCents = &missing
	if average != nil && *average > 0 {
		coverage := float64(emergency) / float64(*average)
		out.CoverageMonths = &coverage
	}
	return out
}

// cashflowLiquidityHistory lists the summary window, ending with the current month, in the
// same order as the months section.
func cashflowLiquidityHistory(days map[string]int64, today string) []models.CashflowLiquidityMonth {
	out := []models.CashflowLiquidityMonth{}
	current := cashflowMonthOf(today)
	if current == "" {
		return out
	}
	start := cashflowAddMonths(current, -(cashflowSummaryWindowMonths - 1))
	for i := range cashflowSummaryWindowMonths {
		month := cashflowAddMonths(start, i)
		end := cashflowLastDay(month)
		if month == current {
			end = today
		}
		m := models.CashflowLiquidityMonth{Month: month}
		if day := cashflowLatestDayOnOrBefore(days, end); day != "" {
			balance := days[day]
			m.BalanceCents = &balance
		}
		out = append(out, m)
	}
	return out
}

// cashflowLatestDayOnOrBefore returns the latest snapshot day that is not after end, or ""
// when there is none. Dates are YYYY-MM-DD, so string order is date order.
func cashflowLatestDayOnOrBefore(days map[string]int64, end string) string {
	best := ""
	for d := range days {
		if d <= end && d > best {
			best = d
		}
	}
	return best
}

// applyCashflowLiquidityOutputs copies the liquidity figures into outputs. The reserve
// fields stay null unless a reserve is set and there is a positive average to measure with.
func applyCashflowLiquidityOutputs(out *models.CashflowOutputs, liq models.CashflowLiquidity, reserve *int64) {
	out.LiquidityBalanceCents = liq.BalanceCents
	if reserve == nil || out.AverageMonthlySpendingCents == nil || *out.AverageMonthlySpendingCents <= 0 {
		return
	}
	setting := *reserve
	out.ReserveSettingCents = &setting
	out.EmergencyReserveCents = liq.EmergencyReserveCents
	out.ReserveCoverageMonths = liq.CoverageMonths
}
