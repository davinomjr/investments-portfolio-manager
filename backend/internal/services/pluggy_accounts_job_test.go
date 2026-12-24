package services

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
)

// Accounts job tests. Fake data only: documents such as
// 111.111.111-11, fake names and fake ids. The fake Pluggy below serves
// every endpoint the job calls and records the requests it received; no
// real Pluggy is ever called.

const (
	accJobItemA = "item-aaaa-ab12"
	accJobItemB = "item-bbbb-cd34"
	accJobBankA = "acc-bank-a-ba01"
	accJobCardA = "acc-card-a-ca01"
	accJobBankB = "acc-bank-b-bb02"
	accJobCardB = "acc-card-b-cb02"
	accJobCPF   = "111.111.111-11"
	// accJobDescription has no digits, so the mapping leaves it as sent.
	accJobDescription = "PIX RECEBIDO ***.***.***-**"
)

var accJobClockStart = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

// accountsJobFake serves the Pluggy endpoints used by the accounts job. The
// configuration maps are set through configure (under the lock). Unset
// statuses default to 200; a missing path, cursor or account answers 404.
type accountsJobFake struct {
	mu sync.Mutex

	authStatus int
	authBody   string

	itemBody map[string]string
	// itemStatus overrides the /items/{id} status (0 → 200).
	itemStatus map[string]int

	accountsBody map[string]string
	// accountsPages, when set for an item, replaces accountsBody: it maps
	// the page query value ("1", "2", ...) to that page's body.
	accountsPages map[string]map[string]string
	// accountsStatus overrides the /accounts status per item (0 → 200).
	accountsStatus map[string]int
	// onAccounts, when set, runs before the /accounts answer of an item. It
	// returns true when it has already dealt with the request, so the
	// handler writes nothing more.
	onAccounts func(itemID string, r *http.Request) bool

	identityStatus int
	identityBody   string

	// txPages maps accountID → cursor ("" is the first page) → body.
	txPages map[string]map[string]string
	// txStatus overrides a transactions page status (0 → 200).
	txStatus map[string]map[string]int

	billsBody   map[string]string
	billsStatus map[string]int

	requests []string
}

func newAccountsJobFake() *accountsJobFake {
	return &accountsJobFake{
		authStatus:     http.StatusOK,
		authBody:       `{"apiKey":"k"}`,
		itemBody:       map[string]string{},
		itemStatus:     map[string]int{},
		accountsBody:   map[string]string{},
		accountsPages:  map[string]map[string]string{},
		accountsStatus: map[string]int{},
		identityStatus: http.StatusOK,
		identityBody:   `{"document":null}`,
		txPages:        map[string]map[string]string{},
		txStatus:       map[string]map[string]int{},
		billsBody:      map[string]string{},
		billsStatus:    map[string]int{},
	}
}

// configure runs fn under the fake's lock, so a test can change the fake
// between runs without racing the server goroutines.
func (f *accountsJobFake) configure(fn func(f *accountsJobFake)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func (f *accountsJobFake) record(entry string) {
	f.requests = append(f.requests, entry)
}

// recorded returns a copy of the request log.
func (f *accountsJobFake) recorded() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...)
}

func accountsJobWrite(w http.ResponseWriter, code int, body string) {
	if code == 0 {
		code = http.StatusOK
	}
	w.WriteHeader(code)
	_, _ = w.Write([]byte(body))
}

