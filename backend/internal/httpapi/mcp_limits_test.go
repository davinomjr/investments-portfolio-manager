package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"investments-portfolio-manager/backend/internal/connector"
)

const (
	mcpTestMarker   = "MARKER"
	mcpTestVersion  = "2026-07-28"
	mcpTestToolCall = `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"check_connection","_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"c","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}}`
	mcpTestDiscover = `{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"c","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}}`
)

type mcpClock struct{ t time.Time }

func (c *mcpClock) now() time.Time { return c.t }

var mcpStart = time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

func mcpAccepted() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) })
}

func mcpRequest(body io.Reader, headers map[string]string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/mcp", body)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return req
}

func mcpPost(h http.Handler, body string, headers map[string]string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, mcpRequest(strings.NewReader(body), headers))
	return rec
}

func mcpJSON(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("body is not JSON: %v: %q", err, rec.Body.String())
	}
	return out
}

func TestMCPRateWindow(t *testing.T) {
	clk := &mcpClock{t: mcpStart}
	h := limitMCP(mcpAccepted(), clk.now)
	for i := range mcpMaxRequests {
		if rec := mcpPost(h, "{}", nil); rec.Code != http.StatusAccepted {
			t.Fatalf("request %d: status %d, want 202", i+1, rec.Code)
		}
	}
	rec := mcpPost(h, "{}", nil)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "60" {
		t.Fatalf("request 301: status %d Retry-After %q, want 429 and 60", rec.Code, rec.Header().Get("Retry-After"))
	}
	clk.t = mcpStart.Add(mcpWindow - time.Millisecond)
	rec = mcpPost(h, "{}", nil)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "1" {
		t.Fatalf("just before the window ends: status %d Retry-After %q, want 429 and 1", rec.Code, rec.Header().Get("Retry-After"))
	}
	for range mcpMaxRequests {
		if rec := mcpPost(h, "{}", nil); rec.Code != http.StatusTooManyRequests {
			t.Fatalf("refused burst: status %d, want 429", rec.Code)
		}
	}
	clk.t = mcpStart.Add(mcpWindow)
	if rec := mcpPost(h, "{}", nil); rec.Code != http.StatusAccepted {
		t.Fatalf("just after the window ends: status %d, want 202", rec.Code)
	}
}

func TestMCPRateParallel(t *testing.T) {
	clk := &mcpClock{t: mcpStart}
	h := limitMCP(mcpAccepted(), clk.now)
	var passed, refused atomic.Int32
	var wg sync.WaitGroup
	for range 400 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			switch mcpPost(h, "{}", nil).Code {
			case http.StatusAccepted:
				passed.Add(1)
			case http.StatusTooManyRequests:
				refused.Add(1)
			}
		}()
	}
	wg.Wait()
	if passed.Load() != mcpMaxRequests || refused.Load() != 400-mcpMaxRequests {
		t.Fatalf("passed %d refused %d, want %d and %d", passed.Load(), refused.Load(), mcpMaxRequests, 400-mcpMaxRequests)
	}
}

func TestMCPBodySize(t *testing.T) {
	cases := []struct {
		name    string
		size    int
		chunked bool
		want    int
	}{
		{"length at cap", mcpMaxBody, false, http.StatusAccepted},
		{"length over cap", mcpMaxBody + 1, false, http.StatusRequestEntityTooLarge},
		{"chunked at cap", mcpMaxBody, true, http.StatusAccepted},
		{"chunked over cap", mcpMaxBody + 1, true, http.StatusRequestEntityTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := limitMCP(mcpAccepted(), (&mcpClock{t: mcpStart}).now)
			payload := strings.Repeat("a", tc.size)
			var body io.Reader = strings.NewReader(payload)
			headers := map[string]string{}
			if tc.chunked {
				body = io.MultiReader(strings.NewReader(payload))
				headers["Transfer-Encoding"] = "chunked"
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, mcpRequest(body, headers))
			if rec.Code != tc.want {
				t.Fatalf("status %d, want %d", rec.Code, tc.want)
			}
		})
	}
}

func TestMCPBatchRefused(t *testing.T) {
	var logs bytes.Buffer
	h := limitMCP(connector.New((&mcpClock{t: mcpStart}).now, log.New(&logs, "", 0), nil), (&mcpClock{t: mcpStart}).now)
	batch := `[{"jsonrpc":"2.0","id":1,"method":"tools/list","params":"` + mcpTestMarker + `"}]`
	rec := mcpPost(h, batch, nil)
	if rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), mcpTestMarker) || logs.Len() != 0 {
		t.Fatalf("batch: status %d, body %q, log %q", rec.Code, rec.Body.String(), logs.String())
	}
}

