package services

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"

	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/redact"
)

const connectorTreasuryType = "government_bond"

// A Tesouro table older than this many calendar days makes its price old.
const connectorTableMaxDays = 5

// PositionList reads the sync state and then the valued positions.
func (s *Service) PositionList(ctx context.Context) (models.PositionList, error) {
	// Before the positions, so the sync state never claims to be newer than they are.
	syncs, err := s.InvestmentSyncs(ctx)
	if err != nil {
		return models.PositionList{}, err
	}
	valued, err := s.ValuedPositions(ctx)
	if err != nil {
		return models.PositionList{}, err
	}
	// Last, because prices, costs and totals look up the stored ticker.
	names, err := s.readShownTickers(ctx)
	if err != nil {
		return models.PositionList{}, err
	}
	refs := make([]tickerRow, len(valued.Positions))
	for i, p := range valued.Positions {
		refs[i] = tickerRow{stored: p.Ticker, assetType: p.AssetType}
	}
	for i, ticker := range names.shown(refs) {
		p := &valued.Positions[i]
		p.Ticker, p.CompanyName, p.Broker = ticker, redact.Name(p.CompanyName), redact.Name(p.Broker)
	}
	return models.PositionList{Syncs: syncs, ValuedPositions: valued}, nil
}

// ValuedPositions is the positions page's valuation without the figures that would mislead.
func (s *Service) ValuedPositions(ctx context.Context) (models.ValuedPositions, error) {
	var none models.ValuedPositions
	// Before the positions: a sync finishing in between would otherwise mark healthy ones.
	syncs, err := s.InvestmentSyncs(ctx)
	if err != nil {
		return none, err
	}
	rows, err := s.readPositionRows(ctx)
	if err != nil {
		return none, fmt.Errorf("query positions: %w", err)
	}
	rate, quotes, err := s.sharedPositionPrices(ctx, rows)
	if err != nil {
		return none, err
	}
	costs, err := s.positionCosts(ctx, rows)
	if err != nil {
		return none, err
	}

	out := models.ValuedPositions{
		Positions:  make([]models.ValuedPosition, 0, len(rows)),
		DollarRate: models.UsedRate{Rate: rate.Rate, Source: string(rate.Source), Date: brazilDay(rate.FetchedAt), Old: rate.Old},
	}
	for i, page := range valuePositions(rows, rate.Rate, quotes) {
		p := models.ValuedPosition{
			Ticker:         page.Ticker,
			CompanyName:    page.CompanyName,
			AssetType:      page.AssetType,
			Broker:         page.Broker,
			Currency:       page.Currency,
			Quantity:       page.Quantity,
			AvgPriceManual: page.AvgPriceManual,
			LastPrice:      page.LastPrice,
			CostNullReason: costs[i].Reason,
			DayChangePct:   page.DayChangePct,
		}
		realCost := costs[i].Reason == models.CostReal
		if realCost {
			p.AvgPrice, p.CostBRL = &page.AvgPrice, &page.CostBasisBRL
		}
		// The page values a position with no price at its cost.
		if page.LastPrice != nil {
			p.ValueBRL = &page.MarketValueBRL
			if realCost {
				p.PnLBRL, p.PnLPct = &page.PnLBRL, page.PnLPct
			}
			s.datePrice(&p, quotes[page.Ticker])
		}
		// The table has no earlier price, and a sync replaces a stored price but not its previous
		// close, so in both cases the page's change may not be a real one.
		if page.AssetType == connectorTreasuryType || p.PriceOld {
			p.DayChangePct = nil
		}
		if p.MissingFromLatestSync, err = missingFromSync(syncs, page.Source, page.LastUpdated); err != nil {
			return none, err
		}
		out.Positions = append(out.Positions, p)
	}
	totalPositions(&out)
	return out, nil
}

