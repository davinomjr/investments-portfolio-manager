package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Fake data only (documents like 111.111.111-11). These tests exercise the
// per-account transactions window and write phase against the pluggyTxFake
// server from the cursor tests, which records the dateFrom of every request.
// The clock is injected through Service.now and the run stamp is a parameter,
// exactly as the job wiring in a later PR will use them.

const (
	txWindowRunAt  = "2026-12-18T12:00:00Z"
	txWindowRunAt2 = "2026-12-18T12:01:00Z"
	// An earlier run's stamp: strictly before both run stamps above, so
	// text comparison against runAt ranks it as stale.
	txWindowEarlierRunAt = "2026-12-17T12:00:00Z"
)

// txWindowClock pins Service.now to tm.
func txWindowClock(svc *Service, tm time.Time) {
	svc.now = func() time.Time { return tm }
}

// txWindowRaw builds one otherwise-valid bank transaction JSON for the fake
// /v2/transactions pages. date is the ISO UTC timestamp Pluggy sends; the
// mapping layer converts it to a BRT date.
func txWindowRaw(id, date, description, amount, status string) string {
	return fmt.Sprintf(
		`{"id":%q,"date":%q,"description":%q,"descriptionRaw":%q,"amount":%s,"currencyCode":"BRL","type":"DEBIT","status":%q}`,
		id, date, description, description, amount, status)
}

// txWindowPage renders one fake /v2/transactions page from raw transaction
// JSON strings and a next cursor (nil ends the cursor).
func txWindowPage(next *string, raws ...string) string {
	nextJSON := "null"
	if next != nil {
		rawNext, _ := json.Marshal(*next)
		nextJSON = string(rawNext)
	}
	return fmt.Sprintf(`{"results":[%s],"next":%s}`, strings.Join(raws, ","), nextJSON)
}

func seedTxWindowAccount(t *testing.T, svc *Service, id string, historyCompleteAt any) {
	t.Helper()
	_, err := svc.DB.ExecContext(context.Background(), `
		INSERT INTO accounts(id, item_id, type, synced_at, history_complete_at)
		VALUES(?, 'item-1', 'BANK', '2026-12-01T00:00:00Z', ?)`, id, historyCompleteAt)
	if err != nil {
		t.Fatalf("seed account %s: %v", id, err)
	}
}

// seedTxWindowTransaction inserts a stored transaction with full control over
// the columns the window/delete logic reads (account, date, status, synced_at).
func seedTxWindowTransaction(t *testing.T, svc *Service, id, accountID, date, status, syncedAt string) {
	t.Helper()
	_, err := svc.DB.ExecContext(context.Background(), `
		INSERT INTO transactions(id, account_id, date, amount, type, status, synced_at)
		VALUES(?, ?, ?, -10, 'DEBIT', ?, ?)`, id, accountID, date, status, syncedAt)
	if err != nil {
		t.Fatalf("seed transaction %s: %v", id, err)
	}
}

