package testfixture

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

const (
	fakeTestItemID   = "fake-item-1"
	fakeTestAccount1 = "fake-acc-1"
	fakeTestAccount2 = "fake-acc-2"
	fakeTestDateFrom = "2026-12-10"
)

type fakePluggyResponse struct {
	code int
	body []byte
}

func fakePluggyDo(t *testing.T, method, url, apiKey, body string) fakePluggyResponse {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	if apiKey != "" {
		req.Header.Set(fakeHeaderAPIKey, apiKey)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s: %v", url, err)
	}
	if got := resp.Header.Get("Content-Type"); got != "application/json" {
		t.Fatalf("%s content type = %q, want application/json", url, got)
	}
	return fakePluggyResponse{code: resp.StatusCode, body: raw}
}

func fakePluggyGet(t *testing.T, f *FakePluggy, path string) fakePluggyResponse {
	t.Helper()
	return fakePluggyDo(t, http.MethodGet, f.URL()+path, FakePluggyAPIKey, "")
}

// fakePluggyFetch is safe to call from a goroutine: it reports with an error, not t.Fatalf.
func fakePluggyFetch(f *FakePluggy, path string) (int, error) {
	req, err := http.NewRequest(http.MethodGet, f.URL()+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set(fakeHeaderAPIKey, FakePluggyAPIKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, nil
}

func fakePluggyDecode(t *testing.T, resp fakePluggyResponse, v any) {
	t.Helper()
	if resp.code != http.StatusOK {
		t.Fatalf("status = %d, body %s", resp.code, resp.body)
	}
	if err := json.Unmarshal(resp.body, v); err != nil {
		t.Fatalf("decode %s: %v", resp.body, err)
	}
}

func fakePluggyIDs(t *testing.T, results []json.RawMessage) []string {
	t.Helper()
	ids := make([]string, 0, len(results))
	for _, r := range results {
		var obj struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(r, &obj); err != nil {
			t.Fatalf("decode result %s: %v", r, err)
		}
		ids = append(ids, obj.ID)
	}
	return ids
}

func fakePluggyEqual(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("ids = %v, want %v", got, want)
	}
}

// fakeTx builds a valid transaction body with the given id and date.
func fakeTx(t *testing.T, id, date string) string {
	t.Helper()
	body, err := FullPluggyTransaction(t, PluggyTxInput{
		ID: id, Date: date, Type: "DEBIT", Amount: -10, Description: id,
	})
	if err != nil {
		t.Fatalf("build transaction %s: %v", id, err)
	}
	return body
}

type fakePluggyList struct {
	Page       int               `json:"page"`
	TotalPages int               `json:"totalPages"`
	Results    []json.RawMessage `json:"results"`
}

type fakePluggyTxPage struct {
	Results []json.RawMessage `json:"results"`
	Next    *string           `json:"next"`
}

// recordingHelper records Fatalf instead of stopping the test, so rejection paths can be asserted.
type recordingHelper struct {
	fatals   []string
	cleanups []func()
}

func (r *recordingHelper) Helper() {}
func (r *recordingHelper) Fatalf(format string, args ...any) {
	r.fatals = append(r.fatals, fmt.Sprintf(format, args...))
}
func (r *recordingHelper) Cleanup(fn func()) { r.cleanups = append(r.cleanups, fn) }

func TestFakePluggyAuthReturnsAPIKey(t *testing.T) {
	f := NewFakePluggy(t)
	body := `{"clientId":"` + FakePluggyClientID + `","clientSecret":"` + FakePluggyClientSecret + `"}`
	resp := fakePluggyDo(t, http.MethodPost, f.URL()+fakePathAuth, "", body)
	var out struct {
		APIKey string `json:"apiKey"`
	}
	fakePluggyDecode(t, resp, &out)
	if out.APIKey != FakePluggyAPIKey {
		t.Fatalf("apiKey = %q, want %q", out.APIKey, FakePluggyAPIKey)
	}

	bad := fakePluggyDo(t, http.MethodPost, f.URL()+fakePathAuth, "", `{"clientId":"x","clientSecret":"y"}`)
	if bad.code != http.StatusUnauthorized {
		t.Fatalf("bad credentials status = %d, want 401", bad.code)
	}
}

func TestFakePluggyRequiresAPIKey(t *testing.T) {
	f := NewFakePluggy(t)
	f.SetItems(map[string]string{fakeTestItemID: `{"id":"fake-item-1","status":"UPDATED"}`})
	resp := fakePluggyDo(t, http.MethodGet, f.URL()+fakePathItemPrefix+fakeTestItemID, "wrong", "")
	if resp.code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.code)
	}
}

