package services

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
)

// Privacy test for the accounts job (PR 13, Test 11). Fake data only: the
// CPFs are 111.111.111-11, 222.222.222-22, 333.333.333-33 and 444.444.444-44
// (formatted and digits-only). Every scenario runs runPluggyAccountsJob end
// to end and then scans the database, the job outcomes and the captured log
// for every fake CPF. The fake is the accounts job's fake (accountsJobFake)
// behind a recording wrapper, so each scenario can prove that the failure
// it names was really served. No real Pluggy is ever called.

// privacyNewTables are the tables PR 1-11 created or filled. Each must hold
// at least one scanned row in every scenario.
var privacyNewTables = []string{
	"pluggy_items", "accounts", "transactions", "transaction_overrides",
	"credit_card_bills", "fixed_income_lots", "import_jobs",
}

// privacyItemC is a third item, used only by the unhealthy-item scenario.
const privacyItemC = "item-cccc-ef56"

// ---- recording wrapper around the fake ----

// privacyServed is one response the fake served: the request key (the same
// key the fake records, see privacyRequestKey), the status, and whether the
// body carried a fake CPF.
type privacyServed struct {
	key        string
	status     int
	markerBody bool
}

type privacyServedLog struct {
	mu      sync.Mutex
	entries []privacyServed
}

func (l *privacyServedLog) add(e privacyServed) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, e)
}

func (l *privacyServedLog) reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = nil
}

func (l *privacyServedLog) count(match func(privacyServed) bool) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, e := range l.entries {
		if match(e) {
			n++
		}
	}
	return n
}

// privacyEnv is an accountsJobEnv whose server records what the fake served.
type privacyEnv struct {
	*accountsJobEnv
	served *privacyServedLog
}

// newPrivacyEnv mirrors newAccountsJobEnv, but the server wraps the fake: it
// records each response (status and CPF-in-body) before writing it out.
func newPrivacyEnv(t *testing.T, items ...string) *privacyEnv {
	t.Helper()
	fake := newAccountsJobFake()
	served := &privacyServedLog{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := httptest.NewRecorder()
		fake.serve(rec, r)
		served.add(privacyServed{key: privacyRequestKey(r), status: rec.Code, markerBody: privacyHasMarker(rec.Body.String())})
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
	}))
	t.Cleanup(srv.Close)
	svc := newTestServiceWithConfig(t, config.Config{
		DefaultUserID:      1,
		PluggyClientID:     "id",
		PluggyClientSecret: "secret",
		PluggyItemIDs:      items,
		PluggyBaseURL:      srv.URL,
	})
	base := &accountsJobEnv{t: t, svc: svc, fake: fake, clock: accJobClockStart}
	svc.now = func() time.Time { return base.clock }
	return &privacyEnv{accountsJobEnv: base, served: served}
}

// privacyRequestKey names a request the way the fake records it.
func privacyRequestKey(r *http.Request) string {
	query := r.URL.Query()
	switch {
	case r.URL.Path == "/auth":
		return "auth"
	case strings.HasPrefix(r.URL.Path, "/items/"):
		return "items:" + strings.TrimPrefix(r.URL.Path, "/items/")
	case r.URL.Path == "/accounts":
		return "accounts:" + query.Get("itemId")
	case r.URL.Path == "/identity":
		return "identity:" + query.Get("itemId")
	case r.URL.Path == "/v2/transactions":
		return "tx:" + query.Get("accountId") + ":" + query.Get("cursor")
	case r.URL.Path == "/bills":
		return "bills:" + query.Get("accountId")
	}
	return "other:" + r.URL.Path
}

// privacyHasMarker reports whether text carries any fake CPF (formatted,
// digits-only, or the generic shapes).
func privacyHasMarker(text string) bool {
	for _, needle := range privacyNeedles() {
		if needle.match(text) {
			return true
		}
	}
	return false
}

// ---- fake Pluggy world ----

