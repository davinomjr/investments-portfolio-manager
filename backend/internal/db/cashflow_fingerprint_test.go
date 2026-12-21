package db

import (
	"bytes"
	"database/sql"
	"errors"
	"log"
	"regexp"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

const (
	fakeSalaryISPB      = "77700001"
	fakeProviderCompany = "99888777000166"
	fakeProviderISPB    = "77700002"
	fakeMarketplaceISPB = "77700003"
	fakeConnectedISPB   = "77700004"
)

var fakeFingerprintEntries = []string{
	fakeSalaryISPB,
	fakeProviderCompany,
	fakeProviderISPB,
	fakeMarketplaceISPB,
	fakeConnectedISPB,
	"77700005",
	"99888777000167",
	"77700006",
	"77700007",
	"77700008",
}

func fingerprintBaseConfig() config.CashflowConfig {
	return config.CashflowConfig{
		SalaryISPBs:        []string{fakeSalaryISPB},
		ProviderCompanyIDs: []string{fakeProviderCompany},
		ProviderISPBs:      []string{fakeProviderISPB},
		MarketplaceISPBs:   []string{fakeMarketplaceISPB},
		ConnectedISPBs:     []string{fakeConnectedISPB},
	}
}

func seedFingerprintAccounts(t *testing.T, database *sql.DB) {
	t.Helper()
	for _, id := range []string{"acc-a", "acc-b"} {
		if _, err := database.Exec(`INSERT INTO accounts(id, item_id, type, synced_at, history_complete_at, history_first_complete_at)
			VALUES(?, 'item-1', 'BANK', '2026-01-01T00:00:00Z', '2026-12-01T00:00:00Z', '2026-11-01T00:00:00Z')`, id); err != nil {
			t.Fatalf("insert account %s: %v", id, err)
		}
	}
}

func setFingerprintHistoryComplete(t *testing.T, database *sql.DB) {
	t.Helper()
	if _, err := database.Exec(`UPDATE accounts SET history_complete_at = '2026-12-01T00:00:00Z'`); err != nil {
		t.Fatalf("set history_complete_at: %v", err)
	}
}

func completedFingerprintAccounts(t *testing.T, database *sql.DB) int {
	t.Helper()
	var n int
	if err := database.QueryRow(`SELECT COUNT(*) FROM accounts WHERE history_complete_at IS NOT NULL`).Scan(&n); err != nil {
		t.Fatalf("count completed accounts: %v", err)
	}
	return n
}

func storedSourceFingerprint(t *testing.T, database *sql.DB) (string, bool) {
	t.Helper()
	var value string
	err := database.QueryRow(`SELECT value FROM cashflow_meta WHERE key = 'source_fingerprint'`).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false
	}
	if err != nil {
		t.Fatalf("read source_fingerprint: %v", err)
	}
	return value, true
}

func captureResetLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })
	return &buf
}

func TestResetHistoryOnSourceChangeFirstRun(t *testing.T) {
	database := openMigrated(t)
	seedFingerprintAccounts(t, database)
	fp := fingerprintBaseConfig().SourceFingerprint()
	firstBefore := dumpRows(t, database, `SELECT id, history_first_complete_at FROM accounts ORDER BY id`)

	changed, err := ResetHistoryOnSourceChange(database, true, fp)
	if err != nil {
		t.Fatalf("ResetHistoryOnSourceChange: %v", err)
	}
	if !changed {
		t.Fatal("first run with empty meta: changed = false, want true")
	}
	if n := completedFingerprintAccounts(t, database); n != 0 {
		t.Errorf("history_complete_at still set on %d accounts, want 0", n)
	}
	if got := dumpRows(t, database, `SELECT id, history_first_complete_at FROM accounts ORDER BY id`); got != firstBefore {
		t.Errorf("history_first_complete_at changed:\nbefore:\n%s\nafter:\n%s", firstBefore, got)
	}
	if got, ok := storedSourceFingerprint(t, database); !ok || got != fp {
		t.Errorf("stored fingerprint = %q (present %v), want %q", got, ok, fp)
	}
}

func TestResetHistoryOnSourceChangeSameFingerprintChangesNothing(t *testing.T) {
	database := openMigrated(t)
	seedFingerprintAccounts(t, database)
	fp := fingerprintBaseConfig().SourceFingerprint()
	if _, err := ResetHistoryOnSourceChange(database, true, fp); err != nil {
		t.Fatalf("first call: %v", err)
	}

	setFingerprintHistoryComplete(t, database)
	changed, err := ResetHistoryOnSourceChange(database, true, fp)
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	if changed {
		t.Error("same fingerprint: changed = true, want false")
	}
	if n := completedFingerprintAccounts(t, database); n != 2 {
		t.Errorf("history_complete_at set on %d accounts, want 2 (untouched)", n)
	}
}