func txWindowTransactionExists(t *testing.T, svc *Service, id string) bool {
	t.Helper()
	var n int
	if err := svc.DB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM transactions WHERE id=?`, id).Scan(&n); err != nil {
		t.Fatalf("count transaction %s: %v", id, err)
	}
	return n > 0
}

func assertTxWindowTransactionExists(t *testing.T, svc *Service, id string, want bool) {
	t.Helper()
	if got := txWindowTransactionExists(t, svc, id); got != want {
		t.Errorf("transaction %s exists=%v, want %v", id, got, want)
	}
}

// txWindowHistoryCompleteAt returns the stored history_complete_at, whether
// it is non-NULL, and whether the accounts row exists at all.
func txWindowHistoryCompleteAt(t *testing.T, svc *Service, id string) (value string, valid, exists bool) {
	t.Helper()
	var history sql.NullString
	err := svc.DB.QueryRowContext(context.Background(), `SELECT history_complete_at FROM accounts WHERE id=?`, id).Scan(&history)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, false
	}
	if err != nil {
		t.Fatalf("load history_complete_at for %s: %v", id, err)
	}
	return history.String, history.Valid, true
}

func assertTxWindowHistory(t *testing.T, svc *Service, id, want string, wantValid bool) {
	t.Helper()
	value, valid, exists := txWindowHistoryCompleteAt(t, svc, id)
	if !exists {
		t.Fatalf("accounts row %s missing, want history_complete_at valid=%v value=%q", id, wantValid, want)
	}
	if valid != wantValid || (wantValid && value != want) {
		t.Errorf("history_complete_at for %s = valid=%v value=%q, want valid=%v value=%q", id, valid, value, wantValid, want)
	}
}

func TestTxWindowNewAccountFetchesFullHistory(t *testing.T) {
	clock := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	tx := txWindowRaw("tx-new-1", "2026-12-01T03:00:00.000Z", "Fake new account tx", "-10", "POSTED")

	t.Run("no accounts row", func(t *testing.T) {
		fake := &pluggyTxFake{
			respond: func(req pluggyTxRequest, n int) (int, string) {
				return http.StatusOK, txWindowPage(nil, tx)
			},
		}
		srv := newPluggyTxFakeServer(t, fake)
		svc := newPluggyTxService(t, srv)
		txWindowClock(svc, clock)

		result, err := svc.syncPluggyAccountTransactions(context.Background(), srv.Client(), "k", "acc-1", nil, txWindowRunAt)
		if err != nil {
			t.Fatalf("syncPluggyAccountTransactions: %v", err)
		}
		if !result.FullHistory || result.DateFrom != "" {
			t.Errorf("result FullHistory/DateFrom = %v/%q, want true/%q (full history)", result.FullHistory, result.DateFrom, "")
		}
		if result.Processed != 1 {
			t.Errorf("Processed=%d, want 1", result.Processed)
		}
		reqs := fake.recorded()
		if len(reqs) != 1 {
			t.Fatalf("requests=%d, want 1", len(reqs))
		}
		assertTxRequests(t, reqs, "acc-1", "")
		assertTxWindowTransactionExists(t, svc, "tx-new-1", true)
		// No accounts row exists to hold history_complete_at: the UPDATE
		// is a no-op. In a real sync the accounts phase upserts the row
		// before transactions run, so the next run can set it; the
		// NULL-row subtest below covers the dateFrom flip.
		if _, _, exists := txWindowHistoryCompleteAt(t, svc, "acc-1"); exists {
			t.Errorf("accounts row acc-1 exists after a no-row full fetch, want none created")
		}
		if result.HistoryRecorded {
			t.Errorf("HistoryRecorded=true, want false (no accounts row was updated)")
		}
	})

	t.Run("accounts row with NULL history_complete_at", func(t *testing.T) {
		fake := &pluggyTxFake{
			respond: func(req pluggyTxRequest, n int) (int, string) {
				return http.StatusOK, txWindowPage(nil, tx)
			},
		}
		srv := newPluggyTxFakeServer(t, fake)
		svc := newPluggyTxService(t, srv)
		txWindowClock(svc, clock)
		seedTxWindowAccount(t, svc, "acc-1", nil)

		result, err := svc.syncPluggyAccountTransactions(context.Background(), srv.Client(), "k", "acc-1", nil, txWindowRunAt)
		if err != nil {
			t.Fatalf("first sync: %v", err)
		}
		if !result.FullHistory || result.DateFrom != "" {
			t.Errorf("first result FullHistory/DateFrom = %v/%q, want true/%q", result.FullHistory, result.DateFrom, "")
		}
		if !result.HistoryRecorded {
			t.Errorf("first HistoryRecorded=false, want true (the accounts row was updated)")
		}
		assertTxWindowHistory(t, svc, "acc-1", txWindowRunAt, true)

		// Second call: history is complete, so the window is today (BRT)
		// minus 60 days: 2026-12-18 − 60d = 2026-10-19.
		result, err = svc.syncPluggyAccountTransactions(context.Background(), srv.Client(), "k", "acc-1", nil, txWindowRunAt2)
		if err != nil {
			t.Fatalf("second sync: %v", err)
		}
		if result.FullHistory || result.DateFrom != "2026-10-19" {
			t.Errorf("second result FullHistory/DateFrom = %v/%q, want false/%q", result.FullHistory, result.DateFrom, "2026-10-19")
		}
		if result.HistoryRecorded {
			t.Errorf("second HistoryRecorded=true, want false (a windowed fetch never records history)")
		}
		reqs := fake.recorded()
		if len(reqs) != 2 {
			t.Fatalf("requests=%d, want 2 (one per call)", len(reqs))
		}
		if reqs[0].HasDateFrom {
			t.Errorf("request 1 dateFrom=%q, want none on the full-history fetch", reqs[0].DateFrom)
		}
		if !reqs[1].HasDateFrom || reqs[1].DateFrom != "2026-10-19" {
			t.Errorf("request 2 dateFrom=%q (present %v), want 2026-10-19", reqs[1].DateFrom, reqs[1].HasDateFrom)
		}
		// A windowed run never rewrites history_complete_at.
		assertTxWindowHistory(t, svc, "acc-1", txWindowRunAt, true)
	})
}

func TestTxWindowDateFromIsToday60DaysBack(t *testing.T) {
	tests := []struct {
		name string
		now  time.Time
		want string // today_BRT − 60 days
	}{
		{name: "midday", now: time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC), want: "2026-10-19"},
		// 02:30Z is still the previous BRT day (Feb 28, 2026 is not a leap year).
		{name: "02:30Z still previous BRT day", now: time.Date(2026, 3, 1, 2, 30, 0, 0, time.UTC), want: "2025-12-30"},
		// 03:30Z is the new BRT day (Mar 1).
		{name: "03:30Z new BRT day", now: time.Date(2026, 3, 1, 3, 30, 0, 0, time.UTC), want: "2025-12-31"},
		// Leap year: 02:30Z on Mar 1 2024 is Feb 29 in BRT.
		{name: "leap 02:30Z is Feb 29 BRT", now: time.Date(2024, 3, 1, 2, 30, 0, 0, time.UTC), want: "2023-12-31"},
		{name: "leap 03:30Z is Mar 1 BRT", now: time.Date(2024, 3, 1, 3, 30, 0, 0, time.UTC), want: "2024-01-01"},
		// New-year boundary: 02:30Z on Jan 1 is still Dec 31 in BRT.
		{name: "new year 02:30Z still December BRT", now: time.Date(2026, 1, 1, 2, 30, 0, 0, time.UTC), want: "2025-11-01"},
		{name: "new year 03:30Z is January BRT", now: time.Date(2026, 1, 1, 3, 30, 0, 0, time.UTC), want: "2025-11-02"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fake := &pluggyTxFake{
				respond: func(req pluggyTxRequest, n int) (int, string) {
					return http.StatusOK, txWindowPage(nil)
				},
			}
			srv := newPluggyTxFakeServer(t, fake)
			svc := newPluggyTxService(t, srv)
			txWindowClock(svc, tc.now)
			seedTxWindowAccount(t, svc, "acc-1", "2026-01-01T00:00:00Z")

			result, err := svc.syncPluggyAccountTransactions(context.Background(), srv.Client(), "k", "acc-1", nil, txWindowRunAt)
			if err != nil {
				t.Fatalf("syncPluggyAccountTransactions: %v", err)
			}
			if result.FullHistory {
				t.Errorf("FullHistory=true, want a windowed run")
			}
			if result.DateFrom != tc.want {
				t.Errorf("DateFrom=%q, want %q (BRT today − 60d for clock %s)", result.DateFrom, tc.want, tc.now.Format(time.RFC3339))
			}
			assertTxRequests(t, fake.recorded(), "acc-1", tc.want)
		})
	}
}

func TestTxWindowOldestPendingLowersDateFrom(t *testing.T) {
	// Clock: 2026-12-18T12:00:00Z, so today_BRT − 60d = 2026-10-19.
	clock := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name       string
		accountID  string // account the seeded row belongs to
		seedDate   string
		seedStatus string
		want       string
	}{
		// 2026-09-19 is 90 days before 2026-12-18.
		{name: "older pending lowers dateFrom", accountID: "acc-1", seedDate: "2026-09-19", seedStatus: "PENDING", want: "2026-09-19"},
		{name: "newer pending does not raise dateFrom", accountID: "acc-1", seedDate: "2026-12-01", seedStatus: "PENDING", want: "2026-10-19"},
		{name: "older posted does not lower dateFrom", accountID: "acc-1", seedDate: "2026-09-19", seedStatus: "POSTED", want: "2026-10-19"},
		{name: "other account older pending does not lower dateFrom", accountID: "acc-2", seedDate: "2026-09-19", seedStatus: "PENDING", want: "2026-10-19"},
		{name: "no stored transactions", accountID: "", seedDate: "", seedStatus: "", want: "2026-10-19"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fake := &pluggyTxFake{
				respond: func(req pluggyTxRequest, n int) (int, string) {
					return http.StatusOK, txWindowPage(nil)
				},
			}
			srv := newPluggyTxFakeServer(t, fake)
			svc := newPluggyTxService(t, srv)
			txWindowClock(svc, clock)
			seedTxWindowAccount(t, svc, "acc-1", "2026-01-01T00:00:00Z")
			if tc.seedDate != "" {
				seedTxWindowTransaction(t, svc, "tx-seed", tc.accountID, tc.seedDate, tc.seedStatus, txWindowEarlierRunAt)
			}

			result, err := svc.syncPluggyAccountTransactions(context.Background(), srv.Client(), "k", "acc-1", nil, txWindowRunAt)
			if err != nil {
				t.Fatalf("syncPluggyAccountTransactions: %v", err)
			}
			if result.DateFrom != tc.want {
				t.Errorf("DateFrom=%q, want %q", result.DateFrom, tc.want)
			}
			assertTxRequests(t, fake.recorded(), "acc-1", tc.want)
		})
	}
}

func TestTxWindowDeletesStalePendingOnly(t *testing.T) {
	// Clock 2026-12-18T12:00:00Z ⇒ today_BRT − 60d = 2026-10-19, and the
	// oldest PENDING of acc-1 sits exactly on it, so dateFrom = 2026-10-19.
	//
	// Boundary note: a same-account PENDING dated dateFrom−1 cannot be the
	// "kept because it is before the window" case — by the oldest-PENDING
	// rule it would itself become the oldest PENDING and pull dateFrom down
	// to its own date (see TestTxWindowOldestPendingLowersDateFrom), landing
	// exactly on the boundary and being deleted like tx-pending-on-boundary.
	// The before-the-window kept cases below are therefore a POSTED row of
	// acc-1 and PENDING rows of another account, where the status/account
	// guards are what keep them; the inclusive date bound itself is proven
	// by the PENDING row exactly on dateFrom being deleted.
	fake := &pluggyTxFake{
		respond: func(req pluggyTxRequest, n int) (int, string) {
			return http.StatusOK, txWindowPage(nil,
				txWindowRaw("tx-pending-returned", "2026-12-01T03:00:00.000Z", "Fake returned pending updated", "-99", "PENDING"))
		},
	}
	srv := newPluggyTxFakeServer(t, fake)
	svc := newPluggyTxService(t, srv)
	txWindowClock(svc, time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC))
	seedTxWindowAccount(t, svc, "acc-1", "2026-12-01T00:00:00Z")
	seedTxWindowAccount(t, svc, "acc-2", "2026-12-01T00:00:00Z")

	seedTxWindowTransaction(t, svc, "tx-pending-on-boundary", "acc-1", "2026-10-19", "PENDING", txWindowEarlierRunAt)
	seedTxWindowTransaction(t, svc, "tx-pending-inside-not-returned", "acc-1", "2026-12-10", "PENDING", txWindowEarlierRunAt)
	seedTxWindowTransaction(t, svc, "tx-posted-on-boundary", "acc-1", "2026-10-19", "POSTED", txWindowEarlierRunAt)
	seedTxWindowTransaction(t, svc, "tx-posted-before-boundary", "acc-1", "2026-10-18", "POSTED", txWindowEarlierRunAt)
	seedTxWindowTransaction(t, svc, "tx-pending-returned", "acc-1", "2026-12-01", "PENDING", txWindowEarlierRunAt)
	seedTxWindowTransaction(t, svc, "tx-other-pending-on-boundary", "acc-2", "2026-10-19", "PENDING", txWindowEarlierRunAt)
	seedTxWindowTransaction(t, svc, "tx-other-pending-before-boundary", "acc-2", "2026-10-18", "PENDING", txWindowEarlierRunAt)

	result, err := svc.syncPluggyAccountTransactions(context.Background(), srv.Client(), "k", "acc-1", nil, txWindowRunAt)
	if err != nil {
		t.Fatalf("syncPluggyAccountTransactions: %v", err)
	}
	if result.DateFrom != "2026-10-19" || result.FullHistory {
		t.Errorf("result DateFrom/FullHistory = %q/%v, want 2026-10-19/false", result.DateFrom, result.FullHistory)
	}
	assertTxRequests(t, fake.recorded(), "acc-1", "2026-10-19")
	if result.Processed != 1 {
		t.Errorf("Processed=%d, want 1 (tx-pending-returned)", result.Processed)
	}
	if result.Deleted != 2 {
		t.Errorf("Deleted=%d, want 2 (on-boundary and inside-window stale PENDINGs of acc-1)", result.Deleted)
	}

	assertTxWindowTransactionExists(t, svc, "tx-pending-on-boundary", false)
	assertTxWindowTransactionExists(t, svc, "tx-pending-inside-not-returned", false)
	assertTxWindowTransactionExists(t, svc, "tx-posted-on-boundary", true)
	assertTxWindowTransactionExists(t, svc, "tx-posted-before-boundary", true)
	assertTxWindowTransactionExists(t, svc, "tx-other-pending-on-boundary", true)
	assertTxWindowTransactionExists(t, svc, "tx-other-pending-before-boundary", true)

	returned := loadStoredTransaction(t, svc, "tx-pending-returned")
	if returned.Amount != -99 || returned.Status != "PENDING" || returned.SyncedAt != txWindowRunAt {
		t.Errorf("returned pending = amount %v status %q synced_at %q, want -99/PENDING/%s (kept and updated)",
			returned.Amount, returned.Status, returned.SyncedAt, txWindowRunAt)
	}
	if got := storedTransactionCount(t, svc); got != 5 {
		t.Errorf("transactions rows=%d, want 5 (2 posted + returned + 2 other-account)", got)
	}
}

func TestTxWindowFullHistoryDeletesStalePendingAnyDate(t *testing.T) {
	fake := &pluggyTxFake{
		respond: func(req pluggyTxRequest, n int) (int, string) {
			return http.StatusOK, txWindowPage(nil,
				txWindowRaw("tx-new-posted", "2026-12-01T03:00:00.000Z", "Fake new posted", "50", "POSTED"))
		},
	}
	srv := newPluggyTxFakeServer(t, fake)
	svc := newPluggyTxService(t, srv)
	txWindowClock(svc, time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC))
	seedTxWindowAccount(t, svc, "acc-1", nil)
	seedTxWindowAccount(t, svc, "acc-2", "2026-12-01T00:00:00Z")

	seedTxWindowTransaction(t, svc, "tx-old-pending", "acc-1", "2020-01-01", "PENDING", txWindowEarlierRunAt)
	seedTxWindowTransaction(t, svc, "tx-recent-pending-not-returned", "acc-1", "2026-12-10", "PENDING", txWindowEarlierRunAt)
	seedTxWindowTransaction(t, svc, "tx-old-posted", "acc-1", "2020-01-01", "POSTED", txWindowEarlierRunAt)
	seedTxWindowTransaction(t, svc, "tx-other-old-pending", "acc-2", "2020-01-01", "PENDING", txWindowEarlierRunAt)

	result, err := svc.syncPluggyAccountTransactions(context.Background(), srv.Client(), "k", "acc-1", nil, txWindowRunAt)
	if err != nil {
		t.Fatalf("syncPluggyAccountTransactions: %v", err)
	}
	if !result.FullHistory || result.DateFrom != "" {
		t.Errorf("result FullHistory/DateFrom = %v/%q, want true/%q", result.FullHistory, result.DateFrom, "")
	}
	assertTxRequests(t, fake.recorded(), "acc-1", "")
	if result.Deleted != 2 {
		t.Errorf("Deleted=%d, want 2 (both stale PENDINGs of acc-1, no date bound)", result.Deleted)
	}
	assertTxWindowTransactionExists(t, svc, "tx-old-pending", false)
	assertTxWindowTransactionExists(t, svc, "tx-recent-pending-not-returned", false)
	assertTxWindowTransactionExists(t, svc, "tx-old-posted", true)
	assertTxWindowTransactionExists(t, svc, "tx-other-old-pending", true)
	assertTxWindowTransactionExists(t, svc, "tx-new-posted", true)
	if !result.HistoryRecorded {
		t.Errorf("HistoryRecorded=false, want true (the accounts row was updated)")
	}
	assertTxWindowHistory(t, svc, "acc-1", txWindowRunAt, true)
	assertTxWindowHistory(t, svc, "acc-2", "2026-12-01T00:00:00Z", true)
}

func TestTxWindowPendingDeleteGuardedByRunAt(t *testing.T) {
	fake := &pluggyTxFake{
		respond: func(req pluggyTxRequest, n int) (int, string) {
			return http.StatusOK, txWindowPage(nil,
				txWindowRaw("tx-returned-pending", "2026-12-10T03:00:00.000Z", "Fake returned pending updated", "-77", "PENDING"),
				txWindowRaw("tx-brand-new-pending", "2026-12-12T03:00:00.000Z", "Fake brand new pending", "-20", "PENDING"))
		},
	}
	srv := newPluggyTxFakeServer(t, fake)
	svc := newPluggyTxService(t, srv)
	txWindowClock(svc, time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC))
	seedTxWindowAccount(t, svc, "acc-1", "2026-12-01T00:00:00Z")

	// Both PENDINGs are inside the window (dateFrom 2026-10-19) and were
	// synced by an earlier run. tx-returned-pending is returned again this
	// run, so after the upsert its synced_at is this runAt: the
	// synced_at < runAt guard is the only thing keeping it (and the
	// brand-new PENDING) out of the delete.
	seedTxWindowTransaction(t, svc, "tx-returned-pending", "acc-1", "2026-12-10", "PENDING", txWindowEarlierRunAt)
	seedTxWindowTransaction(t, svc, "tx-not-returned-pending", "acc-1", "2026-12-11", "PENDING", txWindowEarlierRunAt)

	result, err := svc.syncPluggyAccountTransactions(context.Background(), srv.Client(), "k", "acc-1", nil, txWindowRunAt)
	if err != nil {
		t.Fatalf("syncPluggyAccountTransactions: %v", err)
	}
	if result.Processed != 2 {
		t.Errorf("Processed=%d, want 2", result.Processed)
	}
	if result.Deleted != 1 {
		t.Errorf("Deleted=%d, want 1 (only the not-returned stale PENDING)", result.Deleted)
	}
	assertTxWindowTransactionExists(t, svc, "tx-not-returned-pending", false)

	returned := loadStoredTransaction(t, svc, "tx-returned-pending")
	if returned.Amount != -77 || returned.Status != "PENDING" || returned.SyncedAt != txWindowRunAt {
		t.Errorf("returned pending = amount %v status %q synced_at %q, want -77/PENDING/%s",
			returned.Amount, returned.Status, returned.SyncedAt, txWindowRunAt)
	}
	brandNew := loadStoredTransaction(t, svc, "tx-brand-new-pending")
	if brandNew.Status != "PENDING" || brandNew.SyncedAt != txWindowRunAt {
		t.Errorf("brand-new pending = status %q synced_at %q, want PENDING/%s",
			brandNew.Status, brandNew.SyncedAt, txWindowRunAt)
	}
}

func TestTxWindowMidCursorFailureKeepsEverything(t *testing.T) {
	const failBody = `{"cpf":"111.111.111-11","detail":"fake secret body"}`
	page1 := txWindowRaw("tx-page1", "2026-12-05T03:00:00.000Z", "Fake page one tx", "-15", "POSTED")

	respond := func(failCursor *atomic.Int32) func(pluggyTxRequest, int) (int, string) {
		return func(req pluggyTxRequest, n int) (int, string) {
			if failCursor.Load() == 0 {
				if req.Cursor == "page2" {
					return http.StatusInternalServerError, failBody
				}
				return http.StatusOK, txWindowPage(pluggyTxNext("?cursor=page2"), page1)
			}
			return http.StatusOK, txWindowPage(nil)
		}
	}

	assertNoLeak := func(t *testing.T, err error, srvURL string) {
		t.Helper()
		if want := "GET /v2/transactions: status 500"; err.Error() != want {
			t.Errorf("error=%q, want endpoint+status only %q", err.Error(), want)
		}
		host := strings.TrimPrefix(srvURL, "http://")
		for _, leaked := range []string{"111.111.111-11", "11111111111", "fake secret body", host, "acc-1"} {
			if strings.Contains(err.Error(), leaked) {
				t.Errorf("error %q leaks %q from the response", err.Error(), leaked)
			}
		}
	}

	t.Run("failed full fetch", func(t *testing.T) {
		var failCursor atomic.Int32
		fake := &pluggyTxFake{respond: respond(&failCursor)}
		srv := newPluggyTxFakeServer(t, fake)
		svc := newPluggyTxService(t, srv)
		txWindowClock(svc, time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC))
		seedTxWindowAccount(t, svc, "acc-1", nil)
		seedTxWindowTransaction(t, svc, "tx-stale-pending", "acc-1", "2026-12-10", "PENDING", txWindowEarlierRunAt)

		result, err := svc.syncPluggyAccountTransactions(context.Background(), srv.Client(), "k", "acc-1", nil, txWindowRunAt)
		if err == nil {
			t.Fatal("want the fetch error when page 2 returns 500")
		}
		assertNoLeak(t, err, srv.URL)
		if !result.FullHistory || result.DateFrom != "" {
			t.Errorf("result FullHistory/DateFrom = %v/%q, want true/%q", result.FullHistory, result.DateFrom, "")
		}
		if result.Processed != 1 || result.Deleted != 0 {
			t.Errorf("Processed/Deleted = %d/%d, want 1/0 (page 1 kept, nothing deleted)", result.Processed, result.Deleted)
		}
		assertTxWindowTransactionExists(t, svc, "tx-page1", true)
		assertTxWindowTransactionExists(t, svc, "tx-stale-pending", true)
		assertTxWindowHistory(t, svc, "acc-1", "", false)

		// The next run still sends no dateFrom: the failed full fetch did
		// not complete the history.
		failCursor.Store(1)
		result, err = svc.syncPluggyAccountTransactions(context.Background(), srv.Client(), "k", "acc-1", nil, txWindowRunAt2)
		if err != nil {
			t.Fatalf("second sync: %v", err)
		}
		if !result.FullHistory || result.DateFrom != "" {
			t.Errorf("second result FullHistory/DateFrom = %v/%q, want true/%q", result.FullHistory, result.DateFrom, "")
		}
		reqs := fake.recorded()
		if len(reqs) != 3 {
			t.Fatalf("requests=%d, want 3 (2 failed + 1 recovery)", len(reqs))
		}
		assertTxRequests(t, reqs, "acc-1", "")
		assertTxWindowHistory(t, svc, "acc-1", txWindowRunAt2, true)
	})

	t.Run("failed windowed fetch", func(t *testing.T) {
		var failCursor atomic.Int32
		fake := &pluggyTxFake{respond: respond(&failCursor)}
		srv := newPluggyTxFakeServer(t, fake)
		svc := newPluggyTxService(t, srv)
		txWindowClock(svc, time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC))
		seedTxWindowAccount(t, svc, "acc-1", "2026-12-01T00:00:00Z")
		seedTxWindowTransaction(t, svc, "tx-stale-pending", "acc-1", "2026-12-10", "PENDING", txWindowEarlierRunAt)

		result, err := svc.syncPluggyAccountTransactions(context.Background(), srv.Client(), "k", "acc-1", nil, txWindowRunAt)
		if err == nil {
			t.Fatal("want the fetch error when page 2 returns 500")
		}
		assertNoLeak(t, err, srv.URL)
		if result.FullHistory || result.DateFrom != "2026-10-19" {
			t.Errorf("result FullHistory/DateFrom = %v/%q, want false/2026-10-19", result.FullHistory, result.DateFrom)
		}
		if result.Processed != 1 || result.Deleted != 0 {
			t.Errorf("Processed/Deleted = %d/%d, want 1/0", result.Processed, result.Deleted)
		}
		assertTxWindowTransactionExists(t, svc, "tx-page1", true)
		assertTxWindowTransactionExists(t, svc, "tx-stale-pending", true)
		assertTxWindowHistory(t, svc, "acc-1", "2026-12-01T00:00:00Z", true)
	})
}

func TestTxWindowOverridesSurvive(t *testing.T) {
	fake := &pluggyTxFake{
		respond: func(req pluggyTxRequest, n int) (int, string) {
			if n == 1 {
				// The overridden PENDING is not returned: it is deleted.
				return http.StatusOK, txWindowPage(nil)
			}
			// The same id comes back later and is re-added.
			return http.StatusOK, txWindowPage(nil,
				txWindowRaw("tx-override-pending", "2026-12-10T03:00:00.000Z", "Fake overridden pending returns", "-33", "PENDING"))
		},
	}
	srv := newPluggyTxFakeServer(t, fake)
	svc := newPluggyTxService(t, srv)
	txWindowClock(svc, time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC))
	seedTxWindowAccount(t, svc, "acc-1", "2026-12-01T00:00:00Z")
	seedTxWindowTransaction(t, svc, "tx-override-pending", "acc-1", "2026-12-10", "PENDING", txWindowEarlierRunAt)
	if _, err := svc.DB.ExecContext(context.Background(), `
		INSERT INTO transaction_overrides(transaction_id, category, updated_at)
		VALUES('tx-override-pending', 'fake-override-category', '2026-12-17T00:00:00Z')`); err != nil {
		t.Fatalf("seed override: %v", err)
	}

	assertOverride := func(t *testing.T) {
		t.Helper()
		var category, updatedAt string
		err := svc.DB.QueryRowContext(context.Background(), `
			SELECT category, updated_at FROM transaction_overrides WHERE transaction_id='tx-override-pending'`).
			Scan(&category, &updatedAt)
		if err != nil {
			t.Fatalf("load override: %v", err)
		}
		if category != "fake-override-category" || updatedAt != "2026-12-17T00:00:00Z" {
			t.Errorf("override = %q updated %q, want fake-override-category/2026-12-17T00:00:00Z (untouched)", category, updatedAt)
		}
	}

	result, err := svc.syncPluggyAccountTransactions(context.Background(), srv.Client(), "k", "acc-1", nil, txWindowRunAt)
	if err != nil {
		t.Fatalf("first sync: %v", err)
	}
	if result.Deleted != 1 {
		t.Errorf("Deleted=%d, want 1 (the overridden stale PENDING)", result.Deleted)
	}
	assertTxWindowTransactionExists(t, svc, "tx-override-pending", false)
	assertOverride(t)

	result, err = svc.syncPluggyAccountTransactions(context.Background(), srv.Client(), "k", "acc-1", nil, txWindowRunAt2)
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if result.Processed != 1 {
		t.Errorf("second Processed=%d, want 1 (re-added)", result.Processed)
	}
	readded := loadStoredTransaction(t, svc, "tx-override-pending")
	if readded.Amount != -33 || readded.Status != "PENDING" {
		t.Errorf("re-added tx = amount %v status %q, want -33/PENDING", readded.Amount, readded.Status)
	}
	assertOverride(t)
}

func TestTxWindowOneDBTransactionPerAccount(t *testing.T) {
	fake := &pluggyTxFake{
		respond: func(req pluggyTxRequest, n int) (int, string) {
			return http.StatusOK, txWindowPage(nil,
				txWindowRaw("tx-new-rollback", "2026-12-05T03:00:00.000Z", "Fake new tx must roll back", "-15", "POSTED"))
		},
	}
	srv := newPluggyTxFakeServer(t, fake)
	svc := newPluggyTxService(t, srv)
	txWindowClock(svc, time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC))
	seedTxWindowAccount(t, svc, "acc-1", nil)
	seedTxWindowAccount(t, svc, "acc-2", "2026-12-02T00:00:00Z")
	seedTxWindowTransaction(t, svc, "tx-old-pending", "acc-1", "2026-12-10", "PENDING", txWindowEarlierRunAt)
	seedTxWindowTransaction(t, svc, "tx-old-posted", "acc-1", "2026-12-09", "POSTED", txWindowEarlierRunAt)
	seedTxWindowTransaction(t, svc, "tx-other-pending", "acc-2", "2026-12-10", "PENDING", txWindowEarlierRunAt)

	// Fail the write phase after the upsert has run: the DELETE aborts, and
	// the whole per-account transaction must roll back with it.
	if _, err := svc.DB.ExecContext(context.Background(), `
		CREATE TRIGGER tx_window_fail_delete BEFORE DELETE ON transactions
		BEGIN SELECT RAISE(ABORT, 'fake delete failure'); END`); err != nil {
		t.Fatalf("create failing trigger: %v", err)
	}

	result, err := svc.syncPluggyAccountTransactions(context.Background(), srv.Client(), "k", "acc-1", nil, txWindowRunAt)
	if err == nil {
		t.Fatal("want an error when the delete inside the transaction fails")
	}
	if !errors.Is(err, errPluggyTransactionsUpsert) {
		t.Errorf("error %v does not wrap errPluggyTransactionsUpsert", err)
	}
	if want := "transactions upsert failed"; err.Error() != want {
		t.Errorf("error=%q, want exactly the sentinel text %q", err.Error(), want)
	}
	for _, leaked := range []string{"fake delete failure", "acc-1"} {
		if strings.Contains(err.Error(), leaked) {
			t.Errorf("error %q leaks %q", err.Error(), leaked)
		}
	}
	if result.Processed != 0 || result.Deleted != 0 {
		t.Errorf("Processed/Deleted = %d/%d, want 0/0 (rolled back)", result.Processed, result.Deleted)
	}

	assertTxWindowTransactionExists(t, svc, "tx-new-rollback", false)
	assertTxWindowTransactionExists(t, svc, "tx-old-pending", true)
	assertTxWindowTransactionExists(t, svc, "tx-old-posted", true)
	assertTxWindowTransactionExists(t, svc, "tx-other-pending", true)
	assertTxWindowHistory(t, svc, "acc-1", "", false)
	assertTxWindowHistory(t, svc, "acc-2", "2026-12-02T00:00:00Z", true)
}

func TestTxWindowRunStampFormat(t *testing.T) {
	tests := []struct {
		name string
		now  time.Time
		want string
	}{
		{
			name: "nanoseconds dropped",
			now:  time.Date(2026, 12, 18, 2, 30, 0, 987654321, time.UTC),
			want: "2026-12-18T02:30:00Z",
		},
		{
			name: "converted to UTC",
			now:  time.Date(2026, 12, 18, 5, 30, 0, 123456789, time.FixedZone("FakePlus5", 5*60*60)),
			want: "2026-12-18T00:30:00Z",
		},
		{
			name: "BRT input converted to UTC",
			now:  time.Date(2026, 12, 18, 9, 0, 0, 999999999, snapshotLocation),
			want: "2026-12-18T12:00:00Z",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := &Service{}
			txWindowClock(svc, tc.now)
			stamp := svc.pluggyRunStamp()
			if stamp != tc.want {
				t.Errorf("pluggyRunStamp()=%q, want %q", stamp, tc.want)
			}
			if strings.Contains(stamp, ".") {
				t.Errorf("pluggyRunStamp()=%q carries a fractional part", stamp)
			}
			parsed, err := time.Parse(time.RFC3339, stamp)
			if err != nil {
				t.Fatalf("pluggyRunStamp()=%q does not parse as RFC3339: %v", stamp, err)
			}
			if parsed.Unix() != tc.now.Unix() {
				t.Errorf("parsed stamp unix=%d, want the injected clock's %d", parsed.Unix(), tc.now.Unix())
			}
		})
	}

	t.Run("nil clock falls back to time.Now", func(t *testing.T) {
		svc := &Service{}
		before := time.Now().Add(-5 * time.Second)
		stamp := svc.pluggyRunStamp()
		after := time.Now().Add(2 * time.Second)
		if strings.Contains(stamp, ".") {
			t.Errorf("pluggyRunStamp()=%q carries a fractional part", stamp)
		}
		parsed, err := time.Parse(time.RFC3339, stamp)
		if err != nil {
			t.Fatalf("pluggyRunStamp()=%q does not parse as RFC3339: %v", stamp, err)
		}
		if parsed.Before(before) || parsed.After(after) {
			t.Errorf("pluggyRunStamp()=%q parsed to %s, want between %s and %s",
				stamp, parsed.Format(time.RFC3339), before.Format(time.RFC3339), after.Format(time.RFC3339))
		}
		if _, err := time.Parse(time.RFC3339Nano, stamp); err != nil {
			t.Errorf("pluggyRunStamp()=%q does not parse: %v", stamp, err)
		}
	})
}

// pluggyRunStamp must be UTC RFC3339 with whole seconds for every clock
// value, including ones carrying nanoseconds.
func FuzzPluggyRunStampFormat(f *testing.F) {
	f.Add(int64(0))
	f.Add(int64(123456789))
	f.Add(int64(86_400_000_000_000)) // one day in nanoseconds
	f.Fuzz(func(t *testing.T, offsetNanos int64) {
		// Keep the generated instant inside 2000..2100 (about 100 years is
		// 3.16e18 nanoseconds); out-of-range offsets are skipped.
		if offsetNanos < 0 || offsetNanos > 3_000_000_000_000_000_000 {
			return
		}
		base := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
		tm := base.Add(time.Duration(offsetNanos))
		svc := &Service{}
		txWindowClock(svc, tm)
		stamp := svc.pluggyRunStamp()
		if strings.Contains(stamp, ".") {
			t.Errorf("stamp %q for clock %s carries a fractional part", stamp, tm)
		}
		if !strings.HasSuffix(stamp, "Z") {
			t.Errorf("stamp %q for clock %s is not UTC (no Z suffix)", stamp, tm)
		}
		parsed, err := time.Parse(time.RFC3339, stamp)
		if err != nil {
			t.Fatalf("stamp %q for clock %s does not parse as RFC3339: %v", stamp, tm, err)
		}
		if parsed.Unix() != tm.Unix() {
			t.Errorf("stamp %q parses to unix %d, want the clock's whole seconds %d", stamp, parsed.Unix(), tm.Unix())
		}
	})
}

func TestTxWindowSkippedNoIDCounted(t *testing.T) {
	fake := &pluggyTxFake{
		respond: func(req pluggyTxRequest, n int) (int, string) {
			return http.StatusOK, txWindowPage(nil,
				`{"date":"2026-12-01T03:00:00.000Z","description":"Fake missing id","amount":-1,"type":"DEBIT","status":"POSTED"}`,
				`{"id":"","date":"2026-12-01T03:00:00.000Z","description":"Fake empty id","amount":-2,"type":"DEBIT","status":"POSTED"}`,
				txWindowRaw("tx-kept", "2026-12-01T03:00:00.000Z", "Fake kept tx", "-4", "POSTED"))
		},
	}
	srv := newPluggyTxFakeServer(t, fake)
	svc := newPluggyTxService(t, srv)
	txWindowClock(svc, time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC))
	seedTxWindowAccount(t, svc, "acc-1", "2026-12-01T00:00:00Z")

	result, err := svc.syncPluggyAccountTransactions(context.Background(), srv.Client(), "k", "acc-1", nil, txWindowRunAt)
	if err != nil {
		t.Fatalf("syncPluggyAccountTransactions: %v", err)
	}
	if result.SkippedNoID != 2 {
		t.Errorf("SkippedNoID=%d, want 2 id-less records counted", result.SkippedNoID)
	}
	if result.Processed != 1 {
		t.Errorf("Processed=%d, want 1", result.Processed)
	}
	if got := storedTransactionCount(t, svc); got != 1 {
		t.Fatalf("transactions rows=%d, want 1 (only the identified record)", got)
	}
	var emptyID int
	if err := svc.DB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM transactions WHERE id=''`).Scan(&emptyID); err != nil {
		t.Fatalf("count empty-id rows: %v", err)
	}
	if emptyID != 0 {
		t.Errorf("rows with empty id=%d, want 0", emptyID)
	}
	assertTxWindowTransactionExists(t, svc, "tx-kept", true)
}

