package httpapi

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/models"
)

// GET /cashflow/summary. Fake data only. The fixture is built from the BRT clock once; the
// assertions read the window from the response, so they hold whatever month it is.

const (
	cashflowHTTPItem           = "item-cf"
	cashflowHTTPBank           = "acc-cf-bank"
	cashflowHTTPBankType       = "BANK"
	cashflowHTTPBankSubtype    = "CHECKING_ACCOUNT"
	cashflowHTTPGroceriesCat   = "fake-cat-cf-groceries"
	cashflowHTTPTransportCat   = "fake-cat-cf-transport"
	cashflowHTTPGroceries      = "Groceries"
	cashflowHTTPTransport      = "Transport"
	cashflowHTTPHistoryDone    = "2000-01-01T00:00:00Z"
	cashflowHTTPFullMonths     = 4
	cashflowHTTPWindowMonths   = 12
	cashflowHTTPDateLayout     = "2006-01-02"
	cashflowHTTPMonthLayout    = "2006-01"
	cashflowHTTPBRTOffsetSecs  = -3 * 60 * 60
	cashflowHTTPSalaryClass    = "salary"
	cashflowHTTPSpendingClass  = "spending"
	cashflowHTTPTxCredit       = "CREDIT"
	cashflowHTTPTxDebit        = "DEBIT"
	cashflowHTTPFixtureSalary  = 3000
	cashflowHTTPFixtureGro     = -100
	cashflowHTTPFixtureTra     = -50
	cashflowHTTPFixtureCurrent = -10
	cashflowHTTPSpendingCents  = 15000
	cashflowHTTPAverageCents   = 15000
	cashflowHTTPDropTableSQL   = `DROP TABLE transactions`
	cashflowHTTPMapSQL         = `INSERT INTO cashflow_category_map(pluggy_category_id, class, owner_category) VALUES (?, ?, ?)`
	cashflowHTTPSetClassSQL    = `UPDATE transactions SET pluggy_category_id = ?, source_class = ? WHERE id = ?`
	cashflowHTTPSetHistorySQL  = `UPDATE accounts SET history_first_complete_at = ? WHERE id = ?`
)

var cashflowHTTPBRT = time.FixedZone("BRT", cashflowHTTPBRTOffsetSecs)

// seedCashflowTx seeds a POSTED bank row and sets its category and source class.
func seedCashflowTx(t *testing.T, database *sql.DB, id string, date time.Time, amount float64, categoryID, sourceClass string) {
	t.Helper()
	typ := cashflowHTTPTxDebit
	if amount > 0 {
		typ = cashflowHTTPTxCredit
	}
	seedTransaction(t, database, txSeed{ID: id, AccountID: cashflowHTTPBank, Date: date.Format(cashflowHTTPDateLayout), Amount: amount, Type: typ})
	if _, err := database.Exec(cashflowHTTPSetClassSQL, categoryID, sourceClass, id); err != nil {
		t.Fatalf("classify %s: %v", id, err)
	}
}

