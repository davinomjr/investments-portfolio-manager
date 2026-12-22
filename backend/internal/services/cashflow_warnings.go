package services

import (
	"context"
	"database/sql"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/models"
)

// Configuration variable names are named in warning messages so the owner knows what to set.
const (
	cashflowVarSalaryISPBs      = "CASHFLOW_SALARY_ISPBS"
	cashflowVarProviderIDs      = "CASHFLOW_PROVIDER_COMPANY_IDS"
	cashflowVarProviderISPBs    = "CASHFLOW_PROVIDER_ISPBS"
	cashflowVarMarketplaceISPBs = "CASHFLOW_MARKETPLACE_ISPBS"
	cashflowVarConnectedISPBs   = "CASHFLOW_CONNECTED_ISPBS"
	cashflowVarLiquidityMarkers = "CASHFLOW_LIQUIDITY_MARKERS"
	cashflowVarReserve          = "CASHFLOW_RESERVE_BRL"
)

// cashflowLatestSnapshotDaySQL returns NULL when there are no snapshots at all.
const cashflowLatestSnapshotDaySQL = `SELECT MAX(snapshot_date) FROM position_snapshots`

// cashflowLatestDayTickersSQL is completed with one placeholder per configured ticker.
const cashflowLatestDayTickersSQL = `SELECT DISTINCT ticker FROM position_snapshots WHERE snapshot_date = ? AND ticker IN (`

// cashflowConfigWarnings is pure. Warnings come in a fixed order and each carries only fixed
// text. The bool reports whether invested amounts cannot be trusted, which happens without
// liquidity markers because liquidity moves would look like real investments.
func cashflowConfigWarnings(cfg config.CashflowConfig, missingTickers int) ([]models.CashflowWarning, bool) {
	out := []models.CashflowWarning{}
	add := func(code models.CashflowWarningCode, msg string, count *int) {
		out = append(out, models.CashflowWarning{Code: code, Message: msg, Count: count})
	}
	if len(cfg.SalaryISPBs) == 0 {
		add(models.CashflowWarningSalarySourceMissing, "Salary income is not classified: set "+cashflowVarSalaryISPBs+".", nil)
	}
	if len(cfg.ProviderCompanyIDs) == 0 || len(cfg.ProviderISPBs) == 0 {
		add(models.CashflowWarningProviderSourceIncomplete, "Provider income is not classified: set "+cashflowVarProviderIDs+" and "+cashflowVarProviderISPBs+".", nil)
	}
	if len(cfg.MarketplaceISPBs) == 0 {
		add(models.CashflowWarningMarketplaceSourceMissing, "Marketplace income is not classified: set "+cashflowVarMarketplaceISPBs+".", nil)
	}
	if len(cfg.ConnectedISPBs) == 0 {
		add(models.CashflowWarningConnectedSourceMissing, "Connected-account income is not classified: set "+cashflowVarConnectedISPBs+".", nil)
	}
	unreliable := len(cfg.LiquidityMarkers) == 0
	if unreliable {
		add(models.CashflowWarningLiquidityMarkersMissing, "Liquidity moves may be counted as investments: set "+cashflowVarLiquidityMarkers+".", nil)
	}
	if cfg.ReserveCents == nil {
		add(models.CashflowWarningReserveMissing, "No emergency reserve is set: set "+cashflowVarReserve+".", nil)
	}
	if len(cfg.LiquidityTickers) > 0 && missingTickers > 0 {
		n := missingTickers
		add(models.CashflowWarningLiquidityTickerMissing, "Some configured liquidity tickers are missing from the latest position snapshot.", &n)
	}
	return out, unreliable
}

// cashflowMissingLiquidityTickers counts the distinct configured liquidity tickers that are
// absent from the latest snapshot day overall. It returns 0 when there are no snapshots.
func (s *Service) cashflowMissingLiquidityTickers(ctx context.Context) (int, error) {
	seen := map[string]struct{}{}
	var tickers []string
	for _, t := range s.Config.Cashflow.LiquidityTickers {
		if _, ok := seen[t]; !ok {
			seen[t] = struct{}{}
			tickers = append(tickers, t)
		}
	}
	if len(tickers) == 0 {
		return 0, nil
	}
	var latest sql.NullString
	if err := s.DB.QueryRowContext(ctx, cashflowLatestSnapshotDaySQL).Scan(&latest); err != nil {
		return 0, err
	}
	if !latest.Valid {
		return 0, nil
	}
	placeholders, args := cashflowInScope(tickers)
	rows, err := s.DB.QueryContext(ctx, cashflowLatestDayTickersSQL+placeholders+")", append([]any{latest.String}, args...)...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	found := 0
	for rows.Next() {
		var ticker string
		if err := rows.Scan(&ticker); err != nil {
			return 0, err
		}
		if _, ok := seen[ticker]; ok {
			found++
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return len(tickers) - found, nil
}