func TestFakePluggyServesItemsAccountsBills(t *testing.T) {
	f := NewFakePluggy(t)
	f.SetItems(map[string]string{
		fakeTestItemID: `{"id":"fake-item-1","status":"UPDATED"}`,
	})
	f.SetAccounts(fakeTestItemID, `{"id":"fake-acc-1","type":"BANK"}`, `{"id":"fake-acc-2","type":"CREDIT"}`)
	f.SetBills(fakeTestAccount2, `{"id":"fake-bill-1","dueDate":"2026-12-10"}`)

	var item struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	fakePluggyDecode(t, fakePluggyGet(t, f, fakePathItemPrefix+fakeTestItemID), &item)
	if item.ID != fakeTestItemID || item.Status != "UPDATED" {
		t.Fatalf("item = %+v", item)
	}

	var accounts fakePluggyList
	fakePluggyDecode(t, fakePluggyGet(t, f, fakePathAccounts+"?"+fakeQueryItemID+"="+fakeTestItemID+"&"+fakeQueryPage+"=1"), &accounts)
	fakePluggyEqual(t, fakePluggyIDs(t, accounts.Results), []string{fakeTestAccount1, fakeTestAccount2})
	if accounts.TotalPages != 1 {
		t.Fatalf("totalPages = %d, want 1", accounts.TotalPages)
	}

	var bills fakePluggyList
	fakePluggyDecode(t, fakePluggyGet(t, f, fakePathBills+"?"+fakeQueryAccountID+"="+fakeTestAccount2+"&"+fakeQueryPage+"=1"), &bills)
	fakePluggyEqual(t, fakePluggyIDs(t, bills.Results), []string{"fake-bill-1"})

	var empty fakePluggyList
	fakePluggyDecode(t, fakePluggyGet(t, f, fakePathAccounts+"?"+fakeQueryItemID+"="+fakeTestItemID+"&"+fakeQueryPage+"=2"), &empty)
	if len(empty.Results) != 0 {
		t.Fatalf("page 2 results = %d, want 0", len(empty.Results))
	}
}

func TestFakePluggyIdentityDocument(t *testing.T) {
	f := NewFakePluggy(t)
	var out struct {
		Document *string `json:"document"`
	}
	fakePluggyDecode(t, fakePluggyGet(t, f, fakePathIdentity+"?"+fakeQueryItemID+"="+fakeTestItemID), &out)
	if out.Document != nil {
		t.Fatalf("default document = %q, want null", *out.Document)
	}

	f.SetIdentityDocument("00000000000")
	fakePluggyDecode(t, fakePluggyGet(t, f, fakePathIdentity+"?"+fakeQueryItemID+"="+fakeTestItemID), &out)
	if out.Document == nil || *out.Document != "00000000000" {
		t.Fatalf("document = %v, want fake value", out.Document)
	}
}

func TestFakePluggyTransactionsPaginate(t *testing.T) {
	f := NewFakePluggy(t)
	f.SetTransactionPageSize(2)
	f.SetTransactions(fakeTestAccount1,
		fakeTx(t, "fake-tx-1", "2026-12-01"),
		fakeTx(t, "fake-tx-2", "2026-12-02"),
		fakeTx(t, "fake-tx-3", "2026-12-03"),
	)

	var first fakePluggyTxPage
	fakePluggyDecode(t, fakePluggyGet(t, f, fakePathTransactions+"?"+fakeQueryAccountID+"="+fakeTestAccount1), &first)
	fakePluggyEqual(t, fakePluggyIDs(t, first.Results), []string{"fake-tx-1", "fake-tx-2"})
	if first.Next == nil || !strings.HasPrefix(*first.Next, "?") || !strings.Contains(*first.Next, fakeQueryAccountID+"="+fakeTestAccount1) {
		t.Fatalf("next = %v, want query with accountId", first.Next)
	}

	var second fakePluggyTxPage
	fakePluggyDecode(t, fakePluggyGet(t, f, fakePathTransactions+*first.Next), &second)
	fakePluggyEqual(t, fakePluggyIDs(t, second.Results), []string{"fake-tx-3"})
	if second.Next != nil {
		t.Fatalf("last page next = %q, want null", *second.Next)
	}
	if f.Requests(fakePathTransactions) != 2 {
		t.Fatalf("transaction requests = %d, want 2", f.Requests(fakePathTransactions))
	}
}

