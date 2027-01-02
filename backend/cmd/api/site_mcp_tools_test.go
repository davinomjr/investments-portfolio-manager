package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"investments-portfolio-manager/backend/internal/cashflowfake"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/testfixture"
)

const (
	siteOldVersion   = "2025-11-25"
	servicesPkg      = "investments-portfolio-manager/backend/internal/services."
	siteTDTicker     = "TDIPCA2035"
	siteTDPrice      = 3187.25
	siteFXRate       = 5.4137
	siteFXSource     = "frankfurter"
	siteTesouroWait  = 60
	siteMinSecretLen = 4
)

// siteFakeSymbols are the fake price service's answers, by Yahoo symbol: .SA for reais, plain for dollars.
// Each price differs from the price stored in the fake data, so a stored price can't pass for a fetched one.
var siteFakeSymbols = map[string]float64{
	"FAKS3.SA": 41.27, "FAKT4.SA": 19.85, "FAKN3.SA": 13.50, "FAKF11.SA": 104.60, "FAKM11.SA": 93.10,
	"FAKE11.SA": 127.80, "FAKB34.SA": 58.40, "FAKEOTHER.SA": 399.90,
	"FKUS": 212.75, "FKIE": 108.35, "FKOPT": 6.05, "FKFUT": 318.40, "FKCASH": 1.02, "FKWAR": 2.91,
}

// siteSectionsLots are the five groups of get_fixed_income_lots, each of which must have a row.
var siteSectionsLots = []string{"active", "active_no_due_date", "reported_as_withdrawn_by_bank", "other_status", "not_in_latest_sync"}

// siteToolArgs are the arguments each tool is called with. A tool the server lists with no entry here fails the test.
var siteToolArgs = map[string]string{
	"check_connection":         `{}`,
	"get_cash_flow_overview":   `{}`,
	"get_spending_by_category": `{}`,
	"get_commitments":          `{}`,
	"list_transactions":        `{}`,
	"get_positions":            `{}`,
	"get_fixed_income_lots":    `{}`,
	"get_portfolio_history":    `{"interval":"monthly"}`,
}

// siteFakeQuotes stands in for the four public price and rate addresses. The build points each one here.
type siteFakeQuotes struct {
	mu   sync.Mutex
	hits map[string]int
	base string
}

func (f *siteFakeQuotes) count(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hits[key]++
}

func (f *siteFakeQuotes) n(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits[key]
}

// ldflags sets the four addresses in this tree's services package for the test build.
func (f *siteFakeQuotes) ldflags() string {
	return strings.Join([]string{
		"-X " + servicesPkg + "yahooChartURL=" + f.base + "/yahoo/%s?interval=1d&range=1d",
		"-X " + servicesPkg + "tesouroDiretoCSVURL=" + f.base + "/tesouro.csv",
		"-X " + servicesPkg + "awesomeUSDBRLURL=" + f.base + "/awesome",
		"-X " + servicesPkg + "frankfurterUSDBRLURL=" + f.base + "/frankfurter",
	}, " ")
}

// startSiteFakeQuotes serves fixed prices, a Tesouro table dated today, and two rate services. The first rate
// service always fails, so the second must answer.
func startSiteFakeQuotes(t *testing.T, today time.Time) *siteFakeQuotes {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for fake quotes: %v", err)
	}
	f := &siteFakeQuotes{hits: map[string]int{}, base: "http://" + ln.Addr().String()}
	mux := http.NewServeMux()
	mux.HandleFunc("/yahoo/", func(w http.ResponseWriter, r *http.Request) {
		symbol := strings.TrimPrefix(r.URL.Path, "/yahoo/")
		f.count("yahoo")
		f.count("yahoo " + symbol)
		price, ok := siteFakeSymbols[symbol]
		if !ok {
			http.NotFound(w, r)
			return
		}
		currency := "USD"
		if strings.HasSuffix(symbol, ".SA") {
			currency = "BRL"
		}
		fmt.Fprintf(w, `{"chart":{"result":[{"meta":{"currency":%q,"symbol":%q,"regularMarketPrice":%v,"chartPreviousClose":%v,"regularMarketTime":%d}}],"error":null}}`,
			currency, symbol, price, price, time.Now().Unix())
	})
	mux.HandleFunc("/tesouro.csv", func(w http.ResponseWriter, _ *http.Request) {
		f.count("tesouro")
		pu := strings.ReplaceAll(fmt.Sprintf("%.2f", siteTDPrice), ".", ",")
		fmt.Fprintf(w, "Tipo Titulo;Data Vencimento;Data Base;Taxa Compra Manha;Taxa Venda Manha;PU Compra Manha;PU Venda Manha\n"+
			"Tesouro IPCA+;15/05/2035;%s;5,10;5,20;3190,00;%s\n", today.Format("02/01/2006"), pu)
	})
	mux.HandleFunc("/awesome", func(w http.ResponseWriter, r *http.Request) {
		f.count("awesome")
		http.Error(w, "unavailable", http.StatusInternalServerError)
	})
	mux.HandleFunc("/frankfurter", func(w http.ResponseWriter, _ *http.Request) {
		f.count("frankfurter")
		fmt.Fprintf(w, `{"amount":1.0,"base":"USD","date":%q,"rates":{"BRL":%v}}`, today.Format(time.DateOnly), siteFXRate)
	})
	srv := httptest.NewUnstartedServer(mux)
	_ = srv.Listener.Close()
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)
	return f
}

