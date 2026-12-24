package services

import (
	"context"
	"testing"
)

// The loader and the conservation query must agree on every pair of account and row currency of the active item,
// so the summary never fails on a row. Each case states the reais centavos the row has, or none.
func TestCashflowConvertCurrencyGridConserves(t *testing.T) {
	cases := []struct {
		account, row string
		wantCents    int64
		wantAmount   bool
	}{
		{"USD", "USD", 5100, true},
		{"USD", "BRL", 1000, true},
		{"USD", "EUR", 0, false},
		{"USD", "", 0, false},
		{"EUR", "USD", 5100, true},
		{"EUR", "BRL", 1000, true},
		{"EUR", "EUR", 0, false},
		{"EUR", "", 0, false},
		{"", "USD", 0, false},
		{"", "BRL", 1000, true},
		{"", "EUR", 0, false},
		{"", "", 0, false},
	}
	const rowID = "fake-grid-row"
	for _, tc := range cases {
		t.Run("account "+tc.account+" row "+tc.row, func(t *testing.T) {
			svc, _ := cashflowConvertFixture(t, true, true)
			if _, err := svc.DB.ExecContext(context.Background(), `UPDATE accounts SET currency = ? WHERE id = ?`, tc.account, cfConvUSDID); err != nil {
				t.Fatalf("set account currency: %v", err)
			}
			cashflowConvertStoreRate(t, svc, cfConvRateDay, "5.1")
			cashflowConvertRow(t, svc, rowID, cfConvRateDay, 10, tc.row)
			if _, err := cashflowSummaryWithin(t, svc, cashflowSnapshotTimeout); err != nil {
				t.Fatalf("CashflowSummary: %v", err)
			}
			d, err := svc.loadCashflow(context.Background())
			if err != nil {
				t.Fatalf("loadCashflow: %v", err)
			}
			res := noAmountByID(d.classifyAll())[rowID].Result
			if res.NoAmount == tc.wantAmount || (tc.wantAmount && res.Cents != tc.wantCents) {
				t.Errorf("row = cents %d no amount %v, want cents %d amount %v", res.Cents, res.NoAmount, tc.wantCents, tc.wantAmount)
			}
		})
	}
}
