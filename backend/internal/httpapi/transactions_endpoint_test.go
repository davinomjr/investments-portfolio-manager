package httpapi

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/services"
)

// GET /transactions (PR 16). Fake data only; ids, account ids and item ids are
// invented. Account rows come from seedAccount in accounts_endpoint_test.go.

// txSeed is one row of the transactions table. Status and Type default to
// POSTED and DEBIT. Nullable columns are nil (NULL) or a value.
type txSeed struct {
	ID, AccountID, Date   string
	Status, Type          string
	PluggyCategory        string
	Amount                float64
	AmountAccountCurrency any // nil or float64
	PurchaseDate          string
	BillPostDate          string
	BillForecastMonth     string
	BillID                string
	InstallmentNumber     any // nil or int
	TotalInstallments     any // nil or int
	UpdatedAt             any // nil or string
	OwnTransfer           int
}

func seedTransaction(t *testing.T, database *sql.DB, tx txSeed) {
	t.Helper()
	if tx.Status == "" {
		tx.Status = "POSTED"
	}
	if tx.Type == "" {
		tx.Type = "DEBIT"
	}
	_, err := database.Exec(`INSERT INTO transactions (
		id, account_id, date, purchase_date, bill_post_date, bill_forecast_month,
		description, description_raw, amount, amount_account_currency, currency,
		type, status, pluggy_category, pluggy_category_id, installment_number,
		total_installments, bill_id, own_transfer, payment_method, payee_mcc,
		operation_type, updated_at, synced_at)
		VALUES (?, ?, ?, ?, ?, ?, 'Fake description', 'Fake raw description', ?, ?, 'BRL',
		?, ?, ?, 'fake-category-id', ?, ?, ?, ?, 'FAKE_METHOD', '0000', 'FAKE_OP', ?,
		'2026-12-18T12:00:00Z')`,
		tx.ID, tx.AccountID, tx.Date, tx.PurchaseDate, tx.BillPostDate, tx.BillForecastMonth,
		tx.Amount, tx.AmountAccountCurrency,
		tx.Type, tx.Status, tx.PluggyCategory, tx.InstallmentNumber,
		tx.TotalInstallments, tx.BillID, tx.OwnTransfer, tx.UpdatedAt)
	if err != nil {
		t.Fatalf("seed transaction %s: %v", tx.ID, err)
	}
}

func seedTransactionOverride(t *testing.T, database *sql.DB, transactionID, category string) {
	t.Helper()
	_, err := database.Exec(`INSERT INTO transaction_overrides (transaction_id, category, updated_at)
		VALUES (?, ?, '2026-12-18T12:00:00Z')`, transactionID, category)
	if err != nil {
		t.Fatalf("seed override %s: %v", transactionID, err)
	}
}

// newTransactionsHandler builds the router with the given configured item ids.
func newTransactionsHandler(database *sql.DB, itemIDs ...string) http.Handler {
	cfg := config.Config{
		DefaultUserID: 1,
		AuthJWTSecret: testJWTSecret,
		AuthJWTExpiry: time.Hour,
		CORSOrigins:   []string{"http://localhost:3000"},
		PluggyItemIDs: itemIDs,
	}
	return New(services.New(database, cfg), cfg)
}

func getTransactions(t *testing.T, h http.Handler, query string, authed bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/transactions"+query, nil)
	if authed {
		addAuthCookie(t, req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

type transactionsBody struct {
	Items    []map[string]any `json:"items"`
	Total    int              `json:"total"`
	Page     int              `json:"page"`
	PageSize int              `json:"page_size"`
}

// transactionsPage decodes a 200 response, failing the test otherwise.
func transactionsPage(t *testing.T, rec *httptest.ResponseRecorder) transactionsBody {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	return mustDecodeJSON[transactionsBody](t, rec.Body)
}

func transactionIDs(items []map[string]any) []string {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item["id"].(string))
	}
	return ids
}

func assertTransactionIDs(t *testing.T, label string, items []map[string]any, want []string) {
	t.Helper()
	if got := transactionIDs(items); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("%s ids = %v, want %v", label, got, want)
	}
}