func TestTxWindowContextCancelKeepsPagesAndReturnsFetchError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	fake := &pluggyTxFake{
		respond: func(req pluggyTxRequest, n int) (int, string) {
			if req.Cursor == "" {
				return http.StatusOK, txWindowPage(pluggyTxNext("?cursor=page2"),
					txWindowRaw("tx-page1-cancel", "2026-12-05T03:00:00.000Z", "Fake page one tx", "-15", "POSTED"))
			}
			return http.StatusOK, txWindowPage(nil,
				txWindowRaw("tx-page2-cancel", "2026-12-06T03:00:00.000Z", "Fake page two tx", "-16", "POSTED"))
		},
	}
	srv := newPluggyTxFakeServer(t, fake)
	svc := newPluggyTxService(t, srv)
	txWindowClock(svc, time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC))
	seedTxWindowAccount(t, svc, "acc-1", "2026-12-01T00:00:00Z")
	seedTxWindowTransaction(t, svc, "tx-stale-pending", "acc-1", "2026-12-10", "PENDING", txWindowEarlierRunAt)

	// The context is cancelled when page 1's body is closed (after it was
	// read to EOF): page 2 then fails with the ctx error before reaching
	// the server, exactly as in the cursor tests.
	base := srv.Client().Transport
	if base == nil {
		base = http.DefaultTransport
	}
	client := &http.Client{Transport: &txCancelOnCloseTransport{base: base, cancel: cancel}}

	result, err := svc.syncPluggyAccountTransactions(ctx, client, "k", "acc-1", nil, txWindowRunAt)
	if err == nil {
		t.Fatal("want the fetch error when the context is cancelled mid-cursor")
	}
	if want := "GET /v2/transactions: context canceled"; err.Error() != want {
		t.Errorf("error=%q, want the real fetch (ctx) error %q", err.Error(), want)
	}
	if errors.Is(err, errPluggyTransactionsUpsert) {
		t.Errorf("error %v wraps errPluggyTransactionsUpsert, want the fetch error only", err)
	}
	if ctx.Err() == nil {
		t.Fatal("test setup: context was not cancelled")
	}
	// The write transaction runs without cancellation, so the page read
	// before the cancel is still committed.
	if result.Processed != 1 || result.Deleted != 0 {
		t.Errorf("Processed/Deleted = %d/%d, want 1/0 (page 1 kept, nothing deleted)", result.Processed, result.Deleted)
	}
	if result.HistoryRecorded {
		t.Errorf("HistoryRecorded=true, want false (failed fetch records nothing)")
	}
	page1 := loadStoredTransaction(t, svc, "tx-page1-cancel")
	if page1.Amount != -15 || page1.SyncedAt != txWindowRunAt {
		t.Errorf("page 1 tx amount/synced_at = %v/%q, want -15/%s", page1.Amount, page1.SyncedAt, txWindowRunAt)
	}
	assertTxWindowTransactionExists(t, svc, "tx-page2-cancel", false)
	assertTxWindowTransactionExists(t, svc, "tx-stale-pending", true)
	assertTxWindowHistory(t, svc, "acc-1", "2026-12-01T00:00:00Z", true)
	if got := len(fake.recorded()); got != 1 {
		t.Errorf("requests=%d, want 1 (page 2 never reached the server)", got)
	}
}

