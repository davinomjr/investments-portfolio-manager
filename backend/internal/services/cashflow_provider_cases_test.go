package services

import (
	"context"
	"net/http"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
)

// Fake data only. Turning the feature on or off goes through the same activation sync the service runs at startup.

// switchSetTurn writes or deletes the activation row and sets the provider variables, as a start with the feature
// on or off does.
func switchSetTurn(t *testing.T, env *accountsJobEnv, on bool) {
	t.Helper()
	now := env.clock.UTC().Format(time.RFC3339)
	if on {
		env.svc.Config.Cashflow = switchProviderCfg()
		if _, err := db.SyncProviderActivation(env.svc.DB, readyJobProvider, true, now); err != nil {
			t.Fatalf("turn on: %v", err)
		}
		return
	}
	env.svc.Config.Cashflow = config.CashflowConfig{}
	if _, err := db.SyncProviderActivation(env.svc.DB, readyJobProvider, false, now); err != nil {
		t.Fatalf("turn off: %v", err)
	}
}

// switchRSUTotal is the RSU income over every month of the summary, in centavos.
func switchRSUTotal(t *testing.T, env *accountsJobEnv) int64 {
	t.Helper()
	sum, err := env.svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	var total int64
	for _, m := range sum.Months {
		total += m.RSUCents
	}
	return total
}

// switchPutDollarRows serves the dollar account's page: the broker debit and one RSU credit per id, in the order given.
func switchPutDollarRows(env *accountsJobEnv, rsuIDs []string, rsuDates []string) {
	raws := []string{readyJobDollarTx("tx-ready-broker-1", "2026-12-06T15:00:00.000Z", "Broker Transfer Fake", "DEBIT", -40)}
	for i, id := range rsuIDs {
		raws = append(raws, readyJobDollarTx(id, rsuDates[i], "Rsu Vesting Fake", "CREDIT", 10))
	}
	env.fake.configure(func(f *accountsJobFake) {
		f.txPages[readyJobDollarAcc] = map[string]string{"": accountsJobTxPage("", raws...)}
	})
}

// A new RSU arrives while the feature is off for 90 days. Turning it on shows the baseline until the sync fetches
// the history again; that fetch then includes every RSU row.
func TestSwitchOffNinetyDaysThenOnIncludesEveryRSU(t *testing.T) {
	cbDown := false
	env := readyJobEnv(t, true, &cbDown)
	switchSetTurn(t, env, false)
	env.runJob()

	env.clock = env.clock.Add(90 * 24 * time.Hour)
	switchPutDollarRows(env, []string{"tx-ready-rsu-1", "tx-ready-rsu-2"}, []string{"2026-12-05T15:00:00.000Z", "2027-03-10T15:00:00.000Z"})
	env.runJob()

	switchSetTurn(t, env, true)
	if got, want := switchSummary(t, env), switchBaseline(t, env); got != want {
		t.Fatalf("summary after turning on, before the sync, differs from the baseline")
	}
	if switchReadyStamp(t, env) != "" {
		t.Fatalf("gate open before any sync after turning on")
	}

	if out := env.runJob(); out.status != "completed" {
		t.Fatalf("sync after turning on: status %q detail %q", out.status, out.detail)
	}
	if switchReadyStamp(t, env) == "" {
		t.Fatalf("gate not open after the full fetch")
	}
	const rsuEachCents = 5100 // 10 dollars at the fake rate 5.10
	if got, want := switchRSUTotal(t, env), int64(2*rsuEachCents); got != want {
		t.Errorf("RSU income after the full fetch = %d centavos, want %d (every RSU row)", got, want)
	}
}

// Ninety days of provider outage while the feature is on lose no RSU row: the stored figures hold through the failed
// runs, and the first run after the outage brings in the arrival that came during it.
func TestSwitchOnNinetyDayOutageLosesNoRSU(t *testing.T) {
	cbDown := false
	env := readyJobEnv(t, true, &cbDown)
	env.runJob()
	if switchReadyStamp(t, env) == "" {
		t.Fatalf("gate not open before the outage")
	}
	const rsuEachCents = 5100 // 10 dollars at the fake rate 5.10
	before := switchRSUTotal(t, env)

	outage := func() {
		env.fake.configure(func(f *accountsJobFake) {
			f.txStatus[readyJobDollarAcc] = map[string]int{"": http.StatusInternalServerError}
		})
	}
	outage()
	for _, days := range []int{30, 90} {
		env.clock = accJobClockStart.Add(time.Duration(days) * 24 * time.Hour)
		if out := env.runJob(); out.status != "failed" {
			t.Fatalf("run %d days into the outage: status %q, want failed", days, out.status)
		}
		if got := switchRSUTotal(t, env); got != before {
			t.Fatalf("RSU income %d days into the outage = %d centavos, want %d", days, got, before)
		}
	}
	stamp := switchReadyStamp(t, env)

	env.fake.configure(func(f *accountsJobFake) { delete(f.txStatus, readyJobDollarAcc) })
	switchPutDollarRows(env, []string{"tx-ready-rsu-1", "tx-ready-rsu-2"}, []string{"2026-12-05T15:00:00.000Z", "2027-03-10T15:00:00.000Z"})
	if out := env.runJob(); out.status != "completed" {
		t.Fatalf("first run after the outage: status %q detail %q", out.status, out.detail)
	}
	if got := switchReadyStamp(t, env); got != stamp {
		t.Errorf("ready_at changed across the outage: %q → %q", stamp, got)
	}
	if got, want := switchRSUTotal(t, env), int64(2*rsuEachCents); got != want {
		t.Errorf("RSU income after the outage = %d centavos, want %d (no row lost, the new arrival included)", got, want)
	}
}

