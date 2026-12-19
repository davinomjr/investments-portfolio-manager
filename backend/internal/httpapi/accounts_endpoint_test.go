package httpapi

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/services"
)

// GET /accounts (PR 15). Fake data only; ids and item ids are invented.

// accountSeed is one row of the accounts table. Balance is nil (NULL) or a
// float64; the date text columns store ” when empty, as the sync does.
type accountSeed struct {
	ID, ItemID, Type, Subtype string
	Balance                   any
	BalanceDueDate            string
	BalanceCloseDate          string
	UpdatedAt                 string
	HistoryCompleteAt         any // nil (NULL) or a string
}

func seedAccount(t *testing.T, database *sql.DB, a accountSeed) {
	t.Helper()
	_, err := database.Exec(`INSERT INTO accounts (
		id, item_id, type, subtype, name, marketing_name, currency, balance,
		credit_limit, available_credit_limit, balance_due_date, balance_close_date,
		minimum_payment, updated_at, synced_at, history_complete_at)
		VALUES (?, ?, ?, ?, 'Fake Account', 'Fake Brand', 'BRL', ?,
		NULL, NULL, ?, ?, NULL, ?, '2026-12-18T12:00:00Z', ?)`,
		a.ID, a.ItemID, a.Type, a.Subtype, a.Balance,
		a.BalanceDueDate, a.BalanceCloseDate, a.UpdatedAt, a.HistoryCompleteAt)
	if err != nil {
		t.Fatalf("seed account %s: %v", a.ID, err)
	}
}

// newAccountsHandler builds the router with the given configured item ids.
func newAccountsHandler(database *sql.DB, itemIDs ...string) http.Handler {
	cfg := config.Config{
		DefaultUserID: 1,
		AuthJWTSecret: testJWTSecret,
		AuthJWTExpiry: time.Hour,
		CORSOrigins:   []string{"http://localhost:3000"},
		PluggyItemIDs: itemIDs,
	}
	return New(services.New(database, cfg), cfg)
}

func getAccounts(t *testing.T, h http.Handler, query string, authed bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/accounts"+query, nil)
	if authed {
		addAuthCookie(t, req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// accountItems decodes a 200 response into its items, keeping the JSON
// values generic so nulls and numbers can be checked directly.
func accountItems(t *testing.T, rec *httptest.ResponseRecorder) []map[string]any {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	body := mustDecodeJSON[struct {
		Items []map[string]any `json:"items"`
	}](t, rec.Body)
	return body.Items
}

func accountIDs(items []map[string]any) []string {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item["id"].(string))
	}
	return ids
}

func TestAccountsEndpointDefaultsToConfiguredItems(t *testing.T) {
	database := newTestDB(t)
	seedAccount(t, database, accountSeed{ID: "acc-a1", ItemID: "item-aaaa", Type: "CREDIT", Subtype: "CREDIT_CARD"})
	seedAccount(t, database, accountSeed{ID: "acc-a2", ItemID: "item-aaaa", Type: "BANK", Subtype: "CHECKING_ACCOUNT"})
	seedAccount(t, database, accountSeed{ID: "acc-b1", ItemID: "item-bbbb", Type: "BANK", Subtype: "CHECKING_ACCOUNT"})

	items := accountItems(t, getAccounts(t, newAccountsHandler(database, "item-aaaa"), "", true))
	if got, want := accountIDs(items), []string{"acc-a2", "acc-a1"}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("ids = %v, want %v", got, want)
	}
	for _, item := range items {
		if item["configured"] != true {
			t.Errorf("account %v: configured = %v, want true", item["id"], item["configured"])
		}
		if item["item_id"] != "item-aaaa" {
			t.Errorf("account %v: item_id = %v, want item-aaaa", item["id"], item["item_id"])
		}
	}
}

