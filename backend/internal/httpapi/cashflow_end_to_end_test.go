package httpapi

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/services"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// End-to-end cash flow: fake Pluggy -> accounts sync job -> HTTP reads and
// overrides. Fake data only; no request leaves the test process.

const (
	e2eItemID          = "item-e2e-cf"
	e2eBankID          = "acc-e2e-bank"
	e2eBankTaxNumber   = "11111111111"
	e2eSalaryISPB      = "12345678"
	e2eProviderCompany = "12345678000190"
	e2eProviderISPB    = "23456789"
	e2eConnectedISPB   = "34567890"
	e2eElsewhereISPB   = "45678901"

	e2eSalaryCat    = "fake-cat-e2e-same-person"
	e2eGroceriesCat = "fake-cat-e2e-groceries"
	e2eTransferCat  = "fake-cat-e2e-generic"

	e2eSalaryClass   = "same_person_transfer"
	e2eSpendingClass = "spending"
	e2eGenericClass  = "generic_transfer"
	e2eGroceriesName = "Groceries"

	e2eSalaryDesc     = "e2e salary"
	e2eRSUDesc        = "e2e rsu"
	e2eElsewhereDesc  = "e2e own elsewhere"
	e2eTransferDesc   = "e2e bank transfer"
	e2eGroceriesDesc  = "e2e groceries"
	e2eLateGroDesc    = "e2e late groceries"
	e2eSalaryCents    = int64(300000)
	e2eRSUCents       = int64(150000)
	e2eTransferCents  = int64(-5000)
	e2eGroceriesCents = int64(-10000)
	e2eLateGroCents   = int64(-4000)

	e2eReasonBankTransfers = "bank_transfers"
	e2eReasonElsewhere     = "own_account_elsewhere"
	e2eOverrideGroceries   = "Groceries"
	e2eMonthLayout         = "2006-01"
	e2eDateLayout          = time.DateOnly
	e2eBRTOffsetSecs       = -3 * 60 * 60
	e2ePollTimeout         = 15 * time.Second
	e2ePollEvery           = 20 * time.Millisecond
	e2eJobSource           = "pluggy_accounts"
	e2eJobCompleted        = "completed"
	e2eJobRunning          = "running"
	e2ePatchFmt            = `{"category":%q}`
	e2eOffsetPatch         = `{"month_offset":1}`
	e2eSnapshotSQL         = `SELECT transaction_id || '|' || COALESCE(category,'') || '|' || COALESCE(CAST(month_offset AS TEXT),'') || '|' || COALESCE(kind,'') || '|' || COALESCE(CAST(reviewed AS TEXT),'') FROM transaction_overrides ORDER BY transaction_id`
	e2eMapSQL              = `INSERT INTO cashflow_category_map(pluggy_category_id, class, owner_category) VALUES (?, ?, ?)`
)

var e2eBRT = time.FixedZone("BRT", e2eBRTOffsetSecs)

type e2eFixture struct {
	t     *testing.T
	db    *sql.DB
	fake  *testfixture.FakePluggy
	h     http.Handler
	cur   time.Time
	m1    time.Time
	m2    time.Time
	lastM time.Time
}

