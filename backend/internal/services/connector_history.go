package services

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/redact"
)

// How many calendar months a range with no first day covers, the last one included.
const connectorHistoryMonths = 12

const (
	connectorDayLayout = "2006-01-02"
	// The leading part of a day that names its month.
	connectorMonthLength = len("2006-01")
)

// HistoryList is the value of the daily snapshots in the range, both ends included, one a day
// or the last of each month, and the recently removed positions. It carries no cost.
func (s *Service) HistoryList(ctx context.Context, query models.HistoryQuery) (models.HistoryList, error) {
	var none models.HistoryList
	from, to, err := s.connectorHistoryRange(query.From, query.To)
	if err != nil {
		return none, err
	}
	// Before the snapshots, so the sync state never claims to be newer than they are.
	syncs, err := s.InvestmentSyncs(ctx)
	if err != nil {
		return none, err
	}
	history, err := s.GetPortfolioHistory(ctx, 0)
	if err != nil {
		return none, fmt.Errorf("query snapshots: %w", err)
	}
	removed, err := s.RecentlyRemovedPositions(ctx)
	if err != nil {
		return none, fmt.Errorf("query removed positions: %w", err)
	}
	// Only the ticker and name change here; the sort below then uses the shown ticker.
	names, err := s.readShownTickers(ctx)
	if err != nil {
		return none, err
	}
	refs := make([]tickerRow, len(removed))
	for i, r := range removed {
		refs[i] = tickerRow{stored: r.Ticker, assetType: r.AssetType}
	}
	for i, ticker := range names.shown(refs) {
		removed[i].Ticker, removed[i].CompanyName = ticker, redact.Name(removed[i].CompanyName)
	}
	return models.HistoryList{
		Syncs:   syncs,
		From:    from,
		To:      to,
		Points:  connectorValuePoints(history.Points, from, to, query.Daily),
		Removed: connectorRemovedValues(removed),
	}, nil
}

func (s *Service) connectorHistoryRange(from, to string) (string, string, error) {
	if to == "" {
		to = s.pluggyNow().In(snapshotLocation).Format(connectorDayLayout)
	}
	if from != "" {
		return from, to, nil
	}
	last, err := time.Parse(connectorDayLayout, to)
	if err != nil {
		return "", "", fmt.Errorf("parse last day: %w", err)
	}
	first := time.Date(last.Year(), last.Month()-(connectorHistoryMonths-1), 1, 0, 0, 0, 0, time.UTC)
	return first.Format(connectorDayLayout), to, nil
}

// days must be oldest first.
func connectorValuePoints(days []models.PortfolioHistoryPoint, from, to string, daily bool) []models.ValuePoint {
	out := make([]models.ValuePoint, 0, len(days))
	for _, day := range days {
		if day.Date < from || day.Date > to {
			continue
		}
		point := models.ValuePoint{Date: day.Date, ValueBRL: day.MarketValueBRL, ByAssetType: day.ByAssetType}
		last := len(out) - 1
		if !daily && last >= 0 && out[last].Date[:connectorMonthLength] == day.Date[:connectorMonthLength] {
			out[last] = point
			continue
		}
		out = append(out, point)
	}
	return out
}

func connectorRemovedValues(removed []models.RemovedPosition) []models.RemovedValue {
	out := make([]models.RemovedValue, 0, len(removed))
	for _, r := range removed {
		value := models.RemovedValue{
			Ticker:      r.Ticker,
			CompanyName: r.CompanyName,
			AssetType:   r.AssetType,
			Currency:    r.Currency,
			Quantity:    r.Quantity,
			LastSeen:    r.LastSeen,
		}
		// With no price the snapshot's value is the cost.
		if r.QuoteStatus != quoteStatusMissing {
			value.ValueBRL = &r.MarketValue
		}
		out = append(out, value)
	}
	// The page's order is by stored value, which would bound the value that is left out.
	slices.SortFunc(out, func(a, b models.RemovedValue) int { return strings.Compare(a.Ticker, b.Ticker) })
	return out
}
