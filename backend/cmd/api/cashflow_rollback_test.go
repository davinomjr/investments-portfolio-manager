package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"investments-portfolio-manager/backend/internal/cashflowfake"
	"investments-portfolio-manager/backend/internal/db"
)

// The test runs an old API binary, given by CASHFLOW_ROLLBACK_OLD_BIN, on a database written by this tree.
// Without the variable it is skipped. All data is fake.

const (
	rollbackOldBinEnv = "CASHFLOW_ROLLBACK_OLD_BIN"
	rollbackPassword  = "fake-rollback-password"
	rollbackJWTSecret = "fake-rollback-jwt-secret-0123456789ab"
	rollbackMatch     = "FAKE ROLLBACK MARKER"
	rollbackCategory  = "Fake Rollback Category"
	rollbackWait      = 60 * time.Second
	rollbackStopWait  = 15 * time.Second
)

// rollbackTables are the tables whose contents must survive a rollback and a roll forward.
var rollbackTables = []string{"cashflow_rules", "cashflow_owner_categories", "transaction_overrides"}

type rollbackProc struct {
	t    *testing.T
	cmd  *exec.Cmd
	logs *bytes.Buffer
	done chan error
	base string
	auth *http.Cookie
}

func TestRollbackKeepsCashflowData(t *testing.T) {
	oldBin := os.Getenv(rollbackOldBinEnv)
	if oldBin == "" {
		t.Skipf("set %s to a built old API binary to run", rollbackOldBinEnv)
	}
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "fake.db")
	today, err := cashflowfake.ParseToday("")
	if err != nil {
		t.Fatalf("parse today: %v", err)
	}
	res, err := cashflowfake.Build(ctx, cashflowfake.Options{DBPath: dbPath, Today: today})
	if err != nil {
		t.Fatalf("build fake database: %v", err)
	}
	seed, err := db.OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("open fake database: %v", err)
	}
	if err := cashflowfake.Apply(ctx, seed, cashflowfake.ScenarioRules, today); err != nil {
		t.Fatalf("apply rules scenario: %v", err)
	}
	if err := seed.Close(); err != nil {
		t.Fatalf("close fake database: %v", err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(rollbackPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	env := rollbackEnv(res.Env, dbPath, dir, string(hash))
	newBin := filepath.Join(dir, "api-new")
	if out, err := exec.Command("go", "build", "-o", newBin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build new binary: %v\n%s", err, out)
	}

	// The new code creates the page data that the old code must not lose.
	fresh := startRollbackProc(t, newBin, env)
	fresh.login()
	fresh.expectStatus(http.MethodPost, "/cashflow/rules", fmt.Sprintf(
		`{"match":%q,"account_type":"BANK","direction":"debit","result":{"category":%q},"new_category":%q}`,
		rollbackMatch, rollbackCategory, rollbackCategory), http.StatusCreated)
	ownID, spendID := fresh.pickRows()
	fresh.expectStatus(http.MethodPatch, "/transactions/"+ownID+"/override",
		`{"kind":"move","move_type":"own_transfer"}`, http.StatusOK)
	fresh.expectStatus(http.MethodPatch, "/transactions/"+spendID+"/override",
		fmt.Sprintf(`{"kind":"spending","category":%q}`, rollbackCategory), http.StatusOK)
	fresh.expectStatus(http.MethodGet, "/cashflow/summary", "", http.StatusOK)
	fresh.stop()
	before := rollbackSnapshot(t, dbPath)
	t.Logf("new code wrote: %s", rollbackCounts(before))

	// The old code starts on the same file and runs its own startup with the unchanged variable.
	old := startRollbackProc(t, oldBin, env)
	old.login()
	summary := old.expectStatus(http.MethodGet, "/cashflow/summary", "", http.StatusOK)
	t.Logf("old code summary: status 200, %d bytes", len(summary))
	old.stop()
	afterOld := rollbackSnapshot(t, dbPath)
	t.Logf("after old startup: %s", rollbackCounts(afterOld))
	if afterOld != before {
		t.Fatalf("old startup changed rules, owner categories or overrides\nbefore:\n%s\nafter:\n%s", before, afterOld)
	}

	// Roll forward: the new code reads the same file again.
	back := startRollbackProc(t, newBin, env)
	back.login()
	back.expectStatus(http.MethodGet, "/cashflow/summary", "", http.StatusOK)
	rules := back.expectStatus(http.MethodGet, "/cashflow/rules", "", http.StatusOK)
	if !strings.Contains(string(rules), rollbackCategory) {
		t.Fatalf("rolled-forward rules do not list the owner category")
	}
	back.stop()
	afterForward := rollbackSnapshot(t, dbPath)
	t.Logf("after roll forward: %s", rollbackCounts(afterForward))
	if afterForward != before {
		t.Fatalf("roll forward changed rules, owner categories or overrides\nbefore:\n%s\nafter:\n%s", before, afterForward)
	}
}

// rollbackEnv returns only the settings the API needs, so the owner's shell and .env files play no part.
func rollbackEnv(fake []cashflowfake.EnvVar, dbPath, dir, passwordHash string) []string {
	vars := map[string]string{
		"PATH":           os.Getenv("PATH"),
		"HOME":           os.Getenv("HOME"),
		"DATA_CACHE_DIR": filepath.Join(dir, "cache"),
		"QUOTES_ENABLED": "false",
	}
	for _, e := range fake {
		vars[e.Name] = e.Value
	}
	// Set after the fake settings so they win over anything the build printed.
	vars["DATABASE_URL"] = dbPath
	vars["AUTH_PASSWORD"] = passwordHash
	vars["AUTH_JWT_SECRET"] = rollbackJWTSecret
	vars["CASHFLOW_RULES"] = rollbackRulesValue()
	out := make([]string, 0, len(vars))
	for k, v := range vars {
		out = append(out, k+"="+v)
	}
	return out
}

// rollbackRulesValue is the variable the owner keeps unchanged through a rollback.
func rollbackRulesValue() string {
	for _, e := range cashflowfake.ScenarioEnv(cashflowfake.ScenarioRules) {
		if e.Name == "CASHFLOW_RULES" {
			return e.Value
		}
	}
	return ""
}

func startRollbackProc(t *testing.T, bin string, env []string) *rollbackProc {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("free port: %v", err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatalf("release port: %v", err)
	}
	p := &rollbackProc{t: t, logs: &bytes.Buffer{}, done: make(chan error, 1), base: "http://" + addr}
	p.cmd = exec.Command(bin)
	p.cmd.Env = append(env, "ADDR="+addr)
	p.cmd.Stdout = p.logs
	p.cmd.Stderr = p.logs
	if err := p.cmd.Start(); err != nil {
		t.Fatalf("start %s: %v", bin, err)
	}
	go func() { p.done <- p.cmd.Wait() }()
	t.Cleanup(p.kill)
	deadline := time.Now().Add(rollbackWait)
	for {
		select {
		case err := <-p.done:
			t.Fatalf("%s exited during startup: %v\n%s", bin, err, p.logs.String())
		default:
		}
		conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return p
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s did not listen on %s\n%s", bin, addr, p.logs.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// login signs in with the test password and keeps the session cookie for later requests.
func (p *rollbackProc) login() {
	p.t.Helper()
	body := fmt.Sprintf(`{"password":%q}`, rollbackPassword)
	resp, err := http.Post(p.base+"/auth/login", "application/json", strings.NewReader(body))
	if err != nil {
		p.t.Fatalf("login: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent {
		p.t.Fatalf("login status = %d", resp.StatusCode)
	}
	for _, c := range resp.Cookies() {
		if c.Name == "auth_token" {
			p.auth = c
			return
		}
	}
	p.t.Fatalf("login set no auth_token cookie")
}

// expectStatus sends one authenticated request and returns its body.
func (p *rollbackProc) expectStatus(method, path, body string, status int) []byte {
	p.t.Helper()
	req, err := http.NewRequest(method, p.base+path, strings.NewReader(body))
	if err != nil {
		p.t.Fatalf("request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(p.auth)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		p.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != status {
		p.t.Fatalf("%s %s status = %d, want %d: %s", method, path, resp.StatusCode, status, out)
	}
	return out
}

// pickRows returns one bank row that can take an own-transfer move and one bank row of natural spending.
func (p *rollbackProc) pickRows() (string, string) {
	p.t.Helper()
	var page struct {
		Items []struct {
			ID          string   `json:"id"`
			AccountType string   `json:"account_type"`
			NaturalKind string   `json:"natural_kind"`
			MoveTypes   []string `json:"move_types"`
		} `json:"items"`
	}
	if err := json.Unmarshal(p.expectStatus(http.MethodGet, "/cashflow/transactions?page_size=500", "", http.StatusOK), &page); err != nil {
		p.t.Fatalf("decode transactions: %v", err)
	}
	own, spend := "", ""
	for _, it := range page.Items {
		if it.AccountType != "BANK" {
			continue
		}
		if own == "" && contains(it.MoveTypes, "own_transfer") {
			own = it.ID
			continue
		}
		if spend == "" && it.NaturalKind == "spending" && it.ID != own {
			spend = it.ID
		}
	}
	if own == "" || spend == "" {
		p.t.Fatalf("fake data lacks a bank own-transfer row or a spending row")
	}
	return own, spend
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// stop sends SIGTERM and waits; the process is killed if it does not exit in time.
func (p *rollbackProc) stop() {
	p.t.Helper()
	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		p.t.Fatalf("signal: %v", err)
	}
	select {
	case <-p.done:
	case <-time.After(rollbackStopWait):
		p.kill()
		p.t.Fatalf("process did not stop\n%s", p.logs.String())
	}
}

// kill is a no-op after the process has exited.
func (p *rollbackProc) kill() {
	_ = p.cmd.Process.Kill()
}

// rollbackSnapshot dumps every row of the tables the rollback must keep, in a stable order.
func rollbackSnapshot(t *testing.T, dbPath string) string {
	t.Helper()
	database, err := db.OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("open snapshot database: %v", err)
	}
	defer func() { _ = database.Close() }()
	var b strings.Builder
	for _, table := range rollbackTables {
		fmt.Fprintf(&b, "## %s\n", table)
		rows, err := database.Query("SELECT * FROM " + table + " ORDER BY 1")
		if err != nil {
			t.Fatalf("read %s: %v", table, err)
		}
		writeRollbackRows(t, &b, rows)
	}
	return b.String()
}

func writeRollbackRows(t *testing.T, b *strings.Builder, rows *sql.Rows) {
	t.Helper()
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatalf("columns: %v", err)
	}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("scan: %v", err)
		}
		for i, v := range vals {
			if raw, ok := v.([]byte); ok {
				vals[i] = string(raw)
			}
		}
		fmt.Fprintf(b, "  %v\n", vals)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
}

func rollbackCounts(snapshot string) string {
	counts := map[string]int{}
	section := ""
	for _, line := range strings.Split(snapshot, "\n") {
		switch {
		case strings.HasPrefix(line, "## "):
			section = strings.TrimPrefix(line, "## ")
		case strings.HasPrefix(line, "  "):
			counts[section]++
		}
	}
	return fmt.Sprintf("rules=%d owner_categories=%d overrides=%d",
		counts["cashflow_rules"], counts["cashflow_owner_categories"], counts["transaction_overrides"])
}