// privacyAccount is one fake account. Bank accounts carry a taxNumber; the
// card is a CREDIT account with bills.
type privacyAccount struct {
	id   string
	card bool
}

var privacyAccounts = []privacyAccount{
	{id: accJobBankA},
	{id: accJobCardA, card: true},
	{id: accJobBankB},
	{id: accJobCardB, card: true},
}

// privacyTxTemplate is one fake transaction. desc and raw are the
// description and descriptionRaw Pluggy sends; expDesc and expRaw are the
// exact stored values after the mapping masks them (D5). payer and receiver
// are the paymentData documentNumber values. Together the templates put own
// and third-party CPFs, formatted and bare, into descriptions and payment
// documents, and include one card transaction.
type privacyTxTemplate struct {
	suffix   string
	cardOnly bool
	date     string
	status   string
	typ      string
	amount   string
	desc     string
	raw      string
	expDesc  string
	expRaw   string
	payer    string
	receiver string
}

var privacyTxTemplates = []privacyTxTemplate{
	{
		suffix: "1", date: "2026-12-05T15:00:00.000Z", status: "POSTED", typ: "DEBIT", amount: "-10.5",
		desc:    "PIX enviado 111.111.111-11 para 22222222222",
		raw:     "PIX 11111111111 ref 222.222.222-22",
		expDesc: "PIX enviado ***.***.***-** para ***********",
		expRaw:  "PIX *********** ref ***.***.***-**",
		payer:   "111.111.111-11", receiver: "22222222222",
	},
	{
		suffix: "2", date: "2026-12-16T15:00:00.000Z", status: "PENDING", typ: "CREDIT", amount: "42.25",
		desc:    "PIX recebido 33333333333 de 444.444.444-44",
		raw:     "333.333.333-33",
		expDesc: "PIX recebido *********** de ***.***.***-**",
		expRaw:  "***.***.***-**",
		payer:   "33333333333", receiver: "11111111111",
	},
	{
		suffix: "3", cardOnly: true, date: "2026-12-10T15:00:00.000Z", status: "POSTED", typ: "DEBIT", amount: "25.5",
		desc:    "COMPRA LOJA 444.444.444-44 cartao 11111111111",
		raw:     "COMPRA 44444444444 ref 111.111.111-11",
		expDesc: "COMPRA LOJA ***.***.***-** cartao ***********",
		expRaw:  "COMPRA *********** ref ***.***.***-**",
		payer:   "444.444.444-44", receiver: "111.111.111-11",
	},
}

// Failure selectors for privacyWorld.fail. Each names one endpoint that
// answers 500 with privacyFailBody.
const (
	privacyFailNone         = ""
	privacyFailTransactions = "transactions"
	privacyFailBills        = "bills"
	privacyFailItems        = "items"
	privacyFailAccounts     = "accounts"
	privacyFailAuth         = "auth"
	privacyFailIdentity     = "identity"
)

// privacyFailBody is the 500 body of every failing endpoint. It echoes fake
// formatted and bare CPFs, own and third party.
const privacyFailBody = `{"detail":"fake echo 111.111.111-11 22222222222 333.333.333-33 44444444444"}`

// privacyWorld selects one fake Pluggy. noTaxNumber leaves the banks without
// taxNumber, so /identity is the only own-document source. fail names the
// endpoint that answers 500. unhealthyItemC makes privacyItemC answer 200
// with an unhealthy status.
type privacyWorld struct {
	noTaxNumber    bool
	fail           string
	unhealthyItemC bool
}

// beginPrivacyScenario starts one scenario on env: a fresh log capture, a
// reset fake and recording log, the lot and override writes, and the
// import_jobs high-water mark, so this scenario's job rows can be told apart
// from earlier scenarios' rows.
func beginPrivacyScenario(t *testing.T, env *privacyEnv, world privacyWorld) privacyScenario {
	t.Helper()
	logs := captureStandardLog(t)
	env.served.reset()
	setPrivacyWorld(env, world)
	writePrivacyLotsAndOverride(t, env)
	return privacyScenario{env: env, logs: logs, sinceJobID: maxImportJobID(t, env.svc.DB)}
}

