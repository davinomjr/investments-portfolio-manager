package services

import (
	"context"
	"reflect"
	"testing"

	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Descriptions come from testfixture.Description.

const (
	cfBillsCardID      = "fake-acc-bills-card"
	cfBillsOtherCardID = "fake-acc-bills-other"
	cfBillsClosedID    = "fake-bill-closed"
	cfBillsOpenID      = "fake-bill-open"
	cfBillsNullID      = "fake-bill-null"
	cfBillsOtherID     = "fake-bill-other"
	cfBillsAccountSQL  = `INSERT INTO accounts(id, item_id, type, subtype, name, synced_at) VALUES(?, ?, ?, ?, ?, '2026-12-01T00:00:00Z')`
	cfBillsInsertSQL   = `INSERT INTO credit_card_bills(id, account_id, due_date, closing_date, total_amount, synced_at) VALUES(?, ?, ?, ?, ?, '2026-12-01T00:00:00Z')`
)

func cfBillsSeedAccount(t *testing.T, svc *Service, id, item, name string) {
	t.Helper()
	if _, err := svc.DB.ExecContext(context.Background(), cfBillsAccountSQL, id, item, accountTypeCredit, cashflowBillFixtureSubtype, name); err != nil {
		t.Fatalf("seed account %s: %v", id, err)
	}
}

func cfBillsSeedBill(t *testing.T, svc *Service, id, account, due, closing string, total any) {
	t.Helper()
	if _, err := svc.DB.ExecContext(context.Background(), cfBillsInsertSQL, id, account, due, closing, total); err != nil {
		t.Fatalf("seed bill %s: %v", id, err)
	}
}

func cfBillsCardPurchase(t *testing.T, svc *Service, id, bill string, amount float64) {
	t.Helper()
	cashflowLoadTx(t, svc, testfixture.Row{
		ID: id, AccountID: cfBillsCardID, Date: "2026-12-10",
		Description: testfixture.Description(id), Amount: amount, Type: txTypeDebit, Status: txStatusPosted,
		BillID: bill,
	}, "")
}

func cfBillsFixture(t *testing.T) *Service {
	t.Helper()
	svc := cfSumService(t)
	cfBillsSeedAccount(t, svc, cfBillsCardID, cashflowLoadItem, cashflowBillFixtureCardLabel)
	cfBillsSeedAccount(t, svc, cfBillsOtherCardID, cashflowLoadOtherItem, "Other Card")
	// total_amount is stored in reais, so 79.0 is 7900 centavos.
	cfBillsSeedBill(t, svc, cfBillsClosedID, cfBillsCardID, "2027-01-10", "2026-12-20", 79.0)
	cfBillsSeedBill(t, svc, cfBillsOpenID, cfBillsCardID, "2027-02-10", "2027-01-05", 12.0)
	cfBillsSeedBill(t, svc, cfBillsNullID, cfBillsCardID, "2027-01-10", "2026-12-20", nil)
	cfBillsSeedBill(t, svc, cfBillsOtherID, cfBillsOtherCardID, "2027-01-10", "2026-12-20", 1.0)
	cfBillsCardPurchase(t, svc, "fake-tx-bill-buy", cfBillsClosedID, 79)
	return svc
}

func TestCashflowSummaryBillsFields(t *testing.T) {
	s := cfSumMust(t, cfBillsFixture(t))

	byID := map[string]models.CashflowBill{}
	for _, b := range s.Bills {
		byID[b.BillID] = b
	}
	if len(s.Bills) != 3 {
		t.Fatalf("len(Bills) = %d, want 3 (out-of-scope bill excluded): %+v", len(s.Bills), s.Bills)
	}
	if _, ok := byID[cfBillsOtherID]; ok {
		t.Errorf("bill of an out-of-scope account was returned")
	}

	total79 := int64(7900)
	zero := int64(0)
	yes := true
	total12 := int64(1200)
	wantClosed := models.CashflowBill{
		BillID: cfBillsClosedID, AccountID: cfBillsCardID, Card: cashflowBillFixtureCardLabel,
		DueDate: "2027-01-10", ClosingDate: "2026-12-20", Status: cashflowBillClosed,
		TotalCents: &total79, Matches: &yes, DiffCents: &zero,
	}
	if got := byID[cfBillsClosedID]; !reflect.DeepEqual(got, wantClosed) {
		t.Errorf("closed bill = %+v\nwant %+v", got, wantClosed)
	}

	open := byID[cfBillsOpenID]
	if open.Status != cashflowBillOpen || open.Matches != nil || open.DiffCents != nil {
		t.Errorf("open bill = status %q matches %v diff %v, want open with null flags", open.Status, open.Matches, open.DiffCents)
	}
	if open.TotalCents == nil || *open.TotalCents != total12 {
		t.Errorf("open bill total = %v, want 1200", open.TotalCents)
	}

	null := byID[cfBillsNullID]
	if null.Status != cashflowBillClosed || null.TotalCents != nil || null.Matches != nil || null.DiffCents != nil {
		t.Errorf("null-total bill = %+v, want closed with all amounts null", null)
	}
}

func TestCashflowSummaryBillsEmptyIsArray(t *testing.T) {
	svc := cfSumService(t)
	s := cfSumMust(t, svc)
	if s.Bills == nil || len(s.Bills) != 0 {
		t.Errorf("Bills = %#v, want empty non-nil slice", s.Bills)
	}
}
