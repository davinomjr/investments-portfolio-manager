package httpapi

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/services"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// End-to-end provider account over HTTP: fake Pluggy, fake Central Bank and the real accounts job, read through
// the API. Fake data only; every request stays on httptest servers.

const (
	provE2EItem       = "item-prov-e2e"
	provE2EAccount    = "acc-prov-e2e-usd"
	provE2EBankItem   = "item-prov-e2e-bank"
	provE2EBankAcc    = "acc-prov-e2e-brl"
	provE2EBankTxID   = "tx-prov-e2e-bank"
	provE2EBankDesc   = "bank credit fake"
	provE2ERSUMarker  = "rsu vesting"
	provE2EBrokerMark = "broker transfer"
	provE2ERSUText    = "Rsu Vesting Fake"
	provE2EBrokerText = "Broker Transfer Fake"
	provE2ERSUID      = "tx-prov-e2e-rsu"
	provE2EBrokerID   = "tx-prov-e2e-broker"
	provE2ERate       = "5.00"
	provE2ERSUCents   = int64(5000)  // 10 USD at 5.00
	provE2EBrokerCent = int64(-2000) // 4 USD out at 5.00
)

// provE2EFixture is one API over one database, with the provider item configured or not.
type provE2EFixture struct {
	t      *testing.T
	db     *sql.DB
	fake   *testfixture.FakePluggy
	cb     *httptest.Server
	cbDown bool
	cfg    config.Config
	h      http.Handler
	today  time.Time
}

