package httpapi

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/models"
)

// PATCH /transactions/{id}/override. Fake data only. Values that must never reach a response
// carry the FAKE prefix, so a leak is easy to spot.

const (
	cashflowOverrideHTTPPathFmt     = "/transactions/%s/override"
	cashflowOverrideHTTPSpendID     = "fake-cfo-spend"
	cashflowOverrideHTTPGenericID   = "fake-cfo-generic"
	cashflowOverrideHTTPExchangeID  = "fake-cfo-exchange"
	cashflowOverrideHTTPMissingID   = "fake-cfo-missing"
	cashflowOverrideHTTPSpendCat    = "fake-cfo-spend-cat"
	cashflowOverrideHTTPGenericCat  = "fake-cfo-generic-cat"
	cashflowOverrideHTTPExchangeCat = "fake-cfo-exchange-cat"
	cashflowOverrideHTTPMapSQL      = `INSERT INTO cashflow_category_map(pluggy_category_id, class, owner_category) VALUES (?, ?, ?)`
	cashflowOverrideHTTPGroceries   = "Groceries"
	cashflowOverrideHTTPFakeCat     = "FAKECATVALUE"
	cashflowOverrideHTTPDetailKey   = "detail"
	cashflowOverrideHTTPDetailBody  = "invalid override"
	cashflowOverrideHTTPNotFound    = "transaction not found"
	cashflowOverrideHTTPMaxBody     = 4 << 10
	cashflowOverrideHTTPFullInsert  = `INSERT INTO transaction_overrides(transaction_id, category, updated_at, month_offset, kind, reviewed) VALUES(?, ?, '2026-12-01T00:00:00Z', 1, 'spending', 1)`
	cashflowOverrideHTTPOtherSQL    = `SELECT name FROM cashflow_categories WHERE kind = 'spending' AND name <> ? ORDER BY name LIMIT 1`
	cashflowOverrideHTTPIncomeSQL   = `SELECT name FROM cashflow_categories WHERE kind = 'income' ORDER BY name LIMIT 1`
	cashflowOverrideHTTPRowSQL      = `SELECT category || '|' || IFNULL(CAST(month_offset AS TEXT), 'NULL') || '|' || IFNULL(kind, 'NULL') || '|' || IFNULL(CAST(reviewed AS TEXT), 'NULL') FROM transaction_overrides WHERE transaction_id = ?`
	cashflowOverrideHTTPTableSQL    = `SELECT transaction_id || '|' || category || '|' || updated_at || '|' || IFNULL(CAST(month_offset AS TEXT), 'NULL') || '|' || IFNULL(kind, 'NULL') || '|' || IFNULL(CAST(reviewed AS TEXT), 'NULL') FROM transaction_overrides ORDER BY transaction_id`
	cashflowOverrideHTTPCountSQL    = `SELECT COUNT(*) FROM transaction_overrides WHERE transaction_id = ?`
	cashflowOverrideHTTPDeleteSQL   = `DELETE FROM transaction_overrides`
	cashflowOverrideHTTPAbsent      = "absent"
)

// newCashflowOverrideFixture seeds one bank account with a spending row, a generic-transfer row
// and a not-counted exchange row, each on a seeded or fake category id.
func newCashflowOverrideFixture(t *testing.T) (*sql.DB, http.Handler) {
	t.Helper()
	database := newTestDB(t)
	seedAccount(t, database, accountSeed{ID: cashflowHTTPBank, ItemID: cashflowHTTPItem, Type: cashflowHTTPBankType, Subtype: cashflowHTTPBankSubtype, HistoryCompleteAt: cashflowHTTPHistoryDone})
	if _, err := database.Exec(cashflowHTTPSetHistorySQL, cashflowHTTPHistoryDone, cashflowHTTPBank); err != nil {
		t.Fatalf("set history_first_complete_at: %v", err)
	}
	for _, m := range []struct{ id, class, owner string }{
		{cashflowOverrideHTTPSpendCat, "spending", cashflowOverrideHTTPGroceries},
		{cashflowOverrideHTTPGenericCat, "generic_transfer", ""},
		{cashflowOverrideHTTPExchangeCat, "exchange", ""},
	} {
		if _, err := database.Exec(cashflowOverrideHTTPMapSQL, m.id, m.class, m.owner); err != nil {
			t.Fatalf("map category %s: %v", m.id, err)
		}
	}
	day := time.Date(2026, time.December, 10, 0, 0, 0, 0, cashflowHTTPBRT)
	seedCashflowTx(t, database, cashflowOverrideHTTPSpendID, day, -40, cashflowOverrideHTTPSpendCat, "")
	seedCashflowTx(t, database, cashflowOverrideHTTPGenericID, day.AddDate(0, 0, 1), -40, cashflowOverrideHTTPGenericCat, "")
	seedCashflowTx(t, database, cashflowOverrideHTTPExchangeID, day.AddDate(0, 0, 2), -40, cashflowOverrideHTTPExchangeCat, "")
	return database, newTransactionsHandler(database, cashflowHTTPItem)
}

