package httpapi

import (
	"encoding/json"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/models"
)

// Fake data only.

const (
	cashflowBillsHTTPCard       = "acc-cf-bills-card"
	cashflowBillsHTTPBillID     = "fake-bill-cf-http"
	cashflowBillsHTTPCardName   = "Fake Card"
	cashflowBillsHTTPCreditType = "CREDIT"
	cashflowBillsHTTPSubtype    = "CREDIT_CARD"
	cashflowBillsHTTPDue        = "2027-01-10"
	cashflowBillsHTTPClosedAt   = -30
	cashflowBillsHTTPEmpty      = `[]`
	cashflowBillsHTTPClosed     = "closed"
	cashflowBillsHTTPAccSQL     = `INSERT INTO accounts(id, item_id, type, subtype, name, synced_at) VALUES(?, ?, ?, ?, ?, '2026-12-01T00:00:00Z')`
	cashflowBillsHTTPBillSQL    = `INSERT INTO credit_card_bills(id, account_id, due_date, closing_date, total_amount, synced_at) VALUES(?, ?, ?, ?, NULL, '2026-12-01T00:00:00Z')`
)

func TestCashflowSummaryBillsIsEmptyArrayWhenNone(t *testing.T) {
	database := newTestDB(t)
	seedCashflowFixture(t, database)

	rec := getCashflowSummary(t, newTransactionsHandler(database, cashflowHTTPItem), true)
	cashflowSummaryOK(t, rec)
	var top map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &top); err != nil {
		t.Fatalf("decode top level: %v", err)
	}
	if got := string(top["bills"]); got != cashflowBillsHTTPEmpty {
		t.Errorf("bills = %s, want %s", got, cashflowBillsHTTPEmpty)
	}
}

func TestCashflowSummaryBillsListsInScopeBill(t *testing.T) {
	database := newTestDB(t)
	seedCashflowFixture(t, database)
	closing := time.Now().In(cashflowHTTPBRT).AddDate(0, 0, cashflowBillsHTTPClosedAt).Format(cashflowHTTPDateLayout)
	if _, err := database.Exec(cashflowBillsHTTPAccSQL, cashflowBillsHTTPCard, cashflowHTTPItem,
		cashflowBillsHTTPCreditType, cashflowBillsHTTPSubtype, cashflowBillsHTTPCardName); err != nil {
		t.Fatalf("seed card account: %v", err)
	}
	if _, err := database.Exec(cashflowBillsHTTPBillSQL, cashflowBillsHTTPBillID, cashflowBillsHTTPCard, cashflowBillsHTTPDue, closing); err != nil {
		t.Fatalf("seed bill: %v", err)
	}

	rec := getCashflowSummary(t, newTransactionsHandler(database, cashflowHTTPItem), true)
	summary := cashflowSummaryOK(t, rec)
	if len(summary.Bills) != 1 {
		t.Fatalf("len(bills) = %d, want 1", len(summary.Bills))
	}
	want := models.CashflowBill{
		BillID: cashflowBillsHTTPBillID, AccountID: cashflowBillsHTTPCard, Card: cashflowBillsHTTPCardName,
		DueDate: cashflowBillsHTTPDue, ClosingDate: closing, Status: cashflowBillsHTTPClosed,
	}
	got := summary.Bills[0]
	if got.BillID != want.BillID || got.AccountID != want.AccountID || got.Card != want.Card ||
		got.DueDate != want.DueDate || got.ClosingDate != want.ClosingDate || got.Status != want.Status {
		t.Errorf("bill = %+v, want fields of %+v", got, want)
	}
	if got.TotalCents != nil || got.Matches != nil || got.DiffCents != nil {
		t.Errorf("NULL total bill has non-null amounts: %+v", got)
	}
}
