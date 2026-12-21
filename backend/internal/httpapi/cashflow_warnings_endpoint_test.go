package httpapi

import (
	"encoding/json"
	"testing"
)

// GET /cashflow/summary carries warnings and invested_unreliable. Fake data only.

func TestCashflowSummaryWarningsAndInvestedUnreliableJSON(t *testing.T) {
	database := newTestDB(t)
	seedCashflowFixture(t, database)

	rec := getCashflowSummary(t, newTransactionsHandler(database, cashflowHTTPItem), true)
	cashflowSummaryOK(t, rec)

	var top map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &top); err != nil {
		t.Fatalf("decode top level: %v", err)
	}
	var warnings []json.RawMessage
	if err := json.Unmarshal(top["warnings"], &warnings); err != nil {
		t.Fatalf("warnings is not an array: %v", err)
	}
	if warnings == nil {
		t.Error("warnings decoded as null, want an array")
	}
	var unreliable bool
	if err := json.Unmarshal(top["invested_unreliable"], &unreliable); err != nil {
		t.Fatalf("invested_unreliable top level: %v", err)
	}

	var outputs map[string]json.RawMessage
	if err := json.Unmarshal(top["outputs"], &outputs); err != nil {
		t.Fatalf("outputs is not an object: %v", err)
	}
	var outUnreliable bool
	if err := json.Unmarshal(outputs["invested_unreliable"], &outUnreliable); err != nil {
		t.Fatalf("invested_unreliable in outputs: %v", err)
	}
	if outUnreliable != unreliable {
		t.Errorf("outputs.invested_unreliable = %v, top level = %v", outUnreliable, unreliable)
	}
}
