package testfixture

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Credentials the fake accepts. They are fake on purpose: no real key may
// reach a test.
const (
	FakePluggyClientID     = "fake-client-id"
	FakePluggyClientSecret = "fake-client-secret"
	FakePluggyAPIKey       = "fake-api-key"
)

// Paths and query keys the accounts sync calls.
const (
	fakePathAuth         = "/auth"
	fakePathItemPrefix   = "/items/"
	fakePathAccounts     = "/accounts"
	fakePathBills        = "/bills"
	fakePathTransactions = "/v2/transactions"
	fakePathIdentity     = "/identity"

	fakeQueryItemID    = "itemId"
	fakeQueryAccountID = "accountId"
	fakeQueryPage      = "page"
	fakeQueryCursor    = "cursor"
	fakeQueryDateFrom  = "dateFrom"

	fakeKeyDetail    = "detail"
	fakeKeyDocument  = "document"
	fakeHeaderAPIKey = "X-API-KEY"
	fakeCursorPrefix = "fake-cursor-"
	fakeDocumentNull = `{"document":null}`
	fakeNoPaging     = 0
	fakeDayLen       = len(time.DateOnly)
	fakeFirstPage    = "1"
)

// FakePluggyHelper is the testing surface NewFakePluggy needs. *testing.T
// satisfies it. Cleanup closes the server.
type FakePluggyHelper interface {
	Helper()
	Fatalf(format string, args ...any)
	Cleanup(func())
}

// FakePluggy serves the Pluggy endpoints the accounts sync calls (auth, items,
// accounts, bills, transactions and identity). It covers only that sync: the
// positions endpoints are not served and answer 404 on purpose.
// Set methods and requests may run concurrently.
type FakePluggy struct {
	srv *httptest.Server
	t   FakePluggyHelper

	mu           sync.Mutex
	items        map[string]json.RawMessage
	accounts     map[string][]json.RawMessage
	transactions map[string][]json.RawMessage
	bills        map[string][]json.RawMessage
	identity     json.RawMessage
	pageSize     int
	requests     map[string]int
	lastQuery    map[string]string
}

