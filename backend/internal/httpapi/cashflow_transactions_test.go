package httpapi

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/models"
)

// GET /cashflow/transactions. Fake data only. One clock read sets the months, so the
// fixture and the expected ids agree whatever month it is.

const (
	cashflowTxHTTPPath       = "/cashflow/transactions"
	cashflowTxHTTPGroceries  = "Groceries"
	cashflowTxHTTPSalaryID   = "fake-cft-sal"
	cashflowTxHTTPGroID      = "fake-cft-gro"
	cashflowTxHTTPTraID      = "fake-cft-tra"
	cashflowTxHTTPNowID      = "fake-cft-now"
	cashflowTxHTTPEarlyID    = "fake-cft-early"
	cashflowTxHTTPLateID     = "fake-cft-late"
	cashflowTxHTTPDescSQL    = `SELECT description FROM transactions WHERE id = ?`
	cashflowTxHTTPAllIDsSQL  = `SELECT id FROM transactions`
	cashflowTxHTTPBucketIn   = "income"
	cashflowTxHTTPBucketSp   = "spending"
	cashflowTxHTTPPageSize   = 500
	cashflowTxHTTPDefaultPS  = 100
	cashflowTxHTTPOversized  = 1000
	cashflowTxHTTPClampedPS  = 500
	cashflowTxHTTPSmallPage  = 5
	cashflowTxHTTPRowCount   = 4
	cashflowTxHTTPSalary     = 3000
	cashflowTxHTTPGroceryAmt = -100
	cashflowTxHTTPTransport  = -50
	cashflowTxHTTPCurrentAmt = -10
)

// seedCashflowTxFixture seeds four rows: a salary and two spending rows last month, and one
// grocery row this month. Each row gets its own day so the date order is fixed.
func seedCashflowTxFixture(t *testing.T, database *sql.DB) (prev, cur time.Time) {
	t.Helper()
	seedAccount(t, database, accountSeed{ID: cashflowHTTPBank, ItemID: cashflowHTTPItem, Type: cashflowHTTPBankType, Subtype: cashflowHTTPBankSubtype, HistoryCompleteAt: cashflowHTTPHistoryDone})
	if _, err := database.Exec(cashflowHTTPSetHistorySQL, cashflowHTTPHistoryDone, cashflowHTTPBank); err != nil {
		t.Fatalf("set history_first_complete_at: %v", err)
	}
	for _, m := range []struct{ id, class, owner string }{
		{cashflowHTTPGroceriesCat, cashflowHTTPSpendingClass, cashflowHTTPGroceries},
		{cashflowHTTPTransportCat, cashflowHTTPSpendingClass, cashflowHTTPTransport},
	} {
		if _, err := database.Exec(cashflowHTTPMapSQL, m.id, m.class, m.owner); err != nil {
			t.Fatalf("seed category %s: %v", m.id, err)
		}
	}
	now := time.Now().In(cashflowHTTPBRT)
	cur = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, cashflowHTTPBRT)
	prev = cur.AddDate(0, -1, 0)
	seedCashflowTx(t, database, cashflowTxHTTPSalaryID, prev.AddDate(0, 0, 0), cashflowTxHTTPSalary, "", cashflowHTTPSalaryClass)
	seedCashflowTx(t, database, cashflowTxHTTPGroID, prev.AddDate(0, 0, 9), cashflowTxHTTPGroceryAmt, cashflowHTTPGroceriesCat, "")
	seedCashflowTx(t, database, cashflowTxHTTPTraID, prev.AddDate(0, 0, 19), cashflowTxHTTPTransport, cashflowHTTPTransportCat, "")
	seedCashflowTx(t, database, cashflowTxHTTPNowID, cur, cashflowTxHTTPCurrentAmt, cashflowHTTPGroceriesCat, "")
	return prev, cur
}

func getCashflowTransactions(t *testing.T, h http.Handler, authed bool, query string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, cashflowTxHTTPPath+query, nil)
	if authed {
		addAuthCookie(t, req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func cashflowTxPageOK(t *testing.T, rec *httptest.ResponseRecorder) models.CashflowTransactionsPage {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var out models.CashflowTransactionsPage
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode transactions page: %v", err)
	}
	return out
}

func cashflowTxIDsOf(items []models.CashflowTransaction) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.ID)
	}
	sort.Strings(out)
	return out
}

func cashflowTxSameIDs(t *testing.T, what string, got []models.CashflowTransaction, want ...string) {
	t.Helper()
	sort.Strings(want)
	gotIDs := cashflowTxIDsOf(got)
	if strings.Join(gotIDs, ",") != strings.Join(want, ",") {
		t.Fatalf("%s: got %v, want %v", what, gotIDs, want)
	}
}

func TestCashflowTransactionsRequiresAuth401(t *testing.T) {
	database := newTestDB(t)
	seedCashflowTxFixture(t, database)

	rec := getCashflowTransactions(t, newTransactionsHandler(database, cashflowHTTPItem), false, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), cashflowTxHTTPGroID) {
		t.Fatalf("401 body carries rows: %s", rec.Body.String())
	}
}

