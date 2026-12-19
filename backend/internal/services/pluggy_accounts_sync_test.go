package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

// pluggyAccountsSyncFake serves GET /accounts and GET /identity for the
// accounts-sync tests. It enforces the exact paths and the X-API-KEY header
// (any other path 404s, any other key 403s) and records the requested
// account pages and identity item ids for later assertions.
type pluggyAccountsSyncFake struct {
	mu sync.Mutex

	// accountsStatus, when non-zero, is returned for every /accounts
	// request together with accountsBody.
	accountsStatus int
	accountsBody   string
	// accountsPages maps a 1-based page number to its response body.
	accountsPages map[int]string
	// accountsPageFunc, when set, produces (status, body) for any page; it
	// takes precedence over accountsPages. Used by the page-guard test,
	// whose fake server never stops claiming there are more pages.
	accountsPageFunc func(page int) (int, string)

	identityStatus int
	identityBody   string

	accountPagesRequested []string
	accountItemIDs        []string
	accountsRequestCount  int
	identityItemIDs       []string
}

func (f *pluggyAccountsSyncFake) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-API-KEY") != "k" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	switch r.URL.Path {
	case "/accounts":
		page, err := strconv.Atoi(r.URL.Query().Get("page"))
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		f.accountPagesRequested = append(f.accountPagesRequested, strconv.Itoa(page))
		f.accountItemIDs = append(f.accountItemIDs, r.URL.Query().Get("itemId"))
		f.accountsRequestCount++
		status, body, pageFunc := f.accountsStatus, f.accountsBody, f.accountsPageFunc
		pageBody, hasPage := f.accountsPages[page]
		f.mu.Unlock()
		if pageFunc != nil {
			status, body = pageFunc(page)
		} else if status == 0 {
			if !hasPage {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			status, body = http.StatusOK, pageBody
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	case "/identity":
		f.mu.Lock()
		f.identityItemIDs = append(f.identityItemIDs, r.URL.Query().Get("itemId"))
		status, body := f.identityStatus, f.identityBody
		f.mu.Unlock()
		if status == 0 {
			status = http.StatusOK
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *pluggyAccountsSyncFake) requestedPages() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.accountPagesRequested...)
}

func (f *pluggyAccountsSyncFake) requestedAccountItemIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.accountItemIDs...)
}

func (f *pluggyAccountsSyncFake) requestedIdentityItemIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.identityItemIDs...)
}

func (f *pluggyAccountsSyncFake) totalAccountsRequests() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.accountsRequestCount
}

func newPluggyAccountsSyncFakeServer(t *testing.T, fake *pluggyAccountsSyncFake) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(srv.Close)
	return srv
}

func newAccountsSyncService(t *testing.T, srv *httptest.Server) *Service {
	t.Helper()
	return newTestServiceWithConfig(t, config.Config{
		DefaultUserID:      1,
		PluggyClientID:     "id",
		PluggyClientSecret: "secret",
		PluggyItemIDs:      []string{"item-1"},
		PluggyBaseURL:      srv.URL,
	})
}

type storedSyncedAccount struct {
	ItemID               string
	Type                 string
	Subtype              string
	Name                 string
	MarketingName        string
	Currency             string
	Balance              sql.NullFloat64
	CreditLimit          sql.NullFloat64
	AvailableCreditLimit sql.NullFloat64
	BalanceDueDate       sql.NullString
	BalanceCloseDate     sql.NullString
	MinimumPayment       sql.NullFloat64
	UpdatedAt            sql.NullString
	SyncedAt             string
	HistoryCompleteAt    sql.NullString
}

func loadSyncedAccount(t *testing.T, svc *Service, id string) storedSyncedAccount {
	t.Helper()
	var row storedSyncedAccount
	err := svc.DB.QueryRowContext(context.Background(), `
		SELECT item_id, type, subtype, name, marketing_name, currency,
			balance, credit_limit, available_credit_limit,
			balance_due_date, balance_close_date, minimum_payment,
			updated_at, synced_at, history_complete_at
		FROM accounts WHERE id=?`, id).
		Scan(&row.ItemID, &row.Type, &row.Subtype, &row.Name, &row.MarketingName,
			&row.Currency, &row.Balance, &row.CreditLimit, &row.AvailableCreditLimit,
			&row.BalanceDueDate, &row.BalanceCloseDate, &row.MinimumPayment,
			&row.UpdatedAt, &row.SyncedAt, &row.HistoryCompleteAt)
	if err != nil {
		t.Fatalf("load accounts %s: %v", id, err)
	}
	return row
}

