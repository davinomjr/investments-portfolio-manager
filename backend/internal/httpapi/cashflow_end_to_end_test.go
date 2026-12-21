package httpapi

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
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

	e2eGroceriesName     = "Groceries"
	e2eUncategorizedName = "Uncategorized"
	e2eSalaryName        = "Salary"
	e2eRSUName           = "RSU"

	e2eIDSalary    = "tx-e2e-salary"
	e2eIDRSU       = "tx-e2e-rsu"
	e2eIDElsewhere = "tx-e2e-elsewhere"
	e2eIDTransfer  = "tx-e2e-transfer"
	e2eIDGroceries = "tx-e2e-groceries"
	e2eIDLate      = "tx-e2e-late-groceries"
	e2eIDAnchor    = "tx-e2e-anchor"
	e2eDescAnchor  = "e2e history anchor"
	e2eAnchorCents = int64(-100)

	e2eDescSalary    = "e2e salary"
	e2eDescRSU       = "e2e rsu"
	e2eDescElsewhere = "e2e own elsewhere"
	e2eDescTransfer  = "e2e bank transfer"
	e2eDescGroceries = "e2e groceries"
	e2eDescLate      = "e2e late groceries"

	e2eSalaryCents    = int64(300000)
	e2eRSUCents       = int64(150000)
	e2eElsewhereCents = int64(20000)
	e2eTransferCents  = int64(-5000)
	e2eGroceriesCents = int64(-10000)
	e2eLateGroCents   = int64(-4000)

	e2eTxCredit = "CREDIT"
	e2eTxDebit  = "DEBIT"

	e2eBucketIncome     = "income"
	e2eBucketSpending   = "spending"
	e2eBucketNotCounted = "not_counted_yet"

	e2eReasonBankTransfers = "bank_transfers"
	e2eReasonElsewhere     = "own_account_elsewhere"
	e2eReviewPageSize      = "200"

	e2ePathSummary       = "/cashflow/summary"
	e2ePathTransactions  = "/cashflow/transactions"
	e2ePathReview        = "/cashflow/review"
	e2ePathJobsLatest    = "/portfolio/import-jobs/latest"
	e2ePathSync          = "/portfolio/import-pluggy-accounts"
	e2ePathOverrideFmt   = "/transactions/%s/override"
	e2ePathPluggyTxs     = "/v2/transactions"
	e2eParamMonth        = "month"
	e2eParamPageSize     = "page_size"
	e2eStatusKey         = "status"
	e2eSnapshotSQL       = `SELECT * FROM transaction_overrides ORDER BY transaction_id`
	e2eReviewedSQL       = `SELECT reviewed FROM transaction_overrides WHERE transaction_id = ?`
	e2eJobSQL            = `SELECT status, COALESCE(detail,'') FROM import_jobs WHERE id = ?`
	e2eStampHistorySQL   = `UPDATE accounts SET history_first_complete_at = ? WHERE id = ?`
	e2eHistoryStamp      = "2000-01-01T00:00:00Z"
	e2eMapSQL            = `INSERT INTO cashflow_category_map(pluggy_category_id, class, owner_category) VALUES (?, ?, ?)`
	e2eJobSource         = "pluggy_accounts"
	e2eJobRunning        = "running"
	e2eJobCompleted      = "completed"
	e2ePollTimeout       = 15 * time.Second
	e2ePollEvery         = 20 * time.Millisecond
	e2eMonthLayout       = "2006-01"
	e2eDateLayout        = time.DateOnly
	e2eBRTOffsetSecs     = -3 * 60 * 60
	e2eCentsPerUnit      = 100.0
	e2eOffsetMonths      = 1
	e2eOffsetPatch       = `{"month_offset":1}`
	e2eCategoryPatchFmt  = `{"category":%q}`
	e2eGroceryPayDaysOff = 11
)

var e2eBRT = time.FixedZone("BRT", e2eBRTOffsetSecs)

// e2eTx is one fake Pluggy transaction plus its expected cash effect.
type e2eTx struct {
	id, desc, typ, category, payerDoc, payerISPB string
	cents                                        int64
	date                                         time.Time
}

type e2eFixture struct {
	t     *testing.T
	db    *sql.DB
	fake  *testfixture.FakePluggy
	h     http.Handler
	cur   time.Time
	m1    time.Time
	m2    time.Time
	rows  []e2eTx
	mKeys []string
}

