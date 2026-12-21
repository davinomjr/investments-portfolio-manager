package httpapi

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// GET /cashflow/search. Fake data only. Rows sit in the two months before this one, so the
// search has to reach past the current month.

const (
	cashflowSearchHTTPPath      = "/cashflow/search"
	cashflowSearchHTTPAccount   = "Fake Account"
	cashflowSearchHTTPQueryUber = "uber"
	cashflowSearchHTTPQueryAmt  = "4350"
	cashflowSearchHTTPQueryPad  = "padaria"
	cashflowSearchHTTPSecret    = "secretneedle"
	cashflowSearchHTTPDefaultPS = 100
	cashflowSearchHTTPClampedPS = 500
	cashflowSearchHTTPOverPS    = 9999
	cashflowSearchHTTPOverQuery = 201
	cashflowSearchHTTPDayFmt    = "2006-01-02"
	cashflowSearchHTTPPosted    = "POSTED"
	cashflowSearchHTTPUberID    = "fake-srch-uber"
	cashflowSearchHTTPAmtID     = "fake-srch-amt"
	cashflowSearchHTTPPadID     = "fake-srch-pad"
	cashflowSearchHTTPOtherID   = "fake-srch-other"
	cashflowSearchHTTPUberCents = -5000
	cashflowSearchHTTPAmtCents  = 435010
	cashflowSearchHTTPOtherCent = -1000
	cashflowSearchHTTPPadCents  = -900
	cashflowSearchHTTPUberDesc  = "Uber trip"
	cashflowSearchHTTPPadDesc   = "Padaria Sol"
	cashflowSearchHTTPOtherDesc = "Mercado"
)

// seedCashflowSearchFixture seeds one bank account and four rows across two earlier months.
func seedCashflowSearchFixture(t *testing.T, database *sql.DB) {
	t.Helper()
	seedAccount(t, database, accountSeed{ID: cashflowHTTPBank, ItemID: cashflowHTTPItem, Type: cashflowHTTPBankType, Subtype: cashflowHTTPBankSubtype, HistoryCompleteAt: cashflowHTTPHistoryDone})
	if _, err := database.Exec(cashflowHTTPSetHistorySQL, cashflowHTTPHistoryDone, cashflowHTTPBank); err != nil {
		t.Fatalf("set history_first_complete_at: %v", err)
	}
	now := time.Now().In(cashflowHTTPBRT)
	cur := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, cashflowHTTPBRT)
	prev := cur.AddDate(0, -1, 0)
	twoBack := cur.AddDate(0, -2, 0)
	rows := []struct {
		id, desc, typ string
		day           time.Time
		cents         int64
	}{
		{cashflowSearchHTTPUberID, cashflowSearchHTTPUberDesc, "DEBIT", twoBack.AddDate(0, 0, 3), cashflowSearchHTTPUberCents},
		{cashflowSearchHTTPAmtID, "Transfer in", "CREDIT", prev.AddDate(0, 0, 5), cashflowSearchHTTPAmtCents},
		{cashflowSearchHTTPPadID, cashflowSearchHTTPPadDesc, "DEBIT", prev.AddDate(0, 0, 9), cashflowSearchHTTPPadCents},
		{cashflowSearchHTTPOtherID, cashflowSearchHTTPOtherDesc, "DEBIT", cur.AddDate(0, 0, 0), cashflowSearchHTTPOtherCent},
	}
	for _, r := range rows {
		err := testfixture.InsertTransaction(t, database, testfixture.Row{
			ID:          r.id,
			AccountID:   cashflowHTTPBank,
			Date:        r.day.Format(cashflowSearchHTTPDayFmt),
			Description: testfixture.Description(r.desc),
			Amount:      float64(r.cents) / 100,
			Type:        r.typ,
			Status:      cashflowSearchHTTPPosted,
		})
		if err != nil {
			t.Fatalf("seed transaction %s: %v", r.id, err)
		}
	}
}

func getCashflowSearch(t *testing.T, h http.Handler, authed bool, query string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, cashflowSearchHTTPPath+query, nil)
	if authed {
		addAuthCookie(t, req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func cashflowSearchPageOK(t *testing.T, rec *httptest.ResponseRecorder) models.CashflowTransactionsPage {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var out models.CashflowTransactionsPage
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode search page: %v", err)
	}
	return out
}

func TestCashflowSearchRequiresAuth401(t *testing.T) {
	database := newTestDB(t)
	seedCashflowSearchFixture(t, database)

	rec := getCashflowSearch(t, newTransactionsHandler(database, cashflowHTTPItem), false, "?q="+cashflowSearchHTTPQueryUber)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), cashflowSearchHTTPUberDesc) {
		t.Fatalf("401 body carries rows: %s", rec.Body.String())
	}
}