func TestResetHistoryOnSourceChangeEachListChangeResets(t *testing.T) {
	changes := []struct {
		name   string
		change func(*config.CashflowConfig)
	}{
		{"salary list", func(c *config.CashflowConfig) { c.SalaryISPBs = append(c.SalaryISPBs, "77700005") }},
		{"provider company list", func(c *config.CashflowConfig) {
			c.ProviderCompanyIDs = append(c.ProviderCompanyIDs, "99888777000167")
		}},
		{"provider ISPB list", func(c *config.CashflowConfig) { c.ProviderISPBs = append(c.ProviderISPBs, "77700006") }},
		{"marketplace list", func(c *config.CashflowConfig) { c.MarketplaceISPBs = append(c.MarketplaceISPBs, "77700007") }},
		{"connected list", func(c *config.CashflowConfig) { c.ConnectedISPBs = append(c.ConnectedISPBs, "77700008") }},
	}
	for _, tc := range changes {
		t.Run(tc.name, func(t *testing.T) {
			database := openMigrated(t)
			seedFingerprintAccounts(t, database)
			base := fingerprintBaseConfig()
			if _, err := ResetHistoryOnSourceChange(database, true, base.SourceFingerprint()); err != nil {
				t.Fatalf("base call: %v", err)
			}

			setFingerprintHistoryComplete(t, database)
			changed := fingerprintBaseConfig()
			tc.change(&changed)
			fp := changed.SourceFingerprint()
			got, err := ResetHistoryOnSourceChange(database, true, fp)
			if err != nil {
				t.Fatalf("changed call: %v", err)
			}
			if !got {
				t.Fatal("changed list: changed = false, want true")
			}
			if n := completedFingerprintAccounts(t, database); n != 0 {
				t.Errorf("history_complete_at still set on %d accounts, want 0", n)
			}
			if stored, ok := storedSourceFingerprint(t, database); !ok || stored != fp {
				t.Errorf("stored fingerprint not updated to the changed configuration")
			}
		})
	}
}

func TestResetHistoryOnSourceChangeIncompleteStoresNothing(t *testing.T) {
	t.Run("empty meta", func(t *testing.T) {
		database := openMigrated(t)
		seedFingerprintAccounts(t, database)
		fp := fingerprintBaseConfig().SourceFingerprint()

		changed, err := ResetHistoryOnSourceChange(database, false, fp)
		if err != nil {
			t.Fatalf("ResetHistoryOnSourceChange: %v", err)
		}
		if changed {
			t.Error("incomplete source: changed = true, want false")
		}
		if n := completedFingerprintAccounts(t, database); n != 2 {
			t.Errorf("history_complete_at set on %d accounts, want 2 (untouched)", n)
		}
		if _, ok := storedSourceFingerprint(t, database); ok {
			t.Error("incomplete source wrote source_fingerprint, want no write")
		}
	})

	t.Run("older fingerprint kept", func(t *testing.T) {
		database := openMigrated(t)
		seedFingerprintAccounts(t, database)
		oldFP := fingerprintBaseConfig().SourceFingerprint()
		if _, err := ResetHistoryOnSourceChange(database, true, oldFP); err != nil {
			t.Fatalf("base call: %v", err)
		}

		setFingerprintHistoryComplete(t, database)
		changed := fingerprintBaseConfig()
		changed.SalaryISPBs = append(changed.SalaryISPBs, "77700005")
		did, err := ResetHistoryOnSourceChange(database, false, changed.SourceFingerprint())
		if err != nil {
			t.Fatalf("incomplete call: %v", err)
		}
		if did {
			t.Error("incomplete source: changed = true, want false")
		}
		if n := completedFingerprintAccounts(t, database); n != 2 {
			t.Errorf("history_complete_at set on %d accounts, want 2 (untouched)", n)
		}
		if stored, _ := storedSourceFingerprint(t, database); stored != oldFP {
			t.Error("incomplete source overwrote the stored fingerprint")
		}
	})
}

func TestResetHistoryOnSourceChangeIncompleteThenComplete(t *testing.T) {
	database := openMigrated(t)
	seedFingerprintAccounts(t, database)
	fp := fingerprintBaseConfig().SourceFingerprint()

	if changed, err := ResetHistoryOnSourceChange(database, false, fp); err != nil || changed {
		t.Fatalf("incomplete call: changed = %v, err = %v; want false, nil", changed, err)
	}
	changed, err := ResetHistoryOnSourceChange(database, true, fp)
	if err != nil {
		t.Fatalf("complete call: %v", err)
	}
	if !changed {
		t.Fatal("complete call after incomplete: changed = false, want true")
	}
	if n := completedFingerprintAccounts(t, database); n != 0 {
		t.Errorf("history_complete_at still set on %d accounts, want 0", n)
	}
}

