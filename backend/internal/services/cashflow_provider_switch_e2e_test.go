package services

import (
	"context"
	"encoding/json"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/models"
)

// Fake data only. The helpers run the real accounts job against the fake Pluggy and the fake Central Bank.

// switchProviderCfg is the provider configuration of the readyJob fixtures, as the environment reads it.
func switchProviderCfg() config.CashflowConfig {
	return config.CashflowConfig{
		ProviderItemID:        readyJobProvider,
		ProviderRSUMarkers:    []string{readyJobRSUMarker},
		ProviderBrokerMarkers: []string{readyJobBrokerMark},
	}
}

// switchSummary reads the whole summary and drops the provider notices, the only parts that may differ from the
// baseline. Everything else is compared as JSON.
func switchSummary(t *testing.T, env *accountsJobEnv) string {
	t.Helper()
	return switchSummaryWith(t, env, false)
}

// switchFigures is switchSummary without the diagnostics: the sync status changes with every run, and the
// observability account list gains a row for each new account.
func switchFigures(t *testing.T, env *accountsJobEnv) string {
	t.Helper()
	return switchSummaryWith(t, env, true)
}

func switchSummaryWith(t *testing.T, env *accountsJobEnv, dropStatus bool) string {
	t.Helper()
	sum, err := env.svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	kept := sum.Warnings[:0]
	for _, w := range sum.Warnings {
		if w.Code == models.CashflowWarningProviderNotReady || w.Code == models.CashflowWarningProviderNotListed {
			continue
		}
		kept = append(kept, w)
	}
	sum.Warnings = kept
	if dropStatus {
		sum.Status = models.CashflowStatus{}
		sum.Observability.Accounts = nil
	}
	raw, err := json.Marshal(sum)
	if err != nil {
		t.Fatalf("marshal summary: %v", err)
	}
	return string(raw)
}

// switchBaseline is the same data with the provider variables absent: the figures of today.
func switchBaseline(t *testing.T, env *accountsJobEnv) string {
	t.Helper()
	saved := env.svc.Config.Cashflow
	env.svc.Config.Cashflow = config.CashflowConfig{}
	defer func() { env.svc.Config.Cashflow = saved }()
	return switchSummary(t, env)
}

// switchReadyStamp is the stored ready_at, or "" when there is no activation row.
func switchReadyStamp(t *testing.T, env *accountsJobEnv) string {
	t.Helper()
	var ready string
	if err := env.svc.DB.QueryRow(`SELECT COALESCE((SELECT ready_at FROM cashflow_provider_activation WHERE id = 1), '')`).Scan(&ready); err != nil {
		t.Fatalf("read ready_at: %v", err)
	}
	return ready
}

