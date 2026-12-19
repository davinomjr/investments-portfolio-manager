package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// pluggyItemHealth is the outcome of checking one Pluggy item for the
// accounts sync. HealthError is our own message (built only from status
// codes or the endpoint + HTTP status code, never from a response body);
// it is empty when the item is healthy.
type pluggyItemHealth struct {
	Healthy     bool
	HealthError string
}

// errPluggyItemHealthUpsert marks a failure to record an item health check
// in pluggy_items. It is distinct from an unhealthy item: an unhealthy or
// unreachable item is reported via pluggyItemHealth (and recorded), while
// this error means the check itself could not be stored.
var errPluggyItemHealthUpsert = errors.New("pluggy item health upsert failed")

// pluggyItemPayload is the subset of Pluggy's GET /items/{id} response the
// accounts sync stores. Plain strings: a JSON null decodes to "".
type pluggyItemPayload struct {
	Status           string `json:"status"`
	ExecutionStatus  string `json:"executionStatus"`
	LastUpdatedAt    string `json:"lastUpdatedAt"`
	ConsentExpiresAt string `json:"consentExpiresAt"`
	NextAutoSyncAt   string `json:"nextAutoSyncAt"`
	Connector        *struct {
		Name string `json:"name"`
	} `json:"connector"`
}

// checkPluggyItemHealth fetches GET /items/{itemID} and upserts the result
// into pluggy_items. Unlike checkPluggyItem — the positions path, which
// fails the whole sync on an unhealthy item — an unhealthy item or a failed
// request is recorded and reported as Healthy=false so the caller can skip
// this item, mark it failed and keep syncing the others:
//
//   - healthy (UPDATED or UPDATING, the same rule as checkPluggyItem):
//     Healthy=true, HealthError="", error=nil.
//   - unhealthy status: Healthy=false, HealthError built from the status
//     and executionStatus codes, error=nil.
//   - request failure (non-200, transport, decode): Healthy=false,
//     HealthError and the returned error carry the endpoint and the HTTP
//     status code only, never a response body. Callers must not abort the
//     whole sync on this error; skip the item and continue.
//   - DB upsert failure: a zero pluggyItemHealth and an error wrapping
//     errPluggyItemHealthUpsert, distinct from "unhealthy" above.
func (s *Service) checkPluggyItemHealth(ctx context.Context, client *http.Client, apiKey, itemID string) (pluggyItemHealth, error) {
	checkedAt := time.Now().UTC().Format(time.RFC3339)
	endpoint := "/items/" + url.PathEscape(itemID)

	// recordFailure stores a row for a check that produced no item payload
	// and reports the item as failed.
	recordFailure := func(healthError string) (pluggyItemHealth, error) {
		health := pluggyItemHealth{Healthy: false, HealthError: healthError}
		if err := s.upsertPluggyItemHealth(ctx, itemID, pluggyItemPayload{}, healthError, checkedAt); err != nil {
			return pluggyItemHealth{}, err
		}
		return health, errors.New(healthError)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.pluggyBaseURL()+endpoint, nil)
	if err != nil {
		return recordFailure(fmt.Sprintf("GET %s: %v", endpoint, err))
	}
	req.Header.Set("X-API-KEY", apiKey)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return recordFailure(fmt.Sprintf("GET %s: %v", endpoint, err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// Endpoint + status code only: a response body can carry personal
		// data and must never reach the error text or health_error.
		return recordFailure(fmt.Sprintf("GET %s: status %d", endpoint, resp.StatusCode))
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var item pluggyItemPayload
	if err := json.Unmarshal(raw, &item); err != nil {
		return recordFailure(fmt.Sprintf("GET %s: decode error", endpoint))
	}

	healthy := item.Status == "UPDATED" || item.Status == "UPDATING"
	healthError := ""
	if !healthy {
		healthError = fmt.Sprintf("GET %s: status %s executionStatus %s", endpoint, item.Status, item.ExecutionStatus)
	}
	if err := s.upsertPluggyItemHealth(ctx, itemID, item, healthError, checkedAt); err != nil {
		return pluggyItemHealth{}, err
	}
	return pluggyItemHealth{Healthy: healthy, HealthError: healthError}, nil
}

// upsertPluggyItemHealth writes one pluggy_items row per item (updated in
// place on a recheck). Every text column is bound as a plain string — ""
// for a JSON null or a failed request — never NULL, including for the NOT
// NULL DEFAULT ” columns.
func (s *Service) upsertPluggyItemHealth(ctx context.Context, itemID string, item pluggyItemPayload, healthError, checkedAt string) error {
	connectorName := ""
	if item.Connector != nil {
		connectorName = item.Connector.Name
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO pluggy_items(
			item_id, connector_name, status, execution_status, last_updated_at,
			consent_expires_at, next_auto_sync_at, health_error, checked_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(item_id) DO UPDATE SET
			connector_name = excluded.connector_name,
			status = excluded.status,
			execution_status = excluded.execution_status,
			last_updated_at = excluded.last_updated_at,
			consent_expires_at = excluded.consent_expires_at,
			next_auto_sync_at = excluded.next_auto_sync_at,
			health_error = excluded.health_error,
			checked_at = excluded.checked_at`,
		itemID,
		connectorName,
		item.Status,
		item.ExecutionStatus,
		item.LastUpdatedAt,
		item.ConsentExpiresAt,
		item.NextAutoSyncAt,
		healthError,
		checkedAt,
	)
	if err != nil {
		return fmt.Errorf("%w: pluggy item %s: %v", errPluggyItemHealthUpsert, itemID, err)
	}
	return nil
}