func TestTransactionsEndpointDefaultsAndOrder(t *testing.T) {
	database := newTestDB(t)
	seedAccount(t, database, accountSeed{ID: "acc-a1", ItemID: "item-aaaa", Type: "BANK", Subtype: "CHECKING_ACCOUNT"})
	seedTransaction(t, database, txSeed{ID: "tx-old", AccountID: "acc-a1", Date: "2026-12-01"})
	// Same date: id DESC breaks the tie, so tx-b comes before tx-a.
	seedTransaction(t, database, txSeed{ID: "tx-a", AccountID: "acc-a1", Date: "2026-12-10"})
	seedTransaction(t, database, txSeed{ID: "tx-b", AccountID: "acc-a1", Date: "2026-12-10"})
	seedTransaction(t, database, txSeed{ID: "tx-c", AccountID: "acc-a1", Date: "2026-12-15"})

	rec := getTransactions(t, newTransactionsHandler(database, "item-aaaa"), "", true)
	rawJSON := rec.Body.String() // read before transactionsPage consumes the buffer
	body := transactionsPage(t, rec)
	if body.Page != 1 || body.PageSize != 100 || body.Total != 4 {
		t.Fatalf("page/page_size/total = %d/%d/%d, want 1/100/4", body.Page, body.PageSize, body.Total)
	}
	assertTransactionIDs(t, "default", body.Items, []string{"tx-c", "tx-b", "tx-a", "tx-old"})

	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(rawJSON), &raw); err != nil {
		t.Fatalf("decode JSON: %v", err)
	}
	if len(raw) != 4 {
		t.Fatalf("top-level keys = %d, want exactly items,total,page,page_size", len(raw))
	}
	for _, key := range []string{"items", "total", "page", "page_size"} {
		if _, ok := raw[key]; !ok {
			t.Errorf("missing top-level key %q", key)
		}
	}

	wantKeys := []string{"id", "account_id", "date", "purchase_date", "bill_post_date",
		"bill_forecast_month", "description", "description_raw", "amount",
		"amount_account_currency", "currency", "type", "status", "category",
		"pluggy_category", "override", "pluggy_category_id", "installment_number",
		"total_installments", "bill_id", "own_transfer", "payment_method", "payee_mcc",
		"operation_type", "updated_at", "synced_at"}
	if len(body.Items[0]) != len(wantKeys) {
		t.Fatalf("item has %d keys, want %d: %v", len(body.Items[0]), len(wantKeys), body.Items[0])
	}
	for _, key := range wantKeys {
		if _, ok := body.Items[0][key]; !ok {
			t.Errorf("item missing key %q", key)
		}
	}
}

func TestTransactionsEndpointDateRangeInclusive(t *testing.T) {
	database := newTestDB(t)
	seedAccount(t, database, accountSeed{ID: "acc-a1", ItemID: "item-aaaa", Type: "BANK", Subtype: "CHECKING_ACCOUNT"})
	for _, d := range []struct{ id, date string }{
		{"tx-d09", "2026-12-09"},
		{"tx-d10", "2026-12-10"},
		{"tx-d15", "2026-12-15"},
		{"tx-d20", "2026-12-20"},
		{"tx-d21", "2026-12-21"},
	} {
		seedTransaction(t, database, txSeed{ID: d.id, AccountID: "acc-a1", Date: d.date})
	}
	h := newTransactionsHandler(database, "item-aaaa")

	cases := []struct {
		name, query string
		want        []string
	}{
		{"from and to inclusive", "?from=2026-12-10&to=2026-12-20", []string{"tx-d20", "tx-d15", "tx-d10"}},
		{"only from", "?from=2026-12-10", []string{"tx-d21", "tx-d20", "tx-d15", "tx-d10"}},
		{"only to", "?to=2026-12-20", []string{"tx-d20", "tx-d15", "tx-d10", "tx-d09"}},
		{"from equals to", "?from=2026-12-15&to=2026-12-15", []string{"tx-d15"}},
		{"from equals to on the upper edge", "?from=2026-12-20&to=2026-12-20", []string{"tx-d20"}},
		{"from equals to on the lower edge", "?from=2026-12-10&to=2026-12-10", []string{"tx-d10"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := transactionsPage(t, getTransactions(t, h, tc.query, true))
			assertTransactionIDs(t, tc.query, body.Items, tc.want)
			if body.Total != len(tc.want) {
				t.Errorf("%s total = %d, want %d", tc.query, body.Total, len(tc.want))
			}
		})
	}
}