func TestFakePluggyDateFromFiltersAndIsRecorded(t *testing.T) {
	f := NewFakePluggy(t)
	f.SetTransactionPageSize(1)
	f.SetTransactions(fakeTestAccount1,
		fakeTx(t, "fake-tx-old", "2026-12-01"),
		fakeTx(t, "fake-tx-edge", fakeTestDateFrom),
		fakeTx(t, "fake-tx-new", "2026-12-20"),
	)

	var first fakePluggyTxPage
	path := fakePathTransactions + "?" + fakeQueryAccountID + "=" + fakeTestAccount1 + "&" + fakeQueryDateFrom + "=" + fakeTestDateFrom
	fakePluggyDecode(t, fakePluggyGet(t, f, path), &first)
	fakePluggyEqual(t, fakePluggyIDs(t, first.Results), []string{"fake-tx-edge"})
	if first.Next == nil || !strings.Contains(*first.Next, fakeQueryDateFrom+"="+fakeTestDateFrom) {
		t.Fatalf("next = %v, want dateFrom carried", first.Next)
	}

	var second fakePluggyTxPage
	fakePluggyDecode(t, fakePluggyGet(t, f, fakePathTransactions+*first.Next), &second)
	fakePluggyEqual(t, fakePluggyIDs(t, second.Results), []string{"fake-tx-new"})

	want := fakeQueryAccountID + "=" + fakeTestAccount1 + "&" + fakeQueryDateFrom + "=" + fakeTestDateFrom
	if got := f.LastQuery(fakePathTransactions); !strings.Contains(got, fakeQueryDateFrom+"="+fakeTestDateFrom) {
		t.Fatalf("last query = %q, want it to carry dateFrom (%s)", got, want)
	}
}

func TestFakePluggyDateFromKeepsRowsWithoutParsableDate(t *testing.T) {
	f := NewFakePluggy(t)
	f.SetTransactions(fakeTestAccount1,
		fakeTx(t, "fake-tx-old", "2026-12-01"),
		`{"id":"fake-tx-nodate","description":"`+Description("no date")+`"}`,
	)
	var page fakePluggyTxPage
	fakePluggyDecode(t, fakePluggyGet(t, f, fakePathTransactions+"?"+fakeQueryAccountID+"="+fakeTestAccount1+"&"+fakeQueryDateFrom+"="+fakeTestDateFrom), &page)
	fakePluggyEqual(t, fakePluggyIDs(t, page.Results), []string{"fake-tx-nodate"})
}

func TestFakePluggyReplacingDataChangesNextResponse(t *testing.T) {
	f := NewFakePluggy(t)
	f.SetAccounts(fakeTestItemID, `{"id":"fake-acc-1"}`)
	var before fakePluggyList
	fakePluggyDecode(t, fakePluggyGet(t, f, fakePathAccounts+"?"+fakeQueryItemID+"="+fakeTestItemID), &before)
	fakePluggyEqual(t, fakePluggyIDs(t, before.Results), []string{fakeTestAccount1})

	f.SetAccounts(fakeTestItemID, `{"id":"fake-acc-9"}`, `{"id":"fake-acc-8"}`)
	var after fakePluggyList
	fakePluggyDecode(t, fakePluggyGet(t, f, fakePathAccounts+"?"+fakeQueryItemID+"="+fakeTestItemID), &after)
	fakePluggyEqual(t, fakePluggyIDs(t, after.Results), []string{"fake-acc-9", "fake-acc-8"})
}

func TestFakePluggyCountsRequestsPerPath(t *testing.T) {
	f := NewFakePluggy(t)
	f.SetItems(map[string]string{fakeTestItemID: `{"id":"fake-item-1"}`})
	fakePluggyGet(t, f, fakePathItemPrefix+fakeTestItemID)
	fakePluggyGet(t, f, fakePathItemPrefix+fakeTestItemID)
	fakePluggyGet(t, f, fakePathAccounts+"?"+fakeQueryItemID+"="+fakeTestItemID)
	fakePluggyDo(t, http.MethodPost, f.URL()+fakePathAuth, "", `{}`)

	if got := f.Requests(fakePathItemPrefix + fakeTestItemID); got != 2 {
		t.Fatalf("item requests = %d, want 2", got)
	}
	if got := f.Requests(fakePathAccounts); got != 1 {
		t.Fatalf("accounts requests = %d, want 1", got)
	}
	if got := f.Requests(fakePathAuth); got != 1 {
		t.Fatalf("auth requests = %d, want 1", got)
	}
	if got := f.Requests(fakePathBills); got != 0 {
		t.Fatalf("bills requests = %d, want 0", got)
	}
}