func TestAccountsEndpointAllIncludesUnconfiguredItems(t *testing.T) {
	database := newTestDB(t)
	seedAccount(t, database, accountSeed{ID: "acc-a1", ItemID: "item-aaaa", Type: "BANK", Subtype: "CHECKING_ACCOUNT"})
	seedAccount(t, database, accountSeed{ID: "acc-b1", ItemID: "item-bbbb", Type: "BANK", Subtype: "CHECKING_ACCOUNT"})
	h := newAccountsHandler(database, "item-aaaa")

	items := accountItems(t, getAccounts(t, h, "?all=1", true))
	if got, want := accountIDs(items), []string{"acc-a1", "acc-b1"}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("all=1 ids = %v, want %v", got, want)
	}
	wantConfigured := map[string]bool{"acc-a1": true, "acc-b1": false}
	for _, item := range items {
		id := item["id"].(string)
		if item["configured"] != wantConfigured[id] {
			t.Errorf("account %s: configured = %v, want %v", id, item["configured"], wantConfigured[id])
		}
	}

	// Anything other than exactly "1" is the default (configured items only).
	for _, query := range []string{"?all=0", "?all=true", "?all=", "?all=yes"} {
		t.Run(query, func(t *testing.T) {
			got := accountIDs(accountItems(t, getAccounts(t, h, query, true)))
			if len(got) != 1 || got[0] != "acc-a1" {
				t.Fatalf("%s ids = %v, want [acc-a1]", query, got)
			}
		})
	}
}

func TestAccountsEndpointNoConfiguredItemsReturnsEmptyList(t *testing.T) {
	database := newTestDB(t)
	seedAccount(t, database, accountSeed{ID: "acc-a1", ItemID: "item-aaaa", Type: "BANK", Subtype: "CHECKING_ACCOUNT"})

	// No configured items and no all: an empty array, not null and not an error.
	rec := getAccounts(t, newAccountsHandler(database), "", true)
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

	// With all=1 the stored account is returned, not configured.
	items := accountItems(t, getAccounts(t, newAccountsHandler(database), "?all=1", true))
	if len(items) != 1 || items[0]["configured"] != false {
		t.Fatalf("all=1 items = %v, want one unconfigured account", items)
	}
}

func TestAccountsEndpointMapsNullsAndDates(t *testing.T) {
	database := newTestDB(t)
	// Every optional column empty or NULL.
	seedAccount(t, database, accountSeed{ID: "acc-null", ItemID: "item-aaaa", Type: "CREDIT", Subtype: "CREDIT_CARD"})
	// A stored 0 balance and every date set.
	seedAccount(t, database, accountSeed{
		ID: "acc-zero", ItemID: "item-aaaa", Type: "BANK", Subtype: "CHECKING_ACCOUNT",
		Balance:           float64(0),
		BalanceDueDate:    "2027-01-10",
		BalanceCloseDate:  "2027-01-03",
		UpdatedAt:         "2026-12-18T10:00:00Z",
		HistoryCompleteAt: "2026-12-01T00:00:00Z",
	})

	items := accountItems(t, getAccounts(t, newAccountsHandler(database, "item-aaaa"), "", true))
	byID := map[string]map[string]any{}
	for _, item := range items {
		byID[item["id"].(string)] = item
	}

	nullKeys := []string{"balance", "credit_limit", "available_credit_limit", "minimum_payment",
		"balance_due_date", "balance_close_date", "updated_at", "history_complete_at"}
	for _, key := range nullKeys {
		if v := byID["acc-null"][key]; v != nil {
			t.Errorf("acc-null %s = %v, want null", key, v)
		}
	}

	zero := byID["acc-zero"]
	if zero["balance"] != float64(0) {
		t.Errorf("acc-zero balance = %v, want 0 (not null)", zero["balance"])
	}
	if zero["balance_due_date"] != "2027-01-10" || zero["balance_close_date"] != "2027-01-03" {
		t.Errorf("acc-zero due/close = %v / %v", zero["balance_due_date"], zero["balance_close_date"])
	}
	if zero["updated_at"] != "2026-12-18T10:00:00Z" {
		t.Errorf("acc-zero updated_at = %v", zero["updated_at"])
	}
	if zero["history_complete_at"] != "2026-12-01T00:00:00Z" {
		t.Errorf("acc-zero history_complete_at = %v", zero["history_complete_at"])
	}
}

func TestAccountsEndpointRequiresAuth401(t *testing.T) {
	database := newTestDB(t)
	seedAccount(t, database, accountSeed{ID: "acc-secret-1", ItemID: "item-aaaa", Type: "BANK", Subtype: "CHECKING_ACCOUNT"})

	rec := getAccounts(t, newAccountsHandler(database, "item-aaaa"), "", false)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "acc-secret-1") || strings.Contains(rec.Body.String(), "items") {
		t.Fatalf("401 body carries account data: %s", rec.Body.String())
	}
}

