package services

import (
	"bytes"
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/logging"
)

func TestRedactIBKRSecrets(t *testing.T) {
	cases := []struct {
		name, token, in, want string
	}{
		{"empty token leaves message alone", "", "boom 123", "boom 123"},
		{"no occurrence", "secret", "boom", "boom"},
		{"single occurrence", "secret", "bad token secret here", "bad token <redacted> here"},
		{"several occurrences", "secret", "secret and secret", "<redacted> and <redacted>"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &Service{Config: config.Config{IBKRFlexToken: tc.token}}
			if got := svc.redactIBKRSecrets(tc.in); got != tc.want {
				t.Errorf("got %q want %q", got, tc.want)
			}
		})
	}
}

// A failing worker must be logged at error level and the token must not
// reach the log, the job record or the returned error.
func TestRunIBKRJobFailureIsLoggedAndRedacted(t *testing.T) {
	const token = "tok-123456789"
	script := filepath.Join(t.TempDir(), "fake-python")
	body := "#!/bin/sh\necho 'executable file not found, token " + token + "'\nexit 1\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	svc := newTestServiceWithConfig(t, config.Config{
		WorkerPython:    script,
		WorkerModule:    "app.main",
		WorkerDir:       t.TempDir(),
		IBKRFlexToken:   token,
		IBKRFlexQueryID: "42",
	})

	var buf bytes.Buffer
	prev := log.Writer()
	log.SetFlags(0)
	log.SetOutput(logging.NewWriter(&buf))
	t.Cleanup(func() { log.SetOutput(prev) })

	ctx := context.Background()
	jobID, _, err := svc.createJob(ctx, "ibkr", "running", "IBKR import started")
	if err != nil {
		t.Fatal(err)
	}
	runErr := svc.runIBKRJob(ctx, jobID)
	if runErr == nil {
		t.Fatal("expected an error from the failing worker")
	}

	out := buf.String()
	if !strings.Contains(out, `"level":"error"`) || !strings.Contains(out, "ibkr sync job") {
		t.Errorf("expected an error-level ibkr line, got %q", out)
	}
	if strings.Contains(out, token) || strings.Contains(runErr.Error(), token) {
		t.Errorf("token leaked: log=%q err=%q", out, runErr)
	}

	var detail string
	if err := svc.DB.QueryRowContext(ctx, `SELECT detail FROM import_jobs WHERE id=?`, jobID).Scan(&detail); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(detail, token) || detail != "the IBKR worker failed" {
		t.Errorf("job detail = %q, want the fixed message without the token", detail)
	}
}
