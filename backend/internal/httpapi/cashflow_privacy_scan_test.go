package httpapi

import (
	"bytes"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/services"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Whole-feature privacy scan through HTTP. Fake data only. The run syncs
// twice through the fake Pluggy, exercises every cash flow endpoint, then
// scans every response body, the process log, every import job detail and
// every table in the database for the fake own CPF, the fake company number
// and the fake ISPBs. Needles stay out of descriptions on purpose: a hit in a
// response means a real leak, not a planted echo.

const (
	privScanItemID        = "item-privscan-cf"
	privScanBankID        = "acc-privscan-bank"
	privScanOwnCPFFmt     = "111.111.111-11"
	privScanOwnCPFDigits  = "11111111111"
	privScanCompanyDigits = "99888777000166"
	privScanCompanyFmt    = "99.888.777/0001-66"
	privScanSalaryISPB    = "77700001"
	privScanProviderISPB  = "77700002"
	privScanMarketISPB    = "77700003"
	privScanConnectedISPB = "77700004"
	privScanElsewhereISPB = "77700009"
	privScanSyncs         = 2
	privScanMinTables     = 5
	privScanMinBodies     = 10
	privScanMinLogLines   = 1
	privScanMinDumpRows   = 10
	privScanPageSize      = "2"
	privScanFakeValue     = "FAKECATVALUE"
	privScanFingerprint   = 64
	privScanHexPattern    = `^[0-9a-f]{64}$`
	privScanMetaKey       = "source_fingerprint"
	privScanJobSQL        = `SELECT COALESCE(detail,'') FROM import_jobs ORDER BY id`
	privScanTablesSQL     = `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`
	privScanMetaSQL       = `SELECT key, value FROM cashflow_meta ORDER BY key`
	privScanMapSQL        = e2eMapSQL
	privScanDateLayout    = time.DateOnly
	privScanMissingID     = "tx-privscan-missing"
	privScanNeedleMissing = "needle-missing"
	privScanSearchQuery   = "groceries"
	privScanBucketIncome  = "income"
	privScanBucketSpend   = "spending"
	privScanBucketNot     = "not_counted_yet"
	privScanBucketComm    = "committed"
	privScanReasonBank    = "bank_transfers"
	privScanReasonElse    = "own_account_elsewhere"
	privScanReasonUncat   = "uncategorized"
	privScanReasonExch    = "exchange"
	privScanReasonBad     = "not-a-reason"
	privScanEmptyValue    = ""
)

var (
	privScanOwnCPFRe     = regexp.MustCompile(`(?:^|\D)` + privScanOwnCPFDigits + `(?:\D|$)`)
	privScanCompanyRe    = regexp.MustCompile(`(?:^|\D)` + privScanCompanyDigits + `(?:\D|$)`)
	privScanOwnFmtRe     = regexp.MustCompile(regexp.QuoteMeta(privScanOwnCPFFmt))
	privScanCompanyFmtRe = regexp.MustCompile(regexp.QuoteMeta(privScanCompanyFmt))
	privScanHexRe        = regexp.MustCompile(privScanHexPattern)
)

// privScanNeedle is one detector. label is the only thing a report names.
type privScanNeedle struct {
	label string
	match func(string) bool
}

func privScanISPBNeedle(ispb string) privScanNeedle {
	re := regexp.MustCompile(`(?:^|\D)` + ispb + `(?:\D|$)`)
	return privScanNeedle{label: "ispb " + ispb, match: re.MatchString}
}

func privScanNeedles() []privScanNeedle {
	needles := []privScanNeedle{
		{label: "own cpf digits", match: privScanOwnCPFRe.MatchString},
		{label: "own cpf formatted", match: privScanOwnFmtRe.MatchString},
		{label: "company digits", match: privScanCompanyRe.MatchString},
		{label: "company formatted", match: privScanCompanyFmtRe.MatchString},
	}
	for _, ispb := range []string{privScanSalaryISPB, privScanProviderISPB, privScanMarketISPB, privScanConnectedISPB, privScanElsewhereISPB} {
		needles = append(needles, privScanISPBNeedle(ispb))
	}
	return needles
}

// privScanHits returns the labels of every needle that matches text. The
// text itself is never returned, so a failure cannot echo a secret.
func privScanHits(text string, needles []privScanNeedle) []string {
	var hits []string
	for _, n := range needles {
		if n.match(text) {
			hits = append(hits, n.label)
		}
	}
	return hits
}

// privScanSample is one captured text: where it came from and its content.
type privScanSample struct {
	where string
	text  string
}

// privScanSetup builds the fake world: bank taxNumber is the own CPF, the
// config lists the fake company and ISPBs, and each row carries the fake
// document and ISPB fields the classifier reads.
func privScanSetup(t *testing.T) *e2eFixture {
	t.Helper()
	now := time.Now().In(e2eBRT)
	cur := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, e2eBRT)
	m2 := cur.AddDate(0, -2, 0)
	type row struct {
		id, desc, typ, category, payerDoc, payerISPB, recvDoc, recvISPB string
		cents                                                           int64
		date                                                            time.Time
	}
	rows := []row{
		{id: "tx-privscan-salary", desc: "fake salary deposit", typ: e2eTxCredit, category: e2eSalaryCat, payerDoc: privScanOwnCPFDigits, payerISPB: privScanSalaryISPB, recvDoc: privScanOwnCPFDigits, cents: 300000, date: m2.AddDate(0, 0, 4)},
		{id: "tx-privscan-rsu", desc: "fake rsu vest", typ: e2eTxCredit, payerDoc: privScanCompanyDigits, payerISPB: privScanProviderISPB, recvDoc: privScanOwnCPFDigits, cents: 150000, date: m2.AddDate(0, 0, 9)},
		{id: "tx-privscan-market", desc: "fake marketplace sale", typ: e2eTxCredit, payerDoc: privScanOwnCPFDigits, payerISPB: privScanMarketISPB, recvDoc: privScanOwnCPFDigits, cents: 25000, date: m2.AddDate(0, 0, 11)},
		{id: "tx-privscan-elsewhere", desc: "fake own elsewhere", typ: e2eTxCredit, payerDoc: privScanOwnCPFDigits, payerISPB: privScanElsewhereISPB, recvDoc: privScanOwnCPFDigits, cents: 20000, date: m2.AddDate(0, 0, 14)},
		{id: "tx-privscan-connected", desc: "fake bank transfer", typ: e2eTxDebit, category: e2eTransferCat, recvDoc: privScanOwnCPFDigits, recvISPB: privScanConnectedISPB, cents: -5000, date: m2.AddDate(0, 0, 16)},
		{id: "tx-privscan-provider", desc: "fake provider payment", typ: e2eTxDebit, recvDoc: privScanCompanyDigits, recvISPB: privScanProviderISPB, payerDoc: privScanOwnCPFDigits, cents: -7000, date: m2.AddDate(0, 0, 18)},
		{id: "tx-privscan-groceries", desc: "fake groceries", typ: e2eTxDebit, category: e2eGroceriesCat, cents: -10000, date: m2.AddDate(0, 0, 21)},
		{id: "tx-privscan-anchor", desc: "fake history anchor", typ: e2eTxDebit, category: e2eGroceriesCat, cents: -100, date: cur.AddDate(0, -3, 0)},
	}

	fake := testfixture.NewFakePluggy(t)
	fake.SetItems(map[string]string{privScanItemID: fmt.Sprintf(`{"id":%q,"status":"UPDATED"}`, privScanItemID)})
	fake.SetAccounts(privScanItemID, fmt.Sprintf(`{"id":%q,"type":"BANK","subtype":"CHECKING_ACCOUNT","name":"Conta Fake","currencyCode":"BRL","balance":1000.5,"taxNumber":%q}`, privScanBankID, privScanOwnCPFDigits))
	bodies := make([]string, 0, len(rows))
	for _, r := range rows {
		body, err := testfixture.FullPluggyTransaction(t, testfixture.PluggyTxInput{
			ID: r.id, Date: r.date.Format(privScanDateLayout), Type: r.typ,
			Amount: float64(r.cents) / e2eCentsPerUnit, CategoryID: r.category, Description: r.desc,
			PayerDocument: r.payerDoc, PayerISPB: r.payerISPB,
			ReceiverDocument: r.recvDoc, ReceiverISPB: r.recvISPB,
		})
		if err != nil {
			t.Fatalf("build transaction %s: %v", r.id, err)
		}
		bodies = append(bodies, body)
	}
	fake.SetTransactions(privScanBankID, bodies...)

	cfg := config.Config{
		DefaultUserID:      1,
		AuthJWTSecret:      testJWTSecret,
		AuthJWTExpiry:      time.Hour,
		CORSOrigins:        []string{"http://localhost:3000"},
		PluggyBaseURL:      fake.URL(),
		PluggyClientID:     testfixture.FakePluggyClientID,
		PluggyClientSecret: testfixture.FakePluggyClientSecret,
		PluggyItemIDs:      []string{privScanItemID},
		Cashflow: config.CashflowConfig{
			SalaryISPBs:        []string{privScanSalaryISPB},
			ProviderCompanyIDs: []string{privScanCompanyDigits},
			ProviderISPBs:      []string{privScanProviderISPB},
			MarketplaceISPBs:   []string{privScanMarketISPB},
			ConnectedISPBs:     []string{privScanConnectedISPB},
		},
	}
	database := newTestDB(t)
	// Startup runs this before serving, and it is what writes cashflow_meta.
	if _, err := db.ResetHistoryOnSourceChange(database, cfg.Cashflow.SourceComplete(), cfg.Cashflow.SourceFingerprint()); err != nil {
		t.Fatalf("source fingerprint: %v", err)
	}
	e := &e2eFixture{t: t, db: database, fake: fake, h: New(services.New(database, cfg), cfg), cur: cur}
	for _, m := range []struct{ cat, class, owner string }{
		{e2eSalaryCat, e2eSalaryClass, ""},
		{e2eGroceriesCat, e2eSpendingClass, e2eGroceriesName},
		{e2eTransferCat, e2eGenericClass, ""},
	} {
		if _, err := database.Exec(privScanMapSQL, m.cat, m.class, m.owner); err != nil {
			t.Fatalf("insert category map: %v", err)
		}
	}
	return e
}