func TestCashflowTransactionsEmptyShape(t *testing.T) {
	database := newTestDB(t)
	rec := getCashflowTransactions(t, newTransactionsHandler(database, cashflowHTTPItem), true, "")
	page := cashflowTxPageOK(t, rec)
	if !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("items must be an empty array, got %s", rec.Body.String())
	}
	if page.Total != 0 || page.Page != 1 || page.PageSize != cashflowTxHTTPDefaultPS {
		t.Fatalf("paging: got total=%d page=%d page_size=%d", page.Total, page.Page, page.PageSize)
	}
}

func TestCashflowTransactionsFilters(t *testing.T) {
	database := newTestDB(t)
	prev, cur := seedCashflowTxFixture(t, database)
	h := newTransactionsHandler(database, cashflowHTTPItem)
	prevMonth := prev.Format(cashflowHTTPMonthLayout)
	curMonth := cur.Format(cashflowHTTPMonthLayout)

	cases := []struct {
		name  string
		query string
		want  []string
	}{
		{"no filter", "", []string{cashflowTxHTTPSalaryID, cashflowTxHTTPGroID, cashflowTxHTTPTraID, cashflowTxHTTPNowID}},
		{"month last", "?month=" + prevMonth, []string{cashflowTxHTTPSalaryID, cashflowTxHTTPGroID, cashflowTxHTTPTraID}},
		{"month current", "?month=" + curMonth, []string{cashflowTxHTTPNowID}},
		{"category", "?category=" + cashflowTxHTTPGroceries, []string{cashflowTxHTTPGroID, cashflowTxHTTPNowID}},
		{"bucket income", "?bucket=" + cashflowTxHTTPBucketIn, []string{cashflowTxHTTPSalaryID}},
		{"bucket spending", "?bucket=" + cashflowTxHTTPBucketSp, []string{cashflowTxHTTPGroID, cashflowTxHTTPTraID, cashflowTxHTTPNowID}},
		{"combined", "?month=" + prevMonth + "&category=" + cashflowTxHTTPGroceries + "&bucket=" + cashflowTxHTTPBucketSp, []string{cashflowTxHTTPGroID}},
		{"combined no match", "?month=" + curMonth + "&bucket=" + cashflowTxHTTPBucketIn, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			page := cashflowTxPageOK(t, getCashflowTransactions(t, h, true, tc.query))
			cashflowTxSameIDs(t, "ids", page.Items, tc.want...)
			if page.Total != len(tc.want) {
				t.Fatalf("total = %d, want %d", page.Total, len(tc.want))
			}
		})
	}
}

// Two current-month rows sit on either side of day 10: the early one and the seeded row on day 1
// are listed, the late one on day 20 is not. The 400 cases are covered elsewhere.
func TestCashflowTransactionsThroughDayReachesFilter(t *testing.T) {
	database := newTestDB(t)
	_, cur := seedCashflowTxFixture(t, database)
	seedCashflowTx(t, database, cashflowTxHTTPEarlyID, cur.AddDate(0, 0, 4), cashflowTxHTTPCurrentAmt, cashflowHTTPGroceriesCat, "")
	seedCashflowTx(t, database, cashflowTxHTTPLateID, cur.AddDate(0, 0, 19), cashflowTxHTTPCurrentAmt, cashflowHTTPGroceriesCat, "")
	h := newTransactionsHandler(database, cashflowHTTPItem)
	curMonth := cur.Format(cashflowHTTPMonthLayout)

	cutoff := cashflowTxPageOK(t, getCashflowTransactions(t, h, true, "?month="+curMonth+"&through_day=10"))
	cashflowTxSameIDs(t, "through day 10", cutoff.Items, cashflowTxHTTPNowID, cashflowTxHTTPEarlyID)
	if cutoff.Total != 2 {
		t.Fatalf("total = %d, want 2", cutoff.Total)
	}

	whole := cashflowTxPageOK(t, getCashflowTransactions(t, h, true, "?month="+curMonth))
	cashflowTxSameIDs(t, "whole month", whole.Items, cashflowTxHTTPNowID, cashflowTxHTTPEarlyID, cashflowTxHTTPLateID)
	if whole.Total != 3 {
		t.Fatalf("whole-month total = %d, want 3", whole.Total)
	}
}

