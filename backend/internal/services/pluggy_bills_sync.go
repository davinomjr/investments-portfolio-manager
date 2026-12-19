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
	"time"
)

// maxPluggyBillsPages bounds GET /bills paging for one account: a server
// that keeps reporting more pages than this is treated as broken instead of
// being followed forever. Bills per account are few, so 100 pages is far
// above any real response.
const maxPluggyBillsPages = 100

// errPluggyBillsUpsert marks a failure to write one account's bills to the
// database. It is distinct from a /bills API failure: the API errors carry
// the endpoint plus status code or a fixed cause text, while this sentinel
// means every page was fetched but the upsert failed, so a caller can tell
// the two apart with errors.Is. The underlying driver error is never
// wrapped or returned: it could carry SQL/driver detail (and, in
// principle, bound values) that must not reach job details.
var errPluggyBillsUpsert = errors.New("bills upsert failed")

// pluggyBillsResult reports the outcome of one account's bills sync.
// Stored counts the mapped bills handed to the upsert; SkippedNoID counts
// the bills dropped for having no id (see upsertPluggyBills).
type pluggyBillsResult struct {
	Stored      int
	SkippedNoID int
}

// pluggyBillPayload is the subset of Pluggy's GET /bills item the bills
// sync stores. ID is a pluggyFlexString so a numeric bill id is normalised
// exactly like a transaction's bill_id (see pluggy_transactions_mapping.go):
// surrounding spaces are trimmed and an integral numeric literal becomes
// its decimal form, so credit_card_bills.id joins transactions.bill_id.
// Plain strings: a JSON null decodes to "". Numeric fields are pointers so
// an absent value binds NULL, never 0.
type pluggyBillPayload struct {
	ID                      pluggyFlexString `json:"id"`
	DueDate                 string           `json:"dueDate"`
	BillClosingDate         string           `json:"billClosingDate"`
	TotalAmount             *float64         `json:"totalAmount"`
	TotalAmountCurrencyCode string           `json:"totalAmountCurrencyCode"`
	MinimumPaymentAmount    *float64         `json:"minimumPaymentAmount"`
	UpdatedAt               string           `json:"updatedAt"`
}

// pluggyBillRow is one mapped Pluggy bill, ready to bind to the
// credit_card_bills table. DueDate and ClosingDate are BRT calendar days
// (YYYY-MM-DD) or "" when Pluggy sent none; TotalAmount and
// MinimumPayment bind NULL when absent.
type pluggyBillRow struct {
	ID             string
	AccountID      string
	DueDate        string
	ClosingDate    string
	TotalAmount    *float64
	MinimumPayment *float64
	Currency       string
	UpdatedAt      string
	SyncedAt       string
}

// pluggyBillDateBRT converts one Pluggy bill date to the stored
// YYYY-MM-DD form. An ISO timestamp is converted to its BRT calendar day
// (see pluggyTxDateBRT: 02:59Z is still the previous BRT day, 03:00Z is
// the same day); a bare YYYY-MM-DD is kept as is. An empty value stores
// "" (text columns are never NULL). The second result is false when a
// non-empty value is neither form; the caller reports that with the fixed
// "invalid response" text and never the value.
func pluggyBillDateBRT(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", true
	}
	if _, err := time.Parse("2006-01-02", trimmed); err == nil {
		return trimmed, true
	}
	return pluggyTxDateBRT(trimmed)
}

