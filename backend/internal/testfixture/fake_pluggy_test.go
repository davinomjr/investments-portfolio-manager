package testfixture

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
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
		req.Header.Set(fakePluggyAPIKeyHeader, apiKey)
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

type fakePluggyList struct {
	Page       int               `json:"page"`
	TotalPages int               `json:"totalPages"`
	Results    []json.RawMessage `json:"results"`
}

type fakePluggyTxPage struct {
	Results []json.RawMessage `json:"results"`
	Next    *string           `json:"next"`
}

func TestFakePluggyAuthReturnsAPIKey(t *testing.T) {
	f := NewFakePluggy(t)
	body := `{"clientId":"` + FakePluggyClientID + `","clientSecret":"` + FakePluggyClientSecret + `"}`
	resp := fakePluggyDo(t, http.MethodPost, f.URL()+"/auth", "", body)
	var out struct {
		APIKey string `json:"apiKey"`
	}
	fakePluggyDecode(t, resp, &out)
	if out.APIKey != FakePluggyAPIKey {
		t.Fatalf("apiKey = %q, want %q", out.APIKey, FakePluggyAPIKey)
	}

	bad := fakePluggyDo(t, http.MethodPost, f.URL()+"/auth", "", `{"clientId":"x","clientSecret":"y"}`)
	if bad.code != http.StatusUnauthorized {
		t.Fatalf("bad credentials status = %d, want 401", bad.code)
	}
}

func TestFakePluggyRequiresAPIKey(t *testing.T) {
	f := NewFakePluggy(t)
	f.SetItems(map[string]string{"fake-item-1": `{"id":"fake-item-1","status":"UPDATED"}`})
	resp := fakePluggyDo(t, http.MethodGet, f.URL()+"/items/fake-item-1", "wrong", "")
	if resp.code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.code)
	}
}

func TestFakePluggyServesItemsAccountsBills(t *testing.T) {
	f := NewFakePluggy(t)
	f.SetItems(map[string]string{
		"fake-item-1": `{"id":"fake-item-1","status":"UPDATED"}`,
	})
	f.SetAccounts("fake-item-1", `{"id":"fake-acc-1","type":"BANK"}`, `{"id":"fake-acc-2","type":"CREDIT"}`)
	f.SetBills("fake-acc-2", `{"id":"fake-bill-1","dueDate":"2026-12-10"}`)

	var item struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	fakePluggyDecode(t, fakePluggyGet(t, f, "/items/fake-item-1"), &item)
	if item.ID != "fake-item-1" || item.Status != "UPDATED" {
		t.Fatalf("item = %+v", item)
	}

	var accounts fakePluggyList
	fakePluggyDecode(t, fakePluggyGet(t, f, "/accounts?itemId=fake-item-1&page=1"), &accounts)
	fakePluggyEqual(t, fakePluggyIDs(t, accounts.Results), []string{"fake-acc-1", "fake-acc-2"})
	if accounts.TotalPages != 1 {
		t.Fatalf("totalPages = %d, want 1", accounts.TotalPages)
	}

	var bills fakePluggyList
	fakePluggyDecode(t, fakePluggyGet(t, f, "/bills?accountId=fake-acc-2&page=1"), &bills)
	fakePluggyEqual(t, fakePluggyIDs(t, bills.Results), []string{"fake-bill-1"})

	var empty fakePluggyList
	fakePluggyDecode(t, fakePluggyGet(t, f, "/accounts?itemId=fake-item-1&page=2"), &empty)
	if len(empty.Results) != 0 {
		t.Fatalf("page 2 results = %d, want 0", len(empty.Results))
	}
}

func TestFakePluggyIdentityDocument(t *testing.T) {
	f := NewFakePluggy(t)
	var out struct {
		Document *string `json:"document"`
	}
	fakePluggyDecode(t, fakePluggyGet(t, f, "/identity?itemId=fake-item-1"), &out)
	if out.Document != nil {
		t.Fatalf("default document = %q, want null", *out.Document)
	}

	f.SetIdentityDocument("00000000000")
	fakePluggyDecode(t, fakePluggyGet(t, f, "/identity?itemId=fake-item-1"), &out)
	if out.Document == nil || *out.Document != "00000000000" {
		t.Fatalf("document = %v, want fake value", out.Document)
	}
}

