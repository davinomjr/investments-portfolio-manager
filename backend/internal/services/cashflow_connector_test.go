package services

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/models"
)

// Hand-worked values. Today is 2026-12-21, so the reviewed month is 2026-11 unless the
// history leaves it out. Spending for 2026-11 is huge so any leak into an average shows.
var connectorReviewSpending = map[string]int64{
	"2026-04": 9000,
	"2026-05": 1000,
	"2026-06": 100,
	"2026-07": 200,
	"2026-08": 300,
	"2026-09": 400,
	"2026-10": 500,
	"2026-11": 90000,
}

func connectorReviewSummaries(spending map[string]int64) map[string]cashflowMonthSummary {
	out := map[string]cashflowMonthSummary{}
	for m, v := range spending {
		out[m] = cashflowMonthSummary{Month: m, SpendingCents: v}
	}
	return out
}

func connectorInt(v int64) *int64 { return &v }

func TestConnectorReviewAverageWindow(t *testing.T) {
	tests := []struct {
		name       string
		firstDate  string
		spending   map[string]int64
		wantNil    bool
		wantOnly   bool
		wantMonths []string
		wantTotal  int64
	}{
		{name: "no full month is nil", firstDate: "2026-12-01", wantNil: true},
		{name: "one full month names it with null average", firstDate: "2026-11-01", wantOnly: true},
		{name: "two earlier months", firstDate: "2026-09-01", wantMonths: []string{"2026-09", "2026-10"}, wantTotal: 450},
		{name: "six earlier months", firstDate: "2026-05-01", wantMonths: []string{"2026-05", "2026-06", "2026-07", "2026-08", "2026-09", "2026-10"}, wantTotal: 417},
		{name: "seven earlier months caps at six", firstDate: "2026-04-01", wantMonths: []string{"2026-05", "2026-06", "2026-07", "2026-08", "2026-09", "2026-10"}, wantTotal: 417},
		{
			// 2026-07 has no summary, so it counts as zero: (1000+100+0+300+400+500)/6 = 383.33 -> 383.
			name:       "gap month counts as zero",
			firstDate:  "2026-05-01",
			spending:   map[string]int64{"2026-05": 1000, "2026-06": 100, "2026-08": 300, "2026-09": 400, "2026-10": 500, "2026-11": 90000},
			wantMonths: []string{"2026-05", "2026-06", "2026-07", "2026-08", "2026-09", "2026-10"},
			wantTotal:  383,
		},
		{
			// (-300 + -301) / 2 = -300.5, rounded away from zero to -301.
			name:       "negative months round away from zero",
			firstDate:  "2026-09-01",
			spending:   map[string]int64{"2026-09": -300, "2026-10": -301, "2026-11": 90000},
			wantMonths: []string{"2026-09", "2026-10"},
			wantTotal:  -301,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spending := tt.spending
			if spending == nil {
				spending = connectorReviewSpending
			}
			d := cashflowData{Today: cashflowMonthsToday, Accounts: []cashflowAccount{cashflowMonthsAcct("a", tt.firstDate, cashflowAvgDone)}}
			got := d.reviewAverage(connectorReviewSummaries(spending))
			if tt.wantNil {
				if got != nil {
					t.Fatalf("reviewAverage = %+v, want nil", got)
				}
				return
			}
			if got == nil {
				t.Fatal("reviewAverage is nil, want a value")
			}
			if got.ReviewedMonth != "2026-11" || !got.IsPreviousMonth {
				t.Fatalf("reviewed = %q previous = %v, want 2026-11 and true", got.ReviewedMonth, got.IsPreviousMonth)
			}
			if tt.wantOnly {
				if got.TotalCents != nil || len(got.MonthsAveraged) != 0 || len(got.CategoriesCents) != 0 {
					t.Fatalf("one full month: total %v months %v categories %v, want null, none, none", got.TotalCents, got.MonthsAveraged, got.CategoriesCents)
				}
				return
			}
			if !slices.Equal(got.MonthsAveraged, tt.wantMonths) {
				t.Fatalf("MonthsAveraged = %v, want %v", got.MonthsAveraged, tt.wantMonths)
			}
			if got.TotalCents == nil || *got.TotalCents != tt.wantTotal {
				t.Fatalf("TotalCents = %v, want %d", got.TotalCents, tt.wantTotal)
			}
		})
	}
}