func TestCashflowSearchBadRequests400(t *testing.T) {
	database := newTestDB(t)
	seedCashflowSearchFixture(t, database)
	h := newTransactionsHandler(database, cashflowHTTPItem)

	cases := map[string]struct{ query, detail string }{
		"q missing":      {"", "invalid q"},
		"q empty":        {"?q=", "invalid q"},
		"q blank":        {"?q=%20", "invalid q"},
		"q over limit":   {"?q=" + strings.Repeat("x", cashflowSearchHTTPOverQuery), "invalid q"},
		"page zero":      {"?q=" + cashflowSearchHTTPQueryUber + "&page=0", "invalid page"},
		"page_size zero": {"?q=" + cashflowSearchHTTPQueryUber + "&page_size=0", "invalid page_size"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			rec := getCashflowSearch(t, h, true, tc.query)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), tc.detail) {
				t.Fatalf("detail: body %s, want %q", rec.Body.String(), tc.detail)
			}
			if strings.Contains(rec.Body.String(), cashflowSearchHTTPSecret) || strings.Contains(rec.Body.String(), "xxxx") {
				t.Fatalf("400 body echoes the query: %s", rec.Body.String())
			}
		})
	}
}

func TestCashflowSearchEchoesNoQueryValue(t *testing.T) {
	database := newTestDB(t)
	seedCashflowSearchFixture(t, database)
	rec := getCashflowSearch(t, newTransactionsHandler(database, cashflowHTTPItem), true, "?q=%20"+cashflowSearchHTTPSecret+"&page=0")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), cashflowSearchHTTPSecret) {
		t.Fatalf("400 body echoes the query: %s", rec.Body.String())
	}
}

func TestCashflowSearchShapeAndMatches(t *testing.T) {
	database := newTestDB(t)
	seedCashflowSearchFixture(t, database)
	h := newTransactionsHandler(database, cashflowHTTPItem)

	rec := getCashflowSearch(t, h, true, "?q="+cashflowSearchHTTPQueryUber)
	page := cashflowSearchPageOK(t, rec)
	for _, key := range []string{`"items"`, `"total"`, `"page"`, `"page_size"`} {
		if !strings.Contains(rec.Body.String(), key) {
			t.Fatalf("shape: missing %s in %s", key, rec.Body.String())
		}
	}
	cashflowTxSameIDs(t, "uber", page.Items, cashflowSearchHTTPUberID)
	if page.Total != 1 || page.Page != 1 || page.PageSize != cashflowSearchHTTPDefaultPS {
		t.Fatalf("paging: got total=%d page=%d page_size=%d", page.Total, page.Page, page.PageSize)
	}
	item := page.Items[0]
	if item.Description != testfixture.Description(cashflowSearchHTTPUberDesc) || item.Account != cashflowSearchHTTPAccount {
		t.Fatalf("item fields: description=%q account=%q", item.Description, item.Account)
	}

	byAmount := cashflowSearchPageOK(t, getCashflowSearch(t, h, true, "?q="+cashflowSearchHTTPQueryAmt))
	cashflowTxSameIDs(t, "4350", byAmount.Items, cashflowSearchHTTPAmtID)

	byDesc := cashflowSearchPageOK(t, getCashflowSearch(t, h, true, "?q="+cashflowSearchHTTPQueryPad))
	cashflowTxSameIDs(t, "padaria", byDesc.Items, cashflowSearchHTTPPadID)
}

func TestCashflowSearchClampsPageSize(t *testing.T) {
	database := newTestDB(t)
	seedCashflowSearchFixture(t, database)
	h := newTransactionsHandler(database, cashflowHTTPItem)
	page := cashflowSearchPageOK(t, getCashflowSearch(t, h, true, "?q="+cashflowSearchHTTPQueryUber+"&page_size="+strconv.Itoa(cashflowSearchHTTPOverPS)))
	if page.PageSize != cashflowSearchHTTPClampedPS {
		t.Fatalf("page_size = %d, want %d", page.PageSize, cashflowSearchHTTPClampedPS)
	}
}
