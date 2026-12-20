package services

import (
	"context"
	"database/sql"
	"net/http"
	"testing"
	"time"
)

// Fake data only. history_first_complete_at keeps the stamp of the first successful full-history fetch.

const firstCompleteLaterRunAt = "2026-12-18T13:00:00Z"

func firstCompleteSeedAccount(t *testing.T, svc *Service, id string, historyCompleteAt, historyFirstCompleteAt any) {
	t.Helper()
	_, err := svc.DB.ExecContext(context.Background(), `
		INSERT INTO accounts(id, item_id, type, synced_at, history_complete_at, history_first_complete_at)
		VALUES(?, 'item-1', 'BANK', '2026-12-01T00:00:00Z', ?, ?)`, id, historyCompleteAt, historyFirstCompleteAt)
	if err != nil {
		t.Fatalf("seed account %s: %v", id, err)
	}
}

// Returns each column as NullString so a NULL is distinguishable from an empty value.
func firstCompleteStamps(t *testing.T, svc *Service, id string) (complete, first sql.NullString) {
	t.Helper()
	err := svc.DB.QueryRowContext(context.Background(), `SELECT history_complete_at, history_first_complete_at FROM accounts WHERE id=?`, id).Scan(&complete, &first)
	if err != nil {
		t.Fatalf("load stamps for %s: %v", id, err)
	}
	return complete, first
}

func assertFirstCompleteStamps(t *testing.T, svc *Service, id string, wantComplete, wantFirst sql.NullString) {
	t.Helper()
	complete, first := firstCompleteStamps(t, svc, id)
	if complete != wantComplete {
		t.Errorf("history_complete_at for %s = %+v, want %+v", id, complete, wantComplete)
	}
	if first != wantFirst {
		t.Errorf("history_first_complete_at for %s = %+v, want %+v", id, first, wantFirst)
	}
}

func firstCompleteValue(s string) sql.NullString {
	return sql.NullString{String: s, Valid: true}
}

func TestFirstCompleteStampSetOnFirstFullFetch(t *testing.T) {
	clock := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	fake := &pluggyTxFake{
		respond: func(req pluggyTxRequest, n int) (int, string) {
			return http.StatusOK, txWindowPage(nil)
		},
	}
	srv := newPluggyTxFakeServer(t, fake)
	svc := newPluggyTxService(t, srv)
	txWindowClock(svc, clock)
	firstCompleteSeedAccount(t, svc, "acc-1", nil, nil)

	result, err := svc.syncPluggyAccountTransactions(context.Background(), srv.Client(), "k", "acc-1", nil, txWindowRunAt)
	if err != nil {
		t.Fatalf("syncPluggyAccountTransactions: %v", err)
	}
	if !result.FullHistory || !result.HistoryRecorded {
		t.Fatalf("FullHistory=%v HistoryRecorded=%v, want true/true", result.FullHistory, result.HistoryRecorded)
	}
	assertFirstCompleteStamps(t, svc, "acc-1", firstCompleteValue(txWindowRunAt), firstCompleteValue(txWindowRunAt))
}

func TestFirstCompleteStampKeptOnLaterFullFetch(t *testing.T) {
	clock := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	fake := &pluggyTxFake{
		respond: func(req pluggyTxRequest, n int) (int, string) {
			return http.StatusOK, txWindowPage(nil)
		},
	}
	srv := newPluggyTxFakeServer(t, fake)
	svc := newPluggyTxService(t, srv)
	txWindowClock(svc, clock)
	firstCompleteSeedAccount(t, svc, "acc-1", nil, nil)

	if _, err := svc.syncPluggyAccountTransactions(context.Background(), srv.Client(), "k", "acc-1", nil, txWindowRunAt); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	// Clearing history_complete_at by hand makes the next run a full fetch again.
	if _, err := svc.DB.ExecContext(context.Background(), `UPDATE accounts SET history_complete_at = NULL WHERE id = 'acc-1'`); err != nil {
		t.Fatalf("clear history_complete_at: %v", err)
	}

	result, err := svc.syncPluggyAccountTransactions(context.Background(), srv.Client(), "k", "acc-1", nil, firstCompleteLaterRunAt)
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if !result.FullHistory || !result.HistoryRecorded {
		t.Fatalf("second FullHistory=%v HistoryRecorded=%v, want true/true", result.FullHistory, result.HistoryRecorded)
	}
	assertFirstCompleteStamps(t, svc, "acc-1", firstCompleteValue(firstCompleteLaterRunAt), firstCompleteValue(txWindowRunAt))
}

func TestFirstCompleteStampUntouchedByWindowedFetch(t *testing.T) {
	clock := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	fake := &pluggyTxFake{
		respond: func(req pluggyTxRequest, n int) (int, string) {
			return http.StatusOK, txWindowPage(nil)
		},
	}
	srv := newPluggyTxFakeServer(t, fake)
	svc := newPluggyTxService(t, srv)
	txWindowClock(svc, clock)
	firstCompleteSeedAccount(t, svc, "acc-1", firstCompleteValue("2026-12-01T00:00:00Z"), firstCompleteValue("2026-11-01T00:00:00Z"))

	result, err := svc.syncPluggyAccountTransactions(context.Background(), srv.Client(), "k", "acc-1", nil, txWindowRunAt)
	if err != nil {
		t.Fatalf("syncPluggyAccountTransactions: %v", err)
	}
	if result.FullHistory || result.HistoryRecorded {
		t.Fatalf("FullHistory=%v HistoryRecorded=%v, want false/false (windowed run)", result.FullHistory, result.HistoryRecorded)
	}
	assertFirstCompleteStamps(t, svc, "acc-1", firstCompleteValue("2026-12-01T00:00:00Z"), firstCompleteValue("2026-11-01T00:00:00Z"))
}

func TestFirstCompleteStampUntouchedByFailedFullFetch(t *testing.T) {
	clock := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	fake := &pluggyTxFake{
		respond: func(req pluggyTxRequest, n int) (int, string) {
			if n == 1 {
				next := "cursor-2"
				return http.StatusOK, txWindowPage(&next)
			}
			return http.StatusInternalServerError, `{"detail":"fake failure"}`
		},
	}
	srv := newPluggyTxFakeServer(t, fake)
	svc := newPluggyTxService(t, srv)
	txWindowClock(svc, clock)
	firstCompleteSeedAccount(t, svc, "acc-1", nil, nil)

	result, err := svc.syncPluggyAccountTransactions(context.Background(), srv.Client(), "k", "acc-1", nil, txWindowRunAt)
	if err == nil {
		t.Fatal("want the fetch error when page 2 returns 500")
	}
	if result.HistoryRecorded {
		t.Errorf("HistoryRecorded=true, want false after a failed fetch")
	}
	assertFirstCompleteStamps(t, svc, "acc-1", sql.NullString{}, sql.NullString{})
}