// startSiteNoHTTPS is the HTTPS proxy of the backend. Every HTTPS address other than the four faked ones reaches
// it, and any such call fails the test.
func startSiteNoHTTPS(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("request through the HTTPS proxy to %s", r.Host)
		http.Error(w, "refused", http.StatusForbidden)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// Named SQL, so every query the test runs is in one place.
const (
	siteCardSQL             = `SELECT id FROM accounts WHERE type = 'CREDIT' LIMIT 1`
	siteSpendingCategorySQL = `SELECT pluggy_category_id FROM transactions WHERE account_id = ?
		AND pluggy_category_id IN (SELECT pluggy_category_id FROM cashflow_category_map WHERE class = 'spending') LIMIT 1`
	siteStoredQuotesSQL  = `SELECT a.ticker, q.last_price FROM asset_quotes q JOIN assets a ON a.id = q.asset_id`
	siteAccountNamesSQL  = `SELECT name FROM accounts`
	siteDescriptionsSQL  = `SELECT description FROM transactions`
	siteTextIDColumnsSQL = `SELECT m.name, p.name FROM sqlite_master m JOIN pragma_table_info(m.name) p
		WHERE m.type = 'table' AND p.type = 'TEXT' AND (p.name = 'id' OR substr(p.name, -3) = '_id')`
	// The table and column names come only from siteIDColumns, never from input.
	siteTextValuesSQL = `SELECT DISTINCT "%s" FROM "%s" WHERE "%s" IS NOT NULL AND "%s" <> ''`
	siteRuleSQL       = `INSERT INTO cashflow_rules(id, position, "match", account_type, direction, class, category, move_type, revision, created_at)
		VALUES('fake-rule-site', 1, 'FAKE RULE SITE', 'BANK', 'debit', 'spending', 'Eating Out', '', 1, ?)`
	siteOverrideSQL = `INSERT INTO transaction_overrides(transaction_id, category, updated_at) VALUES('fake-tx-0001', 'Eating Out', ?)`
	siteTaxIDSQL    = `UPDATE asset_metadata SET tax_id = 'FAKE-TAX-SITE' WHERE id = (SELECT MIN(id) FROM asset_metadata)`
)

// siteIDColumns is every text id column the stored data has. A text id column missing here fails the test.
// The table is searched by value: plain numbers are left out, because they would match by accident.
var siteIDColumns = []struct{ table, column, kind string }{
	{"accounts", "id", "account id"},
	{"accounts", "item_id", "connection id"},
	{"pluggy_items", "item_id", "connection id"},
	{"cashflow_provider_activation", "item_id", "connection id"},
	{"fixed_income_lots", "id", "deposit id"},
	{"fixed_income_lots", "item_id", "connection id"},
	{"credit_card_bills", "id", "bill id"},
	{"credit_card_bills", "account_id", "account id"},
	{"transactions", "id", "transaction id"},
	{"transactions", "account_id", "account id"},
	{"transactions", "bill_id", "bill id"},
	{"transactions", "pluggy_category_id", "category id"},
	{"transaction_overrides", "transaction_id", "transaction id"},
	{"cashflow_category_map", "pluggy_category_id", "category id"},
	{"cashflow_rules", "id", "rule id"},
	{"asset_metadata", "tax_id", "tax id"},
}

// siteSecret is one stored value that no output may hold. The kind names it in a failure, the value never is.
type siteSecret struct{ kind, value string }

// siteAddPendingPurchase adds a pending card purchase on the 15th of next month. No scenario has a later installment,
// so get_commitments needs one for its future months.
func siteAddPendingPurchase(t *testing.T, d *sql.DB, today time.Time) {
	t.Helper()
	var card, category string
	if err := d.QueryRow(siteCardSQL).Scan(&card); err != nil {
		t.Fatalf("card: %v", err)
	}
	if err := d.QueryRow(siteSpendingCategorySQL, card).Scan(&category); err != nil {
		t.Fatalf("category: %v", err)
	}
	next := time.Date(today.Year(), today.Month()+1, 15, 0, 0, 0, 0, today.Location())
	if err := testfixture.InsertTransaction(t, d, testfixture.Row{
		ID: "fake-tx-site-committed", AccountID: card, Date: next.Format(time.DateOnly),
		Description: testfixture.Description("site installment"), Amount: 150.00, Type: "DEBIT", Status: "PENDING",
		PluggyCategoryID: category,
	}); err != nil {
		t.Fatalf("add pending purchase: %v", err)
	}
}

// siteSeedStoredIDs gives the three id columns the scenario leaves empty one value each, so each search finds something.
func siteSeedStoredIDs(t *testing.T, d *sql.DB, today time.Time) {
	t.Helper()
	stamp := today.Format(time.RFC3339)
	if _, err := d.Exec(siteRuleSQL, stamp); err != nil {
		t.Fatalf("seed rule: %v", err)
	}
	if _, err := d.Exec(siteOverrideSQL, stamp); err != nil {
		t.Fatalf("seed override: %v", err)
	}
	if _, err := d.Exec(siteTaxIDSQL); err != nil {
		t.Fatalf("seed tax id: %v", err)
	}
}

// siteQueryStrings returns the non-null first column of a query, one value per row.
func siteQueryStrings(t *testing.T, d *sql.DB, query string) []string {
	t.Helper()
	rows, err := d.Query(query)
	if err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	var out []string
	for rows.Next() {
		var s sql.NullString
		if err := rows.Scan(&s); err != nil {
			_ = rows.Close()
			t.Fatalf("scan: %v", err)
		}
		if s.Valid {
			out = append(out, s.String)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	if err := rows.Close(); err != nil {
		t.Fatalf("close rows: %v", err)
	}
	return out
}

// siteStoredQuotes returns the price stored for each ticker in the fake data, before the site runs.
func siteStoredQuotes(t *testing.T, d *sql.DB) map[string]float64 {
	t.Helper()
	rows, err := d.Query(siteStoredQuotesSQL)
	if err != nil {
		t.Fatalf("stored quotes: %v", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]float64{}
	for rows.Next() {
		var ticker string
		var price sql.NullFloat64
		if err := rows.Scan(&ticker, &price); err != nil {
			t.Fatalf("scan stored quote: %v", err)
		}
		if price.Valid {
			out[ticker] = price.Float64
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("stored quotes: %v", err)
	}
	return out
}

// siteAllDigits reports whether s is a non-empty run of digits.
func siteAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// siteStoredSecrets returns every stored id, name and description, with its kind. Each query must find a value.
func siteStoredSecrets(t *testing.T, d *sql.DB) []siteSecret {
	t.Helper()
	var out []siteSecret
	listed := map[string]bool{}
	for _, c := range siteIDColumns {
		listed[c.table+"."+c.column] = true
		kept := 0
		for _, v := range siteQueryStrings(t, d, fmt.Sprintf(siteTextValuesSQL, c.column, c.table, c.column, c.column)) {
			if siteAllDigits(v) {
				continue
			}
			kept++
			out = append(out, siteSecret{c.kind, v})
		}
		if kept == 0 {
			t.Errorf("%s.%s has no value that is not a plain number, so its search covers nothing", c.table, c.column)
		}
	}
	rows, err := d.Query(siteTextIDColumnsSQL)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	var schema [][2]string
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			_ = rows.Close()
			t.Fatalf("scan schema: %v", err)
		}
		schema = append(schema, [2]string{table, column})
	}
	if err := rows.Close(); err != nil {
		t.Fatalf("close schema rows: %v", err)
	}
	for _, tc := range schema {
		if !listed[tc[0]+"."+tc[1]] {
			t.Errorf("text id column %s.%s is not searched: add it to siteIDColumns", tc[0], tc[1])
		}
	}
	for _, kind := range []struct{ kind, query string }{{"account name", siteAccountNamesSQL}, {"transaction description", siteDescriptionsSQL}} {
		kept := 0
		for _, v := range siteQueryStrings(t, d, kind.query) {
			if len(v) >= siteMinSecretLen {
				kept++
				out = append(out, siteSecret{kind.kind, v})
			}
		}
		if kept == 0 {
			t.Errorf("no %s in the fake data, so its search covers nothing", kind.kind)
		}
	}
	return out
}

// siteEveryToolEnv is the backend's environment: the fake scenario's own settings, the key's hash, quotes on, and the
// HTTPS proxy. Only those settings and the paths are set, so the owner's shell plays no part.
func siteEveryToolEnv(res cashflowfake.Result, dir, dbPath, pwHash, keyHash, proxy string) []string {
	vars := map[string]string{
		"PATH":           os.Getenv("PATH"),
		"HOME":           os.Getenv("HOME"),
		"DATA_CACHE_DIR": filepath.Join(dir, "cache"),
	}
	for _, e := range cashflowfake.EnvFor(res, cashflowfake.ScenarioHistory, false, false) {
		vars[e.Name] = e.Value
	}
	vars["DATABASE_URL"] = dbPath
	vars["AUTH_PASSWORD"] = pwHash
	vars["AUTH_JWT_SECRET"] = rollbackJWTSecret
	vars["MCP_KEY_SHA256"] = keyHash
	vars["QUOTES_ENABLED"] = "true"
	vars["HTTPS_PROXY"] = proxy
	out := make([]string, 0, len(vars))
	for k, v := range vars {
		out = append(out, k+"="+v)
	}
	return out
}

// siteRPC is a JSON-RPC answer. Only the fields the test reads are named.
type siteRPC struct {
	Result struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
		Tools   []struct {
			Name string `json:"name"`
		} `json:"tools"`
	} `json:"result"`
	Error json.RawMessage `json:"error"`
}

// siteSection is one named group of a result page.
type siteSection struct {
	Name string           `json:"name"`
	Rows []map[string]any `json:"rows"`
}

// sitePage is the result page most tools return.
type sitePage struct {
	Sections []siteSection  `json:"sections"`
	Totals   map[string]any `json:"totals"`
}

func pageSectionRows(page sitePage, name string) []map[string]any {
	for _, s := range page.Sections {
		if s.Name == name {
			return s.Rows
		}
	}
	return nil
}

// siteToolProblems returns what is wrong with one tool's answer. Each tool has its own check, so a header with
// no rows counts as empty.
func siteToolProblems(name, text string, today time.Time) []string {
	var obj map[string]any
	if err := json.Unmarshal([]byte(text), &obj); err != nil {
		return []string{"answer is not a JSON object"}
	}
	var page sitePage
	_ = json.Unmarshal([]byte(text), &page)
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	switch name {
	case "check_connection":
		if obj["status"] != "connected" {
			add("status = %v", obj["status"])
		}
		if obj["date"] != today.Format(time.DateOnly) {
			add("date = %v, want today", obj["date"])
		}
	case "get_cash_flow_overview":
		for _, key := range []string{"page_average_spending", "review_average_spending"} {
			avg, _ := obj[key].(map[string]any)
			if avg == nil || avg["total"] == nil {
				add("%s has no total", key)
			}
		}
	case "get_spending_by_category":
		cats, _ := obj["categories"].([]any)
		if len(cats) == 0 {
			add("no categories")
		}
		priced := false
		for _, c := range cats {
			if m, ok := c.(map[string]any); ok && m["page_average"] != nil {
				priced = true
			}
		}
		if !priced {
			add("no category has a page average")
		}
	case "get_commitments":
		if len(pageSectionRows(page, "future_months")) == 0 {
			add("no future_months row")
		}
		if len(pageSectionRows(page, "card_bills")) == 0 {
			add("no card_bills row")
		}
	case "list_transactions":
		if len(pageSectionRows(page, "transactions")) == 0 {
			add("no transaction rows")
		}
		if len(page.Totals) == 0 {
			add("no totals")
		}
	case "get_positions":
		rows := pageSectionRows(page, "positions")
		if len(rows) == 0 {
			add("no position rows")
		}
		if len(page.Totals) == 0 {
			add("no totals")
		}
		byTicker := map[string]map[string]any{}
		for _, r := range rows {
			if tk, ok := r["ticker"].(string); ok {
				byTicker[tk] = r
			}
		}
		for sym, price := range siteFakeSymbols {
			tk := strings.TrimSuffix(sym, ".SA")
			// The tool shows this holding's ticker built from its name.
			if tk == "FAKEOTHER" {
				tk = "FAKEOTHERHOLDING"
			}
			row, ok := byTicker[tk]
			if !ok {
				add("no position %s", tk)
				continue
			}
			if got, _ := row["last_price"].(float64); got != price {
				add("%s last_price = %v, want %v", tk, row["last_price"], price)
			}
		}
		td := byTicker[siteTDTicker]
		if got, _ := td["last_price"].(float64); got != siteTDPrice {
			add("%s last_price = %v, want %v", siteTDTicker, td["last_price"], siteTDPrice)
		}
		if td["price_old"] != false {
			add("%s price_old = %v, want false", siteTDTicker, td["price_old"])
		}
		if td["price_date"] != today.Format(time.DateOnly) {
			add("%s price_date = %v, want today", siteTDTicker, td["price_date"])
		}
		dollar := false
		for _, r := range rows {
			d, ok := r["dollar_rate"].(map[string]any)
			if !ok {
				continue
			}
			dollar = true
			if d["source"] != siteFXSource || d["rate"] != siteFXRate {
				add("dollar rate = %v from %v, want %v from %s", d["rate"], d["source"], siteFXRate, siteFXSource)
			}
		}
		if !dollar {
			add("no position carries a dollar rate")
		}
	case "get_fixed_income_lots":
		for _, group := range siteSectionsLots {
			if len(pageSectionRows(page, group)) == 0 {
				add("no %s row", group)
			}
		}
	case "get_portfolio_history":
		points := pageSectionRows(page, "points")
		wide := false
		for _, p := range points {
			if m, ok := p["by_asset_type"].(map[string]any); ok && len(m) >= 4 {
				wide = true
			}
		}
		if !wide {
			add("no point with four asset types")
		}
		removed := pageSectionRows(page, "removed_positions")
		nullValue := false
		for _, r := range removed {
			if v, ok := r["value_brl"]; ok && v == nil {
				nullValue = true
			}
		}
		if !nullValue {
			add("no removed position with a null value")
		}
	default:
		add("no data check for this tool")
	}
	return problems
}

// siteTesouroLoaded reports whether get_positions shows the Tesouro price.
func siteTesouroLoaded(text string) bool {
	var page sitePage
	if err := json.Unmarshal([]byte(text), &page); err != nil {
		return false
	}
	for _, r := range pageSectionRows(page, "positions") {
		if r["ticker"] == siteTDTicker {
			got, _ := r["last_price"].(float64)
			return got == siteTDPrice
		}
	}
	return false
}

// everyToolRun sends the MCP requests of one handshake through the site and counts the tool calls.
type everyToolRun struct {
	site  *rollbackProc
	calls map[string]int
	next  int
}

// callTool sends one tools/call and returns the text of its answer. A failed call fails the test.
func (r *everyToolRun) callTool(t *testing.T, version, name string) string {
	t.Helper()
	r.next++
	args := siteToolArgs[name]
	var headers []string
	var params string
	if version == siteMCPVersion {
		meta := fmt.Sprintf(siteMCPMetaClient, siteMCPVersion)
		params = fmt.Sprintf(`{"name":%q,"arguments":%s,%s}`, name, args, meta)
		headers = versionHeaders(version, "tools/call", name, true)
	} else {
		params = fmt.Sprintf(`{"name":%q,"arguments":%s}`, name, args)
		headers = versionHeaders(version, "", "", false)
	}
	r.calls[name]++
	status, out, _ := rawMCP(t, r.site, headers, rpcBody(r.next, "tools/call", params), false, false)
	if status != http.StatusOK {
		t.Errorf("%s %s: status %d: %s", version, name, status, out)
		return ""
	}
	var resp siteRPC
	if err := json.Unmarshal(out, &resp); err != nil {
		t.Errorf("%s %s: decode answer: %v", version, name, err)
		return ""
	}
	if len(resp.Error) > 0 || resp.Result.IsError || len(resp.Result.Content) != 1 {
		t.Errorf("%s %s: answer is an error or has no single text: %s", version, name, out)
		return ""
	}
	return resp.Result.Content[0].Text
}

// listTools returns the names the server lists for one handshake.
func (r *everyToolRun) listTools(t *testing.T, version string) []string {
	t.Helper()
	var headers []string
	var body string
	if version == siteMCPVersion {
		headers = versionHeaders(version, "tools/list", "", true)
		body = rpcBody(2, "tools/list", "{"+fmt.Sprintf(siteMCPMetaClient, siteMCPVersion)+"}")
	} else {
		headers = versionHeaders(version, "", "", false)
		body = rpcBody(2, "tools/list", "{}")
	}
	status, out, _ := rawMCP(t, r.site, headers, body, false, false)
	if status != http.StatusOK {
		t.Fatalf("%s tools/list: status %d: %s", version, status, out)
	}
	var resp siteRPC
	if err := json.Unmarshal(out, &resp); err != nil {
		t.Fatalf("%s tools/list: decode: %v", version, err)
	}
	var names []string
	for _, tool := range resp.Result.Tools {
		names = append(names, tool.Name)
	}
	return names
}

// initializeOld runs the handshake of the 2025 versions: initialize, then the notice, which is answered with no body.
func (r *everyToolRun) initializeOld(t *testing.T) {
	t.Helper()
	init := rpcBody(1, "initialize", fmt.Sprintf(`{"protocolVersion":%q,"capabilities":{},"clientInfo":{"name":"site-test","version":"1"}}`, siteOldVersion))
	status, body, _ := rawMCP(t, r.site, versionHeaders(siteOldVersion, "", "", false), init, false, false)
	if status != http.StatusOK || !strings.Contains(string(body), siteOldVersion) {
		t.Fatalf("initialize: status %d: %s", status, body)
	}
	note := `{"jsonrpc":"2.0","method":"notifications/initialized"}`
	status, body, _ = rawMCP(t, r.site, versionHeaders(siteOldVersion, "", "", false), note, false, false)
	if status != http.StatusAccepted || len(strings.TrimSpace(string(body))) != 0 {
		t.Fatalf("initialized: status %d body %q, want empty 202", status, body)
	}
}

// checkToolArgs fails for each listed tool without arguments in the test, and each argument entry the server does not list.
func checkToolArgs(t *testing.T, listed []string) {
	t.Helper()
	names := map[string]bool{}
	for _, name := range listed {
		names[name] = true
		if _, ok := siteToolArgs[name]; !ok {
			t.Errorf("tool %s has no arguments in the test", name)
		}
	}
	for name := range siteToolArgs {
		if !names[name] {
			t.Errorf("arguments for %s, but the server does not list it", name)
		}
	}
}

// handshake lists the tools, checks each has arguments, and calls each one, checking its data.
func (r *everyToolRun) handshake(t *testing.T, version string, today time.Time) {
	t.Helper()
	if version == siteOldVersion {
		r.initializeOld(t)
	}
	listed := r.listTools(t, version)
	checkToolArgs(t, listed)
	sorted := append([]string(nil), listed...)
	sort.Strings(sorted)
	for _, name := range sorted {
		if _, ok := siteToolArgs[name]; !ok {
			continue
		}
		text := r.callTool(t, version, name)
		for _, p := range siteToolProblems(name, text, today) {
			t.Errorf("%s: %s", name, p)
		}
	}
}

// siteSecretsInLogs fails once for each kind of stored value that an output holds. It prints no value.
func siteSecretsInLogs(t *testing.T, secrets []siteSecret, logs map[string]string) {
	t.Helper()
	for name, out := range logs {
		kinds := map[string]bool{}
		for _, s := range secrets {
			if strings.Contains(out, s.value) {
				kinds[s.kind] = true
			}
		}
		var list []string
		for k := range kinds {
			list = append(list, k)
		}
		sort.Strings(list)
		for _, k := range list {
			t.Errorf("%s output holds a %s", name, k)
		}
	}
}

// siteMCPEveryTool calls every tool through the site, with the key and both handshakes, on a backend built with
// fake price services. It runs as a subtest of TestSiteMCPProtocolVersions.
func siteMCPEveryTool(t *testing.T, serverJS string) {
	t.Helper()
	key := os.Getenv(siteMCPKeyEnv)
	hash := os.Getenv(siteMCPHashEnv)
	if key == "" || hash == "" {
		t.Fatalf("set %s and %s; scripts/check-site-proxy.sh does", siteMCPKeyEnv, siteMCPHashEnv)
	}
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "fake.db")
	today, err := cashflowfake.ParseToday("")
	if err != nil {
		t.Fatalf("parse today: %v", err)
	}
	res, err := cashflowfake.Build(ctx, cashflowfake.Options{DBPath: dbPath, Today: today})
	if err != nil {
		t.Fatalf("build fake database: %v", err)
	}
	seed, err := db.OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("open fake database: %v", err)
	}
	if err := cashflowfake.Apply(ctx, seed, cashflowfake.ScenarioHistory, today); err != nil {
		t.Fatalf("apply history scenario: %v", err)
	}
	siteSeedStoredIDs(t, seed, today)
	siteAddPendingPurchase(t, seed, today)
	stored := siteStoredQuotes(t, seed)
	secrets := siteStoredSecrets(t, seed)
	if err := seed.Close(); err != nil {
		t.Fatalf("close fake database: %v", err)
	}
	checkFresh := func(tk string, price float64) {
		s, ok := stored[tk]
		if !ok {
			t.Logf("%s has no stored price, so its fake price cannot equal one", tk)
			return
		}
		if s == price {
			t.Errorf("fake price for %s equals the stored one", tk)
		}
	}
	for sym, price := range siteFakeSymbols {
		checkFresh(strings.TrimSuffix(sym, ".SA"), price)
	}
	checkFresh(siteTDTicker, siteTDPrice)
	pwHash, err := bcrypt.GenerateFromPassword([]byte(rollbackPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	fake := startSiteFakeQuotes(t, today)
	bin := filepath.Join(dir, "api")
	if out, err := exec.Command("go", "build", "-ldflags", fake.ldflags(), "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build api: %v\n%s", err, out)
	}
	env := siteEveryToolEnv(res, dir, dbPath, string(pwHash), hash, startSiteNoHTTPS(t))
	backend := startRollbackProc(t, bin, env)
	site := startSite(t, serverJS, backend.base)
	run := &everyToolRun{site: site, calls: map[string]int{}}
	checkToolArgs(t, run.listTools(t, siteMCPVersion))

	// The Tesouro table loads in the background, so get_positions is repeated, one call a second, until it is there.
	loaded := false
	for i := 0; i < siteTesouroWait && !loaded; i++ {
		loaded = siteTesouroLoaded(run.callTool(t, siteMCPVersion, "get_positions"))
		if !loaded {
			time.Sleep(time.Second)
		}
	}
	if !loaded {
		t.Fatalf("Tesouro price %v never arrived in %d seconds", siteTDPrice, siteTesouroWait)
	}

	t.Run(siteMCPVersion, func(t *testing.T) { run.handshake(t, siteMCPVersion, today) })
	t.Run(siteOldVersion, func(t *testing.T) { run.handshake(t, siteOldVersion, today) })

	for _, addr := range []string{"yahoo", "tesouro", "awesome", "frankfurter"} {
		if fake.n(addr) == 0 {
			t.Errorf("%s address was never called: its build flag is missing or misspelled", addr)
		}
	}
	for sym := range siteFakeSymbols {
		if fake.n("yahoo "+sym) == 0 {
			t.Errorf("price for %s was never asked for", sym)
		}
	}

	site.stop()
	backend.stop()
	logs := map[string]string{"backend": backend.logs.String(), "site": site.logs.String()}
	secrets = append(secrets, siteSecret{"key", key}, siteSecret{"key hash", hash})
	siteSecretsInLogs(t, secrets, logs)
	callLine := regexp.MustCompile(`mcp call tool=([a-z_]+) outcome=`)
	got := map[string]int{}
	for _, m := range callLine.FindAllStringSubmatch(logs["backend"], -1) {
		got[m[1]]++
	}
	for name, n := range run.calls {
		if got[name] != n {
			t.Errorf("backend logged %d call lines for %s, want %d", got[name], name, n)
		}
	}
}
