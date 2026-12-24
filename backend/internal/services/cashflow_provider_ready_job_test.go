package services

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
)

// Fake data only. The provider account is a dollar account; its rows carry dollar amounts and fake markers.
const (
	readyJobProvider    = "fake-item-provider"
	readyJobBankItem    = accJobItemA
	readyJobBankAccount = accJobBankA
	readyJobDollarAcc   = "fake-acc-dollar"
	readyJobRSUMarker   = "rsu vesting"
	readyJobBrokerMark  = "broker transfer"
)

// readyJobCentralBank answers the rate query with one rate per day, 5.10, so the job's rate fetch fills every day.
// While down is set it answers 500, so no rate is stored.
func readyJobCentralBank(t *testing.T, down *bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if *down {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		from, err := time.Parse(ptaxDateLayout, strings.Trim(r.URL.Query().Get("@dataInicial"), "'"))
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		to, err := time.Parse(ptaxDateLayout, strings.Trim(r.URL.Query().Get("@dataFinalCotacao"), "'"))
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var values []string
		for day := from; !day.After(to); day = day.AddDate(0, 0, 1) {
			values = append(values, fmt.Sprintf(`{"cotacaoCompra":5.1,"dataHoraCotacao":"%s 13:00:00"}`, day.Format(fxDayLayout)))
		}
		_, _ = fmt.Fprintf(w, `{"value":[%s]}`, strings.Join(values, ","))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func readyJobDollarJSON() string {
	return fmt.Sprintf(`{"id":%q,"type":"BANK","subtype":"CHECKING_ACCOUNT","name":"Conta Dolar Fake","marketingName":"Dolar Fake","currencyCode":"USD","balance":10}`, readyJobDollarAcc)
}

func readyJobDollarTx(id, date, description, txType string, amount float64) string {
	return fmt.Sprintf(`{"id":%q,"date":%q,"description":%q,"descriptionRaw":%q,"amount":%v,"currencyCode":"USD","type":%q,"status":"POSTED"}`,
		id, date, description, description, amount, txType)
}

// readyJobEnv is the accounts job over a provider item (one dollar account) and a bank item. The provider item
// is configured and listed, and its activation is stored before the first run.
func readyJobEnv(t *testing.T, withRSU bool, cbDown *bool) *accountsJobEnv {
	t.Helper()
	env := newAccountsJobEnv(t, readyJobProvider, readyJobBankItem)
	env.svc.fxBaseURL = readyJobCentralBank(t, cbDown).URL
	env.svc.Config.Cashflow = config.CashflowConfig{
		ProviderItemID:        readyJobProvider,
		ProviderRSUMarkers:    []string{readyJobRSUMarker},
		ProviderBrokerMarkers: []string{readyJobBrokerMark},
	}
	if _, err := env.svc.DB.Exec(`INSERT INTO cashflow_provider_activation(id, item_id, activated_at) VALUES(1, ?, '2026-12-01T00:00:00Z')`, readyJobProvider); err != nil {
		t.Fatalf("seed activation: %v", err)
	}
	env.fake.configure(func(f *accountsJobFake) {
		f.itemBody[readyJobProvider] = accountsJobItemJSON(readyJobProvider, "UPDATED")
		f.itemBody[readyJobBankItem] = accountsJobItemJSON(readyJobBankItem, "UPDATED")
		f.accountsBody[readyJobProvider] = accountsJobPage(readyJobDollarJSON())
		f.accountsBody[readyJobBankItem] = accountsJobPage(accountsJobBankJSON(readyJobBankAccount, accJobCPF))
		f.txPages[readyJobBankAccount] = map[string]string{"": accountsJobTxPage("", accountsJobTx("tx-ready-bank-1", "2026-12-02T15:00:00.000Z", "POSTED"))}
	})
	env.setDollarTransactions(withRSU)
	return env
}

// setDollarTransactions serves the dollar account's page; the RSU credit is present only when withRSU is set.
func (e *accountsJobEnv) setDollarTransactions(withRSU bool) {
	raws := []string{readyJobDollarTx("tx-ready-broker-1", "2026-12-06T15:00:00.000Z", "Broker Transfer Fake", "DEBIT", -40)}
	if withRSU {
		raws = append(raws, readyJobDollarTx("tx-ready-rsu-1", "2026-12-05T15:00:00.000Z", "Rsu Vesting Fake", "CREDIT", 10))
	}
	e.fake.configure(func(f *accountsJobFake) {
		f.txPages[readyJobDollarAcc] = map[string]string{"": accountsJobTxPage("", raws...)}
	})
}

func readyJobGateStamp(t *testing.T, env *accountsJobEnv) string {
	t.Helper()
	var ready string
	if err := env.svc.DB.QueryRow(`SELECT COALESCE(ready_at, '') FROM cashflow_provider_activation WHERE id = 1`).Scan(&ready); err != nil {
		t.Fatalf("read ready_at: %v", err)
	}
	return ready
}

// The accounts job opens the gate in one run: the rates it fetches in the same run are read by the gate.
func TestAccountsJobOpensProviderGateAfterRateFetch(t *testing.T) {
	env := readyJobEnv(t, true, new(bool))
	if n := env.count(`SELECT COUNT(*) FROM fx_rates`); n != 0 {
		t.Fatalf("rates before the run = %d, want none", n)
	}
	out := env.runJob()
	if out.err != nil {
		t.Fatalf("job: %v", out.err)
	}
	if env.count(`SELECT COUNT(*) FROM fx_rates WHERE currency = 'USD'`) == 0 {
		t.Fatalf("the run fetched no dollar rates")
	}
	if readyJobGateStamp(t, env) == "" {
		t.Fatalf("gate not written by the run; job status %q detail %q", out.status, out.detail)
	}
}

// A run in which the provider's transactions fail leaves the gate closed, even though every other condition holds
// and the account completed a full history on an earlier run. The first run stays closed because its rate fetch
// failed, so only the stamp of the last complete fetch can keep the second run closed.
func TestAccountsJobProviderTransactionsFailureKeepsGateClosed(t *testing.T) {
	cbDown := true
	env := readyJobEnv(t, true, &cbDown)
	env.runJob()
	if readyJobGateStamp(t, env) != "" {
		t.Fatalf("gate opened while the rate fetch failed")
	}
	cbDown = false
	env.clock = env.clock.Add(24 * time.Hour)
	env.fake.configure(func(f *accountsJobFake) {
		f.txStatus[readyJobDollarAcc] = map[string]int{"": http.StatusInternalServerError}
	})
	out := env.runJob()
	if out.status != "failed" {
		t.Fatalf("job status %q, want failed: the transactions request was served a 500", out.status)
	}
	if got := readyJobGateStamp(t, env); got != "" {
		t.Fatalf("gate opened in a run where the provider transactions failed: ready_at %q", got)
	}
}

// An unhealthy bank item does not hold the gate: the provider item is good and the bank rows are already stored.
func TestAccountsJobUnhealthyBankItemDoesNotHoldProviderGate(t *testing.T) {
	env := readyJobEnv(t, false, new(bool))
	env.runJob()
	if readyJobGateStamp(t, env) != "" {
		t.Fatalf("gate opened without the RSU row")
	}
	env.setDollarTransactions(true)
	env.fake.configure(func(f *accountsJobFake) {
		f.itemBody[readyJobBankItem] = accountsJobItemJSON(readyJobBankItem, "OUTDATED")
	})
	env.clock = env.clock.Add(24 * time.Hour)
	env.runJob()
	if readyJobGateStamp(t, env) == "" {
		t.Fatalf("gate held by the unhealthy bank item")
	}
}
