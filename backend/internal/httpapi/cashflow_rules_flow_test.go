package httpapi

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/services"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Cash flow rules from sync through categorize, sync, edit and delete, over the router with fake Pluggy data.
// The needles are fake match text and a fake category name. They may appear only in authenticated rule,
// preview and transaction responses.

const (
	rulesFlowItemID        = "item-rules-flow"
	rulesFlowBankID        = "acc-rules-flow-bank"
	rulesFlowBankTax       = "22222222222"
	rulesFlowMatch         = "FAKE NEEDLE MATCH"
	rulesFlowCategory      = "FAKE NEEDLE CATEGORY"
	rulesFlowMissingCat    = "FAKE NEEDLE CATEGORY MISSING"
	rulesFlowUncategorized = "Uncategorized"
	rulesFlowStartID       = "tx-rules-flow-start"
	rulesFlowSimilarA      = "tx-rules-flow-similar-a"
	rulesFlowSimilarB      = "tx-rules-flow-similar-b"
	rulesFlowUnrelatedID   = "tx-rules-flow-unrelated"
	rulesFlowLaterID       = "tx-rules-flow-later"
	rulesFlowStartKind     = `{"reviewed":true}`
	rulesFlowRulesPath     = "/cashflow/rules"
	rulesFlowPreviewPath   = "/cashflow/rules/preview"
	rulesFlowCategoryPath  = "/cashflow/categories"
	rulesFlowTxPath        = "/cashflow/transactions?page_size=200"
	rulesFlowReviewPath    = "/cashflow/review?page_size=200"
	rulesFlowMissingRule   = "/cashflow/rules/r-0a0aff"
	rulesFlowRuleCountSQL  = `SELECT COUNT(*) FROM cashflow_rules`
	rulesFlowOwnCountSQL   = `SELECT COUNT(*) FROM cashflow_owner_categories WHERE name = ?`
	rulesFlowOverrideSQL   = `SELECT COUNT(*) FROM transaction_overrides WHERE transaction_id = ?`
	rulesFlowJobDetailSQL  = `SELECT COALESCE(detail, '') FROM import_jobs`
	rulesFlowSeedSQL       = `SELECT name FROM cashflow_categories WHERE kind = 'spending' ORDER BY name LIMIT 1`
	rulesFlowTxPrefixPath  = "/transactions/"
)

// rulesFlowCall is one request through the router, with what the scan needs.
type rulesFlowCall struct {
	method, url, respBody string
	status                int
	authed                bool
}

type rulesFlow struct {
	t     *testing.T
	e     *e2eFixture
	logs  *bytes.Buffer
	calls []rulesFlowCall
}

