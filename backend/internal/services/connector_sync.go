package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"investments-portfolio-manager/backend/internal/models"
)

// The import_jobs sources of the syncs that bring positions.
const (
	connectorPluggySource = "pluggy"
	connectorIBKRSource   = "ibkr"
)

const connectorStaleAge = 24 * time.Hour

// Neither job query reads the detail: it can hold raw error texts and ids.
const (
	connectorCompletedJobSQL = `SELECT created_at, updated_at FROM import_jobs WHERE source=? AND status=? ORDER BY id DESC LIMIT 1`
	connectorOutcomeSQL      = `SELECT status FROM import_jobs WHERE source=? AND status IN (?, ?) ORDER BY id DESC LIMIT 1`
	connectorNewestLotSQL    = `SELECT MAX(synced_at) FROM fixed_income_lots`
)

// InvestmentSyncs reports each investment sync apart from the accounts sync.
func (s *Service) InvestmentSyncs(ctx context.Context) (models.InvestmentSyncs, error) {
	var out models.InvestmentSyncs
	var err error
	if out.Pluggy, err = s.connectorSyncState(ctx, connectorPluggySource); err != nil {
		return models.InvestmentSyncs{}, err
	}
	include := s.ibkrConfigured() == nil
	if !include {
		held, err := s.positionTickersBySource(ctx, connectorIBKRSource)
		if err != nil {
			return models.InvestmentSyncs{}, fmt.Errorf("query IBKR positions: %w", err)
		}
		include = len(held) > 0
	}
	if include {
		ibkr, err := s.connectorSyncState(ctx, connectorIBKRSource)
		if err != nil {
			return models.InvestmentSyncs{}, err
		}
		out.IBKR = &ibkr
	}
	// Lots are read after the job: a sync finishing in between then only makes them newer.
	if start := out.Pluggy.LastStartedAt; start != nil {
		if out.LotsMayBeOutdated, err = s.connectorLotsBefore(ctx, *start); err != nil {
			return models.InvestmentSyncs{}, err
		}
	}
	return out, nil
}

func (s *Service) connectorSyncState(ctx context.Context, source string) (models.SyncState, error) {
	var out models.SyncState
	err := s.DB.QueryRowContext(ctx, connectorOutcomeSQL, source, models.SyncCompleted, models.SyncFailed).Scan(&out.LastOutcome)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return models.SyncState{}, fmt.Errorf("query sync outcome: %w", err)
	}

	var created, updated string
	err = s.DB.QueryRowContext(ctx, connectorCompletedJobSQL, source, models.SyncCompleted).Scan(&created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		out.Stale = true
		return out, nil
	}
	if err != nil {
		return models.SyncState{}, fmt.Errorf("query completed sync: %w", err)
	}
	started, err := time.Parse(time.RFC3339, created)
	if err != nil {
		return models.SyncState{}, fmt.Errorf("parse sync start: %w", err)
	}
	completed, err := time.Parse(time.RFC3339, updated)
	if err != nil {
		return models.SyncState{}, fmt.Errorf("parse sync end: %w", err)
	}
	day := completed.In(snapshotLocation).Format(cashflowDayLayout)
	out.LastStartedAt, out.LastCompletedAt, out.DataStopsAt = &started, &completed, &day
	out.Stale = s.pluggyNow().Sub(completed) > connectorStaleAge
	return out, nil
}

// connectorLotsBefore reports whether no stored lot was written at or after start.
func (s *Service) connectorLotsBefore(ctx context.Context, start time.Time) (bool, error) {
	var newest sql.NullString
	if err := s.DB.QueryRowContext(ctx, connectorNewestLotSQL).Scan(&newest); err != nil {
		return false, fmt.Errorf("query newest lot: %w", err)
	}
	if !newest.Valid {
		return true, nil
	}
	at, err := time.Parse(time.RFC3339, newest.String)
	if err != nil {
		return false, fmt.Errorf("parse newest lot time: %w", err)
	}
	return at.Before(start), nil
}