func TestTransactionsEndpointValidation400(t *testing.T) {
	database := newTestDB(t)
	seedAccount(t, database, accountSeed{ID: "acc-a1", ItemID: "item-aaaa", Type: "BANK", Subtype: "CHECKING_ACCOUNT"})
	seedTransaction(t, database, txSeed{ID: "tx-a", AccountID: "acc-a1", Date: "2026-12-10"})
	h := newTransactionsHandler(database, "item-aaaa")

	// echo is a value from the query that must never appear in the 400 body.
	cases := []struct {
		query, message, echo string
	}{
		{"?from=2026-13-01", "invalid from", "2026-13-01"},
		{"?from=2026-02-30", "invalid from", "2026-02-30"},
		{"?from=26-01-01", "invalid from", "26-01-01"},
		{"?from=", "invalid from", ""},
		{"?to=2026-13-01", "invalid to", "2026-13-01"},
		{"?to=2026-02-30", "invalid to", "2026-02-30"},
		{"?to=26-01-01", "invalid to", "26-01-01"},
		{"?to=", "invalid to", ""},
		{"?from=2026-12-20&to=2026-12-10", "from must not be after to", ""},
		{"?page=0", "invalid page", "0"},
		{"?page=-1", "invalid page", "-1"},
		{"?page=abc", "invalid page", "abc"},
		{"?page=", "invalid page", ""},
		{"?page_size=0", "invalid page_size", "0"},
		{"?page_size=-5", "invalid page_size", "-5"},
		{"?page_size=abc", "invalid page_size", "abc"},
		{"?page_size=", "invalid page_size", ""},
		{"?status=FOO", "invalid status", "FOO"},
		{"?status=", "invalid status", ""},
		{"?category=", "invalid category", ""},
		{"?account_id=", "invalid account_id", ""},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			rec := getTransactions(t, h, tc.query, true)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
			}
			body := mustDecodeJSON[map[string]string](t, rec.Body)
			if body["detail"] != tc.message {
				t.Fatalf("detail = %q, want %q", body["detail"], tc.message)
			}
			if tc.echo != "" && strings.Contains(rec.Body.String(), tc.echo) {
				t.Fatalf("400 body echoes %q: %s", tc.echo, rec.Body.String())
			}
		})
	}
}

func TestTransactionsEndpointPageSizeClampedTo500(t *testing.T) {
	database := newTestDB(t)
	seedAccount(t, database, accountSeed{ID: "acc-a1", ItemID: "item-aaaa", Type: "BANK", Subtype: "CHECKING_ACCOUNT"})
	for i := 1; i <= 501; i++ {
		seedTransaction(t, database, txSeed{ID: fmt.Sprintf("tx-%03d", i), AccountID: "acc-a1", Date: "2026-12-01"})
	}
	h := newTransactionsHandler(database, "item-aaaa")

	cases := []struct {
		query    string
		wantSize int
		wantN    int
	}{
		{"?page_size=1000", 500, 500},
		{"?page_size=501", 500, 500},
		{"?page_size=500", 500, 500},
		{"?page_size=99999999999999999999999", 500, 500},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			body := transactionsPage(t, getTransactions(t, h, tc.query, true))
			if body.PageSize != tc.wantSize {
				t.Errorf("page_size = %d, want %d", body.PageSize, tc.wantSize)
			}
			if len(body.Items) != tc.wantN {
				t.Errorf("items = %d, want %d", len(body.Items), tc.wantN)
			}
			if body.Total != 501 {
				t.Errorf("total = %d, want 501", body.Total)
			}
		})
	}
}

