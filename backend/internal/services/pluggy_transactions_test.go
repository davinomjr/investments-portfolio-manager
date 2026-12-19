package services

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

// pluggyTxRequest is what the fake Pluggy transactions server saw on one
// request: the decoded query parameters the contract cares about, plus
// whether each optional parameter was present at all (a present-but-empty
// dateFrom must not be confused with an absent one).
type pluggyTxRequest struct {
	Path         string
	APIKey       string
	AccountID    string
	AccountIDs   []string
	HasAccountID bool
	DateFrom     string
	DateFroms    []string
	HasDateFrom  bool
	Cursor       string
}

// pluggyTxFake serves GET /v2/transactions for the cursor tests. Every
// request is recorded before any check, so assertions see exactly what the
// client sent (path, key, parameters); a wrong path or key then answers
// with an error status that fails the calling test on its own. respond
// produces (status, body) per recorded request (n is 1-based).
type pluggyTxFake struct {
	mu      sync.Mutex
	reqs    []pluggyTxRequest
	respond func(req pluggyTxRequest, n int) (int, string)
}

func (f *pluggyTxFake) serve(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	_, hasAccountID := query["accountId"]
	_, hasDateFrom := query["dateFrom"]
	req := pluggyTxRequest{
		Path:         r.URL.Path,
		APIKey:       r.Header.Get("X-API-KEY"),
		AccountID:    query.Get("accountId"),
		AccountIDs:   append([]string(nil), query["accountId"]...),
		HasAccountID: hasAccountID,
		DateFrom:     query.Get("dateFrom"),
		DateFroms:    append([]string(nil), query["dateFrom"]...),
		HasDateFrom:  hasDateFrom,
		Cursor:       query.Get("cursor"),
	}
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	n := len(f.reqs)
	respond := f.respond
	f.mu.Unlock()

	status, body := http.StatusInternalServerError, `{"detail":"no respond configured"}`
	if respond != nil {
		status, body = respond(req, n)
	}
	if req.Path != "/v2/transactions" {
		status = http.StatusNotFound
	} else if req.APIKey != "k" {
		status = http.StatusForbidden
	}
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

// txCancelOnCloseBody cancels the caller's context when the response body
// is closed. The reader reads a page to EOF and closes it before following
// the cursor, so wrapping the body makes a mid-cursor cancellation
// deterministic: page 1 is fully read, then the context dies before the
// page-2 request is attempted.
type txCancelOnCloseBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *txCancelOnCloseBody) Close() error {
	err := b.ReadCloser.Close()
	b.cancel()
	return err
}

// txCancelOnCloseTransport wraps every response from base in a
// txCancelOnCloseBody.
type txCancelOnCloseTransport struct {
	base   http.RoundTripper
	cancel context.CancelFunc
}

func (t *txCancelOnCloseTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	resp.Body = &txCancelOnCloseBody{ReadCloser: resp.Body, cancel: t.cancel}
	return resp, nil
}

func (f *pluggyTxFake) recorded() []pluggyTxRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]pluggyTxRequest(nil), f.reqs...)
}

func newPluggyTxFakeServer(t *testing.T, fake *pluggyTxFake) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(srv.Close)
	return srv
}

func newPluggyTxService(t *testing.T, srv *httptest.Server) *Service {
	t.Helper()
	return newTestServiceWithConfig(t, config.Config{
		DefaultUserID:      1,
		PluggyClientID:     "id",
		PluggyClientSecret: "secret",
		PluggyItemIDs:      []string{"item-1"},
		PluggyBaseURL:      srv.URL,
	})
}

// pluggyTxNext builds the *string decode target for a page's `next`: a nil
// argument to pluggyTxPageBody is JSON null, a non-nil one is the string.
func pluggyTxNext(value string) *string {
	return &value
}

