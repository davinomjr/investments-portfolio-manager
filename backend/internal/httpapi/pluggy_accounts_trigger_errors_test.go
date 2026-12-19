package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

// A database failure while starting the accounts job answers 500 with the
// fixed text. The response must not carry SQLite text (table or driver
// messages). Fake data only; the trigger's Pluggy server is the local one
// from newAccountsTrigger.
func TestImportPluggyAccountsDatabaseError500(t *testing.T) {
	a := newAccountsTrigger(t, true)
	if _, err := a.db.Exec(`DROP TABLE import_jobs`); err != nil {
		t.Fatalf("drop import_jobs: %v", err)
	}
	rec := a.do(a.request())
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500: %s", rec.Code, rec.Body.String())
	}
	body := mustDecodeJSON[map[string]string](t, rec.Body)
	const want = "could not start Pluggy accounts sync"
	if body["detail"] != want {
		t.Fatalf("detail = %q, want %q", body["detail"], want)
	}
	raw := strings.ToLower(rec.Body.String())
	for _, leak := range []string{"sql", "no such", "import_jobs", "table"} {
		if strings.Contains(raw, leak) {
			t.Fatalf("response leaks %q: %s", leak, rec.Body.String())
		}
	}
}