// provE2ECentralBank answers the rate query with one rate per day. While down it answers 500, so no rate is stored.
func provE2ECentralBank(t *testing.T, f *provE2EFixture) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f.cbDown {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		from, err := time.Parse("01-02-2006", strings.Trim(r.URL.Query().Get("@dataInicial"), "'"))
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		to, err := time.Parse("01-02-2006", strings.Trim(r.URL.Query().Get("@dataFinalCotacao"), "'"))
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var values []string
		for day := from; !day.After(to); day = day.AddDate(0, 0, 1) {
			values = append(values, fmt.Sprintf(`{"cotacaoCompra":%s,"dataHoraCotacao":"%s 13:00:00"}`, provE2ERate, day.Format(time.DateOnly)))
		}
		_, _ = fmt.Fprintf(w, `{"value":[%s]}`, strings.Join(values, ","))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newProvE2E(t *testing.T) *provE2EFixture {
	t.Helper()
	f := &provE2EFixture{t: t, db: newTestDB(t), today: time.Now().In(e2eBRT)}
	f.fake = testfixture.NewFakePluggy(t)
	f.cb = provE2ECentralBank(t, f)
	f.fake.SetItems(map[string]string{
		provE2EItem:     provE2EItemJSON(provE2EItem, "UPDATED"),
		provE2EBankItem: provE2EItemJSON(provE2EBankItem, "UPDATED"),
	})
	f.fake.SetAccounts(provE2EItem, fmt.Sprintf(`{"id":%q,"type":"BANK","subtype":"CHECKING_ACCOUNT","name":"Conta Dolar Fake","currencyCode":"USD","balance":10}`, provE2EAccount))
	f.fake.SetAccounts(provE2EBankItem, fmt.Sprintf(`{"id":%q,"type":"BANK","subtype":"CHECKING_ACCOUNT","name":"Conta Fake","currencyCode":"BRL","balance":100}`, provE2EBankAcc))
	bank, err := testfixture.FullPluggyTransaction(f.t, testfixture.PluggyTxInput{
		ID: provE2EBankTxID, Date: f.today.AddDate(0, 0, -3).Format(time.DateOnly), Type: "CREDIT", Amount: 50, Description: provE2EBankDesc,
	})
	if err != nil {
		t.Fatalf("build bank transaction: %v", err)
	}
	f.fake.SetTransactions(provE2EBankAcc, bank)
	f.setRows(true)
	f.cfg = config.Config{
		DefaultUserID:      1,
		AuthJWTSecret:      testJWTSecret,
		AuthJWTExpiry:      time.Hour,
		CORSOrigins:        []string{"http://localhost:3000"},
		PluggyBaseURL:      f.fake.URL(),
		PluggyClientID:     testfixture.FakePluggyClientID,
		PluggyClientSecret: testfixture.FakePluggyClientSecret,
		PluggyItemIDs:      []string{provE2EItem, provE2EBankItem},
	}
	f.useConfig(f.cfg.Cashflow)
	return f
}

// useConfig restarts the API over the same database with the given cash flow settings. The start-up steps that
// touch the provider state run as in the binary: the history reset on a source change, then the activation.
func (f *provE2EFixture) useConfig(cf config.CashflowConfig) {
	f.t.Helper()
	f.cfg.Cashflow = cf
	if _, err := db.ResetHistoryOnSourceChange(f.db, cf.SourceComplete(), cf.SourceFingerprint()); err != nil {
		f.t.Fatalf("history reset: %v", err)
	}
	listed := slices.Contains(f.cfg.PluggyItemIDs, cf.ProviderItemID)
	if _, err := db.SyncProviderActivation(f.db, cf.ProviderItemID, listed, time.Now().UTC().Format(time.RFC3339)); err != nil {
		f.t.Fatalf("activation: %v", err)
	}
	svc := services.New(f.db, f.cfg)
	svc.SetRatesBaseURL(f.cb.URL)
	f.h = New(svc, f.cfg)
}

func (f *provE2EFixture) providerCfg() config.CashflowConfig {
	return config.CashflowConfig{
		ProviderItemID:        provE2EItem,
		ProviderRSUMarkers:    []string{provE2ERSUMarker},
		ProviderBrokerMarkers: []string{provE2EBrokerMark},
	}
}

// setRows serves the dollar account's page: the RSU credit (three days ago) and the broker debit (two days ago).
func (f *provE2EFixture) setRows(withRSU bool) {
	f.t.Helper()
	f.setRowsWith(withRSU, true)
}

// setRowsWith serves the dollar account's page with the RSU credit and the broker debit each present or not.
func (f *provE2EFixture) setRowsWith(withRSU, withBroker bool) {
	f.t.Helper()
	rsuDay := f.today.AddDate(0, 0, -3).Format(time.DateOnly)
	brokerDay := f.today.AddDate(0, 0, -2).Format(time.DateOnly)
	var raws []string
	if withBroker {
		raws = append(raws, provE2EDollarTx(provE2EBrokerID, brokerDay, provE2EBrokerText, "DEBIT", -4))
	}
	if withRSU {
		raws = append(raws, provE2EDollarTx(provE2ERSUID, rsuDay, provE2ERSUText, "CREDIT", 10))
	}
	f.fake.SetTransactions(provE2EAccount, raws...)
}

// provE2EItemJSON is a healthy item whose last execution collected its transactions when status is UPDATED.
func provE2EItemJSON(id, status string) string {
	return fmt.Sprintf(`{"id":%q,"status":%q,"executionStatus":"SUCCESS","lastUpdatedAt":"2026-12-01T10:00:00Z","consentExpiresAt":null,"nextAutoSyncAt":"2026-12-02T10:00:00Z","connector":{"name":"Fake Connector"}}`, id, status)
}

// provE2EDollarTx is one transaction of a dollar account. The fake prefixes the description.
func provE2EDollarTx(id, date, description, txType string, amount float64) string {
	return fmt.Sprintf(`{"id":%q,"date":"%sT03:00:00Z","description":%q,"descriptionRaw":%q,"amount":%v,"currencyCode":"USD","type":%q,"status":"POSTED"}`,
		id, date, testfixture.Description(description), testfixture.Description(description), amount, txType)
}

// sync runs the accounts job through POST and waits for the job row to finish.
func (f *provE2EFixture) sync() {
	f.t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, e2ePathSync, nil)
	addAuthCookie(f.t, req)
	f.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		f.t.Fatalf("trigger status = %d, want 202: %s", rec.Code, rec.Body.String())
	}
	job := mustDecodeJSON[models.ImportJobResponse](f.t, rec.Body)
	deadline := time.Now().Add(e2ePollTimeout)
	for {
		var status, detail string
		if err := f.db.QueryRow(e2eJobSQL, job.ID).Scan(&status, &detail); err != nil {
			f.t.Fatalf("load job %d: %v", job.ID, err)
		}
		if status != e2eJobRunning {
			return
		}
		if time.Now().After(deadline) {
			f.t.Fatalf("job %d still running after %s", job.ID, e2ePollTimeout)
		}
		time.Sleep(e2ePollEvery)
	}
}