func newRulesFlow(t *testing.T) *rulesFlow {
	t.Helper()
	logs := captureLogs(t)
	now := time.Now().In(e2eBRT)
	cur := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, e2eBRT)
	m1, m2 := cur.AddDate(0, -1, 0), cur.AddDate(0, -2, 0)
	e := &e2eFixture{t: t, db: newTestDB(t), cur: cur, m1: m1, m2: m2, rows: []e2eTx{
		{id: rulesFlowStartID, desc: testfixture.Description(rulesFlowMatch + " start"), typ: e2eTxDebit, cents: -5000, date: m2.AddDate(0, 0, 4)},
		{id: rulesFlowSimilarA, desc: testfixture.Description(rulesFlowMatch + " shop a"), typ: e2eTxDebit, cents: -3000, date: m2.AddDate(0, 0, 6)},
		{id: rulesFlowSimilarB, desc: testfixture.Description(rulesFlowMatch + " shop b"), typ: e2eTxDebit, cents: -2000, date: m1.AddDate(0, 0, 1)},
		{id: rulesFlowUnrelatedID, desc: testfixture.Description("unrelated bakery"), typ: e2eTxDebit, cents: -1000, date: m1.AddDate(0, 0, 3)},
	}}
	e.fake = testfixture.NewFakePluggy(t)
	e.fake.SetItems(map[string]string{rulesFlowItemID: fmt.Sprintf(`{"id":%q,"status":"UPDATED"}`, rulesFlowItemID)})
	e.fake.SetAccounts(rulesFlowItemID, fmt.Sprintf(`{"id":%q,"type":"BANK","subtype":"CHECKING_ACCOUNT","name":"Conta Fake","currencyCode":"BRL","balance":1000.5,"taxNumber":%q}`, rulesFlowBankID, rulesFlowBankTax))
	e.fake.SetTransactions(rulesFlowBankID, e.pluggyBodies()...)
	cfg := config.Config{
		DefaultUserID:      1,
		AuthJWTSecret:      testJWTSecret,
		AuthJWTExpiry:      time.Hour,
		CORSOrigins:        []string{"http://localhost:3000"},
		PluggyBaseURL:      e.fake.URL(),
		PluggyClientID:     testfixture.FakePluggyClientID,
		PluggyClientSecret: testfixture.FakePluggyClientSecret,
		PluggyItemIDs:      []string{rulesFlowItemID},
	}
	e.h = New(services.New(e.db, cfg), cfg)
	e.sync()
	// The first sync stamps a recent history start, which leaves no past month full; move it back so past months count as full.
	if _, err := e.db.Exec(e2eStampHistorySQL, e2eHistoryStamp, rulesFlowBankID); err != nil {
		t.Fatalf("set history_first_complete_at: %v", err)
	}
	return &rulesFlow{t: t, e: e, logs: logs}
}

// do sends one request through the router and records its URL and response for the scan.
func (f *rulesFlow) do(method, path, body string, authed bool) *httptest.ResponseRecorder {
	f.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if authed {
		addAuthCookie(f.t, req)
	}
	rec := httptest.NewRecorder()
	f.e.h.ServeHTTP(rec, req)
	f.calls = append(f.calls, rulesFlowCall{method: method, url: req.URL.String(), respBody: rec.Body.String(), status: rec.Code, authed: authed})
	return rec
}

func (f *rulesFlow) want(method, path, body string, status int) *httptest.ResponseRecorder {
	f.t.Helper()
	rec := f.do(method, path, body, true)
	if rec.Code != status {
		f.t.Fatalf("%s %s status = %d, want %d: %s", method, path, rec.Code, status, rec.Body.String())
	}
	return rec
}

func (f *rulesFlow) rows() map[string]models.CashflowTransaction {
	f.t.Helper()
	page := mustDecodeJSON[models.CashflowTransactionsPage](f.t, f.want(http.MethodGet, rulesFlowTxPath, "", http.StatusOK).Body)
	out := make(map[string]models.CashflowTransaction, len(page.Items))
	for _, item := range page.Items {
		out[item.ID] = item
	}
	return out
}

func (f *rulesFlow) rowsJSON() map[string]string {
	f.t.Helper()
	out := map[string]string{}
	for id, item := range f.rows() {
		b, err := json.Marshal(item)
		if err != nil {
			f.t.Fatalf("encode row %s: %v", id, err)
		}
		out[id] = string(b)
	}
	return out
}

func (f *rulesFlow) reviewIDs() map[string]bool {
	f.t.Helper()
	page := mustDecodeJSON[models.CashflowReviewPage](f.t, f.want(http.MethodGet, rulesFlowReviewPath, "", http.StatusOK).Body)
	out := map[string]bool{}
	for _, item := range page.Items {
		out[item.ID] = true
	}
	return out
}

func (f *rulesFlow) seedCategory() string {
	f.t.Helper()
	var name string
	if err := f.e.db.QueryRow(rulesFlowSeedSQL).Scan(&name); err != nil {
		f.t.Fatalf("seed category: %v", err)
	}
	return name
}

