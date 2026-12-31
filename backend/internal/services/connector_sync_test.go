package services

import (
	"context"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/models"
)

// The clock is at 2041-03-15T12:00:00Z.
func connectorSyncService(t *testing.T) *Service {
	t.Helper()
	svc := newTestService(t)
	svc.Config.IBKRFlexToken, svc.Config.IBKRFlexQueryID = "token", "query"
	svc.Config.DefaultUserID = 1
	newConnectorClock(svc, connectorStart)
	return svc
}

func connectorJob(t *testing.T, svc *Service, source, status, created, updated string) {
	t.Helper()
	if _, err := svc.DB.Exec(`INSERT INTO import_jobs(source, status, detail, created_at, updated_at) VALUES(?, ?, '', ?, ?)`,
		source, status, created, updated); err != nil {
		t.Fatal(err)
	}
}

func connectorLot(t *testing.T, svc *Service, id, syncedAt string) {
	t.Helper()
	if _, err := svc.DB.Exec(`INSERT INTO fixed_income_lots(id, synced_at) VALUES(?, ?)`, id, syncedAt); err != nil {
		t.Fatal(err)
	}
}

func connectorSyncs(t *testing.T, svc *Service) models.InvestmentSyncs {
	t.Helper()
	got, err := svc.InvestmentSyncs(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

type connectorWantSync struct {
	started, completed, day string
	outcome                 models.SyncOutcome
	stale                   bool
}

func checkConnectorSync(t *testing.T, name string, got models.SyncState, want connectorWantSync) {
	t.Helper()
	stamp := func(at *time.Time) string {
		if at == nil {
			return ""
		}
		return at.Format(time.RFC3339)
	}
	day := ""
	if got.DataStopsAt != nil {
		day = *got.DataStopsAt
	}
	have := connectorWantSync{stamp(got.LastStartedAt), stamp(got.LastCompletedAt), day, got.LastOutcome, got.Stale}
	if have != want {
		t.Errorf("%s: got %+v want %+v", name, have, want)
	}
}

var connectorHealthySync = connectorWantSync{"2041-03-15T10:00:00Z", "2041-03-15T10:05:00Z", "2041-03-15", models.SyncCompleted, false}

func TestConnectorInvestmentSyncStates(t *testing.T) {
	type job struct{ status, created, updated string }
	healthy := job{"completed", "2041-03-15T10:00:00Z", "2041-03-15T10:05:00Z"}
	cases := []struct {
		name string
		jobs []job
		want connectorWantSync
	}{
		{"healthy", []job{healthy}, connectorHealthySync},
		{"exactly a day old", []job{{"completed", "2041-03-14T11:55:00Z", "2041-03-14T12:00:00Z"}},
			connectorWantSync{"2041-03-14T11:55:00Z", "2041-03-14T12:00:00Z", "2041-03-14", "completed", false}},
		{"stale", []job{{"completed", "2041-03-14T11:55:00Z", "2041-03-14T11:59:59Z"}},
			connectorWantSync{"2041-03-14T11:55:00Z", "2041-03-14T11:59:59Z", "2041-03-14", "completed", true}},
		{"date is the Brazil day", []job{{"completed", "2041-03-15T02:00:00Z", "2041-03-15T02:59:59Z"}},
			connectorWantSync{"2041-03-15T02:00:00Z", "2041-03-15T02:59:59Z", "2041-03-14", "completed", false}},
		{"failed", []job{healthy, {"failed", "2041-03-15T11:00:00Z", "2041-03-15T11:01:00Z"}},
			connectorWantSync{"2041-03-15T10:00:00Z", "2041-03-15T10:05:00Z", "2041-03-15", "failed", false}},
		{"running after completed", []job{healthy, {"running", "2041-03-15T11:00:00Z", "2041-03-15T11:00:00Z"}}, connectorHealthySync},
		{"never run", nil, connectorWantSync{stale: true}},
		{"only failed", []job{{"failed", "2041-03-15T11:00:00Z", "2041-03-15T11:01:00Z"}}, connectorWantSync{outcome: "failed", stale: true}},
		{"only running", []job{{"running", "2041-03-15T11:00:00Z", "2041-03-15T11:00:00Z"}}, connectorWantSync{stale: true}},
	}
	for _, source := range []string{"pluggy", "ibkr"} {
		other := map[string]string{"pluggy": "ibkr", "ibkr": "pluggy"}[source]
		for _, c := range cases {
			t.Run(source+" "+c.name, func(t *testing.T) {
				svc := connectorSyncService(t)
				connectorJob(t, svc, other, "completed", healthy.created, healthy.updated)
				for _, j := range c.jobs {
					connectorJob(t, svc, source, j.status, j.created, j.updated)
				}
				got := connectorSyncs(t, svc)
				if got.IBKR == nil {
					t.Fatal("IBKR missing")
				}
				states := map[string]models.SyncState{"pluggy": got.Pluggy, "ibkr": *got.IBKR}
				checkConnectorSync(t, source, states[source], c.want)
				checkConnectorSync(t, other, states[other], connectorHealthySync)
			})
		}
	}
}

func TestConnectorIBKRListedOnlyWhenUsed(t *testing.T) {
	cases := []struct {
		name, token, query, source string
		listed                     bool
	}{
		{"configured", "token", "query", "", true},
		{"nothing", "", "", "", false},
		{"half configured", "token", "", "", false},
		{"has positions", "", "", "ibkr", true},
		{"only Pluggy positions", "", "", "pluggy", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := connectorSyncService(t)
			svc.Config.IBKRFlexToken, svc.Config.IBKRFlexQueryID = c.token, c.query
			if c.source != "" {
				seedFullPosition(t, svc, "ABC", "stock", 1, 1, "", c.source, false, 0)
			}
			if got := connectorSyncs(t, svc); (got.IBKR != nil) != c.listed {
				t.Fatalf("IBKR=%+v want listed %v", got.IBKR, c.listed)
			}
		})
	}
}

func TestConnectorAccountsAndInvestmentFailuresStayApart(t *testing.T) {
	cases := []struct {
		name, failed           string
		accounts, pluggy, ibkr bool
	}{
		{"accounts", "pluggy_accounts", true, false, false},
		{"Pluggy investments", "pluggy", false, true, false},
		{"IBKR", "ibkr", false, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := connectorSyncService(t)
			for _, source := range []string{"pluggy_accounts", "pluggy", "ibkr"} {
				connectorJob(t, svc, source, "completed", "2041-03-15T10:00:00Z", "2041-03-15T10:05:00Z")
			}
			connectorJob(t, svc, c.failed, "failed", "2041-03-15T11:00:00Z", "2041-03-15T11:01:00Z")
			accounts, err := svc.cashflowStatus(context.Background(), providerState{})
			if err != nil {
				t.Fatal(err)
			}
			got := connectorSyncs(t, svc)
			if accounts.Failed != c.accounts || (got.Pluggy.LastOutcome == "failed") != c.pluggy || (got.IBKR.LastOutcome == "failed") != c.ibkr {
				t.Fatalf("accounts failed=%v Pluggy=%q IBKR=%q", accounts.Failed, got.Pluggy.LastOutcome, got.IBKR.LastOutcome)
			}
		})
	}
}