func (f *provE2EFixture) get(path string) *httptest.ResponseRecorder {
	f.t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	addAuthCookie(f.t, req)
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		f.t.Fatalf("GET %s status = %d: %s", path, rec.Code, rec.Body.String())
	}
	return rec
}

func (f *provE2EFixture) summary() models.CashflowSummary {
	f.t.Helper()
	return mustDecodeJSON[models.CashflowSummary](f.t, f.get(e2ePathSummary).Body)
}

// figures is the summary as JSON without the status block and without the provider notices, the only parts that
// may differ from the baseline.
func (f *provE2EFixture) figures() string {
	f.t.Helper()
	var s models.CashflowSummary
	if err := json.Unmarshal(f.get(e2ePathSummary).Body.Bytes(), &s); err != nil {
		f.t.Fatalf("decode summary: %v", err)
	}
	kept := s.Warnings[:0]
	for _, w := range s.Warnings {
		if w.Code == models.CashflowWarningProviderNotReady || w.Code == models.CashflowWarningProviderNotListed {
			continue
		}
		kept = append(kept, w)
	}
	s.Warnings = kept
	s.Status = models.CashflowStatus{}
	s.Observability.Accounts = nil
	raw, err := json.Marshal(s)
	if err != nil {
		f.t.Fatalf("encode summary: %v", err)
	}
	return string(raw)
}

// baseline is the same data with the provider variables absent: the figures of today.
func (f *provE2EFixture) baseline() string {
	f.t.Helper()
	f.useConfig(config.CashflowConfig{})
	return f.figures()
}

func (f *provE2EFixture) readyStamp() string {
	f.t.Helper()
	var ready string
	if err := f.db.QueryRow(`SELECT COALESCE((SELECT ready_at FROM cashflow_provider_activation WHERE id = 1), '')`).Scan(&ready); err != nil {
		f.t.Fatalf("read ready_at: %v", err)
	}
	return ready
}

// provE2ERSUTotal is the RSU income over every month the summary covers.
func provE2ERSUTotal(s models.CashflowSummary) int64 {
	var total int64
	for _, m := range s.Months {
		total += m.RSUCents
	}
	return total
}

// txCents returns the reais amount of a row as the drill-down reports it.
func (f *provE2EFixture) txCents(id string) int64 {
	f.t.Helper()
	for _, m := range f.summary().Months {
		for _, r := range f.txsOf(m.Month) {
			if r.ID == id {
				return r.Cents
			}
		}
	}
	f.t.Fatalf("row %s not found in any month", id)
	return 0
}

func (f *provE2EFixture) txsOf(month string) []models.CashflowTransaction {
	f.t.Helper()
	return mustDecodeJSON[models.CashflowTransactionsPage](f.t, f.get(e2ePathTransactions+"?month="+month+"&page_size=500").Body).Items
}

// The provider item is not ready: the gate stays closed, and the summary equals the baseline with no provider
// variables, even though the rows are synced.
func TestProviderE2ENotReadyEqualsBaseline(t *testing.T) {
	f := newProvE2E(t)
	f.fake.SetItems(map[string]string{provE2EItem: provE2EItemJSON(provE2EItem, "UPDATING")})
	f.useConfig(f.providerCfg())
	f.sync()
	if f.readyStamp() != "" {
		t.Fatalf("gate opened with the item updating")
	}
	configured := f.figures()
	if want := f.baseline(); configured != want {
		t.Errorf("not-ready summary differs from the baseline")
	}
}

