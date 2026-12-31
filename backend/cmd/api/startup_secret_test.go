package main

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Made-up secrets only. The recorded values were made with the auth code of an earlier commit, using
// recordedSecret, which starts and ends with a space: the binary must receive it unchanged.
const (
	startupSecret        = "fake-startup-session-secret-0123456789abcdef"
	exact32Secret        = "fake-startup-secret-0123456789ab"
	shortStartupSecret   = "fake-startup-secret-0123456789a"
	startupWait          = 90 * time.Second
	recordedSecret       = " fake-recorded-session-secret-0123456789 "
	recordedPassword     = "fake-recorded-password"
	recordedPasswordHash = "$2a$12$LKX73Mf8yA/p1AaKTyWuyua.8CjVbPvK4xa5zD8uDdiSH.ciAO5p6"
	recordedSession      = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJ1c2VyX2lkIjoxLCJleHAiOjQ5NTIzNDY4MDUsImlhdCI6MTc5ODc0NjgwNX0.TqsR5pKg6HCMBr2EXCn8MsGvh73XZVovL1Pprp_NFTE"
	recordedDevice       = "v1.zmsZppOY0kqBLSDoteVBbQ.4906915200.Lq9PypmqNHpEu7CgzUCMJe0gW0k-AD1zgpw39kBQjrA"
	knownLoginLog        = "login succeeded: counter=known"
)

// refusedSecrets are the session secrets the binary must refuse at startup.
var refusedSecrets = []struct {
	name  string
	extra []string
	value string
}{
	{name: "missing"},
	{name: "empty", extra: []string{"AUTH_JWT_SECRET="}},
	{name: "31 bytes", extra: []string{"AUTH_JWT_SECRET=" + shortStartupSecret}, value: shortStartupSecret},
}

// startupEnv is the whole environment of a startup test, so no variable is inherited from the test process.
func startupEnv(dir, addr string, extra ...string) []string {
	return append([]string{
		"DATABASE_URL=" + filepath.Join(dir, "portfolio.db"),
		"DATA_CACHE_DIR=" + filepath.Join(dir, "cache"),
		"ADDR=" + addr,
		"HOME=" + dir,
	}, extra...)
}

// runStartupToExit runs the binary and fails the test unless it exits by itself within startupWait.
func runStartupToExit(t *testing.T, bin string, env []string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	cmd := exec.Command(bin)
	cmd.Env = env
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatalf("start api: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return out.String(), err
	case <-time.After(startupWait):
		_ = cmd.Process.Kill()
		<-done
		t.Fatalf("api kept running after %s\n%s", startupWait, out.String())
		return "", nil
	}
}

// startupRun is a binary that is serving. stop sends SIGTERM and returns its output.
type startupRun struct {
	base string
	cmd  *exec.Cmd
	out  *bytes.Buffer
	done chan error
}