// NewFakePluggy starts the fake server and closes it when the test ends.
func NewFakePluggy(t FakePluggyHelper) *FakePluggy {
	t.Helper()
	f := &FakePluggy{
		t:            t,
		items:        map[string]json.RawMessage{},
		accounts:     map[string][]json.RawMessage{},
		transactions: map[string][]json.RawMessage{},
		bills:        map[string][]json.RawMessage{},
		identity:     json.RawMessage(fakeDocumentNull),
		pageSize:     fakeNoPaging,
		requests:     map[string]int{},
		lastQuery:    map[string]string{},
	}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

// URL is the base URL to set as the Pluggy base URL.
func (f *FakePluggy) URL() string { return f.srv.URL }

// SetItems replaces every item. The map is item id to raw item JSON.
func (f *FakePluggy) SetItems(items map[string]string) {
	next := make(map[string]json.RawMessage, len(items))
	for id, body := range items {
		if raw, ok := f.rawJSON(body); ok {
			next[id] = raw
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items = next
}

// SetAccounts replaces one item's accounts with raw account JSON objects.
func (f *FakePluggy) SetAccounts(itemID string, accounts ...string) {
	raw := f.rawList(accounts)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.accounts[itemID] = raw
}

// SetTransactions replaces one account's transactions. Each body must be a
// JSON object whose description carries the fake prefix, so build them with
// FullPluggyTransaction or PluggyTransaction. A bad body fails the test and
// nothing is stored. Served in pages of the size from SetTransactionPageSize.
func (f *FakePluggy) SetTransactions(accountID string, results ...string) {
	f.t.Helper()
	raw := make([]json.RawMessage, 0, len(results))
	for _, body := range results {
		item, ok := f.rawJSON(body)
		if !ok {
			return
		}
		var desc struct {
			Description string `json:"description"`
		}
		if err := json.Unmarshal(item, &desc); err != nil {
			f.t.Fatalf("transaction body is not an object: %v", err)
			return
		}
		if !HasPrefix(desc.Description) {
			f.t.Fatalf("transaction description %q lacks the %q prefix", desc.Description, DescriptionPrefix)
			return
		}
		raw = append(raw, item)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.transactions[accountID] = raw
}

// SetTransactionPageSize sets how many transactions one response holds.
// Zero or less serves every transaction in one response.
func (f *FakePluggy) SetTransactionPageSize(size int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pageSize = size
}

// SetBills replaces one account's bills with raw bill JSON objects.
func (f *FakePluggy) SetBills(accountID string, bills ...string) {
	raw := f.rawList(bills)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bills[accountID] = raw
}

// SetIdentityDocument sets the document GET /identity returns. An empty
// string returns a null document.
func (f *FakePluggy) SetIdentityDocument(document string) {
	body := json.RawMessage(fakeDocumentNull)
	if document != "" {
		encoded, _ := json.Marshal(map[string]string{fakeKeyDocument: document})
		body = encoded
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.identity = body
}

// Requests returns how many requests reached path (URL path, no query).
func (f *FakePluggy) Requests(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[path]
}

// LastQuery returns the raw query string of the last request to path, or ""
// if none arrived.
func (f *FakePluggy) LastQuery(path string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastQuery[path]
}

func (f *FakePluggy) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests[r.URL.Path]++
	f.lastQuery[r.URL.Path] = r.URL.RawQuery
	f.mu.Unlock()

	if r.URL.Path == fakePathAuth {
		f.serveAuth(w, r)
		return
	}
	if r.Header.Get(fakeHeaderAPIKey) != FakePluggyAPIKey {
		writeFakeJSON(w, http.StatusForbidden, map[string]string{fakeKeyDetail: "invalid api key"})
		return
	}
	query := r.URL.Query()
	switch {
	case strings.HasPrefix(r.URL.Path, fakePathItemPrefix):
		f.serveItem(w, strings.TrimPrefix(r.URL.Path, fakePathItemPrefix))
	case r.URL.Path == fakePathAccounts:
		f.serveList(w, query.Get(fakeQueryPage), f.listFor(f.accounts, query.Get(fakeQueryItemID)))
	case r.URL.Path == fakePathBills:
		f.serveList(w, query.Get(fakeQueryPage), f.listFor(f.bills, query.Get(fakeQueryAccountID)))
	case r.URL.Path == fakePathTransactions:
		f.serveTransactions(w, query.Get(fakeQueryAccountID), query.Get(fakeQueryCursor), query.Get(fakeQueryDateFrom))
	case r.URL.Path == fakePathIdentity:
		f.mu.Lock()
		body := f.identity
		f.mu.Unlock()
		writeFakeRaw(w, body)
	default:
		writeFakeJSON(w, http.StatusNotFound, map[string]string{fakeKeyDetail: "not found"})
	}
}

func (f *FakePluggy) serveAuth(w http.ResponseWriter, r *http.Request) {
	var creds struct {
		ClientID     string `json:"clientId"`
		ClientSecret string `json:"clientSecret"`
	}
	if err := json.NewDecoder(r.Body).Decode(&creds); err != nil ||
		creds.ClientID != FakePluggyClientID || creds.ClientSecret != FakePluggyClientSecret {
		writeFakeJSON(w, http.StatusUnauthorized, map[string]string{fakeKeyDetail: "invalid credentials"})
		return
	}
	writeFakeJSON(w, http.StatusOK, map[string]string{"apiKey": FakePluggyAPIKey})
}

func (f *FakePluggy) serveItem(w http.ResponseWriter, id string) {
	f.mu.Lock()
	body, ok := f.items[id]
	f.mu.Unlock()
	if !ok {
		writeFakeJSON(w, http.StatusNotFound, map[string]string{fakeKeyDetail: "item not found"})
		return
	}
	writeFakeRaw(w, body)
}

// listFor copies the list stored under key while holding the lock.
func (f *FakePluggy) listFor(store map[string][]json.RawMessage, key string) []json.RawMessage {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]json.RawMessage(nil), store[key]...)
}

// serveList answers the single page the fake has for accounts and bills.
// Later pages are empty, which ends the client's loop.
func (f *FakePluggy) serveList(w http.ResponseWriter, page string, results []json.RawMessage) {
	if page != "" && page != fakeFirstPage {
		results = nil
	}
	if results == nil {
		results = []json.RawMessage{}
	}
	writeFakeJSON(w, http.StatusOK, struct {
		Page       int               `json:"page"`
		Total      int               `json:"total"`
		TotalPages int               `json:"totalPages"`
		Results    []json.RawMessage `json:"results"`
	}{Page: 1, Total: len(results), TotalPages: 1, Results: results})
}

// serveTransactions filters by dateFrom, then pages by offset. The cursor is
// fakeCursorPrefix+offset, and next repeats accountId and dateFrom as the
// client requires.
func (f *FakePluggy) serveTransactions(w http.ResponseWriter, accountID, cursor, dateFrom string) {
	f.mu.Lock()
	stored := f.transactions[accountID]
	size := f.pageSize
	f.mu.Unlock()

	all := filterFromDate(stored, dateFrom)

	start := 0
	if cursor != "" {
		offset, ok := parseFakeCursor(cursor)
		if !ok {
			writeFakeJSON(w, http.StatusNotFound, map[string]string{fakeKeyDetail: "unknown cursor"})
			return
		}
		start = offset
	}
	if start > len(all) {
		start = len(all)
	}
	end := len(all)
	if size > 0 && start+size < end {
		end = start + size
	}
	results := append([]json.RawMessage{}, all[start:end]...)

	var next *string
	if end < len(all) {
		v := url.Values{}
		v.Set(fakeQueryAccountID, accountID)
		if dateFrom != "" {
			v.Set(fakeQueryDateFrom, dateFrom)
		}
		v.Set(fakeQueryCursor, fakeCursorPrefix+strconv.Itoa(end))
		s := "?" + v.Encode()
		next = &s
	}
	writeFakeJSON(w, http.StatusOK, struct {
		Results []json.RawMessage `json:"results"`
		Next    *string           `json:"next"`
	}{Results: results, Next: next})
}

// filterFromDate keeps rows whose date (first YYYY-MM-DD characters) is on or
// after dateFrom. A row without a parsable date is always kept.
func filterFromDate(rows []json.RawMessage, dateFrom string) []json.RawMessage {
	if dateFrom == "" {
		return append([]json.RawMessage(nil), rows...)
	}
	kept := make([]json.RawMessage, 0, len(rows))
	for _, row := range rows {
		var tx struct {
			Date string `json:"date"`
		}
		if err := json.Unmarshal(row, &tx); err != nil || len(tx.Date) < fakeDayLen {
			kept = append(kept, row)
			continue
		}
		day := tx.Date[:fakeDayLen]
		if _, err := time.Parse(time.DateOnly, day); err != nil || day >= dateFrom {
			kept = append(kept, row)
		}
	}
	return kept
}

func parseFakeCursor(cursor string) (int, bool) {
	raw, ok := strings.CutPrefix(cursor, fakeCursorPrefix)
	if !ok {
		return 0, false
	}
	offset, err := strconv.Atoi(raw)
	if err != nil || offset < 0 {
		return 0, false
	}
	return offset, true
}

// rawJSON reports a failed test and returns false when body is not valid JSON.
func (f *FakePluggy) rawJSON(body string) (json.RawMessage, bool) {
	f.t.Helper()
	if !json.Valid([]byte(body)) {
		f.t.Fatalf("fake Pluggy body is not valid JSON")
		return nil, false
	}
	return json.RawMessage(body), true
}

func (f *FakePluggy) rawList(bodies []string) []json.RawMessage {
	out := make([]json.RawMessage, 0, len(bodies))
	for _, body := range bodies {
		if raw, ok := f.rawJSON(body); ok {
			out = append(out, raw)
		}
	}
	return out
}

func writeFakeJSON(w http.ResponseWriter, code int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		writeFakeRaw(w, []byte(`{"detail":"fake encode failed"}`), http.StatusInternalServerError)
		return
	}
	writeFakeRaw(w, body, code)
}

func writeFakeRaw(w http.ResponseWriter, body []byte, code ...int) {
	status := http.StatusOK
	if len(code) > 0 {
		status = code[0]
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
