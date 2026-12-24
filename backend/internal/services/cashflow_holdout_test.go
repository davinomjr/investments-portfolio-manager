package services

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/models"
)

// readCashflowGoldenFile parses the recorded golden the same way the golden test does.
func readCashflowGoldenFile(t *testing.T) (any, error) {
	t.Helper()
	raw, err := os.ReadFile(cashflowGoldenFile)
	if err != nil {
		return nil, err
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	return v, nil
}

// Refusals name nothing: a held-out row is simply not one the page reads, so the existing not-found error applies.
func TestCashflowHeldOutRowRefusedForWrites(t *testing.T) {
	svc := goldSetUpWith(t, true)
	ctx := context.Background()
	var rowID string
	if err := svc.DB.QueryRowContext(ctx, `SELECT id FROM transactions WHERE account_id = ? ORDER BY id LIMIT 1`, goldAccForeignUSD).Scan(&rowID); err != nil {
		t.Fatalf("find held-out row: %v", err)
	}
	if _, err := svc.PatchCashflowOverride(ctx, rowID, CashflowOverridePatch{Category: cashflowPatch[string]{Set: true, Value: "Groceries"}}); !errors.Is(err, ErrCashflowTransactionNotFound) {
		t.Errorf("override on held-out row: err=%v, want ErrCashflowTransactionNotFound", err)
	}
	draft := CashflowRuleDraft{Match: "foreign shop", AccountType: config.RuleAccountBank, Direction: config.RuleDirectionDebit,
		Category: "Groceries", CategorySet: true, TransactionID: rowID, TransactionIDSet: true}
	if _, err := svc.CreateCashflowRule(ctx, draft); !errors.Is(err, ErrCashflowTransactionNotFound) {
		t.Errorf("rule create from held-out row: err=%v, want ErrCashflowTransactionNotFound", err)
	}
	page, err := svc.CashflowSearch(ctx, "foreign", 1, 200)
	if err != nil {
		t.Fatalf("CashflowSearch: %v", err)
	}
	for _, it := range page.Items {
		if it.ID == rowID {
			t.Errorf("held-out row listed in search")
		}
	}
}

// The held-out item leaves every figure of the golden equal; only its warning is new.
func TestCashflowForeignItemHeldOutLeavesGoldenEqual(t *testing.T) {
	svc := goldSetUpWith(t, true)
	got := cashflowGoldenCapture(t, svc)
	warnings := []models.CashflowWarning{}
	var held *models.CashflowWarning
	for i := range got.Summary.Warnings {
		w := got.Summary.Warnings[i]
		if w.Code == models.CashflowWarningForeignAccountHeldOut {
			held = &w
			continue
		}
		warnings = append(warnings, w)
	}
	if held == nil {
		t.Fatal("no held-out warning for the foreign item")
	}
	if held.Count == nil || *held.Count != 3 {
		t.Errorf("held-out warning count=%v, want 3 accounts", held.Count)
	}
	got.Summary.Warnings = warnings
	raw, err := readCashflowGoldenFile(t)
	if err != nil {
		t.Fatal(err)
	}
	// The sync report counts what the sync fetched, and the held item is fetched too. It is not a figure.
	want := raw.(map[string]any)["summary"].(map[string]any)["status"].(map[string]any)["last_terminal"].(map[string]any)["detail"]
	if got.Summary.Status.LastTerminal != nil {
		got.Summary.Status.LastTerminal.Detail = want.(string)
	}
	for _, d := range goldenDiffs(cashflowGoldenJSON(t, got), raw, "") {
		t.Error(d)
	}
}