// setPrivacyWorld resets the fake to the given world. Every map is replaced,
// so one database can run several worlds in turn.
func setPrivacyWorld(e *privacyEnv, world privacyWorld) {
	e.t.Helper()
	e.fake.configure(func(f *accountsJobFake) {
		resetAccountsJobFake(f)
		f.itemBody[accJobItemA] = privacyItemJSON(accJobItemA, "UPDATED", "SUCCESS")
		f.itemBody[accJobItemB] = privacyItemJSON(accJobItemB, "UPDATED", "SUCCESS")
		if world.unhealthyItemC {
			f.itemBody[privacyItemC] = privacyItemJSON(privacyItemC, "LOGIN_ERROR", "ERROR")
		}

		// Bank A carries the formatted own CPF, bank B the bare variant.
		bankATax, bankBTax := "111.111.111-11", "11111111111"
		identityDoc := "111.111.111-11"
		if world.noTaxNumber {
			bankATax, bankBTax = "", ""
			identityDoc = "11111111111"
		}
		f.accountsBody[accJobItemA] = accountsJobPage(privacyBankJSON(accJobBankA, bankATax), privacyCardJSON(accJobCardA))
		f.accountsBody[accJobItemB] = accountsJobPage(privacyBankJSON(accJobBankB, bankBTax), privacyCardJSON(accJobCardB))
		f.identityBody = fmt.Sprintf(`{"document":%q}`, identityDoc)

		for _, acc := range privacyAccounts {
			f.txPages[acc.id] = map[string]string{"": accountsJobTxPage("", privacyTxJSONs(acc)...)}
		}
		for _, card := range []string{accJobCardA, accJobCardB} {
			f.billsBody[card] = accountsJobBillsPage(privacyBillJSON("bill-"+card+"-1"), privacyBillJSON("bill-"+card+"-2"))
		}
		applyPrivacyFailure(f, world.fail)
	})
}

func resetAccountsJobFake(f *accountsJobFake) {
	f.authStatus = http.StatusOK
	f.authBody = `{"apiKey":"k"}`
	f.itemBody = map[string]string{}
	f.itemStatus = map[string]int{}
	f.accountsBody = map[string]string{}
	f.accountsPages = map[string]map[string]string{}
	f.accountsStatus = map[string]int{}
	f.onAccounts = nil
	f.identityStatus = http.StatusOK
	f.identityBody = `{"document":null}`
	f.txPages = map[string]map[string]string{}
	f.txStatus = map[string]map[string]int{}
	f.billsBody = map[string]string{}
	f.billsStatus = map[string]int{}
	f.requests = nil
}

func applyPrivacyFailure(f *accountsJobFake, fail string) {
	switch fail {
	case privacyFailTransactions:
		// Bank A's first page points at a second page, which fails.
		f.txPages[accJobBankA] = map[string]string{
			"":   accountsJobTxPage("?cursor=p2", privacyTxJSONs(privacyAccount{id: accJobBankA})...),
			"p2": privacyFailBody,
		}
		f.txStatus[accJobBankA] = map[string]int{"p2": http.StatusInternalServerError}
	case privacyFailBills:
		f.billsBody[accJobCardA] = privacyFailBody
		f.billsStatus[accJobCardA] = http.StatusInternalServerError
	case privacyFailItems:
		f.itemBody[accJobItemA] = privacyFailBody
		f.itemStatus[accJobItemA] = http.StatusInternalServerError
	case privacyFailAccounts:
		f.accountsBody[accJobItemA] = privacyFailBody
		f.accountsStatus[accJobItemA] = http.StatusInternalServerError
	case privacyFailAuth:
		f.authBody = privacyFailBody
		f.authStatus = http.StatusInternalServerError
	case privacyFailIdentity:
		f.identityBody = privacyFailBody
		f.identityStatus = http.StatusInternalServerError
	}
}

