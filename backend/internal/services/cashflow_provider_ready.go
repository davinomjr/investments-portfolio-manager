package services

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"investments-portfolio-manager/backend/internal/textfold"
)

// providerItemUpdated is the only Pluggy item status that means a finished load.
const providerItemUpdated = "UPDATED"

const (
	providerActivationSQL    = `SELECT item_id, activated_at, COALESCE(ready_at, '') FROM cashflow_provider_activation WHERE id = 1`
	providerItemStateSQL     = `SELECT COALESCE(status, ''), COALESCE(health_error, '') FROM pluggy_items WHERE item_id = ?`
	providerAccountsSQL      = `SELECT COALESCE(history_first_complete_at, ''), COALESCE(history_complete_at, '') FROM accounts WHERE item_id = ?`
	providerBankFirstDateSQL = `SELECT COALESCE(MIN(t.date), '') FROM transactions t JOIN accounts a ON a.id = t.account_id WHERE a.item_id <> ? AND a.currency IN ('', 'BRL') AND t.date <> ''`
	providerRowsSQL          = `SELECT COALESCE(a.currency, ''), t.type, t.description, t.date FROM transactions t JOIN accounts a ON a.id = t.account_id WHERE a.item_id = ?`
	providerReadySQL         = `UPDATE cashflow_provider_activation SET ready_at = ? WHERE id = 1 AND item_id = ? AND ready_at IS NULL`
)

// providerMarkerMatch reports whether a stored description contains a marker, ignoring case and accents. A blank
// marker matches nothing, so an empty setting never opens the gate.
func providerMarkerMatch(description string, markers []string) bool {
	folded := textfold.Fold(description)
	for _, m := range markers {
		if want := textfold.Fold(strings.TrimSpace(m)); want != "" && strings.Contains(folded, want) {
			return true
		}
	}
	return false
}

// providerRSURow is a dollar credit with an RSU text. A debit with the same text is not income.
func providerRSURow(currency, txType, description string, markers []string) bool {
	return currency == fxDollarCurrency && txType == "CREDIT" && providerMarkerMatch(description, markers)
}

// providerBrokerRow is a dollar row, either way, with a broker text.
func providerBrokerRow(currency, description string, markers []string) bool {
	return currency == fxDollarCurrency && providerMarkerMatch(description, markers)
}

// providerReadyFacts are the gate's inputs, read once from the stored rows.
type providerReadyFacts struct {
	Accounts          int
	FirstComplete     bool   // every account has history_first_complete_at
	FullAfterActivate bool   // every account has a full fetch at or after activation
	ItemUpdated       bool   // status UPDATED and no health error
	RSUMatch          bool   // a dollar credit with an RSU text
	BrokerMatch       bool   // a dollar row with a broker text
	FirstBankMonth    string // YYYY-MM of the first bank row, "" when none
	FirstRowMonth     string // YYYY-MM of the item's first row, "" when none
	RatesMissing      int    // dollar rows since the first bank month with no usable rate
}

// ready is true only when every condition holds at once.
func (f providerReadyFacts) ready() bool {
	return f.Accounts > 0 && f.FirstComplete && f.FullAfterActivate && f.ItemUpdated &&
		f.RSUMatch && f.BrokerMatch &&
		f.FirstBankMonth != "" && f.FirstRowMonth != "" && f.FirstRowMonth <= f.FirstBankMonth &&
		f.RatesMissing == 0
}

// providerMonth is the YYYY-MM of a valid day, or "" for anything else.
func providerMonth(day string) string {
	if !validFxDay(day) {
		return ""
	}
	return day[:7]
}

// providerReadyFactsFor reads the gate inputs for one item. activatedAt and the stored times are UTC RFC3339,
// so they compare as text.
func (s *Service) providerReadyFactsFor(ctx context.Context, itemID, activatedAt string) (providerReadyFacts, error) {
	var f providerReadyFacts
	var status, healthError string
	err := s.DB.QueryRowContext(ctx, providerItemStateSQL, itemID).Scan(&status, &healthError)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return f, err
	}
	f.ItemUpdated = status == providerItemUpdated && healthError == ""

	accounts, err := s.DB.QueryContext(ctx, providerAccountsSQL, itemID)
	if err != nil {
		return f, err
	}
	f.FirstComplete, f.FullAfterActivate = true, true
	for accounts.Next() {
		var firstDone, lastDone string
		if err := accounts.Scan(&firstDone, &lastDone); err != nil {
			_ = accounts.Close()
			return f, err
		}
		f.Accounts++
		if firstDone == "" {
			f.FirstComplete = false
		}
		if lastDone == "" || lastDone < activatedAt {
			f.FullAfterActivate = false
		}
	}
	if err := accounts.Err(); err != nil {
		_ = accounts.Close()
		return f, err
	}
	_ = accounts.Close()

	var bankFirst string
	if err := s.DB.QueryRowContext(ctx, providerBankFirstDateSQL, itemID).Scan(&bankFirst); err != nil {
		return f, err
	}
	f.FirstBankMonth = providerMonth(bankFirst)

	// The rows are read into memory first: the pool has one connection, and the rate lookups below need it.
	type providerRow struct{ currency, txType, description, day string }
	var all []providerRow
	rows, err := s.DB.QueryContext(ctx, providerRowsSQL, itemID)
	if err != nil {
		return f, err
	}
	for rows.Next() {
		var r providerRow
		if err := rows.Scan(&r.currency, &r.txType, &r.description, &r.day); err != nil {
			_ = rows.Close()
			return f, err
		}
		all = append(all, r)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return f, err
	}
	_ = rows.Close()

	rateKnown := map[string]bool{}
	cfg := s.Config.Cashflow
	for _, r := range all {
		currency, txType, description, day := r.currency, r.txType, r.description, r.day
		month := providerMonth(day)
		if month != "" && (f.FirstRowMonth == "" || month < f.FirstRowMonth) {
			f.FirstRowMonth = month
		}
		if providerRSURow(currency, txType, description, cfg.ProviderRSUMarkers) {
			f.RSUMatch = true
		}
		if providerBrokerRow(currency, description, cfg.ProviderBrokerMarkers) {
			f.BrokerMatch = true
		}
		if currency != fxDollarCurrency || f.FirstBankMonth == "" || (month != "" && month < f.FirstBankMonth) {
			continue
		}
		if month == "" {
			f.RatesMissing++
			continue
		}
		ok, known := rateKnown[day]
		if !known {
			_, ok, err = fxRateFor(ctx, s.DB, fxDollarCurrency, day)
			if err != nil {
				return f, err
			}
			rateKnown[day] = ok
		}
		if !ok {
			f.RatesMissing++
		}
	}
	return f, nil
}

// recordProviderReady stores ready_at for the active provider item once every gate condition holds. It runs in the
// accounts job only; requests never compute it. A stored ready_at is kept for that item id.
func (s *Service) recordProviderReady(ctx context.Context, now string) error {
	var itemID, activatedAt, readyAt string
	err := s.DB.QueryRowContext(ctx, providerActivationSQL).Scan(&itemID, &activatedAt, &readyAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if readyAt != "" || itemID != s.Config.Cashflow.ProviderItemID || s.providerItemHeld() == "" {
		return nil
	}
	facts, err := s.providerReadyFactsFor(ctx, itemID, activatedAt)
	if err != nil {
		return err
	}
	if !facts.ready() {
		return nil
	}
	_, err = s.DB.ExecContext(ctx, providerReadySQL, now, itemID)
	return err
}
