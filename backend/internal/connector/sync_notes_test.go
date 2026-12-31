package connector

import (
	"reflect"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/models"
)

const wantLotsOutdated = "Fixed income and Tesouro deposits may be out of date, and the list of deposits may be incomplete."

func connectorSyncState(outcome models.SyncOutcome, stale bool) models.SyncState {
	at := time.Date(2041, 3, 15, 10, 0, 0, 0, time.UTC)
	return models.SyncState{LastStartedAt: &at, LastCompletedAt: &at, LastOutcome: outcome, Stale: stale, DataStopsAt: strPtr("2041-03-15")}
}

func TestMCPInvestmentSyncNotes(t *testing.T) {
	healthy := connectorSyncState("completed", false)
	never := models.SyncState{Stale: true}
	onlyFailed := models.SyncState{Stale: true, LastOutcome: "failed"}
	stale := connectorSyncState("completed", true)
	failed := connectorSyncState("failed", false)
	cases := []struct {
		name  string
		state models.SyncState
		ibkr  []string
		plugg []string
	}{
		{name: "healthy", state: healthy},
		{
			name:  "stale",
			state: stale,
			plugg: []string{"The Pluggy investment data is stale. It stops at 15 Mar 2041 (Brazil time)."},
			ibkr:  []string{"The IBKR data is stale. It stops at 15 Mar 2041 (Brazil time)."},
		},
		{
			name:  "failed",
			state: failed,
			plugg: []string{"The last Pluggy investment sync failed. The data stops at 15 Mar 2041 (Brazil time) and may be incomplete."},
			ibkr:  []string{"The last IBKR sync failed. The data stops at 15 Mar 2041 (Brazil time) and may be incomplete."},
		},
		{
			name:  "never run",
			state: never,
			plugg: []string{"The Pluggy investment sync has never completed, so its data may be missing or incomplete."},
			ibkr:  []string{"The IBKR sync has never completed, so its data may be missing or incomplete."},
		},
		{
			name:  "failed and never completed",
			state: onlyFailed,
			plugg: []string{
				"The last Pluggy investment sync failed. The data stops at an unknown date and may be incomplete.",
				"The Pluggy investment sync has never completed, so its data may be missing or incomplete.",
			},
			ibkr: []string{
				"The last IBKR sync failed. The data stops at an unknown date and may be incomplete.",
				"The IBKR sync has never completed, so its data may be missing or incomplete.",
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ok := healthy
			if got := investmentNotes(models.InvestmentSyncs{Pluggy: c.state, IBKR: &ok}); !reflect.DeepEqual(got, c.plugg) {
				t.Errorf("Pluggy: %q want %q", got, c.plugg)
			}
			state := c.state
			if got := investmentNotes(models.InvestmentSyncs{Pluggy: healthy, IBKR: &state}); !reflect.DeepEqual(got, c.ibkr) {
				t.Errorf("IBKR: %q want %q", got, c.ibkr)
			}
		})
	}
	t.Run("IBKR not used", func(t *testing.T) {
		if got := investmentNotes(models.InvestmentSyncs{Pluggy: healthy}); got != nil {
			t.Fatalf("got %q", got)
		}
	})
}

func TestMCPOutdatedLotsNote(t *testing.T) {
	got := investmentNotes(models.InvestmentSyncs{Pluggy: connectorSyncState("completed", false), LotsMayBeOutdated: true})
	if want := []string{wantLotsOutdated}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestMCPAccountsAndInvestmentNotesStayApart(t *testing.T) {
	failedAccounts := models.CashflowSummary{Status: models.CashflowStatus{Failed: true}}
	healthy := models.InvestmentSyncs{Pluggy: connectorSyncState("completed", false)}
	if got := investmentNotes(healthy); got != nil {
		t.Errorf("failed accounts sync: investment notes %q", got)
	}
	if got := syncNotes(failedAccounts.Status); len(got) != 1 {
		t.Errorf("failed accounts sync: accounts notes %q", got)
	}
	failed := connectorSyncState("failed", false)
	broken := models.InvestmentSyncs{Pluggy: failed, IBKR: &failed, LotsMayBeOutdated: true}
	if got := investmentNotes(broken); len(got) != 3 {
		t.Errorf("failed investment syncs: investment notes %q", got)
	}
	if got, want := summaryNotes(models.CashflowSummary{}), []string{wantPartial, wantMoves}; !reflect.DeepEqual(got, want) {
		t.Errorf("failed investment syncs: accounts notes %q want %q", got, want)
	}
}