func (f *rulesFlow) count(q string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.e.db.QueryRow(q, args...).Scan(&n); err != nil {
		f.t.Fatalf("count: %v", err)
	}
	return n
}

// syncNewRow adds one fake transaction to the bank and runs a sync.
func (f *rulesFlow) syncNewRow(r e2eTx) {
	f.t.Helper()
	f.e.rows = append(f.e.rows, r)
	f.e.fake.SetTransactions(rulesFlowBankID, f.e.pluggyBodies()...)
	f.e.sync()
}

// rulesFlowPercentRun matches a run of percent-encoded bytes, so a multi-byte character decodes whole.
var (
	rulesFlowPercentRun = regexp.MustCompile(`(?:%[0-9A-Fa-f]{2})+`)
	rulesFlowJSONEscape = regexp.MustCompile(`\\(u[0-9A-Fa-f]{4}|.)`)
)

// rulesFlowPercentDecode undoes percent-encoding and form '+' spacing; a bad run is left as it is.
func rulesFlowPercentDecode(s string) string {
	s = strings.ReplaceAll(s, "+", " ")
	return rulesFlowPercentRun.ReplaceAllStringFunc(s, func(run string) string {
		b, err := hex.DecodeString(strings.ReplaceAll(run, "%", ""))
		if err != nil {
			return run
		}
		return string(b)
	})
}

// rulesFlowJSONDecode undoes JSON string escapes, \uXXXX included.
func rulesFlowJSONDecode(s string) string {
	return rulesFlowJSONEscape.ReplaceAllStringFunc(s, func(m string) string {
		if len(m) == 6 && m[1] == 'u' {
			r, err := strconv.ParseUint(m[2:], 16, 32)
			if err != nil {
				return m
			}
			return string(rune(r))
		}
		switch m[1] {
		case 'n':
			return "\n"
		case 't':
			return "\t"
		case 'r':
			return "\r"
		}
		return m[1:]
	})
}

// rulesFlowFold lower-cases text and removes accents, so a re-cased or accented copy matches the needle.
func rulesFlowFold(s string) string {
	out, _, err := transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC), strings.ToLower(s))
	if err != nil {
		return strings.ToLower(s)
	}
	return out
}

// rulesFlowForms is every form a text can take on the way out: itself, then its percent- and JSON-decoded
// forms, three levels deep, each folded. Duplicates are dropped.
func rulesFlowForms(text string) []string {
	seen := map[string]bool{}
	var out []string
	frontier := []string{text}
	for depth := 0; depth <= 3 && len(frontier) > 0; depth++ {
		var next []string
		for _, s := range frontier {
			f := rulesFlowFold(s)
			if seen[f] {
				continue
			}
			seen[f] = true
			out = append(out, f)
			next = append(next, rulesFlowPercentDecode(s), rulesFlowJSONDecode(s))
		}
		frontier = next
	}
	return out
}

// rulesFlowHit reports whether any needle is in any form of text. It never returns the text itself.
func rulesFlowHit(text string, needles []string) bool {
	forms := rulesFlowForms(text)
	for _, n := range needles {
		fn := rulesFlowFold(n)
		for _, f := range forms {
			if strings.Contains(f, fn) {
				return true
			}
		}
	}
	return false
}

