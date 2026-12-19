package services

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
)

// Race test for M1: the scheduler (runSource) and POST (ImportPluggyAccounts)
// both start pluggy_accounts jobs. Each round uses a fresh DB and a fake
// Pluggy that holds every call until released, so a started job stays
// "running" for the whole round. Then exactly one row may exist per round.
// Fake data only; the fake is local and never the real Pluggy API.

const schedulerTriggerRaceRounds = 40

func TestSchedulerAndTriggerNeverStartTwoAccountsJobs(t *testing.T) {
	for round := 0; round < schedulerTriggerRaceRounds; round++ {
		runSchedulerTriggerRound(t, round)
	}
}

func runSchedulerTriggerRound(t *testing.T, round int) {
	t.Helper()
	gate := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(gate) }) }

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-gate
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	defer release() // runs before srv.Close: held calls end first

	svc := newTestServiceWithConfig(t, config.Config{
		DefaultUserID:      1,
		PluggyClientID:     "id",
		PluggyClientSecret: "secret",
		PluggyItemIDs:      []string{accJobItemA},
		PluggyBaseURL:      srv.URL,
	})
	sch := svc.newSyncScheduler([]int{480})
	var src syncSource
	for _, candidate := range sch.sources {
		if candidate.name == "pluggy_accounts" {
			src = candidate
		}
	}
	ctx := context.Background()

	start := make(chan struct{})
	schedDone := make(chan struct{})
	trigDone := make(chan error, 1)
	go func() {
		defer close(schedDone)
		<-start
		_, _ = sch.runSource(ctx, src, "scheduled") // returns only after the run
	}()
	go func() {
		<-start
		_, err := svc.ImportPluggyAccounts(ctx) // returns right after starting
		trigDone <- err
	}()
	close(start)

	select {
	case err := <-trigDone:
		if err != nil && !errors.Is(err, ErrPluggyAccountsRunning) {
			t.Fatalf("round %d: trigger error: %v", round, err)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("round %d: trigger did not return", round)
	}

	// The scheduler has settled once it returned (it skipped) or once its own
	// row is the running one. The trigger's row has a different detail, so
	// the detail tells the two apart.
	deadline := time.Now().Add(10 * time.Second)
settled:
	for {
		select {
		case <-schedDone:
			break settled
		default:
		}
		if _, detail := latestAccountsJobRow(t, svc); strings.HasPrefix(detail, "Scheduled") {
			break settled
		}
		if time.Now().After(deadline) {
			// Usually this means two rows: the scheduler's row is no longer
			// the newest, so its detail is never seen.
			t.Fatalf("round %d: scheduler did not settle; pluggy_accounts rows = %d (want 1)", round, countAccountsJobRows(t, svc))
		}
		time.Sleep(time.Millisecond)
	}

	if n := countAccountsJobRows(t, svc); n != 1 {
		t.Fatalf("round %d: pluggy_accounts rows = %d, want exactly 1 (scheduler and trigger both started one)", round, n)
	}

	// Let the one job end, then check again: still one row.
	release()
	select {
	case <-schedDone:
	case <-time.After(10 * time.Second):
		t.Fatalf("round %d: scheduler run did not end", round)
	}
	for end := time.Now().Add(10 * time.Second); ; {
		if status, _ := latestAccountsJobRow(t, svc); status != "running" {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("round %d: job still running after release", round)
		}
		time.Sleep(time.Millisecond)
	}
	if n := countAccountsJobRows(t, svc); n != 1 {
		t.Fatalf("round %d: pluggy_accounts rows after the run = %d, want 1", round, n)
	}
}

func countAccountsJobRows(t *testing.T, svc *Service) int {
	t.Helper()
	var n int
	if err := svc.DB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM import_jobs WHERE source='pluggy_accounts'`).Scan(&n); err != nil {
		t.Fatalf("count pluggy_accounts rows: %v", err)
	}
	return n
}

// latestAccountsJobRow returns the newest pluggy_accounts row, or empty
// strings when there is none yet.
func latestAccountsJobRow(t *testing.T, svc *Service) (status, detail string) {
	t.Helper()
	err := svc.DB.QueryRowContext(context.Background(), `SELECT status, COALESCE(detail,'') FROM import_jobs WHERE source='pluggy_accounts' ORDER BY id DESC LIMIT 1`).Scan(&status, &detail)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ""
	}
	if err != nil {
		t.Fatalf("latest pluggy_accounts row: %v", err)
	}
	return status, detail
}
