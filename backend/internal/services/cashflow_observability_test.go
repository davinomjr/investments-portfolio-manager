package services

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/models"
)

// Fake data only.

const (
	cfoOverrideSQL = `INSERT INTO transaction_overrides(transaction_id, category, updated_at) VALUES(?, ?, '2026-12-01T00:00:00Z')`
	cfoGoneCat     = "fake-cfo-gone-category"
)

func TestCashflowObservabilityCounts(t *testing.T) {
	svc := cfdService(t, cfdCompleteConfig())
	ctx := context.Background()
	cashflowLoadAccount(t, svc, cfdCardID, cashflowLoadItem, accountTypeCredit, "", cfSumFirstDone, cfSumFirstDone)
	cfdTx(t, svc, "fake-cfo-plain", cfdCardID, cfdRecent, txTypeDebit, "", -3)
	cfdTx(t, svc, "fake-cfo-gone", cfdCardID, cfdRecent, txTypeDebit, "", -4)
	if _, err := svc.DB.ExecContext(ctx, cfoOverrideSQL, "fake-cfo-missing-tx", "fake-cfo-anything"); err != nil {
		t.Fatalf("orphan override: %v", err)
	}
	if _, err := svc.DB.ExecContext(ctx, cfoOverrideSQL, "fake-cfo-gone", cfoGoneCat); err != nil {
		t.Fatalf("override with removed category: %v", err)
	}

	obs := cfSumMust(t, svc).Observability
	// The "gone" row's override names a category that left the seed, so it reads as unset
	// and counts as uncategorized along with the plain row.
	if obs.UncategorizedRows != 2 {
		t.Errorf("uncategorized_rows = %d, want 2 (an override category outside the seed reads as unset)", obs.UncategorizedRows)
	}
	if obs.OrphanOverrides != 1 {
		t.Errorf("orphan_overrides = %d, want 1", obs.OrphanOverrides)
	}
	if obs.OverrideCategoriesNotInSeed != 2 {
		t.Errorf("override_categories_not_in_seed = %d, want 2", obs.OverrideCategoriesNotInSeed)
	}
}

func TestCashflowObservabilityCountsZeroWhenClean(t *testing.T) {
	svc := cfdService(t, cfdCompleteConfig())
	obs := cfSumMust(t, svc).Observability
	if obs.UncategorizedRows != 0 || obs.OrphanOverrides != 0 || obs.OverrideCategoriesNotInSeed != 0 {
		t.Errorf("counts = %+v, want zeros", obs)
	}
	if obs.Accounts == nil || len(obs.Accounts) != 0 {
		t.Errorf("accounts = %#v, want empty non-nil", obs.Accounts)
	}
}

func TestCashflowObservabilityAccountsOrderedAndFields(t *testing.T) {
	svc := cfdService(t, cfdCompleteConfig())
	cashflowLoadAccount(t, svc, "fake-cfo-b", cashflowLoadItem, accountTypeCredit, "FAKECARDSUB", cfSumFirstDone, cfSumFirstDone)
	cashflowLoadAccount(t, svc, "fake-cfo-a", cashflowLoadItem, accountTypeBank, "", "", "")
	cfdTx(t, svc, "fake-cfo-acc-tx", "fake-cfo-b", cfdRecent, txTypeDebit, "", -2)

	accounts := cfSumMust(t, svc).Observability.Accounts
	want := []models.CashflowObservabilityAccount{
		{Type: accountTypeBank, Subtype: "", HistoryCompleteAt: "", HistoryFirstCompleteAt: "", HasTransactions: false},
		{Type: accountTypeCredit, Subtype: "FAKECARDSUB", HistoryCompleteAt: cfSumFirstDone, HistoryFirstCompleteAt: cfSumFirstDone, HasTransactions: true},
	}
	if len(accounts) != len(want) {
		t.Fatalf("accounts = %+v, want %d entries", accounts, len(want))
	}
	for i := range want {
		if accounts[i] != want[i] {
			t.Errorf("accounts[%d] = %+v, want %+v", i, accounts[i], want[i])
		}
	}

	data, err := json.Marshal(accounts)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var raw []map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for _, entry := range raw {
		if len(entry) != 5 {
			t.Errorf("account keys = %d, want 5", len(entry))
		}
		for _, k := range []string{"id", "name", "account_id"} {
			if _, ok := entry[k]; ok {
				t.Errorf("account entry carries key %q", k)
			}
		}
	}
}

func TestCashflowObservabilityAccountsNoConfigInSummaryFields(t *testing.T) {
	cfg := cfdCompleteConfig()
	cfg.LiquidityMarkers = []string{"FAKEOBSMARKER"}
	svc := newTestServiceWithConfig(t, config.Config{DefaultUserID: 1, PluggyItemIDs: []string{cashflowLoadItem}, Cashflow: cfg})
	cashflowLoadAccount(t, svc, cfdBankID, cashflowLoadItem, accountTypeBank, "", "", "")

	summary := cfSumMust(t, svc)
	out, err := json.Marshal(summary.Observability)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if got := string(out); strings.Contains(got, "FAKEOBSMARKER") || strings.Contains(got, cfdBankID) {
		t.Errorf("observability leaks configured value or account id: %s", got)
	}
}
