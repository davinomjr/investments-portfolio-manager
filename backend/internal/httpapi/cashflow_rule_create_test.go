package httpapi

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/models"
)

// POST /cashflow/rules. Fake data only. The needles below are fake match text and a fake category name; they
// must never appear in a log line or an error body.

const (
	cashflowRuleCreatePath      = "/cashflow/rules"
	cashflowRuleCreateRowID     = "fake-rc-spend"
	cashflowRuleCreateNeedle    = "FAKE NEEDLE MATCH"
	cashflowRuleCreateCatNeedle = "FAKE NEEDLE CATEGORY"
	cashflowRuleCreateCountSQL  = `SELECT COUNT(*) FROM cashflow_rules`
	cashflowRuleCreateOwnSQL    = `SELECT COUNT(*) FROM cashflow_owner_categories`
	cashflowRuleCreateSeedSQL   = `SELECT name FROM cashflow_categories WHERE kind = 'spending' ORDER BY name LIMIT 1`
	cashflowRuleCreateDetail    = "detail"
)

func newCashflowRuleCreateFixture(t *testing.T) (*sql.DB, http.Handler, string) {
	t.Helper()
	database := newTestDB(t)
	seedAccount(t, database, accountSeed{ID: cashflowHTTPBank, ItemID: cashflowHTTPItem, Type: cashflowHTTPBankType, Subtype: cashflowHTTPBankSubtype, HistoryCompleteAt: cashflowHTTPHistoryDone})
	if _, err := database.Exec(cashflowHTTPSetHistorySQL, cashflowHTTPHistoryDone, cashflowHTTPBank); err != nil {
		t.Fatalf("set history_first_complete_at: %v", err)
	}
	day := time.Date(2026, time.November, 5, 0, 0, 0, 0, cashflowHTTPBRT)
	seedCashflowRulesRow(t, database, cashflowRuleCreateRowID, "fake create spend", day, -40)
	var seed string
	if err := database.QueryRow(cashflowRuleCreateSeedSQL).Scan(&seed); err != nil {
		t.Fatalf("seed spending category: %v", err)
	}
	return database, newTransactionsHandler(database, cashflowHTTPItem), seed
}