// pluggyTxPageBody renders one fake /v2/transactions page: raw results
// carrying only an id (the cursor reader must not decode them further) and
// the given next cursor.
func pluggyTxPageBody(next *string, ids ...string) string {
	results := make([]string, len(ids))
	for i, id := range ids {
		results[i] = fmt.Sprintf(`{"id":%q,"amount":-10}`, id)
	}
	nextJSON := "null"
	if next != nil {
		// Marshal (not %q) so a control character in a malformed-next
		// test arrives as a valid JSON \u escape the client can decode.
		rawNext, _ := json.Marshal(*next)
		nextJSON = string(rawNext)
	}
	return fmt.Sprintf(`{"results":[%s],"next":%s}`, strings.Join(results, ","), nextJSON)
}

// assertTxIDs decodes each raw result's id and compares the whole sequence.
func assertTxIDs(t *testing.T, results []json.RawMessage, want ...string) {
	t.Helper()
	got := make([]string, len(results))
	for i, raw := range results {
		var one struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &one); err != nil {
			t.Fatalf("result %d is not a fake transaction object: %v (%s)", i, err, raw)
		}
		got[i] = one.ID
	}
	if len(got) != len(want) {
		t.Fatalf("result ids=%v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("result ids=%v, want %v (in order)", got, want)
		}
	}
}

// assertTxRequests checks every recorded request carried the exact path,
// the API key, the account id and the expected dateFrom presence/value.
func assertTxRequests(t *testing.T, reqs []pluggyTxRequest, accountID, dateFrom string) {
	t.Helper()
	for i, req := range reqs {
		if req.Path != "/v2/transactions" {
			t.Errorf("request %d path=%q, want /v2/transactions", i+1, req.Path)
		}
		if req.APIKey != "k" {
			t.Errorf("request %d X-API-KEY=%q, want k", i+1, req.APIKey)
		}
		if len(req.AccountIDs) != 1 {
			t.Errorf("request %d accountId values=%v, want exactly one", i+1, req.AccountIDs)
		}
		if dateFrom == "" {
			if len(req.DateFroms) != 0 {
				t.Errorf("request %d dateFrom values=%v, want none on a full history", i+1, req.DateFroms)
			}
		} else if len(req.DateFroms) != 1 {
			t.Errorf("request %d dateFrom values=%v, want exactly one", i+1, req.DateFroms)
		}
		if !req.HasAccountID || req.AccountID != accountID {
			t.Errorf("request %d accountId=%q (present %v), want %q", i+1, req.AccountID, req.HasAccountID, accountID)
		}
		if dateFrom == "" {
			if req.HasDateFrom {
				t.Errorf("request %d carries dateFrom=%q, want none on a full history", i+1, req.DateFrom)
			}
		} else if !req.HasDateFrom || req.DateFrom != dateFrom {
			t.Errorf("request %d dateFrom=%q (present %v), want %q", i+1, req.DateFrom, req.HasDateFrom, dateFrom)
		}
	}
}

func TestTxCursorFollowsNextUntilNull(t *testing.T) {
	fake := &pluggyTxFake{
		respond: func(req pluggyTxRequest, n int) (int, string) {
			switch req.Cursor {
			case "":
				// The nexts deliberately omit accountId/dateFrom: the
				// client must re-add them on every later page.
				return http.StatusOK, pluggyTxPageBody(pluggyTxNext("?cursor=page2"), "tx-1", "tx-2")
			case "page2":
				return http.StatusOK, pluggyTxPageBody(pluggyTxNext("?cursor=page3"), "tx-3")
			case "page3":
				return http.StatusOK, pluggyTxPageBody(nil, "tx-4", "tx-5")
			default:
				return http.StatusNotFound, `{}`
			}
		},
	}
	srv := newPluggyTxFakeServer(t, fake)
	svc := newPluggyTxService(t, srv)

	results, err := svc.fetchPluggyTransactionPages(context.Background(), srv.Client(), "k", "acc-1", "2026-11-01")
	if err != nil {
		t.Fatalf("fetchPluggyTransactionPages: %v", err)
	}
	assertTxIDs(t, results, "tx-1", "tx-2", "tx-3", "tx-4", "tx-5")

	reqs := fake.recorded()
	if len(reqs) != 3 {
		t.Fatalf("requests=%d, want 3 pages", len(reqs))
	}
	wantCursors := []string{"", "page2", "page3"}
	for i, want := range wantCursors {
		if reqs[i].Cursor != want {
			t.Errorf("request %d cursor=%q, want %q", i+1, reqs[i].Cursor, want)
		}
	}
	assertTxRequests(t, reqs, "acc-1", "2026-11-01")
}

