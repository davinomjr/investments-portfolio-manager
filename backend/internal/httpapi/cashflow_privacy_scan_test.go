package httpapi

import (
	"bytes"
	"database/sql"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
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

	privScanTxSalary     = "tx-privscan-salary"
	privScanTxRSU        = "tx-privscan-rsu"
	privScanTxMarket     = "tx-privscan-market"
	privScanTxElsewhere  = "tx-privscan-elsewhere"
	privScanTxConnected  = "tx-privscan-connected"
	privScanTxProvider   = "tx-privscan-provider"
	privScanTxGroceries  = "tx-privscan-groceries"
	privScanTxAnchor     = "tx-privscan-anchor"
	privScanTxMissing    = "tx-privscan-missing"
	privScanSalaryCents  = int64(300000)
	privScanRSUCents     = int64(150000)
	privScanMarketCents  = int64(25000)
	privScanElseCents    = int64(20000)
	privScanConnCents    = int64(-5000)
	privScanProvCents    = int64(-7000)
	privScanGroceryCents = int64(-10000)
	privScanAnchorCents  = int64(-100)

	privScanSearchPath   = "/cashflow/search?q="
	privScanSearchTerm   = "groceries"
	privScanLatestPath   = "/portfolio/import-jobs/latest?source=pluggy_accounts"
	privScanAccountsPath = "/accounts"
	privScanAllPageSize  = "500"
	privScanSmallPage    = "2"

	privScanBucketIncome     = "income"
	privScanBucketSpending   = "spending"
	privScanBucketCommitted  = "committed"
	privScanBucketNotCounted = "not_counted_yet"
	privScanBucketMove       = "move"
	privScanBucketInvest     = "investment_income"

	privScanReasonBank  = "bank_transfers"
	privScanReasonElse  = "own_account_elsewhere"
	privScanReasonUncat = "uncategorized"
	privScanReasonExch  = "exchange"
	privScanReasonBad   = "not-a-reason"
	privScanFakeValue   = "FAKECATVALUE"
	privScanEmptyValue  = ""

	privScanSyncs               = 2
	privScanMinTables           = 5
	privScanMinBodies           = 10
	privScanMinLogLines         = 1
	privScanMinDumpRows         = 10
	privScanFingerprint         = 64
	privScanHexPattern          = `^[0-9a-f]{64}$`
	privScanMetaKey             = "source_fingerprint"
	privScanJobSQL              = `SELECT COALESCE(detail,'') FROM import_jobs ORDER BY id`
	privScanTablesSQL           = `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`
	privScanMetaSQL             = `SELECT key, value FROM cashflow_meta ORDER BY key`
	privScanDropTransactionsSQL = `DROP TABLE transactions`
	privScanFailedLogLine       = "transactions: list failed"
	privScanDateLayout          = time.DateOnly
	privScanMonthsBack          = 2
)

// privScanFixtureIDs is every transaction the fake Pluggy serves.
var privScanFixtureIDs = []string{
	privScanTxSalary, privScanTxRSU, privScanTxMarket, privScanTxElsewhere,
	privScanTxConnected, privScanTxProvider, privScanTxGroceries, privScanTxAnchor,
}

// privScanBuckets is every bucket the classifier can return.
var privScanBuckets = []string{
	privScanBucketIncome, privScanBucketSpending, privScanBucketCommitted,
	privScanBucketNotCounted, privScanBucketMove, privScanBucketInvest,
}

// privScanPrintPkgs are the packages whose non-test sources may not write
// straight to stdout or stderr. Their output goes through log, which the
// scan captures.
var privScanPrintPkgs = []string{"services", "httpapi", "db"}

