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

// pluggyItemHealth is one item's health check result. HealthError is built only from
// status codes or the endpoint and HTTP status, never a response body; empty when healthy.
type pluggyItemHealth struct {
	Healthy     bool
	HealthError string
}

// errPluggyItemHealthUpsert means the check could not be stored. An unhealthy item is not this error:
// it is reported in pluggyItemHealth and recorded.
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
	// StatusDetail is keyed by product and read only for PARTIAL_SUCCESS. It stays raw so an unexpected shape
	// cannot fail the health check.
	StatusDetail json.RawMessage `json:"statusDetail"`
}

const (
	pluggyExecutionSuccess        = "SUCCESS"
	pluggyExecutionPartialSuccess = "PARTIAL_SUCCESS"
	pluggyProductTransactions     = "transactions"
)

// pluggyTransactionsUpdated reports whether the item's last execution collected its transactions. A
// PARTIAL_SUCCESS execution counts only when the transactions product itself reports updated: a failed
// unrelated product must not block it, and a failed transactions product must not count as complete.
func pluggyTransactionsUpdated(item pluggyItemPayload) bool {
	if item.Status != pluggyItemUpdated {
		return false
	}
	switch item.ExecutionStatus {
	case pluggyExecutionSuccess:
		return true
	case pluggyExecutionPartialSuccess:
		var detail map[string]struct {
			IsUpdated bool `json:"isUpdated"`
		}
		if err := json.Unmarshal(item.StatusDetail, &detail); err != nil {
			return false
		}
		return detail[pluggyProductTransactions].IsUpdated
	}
	return false
}

// sanitizePluggyItemCode caps a status code at 64 characters and keeps only [A-Za-z0-9_].
// Codes come from the response, so this stops long or odd text reaching health_error or the columns.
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

// checkPluggyItemHealth records a check of GET /items/{itemID}. Unhealthy or failed checks return Healthy=false
// with a nil error so the caller skips that item (unlike checkPluggyItem, which fails the sync).
// Only a failed upsert (errPluggyItemHealthUpsert) or an unbuildable request returns an error.
func (s *Service) checkPluggyItemHealth(ctx context.Context, client *http.Client, apiKey, itemID string) (pluggyItemHealth, error) {
	checkedAt := time.Now().UTC().Format(time.RFC3339)
	endpoint := "/items/" + url.PathEscape(itemID)

	// recordFailure stores a row for a check with no payload. It uses an uncancelled context: a done ctx
	// would fail the upsert too and misreport it as a DB error. Only health_error and checked_at change.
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
		// Never format the *url.Error: it carries the URL host. Use our own text, or ctx.Err() when the context is done.
		healthError := fmt.Sprintf("GET %s: request failed", endpoint)
		if ctxErr := ctx.Err(); ctxErr != nil {
			healthError = fmt.Sprintf("GET %s: %s", endpoint, ctxErr.Error())
		}
		return recordFailure(healthError)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// Never add the response body: it can carry personal data.
		return recordFailure(fmt.Sprintf("GET %s: status %d", endpoint, resp.StatusCode))
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var item pluggyItemPayload
	if err := json.Unmarshal(raw, &item); err != nil {
		return recordFailure(fmt.Sprintf("GET %s: invalid response", endpoint))
	}
	// Codes come from the response: sanitize them before health_error or the columns.
	item.Status = sanitizePluggyItemCode(item.Status)
	item.ExecutionStatus = sanitizePluggyItemCode(item.ExecutionStatus)

	healthy := pluggyItemUsable(item.Status)
	healthError := ""
	if !healthy {
		healthError = fmt.Sprintf("GET %s: status %s executionStatus %s", endpoint, item.Status, item.ExecutionStatus)
	}
	if err := s.upsertPluggyItemHealth(context.WithoutCancel(ctx), itemID, item, healthError, checkedAt); err != nil {
		return pluggyItemHealth{}, err
	}
	return pluggyItemHealth{Healthy: healthy, HealthError: healthError}, nil
}

// Pluggy item statuses that mean the item can still sync.
const (
	pluggyItemUpdated  = "UPDATED"
	pluggyItemUpdating = "UPDATING"
)

// pluggyItemUsable reports whether a Pluggy item status is one the sync can use.
func pluggyItemUsable(status string) bool {
	return status == pluggyItemUpdated || status == pluggyItemUpdating
}

// recordPluggyItemHealthFailure stores a failed health check. Only health_error and checked_at
// change on an existing row. A fresh row is inserted with empty status and dates (never NULL).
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

// upsertPluggyItemHealth writes one row per item, updated in place on recheck. Text columns bind as "" (never NULL),
// because some are NOT NULL with an empty default.
func (s *Service) upsertPluggyItemHealth(ctx context.Context, itemID string, item pluggyItemPayload, healthError, checkedAt string) error {
	connectorName := ""
	if item.Connector != nil {
		connectorName = item.Connector.Name
	}
	transactionsUpdated := 0
	if pluggyTransactionsUpdated(item) {
		transactionsUpdated = 1
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO pluggy_items(
			item_id, connector_name, status, execution_status, last_updated_at,
			consent_expires_at, next_auto_sync_at, health_error, checked_at, transactions_updated
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(item_id) DO UPDATE SET
			connector_name = excluded.connector_name,
			status = excluded.status,
			execution_status = excluded.execution_status,
			last_updated_at = excluded.last_updated_at,
			consent_expires_at = excluded.consent_expires_at,
			next_auto_sync_at = excluded.next_auto_sync_at,
			health_error = excluded.health_error,
			checked_at = excluded.checked_at,
			transactions_updated = excluded.transactions_updated`,
		itemID,
		connectorName,
		item.Status,
		item.ExecutionStatus,
		item.LastUpdatedAt,
		item.ConsentExpiresAt,
		item.NextAutoSyncAt,
		healthError,
		checkedAt,
		transactionsUpdated,
	)
	if err != nil {
		return fmt.Errorf("%w: pluggy item %s: %v", errPluggyItemHealthUpsert, itemID, err)
	}
	return nil
}
