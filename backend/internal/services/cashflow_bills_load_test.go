package services

import (
	"testing"

	"investments-portfolio-manager/backend/internal/testfixture"
)

const cashflowBillsLoadBillID = "fake-bill-1"

func TestLoadCashflowReturnsBillID(t *testing.T) {
	svc := cashflowLoadService(t, []string{cashflowLoadItem}, nil)
	cashflowLoadAccount(t, svc, cashflowLoadCardID, cashflowLoadItem, "CREDIT", "CREDIT_CARD", nil, nil)
	cashflowLoadTx(t, svc, testfixture.Row{
		ID: "fake-tx-in-bill", AccountID: cashflowLoadCardID, Date: "2026-12-10",
		Description: testfixture.Description("in bill"), Amount: 10, Type: "DEBIT", Status: "POSTED",
		BillID: cashflowBillsLoadBillID,
	}, "")
	cashflowLoadTx(t, svc, testfixture.Row{
		ID: "fake-tx-no-bill", AccountID: cashflowLoadCardID, Date: "2026-12-11",
		Description: testfixture.Description("no bill"), Amount: 20, Type: "DEBIT", Status: "POSTED",
	}, "")

	data := cashflowLoadMust(t, svc)
	byID := map[string]cashflowInput{}
	for _, in := range data.Inputs {
		byID[in.Row.ID] = in
	}
	if got := byID["fake-tx-in-bill"].Row.BillID; got != cashflowBillsLoadBillID {
		t.Errorf("BillID = %q, want %q", got, cashflowBillsLoadBillID)
	}
	if got := byID["fake-tx-no-bill"].Row.BillID; got != "" {
		t.Errorf("BillID = %q, want empty", got)
	}
}
