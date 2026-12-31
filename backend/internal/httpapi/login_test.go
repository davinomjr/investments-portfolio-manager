package httpapi

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/auth"
	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/services"
)

const (
	loginTestPassword  = "fake-login-password"
	loginWrongPassword = "fake-wrong-password"
	loginRefusedBody   = `{"detail":"too many login attempts"}`
)

var loginTestCfg = config.Config{
	DefaultUserID: 1, AuthJWTSecret: testJWTSecret, AuthJWTExpiry: time.Hour,
	CORSOrigins: []string{"http://localhost:3000"},
}

// loginRig is the real routes with a fake clock, a counted comparison and a log the test can read.
type loginRig struct {
	h        http.Handler
	gate     *loginGate
	clock    *loginClockAt
	logs     *loginLog
	out      *lockedLog
	compares atomic.Int64
	// block, when set, holds comparisons of blockPassword (all, if empty) until it closes.
	block         chan struct{}
	blockPassword string
	// verdicts, when set, gives each comparison its result, in the order they are sent.
	verdicts chan bool
}

func newLoginRig(t *testing.T) *loginRig {
	t.Helper()
	r := &loginRig{clock: &loginClockAt{t: loginStart}, out: &lockedLog{}}
	r.logs = newLoginLog(log.New(r.out, "", 0), time.Minute)
	r.logs.after = func(time.Duration, func()) {}
	r.gate = newLoginGate(loginTestCfg, r.clock.now, r.logs, r.compare)
	r.h = newRouter(services.New(newTestDB(t), loginTestCfg), loginTestCfg, r.gate)
	return r
}

func (r *loginRig) compare(password string) bool {
	r.compares.Add(1)
	if r.verdicts != nil {
		return <-r.verdicts
	}
	if r.block != nil && (r.blockPassword == "" || password == r.blockPassword) {
		<-r.block
	}
	return password == loginTestPassword
}

func (r *loginRig) postRaw(body string, chunked bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(body))
	if chunked {
		req.ContentLength = -1
	}
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	return rec
}

func (r *loginRig) try(device *http.Cookie, password string) *httptest.ResponseRecorder {
	return serve(r.h, http.MethodPost, "/auth/login", "", device, `{"password":"`+password+`"}`)
}

// loginWrongAt sends n wrong passwords from device, each of which must get want.
func loginWrongAt(t *testing.T, r *loginRig, device *http.Cookie, n, want int) {
	t.Helper()
	for i := 0; i < n; i++ {
		if rec := r.try(device, loginWrongPassword); rec.Code != want {
			t.Fatalf("wrong attempt %d: status = %d, want %d", i+1, rec.Code, want)
		}
	}
}

func loginWantRefused(t *testing.T, rec *httptest.ResponseRecorder, retryAfter string) {
	t.Helper()
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", rec.Code)
	}
	if got := rec.Header().Get("Retry-After"); got != retryAfter {
		t.Errorf("Retry-After = %q, want %q", got, retryAfter)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != loginRefusedBody {
		t.Errorf("body = %q, want %q", got, loginRefusedBody)
	}
}

func loginCookie(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func loginKnownCount(l *loginLimit) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.known)
}

// loginPaddedBody is a JSON body of exactly size bytes whose password is made of p.
func loginPaddedBody(size int) string {
	return `{"password":"` + strings.Repeat("p", size-len(`{"password":""}`)) + `"}`
}

func TestLoginSixWrongThenRefused(t *testing.T) {
	r := newLoginRig(t)
	loginWrongAt(t, r, nil, 6, http.StatusUnauthorized)
	before := r.compares.Load()
	loginWantRefused(t, r.try(nil, loginWrongPassword), "30")
	loginWantRefused(t, r.try(nil, loginTestPassword), "30")
	if got := r.compares.Load(); got != before {
		t.Errorf("refused attempts ran %d comparisons, want none", got-before)
	}
	r.clock.t = r.clock.t.Add(30 * time.Second)
	if rec := r.try(nil, loginTestPassword); rec.Code != http.StatusNoContent {
		t.Errorf("right password at the end of the wait: status = %d, want 204", rec.Code)
	}
}