func TestTransactionsEndpointPagingAndTotal(t *testing.T) {
	database := newTestDB(t)
	seedAccount(t, database, accountSeed{ID: "acc-a1", ItemID: "item-aaaa", Type: "BANK", Subtype: "CHECKING_ACCOUNT"})
	for i := 1; i <= 25; i++ {
		seedTransaction(t, database, txSeed{ID: fmt.Sprintf("tx-%02d", i), AccountID: "acc-a1", Date: fmt.Sprintf("2026-12-%02d", i)})
	}
	h := newTransactionsHandler(database, "item-aaaa")

	// Newest first: tx-25 down to tx-01.
	var all []string
	for i := 25; i >= 1; i-- {
		all = append(all, fmt.Sprintf("tx-%02d", i))
	}

	seen := map[string]bool{}
	wantSizes := []int{10, 10, 5}
	for page := 1; page <= 3; page++ {
		body := transactionsPage(t, getTransactions(t, h, fmt.Sprintf("?page=%d&page_size=10", page), true))
		if len(body.Items) != wantSizes[page-1] {
			t.Fatalf("page %d items = %d, want %d", page, len(body.Items), wantSizes[page-1])
		}
		if body.Total != 25 || body.Page != page || body.PageSize != 10 {
			t.Errorf("page %d total/page/page_size = %d/%d/%d, want 25/%d/10", page, body.Total, body.Page, body.PageSize, page)
		}
		start := (page - 1) * 10
		assertTransactionIDs(t, fmt.Sprintf("page %d", page), body.Items, all[start:start+wantSizes[page-1]])
		for _, id := range transactionIDs(body.Items) {
			if seen[id] {
				t.Errorf("page %d repeats %s", page, id)
			}
			seen[id] = true
		}
	}
	if len(seen) != 25 {
		t.Errorf("pages 1..3 returned %d distinct rows, want 25", len(seen))
	}

	body := transactionsPage(t, getTransactions(t, h, "?page=4&page_size=10", true))
	if body.Total != 25 || body.Page != 4 {
		t.Errorf("page 4 total/page = %d/%d, want 25/4", body.Total, body.Page)
	}
	var raw map[string]json.RawMessage
	rec := getTransactions(t, h, "?page=4&page_size=10", true)
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode JSON: %v", err)
	}
	if got := string(raw["items"]); got != "[]" {
		t.Fatalf("page past the end items = %s, want []", got)
	}
}