func TestFakePluggyPositionsEndpointsAreNotServed(t *testing.T) {
	f := NewFakePluggy(t)
	resp := fakePluggyGet(t, f, "/investments")
	if resp.code != http.StatusNotFound || !json.Valid(resp.body) {
		t.Fatalf("status = %d body %s, want JSON 404", resp.code, resp.body)
	}
}

func TestFakePluggyUnknownPathsReturnJSON404(t *testing.T) {
	f := NewFakePluggy(t)
	resp := fakePluggyGet(t, f, "/nope")
	if resp.code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.code)
	}
	var detail struct {
		Detail string `json:"detail"`
	}
	if err := json.Unmarshal(resp.body, &detail); err != nil || detail.Detail == "" {
		t.Fatalf("body = %s, want JSON detail", resp.body)
	}

	missing := fakePluggyGet(t, f, fakePathItemPrefix+"fake-missing")
	if missing.code != http.StatusNotFound || !json.Valid(missing.body) {
		t.Fatalf("missing item status = %d body %s", missing.code, missing.body)
	}
}

func TestFullPluggyTransactionShape(t *testing.T) {
	cases := []struct {
		name        string
		in          PluggyTxInput
		wantStatus  string
		wantPayer   string
		wantPayerIS string
		wantRecv    string
		wantPayData bool
	}{
		{
			name:       "defaults and no payment data",
			in:         PluggyTxInput{ID: "fake-tx-1", Date: "2026-12-05", Type: "CREDIT", Amount: 12.5, Description: "plain"},
			wantStatus: "POSTED",
		},
		{
			name: "payer and receiver documents with ISPB",
			in: PluggyTxInput{
				ID: "fake-tx-2", Date: "2026-12-06", Type: "DEBIT", Status: "PENDING", Amount: -3,
				Description: "pix", PayerDocument: "11111111111", PayerISPB: "00000001",
				ReceiverDocument: "22222222222", ReceiverISPB: "00000002",
			},
			wantStatus: "PENDING", wantPayer: "11111111111", wantPayerIS: "00000001",
			wantRecv: "22222222222", wantPayData: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body, err := FullPluggyTransaction(t, tc.in)
			if err != nil {
				t.Fatalf("build: %v", err)
			}
			var got struct {
				ID          string  `json:"id"`
				Date        string  `json:"date"`
				Description string  `json:"description"`
				Status      string  `json:"status"`
				Type        string  `json:"type"`
				Amount      float64 `json:"amount"`
				PaymentData *struct {
					Payer    *fakeTxParty `json:"payer"`
					Receiver *fakeTxParty `json:"receiver"`
				} `json:"paymentData"`
			}
			if err := json.Unmarshal([]byte(body), &got); err != nil {
				t.Fatalf("decode %s: %v", body, err)
			}
			if got.Date != tc.in.Date+"T03:00:00Z" {
				t.Fatalf("date = %q", got.Date)
			}
			if !HasPrefix(got.Description) || got.Status != tc.wantStatus || got.Type != tc.in.Type {
				t.Fatalf("tx = %+v", got)
			}
			if (got.PaymentData != nil) != tc.wantPayData {
				t.Fatalf("paymentData present = %v, want %v", got.PaymentData != nil, tc.wantPayData)
			}
			if !tc.wantPayData {
				return
			}
			if p := got.PaymentData.Payer; p == nil || p.DocumentNumber == nil || p.DocumentNumber.Value != tc.wantPayer || p.ISPB != tc.wantPayerIS {
				t.Fatalf("payer = %+v", p)
			}
			if r := got.PaymentData.Receiver; r == nil || r.DocumentNumber == nil || r.DocumentNumber.Value != tc.wantRecv {
				t.Fatalf("receiver = %+v", r)
			}
		})
	}
}