func TestConnectorLotsMayBeOutdated(t *testing.T) {
	cases := []struct {
		name     string
		lots     []string
		outdated bool
	}{
		{"completed sync with no stored lots", nil, true},
		{"only older lots", []string{"2041-03-15T09:59:59Z"}, true},
		{"written the second the sync started", []string{"2041-03-15T10:00:00Z"}, false},
		{"written during the sync", []string{"2041-03-15T10:00:01Z"}, false},
		{"newest lot decides", []string{"2041-03-01T10:00:00Z", "2041-03-15T10:00:00Z"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := connectorSyncService(t)
			connectorJob(t, svc, "pluggy", "completed", "2041-03-15T10:00:00Z", "2041-03-15T10:05:00Z")
			// Another source's later sync must not age the Pluggy lots.
			connectorJob(t, svc, "ibkr", "completed", "2041-03-15T11:00:00Z", "2041-03-15T11:05:00Z")
			for i, at := range c.lots {
				connectorLot(t, svc, string(rune('a'+i)), at)
			}
			if got := connectorSyncs(t, svc); got.LotsMayBeOutdated != c.outdated {
				t.Fatalf("outdated=%v want %v", got.LotsMayBeOutdated, c.outdated)
			}
		})
	}
	t.Run("never completed", func(t *testing.T) {
		svc := connectorSyncService(t)
		connectorJob(t, svc, "pluggy", "failed", "2041-03-15T10:00:00Z", "2041-03-15T10:05:00Z")
		if connectorSyncs(t, svc).LotsMayBeOutdated {
			t.Fatal("flagged with no completed sync")
		}
	})
}

func TestConnectorSyncStartOnlyMovesOnCompletion(t *testing.T) {
	for _, source := range []string{"pluggy", "ibkr"} {
		for _, later := range []string{"failed", "running"} {
			t.Run(source+" "+later, func(t *testing.T) {
				svc := connectorSyncService(t)
				start := func() string {
					got := connectorSyncs(t, svc)
					st := got.Pluggy
					if source == "ibkr" {
						st = *got.IBKR
					}
					if st.LastStartedAt == nil {
						return "none"
					}
					return st.LastStartedAt.Format(time.RFC3339)
				}
				connectorJob(t, svc, source, later, "2041-03-15T08:00:00Z", "2041-03-15T08:05:00Z")
				if got := start(); got != "none" {
					t.Fatalf("never completed: start=%s", got)
				}
				connectorJob(t, svc, source, "completed", "2041-03-15T10:00:00Z", "2041-03-15T10:05:00Z")
				connectorJob(t, svc, source, later, "2041-03-15T11:00:00Z", "2041-03-15T11:05:00Z")
				if got := start(); got != "2041-03-15T10:00:00Z" {
					t.Fatalf("after a later %s job: start=%s", later, got)
				}
			})
		}
	}
}