func TestLoginRetryAfterRoundsUp(t *testing.T) {
	tests := []struct {
		name  string
		after time.Duration
		want  string
	}{
		{"right after the sixth attempt", 0, "30"},
		{"29.5 seconds left", 500 * time.Millisecond, "30"},
		{"half a second left", 29*time.Second + 500*time.Millisecond, "1"},
		{"one nanosecond left", 30*time.Second - time.Nanosecond, "1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newLoginRig(t)
			loginWrongAt(t, r, nil, 6, http.StatusUnauthorized)
			r.clock.t = r.clock.t.Add(tt.after)
			loginWantRefused(t, r.try(nil, loginWrongPassword), tt.want)
		})
	}
}

func TestLoginBadBodiesAreNotCounted(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		chunked bool
		want    int
	}{
		{"unreadable JSON", `{"password":`, false, http.StatusBadRequest},
		{"missing password", `{}`, false, http.StatusBadRequest},
		{"empty password", `{"password":""}`, false, http.StatusBadRequest},
		{"text after the JSON", `{"password":"fake"} extra`, false, http.StatusBadRequest},
		{"4,097 bytes", loginPaddedBody(loginBodyLimit + 1), false, http.StatusRequestEntityTooLarge},
		{"4,097 bytes chunked", loginPaddedBody(loginBodyLimit + 1), true, http.StatusRequestEntityTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newLoginRig(t)
			for i := 0; i < 10; i++ {
				if rec := r.postRaw(tt.body, tt.chunked); rec.Code != tt.want {
					t.Fatalf("attempt %d: status = %d, want %d", i+1, rec.Code, tt.want)
				}
			}
			if got := loginLevel(r.gate.limit, ""); got != 0 {
				t.Errorf("count = %d after ten rejected bodies, want 0", got)
			}
		})
	}
}

func TestLoginFourKiBIsReadAndCounted(t *testing.T) {
	r := newLoginRig(t)
	if rec := r.postRaw(loginPaddedBody(loginBodyLimit), false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("4,096 bytes: status = %d, want 401 from the password check", rec.Code)
	}
	if got := loginLevel(r.gate.limit, ""); got != 1 {
		t.Errorf("count = %d, want 1", got)
	}
}

