package services

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

const cashflowMonthsToday = "2026-12-21"

// cashflowMonthsAcct builds an account with history starting on firstDate. An empty
// firstDate means the account has no transactions.
func cashflowMonthsAcct(id, firstDate, historyFirstCompleteAt string) cashflowAccount {
	a := cashflowAccount{ID: id, FirstDate: firstDate, HistoryFirstCompleteAt: historyFirstCompleteAt}
	if firstDate != "" {
		a.TxCount = 1
	}
	return a
}

func TestCashflowMonthCoverage(t *testing.T) {
	const done = "2026-01-01T00:00:00Z"
	tests := []struct {
		name     string
		accounts []cashflowAccount
		today    string
		month    string
		want     cashflowMonthCoverage
	}{
		{
			name: "mid-month start makes only that month partial",
			accounts: []cashflowAccount{
				cashflowMonthsAcct("a", "2026-01-01", done),
				cashflowMonthsAcct("b", "2026-03-15", done),
			},
			today: cashflowMonthsToday,
			month: "2026-02",
			want:  cashflowMonthCoverage{Month: "2026-02", Full: true, AccountsCovered: 1, AccountsInScope: 2},
		},
		{
			name: "mid-month start is partial in its own month",
			accounts: []cashflowAccount{
				cashflowMonthsAcct("a", "2026-01-01", done),
				cashflowMonthsAcct("b", "2026-03-15", done),
			},
			today: cashflowMonthsToday,
			month: "2026-03",
			want:  cashflowMonthCoverage{Month: "2026-03", Full: false, AccountsCovered: 2, AccountsInScope: 2},
		},
		{
			name:     "account starting on the first is not partial",
			accounts: []cashflowAccount{cashflowMonthsAcct("a", "2026-05-01", done)},
			today:    cashflowMonthsToday,
			month:    "2026-05",
			want:     cashflowMonthCoverage{Month: "2026-05", Full: true, AccountsCovered: 1, AccountsInScope: 1},
		},
		{
			name:     "account starting on the last day of the month is partial",
			accounts: []cashflowAccount{cashflowMonthsAcct("a", "2026-05-31", done)},
			today:    cashflowMonthsToday,
			month:    "2026-05",
			want:     cashflowMonthCoverage{Month: "2026-05", Full: false, AccountsCovered: 1, AccountsInScope: 1},
		},
		{
			name: "account with no transactions is ignored",
			accounts: []cashflowAccount{
				cashflowMonthsAcct("a", "2026-05-01", done),
				cashflowMonthsAcct("b", "", done),
			},
			today: cashflowMonthsToday,
			month: "2026-05",
			want:  cashflowMonthCoverage{Month: "2026-05", Full: true, AccountsCovered: 1, AccountsInScope: 2},
		},
		{
			name: "history starting after the month ends is ignored",
			accounts: []cashflowAccount{
				cashflowMonthsAcct("a", "2026-05-01", done),
				cashflowMonthsAcct("b", "2026-06-10", ""),
			},
			today: cashflowMonthsToday,
			month: "2026-05",
			want:  cashflowMonthCoverage{Month: "2026-05", Full: true, AccountsCovered: 1, AccountsInScope: 2},
		},
		{
			name:     "all accounts ignored is not full",
			accounts: []cashflowAccount{cashflowMonthsAcct("a", "", "")},
			today:    cashflowMonthsToday,
			month:    "2026-05",
			want:     cashflowMonthCoverage{Month: "2026-05", Full: false, AccountsCovered: 0, AccountsInScope: 1},
		},
		{
			name: "never-completed account makes its covered months partial",
			accounts: []cashflowAccount{
				cashflowMonthsAcct("a", "2026-05-01", done),
				cashflowMonthsAcct("b", "2026-05-01", ""),
			},
			today: cashflowMonthsToday,
			month: "2026-05",
			want:  cashflowMonthCoverage{Month: "2026-05", Full: false, AccountsCovered: 2, AccountsInScope: 2},
		},
		{
			name:     "current month is never full",
			accounts: []cashflowAccount{cashflowMonthsAcct("a", "2026-12-01", done)},
			today:    cashflowMonthsToday,
			month:    "2026-12",
			want:     cashflowMonthCoverage{Month: "2026-12", Full: false, AccountsCovered: 1, AccountsInScope: 1},
		},
		{
			name: "three accounts started in different months count per month",
			accounts: []cashflowAccount{
				cashflowMonthsAcct("a", "2026-01-01", done),
				cashflowMonthsAcct("b", "2026-04-10", done),
				cashflowMonthsAcct("c", "2026-08-01", done),
			},
			today: cashflowMonthsToday,
			month: "2026-03",
			want:  cashflowMonthCoverage{Month: "2026-03", Full: true, AccountsCovered: 1, AccountsInScope: 3},
		},
		{
			name: "three accounts: second start month is partial",
			accounts: []cashflowAccount{
				cashflowMonthsAcct("a", "2026-01-01", done),
				cashflowMonthsAcct("b", "2026-04-10", done),
				cashflowMonthsAcct("c", "2026-08-01", done),
			},
			today: cashflowMonthsToday,
			month: "2026-04",
			want:  cashflowMonthCoverage{Month: "2026-04", Full: false, AccountsCovered: 2, AccountsInScope: 3},
		},
		{
			name: "three accounts: all covered and none partial",
			accounts: []cashflowAccount{
				cashflowMonthsAcct("a", "2026-01-01", done),
				cashflowMonthsAcct("b", "2026-04-10", done),
				cashflowMonthsAcct("c", "2026-08-01", done),
			},
			today: cashflowMonthsToday,
			month: "2026-09",
			want:  cashflowMonthCoverage{Month: "2026-09", Full: true, AccountsCovered: 3, AccountsInScope: 3},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := cashflowData{Today: tt.today, Accounts: tt.accounts}
			got := d.monthCoverage(tt.month)
			if got != tt.want {
				t.Fatalf("monthCoverage(%q) = %+v, want %+v", tt.month, got, tt.want)
			}
		})
	}
}

