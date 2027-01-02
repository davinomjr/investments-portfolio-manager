package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/connector"
)

const (
	siteStubSlowPath  = "/slow"
	siteStubSlowAfter = 40 * time.Second
	siteStubUploadAt  = siteAPIPath + "/upload"
	siteSlowShortRead = 250 * time.Millisecond
	siteSlowOpenLimit = 5 * time.Second
	siteSlowCheckWait = 2 * time.Second
	siteSlowGap       = 15 * time.Millisecond
)

// startSiteStub runs a backend that never answers, except /health, which answers at once, and /slow, which
// answers after 40 seconds. Closing the stop channel releases the held requests before the server closes.
func startSiteStub(t *testing.T) string {
	t.Helper()
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			w.WriteHeader(http.StatusOK)
		case siteStubSlowPath:
			select {
			case <-time.After(siteStubSlowAfter):
				_, _ = io.WriteString(w, "done")
			case <-stop:
			}
		default:
			select {
			case <-stop:
			case <-r.Context().Done():
			}
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(stop) })
	return srv.URL
}

// siteRoot is the site's address without the base path.
func siteRoot(p *rollbackProc) string {
	return strings.TrimSuffix(p.base, siteAPIPath)
}

func siteHost(p *rollbackProc) string {
	return strings.TrimPrefix(siteRoot(p), "http://")
}

// TestSiteLimits checks the site's limits in front of a backend that never answers: a request that stops
// sending closes at the header or request limit, a dripping sender gets no longer, and a slow answer arrives.
func TestSiteLimits(t *testing.T) {
	serverJS := os.Getenv(siteServerEnv)
	if serverJS == "" {
		t.Skipf("set %s to the built site's start file to run", siteServerEnv)
	}
	site := startSite(t, serverJS, startSiteStub(t))
	host := siteHost(site)

	headers := "GET " + siteAPIPath + "/health HTTP/1.1\r\nHost: " + host + "\r\n"
	cases := []struct {
		name   string
		prefix string
		drip   bool
		lo, hi time.Duration
	}{
		{"partial headers", headers, false, 15 * time.Second, 20 * time.Second},
		{"silent connection", "", false, 15 * time.Second, 20 * time.Second},
		{"dripped headers", headers + "X-Drip: ", true, 15 * time.Second, 20 * time.Second},
		{"partial body on api", limitPost(siteStubUploadAt, host), false, 30 * time.Second, 35 * time.Second},
		{"dripped body on api", limitPost(siteStubUploadAt, host), true, 30 * time.Second, 35 * time.Second},
		{"partial body with upgrade headers", limitPost(siteStubUploadAt, host, "Connection: Upgrade", "Upgrade: websocket"), false, 30 * time.Second, 35 * time.Second},
		{"complete upgrade request to unknown path", "GET /no-such-page HTTP/1.1\r\nHost: " + host + "\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n", false, 0, 15 * time.Second},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			elapsed, _ := limitClose(t, host, c.prefix, c.drip)
			if elapsed < c.lo || elapsed > c.hi {
				t.Errorf("closed after %s, want between %s and %s", elapsed, c.lo, c.hi)
			}
		})
	}

	t.Run("answer after 40 seconds arrives", func(t *testing.T) {
		t.Parallel()
		client := &http.Client{Timeout: 2 * time.Minute}
		resp, err := client.Get(site.base + siteStubSlowPath)
		if err != nil {
			t.Fatalf("slow answer: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		out, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK || string(out) != "done" {
			t.Errorf("slow answer = %d %q, want 200 \"done\"", resp.StatusCode, out)
		}
	})
}

// startLongCallStub runs the connector with a reader that waits for its own deadline, on the backend's own
// server limits, so the site relays a call that is still running after 60 seconds.
func startLongCallStub(t *testing.T) string {
	t.Helper()
	handler := connector.New(time.Now, log.New(io.Discard, "", 0), limitWaitingReader{})
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.Handle("/", handler)
	srv := newServer(l.Addr().String(), mux)
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	return "http://" + l.Addr().String()
}

