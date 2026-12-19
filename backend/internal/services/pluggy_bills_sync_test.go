package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
)

// pluggyBillsSyncFake serves GET /bills for the bills-sync tests. It
// enforces the exact path and the X-API-KEY header (any other path 404s,
// any other key 403s) and records every request's accountId and page
// query values, so tests assert each parameter arrives exactly once.
type pluggyBillsSyncFake struct {
	mu sync.Mutex

	// pages maps a 1-based page number to its response body.
	pages map[int]string
	// pageFunc, when set, produces (status, body) for any page and
	// account; it takes precedence over pages.
	pageFunc func(page int, accountID string) (int, string)

	requests []pluggyBillsRequest
}

type pluggyBillsRequest struct {
	path       string
	accountIDs []string
	pages      []string
	apiKey     string
}

func (f *pluggyBillsSyncFake) serve(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f.mu.Lock()
	f.requests = append(f.requests, pluggyBillsRequest{
		path:       r.URL.Path,
		accountIDs: append([]string(nil), q["accountId"]...),
		pages:      append([]string(nil), q["page"]...),
		apiKey:     r.Header.Get("X-API-KEY"),
	})
	pageFunc, pages := f.pageFunc, f.pages
	f.mu.Unlock()

	if r.Header.Get("X-API-KEY") != "k" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if r.URL.Path != "/bills" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	page, err := strconv.Atoi(q.Get("page"))
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if pageFunc != nil {
		status, body := pageFunc(page, q.Get("accountId"))
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
		return
	}
	body, ok := pages[page]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
}

func (f *pluggyBillsSyncFake) setPages(pages map[int]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pages = pages
	f.pageFunc = nil
}

func (f *pluggyBillsSyncFake) setPageFunc(fn func(page int, accountID string) (int, string)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pageFunc = fn
}

func (f *pluggyBillsSyncFake) recordedRequests() []pluggyBillsRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]pluggyBillsRequest, len(f.requests))
	for i, req := range f.requests {
		req.accountIDs = append([]string(nil), req.accountIDs...)
		req.pages = append([]string(nil), req.pages...)
		out[i] = req
	}
	return out
}

func newPluggyBillsSyncFakeServer(t *testing.T, fake *pluggyBillsSyncFake) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(srv.Close)
	return srv
}

func newBillsSyncService(t *testing.T, srv *httptest.Server) *Service {
	t.Helper()
	return newTestServiceWithConfig(t, config.Config{
		DefaultUserID:      1,
		PluggyClientID:     "id",
		PluggyClientSecret: "secret",
		PluggyItemIDs:      []string{"item-1"},
		PluggyBaseURL:      srv.URL,
	})
}

// assertBillsRequestShapes checks what the fake recorded: every request
// hit /bills with the right API key and carried accountId and page
// exactly once each.
func assertBillsRequestShapes(t *testing.T, fake *pluggyBillsSyncFake) []pluggyBillsRequest {
	t.Helper()
	requests := fake.recordedRequests()
	for i, req := range requests {
		if req.path != "/bills" {
			t.Errorf("request %d path=%q, want /bills", i, req.path)
		}
		if req.apiKey != "k" {
			t.Errorf("request %d X-API-KEY=%q, want k", i, req.apiKey)
		}
		if len(req.accountIDs) != 1 || req.accountIDs[0] == "" {
			t.Errorf("request %d accountId values=%v, want exactly one non-empty value", i, req.accountIDs)
		}
		if len(req.pages) != 1 || req.pages[0] == "" {
			t.Errorf("request %d page values=%v, want exactly one non-empty value", i, req.pages)
		}
	}
	return requests
}

func assertBillsPages(t *testing.T, fake *pluggyBillsSyncFake, want ...string) {
	t.Helper()
	requests := assertBillsRequestShapes(t, fake)
	if len(requests) != len(want) {
		t.Fatalf("bills requests=%d, want %d", len(requests), len(want))
	}
	for i, page := range want {
		if requests[i].pages[0] != page {
			t.Errorf("request %d page=%q, want %q", i, requests[i].pages[0], page)
		}
	}
}

type storedSyncedBill struct {
	AccountID      string
	DueDate        string
	ClosingDate    string
	TotalAmount    sql.NullFloat64
	MinimumPayment sql.NullFloat64
	Currency       string
	UpdatedAt      sql.NullString
	SyncedAt       string
}

func loadSyncedBill(t *testing.T, svc *Service, id string) storedSyncedBill {
	t.Helper()
	var row storedSyncedBill
	err := svc.DB.QueryRowContext(context.Background(), `
		SELECT account_id, due_date, closing_date, total_amount,
			minimum_payment, currency, updated_at, synced_at
		FROM credit_card_bills WHERE id=?`, id).
		Scan(&row.AccountID, &row.DueDate, &row.ClosingDate, &row.TotalAmount,
			&row.MinimumPayment, &row.Currency, &row.UpdatedAt, &row.SyncedAt)
	if err != nil {
		t.Fatalf("load bill %s: %v", id, err)
	}
	return row
}

func syncedBillsCount(t *testing.T, svc *Service) int {
	t.Helper()
	var n int
	if err := svc.DB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM credit_card_bills`).Scan(&n); err != nil {
		t.Fatalf("count bills: %v", err)
	}
	return n
}

func syncedBillsCountForAccount(t *testing.T, svc *Service, accountID string) int {
	t.Helper()
	var n int
	if err := svc.DB.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM credit_card_bills WHERE account_id=?`, accountID).Scan(&n); err != nil {
		t.Fatalf("count bills for account: %v", err)
	}
	return n
}

