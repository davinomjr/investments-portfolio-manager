package services

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strings"

	"investments-portfolio-manager/backend/internal/models"
)

// TransactionFilter is a validated GET /transactions query. An empty string
// means the filter is not set. The HTTP layer validates the input (dates,
// status, page numbers, empty values) before it gets here.
type TransactionFilter struct {
	From       string // inclusive BRT YYYY-MM-DD
	To         string // inclusive BRT YYYY-MM-DD
	AccountID  string // exact match
	Category   string // exact, case-sensitive match on the effective category
	Status     string // POSTED or PENDING (already upper case)
	IncludeAll bool   // also include items that are no longer configured
	Page       int    // 1-based, at least 1
	PageSize   int    // at least 1; the HTTP layer applies the upper bound
}

// ListPluggyTransactions returns one page of transactions and the total
// number of rows that match the filter.
//
// The scope is the configured items (PLUGGY_ITEM_IDS) unless IncludeAll is
// set. The account filter never widens that scope. Transactions are joined
// to accounts with a LEFT JOIN, so with IncludeAll a transaction whose
// account row is missing is still returned. The effective category is
// COALESCE(NULLIF(override, ”), pluggy_category): an override stored as ”
// counts as absent, and the same rule decides the returned override field
// (null when absent or ”). Rows are sorted by date DESC, id DESC.
// The items slice is never nil.
//
// Amounts come back as stored; no summing happens here.
func (s *Service) ListPluggyTransactions(ctx context.Context, f TransactionFilter) ([]models.TransactionResponse, int, error) {
	var conds []string
	var args []any
	if !f.IncludeAll {
		if len(s.Config.PluggyItemIDs) == 0 {
			return []models.TransactionResponse{}, 0, nil
		}
		conds = append(conds, "a.item_id IN ("+strings.TrimSuffix(strings.Repeat("?,", len(s.Config.PluggyItemIDs)), ",")+")")
		for _, id := range s.Config.PluggyItemIDs {
			args = append(args, id)
		}
	}
	if f.From != "" {
		conds = append(conds, "t.date >= ?")
		args = append(args, f.From)
	}
	if f.To != "" {
		conds = append(conds, "t.date <= ?")
		args = append(args, f.To)
	}
	if f.AccountID != "" {
		conds = append(conds, "t.account_id = ?")
		args = append(args, f.AccountID)
	}
	if f.Category != "" {
		conds = append(conds, "COALESCE(NULLIF(o.category, ''), t.pluggy_category) = ?")
		args = append(args, f.Category)
	}
	if f.Status != "" {
		conds = append(conds, "t.status = ?")
		args = append(args, f.Status)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	from := ` FROM transactions t
		LEFT JOIN transaction_overrides o ON o.transaction_id = t.id
		LEFT JOIN accounts a ON a.id = t.account_id`

	// Count and page are read in one transaction so both see the same snapshot.
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("begin transactions read: %w", err)
	}
	defer tx.Rollback()

	var total int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*)"+from+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count pluggy transactions: %w", err)
	}

	items := make([]models.TransactionResponse, 0)
	// A page whose offset would overflow is past the end by definition.
	if f.Page-1 > math.MaxInt/f.PageSize {
		return items, total, nil
	}
	offset := (f.Page - 1) * f.PageSize
	pageArgs := append(append([]any{}, args...), f.PageSize, offset)
	rows, err := tx.QueryContext(ctx, `SELECT t.id, t.account_id, t.date, t.purchase_date,
		t.bill_post_date, t.bill_forecast_month, t.description, t.description_raw,
		t.amount, t.amount_account_currency, t.currency, t.type, t.status,
		COALESCE(NULLIF(o.category, ''), t.pluggy_category), t.pluggy_category, NULLIF(o.category, ''),
		t.pluggy_category_id, t.installment_number, t.total_installments, t.bill_id,
		t.own_transfer, t.payment_method, t.payee_mcc, t.operation_type,
		t.updated_at, t.synced_at`+from+where+
		` ORDER BY t.date DESC, t.id DESC LIMIT ? OFFSET ?`, pageArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("list pluggy transactions: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			r                                        models.TransactionResponse
			purchaseDate, billPostDate, billForecast sql.NullString
			amountAccount                            sql.NullFloat64
			override                                 sql.NullString
			installmentNumber, totalInstallments     sql.NullInt64
			billID, updatedAt                        sql.NullString
			ownTransfer                              int
		)
		if err := rows.Scan(&r.ID, &r.AccountID, &r.Date, &purchaseDate,
			&billPostDate, &billForecast, &r.Description, &r.DescriptionRaw,
			&r.Amount, &amountAccount, &r.Currency, &r.Type, &r.Status,
			&r.Category, &r.PluggyCategory, &override,
			&r.PluggyCategoryID, &installmentNumber, &totalInstallments, &billID,
			&ownTransfer, &r.PaymentMethod, &r.PayeeMCC, &r.OperationType,
			&updatedAt, &r.SyncedAt); err != nil {
			return nil, 0, fmt.Errorf("scan pluggy transaction: %w", err)
		}
		r.PurchaseDate = readNullText(purchaseDate)
		r.BillPostDate = readNullText(billPostDate)
		r.BillForecastMonth = readNullText(billForecast)
		r.AmountAccountCurrency = readNullFloat(amountAccount)
		if override.Valid {
			r.Override = &override.String
		}
		if installmentNumber.Valid {
			n := int(installmentNumber.Int64)
			r.InstallmentNumber = &n
		}
		if totalInstallments.Valid {
			n := int(totalInstallments.Int64)
			r.TotalInstallments = &n
		}
		r.BillID = readNullText(billID)
		r.OwnTransfer = ownTransfer != 0
		r.UpdatedAt = readNullText(updatedAt)
		items = append(items, r)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate pluggy transactions: %w", err)
	}
	return items, total, nil
}