func TestAccountsEndpointDatabaseError500(t *testing.T) {
	database := newTestDB(t)
	if _, err := database.Exec(`DROP TABLE accounts`); err != nil {
		t.Fatalf("drop accounts: %v", err)
	}
	rec := getAccounts(t, newAccountsHandler(database, "item-aaaa"), "", true)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500: %s", rec.Code, rec.Body.String())
	}
	body := mustDecodeJSON[map[string]string](t, rec.Body)
	const want = "could not load accounts"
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

func TestAccountsEndpointSortOrderAndNoSensitiveFields(t *testing.T) {
	database := newTestDB(t)
	// Inserted out of order; the response must sort by type, subtype, id.
	seedAccount(t, database, accountSeed{ID: "acc-credit", ItemID: "item-aaaa", Type: "CREDIT", Subtype: "CREDIT_CARD"})
	seedAccount(t, database, accountSeed{ID: "acc-savings-z", ItemID: "item-aaaa", Type: "BANK", Subtype: "SAVINGS_ACCOUNT"})
	seedAccount(t, database, accountSeed{ID: "acc-checking", ItemID: "item-aaaa", Type: "BANK", Subtype: "CHECKING_ACCOUNT"})
	seedAccount(t, database, accountSeed{ID: "acc-savings-a", ItemID: "item-aaaa", Type: "BANK", Subtype: "SAVINGS_ACCOUNT"})
	seedAccount(t, database, accountSeed{ID: "acc-no-subtype", ItemID: "item-aaaa", Type: "BANK", Subtype: ""})

	rec := getAccounts(t, newAccountsHandler(database, "item-aaaa"), "", true)
	items := accountItems(t, rec)
	want := []string{"acc-no-subtype", "acc-checking", "acc-savings-a", "acc-savings-z", "acc-credit"}
	if got := accountIDs(items); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("order = %v, want %v", got, want)
	}

	for _, key := range []string{`"number"`, `"owner"`, `"tax_number"`, `"document"`} {
		if strings.Contains(rec.Body.String(), key) {
			t.Errorf("response has sensitive key %s: %s", key, rec.Body.String())
		}
	}
}

// Configured items but no synced rows: items is [] in both the default and
// the all=1 response, never null.
func TestAccountsEndpointEmptyTableReturnsEmptyArray(t *testing.T) {
	database := newTestDB(t)
	h := newAccountsHandler(database, "item-aaaa")
	for _, query := range []string{"", "?all=1"} {
		t.Run("query="+query, func(t *testing.T) {
			rec := getAccounts(t, h, query, true)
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
		})
	}
}

// Two configured items plus one unconfigured item. The default returns only
// the configured items' accounts; all=1 returns all three with the right flags.
func TestAccountsEndpointMultipleConfiguredItems(t *testing.T) {
	database := newTestDB(t)
	seedAccount(t, database, accountSeed{ID: "acc-a1", ItemID: "item-aaaa", Type: "CREDIT", Subtype: "CREDIT_CARD"})
	seedAccount(t, database, accountSeed{ID: "acc-b1", ItemID: "item-bbbb", Type: "BANK", Subtype: "CHECKING_ACCOUNT"})
	seedAccount(t, database, accountSeed{ID: "acc-c1", ItemID: "item-cccc", Type: "BANK", Subtype: "CHECKING_ACCOUNT"})
	h := newAccountsHandler(database, "item-aaaa", "item-bbbb")

	items := accountItems(t, getAccounts(t, h, "", true))
	if got, want := accountIDs(items), []string{"acc-b1", "acc-a1"}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("default ids = %v, want %v", got, want)
	}
	for _, item := range items {
		if item["configured"] != true {
			t.Errorf("default account %v: configured = %v, want true", item["id"], item["configured"])
		}
	}

	items = accountItems(t, getAccounts(t, h, "?all=1", true))
	if got, want := accountIDs(items), []string{"acc-b1", "acc-c1", "acc-a1"}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("all=1 ids = %v, want %v", got, want)
	}
	wantConfigured := map[string]bool{"acc-a1": true, "acc-b1": true, "acc-c1": false}
	for _, item := range items {
		id := item["id"].(string)
		if item["configured"] != wantConfigured[id] {
			t.Errorf("all=1 account %s: configured = %v, want %v", id, item["configured"], wantConfigured[id])
		}
	}
}