// privacyItemJSON is an item as Pluggy answers GET /items/{id}. The fields
// the health check reads are real; clientUserId, statusDetail, error and
// parameter are not decoded by the job and carry fake CPFs, so a stored or
// logged copy of the body would reach the scan.
func privacyItemJSON(id, status, execStatus string) string {
	return fmt.Sprintf(`{"id":%q,"status":%q,"executionStatus":%q,"lastUpdatedAt":"2026-12-01T10:00:00Z","consentExpiresAt":null,"nextAutoSyncAt":"2026-12-02T10:00:00Z","connector":{"name":"Fake Connector"},"clientUserId":"user 444.444.444-44","statusDetail":"detail 222.222.222-22","error":{"code":"FAKE_CODE","message":"fake error 333.333.333-33 and 22222222222"},"parameter":{"name":"fake","value":"11111111111"}}`, id, status, execStatus)
}

// privacyBankJSON is a bank account. number and owner carry fake CPFs too:
// the accounts sync must never store or log them.
func privacyBankJSON(id, taxNumber string) string {
	return fmt.Sprintf(`{"id":%q,"type":"BANK","subtype":"CHECKING_ACCOUNT","number":"44444444444","owner":"Titular Fake 333.333.333-33","name":"Conta Fake","marketingName":"Marca Fake","currencyCode":"BRL","balance":1000.5,"taxNumber":%q}`, id, taxNumber)
}

// privacyCardJSON is a credit account with its own fake number and owner.
func privacyCardJSON(id string) string {
	return fmt.Sprintf(`{"id":%q,"type":"CREDIT","subtype":"CREDIT_CARD","number":"22222222222","owner":"Titular Fake 333.333.333-33","name":"Cartao Fake","marketingName":"Cartao Marca Fake","currencyCode":"BRL","balance":-200,"creditData":{"creditLimit":5000,"availableCreditLimit":4800,"balanceDueDate":"2026-12-10T03:00:00.000Z","balanceCloseDate":"2026-12-03T03:00:00.000Z","minimumPayment":50}}`, id)
}

// privacyBillJSON is a bill. The description, statusDetail and payer fields
// are not decoded by the sync and carry fake CPFs.
func privacyBillJSON(id string) string {
	return fmt.Sprintf(`{"id":%q,"dueDate":"2026-12-10T03:00:00.000Z","billClosingDate":"2026-12-03T03:00:00.000Z","totalAmount":500.5,"totalAmountCurrencyCode":"BRL","minimumPaymentAmount":50,"updatedAt":"2026-12-03T12:00:00.000Z","description":"fake bill 111.111.111-11","statusDetail":"fake 22222222222","payer":{"documentNumber":"333.333.333-33"}}`, id)
}

func privacyTxID(accountID string, tpl privacyTxTemplate) string {
	return "tx-" + accountID + "-" + tpl.suffix
}

// privacyTxJSON is one Pluggy transaction. The payer and receiver are sent
// as paymentData documentNumber values; the card template also carries
// creditCardMetadata.
func privacyTxJSON(tpl privacyTxTemplate, id string) string {
	meta := ""
	if tpl.cardOnly {
		meta = `,"creditCardMetadata":{"purchaseDate":"2026-12-02T15:00:00.000Z","billPostDate":"2026-12-10","billForecastDate":"2026-12","installmentNumber":1,"totalInstallments":2,"payeeMCC":"5411","billId":"bill-fake-1"}`
	}
	return fmt.Sprintf(`{"id":%q,"date":%q,"description":%q,"descriptionRaw":%q,"amount":%s,"currencyCode":"BRL","category":"Categoria Fake","categoryId":"cat-fake-1","type":%q,"status":%q,"operationType":"PIX","paymentData":{"paymentMethod":"PIX","payer":{"documentNumber":{"type":"CPF","value":%q}},"receiver":{"documentNumber":{"type":"CPF","value":%q}}}%s,"updatedAt":"2026-12-06T10:00:00Z"}`,
		id, tpl.date, tpl.desc, tpl.raw, tpl.amount, tpl.typ, tpl.status, tpl.payer, tpl.receiver, meta)
}

