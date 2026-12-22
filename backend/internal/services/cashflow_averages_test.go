package services

import (
	"math"
	"slices"
	"testing"
)

// cashflowAvgFirstDate gives the first account date that leaves exactly k full months
// before the current month (2026-12) when used as the only account's start.
var cashflowAvgFirstDate = map[int]string{
	0: "2026-12-01",
	1: "2026-11-01",
	2: "2026-10-01",
	3: "2026-09-01",
	4: "2026-08-01",
	5: "2026-07-01",
	6: "2026-06-01",
	7: "2026-05-01",
}

// cashflowAvgSpending is the spending per month. The current month holds a large value
// so any leak into an average shows up.
var cashflowAvgSpending = map[string]int64{
	"2026-05": 1000,
	"2026-06": 100,
	"2026-07": 200,
	"2026-08": 300,
	"2026-09": 400,
	"2026-10": 500,
	"2026-11": 600,
	"2026-12": 90000,
}

const cashflowAvgDone = "2026-01-01T00:00:00Z"

func cashflowAvgData(firstDate, completeAt string) cashflowData {
	a := cashflowMonthsAcct("a", firstDate, cashflowAvgDone)
	a.HistoryCompleteAt = completeAt
	return cashflowData{Today: cashflowMonthsToday, Accounts: []cashflowAccount{a}}
}

func cashflowAvgSummaries(spending map[string]int64) map[string]cashflowMonthSummary {
	out := map[string]cashflowMonthSummary{}
	for m, v := range spending {
		s := newCashflowMonthSummary(m)
		s.SpendingCents = v
		out[m] = s
	}
	return out
}

func cashflowAvgPtr(v float64) *float64 { return &v }

func TestCashflowSpendingAveragesWindow(t *testing.T) {
	tests := []struct {
		k          int
		wantMonths []string
		wantAvg    *int64
	}{
		{k: 0, wantMonths: nil, wantAvg: nil},
		{k: 1, wantMonths: []string{"2026-11"}, wantAvg: cashflowAvgInt(600)},
		{k: 2, wantMonths: []string{"2026-10", "2026-11"}, wantAvg: cashflowAvgInt(550)},
		{k: 3, wantMonths: []string{"2026-09", "2026-10", "2026-11"}, wantAvg: cashflowAvgInt(500)},
		{k: 4, wantMonths: []string{"2026-08", "2026-09", "2026-10", "2026-11"}, wantAvg: cashflowAvgInt(450)},
		{k: 5, wantMonths: []string{"2026-07", "2026-08", "2026-09", "2026-10", "2026-11"}, wantAvg: cashflowAvgInt(400)},
		{k: 6, wantMonths: []string{"2026-06", "2026-07", "2026-08", "2026-09", "2026-10", "2026-11"}, wantAvg: cashflowAvgInt(350)},
		// The window caps at six months, so 2026-05 is left out.
		{k: 7, wantMonths: []string{"2026-06", "2026-07", "2026-08", "2026-09", "2026-10", "2026-11"}, wantAvg: cashflowAvgInt(350)},
	}
	for _, tt := range tests {
		t.Run(cashflowAvgFirstDate[tt.k], func(t *testing.T) {
			d := cashflowAvgData(cashflowAvgFirstDate[tt.k], cashflowAvgDone)
			got := d.spendingAverages(cashflowAvgSummaries(cashflowAvgSpending))
			if got.MonthsUsed != len(tt.wantMonths) {
				t.Fatalf("MonthsUsed = %d, want %d", got.MonthsUsed, len(tt.wantMonths))
			}
			if !slices.Equal(got.Months, tt.wantMonths) {
				t.Fatalf("Months = %v, want %v", got.Months, tt.wantMonths)
			}
			if (got.SpendingCents == nil) != (tt.wantAvg == nil) {
				t.Fatalf("SpendingCents nil = %v, want nil = %v", got.SpendingCents == nil, tt.wantAvg == nil)
			}
			if tt.wantAvg != nil && *got.SpendingCents != *tt.wantAvg {
				t.Fatalf("SpendingCents = %d, want %d", *got.SpendingCents, *tt.wantAvg)
			}
		})
	}
}

func cashflowAvgInt(v int64) *int64 { return &v }