func (f *accountsJobFake) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/auth" {
		f.mu.Lock()
		code, body := f.authStatus, f.authBody
		f.mu.Unlock()
		accountsJobWrite(w, code, body)
		return
	}
	if r.Header.Get("X-API-KEY") != "k" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	query := r.URL.Query()
	switch {
	case strings.HasPrefix(r.URL.Path, "/items/"):
		id := strings.TrimPrefix(r.URL.Path, "/items/")
		f.mu.Lock()
		f.record("items:" + id)
		code, body, ok := f.itemStatus[id], f.itemBody[id], f.itemBody[id] != ""
		f.mu.Unlock()
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		accountsJobWrite(w, code, body)
	case r.URL.Path == "/accounts":
		itemID := query.Get("itemId")
		f.mu.Lock()
		f.record("accounts:" + itemID)
		hook := f.onAccounts
		f.mu.Unlock()
		if hook != nil && hook(itemID, r) {
			return
		}
		f.mu.Lock()
		code, body, ok := f.accountsStatus[itemID], f.accountsBody[itemID], f.accountsBody[itemID] != ""
		if pages, paged := f.accountsPages[itemID]; paged {
			body, ok = pages[query.Get("page")]
		}
		f.mu.Unlock()
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		accountsJobWrite(w, code, body)
	case r.URL.Path == "/identity":
		f.mu.Lock()
		f.record("identity:" + query.Get("itemId"))
		code, body := f.identityStatus, f.identityBody
		f.mu.Unlock()
		accountsJobWrite(w, code, body)
	case r.URL.Path == "/v2/transactions":
		accountID, cursor := query.Get("accountId"), query.Get("cursor")
		f.mu.Lock()
		f.record("tx:" + accountID + ":" + cursor)
		f.record("txfrom:" + accountID + ":" + query.Get("dateFrom"))
		body, ok := f.txPages[accountID][cursor]
		code := f.txStatus[accountID][cursor]
		f.mu.Unlock()
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		accountsJobWrite(w, code, body)
	case r.URL.Path == "/bills":
		accountID := query.Get("accountId")
		f.mu.Lock()
		f.record("bills:" + accountID)
		code, body, ok := f.billsStatus[accountID], f.billsBody[accountID], f.billsBody[accountID] != ""
		f.mu.Unlock()
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		accountsJobWrite(w, code, body)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// accountsJobEnv is one fake Pluggy, one temp DB and a Service configured
// for the given items. The clock is env.clock; tests move it between runs.
type accountsJobEnv struct {
	t     *testing.T
	svc   *Service
	fake  *accountsJobFake
	clock time.Time
}

func newAccountsJobEnv(t *testing.T, items ...string) *accountsJobEnv {
	t.Helper()
	fake := newAccountsJobFake()
	srv := httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(srv.Close)
	svc := newTestServiceWithConfig(t, config.Config{
		DefaultUserID:      1,
		PluggyClientID:     "id",
		PluggyClientSecret: "secret",
		PluggyItemIDs:      items,
		PluggyBaseURL:      srv.URL,
	})
	env := &accountsJobEnv{t: t, svc: svc, fake: fake, clock: accJobClockStart}
	svc.now = func() time.Time { return env.clock }
	return env
}

type accountsJobOutcome struct {
	status string
	detail string
	err    error
}

// run creates the job row, runs the job with ctx and loads the row back.
func (e *accountsJobEnv) run(ctx context.Context) accountsJobOutcome {
	e.t.Helper()
	jobID, _, err := e.svc.createJob(context.Background(), "pluggy_accounts", "running", "started")
	if err != nil {
		e.t.Fatalf("create job row: %v", err)
	}
	out := accountsJobOutcome{err: e.svc.runPluggyAccountsJob(ctx, jobID)}
	if err := e.svc.DB.QueryRowContext(context.Background(), `SELECT status, COALESCE(detail,'') FROM import_jobs WHERE id=?`, jobID).Scan(&out.status, &out.detail); err != nil {
		e.t.Fatalf("load job %d: %v", jobID, err)
	}
	return out
}

func (e *accountsJobEnv) runJob() accountsJobOutcome {
	e.t.Helper()
	return e.run(context.Background())
}

func (e *accountsJobEnv) count(query string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.svc.DB.QueryRowContext(context.Background(), query, args...).Scan(&n); err != nil {
		e.t.Fatalf("count %q: %v", query, err)
	}
	return n
}

func (e *accountsJobEnv) exists(table, id string) bool {
	e.t.Helper()
	return e.count(fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE id = ?`, table), id) > 0
}

func (e *accountsJobEnv) accountHistory(id string) (valid bool) {
	e.t.Helper()
	_, valid, exists := txWindowHistoryCompleteAt(e.t, e.svc, id)
	if !exists {
		e.t.Fatalf("accounts row %s missing", id)
	}
	return valid
}

func (e *accountsJobEnv) ownTransfer(txID string) int {
	e.t.Helper()
	return e.count(`SELECT own_transfer FROM transactions WHERE id = ?`, txID)
}

// seedTx stores a transaction row before the run, for the
// PENDING cleanup and own_transfer tests.
func (e *accountsJobEnv) seedTx(id, accountID, date, status, syncedAt string, ownTransfer int) {
	e.t.Helper()
	_, err := e.svc.DB.ExecContext(context.Background(), `
		INSERT INTO transactions(id, account_id, date, amount, type, status, synced_at, own_transfer)
		VALUES(?, ?, ?, -10, 'DEBIT', ?, ?, ?)`, id, accountID, date, status, syncedAt, ownTransfer)
	if err != nil {
		e.t.Fatalf("seed transaction %s: %v", id, err)
	}
}

// ---- fake Pluggy payloads (fake data only) ----

func accountsJobItemJSON(id, status string) string {
	return fmt.Sprintf(`{"id":%q,"status":%q,"executionStatus":"SUCCESS","lastUpdatedAt":"2026-12-01T10:00:00Z","consentExpiresAt":null,"nextAutoSyncAt":"2026-12-02T10:00:00Z","connector":{"name":"Fake Connector"}}`, id, status)
}

// accountsJobPage wraps account JSON objects in one /accounts page.
func accountsJobPage(results ...string) string {
	return fmt.Sprintf(`{"page":1,"total":%d,"totalPages":1,"results":[%s]}`, len(results), strings.Join(results, ","))
}

func accountsJobBankJSON(id, taxNumber string) string {
	return fmt.Sprintf(`{"id":%q,"type":"BANK","subtype":"CHECKING_ACCOUNT","name":"Conta Fake","marketingName":"Marca Fake","currencyCode":"BRL","balance":1000.5,"taxNumber":%q}`, id, taxNumber)
}

func accountsJobCardJSON(id string) string {
	return fmt.Sprintf(`{"id":%q,"type":"CREDIT","subtype":"CREDIT_CARD","name":"Cartao Fake","marketingName":"Cartao Marca Fake","currencyCode":"BRL","balance":-200,"creditData":{"creditLimit":5000,"availableCreditLimit":4800,"balanceDueDate":"2026-12-10T03:00:00.000Z","balanceCloseDate":"2026-12-03T03:00:00.000Z","minimumPayment":50}}`, id)
}

// accountsJobTx is one bank-style transaction. The description has no
// digits, so the job must leave it as the mapping stores it.
func accountsJobTx(id, date, status string) string {
	return fmt.Sprintf(`{"id":%q,"date":%q,"description":%q,"descriptionRaw":%q,"amount":-10,"currencyCode":"BRL","type":"DEBIT","status":%q}`,
		id, date, accJobDescription, accJobDescription, status)
}

// accountsJobTxPage wraps transaction JSON objects in one page; next "" ends the cursor.
func accountsJobTxPage(next string, raws ...string) string {
	nextJSON := "null"
	if next != "" {
		nextJSON = fmt.Sprintf("%q", next)
	}
	return fmt.Sprintf(`{"results":[%s],"next":%s}`, strings.Join(raws, ","), nextJSON)
}

func accountsJobBill(id string) string {
	return fmt.Sprintf(`{"id":%q,"dueDate":"2026-12-10T03:00:00.000Z","billClosingDate":"2026-12-03T03:00:00.000Z","totalAmount":500.5,"totalAmountCurrencyCode":"BRL","minimumPaymentAmount":50,"updatedAt":"2026-12-03T12:00:00.000Z"}`, id)
}

func accountsJobBillsPage(bills ...string) string {
	return fmt.Sprintf(`{"page":1,"total":%d,"totalPages":1,"results":[%s]}`, len(bills), strings.Join(bills, ","))
}

// accountsJobWorld serves two healthy items. Each item has one bank account
// (carrying the fake CPF) and one card. Each account has a POSTED and a
// PENDING transaction; each card has two bills.
func accountsJobWorld(e *accountsJobEnv) {
	e.fake.configure(func(f *accountsJobFake) {
		f.itemBody[accJobItemA] = accountsJobItemJSON(accJobItemA, "UPDATED")
		f.itemBody[accJobItemB] = accountsJobItemJSON(accJobItemB, "UPDATED")
		f.accountsBody[accJobItemA] = accountsJobPage(accountsJobBankJSON(accJobBankA, accJobCPF), accountsJobCardJSON(accJobCardA))
		f.accountsBody[accJobItemB] = accountsJobPage(accountsJobBankJSON(accJobBankB, accJobCPF), accountsJobCardJSON(accJobCardB))
		for _, acc := range []string{accJobBankA, accJobCardA, accJobBankB, accJobCardB} {
			f.txPages[acc] = map[string]string{"": accountsJobTxPage("",
				accountsJobTx("tx-"+acc+"-1", "2026-12-05T15:00:00.000Z", "POSTED"),
				accountsJobTx("tx-"+acc+"-2", "2026-12-16T15:00:00.000Z", "PENDING"))}
		}
		f.billsBody[accJobCardA] = accountsJobBillsPage(accountsJobBill("bill-"+accJobCardA+"-1"), accountsJobBill("bill-"+accJobCardA+"-2"))
		f.billsBody[accJobCardB] = accountsJobBillsPage(accountsJobBill("bill-"+accJobCardB+"-1"), accountsJobBill("bill-"+accJobCardB+"-2"))
	})
}

// requestsTo returns the recorded requests that start with prefix.
func requestsTo(recorded []string, prefix string) []string {
	var out []string
	for _, r := range recorded {
		if strings.HasPrefix(r, prefix) {
			out = append(out, r)
		}
	}
	return out
}

// ---- tests ----

func TestAccountsJobCompletesAndWritesEverything(t *testing.T) {
	env := newAccountsJobEnv(t, accJobItemA, accJobItemB)
	accountsJobWorld(env)

	first := env.runJob()
	if first.err != nil || first.status != "completed" {
		t.Fatalf("first run: status=%q err=%v detail=%q, want completed with nil error", first.status, first.err, first.detail)
	}
	const wantDetail = "Synced 4 accounts, 8 transactions (0 pending removed), 4 bills"
	if first.detail != wantDetail {
		t.Errorf("first detail=%q, want %q", first.detail, wantDetail)
	}
	if n := env.count(`SELECT COUNT(*) FROM pluggy_items`); n != 2 {
		t.Errorf("pluggy_items rows=%d, want 2", n)
	}
	if n := env.count(`SELECT COUNT(*) FROM accounts`); n != 4 {
		t.Errorf("accounts rows=%d, want 4", n)
	}
	if n := env.count(`SELECT COUNT(*) FROM transactions`); n != 8 {
		t.Errorf("transactions rows=%d, want 8", n)
	}
	if n := env.count(`SELECT COUNT(*) FROM credit_card_bills`); n != 4 {
		t.Errorf("credit_card_bills rows=%d, want 4", n)
	}
	for _, acc := range []string{accJobBankA, accJobCardA, accJobBankB, accJobCardB} {
		if !env.accountHistory(acc) {
			t.Errorf("history_complete_at for %s is NULL after a full run", acc)
		}
	}
	// Masked descriptions come through untouched.
	if n := env.count(`SELECT COUNT(*) FROM transactions WHERE description = ?`, accJobDescription); n != 8 {
		t.Errorf("transactions with the masked description=%d, want 8", n)
	}
	postedBefore := env.count(`SELECT COUNT(*) FROM transactions WHERE status = 'POSTED'`)

	env.clock = env.clock.Add(time.Minute)
	second := env.runJob()
	if second.err != nil || second.status != "completed" {
		t.Fatalf("second run: status=%q err=%v detail=%q, want completed", second.status, second.err, second.detail)
	}
	if second.detail != wantDetail {
		t.Errorf("second detail=%q, want %q (0 pending removed)", second.detail, wantDetail)
	}
	if n := env.count(`SELECT COUNT(*) FROM pluggy_items`); n != 2 {
		t.Errorf("pluggy_items rows after second run=%d, want 2", n)
	}
	if n := env.count(`SELECT COUNT(*) FROM accounts`); n != 4 {
		t.Errorf("accounts rows after second run=%d, want 4", n)
	}
	if n := env.count(`SELECT COUNT(*) FROM transactions`); n != 8 {
		t.Errorf("transactions rows after second run=%d, want 8 (no duplicates)", n)
	}
	if n := env.count(`SELECT COUNT(*) FROM credit_card_bills`); n != 4 {
		t.Errorf("credit_card_bills rows after second run=%d, want 4", n)
	}
	if n := env.count(`SELECT COUNT(*) FROM transactions WHERE status = 'POSTED'`); n != postedBefore {
		t.Errorf("POSTED rows after second run=%d, want %d (none removed)", n, postedBefore)
	}
	// The bank accounts carry the own document, so /identity is never asked.
	if got := requestsTo(env.fake.recorded(), "identity:"); len(got) != 0 {
		t.Errorf("/identity requested %v, want none when the bank accounts give the own set", got)
	}
}

func TestAccountsJobUnhealthyItemFailsJobOthersSync(t *testing.T) {
	cases := []struct {
		name   string
		setup  func(f *accountsJobFake)
		detail string
	}{
		{
			name: "login error",
			setup: func(f *accountsJobFake) {
				f.itemBody[accJobItemA] = accountsJobItemJSON(accJobItemA, "LOGIN_ERROR")
			},
			detail: "Synced 2 accounts, 4 transactions (0 pending removed), 2 bills; failed: item ...ab12: GET /items/...ab12: status LOGIN_ERROR executionStatus SUCCESS",
		},
		{
			name: "item request fails",
			setup: func(f *accountsJobFake) {
				f.itemStatus[accJobItemA] = http.StatusInternalServerError
				f.itemBody[accJobItemA] = `{"detail":"fake item body"}`
			},
			detail: "Synced 2 accounts, 4 transactions (0 pending removed), 2 bills; failed: item ...ab12: GET /items/...ab12: status 500",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env := newAccountsJobEnv(t, accJobItemA, accJobItemB)
			accountsJobWorld(env)
			env.fake.configure(c.setup)

			out := env.runJob()
			if out.status != "failed" || out.err == nil {
				t.Fatalf("status=%q err=%v, want failed with a non-nil error", out.status, out.err)
			}
			if out.detail != c.detail {
				t.Errorf("detail=%q, want %q", out.detail, c.detail)
			}
			for _, leak := range []string{accJobItemA, "fake item body", "Conta Fake", "Cartao Fake", accJobCPF} {
				if strings.Contains(out.detail, leak) {
					t.Errorf("detail %q contains %q", out.detail, leak)
				}
			}
			if got := requestsTo(env.fake.recorded(), "accounts:"+accJobItemA); len(got) != 0 {
				t.Errorf("unhealthy item's accounts were requested: %v", got)
			}
			// The healthy item is still written.
			if !env.exists("accounts", accJobBankB) || !env.exists("accounts", accJobCardB) {
				t.Error("healthy item's accounts not written")
			}
			if n := env.count(`SELECT COUNT(*) FROM transactions WHERE account_id IN (?, ?)`, accJobBankB, accJobCardB); n != 4 {
				t.Errorf("healthy item's transactions=%d, want 4", n)
			}
			if n := env.count(`SELECT COUNT(*) FROM credit_card_bills WHERE account_id = ?`, accJobCardB); n != 2 {
				t.Errorf("healthy item's bills=%d, want 2", n)
			}
		})
	}
}

func TestAccountsJobMidCursorFailureFailsJob(t *testing.T) {
	env := newAccountsJobEnv(t, accJobItemA, accJobItemB)
	accountsJobWorld(env)
	const leak = "fake 111.111.111-11 leaked in body"
	env.fake.configure(func(f *accountsJobFake) {
		// Page 1 succeeds and points at page 2; page 2 fails with a body
		// that carries a fake CPF.
		f.txPages[accJobBankA] = map[string]string{
			"":   accountsJobTxPage("?cursor=p2", accountsJobTx("tx-"+accJobBankA+"-1", "2026-12-05T15:00:00.000Z", "POSTED")),
			"p2": `{"detail":"` + leak + `"}`,
		}
		f.txStatus[accJobBankA] = map[string]int{"p2": http.StatusInternalServerError}
	})
	// A PENDING row for the failing account must survive: nothing is
	// deleted when a fetch fails.
	env.seedTx("tx-old-pending-a", accJobBankA, "2026-11-01", "PENDING", "2026-11-01T00:00:00Z", 0)

	out := env.runJob()
	if out.status != "failed" || out.err == nil {
		t.Fatalf("status=%q err=%v, want failed", out.status, out.err)
	}
	if want := "failed: BANK/CHECKING_ACCOUNT ...ba01 transactions"; !strings.Contains(out.detail, want) {
		t.Errorf("detail=%q, want it to contain %q", out.detail, want)
	}
	for _, bad := range []string{"111.111", "leaked", "p2", accJobBankA} {
		if strings.Contains(out.detail, bad) {
			t.Errorf("detail %q contains %q", out.detail, bad)
		}
	}
	if !env.exists("transactions", "tx-"+accJobBankA+"-1") {
		t.Error("page 1 transaction was not upserted before the failure")
	}
	if !env.exists("transactions", "tx-old-pending-a") {
		t.Error("PENDING row was deleted by a failed fetch")
	}
	if env.accountHistory(accJobBankA) {
		t.Error("history_complete_at set for an account whose fetch failed")
	}
	for _, acc := range []string{accJobCardA, accJobBankB, accJobCardB} {
		if !env.accountHistory(acc) {
			t.Errorf("history_complete_at for %s NULL, want set (other accounts synced)", acc)
		}
	}
	if !env.exists("transactions", "tx-"+accJobCardB+"-1") {
		t.Error("other account's transactions not written")
	}
}

func TestAccountsJobBillsFailureFailsJob(t *testing.T) {
	env := newAccountsJobEnv(t, accJobItemA, accJobItemB)
	accountsJobWorld(env)
	env.fake.configure(func(f *accountsJobFake) {
		f.billsStatus[accJobCardA] = http.StatusInternalServerError
		f.billsBody[accJobCardA] = `{"detail":"fake 111.111.111-11 bills body"}`
	})

	out := env.runJob()
	if out.status != "failed" || out.err == nil {
		t.Fatalf("status=%q err=%v, want failed", out.status, out.err)
	}
	const wantDetail = "Synced 4 accounts, 8 transactions (0 pending removed), 2 bills; failed: CREDIT/CREDIT_CARD ...ca01 bills"
	if out.detail != wantDetail {
		t.Errorf("detail=%q, want %q", out.detail, wantDetail)
	}
	if n := env.count(`SELECT COUNT(*) FROM transactions WHERE account_id = ?`, accJobCardA); n != 2 {
		t.Errorf("failing card's transactions=%d, want 2 (still written)", n)
	}
	if n := env.count(`SELECT COUNT(*) FROM credit_card_bills WHERE account_id = ?`, accJobCardA); n != 0 {
		t.Errorf("failing card's bills=%d, want 0", n)
	}
	if n := env.count(`SELECT COUNT(*) FROM credit_card_bills WHERE account_id = ?`, accJobCardB); n != 2 {
		t.Errorf("other card's bills=%d, want 2", n)
	}
}

// The detail format is checked as an exact string, with id-less accounts,
// transactions and bills, and must never carry names, documents,
// descriptions, URLs or response bodies.
func TestAccountsJobDetailFormatAndPrivacy(t *testing.T) {
	env := newAccountsJobEnv(t, accJobItemA, accJobItemB)
	env.fake.configure(func(f *accountsJobFake) {
		f.itemBody[accJobItemA] = accountsJobItemJSON(accJobItemA, "UPDATED")
		f.itemBody[accJobItemB] = accountsJobItemJSON(accJobItemB, "UPDATED")
		// Item A: a bank account with the CPF, plus an account without an id.
		f.accountsBody[accJobItemA] = accountsJobPage(
			accountsJobBankJSON(accJobBankA, accJobCPF),
			`{"type":"BANK","subtype":"SAVINGS_ACCOUNT","name":"Poupanca Fake Sem Id","marketingName":"Poupanca Marca"}`,
		)
		// Item B: a card. Its statement has one id-less transaction and its
		// bills have one id-less bill.
		f.accountsBody[accJobItemB] = accountsJobPage(accountsJobCardJSON(accJobCardB))
		// Item A's bank account fails on its second transactions page, so
		// its unit is named in the failed list (names must not leak there).
		f.txPages[accJobBankA] = map[string]string{
			"":   accountsJobTxPage("?cursor=p2", accountsJobTx("tx-"+accJobBankA+"-1", "2026-12-05T15:00:00.000Z", "POSTED")),
			"p2": `{"detail":"fake 111.111.111-11 page body"}`,
		}
		f.txStatus[accJobBankA] = map[string]int{"p2": http.StatusInternalServerError}
		f.txPages[accJobCardB] = map[string]string{"": accountsJobTxPage("",
			accountsJobTx("tx-"+accJobCardB+"-1", "2026-12-05T15:00:00.000Z", "POSTED"),
			`{"date":"2026-12-06T15:00:00.000Z","description":"PIX ENVIADO sem id","amount":-5,"currencyCode":"BRL","type":"DEBIT","status":"POSTED"}`)}
		f.billsBody[accJobCardB] = accountsJobBillsPage(accountsJobBill("bill-"+accJobCardB+"-1"),
			`{"dueDate":"2026-12-10T03:00:00.000Z","totalAmount":10}`)
	})

	out := env.runJob()
	// The failed account contributes no transaction count; its id-less and
	// stored counts are excluded the same way.
	const wantDetail = "Synced 2 accounts, 1 transactions (0 pending removed), 1 bills; skipped without id: accounts 1, transactions 1, bills 1; failed: BANK/CHECKING_ACCOUNT ...ba01 transactions"
	if out.status != "failed" || out.err == nil {
		t.Fatalf("status=%q err=%v detail=%q, want failed", out.status, out.err, out.detail)
	}
	if out.detail != wantDetail {
		t.Errorf("detail=%q, want %q", out.detail, wantDetail)
	}
	for _, leak := range []string{
		"Conta", "Cartao", "Poupanca", "Marca", "Fake",
		"111.111.111-11", "11111111111",
		"PIX", "RECEBIDO", "ENVIADO", "sem id",
		"http", "127.0.0.1", "api.pluggy", "fake",
		accJobBankA, accJobCardB, accJobItemA, accJobItemB,
	} {
		if strings.Contains(strings.ToLower(out.detail), strings.ToLower(leak)) {
			t.Errorf("detail %q contains %q", out.detail, leak)
		}
	}
}

func TestAccountsJobOwnDocumentsUnavailable(t *testing.T) {
	env := newAccountsJobEnv(t, accJobItemA, accJobItemB)
	accountsJobWorld(env)
	env.fake.configure(func(f *accountsJobFake) {
		// No bank account carries a taxNumber, and /identity fails.
		f.accountsBody[accJobItemA] = accountsJobPage(accountsJobBankJSON(accJobBankA, ""), accountsJobCardJSON(accJobCardA))
		f.accountsBody[accJobItemB] = accountsJobPage(accountsJobBankJSON(accJobBankB, ""), accountsJobCardJSON(accJobCardB))
		f.identityStatus = http.StatusInternalServerError
		f.identityBody = `{"detail":"fake identity body"}`
		// The bank account's stored own_transfer must survive a run with no
		// own documents. The row comes back in the fake page.
		f.txPages[accJobBankA] = map[string]string{"": accountsJobTxPage("",
			accountsJobTx("tx-own-1", "2026-12-05T15:00:00.000Z", "POSTED"),
			accountsJobTx("tx-"+accJobBankA+"-1", "2026-12-05T15:00:00.000Z", "POSTED"),
			accountsJobTx("tx-"+accJobBankA+"-2", "2026-12-16T15:00:00.000Z", "PENDING"))}
	})
	env.seedTx("tx-own-1", accJobBankA, "2026-12-05", "POSTED", "2026-12-01T00:00:00Z", 1)

	out := env.runJob()
	const wantDetail = "Synced 4 accounts, 9 transactions (0 pending removed), 4 bills; own documents unavailable"
	if out.status != "completed" || out.err != nil {
		t.Fatalf("status=%q err=%v detail=%q, want completed (an /identity failure is not a failed unit)", out.status, out.err, out.detail)
	}
	if out.detail != wantDetail {
		t.Errorf("detail=%q, want %q", out.detail, wantDetail)
	}
	if got := env.ownTransfer("tx-own-1"); got != 1 {
		t.Errorf("own_transfer for tx-own-1=%d, want the stored 1 to survive", got)
	}
	if n := len(requestsTo(env.fake.recorded(), "identity:")); n != 2 {
		t.Errorf("identity requests=%d, want one per healthy item (2)", n)
	}
}

func TestAccountsJobIdentityFallbackProvidesOwnSet(t *testing.T) {
	env := newAccountsJobEnv(t, accJobItemA, accJobItemB)
	accountsJobWorld(env)
	env.fake.configure(func(f *accountsJobFake) {
		// No taxNumber on any bank account: the own set comes from /identity.
		f.accountsBody[accJobItemA] = accountsJobPage(accountsJobBankJSON(accJobBankA, ""), accountsJobCardJSON(accJobCardA))
		f.accountsBody[accJobItemB] = accountsJobPage(accountsJobBankJSON(accJobBankB, ""), accountsJobCardJSON(accJobCardB))
		f.identityBody = `{"document":"111.111.111-11"}`
		// A DEBIT whose receiver is the own document is an own transfer.
		f.txPages[accJobBankA] = map[string]string{"": accountsJobTxPage("",
			`{"id":"tx-id-1","date":"2026-12-05T15:00:00.000Z","description":"PIX ENVIADO ***.***.***-**","amount":-10,"currencyCode":"BRL","type":"DEBIT","status":"POSTED","paymentData":{"receiver":{"documentNumber":{"type":"CPF","value":"111.111.111-11"}}}}`)}
	})

	out := env.runJob()
	if out.status != "completed" || out.err != nil {
		t.Fatalf("status=%q err=%v detail=%q, want completed", out.status, out.err, out.detail)
	}
	if strings.Contains(out.detail, "own documents unavailable") {
		t.Errorf("detail %q says own documents are unavailable, want the /identity document used", out.detail)
	}
	if got := env.ownTransfer("tx-id-1"); got != 1 {
		t.Errorf("own_transfer for tx-id-1=%d, want 1 from the /identity own set", got)
	}
}

func TestAccountsJobFinalUpdateSurvivesCancel(t *testing.T) {
	env := newAccountsJobEnv(t, accJobItemA, accJobItemB)
	accountsJobWorld(env)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	env.fake.configure(func(f *accountsJobFake) {
		// Cancel the job while item A's accounts request is in flight. The
		// hook holds the answer until the client has gone away.
		f.onAccounts = func(itemID string, r *http.Request) bool {
			if itemID != accJobItemA {
				return false
			}
			cancel()
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
			return true
		}
	})

	out := env.run(ctx)
	if out.status != "failed" {
		t.Fatalf("status=%q after cancel, want failed (not left running)", out.status)
	}
	if out.err == nil {
		t.Fatal("err=nil after a cancelled run, want a non-nil error")
	}
	const wantDetail = "Synced 0 accounts, 0 transactions (0 pending removed), 0 bills; failed: item ...ab12 accounts; item ...cd34: GET /items/...cd34: context canceled"
	if out.detail != wantDetail {
		t.Errorf("detail=%q, want %q", out.detail, wantDetail)
	}
}

func TestAccountsJobAuthFailureDetailHasNoBody(t *testing.T) {
	env := newAccountsJobEnv(t, accJobItemA)
	accountsJobWorld(env)
	env.fake.configure(func(f *accountsJobFake) {
		f.authStatus = http.StatusUnauthorized
		f.authBody = `{"message":"fake 111.111.111-11 rejected"}`
	})

	out := env.runJob()
	if out.status != "failed" || out.err == nil {
		t.Fatalf("status=%q err=%v, want failed", out.status, out.err)
	}
	if out.detail != "Pluggy auth failed" {
		t.Errorf("detail=%q, want exactly %q", out.detail, "Pluggy auth failed")
	}
	if strings.Contains(out.err.Error(), "111.111") {
		t.Errorf("returned error %q carries the response body", out.err)
	}
	if got := env.fake.recorded(); len(got) != 0 {
		t.Errorf("data requests after a failed auth=%v, want none", got)
	}
}

// accountsJobPagedPage is one /accounts page of a multi-page response.
func accountsJobPagedPage(page, totalPages int, results ...string) string {
	return fmt.Sprintf(`{"page":%d,"total":%d,"totalPages":%d,"results":[%s]}`, page, len(results), totalPages, strings.Join(results, ","))
}

// countRequests counts the recorded requests equal to want.
func countRequests(recorded []string, want string) int {
	n := 0
	for _, r := range recorded {
		if r == want {
			n++
		}
	}
	return n
}

// A credit account whose transactions request fails still gets its bills
// synced: the two units are independent. Only the transactions unit is named.
func TestAccountsJobCreditTransactionsFailureStillSyncsBills(t *testing.T) {
	env := newAccountsJobEnv(t, accJobItemA, accJobItemB)
	accountsJobWorld(env)
	env.fake.configure(func(f *accountsJobFake) {
		f.txPages[accJobCardA] = map[string]string{"": `{"detail":"fake 111.111.111-11 card body"}`}
		f.txStatus[accJobCardA] = map[string]int{"": http.StatusInternalServerError}
	})

	out := env.runJob()
	const wantDetail = "Synced 4 accounts, 6 transactions (0 pending removed), 4 bills; failed: CREDIT/CREDIT_CARD ...ca01 transactions"
	if out.status != "failed" || out.err == nil {
		t.Fatalf("status=%q err=%v, want failed", out.status, out.err)
	}
	if out.detail != wantDetail {
		t.Errorf("detail=%q, want %q", out.detail, wantDetail)
	}
	if strings.Contains(out.detail, "111.111") {
		t.Errorf("detail %q carries the response body", out.detail)
	}
	if n := env.count(`SELECT COUNT(*) FROM credit_card_bills WHERE account_id = ?`, accJobCardA); n != 2 {
		t.Errorf("failing card's bills=%d, want 2 (bills still stored)", n)
	}
	if n := env.count(`SELECT COUNT(*) FROM transactions WHERE account_id = ?`, accJobCardA); n != 0 {
		t.Errorf("failing card's transactions=%d, want 0", n)
	}
}

// Repeated item ids are synced once, and an account id that appears on two
// /accounts pages of one item is synced once. Both cases leave the counts
// and the row counts as if each appeared once.
func TestAccountsJobSkipsDuplicateItemsAndAccounts(t *testing.T) {
	const wantDetail = "Synced 4 accounts, 8 transactions (0 pending removed), 4 bills"

	t.Run("repeated item id", func(t *testing.T) {
		env := newAccountsJobEnv(t, accJobItemA, accJobItemA, accJobItemB)
		accountsJobWorld(env)

		out := env.runJob()
		if out.status != "completed" || out.err != nil {
			t.Fatalf("status=%q err=%v detail=%q, want completed", out.status, out.err, out.detail)
		}
		if out.detail != wantDetail {
			t.Errorf("detail=%q, want %q", out.detail, wantDetail)
		}
		recorded := env.fake.recorded()
		if n := countRequests(recorded, "items:"+accJobItemA); n != 1 {
			t.Errorf("health checks for the repeated item=%d, want 1", n)
		}
		if n := countRequests(recorded, "accounts:"+accJobItemA); n != 1 {
			t.Errorf("accounts requests for the repeated item=%d, want 1", n)
		}
		if n := env.count(`SELECT COUNT(*) FROM pluggy_items`); n != 2 {
			t.Errorf("pluggy_items rows=%d, want 2", n)
		}
	})

	t.Run("account id on two pages", func(t *testing.T) {
		env := newAccountsJobEnv(t, accJobItemA, accJobItemB)
		accountsJobWorld(env)
		env.fake.configure(func(f *accountsJobFake) {
			// The card appears again on page 2 of item A.
			f.accountsPages[accJobItemA] = map[string]string{
				"1": accountsJobPagedPage(1, 2, accountsJobBankJSON(accJobBankA, accJobCPF), accountsJobCardJSON(accJobCardA)),
				"2": accountsJobPagedPage(2, 2, accountsJobCardJSON(accJobCardA)),
			}
		})

		out := env.runJob()
		if out.status != "completed" || out.err != nil {
			t.Fatalf("status=%q err=%v detail=%q, want completed", out.status, out.err, out.detail)
		}
		if out.detail != wantDetail {
			t.Errorf("detail=%q, want %q", out.detail, wantDetail)
		}
		recorded := env.fake.recorded()
		if n := countRequests(recorded, "tx:"+accJobCardA+":"); n != 1 {
			t.Errorf("transactions requests for the duplicated card=%d, want 1", n)
		}
		if n := countRequests(recorded, "bills:"+accJobCardA); n != 1 {
			t.Errorf("bills requests for the duplicated card=%d, want 1", n)
		}
		if n := env.count(`SELECT COUNT(*) FROM accounts`); n != 4 {
			t.Errorf("accounts rows=%d, want 4", n)
		}
		if n := env.count(`SELECT COUNT(*) FROM transactions`); n != 8 {
			t.Errorf("transactions rows=%d, want 8", n)
		}
		if n := env.count(`SELECT COUNT(*) FROM credit_card_bills`); n != 4 {
			t.Errorf("credit_card_bills rows=%d, want 4", n)
		}
	})
}
