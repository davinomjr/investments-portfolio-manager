package services

import "testing"

// A card of the active provider item has bills whose totals are not reais, so none of them appears.
func TestCashflowSummaryActiveItemCardBillsHidden(t *testing.T) {
	svc := cfBillsFixture(t)
	cashflowMarkReady(t, svc, cashflowLoadItem)
	s := cfSumMust(t, svc)
	for _, b := range s.Bills {
		if b.AccountID == cfBillsCardID {
			t.Errorf("bill %s of the active item's card is in the summary", b.BillID)
		}
	}
}