func TestCashflowSpendingAveragesNonPositive(t *testing.T) {
	d := cashflowAvgData(cashflowAvgFirstDate[3], cashflowAvgDone)
	tests := []struct {
		name     string
		spending map[string]int64
		want     int64
	}{
		{name: "all refunds", spending: map[string]int64{"2026-09": -300, "2026-10": -300, "2026-11": -300}, want: -300},
		{name: "exactly zero", spending: map[string]int64{"2026-09": 100, "2026-10": -100, "2026-11": 0}, want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := d.spendingAverages(cashflowAvgSummaries(tt.spending))
			if got.SpendingCents == nil {
				t.Fatal("SpendingCents is nil, want a value")
			}
			if *got.SpendingCents != tt.want {
				t.Fatalf("SpendingCents = %d, want %d", *got.SpendingCents, tt.want)
			}
		})
	}
}

func TestCashflowSpendingAveragesMissingMonthCounts(t *testing.T) {
	d := cashflowAvgData(cashflowAvgFirstDate[3], cashflowAvgDone)
	// 2026-09 has no summary, so it counts as zero: (0 + 500 + 600) / 3 = 366.67 -> 367.
	spending := map[string]int64{"2026-10": 500, "2026-11": 600}
	got := d.spendingAverages(cashflowAvgSummaries(spending))
	if got.MonthsUsed != 3 || got.SpendingCents == nil || *got.SpendingCents != 367 {
		t.Fatalf("got MonthsUsed=%d avg=%v, want 3 and 367", got.MonthsUsed, got.SpendingCents)
	}
}

func TestCashflowSpendingAveragesCategories(t *testing.T) {
	d := cashflowAvgData(cashflowAvgFirstDate[3], cashflowAvgDone)
	summaries := map[string]cashflowMonthSummary{
		"2026-09": {Month: "2026-09", SpendingCents: 30, SpendingByCategory: map[string]int64{"Transport": 30}},
		"2026-10": {Month: "2026-10", SpendingCents: 100, SpendingByCategory: map[string]int64{"Food": 100}},
		"2026-11": {Month: "2026-11", SpendingCents: 250, SpendingByCategory: map[string]int64{"Food": 200, "Uncategorized": 50}},
	}
	got := d.spendingAverages(summaries)
	want := map[string]int64{
		"Food":          100, // 300 / 3
		"Transport":     10,  // 30 / 3
		"Uncategorized": 17,  // 50 / 3 = 16.67
	}
	if len(got.CategoryCents) != len(want) {
		t.Fatalf("CategoryCents = %v, want %v", got.CategoryCents, want)
	}
	for c, v := range want {
		if got.CategoryCents[c] != v {
			t.Errorf("CategoryCents[%q] = %d, want %d", c, got.CategoryCents[c], v)
		}
	}
}

func TestCashflowSpendingAveragesIgnoreHistoryCompleteAt(t *testing.T) {
	const first = "2026-06-01"
	done := cashflowSpendingAveragesOf(cashflowAvgData(first, cashflowAvgDone), cashflowAvgSpending)
	refetching := cashflowSpendingAveragesOf(cashflowAvgData(first, ""), cashflowAvgSpending)
	if !slices.Equal(done.Months, refetching.Months) || done.MonthsUsed != refetching.MonthsUsed {
		t.Fatalf("months changed during refetch: %v vs %v", done.Months, refetching.Months)
	}
	if *done.SpendingCents != *refetching.SpendingCents {
		t.Fatalf("average changed during refetch: %d vs %d", *done.SpendingCents, *refetching.SpendingCents)
	}
}

func cashflowSpendingAveragesOf(d cashflowData, spending map[string]int64) cashflowAverages {
	return d.spendingAverages(cashflowAvgSummaries(spending))
}

func TestCashflowRoundDiv(t *testing.T) {
	tests := []struct {
		sum, n, want int64
	}{
		{5, 2, 3},
		{-5, 2, -3},
		{4, 2, 2},
		{-4, 2, -2},
		{7, 3, 2},
		{-7, 3, -2},
		{-7, 2, -4},
		{1, 3, 0},
		{-1, 3, 0},
		{3, 6, 1},
		{-3, 6, -1},
		{0, 6, 0},
	}
	for _, tt := range tests {
		if got := cashflowRoundDiv(tt.sum, tt.n); got != tt.want {
			t.Errorf("cashflowRoundDiv(%d, %d) = %d, want %d", tt.sum, tt.n, got, tt.want)
		}
	}
}