func syncedAccountsCount(t *testing.T, svc *Service) int {
	t.Helper()
	var n int
	if err := svc.DB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM accounts`).Scan(&n); err != nil {
		t.Fatalf("count accounts: %v", err)
	}
	return n
}

func assertOwnDocuments(t *testing.T, got map[string]struct{}, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("own documents=%v, want %v", got, want)
	}
	for _, doc := range want {
		if _, ok := got[doc]; !ok {
			t.Errorf("own documents %v missing %q", got, doc)
		}
	}
}

// accountsSyncTableColumns lists a table's column names via PRAGMA.
func accountsSyncTableColumns(t *testing.T, svc *Service, table string) []string {
	t.Helper()
	rows, err := svc.DB.QueryContext(context.Background(), fmt.Sprintf(`PRAGMA table_info(%s)`, table))
	if err != nil {
		t.Fatalf("pragma table_info(%s): %v", table, err)
	}
	defer rows.Close()
	var columns []string
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull int
		var defaultValue sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &colType, &notNull, &defaultValue, &pk); err != nil {
			t.Fatalf("scan pragma row for %s: %v", table, err)
		}
		columns = append(columns, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("pragma table_info(%s): %v", table, err)
	}
	return columns
}

// accountsSyncTextColumnValues returns every value stored in the table's
// TEXT columns (column names come from PRAGMA, never from a response).
func accountsSyncTextColumnValues(t *testing.T, svc *Service, table string) []string {
	t.Helper()
	rows, err := svc.DB.QueryContext(context.Background(), fmt.Sprintf(`PRAGMA table_info(%s)`, table))
	if err != nil {
		t.Fatalf("pragma table_info(%s): %v", table, err)
	}
	var textColumns []string
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull int
		var defaultValue sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &colType, &notNull, &defaultValue, &pk); err != nil {
			rows.Close()
			t.Fatalf("scan pragma row for %s: %v", table, err)
		}
		if strings.Contains(strings.ToUpper(colType), "TEXT") {
			textColumns = append(textColumns, name)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatalf("pragma table_info(%s): %v", table, err)
	}
	rows.Close()

	values := make([]string, 0)
	for _, col := range textColumns {
		colRows, err := svc.DB.QueryContext(context.Background(), fmt.Sprintf(`SELECT %s FROM %s`, col, table))
		if err != nil {
			t.Fatalf("select %s.%s: %v", table, col, err)
		}
		for colRows.Next() {
			var value sql.NullString
			if err := colRows.Scan(&value); err != nil {
				colRows.Close()
				t.Fatalf("scan %s.%s: %v", table, col, err)
			}
			if value.Valid {
				values = append(values, value.String)
			}
		}
		if err := colRows.Err(); err != nil {
			colRows.Close()
			t.Fatalf("select %s.%s: %v", table, col, err)
		}
		colRows.Close()
	}
	return values
}

func TestAccountsSyncUpsertsAccountsAndPages(t *testing.T) {
	fake := &pluggyAccountsSyncFake{
		accountsPages: map[int]string{
			1: `{"page":1,"total":2,"totalPages":2,"results":[` +
				`{"id":"acc-bank-1","type":"BANK","subtype":"CHECKING_ACCOUNT","name":"Fake Checking","marketingName":"Fake Bank","currencyCode":"BRL","balance":1234.5,"taxNumber":"111.111.111-11","creditData":null,"updatedAt":"2026-12-01T10:00:00Z"}` +
				`]}`,
			2: `{"page":2,"total":2,"totalPages":2,"results":[` +
				`{"id":"acc-credit-1","type":"CREDIT","subtype":"CREDIT_CARD","name":null,"marketingName":null,"currencyCode":"","balance":-200.25,"taxNumber":null,"creditData":{"creditLimit":5000,"availableCreditLimit":4800,"balanceDueDate":"2026-12-10","balanceCloseDate":"2026-12-01","minimumPayment":150.5},"updatedAt":"2026-12-02T11:00:00Z"}` +
				`]}`,
		},
	}
	srv := newPluggyAccountsSyncFakeServer(t, fake)
	svc := newAccountsSyncService(t, srv)
	ctx := context.Background()
	const runAt = "2026-12-18T12:00:00Z"

	docs, err := svc.syncPluggyAccountsForItem(ctx, srv.Client(), "k", "item-1", runAt)
	if err != nil {
		t.Fatalf("syncPluggyAccountsForItem: %v", err)
	}
	assertOwnDocuments(t, docs, "11111111111")

	if got := fake.requestedPages(); len(got) != 2 || got[0] != "1" || got[1] != "2" {
		t.Errorf("requested pages=%v, want [1 2]", got)
	}
	for _, itemID := range fake.requestedAccountItemIDs() {
		if itemID != "item-1" {
			t.Errorf("requested itemId=%q, want item-1", itemID)
		}
	}
	if got := syncedAccountsCount(t, svc); got != 2 {
		t.Fatalf("accounts rows=%d, want 2", got)
	}

	bank := loadSyncedAccount(t, svc, "acc-bank-1")
	if bank.ItemID != "item-1" || bank.Type != "BANK" || bank.Subtype != "CHECKING_ACCOUNT" ||
		bank.Name != "Fake Checking" || bank.MarketingName != "Fake Bank" || bank.Currency != "BRL" {
		t.Errorf("bank row identity columns=%+v", bank)
	}
	if !bank.Balance.Valid || bank.Balance.Float64 != 1234.5 {
		t.Errorf("bank balance=%+v, want valid 1234.5", bank.Balance)
	}
	if bank.CreditLimit.Valid || bank.AvailableCreditLimit.Valid || bank.MinimumPayment.Valid {
		t.Errorf("bank credit numerics must be NULL, got credit_limit=%+v available=%+v minimum=%+v",
			bank.CreditLimit, bank.AvailableCreditLimit, bank.MinimumPayment)
	}
	if bank.BalanceDueDate.String != "" || bank.BalanceCloseDate.String != "" {
		t.Errorf("bank credit dates=%q/%q, want empty (creditData null)", bank.BalanceDueDate.String, bank.BalanceCloseDate.String)
	}
	if !bank.UpdatedAt.Valid || bank.UpdatedAt.String != "2026-12-01T10:00:00Z" {
		t.Errorf("bank updated_at=%+v, want the sent 2026-12-01T10:00:00Z", bank.UpdatedAt)
	}
	if bank.SyncedAt != runAt {
		t.Errorf("bank synced_at=%q, want runAt %q", bank.SyncedAt, runAt)
	}
	if bank.HistoryCompleteAt.Valid {
		t.Errorf("bank history_complete_at=%q, want NULL on a fresh row", bank.HistoryCompleteAt.String)
	}

	credit := loadSyncedAccount(t, svc, "acc-credit-1")
	if credit.Type != "CREDIT" || credit.Subtype != "CREDIT_CARD" {
		t.Errorf("credit type/subtype=%q/%q, want CREDIT/CREDIT_CARD", credit.Type, credit.Subtype)
	}
	if credit.Name != "" || credit.MarketingName != "" {
		t.Errorf("credit JSON-null name/marketingName stored as %q/%q, want ''/''", credit.Name, credit.MarketingName)
	}
	if credit.Currency != "BRL" {
		t.Errorf("credit currency=%q, want BRL default for an empty currencyCode", credit.Currency)
	}
	if !credit.Balance.Valid || credit.Balance.Float64 != -200.25 {
		t.Errorf("credit balance=%+v, want valid -200.25", credit.Balance)
	}
	if !credit.CreditLimit.Valid || credit.CreditLimit.Float64 != 5000 ||
		!credit.AvailableCreditLimit.Valid || credit.AvailableCreditLimit.Float64 != 4800 ||
		!credit.MinimumPayment.Valid || credit.MinimumPayment.Float64 != 150.5 {
		t.Errorf("credit mapped numerics=%+v/%+v/%+v, want 5000/4800/150.5 from creditData",
			credit.CreditLimit, credit.AvailableCreditLimit, credit.MinimumPayment)
	}
	if !credit.BalanceDueDate.Valid || credit.BalanceDueDate.String != "2026-12-10" ||
		!credit.BalanceCloseDate.Valid || credit.BalanceCloseDate.String != "2026-12-01" {
		t.Errorf("credit dates=%+v/%+v, want stored as sent 2026-12-10/2026-12-01",
			credit.BalanceDueDate, credit.BalanceCloseDate)
	}
	if !credit.UpdatedAt.Valid || credit.UpdatedAt.String != "2026-12-02T11:00:00Z" {
		t.Errorf("credit updated_at=%+v, want the sent 2026-12-02T11:00:00Z", credit.UpdatedAt)
	}
	if credit.SyncedAt != runAt {
		t.Errorf("credit synced_at=%q, want runAt %q", credit.SyncedAt, runAt)
	}

	// A second sync of the same item updates rows in place.
	if _, err := svc.syncPluggyAccountsForItem(ctx, srv.Client(), "k", "item-1", runAt); err != nil {
		t.Fatalf("second syncPluggyAccountsForItem: %v", err)
	}
	if got := syncedAccountsCount(t, svc); got != 2 {
		t.Errorf("accounts rows=%d after second sync, want 2", got)
	}
}

func TestAccountsSyncKeepsHistoryCompleteAt(t *testing.T) {
	fake := &pluggyAccountsSyncFake{
		accountsPages: map[int]string{
			1: `{"page":1,"total":1,"totalPages":1,"results":[` +
				`{"id":"acc-bank-1","type":"BANK","subtype":"CHECKING_ACCOUNT","name":"Fake Checking","marketingName":"Fake Bank","currencyCode":"BRL","balance":100,"taxNumber":"111.111.111-11","creditData":null,"updatedAt":"2026-12-01T10:00:00Z"}` +
				`]}`,
		},
	}
	srv := newPluggyAccountsSyncFakeServer(t, fake)
	svc := newAccountsSyncService(t, srv)
	ctx := context.Background()

	if _, err := svc.syncPluggyAccountsForItem(ctx, srv.Client(), "k", "item-1", "2026-12-18T12:00:00Z"); err != nil {
		t.Fatalf("first syncPluggyAccountsForItem: %v", err)
	}
	const historyCompleteAt = "2026-12-01T00:00:00Z"
	if _, err := svc.DB.ExecContext(ctx, `UPDATE accounts SET history_complete_at=? WHERE id='acc-bank-1'`, historyCompleteAt); err != nil {
		t.Fatalf("set history_complete_at: %v", err)
	}

	// Re-sync the same account with a later run stamp: every other column
	// is rewritten, history_complete_at must survive untouched.
	const runAt2 = "2026-12-19T12:00:00Z"
	if _, err := svc.syncPluggyAccountsForItem(ctx, srv.Client(), "k", "item-1", runAt2); err != nil {
		t.Fatalf("second syncPluggyAccountsForItem: %v", err)
	}
	row := loadSyncedAccount(t, svc, "acc-bank-1")
	if !row.HistoryCompleteAt.Valid || row.HistoryCompleteAt.String != historyCompleteAt {
		t.Errorf("history_complete_at=%+v, want unchanged %q after re-sync", row.HistoryCompleteAt, historyCompleteAt)
	}
	if row.SyncedAt != runAt2 {
		t.Errorf("synced_at=%q, want %q (proves the upsert ran)", row.SyncedAt, runAt2)
	}
}

func TestAccountsSyncStoresNoDocumentsOrNumbers(t *testing.T) {
	fake := &pluggyAccountsSyncFake{
		accountsPages: map[int]string{
			1: `{"page":1,"total":1,"totalPages":1,"results":[` +
				`{"id":"acc-bank-1","type":"BANK","subtype":"CHECKING_ACCOUNT","name":"Fake Checking","marketingName":"Fake Bank","currencyCode":"BRL","balance":100,"number":"98765-4","owner":"Fake Owner Person","taxNumber":"111.111.111-11","creditData":null,"updatedAt":"2026-12-01T10:00:00Z"}` +
				`]}`,
		},
	}
	srv := newPluggyAccountsSyncFakeServer(t, fake)
	svc := newAccountsSyncService(t, srv)
	ctx := context.Background()

	if _, err := svc.syncPluggyAccountsForItem(ctx, srv.Client(), "k", "item-1", "2026-12-18T12:00:00Z"); err != nil {
		t.Fatalf("syncPluggyAccountsForItem: %v", err)
	}
	// Give pluggy_items a row too, so its text columns are scanned with
	// content rather than vacuously.
	if _, err := svc.DB.ExecContext(ctx, `
		INSERT INTO pluggy_items(item_id, connector_name, status, execution_status, checked_at)
		VALUES ('item-1', 'Fake Connector', 'UPDATED', 'SUCCESS', '2026-12-18T12:00:00Z')`); err != nil {
		t.Fatalf("seed pluggy_items row: %v", err)
	}

	forbidden := []string{"98765-4", "987654", "Fake Owner Person", "111.111.111-11", "11111111111"}
	for _, table := range []string{"accounts", "pluggy_items"} {
		values := accountsSyncTextColumnValues(t, svc, table)
		if len(values) == 0 {
			t.Fatalf("scanned no text values in %s; the scan would be vacuous", table)
		}
		for _, value := range values {
			for _, secret := range forbidden {
				if strings.Contains(value, secret) {
					t.Errorf("%s text value %q contains forbidden %q", table, value, secret)
				}
			}
		}
		for _, column := range accountsSyncTableColumns(t, svc, table) {
			switch strings.ToLower(column) {
			case "number", "owner", "taxnumber", "tax_number", "document", "document_number", "cpf", "cnpj":
				t.Errorf("%s has forbidden column %q", table, column)
			}
		}
	}
}

func TestAccountsSyncCollectsOwnDocuments(t *testing.T) {
	bank := func(id, taxNumber string) string {
		return fmt.Sprintf(`{"id":%q,"type":"BANK","subtype":"CHECKING_ACCOUNT","name":"Fake Checking","marketingName":"Fake Bank","currencyCode":"BRL","balance":100,"taxNumber":%s,"creditData":null,"updatedAt":"2026-12-01T10:00:00Z"}`,
			id, taxNumber)
	}
	credit := func(id, taxNumber string) string {
		return fmt.Sprintf(`{"id":%q,"type":"CREDIT","subtype":"CREDIT_CARD","name":"Fake Card","marketingName":"Fake Card","currencyCode":"BRL","balance":-50,"taxNumber":%s,"creditData":{"creditLimit":1000,"availableCreditLimit":900,"balanceDueDate":"2026-12-10","balanceCloseDate":"2026-12-01","minimumPayment":100},"updatedAt":"2026-12-02T11:00:00Z"}`,
			id, taxNumber)
	}
	results := strings.Join([]string{
		bank("acc-bank-keep-formatted", `"111.111.111-11"`),
		bank("acc-bank-keep-digits", `"22222222222"`),
		bank("acc-bank-cnpj", `"12.345.678/0001-99"`),
		bank("acc-bank-masked", `"***.111.111-**"`),
		bank("acc-bank-masked-11-digits", `"***11111111111"`),
		bank("acc-bank-null-tax", `null`),
		credit("acc-credit-null-tax", `null`),
		credit("acc-credit-with-tax", `"333.333.333-33"`),
	}, ",")
	fake := &pluggyAccountsSyncFake{
		accountsPages: map[int]string{
			1: `{"page":1,"total":8,"totalPages":1,"results":[` + results + `]}`,
		},
	}
	srv := newPluggyAccountsSyncFakeServer(t, fake)
	svc := newAccountsSyncService(t, srv)

	docs, err := svc.syncPluggyAccountsForItem(context.Background(), srv.Client(), "k", "item-1", "2026-12-18T12:00:00Z")
	if err != nil {
		t.Fatalf("syncPluggyAccountsForItem: %v", err)
	}
	assertOwnDocuments(t, docs, "11111111111", "22222222222")
	for _, dropped := range []string{"12345678000199", "111111111", "33333333333"} {
		if _, ok := docs[dropped]; ok {
			t.Errorf("own documents contain dropped %q: %v", dropped, docs)
		}
	}
	if got := syncedAccountsCount(t, svc); got != 8 {
		t.Errorf("accounts rows=%d, want 8 (documents are memory-builders only)", got)
	}
}

func TestAccountsSyncErrorsHaveNoBody(t *testing.T) {
	fake := &pluggyAccountsSyncFake{
		accountsStatus: http.StatusInternalServerError,
		accountsBody:   `{"cpf":"111.111.111-11","host":"secret-host-marker.example","detail":"fake secret body"}`,
	}
	srv := newPluggyAccountsSyncFakeServer(t, fake)
	svc := newAccountsSyncService(t, srv)
	host := strings.TrimPrefix(srv.URL, "http://")

	docs, err := svc.syncPluggyAccountsForItem(context.Background(), srv.Client(), "k", "item-1", "2026-12-18T12:00:00Z")
	if err == nil {
		t.Fatal("want an error when /accounts returns 500")
	}
	if len(docs) != 0 {
		t.Errorf("own documents=%v, want empty on failure", docs)
	}
	if want := "GET /accounts: status 500"; err.Error() != want {
		t.Errorf("error=%q, want endpoint+status only %q", err.Error(), want)
	}
	for _, leaked := range []string{"111.111.111-11", "11111111111", "secret-host-marker.example", "fake secret body", host} {
		if strings.Contains(err.Error(), leaked) {
			t.Errorf("error %q leaks %q from the response", err.Error(), leaked)
		}
	}
	if got := syncedAccountsCount(t, svc); got != 0 {
		t.Errorf("accounts rows=%d, want 0 (nothing upserted on failure)", got)
	}
}

func TestAccountsIdentityFallback(t *testing.T) {
	cases := []struct {
		name string
		body string
		want []string
	}{
		{"formatted cpf", `{"document":"222.222.222-22"}`, []string{"22222222222"}},
		{"cnpj is dropped", `{"document":"12.345.678/0001-99"}`, nil},
		{"masked is dropped", `{"document":"***.222.222-**"}`, nil},
		{"null document", `{"document":null}`, nil},
		{"missing document", `{}`, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fake := &pluggyAccountsSyncFake{
				identityStatus: http.StatusOK,
				identityBody:   c.body,
			}
			srv := newPluggyAccountsSyncFakeServer(t, fake)
			svc := newAccountsSyncService(t, srv)

			docs, err := svc.pluggyIdentityOwnDocuments(context.Background(), srv.Client(), "k", "item-1")
			if err != nil {
				t.Fatalf("pluggyIdentityOwnDocuments: %v", err)
			}
			assertOwnDocuments(t, docs, c.want...)
			if got := fake.requestedIdentityItemIDs(); len(got) != 1 || got[0] != "item-1" {
				t.Errorf("identity itemIds=%v, want [item-1]", got)
			}
		})
	}
}

// pluggyIdentityOwnDocuments documents that a failure of /identity alone is
// not a job failure: it returns a nil set plus a safe error the caller can
// ignore and proceed with an empty own-document set. This test pins that
// contract — the caller-facing result is empty documents, and the error is
// endpoint+status only, with no body text.
func TestAccountsIdentityFailureTolerated(t *testing.T) {
	fake := &pluggyAccountsSyncFake{
		identityStatus: http.StatusInternalServerError,
		identityBody:   `{"cpf":"111.111.111-11","host":"secret-host-marker.example","detail":"fake secret body"}`,
	}
	srv := newPluggyAccountsSyncFakeServer(t, fake)
	svc := newAccountsSyncService(t, srv)
	host := strings.TrimPrefix(srv.URL, "http://")

	docs, err := svc.pluggyIdentityOwnDocuments(context.Background(), srv.Client(), "k", "item-1")
	if len(docs) != 0 {
		t.Errorf("own documents=%v, want the tolerated empty result on /identity failure", docs)
	}
	if err == nil {
		t.Fatal("want the documented ignorable error on /identity failure")
	}
	if want := "GET /identity: status 500"; err.Error() != want {
		t.Errorf("error=%q, want endpoint+status only %q", err.Error(), want)
	}
	for _, leaked := range []string{"111.111.111-11", "11111111111", "secret-host-marker.example", "fake secret body", host} {
		if strings.Contains(err.Error(), leaked) {
			t.Errorf("error %q leaks %q from the response", err.Error(), leaked)
		}
	}
	if got := syncedAccountsCount(t, svc); got != 0 {
		t.Errorf("accounts rows=%d, want 0 (identity writes nothing)", got)
	}
	if got := storedPluggyItemCount(t, svc); got != 0 {
		t.Errorf("pluggy_items rows=%d, want 0 (identity writes nothing)", got)
	}
}

func TestAccountsSyncPageGuard(t *testing.T) {
	fake := &pluggyAccountsSyncFake{
		accountsPageFunc: func(page int) (int, string) {
			return http.StatusOK, fmt.Sprintf(
				`{"page":%d,"total":10000,"totalPages":10000,"results":[{"id":"acc-guard-%d","type":"BANK","subtype":"CHECKING_ACCOUNT","name":"Fake Checking","marketingName":"Fake Bank","currencyCode":"BRL","balance":100,"taxNumber":null,"creditData":null,"updatedAt":"2026-12-01T10:00:00Z"}]}`,
				page, page)
		},
	}
	srv := newPluggyAccountsSyncFakeServer(t, fake)
	svc := newAccountsSyncService(t, srv)

	docs, err := svc.syncPluggyAccountsForItem(context.Background(), srv.Client(), "k", "item-1", "2026-12-18T12:00:00Z")
	if err == nil {
		t.Fatal("want an error when /accounts always claims more than 100 pages")
	}
	if want := "GET /accounts: too many pages"; err.Error() != want {
		t.Errorf("error=%q, want %q", err.Error(), want)
	}
	if len(docs) != 0 {
		t.Errorf("own documents=%v, want empty when the guard trips", docs)
	}
	if got := fake.totalAccountsRequests(); got != 100 {
		t.Errorf("/accounts requests=%d, want the guard to stop after 100 pages", got)
	}
	if got := syncedAccountsCount(t, svc); got != 0 {
		t.Errorf("accounts rows=%d, want 0 (no upsert when paging never completes)", got)
	}
}

// digitsOnlyCPF must hold for every input: it accepts exactly the strings
// whose ASCII digits are an 11-digit CPF and which carry no mask, and
// returns "" otherwise.
func FuzzDigitsOnlyCPF(f *testing.F) {
	for _, seed := range []string{
		"111.111.111-11",
		"22222222222",
		"12.345.678/0001-99",
		"***.111.111-**",
		"***11111111111",
		"",
		"abc",
		"1111111111",
		"111111111111",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		digits, ok := digitsOnlyCPF(value)
		if !ok {
			if digits != "" {
				t.Errorf("digitsOnlyCPF(%q) = %q, false; want empty digits on rejection", value, digits)
			}
			return
		}
		if len(digits) != 11 {
			t.Errorf("digitsOnlyCPF(%q) = %q, true; want exactly 11 digits", value, digits)
		}
		for _, r := range digits {
			if r < '0' || r > '9' {
				t.Errorf("digitsOnlyCPF(%q) = %q contains non-digit %q", value, digits, r)
			}
		}
		if strings.Contains(value, "*") {
			t.Errorf("digitsOnlyCPF(%q) accepted a masked value as %q", value, digits)
		}
		var want strings.Builder
		for _, r := range value {
			if r >= '0' && r <= '9' {
				want.WriteRune(r)
			}
		}
		if digits != want.String() {
			t.Errorf("digitsOnlyCPF(%q) = %q, want the input's digits %q", value, digits, want.String())
		}
	})
}

func TestAccountsSyncSkipsAccountWithoutID(t *testing.T) {
	fake := &pluggyAccountsSyncFake{
		accountsPages: map[int]string{
			1: `{"page":1,"total":2,"totalPages":1,"results":[` +
				`{"id":"","type":"BANK","subtype":"CHECKING_ACCOUNT","name":"Idless Fake","marketingName":"Fake Bank","currencyCode":"BRL","balance":999,"taxNumber":null,"creditData":null,"updatedAt":"2026-12-01T10:00:00Z"},` +
				`{"id":"acc-bank-1","type":"BANK","subtype":"CHECKING_ACCOUNT","name":"Fake Checking","marketingName":"Fake Bank","currencyCode":"BRL","balance":100,"taxNumber":null,"creditData":null,"updatedAt":"2026-12-01T10:00:00Z"}` +
				`]}`,
		},
	}
	srv := newPluggyAccountsSyncFakeServer(t, fake)
	svc := newAccountsSyncService(t, srv)
	ctx := context.Background()

	if _, err := svc.syncPluggyAccountsForItem(ctx, srv.Client(), "k", "item-1", "2026-12-18T12:00:00Z"); err != nil {
		t.Fatalf("syncPluggyAccountsForItem with an id-less account: %v", err)
	}
	if got := syncedAccountsCount(t, svc); got != 1 {
		t.Fatalf("accounts rows=%d, want 1 (the id-less account is skipped)", got)
	}
	row := loadSyncedAccount(t, svc, "acc-bank-1")
	if row.Name != "Fake Checking" {
		t.Errorf("stored account name=%q, want Fake Checking (the identified account was synced)", row.Name)
	}
	var idless int
	if err := svc.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM accounts WHERE id=''`).Scan(&idless); err != nil {
		t.Fatalf("count id-less accounts: %v", err)
	}
	if idless != 0 {
		t.Errorf("accounts with empty id=%d, want 0", idless)
	}
}

