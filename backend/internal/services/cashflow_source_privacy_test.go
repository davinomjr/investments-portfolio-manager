package services

import (
	"fmt"
	"net/http"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

// Fake data only. The bank's taxNumber is the own CPF, so the classifier
// treats it as own. The company number and ISPBs are the shared fakes. The
// run is end to end: the stored source classes are checked, then every table,
// job detail and log line is scanned with the base and cashflow needles.

const (
	cashflowSourcePrivacySalaryID    = "cf-src-salary"
	cashflowSourcePrivacyRSUID       = "cf-src-rsu"
	cashflowSourcePrivacyElsewhereID = "cf-src-elsewhere"
)

// cashflowSourcePrivacyConfig maps each fake ISPB to one list. fakeISPBs[4]
// is in no list, so an own-document credit there must become own_elsewhere.
func cashflowSourcePrivacyConfig() config.CashflowConfig {
	return config.CashflowConfig{
		SalaryISPBs:        []string{fakeISPBs[0]},
		ProviderISPBs:      []string{fakeISPBs[1]},
		ProviderCompanyIDs: []string{fakeCompanyDigits},
		MarketplaceISPBs:   []string{fakeISPBs[2]},
		ConnectedISPBs:     []string{fakeISPBs[3]},
	}
}

// cashflowSourcePrivacyTxs returns three bank credits on bank A's first page.
// The payer is the only field the classifier reads for a credit. Documents
// and ISPBs travel only in paymentData.
func cashflowSourcePrivacyTxs(t *testing.T) []string {
	t.Helper()
	receiver := srcSyncParty("CPF", "111.111.111-11", nil)
	return []string{
		string(srcSyncRaw(t, cashflowSourcePrivacySalaryID, "CREDIT", 100,
			srcSyncParty("CPF", "111.111.111-11", fakeISPBs[0]), receiver)),
		string(srcSyncRaw(t, cashflowSourcePrivacyRSUID, "CREDIT", 200,
			srcSyncParty("CNPJ", fakeCompanyDigits, fakeISPBs[1]), receiver)),
		string(srcSyncRaw(t, cashflowSourcePrivacyElsewhereID, "CREDIT", 300,
			srcSyncParty("CPF", "111.111.111-11", fakeISPBs[4]), receiver)),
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

	first := sc.env.runJob()
	requireJobStatus(t, first, "completed")
	second := sc.env.runJob()
	requireJobStatus(t, second, "completed")
	sc.requireServed(t, "tx:"+accJobBankA+":", http.StatusOK)

	assertSourceClass(t, env.svc, cashflowSourcePrivacySalaryID, "salary")
	assertSourceClass(t, env.svc, cashflowSourcePrivacyRSUID, "rsu")
	assertSourceClass(t, env.svc, cashflowSourcePrivacyElsewhereID, "own_elsewhere")

	assertCashflowSourceClean(t, sc, first, second)
}