// Each case leaves the gate closed for one reason; the whole summary must equal the baseline.
func TestSwitchNotReadyEqualsBaseline(t *testing.T) {
	tests := []struct {
		name  string
		setup func(env *accountsJobEnv, cbDown *bool)
	}{
		{name: "no RSU row", setup: func(env *accountsJobEnv, cbDown *bool) { env.setDollarTransactions(false) }},
		{name: "rate missing", setup: func(env *accountsJobEnv, cbDown *bool) { *cbDown = true }},
		{name: "item still loading", setup: func(env *accountsJobEnv, cbDown *bool) {
			env.fake.configure(func(f *accountsJobFake) {
				f.itemBody[readyJobProvider] = accountsJobItemJSON(readyJobProvider, "UPDATING")
			})
		}},
		{name: "no activation row", setup: func(env *accountsJobEnv, cbDown *bool) {
			if _, err := env.svc.DB.Exec(`DELETE FROM cashflow_provider_activation`); err != nil {
				t.Fatalf("delete activation: %v", err)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cbDown := false
			env := readyJobEnv(t, true, &cbDown)
			tt.setup(env, &cbDown)
			env.runJob()
			if got := switchReadyStamp(t, env); got != "" {
				t.Fatalf("gate opened (ready_at %q), the case needs it closed", got)
			}
			configured := switchSummary(t, env)
			if want := switchBaseline(t, env); configured != want {
				t.Errorf("summary of a not-ready item differs from the baseline")
			}
		})
	}
}

// Once ready, the figures change: the RSU arrival is income and the dollar row converts at the rate.
func TestSwitchReadyChangesFigures(t *testing.T) {
	cbDown := false
	env := readyJobEnv(t, true, &cbDown)
	env.runJob()
	if switchReadyStamp(t, env) == "" {
		t.Fatalf("gate not open after the run")
	}
	ready := switchSummary(t, env)
	if ready == switchBaseline(t, env) {
		t.Fatalf("ready summary equals the baseline; the provider figures did not change")
	}
}

// A new empty provider account and a history refetch do not switch the state back.
func TestSwitchReadyStaysAfterNewAccountAndRefetch(t *testing.T) {
	cbDown := false
	env := readyJobEnv(t, true, &cbDown)
	env.runJob()
	before := switchFigures(t, env)
	stamp := switchReadyStamp(t, env)

	env.fake.configure(func(f *accountsJobFake) {
		f.accountsBody[readyJobProvider] = accountsJobPage(readyJobDollarJSON(),
			`{"id":"fake-acc-dollar-2","type":"BANK","subtype":"CHECKING_ACCOUNT","name":"Conta Fake 2","currencyCode":"USD","balance":0}`)
		f.txPages["fake-acc-dollar-2"] = map[string]string{"": accountsJobTxPage("")}
	})
	// The same day keeps the summary's "today" fixed, so only the stored state can change a figure.
	if _, err := env.svc.DB.Exec(`UPDATE accounts SET history_complete_at = NULL WHERE item_id = ?`, readyJobProvider); err != nil {
		t.Fatalf("clear history: %v", err)
	}
	env.runJob()

	if got := switchReadyStamp(t, env); got != stamp {
		t.Fatalf("ready_at changed from %q to %q", stamp, got)
	}
	if after := switchFigures(t, env); after != before {
		i := 0
		for i < len(before) && i < len(after) && before[i] == after[i] {
			i++
		}
		t.Errorf("summary changed after a new empty account and a refetch at byte %d:\nbefore %s\nafter  %s", i, before[max(0, i-150):min(len(before), i+80)], after[max(0, i-150):min(len(after), i+80)])
	}
}

// Variables removed: the summary equals the baseline with no sync, and the stored row does not change the figures.
func TestSwitchVariablesRemovedEqualsBaselineWithoutSync(t *testing.T) {
	cbDown := false
	env := readyJobEnv(t, true, &cbDown)
	env.runJob()
	if switchReadyStamp(t, env) == "" {
		t.Fatalf("gate not open before the switch off")
	}
	env.svc.Config.Cashflow = config.CashflowConfig{}
	if got := switchSummary(t, env); got != switchBaseline(t, env) {
		t.Errorf("summary with the variables removed differs from the baseline")
	}
}

// On both sides of the switch the summary must pass its conservation check; a mismatch reports it unavailable.
func TestSwitchReadyConservationHolds(t *testing.T) {
	cbDown := false
	env := readyJobEnv(t, true, &cbDown)
	env.runJob()
	if _, err := env.svc.CashflowSummary(context.Background()); err != nil {
		t.Fatalf("summary unavailable on a ready item: %v", err)
	}
}

// A write on a ready row reads the same state as the page: the row is converted and its reais amount is returned.
func TestSwitchReadyOverrideWriteReturnsReaisAmount(t *testing.T) {
	cbDown := false
	env := readyJobEnv(t, true, &cbDown)
	env.runJob()
	got, err := env.svc.PatchCashflowOverride(context.Background(), "tx-ready-rsu-1",
		CashflowOverridePatch{Reviewed: cashflowPatch[bool]{Set: true, Value: true}})
	if err != nil {
		t.Fatalf("patch on a ready row: %v", err)
	}
	if got.Cents == 0 {
		t.Errorf("ready row has no reais amount in the write response")
	}
}

// An override that names a category no longer in the seed is counted on a ready row of the provider account.
func TestSwitchReadyCountsStaleCategoryOnProviderRow(t *testing.T) {
	cbDown := false
	env := readyJobEnv(t, true, &cbDown)
	env.runJob()
	if _, err := env.svc.DB.Exec(`INSERT INTO transaction_overrides(transaction_id, category, updated_at) VALUES('tx-ready-rsu-1', 'Fake Gone Category', '2026-12-24T00:00:00Z')`); err != nil {
		t.Fatalf("seed override: %v", err)
	}
	sum, err := env.svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	if got := sum.Observability.OverrideCategoriesNotInSeed; got != 1 {
		t.Errorf("override categories not in seed = %d, want 1 on a ready provider row", got)
	}
}

// A ready row stored for another item does not activate the configured provider item: the figures stay baseline.
func TestSwitchReadyRowOfAnotherItemEqualsBaseline(t *testing.T) {
	cbDown := false
	env := readyJobEnv(t, true, &cbDown)
	env.runJob()
	if switchReadyStamp(t, env) == "" {
		t.Fatalf("gate not open after the run, so the other-item row proves nothing")
	}
	if _, err := env.svc.DB.Exec(`UPDATE cashflow_provider_activation SET item_id = 'fake-item-other' WHERE id = 1`); err != nil {
		t.Fatalf("retarget activation: %v", err)
	}
	if configured, want := switchSummary(t, env), switchBaseline(t, env); configured != want {
		t.Errorf("summary with a ready row for another item differs from the baseline")
	}
}

// A held provider item with no accounts yet shows its not-ready notice only, not a foreign-account count of 0.
func TestHeldProviderWithoutAccountsHasNoHeldOutWarning(t *testing.T) {
	cbDown := false
	env := readyJobEnv(t, true, &cbDown)
	sum, err := env.svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	var notReady bool
	for _, w := range sum.Warnings {
		switch w.Code {
		case models.CashflowWarningProviderNotReady:
			notReady = true
		case models.CashflowWarningForeignAccountHeldOut:
			t.Errorf("held-out warning present with no foreign account (count %v)", w.Count)
		}
	}
	if !notReady {
		t.Fatalf("not-ready warning missing for a held provider item")
	}
}