func TestLoginSetsBothCookies(t *testing.T) {
	r := newLoginRig(t)
	rec := r.try(nil, loginTestPassword)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	session := loginCookie(rec, "auth_token")
	device := loginCookie(rec, loginDeviceName)
	if session == nil || device == nil {
		t.Fatalf("cookies = %v, want auth_token and device_token", rec.Result().Cookies())
	}
	for _, c := range []*http.Cookie{session, device} {
		if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Domain != "" || !c.Secure {
			t.Errorf("%s attributes: HttpOnly=%t SameSite=%v Path=%q Domain=%q Secure=%t", c.Name, c.HttpOnly, c.SameSite, c.Path, c.Domain, c.Secure)
		}
	}
	if session.MaxAge != int(time.Hour.Seconds()) {
		t.Errorf("auth_token MaxAge = %d, want %d", session.MaxAge, int(time.Hour.Seconds()))
	}
	if device.MaxAge != int(auth.DeviceCookieLifetime.Seconds()) {
		t.Errorf("device_token MaxAge = %d, want 180 days", device.MaxAge)
	}
	// Every attribute on the wire, and nothing else: Secure is set, and no Expires or Domain.
	wantSession := []string{"HttpOnly", "Max-Age=3600", "Path=/", "SameSite=Strict", "Secure"}
	wantDevice := []string{"HttpOnly", "Max-Age=15552000", "Path=/", "SameSite=Strict", "Secure"}
	if got := loginSetCookieAttrs(t, rec, "auth_token"); !slices.Equal(got, wantSession) {
		t.Errorf("auth_token attributes = %v, want %v", got, wantSession)
	}
	if got := loginSetCookieAttrs(t, rec, loginDeviceName); !slices.Equal(got, wantDevice) {
		t.Errorf("device_token attributes = %v, want %v", got, wantDevice)
	}
	id, ok := auth.CheckDeviceCookie(testJWTSecret, device.Value, r.clock.now())
	if !ok {
		t.Fatalf("device_token value is not a known device")
	}
	// The expiry inside the value is the same 180 days as Max-Age.
	expiry := loginStart.Add(auth.DeviceCookieLifetime)
	if _, ok := auth.CheckDeviceCookie(testJWTSecret, device.Value, expiry.Add(-time.Second)); !ok {
		t.Errorf("device value unknown one second before its expiry")
	}
	if _, ok := auth.CheckDeviceCookie(testJWTSecret, device.Value, expiry); ok {
		t.Errorf("device value known at its expiry")
	}

	// A second login from the same device keeps its id and moves the expiry forward.
	r.clock.t = r.clock.t.Add(time.Hour)
	renewed := loginCookie(r.try(device, loginTestPassword), loginDeviceName)
	if renewed == nil {
		t.Fatalf("second login set no device_token")
	}
	gotID, ok := auth.CheckDeviceCookie(testJWTSecret, renewed.Value, r.clock.now())
	if !ok || gotID != id {
		t.Errorf("renewed id = %q ok=%t, want %q", gotID, ok, id)
	}
	oldExpiry := loginStart.Add(auth.DeviceCookieLifetime)
	if _, ok := auth.CheckDeviceCookie(testJWTSecret, renewed.Value, oldExpiry.Add(time.Second)); !ok {
		t.Errorf("renewed value expired at the old expiry")
	}
	if _, ok := auth.CheckDeviceCookie(testJWTSecret, device.Value, oldExpiry.Add(time.Second)); ok {
		t.Errorf("original value still known after its expiry")
	}
}

func TestLoginKnownDevicesHaveSeparateCounters(t *testing.T) {
	r := newLoginRig(t)
	a := &http.Cookie{Name: loginDeviceName, Value: loginCookie(r.try(nil, loginTestPassword), loginDeviceName).Value}
	b := &http.Cookie{Name: loginDeviceName, Value: loginCookie(r.try(nil, loginTestPassword), loginDeviceName).Value}
	loginWrongAt(t, r, a, 6, http.StatusUnauthorized)
	loginWantRefused(t, r.try(a, loginTestPassword), "30")
	if rec := r.try(b, loginTestPassword); rec.Code != http.StatusNoContent {
		t.Errorf("device B right password: status = %d, want 204", rec.Code)
	}
	if rec := r.try(nil, loginTestPassword); rec.Code != http.StatusNoContent {
		t.Errorf("no cookie right password: status = %d, want 204", rec.Code)
	}
	loginWantRefused(t, r.try(a, loginTestPassword), "30")
	r.clock.t = r.clock.t.Add(30 * time.Second)
	if rec := r.try(a, loginTestPassword); rec.Code != http.StatusNoContent {
		t.Errorf("device A at the end of its wait: status = %d, want 204", rec.Code)
	}
}

func TestLoginKnownDeviceSignsInDuringUnknownWait(t *testing.T) {
	r := newLoginRig(t)
	known := &http.Cookie{Name: loginDeviceName, Value: loginCookie(r.try(nil, loginTestPassword), loginDeviceName).Value}
	loginWrongAt(t, r, nil, 6, http.StatusUnauthorized)
	loginWantRefused(t, r.try(nil, loginTestPassword), "30")
	rec := r.try(known, loginTestPassword)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("known device during the unknown wait: status = %d, want 204", rec.Code)
	}
	session := loginCookie(rec, "auth_token")
	if got := serve(r.h, http.MethodGet, "/positions", "", session, ""); got.Code != http.StatusOK {
		t.Errorf("positions with a session during the unknown wait: status = %d, want 200", got.Code)
	}
}