func TestConnectorReviewAverageNotPreviousMonth(t *testing.T) {
	// The second account starts mid-November, so November is not full and the reviewed month is October.
	// Average of 2026-05..2026-09: (1000+100+200+300+400)/5 = 400.
	d := cashflowData{Today: cashflowMonthsToday, Accounts: []cashflowAccount{
		cashflowMonthsAcct("a", "2026-05-01", cashflowAvgDone),
		cashflowMonthsAcct("b", "2026-11-15", cashflowAvgDone),
	}}
	got := d.reviewAverage(connectorReviewSummaries(connectorReviewSpending))
	if got == nil {
		t.Fatal("reviewAverage is nil, want a value")
	}
	if got.ReviewedMonth != "2026-10" || got.IsPreviousMonth {
		t.Fatalf("reviewed = %q previous = %v, want 2026-10 and false", got.ReviewedMonth, got.IsPreviousMonth)
	}
	if got.TotalCents == nil || *got.TotalCents != 400 {
		t.Fatalf("TotalCents = %v, want 400", got.TotalCents)
	}
	if !slices.Equal(got.MonthsAveraged, []string{"2026-05", "2026-06", "2026-07", "2026-08", "2026-09"}) {
		t.Fatalf("MonthsAveraged = %v", got.MonthsAveraged)
	}
}

func TestConnectorReviewAverageCategories(t *testing.T) {
	summaries := map[string]cashflowMonthSummary{
		"2026-05": {Month: "2026-05", SpendingCents: 1000, SpendingByCategory: map[string]int64{"Food": 600, "Transport": 400}},
		"2026-06": {Month: "2026-06", SpendingCents: 100, SpendingByCategory: map[string]int64{"Food": 100}},
		"2026-07": {Month: "2026-07", SpendingCents: 200, SpendingByCategory: map[string]int64{"Food": 200}},
		"2026-08": {Month: "2026-08", SpendingCents: 300, SpendingByCategory: map[string]int64{"Food": 300}},
		"2026-09": {Month: "2026-09", SpendingCents: 400, SpendingByCategory: map[string]int64{"Food": 200, "Transport": 200}},
		"2026-10": {Month: "2026-10", SpendingCents: 500, SpendingByCategory: map[string]int64{"Transport": 500}},
		"2026-11": {Month: "2026-11", SpendingCents: 90000, SpendingByCategory: map[string]int64{"Lazer": 90000}},
	}
	d := cashflowData{Today: cashflowMonthsToday, Accounts: []cashflowAccount{cashflowMonthsAcct("a", "2026-05-01", cashflowAvgDone)}}
	got := d.reviewAverage(summaries)
	if got == nil {
		t.Fatal("reviewAverage is nil, want a value")
	}
	// Food 1400/6 = 233.33 -> 233. Transport 1100/6 = 183.33 -> 183. Lazer is only in the reviewed month, so it is 0.
	want := map[string]int64{"Food": 233, "Transport": 183, "Lazer": 0}
	if len(got.CategoriesCents) != len(want) {
		t.Fatalf("CategoriesCents = %v, want %v", got.CategoriesCents, want)
	}
	for c, v := range want {
		if got.CategoriesCents[c] != v {
			t.Errorf("CategoriesCents[%q] = %d, want %d", c, got.CategoriesCents[c], v)
		}
	}
}

func TestConnectorReviewAverageYearBoundary(t *testing.T) {
	// Reviewed month is January 2027. Averaged: 2026-07..2026-12 = 2100/6 = 350.
	d := cashflowData{Today: "2027-02-05", Accounts: []cashflowAccount{cashflowMonthsAcct("a", "2026-07-01", cashflowAvgDone)}}
	spending := map[string]int64{
		"2026-07": 100, "2026-08": 200, "2026-09": 300, "2026-10": 400, "2026-11": 500, "2026-12": 600,
		"2027-01": 90000,
	}
	got := d.reviewAverage(connectorReviewSummaries(spending))
	if got == nil {
		t.Fatal("reviewAverage is nil, want a value")
	}
	if got.ReviewedMonth != "2027-01" || !got.IsPreviousMonth {
		t.Fatalf("reviewed = %q previous = %v, want 2027-01 and true", got.ReviewedMonth, got.IsPreviousMonth)
	}
	wantMonths := []string{"2026-07", "2026-08", "2026-09", "2026-10", "2026-11", "2026-12"}
	if !slices.Equal(got.MonthsAveraged, wantMonths) {
		t.Fatalf("MonthsAveraged = %v, want %v", got.MonthsAveraged, wantMonths)
	}
	if got.TotalCents == nil || *got.TotalCents != 350 {
		t.Fatalf("TotalCents = %v, want 350", got.TotalCents)
	}
}

func TestConnectorAccountLabels(t *testing.T) {
	d := cashflowData{Accounts: []cashflowAccount{
		{ID: "a", Name: "Nubank 12345678"},
		{ID: "b", Name: "Nubank"},
		{ID: "c", Name: "Nubank"},
	}}
	first := cashflowAccountLabels(d)
	second := cashflowAccountLabels(d)
	if !slices.Equal(first, second) {
		t.Fatalf("labels changed between calls: %v then %v", first, second)
	}
	seen := map[string]bool{}
	for _, l := range first {
		if strings.Contains(l.Label, "12345678") {
			t.Errorf("label %q keeps a digit run", l.Label)
		}
		if seen[l.Label] {
			t.Errorf("label %q is shared by two accounts", l.Label)
		}
		seen[l.Label] = true
	}
	if len(first) != 3 {
		t.Fatalf("got %d labels, want 3", len(first))
	}
}