func TestTxCursorNoDateFromOnFullHistory(t *testing.T) {
	fake := &pluggyTxFake{
		respond: func(req pluggyTxRequest, n int) (int, string) {
			switch req.Cursor {
			case "":
				return http.StatusOK, pluggyTxPageBody(pluggyTxNext("?cursor=page2"), "tx-1")
			case "page2":
				// An empty-string next also ends the cursor.
				return http.StatusOK, pluggyTxPageBody(pluggyTxNext(""), "tx-2")
			default:
				return http.StatusNotFound, `{}`
			}
		},
	}
	srv := newPluggyTxFakeServer(t, fake)
	svc := newPluggyTxService(t, srv)

	results, err := svc.fetchPluggyTransactionPages(context.Background(), srv.Client(), "k", "acc-1", "")
	if err != nil {
		t.Fatalf("fetchPluggyTransactionPages: %v", err)
	}
	assertTxIDs(t, results, "tx-1", "tx-2")

	reqs := fake.recorded()
	if len(reqs) != 2 {
		t.Fatalf("requests=%d, want 2 pages", len(reqs))
	}
	assertTxRequests(t, reqs, "acc-1", "")
}

func TestTxCursorReAddsMissingParams(t *testing.T) {
	cases := []struct {
		name string
		next string
	}{
		{"both missing", "?cursor=page2"},
		{"only dateFrom missing", "?cursor=page2&accountId=acc-1"},
		{"only accountId missing", "?cursor=page2&dateFrom=2026-11-01"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fake := &pluggyTxFake{
				respond: func(req pluggyTxRequest, n int) (int, string) {
					// Page 2 ends the cursor.
					if n > 1 {
						return http.StatusOK, pluggyTxPageBody(nil, "tx-2")
					}
					return http.StatusOK, pluggyTxPageBody(pluggyTxNext(c.next), "tx-1")
				},
			}
			srv := newPluggyTxFakeServer(t, fake)
			svc := newPluggyTxService(t, srv)

			results, err := svc.fetchPluggyTransactionPages(context.Background(), srv.Client(), "k", "acc-1", "2026-11-01")
			if err != nil {
				t.Fatalf("fetchPluggyTransactionPages: %v", err)
			}
			assertTxIDs(t, results, "tx-1", "tx-2")

			reqs := fake.recorded()
			if len(reqs) != 2 {
				t.Fatalf("requests=%d, want 2 pages", len(reqs))
			}
			assertTxRequests(t, reqs, "acc-1", "2026-11-01")
		})
	}
}

func TestTxCursorRejectsRepeatedNext(t *testing.T) {
	fake := &pluggyTxFake{
		respond: func(req pluggyTxRequest, n int) (int, string) {
			switch req.Cursor {
			case "":
				return http.StatusOK, pluggyTxPageBody(pluggyTxNext("?cursor=same"), "tx-1")
			case "same":
				return http.StatusOK, pluggyTxPageBody(pluggyTxNext("?cursor=same"), "tx-2")
			default:
				return http.StatusNotFound, `{}`
			}
		},
	}
	srv := newPluggyTxFakeServer(t, fake)
	svc := newPluggyTxService(t, srv)

	results, err := svc.fetchPluggyTransactionPages(context.Background(), srv.Client(), "k", "acc-1", "2026-11-01")
	if err == nil {
		t.Fatal("want an error when the same next is returned twice")
	}
	if want := "GET /v2/transactions: repeated next"; err.Error() != want {
		t.Errorf("error=%q, want %q", err.Error(), want)
	}
	if strings.Contains(err.Error(), "cursor=same") {
		t.Errorf("error %q echoes the repeated next value", err.Error())
	}
	// Both pages read before the repeat was detected are handed back.
	assertTxIDs(t, results, "tx-1", "tx-2")
	if got := len(fake.recorded()); got != 2 {
		t.Errorf("requests=%d, want 2 (the repeated next is never followed)", got)
	}
}

