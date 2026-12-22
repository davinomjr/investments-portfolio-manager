package cashflowfake

import (
	"database/sql"
	"fmt"
	"time"
)

const (
	// liquidityMonths is the summary window the liquidity history covers.
	liquidityMonths = 12
	// liquidityBlankMonths are the oldest window months with no snapshot at
	// all, so the history shows them as null.
	liquidityBlankMonths = 2
	liquidityStartCents  = 6000000
	liquidityEndCents    = 9500000
	liquiditySnapshotSQL = `INSERT OR REPLACE INTO position_snapshots
		(snapshot_date, ticker, asset_type, currency, quantity, avg_price, last_price, cost_basis_brl, market_value_brl, quote_status, captured_at)
		VALUES (?, ?, ?, ?, 1, ?, ?, ?, ?, ?, ?)`
	fakeAssetType   = "FAKE"
	fakeQuoteStatus = "fake"
)

// writeLiquiditySnapshots writes one fake balance per snapshot day. Days are
// the month-ends of the window after the blank months, plus today. The balance
// rises linearly, so the history crosses the fake reserve.
func writeLiquiditySnapshots(database *sql.DB, today time.Time) error {
	days := liquiditySnapshotDays(today)
	for i, day := range days {
		cents := int64(liquidityStartCents)
		if last := len(days) - 1; last > 0 {
			cents += (liquidityEndCents - liquidityStartCents) * int64(i) / int64(last)
		}
		value := float64(cents) / centsPerUnit
		captured := day.Format(time.RFC3339)
		if _, err := database.Exec(liquiditySnapshotSQL, day.Format(time.DateOnly), fakeLiquidityTicker,
			fakeAssetType, fakeCurrency, value, value, value, value, fakeQuoteStatus, captured); err != nil {
			return fmt.Errorf("cashflowfake: write liquidity snapshot: %w", err)
		}
	}
	return nil
}

// liquiditySnapshotDays returns the month-ends from the third oldest window month
// up to the month before today's, then today.
func liquiditySnapshotDays(today time.Time) []time.Time {
	first := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, brt)
	var days []time.Time
	for i := liquidityBlankMonths; i < liquidityMonths-1; i++ {
		month := first.AddDate(0, -(liquidityMonths - 1 - i), 0)
		days = append(days, time.Date(month.Year(), month.Month()+1, 0, 0, 0, 0, 0, brt))
	}
	return append(days, startOfDay(today))
}