func TestFakePluggyTransactionsPaginate(t *testing.T) {
	f := NewFakePluggy(t)
	f.SetTransactionPageSize(2)
	var bodies []string
	for i, id := range []string{"fake-tx-1", "fake-tx-2", "fake-tx-3"} {
		fields, err := PluggyTransaction(t, Description(id), float64(-10-i))
		if err != nil {
			t.Fatalf("build transaction: %v", err)
		}
		bodies = append(bodies, `{"id":"`+id+`",`+fields[1:])
	}
	f.SetTransactions("fake-acc-1", bodies...)

	var first fakePluggyTxPage
	fakePluggyDecode(t, fakePluggyGet(t, f, "/v2/transactions?accountId=fake-acc-1"), &first)
	fakePluggyEqual(t, fakePluggyIDs(t, first.Results), []string{"fake-tx-1", "fake-tx-2"})
	if first.Next == nil || !strings.HasPrefix(*first.Next, "?") || !strings.Contains(*first.Next, "accountId=fake-acc-1") {
		t.Fatalf("next = %v, want query with accountId", first.Next)
	}

	var second fakePluggyTxPage
	fakePluggyDecode(t, fakePluggyGet(t, f, "/v2/transactions"+*first.Next), &second)
	fakePluggyEqual(t, fakePluggyIDs(t, second.Results), []string{"fake-tx-3"})
	if second.Next != nil {
		t.Fatalf("last page next = %q, want null", *second.Next)
	}
	if f.Requests("/v2/transactions") != 2 {
		t.Fatalf("transaction requests = %d, want 2", f.Requests("/v2/transactions"))
	}
}

func TestFakePluggyReplacingDataChangesNextResponse(t *testing.T) {
	f := NewFakePluggy(t)
	f.SetAccounts("fake-item-1", `{"id":"fake-acc-1"}`)
	var before fakePluggyList
	fakePluggyDecode(t, fakePluggyGet(t, f, "/accounts?itemId=fake-item-1"), &before)
	fakePluggyEqual(t, fakePluggyIDs(t, before.Results), []string{"fake-acc-1"})

	f.SetAccounts("fake-item-1", `{"id":"fake-acc-9"}`, `{"id":"fake-acc-8"}`)
	var after fakePluggyList
	fakePluggyDecode(t, fakePluggyGet(t, f, "/accounts?itemId=fake-item-1"), &after)
	fakePluggyEqual(t, fakePluggyIDs(t, after.Results), []string{"fake-acc-9", "fake-acc-8"})
}

func TestFakePluggyCountsRequestsPerPath(t *testing.T) {
	f := NewFakePluggy(t)
	f.SetItems(map[string]string{"fake-item-1": `{"id":"fake-item-1"}`})
	fakePluggyGet(t, f, "/items/fake-item-1")
	fakePluggyGet(t, f, "/items/fake-item-1")
	fakePluggyGet(t, f, "/accounts?itemId=fake-item-1")
	fakePluggyDo(t, http.MethodPost, f.URL()+"/auth", "", `{}`)

	if got := f.Requests("/items/fake-item-1"); got != 2 {
		t.Fatalf("item requests = %d, want 2", got)
	}
	if got := f.Requests("/accounts"); got != 1 {
		t.Fatalf("accounts requests = %d, want 1", got)
	}
	if got := f.Requests("/auth"); got != 1 {
		t.Fatalf("auth requests = %d, want 1", got)
	}
	if got := f.Requests("/bills"); got != 0 {
		t.Fatalf("bills requests = %d, want 0", got)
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

	missing := fakePluggyGet(t, f, "/items/fake-missing")
	if missing.code != http.StatusNotFound || !json.Valid(missing.body) {
		t.Fatalf("missing item status = %d body %s", missing.code, missing.body)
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
			body, err := PluggyTransaction(t, Description("fake-writer"), float64(-i))
			if err != nil {
				t.Errorf("build transaction: %v", err)
				return
			}
			f.SetTransactions("fake-acc-1", `{"id":"fake-tx-a",`+body[1:], `{"id":"fake-tx-b",`+body[1:])
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < rounds; i++ {
			req, err := http.NewRequest(http.MethodGet, f.URL()+"/v2/transactions?accountId=fake-acc-1", nil)
			if err != nil {
				t.Errorf("build request: %v", err)
				return
			}
			req.Header.Set(fakePluggyAPIKeyHeader, FakePluggyAPIKey)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Errorf("request: %v", err)
				return
			}
			var page fakePluggyTxPage
			err = json.NewDecoder(resp.Body).Decode(&page)
			resp.Body.Close()
			if err != nil {
				t.Errorf("decode page: %v", err)
				return
			}
		}
	}()
	wg.Wait()
}
