package cashflowfake

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/services"
	"investments-portfolio-manager/backend/internal/testfixture"
)

const (
	testDBFile      = "fake.db"
	testMinRows     = 200
	testMonthCount  = 12
	testCountSQL    = `SELECT COUNT(*) FROM transactions`
	testDescSQL     = `SELECT description FROM transactions WHERE description <> ''`
	testTxDumpSQL   = `SELECT id, date, amount, account_id, pluggy_category_id FROM transactions ORDER BY id`
	testBillDumpSQL = `SELECT id, due_date, closing_date, total_amount, account_id FROM credit_card_bills ORDER BY id`
	separator       = "|"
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

// A query string or a file: URI would make the driver open another file than the one created, so the
// refusal must come before anything is created, and the existing file must stay as it is.
func TestBuildRefusesDriverURIPaths(t *testing.T) {
	day, err := ParseToday(testToday())
	if err != nil {
		t.Fatalf("parse today: %v", err)
	}
	for _, suffix := range []string{"?x=1", "?mode=rw"} {
		t.Run(suffix, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, testDBFile)
			if err := os.WriteFile(path, []byte("existing"), 0o600); err != nil {
				t.Fatalf("write existing file: %v", err)
			}
			_, err := Build(context.Background(), Options{DBPath: path + suffix, Today: day})
			if err == nil || err.Error() != errPathURI {
				t.Fatalf("error = %v, want %q", err, errPathURI)
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != "existing" {
				t.Fatalf("existing file changed: %q, %v", got, err)
			}
			if _, err := os.Stat(path + suffix); !os.IsNotExist(err) {
				t.Fatalf("a file named with the query was created: %v", err)
			}
		})
	}
	dir := t.TempDir()
	uri := "file:" + filepath.Join(dir, testDBFile)
	if _, err := Build(context.Background(), Options{DBPath: uri, Today: day}); err == nil || err.Error() != errPathURI {
		t.Fatalf("file: path error = %v, want %q", err, errPathURI)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("file: path created %d entries in the directory: %v", len(entries), err)
	}
}

func TestBuildRemovesFileWhenSyncFails(t *testing.T) {
	saved := syncJob
	syncJob = func(context.Context, *sql.DB, *services.Service) error {
		return errors.New("injected sync failure")
	}
	t.Cleanup(func() { syncJob = saved })

	path := filepath.Join(t.TempDir(), testDBFile)
	day, err := ParseToday(testFixedToday)
	if err != nil {
		t.Fatalf("parse today: %v", err)
	}
	if _, err := Build(context.Background(), Options{DBPath: path, Today: day}); err == nil {
		t.Fatal("build succeeded, want the injected failure")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("stat after failed build = %v, want the file removed", err)
	}
}

// dumpRows returns every row of query as one line per row, columns joined by
// a pipe. synced_at is left out of the dump queries because it is wall-clock.
func dumpRows(t *testing.T, path, query string) []string {
	t.Helper()
	database, err := db.OpenSQLite(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer func() { _ = database.Close() }()
	rows, err := database.Query(query)
	if err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatalf("columns: %v", err)
	}
	var out []string
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("scan: %v", err)
		}
		parts := make([]string, len(vals))
		for i, v := range vals {
			parts[i] = fmt.Sprint(v)
		}
		out = append(out, strings.Join(parts, separator))
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate: %v", err)
	}
	return out
}

func TestBuildIsDeterministic(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "a.db")
	second := filepath.Join(dir, "b.db")
	testBuild(t, first, testFixedToday)
	testBuild(t, second, testFixedToday)

	for _, query := range []string{testTxDumpSQL, testBillDumpSQL} {
		a := dumpRows(t, first, query)
		b := dumpRows(t, second, query)
		if len(a) == 0 {
			t.Fatalf("query %q returned no rows", query)
		}
		if !slices.Equal(a, b) {
			t.Fatalf("builds with the same day differ for %q: %d and %d rows", query, len(a), len(b))
		}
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