func newCashflowE2E(t *testing.T) *e2eFixture {
	t.Helper()
	now := time.Now().In(e2eBRT)
	cur := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, e2eBRT)
	e := &e2eFixture{t: t, db: newTestDB(t), cur: cur, m1: cur.AddDate(0, -1, 0), m2: cur.AddDate(0, -2, 0)}
	lastM := cur.AddDate(0, 0, -1)
	e.rows = []e2eTx{
		{id: e2eIDSalary, desc: e2eDescSalary, typ: e2eTxCredit, category: e2eSalaryCat, payerDoc: e2eBankTaxNumber, payerISPB: e2eSalaryISPB, cents: e2eSalaryCents, date: e.m2.AddDate(0, 0, 4)},
		{id: e2eIDRSU, desc: e2eDescRSU, typ: e2eTxCredit, payerDoc: e2eProviderCompany, cents: e2eRSUCents, date: e.m2.AddDate(0, 0, 9)},
		{id: e2eIDElsewhere, desc: e2eDescElsewhere, typ: e2eTxCredit, payerDoc: e2eBankTaxNumber, payerISPB: e2eElsewhereISPB, cents: e2eElsewhereCents, date: e.m2.AddDate(0, 0, 14)},
		{id: e2eIDTransfer, desc: e2eDescTransfer, typ: e2eTxDebit, category: e2eTransferCat, cents: e2eTransferCents, date: e.m2.AddDate(0, 0, 16)},
		{id: e2eIDGroceries, desc: e2eDescGroceries, typ: e2eTxDebit, category: e2eGroceriesCat, cents: e2eGroceriesCents, date: e.m2.AddDate(0, 0, e2eGroceryPayDaysOff)},
		{id: e2eIDLate, desc: e2eDescLate, typ: e2eTxDebit, category: e2eGroceriesCat, cents: e2eLateGroCents, date: lastM},
		// Starts the account's history on the first of its month, so the
		// asserted months are full; the first real row is mid-month.
		{id: e2eIDAnchor, desc: e2eDescAnchor, typ: e2eTxDebit, category: e2eGroceriesCat, cents: e2eAnchorCents, date: e.cur.AddDate(0, -3, 0)},
	}

	e.fake = testfixture.NewFakePluggy(t)
	e.fake.SetItems(map[string]string{e2eItemID: fmt.Sprintf(`{"id":%q,"status":"UPDATED"}`, e2eItemID)})
	e.fake.SetAccounts(e2eItemID, fmt.Sprintf(`{"id":%q,"type":"BANK","subtype":"CHECKING_ACCOUNT","name":"Conta Fake","currencyCode":"BRL","balance":1000.5,"taxNumber":%q}`, e2eBankID, e2eBankTaxNumber))
	e.fake.SetTransactions(e2eBankID, e.pluggyBodies()...)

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

func (e *e2eFixture) pluggyBodies() []string {
	e.t.Helper()
	out := make([]string, 0, len(e.rows))
	for _, r := range e.rows {
		typ := r.typ
		body, err := testfixture.FullPluggyTransaction(e.t, testfixture.PluggyTxInput{
			ID: r.id, Date: r.date.Format(e2eDateLayout), Type: typ,
			Amount: float64(r.cents) / e2eCentsPerUnit, CategoryID: r.category, Description: r.desc,
			PayerDocument: r.payerDoc, PayerISPB: r.payerISPB,
		})
		if err != nil {
			e.t.Fatalf("build transaction %s: %v", r.id, err)
		}
		out = append(out, body)
	}
	return out
}

// rowMonth is the effective month of a fixture row before any override.
func (e *e2eFixture) rowMonth(r e2eTx, moved bool) string {
	if moved && r.id == e2eIDLate {
		return e.cur.Format(e2eMonthLayout)
	}
	return r.date.Format(e2eMonthLayout)
}

// rawSums is the fixture's own cash effect per effective month, and the ids in it.
func (e *e2eFixture) rawSums(moved bool) (map[string]int64, map[string]bool) {
	sums := map[string]int64{}
	ids := map[string]bool{}
	for _, r := range e.rows {
		sums[e.rowMonth(r, moved)] += r.cents
		ids[r.id] = true
	}
	return sums, ids
}