// FuzzCashflowRoundDiv checks the rounding rule for any sum and positive divisor: the
// result is the nearest integer, and ties go away from zero.
func FuzzCashflowRoundDiv(f *testing.F) {
	f.Add(int64(5), int64(2))
	f.Add(int64(-5), int64(2))
	f.Add(int64(-7), int64(3))
	f.Fuzz(func(t *testing.T, sum, n int64) {
		if n <= 0 || n > 1<<30 || sum > 1<<50 || sum < -(1<<50) {
			t.Skip()
		}
		q := cashflowRoundDiv(sum, n)
		diff := q*n - sum
		if diff < 0 {
			diff = -diff
		}
		if 2*diff > n {
			t.Fatalf("cashflowRoundDiv(%d, %d) = %d is not nearest", sum, n, q)
		}
		if 2*diff == n && q != 0 && (q > 0) != (sum > 0) {
			t.Fatalf("cashflowRoundDiv(%d, %d) = %d rounds a tie toward zero", sum, n, q)
		}
	})
}

func TestCashflowCategoryDelta(t *testing.T) {
	tests := []struct {
		name       string
		value, avg int64
		wantFlag   cashflowFlag
		wantNew    bool
		wantPct    *float64
	}{
		{name: "exactly 25% above is none", value: 1250, avg: 1000, wantFlag: cashflowFlagNone, wantPct: cashflowAvgPtr(25)},
		{name: "one centavo over 25% is bad", value: 1251, avg: 1000, wantFlag: cashflowFlagBad, wantPct: cashflowAvgPtr(25.1)},
		{name: "exactly 10% below is none", value: 900, avg: 1000, wantFlag: cashflowFlagNone, wantPct: cashflowAvgPtr(-10)},
		{name: "one centavo under 10% is good", value: 899, avg: 1000, wantFlag: cashflowFlagGood, wantPct: cashflowAvgPtr(-10.1)},
		{name: "equal is none", value: 1000, avg: 1000, wantFlag: cashflowFlagNone, wantPct: cashflowAvgPtr(0)},
		{name: "zero base is new", value: 500, avg: 0, wantFlag: cashflowFlagNone, wantNew: true},
		{name: "zero base and zero value is new", value: 0, avg: 0, wantFlag: cashflowFlagNone, wantNew: true},
		// Negative averages (net refunds): the thresholds scale with |avg|.
		{name: "negative avg, spending fell 16.7% is good", value: -350, avg: -300, wantFlag: cashflowFlagGood, wantPct: cashflowAvgPtr(-100.0 / 6)},
		{name: "negative avg, small move is none", value: -280, avg: -300, wantFlag: cashflowFlagNone, wantPct: cashflowAvgPtr(2000.0 / 300)},
		{name: "negative avg, 25% of |avg| above is none", value: -225, avg: -300, wantFlag: cashflowFlagNone, wantPct: cashflowAvgPtr(25)},
		{name: "negative avg, one centavo past 25% is bad", value: -224, avg: -300, wantFlag: cashflowFlagBad, wantPct: cashflowAvgPtr(7600.0 / 300)},
		{name: "negative avg, 10% of |avg| below is none", value: -330, avg: -300, wantFlag: cashflowFlagNone, wantPct: cashflowAvgPtr(-10)},
		{name: "negative avg, one centavo past 10% is good", value: -331, avg: -300, wantFlag: cashflowFlagGood, wantPct: cashflowAvgPtr(-3100.0 / 300)},
		{name: "negative avg, refunds turned into spending is bad", value: 0, avg: -300, wantFlag: cashflowFlagBad, wantPct: cashflowAvgPtr(100)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := cashflowCategoryDelta(tt.value, tt.avg)
			if got.Flag != tt.wantFlag || got.IsNew != tt.wantNew {
				t.Fatalf("got flag=%q new=%v, want flag=%q new=%v", got.Flag, got.IsNew, tt.wantFlag, tt.wantNew)
			}
			if (got.Pct == nil) != (tt.wantPct == nil) {
				t.Fatalf("Pct nil = %v, want nil = %v", got.Pct == nil, tt.wantPct == nil)
			}
			if tt.wantPct != nil && math.Abs(*got.Pct-*tt.wantPct) > 1e-9 {
				t.Fatalf("Pct = %v, want %v", *got.Pct, *tt.wantPct)
			}
		})
	}
}