func TestMCPNoEchoOfClientText(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		headers map[string]string
		status  int
		code    int64
	}{
		{"unknown method", `{"jsonrpc":"2.0","id":1,"method":"` + mcpTestMarker + `","params":{}}`,
			map[string]string{"Mcp-Method": mcpTestMarker, "MCP-Protocol-Version": mcpTestVersion}, http.StatusNotFound, jsonrpc.CodeMethodNotFound},
		{"params wrong type", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":"` + mcpTestMarker + `"}`,
			map[string]string{"Mcp-Method": "tools/call", "Mcp-Name": "check_connection", "MCP-Protocol-Version": mcpTestVersion}, http.StatusBadRequest, jsonrpc.CodeInvalidParams},
		{"meta wrong shape", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"check_connection","_meta":"` + mcpTestMarker + `"}}`,
			map[string]string{"Mcp-Method": "tools/call", "Mcp-Name": "check_connection", "MCP-Protocol-Version": mcpTestVersion}, http.StatusBadRequest, jsonrpc.CodeInvalidParams},
		{"unknown tool", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"` + mcpTestMarker + `","_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"c","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}}`,
			map[string]string{"Mcp-Method": "tools/call", "Mcp-Name": mcpTestMarker, "MCP-Protocol-Version": mcpTestVersion}, http.StatusOK, 0},
		{"mcp-method mismatch", mcpTestToolCall,
			map[string]string{"Mcp-Method": mcpTestMarker, "Mcp-Name": "check_connection", "MCP-Protocol-Version": mcpTestVersion}, http.StatusBadRequest, mcp.CodeHeaderMismatch},
		{"mcp-name mismatch", mcpTestToolCall,
			map[string]string{"Mcp-Method": "tools/call", "Mcp-Name": mcpTestMarker, "MCP-Protocol-Version": mcpTestVersion}, http.StatusBadRequest, mcp.CodeHeaderMismatch},
		{"broken json", `{` + mcpTestMarker, map[string]string{"MCP-Protocol-Version": mcpTestVersion}, http.StatusBadRequest, 0},
		{"unknown version header", `{"jsonrpc":"2.0","id":7,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"` + mcpTestMarker + `","io.modelcontextprotocol/clientInfo":{"name":"c","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}}`,
			map[string]string{"Mcp-Method": "tools/list", "MCP-Protocol-Version": mcpTestMarker}, http.StatusBadRequest, mcp.CodeUnsupportedProtocolVersion},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			clk := &mcpClock{t: mcpStart}
			h := limitMCP(connector.New(clk.now, log.New(&logs, "", 0), nil), clk.now)
			rec := mcpPost(h, tc.body, tc.headers)
			if rec.Code != tc.status {
				t.Fatalf("status %d, want %d; body %q", rec.Code, tc.status, rec.Body.String())
			}
			if tc.code != 0 {
				if got, _ := mcpJSON(t, rec)["error"].(map[string]any)["code"].(float64); int64(got) != tc.code {
					t.Fatalf("code %v, want %d; body %q", got, tc.code, rec.Body.String())
				}
			}
			headers := fmt.Sprint(rec.Header())
			if strings.Contains(rec.Body.String(), mcpTestMarker) || strings.Contains(logs.String(), mcpTestMarker) || strings.Contains(headers, mcpTestMarker) {
				t.Fatalf("leaks marker: body %q log %q headers %s", rec.Body.String(), logs.String(), headers)
			}
		})
	}
}

func TestMCPUnknownToolReachesConnector(t *testing.T) {
	clk := &mcpClock{t: mcpStart}
	h := limitMCP(connector.New(clk.now, log.New(io.Discard, "", 0), nil), clk.now)
	body := `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"` + mcpTestMarker + `","_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"c","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}}`
	rec := mcpPost(h, body, map[string]string{"Mcp-Method": "tools/call", "Mcp-Name": mcpTestMarker, "MCP-Protocol-Version": mcpTestVersion})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"isError":true`) || !strings.Contains(rec.Body.String(), "unknown tool") {
		t.Fatalf("status %d, want 200 with the unknown-tool error; body %q", rec.Code, rec.Body.String())
	}
}

func TestMCPUnsupportedVersion(t *testing.T) {
	cases := []struct {
		name      string
		version   string
		requested string
	}{
		{"marker", "MARKER9", ""},
		{"future date", "2099-01-01", "2099-01-01"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clk := &mcpClock{t: mcpStart}
			h := limitMCP(connector.New(clk.now, log.New(io.Discard, "", 0), nil), clk.now)
			body := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"` + tc.version + `","io.modelcontextprotocol/clientInfo":{"name":"c","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}}`
			rec := mcpPost(h, body, map[string]string{"MCP-Protocol-Version": tc.version, "Mcp-Method": "tools/list"})
			data, _ := mcpJSON(t, rec)["error"].(map[string]any)["data"].(map[string]any)
			if data == nil || !slices.Equal(anyStrings(data["supported"]), mcpSupportedVersions) {
				t.Fatalf("status %d body %q: want the full supported list", rec.Code, rec.Body.String())
			}
			if got, _ := data["requested"].(string); got != tc.requested {
				t.Fatalf("requested %q, want %q", got, tc.requested)
			}
			retry := mcpPost(h, mcpTestDiscover, map[string]string{"MCP-Protocol-Version": mcpSupportedVersions[0], "Mcp-Method": "server/discover"})
			if retry.Code != http.StatusOK || mcpJSON(t, retry)["result"] == nil {
				t.Fatalf("retry with first supported version: status %d body %q", retry.Code, retry.Body.String())
			}
		})
	}
}