func TestLoginForgedDeviceCookieUsesUnknownCounter(t *testing.T) {
	now := loginStart
	valid, err := auth.IssueDeviceCookie(testJWTSecret, now, "")
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	session, err := auth.GenerateToken(testJWTSecret, 1, time.Hour)
	if err != nil {
		t.Fatalf("session token: %v", err)
	}
	foreign, _ := auth.IssueDeviceCookie("another-fake-secret", now, "")
	expired, _ := auth.IssueDeviceCookie(testJWTSecret, now.Add(-auth.DeviceCookieLifetime-time.Hour), "")
	tests := []struct {
		name  string
		value string
	}{
		{"session token", session},
		{"altered signature", loginAlterAt(valid, len(valid)-1)},
		{"altered id", loginAlterAt(valid, 3)},
		{"foreign key", foreign},
		{"expired", expired},
		{"missing part", valid[:strings.LastIndex(valid, ".")]},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newLoginRig(t)
			cookie := &http.Cookie{Name: loginDeviceName, Value: tt.value}
			loginWrongAt(t, r, cookie, 6, http.StatusUnauthorized)
			loginWantRefused(t, r.try(cookie, loginTestPassword), "30")
			loginWantRefused(t, r.try(nil, loginTestPassword), "30")
			if got := loginKnownCount(r.gate.limit); got != 0 {
				t.Errorf("known counters = %d, want 0", got)
			}
		})
	}
}

// loginAlterAt changes the byte at i to a different one, so the value keeps its shape but no longer verifies.
func loginAlterAt(s string, i int) string {
	b := []byte(s)
	if b[i] == 'A' {
		b[i] = 'B'
	} else {
		b[i] = 'A'
	}
	return string(b)
}

func TestLoginForwardedAddressesDoNotChangeCounter(t *testing.T) {
	r := newLoginRig(t)
	for n := 1; n <= 6; n++ {
		req := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(`{"password":"`+loginWrongPassword+`"}`))
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("203.0.113.%d", n))
		req.Header.Set("X-Real-IP", fmt.Sprintf("198.51.100.%d", n))
		req.Header.Set("Forwarded", fmt.Sprintf("for=192.0.2.%d", n))
		req.Header.Set("CF-Connecting-IP", fmt.Sprintf("100.64.0.%d", n))
		rec := httptest.NewRecorder()
		r.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status = %d, want 401", n, rec.Code)
		}
	}
	loginWantRefused(t, r.try(nil, loginWrongPassword), "30")
}

func TestLoginParallelWithFrozenClockComparesSix(t *testing.T) {
	r := newLoginRig(t)
	const total = 100
	const allowed = 6
	r.verdicts = make(chan bool, allowed)
	codes := make(chan int, total)
	for i := 0; i < total; i++ {
		go func() {
			codes <- r.try(nil, loginTestPassword).Code
		}()
	}
	for i := 0; i < total-allowed; i++ {
		if code := loginRecv(t, codes); code != http.StatusTooManyRequests {
			t.Fatalf("refused request %d: status = %d, want 429", i+1, code)
		}
	}
	// One comparison gets the right answer, the other five get wrong ones; the order is not chosen.
	r.verdicts <- true
	for i := 0; i < allowed-1; i++ {
		r.verdicts <- false
	}
	var succeeded, failed int
	for i := 0; i < allowed; i++ {
		switch code := loginRecv(t, codes); code {
		case http.StatusNoContent:
			succeeded++
		case http.StatusUnauthorized:
			failed++
		default:
			t.Errorf("admitted request %d: status = %d, want 204 or 401", i+1, code)
		}
	}
	if succeeded != 1 || failed != allowed-1 {
		t.Errorf("admitted: %d succeeded and %d failed, want 1 and %d", succeeded, failed, allowed-1)
	}
	if got := r.compares.Load(); got != allowed {
		t.Errorf("comparisons = %d, want %d", got, allowed)
	}
	if got := loginLevel(r.gate.limit, ""); got != 0 {
		t.Errorf("count after the success and the five wrong answers = %d, want 0", got)
	}
}

