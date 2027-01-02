package services

import (
	"bytes"
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/logging"
)

// workerMarker is text the fake worker prints on stdout and stderr. No log line, job
// record or returned error may contain it.
const workerMarker = "marker-9c1e42"

type workerCase struct {
	name   string
	body   string
	cause  string
	exit   string
	detail string
}

// runWorkerCase runs one IBKR job against a fake worker whose script is body. It returns
// the log output, the job detail and the error the job returned.
func runWorkerCase(t *testing.T, body string) (logs, detail string, runErr error) {
	t.Helper()
	script := filepath.Join(t.TempDir(), "fake-python")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return runIBKRWithWorker(t, script)
}

func runIBKRWithWorker(t *testing.T, script string) (logs, detail string, runErr error) {
	t.Helper()
	svc := newTestServiceWithConfig(t, config.Config{
		WorkerPython:    script,
		WorkerModule:    "app.main",
		WorkerDir:       t.TempDir(),
		IBKRFlexToken:   "tok-123456789",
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
	runErr = svc.runIBKRJob(ctx, jobID)
	if err := svc.DB.QueryRowContext(ctx, `SELECT detail FROM import_jobs WHERE id=?`, jobID).Scan(&detail); err != nil {
		t.Fatal(err)
	}
	return buf.String(), detail, runErr
}

// A failed worker run is reported with a fixed message for its cause. The worker's own
// output and the token never reach the log, the job record or the error.
func TestIBKRWorkerFailureMessagesAreFixed(t *testing.T) {
	tests := []workerCase{
		{name: "timed out", body: "echo " + workerMarker + " >&2\nexit 4", cause: "timed out", exit: "4", detail: "IBKR import timed out"},
		{name: "broker refused", body: "echo '" + workerMarker + "' >&2\necho '<FlexStatementResponse>" + workerMarker + "</FlexStatementResponse>'\nexit 3", cause: "broker refused", exit: "3", detail: "IBKR refused the import; check the Flex token and query ID"},
		{name: "unreadable answer exit", body: "echo " + workerMarker + "\nexit 6", cause: "unreadable answer", exit: "6", detail: "IBKR returned an answer that could not be read"},
		{name: "unreachable", body: "echo " + workerMarker + " >&2\nexit 5", cause: "unreachable", exit: "5", detail: "IBKR could not be reached"},
		{name: "not configured", body: "echo " + workerMarker + " >&2\nexit 2", cause: "not configured", exit: "2", detail: "the IBKR worker is not configured"},
		{name: "generic failure", body: "echo 'ModuleNotFoundError " + workerMarker + "' >&2\nexit 1", cause: "worker failed", exit: "1", detail: "the IBKR worker failed"},
		{name: "signal", body: "kill -9 $$", cause: "stopped", exit: "-1", detail: "the IBKR worker was stopped"},
		{name: "output is not json", body: "echo 'not json " + workerMarker + "'\nexit 0", cause: "unreadable answer", exit: "0", detail: "IBKR returned an answer that could not be read"},
		{name: "truncated json", body: "echo '{\"holdings\": [{\"ticker\": \"" + workerMarker + "\"'\nexit 0", cause: "unreadable answer", exit: "0", detail: "IBKR returned an answer that could not be read"},
		{name: "empty output", body: "exit 0", cause: "unreadable answer", exit: "0", detail: "IBKR returned an answer that could not be read"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs, detail, runErr := runWorkerCase(t, tt.body)
			if runErr == nil {
				t.Fatal("expected an error")
			}
			if runErr.Error() != tt.detail {
				t.Errorf("error = %q, want %q", runErr, tt.detail)
			}
			if detail != tt.detail {
				t.Errorf("job detail = %q, want %q", detail, tt.detail)
			}
			want := "ibkr sync job 1 failed: cause=" + tt.cause + " exit=" + tt.exit
			if !strings.Contains(logs, want) {
				t.Errorf("log = %q, want a line containing %q", logs, want)
			}
			for where, text := range map[string]string{"log": logs, "detail": detail, "error": runErr.Error()} {
				if strings.Contains(text, workerMarker) || strings.Contains(text, "tok-123456789") || strings.Contains(text, "ModuleNotFound") || strings.Contains(text, "not json") {
					t.Errorf("%s carries worker output: %q", where, text)
				}
			}
		})
	}
}

// A worker that runs past the deadline is stopped and reported as timed out.
func TestIBKRWorkerDeadlineIsTimedOut(t *testing.T) {
	prev := workerTimeout
	workerTimeout = 200 * time.Millisecond
	t.Cleanup(func() { workerTimeout = prev })
	logs, detail, runErr := runWorkerCase(t, "exec sleep 30 # "+workerMarker)
	if runErr == nil || runErr.Error() != "IBKR import timed out" || detail != runErr.Error() {
		t.Fatalf("error = %v, detail = %q", runErr, detail)
	}
	if !strings.Contains(logs, "cause=timed out exit=-1") {
		t.Errorf("log = %q", logs)
	}
}

// A worker that cannot be started fails with a fixed message too.
func TestIBKRWorkerNotStartedIsFixed(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-python")
	logs, detail, runErr := runIBKRWithWorker(t, missing)
	if runErr == nil || runErr.Error() != "the IBKR worker could not be started" || detail != runErr.Error() {
		t.Fatalf("error = %v, detail = %q", runErr, detail)
	}
	if !strings.Contains(logs, "cause=not started exit=-1") {
		t.Errorf("log = %q", logs)
	}
}

// Stderr noise beside valid JSON on stdout must not break a successful import.
func TestIBKRWorkerStderrNoiseStillImports(t *testing.T) {
	script := filepath.Join(t.TempDir(), "fake-python")
	body := "#!/bin/sh\n" +
		"echo 'warning " + workerMarker + "' >&2\n" +
		"echo '{\"holdings\": [{\"ticker\": \"abcd3\", \"quantity\": 2, \"average_price\": 10, \"asset_type\": \"international_stock\", \"currency\": \"USD\"}]}'\n" +
		"echo 'late " + workerMarker + "' >&2\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	logs, detail, runErr := runIBKRWithWorker(t, script)
	if runErr != nil {
		t.Fatalf("import failed: %v", runErr)
	}
	if detail != "Imported 1 positions from IBKR" {
		t.Errorf("job detail = %q", detail)
	}
	if strings.Contains(logs, workerMarker) || strings.Contains(detail, workerMarker) {
		t.Errorf("stderr reached the log or the job: %q", logs)
	}
}