// privacyTxJSONs returns the transactions one account serves on its first
// page: the card template only on card accounts.
func privacyTxJSONs(acc privacyAccount) []string {
	var out []string
	for _, tpl := range privacyTxTemplates {
		if tpl.cardOnly && !acc.card {
			continue
		}
		out = append(out, privacyTxJSON(tpl, privacyTxID(acc.id, tpl)))
	}
	return out
}

// writePrivacyLotsAndOverride writes one fixed-income lot (so
// fixed_income_lots has a row) and one transaction override (so
// transaction_overrides has a row). The lot's Institution carries a fake CPF
// in a field the lot writer never reads. The lot list also has an id-less
// lot, which upsertPluggyLots skips with a log line; that keeps the captured
// log non-empty in every scenario, including success, where the job itself
// logs nothing. The lot writer is not HTTP, so its CPF lives in the Go value.
func writePrivacyLotsAndOverride(t *testing.T, env *privacyEnv) {
	t.Helper()
	amount := 1000.0
	lot := PluggyInvestment{
		ID: "lot-fake-cdb-1", ItemID: accJobItemA, Name: "CDB Fake 1", Type: "FIXED_INCOME", Subtype: "CDB",
		Status: "ACTIVE", Balance: 1000.5, Amount: &amount, CurrencyCode: "BRL", Issuer: "Banco Fake",
		IssueDate: "2026-06-01", DueDate: "2028-06-01", UpdatedAt: "2026-12-18T10:00:00Z",
	}
	lot.Institution = &struct {
		Name   string `json:"name"`
		Number string `json:"number"`
	}{Name: "Banco Fake", Number: "222.222.222-22"}
	lots := []PluggyInvestment{
		lot,
		{ItemID: accJobItemA, Name: "Lote sem id", Type: "FIXED_INCOME", Subtype: "CDB", Status: "ACTIVE", Balance: 5},
	}
	if err := env.svc.upsertPluggyLots(context.Background(), lots); err != nil {
		t.Fatalf("write fixed income lots: %v", err)
	}
	mustExecPrivacy(t, env.svc.DB, `INSERT INTO transaction_overrides(transaction_id, category, updated_at) VALUES(?, ?, ?)
		ON CONFLICT(transaction_id) DO UPDATE SET category = excluded.category, updated_at = excluded.updated_at`,
		privacyTxID(accJobBankA, privacyTxTemplates[0]), "Categoria Fake", "2026-12-18T12:00:00Z")
}

func mustExecPrivacy(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), query, args...); err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

func maxImportJobID(t *testing.T, db *sql.DB) int64 {
	t.Helper()
	var id int64
	if err := db.QueryRowContext(context.Background(), `SELECT COALESCE(MAX(id), 0) FROM import_jobs`).Scan(&id); err != nil {
		t.Fatalf("read import_jobs high-water mark: %v", err)
	}
	return id
}

// requireJobStatus fails the test when the job did not end in want. The
// detail is not printed: it is scanned, not shown.
func requireJobStatus(t *testing.T, out accountsJobOutcome, want string) {
	t.Helper()
	if out.status != want {
		t.Fatalf("job status %q, want %q", out.status, want)
	}
}

// privacyScenario is one run's state: its env, its log capture, and the
// import_jobs id it starts after.
type privacyScenario struct {
	env        *privacyEnv
	logs       *privacyLogCapture
	sinceJobID int64
}

// requireServed proves that the request named by key reached the fake and
// that the fake answered with the given status and a body carrying a fake
// CPF. For /auth the fake records no request, so only the served log is
// checked for it.
func (sc privacyScenario) requireServed(t *testing.T, key string, status int) {
	t.Helper()
	if key != "auth" && !requestRecorded(sc.env.fake.recorded(), key) {
		t.Errorf("fake did not receive request %s", key)
	}
	n := sc.env.served.count(func(e privacyServed) bool {
		return e.key == key && e.status == status && e.markerBody
	})
	if n == 0 {
		t.Errorf("fake did not serve status %d with a CPF body for %s", status, key)
	}
}

