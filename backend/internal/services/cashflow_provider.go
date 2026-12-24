package services

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// providerItemHeld is the provider item id when the provider account is configured and its item is listed,
// else "". A held item is out of every figure until a later step makes it active.
func (s *Service) providerItemHeld() string {
	id := s.Config.Cashflow.ProviderItemID
	if id == "" || id == s.providerActiveItem || !s.providerListed(id) {
		return ""
	}
	return id
}

// providerListed reports whether the item id is among the connected items.
func (s *Service) providerListed(id string) bool {
	for _, listed := range s.Config.PluggyItemIDs {
		if listed == id {
			return true
		}
	}
	return false
}

// providerNotListed reports a configured provider account whose item is not in the connected items. The feature is off.
func (s *Service) providerNotListed() bool {
	id := s.Config.Cashflow.ProviderItemID
	return id != "" && !s.providerListed(id)
}

// positionItemIDs are the connected items the positions sync reads. The provider item is skipped whenever its id is
// configured, so its connection cannot block the Brazilian positions.
func (s *Service) positionItemIDs() []string {
	skip := s.Config.Cashflow.ProviderItemID
	if skip == "" {
		return s.Config.PluggyItemIDs
	}
	out := make([]string, 0, len(s.Config.PluggyItemIDs))
	for _, id := range s.Config.PluggyItemIDs {
		if id != skip {
			out = append(out, id)
		}
	}
	return out
}

// providerOutageFetch reports whether a provider account needs the full history: its last successful transactions
// fetch is older than the window, or unknown, so days the window no longer covers were never read. Other accounts keep the window.
func (s *Service) providerOutageFetch(itemID string, lastFetch sql.NullString) bool {
	if s.Config.Cashflow.ProviderItemID == "" || itemID != s.Config.Cashflow.ProviderItemID {
		return false
	}
	if !lastFetch.Valid || strings.TrimSpace(lastFetch.String) == "" {
		return true
	}
	last, err := time.Parse(time.RFC3339, lastFetch.String)
	if err != nil {
		return true
	}
	return s.pluggyNow().Sub(last) > pluggyTxWindowDays*24*time.Hour
}

// providerFetchMarksComplete reports whether a transactions fetch of the item may count as its complete history. The
// provider item counts only in a run where Pluggy reports it UPDATED and healthy: a load still in progress returns a
// partial history, and a later windowed sync would never read the rest.
func (s *Service) providerFetchMarksComplete(ctx context.Context, itemID string) (bool, error) {
	if s.Config.Cashflow.ProviderItemID == "" || itemID != s.Config.Cashflow.ProviderItemID {
		return true, nil
	}
	var healthError string
	var transactionsUpdated int
	err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(health_error, ''), transactions_updated FROM pluggy_items WHERE item_id = ?`, itemID).Scan(&healthError, &transactionsUpdated)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return transactionsUpdated == 1 && healthError == "", nil
}