func anyStrings(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, item := range list {
		s, _ := item.(string)
		out = append(out, s)
	}
	return out
}

func TestMCPHandshakes(t *testing.T) {
	clk := &mcpClock{t: mcpStart}
	h := limitMCP(connector.New(clk.now, log.New(io.Discard, "", 0), nil), clk.now)

	if rec := mcpPost(h, mcpTestDiscover, map[string]string{"MCP-Protocol-Version": mcpTestVersion, "Mcp-Method": "server/discover"}); rec.Code != http.StatusOK {
		t.Fatalf("server/discover: status %d body %q", rec.Code, rec.Body.String())
	}
	listHeaders := map[string]string{"MCP-Protocol-Version": mcpTestVersion, "Mcp-Method": "tools/list"}
	if rec := mcpPost(h, `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"c","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}}`, listHeaders); !strings.Contains(rec.Body.String(), "check_connection") {
		t.Fatalf("tools/list (2026): status %d body %q", rec.Code, rec.Body.String())
	}
	callHeaders := map[string]string{"MCP-Protocol-Version": mcpTestVersion, "Mcp-Method": "tools/call", "Mcp-Name": "check_connection"}
	if rec := mcpPost(h, mcpTestToolCall, callHeaders); !strings.Contains(rec.Body.String(), "connected") {
		t.Fatalf("tools/call (2026): status %d body %q", rec.Code, rec.Body.String())
	}

	init := `{"jsonrpc":"2.0","id":3,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"c","version":"1"}}}`
	if rec := mcpPost(h, init, nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "2025-11-25") {
		t.Fatalf("initialize: status %d body %q", rec.Code, rec.Body.String())
	}
	oldHeaders := map[string]string{"MCP-Protocol-Version": "2025-11-25"}
	if rec := mcpPost(h, `{"jsonrpc":"2.0","method":"notifications/initialized"}`, oldHeaders); rec.Code != http.StatusAccepted || rec.Body.Len() != 0 {
		t.Fatalf("notifications/initialized: status %d body %q, want 202 and empty", rec.Code, rec.Body.String())
	}
	if rec := mcpPost(h, `{"jsonrpc":"2.0","id":8,"method":"tools/list","params":{}}`, oldHeaders); !strings.Contains(rec.Body.String(), "check_connection") {
		t.Fatalf("tools/list (2025-11-25): status %d body %q", rec.Code, rec.Body.String())
	}
	if rec := mcpPost(h, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"check_connection"}}`, oldHeaders); !strings.Contains(rec.Body.String(), "connected") {
		t.Fatalf("tools/call (2025-11-25): status %d body %q", rec.Code, rec.Body.String())
	}
}

func TestMCPRewritesStubAnswers(t *testing.T) {
	stubs := map[string]struct {
		status int
		ctype  string
		body   string
		want   int
	}{
		"event stream": {http.StatusOK, "text/event-stream", "data: " + mcpTestMarker + "\n\n", http.StatusInternalServerError},
		"plain 404":    {http.StatusNotFound, "text/plain", mcpTestMarker, http.StatusNotFound},
		"rpc error":    {http.StatusOK, mcpContentJSON, `{"jsonrpc":"2.0","id":7,"error":{"code":-32602,"message":"` + mcpTestMarker + `","data":{"x":"` + mcpTestMarker + `"}}}`, http.StatusOK},
	}
	for name, s := range stubs {
		t.Run(name, func(t *testing.T) {
			h := limitMCP(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", s.ctype)
				w.WriteHeader(s.status)
				_, _ = io.WriteString(w, s.body)
			}), (&mcpClock{t: mcpStart}).now)
			rec := mcpPost(h, "{}", nil)
			if rec.Code != s.want || strings.Contains(rec.Body.String(), mcpTestMarker) {
				t.Fatalf("status %d, want %d; body %q", rec.Code, s.want, rec.Body.String())
			}
			if name == "rpc error" && !strings.Contains(rec.Body.String(), `"id":7`) {
				t.Fatalf("rpc error lost its id: %q", rec.Body.String())
			}
		})
	}
}
