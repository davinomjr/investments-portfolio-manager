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
	// Sub keeps the rows with that move or investment sub; it must be one of cashflowKnownSubs.
	Sub string
	// RuleID keeps the rows that rule decides, in every month. It must name a stored rule.
	RuleID string
	// ThroughDay keeps rows whose effective day is on or before it. Zero means no cutoff.
	ThroughDay int
	// DoubleCount keeps the rows the provider double-count warning counts, in every month.
	DoubleCount    bool
	Page, PageSize int
}

// CashflowTransactions returns one page of classified rows, newest date first. An unknown RuleID is
// ErrCashflowRuleNotFound.
func (s *Service) CashflowTransactions(ctx context.Context, f CashflowTransactionFilter) (models.CashflowTransactionsPage, error) {
	data, err := s.loadCashflow(ctx)
	if err != nil {
		return models.CashflowTransactionsPage{}, err
	}
	if f.RuleID != "" && !cashflowRuleStored(data, f.RuleID) {
		return models.CashflowTransactionsPage{}, ErrCashflowRuleNotFound
	}
	items, total := cashflowTransactionRows(data, data.classifyAll(), f)
	page, size := cashflowTxPaging(f)
	return models.CashflowTransactionsPage{Items: items, Total: total, Page: page, PageSize: size}, nil
}

// ValidCashflowBucket reports whether a bucket name is one the classifier can return.
func ValidCashflowBucket(bucket string) bool {
	return cashflowKnownBuckets[cashflowBucket(bucket)]
}

// ValidCashflowSub reports whether a sub name is one the classifier can return.
func ValidCashflowSub(sub string) bool {
	return cashflowKnownSubs[sub]
}

// cashflowTransactionRows filters, orders and pages the classified rows. Filtering happens
// before paging, so total counts every match and not only the returned page.
func cashflowTransactionRows(d cashflowData, rows []cashflowClassified, f CashflowTransactionFilter) (items []models.CashflowTransaction, total int) {
	names := cashflowAccountNames(d)

	matched := make([]cashflowClassified, 0, len(rows))
	for _, r := range rows {
		if f.Month != "" && r.Result.EffectiveMonth != f.Month {
			continue
		}
		if f.Category != "" && r.Result.Category != f.Category {
			continue
		}
		if f.RuleID != "" && r.Result.RuleID != f.RuleID {
			continue
		}
		if f.Bucket != "" && string(r.Result.Bucket) != f.Bucket {
			continue
		}
		if f.Sub != "" && r.Result.Sub != f.Sub {
			continue
		}
		if f.ThroughDay > 0 && !cashflowEffectiveThrough(r, f.ThroughDay) {
			continue
		}
		if f.DoubleCount && !providerDoubleCountRow(r.Input) {
			continue
		}
		matched = append(matched, r)
	}
	sort.SliceStable(matched, func(i, j int) bool { return cashflowNewestFirst(matched[i], matched[j]) })

	page, size := cashflowTxPaging(f)
	return cashflowPageRows(matched, names, page, size), len(matched)
}

// cashflowPageRows cuts one page from already ordered rows. It is the only place the row
// endpoints slice a page, so the overflow guard lives here once.
func cashflowPageRows(matched []cashflowClassified, names map[string]cashflowAccount, page, size int) []models.CashflowTransaction {
	start, end := cashflowPageSpan(len(matched), page, size)
	items := make([]models.CashflowTransaction, 0, end-start)
	for i := start; i < end; i++ {
		items = append(items, cashflowTransactionView(matched[i], names[matched[i].Input.Row.AccountID]))
	}
	return items
}

// cashflowPageSpan returns the half-open range of one page of n rows, for a page of at least 1 and a size of at
// least 1. A page past the last is empty. The page is compared before it is multiplied, so a huge page number
// cannot overflow the start index.
func cashflowPageSpan(n, page, size int) (start, end int) {
	pages := (n + size - 1) / size
	if page-1 >= pages {
		return n, n
	}
	start = (page - 1) * size
	return start, min(start+size, n)
}

// cashflowAccountNames indexes the loaded accounts by id.
func cashflowAccountNames(d cashflowData) map[string]cashflowAccount {
	names := make(map[string]cashflowAccount, len(d.Accounts))
	for _, a := range d.Accounts {
		names[a.ID] = a
	}
	return names
}

// cashflowNewestFirst orders by date descending, then id. The id breaks date ties so a row
// never repeats or disappears across pages.
func cashflowNewestFirst(a, b cashflowClassified) bool {
	ra, rb := a.Input.Row, b.Input.Row
	if ra.Date != rb.Date {
		return ra.Date > rb.Date
	}
	return ra.ID < rb.ID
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
		NoAmount:       res.NoAmount,
		Bucket:         string(res.Bucket),
		NaturalKind:    cashflowNaturalKind(in),
		Sub:            res.Sub,
		Category:       res.Category,
		ReviewReason:   res.ReviewReason,
		EffectiveMonth: res.EffectiveMonth,
		EffectiveDate:  res.EffectiveDate,
		Status:         in.Row.Status,
		MoveTypes:      cashflowMoveTypeNames(in.AccountType, in.Row.Type),
		CardPurchase:   cashflowCardPurchase(in.AccountType, in.Row.Type),
	}
	if res.RuleID != "" {
		id, match := res.RuleID, res.RuleMatch
		view.RuleID = &id
		view.RuleMatch = &match
	}
	if c := in.Row.Conversion; c != nil {
		dollars := c.DollarCents
		view.DollarCents = &dollars
		if c.HasRate {
			rate, provisional := c.Rate, c.Provisional
			view.Rate = &rate
			view.RateProvisional = &provisional
		}
	}
	if o := in.Override; o != nil {
		view.Override = &models.CashflowTransactionOverride{
			Category:    o.Category,
			MonthOffset: o.MonthOffset,
			Kind:        o.Kind,
			Reviewed:    o.Reviewed,
		}
		if o.MoveType != "" {
			mt := o.MoveType
			view.Override.MoveType = &mt
		}
	}
	return view
}

// cashflowTxPaging applies the defaults and the cap. A page below one reads as the first page.
func cashflowTxPaging(f CashflowTransactionFilter) (page, size int) {
	return cashflowPageBounds(f.Page, f.PageSize)
}

// cashflowPageBounds is the paging rule both row endpoints share: the defaults, the cap and
// a page below one reads as the first page.
func cashflowPageBounds(page, size int) (int, int) {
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
