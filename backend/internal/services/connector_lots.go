package services

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/redact"
)

// One statement, so a sync that writes while we read can't make every lot look unseen.
const connectorAllLotsSQL = `SELECT item_id, name, issuer, amount_original, balance, rate, rate_type,
	fixed_annual_rate, issue_date, due_date, grace_period_date, taxes, taxes2, status, synced_at,
	synced_at = (` + connectorNewestLotSQL + `)
	FROM fixed_income_lots ORDER BY due_date, name, id`

// The order the groups are returned in.
var connectorLotGroups = []models.LotGroup{
	models.LotsActive, models.LotsActiveNoDueDate, models.LotsWithdrawn,
	models.LotsOtherStatus, models.LotsNotInLatestSync,
}

// DepositList reads the sync state, then the deposits, then checks them against the positions.
func (s *Service) DepositList(ctx context.Context) (models.DepositList, error) {
	var none models.DepositList
	// Before the lots, so the sync state never claims to be newer than they are.
	syncs, err := s.InvestmentSyncs(ctx)
	if err != nil {
		return none, err
	}
	groups, err := s.FixedIncomeLots(ctx)
	if err != nil {
		return none, err
	}
	rows, err := s.readPositionRows(ctx)
	if err != nil {
		return none, fmt.Errorf("query positions: %w", err)
	}
	rows = slices.DeleteFunc(rows, func(r positionRow) bool {
		return r.pos.AssetType != connectorFixedIncomeType && r.pos.AssetType != connectorTreasuryType
	})
	// With no deposit and no deposit-based position, there is nothing to be out of date.
	syncs.LotsMayBeOutdated = syncs.LotsMayBeOutdated &&
		(len(rows) > 0 || slices.ContainsFunc(groups, func(g models.LotList) bool { return len(g.Lots) > 0 }))
	out := models.DepositList{Syncs: syncs, Groups: groups}
	if !syncs.LotsMayBeOutdated {
		if out.SomeMayBeMissing, err = s.depositsMissing(ctx, rows); err != nil {
			return none, err
		}
	}
	return out, nil
}

// depositsMissing reports whether a position has no counted lot, or lots that don't add up to
// it. A typed average is not the lots' sum, so it is only checked for having a lot.
func (s *Service) depositsMissing(ctx context.Context, rows []positionRow) (bool, error) {
	lots, err := s.countedDeposits(ctx, rows, true)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(rows, func(r positionRow) bool {
		p, originals := r.pos, lots[r.pos.Ticker]
		if len(originals) == 0 {
			return true
		}
		return !p.AvgPriceManual && depositsReason(p.Quantity, p.Quantity*p.AvgPrice, originals) == models.CostDepositsDoNotAddUp
	}), nil
}

// FixedIncomeLots returns every group, empty ones too, with the deposits of the
// connections the investment sync reads.
func (s *Service) FixedIncomeLots(ctx context.Context) ([]models.LotList, error) {
	out := make([]models.LotList, len(connectorLotGroups))
	for i, group := range connectorLotGroups {
		out[i] = models.LotList{Group: group, Lots: []models.FixedIncomeLot{}}
	}
	items := s.positionItemIDs()

	found, err := s.DB.QueryContext(ctx, connectorAllLotsSQL)
	if err != nil {
		return nil, fmt.Errorf("query lots: %w", err)
	}
	defer found.Close()
	for found.Next() {
		var lot models.FixedIncomeLot
		var itemID, issued, due, liquid, status, synced string
		var latest bool
		var original, balance, rate, fixedRate, taxes, otherTaxes sql.NullFloat64
		if err := found.Scan(&itemID, &lot.Product, &lot.Issuer, &original, &balance, &rate, &lot.Index,
			&fixedRate, &issued, &due, &liquid, &taxes, &otherTaxes, &status, &synced, &latest); err != nil {
			return nil, fmt.Errorf("scan lot: %w", err)
		}
		if !slices.Contains(items, itemID) {
			continue
		}
		lot.Product, lot.Issuer, lot.Index = redact.Name(lot.Product), redact.Name(lot.Issuer), redact.Name(lot.Index)
		lot.AmountApplied, lot.CurrentBalance = connectorNumber(original), connectorNumber(balance)
		lot.ZeroBalance = balance.Valid && balance.Float64 == 0
		lot.Rate, lot.FixedAnnualRate = connectorNumber(rate), connectorNumber(fixedRate)
		lot.Taxes, lot.OtherTaxes = connectorNumber(taxes), connectorNumber(otherTaxes)
		lot.IssueDate, lot.DueDate = connectorDay(issued), connectorDay(due)
		lot.LiquidityDate, lot.LastSeen = connectorDay(liquid), connectorDay(synced)
		lot.Status = connectorLotStatus(status)
		i := slices.Index(connectorLotGroups, connectorLotGroup(latest, status, lot.DueDate))
		out[i].Lots = append(out[i].Lots, lot)
	}
	if err := found.Err(); err != nil {
		return nil, fmt.Errorf("read lots: %w", err)
	}
	return out, nil
}

func connectorLotGroup(latest bool, status string, due *string) models.LotGroup {
	switch {
	case !latest:
		return models.LotsNotInLatestSync
	case strings.EqualFold(status, pluggyWithdrawnStatus):
		return models.LotsWithdrawn
	case !pluggyActive(status):
		return models.LotsOtherStatus
	case due == nil:
		return models.LotsActiveNoDueDate
	}
	return models.LotsActive
}

func connectorLotStatus(stored string) *models.LotStatus {
	if stored == "" {
		return nil
	}
	word := models.LotOther
	switch {
	case pluggyActive(stored):
		word = models.LotActive
	case strings.EqualFold(stored, pluggyWithdrawnStatus):
		word = models.LotWithdrawn
	}
	return &word
}

func connectorNumber(v sql.NullFloat64) *float64 {
	if !v.Valid {
		return nil
	}
	return &v.Float64
}

// connectorDay is the Brazil day of a stored date, nil when it is empty or unreadable.
func connectorDay(stored string) *string {
	day, ok := pluggyBillDateBRT(stored)
	if !ok || day == "" {
		return nil
	}
	return &day
}
