package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// maxPluggyAccountsPages bounds GET /accounts paging for one item: a server
// that keeps reporting more pages than this is treated as broken instead of
// being followed forever. Accounts per item are few, so 100 pages is far
// above any real response.
const maxPluggyAccountsPages = 100

// errPluggyAccountsUpsert marks a failure to write an item's accounts to
// the database. It is distinct from an /accounts API failure: the API
// errors carry the endpoint plus status code or a fixed cause text, while
// this sentinel means every page was fetched but the upsert failed, so a
// caller can tell the two apart with errors.Is. The underlying driver
// error is never wrapped or returned: it could carry SQL/driver detail
// (and, in principle, bound values) that must not reach job details.
var errPluggyAccountsUpsert = errors.New("accounts upsert failed")

// pluggyAccountPayload is the subset of Pluggy's GET /accounts item the
// accounts sync stores. Plain strings: a JSON null decodes to "". Numeric
// fields are pointers so an absent value binds NULL, never 0.
//
// The payload deliberately has no Number or Owner field: Pluggy's account
// number and owner are personal data that must never be decoded into a
// stored, logged or returned value, so they are not represented at all. TaxNumber
// is decoded only so a bank account's own document can be collected in
// memory (see syncPluggyAccountsForItem); it is never stored.
type pluggyAccountPayload struct {
	ID            string                   `json:"id"`
	Type          string                   `json:"type"`
	Subtype       string                   `json:"subtype"`
	Name          string                   `json:"name"`
	MarketingName string                   `json:"marketingName"`
	CurrencyCode  string                   `json:"currencyCode"`
	Balance       *float64                 `json:"balance"`
	TaxNumber     string                   `json:"taxNumber"`
	CreditData    *pluggyAccountCreditData `json:"creditData"`
	UpdatedAt     string                   `json:"updatedAt"`
}

// pluggyAccountCreditData is the subset of a credit account's creditData the
// accounts sync stores. It is null for bank accounts; dates are stored as
// the strings Pluggy sends them.
type pluggyAccountCreditData struct {
	CreditLimit          *float64 `json:"creditLimit"`
	AvailableCreditLimit *float64 `json:"availableCreditLimit"`
	BalanceDueDate       string   `json:"balanceDueDate"`
	BalanceCloseDate     string   `json:"balanceCloseDate"`
	MinimumPayment       *float64 `json:"minimumPayment"`
}

// digitsOnlyCPF reduces a document value to its digits and reports whether
// what remains is exactly an 11-digit CPF. The value is trimmed first and
// then accepted only if it consists solely of digits plus '.', '-', '/'
// and spaces: anything else ('*', 'x', '•', '#', '?', '_', letters, ...)
// rejects it outright, even when 11 digits survive stripping, so a masked
// value can never be mistaken for a real document. Formatted CPFs
// ("111.111.111-11") are accepted; CNPJs (14 digits) and every other digit
// count are discarded. The result is the only form in which a document may
// exist outside the HTTP response: digits only, in memory, never stored or
// logged.
func digitsOnlyCPF(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	var b strings.Builder
	b.Grow(len(trimmed))
	for _, r := range trimmed {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '.' || r == '-' || r == '/' || r == ' ':
			// Accepted separator: contributes no digit.
		default:
			return "", false
		}
	}
	digits := b.String()
	if len(digits) != 11 {
		return "", false
	}
	return digits, true
}

// pluggyAccountRef identifies one account upserted by an item's accounts
// sync. ID keys the transactions and bills syncs; Type and Subtype name the
// account in the job detail (never its name or marketing name).
type pluggyAccountRef struct {
	ID      string
	Type    string
	Subtype string
}

// pluggyItemAccountsResult is what one healthy item's accounts sync did.
// OwnDocs is the item's own document set (see syncPluggyAccountsForItemDetailed);
// Accounts lists the accounts written this run, in Pluggy's order, and
// SkippedNoID counts the accounts without an id that were not written.
type pluggyItemAccountsResult struct {
	OwnDocs     map[string]struct{}
	Accounts    []pluggyAccountRef
	SkippedNoID int
}

// syncPluggyAccountsForItem keeps the PR 6 contract: it returns only the
// item's own document set. See syncPluggyAccountsForItemDetailed for the
// full result the accounts job needs.
func (s *Service) syncPluggyAccountsForItem(ctx context.Context, client *http.Client, apiKey, itemID, runAt string) (map[string]struct{}, error) {
	res, err := s.syncPluggyAccountsForItemDetailed(ctx, client, apiKey, itemID, runAt)
	if err != nil {
		return nil, err
	}
	return res.OwnDocs, nil
}

