package services

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"slices"
	"strings"

	"investments-portfolio-manager/backend/internal/models"
)

const connectorFixedIncomeType = "fixed_income"

// Only the broker import writes these asset types. A source of ibkr is not enough: restoring
// a removed dollar position sets it too, with the last price as the average.
const connectorBrokerTypePrefix = "international_"

const connectorLatestLotsSQL = `SELECT position_ticker, item_id, status, amount_original, amount, balance
	FROM fixed_income_lots WHERE synced_at = (SELECT MAX(synced_at) FROM fixed_income_lots)`

// Quantity times average may differ from the deposits by one centavo, plus what
// rounding the average to 6 decimals can add.
const (
	connectorCentavo      = 0.01
	connectorAverageError = 0.000001
)

// positionCost is what a position cost, in its own currency. Amount is nil unless Reason is CostReal.
type positionCost struct {
	Amount *float64
	Reason models.CostReason
}

// positionCosts decides, for each row in order, whether its stored cost is real.
func (s *Service) positionCosts(ctx context.Context, rows []positionRow) ([]positionCost, error) {
	syncs, err := s.InvestmentSyncs(ctx)
	if err != nil {
		return nil, err
	}
	lots, err := s.countedDeposits(ctx, rows, false)
	if err != nil {
		return nil, err
	}
	out := make([]positionCost, len(rows))
	for i, row := range rows {
		p := row.pos
		cost := p.Quantity * p.AvgPrice
		var reason models.CostReason
		switch {
		case p.AvgPriceManual:
			reason = models.CostReal
		case p.Source == connectorIBKRSource && strings.HasPrefix(p.AssetType, connectorBrokerTypePrefix):
			// The broker import stores a missing cost as 0.
			if !(cost > 0) {
				reason = models.CostMissingFromBroker
			}
		case p.AssetType != connectorFixedIncomeType && p.AssetType != "government_bond":
			reason = models.CostNotReported
		case syncs.LotsMayBeOutdated:
			reason = models.CostDepositsOutdated
		default:
			reason = depositsReason(p.Quantity, cost, lots[p.Ticker])
		}
		out[i].Reason = reason
		if reason == models.CostReal {
			out[i].Amount = &cost
		}
	}
	return out, nil
}

// depositsReason says whether the counted lots account for the whole cost.
func depositsReason(quantity, cost float64, originals []float64) models.CostReason {
	if len(originals) == 0 {
		return models.CostNoDeposit
	}
	sum := 0.0
	for _, original := range originals {
		if !(original > 0) {
			return models.CostDepositNoAmount
		}
		sum += original
	}
	// An investment with no id is never stored as a lot, yet is in the position.
	if math.Abs(cost-sum) > connectorCentavo+quantity*connectorAverageError {
		return models.CostDepositsDoNotAddUp
	}
	return models.CostReal
}

// countedDeposits returns, by position ticker, the original amounts (0 when none was sent) of the
// lots from the last sync that stored any, limited to those the import put into a position.
// With asImported, a fixed income lot with none gets the figure the import used in its place.
func (s *Service) countedDeposits(ctx context.Context, rows []positionRow, asImported bool) (map[string][]float64, error) {
	fixedIncome := map[string]bool{}
	for _, row := range rows {
		fixedIncome[row.pos.Ticker] = row.pos.AssetType == connectorFixedIncomeType
	}
	items := s.positionItemIDs()

	found, err := s.DB.QueryContext(ctx, connectorLatestLotsSQL)
	if err != nil {
		return nil, fmt.Errorf("query latest lots: %w", err)
	}
	defer found.Close()
	out := map[string][]float64{}
	for found.Next() {
		var ticker, itemID, status string
		var original, amount, balance sql.NullFloat64
		if err := found.Scan(&ticker, &itemID, &status, &original, &amount, &balance); err != nil {
			return nil, fmt.Errorf("scan lot: %w", err)
		}
		if !pluggyActive(status) || !slices.Contains(items, itemID) {
			continue
		}
		// The import leaves an empty fixed income deposit out of the position.
		if fixedIncome[ticker] && !(balance.Float64 > 0) && !(amount.Float64 > 0) {
			continue
		}
		figure := original.Float64
		if asImported && fixedIncome[ticker] && !(figure > 0) {
			if figure = balance.Float64; !(figure > 0) {
				figure = amount.Float64
			}
		}
		out[ticker] = append(out[ticker], figure)
	}
	if err := found.Err(); err != nil {
		return nil, fmt.Errorf("read latest lots: %w", err)
	}
	return out, nil
}
