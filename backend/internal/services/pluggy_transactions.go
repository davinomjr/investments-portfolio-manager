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
// starting with "?" (null or empty ends the cursor). A `next` that does
// not start with "?", or that contains '#' or a control character, is an
// invalid next. The query part is parsed — never as a URL — so a hostile
// or broken `next` cannot change the host: the validated values are
// rebuilt with values.Encode() and appended to the base URL +
// "/v2/transactions" only, so the request sent is exactly the query that
// was validated. If a `next` query lacks accountId, or lacks dateFrom
// when a dateFrom was given, the missing parameter is re-added: Pluggy is
// not verified to keep them.
//
// As a guard against a broken `next` (beyond the plan text): a `next`
// carrying accountId must carry exactly one accountId value, equal to the
// requested accountID, and a `next` carrying dateFrom must carry exactly
// one dateFrom value, equal to the given dateFrom — any other accountId
// or dateFrom, a duplicate, or an empty value is an invalid next. On a
// full history (no dateFrom given) a `next` carrying dateFrom at all is
// likewise an invalid next.
//
// Guards: the same normalised query suffix seen twice — the map is seeded
// with the first page's query, so a `next` equal to the first request, or
// equal to an earlier one after re-adding and encoding, counts — and
// more than maxPluggyTransactionPages pages, are errors.
//
// Every error carries the endpoint plus a fixed cause text only (the HTTP
// status code, "request failed", "invalid response", "build request
// failed", "invalid next", "repeated next", "too many pages", or the
// context error text) — never a response body, a URL or host, an account
// id, a document, or a `next` value.
func (s *Service) fetchPluggyTransactionPages(ctx context.Context, client *http.Client, apiKey, accountID, dateFrom string) ([]json.RawMessage, error) {
	results := make([]json.RawMessage, 0)

	q := url.Values{}
	q.Set("accountId", accountID)
	if dateFrom != "" {
		q.Set("dateFrom", dateFrom)
	}
	suffix := "?" + q.Encode()
	// Repeat detection compares normalised suffixes and starts seeded
	// with the first page's query, so a `next` that resolves back to the
	// first request is a repeat, not a fresh page.
	seenSuffixes := map[string]struct{}{suffix: {}}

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
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			// Endpoint + status code only: a body can carry personal data.
			return results, fmt.Errorf("GET /v2/transactions: status %d", resp.StatusCode)
		}
		if readErr != nil {
			// A read cut short by a cancelled context is the ctx error,
			// not a malformed page (pages already read are still returned).
			if ctxErr := ctx.Err(); ctxErr != nil {
				return results, fmt.Errorf("GET /v2/transactions: %s", ctxErr.Error())
			}
			return results, fmt.Errorf("GET /v2/transactions: invalid response")
		}
		var out struct {
			Results []json.RawMessage `json:"results"`
			Next    *string           `json:"next"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			// Likewise for truncated JSON: when the context is done it,
			// not "invalid response", is the cause.
			if ctxErr := ctx.Err(); ctxErr != nil {
				return results, fmt.Errorf("GET /v2/transactions: %s", ctxErr.Error())
			}
			return results, fmt.Errorf("GET /v2/transactions: invalid response")
		}
		results = append(results, out.Results...)

		if out.Next == nil || *out.Next == "" {
			return results, nil
		}
		next := *out.Next
		if !strings.HasPrefix(next, "?") || strings.Contains(next, "#") {
			// Fixed text only: a malformed `next` can be an absolute URL
			// (or carry a fragment a URL parser would silently drop) and
			// must never be echoed into an error.
			return results, fmt.Errorf("GET /v2/transactions: invalid next")
		}
		for _, r := range next {
			if r < 0x20 || r == 0x7f {
				return results, fmt.Errorf("GET /v2/transactions: invalid next")
			}
		}

		// Parse the query part only (never a URL). The request suffix is
		// rebuilt from these validated values below, so what is sent is
		// exactly what was checked here.
		values, err := url.ParseQuery(strings.TrimPrefix(next, "?"))
		if err != nil {
			return results, fmt.Errorf("GET /v2/transactions: invalid next")
		}
		// Guard against a broken `next` (beyond the plan text): params it
		// already carries must be the ones asked for, exactly once. A
		// dateFrom on a full-history fetch is broken by definition.
		if accountVals, present := values["accountId"]; present &&
			(len(accountVals) != 1 || accountVals[0] != accountID) {
			return results, fmt.Errorf("GET /v2/transactions: invalid next")
		}
		if dateFrom != "" {
			if dateVals, present := values["dateFrom"]; present &&
				(len(dateVals) != 1 || dateVals[0] != dateFrom) {
				return results, fmt.Errorf("GET /v2/transactions: invalid next")
			}
		} else if values.Has("dateFrom") {
			return results, fmt.Errorf("GET /v2/transactions: invalid next")
		}
		if !values.Has("accountId") {
			values.Set("accountId", accountID)
		}
		if dateFrom != "" && !values.Has("dateFrom") {
			values.Set("dateFrom", dateFrom)
		}
		normalised := "?" + values.Encode()
		if _, seen := seenSuffixes[normalised]; seen {
			return results, fmt.Errorf("GET /v2/transactions: repeated next")
		}
		seenSuffixes[normalised] = struct{}{}
		suffix = normalised
	}
}