func TestResetHistoryOnSourceChangeRollsBackOnFailure(t *testing.T) {
	t.Run("meta write fails after accounts cleared", func(t *testing.T) {
		database := openMigrated(t)
		seedFingerprintAccounts(t, database)
		if _, err := database.Exec(`CREATE TRIGGER fail_meta BEFORE INSERT ON cashflow_meta BEGIN SELECT RAISE(ABORT, 'forced'); END;`); err != nil {
			t.Fatalf("create trigger: %v", err)
		}
		before := dumpRows(t, database, `SELECT id, history_complete_at FROM accounts ORDER BY id`)

		changed, err := ResetHistoryOnSourceChange(database, true, fingerprintBaseConfig().SourceFingerprint())
		if err == nil {
			t.Fatal("expected an error from the failing meta write")
		}
		if changed {
			t.Error("failed reset: changed = true, want false")
		}
		if got := dumpRows(t, database, `SELECT id, history_complete_at FROM accounts ORDER BY id`); got != before {
			t.Errorf("history_complete_at changed despite rollback:\nbefore:\n%s\nafter:\n%s", before, got)
		}
	})

	t.Run("meta unreadable", func(t *testing.T) {
		database := openMigrated(t)
		seedFingerprintAccounts(t, database)
		if _, err := database.Exec(`DROP TABLE cashflow_meta`); err != nil {
			t.Fatalf("drop cashflow_meta: %v", err)
		}

		changed, err := ResetHistoryOnSourceChange(database, true, fingerprintBaseConfig().SourceFingerprint())
		if err == nil {
			t.Fatal("expected an error when cashflow_meta is missing")
		}
		if changed {
			t.Error("failed reset: changed = true, want false")
		}
		if errors.Unwrap(err) == nil {
			t.Errorf("error does not wrap the driver error: %v", err)
		}
		if !strings.Contains(err.Error(), "no such table") {
			t.Errorf("error lost the SQLite cause: %v", err)
		}
		for _, entry := range fakeFingerprintEntries {
			if strings.Contains(err.Error(), entry) {
				t.Errorf("error contains a configuration entry")
			}
		}
		if n := completedFingerprintAccounts(t, database); n != 2 {
			t.Errorf("history_complete_at set on %d accounts, want 2 (untouched)", n)
		}
	})
}

func TestResetHistoryOnSourceChangeLeaksNoValues(t *testing.T) {
	database := openMigrated(t)
	seedFingerprintAccounts(t, database)
	logs := captureResetLog(t)
	fp := fingerprintBaseConfig().SourceFingerprint()

	if changed, err := ResetHistoryOnSourceChange(database, true, fp); err != nil || !changed {
		t.Fatalf("reset: changed = %v, err = %v; want true, nil", changed, err)
	}

	var rows int
	if err := database.QueryRow(`SELECT COUNT(*) FROM cashflow_meta`).Scan(&rows); err != nil {
		t.Fatalf("count cashflow_meta: %v", err)
	}
	if rows != 1 {
		t.Errorf("cashflow_meta rows = %d, want 1", rows)
	}
	value, ok := storedSourceFingerprint(t, database)
	if !ok {
		t.Fatal("source_fingerprint missing after reset")
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(value) {
		t.Errorf("stored fingerprint is not 64 lowercase hex characters")
	}
	for _, entry := range fakeFingerprintEntries {
		if strings.Contains(value, entry) {
			t.Errorf("stored fingerprint contains a configuration entry")
		}
		if strings.Contains(logs.String(), entry) {
			t.Errorf("log output contains a configuration entry")
		}
	}
	if !strings.Contains(logs.String(), "cashflow: source configuration changed, history will be refetched") {
		t.Errorf("reset log line missing, got %q", logs.String())
	}
}

func TestResetHistoryOnSourceChangeKeepsOverrides(t *testing.T) {
	database := openMigrated(t)
	seedFingerprintAccounts(t, database)
	if _, err := database.Exec(`INSERT INTO transaction_overrides(transaction_id, category, updated_at) VALUES
		('tx-1', 'food', '2026-01-01T00:00:00Z'),
		('tx-2', 'transport', '2026-01-02T00:00:00Z')`); err != nil {
		t.Fatalf("insert transaction_overrides: %v", err)
	}
	if _, err := database.Exec(`INSERT INTO cashflow_category_map(pluggy_category_id, class, owner_category) VALUES
		('cat-1', 'spending', 'food'),
		('cat-2', 'income', '')`); err != nil {
		t.Fatalf("insert cashflow_category_map: %v", err)
	}
	const overridesQuery = `SELECT transaction_id, category, updated_at FROM transaction_overrides ORDER BY transaction_id`
	const mapQuery = `SELECT pluggy_category_id, class, owner_category FROM cashflow_category_map WHERE pluggy_category_id IN ('cat-1', 'cat-2') ORDER BY pluggy_category_id`
	overridesBefore := dumpRows(t, database, overridesQuery)
	mapBefore := dumpRows(t, database, mapQuery)

	if changed, err := ResetHistoryOnSourceChange(database, true, fingerprintBaseConfig().SourceFingerprint()); err != nil || !changed {
		t.Fatalf("reset: changed = %v, err = %v; want true, nil", changed, err)
	}

	if got := dumpRows(t, database, overridesQuery); got != overridesBefore {
		t.Errorf("transaction_overrides changed:\nbefore:\n%s\nafter:\n%s", overridesBefore, got)
	}
	if got := dumpRows(t, database, mapQuery); got != mapBefore {
		t.Errorf("cashflow_category_map changed:\nbefore:\n%s\nafter:\n%s", mapBefore, got)
	}
}