func TestFullPluggyTransactionRejectsBadInput(t *testing.T) {
	rec := &recordingHelper{}
	if _, err := FullPluggyTransaction(rec, PluggyTxInput{Date: "2026-12-05", Type: "SALE"}); err == nil {
		t.Fatal("bad type accepted")
	}
	if _, err := FullPluggyTransaction(rec, PluggyTxInput{Date: "05/12/2026", Type: "DEBIT"}); err == nil {
		t.Fatal("bad date accepted")
	}
	if len(rec.fatals) != 2 {
		t.Fatalf("fatals = %v, want 2", rec.fatals)
	}
}

func TestFakePluggySetTransactionsRejectsUnprefixedDescription(t *testing.T) {
	rec := &recordingHelper{}
	f := NewFakePluggy(rec)
	defer func() {
		for _, fn := range rec.cleanups {
			fn()
		}
	}()
	f.SetTransactions(fakeTestAccount1, `{"id":"fake-tx-x","description":"real merchant"}`)
	if len(rec.fatals) != 1 || !strings.Contains(rec.fatals[0], "lacks the") {
		t.Fatalf("fatals = %v, want one prefix failure", rec.fatals)
	}
	var page fakePluggyTxPage
	fakePluggyDecode(t, fakePluggyGet(t, f, fakePathTransactions+"?"+fakeQueryAccountID+"="+fakeTestAccount1), &page)
	if len(page.Results) != 0 {
		t.Fatalf("rejected body was stored: %d results", len(page.Results))
	}
}

func TestFakePluggySetItemsRejectsInvalidJSON(t *testing.T) {
	rec := &recordingHelper{}
	f := NewFakePluggy(rec)
	defer func() {
		for _, fn := range rec.cleanups {
			fn()
		}
	}()
	f.SetItems(map[string]string{fakeTestItemID: `{not json`})
	if len(rec.fatals) != 1 {
		t.Fatalf("fatals = %v, want one invalid JSON failure", rec.fatals)
	}
	if resp := fakePluggyGet(t, f, fakePathItemPrefix+fakeTestItemID); resp.code != http.StatusNotFound {
		t.Fatalf("invalid item was stored: status %d", resp.code)
	}
}

func TestFakePluggyConcurrentSetTransactionsIsRaceFree(t *testing.T) {
	f := NewFakePluggy(t)
	f.SetTransactionPageSize(1)
	const rounds = 50

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < rounds; i++ {
			f.SetTransactions(fakeTestAccount1,
				fakeTxNoT("fake-tx-a", "2026-12-01"),
				fakeTxNoT("fake-tx-b", "2026-12-02"),
			)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < rounds; i++ {
			if _, err := fakePluggyFetch(f, fakePathTransactions+"?"+fakeQueryAccountID+"="+fakeTestAccount1); err != nil {
				t.Errorf("fetch: %v", err)
				return
			}
		}
	}()
	wg.Wait()
}

// TestFakePluggyConcurrentRequestsCountExactly does not need -race: every
// GET must be counted once, whatever the interleaving.
func TestFakePluggyConcurrentRequestsCountExactly(t *testing.T) {
	f := NewFakePluggy(t)
	f.SetTransactions(fakeTestAccount1, fakeTxNoT("fake-tx-a", "2026-12-01"))
	const workers, rounds = 8, 25

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < rounds; i++ {
				f.SetTransactions(fakeTestAccount1, fakeTxNoT("fake-tx-a", "2026-12-01"))
				_ = f.Requests(fakePathTransactions)
				_ = f.LastQuery(fakePathTransactions)
				code, err := fakePluggyFetch(f, fakePathTransactions+"?"+fakeQueryAccountID+"="+fakeTestAccount1)
				if err != nil || code != http.StatusOK {
					t.Errorf("fetch code=%d err=%v", code, err)
					return
				}
			}
		}()
	}
	wg.Wait()
	if got, want := f.Requests(fakePathTransactions), workers*rounds; got != want {
		t.Fatalf("counted %d transaction requests, want %d", got, want)
	}
}

// fakeTxNoT builds a body without a testing.T, for goroutines. The fixed
// inputs are valid, so the helper never reports a failure.
func fakeTxNoT(id, date string) string {
	body, err := FullPluggyTransaction(&recordingHelper{}, PluggyTxInput{
		ID: id, Date: date, Type: "DEBIT", Amount: -10, Description: id,
	})
	if err != nil {
		panic(err)
	}
	return body
}
