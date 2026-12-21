package services

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Today is 2026-12-21 (cfSumNowClock), so 59 days ago is 2026-10-23
// and 61 days ago is 2026-10-21.

const (
	cfdBankID       = "fake-cfd-bank"
	cfdCardID       = "fake-cfd-card"
	cfdNeverID      = "fake-cfd-never"
	cfdEmptyID      = "fake-cfd-empty"
	cfdRefetchID    = "fake-cfd-refetch"
	cfdDay59        = "2026-10-23"
	cfdDay61        = "2026-10-21"
	cfdRecent       = "2026-12-10"
	cfdStatusPosted = "POSTED"
)

func cfdCompleteConfig() config.CashflowConfig {
	reserve := int64(100000)
	return config.CashflowConfig{
		SalaryISPBs:        []string{"FAKESALARYISPB"},
		ProviderCompanyIDs: []string{"FAKEPROVIDERCO"},
		ProviderISPBs:      []string{"FAKEPROVIDERISP"},
		MarketplaceISPBs:   []string{"FAKEMARKETISPB"},
		ConnectedISPBs:     []string{"FAKECONNECTISPB"},
		LiquidityMarkers:   []string{"FAKEMARKERTAG"},
		ReserveCents:       &reserve,
	}
}

func cfdService(t *testing.T, cfg config.CashflowConfig) *Service {
	t.Helper()
	svc := newTestServiceWithConfig(t, config.Config{
		DefaultUserID: 1,
		PluggyItemIDs: []string{cashflowLoadItem},
		Cashflow:      cfg,
	})
	clock, err := time.Parse(time.RFC3339, cfSumNowClock)
	if err != nil {
		t.Fatalf("parse clock: %v", err)
	}
	txWindowClock(svc, clock)
	return svc
}

func cfdTx(t *testing.T, svc *Service, id, account, date, txType, source string, amount float64) {
	t.Helper()
	cashflowLoadTx(t, svc, testfixture.Row{
		ID: id, AccountID: account, Date: date, Description: testfixture.Description(id),
		Amount: amount, Type: txType, Status: cfdStatusPosted,
	}, source)
}

func cfdFind(ws []models.CashflowWarning, code models.CashflowWarningCode) []models.CashflowWarning {
	var out []models.CashflowWarning
	for _, w := range ws {
		if w.Code == code {
			out = append(out, w)
		}
	}
	return out
}

func cfdCodes(ws []models.CashflowWarning) []models.CashflowWarningCode {
	out := []models.CashflowWarningCode{}
	for _, w := range ws {
		out = append(out, w.Code)
	}
	return out
}

func TestCashflowCreditsWithoutSourceCountsOnlyBankCreditsInWindow(t *testing.T) {
	svc := cfdService(t, cfdCompleteConfig())
	cashflowLoadAccount(t, svc, cfdBankID, cashflowLoadItem, accountTypeBank, "", cfSumFirstDone, cfSumFirstDone)
	cashflowLoadAccount(t, svc, cfdCardID, cashflowLoadItem, accountTypeCredit, "", cfSumFirstDone, cfSumFirstDone)
	cfdTx(t, svc, "fake-cfd-old", cfdBankID, cfdDay61, txTypeCredit, "", 10)
	cfdTx(t, svc, "fake-cfd-recent", cfdBankID, cfdDay59, txTypeCredit, "", 20)
	cfdTx(t, svc, "fake-cfd-card", cfdCardID, cfdRecent, txTypeCredit, "", 30)
	cfdTx(t, svc, "fake-cfd-debit", cfdBankID, cfdRecent, txTypeDebit, "", -40)
	cfdTx(t, svc, "fake-cfd-salary", cfdBankID, cfdRecent, txTypeCredit, sourceSalary, 50)

	// The salary-classed credit means something is being classified, so no warning.
	summary := cfSumMust(t, svc)
	if got := cfdFind(summary.Warnings, models.CashflowWarningCreditsWithoutSource); len(got) != 0 {
		t.Fatalf("credits_without_source = %+v, want none when a recent credit is sourced", got)
	}
	if n := summary.Observability.RecentCreditsWithoutSource; n != 1 {
		t.Fatalf("recent_credits_without_source = %d, want 1", n)
	}
}

func TestCashflowCreditsWithoutSourceNotEmittedWhenSourceIncomplete(t *testing.T) {
	cfg := cfdCompleteConfig()
	cfg.SalaryISPBs = nil
	svc := cfdService(t, cfg)
	cashflowLoadAccount(t, svc, cfdBankID, cashflowLoadItem, accountTypeBank, "", cfSumFirstDone, cfSumFirstDone)
	cfdTx(t, svc, "fake-cfd-recent", cfdBankID, cfdRecent, txTypeCredit, "", 20)

	if got := cfdFind(cfSumMust(t, svc).Warnings, models.CashflowWarningCreditsWithoutSource); len(got) != 0 {
		t.Fatalf("credits_without_source emitted with incomplete source config: %+v", got)
	}
}