func TestBillsSyncUpsertsAndPages(t *testing.T) {
	fake := &pluggyBillsSyncFake{
		pages: map[int]string{
			1: `{"page":1,"total":3,"totalPages":2,"results":[` +
				`{"id":"bill-1","dueDate":"2026-12-10T02:59:00.000Z","billClosingDate":"2026-12-01T03:00:00.000Z","totalAmount":1234.5,"totalAmountCurrencyCode":"USD","minimumPaymentAmount":100.25,"updatedAt":"2026-12-05T10:00:00Z"},` +
				`{"id":"bill-2","dueDate":"2026-12-20T03:00:00.000Z","billClosingDate":"2026-12-05","totalAmount":null,"totalAmountCurrencyCode":"","minimumPaymentAmount":null,"updatedAt":null}` +
				`]}`,
			2: `{"page":2,"total":3,"totalPages":2,"results":[` +
				`{"id":"bill-3","dueDate":"2027-01-09","billClosingDate":null,"totalAmount":0,"totalAmountCurrencyCode":null,"minimumPaymentAmount":50}` +
				`]}`,
		},
	}
	srv := newPluggyBillsSyncFakeServer(t, fake)
	svc := newBillsSyncService(t, srv)
	ctx := context.Background()
	const runAt = "2026-12-18T12:00:00Z"

	result, err := svc.syncPluggyBillsForAccount(ctx, srv.Client(), "k", "acc-credit-1", runAt)
	if err != nil {
		t.Fatalf("syncPluggyBillsForAccount: %v", err)
	}
	if result != (pluggyBillsResult{Stored: 3, SkippedNoID: 0}) {
		t.Errorf("result=%+v, want {Stored:3 SkippedNoID:0}", result)
	}
	assertBillsPages(t, fake, "1", "2")
	for _, req := range fake.recordedRequests() {
		if req.accountIDs[0] != "acc-credit-1" {
			t.Errorf("requested accountId=%q, want acc-credit-1", req.accountIDs[0])
		}
	}
	if got := syncedBillsCount(t, svc); got != 3 {
		t.Fatalf("bills rows=%d, want 3", got)
	}

	bill1 := loadSyncedBill(t, svc, "bill-1")
	if bill1.AccountID != "acc-credit-1" {
		t.Errorf("bill-1 account_id=%q, want acc-credit-1", bill1.AccountID)
	}
	// 02:59Z is still the previous BRT day; 03:00Z is the same BRT day.
	if bill1.DueDate != "2026-12-09" {
		t.Errorf("bill-1 due_date=%q, want 2026-12-09 (02:59Z in BRT)", bill1.DueDate)
	}
	if bill1.ClosingDate != "2026-12-01" {
		t.Errorf("bill-1 closing_date=%q, want 2026-12-01 (03:00Z in BRT)", bill1.ClosingDate)
	}
	if !bill1.TotalAmount.Valid || bill1.TotalAmount.Float64 != 1234.5 {
		t.Errorf("bill-1 total_amount=%+v, want valid 1234.5", bill1.TotalAmount)
	}
	if !bill1.MinimumPayment.Valid || bill1.MinimumPayment.Float64 != 100.25 {
		t.Errorf("bill-1 minimum_payment=%+v, want valid 100.25", bill1.MinimumPayment)
	}
	if bill1.Currency != "USD" {
		t.Errorf("bill-1 currency=%q, want USD as sent", bill1.Currency)
	}
	if !bill1.UpdatedAt.Valid || bill1.UpdatedAt.String != "2026-12-05T10:00:00Z" {
		t.Errorf("bill-1 updated_at=%+v, want the sent 2026-12-05T10:00:00Z", bill1.UpdatedAt)
	}
	if bill1.SyncedAt != runAt {
		t.Errorf("bill-1 synced_at=%q, want runAt %q", bill1.SyncedAt, runAt)
	}

	bill2 := loadSyncedBill(t, svc, "bill-2")
	if bill2.DueDate != "2026-12-20" {
		t.Errorf("bill-2 due_date=%q, want 2026-12-20 (03:00Z in BRT)", bill2.DueDate)
	}
	if bill2.ClosingDate != "2026-12-05" {
		t.Errorf("bill-2 closing_date=%q, want the bare date 2026-12-05 kept as is", bill2.ClosingDate)
	}
	if bill2.TotalAmount.Valid || bill2.MinimumPayment.Valid {
		t.Errorf("bill-2 numerics must be NULL for JSON nulls, got total=%+v minimum=%+v",
			bill2.TotalAmount, bill2.MinimumPayment)
	}
	if bill2.Currency != "BRL" {
		t.Errorf("bill-2 currency=%q, want BRL default for an empty currency code", bill2.Currency)
	}
	if bill2.UpdatedAt.Valid {
		t.Errorf("bill-2 updated_at=%+v, want NULL for a JSON null", bill2.UpdatedAt)
	}

	bill3 := loadSyncedBill(t, svc, "bill-3")
	if bill3.DueDate != "2027-01-09" || bill3.ClosingDate != "" {
		t.Errorf("bill-3 dates=%q/%q, want 2027-01-09/'' (bare due date as is, null closing as '')",
			bill3.DueDate, bill3.ClosingDate)
	}
	if !bill3.TotalAmount.Valid || bill3.TotalAmount.Float64 != 0 {
		t.Errorf("bill-3 total_amount=%+v, want valid 0 as sent, not NULL", bill3.TotalAmount)
	}
	if bill3.Currency != "BRL" {
		t.Errorf("bill-3 currency=%q, want BRL default for a null currency code", bill3.Currency)
	}
	if bill3.UpdatedAt.Valid {
		t.Errorf("bill-3 updated_at=%+v, want NULL when absent", bill3.UpdatedAt)
	}

	// A second sync of the same account updates rows in place.
	const runAt2 = "2026-12-19T12:00:00Z"
	fake.setPages(map[int]string{
		1: `{"page":1,"total":3,"totalPages":2,"results":[` +
			`{"id":"bill-1","dueDate":"2026-12-11T03:00:00.000Z","billClosingDate":"2026-12-02","totalAmount":2000,"totalAmountCurrencyCode":"USD","minimumPaymentAmount":200,"updatedAt":"2026-12-06T10:00:00Z"},` +
			`{"id":"bill-2","dueDate":"2026-12-20T03:00:00.000Z","billClosingDate":"2026-12-05","totalAmount":null,"totalAmountCurrencyCode":"","minimumPaymentAmount":null,"updatedAt":null}` +
			`]}`,
		2: `{"page":2,"total":3,"totalPages":2,"results":[` +
			`{"id":"bill-3","dueDate":"2027-01-09","billClosingDate":null,"totalAmount":42,"totalAmountCurrencyCode":null,"minimumPaymentAmount":50}` +
			`]}`,
	})
	result, err = svc.syncPluggyBillsForAccount(ctx, srv.Client(), "k", "acc-credit-1", runAt2)
	if err != nil {
		t.Fatalf("second syncPluggyBillsForAccount: %v", err)
	}
	if result != (pluggyBillsResult{Stored: 3, SkippedNoID: 0}) {
		t.Errorf("second result=%+v, want {Stored:3 SkippedNoID:0}", result)
	}
	if got := syncedBillsCount(t, svc); got != 3 {
		t.Fatalf("bills rows=%d after second sync, want 3", got)
	}
	assertBillsPages(t, fake, "1", "2", "1", "2")

	updated := loadSyncedBill(t, svc, "bill-1")
	if updated.DueDate != "2026-12-11" || updated.ClosingDate != "2026-12-02" ||
		!updated.TotalAmount.Valid || updated.TotalAmount.Float64 != 2000 ||
		!updated.MinimumPayment.Valid || updated.MinimumPayment.Float64 != 200 ||
		updated.SyncedAt != runAt2 {
		t.Errorf("bill-1 after second sync=%+v, want updated dates/amounts and synced_at %q", updated, runAt2)
	}
	if got := loadSyncedBill(t, svc, "bill-3"); !got.TotalAmount.Valid || got.TotalAmount.Float64 != 42 || got.SyncedAt != runAt2 {
		t.Errorf("bill-3 after second sync=%+v, want total 42 and synced_at %q", got, runAt2)
	}
}