func TestTransactionsEndpointCategoryMatchesEffectiveCategory(t *testing.T) {
	database := newTestDB(t)
	seedAccount(t, database, accountSeed{ID: "acc-a1", ItemID: "item-aaaa", Type: "BANK", Subtype: "CHECKING_ACCOUNT"})
	// A: Pluggy says X, the user overrode it to Y.
	seedTransaction(t, database, txSeed{ID: "tx-a", AccountID: "acc-a1", Date: "2026-12-12", PluggyCategory: "X"})
	seedTransactionOverride(t, database, "tx-a", "Y")
	// B: Pluggy says Y, no override.
	seedTransaction(t, database, txSeed{ID: "tx-b", AccountID: "acc-a1", Date: "2026-12-11", PluggyCategory: "Y"})
	// C: Pluggy says X, no override.
	seedTransaction(t, database, txSeed{ID: "tx-c", AccountID: "acc-a1", Date: "2026-12-10", PluggyCategory: "X"})
	h := newTransactionsHandler(database, "item-aaaa")

	byCategoryY := transactionsPage(t, getTransactions(t, h, "?category=Y", true))
	assertTransactionIDs(t, "category=Y", byCategoryY.Items, []string{"tx-a", "tx-b"})
	if byCategoryY.Total != 2 {
		t.Errorf("category=Y total = %d, want 2", byCategoryY.Total)
	}

	byCategoryX := transactionsPage(t, getTransactions(t, h, "?category=X", true))
	assertTransactionIDs(t, "category=X", byCategoryX.Items, []string{"tx-c"})

	// Exact and case-sensitive.
	if body := transactionsPage(t, getTransactions(t, h, "?category=y", true)); body.Total != 0 {
		t.Errorf("category=y total = %d, want 0 (case-sensitive)", body.Total)
	}

	all := transactionsPage(t, getTransactions(t, h, "", true))
	byID := map[string]map[string]any{}
	for _, item := range all.Items {
		byID[item["id"].(string)] = item
	}
	a := byID["tx-a"]
	if a["category"] != "Y" || a["pluggy_category"] != "X" || a["override"] != "Y" {
		t.Errorf("tx-a category/pluggy_category/override = %v/%v/%v, want Y/X/Y",
			a["category"], a["pluggy_category"], a["override"])
	}
	// Rows without an override keep their Pluggy category and a null override.
	for id, want := range map[string]string{"tx-b": "Y", "tx-c": "X"} {
		item := byID[id]
		if item["category"] != want || item["pluggy_category"] != want || item["override"] != nil {
			t.Errorf("%s category/pluggy_category/override = %v/%v/%v, want %s/%s/null",
				id, item["category"], item["pluggy_category"], item["override"], want, want)
		}
	}
}

func TestTransactionsEndpointStatusAndAccountFilters(t *testing.T) {
	database := newTestDB(t)
	seedAccount(t, database, accountSeed{ID: "acc-a1", ItemID: "item-aaaa", Type: "BANK", Subtype: "CHECKING_ACCOUNT"})
	seedAccount(t, database, accountSeed{ID: "acc-a2", ItemID: "item-aaaa", Type: "CREDIT", Subtype: "CREDIT_CARD"})
	seedTransaction(t, database, txSeed{ID: "tx-p1", AccountID: "acc-a1", Date: "2026-12-10", Status: "PENDING", PluggyCategory: "X"})
	seedTransaction(t, database, txSeed{ID: "tx-p2", AccountID: "acc-a2", Date: "2026-12-11", Status: "PENDING", PluggyCategory: "Y"})
	seedTransaction(t, database, txSeed{ID: "tx-q1", AccountID: "acc-a1", Date: "2026-12-12", Status: "POSTED", PluggyCategory: "X"})
	seedTransaction(t, database, txSeed{ID: "tx-q2", AccountID: "acc-a2", Date: "2026-12-09", Status: "POSTED", PluggyCategory: "X"})
	h := newTransactionsHandler(database, "item-aaaa")

	cases := []struct {
		name, query string
		want        []string
	}{
		{"status PENDING", "?status=PENDING", []string{"tx-p2", "tx-p1"}},
		{"status lower case pending", "?status=pending", []string{"tx-p2", "tx-p1"}},
		{"status POSTED", "?status=POSTED", []string{"tx-q1", "tx-q2"}},
		{"status mixed case", "?status=Posted", []string{"tx-q1", "tx-q2"}},
		{"account_id", "?account_id=acc-a1", []string{"tx-q1", "tx-p1"}},
		{"account_id and status", "?account_id=acc-a1&status=PENDING", []string{"tx-p1"}},
		{"status and from", "?status=PENDING&from=2026-12-11", []string{"tx-p2"}},
		{"account_id, category, dates and status", "?account_id=acc-a1&category=X&from=2026-12-11&to=2026-12-12&status=POSTED", []string{"tx-q1"}},
		{"account_id of account with no rows", "?account_id=acc-unknown", []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := transactionsPage(t, getTransactions(t, h, tc.query, true))
			assertTransactionIDs(t, tc.query, body.Items, tc.want)
			if body.Total != len(tc.want) {
				t.Errorf("%s total = %d, want %d", tc.query, body.Total, len(tc.want))
			}
		})
	}
}

