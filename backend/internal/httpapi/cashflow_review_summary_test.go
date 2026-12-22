package httpapi

import (
	"encoding/json"
	"testing"
)

// Fake data only.

const (
	cashflowReviewHTTPKey     = "review"
	cashflowReviewHTTPTotal   = "total"
	cashflowReviewHTTPByRsn   = "by_reason"
	cashflowReviewHTTPReasons = 4
)

// The exact keys the client reads from by_reason.
var cashflowReviewHTTPReasonNames = []string{"bank_transfers", "uncategorized", "exchange", "own_account_elsewhere"}

func TestCashflowSummaryReviewIsPresentWithKnownReasonKeys(t *testing.T) {
	database := newTestDB(t)
	seedCashflowFixture(t, database)

	rec := getCashflowSummary(t, newTransactionsHandler(database, cashflowHTTPItem), true)
	cashflowSummaryOK(t, rec)
	var top map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &top); err != nil {
		t.Fatalf("decode top level: %v", err)
	}
	raw, ok := top[cashflowReviewHTTPKey]
	if !ok {
		t.Fatalf("summary has no %q key", cashflowReviewHTTPKey)
	}
	var review map[string]json.RawMessage
	if err := json.Unmarshal(raw, &review); err != nil {
		t.Fatalf("decode review: %v", err)
	}
	if _, ok := review[cashflowReviewHTTPTotal]; !ok {
		t.Errorf("review has no %q key", cashflowReviewHTTPTotal)
	}
	var byReason map[string]int
	if err := json.Unmarshal(review[cashflowReviewHTTPByRsn], &byReason); err != nil {
		t.Fatalf("decode by_reason: %v", err)
	}
	if len(byReason) != cashflowReviewHTTPReasons {
		t.Errorf("len(by_reason) = %d, want %d: %v", len(byReason), cashflowReviewHTTPReasons, byReason)
	}
	for _, name := range cashflowReviewHTTPReasonNames {
		if _, ok := byReason[name]; !ok {
			t.Errorf("by_reason missing key %q: %v", name, byReason)
		}
	}
}
