package httpapi

import (
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/services"
)

const (
	mcpTestPassword = "fake-login-password"
	mcpTestToolName = "check_connection"
	mcpTestRoute    = "/mcp"
	mcpTestMadeUp   = "MADEUP"
)

var mcpAllMethods = []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
	http.MethodPatch, http.MethodDelete, http.MethodTrace, mcpTestMadeUp}

// mcpTestRouter is the real router, with the key hash under test and a login password.
func mcpTestRouter(t *testing.T, keyHash string) http.Handler {
	t.Helper()
	database := newTestDB(t)
	pw, err := bcrypt.GenerateFromPassword([]byte(mcpTestPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	cfg := config.Config{
		DefaultUserID: 1, AuthJWTSecret: testJWTSecret, AuthJWTExpiry: time.Hour,
		AuthPassword: string(pw), MCPKeySHA256: keyHash,
		CORSOrigins: []string{"http://localhost:3000"},
	}
	return New(services.New(database, cfg), cfg)
}

// mcpTestKeyHash is the hash of the made-up key the tests send.
var mcpTestKeyHash = mcpTestHash(mcpTestKey)

func serve(h http.Handler, method, target, auth string, cookie *http.Cookie, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// offKeyValues are the values the variable can hold when the connector must stay off.
var offKeyValues = []string{
	"",
	"0123",
	mcpTestKey + "0",
	strings.Repeat("z", 64),
	" " + mcpTestKey[:63],
	mcpTestKey + "\n",
}

// TestMCPOffRoutesAnswerNotFound: every method and credential gets 404 while the rest of the API works.
func TestMCPOffRoutesAnswerNotFound(t *testing.T) {
	for _, value := range offKeyValues {
		t.Run(fmt.Sprintf("value of length %d", len(value)), func(t *testing.T) {
			t.Setenv("MCP_KEY_SHA256", value)
			hash, err := config.LoadMCPKey()
			if value != "" && err == nil {
				t.Fatalf("malformed value was accepted")
			}
			if err != nil && (strings.Contains(err.Error(), value) && value != "" || !strings.Contains(err.Error(), "MCP_KEY_SHA256")) {
				t.Errorf("error %q must name the variable and not the value", err)
			}
			if err != nil && strings.Contains(err.Error(), "\n") {
				t.Errorf("error spans lines: %q", err)
			}
			h := mcpTestRouter(t, hash)
			for _, method := range mcpAllMethods {
				for _, auth := range []string{"", "Bearer " + mcpTestKey} {
					rec := serve(h, method, mcpTestRoute, auth, nil, "{}")
					if rec.Code != http.StatusNotFound {
						t.Errorf("%s auth=%t: status = %d, want 404", method, auth != "", rec.Code)
					}
				}
			}
			if rec := serve(h, http.MethodGet, "/health", "", nil, ""); rec.Code != http.StatusOK {
				t.Errorf("/health status = %d", rec.Code)
			}
			login := serve(h, http.MethodPost, "/auth/login", "", nil, `{"password":"`+mcpTestPassword+`"}`)
			if login.Code != http.StatusNoContent {
				t.Errorf("login status = %d, want 204", login.Code)
			}
			if rec := serve(h, http.MethodGet, "/positions", "", mcpSessionCookie(t, h), ""); rec.Code != http.StatusOK {
				t.Errorf("read status = %d, want 200", rec.Code)
			}
		})
	}
}

// TestMCPOnRefusesEveryCredential: the methods of the table with each refused credential get 401 and no tool name.
func TestMCPOnRefusesEveryCredential(t *testing.T) {
	h := mcpTestRouter(t, mcpTestKeyHash)
	session := mcpSessionCookie(t, h)
	tests := []struct {
		name   string
		auth   []string
		cookie *http.Cookie
		target string
	}{
		{"no header", nil, nil, mcpTestRoute},
		{"wrong key", []string{"Bearer " + mcpTestOtherKey}, nil, mcpTestRoute},
		{"empty key", []string{"Bearer "}, nil, mcpTestRoute},
		{"key without Bearer", []string{mcpTestKey}, nil, mcpTestRoute},
		{"Basic", []string{"Basic " + mcpTestKey}, nil, mcpTestRoute},
		{"two headers", []string{"Bearer " + mcpTestKey, "Bearer " + mcpTestKey}, nil, mcpTestRoute},
		{"key in URL", nil, nil, mcpTestRoute + "?key=" + mcpTestKey},
		{"key in cookie", nil, &http.Cookie{Name: "mcp", Value: mcpTestKey}, mcpTestRoute},
		{"valid session cookie", nil, session, mcpTestRoute},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, method := range mcpAllMethods {
				req := httptest.NewRequest(method, tt.target, strings.NewReader("{}"))
				for _, a := range tt.auth {
					req.Header.Add("Authorization", a)
				}
				if tt.cookie != nil {
					req.AddCookie(tt.cookie)
				}
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				if rec.Code != http.StatusUnauthorized {
					t.Errorf("%s: status = %d, want 401", method, rec.Code)
				}
				if rec.Header().Get("WWW-Authenticate") != "" {
					t.Errorf("%s: sent WWW-Authenticate", method)
				}
				if strings.Contains(rec.Body.String(), mcpTestToolName) || strings.Contains(rec.Body.String(), mcpTestKey) {
					t.Errorf("%s: body names the tool or the key: %q", method, rec.Body.String())
				}
			}
		})
	}
}

func mcpSessionCookie(t *testing.T, h http.Handler) *http.Cookie {
	t.Helper()
	login := serve(h, http.MethodPost, "/auth/login", "", nil, `{"password":"`+mcpTestPassword+`"}`)
	for _, c := range login.Result().Cookies() {
		if c.Name == "auth_token" {
			return c
		}
	}
	t.Fatalf("login gave no session cookie: %d", login.Code)
	return nil
}

// TestMCPEmptyKeyHashNeverOpens: the hash of an empty string must not open the endpoint to an empty key.
func TestMCPEmptyKeyHashNeverOpens(t *testing.T) {
	h := mcpTestRouter(t, mcpTestHash(""))
	for _, auth := range []string{"Bearer ", "Bearer", "Bearer    "} {
		for _, method := range []string{http.MethodPost, http.MethodGet} {
			if rec := serve(h, method, mcpTestRoute, auth, nil, "{}"); rec.Code != http.StatusUnauthorized {
				t.Errorf("%s %q: status = %d, want 401", method, auth, rec.Code)
			}
		}
	}
}

// TestMCPOptionsIsEmptyNoContent: OPTIONS gets an empty 204 on the connector, off or on, and on every route.
func TestMCPOptionsIsEmptyNoContent(t *testing.T) {
	for _, hash := range []string{"", mcpTestKeyHash} {
		h := mcpTestRouter(t, hash)
		for _, target := range []string{mcpTestRoute, "/positions", "/health"} {
			req := httptest.NewRequest(http.MethodOptions, target, nil)
			req.Header.Set("Origin", "http://localhost:3000")
			req.Header.Set("Access-Control-Request-Method", http.MethodPost)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
				t.Errorf("hash set=%t %s: status = %d body %q, want empty 204", hash != "", target, rec.Code, rec.Body.String())
			}
		}
	}
}

