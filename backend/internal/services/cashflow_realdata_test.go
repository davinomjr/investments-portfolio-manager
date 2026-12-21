//go:build realdata

package services

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
)

const (
	cashflowRealDataDBEnv     = "CASHFLOW_REALDATA_DB"
	cashflowRealDataCopyName  = "realdata-copy.db"
	cashflowRealDataSQLiteDrv = "sqlite"
	cashflowRealDataFailTag   = "FAIL"
	cashflowRealDataReadOnly  = "mode=ro"
	cashflowRealDataPathMsg   = "database file not found: set CASHFLOW_REALDATA_DB to an absolute path"
)

// TestCashflowRealData runs the cash flow checks against the owner's database. The owner's
// file is opened read-only and copied with VACUUM INTO. Only the copy is migrated, configured
// and written, and it gets the same config and history reset as the app at startup.
// The report prints counts and PASS/FAIL only.
func TestCashflowRealData(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatal("cash flow real-data check panicked")
		}
	}()
	path := strings.TrimSpace(os.Getenv(cashflowRealDataDBEnv))
	if path == "" {
		t.Skip("set " + cashflowRealDataDBEnv + " to the local database file to run this check")
	}
	if !filepath.IsAbs(path) {
		t.Fatal(cashflowRealDataPathMsg)
	}
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		t.Fatal(cashflowRealDataPathMsg)
	}

	ctx := context.Background()
	uri := url.URL{Scheme: "file", Path: path, RawQuery: cashflowRealDataReadOnly}
	src, err := sql.Open(cashflowRealDataSQLiteDrv, uri.String())
	if err != nil {
		t.Fatal("open local database failed")
	}
	defer src.Close()
	copyPath := filepath.Join(t.TempDir(), cashflowRealDataCopyName)
	if _, err := src.ExecContext(ctx, "VACUUM INTO ?", copyPath); err != nil {
		t.Fatal("copy local database failed")
	}

	copied, err := db.OpenSQLite(copyPath)
	if err != nil {
		t.Fatal("open database copy failed")
	}
	defer copied.Close()
	if err := db.Migrate(copied); err != nil {
		t.Fatal("migrate database copy failed")
	}

	cfg := config.Load()
	cashflow, err := config.LoadCashflow()
	if err != nil {
		t.Fatal("load cash flow config failed: check the CASHFLOW_* environment variables")
	}
	cfg.Cashflow = cashflow
	if _, err := db.ResetHistoryOnSourceChange(copied, cfg.Cashflow.SourceComplete(), cfg.Cashflow.SourceFingerprint()); err != nil {
		t.Fatal("cash flow history reset on the database copy failed")
	}
	if len(cfg.PluggyItemIDs) == 0 {
		t.Fatal("no configured items: FAIL")
	}
	svc := New(copied, cfg)

	r, err := cashflowRealDataReport(ctx, svc)
	if err != nil {
		t.Fatal("cash flow real-data check could not read the database copy")
	}
	failed := 0
	for _, line := range r.lines() {
		t.Log(line)
		if strings.Contains(line, cashflowRealDataFailTag) {
			failed++
		}
	}
	if failed > 0 {
		t.Fatalf("cash flow real-data check: %d lines FAIL", failed)
	}
}