func TestLoginKnownDeviceAndSessionWhileUnknownComparisonsBlocked(t *testing.T) {
	r := newLoginRig(t)
	first := r.try(nil, loginTestPassword)
	known := &http.Cookie{Name: loginDeviceName, Value: loginCookie(first, loginDeviceName).Value}
	session := loginCookie(first, "auth_token")
	const attacker = "fake-attacker-password"
	r.block = make(chan struct{})
	r.blockPassword = attacker
	codes := make(chan int, 6)
	for i := 0; i < 6; i++ {
		go func() {
			codes <- r.try(nil, attacker).Code
		}()
	}
	deadline := time.Now().Add(10 * time.Second)
	for r.compares.Load() < 1+6 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := r.compares.Load(); got != 1+6 {
		t.Fatalf("comparisons before the check = %d, want the six blocked ones", got)
	}
	loginWantRefused(t, r.try(nil, attacker), "30")
	if rec := r.try(known, loginTestPassword); rec.Code != http.StatusNoContent {
		t.Errorf("known device while unknown comparisons are blocked: status = %d, want 204", rec.Code)
	}
	if got := serve(r.h, http.MethodGet, "/positions", "", session, ""); got.Code != http.StatusOK {
		t.Errorf("session while unknown comparisons are blocked: status = %d, want 200", got.Code)
	}
	close(r.block)
	for i := 0; i < 6; i++ {
		if code := loginRecv(t, codes); code != http.StatusUnauthorized {
			t.Errorf("blocked attempt %d: status = %d, want 401", i+1, code)
		}
	}
	loginWantRefused(t, r.try(nil, attacker), "30")
}

func TestLoginRealBodiesOverTheWire(t *testing.T) {
	tests := []struct {
		name    string
		size    int
		chunked bool
		want    int
		count   int
	}{
		{"4,096 bytes with a length", loginBodyLimit, false, http.StatusUnauthorized, 1},
		{"4,096 bytes chunked", loginBodyLimit, true, http.StatusUnauthorized, 1},
		{"4,097 bytes with a length", loginBodyLimit + 1, false, http.StatusRequestEntityTooLarge, 0},
		{"4,097 bytes chunked", loginBodyLimit + 1, true, http.StatusRequestEntityTooLarge, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newLoginRig(t)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if tt.chunked && req.ContentLength != -1 {
					t.Errorf("server saw content length %d, want a chunked body", req.ContentLength)
				}
				if !tt.chunked && req.ContentLength != int64(tt.size) {
					t.Errorf("server saw content length %d, want %d", req.ContentLength, tt.size)
				}
				r.h.ServeHTTP(w, req)
			}))
			t.Cleanup(srv.Close)
			body := loginPaddedBody(tt.size)
			var reader io.Reader = strings.NewReader(body)
			if tt.chunked {
				reader = io.MultiReader(strings.NewReader(body))
			}
			req, err := http.NewRequest(http.MethodPost, srv.URL+"/auth/login", reader)
			if err != nil {
				t.Fatalf("request: %v", err)
			}
			if tt.chunked {
				req.ContentLength = -1
			}
			resp, err := srv.Client().Do(req)
			if err != nil {
				t.Fatalf("send: %v", err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != tt.want {
				t.Errorf("status = %d, want %d", resp.StatusCode, tt.want)
			}
			if got := loginLevel(r.gate.limit, ""); got != tt.count {
				t.Errorf("count = %d, want %d", got, tt.count)
			}
		})
	}
}

// loginSetCookieAttrs returns the attributes of the Set-Cookie line for name, without its name=value part.
func loginSetCookieAttrs(t *testing.T, rec *httptest.ResponseRecorder, name string) []string {
	t.Helper()
	for _, raw := range rec.Header().Values("Set-Cookie") {
		if strings.HasPrefix(raw, name+"=") {
			parts := strings.Split(raw, "; ")
			attrs := parts[1:]
			slices.Sort(attrs)
			return attrs
		}
	}
	t.Fatalf("no Set-Cookie for %s", name)
	return nil
}