func startStartupRun(t *testing.T, bin, dir string, extra ...string) *startupRun {
	t.Helper()
	addr := freeAddr(t)
	r := &startupRun{base: "http://" + addr, cmd: exec.Command(bin), out: &bytes.Buffer{}, done: make(chan error, 1)}
	r.cmd.Env = startupEnv(dir, addr, extra...)
	r.cmd.Stdout, r.cmd.Stderr = r.out, r.out
	if err := r.cmd.Start(); err != nil {
		t.Fatalf("start api: %v", err)
	}
	go func() { r.done <- r.cmd.Wait() }()
	t.Cleanup(func() { _ = r.cmd.Process.Kill() })
	deadline := time.Now().Add(startupWait)
	for !healthy(addr) {
		select {
		case err := <-r.done:
			t.Fatalf("api exited before serving: %v\n%s", err, r.out.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("api did not serve within %s\n%s", startupWait, r.out.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	return r
}

func (r *startupRun) stop(t *testing.T) string {
	t.Helper()
	if err := r.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("signal api: %v", err)
	}
	select {
	case err := <-r.done:
		if err != nil {
			t.Fatalf("api did not exit cleanly after SIGTERM: %v\n%s", err, r.out.String())
		}
	case <-time.After(startupWait):
		_ = r.cmd.Process.Kill()
		<-r.done
		t.Fatalf("api did not stop within %s\n%s", startupWait, r.out.String())
	}
	return r.out.String()
}

func startupRequest(t *testing.T, method, url, body string, cookies ...*http.Cookie) int {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func TestStartupRefusesSessionSecret(t *testing.T) {
	bin := buildAPI(t)
	for _, tt := range refusedSecrets {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			out, err := runStartupToExit(t, bin, startupEnv(dir, freeAddr(t), tt.extra...))
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() == 0 {
				t.Fatalf("exit = %v, want non-zero\n%s", err, out)
			}
			if !strings.Contains(out, "AUTH_JWT_SECRET") {
				t.Fatalf("output does not name AUTH_JWT_SECRET\n%s", out)
			}
			if tt.value != "" && strings.Contains(out, tt.value) {
				t.Fatalf("output holds the secret\n%s", out)
			}
			if _, err := os.Stat(filepath.Join(dir, "cache")); !os.IsNotExist(err) {
				t.Fatalf("cache folder exists or cannot be checked: %v", err)
			}
			if _, err := os.Stat(filepath.Join(dir, "portfolio.db")); !os.IsNotExist(err) {
				t.Fatalf("database file exists or cannot be checked: %v", err)
			}
		})
	}
}

func TestStartupLeavesDatabaseWhenSessionSecretRefused(t *testing.T) {
	bin := buildAPI(t)
	dir := t.TempDir()
	// The migration adds this column back, so a start that reaches the database changes the file.
	execSQL(t, dir, "ALTER TABLE pluggy_items DROP COLUMN transactions_updated;")
	dbPath := filepath.Join(dir, "portfolio.db")
	before, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read database: %v", err)
	}

	control := t.TempDir()
	if err := os.WriteFile(filepath.Join(control, "portfolio.db"), before, 0o600); err != nil {
		t.Fatalf("copy database: %v", err)
	}
	startStartupRun(t, bin, control, "AUTH_JWT_SECRET="+startupSecret).stop(t)
	migrated, err := os.ReadFile(filepath.Join(control, "portfolio.db"))
	if err != nil {
		t.Fatalf("read control database: %v", err)
	}
	if bytes.Equal(migrated, before) {
		t.Fatalf("a start with a valid secret did not change the database, so the file check proves nothing")
	}

	for _, tt := range refusedSecrets {
		t.Run(tt.name, func(t *testing.T) {
			out, err := runStartupToExit(t, bin, startupEnv(dir, freeAddr(t), tt.extra...))
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() == 0 {
				t.Fatalf("exit = %v, want non-zero\n%s", err, out)
			}
			after, err := os.ReadFile(dbPath)
			if err != nil {
				t.Fatalf("read database: %v", err)
			}
			if !bytes.Equal(after, before) {
				t.Fatalf("database bytes changed by a refused start")
			}
			for _, suffix := range []string{"-wal", "-shm"} {
				if _, err := os.Stat(dbPath + suffix); err == nil {
					t.Fatalf("%s appeared after a refused start", suffix)
				}
			}
		})
	}
}

func TestStartupAcceptsSessionSecretAt32Bytes(t *testing.T) {
	bin := buildAPI(t)
	tests := []struct {
		name   string
		secret string
	}{
		{name: "32 ASCII bytes", secret: exact32Secret},
		{name: "16 two-byte characters", secret: strings.Repeat("é", 16)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			run := startStartupRun(t, bin, t.TempDir(), "AUTH_JWT_SECRET="+tt.secret)
			if status := startupRequest(t, http.MethodGet, run.base+"/health", ""); status != http.StatusOK {
				t.Fatalf("GET /health = %d, want 200", status)
			}
			if out := run.stop(t); strings.Contains(out, tt.secret) {
				t.Fatalf("log holds the secret\n%s", out)
			}
		})
	}
}

func TestStartupKeepsRecordedCookies(t *testing.T) {
	bin := buildAPI(t)
	run := startStartupRun(t, bin, t.TempDir(),
		"AUTH_JWT_SECRET="+recordedSecret,
		"AUTH_PASSWORD="+recordedPasswordHash,
	)
	session := &http.Cookie{Name: "auth_token", Value: recordedSession}
	device := &http.Cookie{Name: "device_token", Value: recordedDevice}
	if status := startupRequest(t, http.MethodGet, run.base+"/portfolio", "", session); status != http.StatusOK {
		t.Fatalf("GET /portfolio with the recorded session = %d, want 200", status)
	}
	body := `{"password":"` + recordedPassword + `"}`
	if status := startupRequest(t, http.MethodPost, run.base+"/auth/login", body, device); status != http.StatusNoContent {
		t.Fatalf("login with the recorded device = %d, want 204", status)
	}
	if out := run.stop(t); !strings.Contains(out, knownLoginLog) {
		t.Fatalf("output does not contain %q\n%s", knownLoginLog, out)
	}
}