var (
	// The formatted forms only catch code that formats a document itself.
	// The digit forms catch the raw value wherever it appears.
	privScanOwnCPFRe     = regexp.MustCompile(`(?:^|\D)` + privScanOwnCPFDigits + `(?:\D|$)`)
	privScanCompanyRe    = regexp.MustCompile(`(?:^|\D)` + privScanCompanyDigits + `(?:\D|$)`)
	privScanOwnFmtRe     = regexp.MustCompile(regexp.QuoteMeta(privScanOwnCPFFmt))
	privScanCompanyFmtRe = regexp.MustCompile(regexp.QuoteMeta(privScanCompanyFmt))
	privScanHexRe        = regexp.MustCompile(privScanHexPattern)
	privScanPrintRe      = regexp.MustCompile(`fmt\.Print|\bprintln\(|os\.Stderr|os\.Stdout`)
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

// The rule match strings are written in a different case and accent from the
// stored descriptions, so each rule applies through the folding. Each rule decides
// one fixture row. The match text reaches authenticated row responses only.
const (
	privScanRuleAlpha = "FAKE GROCÉRIES"
	privScanRuleBeta  = "Fake HISTÓRY anchor"
	privScanRuleIDA   = "privscan_alpha"
	privScanRuleIDB   = "privscan_beta"
)

// checkRuleFields fails when rule_match is set without rule_id or the other way round, so a row no rule
// decided carries neither.
func checkRuleFields(t *testing.T, where string, item models.CashflowTransaction) {
	t.Helper()
	if (item.RuleID == nil) != (item.RuleMatch == nil) {
		t.Errorf("%s row %s: rule_id nil=%v but rule_match nil=%v", where, item.ID, item.RuleID == nil, item.RuleMatch == nil)
	}
}

// privScanRules: alpha moves the groceries row to Subscriptions; beta flags the
// history anchor as a generic transfer, so it also lands in To Review.
func privScanRules() []config.CashflowRule {
	return []config.CashflowRule{
		{ID: privScanRuleIDA, Match: privScanRuleAlpha, AccountType: config.RuleAccountBank,
			Direction: config.RuleDirectionDebit, Category: "Subscriptions"},
		{ID: privScanRuleIDB, Match: privScanRuleBeta, AccountType: config.RuleAccountBank,
			Direction: config.RuleDirectionDebit, Class: "generic_transfer"},
	}
}

const privScanStoreRuleSQL = `INSERT INTO cashflow_rules(id, position, "match", account_type, direction, class, category, move_type, revision, created_at)
	VALUES(?, ?, ?, ?, ?, ?, ?, '', 1, '2026-01-01T00:00:00Z')`

// privScanRuleNeedles are the exact configured match strings, checked by
// substring over every sample except the authenticated rule responses.
func privScanRuleNeedles() []privScanNeedle {
	var out []privScanNeedle
	for _, s := range []string{privScanRuleAlpha, privScanRuleBeta} {
		text := s
		out = append(out, privScanNeedle{label: "needle " + text, match: func(in string) bool {
			return strings.Contains(in, text)
		}})
	}
	return out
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
	// ruleTextOK marks an authenticated response that may carry rule match text.
	ruleTextOK bool
	text       string
}

// privScanSetup builds the fake world: bank taxNumber is the own CPF, the
// config lists the fake company and ISPBs, and each row carries the fake
// document and ISPB fields the classifier reads.
func privScanSetup(t *testing.T) *e2eFixture {
	t.Helper()
	now := time.Now().In(e2eBRT)
	cur := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, e2eBRT)
	m2 := cur.AddDate(0, -privScanMonthsBack, 0)
	type row struct {
		id, desc, typ, category, payerDoc, payerISPB, recvDoc, recvISPB string
		cents                                                           int64
		date                                                            time.Time
	}
	rows := []row{
		{id: privScanTxSalary, desc: "fake salary deposit", typ: e2eTxCredit, category: e2eSalaryCat, payerDoc: privScanOwnCPFDigits, payerISPB: privScanSalaryISPB, recvDoc: privScanOwnCPFDigits, cents: privScanSalaryCents, date: m2.AddDate(0, 0, 4)},
		{id: privScanTxRSU, desc: "fake rsu vest", typ: e2eTxCredit, payerDoc: privScanCompanyDigits, payerISPB: privScanProviderISPB, recvDoc: privScanOwnCPFDigits, cents: privScanRSUCents, date: m2.AddDate(0, 0, 9)},
		{id: privScanTxMarket, desc: "fake marketplace sale", typ: e2eTxCredit, payerDoc: privScanOwnCPFDigits, payerISPB: privScanMarketISPB, recvDoc: privScanOwnCPFDigits, cents: privScanMarketCents, date: m2.AddDate(0, 0, 11)},
		{id: privScanTxElsewhere, desc: "fake own elsewhere", typ: e2eTxCredit, payerDoc: privScanOwnCPFDigits, payerISPB: privScanElsewhereISPB, recvDoc: privScanOwnCPFDigits, cents: privScanElseCents, date: m2.AddDate(0, 0, 14)},
		{id: privScanTxConnected, desc: "fake bank transfer", typ: e2eTxDebit, category: e2eTransferCat, recvDoc: privScanOwnCPFDigits, recvISPB: privScanConnectedISPB, cents: privScanConnCents, date: m2.AddDate(0, 0, 16)},
		{id: privScanTxProvider, desc: "fake provider payment", typ: e2eTxDebit, recvDoc: privScanCompanyDigits, recvISPB: privScanProviderISPB, payerDoc: privScanOwnCPFDigits, cents: privScanProvCents, date: m2.AddDate(0, 0, 18)},
		{id: privScanTxGroceries, desc: "fake groceries", typ: e2eTxDebit, category: e2eGroceriesCat, cents: privScanGroceryCents, date: m2.AddDate(0, 0, 21)},
		{id: privScanTxAnchor, desc: "fake history anchor", typ: e2eTxDebit, category: e2eGroceriesCat, cents: privScanAnchorCents, date: cur.AddDate(0, -3, 0)},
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
	cfg.Cashflow.Rules = privScanRules()
	database := newTestDB(t)
	// Startup runs this before serving, and it is what writes cashflow_meta.
	if _, err := db.ResetHistoryOnSourceChange(database, cfg.Cashflow.SourceComplete(), cfg.Cashflow.SourceFingerprint()); err != nil {
		t.Fatalf("source fingerprint: %v", err)
	}
	for i, r := range cfg.Cashflow.Rules {
		if _, err := database.Exec(privScanStoreRuleSQL, r.ID, len(cfg.Cashflow.Rules)-i, r.Match, r.AccountType, r.Direction, r.Class, r.Category); err != nil {
			t.Fatalf("store rule %s: %v", r.ID, err)
		}
	}
	svc := services.New(database, cfg)
	e := &e2eFixture{t: t, db: database, fake: fake, h: New(svc, cfg), cur: cur}
	for _, m := range []struct{ cat, class, owner string }{
		{e2eSalaryCat, e2eSalaryClass, ""},
		{e2eGroceriesCat, e2eSpendingClass, e2eGroceriesName},
		{e2eTransferCat, e2eGenericClass, ""},
	} {
		if _, err := database.Exec(e2eMapSQL, m.cat, m.class, m.owner); err != nil {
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

// privScanSync triggers the accounts job, polls it to completion and returns
// the 202 body. It also checks the fake Pluggy transactions endpoint was hit.
func privScanSync(t *testing.T, e *e2eFixture) string {
	t.Helper()
	before := e.fake.Requests(e2ePathPluggyTxs)
	rec := privScanRaw(t, e.h, http.MethodPost, e2ePathSync, "", true)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("trigger status = %d, want 202: %s", rec.Code, rec.Body.String())
	}
	job := mustDecodeJSON[models.ImportJobResponse](t, bytes.NewBufferString(rec.Body.String()))
	deadline := time.Now().Add(e2ePollTimeout)
	for {
		var status, detail string
		if err := e.db.QueryRow(e2eJobSQL, job.ID).Scan(&status, &detail); err != nil {
			t.Fatalf("load job %d: %v", job.ID, err)
		}
		if status != e2eJobRunning {
			if status != e2eJobCompleted {
				t.Fatalf("job %d status = %q, want completed", job.ID, status)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job %d still running after %s", job.ID, e2ePollTimeout)
		}
		time.Sleep(e2ePollEvery)
	}
	if after := e.fake.Requests(e2ePathPluggyTxs); after <= before {
		t.Fatalf("pluggy transactions requests = %d after sync, was %d: sync did not fetch", after, before)
	}
	return rec.Body.String()
}

// privScanDumpTables reads every table sqlite_master lists, every column,
// CAST to text so numbers and blobs are covered. Returns the text and the
// per-table row counts.
func privScanDumpTables(t *testing.T, database *sql.DB) (string, map[string]int) {
	t.Helper()
	tableRows, err := database.Query(privScanTablesSQL)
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
		// Rule match text is the owner's stored setting, so the dump leaves that one column out.
		query := fmt.Sprintf(`SELECT * FROM "%s"`, table)
		if table == "cashflow_rules" {
			query = `SELECT id, position, account_type, direction, class, category, move_type, revision, created_at FROM cashflow_rules`
		}
		rows, err := database.Query(query)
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

func privScanCollectJobDetails(t *testing.T, database *sql.DB) []string {
	t.Helper()
	rows, err := database.Query(privScanJobSQL)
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
	// Rule match text is allowed in these authenticated responses only.
	getRules := func(where, path string) string {
		body := get(where, path)
		samples[len(samples)-1].ruleTextOK = true
		return body
	}

	// Two syncs. A clean run logs little by design, so the log is scanned
	// whatever it holds; direct stdout and stderr writes are covered by
	// TestCashflowPrivacyScanNoDirectPrints.
	for i := 0; i < privScanSyncs; i++ {
		capture(fmt.Sprintf("sync trigger %d", i+1), privScanSync(t, e))
	}
	get("import job latest", privScanLatestPath)
	get("accounts", privScanAccountsPath)

	summaryBody := getRules("summary", e2ePathSummary)
	summary := mustDecodeJSON[models.CashflowSummary](t, bytes.NewBufferString(summaryBody))
	wantRules := []models.CashflowRuleCounts{
		{ID: privScanRuleIDA, Match: privScanRuleAlpha, Applied: 1, Changed: 1},
		{ID: privScanRuleIDB, Match: privScanRuleBeta, Applied: 1, Changed: 1},
	}
	if !slices.Equal(summary.Rules, wantRules) {
		t.Fatalf("summary rules = %+v, want %+v", summary.Rules, wantRules)
	}

	// Every bucket, every page. The ids collected here must be the fixture ids.
	seen := map[string]bool{}
	ruleIDs := map[string]*string{}
	ruleMatches := map[string]*string{}
	for _, bucket := range privScanBuckets {
		for page := 1; ; page++ {
			path := fmt.Sprintf("%s?bucket=%s&page_size=%s&page=%d", e2ePathTransactions, bucket, privScanAllPageSize, page)
			body := getRules(fmt.Sprintf("transactions bucket %s page %d", bucket, page), path)
			pageData := mustDecodeJSON[models.CashflowTransactionsPage](t, bytes.NewBufferString(body))
			for _, item := range pageData.Items {
				seen[item.ID] = true
				ruleIDs[item.ID] = item.RuleID
				ruleMatches[item.ID] = item.RuleMatch
				checkRuleFields(t, "transactions", item)
			}
			if len(pageData.Items) == 0 || page*pageData.PageSize >= pageData.Total {
				break
			}
		}
	}
	for _, id := range privScanFixtureIDs {
		if !seen[id] {
			t.Errorf("fixture transaction %s missing from every bucket", id)
		}
	}
	if len(seen) != len(privScanFixtureIDs) {
		t.Errorf("transactions across buckets = %d ids, want %d fixture ids", len(seen), len(privScanFixtureIDs))
	}
	wantTxRule := map[string][2]string{
		privScanTxGroceries: {privScanRuleIDA, privScanRuleAlpha},
		privScanTxAnchor:    {privScanRuleIDB, privScanRuleBeta},
	}
	for id, want := range wantTxRule {
		if got := ruleIDs[id]; got == nil || *got != want[0] {
			t.Errorf("transaction %s rule_id = %v, want %q", id, got, want[0])
		}
		if got := ruleMatches[id]; got == nil || *got != want[1] {
			t.Errorf("transaction %s rule_match = %v, want %q", id, got, want[1])
		}
	}

	getRules("transactions all pages", e2ePathTransactions+"?page_size="+privScanSmallPage)
	getRules("transactions page 2", e2ePathTransactions+"?page_size="+privScanSmallPage+"&page=2")
	for _, reason := range []string{privScanReasonBank, privScanReasonElse, privScanReasonUncat, privScanReasonExch} {
		getRules("review "+reason, e2ePathReview+"?reason="+reason+"&page_size="+privScanSmallPage)
	}
	getRules("review all", e2ePathReview+"?page_size="+privScanSmallPage)
	reviewBody := getRules("review bank_transfers full", e2ePathReview+"?reason="+privScanReasonBank+"&page_size="+privScanAllPageSize)
	reviewPage := mustDecodeJSON[models.CashflowReviewPage](t, bytes.NewBufferString(reviewBody))
	reviewRule, reviewMatch := (*string)(nil), (*string)(nil)
	for _, item := range reviewPage.Items {
		checkRuleFields(t, "review", item.CashflowTransaction)
		if item.ID == privScanTxAnchor {
			reviewRule, reviewMatch = item.RuleID, item.RuleMatch
		}
	}
	if reviewRule == nil || *reviewRule != privScanRuleIDB {
		t.Errorf("review row %s rule_id = %v, want %q", privScanTxAnchor, reviewRule, privScanRuleIDB)
	}
	if reviewMatch == nil || *reviewMatch != privScanRuleBeta {
		t.Errorf("review row %s rule_match = %v, want %q", privScanTxAnchor, reviewMatch, privScanRuleBeta)
	}

	// The needle values as queries: they must match nothing and echo nothing.
	for name, q := range map[string]string{
		"search own cpf digits": privScanOwnCPFDigits,
		"search company digits": privScanCompanyDigits,
		"search company fmt":    privScanCompanyFmt,
		"search own cpf fmt":    privScanOwnCPFFmt,
		"search salary ispb":    privScanSalaryISPB,
		"search groceries":      privScanSearchTerm,
	} {
		rec := privScanRaw(t, e.h, http.MethodGet, privScanSearchPath+q, "", true)
		if rec.Code == http.StatusInternalServerError {
			t.Fatalf("%s: status 500", name)
		}
		capture(name, rec.Body.String())
		// The groceries term matches a row the rule decides, so its response carries the rule's match text.
		if name == "search groceries" {
			samples[len(samples)-1].ruleTextOK = true
		}
	}
	searchBody := getRules("search groceries rule", privScanSearchPath+privScanSearchTerm)
	searchPage := mustDecodeJSON[models.CashflowTransactionsPage](t, bytes.NewBufferString(searchBody))
	searchRule, searchMatch := (*string)(nil), (*string)(nil)
	for _, item := range searchPage.Items {
		checkRuleFields(t, "search", item)
		if item.ID == privScanTxGroceries {
			searchRule, searchMatch = item.RuleID, item.RuleMatch
		}
	}
	if searchRule == nil || *searchRule != privScanRuleIDA {
		t.Errorf("search row %s rule_id = %v, want %q", privScanTxGroceries, searchRule, privScanRuleIDA)
	}
	if searchMatch == nil || *searchMatch != privScanRuleAlpha {
		t.Errorf("search row %s rule_match = %v, want %q", privScanTxGroceries, searchMatch, privScanRuleAlpha)
	}

	// Override success, then a 404 and a set of 400 bodies.
	if rec := privScanRaw(t, e.h, http.MethodPatch, fmt.Sprintf(e2ePathOverrideFmt, privScanTxSalary), e2eOffsetPatch, true); rec.Code != http.StatusOK {
		t.Fatalf("override success status = %d", rec.Code)
	} else {
		capture("override success", rec.Body.String())
	}
	if rec := privScanRaw(t, e.h, http.MethodPatch, fmt.Sprintf(e2ePathOverrideFmt, privScanTxMissing), `{"reviewed":true}`, true); rec.Code != http.StatusNotFound {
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
		rec := privScanRaw(t, e.h, http.MethodPatch, fmt.Sprintf(e2ePathOverrideFmt, privScanTxSalary), body, true)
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
		"401 override": privScanRaw(t, e.h, http.MethodPatch, fmt.Sprintf(e2ePathOverrideFmt, privScanTxSalary), e2eOffsetPatch, false),
		"401 search":   privScanRaw(t, e.h, http.MethodGet, privScanSearchPath+privScanSearchTerm, "", false),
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
	needles := append(privScanNeedles(), privScanRuleNeedles()...)
	scanned := 0
	for _, s := range samples {
		if s.text != "" {
			scanned++
		}
		checked := needles
		if s.ruleTextOK {
			checked = privScanNeedles()
		}
		for _, label := range privScanHits(s.text, checked) {
			t.Errorf("privacy hit: %s matched %s", label, s.where)
		}
	}
	if scanned < privScanMinBodies {
		t.Fatalf("scanned %d non-empty samples, want at least %d", scanned, privScanMinBodies)
	}
}

// TestCashflowPrivacyScanNoDirectPrints fails if a non-test source in the
// packages the scan covers writes straight to stdout or stderr. Such output
// bypasses the log buffer the scan reads, so it would go unscanned.
func TestCashflowPrivacyScanNoDirectPrints(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	internal := filepath.Dir(filepath.Dir(thisFile))
	for _, pkg := range privScanPrintPkgs {
		root := filepath.Join(internal, pkg)
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "vendor" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if loc := privScanPrintRe.FindIndex(data); loc != nil {
				rel, _ := filepath.Rel(internal, path)
				t.Errorf("direct stdout/stderr write in %s", rel)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", pkg, err)
		}
	}
}

// TestCashflowPrivacyScanPrintPatternFindsWrites proves the print detector
// matches each form it is meant to, so the walk above cannot pass vacuously.
func TestCashflowPrivacyScanPrintPatternFindsWrites(t *testing.T) {
	for _, s := range []string{
		`fmt.Printf("x")`,
		`fmt.Println(x)`,
		`println("x")`,
		`fmt.Fprintln(os.Stderr, x)`,
		`os.Stdout.Write(b)`,
	} {
		if !privScanPrintRe.MatchString(s) {
			t.Errorf("print pattern missed %q", s)
		}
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
