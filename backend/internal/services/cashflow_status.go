package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"investments-portfolio-manager/backend/internal/models"
)

const (
	cashflowJobCompleted   = "completed"
	cashflowJobFailed      = "failed"
	cashflowStatusStaleAge = 24 * time.Hour
	// Only terminal rows are read here: a running row never replaces the last outcome.
	cashflowTerminalJobSQL = `SELECT status, COALESCE(detail,''), updated_at FROM import_jobs WHERE source=? AND status IN (?, ?) ORDER BY id DESC LIMIT 1`
	cashflowStatusItemsSQL = `SELECT item_id, connector_name, COALESCE(status,''), COALESCE(health_error,''), COALESCE(last_updated_at,'') FROM pluggy_items`
)

type cashflowJobRow struct {
	status, detail string
	updatedAt      time.Time
}

// cashflowStatus reports data freshness and item health for the summary. A
// failed terminal job counts at once; a completed one goes stale after a day.
// cashflowStatus takes the provider state the summary read, so the request reads it once.
func (s *Service) cashflowStatus(ctx context.Context, state providerState) (models.CashflowStatus, error) {
	now := s.pluggyNow()
	out := models.CashflowStatus{UnhealthyItems: []models.CashflowUnhealthyItem{}}

	syncing, err := s.pluggyAccountsRunning(ctx)
	if err != nil {
		return models.CashflowStatus{}, err
	}
	out.Syncing = syncing

	terminal, hasTerminal, err := s.cashflowTerminalJob(ctx)
	if err != nil {
		return models.CashflowStatus{}, err
	}
	if hasTerminal {
		out.Failed = terminal.status == cashflowJobFailed
		out.LastTerminal = &models.CashflowLastTerminal{
			Status: terminal.status,
			Detail: terminal.detail,
			At:     cashflowStamp(terminal.updatedAt),
		}
	}

	completedAt, hasCompleted, err := s.lastCompletedImport(ctx, pluggyAccountsSource)
	if err != nil {
		return models.CashflowStatus{}, err
	}
	out.Stale = !hasCompleted || now.Sub(completedAt) > cashflowStatusStaleAge
	var completedDate *string
	if hasCompleted {
		stamp := cashflowStamp(completedAt)
		out.LastCompletedAt = &stamp
		date := completedAt.In(snapshotLocation).Format(cashflowDayLayout)
		completedDate = &date
	}

	unhealthy, earliest, err := s.cashflowUnhealthyItems(ctx, state)
	if err != nil {
		return models.CashflowStatus{}, err
	}
	out.UnhealthyItems = append(out.UnhealthyItems, unhealthy...)
	switch {
	case earliest != "":
		out.DataStopsAt = &earliest
	case completedDate != nil:
		out.DataStopsAt = completedDate
	}
	return out, nil
}

// cashflowStamp is the one format for every timestamp the status reports.
func cashflowStamp(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// cashflowTerminalJob reads the newest completed or failed accounts job; ok is false when none exists.
func (s *Service) cashflowTerminalJob(ctx context.Context) (cashflowJobRow, bool, error) {
	var (
		row     cashflowJobRow
		updated string
	)
	err := s.DB.QueryRowContext(ctx, cashflowTerminalJobSQL, pluggyAccountsSource, cashflowJobCompleted, cashflowJobFailed).
		Scan(&row.status, &row.detail, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return cashflowJobRow{}, false, nil
	}
	if err != nil {
		return cashflowJobRow{}, false, fmt.Errorf("query cashflow terminal job: %w", err)
	}
	row.updatedAt, err = time.Parse(time.RFC3339, updated)
	if err != nil {
		return cashflowJobRow{}, false, fmt.Errorf("parse cashflow terminal job time: %w", err)
	}
	return row, true, nil
}

// cashflowUnhealthyItems lists in-scope items that are not usable. The reason
// is health_error when set, else the item status. It also returns the
// earliest BRT date of their last update, or "" when none has a parseable one.
func (s *Service) cashflowUnhealthyItems(ctx context.Context, state providerState) ([]models.CashflowUnhealthyItem, string, error) {
	inScope := make(map[string]bool, len(s.Config.PluggyItemIDs))
	for _, id := range s.Config.PluggyItemIDs {
		inScope[id] = true
	}
	// A held-out item is still listed as unhealthy, but its update time does not move data_stops_at:
	// the figures do not read it.
	read, err := loadCashflowScope(ctx, s.DB, s.Config.PluggyItemIDs, &cashflowData{ProviderHeld: state.Held, ActiveItem: state.Active})
	if err != nil {
		return nil, "", err
	}
	readItems := make(map[string]bool, len(read))
	for _, id := range read {
		readItems[id] = true
	}
	rows, err := s.DB.QueryContext(ctx, cashflowStatusItemsSQL)
	if err != nil {
		return nil, "", fmt.Errorf("query cashflow status items: %w", err)
	}
	defer rows.Close()

	out := []models.CashflowUnhealthyItem{}
	var earliest time.Time
	for rows.Next() {
		var itemID, connector, status, healthError, lastUpdated string
		if err := rows.Scan(&itemID, &connector, &status, &healthError, &lastUpdated); err != nil {
			return nil, "", fmt.Errorf("scan cashflow status item: %w", err)
		}
		if !inScope[itemID] {
			continue
		}
		if healthError == "" && pluggyItemUsable(status) {
			continue
		}
		reason := status
		if healthError != "" {
			reason = healthError
		}
		out = append(out, models.CashflowUnhealthyItem{Name: connector, Reason: reason})
		if !readItems[itemID] {
			continue
		}
		if at, err := time.Parse(time.RFC3339Nano, lastUpdated); err == nil && (earliest.IsZero() || at.Before(earliest)) {
			earliest = at
		}
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("iterate cashflow status items: %w", err)
	}
	if earliest.IsZero() {
		return out, "", nil
	}
	return out, earliest.In(snapshotLocation).Format(cashflowDayLayout), nil
}