// scanNeedles fails when a needle is in a request URL, a log line, an error body, a job detail, or an
// unauthenticated or non-rule response, in any form rulesFlowHit reads. It also checks the scan sees match
// text in an authenticated rule response.
func (f *rulesFlow) scanNeedles(t *testing.T) {
	t.Helper()
	needles := []string{rulesFlowMatch, rulesFlowCategory}
	sawMatch := false
	for _, c := range f.calls {
		for _, n := range needles {
			if rulesFlowHit(c.url, []string{n}) {
				t.Fatalf("%s %s: request URL carries a needle", c.method, c.url)
			}
			if !rulesFlowHit(c.respBody, []string{n}) {
				continue
			}
			switch {
			case c.status >= 400:
				t.Fatalf("%s %s: error body %d carries a needle", c.method, c.url, c.status)
			case !c.authed:
				t.Fatalf("%s %s: unauthenticated response carries a needle", c.method, c.url)
			case !rulesFlowAllowed(c.url):
				t.Fatalf("%s %s: response outside rule, preview and transaction paths carries a needle", c.method, c.url)
			}
			if n == rulesFlowMatch && strings.HasPrefix(c.url, rulesFlowRulesPath) {
				sawMatch = true
			}
		}
	}
	if !sawMatch {
		t.Fatalf("no authenticated rule response carries the match text; the scan is blind")
	}
	logText := f.logs.String()
	for _, n := range needles {
		if rulesFlowHit(logText, []string{n}) {
			t.Fatalf("a log line carries a needle")
		}
	}
	rows, err := f.e.db.Query(rulesFlowJobDetailSQL)
	if err != nil {
		t.Fatalf("job details: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var detail string
		if err := rows.Scan(&detail); err != nil {
			t.Fatalf("scan job detail: %v", err)
		}
		if rulesFlowHit(detail, needles) {
			t.Fatalf("a job detail carries a needle")
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate job details: %v", err)
	}
}

// rulesFlowAllowed says which paths may carry match text or a category name in a successful response.
func rulesFlowAllowed(url string) bool {
	return strings.HasPrefix(url, rulesFlowRulesPath) ||
		strings.HasPrefix(url, "/cashflow/transactions") ||
		strings.HasPrefix(url, "/cashflow/review") ||
		strings.HasPrefix(url, rulesFlowTxPrefixPath)
}

func TestCashflowRulesFlowSyncCategorizeEditDelete(t *testing.T) {
	f := newRulesFlow(t)
	f.want(http.MethodPatch, fmt.Sprintf(e2ePathOverrideFmt, rulesFlowStartID), rulesFlowStartKind, http.StatusOK)
	before := f.rowsJSON()
	beforeRows := f.rows()
	if len(beforeRows) != 4 {
		t.Fatalf("rows = %d before categorizing, want 4", len(beforeRows))
	}
	if beforeRows[rulesFlowStartID].Override == nil || beforeRows[rulesFlowStartID].Category != rulesFlowUncategorized {
		t.Fatalf("start row = %+v, want an Uncategorized row with a manual edit", beforeRows[rulesFlowStartID])
	}
	// Before any rule exists, the similar and unrelated rows are in To Review; the reviewed start row is not.
	reviewBefore := f.reviewIDs()
	for _, id := range []string{rulesFlowSimilarA, rulesFlowSimilarB, rulesFlowUnrelatedID} {
		if !reviewBefore[id] {
			t.Fatalf("row %s is not in To Review before the rule exists", id)
		}
	}
	if reviewBefore[rulesFlowStartID] {
		t.Fatalf("reviewed start row is in To Review before the rule exists")
	}

	// Categorize one Uncategorized row with a new category; the rule covers the similar rows too.
	created := mustDecodeJSON[models.CashflowRuleCreated](t, f.want(http.MethodPost, rulesFlowRulesPath, cashflowRuleCreateJSON(t, map[string]any{
		"match": rulesFlowMatch, "account_type": "BANK", "result": map[string]any{},
		"new_category": rulesFlowCategory, "transaction_id": rulesFlowStartID,
	}), http.StatusCreated).Body)
	ruleID := created.Rule.ID
	after := f.rows()
	for _, id := range []string{rulesFlowStartID, rulesFlowSimilarA, rulesFlowSimilarB} {
		row := after[id]
		if row.Category != rulesFlowCategory || row.RuleID == nil || *row.RuleID != ruleID {
			t.Fatalf("row %s = category %q rule %v, want %q decided by %s", id, row.Category, row.RuleID, rulesFlowCategory, ruleID)
		}
	}
	if after[rulesFlowStartID].Override != nil {
		t.Fatalf("categorized row kept its manual edit: %+v", after[rulesFlowStartID].Override)
	}
	review := f.reviewIDs()
	for _, id := range []string{rulesFlowStartID, rulesFlowSimilarA, rulesFlowSimilarB} {
		if review[id] {
			t.Fatalf("row %s is still in To Review after the rule", id)
		}
	}
	if !review[rulesFlowUnrelatedID] {
		t.Fatalf("the unrelated row left To Review")
	}

	// A new matching row synced later is classified by the rule.
	f.syncNewRow(e2eTx{id: rulesFlowLaterID, desc: testfixture.Description(rulesFlowMatch + " later"), typ: e2eTxDebit, cents: -1500, date: f.e.m1.AddDate(0, 0, 5)})
	later := f.rows()
	if len(later) != 5 {
		t.Fatalf("rows = %d after the sync, want 5", len(later))
	}
	if later[rulesFlowLaterID].Category != rulesFlowCategory || later[rulesFlowLaterID].RuleID == nil || *later[rulesFlowLaterID].RuleID != ruleID {
		t.Fatalf("synced matching row = %+v, want the rule's category", later[rulesFlowLaterID])
	}
	if f.reviewIDs()[rulesFlowLaterID] {
		t.Fatalf("synced matching row is in To Review")
	}

	// Editing the rule moves every row it decides.
	edit := f.seedCategory()
	edited := mustDecodeJSON[models.CashflowRuleCreated](t, f.want(http.MethodPut, rulesFlowRulesPath+"/"+ruleID, cashflowRuleCreateJSON(t, map[string]any{
		"match": rulesFlowMatch, "account_type": "BANK", "result": map[string]any{"category": edit}, "revision": 1,
	}), http.StatusOK).Body)
	if edited.Rule.Revision != 2 {
		t.Fatalf("revision after edit = %d, want 2", edited.Rule.Revision)
	}
	for id, row := range f.rows() {
		if id == rulesFlowUnrelatedID {
			continue
		}
		if row.Category != edit {
			t.Fatalf("row %s category = %q after the edit, want %q", id, row.Category, edit)
		}
	}

	// Deleting the rule returns every row to its start state, except the categorized row, which is now unedited.
	f.want(http.MethodDelete, rulesFlowRulesPath+"/"+ruleID, `{"revision":2}`, http.StatusNoContent)
	if n := f.count(rulesFlowRuleCountSQL); n != 0 {
		t.Fatalf("rules = %d after delete, want 0", n)
	}
	if n := f.count(rulesFlowOverrideSQL, rulesFlowStartID); n != 0 {
		t.Fatalf("categorized row still has an override after delete")
	}
	afterDelete := f.rowsJSON()
	for _, id := range []string{rulesFlowSimilarA, rulesFlowSimilarB, rulesFlowUnrelatedID} {
		if afterDelete[id] != before[id] {
			t.Fatalf("row %s after delete = %s, want its start state %s", id, afterDelete[id], before[id])
		}
	}
	start := f.rows()[rulesFlowStartID]
	if start.Category != rulesFlowUncategorized || start.RuleID != nil || start.Override != nil {
		t.Fatalf("categorized row after delete = %+v, want unedited and Uncategorized", start)
	}
	if start.Cents != beforeRows[rulesFlowStartID].Cents || start.EffectiveMonth != beforeRows[rulesFlowStartID].EffectiveMonth {
		t.Fatalf("categorized row amount or month changed after delete")
	}
	if later := f.rows()[rulesFlowLaterID]; later.Category != rulesFlowUncategorized || later.RuleID != nil {
		t.Fatalf("synced row after delete = %+v, want Uncategorized with no rule", later)
	}

	// The unused category can be deleted.
	f.want(http.MethodDelete, rulesFlowCategoryPath, cashflowRuleCreateJSON(t, map[string]any{"name": rulesFlowCategory}), http.StatusNoContent)
	if n := f.count(rulesFlowOwnCountSQL, rulesFlowCategory); n != 0 {
		t.Fatalf("owner category still stored after delete")
	}

	f.scanNeedles(t)
}

func TestCashflowRulesFlowRefusalsCarryNoNeedles(t *testing.T) {
	f := newRulesFlow(t)
	seed := f.seedCategory()
	created := mustDecodeJSON[models.CashflowRuleCreated](t, f.want(http.MethodPost, rulesFlowRulesPath, cashflowRuleCreateJSON(t, map[string]any{
		"match": rulesFlowMatch, "account_type": "BANK", "result": map[string]any{}, "new_category": rulesFlowCategory,
	}), http.StatusCreated).Body)
	ruleID := created.Rule.ID
	rulePath := rulesFlowRulesPath + "/" + ruleID
	validBody := cashflowRuleCreateJSON(t, map[string]any{"match": rulesFlowMatch, "account_type": "BANK", "result": map[string]any{"category": seed}, "revision": 1})

	f.want(http.MethodPost, rulesFlowRulesPath, cashflowRuleCreateJSON(t, map[string]any{
		"match": rulesFlowMatch, "account_type": "BANK", "result": map[string]any{}, "new_category": rulesFlowCategory,
	}), http.StatusConflict)
	f.want(http.MethodPut, rulePath, cashflowRuleCreateJSON(t, map[string]any{
		"match": rulesFlowMatch, "account_type": "BANK", "result": map[string]any{"category": seed}, "revision": 9,
	}), http.StatusConflict)
	f.want(http.MethodPut, rulePath, cashflowRuleCreateJSON(t, map[string]any{
		"match": rulesFlowMatch, "account_type": "BANK", "result": map[string]any{"category": rulesFlowMissingCat}, "revision": 1,
	}), http.StatusBadRequest)
	f.want(http.MethodPut, rulePath, cashflowRuleCreateJSON(t, map[string]any{
		"match": rulesFlowMatch, "account_type": "BANK", "result": map[string]any{"category": seed}, "revision": 1, "month_offset": 1,
	}), http.StatusBadRequest)
	f.want(http.MethodPut, rulesFlowMissingRule, validBody, http.StatusNotFound)
	f.want(http.MethodPost, rulesFlowPreviewPath, cashflowRuleCreateJSON(t, map[string]any{
		"match": rulesFlowMatch, "account_type": "BANK", "result": map[string]any{"category": seed}, "extra": 1,
	}), http.StatusBadRequest)
	f.want(http.MethodPost, rulesFlowPreviewPath, `{"rule_id":"r-0a0aff"}`, http.StatusNotFound)
	f.want(http.MethodPost, rulesFlowPreviewPath, `{"rule_id":"`+ruleID+`"}`, http.StatusOK)
	f.want(http.MethodPost, rulesFlowPreviewPath, cashflowRuleCreateJSON(t, map[string]any{"match": rulesFlowMatch, "account_type": "BANK", "result": map[string]any{"category": seed}}), http.StatusOK)
	f.want(http.MethodDelete, rulesFlowCategoryPath, cashflowRuleCreateJSON(t, map[string]any{"name": rulesFlowCategory}), http.StatusConflict)
	f.want(http.MethodDelete, rulesFlowCategoryPath, cashflowRuleCreateJSON(t, map[string]any{"name": "FAKE NEEDLE CATEGORY NONE"}), http.StatusNotFound)

	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, rulesFlowRulesPath, ""},
		{http.MethodPost, rulesFlowRulesPath, validBody},
		{http.MethodPut, rulePath, validBody},
		{http.MethodDelete, rulePath, `{"revision":1}`},
		{http.MethodPost, rulesFlowPreviewPath, validBody},
		{http.MethodDelete, rulesFlowCategoryPath, cashflowRuleCreateJSON(t, map[string]any{"name": rulesFlowCategory})},
	} {
		rec := f.do(c.method, c.path, c.body, false)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s without a token: status %d, want 401", c.method, c.path, rec.Code)
		}
	}

	f.scanNeedles(t)
	if n := f.count(rulesFlowRuleCountSQL); n != 1 {
		t.Fatalf("refused requests changed the rule count to %d, want 1", n)
	}
}

