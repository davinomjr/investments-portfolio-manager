package services

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

// Privacy test for the accounts job (PR 13, Test 11). Fake data only: the
// CPFs are 111.111.111-11, 222.222.222-22, 333.333.333-33 and 444.444.444-44
// (formatted and digits-only). The fake Pluggy is the accounts job's fake
// (accountsJobFake); no real Pluggy is ever called. Every scenario runs
// runPluggyAccountsJob end to end on one database, then scans the database,
// the job details and the captured log for every fake CPF.

// privacyNewTables are the tables PR 1-11 created or filled. Each must hold
// at least one scanned row after the success scenario.
var privacyNewTables = []string{
	"pluggy_items", "accounts", "transactions", "transaction_overrides",
	"credit_card_bills", "fixed_income_lots", "import_jobs",
}

// privacyAccount is one fake account of the world. Bank accounts carry a
// taxNumber; the card is a CREDIT account.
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
// are the paymentData documentNumber values. Together the three templates
// put own and third-party CPFs, formatted and bare, into descriptions and
// into payment documents, and include one card transaction.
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
// formatted and bare CPFs, own and third party, so any path that stores or
// logs a response body reaches the scan.
const privacyFailBody = `{"detail":"fake echo 111.111.111-11 22222222222 333.333.333-33 44444444444"}`

// privacyWorld selects one fake Pluggy. noTaxNumber leaves the banks
// without taxNumber, so /identity is the only own-document source. fail
// names the endpoint that answers 500.
type privacyWorld struct {
	noTaxNumber bool
	fail        string
}

