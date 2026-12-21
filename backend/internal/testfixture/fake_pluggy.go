package testfixture

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
)

// Credentials the fake accepts. They are fake on purpose: no real key may
// reach a test.
const (
	FakePluggyClientID     = "fake-client-id"
	FakePluggyClientSecret = "fake-client-secret"
	FakePluggyAPIKey       = "fake-api-key"

	fakePluggyAPIKeyHeader = "X-API-KEY"
	fakePluggyCursorPrefix = "fake-cursor-"
	fakePluggyDocumentNull = `{"document":null}`
	fakePluggyNoPaging     = 0
)

// FakePluggyHelper is the testing surface NewFakePluggy needs. *testing.T
// satisfies it; the server is closed through Cleanup.
type FakePluggyHelper interface {
	Helper()
	Fatalf(format string, args ...any)
	Cleanup(func())
}

// FakePluggy serves the Pluggy endpoints the accounts sync calls, from data
// set by the Set methods. Set methods and requests may run concurrently.
type FakePluggy struct {
	srv *httptest.Server

	mu           sync.Mutex
	items        map[string]json.RawMessage
	accounts     map[string][]json.RawMessage
	transactions map[string][]json.RawMessage
	bills        map[string][]json.RawMessage
	identity     json.RawMessage
	pageSize     int
	requests     map[string]int
}

