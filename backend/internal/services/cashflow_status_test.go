package services

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Item names and job details come from testfixture.

const (
	cfStatusNowClock     = "2026-12-21T12:00:00Z"
	cfStatusSource       = "pluggy_accounts"
	cfStatusOtherSource  = "ibkr"
	cfStatusInsertJobSQL = `INSERT INTO import_jobs(source, status, detail, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`
	cfStatusInsertItem   = `INSERT INTO pluggy_items(item_id, connector_name, status, health_error, last_updated_at, checked_at) VALUES (?, ?, ?, ?, ?, ?)`
	cfStatusItemOK       = "fake-item-ok"
	cfStatusItemBad      = "fake-item-bad"
	cfStatusItemOther    = "fake-item-other-scope"
	cfStatusConnectorOK  = "Fake Bank OK"
	cfStatusConnectorBad = "Fake Bank Bad"
	cfStatusConnectorOut = "Fake Bank Out of Scope"
	cfStatusHealthErr    = "GET /items/fake: status 404"
	cfStatusItemStatus   = "LOGIN_ERROR"
	cfStatusUpdated      = "UPDATED"
	cfStatusCompleted    = "completed"
	cfStatusFailed       = "failed"
	cfStatusRunning      = "running"
	cfStatusStaleAfter   = 24 * time.Hour
)

func cfStatusNow(t *testing.T) time.Time {
	t.Helper()
	now, err := time.Parse(time.RFC3339, cfStatusNowClock)
	if err != nil {
		t.Fatalf("parse clock: %v", err)
	}
	return now
}

// cfStatusService is configured with two in-scope items and a fixed clock.
func cfStatusService(t *testing.T) *Service {
	t.Helper()
	svc := newTestServiceWithConfig(t, config.Config{
		DefaultUserID: 1,
		PluggyItemIDs: []string{cfStatusItemOK, cfStatusItemBad},
	})
	now := cfStatusNow(t)
	svc.now = func() time.Time { return now }
	return svc
}

func cfStatusJob(t *testing.T, svc *Service, source, status, detail string, at time.Time) {
	t.Helper()
	stamp := at.UTC().Format(time.RFC3339)
	if _, err := svc.DB.Exec(cfStatusInsertJobSQL, source, status, detail, stamp, stamp); err != nil {
		t.Fatalf("seed import job %s: %v", status, err)
	}
}

func cfStatusItem(t *testing.T, svc *Service, itemID, connector, status, healthError, lastUpdated string) {
	t.Helper()
	if _, err := svc.DB.Exec(cfStatusInsertItem, itemID, connector, status, healthError, lastUpdated, cfStatusNowClock); err != nil {
		t.Fatalf("seed pluggy item %s: %v", itemID, err)
	}
}

func cfStatusGet(t *testing.T, svc *Service) models.CashflowStatus {
	t.Helper()
	st, err := svc.cashflowStatus(context.Background(), providerState{})
	if err != nil {
		t.Fatalf("cashflowStatus: %v", err)
	}
	return st
}

func TestCashflowStatusFailedIsImmediate(t *testing.T) {
	svc := cfStatusService(t)
	now := cfStatusNow(t)
	cfStatusJob(t, svc, cfStatusSource, cfStatusFailed, testfixture.Description("sync failed"), now.Add(-time.Minute))

	st := cfStatusGet(t, svc)
	if !st.Failed {
		t.Errorf("Failed = false, want true for a failed job one minute old")
	}
	if st.LastTerminal == nil || st.LastTerminal.Status != cfStatusFailed {
		t.Errorf("LastTerminal = %+v, want status failed", st.LastTerminal)
	}
	if !st.Stale {
		t.Errorf("Stale = false, want true when no completed job exists")
	}
}

func TestCashflowStatusCompletedOlderThanDayIsStale(t *testing.T) {
	svc := cfStatusService(t)
	now := cfStatusNow(t)
	cfStatusJob(t, svc, cfStatusSource, cfStatusCompleted, testfixture.Description("done"), now.Add(-25*time.Hour))

	st := cfStatusGet(t, svc)
	if !st.Stale {
		t.Errorf("Stale = false, want true for a completed job 25h old")
	}
	if st.Failed || st.Syncing {
		t.Errorf("Failed=%v Syncing=%v, want both false", st.Failed, st.Syncing)
	}
	if st.LastCompletedAt == nil {
		t.Errorf("LastCompletedAt = nil, want the 25h old completion")
	}
}

func TestCashflowStatusCompletedWithinDayIsFresh(t *testing.T) {
	svc := cfStatusService(t)
	now := cfStatusNow(t)
	cfStatusJob(t, svc, cfStatusSource, cfStatusCompleted, testfixture.Description("done"), now.Add(-23*time.Hour))

	st := cfStatusGet(t, svc)
	if st.Stale || st.Failed || st.Syncing {
		t.Errorf("Stale=%v Failed=%v Syncing=%v, want all false for a 23h old completion", st.Stale, st.Failed, st.Syncing)
	}
}