func TestTxWindowRejectsBadRunStamp(t *testing.T) {
	tests := []struct {
		name  string
		runAt string
	}{
		{name: "fractional seconds", runAt: "2026-12-18T12:00:00.123Z"},
		{name: "non-UTC offset", runAt: "2026-12-18T09:00:00-03:00"},
		{name: "plus zero offset not Z", runAt: "2026-12-18T12:00:00+00:00"},
		{name: "empty", runAt: ""},
		{name: "non-time text", runAt: "not-a-timestamp"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fake := &pluggyTxFake{
				respond: func(req pluggyTxRequest, n int) (int, string) {
					return http.StatusOK, txWindowPage(nil,
						txWindowRaw("tx-must-not-be-stored", "2026-12-01T03:00:00.000Z", "Fake tx", "-10", "POSTED"))
				},
			}
			srv := newPluggyTxFakeServer(t, fake)
			svc := newPluggyTxService(t, srv)
			txWindowClock(svc, time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC))
			seedTxWindowAccount(t, svc, "acc-1", "2026-12-01T00:00:00Z")
			seedTxWindowTransaction(t, svc, "tx-existing", "acc-1", "2026-12-10", "PENDING", txWindowEarlierRunAt)

			result, err := svc.syncPluggyAccountTransactions(context.Background(), srv.Client(), "k", "acc-1", nil, tc.runAt)
			if err == nil {
				t.Fatalf("runAt=%q: want an error, got result %+v", tc.runAt, result)
			}
			if !errors.Is(err, errPluggyTransactionsRunStamp) {
				t.Errorf("runAt=%q: error %v does not wrap errPluggyTransactionsRunStamp", tc.runAt, err)
			}
			if want := "pluggy transactions window: invalid run stamp"; err.Error() != want {
				t.Errorf("runAt=%q: error=%q, want exactly %q", tc.runAt, err.Error(), want)
			}
			if result.Processed != 0 || result.Deleted != 0 || result.HistoryRecorded {
				t.Errorf("runAt=%q: result=%+v, want nothing processed/deleted/recorded", tc.runAt, result)
			}
			if got := len(fake.recorded()); got != 0 {
				t.Errorf("runAt=%q: requests=%d, want 0 (validation happens before any fetch)", tc.runAt, got)
			}
			if got := storedTransactionCount(t, svc); got != 1 {
				t.Errorf("runAt=%q: transactions rows=%d, want 1 (only the seeded row)", tc.runAt, got)
			}
			assertTxWindowTransactionExists(t, svc, "tx-must-not-be-stored", false)
			existing := loadStoredTransaction(t, svc, "tx-existing")
			if existing.SyncedAt != txWindowEarlierRunAt {
				t.Errorf("runAt=%q: seeded tx synced_at=%q, want untouched %s", tc.runAt, existing.SyncedAt, txWindowEarlierRunAt)
			}
			assertTxWindowHistory(t, svc, "acc-1", "2026-12-01T00:00:00Z", true)
		})
	}
}