func TestTransactionsEndpointConfiguredItemsOnlyUnlessAll(t *testing.T) {
	database := newTestDB(t)
	seedAccount(t, database, accountSeed{ID: "acc-a1", ItemID: "item-aaaa", Type: "BANK", Subtype: "CHECKING_ACCOUNT"})
	seedAccount(t, database, accountSeed{ID: "acc-b1", ItemID: "item-bbbb", Type: "BANK", Subtype: "CHECKING_ACCOUNT"})
	seedTransaction(t, database, txSeed{ID: "tx-a", AccountID: "acc-a1", Date: "2026-12-10"})
	seedTransaction(t, database, txSeed{ID: "tx-b", AccountID: "acc-b1", Date: "2026-12-11"})
	// Orphan: its account row does not exist.
	seedTransaction(t, database, txSeed{ID: "tx-o", AccountID: "acc-orphan", Date: "2026-12-12"})
	h := newTransactionsHandler(database, "item-aaaa")

	body := transactionsPage(t, getTransactions(t, h, "", true))
	assertTransactionIDs(t, "default", body.Items, []string{"tx-a"})
	if body.Total != 1 {
		t.Errorf("default total = %d, want 1", body.Total)
	}

	for _, query := range []string{"?all=true", "?all=0", "?all=yes"} {
		got := transactionsPage(t, getTransactions(t, h, query, true))
		assertTransactionIDs(t, query, got.Items, []string{"tx-a"})
		if got.Total != 1 {
			t.Errorf("%s total = %d, want 1 (same as default)", query, got.Total)
		}
	}

	all := transactionsPage(t, getTransactions(t, h, "?all=1", true))
	assertTransactionIDs(t, "all=1", all.Items, []string{"tx-o", "tx-b", "tx-a"})
	if all.Total != 3 {
		t.Errorf("all=1 total = %d, want 3", all.Total)
	}

	// The account filter never widens the configured scope.
	scoped := transactionsPage(t, getTransactions(t, h, "?account_id=acc-b1", true))
	assertTransactionIDs(t, "account_id=acc-b1", scoped.Items, []string{})
	if scoped.Total != 0 {
		t.Errorf("account_id of unconfigured account total = %d, want 0", scoped.Total)
	}
	orphan := transactionsPage(t, getTransactions(t, h, "?account_id=acc-orphan", true))
	assertTransactionIDs(t, "account_id=acc-orphan", orphan.Items, []string{})
	bypass := transactionsPage(t, getTransactions(t, h, "?account_id=acc-b1&all=1", true))
	assertTransactionIDs(t, "account_id=acc-b1&all=1", bypass.Items, []string{"tx-b"})

	// No configured items: the default is empty; all=1 still returns the rows.
	none := newTransactionsHandler(database)
	empty := transactionsPage(t, getTransactions(t, none, "", true))
	assertTransactionIDs(t, "no configured items", empty.Items, []string{})
	if empty.Total != 0 {
		t.Errorf("no configured items total = %d, want 0", empty.Total)
	}
	noneAll := transactionsPage(t, getTransactions(t, none, "?all=1", true))
	if noneAll.Total != 3 {
		t.Errorf("no configured items all=1 total = %d, want 3", noneAll.Total)
	}
}