func TestCashflowStatusNoJobsIsStaleWithNils(t *testing.T) {
	svc := cfStatusService(t)

	st := cfStatusGet(t, svc)
	if !st.Stale {
		t.Errorf("Stale = false, want true with no jobs")
	}
	if st.LastCompletedAt != nil || st.LastTerminal != nil || st.DataStopsAt != nil {
		t.Errorf("LastCompletedAt=%v LastTerminal=%v DataStopsAt=%v, want all nil", st.LastCompletedAt, st.LastTerminal, st.DataStopsAt)
	}
}

func TestCashflowStatusRunningAfterFailedIsSyncingAndFailed(t *testing.T) {
	svc := cfStatusService(t)
	now := cfStatusNow(t)
	cfStatusJob(t, svc, cfStatusSource, cfStatusFailed, testfixture.Description("failed earlier"), now.Add(-2*time.Hour))
	cfStatusJob(t, svc, cfStatusSource, cfStatusRunning, testfixture.Description("running now"), now.Add(-time.Minute))

	st := cfStatusGet(t, svc)
	if !st.Syncing || !st.Failed {
		t.Errorf("Syncing=%v Failed=%v, want both true", st.Syncing, st.Failed)
	}
}

func TestCashflowStatusRunningAfterFreshCompletionIsNeitherFailedNorStale(t *testing.T) {
	svc := cfStatusService(t)
	now := cfStatusNow(t)
	cfStatusJob(t, svc, cfStatusSource, cfStatusCompleted, testfixture.Description("finished"), now.Add(-time.Hour))
	cfStatusJob(t, svc, cfStatusSource, cfStatusRunning, testfixture.Description("running now"), now.Add(-time.Minute))

	st := cfStatusGet(t, svc)
	if !st.Syncing {
		t.Errorf("Syncing = false, want true")
	}
	if st.Failed || st.Stale {
		t.Errorf("Failed=%v Stale=%v, want both false", st.Failed, st.Stale)
	}
}

func TestCashflowStatusRunningJobIsNeverTerminal(t *testing.T) {
	svc := cfStatusService(t)
	now := cfStatusNow(t)
	finished := testfixture.Description("finished")
	cfStatusJob(t, svc, cfStatusSource, cfStatusCompleted, finished, now.Add(-time.Hour))
	cfStatusJob(t, svc, cfStatusSource, cfStatusRunning, testfixture.Description("running now"), now.Add(-time.Minute))

	st := cfStatusGet(t, svc)
	if st.LastTerminal == nil {
		t.Fatalf("LastTerminal = nil, want the completed job")
	}
	if st.LastTerminal.Status != cfStatusCompleted || st.LastTerminal.Detail != finished {
		t.Errorf("LastTerminal = %+v, want the completed job, not the running one", st.LastTerminal)
	}
}

func TestCashflowStatusOtherSourceIsIgnored(t *testing.T) {
	svc := cfStatusService(t)
	now := cfStatusNow(t)
	cfStatusJob(t, svc, cfStatusOtherSource, cfStatusFailed, testfixture.Description("ibkr failed"), now.Add(-time.Minute))
	cfStatusJob(t, svc, cfStatusSource, cfStatusCompleted, testfixture.Description("done"), now.Add(-time.Hour))

	st := cfStatusGet(t, svc)
	if st.Failed || st.Stale || st.Syncing {
		t.Errorf("Failed=%v Stale=%v Syncing=%v, want all false", st.Failed, st.Stale, st.Syncing)
	}
}

func TestCashflowStatusHealthErrorOverridesStatus(t *testing.T) {
	svc := cfStatusService(t)
	cfStatusItem(t, svc, cfStatusItemBad, cfStatusConnectorBad, cfStatusItemStatus, cfStatusHealthErr, "")

	st := cfStatusGet(t, svc)
	if len(st.UnhealthyItems) != 1 {
		t.Fatalf("UnhealthyItems = %+v, want one item", st.UnhealthyItems)
	}
	got := st.UnhealthyItems[0]
	if got.Name != cfStatusConnectorBad || got.Reason != cfStatusHealthErr {
		t.Errorf("unhealthy item = %+v, want health_error as reason", got)
	}
}

func TestCashflowStatusListsOnlyUnhealthyInScopeItems(t *testing.T) {
	svc := cfStatusService(t)
	cfStatusItem(t, svc, cfStatusItemOK, cfStatusConnectorOK, cfStatusUpdated, "", "")
	cfStatusItem(t, svc, cfStatusItemBad, cfStatusConnectorBad, cfStatusItemStatus, "", "")
	cfStatusItem(t, svc, cfStatusItemOther, cfStatusConnectorOut, cfStatusItemStatus, cfStatusHealthErr, "")

	st := cfStatusGet(t, svc)
	if len(st.UnhealthyItems) != 1 {
		t.Fatalf("UnhealthyItems = %+v, want only the in-scope unhealthy item", st.UnhealthyItems)
	}
	if st.UnhealthyItems[0].Name != cfStatusConnectorBad || st.UnhealthyItems[0].Reason != cfStatusItemStatus {
		t.Errorf("unhealthy item = %+v, want status text as reason", st.UnhealthyItems[0])
	}
}

