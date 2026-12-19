package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
)

// Trigger tests for ImportPluggyAccounts (PR 14). Fake data only. The HTTP
// behaviour (202/400/401/409) is tested in the httpapi package.

func seedPluggyAccountsJob(t *testing.T, svc *Service, status string, updatedAt time.Time) {
	t.Helper()
	stamp := updatedAt.UTC().Format(time.RFC3339)
	if _, err := svc.DB.ExecContext(context.Background(),
		`INSERT INTO import_jobs(source,status,detail,created_at,updated_at) VALUES('pluggy_accounts',?,'seeded',?,?)`,
		status, stamp, stamp); err != nil {
		t.Fatalf("seed job: %v", err)
	}
}

func TestPluggyAccountsRunningUsesInjectedClock(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name    string
		seed    bool
		status  string
		age     time.Duration // now minus updated_at
		running bool
	}{
		{"no job", false, "", 0, false},
		{"running fresh", true, "running", time.Minute, true},
		{"running just under timeout", true, "running", pluggyAccountsJobTimeout - time.Second, true},
		{"running at timeout is stale", true, "running", pluggyAccountsJobTimeout, false},
		{"running stale", true, "running", 10 * time.Minute, false},
		{"completed fresh", true, "completed", time.Second, false},
		{"failed fresh", true, "failed", time.Second, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := newTestServiceWithConfig(t, config.Config{DefaultUserID: 1})
			svc.now = func() time.Time { return now }
			if c.seed {
				seedPluggyAccountsJob(t, svc, c.status, now.Add(-c.age))
			}
			got, err := svc.pluggyAccountsRunning(context.Background())
			if err != nil {
				t.Fatalf("pluggyAccountsRunning: %v", err)
			}
			if got != c.running {
				t.Fatalf("running=%v, want %v", got, c.running)
			}
		})
	}
}

func TestImportPluggyAccountsNotConfiguredReturnsError(t *testing.T) {
	svc := newTestServiceWithConfig(t, config.Config{DefaultUserID: 1})
	_, err := svc.ImportPluggyAccounts(context.Background())
	if err == nil {
		t.Fatal("expected a not-configured error")
	}
	if errors.Is(err, ErrPluggyAccountsRunning) {
		t.Fatalf("not-configured must not be reported as running: %v", err)
	}
	var n int
	if err := svc.DB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM import_jobs`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("not-configured trigger created %d job rows", n)
	}
}
