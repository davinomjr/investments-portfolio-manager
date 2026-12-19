package services

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
)

// Decision D7: a failed GET /items/{id} updates only health_error and
// checked_at. Fake data only.

// accountsItemGoodJSON is a healthy item payload with a consent expiry set,
// so the test can see that a failed check keeps it.
const accountsItemGoodJSON = `{"id":"item-1","status":"UPDATED","executionStatus":"SUCCESS","lastUpdatedAt":"2026-12-01T10:00:00Z","consentExpiresAt":"2027-06-01T00:00:00Z","nextAutoSyncAt":"2026-12-02T10:00:00Z","connector":{"name":"Fake Connector"}}`

// assertLastGoodStateKept checks that a failed check left every column of
// the last good state as it was, and that health_error and checked_at are
// the ones the failure wrote.
func assertLastGoodStateKept(t *testing.T, before, after storedPluggyItem, wantHealthError string) {
	t.Helper()
	if after.Status != before.Status {
		t.Errorf("status=%q, want kept %q", after.Status, before.Status)
	}
	if after.ExecutionStatus != before.ExecutionStatus {
		t.Errorf("execution_status=%q, want kept %q", after.ExecutionStatus, before.ExecutionStatus)
	}
	if after.LastUpdatedAt != before.LastUpdatedAt {
		t.Errorf("last_updated_at=%q, want kept %q", after.LastUpdatedAt, before.LastUpdatedAt)
	}
	if after.ConsentExpiresAt != before.ConsentExpiresAt {
		t.Errorf("consent_expires_at=%q, want kept %q", after.ConsentExpiresAt, before.ConsentExpiresAt)
	}
	if after.NextAutoSyncAt != before.NextAutoSyncAt {
		t.Errorf("next_auto_sync_at=%q, want kept %q", after.NextAutoSyncAt, before.NextAutoSyncAt)
	}
	if after.ConnectorName != before.ConnectorName {
		t.Errorf("connector_name=%q, want kept %q", after.ConnectorName, before.ConnectorName)
	}
	if after.HealthError != wantHealthError {
		t.Errorf("health_error=%q, want %q", after.HealthError, wantHealthError)
	}
	checkCheckedAt(t, after.CheckedAt)
}

func TestItemHealthFailureKeepsLastGoodState(t *testing.T) {
	fake, srv := newAccountsItemFake(t, "item-1")
	fake.set(http.StatusOK, accountsItemGoodJSON)
	svc := newAccountsItemHealthService(t, srv)
	ctx := context.Background()

	good, err := svc.checkPluggyItemHealth(ctx, srv.Client(), "k", "item-1")
	if err != nil || !good.Healthy {
		t.Fatalf("good check: health=%+v err=%v, want healthy", good, err)
	}
	before := loadStoredPluggyItem(t, svc, "item-1")
	if before.Status != "UPDATED" || before.ConsentExpiresAt != "2027-06-01T00:00:00Z" || before.LastUpdatedAt != "2026-12-01T10:00:00Z" {
		t.Fatalf("seeded good state not stored: %+v", before)
	}

	t.Run("status 500", func(t *testing.T) {
		fake.set(http.StatusInternalServerError, `{"detail":"fake secret body"}`)
		health, err := svc.checkPluggyItemHealth(ctx, srv.Client(), "k", "item-1")
		if err != nil || health.Healthy {
			t.Fatalf("health=%+v err=%v, want failed with nil error", health, err)
		}
		after := loadStoredPluggyItem(t, svc, "item-1")
		assertLastGoodStateKept(t, before, after, "GET /items/item-1: status 500")
	})

	t.Run("cancelled context", func(t *testing.T) {
		fake.set(http.StatusOK, accountsItemGoodJSON)
		if _, err := svc.checkPluggyItemHealth(ctx, srv.Client(), "k", "item-1"); err != nil {
			t.Fatalf("reset to good: %v", err)
		}
		cancelled, cancel := context.WithCancel(context.Background())
		cancel()
		health, err := svc.checkPluggyItemHealth(cancelled, srv.Client(), "k", "item-1")
		if err != nil || health.Healthy {
			t.Fatalf("health=%+v err=%v, want failed with nil error", health, err)
		}
		after := loadStoredPluggyItem(t, svc, "item-1")
		assertLastGoodStateKept(t, before, after, "GET /items/item-1: context canceled")
	})

	t.Run("timeout", func(t *testing.T) {
		var slow atomic.Bool
		slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if slow.Load() {
				// Hold the response until the client gives up.
				select {
				case <-r.Context().Done():
				case <-time.After(5 * time.Second):
				}
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(accountsItemGoodJSON))
		}))
		t.Cleanup(slowSrv.Close)
		timeoutSvc := newTestServiceWithConfig(t, config.Config{
			DefaultUserID:      1,
			PluggyClientID:     "id",
			PluggyClientSecret: "secret",
			PluggyItemIDs:      []string{"item-1"},
			PluggyBaseURL:      slowSrv.URL,
		})
		client := &http.Client{Timeout: 100 * time.Millisecond}
		if _, err := timeoutSvc.checkPluggyItemHealth(ctx, client, "k", "item-1"); err != nil {
			t.Fatalf("good check: %v", err)
		}
		timeoutBefore := loadStoredPluggyItem(t, timeoutSvc, "item-1")
		slow.Store(true)
		health, err := timeoutSvc.checkPluggyItemHealth(ctx, client, "k", "item-1")
		if err != nil || health.Healthy {
			t.Fatalf("health=%+v err=%v, want failed with nil error", health, err)
		}
		after := loadStoredPluggyItem(t, timeoutSvc, "item-1")
		assertLastGoodStateKept(t, timeoutBefore, after, health.HealthError)
		if health.HealthError != "GET /items/item-1: request failed" {
			t.Errorf("HealthError=%q, want the fixed request failure text", health.HealthError)
		}
	})
}