func TestTxCursorRejectsNextWithoutQuestionMark(t *testing.T) {
	cases := []struct {
		name string
		next func(evilURL string) string
	}{
		{"absolute url", func(evilURL string) string { return evilURL + "/x?page=2" }},
		{"path absolute", func(evilURL string) string { return "/v2/transactions?page=2" }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var evilHits atomic.Int32
			evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				evilHits.Add(1)
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(pluggyTxPageBody(nil, "tx-evil")))
			}))
			t.Cleanup(evil.Close)
			next := c.next(evil.URL)

			fake := &pluggyTxFake{
				respond: func(req pluggyTxRequest, n int) (int, string) {
					return http.StatusOK, pluggyTxPageBody(pluggyTxNext(next), "tx-1")
				},
			}
			srv := newPluggyTxFakeServer(t, fake)
			svc := newPluggyTxService(t, srv)

			results, err := svc.fetchPluggyTransactionPages(context.Background(), srv.Client(), "k", "acc-1", "2026-11-01")
			if err == nil {
				t.Fatalf("want an error for a next that does not start with ? (%q)", next)
			}
			if want := "GET /v2/transactions: invalid next"; err.Error() != want {
				t.Errorf("error=%q, want fixed text %q", err.Error(), want)
			}
			if strings.Contains(err.Error(), next) {
				t.Errorf("error %q echoes the next value %q", err.Error(), next)
			}
			if evilHost := strings.TrimPrefix(evil.URL, "http://"); strings.Contains(err.Error(), evilHost) {
				t.Errorf("error %q leaks the next host %q", err.Error(), evilHost)
			}
			assertTxIDs(t, results, "tx-1")
			if got := evilHits.Load(); got != 0 {
				t.Errorf("evil server received %d requests, want 0 (next must never be followed as a URL)", got)
			}
			if got := len(fake.recorded()); got != 1 {
				t.Errorf("requests=%d, want 1 (no follow-up request after an invalid next)", got)
			}
		})
	}
}

func TestTxCursorPageGuard(t *testing.T) {
	fake := &pluggyTxFake{
		respond: func(req pluggyTxRequest, n int) (int, string) {
			return http.StatusOK, pluggyTxPageBody(
				pluggyTxNext(fmt.Sprintf("?cursor=%d", n+1)),
				fmt.Sprintf("tx-%d", n))
		},
	}
	srv := newPluggyTxFakeServer(t, fake)
	svc := newPluggyTxService(t, srv)

	results, err := svc.fetchPluggyTransactionPages(context.Background(), srv.Client(), "k", "acc-1", "2026-11-01")
	if err == nil {
		t.Fatal("want an error when next never ends")
	}
	if want := "GET /v2/transactions: too many pages"; err.Error() != want {
		t.Errorf("error=%q, want %q", err.Error(), want)
	}
	if got := len(fake.recorded()); got != 200 {
		t.Errorf("requests=%d, want the guard to stop after 200 pages", got)
	}
	if len(results) != 200 {
		t.Fatalf("results=%d, want the 200 pages read before the guard tripped", len(results))
	}
	var first, last struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(results[0], &first); err != nil {
		t.Fatalf("decode first result: %v", err)
	}
	if err := json.Unmarshal(results[len(results)-1], &last); err != nil {
		t.Fatalf("decode last result: %v", err)
	}
	if first.ID != "tx-1" || last.ID != "tx-200" {
		t.Errorf("first/last result ids=%q/%q, want tx-1/tx-200", first.ID, last.ID)
	}
}

