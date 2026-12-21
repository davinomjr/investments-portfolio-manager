package services

import (
	"context"
	"fmt"
	"time"

	"investments-portfolio-manager/backend/internal/models"
)

// Overrides are checked across the whole table, not only in-scope items, so an override
// that points at nothing is reported wherever it sits.
const (
	cashflowOrphanOverridesSQL = `SELECT COUNT(*) FROM transaction_overrides o
		WHERE NOT EXISTS (SELECT 1 FROM transactions t WHERE t.id = o.transaction_id)`
	cashflowOverrideNotInSeedSQL = `SELECT COUNT(*) FROM transaction_overrides
		WHERE category <> '' AND category NOT IN (SELECT name FROM cashflow_categories)`
)

// cashflowCreditWindowDays bounds how far back an unsourced bank credit still counts as a
// warning; older ones are assumed to have been dealt with.
const cashflowCreditWindowDays = 60

// cashflowRowWarnings is pure. The unsourced-credit check runs only with a complete source
// configuration, because an incomplete one leaves every source class empty by design.
func cashflowRowWarnings(d cashflowData, rows []cashflowClassified, sourceComplete bool) []models.CashflowWarning {
	out := []models.CashflowWarning{}
	if sourceComplete {
		if n, ok := cashflowUnsourcedCredits(d.Today, rows); ok && n > 0 {
			out = append(out, models.CashflowWarning{
				Code:    models.CashflowWarningCreditsWithoutSource,
				Message: "Recent bank credits have no source, so they are not counted as income.",
				Count:   &n,
			})
		}
	}
	for _, a := range d.Accounts {
		if a.FirstDate == "" || a.HistoryFirstCompleteAt != "" {
			continue
		}
		out = append(out, models.CashflowWarning{
			Code:    models.CashflowWarningAccountNeverCompleted,
			Message: fmt.Sprintf("Account %s/%s has no completed history yet.", a.Type, a.Subtype),
		})
	}
	if n := cashflowUnreadableDates(rows); n > 0 {
		out = append(out, models.CashflowWarning{
			Code:    models.CashflowWarningUnparsedDates,
			Message: "Some transaction dates cannot be read, so those rows are left out of every month.",
			Count:   &n,
		})
	}
	return out
}

// cashflowUnsourcedCredits counts bank credits with no source class dated within the window.
// ok is false when today does not parse, so the window cannot be placed.
func cashflowUnsourcedCredits(today string, rows []cashflowClassified) (int, bool) {
	t, err := time.Parse(cashflowDayLayout, today)
	if err != nil {
		return 0, false
	}
	cutoff := t.AddDate(0, 0, -cashflowCreditWindowDays).Format(cashflowDayLayout)
	n := 0
	for _, r := range rows {
		in := r.Input
		if in.Row.SourceClass != "" || in.Row.Type != txTypeCredit || in.AccountType != accountTypeBank {
			continue
		}
		// Unreadable dates are reported by unparsed_dates; string order would count them as recent.
		date, err := time.Parse(cashflowDayLayout, in.Row.Date)
		if err != nil {
			continue
		}
		if date.Format(cashflowDayLayout) >= cutoff {
			n++
		}
	}
	return n, true
}

func cashflowUnreadableDates(rows []cashflowClassified) int {
	n := 0
	for _, r := range rows {
		if r.Result.EffectiveMonth == "" {
			n++
		}
	}
	return n
}

// cashflowObservabilityFromRows is pure over the loaded data. Override counts are added by
// the caller because they come from the database.
func cashflowObservabilityFromRows(d cashflowData, rows []cashflowClassified) models.CashflowObservability {
	out := models.CashflowObservability{Accounts: []models.CashflowObservabilityAccount{}}
	for _, r := range rows {
		if r.Result.Category == categoryUncategorized {
			out.UncategorizedRows++
		}
	}
	for _, a := range d.Accounts {
		out.Accounts = append(out.Accounts, models.CashflowObservabilityAccount{
			Type:                   a.Type,
			Subtype:                a.Subtype,
			HistoryCompleteAt:      a.HistoryCompleteAt,
			HistoryFirstCompleteAt: a.HistoryFirstCompleteAt,
			HasTransactions:        a.TxCount > 0,
		})
	}
	return out
}

// cashflowObservability adds the override counts that need the database.
func (s *Service) cashflowObservability(ctx context.Context, d cashflowData, rows []cashflowClassified) (models.CashflowObservability, error) {
	out := cashflowObservabilityFromRows(d, rows)
	if err := s.DB.QueryRowContext(ctx, cashflowOrphanOverridesSQL).Scan(&out.OrphanOverrides); err != nil {
		return models.CashflowObservability{}, err
	}
	if err := s.DB.QueryRowContext(ctx, cashflowOverrideNotInSeedSQL).Scan(&out.OverrideCategoriesNotInSeed); err != nil {
		return models.CashflowObservability{}, err
	}
	return out, nil
}