// seedCashflowFixture reads the clock once. The bank account has full history from four
// months before the current month, a salary and two spending categories in each of those
// months, and one spending row in the current month.
func seedCashflowFixture(t *testing.T, database *sql.DB) {
	t.Helper()
	seedAccount(t, database, accountSeed{ID: cashflowHTTPBank, ItemID: cashflowHTTPItem, Type: cashflowHTTPBankType, Subtype: cashflowHTTPBankSubtype, HistoryCompleteAt: cashflowHTTPHistoryDone})
	if _, err := database.Exec(cashflowHTTPSetHistorySQL, cashflowHTTPHistoryDone, cashflowHTTPBank); err != nil {
		t.Fatalf("set history_first_complete_at: %v", err)
	}
	for _, m := range []struct {
		id, class, owner string
	}{
		{cashflowHTTPGroceriesCat, cashflowHTTPSpendingClass, cashflowHTTPGroceries},
		{cashflowHTTPTransportCat, cashflowHTTPSpendingClass, cashflowHTTPTransport},
	} {
		if _, err := database.Exec(cashflowHTTPMapSQL, m.id, m.class, m.owner); err != nil {
			t.Fatalf("seed category %s: %v", m.id, err)
		}
	}
	now := time.Now().In(cashflowHTTPBRT)
	current := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, cashflowHTTPBRT)
	for k := cashflowHTTPFullMonths; k >= 1; k-- {
		start := current.AddDate(0, -k, 0)
		day := func(d int) time.Time { return start.AddDate(0, 0, d-1) }
		seedCashflowTx(t, database, fmt.Sprintf("fake-cf-sal-%d", k), day(1), cashflowHTTPFixtureSalary, "", cashflowHTTPSalaryClass)
		seedCashflowTx(t, database, fmt.Sprintf("fake-cf-gro-%d", k), day(10), cashflowHTTPFixtureGro, cashflowHTTPGroceriesCat, "")
		seedCashflowTx(t, database, fmt.Sprintf("fake-cf-tra-%d", k), day(20), cashflowHTTPFixtureTra, cashflowHTTPTransportCat, "")
	}
	seedCashflowTx(t, database, "fake-cf-now", current, cashflowHTTPFixtureCurrent, cashflowHTTPGroceriesCat, "")
}

func getCashflowSummary(t *testing.T, h http.Handler, authed bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/cashflow/summary", nil)
	if authed {
		addAuthCookie(t, req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// cashflowSummaryOK decodes a 200 response. It unmarshals from Bytes so the recorder
// body stays readable for the caller.
func cashflowSummaryOK(t *testing.T, rec *httptest.ResponseRecorder) models.CashflowSummary {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var out models.CashflowSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode summary: %v", err)
	}
	return out
}

// cashflowFullMonthsOf returns the full months of the window in order, and checks that
// the window ends at the current month and that the full months are the ones before it.
func cashflowFullMonthsOf(t *testing.T, s models.CashflowSummary) []models.CashflowMonth {
	t.Helper()
	if len(s.Months) != cashflowHTTPWindowMonths {
		t.Fatalf("len(months) = %d, want %d", len(s.Months), cashflowHTTPWindowMonths)
	}
	if last := s.Months[len(s.Months)-1]; !last.Current {
		t.Fatalf("last month %q is not flagged current", last.Month)
	}
	var full []models.CashflowMonth
	for _, m := range s.Months {
		if m.Full {
			full = append(full, m)
		}
	}
	if len(full) != cashflowHTTPFullMonths {
		t.Fatalf("full months = %d, want %d", len(full), cashflowHTTPFullMonths)
	}
	return full
}

func TestCashflowSummaryRequiresAuth401(t *testing.T) {
	database := newTestDB(t)
	seedCashflowFixture(t, database)

	rec := getCashflowSummary(t, newTransactionsHandler(database, cashflowHTTPItem), false)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
	}
	body := mustDecodeJSON[map[string]string](t, rec.Body)
	if body["detail"] == "" {
		t.Fatalf("401 body lacks detail: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "this_month") {
		t.Fatalf("401 body carries summary data: %s", rec.Body.String())
	}
}

func TestCashflowSummaryDatabaseError500(t *testing.T) {
	database := newTestDB(t)
	if _, err := database.Exec(cashflowHTTPDropTableSQL); err != nil {
		t.Fatalf("drop transactions: %v", err)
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
			t.Fatalf("response leaks %q: %s", leak, rec.Body.String())
		}
	}
}

func TestCashflowSummaryTopLevelKeysAndNullReserves(t *testing.T) {
	database := newTestDB(t)
	seedCashflowFixture(t, database)

	rec := getCashflowSummary(t, newTransactionsHandler(database, cashflowHTTPItem), true)
	summary := cashflowSummaryOK(t, rec)
	full := cashflowFullMonthsOf(t, summary)

	var top map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &top); err != nil {
		t.Fatalf("decode top level: %v", err)
	}
	for _, k := range []string{"this_month", "months", "month_review", "categories", "committed", "outputs"} {
		if _, ok := top[k]; !ok {
			t.Errorf("response lacks key %q", k)
		}
	}
	var outputs map[string]json.RawMessage
	if err := json.Unmarshal(top["outputs"], &outputs); err != nil {
		t.Fatalf("decode outputs: %v", err)
	}
	for _, k := range []string{"liquidity_balance_cents", "reserve_setting_cents", "emergency_reserve_cents", "reserve_coverage_months"} {
		if v, ok := outputs[k]; !ok || string(v) != "null" {
			t.Errorf("outputs %q = %s (present %v), want null", k, v, ok)
		}
	}
	if summary.Outputs.MonthsUsed != cashflowHTTPFullMonths {
		t.Errorf("outputs.months_used = %d, want %d", summary.Outputs.MonthsUsed, cashflowHTTPFullMonths)
	}
	if len(summary.MonthReview) != len(full) {
		t.Errorf("month_review has %d entries, want %d", len(summary.MonthReview), len(full))
	}
	for _, m := range full {
		if _, ok := summary.MonthReview[m.Month]; !ok {
			t.Errorf("month_review lacks full month %s", m.Month)
		}
	}
}

