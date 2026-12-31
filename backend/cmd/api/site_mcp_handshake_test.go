package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

const (
	siteMCPMetaClient = `"_meta":{"io.modelcontextprotocol/protocolVersion":"%s","io.modelcontextprotocol/clientInfo":{"name":"site-test","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}`
	siteMCPRateLimit  = 300
	siteMCPRawWait    = 30 * time.Second
)

// rawMCP sends one POST to /mcp through the site with raw bytes, so no client library can hide a chunked body
// or an Expect handshake. With expect, the body follows a 100 Continue only.
func rawMCP(t *testing.T, site *rollbackProc, headers []string, body string, chunked, expect bool) (int, []byte, http.Header) {
	t.Helper()
	u, err := url.Parse(site.base + siteMCPPath)
	if err != nil {
		t.Fatalf("parse site url: %v", err)
	}
	conn, err := net.DialTimeout("tcp", u.Host, 10*time.Second)
	if err != nil {
		t.Fatalf("dial site: %v", err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(siteMCPRawWait))

	var head strings.Builder
	fmt.Fprintf(&head, "POST %s HTTP/1.1\r\nHost: %s\r\nContent-Type: application/json\r\nAccept: application/json, text/event-stream\r\nConnection: close\r\n", u.Path, u.Host)
	for _, h := range headers {
		head.WriteString(h + "\r\n")
	}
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
		t.Fatalf("write head: %v", err)
	}
	reader := bufio.NewReader(conn)
	if expect {
		resp, err := http.ReadResponse(reader, nil)
		if err != nil {
			t.Fatalf("read first answer: %v", err)
		}
		if resp.StatusCode != http.StatusContinue {
			out, _ := io.ReadAll(resp.Body)
			return resp.StatusCode, out, resp.Header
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
	return resp.StatusCode, out, resp.Header
}

func rpcBody(id int, method, params string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q,"params":%s}`, id, method, params)
}

// versionHeaders are the headers a 2026 client sends; a 2025 client sends only the version header.
func versionHeaders(version, method, name string, dated bool) []string {
	h := []string{"Authorization: Bearer " + os.Getenv(siteMCPKeyEnv), "MCP-Protocol-Version: " + version}
	if dated {
		h = append(h, "Mcp-Method: "+method)
		if name != "" {
			h = append(h, "Mcp-Name: "+name)
		}
	}
	return h
}

// TestSiteMCPProtocolVersions runs the handshake and the tool calls of each protocol version through the site.
func TestSiteMCPProtocolVersions(t *testing.T) {
	serverJS := os.Getenv(siteServerEnv)
	if serverJS == "" {
		t.Skipf("set %s to the built site's server.js to run", siteServerEnv)
	}
	if os.Getenv(siteMCPKeyEnv) == "" {
		t.Fatalf("set %s; scripts/check-site-proxy.sh does", siteMCPKeyEnv)
	}
	backend := startSiteMCPBackend(t)
	site := startSite(t, serverJS, backend.base)

	meta := func(v string) string { return "{" + fmt.Sprintf(siteMCPMetaClient, v) + "}" }

	// 2026-07-28 is stateless: each request carries its own method and tool name.
	t.Run("2026-07-28", func(t *testing.T) {
		v := siteMCPVersion
		list := rpcBody(2, "tools/list", meta(v))
		call := rpcBody(3, "tools/call", fmt.Sprintf(`{"name":"check_connection","arguments":{},%s}`, meta(v)[1:len(meta(v))-1]))
		status, body, _ := rawMCP(t, site, versionHeaders(v, "server/discover", "", true), rpcBody(1, "server/discover", meta(v)), false, false)
		if status != http.StatusOK {
			t.Fatalf("discover status = %d: %s", status, body)
		}
		for _, chunked := range []bool{false, true} {
			expect := chunked
			status, body, _ := rawMCP(t, site, versionHeaders(v, "tools/list", "", true), list, chunked, expect)
			if status != http.StatusOK || !bytes.Contains(body, []byte(siteMCPToolName)) {
				t.Errorf("list chunked=%t expect=%t: status %d body %s", chunked, expect, status, body)
			}
			status, body, _ = rawMCP(t, site, versionHeaders(v, "tools/call", siteMCPToolName, true), call, chunked, expect)
			if status != http.StatusOK || !bytes.Contains(body, []byte("connected")) {
				t.Errorf("call chunked=%t expect=%t: status %d body %s", chunked, expect, status, body)
			}
		}
	})

	// The older versions use initialize, then notifications/initialized, which answers 202 with no body.
	for _, v := range []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"} {
		t.Run(v, func(t *testing.T) {
			init := rpcBody(1, "initialize", fmt.Sprintf(`{"protocolVersion":%q,"capabilities":{},"clientInfo":{"name":"site-test","version":"1"}}`, v))
			status, body, _ := rawMCP(t, site, versionHeaders(v, "", "", false), init, false, false)
			if status != http.StatusOK || !bytes.Contains(body, []byte(v)) {
				t.Fatalf("initialize status = %d body %s", status, body)
			}
			note := `{"jsonrpc":"2.0","method":"notifications/initialized"}`
			status, body, _ = rawMCP(t, site, versionHeaders(v, "", "", false), note, false, false)
			if status != http.StatusAccepted || len(bytes.TrimSpace(body)) != 0 {
				t.Fatalf("initialized status = %d body %q, want empty 202", status, body)
			}
			chunked := v == "2025-11-25"
			list := rpcBody(2, "tools/list", "{}")
			status, body, _ = rawMCP(t, site, versionHeaders(v, "", "", false), list, chunked, chunked)
			if status != http.StatusOK || !bytes.Contains(body, []byte(siteMCPToolName)) {
				t.Errorf("list: status %d body %s", status, body)
			}
			call := rpcBody(3, "tools/call", `{"name":"check_connection","arguments":{}}`)
			status, body, _ = rawMCP(t, site, versionHeaders(v, "", "", false), call, chunked, chunked)
			if status != http.StatusOK || !bytes.Contains(body, []byte("connected")) {
				t.Errorf("call: status %d body %s", status, body)
			}
		})
	}
	t.Run("every tool", func(t *testing.T) { siteMCPEveryTool(t, serverJS) })
}

// TestSiteMCPRateLimitInItsOwnProcesses: request 301 gets 429 with Retry-After, in a backend and site of its own.
func TestSiteMCPRateLimitInItsOwnProcesses(t *testing.T) {
	serverJS := os.Getenv(siteServerEnv)
	if serverJS == "" {
		t.Skipf("set %s to the built site's server.js to run", siteServerEnv)
	}
	backend := startSiteMCPBackend(t)
	site := startSite(t, serverJS, backend.base)
	list := rpcBody(2, "tools/list", "{"+fmt.Sprintf(siteMCPMetaClient, siteMCPVersion)+"}")
	headers := versionHeaders(siteMCPVersion, "tools/list", "", true)
	for i := 1; i <= siteMCPRateLimit; i++ {
		if status, body, _ := rawMCP(t, site, headers, list, false, false); status != http.StatusOK {
			t.Fatalf("request %d: status = %d, want 200: %s", i, status, body)
		}
	}
	status, _, header := rawMCP(t, site, headers, list, false, false)
	if status != http.StatusTooManyRequests {
		t.Fatalf("request %d: status = %d, want 429", siteMCPRateLimit+1, status)
	}
	if header.Get("Retry-After") == "" {
		t.Errorf("429 has no Retry-After")
	}
}

// TestSiteMCPKeyAndHashNeverInOutput: after a successful tool call and refused keys, the logs of the backend and the
// site hold the call line and neither the key nor its hash.
func TestSiteMCPKeyAndHashNeverInOutput(t *testing.T) {
	serverJS := os.Getenv(siteServerEnv)
	if serverJS == "" {
		t.Skipf("set %s to the built site's server.js to run", siteServerEnv)
	}
	key := os.Getenv(siteMCPKeyEnv)
	hash := os.Getenv(siteMCPHashEnv)
	if key == "" || hash == "" {
		t.Fatalf("set %s and %s; scripts/check-site-proxy.sh does", siteMCPKeyEnv, siteMCPHashEnv)
	}
	backend := startSiteMCPBackend(t)
	site := startSite(t, serverJS, backend.base)
	call := rpcBody(3, "tools/call", `{"name":"check_connection","arguments":{},"_meta":{"io.modelcontextprotocol/protocolVersion":"`+siteMCPVersion+`","io.modelcontextprotocol/clientInfo":{"name":"site-test","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}`)
	callHeaders := versionHeaders(siteMCPVersion, "tools/call", siteMCPToolName, true)
	if status, body, _ := rawMCP(t, site, callHeaders, call, false, false); status != http.StatusOK || !bytes.Contains(body, []byte("connected")) {
		t.Fatalf("right key tool call: status %d body %s", status, body)
	}
	for _, auth := range []string{"Bearer " + key + "x", "Bearer "} {
		headers := append([]string{"Authorization: " + auth}, callHeaders[1:]...)
		if status, _, _ := rawMCP(t, site, headers, call, false, false); status != http.StatusUnauthorized {
			t.Errorf("%q: status = %d, want 401", auth, status)
		}
	}
	site.stop()
	backend.stop()
	if !strings.Contains(backend.logs.String(), "mcp call tool="+siteMCPToolName) {
		t.Errorf("backend wrote no call line: %s", backend.logs.String())
	}
	for name, out := range map[string]string{"site": site.logs.String(), "backend": backend.logs.String()} {
		if strings.Contains(out, key) || strings.Contains(out, hash) {
			t.Errorf("%s output carries the key or its hash", name)
		}
	}
}
