package services

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

// accountsItemFake serves a mutable GET /items/{id} response so a test can
// resync the same item with different payloads or failures.
type accountsItemFake struct {
	mu   sync.Mutex
	code int
	body string
}

func (f *accountsItemFake) set(code int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.code = code
	f.body = body
}

func newAccountsItemFake(t *testing.T) (*accountsItemFake, *httptest.Server) {
	t.Helper()
	fake := &accountsItemFake{code: http.StatusOK}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/items/") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("X-API-KEY") != "k" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		fake.mu.Lock()
		code, body := fake.code, fake.body
		fake.mu.Unlock()
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return fake, srv
}

func newAccountsItemHealthService(t *testing.T, srv *httptest.Server) *Service {
	t.Helper()
	return newTestServiceWithConfig(t, config.Config{
		DefaultUserID:      1,
		PluggyClientID:     "id",
		PluggyClientSecret: "secret",
		PluggyItemIDs:      []string{"item-1"},
		PluggyBaseURL:      srv.URL,
	})
}

func accountsItemJSON(status, executionStatus string) string {
	return fmt.Sprintf(`{"id":"item-1","status":%q,"executionStatus":%q,"lastUpdatedAt":"2026-12-01T10:00:00Z","consentExpiresAt":null,"nextAutoSyncAt":"2026-12-02T10:00:00Z","connector":{"name":"Fake Connector"}}`, status, executionStatus)
}

type storedPluggyItem struct {
	ConnectorName    string
	Status           string
	ExecutionStatus  string
	LastUpdatedAt    string
	ConsentExpiresAt string
	NextAutoSyncAt   string
	HealthError      string
	CheckedAt        string
}

func loadStoredPluggyItem(t *testing.T, svc *Service, itemID string) storedPluggyItem {
	t.Helper()
	var row storedPluggyItem
	err := svc.DB.QueryRowContext(context.Background(), `
		SELECT connector_name, status, execution_status, last_updated_at,
			consent_expires_at, next_auto_sync_at, health_error, checked_at
		FROM pluggy_items WHERE item_id=?`, itemID).
		Scan(&row.ConnectorName, &row.Status, &row.ExecutionStatus, &row.LastUpdatedAt,
			&row.ConsentExpiresAt, &row.NextAutoSyncAt, &row.HealthError, &row.CheckedAt)
	if err != nil {
		t.Fatalf("load pluggy_items %s: %v", itemID, err)
	}
	return row
}

func storedPluggyItemCount(t *testing.T, svc *Service) int {
	t.Helper()
	var n int
	if err := svc.DB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM pluggy_items`).Scan(&n); err != nil {
		t.Fatalf("count pluggy_items: %v", err)
	}
	return n
}

var checkedAtFormat = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$`)

func checkCheckedAt(t *testing.T, stamp string) {
	t.Helper()
	if !checkedAtFormat.MatchString(stamp) {
		t.Errorf("checked_at %q does not match ^\\d{4}-\\d{2}-\\d{2}T\\d{2}:\\d{2}:\\d{2}Z$", stamp)
	}
}

// The accounts health check and the positions checkPluggyItem must agree on
// healthy vs unhealthy for every status, so the two cannot drift apart.
func TestAccountsItemHealthStatusTable(t *testing.T) {
	cases := []struct {
		status  string
		healthy bool
	}{
		{"UPDATED", true},
		{"UPDATING", true},
		{"LOGIN_ERROR", false},
		{"OUTDATED", false},
		{"WAITING_USER_INPUT", false},
		{"", false},
	}
	for _, c := range cases {
		label := c.status
		if label == "" {
			label = "empty"
		}
		t.Run(label, func(t *testing.T) {
			fake, srv := newAccountsItemFake(t)
			fake.set(http.StatusOK, accountsItemJSON(c.status, "SUCCESS"))
			svc := newAccountsItemHealthService(t, srv)
			ctx := context.Background()
			client := srv.Client()

			health, err := svc.checkPluggyItemHealth(ctx, client, "k", "item-1")
			if err != nil {
				t.Fatalf("checkPluggyItemHealth(%q): %v", c.status, err)
			}
			if health.Healthy != c.healthy {
				t.Errorf("status %q: healthy=%v, want %v", c.status, health.Healthy, c.healthy)
			}
			if c.healthy && health.HealthError != "" {
				t.Errorf("status %q: HealthError=%q, want empty for a healthy item", c.status, health.HealthError)
			}
			if !c.healthy && health.HealthError == "" {
				t.Errorf("status %q: HealthError empty, want a message built from the status codes", c.status)
			}

			legacyErr := svc.checkPluggyItem(ctx, client, "k", "item-1")
			if (legacyErr == nil) != c.healthy {
				t.Errorf("status %q: checkPluggyItem error=%v, want healthy=%v", c.status, legacyErr, c.healthy)
			}
			if (legacyErr == nil) != health.Healthy {
				t.Errorf("status %q: checkPluggyItem and checkPluggyItemHealth disagree (legacy err=%v, healthy=%v)", c.status, legacyErr, health.Healthy)
			}

			row := loadStoredPluggyItem(t, svc, "item-1")
			if row.Status != c.status {
				t.Errorf("stored status=%q, want %q", row.Status, c.status)
			}
		})
	}
}

