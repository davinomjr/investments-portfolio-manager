package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"investments-portfolio-manager/backend/internal/cashflowfake"
	"investments-portfolio-manager/backend/internal/db"
)

// The site tests run a production build of the frontend, given by SITE_SERVER_JS, in front of this tree's
// backend on a fake database. Without the variable they are skipped; scripts/check-site-proxy.sh sets it.
const (
	siteServerEnv = "SITE_SERVER_JS"
	siteBasePath  = "/investments"
	siteAPIPath   = siteBasePath + "/api"
	siteWait      = 60 * time.Second
	siteSummary   = "/cashflow/summary"
	siteRows      = "/cashflow/transactions?page_size=500"
	siteMoveType  = "own_transfer"
	siteMoveBody  = `{"kind":"move","move_type":"` + siteMoveType + `"}`
)

// startSiteBackend builds this tree's API and starts it on a fresh fake database with the rules scenario.
func startSiteBackend(t *testing.T) *rollbackProc {
	t.Helper()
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
	bin := filepath.Join(dir, "api")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build api: %v\n%s", err, out)
	}
	return startRollbackProc(t, bin, rollbackEnv(res.Env, dbPath, dir, string(hash)))
}

// startSite runs the built site's start file, which loads server.js, on a free port. Its /api proxy forwards to backendBase.
// The returned proc's base is the proxy root, so login, expectStatus and pickRows go through the site.
func startSite(t *testing.T, serverJS, backendBase string) *rollbackProc {
	t.Helper()
	addr := freeAddr(t)
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("split address: %v", err)
	}
	p := &rollbackProc{t: t, logs: &bytes.Buffer{}, done: make(chan error, 1), base: "http://" + addr + siteAPIPath}
	p.cmd = exec.Command("node", filepath.Base(serverJS))
	p.cmd.Dir = filepath.Dir(serverJS)
	p.cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + os.Getenv("HOME"),
		"NODE_ENV=production",
		"NEXT_TELEMETRY_DISABLED=1",
		"PORT=" + port,
		"HOSTNAME=127.0.0.1",
		"INTERNAL_API_BASE_URL=" + backendBase,
	}
	p.cmd.Stdout = p.logs
	p.cmd.Stderr = p.logs
	if err := p.cmd.Start(); err != nil {
		t.Fatalf("start node: %v", err)
	}
	go func() { p.done <- p.cmd.Wait() }()
	t.Cleanup(p.kill)
	deadline := time.Now().Add(siteWait)
	for {
		select {
		case err := <-p.done:
			t.Fatalf("site exited during startup: %v\n%s", err, p.logs.String())
		default:
		}
		resp, err := http.Get(p.base + "/health")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return p
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("site did not answer /health within %s\n%s", siteWait, p.logs.String())
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// rawRequest sends one request on its own connection and returns the final status and body. HTTP clients
// hide chunked bodies and Expect, so the test writes those bytes itself. With expect, the body is sent only
// after a 100 Continue; a different first answer is returned as the final one.
func rawRequest(t *testing.T, p *rollbackProc, method, path, body string, chunked, expect bool) (int, []byte) {
	t.Helper()
	u, err := url.Parse(p.base)
	if err != nil {
		t.Fatalf("parse base: %v", err)
	}
	conn, err := net.DialTimeout("tcp", u.Host, 10*time.Second)
	if err != nil {
		t.Fatalf("dial site: %v", err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))

	var head strings.Builder
	fmt.Fprintf(&head, "%s %s HTTP/1.1\r\nHost: %s\r\nCookie: auth_token=%s\r\nContent-Type: application/json\r\nConnection: close\r\n",
		method, u.Path+path, u.Host, p.auth.Value)
	if chunked {
		head.WriteString("Transfer-Encoding: chunked\r\n")
	} else {
		fmt.Fprintf(&head, "Content-Length: %d\r\n", len(body))
	}
	if expect {
		head.WriteString("Expect: 100-continue\r\n")
	}
	head.WriteString("\r\n")
	if _, err := io.WriteString(conn, head.String()); err != nil {
		t.Fatalf("write headers: %v", err)
	}
	reader := bufio.NewReader(conn)
	if expect {
		resp, err := http.ReadResponse(reader, nil)
		if err != nil {
			t.Fatalf("read first answer: %v", err)
		}
		if resp.StatusCode != http.StatusContinue {
			out, _ := io.ReadAll(resp.Body)
			return resp.StatusCode, out
		}
	}
	if chunked {
		half := len(body) / 2
		for _, part := range []string{body[:half], body[half:]} {
			fmt.Fprintf(conn, "%x\r\n%s\r\n", len(part), part)
		}
		_, _ = io.WriteString(conn, "0\r\n\r\n")
	} else {
		_, _ = io.WriteString(conn, body)
	}
	resp, err := http.ReadResponse(reader, nil)
	if err != nil {
		t.Fatalf("read answer: %v", err)
	}
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out
}

// storedMove reads back the owner's stored move type for one row through the site.
func storedMove(t *testing.T, p *rollbackProc, id string) string {
	t.Helper()
	var page struct {
		Items []struct {
			ID       string `json:"id"`
			Override *struct {
				Kind     *string `json:"kind"`
				MoveType *string `json:"move_type"`
			} `json:"override"`
		} `json:"items"`
	}
	if err := json.Unmarshal(p.expectStatus(http.MethodGet, siteRows, "", http.StatusOK), &page); err != nil {
		t.Fatalf("decode transactions: %v", err)
	}
	for _, it := range page.Items {
		if it.ID != id || it.Override == nil {
			continue
		}
		if it.Override.Kind == nil || *it.Override.Kind != "move" || it.Override.MoveType == nil {
			t.Fatalf("row %s has no stored move after the write", id)
		}
		return *it.Override.MoveType
	}
	t.Fatalf("row %s has no stored override after the write", id)
	return ""
}

func TestSiteLoginReadWrite(t *testing.T) {
	serverJS := os.Getenv(siteServerEnv)
	if serverJS == "" {
		t.Skipf("set %s to the built site's server.js to run", siteServerEnv)
	}
	backend := startSiteBackend(t)
	site := startSite(t, serverJS, backend.base)
	site.login()
	site.expectStatus(http.MethodGet, siteSummary, "", http.StatusOK)
	own, _ := site.pickRows()
	site.expectStatus(http.MethodPatch, "/transactions/"+own+"/override", siteMoveBody, http.StatusOK)
	if got := storedMove(t, site, own); got != siteMoveType {
		t.Fatalf("stored move type = %q, want %q", got, siteMoveType)
	}
}

// ownRows returns the ids of n bank rows that can take an own-transfer move.
func ownRows(t *testing.T, p *rollbackProc, n int) []string {
	t.Helper()
	var page struct {
		Items []struct {
			ID          string   `json:"id"`
			AccountType string   `json:"account_type"`
			MoveTypes   []string `json:"move_types"`
		} `json:"items"`
	}
	if err := json.Unmarshal(p.expectStatus(http.MethodGet, siteRows, "", http.StatusOK), &page); err != nil {
		t.Fatalf("decode transactions: %v", err)
	}
	var ids []string
	for _, it := range page.Items {
		if it.AccountType == "BANK" && contains(it.MoveTypes, siteMoveType) {
			ids = append(ids, it.ID)
		}
	}
	if len(ids) < n {
		t.Fatalf("fake data has %d bank own-transfer rows, want %d", len(ids), n)
	}
	return ids[:n]
}