func TestTxWindowLookupFailureReturnsWindowSentinel(t *testing.T) {
	fake := &pluggyTxFake{
		respond: func(req pluggyTxRequest, n int) (int, string) {
			return http.StatusOK, txWindowPage(nil,
				txWindowRaw("tx-must-not-be-stored", "2026-12-01T03:00:00.000Z", "Fake tx", "-10", "POSTED"))
		},
	}
	srv := newPluggyTxFakeServer(t, fake)
	svc := newPluggyTxService(t, srv)
	txWindowClock(svc, time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC))
	seedTxWindowAccount(t, svc, "acc-1", "2026-12-01T00:00:00Z")
	seedTxWindowTransaction(t, svc, "tx-existing", "acc-1", "2026-12-10", "PENDING", txWindowEarlierRunAt)

	// The history_complete_at lookup now fails: a pre-fetch window lookup
	// failure, not a write failure.
	if _, err := svc.DB.ExecContext(context.Background(), `DROP TABLE accounts`); err != nil {
		t.Fatalf("drop accounts: %v", err)
	}

	result, err := svc.syncPluggyAccountTransactions(context.Background(), srv.Client(), "k", "acc-1", nil, txWindowRunAt)
	if err == nil {
		t.Fatal("want an error when the window lookup fails")
	}
	if !errors.Is(err, errPluggyTransactionsWindow) {
		t.Errorf("error %v does not wrap errPluggyTransactionsWindow", err)
	}
	if errors.Is(err, errPluggyTransactionsUpsert) {
		t.Errorf("error %v wraps errPluggyTransactionsUpsert, want the window sentinel only", err)
	}
	if want := "pluggy transactions window lookup failed"; err.Error() != want {
		t.Errorf("error=%q, want exactly %q", err.Error(), want)
	}
	for _, leaked := range []string{"no such table", "accounts"} {
		if strings.Contains(err.Error(), leaked) {
			t.Errorf("error %q leaks driver detail %q", err.Error(), leaked)
		}
	}
	if result.Processed != 0 || result.Deleted != 0 || result.HistoryRecorded {
		t.Errorf("result=%+v, want nothing processed/deleted/recorded", result)
	}
	if got := len(fake.recorded()); got != 0 {
		t.Errorf("requests=%d, want 0 (the lookup fails before any fetch)", got)
	}
	if got := storedTransactionCount(t, svc); got != 1 {
		t.Errorf("transactions rows=%d, want 1 (only the seeded row)", got)
	}
	assertTxWindowTransactionExists(t, svc, "tx-must-not-be-stored", false)
	assertTxWindowTransactionExists(t, svc, "tx-existing", true)
}
