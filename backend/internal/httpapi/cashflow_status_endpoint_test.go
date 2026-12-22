package httpapi

import (
	"encoding/json"
	"testing"
)

// GET /cashflow/summary carries a status object. Fake data only.

func TestCashflowSummaryStatusObjectKeys(t *testing.T) {
	database := newTestDB(t)
	seedCashflowFixture(t, database)

	rec := getCashflowSummary(t, newTransactionsHandler(database, cashflowHTTPItem), true)
	cashflowSummaryOK(t, rec)

	var top map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &top); err != nil {
		t.Fatalf("decode top level: %v", err)
	}
	var status map[string]json.RawMessage
	if err := json.Unmarshal(top["status"], &status); err != nil {
		t.Fatalf("status is not an object: %v", err)
	}
	for _, k := range []string{"syncing", "stale", "failed", "last_completed_at", "last_terminal", "data_stops_at", "unhealthy_items"} {
		if _, ok := status[k]; !ok {
			t.Errorf("status lacks key %q", k)
		}
	}
}