func TestCashflowSummarySplitIdentityAndCategorySums(t *testing.T) {
	database := newTestDB(t)
	seedCashflowFixture(t, database)

	summary := cashflowSummaryOK(t, getCashflowSummary(t, newTransactionsHandler(database, cashflowHTTPItem), true))
	for _, m := range summary.Months {
		if got := m.InvestedNetCents + m.IntoLiquidityNetCents + m.LeftInAccountsCents; got != m.SurplusCents {
			t.Errorf("months %s: split sums to %d, surplus %d", m.Month, got, m.SurplusCents)
		}
	}
	for _, o := range summary.Outputs.Months {
		if got := o.InvestedNetCents + o.IntoLiquidityNetCents + o.LeftInAccountsCents; got != o.SurplusCents {
			t.Errorf("outputs %s: split sums to %d, surplus %d", o.Month, got, o.SurplusCents)
		}
	}
	for _, m := range cashflowFullMonthsOf(t, summary) {
		var sum int64
		for _, c := range summary.Categories.Categories {
			for _, cm := range c.Months {
				if cm.Month == m.Month {
					sum += cm.Cents
				}
			}
		}
		if sum != m.SpendingCents {
			t.Errorf("month %s: category sum %d, spending %d", m.Month, sum, m.SpendingCents)
		}
	}
	if got := len(summary.Outputs.Months); got != cashflowHTTPFullMonths {
		t.Errorf("outputs.months has %d entries, want %d", got, cashflowHTTPFullMonths)
	}
	if avg := summary.Outputs.AverageMonthlySpendingCents; avg == nil || *avg != cashflowHTTPAverageCents {
		t.Errorf("average_monthly_spending_cents = %v, want %d", avg, cashflowHTTPAverageCents)
	}
}

func TestCashflowSummaryNoItemsIsEmptyWellFormed(t *testing.T) {
	database := newTestDB(t)
	seedCashflowFixture(t, database)

	rec := getCashflowSummary(t, newTransactionsHandler(database), true)
	summary := cashflowSummaryOK(t, rec)
	if len(summary.Months) != cashflowHTTPWindowMonths {
		t.Fatalf("len(months) = %d, want %d", len(summary.Months), cashflowHTTPWindowMonths)
	}
	for _, m := range summary.Months {
		if m.Full || m.IncomeCents != 0 || m.SpendingCents != 0 || m.SurplusCents != 0 || m.AccountsInScope != 0 {
			t.Errorf("month %s should be zero with no items: %+v", m.Month, m)
		}
	}
	if len(summary.MonthReview) != 0 || summary.Outputs.MonthsUsed != 0 || summary.Outputs.AverageMonthlySpendingCents != nil {
		t.Errorf("no items should give no full months: %+v", summary.Outputs)
	}
	if summary.Committed.DueNow != nil || summary.Committed.Months == nil || len(summary.Committed.Months) != 0 {
		t.Errorf("committed = %+v, want no due_now and an empty months list", summary.Committed)
	}
	if !strings.Contains(rec.Body.String(), `"outputs":{"months":[]`) {
		t.Errorf("outputs.months should marshal as [] with no items: %s", rec.Body.String())
	}
}