// rulesFlowPlantForms is one needle written the ways a leak could take: re-cased, accented, percent-encoded
// (once and twice, with UTF-8 bytes too), form-spaced, and JSON-escaped.
func rulesFlowPlantForms(n string) map[string]string {
	return map[string]string{
		"raw":            n,
		"lower":          strings.ToLower(n),
		"accent":         strings.Replace(n, "E", "É", 1),
		"percent":        strings.ReplaceAll(n, " ", "%20"),
		"double percent": strings.ReplaceAll(n, " ", "%2520"),
		"percent utf8":   strings.ReplaceAll(strings.Replace(n, "E", "%C3%89", 1), " ", "%20"),
		"plus":           strings.ReplaceAll(n, " ", "+"),
		"json unicode":   fmt.Sprintf(`\u%04x`, n[0]) + n[1:],
	}
}

// TestCashflowRulesFlowMatcherFindsEveryForm plants each needle form bare, in a URL and in a JSON body, and
// checks the matcher finds it; clean text is not flagged.
func TestCashflowRulesFlowMatcherFindsEveryForm(t *testing.T) {
	for _, needle := range []string{rulesFlowMatch, rulesFlowCategory} {
		for name, form := range rulesFlowPlantForms(needle) {
			for where, text := range map[string]string{
				"bare":      form,
				"url":       "/cashflow/rules?q=" + form,
				"json body": `{"memo":"` + form + `"}`,
			} {
				if !rulesFlowHit(text, []string{needle}) {
					t.Errorf("%s form %q in %s was not found", needle, name, where)
				}
			}
		}
	}
	for _, clean := range []string{"unrelated bakery", "FAKE NEEDLE", "/cashflow/rules/r-0a0aff"} {
		if rulesFlowHit(clean, []string{rulesFlowMatch}) {
			t.Errorf("clean text %q was flagged", clean)
		}
	}
}