func TestTxCursorMidFailureKeepsEarlierPages(t *testing.T) {
	fake := &pluggyTxFake{
		respond: func(req pluggyTxRequest, n int) (int, string) {
			switch req.Cursor {
			case "":
				return http.StatusOK, pluggyTxPageBody(pluggyTxNext("?cursor=page2"), "tx-1", "tx-2")
			case "page2":
				return http.StatusInternalServerError, `{"cpf":"111.111.111-11","detail":"fake secret body"}`
			default:
				return http.StatusNotFound, `{}`
			}
		},
	}
	srv := newPluggyTxFakeServer(t, fake)
	svc := newPluggyTxService(t, srv)
	host := strings.TrimPrefix(srv.URL, "http://")

	results, err := svc.fetchPluggyTransactionPages(context.Background(), srv.Client(), "k", "acc-1", "2026-11-01")
	if err == nil {
		t.Fatal("want an error when page 2 returns 500")
	}
	if want := "GET /v2/transactions: status 500"; err.Error() != want {
		t.Errorf("error=%q, want endpoint+status only %q", err.Error(), want)
	}
	for _, leaked := range []string{"111.111.111-11", "11111111111", "fake secret body", host, "acc-1"} {
		if strings.Contains(err.Error(), leaked) {
			t.Errorf("error %q leaks %q from the response", err.Error(), leaked)
		}
	}
	assertTxIDs(t, results, "tx-1", "tx-2")
	if got := len(fake.recorded()); got != 2 {
		t.Errorf("requests=%d, want 2", got)
	}
}

func TestTxCursorInvalidJSONHasNoBody(t *testing.T) {
	const invalidBody = `not json {"cpf":"111.111.111-11","detail":"fake secret body"}`

	t.Run("first page", func(t *testing.T) {
		fake := &pluggyTxFake{
			respond: func(req pluggyTxRequest, n int) (int, string) {
				return http.StatusOK, invalidBody
			},
		}
		srv := newPluggyTxFakeServer(t, fake)
		svc := newPluggyTxService(t, srv)
		host := strings.TrimPrefix(srv.URL, "http://")

		results, err := svc.fetchPluggyTransactionPages(context.Background(), srv.Client(), "k", "acc-1", "2026-11-01")
		if err == nil {
			t.Fatal("want an error when /v2/transactions returns invalid JSON")
		}
		if want := "GET /v2/transactions: invalid response"; err.Error() != want {
			t.Errorf("error=%q, want fixed text %q", err.Error(), want)
		}
		for _, leaked := range []string{"not json", "111.111.111-11", "11111111111", "fake secret body", host} {
			if strings.Contains(err.Error(), leaked) {
				t.Errorf("error %q leaks the response body or host %q", err.Error(), leaked)
			}
		}
		if len(results) != 0 {
			t.Errorf("results=%d, want 0 when the first page is invalid", len(results))
		}
	})

	t.Run("second page keeps the first", func(t *testing.T) {
		fake := &pluggyTxFake{
			respond: func(req pluggyTxRequest, n int) (int, string) {
				if req.Cursor == "page2" {
					return http.StatusOK, invalidBody
				}
				return http.StatusOK, pluggyTxPageBody(pluggyTxNext("?cursor=page2"), "tx-1")
			},
		}
		srv := newPluggyTxFakeServer(t, fake)
		svc := newPluggyTxService(t, srv)

		results, err := svc.fetchPluggyTransactionPages(context.Background(), srv.Client(), "k", "acc-1", "2026-11-01")
		if err == nil {
			t.Fatal("want an error when page 2 returns invalid JSON")
		}
		if want := "GET /v2/transactions: invalid response"; err.Error() != want {
			t.Errorf("error=%q, want fixed text %q", err.Error(), want)
		}
		if strings.Contains(err.Error(), "111.111.111-11") || strings.Contains(err.Error(), "fake secret body") {
			t.Errorf("error %q leaks the response body", err.Error())
		}
		assertTxIDs(t, results, "tx-1")
	})
}