// sync starts the accounts job, then polls the job row by the id the 202
// returned until it leaves "running". It also checks the Pluggy transactions
// endpoint was called.
func (e *e2eFixture) sync() {
	e.t.Helper()
	before := e.fake.Requests(e2ePathPluggyTxs)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, e2ePathSync, nil)
	addAuthCookie(e.t, req)
	e.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		e.t.Fatalf("trigger status = %d, want 202: %s", rec.Code, rec.Body.String())
	}
	job := mustDecodeJSON[models.ImportJobResponse](e.t, rec.Body)
	deadline := time.Now().Add(e2ePollTimeout)
	for {
		var status, detail string
		if err := e.db.QueryRow(e2eJobSQL, job.ID).Scan(&status, &detail); err != nil {
			e.t.Fatalf("load job %d: %v", job.ID, err)
		}
		if status != e2eJobRunning {
			if status != e2eJobCompleted {
				e.t.Fatalf("job %d status = %q detail %q, want completed", job.ID, status, detail)
			}
			break
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("job %d still running after %s", job.ID, e2ePollTimeout)
		}
		time.Sleep(e2ePollEvery)
	}
	if after := e.fake.Requests(e2ePathPluggyTxs); after <= before {
		e.t.Fatalf("pluggy transactions requests = %d after sync, was %d: sync did not fetch", after, before)
	}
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
	req := httptest.NewRequest(http.MethodPatch, fmt.Sprintf(e2ePathOverrideFmt, id), strings.NewReader(body))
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
	return mustDecodeJSON[models.CashflowSummary](e.t, e.get(e2ePathSummary).Body)
}

// summaryWithoutStatus is the summary as JSON with the status block removed,
// so timestamps in it cannot make two identical summaries differ.
func (e *e2eFixture) summaryWithoutStatus() string {
	e.t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(e.get(e2ePathSummary).Body.Bytes(), &m); err != nil {
		e.t.Fatalf("decode summary: %v", err)
	}
	delete(m, e2eStatusKey)
	out, err := json.Marshal(m)
	if err != nil {
		e.t.Fatalf("encode summary: %v", err)
	}
	return string(out)
}

// txPage returns the transactions endpoint for one effective month, or all months when month is "".
func (e *e2eFixture) txPage(month string) []models.CashflowTransaction {
	e.t.Helper()
	path := e2ePathTransactions + "?" + e2eParamPageSize + "=" + e2eReviewPageSize
	if month != "" {
		path += "&" + e2eParamMonth + "=" + month
	}
	return mustDecodeJSON[models.CashflowTransactionsPage](e.t, e.get(path).Body).Items
}

func (e *e2eFixture) txIDByDescription(desc string) string {
	e.t.Helper()
	for _, item := range e.txPage("") {
		if strings.HasSuffix(item.Description, desc) {
			return item.ID
		}
	}
	e.t.Fatalf("no transaction with description %q in /cashflow/transactions", desc)
	return ""
}

func (e *e2eFixture) txCategory(id string) string {
	e.t.Helper()
	for _, item := range e.txPage("") {
		if item.ID == id {
			return item.Category
		}
	}
	e.t.Fatalf("transaction %s missing from /cashflow/transactions", id)
	return ""
}

func (e *e2eFixture) reviewQueue() models.CashflowReviewPage {
	e.t.Helper()
	return mustDecodeJSON[models.CashflowReviewPage](e.t, e.get(e2ePathReview+"?"+e2eParamPageSize+"="+e2eReviewPageSize).Body)
}

func (e *e2eFixture) reviewedFlag(id string) int64 {
	e.t.Helper()
	var v sql.NullInt64
	if err := e.db.QueryRow(e2eReviewedSQL, id).Scan(&v); err != nil {
		e.t.Fatalf("reviewed flag for %s: %v", id, err)
	}
	return v.Int64
}

