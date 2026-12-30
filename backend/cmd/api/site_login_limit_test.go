package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

const (
	siteLoginRefused = `{"detail":"too many login attempts"}`
	siteLoginWrong   = `{"password":"fake-wrong-password"}`
)

// siteLoginPost sends one login through the built site and returns its status, headers, cookies and body.
func siteLoginPost(t *testing.T, p *rollbackProc, device *http.Cookie, body string) (int, http.Header, []*http.Cookie, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, p.base+"/auth/login", strings.NewReader(body))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if device != nil {
		req.AddCookie(device)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read login body: %v", err)
	}
	return resp.StatusCode, resp.Header, resp.Cookies(), strings.TrimSpace(string(out))
}

func siteCookieNamed(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// TestSiteLoginLimit runs the built site and this tree's backend in their own processes: both cookies
// arrive, a known device signs in while unknown attempts are refused, and the log says known.
func TestSiteLoginLimit(t *testing.T) {
	serverJS := os.Getenv(siteServerEnv)
	if serverJS == "" {
		t.Skipf("set %s to the built site's server.js to run", siteServerEnv)
	}
	backend := startSiteBackend(t)
	site := startSite(t, serverJS, backend.base)
	right := fmt.Sprintf(`{"password":%q}`, rollbackPassword)

	status, _, cookies, _ := siteLoginPost(t, site, nil, right)
	if status != http.StatusNoContent {
		t.Fatalf("first login: status = %d, want 204", status)
	}
	session := siteCookieNamed(cookies, "auth_token")
	device := siteCookieNamed(cookies, "device_token")
	if session == nil || device == nil {
		t.Fatalf("first login cookies = %v, want auth_token and device_token", cookies)
	}
	if !device.HttpOnly || device.SameSite != http.SameSiteStrictMode || device.Path != "/" {
		t.Errorf("device_token attributes: HttpOnly=%t SameSite=%v Path=%q", device.HttpOnly, device.SameSite, device.Path)
	}

	if status, _, _, _ := siteLoginPost(t, site, device, right); status != http.StatusNoContent {
		t.Fatalf("second login from the device: status = %d, want 204", status)
	}

	for i := 1; i <= 6; i++ {
		if status, _, _, _ := siteLoginPost(t, site, nil, siteLoginWrong); status != http.StatusUnauthorized {
			t.Fatalf("wrong attempt %d without a cookie: status = %d, want 401", i, status)
		}
	}
	status, header, _, body := siteLoginPost(t, site, nil, siteLoginWrong)
	if status != http.StatusTooManyRequests {
		t.Fatalf("seventh attempt without a cookie: status = %d, want 429", status)
	}
	if got := header.Get("Retry-After"); got != "30" {
		t.Errorf("Retry-After = %q, want 30", got)
	}
	if body != siteLoginRefused {
		t.Errorf("body = %q, want %q", body, siteLoginRefused)
	}
	if status, _, _, _ := siteLoginPost(t, site, nil, right); status != http.StatusTooManyRequests {
		t.Errorf("right password without a cookie during the wait: status = %d, want 429", status)
	}
	if status, _, _, _ := siteLoginPost(t, site, device, right); status != http.StatusNoContent {
		t.Errorf("known device during the unknown wait: status = %d, want 204", status)
	}
	padded := `{"password":"` + strings.Repeat("p", 4097-len(`{"password":""}`)) + `"}`
	if status, _, _, _ := siteLoginPost(t, site, nil, padded); status != http.StatusRequestEntityTooLarge {
		t.Errorf("4,097 bytes through the site: status = %d, want 413", status)
	}

	backend.stop()
	logs := backend.logs.String()
	if !strings.Contains(logs, "login succeeded: counter=known count=1") {
		t.Errorf("backend log has no known login line:\n%s", logs)
	}
	for _, secret := range []string{rollbackPassword, device.Value, session.Value} {
		if strings.Contains(logs, secret) {
			t.Errorf("backend log carries a secret")
		}
	}
}
