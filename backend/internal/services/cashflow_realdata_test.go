//go:build realdata

package services

import (
	"context"
	"database/sql"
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
	cashflowRealDataReadOnly  = "?mode=ro"
	cashflowRealDataSQLiteDrv = "sqlite"
	cashflowRealDataFailTag   = "FAIL"
)

// TestCashflowRealData runs the cash flow checks against the owner's database. The owner's
// file is opened read-only and copied with VACUUM INTO, so only the copy is migrated or written.
// The report prints counts and PASS/FAIL only.
func TestCashflowRealData(t *testing.T) {
	path := strings.TrimSpace(os.Getenv(cashflowRealDataDBEnv))
	if path == "" {
		t.Skip("set " + cashflowRealDataDBEnv + " to the local database file to run this check")
	}
	ctx := context.Background()
	copyPath := filepath.Join(t.TempDir(), cashflowRealDataCopyName)

	src, err := sql.Open(cashflowRealDataSQLiteDrv, "file:"+path+cashflowRealDataReadOnly)
	if err != nil {
		t.Fatal("open local database failed")
	}
	defer src.Close()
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
	if len(cfg.PluggyItemIDs) == 0 {
		t.Fatal("no configured items: FAIL")
	}
	svc := New(copied, cfg)

	r, err := cashflowRealDataReport(ctx, svc)
	if err != nil {
		t.Fatal("cash flow real-data check could not load the database copy")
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