func TestTransactionsEndpointMapsNullsAndAmountsAsStored(t *testing.T) {
	database := newTestDB(t)
	seedAccount(t, database, accountSeed{ID: "acc-a1", ItemID: "item-aaaa", Type: "BANK", Subtype: "CHECKING_ACCOUNT"})
	seedAccount(t, database, accountSeed{ID: "acc-card", ItemID: "item-aaaa", Type: "CREDIT", Subtype: "CREDIT_CARD"})
	// Every optional column empty or NULL, and a stored 0 amount.
	seedTransaction(t, database, txSeed{ID: "tx-null", AccountID: "acc-a1", Date: "2026-12-10", Amount: 0})
	// Bank DEBIT: negative as stored, with a stored 0 in the account currency.
	seedTransaction(t, database, txSeed{
		ID: "tx-bank", AccountID: "acc-a1", Date: "2026-12-11", Type: "DEBIT", Amount: -150.5,
		AmountAccountCurrency: float64(0), InstallmentNumber: 2, TotalInstallments: 3,
		BillID: "fake-bill-1", OwnTransfer: 1, UpdatedAt: "2026-12-18T10:00:00Z",
	})
	// Card DEBIT: positive as stored, with the card dates set.
	seedTransaction(t, database, txSeed{
		ID: "tx-card", AccountID: "acc-card", Date: "2026-12-09", Type: "DEBIT", Amount: 89.9,
		PurchaseDate: "2026-12-08", BillPostDate: "2027-01-03", BillForecastMonth: "2027-01",
	})
	h := newTransactionsHandler(database, "item-aaaa")

	body := transactionsPage(t, getTransactions(t, h, "", true))
	byID := map[string]map[string]any{}
	for _, item := range body.Items {
		byID[item["id"].(string)] = item
	}

	nullKeys := []string{"purchase_date", "bill_post_date", "bill_forecast_month",
		"amount_account_currency", "installment_number", "total_installments", "bill_id", "updated_at"}
	for _, key := range nullKeys {
		if v := byID["tx-null"][key]; v != nil {
			t.Errorf("tx-null %s = %v, want null", key, v)
		}
	}
	if byID["tx-null"]["amount"] != float64(0) {
		t.Errorf("tx-null amount = %v, want 0 (not null)", byID["tx-null"]["amount"])
	}
	if byID["tx-null"]["own_transfer"] != false {
		t.Errorf("tx-null own_transfer = %v, want false", byID["tx-null"]["own_transfer"])
	}

	bank := byID["tx-bank"]
	if bank["amount"] != float64(-150.5) {
		t.Errorf("tx-bank amount = %v, want -150.5 as stored", bank["amount"])
	}
	if bank["amount_account_currency"] != float64(0) {
		t.Errorf("tx-bank amount_account_currency = %v, want 0 (not null)", bank["amount_account_currency"])
	}
	if bank["own_transfer"] != true {
		t.Errorf("tx-bank own_transfer = %v, want true", bank["own_transfer"])
	}
	if bank["installment_number"] != float64(2) || bank["total_installments"] != float64(3) {
		t.Errorf("tx-bank installments = %v/%v, want 2/3", bank["installment_number"], bank["total_installments"])
	}
	if bank["bill_id"] != "fake-bill-1" || bank["updated_at"] != "2026-12-18T10:00:00Z" {
		t.Errorf("tx-bank bill_id/updated_at = %v/%v", bank["bill_id"], bank["updated_at"])
	}

	card := byID["tx-card"]
	if card["amount"] != float64(89.9) {
		t.Errorf("tx-card amount = %v, want 89.9 as stored", card["amount"])
	}
	if card["purchase_date"] != "2026-12-08" || card["bill_post_date"] != "2027-01-03" || card["bill_forecast_month"] != "2027-01" {
		t.Errorf("tx-card dates = %v/%v/%v", card["purchase_date"], card["bill_post_date"], card["bill_forecast_month"])
	}

	raw := rawBody(t, getTransactions(t, h, "", true))
	for _, key := range []string{`"number"`, `"owner"`, `"tax_number"`, `"document"`, `"payer"`, `"receiver"`} {
		if strings.Contains(raw, key) {
			t.Errorf("response has sensitive key %s", key)
		}
	}
}

