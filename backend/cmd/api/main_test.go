package main

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The binary is run with an explicit environment and a temp working directory. Both cases fail before
// the listener starts; the timeout catches a regression where startup would serve instead of exiting.
const startupTimeout = 90 * time.Second

const startupNeedle = "needlezq"

func buildAPI(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "api")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return bin
}

func runAPI(t *testing.T, bin, rules string) (string, int) {
	t.Helper()
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), startupTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin)
	cmd.Dir = dir
	cmd.Env = []string{
		"CASHFLOW_RULES=" + rules,
		"DATABASE_URL=" + filepath.Join(dir, "portfolio.db"),
		"DATA_CACHE_DIR=" + filepath.Join(dir, "cache"),
		"ADDR=127.0.0.1:0",
		"HOME=" + dir,
	}
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("api did not exit within %s; it may have started serving\n%s", startupTimeout, out)
	}
	if err == nil {
		return string(out), 0
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("run api: %v", err)
	}
	return string(out), exitErr.ExitCode()
}

func TestStartupRejectsBadCashflowRules(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the binary")
	}
	bin := buildAPI(t)
	valid := `{"id":"a_1","match":"fake tx","account_type":"BANK","class":"card_payment"}`
	tests := []struct {
		name    string
		rules   string
		message string
	}{
		{
			name:    "parse failure",
			rules:   `[` + valid + `,{"id":"needle_id","match":"needlezq text","account_type":"BANK","directon":"debit","class":"card_payment"}]`,
			message: "startup failed: CASHFLOW_RULES rule 2: unknown key",
		},
		{
			name:    "seed failure",
			rules:   `[` + valid + `,{"id":"needle_id","match":"needlezq text","account_type":"BANK","category":"No Such Category needlezq"}]`,
			message: "startup failed: CASHFLOW_RULES rule 2: unknown category",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, code := runAPI(t, bin, tt.rules)
			if code == 0 {
				t.Fatalf("exit code 0, want non-zero\n%s", out)
			}
			if !strings.Contains(out, tt.message) {
				t.Fatalf("output does not contain %q\n%s", tt.message, out)
			}
			for _, banned := range []string{startupNeedle, "needle_id", "fake tx"} {
				if strings.Contains(out, banned) {
					t.Fatalf("output contains %q\n%s", banned, out)
				}
			}
		})
	}
}
