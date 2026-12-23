package httpapi

import (
	"bytes"
	"database/sql"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// GET /cashflow/rules and GET /cashflow/transactions?rule_id=. Fake data only. Match text and owner names carry
// the FAKE prefix, so a leak into a log is easy to spot.

const (
	cashflowRulesHTTPPath       = "/cashflow/rules"
	cashflowRulesHTTPInsertSQL  = `INSERT INTO cashflow_rules(id, position, "match", account_type, direction, class, category, move_type, revision, created_at) VALUES(?, ?, ?, ?, ?, ?, ?, '', ?, '2026-12-01T00:00:00Z')`
	cashflowRulesHTTPOwnerSQL   = `INSERT INTO cashflow_owner_categories(name, created_at) VALUES(?, '2026-12-01T00:00:00Z')`
	cashflowRulesHTTPCatSQL     = `INSERT INTO transaction_overrides(transaction_id, category, updated_at) VALUES(?, ?, '2026-12-01T00:00:00Z')`
	cashflowRulesHTTPKindSQL    = `INSERT INTO transaction_overrides(transaction_id, category, updated_at, kind) VALUES(?, '', '2026-12-01T00:00:00Z', 'spending')`
	cashflowRulesHTTPMarkerSQL  = `INSERT INTO cashflow_meta(key, value) VALUES('rules_imported', '1')`
	cashflowRulesHTTPSpendCat   = "FAKE RL SPEND"
	cashflowRulesHTTPSkipCat    = "FAKE RL SKIP"
	cashflowRulesHTTPOverCat    = "FAKE RL OVR"
	cashflowRulesHTTPVanishCat  = "FAKE RL VANISHED"
	cashflowRulesHTTPIdleCat    = "FAKE RL IDLE"
	cashflowRulesHTTPRuleA      = "fake_rl_a"
	cashflowRulesHTTPRuleB      = "fake_rl_b"
	cashflowRulesHTTPRuleC      = "fake_rl_c"
	cashflowRulesHTTPRuleD      = "fake_rl_d"
	cashflowRulesHTTPRuleE      = "fake_rl_e"
	cashflowRulesHTTPRuleNone   = "fake_rl_none"
	cashflowRulesHTTPRowShop1   = "fake-rl-shop-1"
	cashflowRulesHTTPRowShop2   = "fake-rl-shop-2"
	cashflowRulesHTTPRowEdited  = "fake-rl-shop-edited"
	cashflowRulesHTTPRowKind    = "fake-rl-kind"
	cashflowRulesHTTPRowBare    = "fake-rl-bare"
	cashflowRulesHTTPRowWrong   = "fake-rl-wrong"
	cashflowRulesHTTPRowPlain   = "fake-rl-plain"
	cashflowRulesHTTPRowSkipped = "fake-rl-skipped"
	cashflowRulesHTTPRowGone    = "fake-rl-gone"
	cashflowRulesHTTPDetailKey  = "detail"
	cashflowRulesHTTPNotFound   = "rule not found"
	cashflowRulesHTTPBadID      = "invalid rule_id"
)

// newCashflowRulesHTTPFixture seeds one bank account, five stored rules (two of them refused by the
// validator), owner categories, and rows that exercise each classifier exclusion.
func newCashflowRulesHTTPFixture(t *testing.T) (*sql.DB, http.Handler) {
	t.Helper()
	database := newTestDB(t)
	seedAccount(t, database, accountSeed{ID: cashflowHTTPBank, ItemID: cashflowHTTPItem, Type: cashflowHTTPBankType, Subtype: cashflowHTTPBankSubtype, HistoryCompleteAt: cashflowHTTPHistoryDone})
	if _, err := database.Exec(cashflowHTTPSetHistorySQL, cashflowHTTPHistoryDone, cashflowHTTPBank); err != nil {
		t.Fatalf("set history_first_complete_at: %v", err)
	}
	for _, name := range []string{cashflowRulesHTTPSpendCat, cashflowRulesHTTPSkipCat, cashflowRulesHTTPOverCat, cashflowRulesHTTPVanishCat, cashflowRulesHTTPIdleCat} {
		if _, err := database.Exec(cashflowRulesHTTPOwnerSQL, name); err != nil {
			t.Fatalf("insert owner category: %v", err)
		}
	}
	rules := []struct {
		id, match, class, category, direction string
		position, revision                    int
	}{
		{cashflowRulesHTTPRuleA, "fake shop", "", cashflowRulesHTTPSpendCat, "", 5, 2},
		{cashflowRulesHTTPRuleB, "fake edited", "investment_income", "", "debit", 4, 1},
		{cashflowRulesHTTPRuleC, "fake wrong", "exchange", "", "", 3, 1},
		{cashflowRulesHTTPRuleD, "fake gone", "generic_transfer", cashflowRulesHTTPSkipCat, "", 2, 1},
		{cashflowRulesHTTPRuleE, "fake missing", "", "FAKE RL NOPE", "", 1, 1},
	}
	for _, r := range rules {
		if _, err := database.Exec(cashflowRulesHTTPInsertSQL, r.id, r.position, r.match, "BANK", r.direction, r.class, r.category, r.revision); err != nil {
			t.Fatalf("insert rule %s: %v", r.id, err)
		}
	}
	day := func(d int) time.Time { return time.Date(2026, time.November, d, 0, 0, 0, 0, cashflowHTTPBRT) }
	seedCashflowRulesRow(t, database, cashflowRulesHTTPRowShop1, "fake shop one", day(5), -40)
	seedCashflowRulesRow(t, database, cashflowRulesHTTPRowShop2, "FAKE SHOP two", time.Date(2026, time.December, 1, 0, 0, 0, 0, cashflowHTTPBRT), -30)
	seedCashflowRulesRow(t, database, cashflowRulesHTTPRowEdited, "fake shop edited", day(7), -20)
	seedCashflowRulesRow(t, database, cashflowRulesHTTPRowKind, "fake edited kind", day(8), -15)
	seedCashflowRulesRow(t, database, cashflowRulesHTTPRowBare, "fake edited bare", day(9), -25)
	seedCashflowRulesRow(t, database, cashflowRulesHTTPRowWrong, "fake wrong row", day(10), -10)
	seedCashflowRulesRow(t, database, cashflowRulesHTTPRowPlain, "fake plain", day(11), -5)
	seedCashflowRulesRow(t, database, cashflowRulesHTTPRowSkipped, "fake gone row", day(12), -7)
	// The category override on the edited row names the spending category, so the owner category is in use.
	if _, err := database.Exec(cashflowRulesHTTPCatSQL, cashflowRulesHTTPRowEdited, cashflowRulesHTTPSpendCat); err != nil {
		t.Fatalf("override edited row: %v", err)
	}
	if _, err := database.Exec(cashflowRulesHTTPKindSQL, cashflowRulesHTTPRowKind); err != nil {
		t.Fatalf("override kind row: %v", err)
	}
	if _, err := database.Exec(cashflowRulesHTTPCatSQL, cashflowRulesHTTPRowPlain, cashflowRulesHTTPOverCat); err != nil {
		t.Fatalf("override plain row: %v", err)
	}
	// An override of a transaction that is gone names nothing the owner can clear.
	if _, err := database.Exec(cashflowRulesHTTPCatSQL, cashflowRulesHTTPRowGone, cashflowRulesHTTPVanishCat); err != nil {
		t.Fatalf("override vanished row: %v", err)
	}
	return database, newTransactionsHandler(database, cashflowHTTPItem)
}

// seedCashflowRulesRow seeds a posted bank row whose description carries the fake prefix and the given text,
// which the rules match on.
func seedCashflowRulesRow(t *testing.T, database *sql.DB, id, description string, date time.Time, amount float64) {
	t.Helper()
	typ := cashflowHTTPTxDebit
	if amount > 0 {
		typ = cashflowHTTPTxCredit
	}
	err := testfixture.InsertTransaction(t, database, testfixture.Row{
		ID:          id,
		AccountID:   cashflowHTTPBank,
		Date:        date.Format(cashflowHTTPDateLayout),
		Description: testfixture.Description(description),
		Amount:      amount,
		Type:        typ,
		Status:      "POSTED",
	})
	if err != nil {
		t.Fatalf("insert %s: %v", id, err)
	}
}

func getCashflowRules(t *testing.T, h http.Handler, authed bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, cashflowRulesHTTPPath, nil)
	if authed {
		addAuthCookie(t, req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func cashflowRulesHTTPList(t *testing.T, h http.Handler) models.CashflowRulesList {
	t.Helper()
	rec := getCashflowRules(t, h, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	return mustDecodeJSON[models.CashflowRulesList](t, rec.Body)
}

func TestCashflowRulesRequiresAuth401(t *testing.T) {
	_, h := newCashflowRulesHTTPFixture(t)
	rec := getCashflowRules(t, h, false)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "fake shop") {
		t.Fatalf("401 body carries match text: %s", rec.Body.String())
	}
}

func TestCashflowRulesListsNewestFirstWithCountsAndReasons(t *testing.T) {
	_, h := newCashflowRulesHTTPFixture(t)
	list := cashflowRulesHTTPList(t, h)

	wantIDs := []string{cashflowRulesHTTPRuleA, cashflowRulesHTTPRuleB, cashflowRulesHTTPRuleC, cashflowRulesHTTPRuleD, cashflowRulesHTTPRuleE}
	if len(list.Rules) != len(wantIDs) {
		t.Fatalf("rules = %d, want %d", len(list.Rules), len(wantIDs))
	}
	str := func(s string) *string { return &s }
	tests := []struct {
		id          string
		count       int
		last        *string
		revision    int
		editable    bool
		invalidWhen *string
	}{
		{id: cashflowRulesHTTPRuleA, count: 2, last: str("2026-12-01"), revision: 2, editable: true},
		{id: cashflowRulesHTTPRuleB, count: 1, last: str("2026-11-09"), revision: 1, editable: true},
		{id: cashflowRulesHTTPRuleC, count: 1, last: str("2026-11-10"), revision: 1, editable: false},
		{id: cashflowRulesHTTPRuleD, count: 0, last: nil, revision: 1, editable: false, invalidWhen: str("category does not fit class")},
		{id: cashflowRulesHTTPRuleE, count: 0, last: nil, revision: 1, editable: false, invalidWhen: str("unknown category")},
	}
	for i, tt := range tests {
		got := list.Rules[i]
		if got.ID != tt.id {
			t.Fatalf("rules[%d].id = %q, want %q", i, got.ID, tt.id)
		}
		if got.Count != tt.count {
			t.Errorf("%s count = %d, want %d", tt.id, got.Count, tt.count)
		}
		if (got.LastMatchDate == nil) != (tt.last == nil) || (tt.last != nil && *got.LastMatchDate != *tt.last) {
			t.Errorf("%s last_match_date = %v, want %v", tt.id, deref(got.LastMatchDate), deref(tt.last))
		}
		if got.Revision != tt.revision {
			t.Errorf("%s revision = %d, want %d", tt.id, got.Revision, tt.revision)
		}
		if got.Editable != tt.editable {
			t.Errorf("%s editable = %v, want %v", tt.id, got.Editable, tt.editable)
		}
		if (got.InvalidReason == nil) != (tt.invalidWhen == nil) || (tt.invalidWhen != nil && *got.InvalidReason != *tt.invalidWhen) {
			t.Errorf("%s invalid_reason = %v, want %v", tt.id, deref(got.InvalidReason), deref(tt.invalidWhen))
		}
	}
}

func TestCashflowRulesOwnerCategoriesInUse(t *testing.T) {
	_, h := newCashflowRulesHTTPFixture(t)
	list := cashflowRulesHTTPList(t, h)

	want := map[string]bool{
		cashflowRulesHTTPSpendCat:  true,  // a rule and an override name it
		cashflowRulesHTTPSkipCat:   true,  // only a skipped rule names it
		cashflowRulesHTTPOverCat:   true,  // an override of an existing transaction names it
		cashflowRulesHTTPVanishCat: false, // only an override of a vanished transaction names it
		cashflowRulesHTTPIdleCat:   false,
	}
	if len(list.OwnerCategories) != len(want) {
		t.Fatalf("owner categories = %d, want %d", len(list.OwnerCategories), len(want))
	}
	for _, c := range list.OwnerCategories {
		inUse, ok := want[c.Name]
		if !ok {
			t.Fatalf("unexpected owner category %q", c.Name)
		}
		if c.InUse != inUse {
			t.Errorf("%s in_use = %v, want %v", c.Name, c.InUse, inUse)
		}
	}
}

func TestCashflowRulesImportStatus(t *testing.T) {
	database, h := newCashflowRulesHTTPFixture(t)
	if list := cashflowRulesHTTPList(t, h); list.Imported || list.RulesImport.Failed {
		t.Fatalf("before import: imported=%v failed=%v, want false, false", list.Imported, list.RulesImport.Failed)
	}
	if _, err := database.Exec(cashflowRulesHTTPMarkerSQL); err != nil {
		t.Fatalf("set marker: %v", err)
	}
	if list := cashflowRulesHTTPList(t, h); !list.Imported {
		t.Fatal("after marker: imported = false, want true")
	}
}

func TestCashflowTransactionsRuleIDFiltersExactlyTheDecidedRows(t *testing.T) {
	_, h := newCashflowRulesHTTPFixture(t)
	tests := []struct {
		name string
		rule string
		want []string
	}{
		{name: "spending rule with an override row left out", rule: cashflowRulesHTTPRuleA, want: []string{cashflowRulesHTTPRowShop1, cashflowRulesHTTPRowShop2}},
		{name: "rule skipped by a manual kind edit", rule: cashflowRulesHTTPRuleB, want: []string{cashflowRulesHTTPRowBare}},
		{name: "exchange rule", rule: cashflowRulesHTTPRuleC, want: []string{cashflowRulesHTTPRowWrong}},
		{name: "skipped rule decides no rows", rule: cashflowRulesHTTPRuleD, want: nil},
		{name: "refused unknown category decides no rows", rule: cashflowRulesHTTPRuleE, want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := getCashflowTransactions(t, h, true, "?rule_id="+tt.rule)
			page := cashflowTxPageOK(t, rec)
			cashflowTxSameIDs(t, tt.rule, page.Items, tt.want...)
			if page.Total != len(tt.want) {
				t.Fatalf("total = %d, want %d", page.Total, len(tt.want))
			}
			for _, it := range page.Items {
				if it.RuleID == nil || *it.RuleID != tt.rule {
					t.Fatalf("row %s rule_id = %v, want %q", it.ID, it.RuleID, tt.rule)
				}
			}
		})
	}
}

func TestCashflowTransactionsRuleIDUnknownAndEmpty(t *testing.T) {
	_, h := newCashflowRulesHTTPFixture(t)
	tests := []struct {
		name   string
		query  string
		status int
		detail string
	}{
		{name: "unknown id", query: "?rule_id=" + cashflowRulesHTTPRuleNone, status: http.StatusNotFound, detail: cashflowRulesHTTPNotFound},
		{name: "empty id", query: "?rule_id=", status: http.StatusBadRequest, detail: cashflowRulesHTTPBadID},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := getCashflowTransactions(t, h, true, tt.query)
			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tt.status, rec.Body.String())
			}
			if body := mustDecodeJSON[map[string]string](t, rec.Body); body[cashflowRulesHTTPDetailKey] != tt.detail {
				t.Fatalf("detail = %q, want %q", body[cashflowRulesHTTPDetailKey], tt.detail)
			}
		})
	}
}

