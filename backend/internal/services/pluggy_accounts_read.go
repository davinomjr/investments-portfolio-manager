package services

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"investments-portfolio-manager/backend/internal/models"
)

// ListPluggyAccounts returns the synced Pluggy accounts for GET /accounts.
// By default only accounts of configured items (PLUGGY_ITEM_IDS) are
// returned, so accounts of an item that was reconnected (new ids) are not
// counted twice. includeAll also returns accounts of items that are no
// longer configured; their Configured flag is false. The result is never
// nil and is sorted by type, subtype, id.
func (s *Service) ListPluggyAccounts(ctx context.Context, includeAll bool) ([]models.AccountResponse, error) {
	configured := make(map[string]bool, len(s.Config.PluggyItemIDs))
	for _, id := range s.Config.PluggyItemIDs {
		configured[id] = true
	}

	query := `SELECT id, item_id, type, subtype, name, marketing_name, currency,
		balance, credit_limit, available_credit_limit, balance_due_date,
		balance_close_date, minimum_payment, updated_at, synced_at, history_complete_at
		FROM accounts`
	var args []any
	if !includeAll {
		if len(s.Config.PluggyItemIDs) == 0 {
			return []models.AccountResponse{}, nil
		}
		args = make([]any, 0, len(s.Config.PluggyItemIDs))
		for _, id := range s.Config.PluggyItemIDs {
			args = append(args, id)
		}
		query += " WHERE item_id IN (" + strings.TrimSuffix(strings.Repeat("?,", len(args)), ",") + ")"
	}
	query += " ORDER BY type, subtype, id"

	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list pluggy accounts: %w", err)
	}
	defer rows.Close()

	items := make([]models.AccountResponse, 0)
	for rows.Next() {
		var (
			a                                      models.AccountResponse
			balance, creditLimit, availableLimit   sql.NullFloat64
			minimumPayment                         sql.NullFloat64
			dueDate, closeDate, updatedAt, history sql.NullString
		)
		if err := rows.Scan(&a.ID, &a.ItemID, &a.Type, &a.Subtype, &a.Name, &a.MarketingName,
			&a.Currency, &balance, &creditLimit, &availableLimit, &dueDate, &closeDate,
			&minimumPayment, &updatedAt, &a.SyncedAt, &history); err != nil {
			return nil, fmt.Errorf("scan pluggy account: %w", err)
		}
		a.Balance = readNullFloat(balance)
		a.CreditLimit = readNullFloat(creditLimit)
		a.AvailableCreditLimit = readNullFloat(availableLimit)
		a.MinimumPayment = readNullFloat(minimumPayment)
		a.BalanceDueDate = readNullText(dueDate)
		a.BalanceCloseDate = readNullText(closeDate)
		a.UpdatedAt = readNullText(updatedAt)
		a.HistoryCompleteAt = readNullText(history)
		a.Configured = configured[a.ItemID]
		items = append(items, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate pluggy accounts: %w", err)
	}
	return items, nil
}

// readNullFloat maps a NULL REAL to nil and any stored value (including 0)
// to a pointer to that value.
func readNullFloat(v sql.NullFloat64) *float64 {
	if !v.Valid {
		return nil
	}
	return &v.Float64
}

// readNullText maps a NULL or empty text column to nil. Date columns store
// ” for "unknown", which the API reports as null.
func readNullText(v sql.NullString) *string {
	if !v.Valid || v.String == "" {
		return nil
	}
	return &v.String
}
