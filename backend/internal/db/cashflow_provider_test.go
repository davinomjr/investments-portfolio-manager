package db

import (
	"database/sql"
	"testing"
)

func openProviderTestDB(t *testing.T) *sql.DB {
	t.Helper()
	database, err := OpenSQLite(t.TempDir() + "/provider.db")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := Migrate(database); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return database
}

func seedProviderAccount(t *testing.T, database *sql.DB, id, item string) {
	t.Helper()
	if _, err := database.Exec(`INSERT INTO accounts(id, item_id, type, synced_at, history_complete_at) VALUES(?, ?, 'BANK', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`, id, item); err != nil {
		t.Fatalf("seed account: %v", err)
	}
}

// setProviderHistory stands in for a full-history fetch that finished.
func setProviderHistory(t *testing.T, database *sql.DB, id string) {
	t.Helper()
	if _, err := database.Exec(`UPDATE accounts SET history_complete_at = '2026-12-20T00:00:00Z' WHERE id = ?`, id); err != nil {
		t.Fatalf("set history of %s: %v", id, err)
	}
}

func historySet(t *testing.T, database *sql.DB, id string) bool {
	t.Helper()
	var history sql.NullString
	if err := database.QueryRow(`SELECT history_complete_at FROM accounts WHERE id = ?`, id).Scan(&history); err != nil {
		t.Fatalf("read history of %s: %v", id, err)
	}
	return history.Valid && history.String != ""
}

func activationRow(t *testing.T, database *sql.DB) (string, bool) {
	t.Helper()
	var item string
	err := database.QueryRow(`SELECT item_id FROM cashflow_provider_activation WHERE id = 1`).Scan(&item)
	if err == sql.ErrNoRows {
		return "", false
	}
	if err != nil {
		t.Fatalf("read activation: %v", err)
	}
	return item, true
}

// Each step is one start. refill lists accounts whose full history finished before the start.
func TestSyncProviderActivationSteps(t *testing.T) {
	const (
		itemA = "item-a"
		itemB = "item-b"
		accA  = "acc-a"
		accB  = "acc-b"
		other = "acc-other"
	)
	steps := []struct {
		name        string
		itemID      string
		listed      bool
		refill      []string
		wantChanged bool
		wantRow     string
		wantOn      bool
		wantHistA   bool
		wantHistB   bool
	}{
		{name: "off with no row changes nothing", itemID: itemA, listed: false, wantRow: "", wantHistA: true, wantHistB: true},
		{name: "listed before the variables then set clears history", itemID: itemA, listed: true, wantChanged: true, wantRow: itemA, wantOn: true, wantHistA: false, wantHistB: true},
		{name: "same item on the next start keeps the row and history", itemID: itemA, listed: true, refill: []string{accA}, wantRow: itemA, wantOn: true, wantHistA: true, wantHistB: true},
		{name: "item changed to B clears B only", itemID: itemB, listed: true, refill: []string{accB}, wantChanged: true, wantRow: itemB, wantOn: true, wantHistA: true, wantHistB: false},
		{name: "item changed back to A clears A", itemID: itemA, listed: true, wantChanged: true, wantRow: itemA, wantOn: true, wantHistA: false, wantHistB: false},
		{name: "switched off deletes the row", itemID: itemA, listed: false, wantChanged: true, wantRow: "", wantHistA: false, wantHistB: false},
		{name: "configured but not listed is off too", itemID: itemA, listed: false, wantRow: "", wantHistA: false, wantHistB: false},
		{name: "on again after off clears history", itemID: itemA, listed: true, refill: []string{accA}, wantChanged: true, wantRow: itemA, wantOn: true, wantHistA: false, wantHistB: false},
	}
	database := openProviderTestDB(t)
	seedProviderAccount(t, database, accA, itemA)
	seedProviderAccount(t, database, accB, itemB)
	seedProviderAccount(t, database, other, "item-other")
	for _, step := range steps {
		for _, id := range step.refill {
			setProviderHistory(t, database, id)
		}
		changed, err := SyncProviderActivation(database, step.itemID, step.listed, "2026-12-24T10:00:00Z")
		if err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		if changed != step.wantChanged {
			t.Errorf("%s: changed=%v, want %v", step.name, changed, step.wantChanged)
		}
		row, on := activationRow(t, database)
		if on != step.wantOn || row != step.wantRow {
			t.Errorf("%s: row=%q on=%v, want row=%q on=%v", step.name, row, on, step.wantRow, step.wantOn)
		}
		if got := historySet(t, database, accA); got != step.wantHistA {
			t.Errorf("%s: item A history set=%v, want %v", step.name, got, step.wantHistA)
		}
		if got := historySet(t, database, accB); got != step.wantHistB {
			t.Errorf("%s: item B history set=%v, want %v", step.name, got, step.wantHistB)
		}
		if !historySet(t, database, other) {
			t.Errorf("%s: an unrelated item's history was cleared", step.name)
		}
	}
}

func TestSyncProviderActivationKeepsReadyAtOnSameItem(t *testing.T) {
	database := openProviderTestDB(t)
	if _, err := SyncProviderActivation(database, "item-a", true, "2026-12-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`UPDATE cashflow_provider_activation SET ready_at = '2026-12-02T00:00:00Z' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := SyncProviderActivation(database, "item-a", true, "2026-12-24T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	var ready sql.NullString
	if err := database.QueryRow(`SELECT ready_at FROM cashflow_provider_activation WHERE id = 1`).Scan(&ready); err != nil {
		t.Fatal(err)
	}
	if ready.String != "2026-12-02T00:00:00Z" {
		t.Errorf("ready_at=%q after a start on the same item, want it kept", ready.String)
	}
}