func TestAccountsItemHealthUpsertsRow(t *testing.T) {
	fake, srv := newAccountsItemFake(t)
	svc := newAccountsItemHealthService(t, srv)
	ctx := context.Background()
	client := srv.Client()

	fake.set(http.StatusOK, accountsItemJSON("UPDATED", "SUCCESS"))
	health, err := svc.checkPluggyItemHealth(ctx, client, "k", "item-1")
	if err != nil {
		t.Fatalf("checkPluggyItemHealth: %v", err)
	}
	if !health.Healthy || health.HealthError != "" {
		t.Fatalf("health=%+v, want healthy with no error", health)
	}
	if got := storedPluggyItemCount(t, svc); got != 1 {
		t.Fatalf("pluggy_items rows=%d, want 1", got)
	}
	row := loadStoredPluggyItem(t, svc, "item-1")
	checkCheckedAt(t, row.CheckedAt)
	row.CheckedAt = ""
	want := storedPluggyItem{
		ConnectorName:    "Fake Connector",
		Status:           "UPDATED",
		ExecutionStatus:  "SUCCESS",
		LastUpdatedAt:    "2026-12-01T10:00:00Z",
		ConsentExpiresAt: "", // JSON null maps to ""
		NextAutoSyncAt:   "2026-12-02T10:00:00Z",
		HealthError:      "",
	}
	if row != want {
		t.Errorf("stored row=%+v, want %+v", row, want)
	}

	// A second check of the same item updates the row in place.
	fake.set(http.StatusOK, `{"id":"item-1","status":"UPDATING","executionStatus":"RUNNING","lastUpdatedAt":"2026-12-03T11:00:00Z","consentExpiresAt":"2027-06-01T00:00:00Z","nextAutoSyncAt":null,"connector":{"name":"Other Fake Connector"}}`)
	health, err = svc.checkPluggyItemHealth(ctx, client, "k", "item-1")
	if err != nil {
		t.Fatalf("second checkPluggyItemHealth: %v", err)
	}
	if !health.Healthy {
		t.Fatalf("second check: health=%+v, want healthy", health)
	}
	if got := storedPluggyItemCount(t, svc); got != 1 {
		t.Fatalf("pluggy_items rows=%d after recheck, want 1", got)
	}
	row = loadStoredPluggyItem(t, svc, "item-1")
	checkCheckedAt(t, row.CheckedAt)
	row.CheckedAt = ""
	want = storedPluggyItem{
		ConnectorName:    "Other Fake Connector",
		Status:           "UPDATING",
		ExecutionStatus:  "RUNNING",
		LastUpdatedAt:    "2026-12-03T11:00:00Z",
		ConsentExpiresAt: "2027-06-01T00:00:00Z",
		NextAutoSyncAt:   "", // JSON null maps to ""
		HealthError:      "",
	}
	if row != want {
		t.Errorf("stored row after recheck=%+v, want %+v", row, want)
	}
}

func TestAccountsItemHealthUnhealthyRecorded(t *testing.T) {
	fake, srv := newAccountsItemFake(t)
	fake.set(http.StatusOK, accountsItemJSON("LOGIN_ERROR", "FAILED"))
	svc := newAccountsItemHealthService(t, srv)
	ctx := context.Background()

	health, err := svc.checkPluggyItemHealth(ctx, srv.Client(), "k", "item-1")
	if err != nil {
		t.Fatalf("unhealthy item must not return a Go error that aborts the other items, got %v", err)
	}
	if health.Healthy {
		t.Fatalf("health=%+v, want unhealthy", health)
	}
	for _, frag := range []string{"/items/item-1", "LOGIN_ERROR", "FAILED"} {
		if !strings.Contains(health.HealthError, frag) {
			t.Errorf("HealthError %q missing %q", health.HealthError, frag)
		}
	}

	row := loadStoredPluggyItem(t, svc, "item-1")
	if row.Status != "LOGIN_ERROR" || row.ExecutionStatus != "FAILED" {
		t.Errorf("stored status/execution=%q/%q, want LOGIN_ERROR/FAILED", row.Status, row.ExecutionStatus)
	}
	if row.HealthError == "" {
		t.Error("stored health_error empty, want a message built from the status codes")
	}
	for _, frag := range []string{"/items/item-1", "LOGIN_ERROR", "FAILED"} {
		if !strings.Contains(row.HealthError, frag) {
			t.Errorf("stored health_error %q missing %q", row.HealthError, frag)
		}
	}
	if row.HealthError != health.HealthError {
		t.Errorf("stored health_error %q != returned HealthError %q", row.HealthError, health.HealthError)
	}
	checkCheckedAt(t, row.CheckedAt)
}

