package services

import (
	"context"
	"testing"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Amounts are BRL cents; the foreign row stores the card's own-currency
// amount beside the BRL amount, and the search must use the BRL one.
const (
	cashflowSearchSvcForeignID      = "srch-foreign"
	cashflowSearchSvcForeignDesc    = "Foreign shop"
	cashflowSearchSvcForeignStored  = -20.0
	cashflowSearchSvcForeignBRL     = -110.0
	cashflowSearchSvcForeignDate    = "2026-12-04"
	cashflowSearchSvcQueryDesc      = "padaria"
	cashflowSearchSvcQueryAmount    = "4350"
	cashflowSearchSvcQueryUber      = "uber 50"
	cashflowSearchSvcQueryAccents   = "ACAÍ praca"
	cashflowSearchSvcQueryForeignBR = "110"
	cashflowSearchSvcQueryForeign20 = "20"
	cashflowSearchSvcPageSize       = 2
)

func cashflowSearchSvcRows() []cashflowOracleRow {
	return []cashflowOracleRow{
		{ID: "srch-credit", Account: "a", Date: "2026-10-05", Type: txTypeCredit, Cents: 435010, Desc: "Transfer in"},
		{ID: "srch-debit", Account: "a", Date: "2026-11-07", Type: txTypeDebit, Cents: -435099, Desc: "Pix out"},
		{ID: "srch-435", Account: "a", Date: "2026-11-08", Type: txTypeDebit, Cents: -43500, Desc: "Pix small"},
		{ID: "srch-43500", Account: "a", Date: "2026-12-02", Type: txTypeDebit, Cents: -4350000, Desc: "Pix big"},
		{ID: "srch-uber50", Account: "a", Date: "2026-10-12", Type: txTypeDebit, Cents: -5000, Desc: "Uber trip"},
		{ID: "srch-uber40", Account: "a", Date: "2026-11-12", Type: txTypeDebit, Cents: -4000, Desc: "Uber trip"},
		{ID: "srch-food50", Account: "a", Date: "2026-11-13", Type: txTypeDebit, Cents: -5000, Desc: "Padaria Sol"},
		{ID: "srch-pad1", Account: "a", Date: "2026-10-20", Type: txTypeDebit, Cents: -900, Desc: "Padaria Centro"},
		{ID: "srch-pad2", Account: "a", Date: "2026-12-05", Type: txTypeDebit, Cents: -1200, Desc: "PADARIA norte"},
		{ID: "srch-acai", Account: "a", Date: "2026-12-03", Type: txTypeDebit, Cents: -1500, Desc: "Açaí da Praça"},
		{ID: "srch-card", Account: "c", Date: "2026-10-30", Type: txTypeDebit, Cents: -3000, Desc: "Cinema"},
	}
}

func cashflowSearchSvcSeed(t *testing.T) *Service {
	t.Helper()
	svc := cashflowOracleSeed(t, cashflowSearchSvcRows())
	stored := cashflowSearchSvcForeignStored
	brl := cashflowSearchSvcForeignBRL
	err := testfixture.InsertTransaction(t, svc.DB, testfixture.Row{
		ID:                    cashflowSearchSvcForeignID,
		AccountID:             cashflowOracleAccounts["c"].ID,
		Date:                  cashflowSearchSvcForeignDate,
		Description:           testfixture.Description(cashflowSearchSvcForeignDesc),
		Amount:                stored,
		AmountAccountCurrency: &brl,
		Type:                  txTypeDebit,
		Status:                txStatusPosted,
	})
	if err != nil {
		t.Fatalf("seed foreign transaction: %v", err)
	}
	return svc
}

func cashflowSearchSvcRun(t *testing.T, svc *Service, q string, page, size int) ([]string, int) {
	t.Helper()
	res, err := svc.CashflowSearch(context.Background(), q, page, size)
	if err != nil {
		t.Fatalf("CashflowSearch(%q): %v", q, err)
	}
	if res.Items == nil {
		t.Fatalf("items must never be nil for %q", q)
	}
	return cashflowTxIDs(res.Items), res.Total
}

func TestCashflowSearchByDescriptionAcrossMonths(t *testing.T) {
	svc := cashflowSearchSvcSeed(t)
	ids, total := cashflowSearchSvcRun(t, svc, cashflowSearchSvcQueryDesc, 1, 0)
	cashflowTxEqual(t, "padaria", ids, []string{"srch-pad2", "srch-food50", "srch-pad1"})
	if total != 3 {
		t.Fatalf("total = %d, want 3", total)
	}
}

func TestCashflowSearchByAmountWholeReaisBothSigns(t *testing.T) {
	svc := cashflowSearchSvcSeed(t)
	ids, _ := cashflowSearchSvcRun(t, svc, cashflowSearchSvcQueryAmount, 1, 0)
	cashflowTxEqual(t, "4350", ids, []string{"srch-debit", "srch-credit"})
}

func TestCashflowSearchForeignUsesBRLAmount(t *testing.T) {
	svc := cashflowSearchSvcSeed(t)
	ids, _ := cashflowSearchSvcRun(t, svc, cashflowSearchSvcQueryForeignBR, 1, 0)
	cashflowTxEqual(t, "110", ids, []string{cashflowSearchSvcForeignID})
	ids, total := cashflowSearchSvcRun(t, svc, cashflowSearchSvcQueryForeign20, 1, 0)
	cashflowTxEqual(t, "20", ids, nil)
	if total != 0 {
		t.Fatalf("total for 20 = %d, want 0", total)
	}
}

func TestCashflowSearchRequiresEveryTerm(t *testing.T) {
	svc := cashflowSearchSvcSeed(t)
	ids, _ := cashflowSearchSvcRun(t, svc, cashflowSearchSvcQueryUber, 1, 0)
	cashflowTxEqual(t, "uber 50", ids, []string{"srch-uber50"})
}

func TestCashflowSearchIgnoresAccentsAndCase(t *testing.T) {
	svc := cashflowSearchSvcSeed(t)
	ids, _ := cashflowSearchSvcRun(t, svc, cashflowSearchSvcQueryAccents, 1, 0)
	cashflowTxEqual(t, "ACAÍ praca", ids, []string{"srch-acai"})
}

func TestCashflowSearchPagesWithTotal(t *testing.T) {
	svc := cashflowSearchSvcSeed(t)
	first, total := cashflowSearchSvcRun(t, svc, cashflowSearchSvcQueryDesc, 1, cashflowSearchSvcPageSize)
	cashflowTxEqual(t, "page 1", first, []string{"srch-pad2", "srch-food50"})
	if total != 3 {
		t.Fatalf("total = %d, want 3", total)
	}
	second, total := cashflowSearchSvcRun(t, svc, cashflowSearchSvcQueryDesc, 2, cashflowSearchSvcPageSize)
	cashflowTxEqual(t, "page 2", second, []string{"srch-pad1"})
	if total != 3 {
		t.Fatalf("total = %d, want 3", total)
	}
}

func TestCashflowSearchNormalizesPaging(t *testing.T) {
	svc := cashflowSearchSvcSeed(t)
	res, err := svc.CashflowSearch(context.Background(), cashflowSearchSvcQueryDesc, 0, 9999)
	if err != nil {
		t.Fatalf("CashflowSearch: %v", err)
	}
	if res.Page != cashflowTxDefaultPage || res.PageSize != cashflowTxMaxPageSize {
		t.Fatalf("paging: got page=%d size=%d", res.Page, res.PageSize)
	}
}

func TestCashflowSearchBlankQueryMatchesNothing(t *testing.T) {
	svc := cashflowSearchSvcSeed(t)
	ids, total := cashflowSearchSvcRun(t, svc, " ", 1, 0)
	cashflowTxEqual(t, "blank", ids, nil)
	if total != 0 {
		t.Fatalf("total = %d, want 0", total)
	}
}
