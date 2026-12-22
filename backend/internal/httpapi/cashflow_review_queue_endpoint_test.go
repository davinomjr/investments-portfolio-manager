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
)

// GET /cashflow/review. Fake data only. The unfiltered total and each reason total are
// checked against the summary served by the same fixture.

const (
	cashflowQueueHTTPPath       = "/cashflow/review"
	cashflowQueueHTTPCatSQL     = `SELECT name FROM cashflow_categories ORDER BY name LIMIT 1`
	cashflowQueueHTTPReviewSQL  = `INSERT INTO transaction_overrides(transaction_id, category, updated_at, reviewed) VALUES(?, ?, '2026-12-01T00:00:00Z', 1)`
	cashflowQueueHTTPFlaggedID  = "fake-cfq-flagged"
	cashflowQueueHTTPReviewedID = "fake-cfq-reviewed"
	cashflowQueueHTTPOrphanID   = "fake-cfq-orphan"
	cashflowQueueHTTPOrphanCat  = "fake-cfq-not-in-seed"
	cashflowQueueHTTPOrphanSQL  = `INSERT INTO transaction_overrides(transaction_id, category, updated_at, reviewed) VALUES(?, ?, '2026-12-01T00:00:00Z', 1)`
	cashflowQueueHTTPDetailKey  = "detail"
	cashflowQueueHTTPDetail     = "invalid reason"
	cashflowQueueHTTPPageDetail = "invalid page"
	cashflowQueueHTTPSizeDetail = "invalid page_size"
	cashflowQueueHTTPMaxSize    = 500
	cashflowQueueHTTPDefaultSz  = 100
	cashflowQueueHTTPOversize   = 1000
	cashflowQueueHTTPAmount     = -40
	cashflowQueueHTTPDropSQL    = `DROP TABLE transactions`
	cashflowQueueHTTPBankReason = "bank_transfers"
	cashflowQueueHTTPUncReason  = "uncategorized"
	cashflowQueueHTTPExchReason = "exchange"
	cashflowQueueHTTPOwnReason  = "own_account_elsewhere"
)

var cashflowQueueHTTPReasons = []string{cashflowQueueHTTPBankReason, cashflowQueueHTTPUncReason, cashflowQueueHTTPExchReason, cashflowQueueHTTPOwnReason}

// seedCashflowQueueFixture seeds one unclassified row that the queue lists and one row the
// owner has reviewed against a seed category, which the queue must leave out.
func seedCashflowQueueFixture(t *testing.T, database *sql.DB) {
	t.Helper()
	seedAccount(t, database, accountSeed{ID: cashflowHTTPBank, ItemID: cashflowHTTPItem, Type: cashflowHTTPBankType, Subtype: cashflowHTTPBankSubtype, HistoryCompleteAt: cashflowHTTPHistoryDone})
	if _, err := database.Exec(cashflowHTTPSetHistorySQL, cashflowHTTPHistoryDone, cashflowHTTPBank); err != nil {
		t.Fatalf("set history_first_complete_at: %v", err)
	}
	day := time.Date(2026, time.December, 10, 0, 0, 0, 0, cashflowHTTPBRT)
	seedCashflowTx(t, database, cashflowQueueHTTPFlaggedID, day, cashflowQueueHTTPAmount, "", "")
	seedCashflowTx(t, database, cashflowQueueHTTPReviewedID, day.AddDate(0, 0, 1), cashflowQueueHTTPAmount, "", "")

	var seedName string
	if err := database.QueryRow(cashflowQueueHTTPCatSQL).Scan(&seedName); err != nil {
		t.Fatalf("pick seed category: %v", err)
	}
	if _, err := database.Exec(cashflowQueueHTTPReviewSQL, cashflowQueueHTTPReviewedID, seedName); err != nil {
		t.Fatalf("seed reviewed override: %v", err)
	}
}