func TestTxCursorContextCancelKeepsPages(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	fake := &pluggyTxFake{
		respond: func(req pluggyTxRequest, n int) (int, string) {
			switch req.Cursor {
			case "":
				return http.StatusOK, pluggyTxPageBody(pluggyTxNext("?cursor=page2"), "tx-1", "tx-2")
			default:
				return http.StatusOK, pluggyTxPageBody(nil, "tx-3")
			}
		},
	}
	srv := newPluggyTxFakeServer(t, fake)
	svc := newPluggyTxService(t, srv)
	host := strings.TrimPrefix(srv.URL, "http://")

	// The context is cancelled when page 1's body is closed (after it was
	// read to EOF): the page-2 request must fail with the ctx error before
	// it ever reaches the server.
	base := srv.Client().Transport
	if base == nil {
		base = http.DefaultTransport
	}
	client := &http.Client{Transport: &txCancelOnCloseTransport{base: base, cancel: cancel}}

	results, err := svc.fetchPluggyTransactionPages(ctx, client, "k", "acc-1", "2026-11-01")
	if err == nil {
		t.Fatal("want an error when the context is cancelled mid-cursor")
	}
	if want := "GET /v2/transactions: context canceled"; err.Error() != want {
		t.Errorf("error=%q, want endpoint + ctx error text %q", err.Error(), want)
	}
	if strings.Contains(err.Error(), host) || strings.Contains(err.Error(), "acc-1") {
		t.Errorf("error %q leaks the URL host or the account id", err.Error())
	}
	assertTxIDs(t, results, "tx-1", "tx-2")
	if got := len(fake.recorded()); got != 1 {
		t.Errorf("requests=%d, want 1 (page 2 never reached the server)", got)
	}
}

func TestTxCursorRejectsFragmentInNext(t *testing.T) {
	fake := &pluggyTxFake{
		respond: func(req pluggyTxRequest, n int) (int, string) {
			if req.Cursor == "" {
				return http.StatusOK, pluggyTxPageBody(pluggyTxNext("?cursor=page2#frag"), "tx-1")
			}
			// Reached only if the fragment is (wrongly) accepted and the
			// cursor is followed to a successful end.
			return http.StatusOK, pluggyTxPageBody(nil, "tx-2")
		},
	}
	srv := newPluggyTxFakeServer(t, fake)
	svc := newPluggyTxService(t, srv)

	results, err := svc.fetchPluggyTransactionPages(context.Background(), srv.Client(), "k", "acc-1", "2026-11-01")
	if err == nil {
		t.Fatal("want an error for a next containing '#'")
	}
	if want := "GET /v2/transactions: invalid next"; err.Error() != want {
		t.Errorf("error=%q, want fixed text %q", err.Error(), want)
	}
	if strings.Contains(err.Error(), "#frag") {
		t.Errorf("error %q echoes the fragment", err.Error())
	}
	assertTxIDs(t, results, "tx-1")
	reqs := fake.recorded()
	if len(reqs) != 1 {
		t.Errorf("requests=%d, want 1 (no follow-up request after a fragment next)", len(reqs))
	}
	assertTxRequests(t, reqs, "acc-1", "2026-11-01")
}