func TestConnectorAccountLabelsSameNameOrderIndependent(t *testing.T) {
	forward := cashflowData{Accounts: []cashflowAccount{
		{ID: "acc-1", Name: "Nubank"},
		{ID: "acc-2", Name: "Nubank"},
	}}
	reversed := cashflowData{Accounts: []cashflowAccount{
		{ID: "acc-2", Name: "Nubank"},
		{ID: "acc-1", Name: "Nubank"},
	}}
	byID := func(labels []models.AccountLabel) map[string]string {
		out := map[string]string{}
		for _, l := range labels {
			out[l.ID] = l.Label
		}
		return out
	}
	want := byID(cashflowAccountLabels(forward))
	got := byID(cashflowAccountLabels(reversed))
	for id, label := range want {
		if got[id] != label {
			t.Errorf("label of %s = %q after reordering, want %q", id, got[id], label)
		}
	}
	if want["acc-1"] == want["acc-2"] {
		t.Fatalf("same-name accounts share label %q", want["acc-1"])
	}
}

func TestConnectorCashflowTakesOneSnapshot(t *testing.T) {
	svc, _ := cashflowSnapshotService(t)
	snapshots := 0
	svc.cashflowSnapshotHook = func() { snapshots++ }
	if _, err := svc.Cashflow(context.Background()); err != nil {
		t.Fatalf("Cashflow: %v", err)
	}
	if snapshots != 1 {
		t.Fatalf("Cashflow took %d snapshots, want 1", snapshots)
	}
}

// TestConnectorCashflowSeededValues uses the page fixture: Sep 150, Oct 230 and Nov 150 of
// spending in reais (groceries and transport only), so the expected values are in centavos.
func TestConnectorCashflowSeededValues(t *testing.T) {
	svc := cfSumFixture(t)
	if _, err := svc.DB.ExecContext(context.Background(), `UPDATE accounts SET name = ? WHERE id = ?`, "Banco Exemplo", cashflowLoadBankID); err != nil {
		t.Fatalf("name account: %v", err)
	}
	got, err := svc.Cashflow(context.Background())
	if err != nil {
		t.Fatalf("Cashflow: %v", err)
	}
	// Review: reviewed 2026-11, averaged Sep and Oct. Total (15000+23000)/2 = 19000.
	// Groceries (10000+20000)/2 = 15000, Transport (5000+3000)/2 = 4000.
	r := got.ReviewAverage
	if r == nil {
		t.Fatal("ReviewAverage is nil, want a value")
	}
	if r.ReviewedMonth != "2026-11" || !r.IsPreviousMonth {
		t.Errorf("reviewed = %q previous = %v, want 2026-11 and true", r.ReviewedMonth, r.IsPreviousMonth)
	}
	if !slices.Equal(r.MonthsAveraged, []string{"2026-09", "2026-10"}) {
		t.Errorf("MonthsAveraged = %v, want [2026-09 2026-10]", r.MonthsAveraged)
	}
	if r.TotalCents == nil || *r.TotalCents != 19000 {
		t.Errorf("TotalCents = %v, want 19000", r.TotalCents)
	}
	wantCats := map[string]int64{cfSumGroceries: 15000, cfSumTransport: 4000}
	if !maps.Equal(r.CategoriesCents, wantCats) {
		t.Errorf("CategoriesCents = %v, want %v", r.CategoriesCents, wantCats)
	}
	// Page average over Sep, Oct, Nov: (15000+23000+15000)/3 = 17666.67 -> 17667.
	if got.Summary.Outputs.AverageMonthlySpendingCents == nil || *got.Summary.Outputs.AverageMonthlySpendingCents != 17667 {
		t.Errorf("page average = %v, want 17667", got.Summary.Outputs.AverageMonthlySpendingCents)
	}
	if got.Summary.Outputs.MonthsUsed != 3 {
		t.Errorf("page MonthsUsed = %d, want 3", got.Summary.Outputs.MonthsUsed)
	}
	wantLabels := []models.AccountLabel{{ID: cashflowLoadBankID, Label: "Banco Exemplo"}}
	if !slices.Equal(got.AccountLabels, wantLabels) {
		t.Errorf("AccountLabels = %v, want %v", got.AccountLabels, wantLabels)
	}
	page, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	wantJSON, _ := json.Marshal(page)
	gotJSON, _ := json.Marshal(got.Summary)
	if string(wantJSON) != string(gotJSON) {
		t.Error("Cashflow.Summary differs from CashflowSummary for the same data")
	}
}