func newCashflowE2E(t *testing.T) *e2eFixture {
	t.Helper()
	now := time.Now().In(e2eBRT)
	cur := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, e2eBRT)
	e := &e2eFixture{t: t, db: newTestDB(t), cur: cur, m1: cur.AddDate(0, -1, 0), m2: cur.AddDate(0, -2, 0)}
	e.lastM = cur.AddDate(0, 0, -1)

	e.fake = testfixture.NewFakePluggy(t)
	e.fake.SetItems(map[string]string{e2eItemID: fmt.Sprintf(`{"id":%q,"status":"UPDATED"}`, e2eItemID)})
	e.fake.SetAccounts(e2eItemID, fmt.Sprintf(`{"id":%q,"type":"BANK","subtype":"CHECKING_ACCOUNT","name":"Conta Fake","currencyCode":"BRL","balance":1000.5,"taxNumber":%q}`, e2eBankID, e2eBankTaxNumber))
	e.fake.SetTransactions(e2eBankID, e.transactions()...)

	cfg := config.Config{
		DefaultUserID:      1,
		AuthJWTSecret:      testJWTSecret,
		AuthJWTExpiry:      time.Hour,
		CORSOrigins:        []string{"http://localhost:3000"},
		PluggyBaseURL:      e.fake.URL(),
		PluggyClientID:     testfixture.FakePluggyClientID,
		PluggyClientSecret: testfixture.FakePluggyClientSecret,
		PluggyItemIDs:      []string{e2eItemID},
		Cashflow: config.CashflowConfig{
			SalaryISPBs:        []string{e2eSalaryISPB},
			ProviderCompanyIDs: []string{e2eProviderCompany},
			ProviderISPBs:      []string{e2eProviderISPB},
			ConnectedISPBs:     []string{e2eConnectedISPB},
		},
	}
	e.h = New(services.New(e.db, cfg), cfg)

	for _, m := range []struct{ cat, class, owner string }{
		{e2eSalaryCat, e2eSalaryClass, ""},
		{e2eGroceriesCat, e2eSpendingClass, e2eGroceriesName},
		{e2eTransferCat, e2eGenericClass, ""},
	} {
		if _, err := e.db.Exec(e2eMapSQL, m.cat, m.class, m.owner); err != nil {
			t.Fatalf("insert category map: %v", err)
		}
	}
	return e
}

func (e *e2eFixture) transactions() []string {
	e.t.Helper()
	day := func(d time.Time) string { return d.Format(e2eDateLayout) }
	specs := []testfixture.PluggyTxInput{
		{ID: "tx-e2e-salary", Date: day(e.m2.AddDate(0, 0, 4)), Type: "CREDIT", Amount: 3000, CategoryID: e2eSalaryCat, Description: e2eSalaryDesc, PayerDocument: e2eBankTaxNumber, PayerISPB: e2eSalaryISPB},
		{ID: "tx-e2e-rsu", Date: day(e.m2.AddDate(0, 0, 9)), Type: "CREDIT", Amount: 1500, Description: e2eRSUDesc, PayerDocument: e2eProviderCompany},
		{ID: "tx-e2e-elsewhere", Date: day(e.m2.AddDate(0, 0, 14)), Type: "CREDIT", Amount: 200, Description: e2eElsewhereDesc, PayerDocument: e2eBankTaxNumber, PayerISPB: e2eElsewhereISPB},
		{ID: "tx-e2e-transfer", Date: day(e.m2.AddDate(0, 0, 16)), Type: "DEBIT", Amount: -50, CategoryID: e2eTransferCat, Description: e2eTransferDesc},
		{ID: "tx-e2e-groceries", Date: day(e.m2.AddDate(0, 0, 11)), Type: "DEBIT", Amount: -100, CategoryID: e2eGroceriesCat, Description: e2eGroceriesDesc},
		{ID: "tx-e2e-late-groceries", Date: day(e.lastM), Type: "DEBIT", Amount: -40, CategoryID: e2eGroceriesCat, Description: e2eLateGroDesc},
	}
	out := make([]string, 0, len(specs))
	for _, s := range specs {
		body, err := testfixture.FullPluggyTransaction(e.t, s)
		if err != nil {
			e.t.Fatalf("build transaction %s: %v", s.ID, err)
		}
		out = append(out, body)
	}
	return out
}

// sync starts the accounts job and polls the latest job row until it leaves
// "running". The job must complete.
func (e *e2eFixture) sync() {
	e.t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, accTriggerRoute, nil)
	addAuthCookie(e.t, req)
	e.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		e.t.Fatalf("trigger status = %d, want 202: %s", rec.Code, rec.Body.String())
	}
	deadline := time.Now().Add(e2ePollTimeout)
	for {
		job := e.latestJob()
		if job.Status != e2eJobRunning {
			if job.Status != e2eJobCompleted {
				e.t.Fatalf("job %d status = %q detail %q, want completed", job.ID, job.Status, job.Detail)
			}
			return
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("job %d still running after %s", job.ID, e2ePollTimeout)
		}
		time.Sleep(e2ePollEvery)
	}
}

func (e *e2eFixture) latestJob() models.ImportJobResponse {
	e.t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/portfolio/import-jobs/latest?source="+e2eJobSource, nil)
	addAuthCookie(e.t, req)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		e.t.Fatalf("latest job status = %d: %s", rec.Code, rec.Body.String())
	}
	return mustDecodeJSON[models.ImportJobResponse](e.t, rec.Body)
}

