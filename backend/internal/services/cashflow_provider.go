package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// providerState is the provider account's state as one request sees it. Held is the configured, listed item while
// it is not ready: out of every figure. Active is that item once it is ready: its rows are read and converted.
// Both are "" when the feature is off. NotListed is set when the item is configured but not connected.
type providerState struct {
	Held, Active string
	NotListed    bool
}

// providerStateSQL reads the one activation row. An absent row means the item is not active.
const providerStateSQL = `SELECT item_id, COALESCE(ready_at, '') FROM cashflow_provider_activation WHERE id = 1`

// providerStateOn reads the provider state over q. Callers read it once per request, on the connection that
// holds their snapshot or write lock, so the pool is never asked for a second connection.
func (s *Service) providerStateOn(ctx context.Context, q cashflowRowsQuerier) (providerState, error) {
	id := s.Config.Cashflow.ProviderItemID
	if id == "" {
		return providerState{}, nil
	}
	if !s.providerListed(id) {
		return providerState{NotListed: true}, nil
	}
	var item, readyAt string
	err := q.QueryRowContext(ctx, providerStateSQL).Scan(&item, &readyAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return providerState{}, fmt.Errorf("read provider state: %w", err)
	}
	if item == id && readyAt != "" && s.providerVariablesSet() {
		return providerState{Active: id}, nil
	}
	return providerState{Held: id}, nil
}

// providerVariablesSet reports whether the three provider variables are all set. Startup refuses a partial set,
// so this only guards a Service built in code.
func (s *Service) providerVariablesSet() bool {
	c := s.Config.Cashflow
	return c.ProviderItemID != "" && len(c.ProviderRSUMarkers) > 0 && len(c.ProviderBrokerMarkers) > 0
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