// syncPluggyBillsForAccount fetches every page of GET /bills for one
// CREDIT account and upserts all of its bills into credit_card_bills in a
// single transaction. Nothing is wired to a caller yet (the accounts job
// in a later PR owns that); runAt is the run stamp (UTC RFC3339, whole
// seconds) written to synced_at and accountID is stored as account_id.
//
// The caller must pass only CREDIT accounts: this function does not
// check the account's type and syncs bills for whatever accountID it is
// given. On any error the returned result is the zero value — bills
// skipped for having no id before the failure are not reported — so the
// job detail must not count skips for a failed account.
//
// Paging follows the response: page 1, 2, ... until page >= totalPages,
// with a guard of maxPluggyBillsPages pages. Every page is fetched before
// anything is written, so a failure on any page (HTTP, decode or the
// page guard) writes nothing for this account. Bills are never deleted:
// a bill missing from a response keeps its stored row.
//
// Failure isolation is per account: any failure returns an error and the
// caller marks only this account's bills failed and continues with the
// other accounts (see plan-1a step 6). A stored row from an earlier good
// run for this account is left untouched by a failed run. An /bills
// failure carries the endpoint plus the HTTP status code or a fixed cause
// text only (never a response body, never a URL/host, never an account
// id, a document or bill content); an upsert failure instead returns
// errPluggyBillsUpsert (see its comment), so the caller can tell a DB
// failure from an API failure with errors.Is.
func (s *Service) syncPluggyBillsForAccount(ctx context.Context, client *http.Client, apiKey, accountID, runAt string) (pluggyBillsResult, error) {
	bills := make([]pluggyBillPayload, 0)
	for page := 1; ; page++ {
		if page > maxPluggyBillsPages {
			return pluggyBillsResult{}, fmt.Errorf("GET /bills: too many pages")
		}
		q := url.Values{}
		q.Set("accountId", accountID)
		q.Set("page", strconv.Itoa(page))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.pluggyBaseURL()+"/bills?"+q.Encode(), nil)
		if err != nil {
			// Never return the raw error: it contains the base URL (host).
			return pluggyBillsResult{}, fmt.Errorf("GET /bills: build request failed")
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
			return pluggyBillsResult{}, fmt.Errorf("GET /bills: %s", cause)
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			// Endpoint + status code only: a body can carry personal data.
			return pluggyBillsResult{}, fmt.Errorf("GET /bills: status %d", resp.StatusCode)
		}
		var out struct {
			Page       int                 `json:"page"`
			Total      int                 `json:"total"`
			TotalPages int                 `json:"totalPages"`
			Results    []pluggyBillPayload `json:"results"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return pluggyBillsResult{}, fmt.Errorf("GET /bills: invalid response")
		}
		bills = append(bills, out.Results...)
		if page >= out.TotalPages {
			break
		}
	}

	return s.upsertPluggyBills(ctx, accountID, bills, runAt)
}

// upsertPluggyBills writes all of one account's bills in a single
// transaction. Every bill is mapped before anything is written, so a
// mapping failure (an unparsable date) writes nothing for the account
// and returns the fixed "GET /bills: invalid response" text; a database
// failure returns errPluggyBillsUpsert.
//
// Bills without an id are skipped and counted (owner decision D6): they
// are never stored under the empty id, where they would all collide. The
// id check runs before any other field is mapped, so a skipped bill's
// other fields are never validated. Stored ids come from pluggyFlexString
// (already trimmed and numeric-normalised at decode time), which is the
// same normalisation transactions apply to bill_id.
//
// Text columns bind plain strings ("" for a JSON null or an absent
// value), never NULL; total_amount and minimum_payment bind NULL when
// Pluggy sent none; currency defaults to BRL when Pluggy sent none;
// updated_at binds NULL when Pluggy sent nothing. The upsert is
// INSERT ... ON CONFLICT(id) DO UPDATE over every mapped column, so
// re-running it leaves the row count unchanged. Nothing is ever deleted
// here.
func (s *Service) upsertPluggyBills(ctx context.Context, accountID string, bills []pluggyBillPayload, runAt string) (pluggyBillsResult, error) {
	rows := make([]pluggyBillRow, 0, len(bills))
	result := pluggyBillsResult{}
	for _, bill := range bills {
		id := string(bill.ID)
		if id == "" {
			result.SkippedNoID++
			continue
		}
		dueDate, ok := pluggyBillDateBRT(bill.DueDate)
		if !ok {
			return pluggyBillsResult{}, fmt.Errorf("GET /bills: invalid response")
		}
		closingDate, ok := pluggyBillDateBRT(bill.BillClosingDate)
		if !ok {
			return pluggyBillsResult{}, fmt.Errorf("GET /bills: invalid response")
		}
		rows = append(rows, pluggyBillRow{
			ID:             id,
			AccountID:      accountID,
			DueDate:        dueDate,
			ClosingDate:    closingDate,
			TotalAmount:    bill.TotalAmount,
			MinimumPayment: bill.MinimumPaymentAmount,
			Currency:       defaultString(bill.TotalAmountCurrencyCode, "BRL"),
			UpdatedAt:      bill.UpdatedAt,
			SyncedAt:       runAt,
		})
	}
	result.Stored = len(rows)

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return pluggyBillsResult{}, errPluggyBillsUpsert
	}
	defer tx.Rollback()
	for _, row := range rows {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO credit_card_bills(
				id, account_id, due_date, closing_date, total_amount,
				minimum_payment, currency, updated_at, synced_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				account_id = excluded.account_id,
				due_date = excluded.due_date,
				closing_date = excluded.closing_date,
				total_amount = excluded.total_amount,
				minimum_payment = excluded.minimum_payment,
				currency = excluded.currency,
				updated_at = excluded.updated_at,
				synced_at = excluded.synced_at`,
			row.ID,
			row.AccountID,
			row.DueDate,
			row.ClosingDate,
			nullableFloat(row.TotalAmount),
			nullableFloat(row.MinimumPayment),
			row.Currency,
			nullIfEmpty(row.UpdatedAt),
			row.SyncedAt,
		); err != nil {
			// The sentinel only: never wrap the underlying driver error
			// or any bound value.
			return pluggyBillsResult{}, errPluggyBillsUpsert
		}
	}
	if err := tx.Commit(); err != nil {
		return pluggyBillsResult{}, errPluggyBillsUpsert
	}
	return result, nil
}