// The bill id is the primary key, so re-syncing the same bill id under a
// second account must move the row: the ON CONFLICT clause updates
// account_id (and every other mapped column) instead of keeping the
// first account's.
func TestBillsSyncUpdatesAccountID(t *testing.T) {
	fake := &pluggyBillsSyncFake{
		pages: map[int]string{
			1: `{"page":1,"total":1,"totalPages":1,"results":[` +
				`{"id":"bill-shared","dueDate":"2026-12-10","billClosingDate":"2026-12-01","totalAmount":100,"totalAmountCurrencyCode":"BRL","minimumPaymentAmount":10,"updatedAt":"2026-12-01T10:00:00Z"}` +
				`]}`,
		},
	}
	srv := newPluggyBillsSyncFakeServer(t, fake)
	svc := newBillsSyncService(t, srv)
	ctx := context.Background()
	const runAt1 = "2026-12-18T12:00:00Z"
	const runAt2 = "2026-12-19T12:00:00Z"

	result, err := svc.syncPluggyBillsForAccount(ctx, srv.Client(), "k", "acc-credit-1", runAt1)
	if err != nil {
		t.Fatalf("sync for acc-credit-1: %v", err)
	}
	if result != (pluggyBillsResult{Stored: 1, SkippedNoID: 0}) {
		t.Errorf("result=%+v, want {Stored:1 SkippedNoID:0}", result)
	}
	stored := loadSyncedBill(t, svc, "bill-shared")
	if stored.AccountID != "acc-credit-1" || !stored.TotalAmount.Valid || stored.TotalAmount.Float64 != 100 || stored.SyncedAt != runAt1 {
		t.Fatalf("bill-shared=%+v, want account acc-credit-1, total 100, synced_at %q", stored, runAt1)
	}

	// The same bill id arrives under a second account, with a new total.
	fake.setPages(map[int]string{
		1: `{"page":1,"total":1,"totalPages":1,"results":[` +
			`{"id":"bill-shared","dueDate":"2026-12-10","billClosingDate":"2026-12-01","totalAmount":200,"totalAmountCurrencyCode":"BRL","minimumPaymentAmount":20,"updatedAt":"2026-12-02T10:00:00Z"}` +
			`]}`,
	})
	result, err = svc.syncPluggyBillsForAccount(ctx, srv.Client(), "k", "acc-credit-2", runAt2)
	if err != nil {
		t.Fatalf("sync for acc-credit-2: %v", err)
	}
	if result != (pluggyBillsResult{Stored: 1, SkippedNoID: 0}) {
		t.Errorf("second result=%+v, want {Stored:1 SkippedNoID:0}", result)
	}
	if got := syncedBillsCount(t, svc); got != 1 {
		t.Fatalf("bills rows=%d, want 1 (the same bill id moved accounts)", got)
	}
	updated := loadSyncedBill(t, svc, "bill-shared")
	if updated.AccountID != "acc-credit-2" {
		t.Errorf("bill-shared account_id=%q, want acc-credit-2 after resync under the second account", updated.AccountID)
	}
	if !updated.TotalAmount.Valid || updated.TotalAmount.Float64 != 200 || updated.SyncedAt != runAt2 {
		t.Errorf("bill-shared after resync=%+v, want total 200 and synced_at %q", updated, runAt2)
	}
	if got := syncedBillsCountForAccount(t, svc, "acc-credit-1"); got != 0 {
		t.Errorf("acc-credit-1 bills=%d, want 0 after the move", got)
	}
	if got := syncedBillsCountForAccount(t, svc, "acc-credit-2"); got != 1 {
		t.Errorf("acc-credit-2 bills=%d, want 1 after the move", got)
	}
	requests := assertBillsRequestShapes(t, fake)
	if len(requests) != 2 || requests[0].accountIDs[0] != "acc-credit-1" || requests[1].accountIDs[0] != "acc-credit-2" {
		t.Errorf("requested accountIds=%v, want [acc-credit-1 acc-credit-2]", requests)
	}
}

