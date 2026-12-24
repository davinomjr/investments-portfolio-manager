package services

import (
	"context"
	"testing"
)

// After the fake sync, the stored currency of the no-currency row and account is empty, while the
// readers that return it, and the loader's input, keep their own rules.
func TestEmptyCurrencyReadsAsBRLOnReaders(t *testing.T) {
	svc := goldSetUp(t)
	ctx := context.Background()

	var stored string
	if err := svc.DB.QueryRowContext(ctx, `SELECT currency FROM accounts WHERE id = ?`, goldAccSavings).Scan(&stored); err != nil {
		t.Fatalf("read stored account currency: %v", err)
	}
	if stored != "" {
		t.Fatalf("stored account currency=%q, want empty", stored)
	}

	txs, _, err := svc.ListPluggyTransactions(ctx, TransactionFilter{IncludeAll: true, Page: 1, PageSize: 500})
	if err != nil {
		t.Fatalf("ListPluggyTransactions: %v", err)
	}
	found := false
	for _, tx := range txs {
		if tx.ID == "gold-11-no-currency" {
			found = true
			if tx.Currency != "BRL" {
				t.Errorf("/transactions currency for a row with no currency=%q, want BRL", tx.Currency)
			}
		}
	}
	if !found {
		t.Fatal("no-currency row not listed")
	}

	accounts, err := svc.ListPluggyAccounts(ctx, true)
	if err != nil {
		t.Fatalf("ListPluggyAccounts: %v", err)
	}
	found = false
	for _, a := range accounts {
		if a.ID == goldAccSavings {
			found = true
			if a.Currency != "BRL" {
				t.Errorf("/accounts currency for an account with no currency=%q, want BRL", a.Currency)
			}
		}
	}
	if !found {
		t.Fatal("savings account not listed")
	}

	d, err := svc.loadCashflow(ctx)
	if err != nil {
		t.Fatalf("loadCashflow: %v", err)
	}
	if got, ok := d.AccountCurrency[goldAccSavings]; !ok || got != "" {
		t.Errorf("loader account currency=%q (present %v), want the stored empty value", got, ok)
	}
	rowSeen := false
	for _, in := range d.Inputs {
		if in.Row.ID == "gold-11-no-currency" {
			rowSeen = true
			if in.Row.Currency != "" {
				t.Errorf("loader row currency=%q, want the stored empty value", in.Row.Currency)
			}
		}
	}
	if !rowSeen {
		t.Fatal("no-currency row not loaded")
	}
}
