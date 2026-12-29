package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	mcpTestKey      = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	mcpTestOtherKey = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	mcpTestReached  = "reached the connector"
	mcpTestWindow   = 20 * time.Millisecond
)

func mcpTestHash(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// lockedLog is a log sink that tests can read while timers write to it.
type lockedLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *lockedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func mcpTestReachedHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(mcpTestReached + ":" + string(body)))
	})
}

func TestMCPKeyGateOffAnswersNotFound(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete, "PROPFIND"} {
		for _, auth := range []string{"", "Bearer " + mcpTestKey} {
			t.Run(method+" auth="+auth, func(t *testing.T) {
				h := newMCPKeyGate("", mcpTestWindow, log.New(&lockedLog{}, "", 0), mcpTestReachedHandler())
				req := httptest.NewRequest(method, "/mcp", strings.NewReader("{}"))
				if auth != "" {
					req.Header.Set("Authorization", auth)
				}
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				if rec.Code != http.StatusNotFound {
					t.Errorf("status = %d, want 404", rec.Code)
				}
				if strings.Contains(rec.Body.String(), mcpTestReached) {
					t.Errorf("off gate reached the connector")
				}
			})
		}
	}
}

func TestMCPKeyGateRefusesBadCredentials(t *testing.T) {
	tests := []struct {
		name    string
		headers []string
	}{
		{"no header", nil},
		{"wrong key", []string{"Bearer " + mcpTestOtherKey}},
		{"empty key", []string{"Bearer "}},
		{"empty key with spaces", []string{"Bearer    "}},
		{"key without scheme", []string{mcpTestKey}},
		{"basic scheme", []string{"Basic " + mcpTestKey}},
		{"two headers", []string{"Bearer " + mcpTestKey, "Bearer " + mcpTestKey}},
		{"key in cookie only", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newMCPKeyGate(mcpTestHash(mcpTestKey), mcpTestWindow, log.New(&lockedLog{}, "", 0), mcpTestReachedHandler())
			for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete} {
				req := httptest.NewRequest(method, "/mcp?key="+mcpTestKey, strings.NewReader("{}"))
				for _, v := range tt.headers {
					req.Header.Add("Authorization", v)
				}
				if tt.name == "key in cookie only" {
					req.AddCookie(&http.Cookie{Name: "mcp", Value: mcpTestKey})
				}
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				if rec.Code != http.StatusUnauthorized {
					t.Errorf("%s: status = %d, want 401", method, rec.Code)
				}
				if rec.Header().Get("WWW-Authenticate") != "" {
					t.Errorf("%s: sent WWW-Authenticate", method)
				}
				if got := strings.TrimSpace(rec.Body.String()); got != `{"detail":"unauthorized"}` {
					t.Errorf("%s: body = %q", method, got)
				}
				if strings.Contains(rec.Body.String(), mcpTestReached) {
					t.Errorf("%s: refused request reached the connector", method)
				}
			}
		})
	}
}

func TestMCPKeyGateEmptyKeyNeverOpens(t *testing.T) {
	h := newMCPKeyGate(mcpTestHash(""), mcpTestWindow, log.New(&lockedLog{}, "", 0), mcpTestReachedHandler())
	for _, v := range []string{"Bearer ", "Bearer", "Bearer  "} {
		req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader("{}"))
		req.Header.Set("Authorization", v)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%q: status = %d, want 401", v, rec.Code)
		}
	}
}

func TestMCPKeyGateMethodsAndRightKey(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		scheme     string
		wantStatus int
		wantAllow  string
		reached    bool
	}{
		{"bearer POST", http.MethodPost, "Bearer", http.StatusOK, "", true},
		{"lower-case scheme", http.MethodPost, "bearer", http.StatusOK, "", true},
		{"upper-case scheme", http.MethodPost, "BEARER", http.StatusOK, "", true},
		{"GET", http.MethodGet, "Bearer", http.StatusMethodNotAllowed, http.MethodPost, false},
		{"HEAD", http.MethodHead, "Bearer", http.StatusMethodNotAllowed, http.MethodPost, false},
		{"DELETE", http.MethodDelete, "Bearer", http.StatusMethodNotAllowed, http.MethodPost, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newMCPKeyGate(mcpTestHash(mcpTestKey), mcpTestWindow, log.New(&lockedLog{}, "", 0), mcpTestReachedHandler())
			req := httptest.NewRequest(tt.method, "/mcp", strings.NewReader(`{"a":1}`))
			req.Header.Set("Authorization", tt.scheme+" "+mcpTestKey)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if got := rec.Header().Get("Allow"); got != tt.wantAllow {
				t.Errorf("Allow = %q, want %q", got, tt.wantAllow)
			}
			if got := strings.Contains(rec.Body.String(), mcpTestReached+":{\"a\":1}"); got != tt.reached {
				t.Errorf("reached = %v, want %v; body %q", got, tt.reached, rec.Body.String())
			}
		})
	}
}

func TestMCPKeyGateCountsWrongKeysOncePerWindow(t *testing.T) {
	logs := &lockedLog{}
	const window = time.Second
	h := newMCPKeyGate(mcpTestHash(mcpTestKey), window, log.New(logs, "", 0), mcpTestReachedHandler())
	const wrong = 1000
	for i := 0; i < wrong; i++ {
		req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
		req.Header.Set("Authorization", "Bearer "+mcpTestOtherKey)
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
	want := fmt.Sprintf("mcp wrong key count=%d in the last %s", wrong, window)
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(logs.String(), want) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := strings.Count(logs.String(), "\n"); got != 1 {
		t.Fatalf("got %d lines, want 1: %q", got, logs.String())
	}
	if !strings.Contains(logs.String(), want) {
		t.Errorf("log = %q, want %q", logs.String(), want)
	}
	if strings.Contains(logs.String(), mcpTestOtherKey) || strings.Contains(logs.String(), mcpTestKey) {
		t.Errorf("log carries a key: %q", logs.String())
	}

	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+mcpTestKey)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("right key after the wrong ones: status = %d, want 200", rec.Code)
	}
}