func TestAccountsSyncSecondPageFailureWritesNothing(t *testing.T) {
	const page1 = `{"page":1,"total":2,"totalPages":2,"results":[` +
		`{"id":"acc-bank-1","type":"BANK","subtype":"CHECKING_ACCOUNT","name":"Fake Checking","marketingName":"Fake Bank","currencyCode":"BRL","balance":100,"taxNumber":"111.111.111-11","creditData":null,"updatedAt":"2026-12-01T10:00:00Z"}` +
		`]}`
	fake := &pluggyAccountsSyncFake{
		accountsPageFunc: func(page int) (int, string) {
			if page == 1 {
				return http.StatusOK, page1
			}
			return http.StatusInternalServerError, `{"cpf":"111.111.111-11","detail":"fake secret body"}`
		},
	}
	srv := newPluggyAccountsSyncFakeServer(t, fake)
	svc := newAccountsSyncService(t, srv)
	host := strings.TrimPrefix(srv.URL, "http://")

	docs, err := svc.syncPluggyAccountsForItem(context.Background(), srv.Client(), "k", "item-1", "2026-12-18T12:00:00Z")
	if err == nil {
		t.Fatal("want an error when page 2 of /accounts returns 500")
	}
	if want := "GET /accounts: status 500"; err.Error() != want {
		t.Errorf("error=%q, want endpoint+status only %q", err.Error(), want)
	}
	for _, leaked := range []string{"111.111.111-11", "11111111111", "fake secret body", host} {
		if strings.Contains(err.Error(), leaked) {
			t.Errorf("error %q leaks %q from the response", err.Error(), leaked)
		}
	}
	if len(docs) != 0 {
		t.Errorf("own documents=%v, want empty on failure", docs)
	}
	if got := fake.requestedPages(); len(got) != 2 || got[0] != "1" || got[1] != "2" {
		t.Errorf("requested pages=%v, want [1 2]", got)
	}
	if got := syncedAccountsCount(t, svc); got != 0 {
		t.Errorf("accounts rows=%d, want 0 (page 1 must not be written when page 2 fails)", got)
	}
}

