package httpapi

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. The needle is fake match text; it may appear in the authenticated response body and nowhere else.

const cashflowRulePreviewPath = "/cashflow/rules/preview"

func postCashflowRulePreview(t *testing.T, h http.Handler, body string, authed bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, cashflowRulePreviewPath, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if authed {
		addAuthCookie(t, req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// cashflowRulePreviewState is the contents of every table a save can touch, row by row, so a changed value
// anywhere shows up in the comparison.
func cashflowRulePreviewState(t *testing.T, database *sql.DB) string {
	t.Helper()
	var b strings.Builder
	for _, table := range []string{"cashflow_rules", "transaction_overrides", "cashflow_owner_categories", "cashflow_meta"} {
		rows, err := database.Query("SELECT * FROM " + table + " ORDER BY 1, 2")
		if err != nil {
			t.Fatalf("dump %s: %v", table, err)
		}
		cols, err := rows.Columns()
		if err != nil {
			t.Fatalf("columns %s: %v", table, err)
		}
		for rows.Next() {
			vals := make([]sql.NullString, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				t.Fatalf("scan %s: %v", table, err)
			}
			b.WriteString(table)
			for _, v := range vals {
				fmt.Fprintf(&b, "|%q", v.String)
			}
			b.WriteString("\n")
		}
		if err := rows.Close(); err != nil {
			t.Fatalf("close %s: %v", table, err)
		}
	}
	return b.String()
}

func TestCashflowRulePreviewRequiresAuth401(t *testing.T) {
	_, h, seed := newCashflowRuleCreateFixture(t)
	body := cashflowRuleCreateJSON(t, map[string]any{
		"match": testfixture.Description("fake preview"), "account_type": "BANK", "result": map[string]any{"category": seed},
	})
	if rec := postCashflowRulePreview(t, h, body, false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestCashflowRulePreviewStatusAndFixedTexts(t *testing.T) {
	database, h, seed := newCashflowRuleCreateFixture(t)
	logs := captureLogs(t)
	match := testfixture.Description("fake preview")
	ok := cashflowRuleCreateJSON(t, map[string]any{
		"match": match, "account_type": "BANK", "result": map[string]any{"category": seed},
	})
	state := cashflowRulePreviewState(t, database)

	cases := []struct {
		name   string
		body   string
		status int
		detail string
	}{
		{"valid draft", ok, http.StatusOK, ""},
		{"unknown key", strings.Replace(ok, "{", `{"bogus":"x",`, 1), http.StatusBadRequest, "invalid rule"},
		{"unknown rule", strings.Replace(ok, "{", `{"rule_id":"fake-missing",`, 1), http.StatusNotFound, "rule not found"},
		{"edit with transaction", strings.Replace(ok, "{", `{"rule_id":"fake-missing","transaction_id":"fake-tx",`, 1), http.StatusBadRequest, "invalid rule"},
		{"short match", cashflowRuleCreateJSON(t, map[string]any{"match": "ab", "account_type": "BANK", "result": map[string]any{"category": seed}}), http.StatusBadRequest, "invalid rule"},
		{"unknown row", cashflowRuleCreateJSON(t, map[string]any{"match": match, "account_type": "BANK", "result": map[string]any{"category": seed}, "transaction_id": "fake-missing"}), http.StatusNotFound, "transaction not found"},
		{"month without row", cashflowRuleCreateJSON(t, map[string]any{"match": match, "account_type": "BANK", "result": map[string]any{"category": seed}, "month_offset": 1}), http.StatusBadRequest, "invalid rule"},
		{"taken category", cashflowRuleCreateJSON(t, map[string]any{"match": match, "account_type": "BANK", "result": map[string]any{}, "new_category": seed}), http.StatusConflict, "category already exists"},
		{"bad page", ok, http.StatusBadRequest, "invalid page"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := cashflowRulePreviewPath
			if tc.name == "bad page" {
				path += "?page=0"
			}
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			addAuthCookie(t, req)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.status, rec.Body.String())
			}
			if tc.detail != "" && !strings.Contains(rec.Body.String(), tc.detail) {
				t.Fatalf("body = %s, want detail %q", rec.Body.String(), tc.detail)
			}
		})
	}
	if got := cashflowRulePreviewState(t, database); got != state {
		t.Fatalf("preview changed the database: %s -> %s", state, got)
	}
	if strings.Contains(logs.String(), match) || strings.Contains(logs.String(), seed) {
		t.Fatalf("logs carry match text or a category name: %s", logs.String())
	}
}
