package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"investments-portfolio-manager/backend/internal/auth"
	"investments-portfolio-manager/backend/internal/cashflowfake"
	"investments-portfolio-manager/backend/internal/db"
)

const (
	siteSessionCookie = "auth_token"
	siteDeviceCookie  = "device_token"
	siteCookieName    = "AUTH_COOKIE_SECURE"
	siteCashflowPage  = siteBasePath + "/cashflow"
	siteLoginPage     = siteBasePath + "/login"
	siteLoginPath     = siteAPIPath + "/auth/login"
	siteLogoutPath    = siteAPIPath + "/auth/logout"
)

// startCookieBackend is startSiteBackend with the printed AUTH_COOKIE_SECURE setting kept or removed.
// Without it the backend keeps its default, which marks the cookies Secure.
func startCookieBackend(t *testing.T, keepPrinted bool) *rollbackProc {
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
	var fake []cashflowfake.EnvVar
	for _, e := range res.Env {
		if e.Name != siteCookieName || keepPrinted {
			fake = append(fake, e)
		}
	}
	return startRollbackProc(t, bin, rollbackEnv(fake, dbPath, dir, string(hash)))
}

// browserJar keeps and sends cookies the way the browser rule says: a Secure cookie is not kept when it
// arrives from a plain HTTP address, loopback included. The standard jar would send such a cookie back to
// http://127.0.0.1, so the rule is enforced here. Each browser talks to one scheme only.
type browserJar struct{ jar http.CookieJar }

func (j browserJar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	var kept []*http.Cookie
	for _, c := range cookies {
		if u.Scheme == "http" && c.Secure {
			continue
		}
		kept = append(kept, c)
	}
	j.jar.SetCookies(u, kept)
}

func (j browserJar) Cookies(u *url.URL) []*http.Cookie { return j.jar.Cookies(u) }

// siteBrowser sends requests the way a browser does: cookies go through browserJar, and redirects are not followed.
type siteBrowser struct {
	t      *testing.T
	client *http.Client
	jar    browserJar
	root   string
}

func newSiteBrowser(t *testing.T, root string, transport http.RoundTripper) siteBrowser {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookie jar: %v", err)
	}
	b := browserJar{jar: jar}
	client := &http.Client{
		Transport:     transport,
		Jar:           b,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return siteBrowser{t: t, client: client, jar: b, root: root}
}

// siteReply is a response with its body read and closed.
type siteReply struct {
	status   int
	location string
	cookies  []*http.Cookie
}