func TestCashflowRefetchDoesNotChangeFullMonths(t *testing.T) {
	const (
		done    = "2026-01-01T00:00:00Z"
		refetch = ""
	)
	build := func(historyComplete string) cashflowData {
		return cashflowData{
			Today: cashflowMonthsToday,
			Accounts: []cashflowAccount{
				{ID: "a", HistoryCompleteAt: historyComplete, HistoryFirstCompleteAt: done, FirstDate: "2026-01-01", TxCount: 3},
				{ID: "b", HistoryCompleteAt: historyComplete, HistoryFirstCompleteAt: done, FirstDate: "2026-03-15", TxCount: 2},
			},
		}
	}
	complete := build(done)
	refetching := build(refetch)
	for m := "2026-01"; m <= "2026-12"; m = cashflowAddMonths(m, 1) {
		if got, want := refetching.monthCoverage(m), complete.monthCoverage(m); got != want {
			t.Errorf("monthCoverage(%q) during refetch = %+v, want %+v", m, got, want)
		}
	}
	if got, want := refetching.fullMonths(), complete.fullMonths(); !slices.Equal(got, want) {
		t.Errorf("fullMonths() during refetch = %v, want %v", got, want)
	}
}

func TestCashflowFullMonths(t *testing.T) {
	const done = "2026-01-01T00:00:00Z"
	tests := []struct {
		name     string
		accounts []cashflowAccount
		want     []string
	}{
		{
			name:     "no accounts is empty",
			accounts: nil,
			want:     nil,
		},
		{
			name:     "accounts without transactions are empty",
			accounts: []cashflowAccount{cashflowMonthsAcct("a", "", "")},
			want:     nil,
		},
		{
			name:     "single account lists every month before the current one",
			accounts: []cashflowAccount{cashflowMonthsAcct("a", "2026-10-01", done)},
			want:     []string{"2026-10", "2026-11"},
		},
		{
			name: "mid-month start excludes only that month",
			accounts: []cashflowAccount{
				cashflowMonthsAcct("a", "2026-01-01", done),
				cashflowMonthsAcct("b", "2026-03-15", done),
			},
			want: []string{"2026-01", "2026-02", "2026-04", "2026-05", "2026-06", "2026-07", "2026-08", "2026-09", "2026-10", "2026-11"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := cashflowData{Today: cashflowMonthsToday, Accounts: tt.accounts}
			if got := d.fullMonths(); !slices.Equal(got, tt.want) {
				t.Fatalf("fullMonths() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCashflowFullMonthsAcrossYearBoundary(t *testing.T) {
	d := cashflowData{
		Today:    "2026-02-10",
		Accounts: []cashflowAccount{cashflowMonthsAcct("a", "2025-11-01", "2025-11-02T00:00:00Z")},
	}
	want := []string{"2025-11", "2025-12", "2026-01"}
	if got := d.fullMonths(); !slices.Equal(got, want) {
		t.Fatalf("fullMonths() = %v, want %v", got, want)
	}
}

// Malformed input must not hang fullMonths: the loop only ends when the month string
// it walks reaches the end month, which a malformed month never does.
func TestCashflowFullMonthsMalformedInputReturns(t *testing.T) {
	tests := []struct {
		name  string
		today string
		acct  cashflowAccount
	}{
		{name: "garbage first date", today: cashflowMonthsToday, acct: cashflowMonthsAcct("a", "not-a-date", "2026-01-01T00:00:00Z")},
		{name: "invalid today", today: "bad", acct: cashflowMonthsAcct("a", "2026-01-01", "2026-01-01T00:00:00Z")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := cashflowData{Today: tt.today, Accounts: []cashflowAccount{tt.acct}}
			done := make(chan []string, 1)
			go func() { done <- d.fullMonths() }()
			select {
			case got := <-done:
				if len(got) != 0 {
					t.Fatalf("fullMonths() = %v, want empty", got)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("fullMonths() did not return")
			}
		})
	}
}

func TestCashflowLastDay(t *testing.T) {
	tests := []struct {
		month, want string
	}{
		{"2024-02", "2024-02-29"},
		{"2100-02", "2100-02-28"},
		{"2026-02", "2026-02-28"},
		{"2026-04", "2026-04-30"},
		{"2026-12", "2026-12-31"},
		{"bad", ""},
		{"2026-13", ""},
		{"", ""},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%q", tt.month), func(t *testing.T) {
			if got := cashflowLastDay(tt.month); got != tt.want {
				t.Fatalf("cashflowLastDay(%q) = %q, want %q", tt.month, got, tt.want)
			}
		})
	}
}

func TestCashflowAddMonths(t *testing.T) {
	tests := []struct {
		month string
		n     int
		want  string
	}{
		{"2026-01", 0, "2026-01"},
		{"2026-01", -1, "2025-12"},
		{"2026-12", 1, "2027-01"},
		{"2026-03", -3, "2025-12"},
		{"2025-12", 2, "2026-02"},
		{"2026-12", -12, "2025-12"},
		{"2026-01", 24, "2028-01"},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s%+d", tt.month, tt.n), func(t *testing.T) {
			if got := cashflowAddMonths(tt.month, tt.n); got != tt.want {
				t.Fatalf("cashflowAddMonths(%q, %d) = %q, want %q", tt.month, tt.n, got, tt.want)
			}
		})
	}
}

func FuzzCashflowAddMonthsRoundTrip(f *testing.F) {
	f.Add(2026, 1, 13)
	f.Add(1999, 12, -25)
	f.Fuzz(func(t *testing.T, year, month, n int) {
		year = 1900 + int(uint(year)%300)
		month = 1 + int(uint(month)%12)
		n %= 1200
		base := fmt.Sprintf("%04d-%02d", year, month)
		there := cashflowAddMonths(base, n)
		if back := cashflowAddMonths(there, -n); back != base {
			t.Fatalf("cashflowAddMonths(%q, %d) then %d = %q, want %q", base, n, -n, back, base)
		}
	})
}
