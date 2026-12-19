package services

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// maxPluggyTransactionPages bounds GET /v2/transactions cursor paging for
// one account: a cursor that keeps producing new pages beyond this is
// treated as broken instead of being followed forever. A full history is a
// few thousand transactions, so 200 pages is far above any real response.
const maxPluggyTransactionPages = 200

// fetchPluggyTransactionPages reads every page of GET /v2/transactions for
// one account and returns the raw results in page order. It is client-only:
// it writes nothing to the database, decodes no result beyond the page
// envelope (each result stays a json.RawMessage for the mapping layer to
// own), and applies no window logic of its own — the caller chooses
// dateFrom ("" on a full history, a YYYY-MM-DD date otherwise).
//
// The returned results are the contract for a mid-cursor failure: on any
// error the results from the pages read before the failure are still
// returned together with the error, so a caller can upsert the pages it
// already fetched (real data) while treating the account as failed. On
// success the error is nil and every result is returned.
//
// Paging follows the response's `next` cursor, which is a query string
// starting with "?" (null or empty ends the cursor). `next` is appended to
// the base URL + "/v2/transactions" only — it is never parsed as a URL, so
// a hostile or broken `next` cannot change the host — and a `next` that
// does not start with "?" is an error. If a `next` query lacks accountId,
// or lacks dateFrom when a dateFrom was given, the missing parameter is
// re-added: Pluggy is not verified to keep them. Guards: the same `next`
// seen twice, and more than maxPluggyTransactionPages pages, are errors.
//
// Every error carries the endpoint plus a fixed cause text only (the HTTP
// status code, "request failed", "invalid response", "build request
// failed", "invalid next", "repeated next", "too many pages", or the
// context error text) — never a response body, a URL or host, an account
// id, a document, or a `next` value.
func (s *Service) fetchPluggyTransactionPages(ctx context.Context, client *http.Client, apiKey, accountID, dateFrom string) ([]json.RawMessage, error) {
	results := make([]json.RawMessage, 0)
	seenNext := make(map[string]struct{})

	q := url.Values{}
	q.Set("accountId", accountID)
	if dateFrom != "" {
		q.Set("dateFrom", dateFrom)
	}
	suffix := "?" + q.Encode()

	for page := 1; ; page++ {
		if page > maxPluggyTransactionPages {
			return results, fmt.Errorf("GET /v2/transactions: too many pages")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.pluggyBaseURL()+"/v2/transactions"+suffix, nil)
		if err != nil {
			// Never return the raw error: it contains the base URL (host).
			return results, fmt.Errorf("GET /v2/transactions: build request failed")
		}
		req.Header.Set("X-API-KEY", apiKey)
		req.Header.Set("Accept", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			// Never format the *url.Error: it carries the full URL. The
			// cause is either our own fixed text or the ctx error text.
			cause := "request failed"
			if ctxErr := ctx.Err(); ctxErr != nil {
				cause = ctxErr.Error()
			}
			return results, fmt.Errorf("GET /v2/transactions: %s", cause)
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			// Endpoint + status code only: a body can carry personal data.
			return results, fmt.Errorf("GET /v2/transactions: status %d", resp.StatusCode)
		}
		var out struct {
			Results []json.RawMessage `json:"results"`
			Next    *string           `json:"next"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return results, fmt.Errorf("GET /v2/transactions: invalid response")
		}
		results = append(results, out.Results...)

		if out.Next == nil || *out.Next == "" {
			return results, nil
		}
		next := *out.Next
		if !strings.HasPrefix(next, "?") {
			// Fixed text only: a malformed `next` can be an absolute URL
			// and must never be echoed into an error.
			return results, fmt.Errorf("GET /v2/transactions: invalid next")
		}
		if _, seen := seenNext[next]; seen {
			return results, fmt.Errorf("GET /v2/transactions: repeated next")
		}
		seenNext[next] = struct{}{}

		// Parse the query part only (never a URL): `next` stays appended
		// to this endpoint verbatim, and any required parameter it lacks
		// is re-added. The values already present win as sent.
		values, err := url.ParseQuery(strings.TrimPrefix(next, "?"))
		if err != nil {
			return results, fmt.Errorf("GET /v2/transactions: invalid next")
		}
		suffix = next
		missing := make([]string, 0, 2)
		if !values.Has("accountId") {
			missing = append(missing, "accountId="+url.QueryEscape(accountID))
		}
		if dateFrom != "" && !values.Has("dateFrom") {
			missing = append(missing, "dateFrom="+url.QueryEscape(dateFrom))
		}
		if len(missing) > 0 {
			if suffix == "?" {
				suffix += strings.Join(missing, "&")
			} else {
				suffix += "&" + strings.Join(missing, "&")
			}
		}
	}
}