func getCashflowReview(t *testing.T, h http.Handler, authed bool, query string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, cashflowQueueHTTPPath+query, nil)
	if authed {
		addAuthCookie(t, req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func cashflowQueuePageOK(t *testing.T, rec *httptest.ResponseRecorder) models.CashflowReviewPage {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	return mustDecodeJSON[models.CashflowReviewPage](t, rec.Body)
}

func cashflowQueueIDs(items []models.CashflowReviewItem) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, it := range items {
		out[it.ID] = true
	}
	return out
}

func TestCashflowReviewTotalsMatchSummary(t *testing.T) {
	database := newTestDB(t)
	seedCashflowQueueFixture(t, database)
	h := newTransactionsHandler(database, cashflowHTTPItem)

	summary := mustDecodeJSON[models.CashflowSummary](t, getCashflowSummary(t, h, true).Body)
	if summary.Review.Total < 1 {
		t.Fatalf("fixture has no queued row: review.total = %d", summary.Review.Total)
	}

	whole := cashflowQueuePageOK(t, getCashflowReview(t, h, true, ""))
	if whole.Total != summary.Review.Total {
		t.Errorf("unfiltered total = %d, want review.total %d", whole.Total, summary.Review.Total)
	}
	for _, reason := range cashflowQueueHTTPReasons {
		page := cashflowQueuePageOK(t, getCashflowReview(t, h, true, "?reason="+reason))
		if page.Total != summary.Review.ByReason[reason] {
			t.Errorf("reason=%s total = %d, want by_reason %d", reason, page.Total, summary.Review.ByReason[reason])
		}
	}
}

func TestCashflowReviewLeavesOutReviewedRows(t *testing.T) {
	database := newTestDB(t)
	seedCashflowQueueFixture(t, database)
	h := newTransactionsHandler(database, cashflowHTTPItem)

	rec := getCashflowReview(t, h, true, "")
	rawBody := append([]byte(nil), rec.Body.Bytes()...)
	page := cashflowQueuePageOK(t, rec)
	var raw struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(rawBody, &raw); err != nil {
		t.Fatalf("decode raw items: %v", err)
	}
	if len(raw.Items) == 0 {
		t.Fatalf("queue has no items to check the keys on")
	}
	for _, key := range []string{"reason", "override", "description", "review_reason"} {
		if _, ok := raw.Items[0][key]; !ok {
			t.Errorf("item JSON lacks key %q: %v", key, raw.Items[0])
		}
	}
	ids := cashflowQueueIDs(page.Items)
	if !ids[cashflowQueueHTTPFlaggedID] {
		t.Errorf("flagged row missing from the queue: %v", ids)
	}
	if ids[cashflowQueueHTTPReviewedID] {
		t.Errorf("reviewed row is in the queue: %v", ids)
	}
	for _, it := range page.Items {
		if it.Description == "" || it.Reason == "" {
			t.Errorf("item %s lacks description or reason: %+v", it.ID, it)
		}
	}
}

// A reviewed row whose category is no longer in the seed goes back to the queue, so the HTTP
// list and the summary must both include it.
func TestCashflowReviewListsReviewedRowWithOrphanCategory(t *testing.T) {
	database := newTestDB(t)
	seedCashflowQueueFixture(t, database)
	day := time.Date(2026, time.December, 12, 0, 0, 0, 0, cashflowHTTPBRT)
	seedCashflowTx(t, database, cashflowQueueHTTPOrphanID, day, cashflowQueueHTTPAmount, "", "")
	if _, err := database.Exec(cashflowQueueHTTPOrphanSQL, cashflowQueueHTTPOrphanID, cashflowQueueHTTPOrphanCat); err != nil {
		t.Fatalf("seed orphan-category override: %v", err)
	}
	h := newTransactionsHandler(database, cashflowHTTPItem)

	summary := mustDecodeJSON[models.CashflowSummary](t, getCashflowSummary(t, h, true).Body)
	page := cashflowQueuePageOK(t, getCashflowReview(t, h, true, ""))
	if !cashflowQueueIDs(page.Items)[cashflowQueueHTTPOrphanID] {
		t.Errorf("reviewed row with a category outside the seed is missing from the queue")
	}
	if page.Total != summary.Review.Total {
		t.Errorf("unfiltered total = %d, want review.total %d", page.Total, summary.Review.Total)
	}
}

func TestCashflowReviewRequiresAuth401(t *testing.T) {
	database := newTestDB(t)
	seedCashflowQueueFixture(t, database)

	rec := getCashflowReview(t, newTransactionsHandler(database, cashflowHTTPItem), false, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), cashflowQueueHTTPFlaggedID) {
		t.Fatalf("401 body carries rows: %s", rec.Body.String())
	}
}

func TestCashflowReviewInvalidParams400(t *testing.T) {
	tests := []struct {
		name, query, detail string
	}{
		{"empty reason", "?reason=", cashflowQueueHTTPDetail},
		{"unknown reason", "?reason=bogus", cashflowQueueHTTPDetail},
		{"page zero", "?page=0", cashflowQueueHTTPPageDetail},
		{"page_size zero", "?page_size=0", cashflowQueueHTTPSizeDetail},
	}
	database := newTestDB(t)
	seedCashflowQueueFixture(t, database)
	h := newTransactionsHandler(database, cashflowHTTPItem)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := getCashflowReview(t, h, true, tt.query)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
			}
			raw := rec.Body.String()
			body := mustDecodeJSON[map[string]string](t, rec.Body)
			if body[cashflowQueueHTTPDetailKey] != tt.detail {
				t.Errorf("detail = %q, want %q", body[cashflowQueueHTTPDetailKey], tt.detail)
			}
			if strings.Contains(raw, "bogus") {
				t.Errorf("400 body echoes the value: %s", raw)
			}
		})
	}
}

func TestCashflowReviewPageSizeClamp(t *testing.T) {
	database := newTestDB(t)
	h := newTransactionsHandler(database, cashflowHTTPItem)

	if page := cashflowQueuePageOK(t, getCashflowReview(t, h, true, "")); page.PageSize != cashflowQueueHTTPDefaultSz || page.Page != 1 {
		t.Errorf("defaults = page %d size %d, want 1 and %d", page.Page, page.PageSize, cashflowQueueHTTPDefaultSz)
	}
	if page := cashflowQueuePageOK(t, getCashflowReview(t, h, true, "?page_size="+strconv.Itoa(cashflowQueueHTTPOversize))); page.PageSize != cashflowQueueHTTPMaxSize {
		t.Errorf("oversized page_size gave %d, want %d", page.PageSize, cashflowQueueHTTPMaxSize)
	}
}

func TestCashflowReviewEmptyShape(t *testing.T) {
	database := newTestDB(t)
	rec := getCashflowReview(t, newTransactionsHandler(database, cashflowHTTPItem), true, "")
	body := rec.Body.String()
	page := cashflowQueuePageOK(t, rec)
	if !strings.Contains(body, `"items":[]`) {
		t.Fatalf("items must be an empty array, got %s", body)
	}
	if page.Total != 0 {
		t.Errorf("total = %d, want 0", page.Total)
	}
}

func TestCashflowReviewDatabaseError500(t *testing.T) {
	database := newTestDB(t)
	seedCashflowQueueFixture(t, database)
	if _, err := database.Exec(cashflowQueueHTTPDropSQL); err != nil {
		t.Fatalf("drop transactions: %v", err)
	}
	rec := getCashflowReview(t, newTransactionsHandler(database, cashflowHTTPItem), true, "")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500: %s", rec.Code, rec.Body.String())
	}
}
