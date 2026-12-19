package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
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

// sanitizePluggyItemCode caps a Pluggy status code for use in health_error
// and the stored columns: at most 64 characters, only [A-Za-z0-9_], with
// every other character replaced by '_'. A status code from a response
// must never be able to smuggle long or odd text (or a response body
// fragment) into our own columns.
func sanitizePluggyItemCode(value string) string {
	const maxLen = 64
	var b strings.Builder
	b.Grow(maxLen)
	n := 0
	for _, r := range value {
		if n >= maxLen {
			break
		}
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
		n++
	}
	return b.String()
}

// checkPluggyItemHealth fetches GET /items/{itemID} and upserts the result
// into pluggy_items. Unlike checkPluggyItem — the positions path, which
// fails the whole sync on an unhealthy item — an unhealthy item or a failed
// request is recorded and reported as Healthy=false with a nil error, so
// the caller can skip this item, mark it failed and keep syncing the
// others. The error return is non-nil only when the check could not be
// recorded, or the request could not be built, so a caller doing
// `if err != nil { return err }` is correct:
//
//   - healthy (UPDATED or UPDATING, the same rule as checkPluggyItem):
//     Healthy=true, HealthError="", error=nil.
//   - unhealthy status: Healthy=false, HealthError built from the
//     (sanitized) status and executionStatus codes, error=nil.
//   - request failure (non-200, transport, decode): Healthy=false and
//     HealthError carries the endpoint and either the HTTP status code or
//     our own fixed cause text (request failed / invalid response / the
//     context error), never a body or URL host.
//     error=nil: this item is skipped and marked failed, the rest of the
//     sync continues. A failure caused by a cancelled or expired context
//     is still recorded (see recordFailure).
//   - DB upsert failure: a zero pluggyItemHealth and an error wrapping
//     errPluggyItemHealthUpsert, distinct from "unhealthy" above.
func (s *Service) checkPluggyItemHealth(ctx context.Context, client *http.Client, apiKey, itemID string) (pluggyItemHealth, error) {
	checkedAt := time.Now().UTC().Format(time.RFC3339)
	endpoint := "/items/" + url.PathEscape(itemID)

	// recordFailure stores a check that produced no item payload and
	// reports the item as failed. Only health_error and checked_at are
	// written (see recordPluggyItemHealthFailure): the last good status and
	// dates stay as stored. Recording uses a context without cancellation:
	// when ctx is already done (the usual cause of the failure being
	// recorded), a plain ctx would make the upsert fail too and the failure
	// would be lost or misreported as a DB error.
	recordFailure := func(healthError string) (pluggyItemHealth, error) {
		health := pluggyItemHealth{Healthy: false, HealthError: healthError}
		if err := s.recordPluggyItemHealthFailure(context.WithoutCancel(ctx), itemID, healthError, checkedAt); err != nil {
			return pluggyItemHealth{}, err
		}
		return health, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.pluggyBaseURL()+endpoint, nil)
	if err != nil {
		// Never return the raw error: it contains the base URL (host).
		return pluggyItemHealth{}, fmt.Errorf("GET %s: build request failed", endpoint)
	}
	req.Header.Set("X-API-KEY", apiKey)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		// Never format the *url.Error: it carries the full URL (host) and
		// transport detail. The cause is either our own "request failed"
		// or, when the context is done, the ctx.Err() text.
		healthError := fmt.Sprintf("GET %s: request failed", endpoint)
		if ctxErr := ctx.Err(); ctxErr != nil {
			healthError = fmt.Sprintf("GET %s: %s", endpoint, ctxErr.Error())
		}
		return recordFailure(healthError)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// Endpoint + status code only: a response body can carry personal
		// data and must never reach health_error.
		return recordFailure(fmt.Sprintf("GET %s: status %d", endpoint, resp.StatusCode))
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var item pluggyItemPayload
	if err := json.Unmarshal(raw, &item); err != nil {
		return recordFailure(fmt.Sprintf("GET %s: invalid response", endpoint))
	}
	// Cap/sanitize the codes before they are used in health_error or
	// stored, so neither place can carry an over-long or odd code.
	item.Status = sanitizePluggyItemCode(item.Status)
	item.ExecutionStatus = sanitizePluggyItemCode(item.ExecutionStatus)

	healthy := item.Status == "UPDATED" || item.Status == "UPDATING"
	healthError := ""
	if !healthy {
		healthError = fmt.Sprintf("GET %s: status %s executionStatus %s", endpoint, item.Status, item.ExecutionStatus)
	}
	if err := s.upsertPluggyItemHealth(context.WithoutCancel(ctx), itemID, item, healthError, checkedAt); err != nil {
		return pluggyItemHealth{}, err
	}
	return pluggyItemHealth{Healthy: healthy, HealthError: healthError}, nil
}

// recordPluggyItemHealthFailure stores a failed health check (decision D7).
// The item payload is unknown, so only health_error and checked_at change
// on an existing row: status, execution_status, last_updated_at,
// consent_expires_at, next_auto_sync_at and connector_name keep their last
// stored values. A fresh row (no earlier good response) is inserted with
// empty status and dates, so the columns are never NULL. A later 200 with
// any status overwrites everything (upsertPluggyItemHealth).
func (s *Service) recordPluggyItemHealthFailure(ctx context.Context, itemID, healthError, checkedAt string) error {
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO pluggy_items(
			item_id, connector_name, status, execution_status, last_updated_at,
			consent_expires_at, next_auto_sync_at, health_error, checked_at
		) VALUES (?, '', '', '', '', '', '', ?, ?)
		ON CONFLICT(item_id) DO UPDATE SET
			health_error = excluded.health_error,
			checked_at = excluded.checked_at`,
		itemID,
		healthError,
		checkedAt,
	)
	if err != nil {
		return fmt.Errorf("%w: pluggy item %s: %v", errPluggyItemHealthUpsert, itemID, err)
	}
	return nil
}

// upsertPluggyItemHealth writes one pluggy_items row per item (updated in
// place on a recheck). Every text column is bound as a plain string — ""
// for a JSON null or a failed request — never NULL, including for columns
// that are NOT NULL with an empty-string default.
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
