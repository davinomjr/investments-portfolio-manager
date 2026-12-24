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
	cashflowOverrideNotInSeedSQL = `SELECT COUNT(*) FROM transaction_overrides o
		WHERE o.category <> '' AND o.category NOT IN (SELECT name FROM cashflow_category_kinds)
		AND NOT EXISTS (SELECT 1 FROM transactions t JOIN accounts a ON a.id = t.account_id
			WHERE t.id = o.transaction_id
			AND (a.item_id = ? OR (a.item_id <> ? AND EXISTS (SELECT 1 FROM accounts f WHERE f.item_id = a.item_id AND f.currency NOT IN ` + cashflowReaisCurrenciesSQL + `))))`
)

// cashflowProviderNotListedWarnings reports a configured provider account whose item is not connected. Code only, no ids.
func cashflowProviderNotListedWarnings(d cashflowData) []models.CashflowWarning {
	if !d.ProviderNotListed {
		return nil
	}
	return []models.CashflowWarning{{
		Code:    models.CashflowWarningProviderNotListed,
		Message: "The provider account is configured but its item is not connected, so it is off.",
	}}
}

// cashflowProviderNotReadyWarnings reports a connected provider account whose figures are not counted yet. Code only.
func cashflowProviderNotReadyWarnings(d cashflowData) []models.CashflowWarning {
	if d.ProviderHeld == "" {
		return nil
	}
	return []models.CashflowWarning{{
		Code:    models.CashflowWarningProviderNotReady,
		Message: "The provider account is connected but not ready yet, so its figures are not counted.",
	}}
}

// cashflowHeldOutWarnings reports the held-out items. Counts only: no item or account id, no amounts.
// A held item always has an account, so zero accounts means only the held provider item, which its not-ready notice covers.
func cashflowHeldOutWarnings(d cashflowData) []models.CashflowWarning {
	if len(d.HeldOutItems) == 0 || d.HeldOutAccounts == 0 {
		return nil
	}
	n := d.HeldOutAccounts
	return []models.CashflowWarning{{
		Code:    models.CashflowWarningForeignAccountHeldOut,
		Message: "A connected item has an account in another currency, so its rows are left out of every figure.",
		Count:   &n,
	}}
}

// cashflowCreditWindowDays bounds the recent-credit counts. Older credits are not looked at.
const cashflowCreditWindowDays = 60

// cashflowRowWarnings is pure. The unsourced-credit check runs only with a complete source
// configuration: an incomplete one already carries its own warnings and leaves classes
// partial on purpose.
func cashflowRowWarnings(d cashflowData, rows []cashflowClassified, sourceComplete bool) []models.CashflowWarning {
	out := []models.CashflowWarning{}
	if sourceComplete {
		if n, nothingSourced := cashflowUnsourcedCreditsOnly(d.Today, rows); nothingSourced {
			out = append(out, models.CashflowWarning{
				Code:    models.CashflowWarningCreditsWithoutSource,
				Message: "No recent bank credit has a source class, so source classification may not be working.",
				Count:   &n,
			})
		}
	}
	for _, a := range d.Accounts {
		// An empty account and a first fetch still in progress look the same here, so both warn.
		if a.HistoryFirstCompleteAt != "" {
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

// cashflowRecentBankCredits counts bank credits in the window, split by whether the row has
// a source class. ok is false when today does not parse, so the window cannot be placed.
// Unreadable row dates are skipped: unparsed_dates reports them.
func cashflowRecentBankCredits(today string, rows []cashflowClassified) (unsourced, sourced int, ok bool) {
	t, err := time.Parse(cashflowDayLayout, today)
	if err != nil {
		return 0, 0, false
	}
	cutoff := t.AddDate(0, 0, -cashflowCreditWindowDays).Format(cashflowDayLayout)
	for _, r := range rows {
		in := r.Input
		if in.Row.Type != txTypeCredit || in.AccountType != accountTypeBank || in.Provider {
			continue
		}
		date, err := time.Parse(cashflowDayLayout, in.Row.Date)
		if err != nil || date.Format(cashflowDayLayout) < cutoff {
			continue
		}
		if in.Row.SourceClass == "" {
			unsourced++
		} else {
			sourced++
		}
	}
	return unsourced, sourced, true
}

// cashflowUnsourcedCreditsOnly reports the recent credit count and whether there is at least
// one recent credit and none of them has a source class: nothing is being classified at all.
func cashflowUnsourcedCreditsOnly(today string, rows []cashflowClassified) (int, bool) {
	unsourced, sourced, ok := cashflowRecentBankCredits(today, rows)
	return unsourced, ok && unsourced > 0 && sourced == 0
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
		if r.Input.Row.Currency == "" {
			out.RowsWithoutCurrency++
		}
		if r.Result.NoAmount {
			out.RowsWithoutReaisAmount++
		}
	}
	if unsourced, _, ok := cashflowRecentBankCredits(d.Today, rows); ok {
		out.RecentCreditsWithoutSource = unsourced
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
	if err := s.DB.QueryRowContext(ctx, cashflowOverrideNotInSeedSQL, d.ProviderHeld, d.ActiveItem).Scan(&out.OverrideCategoriesNotInSeed); err != nil {
		return models.CashflowObservability{}, err
	}
	return out, nil
}
