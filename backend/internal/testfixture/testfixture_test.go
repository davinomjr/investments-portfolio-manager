package testfixture

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

type fakeHelper struct{ calls int }

func (f *fakeHelper) Helper()               {}
func (f *fakeHelper) Fatalf(string, ...any) { f.calls++ }

const transactionsDDL = `CREATE TABLE IF NOT EXISTS transactions (id TEXT PRIMARY KEY, account_id TEXT NOT NULL, date TEXT NOT NULL, description TEXT NOT NULL DEFAULT '', amount REAL NOT NULL, amount_account_currency REAL, type TEXT NOT NULL, status TEXT NOT NULL, pluggy_category_id TEXT NOT NULL DEFAULT '', bill_id TEXT NOT NULL DEFAULT '', own_transfer INTEGER NOT NULL DEFAULT 0 CHECK (own_transfer IN (0,1)), synced_at TEXT NOT NULL);`

func openDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := db.Exec(transactionsDDL); err != nil {
		t.Fatalf("ddl: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}
func TestRow(t *testing.T) {
	h := &fakeHelper{}
	if err := InsertTransaction(h, nil, Row{Description: "lunch"}); err == nil || h.calls != 1 {
		t.Fatalf("expected unprefixed description to fail")
	}
	db := openDB(t)
	h = &fakeHelper{}
	if err := InsertTransaction(h, db, Row{ID: "t1", AccountID: "a", Date: "2026-01-02",
		Description: Description("lunch"), Type: "debit", Status: "posted"}); err != nil || h.calls != 0 {
		t.Fatalf("expected prefixed description to insert")
	}
	var got string
	if err := db.QueryRow(`SELECT description FROM transactions WHERE id = 't1'`).Scan(&got); err != nil || got != Description("lunch") {
		t.Fatalf("description = %q, want %q", got, Description("lunch"))
	}
}
func TestPluggyTransaction(t *testing.T) {
	h := &fakeHelper{}
	if _, err := PluggyTransaction(h, "lunch", 10); err == nil || h.calls != 1 {
		t.Fatalf("expected unprefixed description to fail")
	}
	if _, err := PluggyTransaction(h, Description("lunch"), 10); err != nil || h.calls != 1 {
		t.Fatalf("expected prefixed description to succeed")
	}
}

func TestPluggyTransactionMarshalsDescriptionUnchanged(t *testing.T) {
	h := &fakeHelper{}
	data, err := PluggyTransaction(h, Description("lunch"), 10.5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var got struct {
		Description string  `json:"description"`
		Amount      float64 `json:"amount"`
	}
	if err := json.Unmarshal([]byte(data), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.Description != Description("lunch") {
		t.Fatalf("description = %q, want %q", got.Description, Description("lunch"))
	}
	if got.Amount != 10.5 {
		t.Fatalf("amount = %v, want 10.5", got.Amount)
	}
	if h.calls != 0 {
		t.Fatalf("unexpected Fatalf calls: %d", h.calls)
	}
}
