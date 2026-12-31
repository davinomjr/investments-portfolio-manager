package main

import (
	"bytes"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/db"
)

// The binary runs with an explicit environment in a temp directory. Startup must keep serving with a bad
// CASHFLOW_RULES, so each run waits for /health and then stops with SIGTERM, which exits 0.
const (
	startupTimeout = 90 * time.Second
	startupNeedle  = "needlezq"
	validRule      = `{"id":"a_1","match":"fake tx","account_type":"BANK","class":"card_payment"}`
	validRulesEnv  = "CASHFLOW_RULES=[" + validRule + "]"
	markerCountSQL = `SELECT COUNT(*) FROM cashflow_meta WHERE key = 'rules_imported'`
	ruleCountSQL   = `SELECT COUNT(*) FROM cashflow_rules`

	failRulesTriggerSQL     = `CREATE TRIGGER fail_rules BEFORE INSERT ON cashflow_rules BEGIN SELECT RAISE(ABORT, 'forced'); END;`
	dropFailRulesTriggerSQL = `DROP TRIGGER fail_rules`

	importedOneLog        = "cashflow rules imported: 1"
	parseFailedLog        = "cashflow rules import failed: CASHFLOW_RULES rule 2: unknown key"
	seedFailedLog         = "cashflow rules import failed: CASHFLOW_RULES rule 2: unknown category"
	databaseImportFailLog = "cashflow rules import failed: CASHFLOW_RULES import: database error"
)

func buildAPI(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "api")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return bin
}

func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	return addr
}

func healthy(addr string) bool {
	resp, err := http.Get("http://" + addr + "/health")
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// serveAPI starts the binary in dir with extraEnv, waits for /health, then sends SIGTERM. It returns the
// process output and fails unless the process served and then exited 0.
func serveAPI(t *testing.T, bin, dir string, extraEnv ...string) string {
	t.Helper()
	addr := freeAddr(t)
	var out bytes.Buffer
	cmd := exec.Command(bin)
	cmd.Dir = dir
	cmd.Stdout = &out
	cmd.Stderr = &out
	cmd.Env = append([]string{
		"DATABASE_URL=" + filepath.Join(dir, "portfolio.db"),
		"DATA_CACHE_DIR=" + filepath.Join(dir, "cache"),
		"ADDR=" + addr,
		"HOME=" + dir,
		"AUTH_JWT_SECRET=" + startupSecret,
	}, extraEnv...)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start api: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	deadline := time.Now().Add(startupTimeout)
	for !healthy(addr) {
		select {
		case err := <-done:
			t.Fatalf("api exited before serving: %v\n%s", err, out.String())
		default:
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			<-done
			t.Fatalf("api did not serve within %s\n%s", startupTimeout, out.String())
		}
		time.Sleep(50 * time.Millisecond)
	}

	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("signal api: %v", err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("api did not exit cleanly after SIGTERM: %v\n%s", err, out.String())
		}
	case <-time.After(startupTimeout):
		_ = cmd.Process.Kill()
		<-done
		t.Fatalf("api did not stop within %s\n%s", startupTimeout, out.String())
	}
	return out.String()
}

