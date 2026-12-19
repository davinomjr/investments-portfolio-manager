package services

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

// accountsItemFake serves a mutable GET /items/{id} response so a test can
// resync the same item with different payloads or failures. It asserts the
// exact request path for its item id: the decoded path must be
// "/items/"+itemID and the escaped path must be
// "/items/"+url.PathEscape(itemID), so a request that forgot to escape an
// id like "item/with space" (extra path segments) is rejected.
type accountsItemFake struct {
	mu     sync.Mutex
	itemID string
	code   int
	body   string
}

func (f *accountsItemFake) set(code int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.code = code
	f.body = body
}

func newAccountsItemFake(t *testing.T, itemID string) (*accountsItemFake, *httptest.Server) {
	t.Helper()
	fake := &accountsItemFake{itemID: itemID, code: http.StatusOK}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fake.mu.Lock()
		wantID, code, body := fake.itemID, fake.code, fake.body
		fake.mu.Unlock()
		if r.URL.Path != "/items/"+wantID || r.URL.EscapedPath() != "/items/"+url.PathEscape(wantID) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("X-API-KEY") != "k" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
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
		{"ERROR", false},
		{"SOMETHING_NEW", false},
		{"", false},
	}
	for _, c := range cases {
		label := c.status
		if label == "" {
			label = "empty"
		}
		t.Run(label, func(t *testing.T) {
			fake, srv := newAccountsItemFake(t, "item-1")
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
	fake, srv := newAccountsItemFake(t, "item-1")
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
	fake, srv := newAccountsItemFake(t, "item-1")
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
	fake, srv := newAccountsItemFake(t, "item-1")
	fake.set(http.StatusInternalServerError, `{"cpf":"111.111.111-11","detail":"fake secret body"}`)
	svc := newAccountsItemHealthService(t, srv)
	ctx := context.Background()
	host := strings.TrimPrefix(srv.URL, "http://")

	health, err := svc.checkPluggyItemHealth(ctx, srv.Client(), "k", "item-1")
	if err != nil {
		t.Fatalf("a request failure must return a nil error (cause in HealthError), got %v", err)
	}
	if health.Healthy {
		t.Fatalf("health=%+v, want failed for a 500 response", health)
	}
	if !strings.Contains(health.HealthError, "GET /items/item-1") {
		t.Errorf("HealthError %q missing the endpoint", health.HealthError)
	}
	if !strings.Contains(health.HealthError, "500") {
		t.Errorf("HealthError %q missing the status code", health.HealthError)
	}
	if strings.Contains(health.HealthError, "111.111.111-11") || strings.Contains(health.HealthError, "fake secret body") {
		t.Errorf("HealthError %q leaks the response body", health.HealthError)
	}
	if strings.Contains(health.HealthError, host) {
		t.Errorf("HealthError %q leaks the URL host", health.HealthError)
	}

	row := loadStoredPluggyItem(t, svc, "item-1")
	if !strings.Contains(row.HealthError, "GET /items/item-1") || !strings.Contains(row.HealthError, "500") {
		t.Errorf("stored health_error %q missing endpoint/status code", row.HealthError)
	}
	if strings.Contains(row.HealthError, "111.111.111-11") || strings.Contains(row.HealthError, "fake secret body") {
		t.Errorf("stored health_error %q leaks the response body", row.HealthError)
	}
	if strings.Contains(row.HealthError, host) {
		t.Errorf("stored health_error %q leaks the URL host", row.HealthError)
	}
	checkCheckedAt(t, row.CheckedAt)
}

func TestAccountsItemHealthRequestFailureRecorded(t *testing.T) {
	fake, srv := newAccountsItemFake(t, "item-1")
	fake.set(http.StatusNotFound, `{"detail":"fake missing secret"}`)
	svc := newAccountsItemHealthService(t, srv)
	ctx := context.Background()

	health, err := svc.checkPluggyItemHealth(ctx, srv.Client(), "k", "item-1")
	if err != nil {
		t.Fatalf("a request failure must return a nil error (cause in HealthError), got %v", err)
	}
	if health.Healthy {
		t.Fatalf("health=%+v, want reported as failed for a 404 response", health)
	}
	if !strings.Contains(health.HealthError, "GET /items/item-1") || !strings.Contains(health.HealthError, "404") {
		t.Errorf("HealthError %q missing endpoint/status code", health.HealthError)
	}
	if strings.Contains(health.HealthError, "fake missing secret") {
		t.Errorf("HealthError %q leaks the response body", health.HealthError)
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
	if row.HealthError != health.HealthError {
		t.Errorf("stored health_error %q != returned HealthError %q", row.HealthError, health.HealthError)
	}
	checkCheckedAt(t, row.CheckedAt)
}

// A cancelled context makes the request fail, but the failure must still be
// recorded: the save uses a context without cancellation, and the cause
// reported is the real request cause (the ctx.Err() text), not a DB upsert
// error.
func TestAccountsItemHealthContextCancelStillRecorded(t *testing.T) {
	fake, srv := newAccountsItemFake(t, "item-1")
	fake.set(http.StatusOK, accountsItemJSON("UPDATED", "SUCCESS"))
	svc := newAccountsItemHealthService(t, srv)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	health, err := svc.checkPluggyItemHealth(ctx, srv.Client(), "k", "item-1")
	if err != nil {
		t.Fatalf("cancelled-context failure must be recorded and returned via HealthError, got error %v (upsert: %v)", err, errors.Is(err, errPluggyItemHealthUpsert))
	}
	if health.Healthy {
		t.Fatalf("health=%+v, want reported as failed for a cancelled context", health)
	}
	want := "GET /items/item-1: context canceled"
	if health.HealthError != want {
		t.Errorf("HealthError=%q, want %q (the real request cause)", health.HealthError, want)
	}

	row := loadStoredPluggyItem(t, svc, "item-1")
	if row.HealthError != want {
		t.Errorf("stored health_error=%q, want %q", row.HealthError, want)
	}
	if row.Status != "" {
		t.Errorf("stored status=%q, want empty for a failed request", row.Status)
	}
	checkCheckedAt(t, row.CheckedAt)
}

func TestAccountsItemHealthTransportFailureRecorded(t *testing.T) {
	fake, srv := newAccountsItemFake(t, "item-1")
	fake.set(http.StatusOK, accountsItemJSON("UPDATED", "SUCCESS"))
	svc := newAccountsItemHealthService(t, srv)
	ctx := context.Background()
	host := strings.TrimPrefix(srv.URL, "http://")

	// Closed server: every request is a transport failure.
	srv.Close()
	health, err := svc.checkPluggyItemHealth(ctx, srv.Client(), "k", "item-1")
	if err != nil {
		t.Fatalf("a transport failure must return a nil error (cause in HealthError), got %v", err)
	}
	if health.Healthy {
		t.Fatalf("health=%+v, want reported as failed for a transport failure", health)
	}
	want := "GET /items/item-1: request failed"
	if health.HealthError != want {
		t.Errorf("HealthError=%q, want %q", health.HealthError, want)
	}
	if strings.Contains(health.HealthError, "111.111.111-11") {
		t.Errorf("HealthError %q leaks body text", health.HealthError)
	}
	if strings.Contains(health.HealthError, host) {
		t.Errorf("HealthError %q leaks the URL host %q", health.HealthError, host)
	}

	row := loadStoredPluggyItem(t, svc, "item-1")
	if row.HealthError != want {
		t.Errorf("stored health_error=%q, want %q", row.HealthError, want)
	}
	if row.Status != "" {
		t.Errorf("stored status=%q, want empty for a failed request", row.Status)
	}
	if strings.Contains(row.HealthError, "111.111.111-11") || strings.Contains(row.HealthError, host) {
		t.Errorf("stored health_error %q leaks body text or the URL host", row.HealthError)
	}
	checkCheckedAt(t, row.CheckedAt)
}

func TestAccountsItemHealthInvalidJSONRecorded(t *testing.T) {
	fake, srv := newAccountsItemFake(t, "item-1")
	fake.set(http.StatusOK, `{"cpf":"111.111.111-11","status":`)
	svc := newAccountsItemHealthService(t, srv)
	ctx := context.Background()
	host := strings.TrimPrefix(srv.URL, "http://")

	health, err := svc.checkPluggyItemHealth(ctx, srv.Client(), "k", "item-1")
	if err != nil {
		t.Fatalf("a decode failure must return a nil error (cause in HealthError), got %v", err)
	}
	if health.Healthy {
		t.Fatalf("health=%+v, want reported as failed for an invalid response", health)
	}
	want := "GET /items/item-1: invalid response"
	if health.HealthError != want {
		t.Errorf("HealthError=%q, want %q", health.HealthError, want)
	}
	if strings.Contains(health.HealthError, "111.111.111-11") {
		t.Errorf("HealthError %q leaks the response body", health.HealthError)
	}
	if strings.Contains(health.HealthError, host) {
		t.Errorf("HealthError %q leaks the URL host", health.HealthError)
	}

	row := loadStoredPluggyItem(t, svc, "item-1")
	if row.HealthError != want {
		t.Errorf("stored health_error=%q, want %q", row.HealthError, want)
	}
	if row.Status != "" {
		t.Errorf("stored status=%q, want empty for an invalid response", row.Status)
	}
	if strings.Contains(row.HealthError, "111.111.111-11") || strings.Contains(row.HealthError, host) {
		t.Errorf("stored health_error %q leaks the response body or the URL host", row.HealthError)
	}
	checkCheckedAt(t, row.CheckedAt)
}

// Status codes are capped at 64 characters with only [A-Za-z0-9_] kept
// (all else becomes '_') before they reach health_error or the columns.
func TestAccountsItemHealthCapsLongOddStatus(t *testing.T) {
	fake, srv := newAccountsItemFake(t, "item-1")
	rawStatus := "BAD-STATUS! " + strings.Repeat("y", 100)
	rawExecution := "exec@status#" + strings.Repeat("z", 100)
	fake.set(http.StatusOK, accountsItemJSON(rawStatus, rawExecution))
	svc := newAccountsItemHealthService(t, srv)
	ctx := context.Background()

	wantStatus := "BAD_STATUS__" + strings.Repeat("y", 64-len("BAD_STATUS__"))
	wantExecution := "exec_status_" + strings.Repeat("z", 64-len("exec_status_"))

	health, err := svc.checkPluggyItemHealth(ctx, srv.Client(), "k", "item-1")
	if err != nil {
		t.Fatalf("checkPluggyItemHealth: %v", err)
	}
	if health.Healthy {
		t.Fatalf("health=%+v, want unhealthy for status %q", health, rawStatus)
	}
	for _, frag := range []string{wantStatus, wantExecution} {
		if !strings.Contains(health.HealthError, frag) {
			t.Errorf("HealthError %q missing capped code %q", health.HealthError, frag)
		}
	}
	for _, leaked := range []string{"BAD-STATUS", "exec@status", rawStatus, rawExecution} {
		if strings.Contains(health.HealthError, leaked) {
			t.Errorf("HealthError %q leaks uncapped code %q", health.HealthError, leaked)
		}
	}

	row := loadStoredPluggyItem(t, svc, "item-1")
	if row.Status != wantStatus {
		t.Errorf("stored status=%q (%d chars), want %q (64 chars)", row.Status, len([]rune(row.Status)), wantStatus)
	}
	if row.ExecutionStatus != wantExecution {
		t.Errorf("stored execution_status=%q (%d chars), want %q (64 chars)", row.ExecutionStatus, len([]rune(row.ExecutionStatus)), wantExecution)
	}
	if !strings.Contains(row.HealthError, wantStatus) || !strings.Contains(row.HealthError, wantExecution) {
		t.Errorf("stored health_error %q missing capped codes", row.HealthError)
	}
	if strings.Contains(row.HealthError, "BAD-STATUS") || strings.Contains(row.HealthError, "exec@status") {
		t.Errorf("stored health_error %q leaks uncapped codes", row.HealthError)
	}
	checkCheckedAt(t, row.CheckedAt)
}

// An item id that needs URL escaping must reach the server escaped (the
// fake rejects any other path), be stored under the raw id, and appear
// escaped in the endpoint carried by HealthError.
func TestAccountsItemHealthEscapedItemID(t *testing.T) {
	const itemID = "item/with space"
	fake, srv := newAccountsItemFake(t, itemID)
	fake.set(http.StatusOK, accountsItemJSON("LOGIN_ERROR", "FAILED"))
	svc := newAccountsItemHealthService(t, srv)
	ctx := context.Background()

	health, err := svc.checkPluggyItemHealth(ctx, srv.Client(), "k", itemID)
	if err != nil {
		t.Fatalf("checkPluggyItemHealth: %v", err)
	}
	if health.Healthy {
		t.Fatalf("health=%+v, want unhealthy", health)
	}
	wantEndpoint := "GET /items/" + url.PathEscape(itemID)
	if !strings.Contains(health.HealthError, wantEndpoint) {
		t.Errorf("HealthError %q missing escaped endpoint %q", health.HealthError, wantEndpoint)
	}

	row := loadStoredPluggyItem(t, svc, itemID)
	if row.Status != "LOGIN_ERROR" {
		t.Errorf("stored status=%q, want LOGIN_ERROR", row.Status)
	}
	if !strings.Contains(row.HealthError, wantEndpoint) {
		t.Errorf("stored health_error %q missing escaped endpoint %q", row.HealthError, wantEndpoint)
	}
	checkCheckedAt(t, row.CheckedAt)
}

// A DB failure to record the check is an error distinct from "unhealthy":
// the caller must be able to tell the two apart.
func TestAccountsItemHealthUpsertFailureIsDistinct(t *testing.T) {
	fake, srv := newAccountsItemFake(t, "item-1")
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

// A request that cannot even be built is the one request-side failure
// returned as a Go error, and that error must carry only the endpoint
// label -- never the base URL (host) it was built from.
func TestAccountsItemHealthBuildRequestErrorHasNoBaseURL(t *testing.T) {
	svc := newTestServiceWithConfig(t, config.Config{
		DefaultUserID:      1,
		PluggyClientID:     "id",
		PluggyClientSecret: "secret",
		PluggyItemIDs:      []string{"item-1"},
		PluggyBaseURL:      "http://inva\x00lid.example",
	})

	health, err := svc.checkPluggyItemHealth(context.Background(), &http.Client{}, "k", "item-1")
	if err == nil {
		t.Fatal("want an error when the request cannot be built")
	}
	want := "GET /items/item-1: build request failed"
	if err.Error() != want {
		t.Errorf("error=%q, want %q", err.Error(), want)
	}
	for _, leaked := range []string{"inva", "lid.example", "\x00"} {
		if strings.Contains(err.Error(), leaked) {
			t.Errorf("error %q leaks base URL text %q", err.Error(), leaked)
		}
	}
	if health.Healthy || health.HealthError != "" {
		t.Errorf("health=%+v, want the zero result when the request cannot be built", health)
	}
}