// snapshot is every override row with every column, updated_at included.
func (e *e2eFixture) snapshot() string {
	e.t.Helper()
	rows, err := e.db.Query(e2eSnapshotSQL)
	if err != nil {
		e.t.Fatalf("snapshot overrides: %v", err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		e.t.Fatalf("snapshot columns: %v", err)
	}
	var lines []string
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			e.t.Fatalf("scan override: %v", err)
		}
		parts := make([]string, len(cols))
		for i, c := range cols {
			v := vals[i]
			if b, ok := v.([]byte); ok {
				v = string(b)
			}
			parts[i] = fmt.Sprintf("%s=%v", c, v)
		}
		lines = append(lines, strings.Join(parts, ";"))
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

// e2eCategoryCents is the summary's category cents for one month. The month
// must be covered by the categories block.
func e2eCategoryCents(t *testing.T, s models.CashflowSummary, name, key string) int64 {
	t.Helper()
	covered := false
	for _, k := range s.Categories.Months {
		if k == key {
			covered = true
		}
	}
	if !covered {
		t.Fatalf("categories block does not cover month %s", key)
	}
	for _, c := range s.Categories.Categories {
		if c.Category != name {
			continue
		}
		for _, cm := range c.Months {
			if cm.Month == key {
				return cm.Cents
			}
		}
	}
	return 0
}

// checkInvariants asserts what must hold after every sync and override. It
// reads the transactions endpoint per month, so every summary month is covered.
func (e *e2eFixture) checkInvariants(s models.CashflowSummary, moved bool) {
	e.t.Helper()
	for key, review := range s.MonthReview {
		sp := review.Split
		if sum := sp.InvestedNetCents + sp.IntoLiquidityNetCents + sp.LeftInAccountsCents; sum != sp.SurplusCents {
			e.t.Fatalf("month %s split sums to %d, want surplus %d", key, sum, sp.SurplusCents)
		}
	}

	rawSums, rawIDs := e.rawSums(moved)
	seen := map[string]int{}
	inTrend := map[string]bool{}
	for _, k := range s.Categories.Months {
		inTrend[k] = true
	}
	for _, m := range s.Months {
		var conservation int64
		var spendingRows int64
		for _, item := range e.txPage(m.Month) {
			if item.EffectiveMonth != m.Month {
				e.t.Fatalf("row %s effective month %q listed under %s", item.ID, item.EffectiveMonth, m.Month)
			}
			conservation += item.Cents
			seen[item.ID]++
			if item.Bucket == e2eBucketSpending {
				spendingRows += item.Cents
			}
		}
		if conservation != rawSums[m.Month] {
			e.t.Fatalf("month %s endpoint cents sum = %d, fixture raw = %d", m.Month, conservation, rawSums[m.Month])
		}
		if -spendingRows != m.SpendingCents {
			e.t.Fatalf("month %s spending = %d, spending-bucket rows sum to %d", m.Month, m.SpendingCents, -spendingRows)
		}
		if inTrend[m.Month] {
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
	}
	if len(seen) != len(rawIDs) {
		e.t.Fatalf("listed ids = %d, fixture ids = %d", len(seen), len(rawIDs))
	}
	for id := range rawIDs {
		if seen[id] != 1 {
			e.t.Fatalf("fixture id %s listed %d times, want once", id, seen[id])
		}
	}

	queue := e.reviewQueue()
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
	for reason, n := range counts {
		if s.Review.ByReason[reason] != n {
			e.t.Fatalf("review reason %s: queue has %d, summary has %d", reason, n, s.Review.ByReason[reason])
		}
	}
}

func TestCashflowEndToEndSyncOverridesResync(t *testing.T) {
	e := newCashflowE2E(t)
	m1Key, m2Key := e.m1.Format(e2eMonthLayout), e.m2.Format(e2eMonthLayout)
	curKey := e.cur.Format(e2eMonthLayout)

	// 1) two syncs; the second must not change the summary. The first sync
	// stamps history_first_complete_at with the real clock, which leaves no
	// past month full. The fixture moves that stamp back so the asserted
	// months are full; the sync keeps the earliest stamp it finds.
	e.sync()
	if _, err := e.db.Exec(e2eStampHistorySQL, e2eHistoryStamp, e2eBankID); err != nil {
		t.Fatalf("set history_first_complete_at: %v", err)
	}
	summaryAfterSync1 := e.summaryWithoutStatus()
	e.sync()
	if got := e.summaryWithoutStatus(); got != summaryAfterSync1 {
		t.Fatalf("summary changed on the second identical sync")
	}
	s := e.summary()
	e.checkInvariants(s, false)
	m2 := e2eMonth(t, s, m2Key)
	if m2.SalaryCents != e2eSalaryCents || m2.RSUCents != e2eRSUCents || m2.OtherIncomeCents != 0 {
		t.Fatalf("month %s income salary=%d rsu=%d other=%d, want %d %d 0", m2Key, m2.SalaryCents, m2.RSUCents, m2.OtherIncomeCents, e2eSalaryCents, e2eRSUCents)
	}
	if m2.IncomeCents != e2eSalaryCents+e2eRSUCents {
		t.Fatalf("month %s income = %d, want %d (own-elsewhere credit must not count)", m2Key, m2.IncomeCents, e2eSalaryCents+e2eRSUCents)
	}
	for _, r := range e.txPage(m2Key) {
		if r.ID == e2eIDElsewhere && r.Bucket != e2eBucketNotCounted {
			t.Fatalf("own-elsewhere row bucket = %q, want %q", r.Bucket, e2eBucketNotCounted)
		}
	}
	if got := s.Review.ByReason[e2eReasonElsewhere]; got != 1 {
		t.Fatalf("review %s = %d, want 1", e2eReasonElsewhere, got)
	}
	if got := s.Review.ByReason[e2eReasonBankTransfers]; got != 1 {
		t.Fatalf("review %s = %d, want 1", e2eReasonBankTransfers, got)
	}
	queued := map[string]bool{}
	for _, item := range e.reviewQueue().Items {
		queued[item.ID] = true
	}
	if !reflect.DeepEqual(queued, map[string]bool{e2eIDElsewhere: true, e2eIDTransfer: true}) {
		t.Fatalf("queue before overrides = %v, want only the transfer and own-elsewhere rows", queued)
	}
	if got := e2eCategoryCents(t, s, e2eUncategorizedName, m2Key); got != -e2eTransferCents {
		t.Fatalf("Uncategorized %s = %d, want %d before reclass", m2Key, got, -e2eTransferCents)
	}
	if got := e2eCategoryCents(t, s, e2eGroceriesName, m2Key); got != -e2eGroceriesCents {
		t.Fatalf("Groceries %s = %d, want %d before reclass", m2Key, got, -e2eGroceriesCents)
	}
	reviewBefore := s.Review.Total
	sumBefore := spendingTotal(s)
	// 2) overrides: reclassify the transfer, then move the late groceries.
	transferID := e.txIDByDescription(e2eDescTransfer)
	lateID := e.txIDByDescription(e2eDescLate)
	e.patch(transferID, fmt.Sprintf(e2eCategoryPatchFmt, e2eGroceriesName))
	s = e.summary()
	if s.Review.Total != reviewBefore-1 {
		t.Fatalf("review total after category PATCH = %d, want %d", s.Review.Total, reviewBefore-1)
	}
	moved := e.patch(lateID, e2eOffsetPatch)
	if moved.EffectiveMonth != curKey {
		t.Fatalf("offset row effective month = %q, want %q", moved.EffectiveMonth, curKey)
	}
	s = e.summary()
	if s.Review.Total != reviewBefore-1 {
		t.Fatalf("review total after offset PATCH = %d, want unchanged %d", s.Review.Total, reviewBefore-1)
	}
	if got := s.Review.ByReason[e2eReasonBankTransfers]; got != 0 {
		t.Fatalf("after reclass, review %s = %d, want 0", e2eReasonBankTransfers, got)
	}
	snapBefore := e.snapshot()
	if got := e.reviewedFlag(transferID); got != 1 {
		t.Fatalf("transfer override reviewed = %d, want 1", got)
	}
	if got := e.reviewedFlag(lateID); got != 1 {
		t.Fatalf("offset override reviewed = %d, want 1", got)
	}
	if !strings.Contains(snapBefore, "updated_at=") {
		t.Fatalf("snapshot lacks updated_at: %s", snapBefore)
	}
	if got := e.txCategory(transferID); got != e2eGroceriesName {
		t.Fatalf("transfer row category = %q, want %q", got, e2eGroceriesName)
	}

	// 3) sync again: overrides survive, the queue is unchanged, and the
	// reclass moves money between categories but not in total.
	e.sync()
	s = e.summary()
	e.checkInvariants(s, true)
	if got := s.Review.Total; got != reviewBefore-1 {
		t.Fatalf("review total = %d, want %d (one row left the queue)", got, reviewBefore-1)
	}
	m1 := e2eMonth(t, s, m1Key)
	m2 = e2eMonth(t, s, m2Key)
	cur := e2eMonth(t, s, curKey)
	if m2.SpendingCents != -(e2eGroceriesCents + e2eTransferCents) {
		t.Fatalf("month %s spending = %d, want %d", m2Key, m2.SpendingCents, -(e2eGroceriesCents + e2eTransferCents))
	}
	if got := e2eCategoryCents(t, s, e2eGroceriesName, m2Key); got != -(e2eGroceriesCents + e2eTransferCents) {
		t.Fatalf("Groceries %s = %d, want %d after reclass", m2Key, got, -(e2eGroceriesCents + e2eTransferCents))
	}
	if got := e2eCategoryCents(t, s, e2eUncategorizedName, m2Key); got != 0 {
		t.Fatalf("Uncategorized %s = %d, want 0 after reclass", m2Key, got)
	}
	if m1.SpendingCents != 0 {
		t.Fatalf("month %s spending = %d, want 0 after offset", m1Key, m1.SpendingCents)
	}
	if cur.SpendingCents != -e2eLateGroCents {
		t.Fatalf("month %s spending = %d, want %d after offset", curKey, cur.SpendingCents, -e2eLateGroCents)
	}
	if got := spendingTotal(s); got != sumBefore {
		t.Fatalf("spending total = %d, want unchanged %d", got, sumBefore)
	}

	// 4) the override rows are identical before and after the sync.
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