// execSQL migrates the database in dir and runs stmt. It runs only between api runs.
func execSQL(t *testing.T, dir, stmt string) {
	t.Helper()
	database, err := db.OpenSQLite(filepath.Join(dir, "portfolio.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer func() { _ = database.Close() }()
	if err := db.Migrate(database); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := database.Exec(stmt); err != nil {
		t.Fatalf("exec: %v", err)
	}
}

func queryCount(t *testing.T, dir, query string) int {
	t.Helper()
	database, err := db.OpenSQLite(filepath.Join(dir, "portfolio.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer func() { _ = database.Close() }()
	var n int
	if err := database.QueryRow(query).Scan(&n); err != nil {
		t.Fatalf("query: %v", err)
	}
	return n
}

func TestStartupServesWithBadCashflowRules(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the binary")
	}
	bin := buildAPI(t)
	tests := []struct {
		name    string
		rules   string
		message string
	}{
		{
			name:    "parse failure",
			rules:   `[` + validRule + `,{"id":"needle_id","match":"needlezq text","account_type":"BANK","directon":"debit","class":"card_payment"}]`,
			message: parseFailedLog,
		},
		{
			name:    "seed failure",
			rules:   `[` + validRule + `,{"id":"needle_id","match":"needlezq text","account_type":"BANK","category":"No Such Category needlezq"}]`,
			message: seedFailedLog,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			out := serveAPI(t, bin, dir, "CASHFLOW_RULES="+tt.rules)
			if !strings.Contains(out, tt.message) {
				t.Fatalf("output does not contain %q\n%s", tt.message, out)
			}
			for _, banned := range []string{startupNeedle, "needle_id", "fake tx"} {
				if strings.Contains(out, banned) {
					t.Fatalf("output contains %q\n%s", banned, out)
				}
			}
			if n := queryCount(t, dir, markerCountSQL); n != 0 {
				t.Fatalf("marker set after a failed import")
			}
			// The marker is absent, so a corrected value imports on the next start.
			out = serveAPI(t, bin, dir, validRulesEnv)
			if !strings.Contains(out, importedOneLog) {
				t.Fatalf("corrected value not imported\n%s", out)
			}
		})
	}
}

func TestStartupServesWhenCashflowImportFailsInDatabase(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the binary")
	}
	bin := buildAPI(t)
	dir := t.TempDir()
	execSQL(t, dir, failRulesTriggerSQL)
	out := serveAPI(t, bin, dir, validRulesEnv)
	if !strings.Contains(out, databaseImportFailLog) {
		t.Fatalf("output does not contain %q\n%s", databaseImportFailLog, out)
	}
	if strings.Contains(out, "fake tx") || strings.Contains(out, "forced") {
		t.Fatalf("output names the rule or the database error text\n%s", out)
	}
	if n := queryCount(t, dir, markerCountSQL); n != 0 {
		t.Fatalf("marker set after a failed import")
	}

	execSQL(t, dir, dropFailRulesTriggerSQL)
	out = serveAPI(t, bin, dir, validRulesEnv)
	if !strings.Contains(out, importedOneLog) {
		t.Fatalf("corrected value not imported\n%s", out)
	}
}

func TestStartupImportsCashflowRulesOnce(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the binary")
	}
	bin := buildAPI(t)
	dir := t.TempDir()

	out := serveAPI(t, bin, dir, validRulesEnv)
	if !strings.Contains(out, importedOneLog) {
		t.Fatalf("first start did not import\n%s", out)
	}
	if n := queryCount(t, dir, ruleCountSQL); n != 1 {
		t.Fatalf("rows after first start = %d, want 1", n)
	}

	out = serveAPI(t, bin, dir, validRulesEnv)
	if strings.Contains(out, "cashflow rules imported") {
		t.Fatalf("second start imported again\n%s", out)
	}
	if n := queryCount(t, dir, ruleCountSQL); n != 1 {
		t.Fatalf("rows after second start = %d, want 1", n)
	}
	if n := queryCount(t, dir, markerCountSQL); n != 1 {
		t.Fatalf("marker rows = %d, want 1", n)
	}
}

func TestStartupWithoutCashflowRulesSetsNoMarker(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the binary")
	}
	bin := buildAPI(t)
	dir := t.TempDir()
	serveAPI(t, bin, dir)
	if n := queryCount(t, dir, markerCountSQL); n != 0 {
		t.Fatalf("marker set with no variable")
	}

	out := serveAPI(t, bin, dir, validRulesEnv)
	if !strings.Contains(out, importedOneLog) {
		t.Fatalf("rules added later were not imported\n%s", out)
	}
}
