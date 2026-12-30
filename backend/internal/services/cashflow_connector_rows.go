package services

import (
	"context"
	"maps"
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
	if err := connectorCheckText(f.Text); err != nil {
		return models.Transactions{}, err
	}
	d, err := s.loadCashflow(ctx)
	if err != nil {
		return models.Transactions{}, err
	}
	return connectorTransactions(d, d.classifyAll(), f, redact.Description), nil
}

// TransactionList returns every match, so the caller can cut its own pages from one read.
// Status and warnings are the summary's, built from the same snapshot as the rows.
func (s *Service) TransactionList(ctx context.Context, f models.TransactionFilter) (models.TransactionList, error) {
	if err := connectorCheckText(f.Text); err != nil {
		return models.TransactionList{}, err
	}
	d, raw, err := s.cashflowSnapshot(ctx)
	if err != nil {
		return models.TransactionList{}, err
	}
	summary, err := s.summaryFrom(ctx, d, raw)
	if err != nil {
		return models.TransactionList{}, err
	}
	f.All = true
	rows := d.classifyAll()
	categories, months, accounts := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, r := range rows {
		categories[r.Result.Category] = true
		months[r.Result.EffectiveMonth] = true
	}
	for _, l := range cashflowAccountLabels(d) {
		accounts[l.Label] = true
	}
	// An empty name cannot be sent as a filter.
	names := func(set map[string]bool) []string {
		delete(set, "")
		return slices.Sorted(maps.Keys(set))
	}
	stored := names(months)
	return models.TransactionList{
		IncompleteMonths: d.connectorIncompleteMonths(f, stored),
		Transactions:     connectorTransactions(d, rows, f, redact.Description),
		Status:           summary.Status,
		Warnings:         summary.Warnings,
		RulesImport:      summary.RulesImport,
		Categories:       names(categories),
		Months:           stored,
		Accounts:         names(accounts),
	}, nil
}

// connectorIncompleteMonths walks the months the period touches, up to last month. An open
// start begins at the oldest month with rows; stored is sorted.
func (d cashflowData) connectorIncompleteMonths(f models.TransactionFilter, stored []string) []string {
	last := cashflowAddMonths(cashflowMonthOf(d.Today), -1)
	start, end := f.Month, f.Month
	if f.Month == "" {
		start, end = cashflowMonthOf(f.From), cashflowMonthOf(f.To)
		if end == "" {
			end = last
		}
		if start == "" && len(stored) > 0 {
			// A period that ends before the oldest rows still touches its last month.
			start = min(stored[0], cashflowMonthOf(f.To))
			if f.To == "" {
				start = stored[0]
			}
		}
	}
	end = min(end, last)
	// AddMonths keeps "" at "", so an empty bound would never end the loop.
	if start == "" || end == "" {
		return nil
	}
	var out []string
	for m := start; m != "" && m <= end; m = cashflowAddMonths(m, 1) {
		if !d.monthCoverage(m).Full {
			out = append(out, m)
		}
	}
	return out
}

func connectorCheckText(text string) error {
	if len(text) > CashflowSearchMaxQueryBytes || !ValidCashflowSearchTerms(text) {
		return models.ErrTextTooLong
	}
	return nil
}

// connectorTransactions takes rows already classified on the stored text, so clean only
// changes what is shown.
func connectorTransactions(d cashflowData, rows []cashflowClassified, f models.TransactionFilter, clean func(string) redact.Cleaned) models.Transactions {
	labels := map[string]string{}
	for _, l := range cashflowAccountLabels(d) {
		labels[l.ID] = l.Label
	}
	out := models.Transactions{DateUsed: connectorDateDay,
		Rows: []models.Transaction{}, LeftOut: []models.Transaction{}}
	if f.Month != "" {
		out.DateUsed = connectorDateMonth
	}
	totals := models.TransactionTotals{ByBucket: map[string]models.MoneyTotals{}}

	terms := cashflowSearchTerms(f.Text)
	query := newCashflowSearchQuery(terms)

	var matched, leftOut []cashflowClassified
	for _, r := range rows {
		// Every filter but the amount belongs here, so a row with no amount that passes them is counted.
		if !connectorKeeps(f, r.Result, labels[r.Input.Row.AccountID]) {
			continue
		}
		if len(terms) > 0 {
			shown := clean(r.Input.Row.Description).Matcher()
			if !query.every(r.Result.Cents, !r.Result.NoAmount, func(i int) bool { return shown(terms[i]) }) {
				continue
			}
		}
		if !r.Result.NoAmount && f.MinCents > 0 && max(r.Result.Cents, -r.Result.Cents) < f.MinCents {
			continue
		}
		out.MovedMonth = out.MovedMonth || r.Result.EffectiveMonth != cashflowMonthOf(r.Input.Row.Date)
		if r.Result.NoAmount {
			totals.LeftOutNoAmount++
			if f.MinCents > 0 {
				leftOut = append(leftOut, r)
				continue
			}
		}
		matched = append(matched, r)
		// Every match, not only the page: the totals cover them all.
		out.RateProvisional = out.RateProvisional || cashflowRateProvisional(r)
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

	slices.SortFunc(matched, connectorNewestFirst)
	slices.SortFunc(leftOut, connectorNewestFirst)
	out.Page, out.PageSize = cashflowPageBounds(f.Page, f.PageSize)
	start, end := cashflowPageSpan(len(matched), out.Page, out.PageSize)
	if f.All {
		out.Page, out.PageSize, start, end = 1, len(matched), 0, len(matched)
	}
	for _, r := range matched[start:end] {
		out.Rows = append(out.Rows, connectorRow(r, labels, clean))
	}
	for _, r := range leftOut {
		out.LeftOut = append(out.LeftOut, connectorRow(r, labels, clean))
	}
	return out
}

func connectorNewestFirst(a, b cashflowClassified) int {
	if cashflowNewestFirst(a, b) {
		return -1
	}
	if cashflowNewestFirst(b, a) {
		return 1
	}
	return 0
}

// Date is the transaction's own day, also when the owner moved it to another month.
func connectorRow(r cashflowClassified, labels map[string]string, clean func(string) redact.Cleaned) models.Transaction {
	row := models.Transaction{
		Date:        r.Input.Row.Date,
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
	return row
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
