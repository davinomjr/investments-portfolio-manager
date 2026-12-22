package cashflowfake

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/services"
	"investments-portfolio-manager/backend/internal/testfixture"
)

const (
	testDBFile     = "fake.db"
	testMinRows    = 200
	testMonthCount = 12
	testCountSQL   = `SELECT COUNT(*) FROM transactions`
	testDescSQL    = `SELECT description FROM transactions WHERE description <> ''`
)

func testBuild(t *testing.T, path, today string) Result {
	t.Helper()
	day, err := ParseToday(today)
	if err != nil {
		t.Fatalf("parse today: %v", err)
	}
	res, err := Build(context.Background(), Options{DBPath: path, Today: day})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	return res
}

func countRows(t *testing.T, database *sql.DB) int {
	t.Helper()
	var n int
	if err := database.QueryRow(testCountSQL).Scan(&n); err != nil {
		t.Fatalf("count transactions: %v", err)
	}
	return n
}

func TestBuildWritesFakeTransactions(t *testing.T) {
	path := filepath.Join(t.TempDir(), testDBFile)
	testBuild(t, path, testToday())
	database, err := db.OpenSQLite(path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	if n := countRows(t, database); n <= testMinRows {
		t.Fatalf("transactions = %d, want more than %d", n, testMinRows)
	}
	rows, err := database.Query(testDescSQL)
	if err != nil {
		t.Fatalf("query descriptions: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var desc string
		if err := rows.Scan(&desc); err != nil {
			t.Fatalf("scan description: %v", err)
		}
		if !testfixture.HasPrefix(desc) {
			t.Fatalf("description %q lacks the fake prefix", desc)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate descriptions: %v", err)
	}
}

func TestBuildSummaryPasses(t *testing.T) {
	path := filepath.Join(t.TempDir(), testDBFile)
	res := testBuild(t, path, testToday())
	cashflow, err := config.LoadCashflowFrom(envGetter(res.Env))
	if err != nil {
		t.Fatalf("load cashflow env: %v", err)
	}
	database, err := db.OpenSQLite(path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	cfg := config.Config{DefaultUserID: 1, Cashflow: cashflow}
	summary, err := services.New(database, cfg).CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("cashflow summary: %v", err)
	}
	if len(summary.Months) != testMonthCount {
		t.Fatalf("months = %d, want %d", len(summary.Months), testMonthCount)
	}
	today, err := ParseToday(testToday())
	if err != nil {
		t.Fatalf("parse today: %v", err)
	}
	if summary.ThisMonth.Day != today.Day() {
		t.Fatalf("this_month.day = %d, want %d", summary.ThisMonth.Day, today.Day())
	}
}

func TestBuildRefusesExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), testDBFile)
	if err := os.WriteFile(path, []byte("existing"), 0o600); err != nil {
		t.Fatalf("write existing file: %v", err)
	}
	day, err := ParseToday(testToday())
	if err != nil {
		t.Fatalf("parse today: %v", err)
	}
	_, err = Build(context.Background(), Options{DBPath: path, Today: day})
	if err == nil || err.Error() != errExists {
		t.Fatalf("error = %v, want %q", err, errExists)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "existing" {
		t.Fatalf("existing file changed: %q, %v", got, err)
	}
}

func TestBuildIsDeterministic(t *testing.T) {
	dir := t.TempDir()
	first := testBuild(t, filepath.Join(dir, "a.db"), testToday())
	second := testBuild(t, filepath.Join(dir, "b.db"), testToday())

	counts := make([]int, 0, 2)
	for _, res := range []Result{first, second} {
		database, err := db.OpenSQLite(res.DBPath)
		if err != nil {
			t.Fatalf("open %s: %v", res.DBPath, err)
		}
		counts = append(counts, countRows(t, database))
		_ = database.Close()
	}
	if counts[0] != counts[1] {
		t.Fatalf("transaction counts differ: %d and %d", counts[0], counts[1])
	}
}

func TestParseToday(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		wantErr bool
	}{
		{name: "valid day", in: testToday()},
		{name: "wrong layout", in: "22/12/2026", wantErr: true},
		{name: "not a date", in: "tomorrow", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseToday(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && got.Format(time.DateOnly) != tt.in {
				t.Fatalf("day = %s, want %s", got.Format(time.DateOnly), tt.in)
			}
		})
	}
}

func envGetter(env []EnvVar) func(string) string {
	values := map[string]string{}
	for _, e := range env {
		values[e.Name] = e.Value
	}
	return func(name string) string { return values[name] }
}
