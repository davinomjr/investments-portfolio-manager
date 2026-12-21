package services

import (
	"fmt"
	"net/http"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

// Fake data only. testOwnCPF is the bank's taxNumber, so the classifier
// treats it as own. The company number and ISPBs are the shared fakes. The
// run is end to end: the stored source classes are checked, then every table,
// job detail and log line is scanned with the base and cashflow needles.

const (
	cashflowSourcePrivacySalaryID          = "cf-src-salary"
	cashflowSourcePrivacyRSUID             = "cf-src-rsu"
	cashflowSourcePrivacyMarketID          = "cf-src-marketplace"
	cashflowSourcePrivacyCreditElsewhereID = "cf-src-credit-elsewhere"
	cashflowSourcePrivacyConnectedID       = "cf-src-debit-connected"
	cashflowSourcePrivacyDebitElsewhereID  = "cf-src-debit-elsewhere"
)

// cashflowSourcePrivacyConfig maps each fake ISPB to one list. fakeISPBs[4]
// is in no list, so an own-document row there must become own_elsewhere.
func cashflowSourcePrivacyConfig() config.CashflowConfig {
	return config.CashflowConfig{
		SalaryISPBs:        []string{fakeISPBs[0]},
		ProviderISPBs:      []string{fakeISPBs[1]},
		ProviderCompanyIDs: []string{fakeCompanyDigits},
		MarketplaceISPBs:   []string{fakeISPBs[2]},
		ConnectedISPBs:     []string{fakeISPBs[3]},
	}
}

// cashflowSourcePrivacyTxs returns six bank rows on bank A's first page. A
// credit classifies by payer, a debit by receiver, so every row carries an
// ISPB on both parties: the one that decides the class and the other one,
// which the classifier never reads but which must still stay out of storage.
// Documents and ISPBs travel only in paymentData.
func cashflowSourcePrivacyTxs(t *testing.T) []string {
	t.Helper()
	return []string{
		string(srcSyncRaw(t, cashflowSourcePrivacySalaryID, "CREDIT", 100,
			srcSyncParty("CPF", testOwnCPF, fakeISPBs[0]),
			srcSyncParty("CPF", testOwnCPF, fakeISPBs[3]))),
		string(srcSyncRaw(t, cashflowSourcePrivacyRSUID, "CREDIT", 200,
			srcSyncParty("CNPJ", fakeCompanyDigits, fakeISPBs[1]),
			srcSyncParty("CPF", testOwnCPF, fakeISPBs[2]))),
		string(srcSyncRaw(t, cashflowSourcePrivacyMarketID, "CREDIT", 250,
			srcSyncParty("CPF", testOwnCPF, fakeISPBs[2]),
			srcSyncParty("CPF", testOwnCPF, fakeISPBs[3]))),
		string(srcSyncRaw(t, cashflowSourcePrivacyCreditElsewhereID, "CREDIT", 300,
			srcSyncParty("CPF", testOwnCPF, fakeISPBs[4]),
			srcSyncParty("CPF", testOwnCPF, fakeISPBs[0]))),
		string(srcSyncRaw(t, cashflowSourcePrivacyConnectedID, "DEBIT", -400,
			srcSyncParty("CPF", testOwnCPF, nil),
			srcSyncParty("CPF", testOwnCPF, fakeISPBs[3]))),
		string(srcSyncRaw(t, cashflowSourcePrivacyDebitElsewhereID, "DEBIT", -500,
			srcSyncParty("CPF", testOwnCPF, nil),
			srcSyncParty("CPF", testOwnCPF, fakeISPBs[4]))),
	}
}

// assertCashflowSourceClean is assertClean with the base and cashflow needles
// together. It requires the same coverage and non-empty details and log.
func assertCashflowSourceClean(t *testing.T, sc privacyScenario, outcomes ...accountsJobOutcome) {
	t.Helper()
	needles := append(privacyNeedles(), cashflowPrivacyNeedles()...)
	db := sc.env.svc.DB
	report := scanDatabaseForPII(t, db, needles, sc.sinceJobID)
	requirePrivacyCoverage(t, db, report, privacyNewTables...)
	for i, out := range outcomes {
		if out.detail == "" {
			t.Errorf("run %d: job detail is empty", i+1)
		}
		report.scanText(fmt.Sprintf("run %d job detail", i+1), out.detail, needles)
		if out.err != nil {
			report.scanText(fmt.Sprintf("run %d job error", i+1), out.err.Error(), needles)
		}
	}
	captured := sc.logs.String()
	if captured == "" {
		t.Errorf("captured log output is empty")
	}
	report.scanText("captured log", captured, needles)
	if report.hitCount() > 0 {
		t.Errorf("cashflow privacy scan found values:\n%s", report)
	}
}

func TestCashflowSourcePrivacyNoLeakAfterAccountsJob(t *testing.T) {
	env := newPrivacyEnv(t, accJobItemA, accJobItemB)
	env.svc.Config.Cashflow = cashflowSourcePrivacyConfig()
	sc := beginPrivacyScenario(t, env, privacyWorld{})

	env.fake.configure(func(f *accountsJobFake) {
		f.txPages[accJobBankA] = map[string]string{"": accountsJobTxPage("", cashflowSourcePrivacyTxs(t)...)}
	})

	txKey := "tx:" + accJobBankA + ":"
	txServed := func() int {
		return sc.env.served.count(func(e privacyServed) bool { return e.key == txKey && e.status == http.StatusOK })
	}

	first := sc.env.runJob()
	requireJobStatus(t, first, "completed")
	afterFirst := txServed()
	if afterFirst == 0 {
		t.Fatalf("fake served no transactions page for %s", txKey)
	}
	sc.requireServed(t, txKey, http.StatusOK)

	second := sc.env.runJob()
	requireJobStatus(t, second, "completed")
	if afterSecond := txServed(); afterSecond <= afterFirst {
		t.Fatalf("second run served %d transactions pages, want more than %d", afterSecond, afterFirst)
	}

	assertSourceClass(t, env.svc, cashflowSourcePrivacySalaryID, "salary")
	assertSourceClass(t, env.svc, cashflowSourcePrivacyRSUID, "rsu")
	assertSourceClass(t, env.svc, cashflowSourcePrivacyMarketID, "other_income")
	assertSourceClass(t, env.svc, cashflowSourcePrivacyCreditElsewhereID, "own_elsewhere")
	assertSourceClass(t, env.svc, cashflowSourcePrivacyConnectedID, "own_connected")
	assertSourceClass(t, env.svc, cashflowSourcePrivacyDebitElsewhereID, "own_elsewhere")

	assertCashflowSourceClean(t, sc, first, second)
}
