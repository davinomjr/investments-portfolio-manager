package services

import (
	"reflect"
	"testing"
)

const (
	covToday      = "2026-12-24"
	covActiveItem = "fake-provider-item"
	covBankItem   = "fake-bank-item"
)

// covBankAccount is a reais bank account whose history covers 2024 onwards.
func covBankAccount() cashflowAccount {
	return cashflowAccount{ID: "fake-bank", FirstDate: "2024-01-10", HistoryFirstCompleteAt: "2024-02-01T00:00:00Z"}
}

func covData(accounts ...cashflowAccount) cashflowData {
	return cashflowData{Today: covToday, ActiveItem: covActiveItem, Accounts: accounts}
}

func TestCashflowProviderHistoryOutOfCoverage(t *testing.T) {
	cases := []struct {
		name    string
		account cashflowAccount
	}{
		{name: "older history with no full fetch", account: cashflowAccount{ID: "fake-old", Provider: true, FirstDate: "2019-03-01"}},
		{name: "older history fully fetched", account: cashflowAccount{ID: "fake-old", Provider: true, FirstDate: "2019-03-01", HistoryFirstCompleteAt: "2019-04-01T00:00:00Z"}},
		{name: "newer history", account: cashflowAccount{ID: "fake-new", Provider: true, FirstDate: "2026-11-01"}},
		{name: "no history yet", account: cashflowAccount{ID: "fake-empty", Provider: true}},
	}
	base := covData(covBankAccount())
	wantFull := base.fullMonths()
	wantCov := base.monthCoverage("2025-06")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := covData(covBankAccount(), tc.account)
			if got := d.fullMonths(); !reflect.DeepEqual(got, wantFull) {
				t.Errorf("full months = %v, want %v", got, wantFull)
			}
			if got := d.monthCoverage("2025-06"); got != wantCov {
				t.Errorf("coverage = %+v, want %+v", got, wantCov)
			}
		})
	}
}

func TestCashflowProviderAccountsNotInScope(t *testing.T) {
	d := covData(covBankAccount(), cashflowAccount{ID: "fake-provider", Provider: true, FirstDate: "2020-01-01"})
	if got := d.monthCoverage("2025-06").AccountsInScope; got != 1 {
		t.Errorf("accounts in scope = %d, want 1", got)
	}
	if got := covData(covBankAccount()).monthCoverage("2025-06").AccountsInScope; got != 1 {
		t.Errorf("accounts in scope without provider = %d, want 1", got)
	}
}

func TestCashflowProviderCreditsNotUnsourced(t *testing.T) {
	credit := func(provider bool) cashflowClassified {
		return cashflowClassified{Input: cashflowInput{
			Row:         cashflowRow{Type: txTypeCredit, Date: "2026-12-10"},
			AccountType: accountTypeBank,
			Provider:    provider,
		}}
	}
	cases := []struct {
		name          string
		rows          []cashflowClassified
		wantUnsourced int
	}{
		{name: "bank credit with no source", rows: []cashflowClassified{credit(false)}, wantUnsourced: 1},
		{name: "provider credit with no source", rows: []cashflowClassified{credit(true)}, wantUnsourced: 0},
		{name: "mixed rows", rows: []cashflowClassified{credit(true), credit(false), credit(true)}, wantUnsourced: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, _, ok := cashflowRecentBankCredits(covToday, tc.rows); !ok || got != tc.wantUnsourced {
				t.Errorf("unsourced = %d (ok %v), want %d", got, ok, tc.wantUnsourced)
			}
		})
	}
}

func TestCashflowProviderBillsNotCompared(t *testing.T) {
	cases := []struct {
		name  string
		items []string
		want  []string
	}{
		{name: "active item only", items: []string{covActiveItem}, want: []string{}},
		{name: "active item among others", items: []string{covBankItem, covActiveItem}, want: []string{covBankItem}},
		{name: "no active item", items: []string{covBankItem}, want: []string{covBankItem}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := cashflowData{ActiveItem: covActiveItem, InScopeItems: tc.items}
			if got := d.billItems(); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("bill items = %v, want %v", got, tc.want)
			}
		})
	}
	if got := (cashflowData{InScopeItems: []string{covActiveItem}}).billItems(); len(got) != 1 {
		t.Errorf("bill items without an active item = %v, want the item kept", got)
	}
}