// totalPositions fills the totals, the split by type and each weight. It adds in row order
// with the page's arithmetic, so that with every price present the figures are the page's.
func totalPositions(out *models.ValuedPositions) {
	var value, covered, cost float64
	priced, withProfit := 0, 0
	types := map[string]*models.AssetTypeTotal{}
	for _, p := range out.Positions {
		t := types[p.AssetType]
		if t == nil {
			t = &models.AssetTypeTotal{AssetType: p.AssetType}
			types[p.AssetType] = t
		}
		if p.MissingFromLatestSync {
			out.Totals.MissingFromLatestSync++
		}
		if p.ValueBRL == nil {
			out.Totals.UnpricedPositions++
			t.UnpricedPositions++
			continue
		}
		priced++
		value += *p.ValueBRL
		if t.ValueBRL == nil {
			t.ValueBRL = new(float64)
		}
		*t.ValueBRL += *p.ValueBRL
		if p.PnLBRL != nil {
			withProfit++
			covered += *p.ValueBRL
			cost += *p.CostBRL
		}
	}
	if priced > 0 {
		out.Totals.ValueBRL = &value
	}
	if withProfit > 0 {
		pnl := covered - cost
		out.Totals.CostBRL, out.Totals.PnLBRL = &cost, &pnl
		if cost > 0 {
			pct := pnl / cost * 100
			out.Totals.PnLPct = &pct
		}
		out.Totals.ProfitShare = withinWhole(fractionOf(&covered, value))
	}
	for i := range out.Positions {
		out.Positions[i].Weight = fractionOf(out.Positions[i].ValueBRL, value)
	}
	out.ByAssetType = make([]models.AssetTypeTotal, 0, len(types))
	for _, name := range slices.Sorted(maps.Keys(types)) {
		t := types[name]
		t.Weight = fractionOf(t.ValueBRL, value)
		out.ByAssetType = append(out.ByAssetType, *t)
	}
}

// fractionOf is nil for an unknown part, and for a total that nothing can be a fraction of.
func fractionOf(part *float64, total float64) *float64 {
	if part == nil || !(total > 0) {
		return nil
	}
	fraction := *part / total
	return &fraction
}

// shareRounding is how far from 0 or 1 float addition alone can leave a share that is one of them.
const shareRounding = 1e-9

// withinWhole is nil for a share below 0 or above 1, which short positions can give and which
// means nothing.
func withinWhole(share *float64) *float64 {
	if share == nil {
		return nil
	}
	within := *share
	switch {
	case math.Abs(within) <= shareRounding:
		within = 0
	case math.Abs(within-1) <= shareRounding:
		within = 1
	case within < 0 || within > 1:
		return nil
	}
	return &within
}

// datePrice says which day p's price is from and whether it is old.
func (s *Service) datePrice(p *models.ValuedPosition, q Quote) {
	p.PriceOld = q.Stale
	if p.AssetType != connectorTreasuryType {
		if p.PriceDate = brazilDay(q.FetchedAt); p.PriceDate != nil {
			p.PriceDateMeaning = models.PriceDateRecorded
		}
		return
	}
	// Only a price read from the table has its date; an unknown age counts as old.
	if q.TableDate.IsZero() {
		p.PriceOld = true
		return
	}
	// The table date is a calendar day at midnight UTC, so it is not moved to Brazil time.
	day := q.TableDate.Format(cashflowDayLayout)
	p.PriceDate, p.PriceDateMeaning = &day, models.PriceDateTable
	oldest := s.pluggyNow().In(snapshotLocation).AddDate(0, 0, -connectorTableMaxDays).Format(cashflowDayLayout)
	p.PriceOld = p.PriceOld || day < oldest
}

// brazilDay is nil for the zero time.
func brazilDay(t time.Time) *string {
	if t.IsZero() {
		return nil
	}
	day := t.In(snapshotLocation).Format(cashflowDayLayout)
	return &day
}

// missingFromSync reports whether a position was last written before the last completed sync of
// its own source started.
func missingFromSync(syncs models.InvestmentSyncs, source, lastUpdated string) (bool, error) {
	var start *time.Time
	switch {
	case source == connectorPluggySource:
		start = syncs.Pluggy.LastStartedAt
	case source == connectorIBKRSource && syncs.IBKR != nil:
		start = syncs.IBKR.LastStartedAt
	}
	if start == nil {
		return false, nil
	}
	updated, err := time.Parse(time.RFC3339, lastUpdated)
	if err != nil {
		return false, fmt.Errorf("parse position time: %w", err)
	}
	return updated.Before(*start), nil
}