func TestAccountsSyncInvalidJSONHasNoBody(t *testing.T) {
	t.Run("accounts", func(t *testing.T) {
		fake := &pluggyAccountsSyncFake{
			accountsPages: map[int]string{1: "not json"},
		}
		srv := newPluggyAccountsSyncFakeServer(t, fake)
		svc := newAccountsSyncService(t, srv)
		host := strings.TrimPrefix(srv.URL, "http://")

		docs, err := svc.syncPluggyAccountsForItem(context.Background(), srv.Client(), "k", "item-1", "2026-12-18T12:00:00Z")
		if err == nil {
			t.Fatal("want an error when /accounts returns invalid JSON")
		}
		if want := "GET /accounts: invalid response"; err.Error() != want {
			t.Errorf("error=%q, want fixed text %q", err.Error(), want)
		}
		if strings.Contains(err.Error(), "not json") || strings.Contains(err.Error(), host) {
			t.Errorf("error %q leaks the response body or the URL host", err.Error())
		}
		if len(docs) != 0 {
			t.Errorf("own documents=%v, want empty on failure", docs)
		}
		if got := syncedAccountsCount(t, svc); got != 0 {
			t.Errorf("accounts rows=%d, want 0", got)
		}
	})

	t.Run("identity", func(t *testing.T) {
		fake := &pluggyAccountsSyncFake{
			identityStatus: http.StatusOK,
			identityBody:   "not json",
		}
		srv := newPluggyAccountsSyncFakeServer(t, fake)
		svc := newAccountsSyncService(t, srv)
		host := strings.TrimPrefix(srv.URL, "http://")

		docs, err := svc.pluggyIdentityOwnDocuments(context.Background(), srv.Client(), "k", "item-1")
		if err == nil {
			t.Fatal("want an error when /identity returns invalid JSON")
		}
		if want := "GET /identity: invalid response"; err.Error() != want {
			t.Errorf("error=%q, want fixed text %q", err.Error(), want)
		}
		if strings.Contains(err.Error(), "not json") || strings.Contains(err.Error(), host) {
			t.Errorf("error %q leaks the response body or the URL host", err.Error())
		}
		if len(docs) != 0 {
			t.Errorf("own documents=%v, want empty on failure", docs)
		}
	})
}