// rulesFlowRefuse makes the database refuse every insert into table until the returned func runs.
func rulesFlowRefuse(t *testing.T, f *rulesFlow, table string) func() {
	t.Helper()
	name := "rules_flow_refuse_" + table
	if _, err := f.e.db.Exec(fmt.Sprintf(`CREATE TRIGGER %s BEFORE INSERT ON %s BEGIN SELECT RAISE(ABORT, 'refused'); END`, name, table)); err != nil {
		t.Fatalf("refuse %s: %v", table, err)
	}
	return func() {
		if _, err := f.e.db.Exec(`DROP TRIGGER ` + name); err != nil {
			t.Fatalf("drop refusal on %s: %v", table, err)
		}
	}
}

// rulesFlowHide renames a table away until the returned func renames it back.
func rulesFlowHide(t *testing.T, f *rulesFlow, table string) func() {
	t.Helper()
	if _, err := f.e.db.Exec(fmt.Sprintf(`ALTER TABLE %s RENAME TO %s_off`, table, table)); err != nil {
		t.Fatalf("hide %s: %v", table, err)
	}
	return func() {
		if _, err := f.e.db.Exec(fmt.Sprintf(`ALTER TABLE %s_off RENAME TO %s`, table, table)); err != nil {
			t.Fatalf("restore %s: %v", table, err)
		}
	}
}