func TestBillsSyncSkipsBillsWithoutID(t *testing.T) {
	fake := &pluggyBillsSyncFake{
		pages: map[int]string{
			1: `{"page":1,"total":6,"totalPages":1,"results":[` +
				`{"id":"","dueDate":"2026-12-10","billClosingDate":"2026-12-01","totalAmount":999,"totalAmountCurrencyCode":"BRL","minimumPaymentAmount":9,"updatedAt":"2026-12-01T10:00:00Z"},` +
				`{"id":null,"dueDate":"2026-12-10","billClosingDate":"2026-12-01","totalAmount":888,"totalAmountCurrencyCode":"BRL","minimumPaymentAmount":8,"updatedAt":"2026-12-01T10:00:00Z"},` +
				`{"dueDate":"not-a-date","billClosingDate":"2026-12-01","totalAmount":777,"totalAmountCurrencyCode":"BRL","minimumPaymentAmount":7,"updatedAt":"2026-12-01T10:00:00Z"},` +
				`{"id":"   ","dueDate":"2026-12-10","billClosingDate":"2026-12-01","totalAmount":666,"totalAmountCurrencyCode":"BRL","minimumPaymentAmount":6,"updatedAt":"2026-12-01T10:00:00Z"},` +
				`{"id":"bill-ok","dueDate":"2026-12-10T03:00:00.000Z","billClosingDate":"2026-12-01","totalAmount":10,"totalAmountCurrencyCode":"BRL","minimumPaymentAmount":1,"updatedAt":"2026-12-01T10:00:00Z"},` +
				`{"id":"bill-ok-2","dueDate":null,"billClosingDate":null,"totalAmount":20,"totalAmountCurrencyCode":null,"minimumPaymentAmount":null,"updatedAt":null}` +
				`]}`,
		},
	}
	srv := newPluggyBillsSyncFakeServer(t, fake)
	svc := newBillsSyncService(t, srv)
	ctx := context.Background()

	result, err := svc.syncPluggyBillsForAccount(ctx, srv.Client(), "k", "acc-credit-1", "2026-12-18T12:00:00Z")
	if err != nil {
		t.Fatalf("syncPluggyBillsForAccount with id-less bills: %v", err)
	}
	if result != (pluggyBillsResult{Stored: 2, SkippedNoID: 4}) {
		t.Errorf("result=%+v, want {Stored:2 SkippedNoID:4}", result)
	}
	assertBillsPages(t, fake, "1")
	if got := syncedBillsCount(t, svc); got != 2 {
		t.Fatalf("bills rows=%d, want 2 (id-less bills are skipped)", got)
	}
	row := loadSyncedBill(t, svc, "bill-ok")
	if row.DueDate != "2026-12-10" || !row.TotalAmount.Valid || row.TotalAmount.Float64 != 10 {
		t.Errorf("stored bill=%+v, want the identified bill synced with due_date 2026-12-10 and total 10", row)
	}
	var idless int
	if err := svc.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM credit_card_bills WHERE id=''`).Scan(&idless); err != nil {
		t.Fatalf("count id-less bills: %v", err)
	}
	if idless != 0 {
		t.Errorf("bills with empty id=%d, want 0", idless)
	}
}

func TestBillsSyncBillIDMatchesTransactionsBillID(t *testing.T) {
	flexBillID := func(raw string) string {
		t.Helper()
		var decoded struct {
			BillID pluggyFlexString `json:"billId"`
		}
		if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
			t.Fatalf("decode %s with pluggyFlexString: %v", raw, err)
		}
		return string(decoded.BillID)
	}
	// The normalisation transactions apply to bill_id, for each spelling.
	if got := flexBillID(`{"billId":" 123 "}`); got != "123" {
		t.Fatalf("pluggyFlexString(%q) = %q, want 123", `" 123 "`, got)
	}
	if got := flexBillID(`{"billId":123}`); got != "123" {
		t.Fatalf("pluggyFlexString(123) = %q, want 123", got)
	}
	if got := flexBillID(`{"billId":"abc"}`); got != "abc" {
		t.Fatalf("pluggyFlexString(%q) = %q, want abc", `"abc"`, got)
	}

	fake := &pluggyBillsSyncFake{
		pages: map[int]string{
			1: `{"page":1,"total":2,"totalPages":1,"results":[` +
				`{"id":" 123 ","dueDate":"2026-12-10","billClosingDate":"2026-12-01","totalAmount":111,"totalAmountCurrencyCode":"BRL","minimumPaymentAmount":11,"updatedAt":"2026-12-01T10:00:00Z"},` +
				`{"id":"abc","dueDate":"2026-12-10","billClosingDate":"2026-12-01","totalAmount":222,"totalAmountCurrencyCode":"BRL","minimumPaymentAmount":22,"updatedAt":"2026-12-01T10:00:00Z"}` +
				`]}`,
		},
	}
	srv := newPluggyBillsSyncFakeServer(t, fake)
	svc := newBillsSyncService(t, srv)
	ctx := context.Background()
	const runAt = "2026-12-18T12:00:00Z"

	result, err := svc.syncPluggyBillsForAccount(ctx, srv.Client(), "k", "acc-credit-1", runAt)
	if err != nil {
		t.Fatalf("syncPluggyBillsForAccount: %v", err)
	}
	if result != (pluggyBillsResult{Stored: 2, SkippedNoID: 0}) {
		t.Errorf("result=%+v, want {Stored:2 SkippedNoID:0}", result)
	}
	if got := syncedBillsCount(t, svc); got != 2 {
		t.Fatalf("bills rows=%d, want 2", got)
	}
	numericRow := loadSyncedBill(t, svc, flexBillID(`{"billId":" 123 "}`))
	if !numericRow.TotalAmount.Valid || numericRow.TotalAmount.Float64 != 111 {
		t.Errorf("bill stored under the trimmed id=%+v, want total 111", numericRow)
	}
	abcRow := loadSyncedBill(t, svc, flexBillID(`{"billId":"abc"}`))
	if !abcRow.TotalAmount.Valid || abcRow.TotalAmount.Float64 != 222 {
		t.Errorf("bill stored under abc=%+v, want total 222", abcRow)
	}
	var untrimmed int
	if err := svc.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM credit_card_bills WHERE id=' 123 '`).Scan(&untrimmed); err != nil {
		t.Fatalf("count untrimmed bills: %v", err)
	}
	if untrimmed != 0 {
		t.Errorf("bills stored under the untrimmed id ' 123 '=%d, want 0", untrimmed)
	}

	// A transaction carrying bill_id 123 (the spelling Pluggy sends for
	// card transactions) joins the bill stored from the string spelling.
	if _, err := svc.DB.ExecContext(ctx, `
		INSERT INTO transactions(id, account_id, date, amount, type, status, bill_id, synced_at)
		VALUES ('tx-1', 'acc-credit-1', '2026-12-01', -111, 'DEBIT', 'POSTED', ?, '2026-12-18T12:00:00Z')`,
		flexBillID(`{"billId":123}`)); err != nil {
		t.Fatalf("seed transaction: %v", err)
	}
	var joined int
	if err := svc.DB.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM credit_card_bills b
		JOIN transactions t ON t.bill_id = b.id
		WHERE b.id='123'`).Scan(&joined); err != nil {
		t.Fatalf("join bills to transactions: %v", err)
	}
	if joined != 1 {
		t.Errorf("credit_card_bills.id = transactions.bill_id joins=%d, want 1", joined)
	}

	// The numeric spelling of the same bill id lands on the same row.
	const runAt2 = "2026-12-19T12:00:00Z"
	fake.setPages(map[int]string{
		1: `{"page":1,"total":1,"totalPages":1,"results":[` +
			`{"id":123,"dueDate":"2026-12-10","billClosingDate":"2026-12-01","totalAmount":999,"totalAmountCurrencyCode":"BRL","minimumPaymentAmount":99,"updatedAt":"2026-12-02T10:00:00Z"}` +
			`]}`,
	})
	result, err = svc.syncPluggyBillsForAccount(ctx, srv.Client(), "k", "acc-credit-1", runAt2)
	if err != nil {
		t.Fatalf("second syncPluggyBillsForAccount: %v", err)
	}
	if result != (pluggyBillsResult{Stored: 1, SkippedNoID: 0}) {
		t.Errorf("second result=%+v, want {Stored:1 SkippedNoID:0}", result)
	}
	if got := syncedBillsCount(t, svc); got != 2 {
		t.Fatalf("bills rows=%d after the numeric-id sync, want 2 (same normalised id)", got)
	}
	updated := loadSyncedBill(t, svc, "123")
	if !updated.TotalAmount.Valid || updated.TotalAmount.Float64 != 999 || updated.SyncedAt != runAt2 {
		t.Errorf("bill 123 after numeric sync=%+v, want total 999 and synced_at %q", updated, runAt2)
	}
}

func TestBillsSyncSecondPageFailureWritesNothing(t *testing.T) {
	const page1 = `{"page":1,"total":2,"totalPages":2,"results":[` +
		`{"id":"bill-1","dueDate":"2026-12-10","billClosingDate":"2026-12-01","totalAmount":100,"totalAmountCurrencyCode":"BRL","minimumPaymentAmount":10,"updatedAt":"2026-12-01T10:00:00Z"}` +
		`]}`
	fake := &pluggyBillsSyncFake{}
	fake.setPageFunc(func(page int, accountID string) (int, string) {
		if page == 1 {
			return http.StatusOK, page1
		}
		return http.StatusInternalServerError, `{"cpf":"111.111.111-11","detail":"fake secret body"}`
	})
	srv := newPluggyBillsSyncFakeServer(t, fake)
	svc := newBillsSyncService(t, srv)
	host := strings.TrimPrefix(srv.URL, "http://")

	result, err := svc.syncPluggyBillsForAccount(context.Background(), srv.Client(), "k", "acc-credit-1", "2026-12-18T12:00:00Z")
	if err == nil {
		t.Fatal("want an error when page 2 of /bills returns 500")
	}
	if result != (pluggyBillsResult{}) {
		t.Errorf("result=%+v, want zero on failure", result)
	}
	if want := "GET /bills: status 500"; err.Error() != want {
		t.Errorf("error=%q, want endpoint+status only %q", err.Error(), want)
	}
	for _, leaked := range []string{"111.111.111-11", "11111111111", "fake secret body", host, "acc-credit-1"} {
		if strings.Contains(err.Error(), leaked) {
			t.Errorf("error %q leaks %q", err.Error(), leaked)
		}
	}
	assertBillsPages(t, fake, "1", "2")
	if got := syncedBillsCount(t, svc); got != 0 {
		t.Errorf("bills rows=%d, want 0 (page 1 must not be written when page 2 fails)", got)
	}
}

// This test shows only that separate calls for two accounts share no
// state: a failed call for acc-a writes nothing and leaves acc-a's
// earlier rows untouched, and a later call for acc-b still succeeds. The
// job-level isolation — one account's failure not stopping the others
// within a single job run, where the caller loops over accounts — is
// tested in PR 12.
func TestBillsSyncFailureIsPerAccount(t *testing.T) {
	fake := &pluggyBillsSyncFake{}
	fake.setPageFunc(func(page int, accountID string) (int, string) {
		return http.StatusOK, `{"page":1,"total":1,"totalPages":1,"results":[` +
			`{"id":"bill-a-old","dueDate":"2026-12-10","billClosingDate":"2026-12-01","totalAmount":100,"totalAmountCurrencyCode":"BRL","minimumPaymentAmount":10,"updatedAt":"2026-12-01T10:00:00Z"}` +
			`]}`
	})
	srv := newPluggyBillsSyncFakeServer(t, fake)
	svc := newBillsSyncService(t, srv)
	ctx := context.Background()
	const runAt1 = "2026-12-18T12:00:00Z"
	const runAt2 = "2026-12-19T12:00:00Z"

	// A previous good run stores account A's bill.
	result, err := svc.syncPluggyBillsForAccount(ctx, srv.Client(), "k", "acc-a", runAt1)
	if err != nil {
		t.Fatalf("good sync for account A: %v", err)
	}
	if result != (pluggyBillsResult{Stored: 1, SkippedNoID: 0}) {
		t.Errorf("account A good result=%+v, want {Stored:1 SkippedNoID:0}", result)
	}

	// Now account A's bills fail while account B's succeed.
	fake.setPageFunc(func(page int, accountID string) (int, string) {
		switch accountID {
		case "acc-a":
			return http.StatusInternalServerError, `{"cpf":"111.111.111-11","detail":"fake secret body"}`
		case "acc-b":
			return http.StatusOK, `{"page":1,"total":1,"totalPages":1,"results":[` +
				`{"id":"bill-b","dueDate":"2026-12-11","billClosingDate":"2026-12-02","totalAmount":200,"totalAmountCurrencyCode":"BRL","minimumPaymentAmount":20,"updatedAt":"2026-12-02T10:00:00Z"}` +
				`]}`
		default:
			return http.StatusNotFound, ""
		}
	})

	result, err = svc.syncPluggyBillsForAccount(ctx, srv.Client(), "k", "acc-a", runAt2)
	if err == nil {
		t.Fatal("want an error when account A's /bills returns 500")
	}
	if want := "GET /bills: status 500"; err.Error() != want {
		t.Errorf("error=%q, want %q", err.Error(), want)
	}
	if result != (pluggyBillsResult{}) {
		t.Errorf("account A failed result=%+v, want zero", result)
	}
	untouched := loadSyncedBill(t, svc, "bill-a-old")
	if !untouched.TotalAmount.Valid || untouched.TotalAmount.Float64 != 100 || untouched.SyncedAt != runAt1 {
		t.Errorf("bill-a-old=%+v, want untouched total 100 and synced_at %q after A's failure", untouched, runAt1)
	}
	if got := syncedBillsCountForAccount(t, svc, "acc-a"); got != 1 {
		t.Errorf("account A bills=%d, want 1 (the earlier good run)", got)
	}

	// Separate calls share no state: B's own call still syncs and stores
	// its rows after A's failed call.
	result, err = svc.syncPluggyBillsForAccount(ctx, srv.Client(), "k", "acc-b", runAt2)
	if err != nil {
		t.Fatalf("sync for account B after A's failure: %v", err)
	}
	if result != (pluggyBillsResult{Stored: 1, SkippedNoID: 0}) {
		t.Errorf("account B result=%+v, want {Stored:1 SkippedNoID:0}", result)
	}
	billB := loadSyncedBill(t, svc, "bill-b")
	if billB.AccountID != "acc-b" || !billB.TotalAmount.Valid || billB.TotalAmount.Float64 != 200 || billB.SyncedAt != runAt2 {
		t.Errorf("bill-b=%+v, want account acc-b, total 200, synced_at %q", billB, runAt2)
	}
	if got := syncedBillsCount(t, svc); got != 2 {
		t.Errorf("bills rows=%d, want 2 (A's earlier bill plus B's bill)", got)
	}
	assertBillsRequestShapes(t, fake)
}

type failingBillsTransport struct{}

func (failingBillsTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, fmt.Errorf("dial secret-host-marker.example for account acc-credit-1 document 111.111.111-11")
}

func TestBillsSyncErrorsHaveNoRawData(t *testing.T) {
	const accountID = "acc-credit-1"
	leaked := []string{"111.111.111-11", "11111111111", "secret-host-marker.example", "fake secret body", accountID}

	assertSafeError := func(t *testing.T, err error, want string) {
		t.Helper()
		if err == nil {
			t.Fatalf("want error %q, got nil", want)
		}
		if err.Error() != want {
			t.Errorf("error=%q, want fixed text %q", err.Error(), want)
		}
		for _, leak := range leaked {
			if strings.Contains(err.Error(), leak) {
				t.Errorf("error %q leaks %q", err.Error(), leak)
			}
		}
	}

	t.Run("invalid JSON", func(t *testing.T) {
		fake := &pluggyBillsSyncFake{
			pages: map[int]string{1: `{"cpf":"111.111.111-11","detail":"fake secret body","results":[`},
		}
		srv := newPluggyBillsSyncFakeServer(t, fake)
		svc := newBillsSyncService(t, srv)
		host := strings.TrimPrefix(srv.URL, "http://")

		result, err := svc.syncPluggyBillsForAccount(context.Background(), srv.Client(), "k", accountID, "2026-12-18T12:00:00Z")
		assertSafeError(t, err, "GET /bills: invalid response")
		if strings.Contains(err.Error(), host) {
			t.Errorf("error %q leaks the URL host %q", err.Error(), host)
		}
		if result != (pluggyBillsResult{}) {
			t.Errorf("result=%+v, want zero on failure", result)
		}
		if got := syncedBillsCount(t, svc); got != 0 {
			t.Errorf("bills rows=%d, want 0", got)
		}
	})

	t.Run("invalid date", func(t *testing.T) {
		fake := &pluggyBillsSyncFake{
			pages: map[int]string{
				1: `{"page":1,"total":1,"totalPages":1,"results":[` +
					`{"id":"bill-bad-date","dueDate":"111.111.111-11","billClosingDate":"2026-12-01","totalAmount":100,"totalAmountCurrencyCode":"BRL","minimumPaymentAmount":10,"updatedAt":"2026-12-01T10:00:00Z"}` +
					`]}`,
			},
		}
		srv := newPluggyBillsSyncFakeServer(t, fake)
		svc := newBillsSyncService(t, srv)

		result, err := svc.syncPluggyBillsForAccount(context.Background(), srv.Client(), "k", accountID, "2026-12-18T12:00:00Z")
		assertSafeError(t, err, "GET /bills: invalid response")
		if result != (pluggyBillsResult{}) {
			t.Errorf("result=%+v, want zero on failure", result)
		}
		if got := syncedBillsCount(t, svc); got != 0 {
			t.Errorf("bills rows=%d, want 0 (a mapping failure writes nothing)", got)
		}
	})

	t.Run("transport failure", func(t *testing.T) {
		fake := &pluggyBillsSyncFake{}
		srv := newPluggyBillsSyncFakeServer(t, fake)
		svc := newBillsSyncService(t, srv)
		host := strings.TrimPrefix(srv.URL, "http://")
		client := &http.Client{Transport: failingBillsTransport{}}

		result, err := svc.syncPluggyBillsForAccount(context.Background(), client, "k", accountID, "2026-12-18T12:00:00Z")
		assertSafeError(t, err, "GET /bills: request failed")
		for _, leak := range append([]string{host}, leaked...) {
			if strings.Contains(err.Error(), leak) {
				t.Errorf("error %q leaks %q", err.Error(), leak)
			}
		}
		if strings.Contains(err.Error(), "dial") {
			t.Errorf("error %q leaks the transport error text", err.Error())
		}
		if result != (pluggyBillsResult{}) {
			t.Errorf("result=%+v, want zero on failure", result)
		}
		if got := syncedBillsCount(t, svc); got != 0 {
			t.Errorf("bills rows=%d, want 0", got)
		}
	})

	t.Run("cancelled context", func(t *testing.T) {
		fake := &pluggyBillsSyncFake{}
		srv := newPluggyBillsSyncFakeServer(t, fake)
		svc := newBillsSyncService(t, srv)
		host := strings.TrimPrefix(srv.URL, "http://")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		result, err := svc.syncPluggyBillsForAccount(ctx, srv.Client(), "k", accountID, "2026-12-18T12:00:00Z")
		assertSafeError(t, err, "GET /bills: context canceled")
		if strings.Contains(err.Error(), host) {
			t.Errorf("error %q leaks the URL host %q", err.Error(), host)
		}
		if result != (pluggyBillsResult{}) {
			t.Errorf("result=%+v, want zero on failure", result)
		}
		if got := syncedBillsCount(t, svc); got != 0 {
			t.Errorf("bills rows=%d, want 0", got)
		}
	})

	t.Run("too many pages", func(t *testing.T) {
		fake := &pluggyBillsSyncFake{}
		fake.setPageFunc(func(page int, accountID string) (int, string) {
			return http.StatusOK, fmt.Sprintf(
				`{"page":%d,"total":10000,"totalPages":10000,"results":[{"id":"bill-guard-%d","dueDate":"2026-12-10","billClosingDate":"2026-12-01","totalAmount":100,"totalAmountCurrencyCode":"BRL","minimumPaymentAmount":10,"updatedAt":"2026-12-01T10:00:00Z"}]}`,
				page, page)
		})
		srv := newPluggyBillsSyncFakeServer(t, fake)
		svc := newBillsSyncService(t, srv)
		host := strings.TrimPrefix(srv.URL, "http://")

		result, err := svc.syncPluggyBillsForAccount(context.Background(), srv.Client(), "k", accountID, "2026-12-18T12:00:00Z")
		assertSafeError(t, err, "GET /bills: too many pages")
		if strings.Contains(err.Error(), host) {
			t.Errorf("error %q leaks the URL host %q", err.Error(), host)
		}
		if result != (pluggyBillsResult{}) {
			t.Errorf("result=%+v, want zero on failure", result)
		}
		requests := assertBillsRequestShapes(t, fake)
		if len(requests) != 100 {
			t.Errorf("/bills requests=%d, want the guard to stop after 100 pages", len(requests))
		} else if requests[0].pages[0] != "1" || requests[99].pages[0] != "100" {
			t.Errorf("guard pages=%q..%q, want 1..100", requests[0].pages[0], requests[99].pages[0])
		}
		if got := syncedBillsCount(t, svc); got != 0 {
			t.Errorf("bills rows=%d, want 0 (no upsert when paging never completes)", got)
		}
	})
}

func TestBillsSyncUpsertFailureIsSentinel(t *testing.T) {
	fake := &pluggyBillsSyncFake{
		pages: map[int]string{
			1: `{"page":1,"total":1,"totalPages":1,"results":[` +
				`{"id":"bill-secret-marker-1","dueDate":"2026-12-10","billClosingDate":"2026-12-01","totalAmount":100,"totalAmountCurrencyCode":"BRL","minimumPaymentAmount":10,"updatedAt":"2026-12-01T10:00:00Z"}` +
				`]}`,
		},
	}
	srv := newPluggyBillsSyncFakeServer(t, fake)
	svc := newBillsSyncService(t, srv)
	ctx := context.Background()
	host := strings.TrimPrefix(srv.URL, "http://")

	if _, err := svc.DB.ExecContext(ctx, `DROP TABLE credit_card_bills`); err != nil {
		t.Fatalf("drop credit_card_bills: %v", err)
	}
	result, err := svc.syncPluggyBillsForAccount(ctx, srv.Client(), "k", "acc-credit-1", "2026-12-18T12:00:00Z")
	if err == nil {
		t.Fatal("want an error when the bills upsert fails")
	}
	if !errors.Is(err, errPluggyBillsUpsert) {
		t.Errorf("error %v does not wrap errPluggyBillsUpsert (want distinct from an API failure)", err)
	}
	if want := "bills upsert failed"; err.Error() != want {
		t.Errorf("error=%q, want the sentinel text %q only", err.Error(), want)
	}
	for _, leaked := range []string{"no such table", "sqlite", "DROP", "credit_card_bills", host, "acc-credit-1", "bill-secret-marker-1", "111.111.111-11", "11111111111"} {
		if strings.Contains(err.Error(), leaked) {
			t.Errorf("error %q leaks driver/body text %q", err.Error(), leaked)
		}
	}
	if result != (pluggyBillsResult{}) {
		t.Errorf("result=%+v, want zero on upsert failure", result)
	}
}

// TestBillsSyncPartialUpsertRollsBack proves the upsert runs in a single
// transaction: when the second bill's insert aborts partway through the
// write phase, the first bill's insert is rolled back too, the error is
// the upsert sentinel, and a bill stored by an earlier good run is left
// untouched.
func TestBillsSyncPartialUpsertRollsBack(t *testing.T) {
	fake := &pluggyBillsSyncFake{
		pages: map[int]string{
			1: `{"page":1,"total":1,"totalPages":1,"results":[` +
				`{"id":"bill-0","dueDate":"2026-11-10","billClosingDate":"2026-11-01","totalAmount":50,"totalAmountCurrencyCode":"BRL","minimumPaymentAmount":5,"updatedAt":"2026-11-01T10:00:00Z"}` +
				`]}`,
		},
	}
	srv := newPluggyBillsSyncFakeServer(t, fake)
	svc := newBillsSyncService(t, srv)
	ctx := context.Background()
	const runAt1 = "2026-12-18T12:00:00Z"
	const runAt2 = "2026-12-19T12:00:00Z"

	// A previous good run stores bill-0.
	result, err := svc.syncPluggyBillsForAccount(ctx, srv.Client(), "k", "acc-credit-1", runAt1)
	if err != nil {
		t.Fatalf("good sync storing bill-0: %v", err)
	}
	if result != (pluggyBillsResult{Stored: 1, SkippedNoID: 0}) {
		t.Errorf("good result=%+v, want {Stored:1 SkippedNoID:0}", result)
	}

	// Fail the write phase on the second bill: bill-1's insert succeeds
	// first, then bill-2's insert aborts (same trigger approach as
	// TestTxWindowOneDBTransactionPerAccount).
	if _, err := svc.DB.ExecContext(ctx, `
		CREATE TRIGGER bills_sync_fail_bill_2 BEFORE INSERT ON credit_card_bills
		WHEN NEW.id='bill-2'
		BEGIN SELECT RAISE(ABORT, 'x'); END`); err != nil {
		t.Fatalf("create failing trigger: %v", err)
	}
	fake.setPages(map[int]string{
		1: `{"page":1,"total":2,"totalPages":1,"results":[` +
			`{"id":"bill-1","dueDate":"2026-12-10","billClosingDate":"2026-12-01","totalAmount":10,"totalAmountCurrencyCode":"BRL","minimumPaymentAmount":1,"updatedAt":"2026-12-01T10:00:00Z"},` +
			`{"id":"bill-2","dueDate":"2026-12-10","billClosingDate":"2026-12-01","totalAmount":20,"totalAmountCurrencyCode":"BRL","minimumPaymentAmount":2,"updatedAt":"2026-12-01T10:00:00Z"}` +
			`]}`,
	})

	result, err = svc.syncPluggyBillsForAccount(ctx, srv.Client(), "k", "acc-credit-1", runAt2)
	if err == nil {
		t.Fatal("want an error when bill-2's insert aborts")
	}
	if !errors.Is(err, errPluggyBillsUpsert) {
		t.Errorf("error %v does not wrap errPluggyBillsUpsert", err)
	}
	if want := "bills upsert failed"; err.Error() != want {
		t.Errorf("error=%q, want exactly the sentinel text %q", err.Error(), want)
	}
	if result != (pluggyBillsResult{}) {
		t.Errorf("result=%+v, want zero on upsert failure", result)
	}

	// The whole write phase rolled back: no new rows, and bill-0 (from
	// the earlier good run) is unchanged.
	if got := syncedBillsCount(t, svc); got != 1 {
		t.Errorf("bills rows=%d, want 1 (only the previously stored bill-0; bill-1 must roll back with bill-2)", got)
	}
	var partial int
	if err := svc.DB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM credit_card_bills WHERE id IN ('bill-1', 'bill-2')`).Scan(&partial); err != nil {
		t.Fatalf("count partial bills: %v", err)
	}
	if partial != 0 {
		t.Errorf("partially written bills=%d, want 0", partial)
	}
	untouched := loadSyncedBill(t, svc, "bill-0")
	if untouched.AccountID != "acc-credit-1" || untouched.DueDate != "2026-11-10" ||
		!untouched.TotalAmount.Valid || untouched.TotalAmount.Float64 != 50 ||
		untouched.SyncedAt != runAt1 {
		t.Errorf("bill-0=%+v, want unchanged account acc-credit-1, due_date 2026-11-10, total 50, synced_at %q", untouched, runAt1)
	}
	assertBillsPages(t, fake, "1", "1")
}