// requireFailureBodies proves the scenario's failure bodies were served with
// CPFs in them: at least one failure response carried a fake CPF. A fake that
// loses its body fails here.
func (sc privacyScenario) requireFailureBodies(t *testing.T) {
	t.Helper()
	n := sc.env.served.count(func(e privacyServed) bool { return e.status >= 400 && e.markerBody })
	if n == 0 {
		t.Errorf("fake served no failure response with a CPF body in this scenario")
	}
}

// assertClean runs the full scan after the scenario: every table from
// sqlite_master, this scenario's import_jobs rows and their details, the
// job outcomes (detail and error), and the captured log. It requires a
// non-empty detail and log, coverage of every new table plus import_jobs,
// and zero hits. It returns the report so callers can inspect row counts.
func (sc privacyScenario) assertClean(t *testing.T, outcomes ...accountsJobOutcome) piiScanReport {
	t.Helper()
	needles := privacyNeedles()
	db := sc.env.svc.DB
	report := scanDatabaseForPII(t, db, needles, sc.sinceJobID)
	requirePrivacyCoverage(t, db, report, privacyNewTables...)
	for i, out := range outcomes {
		if out.detail == "" {
			t.Errorf("run %d: job detail is empty", i+1)
		}
		report.scanText(fmt.Sprintf("run %d job detail", i+1), out.detail, needles)
		if out.err != nil {
			report.scanText(fmt.Sprintf("run %d job error", i+1), out.err.Error(), needles)
		}
	}
	captured := sc.logs.String()
	if captured == "" {
		t.Errorf("captured log output is empty")
	}
	report.scanText("captured log", captured, needles)
	if report.hitCount() > 0 {
		t.Errorf("privacy scan found CPF values:\n%s", report)
	}
	return report
}

// requestRecorded reports whether recorded contains the exact request key.
func requestRecorded(recorded []string, key string) bool {
	for _, r := range recorded {
		if r == key {
			return true
		}
	}
	return false
}

// ---- tests ----