func TestTxCursorRejectsConflictingParams(t *testing.T) {
	cases := []struct {
		name     string
		next     string
		dateFrom string
	}{
		{"other accountId", "?cursor=page2&accountId=acc-other", "2026-11-01"},
		{"duplicate accountId", "?cursor=page2&accountId=acc-1&accountId=acc-1", "2026-11-01"},
		{"empty accountId", "?cursor=page2&accountId=", "2026-11-01"},
		{"different dateFrom", "?cursor=page2&dateFrom=2026-10-01", "2026-11-01"},
		{"dateFrom present on full history", "?cursor=page2&dateFrom=2026-11-01", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fake := &pluggyTxFake{
				respond: func(req pluggyTxRequest, n int) (int, string) {
					if req.Cursor == "" {
						return http.StatusOK, pluggyTxPageBody(pluggyTxNext(c.next), "tx-1")
					}
					return http.StatusOK, pluggyTxPageBody(nil, "tx-2")
				},
			}
			srv := newPluggyTxFakeServer(t, fake)
			svc := newPluggyTxService(t, srv)

			results, err := svc.fetchPluggyTransactionPages(context.Background(), srv.Client(), "k", "acc-1", c.dateFrom)
			if err == nil {
				t.Fatalf("want an error for a conflicting next %q", c.next)
			}
			if want := "GET /v2/transactions: invalid next"; err.Error() != want {
				t.Errorf("error=%q, want fixed text %q", err.Error(), want)
			}
			if strings.Contains(err.Error(), c.next) {
				t.Errorf("error %q echoes the next value %q", err.Error(), c.next)
			}
			assertTxIDs(t, results, "tx-1")
			reqs := fake.recorded()
			if len(reqs) != 1 {
				t.Errorf("requests=%d, want 1 (no request is made after a conflicting next)", len(reqs))
			}
			assertTxRequests(t, reqs, "acc-1", c.dateFrom)
		})
	}
}

func TestTxCursorRepeatDetectionIsNormalised(t *testing.T) {
	t.Run("a-b-a loop", func(t *testing.T) {
		fake := &pluggyTxFake{
			respond: func(req pluggyTxRequest, n int) (int, string) {
				switch req.Cursor {
				case "":
					return http.StatusOK, pluggyTxPageBody(pluggyTxNext("?cursor=b"), "tx-1")
				case "b":
					return http.StatusOK, pluggyTxPageBody(pluggyTxNext("?cursor=a"), "tx-2")
				case "a":
					return http.StatusOK, pluggyTxPageBody(pluggyTxNext("?cursor=b"), "tx-3")
				default:
					return http.StatusNotFound, `{}`
				}
			},
		}
		srv := newPluggyTxFakeServer(t, fake)
		svc := newPluggyTxService(t, srv)

		results, err := svc.fetchPluggyTransactionPages(context.Background(), srv.Client(), "k", "acc-1", "2026-11-01")
		if err == nil {
			t.Fatal("want a repeated-next error for an A-B-A cursor loop")
		}
		if want := "GET /v2/transactions: repeated next"; err.Error() != want {
			t.Errorf("error=%q, want %q", err.Error(), want)
		}
		assertTxIDs(t, results, "tx-1", "tx-2", "tx-3")
		reqs := fake.recorded()
		if len(reqs) != 3 {
			t.Errorf("requests=%d, want 3 (the repeated next is never followed)", len(reqs))
		}
		assertTxRequests(t, reqs, "acc-1", "2026-11-01")
	})

	t.Run("next equals first page query", func(t *testing.T) {
		cases := []struct {
			name string
			next string
		}{
			{"exact", "?accountId=acc-1&dateFrom=2026-11-01"},
			{"reordered", "?dateFrom=2026-11-01&accountId=acc-1"},
			{"bare question mark re-adds to the first query", "?"},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				fake := &pluggyTxFake{
					respond: func(req pluggyTxRequest, n int) (int, string) {
						if n == 1 {
							return http.StatusOK, pluggyTxPageBody(pluggyTxNext(c.next), "tx-1")
						}
						return http.StatusOK, pluggyTxPageBody(nil, "tx-2")
					},
				}
				srv := newPluggyTxFakeServer(t, fake)
				svc := newPluggyTxService(t, srv)

				results, err := svc.fetchPluggyTransactionPages(context.Background(), srv.Client(), "k", "acc-1", "2026-11-01")
				if err == nil {
					t.Fatalf("want a repeated-next error for a next equal to the first query %q", c.next)
				}
				if want := "GET /v2/transactions: repeated next"; err.Error() != want {
					t.Errorf("error=%q, want %q", err.Error(), want)
				}
				assertTxIDs(t, results, "tx-1")
				reqs := fake.recorded()
				if len(reqs) != 1 {
					t.Errorf("requests=%d, want 1 (the first query is never re-followed)", len(reqs))
				}
				assertTxRequests(t, reqs, "acc-1", "2026-11-01")
			})
		}
	})

	t.Run("cursor with and without params normalises to the same suffix", func(t *testing.T) {
		fake := &pluggyTxFake{
			respond: func(req pluggyTxRequest, n int) (int, string) {
				switch req.Cursor {
				case "":
					return http.StatusOK, pluggyTxPageBody(pluggyTxNext("?cursor=a"), "tx-1")
				case "a":
					// The same cursor, now spelled with the params the
					// client re-added: after normalisation it is the
					// suffix already followed for page 2.
					return http.StatusOK, pluggyTxPageBody(
						pluggyTxNext("?cursor=a&accountId=acc-1&dateFrom=2026-11-01"), "tx-2")
				default:
					return http.StatusOK, pluggyTxPageBody(nil, "tx-3")
				}
			},
		}
		srv := newPluggyTxFakeServer(t, fake)
		svc := newPluggyTxService(t, srv)

		results, err := svc.fetchPluggyTransactionPages(context.Background(), srv.Client(), "k", "acc-1", "2026-11-01")
		if err == nil {
			t.Fatal("want a repeated-next error when a next normalises to an earlier suffix")
		}
		if want := "GET /v2/transactions: repeated next"; err.Error() != want {
			t.Errorf("error=%q, want %q", err.Error(), want)
		}
		assertTxIDs(t, results, "tx-1", "tx-2")
		reqs := fake.recorded()
		if len(reqs) != 2 {
			t.Errorf("requests=%d, want 2 (normalisation catches the repeat at page 2)", len(reqs))
		}
		assertTxRequests(t, reqs, "acc-1", "2026-11-01")
	})
}

