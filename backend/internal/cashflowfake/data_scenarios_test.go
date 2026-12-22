package cashflowfake

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/services"
)

// dataScenarioSummary builds the database, applies the scenario and returns
// the full cash flow summary, so tests can read months and committed rows.
func dataScenarioSummary(t *testing.T, scenario Scenario) models.CashflowSummary {
	t.Helper()
	path := filepath.Join(t.TempDir(), testDBFile)
	res := testBuild(t, path, testToday())
	database, err := db.OpenSQLite(path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	now, err := ParseToday(testToday())
	if err != nil {
		t.Fatalf("parse today: %v", err)
	}
	if err := Apply(context.Background(), database, scenario, now); err != nil {
		if err.Error() == errNoLaterDay {
			t.Skip("today is the last day of the month, so no later row can be committed this month")
		}
		t.Fatalf("apply %s: %v", scenario, err)
	}
	cashflow, err := config.LoadCashflowFrom(envGetter(res.Env))
	if err != nil {
		t.Fatalf("load cashflow env: %v", err)
	}
	cfg := config.Config{DefaultUserID: 1, PluggyItemIDs: buildConfig().PluggyItemIDs, Cashflow: cashflow}
	summary, err := services.New(database, cfg).CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("cashflow summary %s: %v", scenario, err)
	}
	return summary
}

func TestPartialAccountsScenario(t *testing.T) {
	s := dataScenarioSummary(t, ScenarioPartialAccounts)
	if s.Status.Syncing || s.Status.Stale || s.Status.Failed {
		t.Fatalf("syncing=%v stale=%v failed=%v, want all false", s.Status.Syncing, s.Status.Stale, s.Status.Failed)
	}
	short := 0
	for _, m := range s.Months {
		if m.AccountsCovered < m.AccountsInScope {
			short++
		}
	}
	if short == 0 {
		t.Fatalf("no month with accounts_covered < accounts_in_scope in %d months", len(s.Months))
	}
	last := s.Months[len(s.Months)-1]
	if last.AccountsCovered != last.AccountsInScope {
		t.Fatalf("current month %s covered=%d scope=%d, want equal", last.Month, last.AccountsCovered, last.AccountsInScope)
	}
	prev := s.Months[len(s.Months)-2]
	if prev.AccountsCovered != prev.AccountsInScope {
		t.Fatalf("month %s covered=%d scope=%d, want equal", prev.Month, prev.AccountsCovered, prev.AccountsInScope)
	}
}

func TestDueNowScenario(t *testing.T) {
	healthy := dataScenarioSummary(t, ScenarioHealthy)
	due := dataScenarioSummary(t, ScenarioDueNow)
	if due.Committed.DueNow == nil {
		t.Fatalf("committed.due_now is nil, want a month")
	}
	if healthy.Committed.DueNow != nil && healthy.Committed.DueNow.Count != 0 {
		t.Fatalf("healthy due_now count = %d, want none", healthy.Committed.DueNow.Count)
	}
	var baseCount int
	var baseCents int64
	if healthy.Committed.DueNow != nil {
		baseCount = healthy.Committed.DueNow.Count
		baseCents = healthy.Committed.DueNow.Cents
	}
	if got := due.Committed.DueNow.Count - baseCount; got != 1 {
		t.Fatalf("due_now count delta = %d, want 1", got)
	}
	if got := due.Committed.DueNow.Cents - baseCents; got != dueNowCents {
		t.Fatalf("due_now cents delta = %d, want %d", got, dueNowCents)
	}
	if got := due.Committed.TotalCents - healthy.Committed.TotalCents; got != dueNowCents {
		t.Fatalf("committed total delta = %d, want %d", got, dueNowCents)
	}
	if s := due.Status; s.Syncing || s.Stale || s.Failed {
		t.Fatalf("syncing=%v stale=%v failed=%v, want all false", s.Syncing, s.Stale, s.Failed)
	}
}

func TestDueNowRowIsThisMonthAndLater(t *testing.T) {
	today, err := ParseToday(testToday())
	if err != nil {
		t.Fatalf("parse today: %v", err)
	}
	date, err := dueNowDate(today)
	if err != nil {
		if err.Error() == errNoLaterDay {
			t.Skip("today is the last day of the month, so no later row can be committed this month")
		}
		t.Fatalf("due now date: %v", err)
	}
	if got := date.Format(time.DateOnly); got <= today.Format(time.DateOnly) || date.Month() != today.Month() {
		t.Fatalf("due now date %s, want later this month than %s", got, testToday())
	}
}

func TestDueNowLastDayFails(t *testing.T) {
	last, err := ParseToday("2026-12-31")
	if err != nil {
		t.Fatalf("parse today: %v", err)
	}
	if _, err := dueNowDate(last); err == nil || err.Error() != errNoLaterDay {
		t.Fatalf("error = %v, want %q", err, errNoLaterDay)
	}
}
