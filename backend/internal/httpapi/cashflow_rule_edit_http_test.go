package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/models"
)

// PUT and DELETE /cashflow/rules/{id}. Fake data only; the needle is fake match text and must never appear in
// a log line or an error body.

const (
	cashflowRuleEditHTTPOrigin = "http://localhost:3000"
	cashflowRuleEditHTTPDetail = "detail"
)

func cashflowRuleEditHTTPDo(t *testing.T, h http.Handler, method, path, body string, authed bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if authed {
		addAuthCookie(t, req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func cashflowRuleEditHTTPDetailOf(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	body := mustDecodeJSON[map[string]string](t, rec.Body)
	detail, ok := body[cashflowRuleEditHTTPDetail]
	if !ok || len(body) != 1 {
		t.Fatalf("error body = %s, want only a detail key", rec.Body.String())
	}
	return detail
}

func TestCashflowRuleEditRequiresAuth401(t *testing.T) {
	_, h, seed := newCashflowRuleCreateFixture(t)
	body := cashflowRuleCreateJSON(t, map[string]any{
		"match": cashflowRuleCreateNeedle, "account_type": "BANK", "result": map[string]any{"category": seed}, "revision": 1,
	})
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		rec := cashflowRuleEditHTTPDo(t, h, method, cashflowRuleCreatePath+"/r-0a0a01", body, false)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s without a token: status %d, want 401", method, rec.Code)
		}
	}
}

func TestCashflowRuleEditAndDeleteHTTP(t *testing.T) {
	database, h, seed := newCashflowRuleCreateFixture(t)
	logs := captureLogs(t)

	created := cashflowRuleEditHTTPDo(t, h, http.MethodPost, cashflowRuleCreatePath, cashflowRuleCreateJSON(t, map[string]any{
		"match": cashflowRuleCreateNeedle, "account_type": "BANK", "result": map[string]any{"category": seed},
	}), true)
	if created.Code != http.StatusCreated {
		t.Fatalf("create status %d: %s", created.Code, created.Body.String())
	}
	rule := mustDecodeJSON[models.CashflowRuleCreated](t, created.Body).Rule
	path := cashflowRuleCreatePath + "/" + rule.ID

	edit := func(revision int, category string) string {
		return cashflowRuleCreateJSON(t, map[string]any{
			"match": cashflowRuleCreateNeedle, "account_type": "BANK", "result": map[string]any{"category": category},
			"revision": revision,
		})
	}

	// A stale revision answers 409 and writes nothing.
	stale := cashflowRuleEditHTTPDo(t, h, http.MethodPut, path, edit(7, seed), true)
	if stale.Code != http.StatusConflict || cashflowRuleEditHTTPDetailOf(t, stale) != "rule changed" {
		t.Fatalf("stale edit: status %d body %s", stale.Code, stale.Body.String())
	}
	if n := cashflowRuleCreateCount(t, database, cashflowRuleCreateCountSQL); n != 1 {
		t.Fatalf("rules = %d after stale edit, want 1", n)
	}

	ok := cashflowRuleEditHTTPDo(t, h, http.MethodPut, path, edit(1, seed), true)
	if ok.Code != http.StatusOK {
		t.Fatalf("edit status %d: %s", ok.Code, ok.Body.String())
	}
	if got := mustDecodeJSON[models.CashflowRuleCreated](t, ok.Body).Rule.Revision; got != 2 {
		t.Fatalf("revision after edit = %d, want 2", got)
	}

	// The old revision is now stale, and an unknown id is not found.
	if again := cashflowRuleEditHTTPDo(t, h, http.MethodPut, path, edit(1, seed), true); again.Code != http.StatusConflict {
		t.Fatalf("second edit at old revision: status %d, want 409", again.Code)
	}
	missing := cashflowRuleEditHTTPDo(t, h, http.MethodPut, cashflowRuleCreatePath+"/r-0a0aff", edit(1, seed), true)
	if missing.Code != http.StatusNotFound || cashflowRuleEditHTTPDetailOf(t, missing) != "rule not found" {
		t.Fatalf("unknown id: status %d body %s", missing.Code, missing.Body.String())
	}

	// Refusals name a fixed detail and never echo the value.
	refused := cashflowRuleEditHTTPDo(t, h, http.MethodPut, path, cashflowRuleCreateJSON(t, map[string]any{
		"match": cashflowRuleCreateNeedle, "account_type": "BANK", "result": map[string]any{"category": "FAKE NOT A CATEGORY"},
		"revision": 2,
	}), true)
	if refused.Code != http.StatusBadRequest || cashflowRuleEditHTTPDetailOf(t, refused) != "invalid rule" {
		t.Fatalf("unknown category: status %d body %s", refused.Code, refused.Body.String())
	}
	unknownKey := cashflowRuleEditHTTPDo(t, h, http.MethodPut, path, cashflowRuleCreateJSON(t, map[string]any{
		"match": cashflowRuleCreateNeedle, "account_type": "BANK", "result": map[string]any{"category": seed},
		"revision": 2, "month_offset": 1,
	}), true)
	if unknownKey.Code != http.StatusBadRequest {
		t.Fatalf("unknown key: status %d, want 400", unknownKey.Code)
	}

	// Delete: a stale revision answers 409, a missing body 400, the current revision 204.
	deleteBody := func(revision int) string {
		return cashflowRuleCreateJSON(t, map[string]any{"revision": revision})
	}
	if rec := cashflowRuleEditHTTPDo(t, h, http.MethodDelete, path, deleteBody(1), true); rec.Code != http.StatusConflict {
		t.Fatalf("stale delete: status %d, want 409", rec.Code)
	}
	if rec := cashflowRuleEditHTTPDo(t, h, http.MethodDelete, path, "", true); rec.Code != http.StatusBadRequest {
		t.Fatalf("delete without body: status %d, want 400", rec.Code)
	}
	if rec := cashflowRuleEditHTTPDo(t, h, http.MethodDelete, cashflowRuleCreatePath+"/r-0a0aff", deleteBody(2), true); rec.Code != http.StatusNotFound {
		t.Fatalf("delete unknown: status %d, want 404", rec.Code)
	}
	if rec := cashflowRuleEditHTTPDo(t, h, http.MethodDelete, path, deleteBody(2), true); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: status %d, want 204", rec.Code)
	}
	if n := cashflowRuleCreateCount(t, database, cashflowRuleCreateCountSQL); n != 0 {
		t.Fatalf("rules = %d after delete, want 0", n)
	}

	for _, rec := range []*httptest.ResponseRecorder{stale, missing, refused, unknownKey} {
		if strings.Contains(rec.Body.String(), cashflowRuleCreateNeedle) {
			t.Fatalf("error body carries match text: %s", rec.Body.String())
		}
	}
	if strings.Contains(logs.String(), cashflowRuleCreateNeedle) {
		t.Fatalf("logs carry match text: %s", logs.String())
	}
}

func TestCashflowRuleCORSPreflightAllowsPutAndDelete(t *testing.T) {
	h := withCORS(http.NotFoundHandler(), []string{cashflowRuleEditHTTPOrigin})
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		req := httptest.NewRequest(http.MethodOptions, cashflowRuleCreatePath+"/r-0a0a01", nil)
		req.Header.Set("Origin", cashflowRuleEditHTTPOrigin)
		req.Header.Set("Access-Control-Request-Method", method)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("preflight for %s: status %d, want 204", method, rec.Code)
		}
		allowed := rec.Header().Get("Access-Control-Allow-Methods")
		if !strings.Contains(allowed, method) {
			t.Fatalf("Access-Control-Allow-Methods = %q, want %s", allowed, method)
		}
	}
}