func TestItemHealthFailureWithNoRowInserts(t *testing.T) {
	fake, srv := newAccountsItemFake(t, "item-1")
	fake.set(http.StatusInternalServerError, `{"detail":"fake secret body"}`)
	svc := newAccountsItemHealthService(t, srv)

	health, err := svc.checkPluggyItemHealth(context.Background(), srv.Client(), "k", "item-1")
	if err != nil || health.Healthy {
		t.Fatalf("health=%+v err=%v, want failed with nil error", health, err)
	}
	if n := storedPluggyItemCount(t, svc); n != 1 {
		t.Fatalf("pluggy_items rows=%d, want 1 inserted by the failure", n)
	}
	row := loadStoredPluggyItem(t, svc, "item-1")
	if row.Status != "" || row.ExecutionStatus != "" || row.LastUpdatedAt != "" || row.ConsentExpiresAt != "" || row.NextAutoSyncAt != "" || row.ConnectorName != "" {
		t.Errorf("inserted row has non-empty status or dates: %+v", row)
	}
	if row.HealthError != "GET /items/item-1: status 500" {
		t.Errorf("health_error=%q, want the endpoint and status code", row.HealthError)
	}
	checkCheckedAt(t, row.CheckedAt)
}

func TestItemHealthGoodResponseClearsHealthError(t *testing.T) {
	fake, srv := newAccountsItemFake(t, "item-1")
	fake.set(http.StatusInternalServerError, `{"detail":"fake secret body"}`)
	svc := newAccountsItemHealthService(t, srv)
	ctx := context.Background()

	if _, err := svc.checkPluggyItemHealth(ctx, srv.Client(), "k", "item-1"); err != nil {
		t.Fatalf("failed check: %v", err)
	}
	if row := loadStoredPluggyItem(t, svc, "item-1"); row.HealthError == "" {
		t.Fatalf("precondition: health_error should be set after a failure")
	}

	fake.set(http.StatusOK, accountsItemGoodJSON)
	health, err := svc.checkPluggyItemHealth(ctx, srv.Client(), "k", "item-1")
	if err != nil || !health.Healthy {
		t.Fatalf("good check: health=%+v err=%v, want healthy", health, err)
	}
	row := loadStoredPluggyItem(t, svc, "item-1")
	if row.HealthError != "" {
		t.Errorf("health_error=%q after a healthy response, want cleared", row.HealthError)
	}
	if row.Status != "UPDATED" || row.ConsentExpiresAt != "2027-06-01T00:00:00Z" {
		t.Errorf("good response not fully stored: %+v", row)
	}
	checkCheckedAt(t, row.CheckedAt)
}