func TestAccountsItemHealthErrorHasNoBody(t *testing.T) {
	fake, srv := newAccountsItemFake(t)
	fake.set(http.StatusInternalServerError, `{"cpf":"111.111.111-11","detail":"fake secret body"}`)
	svc := newAccountsItemHealthService(t, srv)
	ctx := context.Background()

	health, err := svc.checkPluggyItemHealth(ctx, srv.Client(), "k", "item-1")
	if err == nil {
		t.Fatal("want an error for a 500 response")
	}
	if health.Healthy {
		t.Fatalf("health=%+v, want failed for a 500 response", health)
	}
	msgs := map[string]string{"returned error": err.Error(), "HealthError": health.HealthError}
	for name, msg := range msgs {
		if !strings.Contains(msg, "GET /items/item-1") {
			t.Errorf("%s %q missing the endpoint", name, msg)
		}
		if !strings.Contains(msg, "500") {
			t.Errorf("%s %q missing the status code", name, msg)
		}
		if strings.Contains(msg, "111.111.111-11") || strings.Contains(msg, "fake secret body") {
			t.Errorf("%s %q leaks the response body", name, msg)
		}
	}

	row := loadStoredPluggyItem(t, svc, "item-1")
	if !strings.Contains(row.HealthError, "GET /items/item-1") || !strings.Contains(row.HealthError, "500") {
		t.Errorf("stored health_error %q missing endpoint/status code", row.HealthError)
	}
	if strings.Contains(row.HealthError, "111.111.111-11") || strings.Contains(row.HealthError, "fake secret body") {
		t.Errorf("stored health_error %q leaks the response body", row.HealthError)
	}
}

func TestAccountsItemHealthRequestFailureRecorded(t *testing.T) {
	fake, srv := newAccountsItemFake(t)
	fake.set(http.StatusNotFound, `{"detail":"fake missing secret"}`)
	svc := newAccountsItemHealthService(t, srv)
	ctx := context.Background()

	health, err := svc.checkPluggyItemHealth(ctx, srv.Client(), "k", "item-1")
	if health.Healthy {
		t.Fatalf("health=%+v, want reported as failed for a 404 response", health)
	}
	if err == nil {
		t.Fatal("want an error for a 404 response")
	}
	for _, msg := range []string{err.Error(), health.HealthError} {
		if !strings.Contains(msg, "GET /items/item-1") || !strings.Contains(msg, "404") {
			t.Errorf("error %q missing endpoint/status code", msg)
		}
		if strings.Contains(msg, "fake missing secret") {
			t.Errorf("error %q leaks the response body", msg)
		}
	}

	// The failure is recorded even though the request produced no payload.
	row := loadStoredPluggyItem(t, svc, "item-1")
	if row.Status != "" {
		t.Errorf("stored status=%q, want empty for a failed request", row.Status)
	}
	if !strings.Contains(row.HealthError, "GET /items/item-1") || !strings.Contains(row.HealthError, "404") {
		t.Errorf("stored health_error %q missing endpoint/status code", row.HealthError)
	}
	if strings.Contains(row.HealthError, "fake missing secret") {
		t.Errorf("stored health_error %q leaks the response body", row.HealthError)
	}
	checkCheckedAt(t, row.CheckedAt)
}

// A DB failure to record the check is an error distinct from "unhealthy":
// the caller must be able to tell the two apart.
func TestAccountsItemHealthUpsertFailureIsDistinct(t *testing.T) {
	fake, srv := newAccountsItemFake(t)
	fake.set(http.StatusOK, accountsItemJSON("UPDATED", "SUCCESS"))
	svc := newAccountsItemHealthService(t, srv)
	ctx := context.Background()

	if _, err := svc.DB.ExecContext(ctx, `DROP TABLE pluggy_items`); err != nil {
		t.Fatalf("drop pluggy_items: %v", err)
	}
	health, err := svc.checkPluggyItemHealth(ctx, srv.Client(), "k", "item-1")
	if err == nil {
		t.Fatal("want an error when the pluggy_items upsert fails")
	}
	if !errors.Is(err, errPluggyItemHealthUpsert) {
		t.Errorf("error %v does not wrap errPluggyItemHealthUpsert (want distinct from unhealthy)", err)
	}
	if health.Healthy {
		t.Errorf("health=%+v, want not healthy when recording failed", health)
	}
}
