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

// maxPluggyBillsPages stops a server that keeps reporting more pages from
// being followed forever. Bills per account are few, so 100 is far above any
// real response.
const maxPluggyBillsPages = 100

// errPluggyBillsUpsert is the database write failure. The driver error is
// never wrapped: it can carry SQL and bound values, which must not reach job
// details. An API failure is a different error, so errors.Is tells them apart.
var errPluggyBillsUpsert = errors.New("bills upsert failed")

// pluggyBillsResult reports the outcome of one account's bills sync.
// Stored counts the mapped bills handed to the upsert; SkippedNoID counts
// the bills dropped for having no id (see upsertPluggyBills).
type pluggyBillsResult struct {
	Stored      int
	SkippedNoID int
}

// pluggyBillPayload is the subset of a GET /bills item that gets stored. ID
// uses pluggyFlexString so it normalises like transactions.bill_id (see
// pluggy_transactions_mapping.go), or credit_card_bills.id will not join it.
// Numeric fields are pointers so an absent value binds NULL, never 0.
type pluggyBillPayload struct {
	ID                      pluggyFlexString `json:"id"`
	DueDate                 string           `json:"dueDate"`
	BillClosingDate         string           `json:"billClosingDate"`
	TotalAmount             *float64         `json:"totalAmount"`
	TotalAmountCurrencyCode string           `json:"totalAmountCurrencyCode"`
	MinimumPaymentAmount    *float64         `json:"minimumPaymentAmount"`
	UpdatedAt               string           `json:"updatedAt"`
}

// pluggyBillRow is one mapped bill, ready to bind to credit_card_bills.
// DueDate and ClosingDate are BRT days (YYYY-MM-DD), or "" when Pluggy sent
// none. TotalAmount and MinimumPayment bind NULL when absent.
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

// pluggyBillDateBRT converts a Pluggy bill date to its BRT day (see
// pluggyTxDateBRT: 02:59Z is the previous day). The false result is for a
// non-empty value that is neither a timestamp nor YYYY-MM-DD; the caller
// reports it with fixed text and never echoes the value.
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

// syncPluggyBillsForAccount syncs one account's bills from GET /bills. The
// caller must pass only CREDIT accounts: the type is not checked here.
//
// Every page is fetched before anything is written, so a failure on any page
// writes nothing for this account. Bills are never deleted. On error the
// result is zero, so skips are not counted, and the error carries no body,
// URL, host or id.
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

// upsertPluggyBills maps every bill before writing any, so a bad date writes
// nothing for the account. Bills without an id are skipped and counted before
// any other field is read, since an empty id would collide on one row.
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