func TestLoginLogThroughHandler(t *testing.T) {
	r := newLoginRig(t)
	var flushes []func()
	r.logs.after = func(_ time.Duration, f func()) { flushes = append(flushes, f) }
	a := &http.Cookie{Name: loginDeviceName, Value: loginCookie(r.try(nil, loginTestPassword), loginDeviceName).Value}
	b := &http.Cookie{Name: loginDeviceName, Value: loginCookie(r.try(nil, loginTestPassword), loginDeviceName).Value}
	r.try(nil, loginWrongPassword)
	r.try(a, loginTestPassword)
	r.try(a, loginWrongPassword)
	loginWrongAt(t, r, a, 5, http.StatusUnauthorized)
	loginWrongAt(t, r, b, 6, http.StatusUnauthorized)
	loginWrongAt(t, r, nil, 5, http.StatusUnauthorized)
	loginWantRefused(t, r.try(a, loginWrongPassword), "30")
	loginWantRefused(t, r.try(a, loginWrongPassword), "30")
	loginWantRefused(t, r.try(b, loginWrongPassword), "30")
	loginWantRefused(t, r.try(nil, loginWrongPassword), "30")
	for _, f := range flushes {
		f()
	}
	out := r.out.String()
	for _, want := range []string{
		"login succeeded: counter=unknown count=1",
		"login wrong password: counter=unknown count=1",
		"login succeeded: counter=known count=1",
		"login wrong password: counter=known count=1",
		"login wrong password: counter=known count=6",
		"login wrong password: counter=unknown count=6",
		"login refused: counter=known count=3 in the last 1m0s",
		"login refused: counter=unknown count=1 in the last 1m0s",
	} {
		if !strings.Contains(out, want+"\n") {
			t.Errorf("log lacks %q:\n%s", want, out)
		}
	}
	if n := strings.Count(out, "login refused: counter=known"); n != 1 {
		t.Errorf("known refusals written as %d lines, want one shared sum", n)
	}
}

func loginRecv(t *testing.T, codes <-chan int) int {
	t.Helper()
	select {
	case code := <-codes:
		return code
	case <-time.After(10 * time.Second):
		t.Fatalf("a request did not finish")
		return 0
	}
}

func TestLoginAttemptStaysCountedWhenClientLeaves(t *testing.T) {
	r := newLoginRig(t)
	r.block = make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(`{"password":"`+loginWrongPassword+`"}`)).WithContext(ctx)
	done := make(chan struct{})
	go func() {
		r.h.ServeHTTP(httptest.NewRecorder(), req)
		close(done)
	}()
	deadline := time.Now().Add(10 * time.Second)
	for r.compares.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	cancel()
	close(r.block)
	<-done
	if got := loginLevel(r.gate.limit, ""); got != 1 {
		t.Errorf("count = %d after the client left, want 1", got)
	}
}

func TestLoginSessionAndLogout(t *testing.T) {
	r := newLoginRig(t)
	session := loginCookie(r.try(nil, loginTestPassword), "auth_token")
	loginWrongAt(t, r, nil, 6, http.StatusUnauthorized)
	loginWantRefused(t, r.try(nil, loginWrongPassword), "30")
	if got := serve(r.h, http.MethodGet, "/positions", "", session, ""); got.Code != http.StatusOK {
		t.Errorf("positions with a session during the wait: status = %d, want 200", got.Code)
	}
	logout := serve(r.h, http.MethodPost, "/auth/logout", "", nil, "")
	var cleared bool
	for _, c := range logout.Result().Cookies() {
		if c.Name == loginDeviceName {
			t.Errorf("logout sent %s", loginDeviceName)
		}
		if c.Name == "auth_token" && c.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Errorf("logout did not clear auth_token")
	}
}

