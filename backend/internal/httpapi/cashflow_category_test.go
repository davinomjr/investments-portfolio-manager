package httpapi

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/db"
)

// Fake data only. The needle is a fake category name that must never reach a log or an error body.

const (
	cashflowCategoryHTTPPath     = "/cashflow/categories"
	cashflowCategoryHTTPNeedle   = "FAKE HTTP CATEGORY NEEDLE"
	cashflowCategoryHTTPStamp    = "2026-12-03T00:00:00Z"
	cashflowCategoryHTTPOverride = `INSERT INTO transaction_overrides(transaction_id, category, updated_at) VALUES(?, ?, ?)`
	cashflowCategoryHTTPSeedSQL  = `SELECT name FROM cashflow_categories WHERE kind = 'spending' ORDER BY name LIMIT 1`
	cashflowCategoryHTTPDetail   = "detail"
)

func deleteCashflowCategoryHTTP(t *testing.T, h http.Handler, authed bool, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodDelete, cashflowCategoryHTTPPath, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if authed {
		addAuthCookie(t, req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func cashflowCategoryHTTPDetailOf(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("error body is not JSON: %v", err)
	}
	return body[cashflowCategoryHTTPDetail]
}

// cashflowCategoryHTTPOwn stores an owner category through the database, as a create would.
func cashflowCategoryHTTPOwn(t *testing.T, database *sql.DB, name string) {
	t.Helper()
	if err := db.InsertCashflowOwnerCategory(database, name, cashflowCategoryHTTPStamp); err != nil {
		t.Fatalf("insert owner category: %v", err)
	}
}

func TestCashflowCategoryDeleteHTTP(t *testing.T) {
	cases := []struct {
		name   string
		setup  func(t *testing.T, database *sql.DB)
		body   func(database *sql.DB) string
		status int
		detail string
	}{
		{"unused owner category", func(t *testing.T, database *sql.DB) {
			cashflowCategoryHTTPOwn(t, database, cashflowCategoryHTTPNeedle)
		}, func(*sql.DB) string { return fmt.Sprintf(`{"name":%q}`, cashflowCategoryHTTPNeedle) }, http.StatusNoContent, ""},
		{"in use by an override", func(t *testing.T, database *sql.DB) {
			cashflowCategoryHTTPOwn(t, database, cashflowCategoryHTTPNeedle)
			if _, err := database.Exec(cashflowCategoryHTTPOverride, cashflowOverrideHTTPSpendID, cashflowCategoryHTTPNeedle, cashflowCategoryHTTPStamp); err != nil {
				t.Fatalf("store override: %v", err)
			}
		}, func(*sql.DB) string { return fmt.Sprintf(`{"name":%q}`, cashflowCategoryHTTPNeedle) }, http.StatusConflict, "category is in use"},
		{"seed category", nil, func(database *sql.DB) string {
			var seed string
			if err := database.QueryRow(cashflowCategoryHTTPSeedSQL).Scan(&seed); err != nil {
				t.Fatalf("seed name: %v", err)
			}
			return fmt.Sprintf(`{"name":%q}`, seed)
		}, http.StatusNotFound, "category not found"},
		{"unknown name", nil, func(*sql.DB) string { return fmt.Sprintf(`{"name":%q}`, cashflowCategoryHTTPNeedle) }, http.StatusNotFound, "category not found"},
		{"blank name", nil, func(*sql.DB) string { return `{"name":"   "}` }, http.StatusBadRequest, "invalid category name"},
		{"wrong type", nil, func(*sql.DB) string { return `{"name":1}` }, http.StatusBadRequest, "invalid category name"},
		{"unknown key", nil, func(*sql.DB) string { return `{"name":"x","extra":1}` }, http.StatusBadRequest, "invalid category name"},
		{"missing body", nil, func(*sql.DB) string { return `` }, http.StatusBadRequest, "invalid category name"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			database, h := newCashflowOverrideFixture(t)
			if tc.setup != nil {
				tc.setup(t, database)
			}
			logs := captureLogs(t)
			rec := deleteCashflowCategoryHTTP(t, h, true, tc.body(database))
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.status, rec.Body.String())
			}
			if tc.detail != "" {
				if got := cashflowCategoryHTTPDetailOf(t, rec); got != tc.detail {
					t.Fatalf("detail = %q, want %q", got, tc.detail)
				}
			}
			if strings.Contains(rec.Body.String(), cashflowCategoryHTTPNeedle) || strings.Contains(logs.String(), cashflowCategoryHTTPNeedle) {
				t.Fatalf("category name reached a response or a log")
			}
		})
	}
}

func TestCashflowCategoryDeleteInUseByRuleIsRefusedAndKept(t *testing.T) {
	database, h := newCashflowOverrideFixture(t)
	cashflowCategoryHTTPOwn(t, database, cashflowCategoryHTTPNeedle)
	if _, err := database.Exec(cashflowCategoryRuleHTTPSQL, "r-0c0c10", 1, "FAKE HTTP RULE MATCH", "BANK", "", "spending", cashflowCategoryHTTPNeedle); err != nil {
		t.Fatalf("store rule: %v", err)
	}
	rec := deleteCashflowCategoryHTTP(t, h, true, fmt.Sprintf(`{"name":%q}`, cashflowCategoryHTTPNeedle))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", rec.Code)
	}
	var n int
	if err := database.QueryRow(`SELECT COUNT(*) FROM cashflow_owner_categories WHERE name = ?`, cashflowCategoryHTTPNeedle).Scan(&n); err != nil || n != 1 {
		t.Fatalf("owner rows = %d (err %v), want 1", n, err)
	}
}