// syncPluggyAccountsForItemDetailed fetches every page of GET /accounts for one
// (already checked healthy) item, upserts all of its accounts in a single
// transaction, and returns the item's own document numbers (OwnDocs), the
// accounts written (Accounts) and the id-less count (SkippedNoID). The
// document numbers are the digits-only
// CPFs collected from its bank accounts' taxNumber. Credit accounts are
// ignored for documents. The returned set is the only place a document
// exists — taxNumber is never stored, logged or included in an error.
//
// runAt is the run stamp (UTC RFC3339, whole seconds) written to synced_at;
// the caller owns the clock.
//
// Paging follows the response: page 1, 2, ... until page >= totalPages,
// with a guard of maxPluggyAccountsPages pages. Any failure returns the zero
// result: the caller marks this item failed and continues with the others,
// and nothing is written unless every page was fetched successfully. An
// /accounts failure carries the endpoint plus the HTTP status code or a
// fixed cause text only (never a response body, never a URL/host, never a
// document); an upsert failure instead returns errPluggyAccountsUpsert
// (see its comment), so the caller can tell a DB failure from an API
// failure with errors.Is.
func (s *Service) syncPluggyAccountsForItemDetailed(ctx context.Context, client *http.Client, apiKey, itemID, runAt string) (pluggyItemAccountsResult, error) {
	accounts := make([]pluggyAccountPayload, 0)
	for page := 1; ; page++ {
		if page > maxPluggyAccountsPages {
			return pluggyItemAccountsResult{}, fmt.Errorf("GET /accounts: too many pages")
		}
		q := url.Values{}
		q.Set("itemId", itemID)
		q.Set("page", strconv.Itoa(page))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.pluggyBaseURL()+"/accounts?"+q.Encode(), nil)
		if err != nil {
			// Never return the raw error: it contains the base URL (host).
			return pluggyItemAccountsResult{}, fmt.Errorf("GET /accounts: build request failed")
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
			return pluggyItemAccountsResult{}, fmt.Errorf("GET /accounts: %s", cause)
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			// Endpoint + status code only: a body can carry personal data.
			return pluggyItemAccountsResult{}, fmt.Errorf("GET /accounts: status %d", resp.StatusCode)
		}
		var out struct {
			Page       int                    `json:"page"`
			Total      int                    `json:"total"`
			TotalPages int                    `json:"totalPages"`
			Results    []pluggyAccountPayload `json:"results"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return pluggyItemAccountsResult{}, fmt.Errorf("GET /accounts: invalid response")
		}
		accounts = append(accounts, out.Results...)
		if page >= out.TotalPages {
			break
		}
	}

	ownDocuments := make(map[string]struct{})
	for _, account := range accounts {
		if !strings.EqualFold(account.Type, "BANK") {
			continue
		}
		if digits, ok := digitsOnlyCPF(account.TaxNumber); ok {
			ownDocuments[digits] = struct{}{}
		}
	}
	// The documents are collected; clear the raw tax numbers now so no
	// later debug print of these structs can show a CPF.
	for i := range accounts {
		accounts[i].TaxNumber = ""
	}

	if err := s.upsertPluggyAccounts(ctx, itemID, accounts, runAt); err != nil {
		return pluggyItemAccountsResult{}, err
	}

	// The written accounts are the ones upsertPluggyAccounts keys: the same
	// blank-id rule decides what is skipped, so the counts match the rows.
	// An account id repeated across pages (or within one) is listed once,
	// at its first occurrence, so phase 2 syncs and counts it once. The
	// upsert above already keeps one row per id.
	result := pluggyItemAccountsResult{OwnDocs: ownDocuments, Accounts: make([]pluggyAccountRef, 0, len(accounts))}
	seenAccounts := make(map[string]struct{}, len(accounts))
	for _, account := range accounts {
		if strings.TrimSpace(account.ID) == "" {
			result.SkippedNoID++
			continue
		}
		if _, dup := seenAccounts[account.ID]; dup {
			continue
		}
		seenAccounts[account.ID] = struct{}{}
		result.Accounts = append(result.Accounts, pluggyAccountRef{ID: account.ID, Type: account.Type, Subtype: account.Subtype})
	}
	return result, nil
}

// upsertPluggyAccounts writes all of one item's accounts in a single
// transaction. The conflict clause updates every stored column except
// history_complete_at, which a later PR sets once a full-history fetch
// finishes: an accounts sync must never clear or overwrite it (it is not in
// the INSERT column list either, so new rows start with it NULL). Text
// columns are bound as plain strings ("" for a JSON null, including the
// nullable date/updated_at columns, matching pluggy_items), currency
// defaults to BRL when Pluggy sends none, and numeric columns bind NULL
// when absent (a bank account's credit fields, a missing balance). Accounts
// without an id are skipped: they cannot be keyed and would all collide on
// the empty id. This mirrors the id-less lots skip from PR 4
// (upsertPluggyLots) and is an open owner decision in plan-1a — revisit if
// the owner decides id-less rows should be handled differently.
func (s *Service) upsertPluggyAccounts(ctx context.Context, itemID string, accounts []pluggyAccountPayload, runAt string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return errPluggyAccountsUpsert
	}
	defer tx.Rollback()
	for _, account := range accounts {
		if strings.TrimSpace(account.ID) == "" {
			continue
		}
		var creditLimit, availableCreditLimit, minimumPayment *float64
		balanceDueDate, balanceCloseDate := "", ""
		if account.CreditData != nil {
			creditLimit = account.CreditData.CreditLimit
			availableCreditLimit = account.CreditData.AvailableCreditLimit
			balanceDueDate = account.CreditData.BalanceDueDate
			balanceCloseDate = account.CreditData.BalanceCloseDate
			minimumPayment = account.CreditData.MinimumPayment
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO accounts(
				id, item_id, type, subtype, name, marketing_name, currency,
				balance, credit_limit, available_credit_limit,
				balance_due_date, balance_close_date, minimum_payment,
				updated_at, synced_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				item_id = excluded.item_id,
				type = excluded.type,
				subtype = excluded.subtype,
				name = excluded.name,
				marketing_name = excluded.marketing_name,
				currency = excluded.currency,
				balance = excluded.balance,
				credit_limit = excluded.credit_limit,
				available_credit_limit = excluded.available_credit_limit,
				balance_due_date = excluded.balance_due_date,
				balance_close_date = excluded.balance_close_date,
				minimum_payment = excluded.minimum_payment,
				updated_at = excluded.updated_at,
				synced_at = excluded.synced_at`,
			account.ID,
			itemID,
			account.Type,
			account.Subtype,
			account.Name,
			account.MarketingName,
			defaultString(account.CurrencyCode, "BRL"),
			nullableFloat(account.Balance),
			nullableFloat(creditLimit),
			nullableFloat(availableCreditLimit),
			balanceDueDate,
			balanceCloseDate,
			nullableFloat(minimumPayment),
			account.UpdatedAt,
			runAt,
		); err != nil {
			// The sentinel only: never wrap the underlying driver error
			// or any bound value.
			return errPluggyAccountsUpsert
		}
	}
	if err := tx.Commit(); err != nil {
		return errPluggyAccountsUpsert
	}
	return nil
}