func (e *e2eFixture) get(path string) *httptest.ResponseRecorder {
	e.t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	addAuthCookie(e.t, req)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		e.t.Fatalf("GET %s status = %d: %s", path, rec.Code, rec.Body.String())
	}
	return rec
}

func (e *e2eFixture) patch(id, body string) models.CashflowTransaction {
	e.t.Helper()
	req := httptest.NewRequest(http.MethodPatch, "/transactions/"+id+"/override", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	addAuthCookie(e.t, req)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		e.t.Fatalf("PATCH %s %s status = %d: %s", id, body, rec.Code, rec.Body.String())
	}
	return mustDecodeJSON[models.CashflowTransaction](e.t, rec.Body)
}

func (e *e2eFixture) summary() models.CashflowSummary {
	e.t.Helper()
	return mustDecodeJSON[models.CashflowSummary](e.t, e.get("/cashflow/summary").Body)
}

func (e *e2eFixture) txIDByDescription(desc string) string {
	e.t.Helper()
	page := mustDecodeJSON[models.CashflowTransactionsPage](e.t, e.get("/cashflow/transactions").Body)
	for _, item := range page.Items {
		if strings.HasSuffix(item.Description, desc) {
			return item.ID
		}
	}
	e.t.Fatalf("no transaction with description %q in /cashflow/transactions", desc)
	return ""
}

func (e *e2eFixture) txCategory(id string) string {
	e.t.Helper()
	page := mustDecodeJSON[models.CashflowTransactionsPage](e.t, e.get("/cashflow/transactions").Body)
	for _, item := range page.Items {
		if item.ID == id {
			return item.Category
		}
	}
	e.t.Fatalf("transaction %s missing from /cashflow/transactions", id)
	return ""
}

func (e *e2eFixture) snapshot() string {
	e.t.Helper()
	rows, err := e.db.Query(e2eSnapshotSQL)
	if err != nil {
		e.t.Fatalf("snapshot overrides: %v", err)
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			e.t.Fatalf("scan override: %v", err)
		}
		lines = append(lines, line)
	}
	if err := rows.Err(); err != nil {
		e.t.Fatalf("iterate overrides: %v", err)
	}
	return strings.Join(lines, "\n")
}

func e2eMonth(t *testing.T, s models.CashflowSummary, key string) models.CashflowMonth {
	t.Helper()
	for _, m := range s.Months {
		if m.Month == key {
			return m
		}
	}
	t.Fatalf("month %s missing from summary", key)
	return models.CashflowMonth{}
}

// checkInvariants asserts what must hold after every sync and override: the
// split identity for each month, category sums equal to spending, and the
// review summary agreeing with the review queue.
func (e *e2eFixture) checkInvariants(s models.CashflowSummary) {
	e.t.Helper()
	for key, review := range s.MonthReview {
		sp := review.Split
		if sum := sp.InvestedNetCents + sp.IntoLiquidityNetCents + sp.LeftInAccountsCents; sum != sp.SurplusCents {
			e.t.Fatalf("month %s split sums to %d, want surplus %d", key, sum, sp.SurplusCents)
		}
	}
	inTrend := map[string]bool{}
	for _, key := range s.Categories.Months {
		inTrend[key] = true
	}
	for _, m := range s.Months {
		if !inTrend[m.Month] {
			continue
		}
		var catSum int64
		for _, c := range s.Categories.Categories {
			for _, cm := range c.Months {
				if cm.Month == m.Month {
					catSum += cm.Cents
				}
			}
		}
		if catSum != m.SpendingCents {
			e.t.Fatalf("month %s category sum = %d, spending = %d", m.Month, catSum, m.SpendingCents)
		}
	}
	queue := mustDecodeJSON[models.CashflowReviewPage](e.t, e.get("/cashflow/review?page_size=200").Body)
	if queue.Total != s.Review.Total {
		e.t.Fatalf("review queue total = %d, summary total = %d", queue.Total, s.Review.Total)
	}
	counts := map[string]int{}
	for _, item := range queue.Items {
		counts[item.Reason]++
	}
	for reason, n := range s.Review.ByReason {
		if counts[reason] != n {
			e.t.Fatalf("review reason %s: queue has %d, summary has %d", reason, counts[reason], n)
		}
	}
}