// privScanRaw issues one request and returns the recorder. authed=false sends
// no auth cookie, for the 401 checks.
func privScanRaw(t *testing.T, h http.Handler, method, path, body string, authed bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if authed {
		addAuthCookie(t, req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// privScanDumpTables reads every table sqlite_master lists, every column,
// CAST to text so numbers and blobs are covered. Returns the text and the
// per-table row counts.
func privScanDumpTables(t *testing.T, db *sql.DB) (string, map[string]int) {
	t.Helper()
	tableRows, err := db.Query(privScanTablesSQL)
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	var tables []string
	for tableRows.Next() {
		var name string
		if err := tableRows.Scan(&name); err != nil {
			t.Fatalf("scan table name: %v", err)
		}
		tables = append(tables, name)
	}
	if err := tableRows.Err(); err != nil {
		t.Fatalf("iterate tables: %v", err)
	}
	_ = tableRows.Close()

	var out strings.Builder
	counts := map[string]int{}
	for _, table := range tables {
		rows, err := db.Query(fmt.Sprintf(`SELECT * FROM "%s"`, table))
		if err != nil {
			t.Fatalf("select %s: %v", table, err)
		}
		cols, err := rows.Columns()
		if err != nil {
			t.Fatalf("columns %s: %v", table, err)
		}
		out.WriteString("table " + table + "\n")
		for rows.Next() {
			raw := make([]sql.NullString, len(cols))
			ptrs := make([]any, len(cols))
			for i := range raw {
				ptrs[i] = &raw[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				t.Fatalf("scan %s: %v", table, err)
			}
			parts := make([]string, len(cols))
			for i, c := range cols {
				parts[i] = c + "=" + raw[i].String
			}
			out.WriteString(strings.Join(parts, "|") + "\n")
			counts[table]++
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("iterate %s: %v", table, err)
		}
		_ = rows.Close()
	}
	return out.String(), counts
}

func privScanCollectJobDetails(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.Query(privScanJobSQL)
	if err != nil {
		t.Fatalf("job details: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var detail string
		if err := rows.Scan(&detail); err != nil {
			t.Fatalf("scan detail: %v", err)
		}
		out = append(out, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate details: %v", err)
	}
	return out
}

func TestCashflowPrivacyScanWholeFeatureThroughHTTP(t *testing.T) {
	var logBuf bytes.Buffer
	prevOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(prevOut)

	e := privScanSetup(t)
	for i := 0; i < privScanSyncs; i++ {
		e.sync()
	}

	needles := privScanNeedles()
	var samples []privScanSample
	capture := func(where, body string) {
		samples = append(samples, privScanSample{where: where, text: body})
	}
	get := func(where, path string) string {
		rec := privScanRaw(t, e.h, http.MethodGet, path, "", true)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d", where, rec.Code)
		}
		capture(where, rec.Body.String())
		return rec.Body.String()
	}

	get("summary", e2ePathSummary)
	for _, bucket := range []string{privScanBucketIncome, privScanBucketSpend, privScanBucketNot, privScanBucketComm} {
		path := e2ePathTransactions + "?bucket=" + bucket + "&page_size=" + privScanPageSize
		get("transactions bucket "+bucket, path)
		get("transactions bucket "+bucket+" page 2", path+"&page=2")
	}
	get("transactions all pages", e2ePathTransactions+"?page_size="+privScanPageSize)
	get("transactions page 2", e2ePathTransactions+"?page_size="+privScanPageSize+"&page=2")
	for _, reason := range []string{privScanReasonBank, privScanReasonElse, privScanReasonUncat, privScanReasonExch} {
		get("review "+reason, e2ePathReview+"?reason="+reason+"&page_size="+privScanPageSize)
	}
	get("review all", e2ePathReview+"?page_size="+privScanPageSize)

	// The needle values as queries: they must match nothing and echo nothing.
	for name, q := range map[string]string{
		"search own cpf digits": privScanOwnCPFDigits,
		"search company digits": privScanCompanyDigits,
		"search company fmt":    privScanCompanyFmt,
		"search own cpf fmt":    privScanOwnCPFFmt,
		"search salary ispb":    privScanSalaryISPB,
		"search groceries":      privScanSearchQuery,
	} {
		rec := privScanRaw(t, e.h, http.MethodGet, "/cashflow/search?q="+q, "", true)
		if rec.Code == http.StatusInternalServerError {
			t.Fatalf("%s: status 500", name)
		}
		capture(name, rec.Body.String())
	}

	// Override success, then a 404 and a set of 400 bodies.
	salaryID := "tx-privscan-salary"
	if rec := privScanRaw(t, e.h, http.MethodPatch, fmt.Sprintf(e2ePathOverrideFmt, salaryID), e2eOffsetPatch, true); rec.Code != http.StatusOK {
		t.Fatalf("override success status = %d", rec.Code)
	} else {
		capture("override success", rec.Body.String())
	}
	if rec := privScanRaw(t, e.h, http.MethodPatch, fmt.Sprintf(e2ePathOverrideFmt, privScanMissingID), `{"reviewed":true}`, true); rec.Code != http.StatusNotFound {
		t.Fatalf("override missing status = %d, want 404", rec.Code)
	} else {
		capture("override 404", rec.Body.String())
	}
	badBodies := map[string]string{
		"override not json":      "{",
		"override array":         `[{"category":"x"}]`,
		"override unknown kind":  `{"kind":"` + privScanFakeValue + `"}`,
		"override dup key":       `{"reviewed":true,"reviewed":false}`,
		"override month offset":  `{"month_offset":"` + privScanFakeValue + `"}`,
		"override fake category": fmt.Sprintf(e2eCategoryPatchFmt, privScanFakeValue),
		"override empty body":    privScanEmptyValue,
	}
	for name, body := range badBodies {
		rec := privScanRaw(t, e.h, http.MethodPatch, fmt.Sprintf(e2ePathOverrideFmt, salaryID), body, true)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: status = %d, want 400", name, rec.Code)
		}
		if strings.Contains(rec.Body.String(), privScanFakeValue) {
			t.Errorf("%s: 400 body echoed the submitted value", name)
		}
		capture(name, rec.Body.String())
	}

	// Failing requests: no auth, and bad parameters.
	unauth := map[string]*httptest.ResponseRecorder{
		"401 summary":  privScanRaw(t, e.h, http.MethodGet, e2ePathSummary, "", false),
		"401 override": privScanRaw(t, e.h, http.MethodPatch, fmt.Sprintf(e2ePathOverrideFmt, salaryID), e2eOffsetPatch, false),
		"401 search":   privScanRaw(t, e.h, http.MethodGet, "/cashflow/search?q=groceries", "", false),
	}
	for name, rec := range unauth {
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: status = %d, want 401", name, rec.Code)
		}
		capture(name, rec.Body.String())
	}
	badParams := map[string]string{
		"bad month":    e2ePathTransactions + "?month=2026-13x",
		"bad bucket":   e2ePathTransactions + "?bucket=" + privScanFakeValue,
		"bad page":     e2ePathTransactions + "?page=-1",
		"bad reason":   e2ePathReview + "?reason=" + privScanReasonBad,
		"empty search": "/cashflow/search",
	}
	for name, path := range badParams {
		rec := privScanRaw(t, e.h, http.MethodGet, path, "", true)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: status = %d, want 400", name, rec.Code)
		}
		capture(name, rec.Body.String())
	}

	// Sample checks: a body that carries no material would scan clean for the wrong reason.
	nonEmpty := 0
	for _, s := range samples {
		if strings.TrimSpace(s.text) != "" {
			nonEmpty++
		}
	}
	if nonEmpty < privScanMinBodies {
		t.Fatalf("only %d non-empty bodies captured, want at least %d", nonEmpty, privScanMinBodies)
	}

	dump, counts := privScanDumpTables(t, e.db)
	if len(counts) < privScanMinTables {
		t.Fatalf("dumped %d tables, want at least %d", len(counts), privScanMinTables)
	}
	totalRows := 0
	for _, n := range counts {
		totalRows += n
	}
	if totalRows < privScanMinDumpRows {
		t.Fatalf("dumped %d rows, want at least %d", totalRows, privScanMinDumpRows)
	}
	samples = append(samples, privScanSample{where: "database dump", text: dump})

	for i, detail := range privScanCollectJobDetails(t, e.db) {
		samples = append(samples, privScanSample{where: fmt.Sprintf("import_jobs detail %d", i+1), text: detail})
	}
	captured := logBuf.String()
	if strings.Count(captured, "\n") < privScanMinLogLines {
		t.Fatalf("captured %d log lines, want at least %d", strings.Count(captured, "\n"), privScanMinLogLines)
	}
	samples = append(samples, privScanSample{where: "process log", text: captured})

	// cashflow_meta holds one fingerprint key and a 64-hex value, nothing else.
	metaRows, err := e.db.Query(privScanMetaSQL)
	if err != nil {
		t.Fatalf("cashflow_meta: %v", err)
	}
	var metaKeys []string
	for metaRows.Next() {
		var key, value string
		if err := metaRows.Scan(&key, &value); err != nil {
			t.Fatalf("scan cashflow_meta: %v", err)
		}
		metaKeys = append(metaKeys, key)
		if !privScanHexRe.MatchString(value) || len(value) != privScanFingerprint {
			t.Errorf("cashflow_meta %q value is not a %d-hex value", key, privScanFingerprint)
		}
	}
	_ = metaRows.Close()
	if len(metaKeys) != 1 || metaKeys[0] != privScanMetaKey {
		t.Errorf("cashflow_meta keys = %v, want only %q", metaKeys, privScanMetaKey)
	}

	// Scan everything. A hit names where and which needle, never the value.
	scanned := 0
	for _, s := range samples {
		if s.text != "" {
			scanned++
		}
		for _, label := range privScanHits(s.text, needles) {
			t.Errorf("privacy hit: %s matched %s", label, s.where)
		}
	}
	if scanned < privScanMinBodies {
		t.Fatalf("scanned %d non-empty samples, want at least %d", scanned, privScanMinBodies)
	}
}

// TestCashflowPrivacyScanNeedlesFindPlantedForms proves each needle form is
// found in a planted string, so a zero-hit scan cannot be a broken detector.
func TestCashflowPrivacyScanNeedlesFindPlantedForms(t *testing.T) {
	needles := privScanNeedles()
	planted := map[string]string{
		"own cpf digits":                privScanOwnCPFDigits,
		"own cpf formatted":             privScanOwnCPFFmt,
		"company digits":                privScanCompanyDigits,
		"company formatted":             privScanCompanyFmt,
		"ispb " + privScanSalaryISPB:    privScanSalaryISPB,
		"ispb " + privScanProviderISPB:  privScanProviderISPB,
		"ispb " + privScanMarketISPB:    privScanMarketISPB,
		"ispb " + privScanConnectedISPB: privScanConnectedISPB,
		"ispb " + privScanElsewhereISPB: privScanElsewhereISPB,
	}
	if len(needles) != len(planted) {
		t.Fatalf("got %d needles, want %d", len(needles), len(planted))
	}
	for _, n := range needles {
		text, ok := planted[n.label]
		if !ok {
			t.Fatalf("no planted value for needle %q", n.label)
		}
		for _, sample := range []string{
			`{"payer":{"document":"` + text + `"}}`,
			"2026-12-20T03:00:00Z level=info value=" + text + " done",
		} {
			if !n.match(sample) {
				t.Errorf("needle %q missed planted %q in %q", n.label, text, sample)
			}
		}
	}
}

// TestCashflowPrivacyScanNeedlesIgnoreDatesAndAmounts keeps the bare ISPB
// detectors from firing on the dates, ids and amounts the fixture emits.
func TestCashflowPrivacyScanNeedlesIgnoreDatesAndAmounts(t *testing.T) {
	texts := []string{
		"2026-12-20", "20261220", "2026-12-20T03:00:00.000Z",
		"1766200000", "-7700.00", "177700001", "777000011", "877700001x7",
	}
	for _, text := range texts {
		for _, n := range privScanNeedles() {
			if strings.HasPrefix(n.label, "ispb") && n.match(text) {
				t.Errorf("needle %q matched neighbouring digits in %q", n.label, text)
			}
		}
	}
}