func TestCashflowTransactionsRuleIDRequiresAuth401(t *testing.T) {
	_, h := newCashflowRulesHTTPFixture(t)
	rec := getCashflowTransactions(t, h, false, "?rule_id="+cashflowRulesHTTPRuleA)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
	}
}

// TestCashflowRulesNeedlesNotInLogs drives both endpoints and checks the captured log. Match text and
// owner names may appear in authenticated responses, never in logs or in a request URL.
func TestCashflowRulesNeedlesNotInLogs(t *testing.T) {
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(prev)

	_, h := newCashflowRulesHTTPFixture(t)
	cashflowRulesHTTPList(t, h)
	for _, rule := range []string{cashflowRulesHTTPRuleA, cashflowRulesHTTPRuleD} {
		getCashflowTransactions(t, h, true, "?rule_id="+rule)
	}
	getCashflowTransactions(t, h, true, "?rule_id="+cashflowRulesHTTPRuleNone)

	logged := strings.ToLower(buf.String())
	for _, needle := range []string{"fake shop", "fake edited", "fake gone", "fake missing", "fake rl", "fake wrong", cashflowRulesHTTPRowShop1} {
		if strings.Contains(logged, strings.ToLower(needle)) {
			t.Errorf("log carries %q: %s", needle, buf.String())
		}
	}
	for _, url := range []string{cashflowRulesHTTPPath, "/cashflow/transactions?rule_id=" + cashflowRulesHTTPRuleA} {
		for _, needle := range []string{"fake shop", "fake edited", "fake gone", "fake missing", "fake wrong"} {
			if strings.Contains(strings.ToLower(url), needle) {
				t.Errorf("request URL carries match text %q: %s", needle, url)
			}
		}
	}
}

func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}