// Once ready, the RSU credit is income at the stored rate and the broker debit is converted at the same rate.
func TestProviderE2EReadyHandComputedCents(t *testing.T) {
	f := newProvE2E(t)
	f.useConfig(f.providerCfg())
	f.sync()
	if f.readyStamp() == "" {
		t.Fatalf("gate not open after the run")
	}
	if got := f.txCents(provE2ERSUID); got != provE2ERSUCents {
		t.Errorf("RSU row reais = %d cents, want %d", got, provE2ERSUCents)
	}
	if got := f.txCents(provE2EBrokerID); got != provE2EBrokerCent {
		t.Errorf("broker row reais = %d cents, want %d", got, provE2EBrokerCent)
	}
	if got := provE2ERSUTotal(f.summary()); got != provE2ERSUCents {
		t.Errorf("RSU income over the months = %d cents, want %d", got, provE2ERSUCents)
	}
}

// Variables removed: the summary equals the baseline with no sync, and the stored state changes no figure.
func TestProviderE2EOffEqualsBaselineWithoutSync(t *testing.T) {
	f := newProvE2E(t)
	f.useConfig(f.providerCfg())
	f.sync()
	if f.readyStamp() == "" {
		t.Fatalf("gate not open before the switch off")
	}
	f.useConfig(config.CashflowConfig{})
	if got, want := f.figures(), f.baseline(); got != want {
		t.Errorf("summary with the variables removed differs from the baseline")
	}
}

// Each state that keeps the gate closed leaves the summary equal to the baseline: a missing RSU row, a missing
// broker row, and a provider item that is configured but not listed.
func TestProviderE2ENotReadyStatesEqualBaseline(t *testing.T) {
	tests := []struct {
		name  string
		setup func(f *provE2EFixture)
	}{
		{name: "no RSU row", setup: func(f *provE2EFixture) { f.setRowsWith(false, true) }},
		{name: "no broker row", setup: func(f *provE2EFixture) { f.setRowsWith(true, false) }},
		{name: "not listed", setup: func(f *provE2EFixture) { f.cfg.PluggyItemIDs = []string{provE2EBankItem} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newProvE2E(t)
			tt.setup(f)
			f.useConfig(f.providerCfg())
			f.sync()
			if f.readyStamp() != "" {
				t.Fatalf("gate opened in state %q", tt.name)
			}
			if got, want := f.figures(), f.baseline(); got != want {
				t.Errorf("summary differs from the baseline")
			}
		})
	}
}

// Once ready, a new empty dollar account and a history refetch neither switch the state back nor change a figure.
func TestProviderE2EReadyStaysAfterNewEmptyAccount(t *testing.T) {
	f := newProvE2E(t)
	f.useConfig(f.providerCfg())
	f.sync()
	stamp := f.readyStamp()
	if stamp == "" {
		t.Fatalf("gate not open before the new account")
	}
	before := f.figures()
	f.fake.SetAccounts(provE2EItem,
		fmt.Sprintf(`{"id":%q,"type":"BANK","subtype":"CHECKING_ACCOUNT","name":"Conta Dolar Fake","currencyCode":"USD","balance":10}`, provE2EAccount),
		fmt.Sprintf(`{"id":%q,"type":"BANK","subtype":"CHECKING_ACCOUNT","name":"Conta Dolar Fake 2","currencyCode":"USD","balance":0}`, "acc-prov-e2e-usd-2"))
	if _, err := f.db.Exec(`UPDATE accounts SET history_complete_at = NULL WHERE item_id = ?`, provE2EItem); err != nil {
		t.Fatalf("clear history: %v", err)
	}
	f.sync()
	if got := f.readyStamp(); got != stamp {
		t.Fatalf("ready_at changed from %q to %q", stamp, got)
	}
	if after := f.figures(); after != before {
		t.Errorf("figures changed after the new empty account")
	}
}