func postCashflowRule(t *testing.T, h http.Handler, body string, authed bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, cashflowRuleCreatePath, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if authed {
		addAuthCookie(t, req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func cashflowRuleCreateCount(t *testing.T, database *sql.DB, q string) int {
	t.Helper()
	var n int
	if err := database.QueryRow(q).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	return n
}

func cashflowRuleCreateJSON(t *testing.T, fields map[string]any) string {
	t.Helper()
	b, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

// captureLogs collects the standard logger's output for the rest of the test.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prevOut, prevFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prevOut); log.SetFlags(prevFlags) })
	return &buf
}

func TestCashflowRuleCreateRequiresAuth401(t *testing.T) {
	database, h, seed := newCashflowRuleCreateFixture(t)
	body := cashflowRuleCreateJSON(t, map[string]any{"match": cashflowRuleCreateNeedle, "account_type": "BANK", "result": map[string]any{"category": seed}})
	rec := postCashflowRule(t, h, body, false)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if n := cashflowRuleCreateCount(t, database, cashflowRuleCreateCountSQL); n != 0 {
		t.Fatalf("a rule was written without a token: %d", n)
	}
}

func TestCashflowRuleCreateStatusAndFixedTexts(t *testing.T) {
	logs := captureLogs(t)
	database, h, seed := newCashflowRuleCreateFixture(t)
	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantDetail string
		wantWrite  bool
	}{
		{"unknown key", `{"match":"fake shop","account_type":"BANK","result":{"category":"` + seed + `"},"extra":1}`, 400, "invalid rule", false},
		{"duplicate key", `{"match":"fake shop","match":"fake shop two","account_type":"BANK","result":{"category":"` + seed + `"}}`, 400, "invalid rule", false},
		{"unknown result key", `{"match":"fake shop","account_type":"BANK","result":{"category":"` + seed + `","x":1}}`, 400, "invalid rule", false},
		{"trailing data", `{"match":"fake shop","account_type":"BANK","result":{"category":"` + seed + `"}}{}`, 400, "invalid rule", false},
		{"not json", `not json`, 400, "invalid rule", false},
		{"not decided by the row", cashflowRuleCreateJSON(t, map[string]any{"match": cashflowRuleCreateNeedle, "account_type": "BANK", "result": map[string]any{"category": seed}, "transaction_id": cashflowRuleCreateRowID}), 400, "rule does not apply to this transaction", false},
		{"unknown transaction", cashflowRuleCreateJSON(t, map[string]any{"match": "fake create spend", "account_type": "BANK", "result": map[string]any{"category": seed}, "transaction_id": "fake-rc-missing"}), 404, "transaction not found", false},
		{"invalid category name", cashflowRuleCreateJSON(t, map[string]any{"match": "fake create spend", "account_type": "BANK", "result": map[string]any{}, "new_category": cashflowRuleCreateCatNeedle + " uncategorized"}), 400, "invalid category name", false},
		{"uncategorized name", cashflowRuleCreateJSON(t, map[string]any{"match": "fake create spend", "account_type": "BANK", "result": map[string]any{}, "new_category": "Uncategorized"}), 400, "invalid category name", false},
		{"taken category", cashflowRuleCreateJSON(t, map[string]any{"match": "fake create spend", "account_type": "BANK", "result": map[string]any{}, "new_category": strings.ToLower(seed)}), 409, "category already exists", false},
		{"pii in match", cashflowRuleCreateJSON(t, map[string]any{"match": "fake 123.456.789-09", "account_type": "BANK", "result": map[string]any{"category": seed}}), 400, "invalid rule", false},
		{"card purchase given a move", cashflowRuleCreateJSON(t, map[string]any{"match": "fake create spend", "account_type": "CREDIT", "direction": "debit", "result": map[string]any{"class": "investment_move", "move_type": "investment"}}), 400, "invalid rule", false},
		{"valid", cashflowRuleCreateJSON(t, map[string]any{"match": "fake create spend", "account_type": "BANK", "result": map[string]any{"category": seed}}), 201, "", true},
	}
	written := 0
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := cashflowRuleCreateCount(t, database, cashflowRuleCreateCountSQL)
			rec := postCashflowRule(t, h, tt.body, true)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			after := cashflowRuleCreateCount(t, database, cashflowRuleCreateCountSQL)
			if tt.wantWrite {
				if after != before+1 {
					t.Fatalf("rules %d -> %d, want one more", before, after)
				}
				var created models.CashflowRuleCreated
				if err := json.NewDecoder(rec.Body).Decode(&created); err != nil {
					t.Fatalf("decode: %v", err)
				}
				if !strings.HasPrefix(created.Rule.ID, "r-") || created.Rule.Revision != 1 {
					t.Fatalf("rule = %+v", created.Rule)
				}
				written++
				return
			}
			if after != before {
				t.Fatalf("a rejected save wrote a rule: %d -> %d", before, after)
			}
			var detail map[string]string
			if err := json.NewDecoder(rec.Body).Decode(&detail); err != nil {
				t.Fatalf("decode error body: %v", err)
			}
			if detail[cashflowRuleCreateDetail] != tt.wantDetail {
				t.Fatalf("detail = %q, want %q", detail[cashflowRuleCreateDetail], tt.wantDetail)
			}
			if strings.Contains(rec.Body.String(), cashflowRuleCreateNeedle) || strings.Contains(rec.Body.String(), cashflowRuleCreateCatNeedle) {
				t.Fatalf("error body echoes a needle: %s", rec.Body.String())
			}
		})
	}
	if written != 1 {
		t.Fatalf("the valid case wrote %d rules, want 1", written)
	}
	if out := logs.String(); strings.Contains(out, cashflowRuleCreateNeedle) || strings.Contains(out, cashflowRuleCreateCatNeedle) {
		t.Fatalf("a log line carries a needle: %s", out)
	}
}

// A category insert that clashes, and a match the row does not have, both leave a log without their text.
func TestCashflowRuleCreateNeedlesAbsentFromLogsAndErrors(t *testing.T) {
	logs := captureLogs(t)
	database, h, seed := newCashflowRuleCreateFixture(t)
	bodies := []string{
		cashflowRuleCreateJSON(t, map[string]any{"match": cashflowRuleCreateNeedle, "account_type": "BANK", "result": map[string]any{"category": seed}, "transaction_id": cashflowRuleCreateRowID}),
		cashflowRuleCreateJSON(t, map[string]any{"match": cashflowRuleCreateNeedle, "account_type": "BANK", "result": map[string]any{}, "new_category": cashflowRuleCreateCatNeedle + " " + cashflowRuleCreateCatNeedle}),
		cashflowRuleCreateJSON(t, map[string]any{"match": cashflowRuleCreateNeedle, "account_type": "BANK", "result": map[string]any{}, "new_category": cashflowRuleCreateCatNeedle, "transaction_id": "fake-rc-missing"}),
	}
	for _, body := range bodies {
		rec := postCashflowRule(t, h, body, true)
		if rec.Code < 400 {
			t.Fatalf("status = %d, want an error", rec.Code)
		}
		if strings.Contains(rec.Body.String(), cashflowRuleCreateNeedle) || strings.Contains(rec.Body.String(), cashflowRuleCreateCatNeedle) {
			t.Fatalf("error body echoes a needle: %s", rec.Body.String())
		}
	}
	if n := cashflowRuleCreateCount(t, database, cashflowRuleCreateOwnSQL); n != 0 {
		t.Fatalf("rejected saves created %d owner categories", n)
	}
	if out := logs.String(); strings.Contains(out, cashflowRuleCreateNeedle) || strings.Contains(out, cashflowRuleCreateCatNeedle) {
		t.Fatalf("a log line carries a needle: %s", out)
	}
}
