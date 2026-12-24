package services

import (
	"context"
	"database/sql"
	"fmt"
	"sort"

	"investments-portfolio-manager/backend/internal/models"
)

const (
	cashflowBillOpen   = "open"
	cashflowBillClosed = "closed"
)

const cashflowBillsSQL = `SELECT b.id, b.account_id, a.name, b.due_date, b.closing_date, b.total_amount
	FROM credit_card_bills b
	JOIN accounts a ON a.id = b.account_id
	WHERE a.item_id IN (%s)`

// loadCashflowBills reads the bills of the given in-scope items, the same items the transactions
// use, so held-out items have no bills. An empty list yields no bills.
func (s *Service) loadCashflowBills(ctx context.Context, items []string) ([]cashflowBillRecord, error) {
	if len(items) == 0 {
		return nil, nil
	}
	placeholders, args := cashflowInScope(items)
	rows, err := s.DB.QueryContext(ctx, fmt.Sprintf(cashflowBillsSQL, placeholders), args...)
	if err != nil {
		return nil, fmt.Errorf("query cashflow bills: %w", err)
	}
	defer rows.Close()
	var out []cashflowBillRecord
	for rows.Next() {
		var (
			b     cashflowBillRecord
			total sql.NullFloat64
		)
		if err := rows.Scan(&b.ID, &b.AccountID, &b.Card, &b.DueDate, &b.ClosingDate, &total); err != nil {
			return nil, fmt.Errorf("scan cashflow bill: %w", err)
		}
		if total.Valid {
			v := cashflowCentavos(total.Float64)
			b.TotalCents = &v
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate cashflow bills: %w", err)
	}
	return out, nil
}

// cashflowBillRecord is one stored card bill. TotalCents stays nil until the statement total is known.
type cashflowBillRecord struct {
	ID, AccountID, Card, DueDate, ClosingDate string
	TotalCents                                *int64
}

// cashflowBillKey ties a row to a bill of its own account, so a same-id row elsewhere does not count.
type cashflowBillKey struct{ BillID, AccountID string }

// cashflowBillMatches compares each closed bill's statement total with the rows tagged to it.
// Totals are compared as BRL: bills in another currency are not expected, so rows count at Result.Cents.
// The classifier signs card rows as cash effect, so the expected total is the negated sum.
func cashflowBillMatches(bills []cashflowBillRecord, rows []cashflowClassified, today string) []models.CashflowBill {
	expected := map[cashflowBillKey]int64{}
	for _, c := range rows {
		if c.Input.Row.BillID == "" || cashflowIsCardPayment(c.Input) {
			continue
		}
		expected[cashflowBillKey{c.Input.Row.BillID, c.Input.Row.AccountID}] -= c.Result.Cents
	}

	out := make([]models.CashflowBill, 0, len(bills))
	for _, b := range bills {
		item := models.CashflowBill{
			BillID: b.ID, AccountID: b.AccountID, Card: b.Card,
			DueDate: b.DueDate, ClosingDate: b.ClosingDate,
			Status: cashflowBillOpen, TotalCents: b.TotalCents,
		}
		if b.ClosingDate != "" && b.ClosingDate <= today {
			item.Status = cashflowBillClosed
			if b.TotalCents != nil {
				diff := *b.TotalCents - expected[cashflowBillKey{b.ID, b.AccountID}]
				matches := diff == 0
				item.Matches = &matches
				item.DiffCents = &diff
			}
		}
		out = append(out, item)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].DueDate != out[j].DueDate {
			return out[i].DueDate > out[j].DueDate
		}
		return out[i].BillID < out[j].BillID
	})
	return out
}

// cashflowIsCardPayment reads the stored row, not its classification: an owner override or a
// pending status can move a payment out of the card-payment bucket, and it still settles the bill.
func cashflowIsCardPayment(in cashflowInput) bool {
	if in.AccountType != accountTypeCredit || in.Row.Type != txTypeCredit {
		return false
	}
	class := in.Classes[in.Row.PluggyCategoryID].Class
	return class == classCardPayment || class == classCashTransfer
}