func TestCashflowEndToEndSyncOverridesResync(t *testing.T) {
	e := newCashflowE2E(t)
	m1Key, m2Key := e.m1.Format(e2eMonthLayout), e.m2.Format(e2eMonthLayout)
	curKey := e.cur.Format(e2eMonthLayout)

	// 1) two syncs; the second must not change anything.
	e.sync()
	e.sync()
	s := e.summary()
	e.checkInvariants(s)
	m2 := e2eMonth(t, s, m2Key)
	if m2.SalaryCents != e2eSalaryCents || m2.RSUCents != e2eRSUCents || m2.OtherIncomeCents != 0 {
		t.Fatalf("month %s income salary=%d rsu=%d other=%d, want %d %d 0", m2Key, m2.SalaryCents, m2.RSUCents, m2.OtherIncomeCents, e2eSalaryCents, e2eRSUCents)
	}
	if got := s.Review.ByReason[e2eReasonElsewhere]; got != 1 {
		t.Fatalf("review %s = %d, want 1", e2eReasonElsewhere, got)
	}
	if got := s.Review.ByReason[e2eReasonBankTransfers]; got != 1 {
		t.Fatalf("review %s = %d, want 1", e2eReasonBankTransfers, got)
	}
	reviewBefore := s.Review.Total
	// A flagged transfer debit already counts as spending (as Uncategorized) until it is reviewed.
	if m2.SpendingCents != -(e2eGroceriesCents + e2eTransferCents) {
		t.Fatalf("month %s spending = %d, want %d", m2Key, m2.SpendingCents, -(e2eGroceriesCents + e2eTransferCents))
	}
	sumBefore := spendingTotal(s)

	// 2) overrides: reclassify the transfer, move the late groceries forward.
	transferID := e.txIDByDescription(e2eTransferDesc)
	lateID := e.txIDByDescription(e2eLateGroDesc)
	e.patch(transferID, fmt.Sprintf(e2ePatchFmt, e2eOverrideGroceries))
	moved := e.patch(lateID, e2eOffsetPatch)
	if moved.EffectiveMonth != curKey {
		t.Fatalf("offset row effective month = %q, want %q", moved.EffectiveMonth, curKey)
	}
	s = e.summary()
	if got := s.Review.ByReason[e2eReasonBankTransfers]; got != 0 {
		t.Fatalf("after reclass, review %s = %d, want 0", e2eReasonBankTransfers, got)
	}
	snapBefore := e.snapshot()
	if got := e.txCategory(transferID); got != e2eOverrideGroceries {
		t.Fatalf("transfer row category = %q, want %q", got, e2eOverrideGroceries)
	}

	// 3) sync again: overrides must survive and the queue must not change.
	e.sync()
	s = e.summary()
	e.checkInvariants(s)
	if got := s.Review.Total; got != reviewBefore-1 {
		t.Fatalf("review total = %d, want %d (one row left the queue)", got, reviewBefore-1)
	}
	m1 := e2eMonth(t, s, m1Key)
	m2 = e2eMonth(t, s, m2Key)
	cur := e2eMonth(t, s, curKey)
	if m2.SpendingCents != -(e2eGroceriesCents + e2eTransferCents) {
		t.Fatalf("month %s spending = %d, want %d", m2Key, m2.SpendingCents, -(e2eGroceriesCents + e2eTransferCents))
	}
	if m1.SpendingCents != 0 {
		t.Fatalf("month %s spending = %d, want 0 after offset", m1Key, m1.SpendingCents)
	}
	if cur.SpendingCents != -e2eLateGroCents {
		t.Fatalf("month %s spending = %d, want %d after offset", curKey, cur.SpendingCents, -e2eLateGroCents)
	}
	// The reclass and the offset each move money between buckets or months but never change the total.
	if got := spendingTotal(s); got != sumBefore {
		t.Fatalf("spending total = %d, want unchanged %d", got, sumBefore)
	}

	// 4) the override rows are the same before and after the sync.
	if snapAfter := e.snapshot(); snapAfter != snapBefore {
		t.Fatalf("override rows changed across sync:\nbefore:\n%s\nafter:\n%s", snapBefore, snapAfter)
	}
}

func spendingTotal(s models.CashflowSummary) int64 {
	var total int64
	for _, m := range s.Months {
		total += m.SpendingCents
	}
	return total
}