func (b siteBrowser) send(method, path, body string) siteReply {
	b.t.Helper()
	req, err := http.NewRequest(method, b.root+path, strings.NewReader(body))
	if err != nil {
		b.t.Fatalf("request %s: %v", path, err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := b.client.Do(req)
	if err != nil {
		b.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)
	return siteReply{status: resp.StatusCode, location: resp.Header.Get("Location"), cookies: resp.Cookies()}
}

// wantLoginCookies checks a login answer: 204, and both cookies carry Secure only when wanted.
func wantLoginCookies(t *testing.T, reply siteReply, wantSecure bool) {
	t.Helper()
	if reply.status != http.StatusNoContent {
		t.Fatalf("login status = %d, want 204", reply.status)
	}
	for _, name := range []string{siteSessionCookie, siteDeviceCookie} {
		c := siteCookieNamed(reply.cookies, name)
		if c == nil {
			t.Fatalf("login set no %s cookie", name)
		}
		if c.Secure != wantSecure {
			t.Fatalf("%s Secure = %t, want %t", name, c.Secure, wantSecure)
		}
	}
}

// deviceID returns the known-device id in a login answer's device cookie.
func deviceID(t *testing.T, reply siteReply) string {
	t.Helper()
	c := siteCookieNamed(reply.cookies, siteDeviceCookie)
	if c == nil {
		t.Fatalf("login set no %s cookie", siteDeviceCookie)
	}
	id, ok := auth.CheckDeviceCookie(rollbackJWTSecret, c.Value, time.Now())
	if !ok || id == "" {
		t.Fatalf("device cookie is not a valid device id")
	}
	return id
}

// wantPage checks that the protected page answers 200 for the browser's cookies.
func (b siteBrowser) wantPage() {
	b.t.Helper()
	if reply := b.send(http.MethodGet, siteCashflowPage, ""); reply.status != http.StatusOK {
		b.t.Fatalf("protected page status = %d, want 200", reply.status)
	}
}

// wantSentToLogin checks that the protected page redirects the browser to sign-in.
func (b siteBrowser) wantSentToLogin() {
	b.t.Helper()
	reply := b.send(http.MethodGet, siteCashflowPage, "")
	if reply.status < 300 || reply.status >= 400 {
		b.t.Fatalf("protected page status = %d, want a redirect to sign-in", reply.status)
	}
	u, err := url.Parse(reply.location)
	if err != nil || u.Path != siteLoginPage {
		b.t.Fatalf("redirect to %q, want %s", reply.location, siteLoginPage)
	}
}

// runFullSequence signs in, reads the protected page, signs in again as the same device, signs out and
// checks that the page sends the browser to sign-in. wantSecure is the Secure flag the cookies must carry.
func runFullSequence(t *testing.T, b siteBrowser, wantSecure bool) {
	t.Helper()
	first := b.send(http.MethodPost, siteLoginPath, fmt.Sprintf(`{"password":%q}`, rollbackPassword))
	wantLoginCookies(t, first, wantSecure)
	b.wantPage()
	firstDevice := deviceID(t, first)

	second := b.send(http.MethodPost, siteLoginPath, fmt.Sprintf(`{"password":%q}`, rollbackPassword))
	wantLoginCookies(t, second, wantSecure)
	if got := deviceID(t, second); got != firstDevice {
		t.Fatalf("second login device = %q, want the first device %q", got, firstDevice)
	}

	logout := b.send(http.MethodPost, siteLogoutPath, "")
	if logout.status != http.StatusNoContent {
		t.Fatalf("logout status = %d, want 204", logout.status)
	}
	c := siteCookieNamed(logout.cookies, siteSessionCookie)
	if c == nil || c.Secure != wantSecure {
		t.Fatalf("logout session cookie: got %v, want Secure %t", c, wantSecure)
	}
	b.wantSentToLogin()
}

func TestSiteCookies(t *testing.T) {
	serverJS := os.Getenv(siteServerEnv)
	if serverJS == "" {
		t.Skipf("set %s to the built site's server.js to run", siteServerEnv)
	}

	t.Run("default over HTTPS", func(t *testing.T) {
		site := startSite(t, serverJS, startCookieBackend(t, false).base)
		root := strings.TrimSuffix(site.base, siteAPIPath)
		target, err := url.Parse(root)
		if err != nil {
			t.Fatalf("parse site root: %v", err)
		}
		tlsSrv := httptest.NewTLSServer(httputil.NewSingleHostReverseProxy(target))
		t.Cleanup(tlsSrv.Close)
		b := newSiteBrowser(t, tlsSrv.URL, tlsSrv.Client().Transport)
		runFullSequence(t, b, true)
	})

	t.Run("default over plain HTTP", func(t *testing.T) {
		site := startSite(t, serverJS, startCookieBackend(t, false).base)
		root := strings.TrimSuffix(site.base, siteAPIPath)
		b := newSiteBrowser(t, root, nil)
		reply := b.send(http.MethodPost, siteLoginPath, fmt.Sprintf(`{"password":%q}`, rollbackPassword))
		wantLoginCookies(t, reply, true)
		u, err := url.Parse(root)
		if err != nil {
			t.Fatalf("parse site root: %v", err)
		}
		if kept := b.jar.Cookies(u); len(kept) != 0 {
			t.Fatalf("jar kept %d cookies from a Secure login over plain HTTP, want none", len(kept))
		}
		b.wantSentToLogin()
	})

	t.Run("local setting over plain HTTP", func(t *testing.T) {
		site := startSite(t, serverJS, startCookieBackend(t, true).base)
		root := strings.TrimSuffix(site.base, siteAPIPath)
		runFullSequence(t, newSiteBrowser(t, root, nil), false)
	})
}