func TestPrivacyNoCPFAfterAccountsJob(t *testing.T) {
	env := newPrivacyEnv(t, accJobItemA, accJobItemB)

	t.Run("success runs twice", func(t *testing.T) {
		sc := beginPrivacyScenario(t, env, privacyWorld{})
		first := sc.env.runJob()
		requireJobStatus(t, first, "completed")
		second := sc.env.runJob()
		requireJobStatus(t, second, "completed")
		sc.requireServed(t, "items:"+accJobItemA, http.StatusOK)
		sc.assertClean(t, first, second)
	})

	t.Run("identity supplies own documents", func(t *testing.T) {
		sc := beginPrivacyScenario(t, env, privacyWorld{noTaxNumber: true})
		out := sc.env.runJob()
		requireJobStatus(t, out, "completed")
		sc.requireServed(t, "identity:"+accJobItemA, http.StatusOK)
		sc.assertClean(t, out)
	})

	// Each case names the exact unit the job must report and the request the
	// fake must have served as a 500 with a CPF body. The unit text is the
	// job's own: a BANK/CHECKING_ACCOUNT or CREDIT/CREDIT_CARD unit names the
	// account by type, subtype and id suffix.
	cases := []struct {
		name       string
		world      privacyWorld
		wantStatus string
		wantUnit   string
		exact      bool
		servedKey  string
	}{
		{
			name: "transactions page two fails", world: privacyWorld{fail: privacyFailTransactions},
			wantStatus: "failed", wantUnit: "BANK/CHECKING_ACCOUNT ...ba01 transactions",
			servedKey: "tx:" + accJobBankA + ":p2",
		},
		{
			name: "bills fail", world: privacyWorld{fail: privacyFailBills},
			wantStatus: "failed", wantUnit: "CREDIT/CREDIT_CARD ...ca01 bills",
			servedKey: "bills:" + accJobCardA,
		},
		{
			name: "items fail", world: privacyWorld{fail: privacyFailItems},
			wantStatus: "failed", wantUnit: "item ...ab12: GET /items/...ab12: status 500",
			servedKey: "items:" + accJobItemA,
		},
		{
			name: "accounts fail", world: privacyWorld{fail: privacyFailAccounts},
			wantStatus: "failed", wantUnit: "item ...ab12 accounts",
			servedKey: "accounts:" + accJobItemA,
		},
		{
			name: "auth fails", world: privacyWorld{fail: privacyFailAuth},
			wantStatus: "failed", wantUnit: pluggyAccountsJobAuthFailed, exact: true,
			servedKey: "auth",
		},
		{
			name: "identity fails", world: privacyWorld{noTaxNumber: true, fail: privacyFailIdentity},
			wantStatus: "completed", wantUnit: pluggyAccountsJobOwnUnavailable,
			servedKey: "identity:" + accJobItemA,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sc := beginPrivacyScenario(t, env, tc.world)
			out := sc.env.runJob()
			requireJobStatus(t, out, tc.wantStatus)
			if tc.exact {
				if out.detail != tc.wantUnit {
					t.Errorf("job detail is not the fixed text %q", tc.wantUnit)
				}
			} else if !strings.Contains(out.detail, tc.wantUnit) {
				t.Errorf("job detail does not name %q: the failing unit did not run", tc.wantUnit)
			}
			sc.requireServed(t, tc.servedKey, http.StatusInternalServerError)
			sc.requireFailureBodies(t)
			sc.assertClean(t, out)
		})
	}

	t.Run("unhealthy item answers 200 with CPF error fields", func(t *testing.T) {
		envC := newPrivacyEnv(t, accJobItemA, accJobItemB, privacyItemC)
		sc := beginPrivacyScenario(t, envC, privacyWorld{unhealthyItemC: true})
		out := sc.env.runJob()
		requireJobStatus(t, out, "failed")
		const wantUnit = "item ...ef56: GET /items/...ef56: status LOGIN_ERROR executionStatus ERROR"
		if !strings.Contains(out.detail, wantUnit) {
			t.Errorf("job detail does not name %q: the unhealthy item did not run", wantUnit)
		}
		sc.requireServed(t, "items:"+privacyItemC, http.StatusOK)
		sc.assertClean(t, out)
	})
}

func TestPrivacyScanCoversEveryTable(t *testing.T) {
	env := newPrivacyEnv(t, accJobItemA, accJobItemB)
	sc := beginPrivacyScenario(t, env, privacyWorld{})
	out := sc.env.runJob()
	requireJobStatus(t, out, "completed")

	// A table the production code never heard of: the scan must still read it.
	mustExecPrivacy(t, env.svc.DB, `CREATE TABLE privacy_probe_extra (note TEXT, n INTEGER)`)
	mustExecPrivacy(t, env.svc.DB, `INSERT INTO privacy_probe_extra(note, n) VALUES(?, ?)`, "no document here", 7)

	report := sc.assertClean(t, out)
	if got := report.rows["privacy_probe_extra"]; got != 1 {
		t.Errorf("extra table: %d rows scanned, want 1", got)
	}
}

