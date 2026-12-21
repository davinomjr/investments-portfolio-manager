package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
)

const sourceFingerprintKey = "source_fingerprint"

// ResetHistoryOnSourceChange clears every account's history_complete_at when the source fingerprint changes, so the next sync refetches full history.
// An incomplete configuration changes nothing and stores nothing.
// history_first_complete_at, overrides and transactions are never touched.
func ResetHistoryOnSourceChange(database *sql.DB, complete bool, fingerprint string) (bool, error) {
	if !complete {
		return false, nil
	}
	ctx := context.Background()
	conn, err := database.Conn(ctx)
	if err != nil {
		return false, fmt.Errorf("cashflow: open connection: %w", err)
	}
	defer func() { _ = conn.Close() }()

	// BEGIN IMMEDIATE takes the write lock before the first read, so a concurrent writer waits out busy_timeout instead of failing the upgrade.
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return false, fmt.Errorf("cashflow: begin history reset: %w", err)
	}
	changed, err := resetHistoryLocked(ctx, conn, fingerprint)
	if err != nil {
		rollbackReset(conn)
		return false, err
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		rollbackReset(conn)
		return false, fmt.Errorf("cashflow: commit history reset: %w", err)
	}
	if changed {
		log.Print("cashflow: source configuration changed, history will be refetched")
	}
	return changed, nil
}

// resetHistoryLocked runs inside the BEGIN IMMEDIATE transaction opened by the caller.
func resetHistoryLocked(ctx context.Context, conn *sql.Conn, fingerprint string) (bool, error) {
	var stored string
	err := conn.QueryRowContext(ctx, `SELECT value FROM cashflow_meta WHERE key = ?`, sourceFingerprintKey).Scan(&stored)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("cashflow: read source fingerprint: %w", err)
	}
	if err == nil && stored == fingerprint {
		return false, nil
	}
	if _, err := conn.ExecContext(ctx, `UPDATE accounts SET history_complete_at = NULL`); err != nil {
		return false, fmt.Errorf("cashflow: clear history completion: %w", err)
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO cashflow_meta(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, sourceFingerprintKey, fingerprint); err != nil {
		return false, fmt.Errorf("cashflow: store source fingerprint: %w", err)
	}
	return true, nil
}

// rollbackReset uses a background context so a cancelled caller cannot leave the write lock held.
func rollbackReset(conn *sql.Conn) {
	_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
}