// setPrivacyWorld resets the fake to the given world. Every map is replaced,
// so one database can run several worlds in turn.
func setPrivacyWorld(e *accountsJobEnv, world privacyWorld) {
	e.t.Helper()
	e.fake.configure(func(f *accountsJobFake) {
		resetAccountsJobFake(f)
		f.itemBody[accJobItemA] = accountsJobItemJSON(accJobItemA, "UPDATED")
		f.itemBody[accJobItemB] = accountsJobItemJSON(accJobItemB, "UPDATED")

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
			f.billsBody[card] = accountsJobBillsPage(accountsJobBill("bill-"+card+"-1"), accountsJobBill("bill-"+card+"-2"))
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

// privacyBankJSON is a bank account. number and owner carry fake CPFs too:
// the accounts sync must never store or log them.
func privacyBankJSON(id, taxNumber string) string {
	return fmt.Sprintf(`{"id":%q,"type":"BANK","subtype":"CHECKING_ACCOUNT","number":"44444444444","owner":"Titular Fake 333.333.333-33","name":"Conta Fake","marketingName":"Marca Fake","currencyCode":"BRL","balance":1000.5,"taxNumber":%q}`, id, taxNumber)
}

// privacyCardJSON is a credit account with its own fake number and owner.
func privacyCardJSON(id string) string {
	return fmt.Sprintf(`{"id":%q,"type":"CREDIT","subtype":"CREDIT_CARD","number":"22222222222","owner":"Titular Fake 333.333.333-33","name":"Cartao Fake","marketingName":"Cartao Marca Fake","currencyCode":"BRL","balance":-200,"creditData":{"creditLimit":5000,"availableCreditLimit":4800,"balanceDueDate":"2026-12-10T03:00:00.000Z","balanceCloseDate":"2026-12-03T03:00:00.000Z","minimumPayment":50}}`, id)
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

// writePrivacyLotsAndOverride writes one fake fixed-income lot (so
// fixed_income_lots has a row) and one transaction override (so
// transaction_overrides has a row). The lot list also has an id-less lot,
// which upsertPluggyLots skips with a log line: that keeps the captured log
// non-empty in every scenario, including the success ones, whose job logs
// nothing on success.
func writePrivacyLotsAndOverride(t *testing.T, env *accountsJobEnv) {
	t.Helper()
	amount := 1000.0
	lots := []PluggyInvestment{
		{
			ID: "lot-fake-cdb-1", ItemID: accJobItemA, Name: "CDB Fake 1", Type: "FIXED_INCOME", Subtype: "CDB",
			Status: "ACTIVE", Balance: 1000.5, Amount: &amount, CurrencyCode: "BRL", Issuer: "Banco Fake",
			IssueDate: "2026-06-01", DueDate: "2028-06-01", UpdatedAt: "2026-12-18T10:00:00Z",
		},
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

// requireJobStatus fails the test when the job did not end in want. The
// detail is not printed on purpose: it is scanned, not shown.
func requireJobStatus(t *testing.T, out accountsJobOutcome, want string) {
	t.Helper()
	if out.status != want {
		t.Fatalf("job status %q, want %q", out.status, want)
	}
}

// assertPrivacyScenario runs the full scan after one scenario: every table
// from sqlite_master, every import_jobs.detail, the job outcomes (detail and
// error) and the captured log. It requires a non-empty detail and log,
// coverage of every new table plus import_jobs, and zero hits.
func assertPrivacyScenario(t *testing.T, env *accountsJobEnv, logs *privacyLogCapture, outcomes ...accountsJobOutcome) piiScanReport {
	t.Helper()
	needles := privacyNeedles()
	report := scanDatabaseForPII(t, env.svc.DB, needles)
	requirePrivacyCoverage(t, env.svc.DB, report, privacyNewTables...)
	for i, out := range outcomes {
		if out.detail == "" {
			t.Errorf("run %d: job detail is empty", i+1)
		}
		report.scanText(fmt.Sprintf("run %d job detail", i+1), out.detail, needles)
		if out.err != nil {
			report.scanText(fmt.Sprintf("run %d job error", i+1), out.err.Error(), needles)
		}
	}
	captured := logs.String()
	if captured == "" {
		t.Errorf("captured log output is empty")
	}
	report.scanText("captured log", captured, needles)
	if report.hitCount() > 0 {
		t.Errorf("privacy scan found CPF values:\n%s", report)
	}
	return report
}

// ---- tests ----

func TestPrivacyNoCPFAfterAccountsJob(t *testing.T) {
	env := newAccountsJobEnv(t, accJobItemA, accJobItemB)

	t.Run("success runs twice", func(t *testing.T) {
		logs := captureStandardLog(t)
		setPrivacyWorld(env, privacyWorld{})
		writePrivacyLotsAndOverride(t, env)
		first := env.runJob()
		requireJobStatus(t, first, "completed")
		second := env.runJob()
		requireJobStatus(t, second, "completed")
		assertPrivacyScenario(t, env, logs, first, second)
	})

	t.Run("identity supplies own documents", func(t *testing.T) {
		logs := captureStandardLog(t)
		setPrivacyWorld(env, privacyWorld{noTaxNumber: true})
		writePrivacyLotsAndOverride(t, env)
		out := env.runJob()
		requireJobStatus(t, out, "completed")
		if n := len(requestsTo(env.fake.recorded(), "identity:")); n == 0 {
			t.Errorf("identity was not requested: the fallback path did not run")
		}
		assertPrivacyScenario(t, env, logs, out)
	})

	failures := []struct {
		name       string
		world      privacyWorld
		wantStatus string
		// wantDetail must appear in the job detail, so the failure path is
		// shown to have run.
		wantDetail string
	}{
		{name: "transactions page two fails", world: privacyWorld{fail: privacyFailTransactions}, wantStatus: "failed", wantDetail: "transactions"},
		{name: "bills fail", world: privacyWorld{fail: privacyFailBills}, wantStatus: "failed", wantDetail: "bills"},
		{name: "items fail", world: privacyWorld{fail: privacyFailItems}, wantStatus: "failed", wantDetail: "status 500"},
		{name: "accounts fail", world: privacyWorld{fail: privacyFailAccounts}, wantStatus: "failed", wantDetail: " accounts"},
		{name: "auth fails", world: privacyWorld{fail: privacyFailAuth}, wantStatus: "failed", wantDetail: pluggyAccountsJobAuthFailed},
		{name: "identity fails", world: privacyWorld{noTaxNumber: true, fail: privacyFailIdentity}, wantStatus: "completed", wantDetail: pluggyAccountsJobOwnUnavailable},
	}
	for _, tc := range failures {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureStandardLog(t)
			setPrivacyWorld(env, tc.world)
			writePrivacyLotsAndOverride(t, env)
			out := env.runJob()
			requireJobStatus(t, out, tc.wantStatus)
			if !strings.Contains(out.detail, tc.wantDetail) {
				t.Errorf("job detail does not mention %q: the failure path did not run", tc.wantDetail)
			}
			assertPrivacyScenario(t, env, logs, out)
		})
	}
}

func TestPrivacyScanCoversEveryTable(t *testing.T) {
	env := newAccountsJobEnv(t, accJobItemA, accJobItemB)
	logs := captureStandardLog(t)
	setPrivacyWorld(env, privacyWorld{})
	writePrivacyLotsAndOverride(t, env)
	out := env.runJob()
	requireJobStatus(t, out, "completed")

	// A table the production code never heard of: the scan must still read it.
	mustExecPrivacy(t, env.svc.DB, `CREATE TABLE privacy_probe_extra (note TEXT, n INTEGER)`)
	mustExecPrivacy(t, env.svc.DB, `INSERT INTO privacy_probe_extra(note, n) VALUES(?, ?)`, "no document here", 7)

	report := scanDatabaseForPII(t, env.svc.DB, privacyNeedles())
	if got := report.rows["privacy_probe_extra"]; got != 1 {
		t.Fatalf("extra table: %d rows scanned, want 1", got)
	}
	requirePrivacyCoverage(t, env.svc.DB, report, privacyNewTables...)
	report.scanText("captured log", logs.String(), privacyNeedles())
	if logs.String() == "" {
		t.Errorf("captured log output is empty")
	}
	if report.hitCount() > 0 {
		t.Errorf("privacy scan found CPF values:\n%s", report)
	}
}

func TestPrivacyScanDetectsPlantedValues(t *testing.T) {
	svc := newTestServiceWithConfig(t, config.Config{DefaultUserID: 1})
	needles := privacyNeedles()
	logs := captureStandardLog(t)

	clean := scanDatabaseForPII(t, svc.DB, needles)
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

	report := scanDatabaseForPII(t, svc.DB, needles)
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
	env := newAccountsJobEnv(t, accJobItemA, accJobItemB)
	captureStandardLog(t)
	setPrivacyWorld(env, privacyWorld{})
	writePrivacyLotsAndOverride(t, env)
	out := env.runJob()
	requireJobStatus(t, out, "completed")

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
				t.Errorf("transaction %s: description stored as %q, want %q", id, desc, tpl.expDesc)
			}
			if raw != tpl.expRaw {
				t.Errorf("transaction %s: description_raw stored as %q, want %q", id, raw, tpl.expRaw)
			}
			checked++
		}
	}
	// Two bank accounts with two templates, two card accounts with three.
	if checked != 10 {
		t.Fatalf("checked %d transactions, want 10", checked)
	}
}
