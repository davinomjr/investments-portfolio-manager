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
	cashflowStatusSource   = "pluggy_accounts"
	cashflowStatusRunning  = "running"
	cashflowStatusFailed   = "failed"
	cashflowStatusStaleAge = 24 * time.Hour
	// Pluggy reports these two item statuses while the item is usable.
	cashflowItemUpdated  = "UPDATED"
	cashflowItemUpdating = "UPDATING"
	// Only the newest job decides whether a sync is running; the terminal
	// query skips running rows so a running job never hides the last outcome.
	cashflowStatusNewestJobSQL   = `SELECT status, COALESCE(detail,''), updated_at FROM import_jobs WHERE source=? ORDER BY id DESC LIMIT 1`
	cashflowStatusTerminalJobSQL = `SELECT status, COALESCE(detail,''), updated_at FROM import_jobs WHERE source=? AND status IN ('completed','failed') ORDER BY id DESC LIMIT 1`
	cashflowStatusItemsSQL       = `SELECT item_id, connector_name, COALESCE(status,''), COALESCE(health_error,''), COALESCE(last_updated_at,'') FROM pluggy_items`
)

type cashflowJobRow struct {
	status, detail, updatedAt string
}

// cashflowStatus reports data freshness and item health for the summary. A
// failed terminal job counts at once; a completed one goes stale after a day.
func (s *Service) cashflowStatus(ctx context.Context) (models.CashflowStatus, error) {
	now := s.pluggyNow()
	out := models.CashflowStatus{UnhealthyItems: []models.CashflowUnhealthyItem{}}

	newest, hasNewest, err := s.cashflowJob(ctx, cashflowStatusNewestJobSQL)
	if err != nil {
		return models.CashflowStatus{}, err
	}
	out.Syncing = hasNewest && newest.status == cashflowStatusRunning

	terminal, hasTerminal, err := s.cashflowJob(ctx, cashflowStatusTerminalJobSQL)
	if err != nil {
		return models.CashflowStatus{}, err
	}
	if hasTerminal {
		out.Failed = terminal.status == cashflowStatusFailed
		out.LastTerminal = &models.CashflowLastTerminal{Status: terminal.status, Detail: terminal.detail, At: terminal.updatedAt}
	}

	completedAt, hasCompleted, err := s.lastCompletedImport(ctx, cashflowStatusSource)
	if err != nil {
		return models.CashflowStatus{}, err
	}
	out.Stale = !hasCompleted || now.Sub(completedAt) > cashflowStatusStaleAge
	var completedDate *string
	if hasCompleted {
		stamp := completedAt.UTC().Format(time.RFC3339)
		out.LastCompletedAt = &stamp
		date := completedAt.In(snapshotLocation).Format("2006-01-02")
		completedDate = &date
	}

	unhealthy, earliest, err := s.cashflowUnhealthyItems(ctx)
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

// cashflowJob reads one import_jobs row for the accounts source; ok is false when none matches.
func (s *Service) cashflowJob(ctx context.Context, query string) (cashflowJobRow, bool, error) {
	var row cashflowJobRow
	err := s.DB.QueryRowContext(ctx, query, cashflowStatusSource).Scan(&row.status, &row.detail, &row.updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return cashflowJobRow{}, false, nil
	}
	if err != nil {
		return cashflowJobRow{}, false, fmt.Errorf("query cashflow status job: %w", err)
	}
	return row, true, nil
}

// cashflowUnhealthyItems lists in-scope items that are not usable. The reason
// is health_error when set, else the item status. It also returns the
// earliest BRT date of their last update, or "" when none has a parseable one.
func (s *Service) cashflowUnhealthyItems(ctx context.Context) ([]models.CashflowUnhealthyItem, string, error) {
	inScope := make(map[string]bool, len(s.Config.PluggyItemIDs))
	for _, id := range s.Config.PluggyItemIDs {
		inScope[id] = true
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
		if healthError == "" && (status == cashflowItemUpdated || status == cashflowItemUpdating) {
			continue
		}
		reason := status
		if healthError != "" {
			reason = healthError
		}
		out = append(out, models.CashflowUnhealthyItem{Name: connector, Reason: reason})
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
	return out, earliest.In(snapshotLocation).Format("2006-01-02"), nil
}