const cashflowCategoryRuleHTTPSQL = `INSERT INTO cashflow_rules(id, position, "match", account_type, direction, class, category, move_type, revision, created_at)
	VALUES(?, ?, ?, ?, ?, ?, ?, '', 1, '2026-01-01T00:00:00Z')`

func TestCashflowCategoryAuthRequired(t *testing.T) {
	database, h := newCashflowOverrideFixture(t)
	cashflowCategoryHTTPOwn(t, database, cashflowCategoryHTTPNeedle)
	rec := deleteCashflowCategoryHTTP(t, h, false, fmt.Sprintf(`{"name":%q}`, cashflowCategoryHTTPNeedle))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("delete without a token: status = %d, want 401", rec.Code)
	}
	rec = patchCashflowOverrideHTTP(t, h, false, cashflowOverrideHTTPSpendID, fmt.Sprintf(`{"new_category":%q}`, cashflowCategoryHTTPNeedle))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("patch with new category without a token: status = %d, want 401", rec.Code)
	}
	var n int
	if err := database.QueryRow(`SELECT COUNT(*) FROM cashflow_owner_categories WHERE name = ?`, cashflowCategoryHTTPNeedle).Scan(&n); err != nil || n != 1 {
		t.Fatalf("owner rows = %d (err %v), want 1 with no write", n, err)
	}
}

func TestCashflowOverrideNewCategoryHTTP(t *testing.T) {
	cases := []struct {
		name   string
		body   func(database *sql.DB) string
		status int
		detail string
	}{
		{"creates the category", func(*sql.DB) string {
			return fmt.Sprintf(`{"new_category":%q}`, cashflowCategoryHTTPNeedle)
		}, http.StatusOK, ""},
		{"taken seed name", func(database *sql.DB) string {
			var seed string
			if err := database.QueryRow(cashflowCategoryHTTPSeedSQL).Scan(&seed); err != nil {
				t.Fatalf("seed name: %v", err)
			}
			return fmt.Sprintf(`{"new_category":%q}`, strings.ToUpper(seed))
		}, http.StatusConflict, "category already exists"},
		{"invalid name", func(*sql.DB) string { return `{"new_category":"Uncategorized"}` }, http.StatusBadRequest, "invalid category name"},
		{"kind that does not fit", func(*sql.DB) string {
			return fmt.Sprintf(`{"new_category":%q,"kind":"income"}`, cashflowCategoryHTTPNeedle)
		}, http.StatusBadRequest, "category does not fit the kind"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			database, h := newCashflowOverrideFixture(t)
			logs := captureLogs(t)
			rec := patchCashflowOverrideHTTP(t, h, true, cashflowOverrideHTTPSpendID, tc.body(database))
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.status, rec.Body.String())
			}
			if tc.detail != "" {
				if got := cashflowCategoryHTTPDetailOf(t, rec); got != tc.detail {
					t.Fatalf("detail = %q, want %q", got, tc.detail)
				}
			}
			if tc.status != http.StatusOK {
				if row := cashflowOverrideHTTPRow(t, database, cashflowOverrideHTTPSpendID); row != cashflowOverrideHTTPAbsent {
					t.Fatalf("refused patch stored an override: %s", row)
				}
				var n int
				if err := database.QueryRow(`SELECT COUNT(*) FROM cashflow_owner_categories WHERE name = ?`, cashflowCategoryHTTPNeedle).Scan(&n); err != nil || n != 0 {
					t.Fatalf("refused patch created a category: rows = %d (err %v)", n, err)
				}
			}
			// A saved row carries its category, so the body is checked only on refusals.
			if tc.status != http.StatusOK && strings.Contains(rec.Body.String(), cashflowCategoryHTTPNeedle) {
				t.Fatalf("category name reached a refusal body")
			}
			if strings.Contains(logs.String(), cashflowCategoryHTTPNeedle) {
				t.Fatalf("category name reached a log")
			}
		})
	}
}

func TestCashflowOverrideNewCategoryUsedThenDeleteRefused(t *testing.T) {
	_, h := newCashflowOverrideFixture(t)
	if rec := patchCashflowOverrideHTTP(t, h, true, cashflowOverrideHTTPSpendID, fmt.Sprintf(`{"new_category":%q}`, cashflowCategoryHTTPNeedle)); rec.Code != http.StatusOK {
		t.Fatalf("patch status = %d: %s", rec.Code, rec.Body.String())
	}
	rec := deleteCashflowCategoryHTTP(t, h, true, fmt.Sprintf(`{"name":%q}`, cashflowCategoryHTTPNeedle))
	if rec.Code != http.StatusConflict {
		t.Fatalf("delete status = %d, want 409", rec.Code)
	}
}