func rawBody(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

func TestTransactionsEndpointRequiresAuth401(t *testing.T) {
	database := newTestDB(t)
	seedAccount(t, database, accountSeed{ID: "acc-a1", ItemID: "item-aaaa", Type: "BANK", Subtype: "CHECKING_ACCOUNT"})
	seedTransaction(t, database, txSeed{ID: "tx-secret-1", AccountID: "acc-a1", Date: "2026-12-10"})

	rec := getTransactions(t, newTransactionsHandler(database, "item-aaaa"), "", false)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "tx-secret-1") || strings.Contains(rec.Body.String(), "items") {
		t.Fatalf("401 body carries transaction data: %s", rec.Body.String())
	}
}

func TestTransactionsEndpointDatabaseError500(t *testing.T) {
	database := newTestDB(t)
	if _, err := database.Exec(`DROP TABLE transactions`); err != nil {
		t.Fatalf("drop transactions: %v", err)
	}
	rec := getTransactions(t, newTransactionsHandler(database, "item-aaaa"), "", true)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500: %s", rec.Code, rec.Body.String())
	}
	body := mustDecodeJSON[map[string]string](t, rec.Body)
	const want = "could not load transactions"
	if body["detail"] != want {
		t.Fatalf("detail = %q, want %q", body["detail"], want)
	}
	raw := strings.ToLower(rec.Body.String())
	for _, leak := range []string{"sql", "no such", "table", "sqlite"} {
		if strings.Contains(raw, leak) {
			t.Fatalf("response leaks %q: %s", leak, rec.Body.String())
		}
	}
}

// Configured items but no rows: items is [] in the default and all=1
// responses, never null.
func TestTransactionsEndpointEmptyResultIsEmptyArray(t *testing.T) {
	database := newTestDB(t)
	h := newTransactionsHandler(database, "item-aaaa")
	for _, query := range []string{"", "?all=1"} {
		t.Run("query="+query, func(t *testing.T) {
			rec := getTransactions(t, h, query, true)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
			}
			var raw map[string]json.RawMessage
			if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
				t.Fatalf("decode JSON: %v", err)
			}
			if got := string(raw["items"]); got != "[]" {
				t.Fatalf("items = %s, want []", got)
			}
			if got := string(raw["total"]); got != "0" {
				t.Fatalf("total = %s, want 0", got)
			}
		})
	}
}

// Property: a string the validator accepts is exactly a real calendar date in
// YYYY-MM-DD form, so formatting it back gives the same string.
func FuzzTransactionDateAcceptsOnlyRealDates(f *testing.F) {
	for _, seed := range []string{"2026-12-19", "2024-02-29", "2026-02-30", "2026-13-01", "26-01-01", "2026-1-01", "", "２026-12-19"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, v string) {
		if !isTransactionDate(v) {
			return
		}
		parsed, err := time.Parse("2006-01-02", v)
		if err != nil || parsed.Format("2006-01-02") != v {
			t.Fatalf("accepted %q, which is not a real YYYY-MM-DD date", v)
		}
	})
}

// Property: every real calendar date in the 4-digit year range is accepted.
func FuzzTransactionDateAcceptsRealDates(f *testing.F) {
	f.Add(int64(0))
	f.Add(int64(7_000_000)) // a day inside 2026 relative to 1000-01-01
	f.Fuzz(func(t *testing.T, day int64) {
		// 9000 years from 1000-01-01 stay within the four-digit year range.
		const daysIn9000Years = 3_285_000
		offset := int(day % daysIn9000Years)
		if offset < 0 {
			offset += daysIn9000Years
		}
		tm := time.Date(1000, time.January, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, offset)
		s := tm.Format("2006-01-02")
		if !isTransactionDate(s) {
			t.Fatalf("real date %q was rejected", s)
		}
	})
}