// NewFakePluggy starts the fake server and closes it when the test ends.
func NewFakePluggy(t FakePluggyHelper) *FakePluggy {
	t.Helper()
	f := &FakePluggy{
		items:        map[string]json.RawMessage{},
		accounts:     map[string][]json.RawMessage{},
		transactions: map[string][]json.RawMessage{},
		bills:        map[string][]json.RawMessage{},
		identity:     json.RawMessage(fakePluggyDocumentNull),
		pageSize:     fakePluggyNoPaging,
		requests:     map[string]int{},
	}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

// URL is the base URL to set as the Pluggy base URL.
func (f *FakePluggy) URL() string { return f.srv.URL }

// SetItems replaces every item. The map is item id to the raw item JSON.
func (f *FakePluggy) SetItems(items map[string]string) {
	next := make(map[string]json.RawMessage, len(items))
	for id, body := range items {
		next[id] = rawFakeJSON(body)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items = next
}

// SetAccounts replaces the accounts of one item with the raw account JSON objects.
func (f *FakePluggy) SetAccounts(itemID string, accounts ...string) {
	raw := rawFakeList(accounts)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.accounts[itemID] = raw
}

// SetTransactions replaces one account's transactions with the raw JSON
// objects, e.g. from testfixture.PluggyTransaction. They are served in
// pages of the size set by SetTransactionPageSize.
func (f *FakePluggy) SetTransactions(accountID string, results ...string) {
	raw := rawFakeList(results)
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

// SetBills replaces one account's bills with the raw bill JSON objects.
func (f *FakePluggy) SetBills(accountID string, bills ...string) {
	raw := rawFakeList(bills)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bills[accountID] = raw
}

// SetIdentityDocument sets the document GET /identity returns for every item.
// An empty string returns a null document.
func (f *FakePluggy) SetIdentityDocument(document string) {
	body := json.RawMessage(fakePluggyDocumentNull)
	if document != "" {
		body, _ = json.Marshal(map[string]string{"document": document})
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

func (f *FakePluggy) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests[r.URL.Path]++
	f.mu.Unlock()

	if r.URL.Path == "/auth" {
		f.serveAuth(w, r)
		return
	}
	if r.Header.Get(fakePluggyAPIKeyHeader) != FakePluggyAPIKey {
		writeFakeJSON(w, http.StatusForbidden, map[string]string{"detail": "invalid api key"})
		return
	}
	query := r.URL.Query()
	switch {
	case strings.HasPrefix(r.URL.Path, "/items/"):
		f.serveItem(w, strings.TrimPrefix(r.URL.Path, "/items/"))
	case r.URL.Path == "/accounts":
		f.serveList(w, query.Get("page"), f.snapshotList(func() map[string][]json.RawMessage { return f.accounts }, query.Get("itemId")))
	case r.URL.Path == "/bills":
		f.serveList(w, query.Get("page"), f.snapshotList(func() map[string][]json.RawMessage { return f.bills }, query.Get("accountId")))
	case r.URL.Path == "/v2/transactions":
		f.serveTransactions(w, query.Get("accountId"), query.Get("cursor"))
	case r.URL.Path == "/identity":
		f.mu.Lock()
		body := f.identity
		f.mu.Unlock()
		writeFakeRaw(w, body)
	default:
		writeFakeJSON(w, http.StatusNotFound, map[string]string{"detail": "not found"})
	}
}

func (f *FakePluggy) serveAuth(w http.ResponseWriter, r *http.Request) {
	var creds struct {
		ClientID     string `json:"clientId"`
		ClientSecret string `json:"clientSecret"`
	}
	if err := json.NewDecoder(r.Body).Decode(&creds); err != nil ||
		creds.ClientID != FakePluggyClientID || creds.ClientSecret != FakePluggyClientSecret {
		writeFakeJSON(w, http.StatusUnauthorized, map[string]string{"detail": "invalid credentials"})
		return
	}
	writeFakeJSON(w, http.StatusOK, map[string]string{"apiKey": FakePluggyAPIKey})
}

func (f *FakePluggy) serveItem(w http.ResponseWriter, id string) {
	f.mu.Lock()
	body, ok := f.items[id]
	f.mu.Unlock()
	if !ok {
		writeFakeJSON(w, http.StatusNotFound, map[string]string{"detail": "item not found"})
		return
	}
	writeFakeRaw(w, body)
}

// snapshotList copies the list for key while holding the lock.
func (f *FakePluggy) snapshotList(pick func() map[string][]json.RawMessage, key string) []json.RawMessage {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]json.RawMessage(nil), pick()[key]...)
}

// serveList answers the one page the fake has for accounts and bills.
// Any later page is empty, which ends the client's loop.
func (f *FakePluggy) serveList(w http.ResponseWriter, page string, results []json.RawMessage) {
	if page != "" && page != "1" {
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

// serveTransactions pages by offset. The cursor is "fake-cursor-<offset>",
// and next repeats accountId, as the client requires.
func (f *FakePluggy) serveTransactions(w http.ResponseWriter, accountID, cursor string) {
	f.mu.Lock()
	all := append([]json.RawMessage(nil), f.transactions[accountID]...)
	size := f.pageSize
	f.mu.Unlock()

	start := 0
	if cursor != "" {
		offset, ok := parseFakeCursor(cursor)
		if !ok {
			writeFakeJSON(w, http.StatusNotFound, map[string]string{"detail": "unknown cursor"})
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
		v.Set("accountId", accountID)
		v.Set("cursor", fakePluggyCursorPrefix+strconv.Itoa(end))
		s := "?" + v.Encode()
		next = &s
	}
	writeFakeJSON(w, http.StatusOK, struct {
		Results []json.RawMessage `json:"results"`
		Next    *string           `json:"next"`
	}{Results: results, Next: next})
}

func parseFakeCursor(cursor string) (int, bool) {
	raw, ok := strings.CutPrefix(cursor, fakePluggyCursorPrefix)
	if !ok {
		return 0, false
	}
	offset, err := strconv.Atoi(raw)
	if err != nil || offset < 0 {
		return 0, false
	}
	return offset, true
}

// rawFakeJSON panics on invalid JSON: a bad fixture is a bug in the test.
func rawFakeJSON(body string) json.RawMessage {
	if !json.Valid([]byte(body)) {
		panic("testfixture: fake Pluggy body is not valid JSON")
	}
	return json.RawMessage(body)
}

func rawFakeList(bodies []string) []json.RawMessage {
	out := make([]json.RawMessage, 0, len(bodies))
	for _, body := range bodies {
		out = append(out, rawFakeJSON(body))
	}
	return out
}

func writeFakeJSON(w http.ResponseWriter, code int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		code = http.StatusInternalServerError
		body = []byte(`{"detail":"fake encode failed"}`)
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
