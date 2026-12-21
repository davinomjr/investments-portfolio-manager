package services

import (
	"context"
	"sort"

	"investments-portfolio-manager/backend/internal/models"
)

const (
	cashflowTxDefaultPage     = 1
	cashflowTxDefaultPageSize = 100
	// The cap keeps one response bounded; the drill-down pages instead of returning everything.
	cashflowTxMaxPageSize = 500
)

// CashflowTransactionFilter narrows the drill-down. An empty string means no filter on that field.
type CashflowTransactionFilter struct {
	Month, Category, Bucket string
	Page, PageSize          int
}

// CashflowTransactions returns one page of classified rows, newest date first.
func (s *Service) CashflowTransactions(ctx context.Context, f CashflowTransactionFilter) (models.CashflowTransactionsPage, error) {
	data, err := s.loadCashflow(ctx)
	if err != nil {
		return models.CashflowTransactionsPage{}, err
	}
	items, total := cashflowTransactionRows(data, data.classifyAll(), f)
	page, size := cashflowTxPaging(f)
	return models.CashflowTransactionsPage{Items: items, Total: total, Page: page, PageSize: size}, nil
}

// cashflowValidBucket reports whether a bucket name is one the classifier can return.
func cashflowValidBucket(bucket string) bool {
	return cashflowKnownBuckets[cashflowBucket(bucket)]
}

// ValidCashflowBucket lets the HTTP layer reject unknown buckets before querying.
func ValidCashflowBucket(bucket string) bool {
	return cashflowValidBucket(bucket)
}

// cashflowTransactionRows filters, orders and pages the classified rows. Filtering happens
// before paging, so total counts every match and not only the returned page.
func cashflowTransactionRows(d cashflowData, rows []cashflowClassified, f CashflowTransactionFilter) (items []models.CashflowTransaction, total int) {
	names := make(map[string]cashflowAccount, len(d.Accounts))
	for _, a := range d.Accounts {
		names[a.ID] = a
	}

	matched := make([]cashflowClassified, 0, len(rows))
	for _, r := range rows {
		if f.Month != "" && r.Result.EffectiveMonth != f.Month {
			continue
		}
		if f.Category != "" && r.Result.Category != f.Category {
			continue
		}
		if f.Bucket != "" && string(r.Result.Bucket) != f.Bucket {
			continue
		}
		matched = append(matched, r)
	}
	sort.SliceStable(matched, func(i, j int) bool {
		a, b := matched[i].Input.Row, matched[j].Input.Row
		if a.Date != b.Date {
			return a.Date > b.Date
		}
		return a.ID < b.ID
	})

	page, size := cashflowTxPaging(f)
	items = make([]models.CashflowTransaction, 0, size)
	// Checked before multiplying so a huge page number cannot overflow the start index.
	if page-1 >= len(matched) {
		return items, len(matched)
	}
	start := (page - 1) * size
	for i := start; i < len(matched) && i < start+size; i++ {
		items = append(items, cashflowTransactionView(matched[i], names[matched[i].Input.Row.AccountID]))
	}
	return items, len(matched)
}

func cashflowTransactionView(r cashflowClassified, acc cashflowAccount) models.CashflowTransaction {
	in, res := r.Input, r.Result
	view := models.CashflowTransaction{
		ID:             in.Row.ID,
		AccountID:      in.Row.AccountID,
		Account:        acc.Name,
		AccountType:    in.AccountType,
		Date:           in.Row.Date,
		Description:    in.Row.Description,
		Cents:          res.Cents,
		Bucket:         string(res.Bucket),
		Sub:            res.Sub,
		Category:       res.Category,
		ReviewReason:   res.ReviewReason,
		EffectiveMonth: res.EffectiveMonth,
		EffectiveDate:  res.EffectiveDate,
		Status:         in.Row.Status,
	}
	if o := in.Override; o != nil {
		view.Override = &models.CashflowTransactionOverride{
			Category:    o.Category,
			MonthOffset: o.MonthOffset,
			Kind:        o.Kind,
			Reviewed:    o.Reviewed,
		}
	}
	return view
}

// cashflowTxPaging applies the defaults and the cap. A page below one reads as the first page.
func cashflowTxPaging(f CashflowTransactionFilter) (page, size int) {
	page, size = f.Page, f.PageSize
	if page < cashflowTxDefaultPage {
		page = cashflowTxDefaultPage
	}
	if size <= 0 {
		size = cashflowTxDefaultPageSize
	}
	if size > cashflowTxMaxPageSize {
		size = cashflowTxMaxPageSize
	}
	return page, size
}
