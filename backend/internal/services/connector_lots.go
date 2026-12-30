package services

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"investments-portfolio-manager/backend/internal/models"
)

const connectorWithdrawnStatus = "TOTAL_WITHDRAWAL"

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
	case strings.EqualFold(status, connectorWithdrawnStatus):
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
	case strings.EqualFold(stored, connectorWithdrawnStatus):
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