// TestMCPRightKeyOtherMethodsGet405: with the right key, every method but POST gets 405 with Allow: POST.
func TestMCPRightKeyOtherMethodsGet405(t *testing.T) {
	h := mcpTestRouter(t, mcpTestKeyHash)
	for _, method := range mcpAllMethods {
		if method == http.MethodPost {
			continue
		}
		rec := serve(h, method, mcpTestRoute, "Bearer "+mcpTestKey, nil, "{}")
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != http.MethodPost {
			t.Errorf("%s: status = %d Allow = %q, want 405 POST", method, rec.Code, rec.Header().Get("Allow"))
		}
	}
}

var routeLine = regexp.MustCompile(`authed\.HandleFunc\("([A-Z]+) ([^"]+)"`)
var authedRegistration = regexp.MustCompile(`authed\.Handle(Func)?\(`)
var pathParam = regexp.MustCompile(`\{[^}]+\}`)

// TestMCPRightKeyOpensNoProtectedRoute: the right key on each authed route, with no session, is still 401.
func TestMCPRightKeyOpensNoProtectedRoute(t *testing.T) {
	src, err := os.ReadFile("router.go")
	if err != nil {
		t.Fatalf("read router.go: %v", err)
	}
	routes := routeLine.FindAllStringSubmatch(string(src), -1)
	if len(routes) == 0 {
		t.Fatalf("found no protected routes in router.go")
	}
	if all := authedRegistration.FindAllStringIndex(string(src), -1); len(all) != len(routes) {
		t.Fatalf("router.go registers %d protected routes, the pattern matches %d; match the other form too", len(all), len(routes))
	}
	h := mcpTestRouter(t, mcpTestKeyHash)
	for _, r := range routes {
		target := pathParam.ReplaceAllString(r[2], "1")
		rec := serve(h, r[1], target, "Bearer "+mcpTestKey, nil, "{}")
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s with the right key, no session: status = %d, want 401", r[1], target, rec.Code)
		}
	}
}

// TestMCPThousandWrongKeysOneLine: 1,000 wrong keys in one window give one line with the count, and the right key then works.
func TestMCPThousandWrongKeysOneLine(t *testing.T) {
	const window = time.Second
	prevWindow := mcpKeyWindow
	mcpKeyWindow = window
	t.Cleanup(func() { mcpKeyWindow = prevWindow })
	var buf lockedLog
	prevOut := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prevOut) })

	h := mcpTestRouter(t, mcpTestKeyHash)
	for i := 0; i < 1000; i++ {
		rec := serve(h, http.MethodPost, mcpTestRoute, "Bearer "+mcpTestOtherKey, nil, "{}")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("wrong key %d: status = %d", i, rec.Code)
		}
	}
	want := fmt.Sprintf("mcp wrong key count=1000 in the last %s", window)
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(buf.String(), want) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	var out strings.Builder
	for _, line := range strings.Split(buf.String(), "\n") {
		if strings.Contains(line, "mcp wrong key") {
			out.WriteString(line + "\n")
		}
	}
	if n := strings.Count(out.String(), "\n"); n != 1 || !strings.Contains(out.String(), want) {
		t.Fatalf("mcp log = %q, want one line %q", out.String(), want)
	}
	if strings.Contains(out.String(), mcpTestKey) || strings.Contains(out.String(), mcpTestOtherKey) || strings.Contains(out.String(), mcpTestKeyHash) {
		t.Errorf("log carries a key or hash: %q", out.String())
	}
	headers := map[string]string{
		"Authorization": "Bearer " + mcpTestKey, "Mcp-Method": "tools/call",
		"Mcp-Name": mcpTestToolName, "MCP-Protocol-Version": mcpTestVersion,
	}
	if rec := mcpPost(h, mcpTestToolCall, headers); rec.Code != http.StatusOK {
		t.Errorf("right key after the wrong ones: status = %d, want 200", rec.Code)
	}
}