// TestSiteLongCall sends the 60-second tool call through the built site and expects the connector's own
// time-limit text with status 200, not a dropped connection.
func TestSiteLongCall(t *testing.T) {
	serverJS := os.Getenv(siteServerEnv)
	if serverJS == "" {
		t.Skipf("set %s to the built site's start file to run", siteServerEnv)
	}
	site := startSite(t, serverJS, startLongCallStub(t))

	params := fmt.Sprintf(`{"name":%q,"arguments":{},%s}`, limitCallTool, fmt.Sprintf(siteMCPMetaClient, siteMCPVersion))
	req, err := http.NewRequest(http.MethodPost, site.base+siteMCPPath, strings.NewReader(rpcBody(1, "tools/call", params)))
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

// slowPlan is one held connection: its case name and the bytes it sends before going quiet.
type slowPlan struct {
	name   string
	prefix string
}

// slowPlans lists the 200 connections of one case: 100 with partial headers, half with the key, and 100 with
// partial bodies that each declare 100 bytes: 50 to /mcp with the key, 25 to /mcp without it, 25 to login.
func slowPlans(host, key string) []slowPlan {
	mcp := siteAPIPath + siteMCPPath
	withKey := "POST " + mcp + " HTTP/1.1\r\nHost: " + host + "\r\nAuthorization: Bearer " + key + "\r\n"
	withoutKey := "POST " + mcp + " HTTP/1.1\r\nHost: " + host + "\r\n"
	var plans []slowPlan
	add := func(n int, name, prefix string) {
		for i := 0; i < n; i++ {
			plans = append(plans, slowPlan{name, prefix})
		}
	}
	add(50, "headers with key", withKey)
	add(50, "headers without key", withoutKey)
	add(50, "body with key", limitPost(mcp, host, "Authorization: Bearer "+key, "MCP-Protocol-Version: "+siteMCPVersion))
	add(25, "body without key", limitPost(mcp, host))
	add(25, "body on login", limitPost(siteLoginPath, host))
	return plans
}

// slowDial opens one connection to host and sends its prefix.
func slowDial(host string, plan slowPlan) (net.Conn, error) {
	conn, err := net.DialTimeout("tcp", host, 10*time.Second)
	if err != nil {
		return nil, err
	}
	if _, err := io.WriteString(conn, plan.prefix); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

// openSlow opens every planned connection, one after another with a short gap, or all at once. It fails
// when opening takes longer than siteSlowOpenLimit, because the close windows are counted from the first one.
func openSlow(t *testing.T, host string, plans []slowPlan, together bool) []net.Conn {
	t.Helper()
	conns := make([]net.Conn, len(plans))
	errs := make([]error, len(plans))
	start := time.Now()
	if together {
		var wg sync.WaitGroup
		for i := range plans {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				conns[i], errs[i] = slowDial(host, plans[i])
			}(i)
		}
		wg.Wait()
	} else {
		for i := range plans {
			conns[i], errs[i] = slowDial(host, plans[i])
			time.Sleep(siteSlowGap)
		}
	}
	for i, err := range errs {
		if err != nil {
			t.Fatalf("open %s connection %d: %v", plans[i].name, i, err)
		}
	}
	if elapsed := time.Since(start); elapsed > siteSlowOpenLimit {
		t.Fatalf("opening %d connections took %s, want at most %s", len(plans), elapsed, siteSlowOpenLimit)
	}
	return conns
}

// confirmSlowOpen reads from every connection at once. A short read must time out: data or an end means the
// site answered or closed the connection.
func confirmSlowOpen(t *testing.T, plans []slowPlan, conns []net.Conn, when string) {
	t.Helper()
	var wg sync.WaitGroup
	for i := range conns {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_ = conns[i].SetReadDeadline(time.Now().Add(siteSlowShortRead))
			n, err := conns[i].Read(make([]byte, 1))
			var netErr net.Error
			if n > 0 || err == nil || !errors.As(err, &netErr) || !netErr.Timeout() {
				t.Errorf("%s: %s connection %d closed or answered (n=%d, err=%v)", when, plans[i].name, i, n, err)
			}
		}(i)
	}
	wg.Wait()
}

// checkSlowSite signs in through the site, then reads the health route, a signed-in cash flow page and a
// login, each within siteSlowCheckWait while the held connections stay open.
func checkSlowSite(t *testing.T, site *rollbackProc) {
	t.Helper()
	timed := func(name string, fn func() int, want int) {
		start := time.Now()
		if got := fn(); got != want {
			t.Errorf("%s status = %d, want %d", name, got, want)
		}
		if elapsed := time.Since(start); elapsed > siteSlowCheckWait {
			t.Errorf("%s took %s, want at most %s", name, elapsed, siteSlowCheckWait)
		}
	}
	timed("health", func() int {
		resp, err := http.Get(site.base + "/health")
		if err != nil {
			t.Fatalf("health: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		return resp.StatusCode
	}, http.StatusOK)
	timed("cash flow page", func() int {
		req, err := http.NewRequest(http.MethodGet, siteRoot(site)+siteCashflowPage, nil)
		if err != nil {
			t.Fatalf("build page request: %v", err)
		}
		req.AddCookie(site.auth)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("page: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		return resp.StatusCode
	}, http.StatusOK)
	timed("login", func() int {
		status, _, _, _ := siteLoginPost(t, site, nil, fmt.Sprintf(`{"password":%q}`, rollbackPassword))
		return status
	}, http.StatusNoContent)
}

// slowSiteCase runs one case with its own backend and site: 200 slow connections are held open, the site
// still answers, and the connections are still open afterwards.
func slowSiteCase(t *testing.T, serverJS, key string, together bool) {
	t.Helper()
	backend := startSiteMCPBackend(t)
	site := startSite(t, serverJS, backend.base)
	site.login()
	host := siteHost(site)
	plans := slowPlans(host, key)
	conns := openSlow(t, host, plans, together)
	t.Cleanup(func() {
		for _, c := range conns {
			_ = c.Close()
		}
	})
	confirmSlowOpen(t, plans, conns, "after opening")
	checkSlowSite(t, site)
	confirmSlowOpen(t, plans, conns, "after the checks")
}

// TestSiteManySlowConnections holds 200 slow connections in front of the site and its backend. One case opens
// them gradually. The all-at-once case runs on Linux only, because macOS refuses most of them at once.
func TestSiteManySlowConnections(t *testing.T) {
	serverJS := os.Getenv(siteServerEnv)
	if serverJS == "" {
		t.Skipf("set %s to the built site's start file to run", siteServerEnv)
	}
	key, hash := limitMCPKey(t)
	t.Setenv(siteMCPKeyEnv, key)
	t.Setenv(siteMCPHashEnv, hash)
	t.Run("gradual", func(t *testing.T) { slowSiteCase(t, serverJS, key, false) })
	if runtime.GOOS != "linux" {
		t.Logf("the all-at-once case is not run on %s: it runs on Linux only", runtime.GOOS)
		return
	}
	t.Run("all_at_once", func(t *testing.T) { slowSiteCase(t, serverJS, key, true) })
}
