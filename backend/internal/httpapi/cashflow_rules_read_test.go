package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

// TestCashflowSummaryRulesReadError500 breaks the stored rules read. The response is the fixed 500 detail, with no SQL text.
func TestCashflowSummaryRulesReadError500(t *testing.T) {
	database := newTestDB(t)
	if _, err := database.Exec(`DROP TABLE cashflow_rules`); err != nil {
		t.Fatalf("drop cashflow_rules: %v", err)
	}
	rec := getCashflowSummary(t, newTransactionsHandler(database, cashflowHTTPItem), true)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500: %s", rec.Code, rec.Body.String())
	}
	body := mustDecodeJSON[map[string]string](t, rec.Body)
	const want = "could not load cash flow summary"
	if body["detail"] != want {
		t.Fatalf("detail = %q, want %q", body["detail"], want)
	}
	raw := strings.ToLower(rec.Body.String())
	for _, leak := range []string{"sql", "no such", "table", "sqlite"} {
		if strings.Contains(raw, leak) {
			t.Errorf("500 body leaks %q: %s", leak, rec.Body.String())
		}
	}
}
