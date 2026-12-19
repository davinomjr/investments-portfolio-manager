package httpapi

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/services"
)

// Pluggy accounts trigger tests (PR 14), POST /portfolio/import-pluggy-accounts.
// Fake data only. PluggyBaseURL is a local server that holds every call until
// the test releases it, so a started job stays "running" until then, and no
// test reaches the real Pluggy API. The handler uses the real clock here
// (the injectable clock is unexported in package services); the
// running/stale rule under an injected clock is tested in services.

const accTriggerRoute = "/portfolio/import-pluggy-accounts"

type accountsTrigger struct {
	t       *testing.T
	handler http.Handler
	db      *sql.DB
	gate    chan struct{}
	once    sync.Once
}

func newAccountsTrigger(t *testing.T, configured bool) *accountsTrigger {
	t.Helper()
	a := &accountsTrigger{t: t, gate: make(chan struct{}), db: newTestDB(t)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-a.gate
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	// Registered after srv.Close, so it runs first: held calls end before the
	// server closes.
	t.Cleanup(a.release)

	cfg := config.Config{
		DefaultUserID: 1,
		AuthJWTSecret: testJWTSecret,
		AuthJWTExpiry: time.Hour,
		CORSOrigins:   []string{"http://localhost:3000"},
		PluggyBaseURL: srv.URL,
	}
	if configured {
		cfg.PluggyClientID = "id"
		cfg.PluggyClientSecret = "secret"
		cfg.PluggyItemIDs = []string{"item-aaaa-ab12"}
	}
	a.handler = New(services.New(a.db, cfg), cfg)
	return a
}

func (a *accountsTrigger) release() {
	a.once.Do(func() { close(a.gate) })
}

// request builds an authenticated POST. It must run on the test goroutine
// (addAuthCookie calls t.Fatalf).
func (a *accountsTrigger) request() *http.Request {
	req := httptest.NewRequest(http.MethodPost, accTriggerRoute, nil)
	addAuthCookie(a.t, req)
	return req
}

func (a *accountsTrigger) do(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	a.handler.ServeHTTP(rec, req)
	return rec
}

func (a *accountsTrigger) jobRows() int {
	a.t.Helper()
	var n int
	if err := a.db.QueryRow(`SELECT COUNT(*) FROM import_jobs WHERE source='pluggy_accounts'`).Scan(&n); err != nil {
		a.t.Fatalf("count job rows: %v", err)
	}
	return n
}

func (a *accountsTrigger) seed(status string, updatedAt time.Time) {
	a.t.Helper()
	stamp := updatedAt.UTC().Format(time.RFC3339)
	if _, err := a.db.Exec(`INSERT INTO import_jobs(source,status,detail,created_at,updated_at) VALUES('pluggy_accounts',?,'seeded',?,?)`, status, stamp, stamp); err != nil {
		a.t.Fatalf("seed job: %v", err)
	}
}

// finish releases the fake and waits, bounded, until job id leaves "running".
// It returns the final status.
func (a *accountsTrigger) finish(id int64) string {
	a.t.Helper()
	a.release()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var status string
		if err := a.db.QueryRow(`SELECT status FROM import_jobs WHERE id=?`, id).Scan(&status); err != nil {
			a.t.Fatalf("load job %d: %v", id, err)
		}
		if status != "running" {
			return status
		}
		if time.Now().After(deadline) {
			a.t.Fatalf("job %d still running after 10s", id)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestImportPluggyAccountsStartsJob202(t *testing.T) {
	a := newAccountsTrigger(t, true)
	rec := a.do(a.request())
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202: %s", rec.Code, rec.Body.String())
	}
	job := mustDecodeJSON[models.ImportJobResponse](t, rec.Body)
	if job.ID == 0 || job.Source != "pluggy_accounts" || job.Status != "running" {
		t.Fatalf("job = %+v, want a running pluggy_accounts job", job)
	}
	if got := a.finish(job.ID); got != "completed" && got != "failed" {
		t.Fatalf("final status = %q, want completed or failed", got)
	}
}

func TestImportPluggyAccountsNotConfigured400(t *testing.T) {
	a := newAccountsTrigger(t, false)
	rec := a.do(a.request())
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if n := a.jobRows(); n != 0 {
		t.Fatalf("job rows = %d, want 0", n)
	}
}

func TestImportPluggyAccountsRunningJob409(t *testing.T) {
	a := newAccountsTrigger(t, true)
	a.seed("running", time.Now())
	rec := a.do(a.request())
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	if n := a.jobRows(); n != 1 {
		t.Fatalf("job rows = %d, want only the seeded one", n)
	}
}

func TestImportPluggyAccountsStaleRunningJob202(t *testing.T) {
	a := newAccountsTrigger(t, true)
	a.seed("running", time.Now().Add(-10*time.Minute))
	rec := a.do(a.request())
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202: %s", rec.Code, rec.Body.String())
	}
	job := mustDecodeJSON[models.ImportJobResponse](t, rec.Body)
	if n := a.jobRows(); n != 2 {
		t.Fatalf("job rows = %d, want 2", n)
	}
	a.finish(job.ID)
}

func TestImportPluggyAccountsFinishedJobStartsNew(t *testing.T) {
	for _, status := range []string{"completed", "failed"} {
		t.Run(status, func(t *testing.T) {
			a := newAccountsTrigger(t, true)
			a.seed(status, time.Now())
			rec := a.do(a.request())
			if rec.Code != http.StatusAccepted {
				t.Fatalf("status = %d, want 202: %s", rec.Code, rec.Body.String())
			}
			job := mustDecodeJSON[models.ImportJobResponse](t, rec.Body)
			if n := a.jobRows(); n != 2 {
				t.Fatalf("job rows = %d, want 2", n)
			}
			a.finish(job.ID)
		})
	}
}

func TestImportPluggyAccountsRequiresAuth401(t *testing.T) {
	a := newAccountsTrigger(t, true)
	req := httptest.NewRequest(http.MethodPost, accTriggerRoute, nil)
	rec := a.do(req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
	}
	if n := a.jobRows(); n != 0 {
		t.Fatalf("job rows = %d, want 0", n)
	}
}

// Two triggers released at the same moment: exactly one starts a job (202)
// and the other sees it running (409). Repeated on fresh state so the race
// window is exercised many times.
func TestImportPluggyAccountsConcurrentTriggersOnlyOneJob(t *testing.T) {
	const rounds = 25
	for round := 0; round < rounds; round++ {
		a := newAccountsTrigger(t, true)
		reqs := []*http.Request{a.request(), a.request()}
		recs := []*httptest.ResponseRecorder{httptest.NewRecorder(), httptest.NewRecorder()}
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := range reqs {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-start
				a.handler.ServeHTTP(recs[i], reqs[i])
			}(i)
		}
		close(start)
		wg.Wait()

		accepted, conflicts := 0, 0
		var acceptedJob models.ImportJobResponse
		for _, rec := range recs {
			switch rec.Code {
			case http.StatusAccepted:
				accepted++
				acceptedJob = mustDecodeJSON[models.ImportJobResponse](t, rec.Body)
			case http.StatusConflict:
				conflicts++
			default:
				t.Fatalf("round %d: status = %d: %s", round, rec.Code, rec.Body.String())
			}
		}
		if accepted != 1 || conflicts != 1 {
			t.Fatalf("round %d: accepted=%d conflicts=%d, want 1 and 1", round, accepted, conflicts)
		}
		if n := a.jobRows(); n != 1 {
			t.Fatalf("round %d: job rows = %d, want 1", round, n)
		}
		a.finish(acceptedJob.ID)
	}
}
