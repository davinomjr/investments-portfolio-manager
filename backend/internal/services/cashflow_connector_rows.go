package services

import (
	"cmp"
	"context"
	"slices"

	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/redact"
)

const (
	connectorDateMonth = "effective_month"
	connectorDateDay   = "effective_date"
)

// Transactions returns one page of matched rows and the totals of every match.
func (s *Service) Transactions(ctx context.Context, f models.TransactionFilter) (models.Transactions, error) {
	d, err := s.loadCashflow(ctx)
	if err != nil {
		return models.Transactions{}, err
	}
	return connectorTransactions(d, d.classifyAll(), f, redact.Description), nil
}

// connectorTransactions takes rows already classified on the stored text, so clean only
// changes what is shown.
func connectorTransactions(d cashflowData, rows []cashflowClassified, f models.TransactionFilter, clean func(string) redact.Cleaned) models.Transactions {
	labels := map[string]string{}
	for _, l := range cashflowAccountLabels(d) {
		labels[l.ID] = l.Label
	}
	out := models.Transactions{DateUsed: connectorDateDay, Rows: []models.Transaction{}}
	if f.Month != "" {
		out.DateUsed = connectorDateMonth
	}
	totals := models.TransactionTotals{ByBucket: map[string]models.MoneyTotals{}}

	var matched []cashflowClassified
	for _, r := range rows {
		// Every filter but the amount belongs here, so a row with no amount that passes them is counted.
		if !connectorKeeps(f, r.Result, labels[r.Input.Row.AccountID]) {
			continue
		}
		if r.Result.NoAmount {
			totals.LeftOutNoAmount++
		}
		if f.MinCents > 0 && (r.Result.NoAmount || max(r.Result.Cents, -r.Result.Cents) < f.MinCents) {
			continue
		}
		matched = append(matched, r)
		if r.Result.Bucket == bucketCommitted {
			connectorAddMoney(&totals.Committed, r.Result.Cents)
			continue
		}
		connectorAddMoney(&totals.MoneyTotals, r.Result.Cents)
		bucket := totals.ByBucket[string(r.Result.Bucket)]
		connectorAddMoney(&bucket, r.Result.Cents)
		totals.ByBucket[string(r.Result.Bucket)] = bucket
	}
	out.Totals, out.Total = totals, len(matched)

	slices.SortFunc(matched, func(a, b cashflowClassified) int {
		return cmp.Or(cmp.Compare(b.Result.EffectiveDate, a.Result.EffectiveDate), cmp.Compare(a.Input.Row.ID, b.Input.Row.ID))
	})
	out.Page, out.PageSize = cashflowPageBounds(f.Page, f.PageSize)
	start, end := cashflowPageSpan(len(matched), out.Page, out.PageSize)
	for _, r := range matched[start:end] {
		row := models.Transaction{
			Date:        r.Result.EffectiveDate,
			Description: clean(r.Input.Row.Description).Text,
			Account:     labels[r.Input.Row.AccountID],
			Category:    r.Result.Category,
			Bucket:      string(r.Result.Bucket),
			Status:      r.Input.Row.Status,
		}
		if !r.Result.NoAmount {
			cents := r.Result.Cents
			row.AmountCents = &cents
		}
		out.Rows = append(out.Rows, row)
	}
	return out
}

func connectorKeeps(f models.TransactionFilter, res cashflowResult, account string) bool {
	switch {
	case f.Month != "" && res.EffectiveMonth != f.Month,
		f.From != "" && res.EffectiveDate < f.From,
		// An empty date sorts before every day, so To alone would let it through.
		f.To != "" && (res.EffectiveDate == "" || res.EffectiveDate > f.To),
		f.Category != "" && res.Category != f.Category,
		f.Bucket != "" && string(res.Bucket) != f.Bucket,
		f.Account != "" && account != f.Account:
		return false
	}
	return true
}

// A row with no amount has zero cents, so it adds to the count and to neither sum.
func connectorAddMoney(m *models.MoneyTotals, cents int64) {
	m.Rows++
	if cents < 0 {
		m.OutCents -= cents
	} else {
		m.InCents += cents
	}
}
