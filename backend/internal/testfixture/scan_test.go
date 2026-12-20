package testfixture

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const violating = "package cashflow_x\n\nfunc TestX(t *testing.T) {\n\tdb.Exec(\"insert into transactions (id) values ('1')\")\n\tdb.Exec(`{\"description\": \"bad\"}`)\n\trow := Row{Description: \"bad\"}\n}\n"

func TestFindViolations(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "cashflow_v_test.go"), []byte(violating), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cashflow_clean_test.go"), []byte("package cashflow_x\n\nfunc TestClean(t *testing.T) {}\n"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := FindViolations(dir)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	base := filepath.Join(dir, "cashflow_v_test.go")
	want := []string{base + ":4", base + ":5", base + ":6"}
	if len(got) != len(want) {
		t.Fatalf("expected %d violations, got %v", len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}
func scanSource(t *testing.T, src string) []string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "cashflow_case_test.go"), []byte(src), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := FindViolations(dir)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	return got
}

func wrapBody(body string) string {
	return "package cashflow_x\n\nfunc TestX(t *testing.T) {\n\t" + body + "\n}\n"
}

func TestFindViolationsCases(t *testing.T) {
	positives := map[string]string{
		"lowercase insert":      "db.Exec(\"insert into transactions (id) values ('1')\")",
		"insert or ignore":      "db.Exec(\"INSERT OR IGNORE INTO transactions (id) values ('1')\")",
		"insert or replace":     "db.Exec(\"INSERT OR REPLACE INTO transactions (id) values ('1')\")",
		"backtick table name":   "db.Exec(\"INSERT INTO `transactions` (id) values ('1')\")",
		"quoted table name":     "db.Exec(\"INSERT INTO \\\"transactions\\\" (id) values ('1')\")",
		"multi-line insert":     "db.Exec(`INSERT OR IGNORE\n\tINTO transactions (id) values ('1')`)",
		"update description":    "db.Exec(\"UPDATE transactions SET description = 'x'\")",
		"json descriptionRaw":   "db.Exec(`{\"descriptionRaw\": \"x\"}`)",
		"escaped json key":      "const s = \"{\\\"description\\\":\\\"x\\\"}\"",
		"backtick struct value": "row := Row{Description: `x`}",
		"DescriptionRaw field":  "row := Row{DescriptionRaw: \"x\"}",
		"quoted map key":        "m := map[string]string{\"Description\": \"x\"}",
	}
	negatives := map[string]string{
		"Description via helper":                     "row := Row{Description: testfixture.Description(\"x\")}",
		"InsertTransaction call":                     "testfixture.InsertTransaction(h, db, testfixture.Row{ID: \"t1\"})",
		"other table insert":                         "db.Exec(\"insert into accounts (id) values ('1')\")",
		"update other column then later description": "db.Exec(\"UPDATE transactions SET own_transfer = 1\")\n\trow := Row{Description: testfixture.Description(\"x\")}\n\tdb.Exec(\"SELECT description FROM transactions\")",
	}
	for name, body := range positives {
		t.Run("positive/"+name, func(t *testing.T) {
			if got := scanSource(t, wrapBody(body)); len(got) == 0 {
				t.Fatalf("expected a violation for %q", body)
			}
		})
	}
	for name, body := range negatives {
		t.Run("negative/"+name, func(t *testing.T) {
			if got := scanSource(t, wrapBody(body)); len(got) != 0 {
				t.Fatalf("expected no violation for %q, got %v", body, got)
			}
		})
	}
}

func TestFindViolationsCleanBackendTree(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	backendRoot := filepath.Join(filepath.Dir(file), "..", "..")
	got, err := FindViolations(backendRoot)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("expected no violations, got %v", got)
	}
}

func TestFindViolationsReportsTransactionsInsertLine(t *testing.T) {
	src := "package cashflow_x\n\nfunc TestX(t *testing.T) {\n\tdb.Exec(\"insert into accounts (id) values ('1')\")\n\tdb.Exec(\"INSERT INTO transactions (id) values ('1')\")\n}\n"
	got := scanSource(t, src)
	if len(got) != 1 || !strings.HasSuffix(got[0], ":5") {
		t.Fatalf("expected one violation at line 5, got %v", got)
	}
}