func TestCashflowAccountNeverCompletedNamesOnlyTypeAndSubtype(t *testing.T) {
	svc := cfdService(t, cfdCompleteConfig())
	cashflowLoadAccount(t, svc, cfdNeverID, cashflowLoadItem, accountTypeBank, "FAKESUBTYPE", "", "")
	cashflowLoadAccount(t, svc, cfdEmptyID, cashflowLoadItem, accountTypeCredit, "", "", "")
	cashflowLoadAccount(t, svc, cfdRefetchID, cashflowLoadItem, accountTypeBank, "", "", cfSumFirstDone)
	cfdTx(t, svc, "fake-cfd-never-tx", cfdNeverID, cfdRecent, txTypeDebit, "", -5)
	cfdTx(t, svc, "fake-cfd-refetch-tx", cfdRefetchID, cfdRecent, txTypeDebit, "", -6)

	// Ordered by account id: the empty account sorts before the one with a transaction.
	got := cfdFind(cfSumMust(t, svc).Warnings, models.CashflowWarningAccountNeverCompleted)
	wantMsgs := []string{
		"Account CREDIT/ has no completed history yet.",
		"Account BANK/FAKESUBTYPE has no completed history yet.",
	}
	if len(got) != len(wantMsgs) {
		t.Fatalf("account_never_completed = %+v, want %d warnings", got, len(wantMsgs))
	}
	for i, want := range wantMsgs {
		if got[i].Message != want {
			t.Errorf("message[%d] = %q, want %q", i, got[i].Message, want)
		}
		for _, id := range []string{cfdNeverID, cfdRefetchID, cfdEmptyID} {
			if strings.Contains(got[i].Message, id) {
				t.Errorf("message names account id %q", id)
			}
		}
	}
}

func TestCashflowUnparsedDatesCountsUnreadableRows(t *testing.T) {
	svc := cfdService(t, cfdCompleteConfig())
	cashflowLoadAccount(t, svc, cfdCardID, cashflowLoadItem, accountTypeCredit, "", cfSumFirstDone, cfSumFirstDone)
	cfdTx(t, svc, "fake-cfd-bad-date", cfdCardID, "not-a-date", txTypeDebit, "", -7)
	cfdTx(t, svc, "fake-cfd-good-date", cfdCardID, cfdRecent, txTypeDebit, "", -8)

	got := cfdFind(cfSumMust(t, svc).Warnings, models.CashflowWarningUnparsedDates)
	if len(got) != 1 || got[0].Count == nil || *got[0].Count != 1 {
		t.Fatalf("unparsed_dates = %+v, want one warning with count 1", got)
	}
}

func TestCashflowRowWarningsOrderAfterConfigWarnings(t *testing.T) {
	cfg := cfdCompleteConfig()
	cfg.ConnectedISPBs = nil
	svc := cfdService(t, cfg)
	cashflowLoadAccount(t, svc, cfdNeverID, cashflowLoadItem, accountTypeBank, "", "", "")
	cfdTx(t, svc, "fake-cfd-order", cfdNeverID, "not-a-date", txTypeCredit, "", 9)

	want := []models.CashflowWarningCode{
		models.CashflowWarningConnectedSourceMissing,
		models.CashflowWarningAccountNeverCompleted,
		models.CashflowWarningUnparsedDates,
	}
	if got := cfdCodes(cfSumMust(t, svc).Warnings); !slices.Equal(got, want) {
		t.Fatalf("codes = %v, want %v", got, want)
	}
}

func TestCashflowWarningsHoldNoConfiguredValues(t *testing.T) {
	cfg := config.CashflowConfig{
		SalaryISPBs:        []string{"FAKECFGSALARY"},
		ProviderCompanyIDs: []string{"FAKECFGPROVCO"},
		ProviderISPBs:      []string{"FAKECFGPROVISP"},
		MarketplaceISPBs:   []string{"FAKECFGMARKET"},
		ConnectedISPBs:     []string{"FAKECFGCONNECT"},
		LiquidityTickers:   []string{"FAKECFGTICKER"},
		LiquidityMarkers:   []string{"FAKECFGMARKER"},
	}
	svc := cfdService(t, cfg)
	cashflowLoadAccount(t, svc, cfdBankID, cashflowLoadItem, accountTypeBank, "", "", "")
	cfdTx(t, svc, "fake-cfd-leak", cfdBankID, "not-a-date", txTypeCredit, "", 11)

	summary := cfSumMust(t, svc)
	if len(summary.Warnings) == 0 {
		t.Fatal("expected warnings")
	}
	out, err := json.Marshal(summary.Warnings)
	if err != nil {
		t.Fatalf("marshal warnings: %v", err)
	}
	for _, v := range append(append([]string{}, cfg.SalaryISPBs...), cfg.ProviderCompanyIDs[0], cfg.ProviderISPBs[0], cfg.MarketplaceISPBs[0], cfg.ConnectedISPBs[0], cfg.LiquidityTickers[0], cfg.LiquidityMarkers[0], cfdBankID, "fake-cfd-leak") {
		if strings.Contains(string(out), v) {
			t.Errorf("warnings leak %q: %s", v, out)
		}
	}
}
