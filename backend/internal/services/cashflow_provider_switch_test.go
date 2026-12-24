package services

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"investments-portfolio-manager/backend/internal/db"
)

// providerStateDB is a migrated database with no accounts, for reads of the provider state.
func providerStateDB(t *testing.T) *sql.DB {
	t.Helper()
	database, err := db.OpenSQLite(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := db.Migrate(database); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return database
}

// cashflowMarkReady stores the state a ready provider item has: configured with its markers, listed, and an
// activation row for that item with ready_at set. Tests use it to switch the provider side on.
func cashflowMarkReady(t *testing.T, svc *Service, item string) {
	t.Helper()
	svc.Config.Cashflow.ProviderItemID = item
	svc.Config.Cashflow.ProviderRSUMarkers = []string{"rsu fake"}
	svc.Config.Cashflow.ProviderBrokerMarkers = []string{"broker fake"}
	if !svc.providerListed(item) {
		svc.Config.PluggyItemIDs = append(svc.Config.PluggyItemIDs, item)
	}
	if _, err := svc.DB.ExecContext(context.Background(), `INSERT OR REPLACE INTO cashflow_provider_activation(id, item_id, activated_at, ready_at)
		VALUES(1, ?, '2026-12-01T00:00:00Z', '2026-12-02T00:00:00Z')`, item); err != nil {
		t.Fatalf("store ready state: %v", err)
	}
}