func patchCashflowOverrideHTTP(t *testing.T, h http.Handler, authed bool, id, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPatch, fmt.Sprintf(cashflowOverrideHTTPPathFmt, id), strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if authed {
		addAuthCookie(t, req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// cashflowOverrideHTTPRow renders one stored override row, NULLs included, or "absent".
func cashflowOverrideHTTPRow(t *testing.T, database *sql.DB, id string) string {
	t.Helper()
	var row string
	err := database.QueryRow(cashflowOverrideHTTPRowSQL, id).Scan(&row)
	if errors.Is(err, sql.ErrNoRows) {
		return cashflowOverrideHTTPAbsent
	}
	if err != nil {
		t.Fatalf("read override %s: %v", id, err)
	}
	return row
}

// cashflowOverrideHTTPTable renders every override row, so a rejected write shows as a diff.
func cashflowOverrideHTTPTable(t *testing.T, database *sql.DB) string {
	t.Helper()
	rows, err := database.Query(cashflowOverrideHTTPTableSQL)
	if err != nil {
		t.Fatalf("query override table: %v", err)
	}
	defer rows.Close()
	var b strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatalf("scan override table: %v", err)
		}
		b.WriteString(line + "\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate override table: %v", err)
	}
	return b.String()
}

func cashflowOverrideHTTPSeedFull(t *testing.T, database *sql.DB, id string) {
	t.Helper()
	if _, err := database.Exec(cashflowOverrideHTTPDeleteSQL); err != nil {
		t.Fatalf("reset overrides: %v", err)
	}
	if _, err := database.Exec(cashflowOverrideHTTPFullInsert, id, cashflowOverrideHTTPGroceries); err != nil {
		t.Fatalf("seed full override: %v", err)
	}
}

func cashflowOverrideHTTPSpendingName(t *testing.T, database *sql.DB, except string) string {
	t.Helper()
	var name string
	if err := database.QueryRow(cashflowOverrideHTTPOtherSQL, except).Scan(&name); err != nil {
		t.Fatalf("pick other spending category: %v", err)
	}
	return name
}

func cashflowOverrideHTTPDecodeDetail(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	body := mustDecodeJSON[map[string]string](t, rec.Body)
	detail, ok := body[cashflowOverrideHTTPDetailKey]
	if !ok || len(body) != 1 {
		t.Fatalf("error body = %s, want only a detail key", rec.Body.String())
	}
	return detail
}

func TestCashflowOverrideRequiresAuth401(t *testing.T) {
	database, h := newCashflowOverrideFixture(t)
	before := cashflowOverrideHTTPTable(t, database)

	rec := patchCashflowOverrideHTTP(t, h, false, cashflowOverrideHTTPSpendID, fmt.Sprintf(`{"category":%q}`, cashflowOverrideHTTPGroceries))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
	}
	if after := cashflowOverrideHTTPTable(t, database); after != before {
		t.Fatalf("401 write changed overrides:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

func TestCashflowOverrideUnknownIDIs404(t *testing.T) {
	database, h := newCashflowOverrideFixture(t)
	before := cashflowOverrideHTTPTable(t, database)

	rec := patchCashflowOverrideHTTP(t, h, true, cashflowOverrideHTTPMissingID, fmt.Sprintf(`{"category":%q}`, cashflowOverrideHTTPGroceries))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404: %s", rec.Code, rec.Body.String())
	}
	if detail := cashflowOverrideHTTPDecodeDetail(t, rec); detail != cashflowOverrideHTTPNotFound {
		t.Fatalf("detail = %q, want %q", detail, cashflowOverrideHTTPNotFound)
	}
	if after := cashflowOverrideHTTPTable(t, database); after != before {
		t.Fatalf("404 write changed overrides:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

func TestCashflowOverrideCategoryStoresAndReturnsRow(t *testing.T) {
	database, h := newCashflowOverrideFixture(t)

	rec := patchCashflowOverrideHTTP(t, h, true, cashflowOverrideHTTPSpendID, fmt.Sprintf(`{"category":%q}`, cashflowOverrideHTTPGroceries))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	item := mustDecodeJSON[models.CashflowTransaction](t, rec.Body)
	if item.ID != cashflowOverrideHTTPSpendID || item.Category != cashflowOverrideHTTPGroceries || item.Bucket != "spending" {
		t.Fatalf("item = %+v, want the spending row in Groceries", item)
	}
	if item.Override == nil || item.Override.Category != cashflowOverrideHTTPGroceries || item.Override.Reviewed == nil || !*item.Override.Reviewed {
		t.Fatalf("override = %+v, want category Groceries and reviewed", item.Override)
	}
	if got := cashflowOverrideHTTPRow(t, database, cashflowOverrideHTTPSpendID); got != cashflowOverrideHTTPGroceries+"|NULL|NULL|1" {
		t.Fatalf("stored row = %q, want Groceries|NULL|NULL|1", got)
	}
}

func TestCashflowOverrideFieldAloneKeepsOthers(t *testing.T) {
	database, h := newCashflowOverrideFixture(t)
	other := cashflowOverrideHTTPSpendingName(t, database, cashflowOverrideHTTPGroceries)

	tests := []struct {
		name, body, want string
	}{
		{"offset", `{"month_offset":-1}`, cashflowOverrideHTTPGroceries + "|-1|spending|1"},
		{"reviewed null", `{"reviewed":null}`, cashflowOverrideHTTPGroceries + "|1|spending|NULL"},
		{"kind null", `{"kind":null}`, cashflowOverrideHTTPGroceries + "|1|NULL|1"},
		{"category null under spending kind", `{"category":null}`, "|1|spending|1"},
		{"category change", fmt.Sprintf(`{"category":%q}`, other), other + "|1|spending|1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cashflowOverrideHTTPSeedFull(t, database, cashflowOverrideHTTPSpendID)
			rec := patchCashflowOverrideHTTP(t, h, true, cashflowOverrideHTTPSpendID, tc.body)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
			}
			if got := cashflowOverrideHTTPRow(t, database, cashflowOverrideHTTPSpendID); got != tc.want {
				t.Fatalf("stored row = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCashflowOverrideClearingEveryFieldRemovesRow(t *testing.T) {
	database, h := newCashflowOverrideFixture(t)
	cashflowOverrideHTTPSeedFull(t, database, cashflowOverrideHTTPSpendID)

	rec := patchCashflowOverrideHTTP(t, h, true, cashflowOverrideHTTPSpendID,
		`{"category":null,"month_offset":null,"kind":null,"reviewed":null}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	item := mustDecodeJSON[models.CashflowTransaction](t, rec.Body)
	if item.Override != nil {
		t.Fatalf("override = %+v, want null after the row was cleared", item.Override)
	}
	if got := cashflowOverrideHTTPRow(t, database, cashflowOverrideHTTPSpendID); got != cashflowOverrideHTTPAbsent {
		t.Fatalf("stored row = %q, want the row deleted", got)
	}
	var n int
	if err := database.QueryRow(cashflowOverrideHTTPCountSQL, cashflowOverrideHTTPSpendID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("override rows = %d (err %v), want 0", n, err)
	}
}

func TestCashflowOverrideUnreviewReturnsRowToQueue(t *testing.T) {
	database, h := newCashflowOverrideFixture(t)

	rec := patchCashflowOverrideHTTP(t, h, true, cashflowOverrideHTTPGenericID, fmt.Sprintf(`{"category":%q}`, cashflowOverrideHTTPGroceries))
	if rec.Code != http.StatusOK {
		t.Fatalf("reviewing: status = %d: %s", rec.Code, rec.Body.String())
	}
	if cashflowQueueIDs(cashflowQueuePageOK(t, getCashflowReview(t, h, true, "")).Items)[cashflowOverrideHTTPGenericID] {
		t.Fatalf("reviewed row is still in the To Review queue")
	}

	rec = patchCashflowOverrideHTTP(t, h, true, cashflowOverrideHTTPGenericID, `{"reviewed":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("un-reviewing: status = %d: %s", rec.Code, rec.Body.String())
	}
	if !cashflowQueueIDs(cashflowQueuePageOK(t, getCashflowReview(t, h, true, "")).Items)[cashflowOverrideHTTPGenericID] {
		t.Fatalf("un-reviewed row is missing from the To Review queue")
	}
	if got := cashflowOverrideHTTPRow(t, database, cashflowOverrideHTTPGenericID); got != cashflowOverrideHTTPGroceries+"|NULL|NULL|NULL" {
		t.Fatalf("stored row = %q, want Groceries|NULL|NULL|NULL", got)
	}
}

func TestCashflowOverrideOffsetOnlyOnNotCountedRow(t *testing.T) {
	database, h := newCashflowOverrideFixture(t)

	rec := patchCashflowOverrideHTTP(t, h, true, cashflowOverrideHTTPExchangeID, `{"month_offset":1}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	item := mustDecodeJSON[models.CashflowTransaction](t, rec.Body)
	if item.Override == nil || item.Override.Reviewed != nil {
		t.Fatalf("override = %+v, want an offset with no reviewed mark", item.Override)
	}
	if got := cashflowOverrideHTTPRow(t, database, cashflowOverrideHTTPExchangeID); got != "|1|NULL|NULL" {
		t.Fatalf("stored row = %q, want |1|NULL|NULL", got)
	}
}

func TestCashflowOverrideRejectsWithFixedDetailAndWritesNothing(t *testing.T) {
	database, h := newCashflowOverrideFixture(t)
	cashflowOverrideHTTPSeedFull(t, database, cashflowOverrideHTTPSpendID)
	income := ""
	if err := database.QueryRow(cashflowOverrideHTTPIncomeSQL).Scan(&income); err != nil {
		t.Fatalf("pick income category: %v", err)
	}
	oversized := `{"category":"` + strings.Repeat("F", cashflowOverrideHTTPMaxBody) + `"}`

	tests := []struct {
		name, id, body, detail string
	}{
		{"offset two", cashflowOverrideHTTPSpendID, `{"month_offset":2}`, "invalid month_offset"},
		{"offset minus two", cashflowOverrideHTTPSpendID, `{"month_offset":-2}`, "invalid month_offset"},
		{"offset fraction", cashflowOverrideHTTPSpendID, `{"month_offset":1.5}`, cashflowOverrideHTTPDetailBody},
		{"unknown kind", cashflowOverrideHTTPSpendID, `{"kind":"FAKEKINDVALUE"}`, "invalid kind"},
		{"empty kind", cashflowOverrideHTTPSpendID, `{"kind":""}`, "invalid kind"},
		{"reviewed as text", cashflowOverrideHTTPSpendID, `{"reviewed":"FAKEYES"}`, cashflowOverrideHTTPDetailBody},
		{"category not in seed", cashflowOverrideHTTPSpendID, `{"category":"FAKECATVALUE"}`, "category does not fit the kind"},
		{"spending kind with income category", cashflowOverrideHTTPSpendID, fmt.Sprintf(`{"kind":"spending","category":%q}`, income), "category does not fit the kind"},
		{"spending kind on generic transfer without category", cashflowOverrideHTTPGenericID, `{"kind":"spending"}`, "kind needs a category"},
		{"category on not counted row without kind", cashflowOverrideHTTPExchangeID, fmt.Sprintf(`{"category":%q}`, cashflowOverrideHTTPGroceries), "category needs a kind"},
		{"reviewed true on not counted row without kind", cashflowOverrideHTTPExchangeID, `{"reviewed":true}`, "reviewed needs a kind"},
		{"unknown key", cashflowOverrideHTTPSpendID, `{"amount":"FAKEKEYVALUE"}`, cashflowOverrideHTTPDetailBody},
		{"invalid json", cashflowOverrideHTTPSpendID, `{"category":"FAKEJSON"`, cashflowOverrideHTTPDetailBody},
		{"non-object body", cashflowOverrideHTTPSpendID, `["FAKEARRAY"]`, cashflowOverrideHTTPDetailBody},
		{"empty body", cashflowOverrideHTTPSpendID, ``, cashflowOverrideHTTPDetailBody},
		{"oversized body", cashflowOverrideHTTPSpendID, oversized, cashflowOverrideHTTPDetailBody},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			before := cashflowOverrideHTTPTable(t, database)
			rec := patchCashflowOverrideHTTP(t, h, true, tc.id, tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
			}
			detail := cashflowOverrideHTTPDecodeDetail(t, rec)
			if detail != tc.detail {
				t.Fatalf("detail = %q, want %q", detail, tc.detail)
			}
			for _, leak := range []string{"FAKE", tc.id} {
				if strings.Contains(rec.Body.String(), leak) {
					t.Fatalf("400 body echoes %q: %s", leak, rec.Body.String())
				}
			}
			if after := cashflowOverrideHTTPTable(t, database); after != before {
				t.Fatalf("400 write changed overrides:\nbefore:\n%s\nafter:\n%s", before, after)
			}
		})
	}
}

func TestCashflowOverrideVisibleInTransactionsList(t *testing.T) {
	database, h := newCashflowOverrideFixture(t)
	cashflowOverrideHTTPSeedFull(t, database, cashflowOverrideHTTPSpendID)

	rec := getCashflowTransactions(t, h, true, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	page := cashflowTxPageOK(t, rec)
	for _, it := range page.Items {
		if it.ID == cashflowOverrideHTTPSpendID && it.Category == cashflowOverrideHTTPGroceries {
			return
		}
	}
	t.Fatalf("overridden row not listed with its category: %s", rec.Body.String())
}