func TestPrivacyScanDetectsPlantedValues(t *testing.T) {
	svc := newTestServiceWithConfig(t, config.Config{DefaultUserID: 1})
	needles := privacyNeedles()
	logs := captureStandardLog(t)

	clean := scanDatabaseForPII(t, svc.DB, needles, 0)
	if clean.hitCount() != 0 {
		t.Fatalf("clean database has hits:\n%s", clean)
	}

	cpf1, cpf2, cpf3, cpf4 := privacyFakeCPFs[0], privacyFakeCPFs[1], privacyFakeCPFs[2], privacyFakeCPFs[3]
	mustExecPrivacy(t, svc.DB, `CREATE TABLE probe_text (note TEXT)`)
	mustExecPrivacy(t, svc.DB, `CREATE TABLE probe_int (n INTEGER)`)
	mustExecPrivacy(t, svc.DB, `INSERT INTO probe_text(note) VALUES(?)`, cpf1.formatted)
	mustExecPrivacy(t, svc.DB, `INSERT INTO probe_text(note) VALUES(?)`, cpf2.digits)
	mustExecPrivacy(t, svc.DB, `INSERT INTO probe_int(n) VALUES(?)`, int64(33333333333))
	log.Printf("planted log %s", cpf4.formatted)
	log.Printf("planted log %s", cpf1.digits)
	if _, _, err := svc.createJob(context.Background(), "pluggy_accounts", "failed", "planted detail "+cpf2.digits); err != nil {
		t.Fatalf("create planted job: %v", err)
	}

	report := scanDatabaseForPII(t, svc.DB, needles, 0)
	report.scanText("captured log", logs.String(), needles)

	wants := []piiHit{
		{where: "probe_text.note", label: "cpf1 formatted"},
		{where: "probe_text.note", label: "cpf2 digits"},
		{where: "probe_int.n", label: "cpf3 digits"},
		{where: "import_jobs.detail", label: "cpf2 digits"},
		{where: "captured log", label: "cpf4 formatted"},
		{where: "captured log", label: "cpf1 digits"},
	}
	for _, want := range wants {
		if !report.hasHit(want.where, want.label) {
			t.Errorf("planted value not detected: %s / needle %s", want.where, want.label)
		}
	}

	// The report names table.column and the needle label, never a value.
	rendered := report.String()
	for _, want := range wants {
		if !strings.Contains(rendered, want.where) || !strings.Contains(rendered, want.label) {
			t.Errorf("report does not name %s / %s", want.where, want.label)
		}
	}
	for _, cpf := range []privacyFakeCPF{cpf1, cpf2, cpf3, cpf4} {
		if strings.Contains(rendered, cpf.formatted) || strings.Contains(rendered, cpf.digits) {
			t.Errorf("report prints a planted value (value withheld)")
		}
	}
}

func TestPrivacyDescriptionsAreMaskedEndToEnd(t *testing.T) {
	env := newPrivacyEnv(t, accJobItemA, accJobItemB)
	sc := beginPrivacyScenario(t, env, privacyWorld{})
	out := sc.env.runJob()
	requireJobStatus(t, out, "completed")

	// Mismatches print only lengths and booleans: the stored values are
	// never printed, even though they are fake.
	checked := 0
	for _, acc := range privacyAccounts {
		for _, tpl := range privacyTxTemplates {
			if tpl.cardOnly && !acc.card {
				continue
			}
			id := privacyTxID(acc.id, tpl)
			var desc, raw string
			if err := env.svc.DB.QueryRowContext(context.Background(),
				`SELECT description, description_raw FROM transactions WHERE id = ?`, id).Scan(&desc, &raw); err != nil {
				t.Fatalf("load transaction %s: %v", id, err)
			}
			if desc != tpl.expDesc {
				t.Errorf("transaction %s: stored description differs from the expected masked form (stored %d bytes, expected %d; still holds a CPF-like value: %t)",
					id, len(desc), len(tpl.expDesc), privacyHasMarker(desc))
			}
			if raw != tpl.expRaw {
				t.Errorf("transaction %s: stored description_raw differs from the expected masked form (stored %d bytes, expected %d; still holds a CPF-like value: %t)",
					id, len(raw), len(tpl.expRaw), privacyHasMarker(raw))
			}
			checked++
		}
	}
	// Two bank accounts with two templates, two card accounts with three.
	if checked != 10 {
		t.Fatalf("checked %d transactions, want 10", checked)
	}
	sc.assertClean(t, out)
}
