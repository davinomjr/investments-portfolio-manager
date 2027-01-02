package services

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/testfixture"
)

const cashflowSnapshotTimeout = 10 * time.Second

// cashflowSnapshotToday is fixed so the fixture months stay in the summary window whatever the real date is.
var cashflowSnapshotToday = time.Date(2026, time.December, 15, 12, 0, 0, 0, snapshotLocation)

// cashflowSnapshotService opens a file database the way production does and returns its path,
// so a test can open a second handle on the same file.
func cashflowSnapshotService(t *testing.T) (*Service, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cashflow.db")
	database, err := db.OpenSQLite(path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := db.Migrate(database); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	svc := New(database, config.Config{DefaultUserID: 1, PluggyItemIDs: []string{cashflowLoadItem}})
	// The summary's month window ends at the clock, so the fixture rows stay in it only while the clock is pinned.
	svc.now = func() time.Time { return cashflowSnapshotToday }
	cashflowLoadAccount(t, svc, cashflowLoadBankID, cashflowLoadItem, accountTypeBank, "", cfSumFirstDone, cfSumFirstDone)
	cashflowLoadTx(t, svc, testfixture.Row{
		ID: "fake-snap-sal-11", AccountID: cashflowLoadBankID, Date: "2026-11-05", Amount: 3000,
		Type: "CREDIT", Status: txStatusPosted,
	}, sourceSalary)
	return svc, path
}

// cashflowSnapshotInsertOther writes one more row through its own handle, as another connection would.
func cashflowSnapshotInsertOther(t *testing.T, path string) {
	t.Helper()
	other, err := db.OpenSQLite(path)
	if err != nil {
		t.Errorf("open second handle: %v", err)
		return
	}
	defer other.Close()
	err = testfixture.InsertTransaction(t, other, testfixture.Row{
		ID: "fake-snap-gro-11", AccountID: cashflowLoadBankID, Date: "2026-11-06", Amount: -120,
		Type: "DEBIT", Status: txStatusPosted,
	})
	if err != nil {
		t.Errorf("second handle insert: %v", err)
	}
}

// cashflowSummaryWithin fails the test instead of hanging when the summary waits on the one pooled connection.
func cashflowSummaryWithin(t *testing.T, svc *Service, limit time.Duration) (models.CashflowSummary, error) {
	t.Helper()
	type result struct {
		summary models.CashflowSummary
		err     error
	}
	done := make(chan result, 1)
	go func() {
		s, err := svc.CashflowSummary(context.Background())
		done <- result{s, err}
	}()
	select {
	case r := <-done:
		return r.summary, r.err
	case <-time.After(limit):
		t.Fatalf("cash flow summary did not finish within %s: a read waited for the pooled connection", limit)
		return models.CashflowSummary{}, nil
	}
}

func TestCashflowSummaryFinishesOnOneConnection(t *testing.T) {
	svc, _ := cashflowSnapshotService(t)
	if _, err := cashflowSummaryWithin(t, svc, cashflowSnapshotTimeout); err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
}

func TestCashflowSummaryIgnoresWriteBetweenSnapshotReads(t *testing.T) {
	svc, path := cashflowSnapshotService(t)
	before, err := cashflowSummaryWithin(t, svc, cashflowSnapshotTimeout)
	if err != nil {
		t.Fatalf("CashflowSummary before write: %v", err)
	}
	svc.cashflowSnapshotHook = func() { cashflowSnapshotInsertOther(t, path) }
	during, err := cashflowSummaryWithin(t, svc, cashflowSnapshotTimeout)
	svc.cashflowSnapshotHook = nil
	if err != nil {
		t.Fatalf("CashflowSummary with write between reads: %v", err)
	}
	wantMonths, _ := json.Marshal(before.Months)
	gotMonths, _ := json.Marshal(during.Months)
	if string(wantMonths) != string(gotMonths) {
		t.Fatalf("summary saw a write made between the reads")
	}
	after, err := cashflowSummaryWithin(t, svc, cashflowSnapshotTimeout)
	if err != nil {
		t.Fatalf("CashflowSummary after write: %v", err)
	}
	afterMonths, _ := json.Marshal(after.Months)
	if string(afterMonths) == string(wantMonths) {
		t.Fatalf("the write did not reach the next summary; the test proves nothing")
	}
}

// A failed read inside the snapshot must still release the only connection. Background is used on purpose:
// a cancelled context would trigger the rollback by itself and hide a missing one.
func TestCashflowSnapshotReleasesConnectionAfterFailedRead(t *testing.T) {
	svc, _ := cashflowSnapshotService(t)
	ctx := context.Background()
	if _, err := svc.DB.ExecContext(ctx, `ALTER TABLE transaction_overrides RENAME TO transaction_overrides_broken`); err != nil {
		t.Fatalf("break the overrides table: %v", err)
	}
	if _, err := svc.CashflowSummary(ctx); err == nil {
		t.Fatal("CashflowSummary succeeded on a broken table")
	}
	// Every call after the failure is bounded, so a leaked connection fails the test instead of hanging it.
	bounded, cancel := context.WithTimeout(ctx, cashflowSnapshotTimeout)
	defer cancel()
	if _, err := svc.DB.ExecContext(bounded, `ALTER TABLE transaction_overrides_broken RENAME TO transaction_overrides`); err != nil {
		t.Fatalf("a write after the failed summary did not finish: %v", err)
	}
	var one int
	if err := svc.DB.QueryRowContext(bounded, `SELECT 1`).Scan(&one); err != nil {
		t.Fatalf("a query after the failed summary did not finish: %v", err)
	}
}