// rulesFlowSyncFails runs a sync that the database refuses to write, and fails when the job does not fail.
func (f *rulesFlow) rulesFlowSyncFails(r e2eTx) {
	f.t.Helper()
	undo := rulesFlowRefuse(f.t, f, "transactions")
	defer undo()
	f.e.rows = append(f.e.rows, r)
	f.e.fake.SetTransactions(rulesFlowBankID, f.e.pluggyBodies()...)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, e2ePathSync, nil)
	addAuthCookie(f.t, req)
	f.e.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		f.t.Fatalf("trigger status = %d, want 202: %s", rec.Code, rec.Body.String())
	}
	job := mustDecodeJSON[models.ImportJobResponse](f.t, rec.Body)
	deadline := time.Now().Add(e2ePollTimeout)
	for {
		var status, detail string
		if err := f.e.db.QueryRow(e2eJobSQL, job.ID).Scan(&status, &detail); err != nil {
			f.t.Fatalf("load job %d: %v", job.ID, err)
		}
		if status == "failed" {
			return
		}
		if status != e2eJobRunning {
			f.t.Fatalf("job %d status = %q, want failed", job.ID, status)
		}
		if time.Now().After(deadline) {
			f.t.Fatalf("job %d still running after %s", job.ID, e2ePollTimeout)
		}
		time.Sleep(e2ePollEvery)
	}
}

