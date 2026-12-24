package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
)

// SyncProviderActivation keeps the one activation row in step with the provider account. It is on when the item id
// is set and the item is listed. Off deletes the row. Turning on, or a different item id, writes a new row and clears
// history completion for that item's accounts, so the next sync fetches the full history again. It never logs ids.
func SyncProviderActivation(database *sql.DB, itemID string, listed bool, now string) (bool, error) {
	on := itemID != "" && listed
	ctx := context.Background()
	conn, err := database.Conn(ctx)
	if err != nil {
		return false, fmt.Errorf("cashflow: open connection: %w", err)
	}
	defer func() { _ = conn.Close() }()

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return false, fmt.Errorf("cashflow: begin provider activation: %w", err)
	}
	changed, err := syncProviderActivationLocked(ctx, conn, on, itemID, now)
	if err != nil {
		rollbackReset(conn)
		return false, err
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		rollbackReset(conn)
		return false, fmt.Errorf("cashflow: commit provider activation: %w", err)
	}
	if changed {
		log.Print("cashflow: provider account activation changed")
	}
	return changed, nil
}

// syncProviderActivationLocked runs inside the BEGIN IMMEDIATE transaction opened by the caller.
func syncProviderActivationLocked(ctx context.Context, conn *sql.Conn, on bool, itemID, now string) (bool, error) {
	var current string
	err := conn.QueryRowContext(ctx, `SELECT item_id FROM cashflow_provider_activation WHERE id = 1`).Scan(&current)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("cashflow: read provider activation: %w", err)
	}
	hasRow := err == nil
	switch {
	case !on:
		if !hasRow {
			return false, nil
		}
		if _, err := conn.ExecContext(ctx, `DELETE FROM cashflow_provider_activation WHERE id = 1`); err != nil {
			return false, fmt.Errorf("cashflow: delete provider activation: %w", err)
		}
		return true, nil
	case hasRow && current == itemID:
		return false, nil
	}
	if _, err := conn.ExecContext(ctx, `UPDATE accounts SET history_complete_at = NULL WHERE item_id = ?`, itemID); err != nil {
		return false, fmt.Errorf("cashflow: clear provider history: %w", err)
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO cashflow_provider_activation(id, item_id, activated_at, ready_at) VALUES(1, ?, ?, NULL)
		ON CONFLICT(id) DO UPDATE SET item_id = excluded.item_id, activated_at = excluded.activated_at, ready_at = NULL`,
		itemID, now); err != nil {
		return false, fmt.Errorf("cashflow: store provider activation: %w", err)
	}
	return true, nil
}
