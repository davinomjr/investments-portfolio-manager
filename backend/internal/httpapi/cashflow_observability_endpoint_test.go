package httpapi

import (
	"encoding/json"
	"testing"
)

// GET /cashflow/summary carries observability counts and a per-account list. Fake data only.

func TestCashflowSummaryObservabilityJSON(t *testing.T) {
	database := newTestDB(t)
	seedCashflowFixture(t, database)

	rec := getCashflowSummary(t, newTransactionsHandler(database, cashflowHTTPItem), true)
	cashflowSummaryOK(t, rec)

	var top map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &top); err != nil {
		t.Fatalf("decode top level: %v", err)
	}
	var obs map[string]json.RawMessage
	if err := json.Unmarshal(top["observability"], &obs); err != nil {
		t.Fatalf("observability is not an object: %v", err)
	}
	for _, k := range []string{"uncategorized_rows", "orphan_overrides", "override_categories_not_in_seed", "accounts"} {
		if _, ok := obs[k]; !ok {
			t.Errorf("observability lacks key %q", k)
		}
	}
	var accounts []json.RawMessage
	if err := json.Unmarshal(obs["accounts"], &accounts); err != nil {
		t.Fatalf("accounts is not an array: %v", err)
	}
	if accounts == nil {
		t.Error("accounts decoded as null, want an array")
	}
	var warnings []json.RawMessage
	if err := json.Unmarshal(top["warnings"], &warnings); err != nil {
		t.Fatalf("warnings is not an array: %v", err)
	}
}