// FuzzPluggyBillDateBRT pins pluggyBillDateBRT for every input: an empty
// value stores ""; a bare YYYY-MM-DD is kept as is; any other accepted
// value is an RFC3339 timestamp stored as its BRT calendar day; every
// accepted result is a canonical YYYY-MM-DD, and every rejection carries
// no date at all.
func FuzzPluggyBillDateBRT(f *testing.F) {
	for _, seed := range []string{
		"",
		"   ",
		"2026-12-10",
		"2026-12-10T02:59:00.000Z",
		"2026-12-10T03:00:00.000Z",
		"2026-12-10T05:30:00+05:00",
		" 2026-12-10 ",
		"2026-13-01",
		"2026-02-30",
		"2026-2-3",
		"not-a-date",
		"111.111.111-11",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		got, ok := pluggyBillDateBRT(value)
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			if !ok || got != "" {
				t.Errorf("pluggyBillDateBRT(%q) = %q, %v; want \"\", true", value, got, ok)
			}
			return
		}
		if !ok {
			if got != "" {
				t.Errorf("pluggyBillDateBRT(%q) = %q, false; want empty on rejection", value, got)
			}
			return
		}
		parsed, err := time.Parse("2006-01-02", got)
		if err != nil || parsed.Format("2006-01-02") != got {
			t.Errorf("pluggyBillDateBRT(%q) = %q, true; want a canonical YYYY-MM-DD", value, got)
		}
		if _, err := time.Parse("2006-01-02", trimmed); err == nil {
			if got != trimmed {
				t.Errorf("pluggyBillDateBRT(%q) = %q, true; want the bare date %q kept as is", value, got, trimmed)
			}
			return
		}
		stamp, err := time.Parse(time.RFC3339Nano, trimmed)
		if err != nil {
			t.Errorf("pluggyBillDateBRT(%q) accepted an unparsable value as %q", value, got)
			return
		}
		if want := stamp.In(snapshotLocation).Format("2006-01-02"); got != want {
			t.Errorf("pluggyBillDateBRT(%q) = %q, true; want its BRT day %q", value, got, want)
		}
	})
}