func TestCashflowStatusDataStopsAtEarliestUnhealthyBRTDate(t *testing.T) {
	svc := cfStatusService(t)
	now := cfStatusNow(t)
	cfStatusJob(t, svc, cfStatusSource, cfStatusCompleted, testfixture.Description("done"), now.Add(-time.Hour))
	cfStatusItem(t, svc, cfStatusItemOK, cfStatusConnectorOK, cfStatusItemStatus, "", "2026-12-15T10:00:00Z")
	// 02:00 UTC is still the previous day in BRT (UTC-3).
	cfStatusItem(t, svc, cfStatusItemBad, cfStatusConnectorBad, cfStatusItemStatus, "", "2026-12-10T02:00:00Z")

	st := cfStatusGet(t, svc)
	if st.DataStopsAt == nil || *st.DataStopsAt != "2026-12-09" {
		t.Errorf("DataStopsAt = %v, want 2026-12-09", st.DataStopsAt)
	}
}

func TestCashflowStatusDataStopsAtCompletionWhenHealthy(t *testing.T) {
	svc := cfStatusService(t)
	cfStatusJob(t, svc, cfStatusSource, cfStatusCompleted, testfixture.Description("done"), time.Date(2026, 12, 20, 2, 30, 0, 0, time.UTC))
	cfStatusItem(t, svc, cfStatusItemOK, cfStatusConnectorOK, cfStatusUpdated, "", "2026-12-01T00:00:00Z")

	st := cfStatusGet(t, svc)
	if st.DataStopsAt == nil || *st.DataStopsAt != "2026-12-19" {
		t.Errorf("DataStopsAt = %v, want the BRT date of the completion, 2026-12-19", st.DataStopsAt)
	}
}

func TestCashflowStatusEmptyUnhealthyListMarshalsAsArray(t *testing.T) {
	svc := cfStatusService(t)

	raw, err := json.Marshal(cfStatusGet(t, svc))
	if err != nil {
		t.Fatalf("marshal status: %v", err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if string(top["unhealthy_items"]) != "[]" {
		t.Errorf("unhealthy_items = %s, want []", top["unhealthy_items"])
	}
}

func TestCashflowStatusRunningRowAgeDecidesSyncing(t *testing.T) {
	tests := []struct {
		name string
		age  time.Duration
		want bool
	}{
		{name: "fresh running row is syncing", age: time.Minute, want: true},
		{name: "running row left by a dead process is not syncing", age: 10 * time.Minute, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := cfStatusService(t)
			cfStatusJob(t, svc, cfStatusSource, cfStatusRunning, testfixture.Description("running"), cfStatusNow(t).Add(-tt.age))

			if st := cfStatusGet(t, svc); st.Syncing != tt.want {
				t.Errorf("Syncing = %v, want %v", st.Syncing, tt.want)
			}
		})
	}
}

func TestCashflowStatusStaleBoundaryIsExclusiveAt24Hours(t *testing.T) {
	tests := []struct {
		name string
		age  time.Duration
		want bool
	}{
		{name: "exactly 24h old is not stale", age: 24 * time.Hour, want: false},
		{name: "24h plus one second is stale", age: 24*time.Hour + time.Second, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := cfStatusService(t)
			cfStatusJob(t, svc, cfStatusSource, cfStatusCompleted, testfixture.Description("done"), cfStatusNow(t).Add(-tt.age))

			if st := cfStatusGet(t, svc); st.Stale != tt.want {
				t.Errorf("Stale = %v, want %v", st.Stale, tt.want)
			}
		})
	}
}

func TestCashflowStatusUpdatedItemWithHealthErrorIsUnhealthy(t *testing.T) {
	svc := cfStatusService(t)
	// The shape a failed health check leaves behind: status stays UPDATED, health_error is set.
	cfStatusItem(t, svc, cfStatusItemBad, cfStatusConnectorBad, cfStatusUpdated, cfStatusHealthErr, "")

	st := cfStatusGet(t, svc)
	if len(st.UnhealthyItems) != 1 {
		t.Fatalf("UnhealthyItems = %+v, want one item", st.UnhealthyItems)
	}
	if got := st.UnhealthyItems[0]; got.Reason != cfStatusHealthErr {
		t.Errorf("reason = %q, want health_error %q", got.Reason, cfStatusHealthErr)
	}
}

// An item with no connector name is still listed, with an empty name: the
// item is unhealthy either way and dropping it would hide the problem.
func TestCashflowStatusListsItemWithEmptyConnectorName(t *testing.T) {
	svc := cfStatusService(t)
	cfStatusItem(t, svc, cfStatusItemBad, "", cfStatusItemStatus, "", "")

	st := cfStatusGet(t, svc)
	if len(st.UnhealthyItems) != 1 {
		t.Fatalf("UnhealthyItems = %+v, want the item listed", st.UnhealthyItems)
	}
	if got := st.UnhealthyItems[0]; got.Name != "" || got.Reason != cfStatusItemStatus {
		t.Errorf("unhealthy item = %+v, want empty name and status reason", got)
	}
}
