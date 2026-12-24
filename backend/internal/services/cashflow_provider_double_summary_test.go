package services

import (
	"context"
	"testing"

	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. The real accounts job opens the gate, then rows and overrides are stored and read through the
// summary and the drill-down, so the count the warning shows is checked against the rows the filter lists.
func TestProviderDoubleCountSummaryMatchesList(t *testing.T) {
	cbDown := false
	env := readyJobEnv(t, true, &cbDown)
	env.runJob()
	if switchReadyStamp(t, env) == "" {
		t.Fatalf("gate not open after the run")
	}
	db := env.svc.DB
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	bank := func(id, typ, source string, amount float64) {
		t.Helper()
		if err := testfixture.InsertTransaction(t, db, testfixture.Row{
			ID: id, AccountID: readyJobBankAccount, Date: "2026-12-03", Description: testfixture.Description("Fake bank row"),
			Amount: amount, Type: typ, Status: "POSTED",
		}); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
		exec(`UPDATE transactions SET source_class = ? WHERE id = ?`, source, id)
	}
	// edit stores an override; kind "" with category set is a category-only edit.
	edit := func(id, kind, move, category string) {
		t.Helper()
		var k, m any
		if kind != "" {
			k = kind
		}
		if move != "" {
			m = move
		}
		exec(`INSERT INTO transaction_overrides(transaction_id, category, updated_at, kind, move_type) VALUES(?, ?, '2026-12-24T00:00:00Z', ?, ?)`,
			id, category, k, m)
	}

	bank("fake-dbl-income", "CREDIT", "rsu", 100)
	edit("fake-dbl-income", "income", "", "")
	bank("fake-dbl-spend", "DEBIT", "provider_out", -50)
	edit("fake-dbl-spend", "spending", "", "")
	bank("fake-dbl-invest", "DEBIT", "provider_out", -60)
	edit("fake-dbl-invest", "move", "investment", "")
	bank("fake-ok-own", "CREDIT", "rsu", 70)
	edit("fake-ok-own", "move", "own_transfer", "")
	bank("fake-ok-untyped", "CREDIT", "rsu", 30)
	edit("fake-ok-untyped", "move", "", "")
	bank("fake-ok-category", "CREDIT", "rsu", 20)
	edit("fake-ok-category", "", "", "Fake Category")
	bank("fake-ok-none", "CREDIT", "rsu", 10)

	// A dollar row dated before any rate: it has no reais amount and is counted as waiting for its rate.
	if err := testfixture.InsertTransaction(t, db, testfixture.Row{
		ID: "fake-dollar-no-rate", AccountID: readyJobDollarAcc, Date: "2026-10-01", Description: testfixture.Description("Fake dollar deposit"),
		Amount: 7, Type: "CREDIT", Status: "POSTED",
	}); err != nil {
		t.Fatalf("insert dollar row: %v", err)
	}
	exec(`UPDATE transactions SET currency = 'USD' WHERE id = 'fake-dollar-no-rate'`)

	ctx := context.Background()
	sum, err := env.svc.CashflowSummary(ctx)
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	wantListed := map[string]bool{"fake-dbl-income": true, "fake-dbl-spend": true, "fake-dbl-invest": true}
	if n, ok := warningCountOf(sum.Warnings, models.CashflowWarningProviderDoubleCount); !ok || n != len(wantListed) {
		t.Fatalf("double count warning = (%d, present %v), want %d", n, ok, len(wantListed))
	}
	if n, ok := warningCountOf(sum.Warnings, models.CashflowWarningProviderRateMissing); !ok || n != 1 {
		t.Fatalf("rate missing warning = (%d, present %v), want 1", n, ok)
	}

	page, err := env.svc.CashflowTransactions(ctx, CashflowTransactionFilter{DoubleCount: true, Page: 1, PageSize: 100})
	if err != nil {
		t.Fatalf("drill-down: %v", err)
	}
	if page.Total != len(wantListed) {
		t.Fatalf("filter total = %d, want %d", page.Total, len(wantListed))
	}
	for _, item := range page.Items {
		if !wantListed[item.ID] {
			t.Errorf("filter lists %s, which is not a double count", item.ID)
		}
	}
}

// warningCountOf returns the count of the first warning with code, and whether one is present.
func warningCountOf(warnings []models.CashflowWarning, code models.CashflowWarningCode) (int, bool) {
	for _, w := range warnings {
		if w.Code != code {
			continue
		}
		if w.Count == nil {
			return 0, true
		}
		return *w.Count, true
	}
	return 0, false
}