func TestTxCursorMalformedNextBranches(t *testing.T) {
	cases := []struct {
		name string
		next string
	}{
		{"invalid escape", "?%zz"},
		{"control character", "?cursor=a\x01b"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fake := &pluggyTxFake{
				respond: func(req pluggyTxRequest, n int) (int, string) {
					if n == 1 {
						return http.StatusOK, pluggyTxPageBody(pluggyTxNext(c.next), "tx-1")
					}
					return http.StatusOK, pluggyTxPageBody(nil, "tx-2")
				},
			}
			srv := newPluggyTxFakeServer(t, fake)
			svc := newPluggyTxService(t, srv)
			host := strings.TrimPrefix(srv.URL, "http://")

			results, err := svc.fetchPluggyTransactionPages(context.Background(), srv.Client(), "k", "acc-1", "2026-11-01")
			if err == nil {
				t.Fatalf("want an error for a malformed next %q", c.next)
			}
			if want := "GET /v2/transactions: invalid next"; err.Error() != want {
				t.Errorf("error=%q, want fixed text %q", err.Error(), want)
			}
			if strings.Contains(err.Error(), c.next) || strings.Contains(err.Error(), host) {
				t.Errorf("error %q echoes the next value or leaks the host", err.Error())
			}
			assertTxIDs(t, results, "tx-1")
			reqs := fake.recorded()
			if len(reqs) != 1 {
				t.Errorf("requests=%d, want 1 (no follow-up request after a malformed next)", len(reqs))
			}
			assertTxRequests(t, reqs, "acc-1", "2026-11-01")
		})
	}
}