// The same RSU arrivals, one per month across three months, in two orders on the provider page give the same
// summary, and the RSU income equals the arrivals.
func TestSwitchGeneratedArrivalsOrderIndependent(t *testing.T) {
	ids := []string{"tx-ready-rsu-a", "tx-ready-rsu-b", "tx-ready-rsu-c", "tx-ready-rsu-d"}
	dates := []string{"2026-10-05T15:00:00.000Z", "2026-11-08T15:00:00.000Z", "2026-11-20T15:00:00.000Z", "2026-12-05T15:00:00.000Z"}
	reverse := func(s []string) []string {
		out := make([]string, len(s))
		for i := range s {
			out[len(s)-1-i] = s[i]
		}
		return out
	}
	run := func(ids, dates []string) (string, int64) {
		cbDown := false
		env := readyJobEnv(t, false, &cbDown)
		switchSetTurn(t, env, true)
		switchPutDollarRows(env, ids, dates)
		if out := env.runJob(); out.status != "completed" {
			t.Fatalf("sync: status %q detail %q", out.status, out.detail)
		}
		if switchReadyStamp(t, env) == "" {
			t.Fatalf("gate not open with the RSU arrivals")
		}
		return switchSummary(t, env), switchRSUTotal(t, env)
	}
	gotA, rsuA := run(ids, dates)
	gotB, rsuB := run(reverse(ids), reverse(dates))
	const rsuEachCents = 5100 // 10 dollars at the fake rate 5.10
	if want := int64(len(ids) * rsuEachCents); rsuA != want || rsuB != want {
		t.Errorf("RSU income = %d and %d centavos, want %d for both orders", rsuA, rsuB, want)
	}
	if gotA != gotB {
		t.Errorf("summary differs between the two orders of the same arrivals")
	}
}

// One provider account whose history does not complete keeps the gate closed, and the summary stays baseline.
func TestSwitchOneProviderAccountIncompleteStaysBaseline(t *testing.T) {
	cbDown := false
	env := readyJobEnv(t, true, &cbDown)
	env.fake.configure(func(f *accountsJobFake) {
		f.accountsBody[readyJobProvider] = accountsJobPage(readyJobDollarJSON(),
			`{"id":"fake-acc-dollar-2","type":"BANK","subtype":"CHECKING_ACCOUNT","name":"Conta Fake 2","currencyCode":"USD","balance":0}`)
		f.txPages["fake-acc-dollar-2"] = map[string]string{"": accountsJobTxPage("")}
		f.txStatus["fake-acc-dollar-2"] = map[string]int{"": http.StatusInternalServerError}
	})
	env.runJob()
	if switchReadyStamp(t, env) != "" {
		t.Fatalf("gate opened while one provider account's history is incomplete")
	}
	if got, want := switchSummary(t, env), switchBaseline(t, env); got != want {
		t.Errorf("summary with one provider account incomplete differs from the baseline")
	}
}

// A full fetch of the provider account that returns no rows completes, opens nothing and leaves the baseline.
func TestSwitchFullFetchWithNoRowsStaysBaseline(t *testing.T) {
	cbDown := false
	env := readyJobEnv(t, false, &cbDown)
	env.fake.configure(func(f *accountsJobFake) {
		f.txPages[readyJobDollarAcc] = map[string]string{"": accountsJobTxPage("")}
	})
	if out := env.runJob(); out.status != "completed" {
		t.Fatalf("sync with no provider rows: status %q detail %q", out.status, out.detail)
	}
	if switchReadyStamp(t, env) != "" {
		t.Fatalf("gate opened with no RSU row")
	}
	if got, want := switchSummary(t, env), switchBaseline(t, env); got != want {
		t.Errorf("summary after a full fetch with no rows differs from the baseline")
	}
}