var loginRouteLine = regexp.MustCompile(`authed\.HandleFunc\("([A-Z]+) ([^"]+)"`)

// TestLoginProductionGateUsesRealClockAndMinuteWindow inspects what New builds: the clock must move, stay near the real time, and sum refusals per minute.
func TestLoginProductionGateUsesRealClockAndMinuteWindow(t *testing.T) {
	gate := productionLoginGate(loginTestCfg)
	first := gate.now()
	time.Sleep(2 * time.Millisecond)
	second := gate.now()
	if !second.After(first) {
		t.Errorf("clock did not move: %v then %v", first, second)
	}
	if d := time.Since(second); d < 0 || d > time.Minute {
		t.Errorf("clock is %v away from the real time, want near it", d)
	}
	if gate.logs.window != time.Minute {
		t.Errorf("log window = %v, want 1m0s", gate.logs.window)
	}
}

func TestLoginDeviceCookieOpensNoProtectedRoute(t *testing.T) {
	src, err := os.ReadFile("router.go")
	if err != nil {
		t.Fatalf("read router.go: %v", err)
	}
	routes := loginRouteLine.FindAllStringSubmatch(string(src), -1)
	if len(routes) == 0 {
		t.Fatalf("found no protected routes in router.go")
	}
	r := newLoginRig(t)
	// withAuth checks against the real clock, so a value issued at a fixed time would expire and stop the test from failing.
	device, err := auth.IssueDeviceCookie(testJWTSecret, time.Now(), "")
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	for _, route := range routes {
		target := pathParam.ReplaceAllString(route[2], "1")
		for _, name := range []string{loginDeviceName, "auth_token"} {
			rec := serve(r.h, route[1], target, "", &http.Cookie{Name: name, Value: device}, "{}")
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("%s %s with the device cookie as %s: status = %d, want 401", route[1], target, name, rec.Code)
			}
		}
	}
}

// loginLogLine is the only shape a login log line may take: no field beyond counter and count.
var loginLogLine = regexp.MustCompile(`^login (wrong password: counter=(known|unknown) count=\d+|succeeded: counter=(known|unknown) count=\d+|refused: counter=(known|unknown) count=\d+ in the last \S+)$`)

func TestLoginLogLines(t *testing.T) {
	r := newLoginRig(t)
	var flushes []func()
	r.logs.after = func(_ time.Duration, f func()) { flushes = append(flushes, f) }
	device := &http.Cookie{Name: loginDeviceName, Value: loginCookie(r.try(nil, loginTestPassword), loginDeviceName).Value}
	r.try(nil, loginWrongPassword)
	r.try(device, loginWrongPassword)
	loginWrongAt(t, r, nil, 5, http.StatusUnauthorized)
	loginWrongAt(t, r, device, 5, http.StatusUnauthorized)

	finished := make(chan struct{}, 1000)
	for i := 0; i < 1000; i++ {
		go func() {
			r.try(nil, loginWrongPassword)
			finished <- struct{}{}
		}()
	}
	for i := 0; i < 1000; i++ {
		<-finished
	}
	r.try(device, loginWrongPassword)
	r.try(device, loginWrongPassword)
	for _, f := range flushes {
		f()
	}

	out := r.out.String()
	for _, want := range []string{
		"login succeeded: counter=unknown count=1",
		"login wrong password: counter=unknown count=1",
		"login wrong password: counter=known count=1",
		"login refused: counter=unknown count=1000 in the last 1m0s",
		"login refused: counter=known count=2 in the last 1m0s",
	} {
		if !strings.Contains(out, want+"\n") {
			t.Errorf("log lacks %q", want)
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if !loginLogLine.MatchString(line) {
			t.Errorf("log line %q has an unexpected shape", line)
		}
	}
	for _, secret := range []string{loginTestPassword, loginWrongPassword, device.Value} {
		if strings.Contains(out, secret) {
			t.Errorf("log carries %q", secret)
		}
	}
}