// TestCashflowRulesFlowFailuresCarryNoNeedles forces a 500 on rule save, preview, category delete and a failed
// sync with a rule stored. Each must log its line, and the scan then covers the failure bodies, logs and job details.
func TestCashflowRulesFlowFailuresCarryNoNeedles(t *testing.T) {
	f := newRulesFlow(t)
	seed := f.seedCategory()
	created := mustDecodeJSON[models.CashflowRuleCreated](t, f.want(http.MethodPost, rulesFlowRulesPath, cashflowRuleCreateJSON(t, map[string]any{
		"match": rulesFlowMatch, "account_type": "BANK", "result": map[string]any{}, "new_category": rulesFlowCategory,
	}), http.StatusCreated).Body)
	if created.Rule.ID == "" {
		t.Fatalf("rule was not stored")
	}
	saveBody := cashflowRuleCreateJSON(t, map[string]any{"match": rulesFlowMatch, "account_type": "BANK", "result": map[string]any{"category": seed}})
	previewBody := cashflowRuleCreateJSON(t, map[string]any{"match": rulesFlowMatch, "account_type": "BANK", "result": map[string]any{"category": seed}})

	undo := rulesFlowRefuse(t, f, "cashflow_rules")
	f.want(http.MethodPost, rulesFlowRulesPath, saveBody, http.StatusInternalServerError)
	undo()
	if !strings.Contains(f.logs.String(), "cashflow: rule save failed") {
		t.Fatalf("rule save 500 logged no line")
	}

	undo = rulesFlowHide(t, f, "cashflow_rules")
	f.want(http.MethodPost, rulesFlowPreviewPath, previewBody, http.StatusInternalServerError)
	undo()
	if !strings.Contains(f.logs.String(), "cashflow: rule preview failed") {
		t.Fatalf("preview 500 logged no line")
	}

	undo = rulesFlowHide(t, f, "cashflow_owner_categories")
	f.want(http.MethodDelete, rulesFlowCategoryPath, cashflowRuleCreateJSON(t, map[string]any{"name": rulesFlowCategory}), http.StatusInternalServerError)
	undo()
	if !strings.Contains(f.logs.String(), "cashflow: category delete failed") {
		t.Fatalf("category delete 500 logged no line")
	}

	f.rulesFlowSyncFails(e2eTx{id: rulesFlowLaterID, desc: testfixture.Description(rulesFlowMatch + " later"), typ: e2eTxDebit, cents: -1500, date: f.e.m1.AddDate(0, 0, 5)})
	if n := f.count(rulesFlowRuleCountSQL); n != 1 {
		t.Fatalf("rules = %d after the failures, want the one stored rule", n)
	}
	f.scanNeedles(t)
}
