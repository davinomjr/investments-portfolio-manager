package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"investments-portfolio-manager/backend/internal/cashflowfake"
	"investments-portfolio-manager/backend/internal/db"
)

// The connector's key comes from the environment of scripts/check-site-proxy.sh, which creates the key and its hash.
const (
	siteMCPKeyEnv     = "SITE_MCP_KEY"
	siteMCPHashEnv    = "SITE_MCP_KEY_SHA256"
	siteMCPPath       = "/mcp"
	siteMCPVersion    = "2026-07-28"
	siteMCPBody       = `{"jsonrpc":"2.0","id":7,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"` + siteMCPVersion + `","io.modelcontextprotocol/clientInfo":{"name":"site-test","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}}`
	siteMCPBodyLimit  = 70000
	siteMCPToolName   = "check_connection"
	siteMCPUnauthBody = `{"detail":"unauthorized"}`
)

// startSiteMCPBackend is startSiteBackend with the connector's key hash in the environment.
func startSiteMCPBackend(t *testing.T) *rollbackProc {
	t.Helper()
	hash := os.Getenv(siteMCPHashEnv)
	if os.Getenv(siteMCPKeyEnv) == "" || hash == "" {
		t.Fatalf("set %s and %s; scripts/check-site-proxy.sh does", siteMCPKeyEnv, siteMCPHashEnv)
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
	pwHash, err := bcrypt.GenerateFromPassword([]byte(rollbackPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	bin := filepath.Join(dir, "api")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build api: %v\n%s", err, out)
	}
	env := append(rollbackEnv(res.Env, dbPath, dir, string(pwHash)), "MCP_KEY_SHA256="+hash)
	return startRollbackProc(t, bin, env)
}

// siteMCPRequest posts or gets /mcp through the site with the given Authorization header.
func siteMCPRequest(t *testing.T, site *rollbackProc, method, auth, body string, chunked bool) (int, []byte, http.Header) {
	t.Helper()
	req, err := http.NewRequest(method, site.base+siteMCPPath, strings.NewReader(body))
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("MCP-Protocol-Version", siteMCPVersion)
	req.Header.Set("Mcp-Method", "tools/list")
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	if chunked {
		req.ContentLength = -1
		req.Header.Set("Expect", "100-continue")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, siteMCPPath, err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out, resp.Header
}

func TestSiteMCPKeyAndMethods(t *testing.T) {
	serverJS := os.Getenv(siteServerEnv)
	if serverJS == "" {
		t.Skipf("set %s to the built site's server.js to run", siteServerEnv)
	}
	key := os.Getenv(siteMCPKeyEnv)
	if key == "" {
		t.Fatalf("set %s; scripts/check-site-proxy.sh does", siteMCPKeyEnv)
	}
	backend := startSiteMCPBackend(t)
	site := startSite(t, serverJS, backend.base)
	right := "Bearer " + key

	tests := []struct {
		name   string
		method string
		auth   string
		body   string
		status int
	}{
		{"no header", http.MethodPost, "", siteMCPBody, http.StatusUnauthorized},
		{"wrong key", http.MethodPost, "Bearer " + key + "x", siteMCPBody, http.StatusUnauthorized},
		{"empty key", http.MethodPost, "Bearer ", siteMCPBody, http.StatusUnauthorized},
		{"key without scheme", http.MethodPost, key, siteMCPBody, http.StatusUnauthorized},
		{"basic scheme", http.MethodPost, "Basic " + key, siteMCPBody, http.StatusUnauthorized},
		{"right key GET", http.MethodGet, right, "", http.StatusMethodNotAllowed},
		{"right key POST", http.MethodPost, right, siteMCPBody, http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, body, header := siteMCPRequest(t, site, tt.method, tt.auth, tt.body, false)
			if status != tt.status {
				t.Fatalf("status = %d, want %d: %s", status, tt.status, body)
			}
			if header.Get("WWW-Authenticate") != "" {
				t.Errorf("sent WWW-Authenticate")
			}
			if tt.status == http.StatusUnauthorized {
				if string(bytes.TrimSpace(body)) != siteMCPUnauthBody {
					t.Errorf("body = %q, want %q", body, siteMCPUnauthBody)
				}
			}
			if tt.status == http.StatusOK && !bytes.Contains(body, []byte(siteMCPToolName)) {
				t.Errorf("tool list lacks %s: %s", siteMCPToolName, body)
			}
			if bytes.Contains(body, []byte(key)) {
				t.Errorf("answer carries the key")
			}
		})
	}

	t.Run("chunked and expect with the right key", func(t *testing.T) {
		status, body, _ := siteMCPRequest(t, site, http.MethodPost, right, siteMCPBody, true)
		if status != http.StatusOK || !bytes.Contains(body, []byte(siteMCPToolName)) {
			t.Fatalf("status = %d, body %s", status, body)
		}
	})

	t.Run("body over the cap is refused after the key", func(t *testing.T) {
		big := strings.Repeat("a", siteMCPBodyLimit)
		status, _, _ := siteMCPRequest(t, site, http.MethodPost, right, big, false)
		if status != http.StatusRequestEntityTooLarge {
			t.Fatalf("status = %d, want 413", status)
		}
	})
}
