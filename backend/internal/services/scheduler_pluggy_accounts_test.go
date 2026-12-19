package services

import (
	"context"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
)

// Scheduler tests for the pluggy_accounts source (PR 14). Fake data only;
// the fake Pluggy comes from newAccountsJobEnv and is never the real API.

func TestSchedulerIncludesPluggyAccountsAfterPluggy(t *testing.T) {
	svc := newTestServiceWithConfig(t, config.Config{DefaultUserID: 1})
	sch := svc.newSyncScheduler([]int{480})

	pluggyIdx := -1
	for i, src := range sch.sources {
		if src.name == "pluggy" {
			pluggyIdx = i
		}
	}
	if pluggyIdx < 0 || pluggyIdx+1 >= len(sch.sources) {
		t.Fatalf("pluggy source missing or last: %+v", sch.sources)
	}
	acc := sch.sources[pluggyIdx+1]
	if acc.name != "pluggy_accounts" {
		t.Fatalf("source after pluggy = %q, want pluggy_accounts", acc.name)
	}
	if acc.timeout != 5*time.Minute {
		t.Fatalf("timeout = %v, want 5m", acc.timeout)
	}
	if acc.run == nil {
		t.Fatal("pluggy_accounts has no run func")
	}

	cases := []struct {
		name       string
		items      []string // nil → not configured
		configured bool
	}{
		{"not configured", nil, false},
		// The fake Pluggy serves every call, so the configured run never
		// reaches the real API.
		{"configured", []string{accJobItemA}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var s *Service
			if c.items == nil {
				s = newTestServiceWithConfig(t, config.Config{DefaultUserID: 1})
			} else {
				s = newAccountsJobEnv(t, c.items...).svc
			}
			sch := s.newSyncScheduler([]int{480})
			var src syncSource
			for _, candidate := range sch.sources {
				if candidate.name == "pluggy_accounts" {
					src = candidate
				}
			}
			if got := src.configured() == nil; got != c.configured {
				t.Fatalf("configured() ok=%v, want %v", got, c.configured)
			}
			// A configured run reaches the job; the fake serves no item, so
			// the job fails and runSource returns that error. Only the
			// unconfigured run must be error-free.
			ran, err := sch.runSource(context.Background(), src, "scheduled")
			if !c.configured && err != nil {
				t.Fatalf("runSource: %v", err)
			}
			if ran != c.configured {
				t.Fatalf("ran=%v, want %v", ran, c.configured)
			}
			if !c.configured {
				var n int
				if err := s.DB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM import_jobs WHERE source='pluggy_accounts'`).Scan(&n); err != nil {
					t.Fatal(err)
				}
				if n != 0 {
					t.Fatalf("unconfigured source created %d job rows", n)
				}
			}
		})
	}
}

func TestSchedulerRunsPluggyAccountsWithOwnJobRows(t *testing.T) {
	env := newAccountsJobEnv(t, accJobItemA)
	// The fake serves the accounts endpoints only, so the positions job
	// (which calls other Pluggy paths) fails while the accounts job succeeds.
	accountsJobWorld(env)
	ctx := context.Background()
	sch := env.svc.newSyncScheduler([]int{480})
	sch.now = func() time.Time { return env.clock }
	sch.sources = []syncSource{sch.sources[0], sch.sources[1]} // pluggy, pluggy_accounts

	countJobs := func(source string) int {
		t.Helper()
		return env.count(`SELECT COUNT(*) FROM import_jobs WHERE source=?`, source)
	}
	latestStatus := func(source string) (string, string) {
		t.Helper()
		var status, detail string
		if err := env.svc.DB.QueryRowContext(ctx, `SELECT status, COALESCE(detail,'') FROM import_jobs WHERE source=? ORDER BY id DESC LIMIT 1`, source).Scan(&status, &detail); err != nil {
			t.Fatalf("latest %s job: %v", source, err)
		}
		return status, detail
	}

	// Pass 1: positions fails (no positions endpoint served), accounts completes.
	sch.runAll(ctx, sch.sources, "scheduled")
	if n := countJobs("pluggy"); n != 1 {
		t.Fatalf("pluggy rows after pass 1 = %d, want 1", n)
	}
	if n := countJobs("pluggy_accounts"); n != 1 {
		t.Fatalf("pluggy_accounts rows after pass 1 = %d, want 1", n)
	}
	if status, _ := latestStatus("pluggy"); status != "failed" {
		t.Fatalf("pluggy status = %q, want failed (positions endpoint not served)", status)
	}
	if status, detail := latestStatus("pluggy_accounts"); status != "completed" {
		t.Fatalf("pluggy_accounts status = %q (%s), want completed: a failing positions job must not block it", status, detail)
	}
	posStatus, posDetail := latestStatus("pluggy")

	// Pass 2: the item is unhealthy, so the accounts job fails. The positions
	// job runs again and its own row must not carry the accounts failure.
	env.fake.configure(func(f *accountsJobFake) {
		f.itemBody[accJobItemA] = accountsJobItemJSON(accJobItemA, "LOGIN_ERROR")
	})
	sch.runAll(ctx, sch.sources, "scheduled")
	if n := countJobs("pluggy_accounts"); n != 2 {
		t.Fatalf("pluggy_accounts rows after pass 2 = %d, want 2", n)
	}
	if status, _ := latestStatus("pluggy_accounts"); status != "failed" {
		t.Fatalf("pluggy_accounts status after unhealthy item = %q, want failed", status)
	}
	if n := countJobs("pluggy"); n != 2 {
		t.Fatalf("pluggy rows after pass 2 = %d, want 2 (one per pass, none reused)", n)
	}
	// The pass-1 positions row keeps its status and detail: the later
	// accounts failure did not touch it.
	var firstStatus, firstDetail string
	if err := env.svc.DB.QueryRowContext(ctx, `SELECT status, COALESCE(detail,'') FROM import_jobs WHERE source='pluggy' ORDER BY id ASC LIMIT 1`).Scan(&firstStatus, &firstDetail); err != nil {
		t.Fatal(err)
	}
	if firstStatus != posStatus || firstDetail != posDetail {
		t.Fatalf("pass-1 pluggy row changed: %q/%q, want %q/%q", firstStatus, firstDetail, posStatus, posDetail)
	}
}