// pluggyIdentityOwnDocuments is the /identity fallback for collecting an
// item's own document when no healthy item's bank accounts yielded one:
// GET /identity?itemId=... and, on success, the digits-only CPF from the
// response's document field (an empty set when the document is absent, a
// CNPJ, masked, or otherwise not an 11-digit CPF).
//
// A failure of /identity alone is NOT a job failure, so this function
// reports it in a way the caller can ignore: on any failure (request build,
// transport, non-200 status, decode) it returns a nil set and an error
// carrying the endpoint plus the HTTP status code or a fixed cause text
// only — never a response body, never a URL/host, never a document. The
// caller must not fail the job for this error; it proceeds with whatever
// own-document set it already has (and reports own documents unavailable
// if that set is still empty). The error exists only so the caller may log
// the safe diagnostic if it wants to. The document is never stored.
func (s *Service) pluggyIdentityOwnDocuments(ctx context.Context, client *http.Client, apiKey, itemID string) (map[string]struct{}, error) {
	q := url.Values{}
	q.Set("itemId", itemID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.pluggyBaseURL()+"/identity?"+q.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("GET /identity: build request failed")
	}
	req.Header.Set("X-API-KEY", apiKey)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		cause := "request failed"
		if ctxErr := ctx.Err(); ctxErr != nil {
			cause = ctxErr.Error()
		}
		return nil, fmt.Errorf("GET /identity: %s", cause)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET /identity: status %d", resp.StatusCode)
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var out struct {
		Document string `json:"document"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("GET /identity: invalid response")
	}
	documents := make(map[string]struct{})
	if digits, ok := digitsOnlyCPF(out.Document); ok {
		documents[digits] = struct{}{}
	}
	return documents, nil
}