func TestCashflowBiggestIncreases(t *testing.T) {
	tests := []struct {
		name      string
		last, avg map[string]int64
		want      []cashflowIncrease
	}{
		{
			name: "top three by increase, decreases excluded",
			last: map[string]int64{"A": 500, "B": 300, "D": 200, "E": 100, "F": 50},
			avg:  map[string]int64{"A": 100, "B": 100, "E": 200},
			want: []cashflowIncrease{{"A", 400}, {"B", 200}, {"D", 200}},
		},
		{
			name: "ties break by category name",
			last: map[string]int64{"Zeta": 300, "Alpha": 300, "Mid": 300},
			avg:  map[string]int64{},
			want: []cashflowIncrease{{"Alpha", 300}, {"Mid", 300}, {"Zeta", 300}},
		},
		{
			name: "fewer than three increases",
			last: map[string]int64{"X": 10},
			avg:  map[string]int64{"X": 5, "Y": 1},
			want: []cashflowIncrease{{"X", 5}},
		},
		{
			name: "no increases",
			last: map[string]int64{"X": 10},
			avg:  map[string]int64{"X": 10},
			want: nil,
		},
		{
			name: "category absent last month with negative average is an increase",
			last: map[string]int64{},
			avg:  map[string]int64{"Refund": -200, "Food": 50},
			want: []cashflowIncrease{{"Refund", 200}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := cashflowBiggestIncreases(tt.last, tt.avg)
			if !slices.Equal(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCashflowSpendingAveragesSkipGapMonths(t *testing.T) {
	// The account starting 2026-06-15 makes 2026-06 partial, so the full months are
	// 03, 04, 05, 07, 08, 09, 10 and 11. The window keeps the last six of those.
	d := cashflowData{Today: cashflowMonthsToday, Accounts: []cashflowAccount{
		cashflowMonthsAcct("a", "2026-03-01", cashflowAvgDone),
		cashflowMonthsAcct("b", "2026-06-15", cashflowAvgDone),
	}}
	spending := map[string]int64{
		"2026-03": 1000000,
		"2026-04": 1000000,
		"2026-05": 100,
		"2026-06": 1000000,
		"2026-07": 200,
		"2026-08": 300,
		"2026-09": 400,
		"2026-10": 500,
		"2026-11": 600,
	}
	got := cashflowSpendingAveragesOf(d, spending)
	wantMonths := []string{"2026-05", "2026-07", "2026-08", "2026-09", "2026-10", "2026-11"}
	if !slices.Equal(got.Months, wantMonths) {
		t.Fatalf("Months = %v, want %v", got.Months, wantMonths)
	}
	if got.SpendingCents == nil || *got.SpendingCents != 350 {
		t.Fatalf("SpendingCents = %v, want 350", got.SpendingCents)
	}
}

func TestCashflowIncreasesFromAverages(t *testing.T) {
	d := cashflowAvgData(cashflowAvgFirstDate[3], cashflowAvgDone)
	summaries := map[string]cashflowMonthSummary{
		"2026-09": {Month: "2026-09", SpendingByCategory: map[string]int64{"Food": 100, "Refunds": -300}},
		"2026-10": {Month: "2026-10", SpendingByCategory: map[string]int64{"Food": 100, "Refunds": -300}},
		"2026-11": {Month: "2026-11", SpendingByCategory: map[string]int64{"Food": 400, "Refunds": 0, "Transport": 50}},
	}
	avg := d.spendingAverages(summaries)
	last := summaries["2026-11"].SpendingByCategory
	// Food: 400 - 200. Refunds: 0 - (-200), a rise because the refunds shrank. Transport: 50 - 17.
	want := []cashflowIncrease{{"Food", 200}, {"Refunds", 200}, {"Transport", 33}}
	if got := cashflowBiggestIncreases(last, avg.CategoryCents); !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
