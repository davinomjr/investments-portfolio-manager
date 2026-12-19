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

// maxPluggyTransactionPages caps cursor paging per account: a cursor that
// keeps producing pages past it is broken, so it fails instead of looping.
const maxPluggyTransactionPages = 200

// fetchPluggyTransactionPages returns the raw results of every page of GET
// /v2/transactions for one account, in order, and writes nothing. On error it
// still returns the pages read so far, so the caller can keep them.
func (s *Service) fetchPluggyTransactionPages(ctx context.Context, client *http.Client, apiKey, accountID, dateFrom string) ([]json.RawMessage, error) {
	results := make([]json.RawMessage, 0)

	q := url.Values{}
	q.Set("accountId", accountID)
	if dateFrom != "" {
		q.Set("dateFrom", dateFrom)
	}
	suffix := "?" + q.Encode()
	// Seeded with the first request: a next that resolves back to it is a repeat.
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
			// Never format the *url.Error: it carries the full URL.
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
			// A read cut short by a cancelled context is the ctx error, not a malformed page.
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
			// Same for truncated JSON: a done context is the cause, not "invalid response".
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
			// Fixed text only: a malformed next may be an absolute URL, so never echo it into an error.
			return results, fmt.Errorf("GET /v2/transactions: invalid next")
		}
		for _, r := range next {
			if r < 0x20 || r == 0x7f {
				return results, fmt.Errorf("GET /v2/transactions: invalid next")
			}
		}

		// Parse the query only, never as a URL: the request is rebuilt from these
		// validated values, so a hostile next cannot change the host.
		values, err := url.ParseQuery(strings.TrimPrefix(next, "?"))
		if err != nil {
			return results, fmt.Errorf("GET /v2/transactions: invalid next")
		}
		// A next that already carries accountId or dateFrom must carry exactly the
		// requested value, once. A dateFrom on a full-history fetch is always invalid.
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
		// Pluggy is not verified to echo these back, so re-add them when missing.
		if !values.Has("accountId") {
			values.Set("accountId", accountID)
		}
		if dateFrom != "" && !values.Has("dateFrom") {
			values.Set("dateFrom", dateFrom)
		}
		// Normalised, so a reordered or re-added next still matches a seen suffix.
		normalised := "?" + values.Encode()
		if _, seen := seenSuffixes[normalised]; seen {
			return results, fmt.Errorf("GET /v2/transactions: repeated next")
		}
		seenSuffixes[normalised] = struct{}{}
		suffix = normalised
	}
}
