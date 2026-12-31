package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/connector"
	"investments-portfolio-manager/backend/internal/models"
)

const (
	limitPartialBody   = `{"x":"`
	limitClientWait    = 40 * time.Second
	limitCallTool      = "get_positions"
	limitCallText      = "the tool ran longer than 60 seconds and was stopped; try again later"
	limitLoginPath     = "/auth/login"
	limitProtectedPath = "/cashflow/rules/preview"
)

func TestNewServerLimits(t *testing.T) {
	srv := newServer("127.0.0.1:0", http.NotFoundHandler())
	cases := []struct {
		name string
		got  time.Duration
		want time.Duration
	}{
		{"read header", srv.ReadHeaderTimeout, 10 * time.Second},
		{"read request", srv.ReadTimeout, 30 * time.Second},
		{"write answer", srv.WriteTimeout, 120 * time.Second},
		{"idle", srv.IdleTimeout, 120 * time.Second},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s limit = %s, want %s", c.name, c.got, c.want)
		}
	}
}

// limitMCPKey makes a connector key and its hash the way the deployment docs do: the hash is SHA-256 of the key text.
func limitMCPKey(t *testing.T) (string, string) {
	t.Helper()
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		t.Fatalf("random key: %v", err)
	}
	key := hex.EncodeToString(raw)
	sum := sha256.Sum256([]byte(key))
	return key, hex.EncodeToString(sum[:])
}

// limitPost is the start of a POST that declares a 100-byte body and sends only the first part of it.
func limitPost(path, host string, extra ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "POST %s HTTP/1.1\r\nHost: %s\r\nContent-Type: application/json\r\nContent-Length: 100\r\n", path, host)
	for _, h := range extra {
		b.WriteString(h + "\r\n")
	}
	b.WriteString("\r\n" + limitPartialBody)
	return b.String()
}

// limitClose sends prefix, then one byte a second when drip is set. It returns how long the server took to
// close the connection, counted from before the dial, and the status code of any answer (0 when none).
// A connection still open after limitClientWait fails the test.
func limitClose(t *testing.T, host, prefix string, drip bool) (time.Duration, int) {
	t.Helper()
	start := time.Now()
	conn, err := net.DialTimeout("tcp", host, 10*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := io.WriteString(conn, prefix); err != nil {
		t.Fatalf("write: %v", err)
	}
	stop := make(chan struct{})
	defer close(stop)
	if drip {
		go limitDrip(conn, stop)
	}
	_ = conn.SetReadDeadline(start.Add(limitClientWait))
	out, err := io.ReadAll(conn)
	elapsed := time.Since(start)
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		t.Fatalf("server kept the connection open for %s", limitClientWait)
	}
	return elapsed, limitStatus(out)
}

// limitStatus returns the code on the status line of an answer, or 0 when there is none.
func limitStatus(answer []byte) int {
	line, _, _ := strings.Cut(string(answer), "\r\n")
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return 0
	}
	code, err := strconv.Atoi(fields[1])
	if err != nil {
		return 0
	}
	return code
}

func limitDrip(conn net.Conn, stop <-chan struct{}) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
			if _, err := conn.Write([]byte("a")); err != nil {
				return
			}
		}
	}
}

func TestSiteBackendLimits(t *testing.T) {
	key, hash := limitMCPKey(t)
	t.Setenv(siteMCPKeyEnv, key)
	t.Setenv(siteMCPHashEnv, hash)
	p := startSiteMCPBackend(t)
	p.login()
	host := strings.TrimPrefix(p.base, "http://")

	headers := "GET /health HTTP/1.1\r\nHost: " + host + "\r\n"
	// A refused request still gets its status line: 401 for a missing key, and 400 when the key or session
	// was accepted and the body is incomplete. Any other code means the request did not reach the body.
	cases := []struct {
		name   string
		prefix string
		drip   bool
		code   int
		lo, hi time.Duration
	}{
		{"partial headers", headers, false, 0, 10 * time.Second, 15 * time.Second},
		{"silent connection", "", false, 0, 10 * time.Second, 15 * time.Second},
		{"dripped headers", headers + "X-Drip: ", true, 0, 10 * time.Second, 15 * time.Second},
		{"partial body on login", limitPost(limitLoginPath, host), false, http.StatusBadRequest, 30 * time.Second, 35 * time.Second},
		{"dripped body on login", limitPost(limitLoginPath, host), true, http.StatusBadRequest, 30 * time.Second, 35 * time.Second},
		{"partial body on mcp with key", limitPost(siteMCPPath, host, "Authorization: Bearer "+key, "MCP-Protocol-Version: "+siteMCPVersion), false, http.StatusBadRequest, 30 * time.Second, 35 * time.Second},
		{"partial body on mcp without key", limitPost(siteMCPPath, host), false, http.StatusUnauthorized, 30 * time.Second, 35 * time.Second},
		{"partial body on protected route", limitPost(limitProtectedPath, host, "Cookie: auth_token="+p.auth.Value), false, http.StatusBadRequest, 30 * time.Second, 35 * time.Second},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			elapsed, code := limitClose(t, host, c.prefix, c.drip)
			if elapsed < c.lo || elapsed > c.hi {
				t.Errorf("closed after %s, want between %s and %s", elapsed, c.lo, c.hi)
			}
			if c.code != 0 && code != c.code {
				t.Errorf("status = %d, want %d", code, c.code)
			}
		})
	}
}

// limitWaitingReader stands in for the data reader: a call waits until its own deadline.
type limitWaitingReader struct{ connector.Reader }

func (limitWaitingReader) PositionList(ctx context.Context) (models.PositionList, error) {
	<-ctx.Done()
	return models.PositionList{}, ctx.Err()
}

func TestSiteBackendLongCall(t *testing.T) {
	handler := connector.New(time.Now, log.New(io.Discard, "", 0), limitWaitingReader{})
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	srv := newServer(l.Addr().String(), handler)
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })

	params := fmt.Sprintf(`{"name":%q,"arguments":{},%s}`, limitCallTool, fmt.Sprintf(siteMCPMetaClient, siteMCPVersion))
	req, err := http.NewRequest(http.MethodPost, "http://"+l.Addr().String()+"/", strings.NewReader(rpcBody(1, "tools/call", params)))
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", siteMCPVersion)
	req.Header.Set("Mcp-Method", "tools/call")
	req.Header.Set("Mcp-Name", limitCallTool)
	resp, err := (&http.Client{Timeout: 2 * time.Minute}).Do(req)
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", resp.StatusCode, out)
	}
	var answer siteRPC
	if err := json.Unmarshal(out, &answer); err != nil {
		t.Fatalf("decode answer: %v", err)
	}
	if len(answer.Result.Content) != 1 || answer.Result.Content[0].Text != limitCallText {
		t.Errorf("answer = %s, want the time-limit text", out)
	}
}