func TestAccountsSyncUpsertFailureIsSentinel(t *testing.T) {
	fake := &pluggyAccountsSyncFake{
		accountsPages: map[int]string{
			1: `{"page":1,"total":1,"totalPages":1,"results":[` +
				`{"id":"acc-bank-1","type":"BANK","subtype":"CHECKING_ACCOUNT","name":"Fake Checking","marketingName":"Fake Bank","currencyCode":"BRL","balance":100,"taxNumber":"111.111.111-11","creditData":null,"updatedAt":"2026-12-01T10:00:00Z"}` +
				`]}`,
		},
	}
	srv := newPluggyAccountsSyncFakeServer(t, fake)
	svc := newAccountsSyncService(t, srv)
	ctx := context.Background()
	host := strings.TrimPrefix(srv.URL, "http://")

	if _, err := svc.DB.ExecContext(ctx, `DROP TABLE accounts`); err != nil {
		t.Fatalf("drop accounts: %v", err)
	}
	docs, err := svc.syncPluggyAccountsForItem(ctx, srv.Client(), "k", "item-1", "2026-12-18T12:00:00Z")
	if err == nil {
		t.Fatal("want an error when the accounts upsert fails")
	}
	if !errors.Is(err, errPluggyAccountsUpsert) {
		t.Errorf("error %v does not wrap errPluggyAccountsUpsert (want distinct from an API failure)", err)
	}
	if want := "accounts upsert failed"; err.Error() != want {
		t.Errorf("error=%q, want the sentinel text %q only", err.Error(), want)
	}
	for _, leaked := range []string{"no such table", "sqlite", "DROP", host, "111.111.111-11", "11111111111"} {
		if strings.Contains(err.Error(), leaked) {
			t.Errorf("error %q leaks driver/body text %q", err.Error(), leaked)
		}
	}
	if len(docs) != 0 {
		t.Errorf("own documents=%v, want empty on upsert failure", docs)
	}
}