func TestCashflowTransactionsPaging(t *testing.T) {
	database := newTestDB(t)
	seedCashflowTxFixture(t, database)
	h := newTransactionsHandler(database, cashflowHTTPItem)

	first := cashflowTxPageOK(t, getCashflowTransactions(t, h, true, fmt.Sprintf("?page_size=%d&page=1", cashflowTxHTTPSmallPage)))
	if len(first.Items) != cashflowTxHTTPRowCount || first.Total != cashflowTxHTTPRowCount || first.PageSize != cashflowTxHTTPSmallPage {
		t.Fatalf("page 1: items=%d total=%d page_size=%d", len(first.Items), first.Total, first.PageSize)
	}
	past := cashflowTxPageOK(t, getCashflowTransactions(t, h, true, "?page_size=2&page=9"))
	if len(past.Items) != 0 || past.Total != cashflowTxHTTPRowCount || past.Page != 9 {
		t.Fatalf("beyond end: items=%d total=%d page=%d", len(past.Items), past.Total, past.Page)
	}
	big := cashflowTxPageOK(t, getCashflowTransactions(t, h, true, fmt.Sprintf("?page_size=%d", cashflowTxHTTPOversized)))
	if big.PageSize != cashflowTxHTTPClampedPS {
		t.Fatalf("page_size = %d, want clamp to %d", big.PageSize, cashflowTxHTTPClampedPS)
	}
}

func TestCashflowTransactionsRejectsBadParamsWithFixedText(t *testing.T) {
	database := newTestDB(t)
	seedCashflowTxFixture(t, database)
	var desc string
	if err := database.QueryRow(cashflowTxHTTPDescSQL, cashflowTxHTTPNowID).Scan(&desc); err != nil {
		t.Fatalf("read description: %v", err)
	}
	h := newTransactionsHandler(database, cashflowHTTPItem)

	cases := []struct{ query, detail string }{
		{"?month=2026-13", "invalid month"},
		{"?month=abc", "invalid month"},
		{"?month=", "invalid month"},
		{"?bucket=bogus", "invalid bucket"},
		{"?bucket=", "invalid bucket"},
		{"?category=", "invalid category"},
		{"?through_day=0", "invalid through_day"},
		{"?through_day=32", "invalid through_day"},
		{"?through_day=-1", "invalid through_day"},
		{"?through_day=x", "invalid through_day"},
		{"?through_day=", "invalid through_day"},
		{"?page=0", "invalid page"},
		{"?page=-1", "invalid page"},
		{"?page=x", "invalid page"},
		{"?page=", "invalid page"},
		{"?page_size=0", "invalid page_size"},
		{"?page_size=x", "invalid page_size"},
		{"?page_size=", "invalid page_size"},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			rec := getCashflowTransactions(t, h, true, tc.query)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
			}
			body := mustDecodeJSON[map[string]string](t, rec.Body)
			if body["detail"] != tc.detail {
				t.Fatalf("detail = %q, want %q", body["detail"], tc.detail)
			}
			raw := rec.Body.String()
			for _, echo := range []string{desc, cashflowTxHTTPNowID, "2026-13", "bogus", "abc", "-1"} {
				if echo != "" && strings.Contains(raw, echo) && !strings.Contains(tc.detail, echo) {
					t.Fatalf("400 body echoes %q: %s", echo, raw)
				}
			}
		})
	}
}

func TestCashflowTransactionsUnionOverBucketsCoversRowsOnce(t *testing.T) {
	database := newTestDB(t)
	seedCashflowTxFixture(t, database)
	h := newTransactionsHandler(database, cashflowHTTPItem)

	rows, err := database.Query(cashflowTxHTTPAllIDsSQL)
	if err != nil {
		t.Fatalf("query ids: %v", err)
	}
	var want []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan id: %v", err)
		}
		want = append(want, id)
	}
	rows.Close()
	sort.Strings(want)

	var got []string
	for _, b := range []string{"income", "spending", "move", "investment_income", "not_counted_yet", "committed"} {
		// The stop check counts this bucket only, so earlier buckets cannot end the loop early.
		var bucketIDs []string
		for page := 1; ; page++ {
			p := cashflowTxPageOK(t, getCashflowTransactions(t, h, true, fmt.Sprintf("?bucket=%s&page_size=%d&page=%d", b, cashflowTxHTTPPageSize, page)))
			for _, it := range p.Items {
				bucketIDs = append(bucketIDs, it.ID)
			}
			if len(p.Items) == 0 || len(bucketIDs) >= p.Total {
				break
			}
		}
		got = append(got, bucketIDs...)
	}
	sort.Strings(got)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("union over buckets = %v, want %v", got, want)
	}
}

func TestCashflowTransactionsItemsCarryDescriptions(t *testing.T) {
	database := newTestDB(t)
	_, cur := seedCashflowTxFixture(t, database)
	h := newTransactionsHandler(database, cashflowHTTPItem)
	var desc string
	if err := database.QueryRow(cashflowTxHTTPDescSQL, cashflowTxHTTPNowID).Scan(&desc); err != nil {
		t.Fatalf("read description: %v", err)
	}
	page := cashflowTxPageOK(t, getCashflowTransactions(t, h, true, "?month="+cur.Format(cashflowHTTPMonthLayout)))
	if len(page.Items) != 1 || page.Items[0].Description != desc {
		t.Fatalf("description not carried: %+v", page.Items)
	}
}
