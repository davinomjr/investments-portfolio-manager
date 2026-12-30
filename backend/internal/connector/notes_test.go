package connector

import (
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/models"
)

const (
	wantPartial  = "The current month is partial: it stops today, so compare it only with the same part of earlier months."
	wantMoves    = "Moves between own accounts are neither income nor spending."
	wantNegative = "A negative category means money came back; it is not spending."
	wantBills    = "A card bill may already contain installments; do not add them to the future installments again."
	wantInvested = "Invested amounts are unreliable: moves to and from liquidity may be counted as investments."
	wantUnknown  = "The cash flow summary has a setup gap that is not described here; check the app's cash flow page."
)

func strPtr(s string) *string { return &s }

func TestMCPSyncNotes(t *testing.T) {
	tests := []struct {
		name   string
		status models.CashflowStatus
		want   []string
	}{
		{name: "healthy gives none", status: models.CashflowStatus{}, want: nil},
		{
			name:   "failed with date",
			status: models.CashflowStatus{Failed: true, DataStopsAt: strPtr("2026-12-20")},
			want:   []string{"The last sync failed. The data stops at 20 Dec 2026 (Brazil time) and may be incomplete."},
		},
		{
			name:   "stale with date",
			status: models.CashflowStatus{Stale: true, DataStopsAt: strPtr("2026-12-20")},
			want:   []string{"The data is stale. It stops at 20 Dec 2026 (Brazil time)."},
		},
		{
			name:   "running with date",
			status: models.CashflowStatus{Syncing: true, DataStopsAt: strPtr("2026-12-20")},
			want:   []string{"A sync is running. The data stops at 20 Dec 2026 (Brazil time) and may change."},
		},
		{
			name:   "unhealthy counts items",
			status: models.CashflowStatus{UnhealthyItems: []models.CashflowUnhealthyItem{{Name: "a"}, {Name: "b"}, {Name: "c"}}},
			want:   []string{"3 connection(s) need attention; their data may be incomplete."},
		},
		{
			name:   "missing date says unknown",
			status: models.CashflowStatus{Stale: true},
			want:   []string{"The data is stale. It stops at an unknown date."},
		},
		{
			name:   "unparseable date says unknown",
			status: models.CashflowStatus{Stale: true, DataStopsAt: strPtr("yesterday")},
			want:   []string{"The data is stale. It stops at an unknown date."},
		},
		{
			name:   "last day of the year is shown as the Brazil day it is",
			status: models.CashflowStatus{Stale: true, DataStopsAt: strPtr("2026-12-31")},
			want:   []string{"The data is stale. It stops at 31 Dec 2026 (Brazil time)."},
		},
		{
			name:   "instant form is refused, not converted",
			status: models.CashflowStatus{Stale: true, DataStopsAt: strPtr("2026-12-29T02:30:00Z")},
			want:   []string{"The data is stale. It stops at an unknown date."},
		},
		{
			name: "several states give one note each, in order",
			status: models.CashflowStatus{
				Failed: true, Stale: true, Syncing: true, DataStopsAt: strPtr("2026-12-20"),
				UnhealthyItems: []models.CashflowUnhealthyItem{{Name: "a"}},
			},
			want: []string{
				"The last sync failed. The data stops at 20 Dec 2026 (Brazil time) and may be incomplete.",
				"The data is stale. It stops at 20 Dec 2026 (Brazil time).",
				"A sync is running. The data stops at 20 Dec 2026 (Brazil time) and may change.",
				"1 connection(s) need attention; their data may be incomplete.",
			},
		},
		{
			name: "app messages never come out",
			status: models.CashflowStatus{
				Failed:         true,
				LastTerminal:   &models.CashflowLastTerminal{Detail: "markerEcho"},
				UnhealthyItems: []models.CashflowUnhealthyItem{{Name: "markerFoxtrot", Reason: "markerGolf"}},
			},
			want: []string{
				"The last sync failed. The data stops at an unknown date and may be incomplete.",
				"1 connection(s) need attention; their data may be incomplete.",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := syncNotes(tt.status)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("syncNotes() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMCPWarningNoteFixedText(t *testing.T) {
	tests := []struct {
		code models.CashflowWarningCode
		want string
	}{
		{models.CashflowWarningSalarySourceMissing, "Salary income is not classified, so income may be understated and spending may look lower than it was."},
		{models.CashflowWarningProviderSourceIncomplete, "The settings that recognise one income source are incomplete, so its income is not classified."},
		{models.CashflowWarningMarketplaceSourceMissing, "Marketplace income is not classified, so income may be understated and spending may look lower than it was."},
		{models.CashflowWarningConnectedSourceMissing, "The settings that recognise money from the owner's connected accounts are missing, so some transfers may be classified wrongly."},
		{models.CashflowWarningLiquidityMarkersMissing, "No liquidity markers are set, so liquidity moves may be counted as investments."},
		{models.CashflowWarningForeignAccountHeldOut, "A connection with an account in another currency is left out of every figure, including its accounts in reais."},
		{models.CashflowWarningProviderNotListed, "The provider account is set up but its connection is inactive, so none of its rows are counted."},
		{models.CashflowWarningProviderNotReady, "A connected account is not ready yet, so none of its figures are counted."},
		{models.CashflowWarningReserveMissing, "No emergency reserve is set, so reserve figures are missing."},
		{models.CashflowWarningLiquidityTickerMissing, "Some configured liquidity tickers are missing from the latest position snapshot, so the liquidity balance leaves them out."},
		{models.CashflowWarningCreditsWithoutSource, "No recent bank credit has a source class, so income may be understated and spending may look lower than it was."},
		{models.CashflowWarningAccountNeverCompleted, "An account has no completed history yet, so its figures may be partial; a first fetch still in progress looks the same."},
		{models.CashflowWarningUnparsedDates, "Some rows have dates that cannot be read, so they are left out of every month."},
		{models.CashflowWarningRuleSkipped, "A stored description rule is not applied, so the rows it would decide keep their other categories."},
		{models.CashflowWarningProviderRSUStale, "No provider stock grant row has matched the RSU rules for 100 days or more, so the RSU figure may be out of date."},
		{models.CashflowWarningProviderRateMissing, "Dollar rows from the provider account lack an exchange rate, so they are excluded from all totals."},
		{models.CashflowWarningProviderConversionOpen, "A conversion to reais from the provider account has no matching bank credit within 5 days."},
		{models.CashflowWarningProviderDoubleCount, "A manual kind on a provider bank row can count its money twice."},
		{"a_new_code", wantUnknown},
	}
	for _, tt := range tests {
		t.Run(string(tt.code), func(t *testing.T) {
			if got := warningNote(tt.code); got != tt.want {
				t.Fatalf("warningNote(%q) = %q, want %q", tt.code, got, tt.want)
			}
		})
	}
}

// TestMCPWarningNotesCoverEveryCode reads the constants from the source, so a new code without a note fails.
func TestMCPWarningNotesCoverEveryCode(t *testing.T) {
	src, err := os.ReadFile("../models/cashflow.go")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(CashflowWarning\w+)\s+CashflowWarningCode = "([a-z_]+)"`)
	matches := re.FindAllStringSubmatch(string(src), -1)
	if len(matches) < 18 {
		t.Fatalf("found %d CashflowWarning constants, want at least 18", len(matches))
	}
	for _, m := range matches {
		code := models.CashflowWarningCode(m[2])
		if _, ok := warningTexts[code]; !ok {
			t.Errorf("%s (%q) has no note", m[1], m[2])
		}
	}
	if len(warningTexts) != len(matches) {
		t.Errorf("warningTexts has %d entries, source has %d constants", len(warningTexts), len(matches))
	}
}

func TestMCPWarningNotesDistinctAndNoMarkers(t *testing.T) {
	tests := []struct {
		name string
		ws   []models.CashflowWarning
		want []string
	}{
		{name: "none", ws: nil, want: nil},
		{
			name: "same code twice gives one note",
			ws: []models.CashflowWarning{
				{Code: models.CashflowWarningReserveMissing, Message: "markerAlpha"},
				{Code: models.CashflowWarningReserveMissing, Message: "markerBravo", Count: intPtr(4)},
			},
			want: []string{"No emergency reserve is set, so reserve figures are missing."},
		},
		{
			name: "messages and counts never come out",
			ws: []models.CashflowWarning{
				{Code: models.CashflowWarningUnparsedDates, Message: "markerCharlie", Count: intPtr(7)},
				{Code: models.CashflowWarningRuleSkipped, Message: "markerDelta rule text"},
			},
			want: []string{
				"Some rows have dates that cannot be read, so they are left out of every month.",
				"A stored description rule is not applied, so the rows it would decide keep their other categories.",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := warningNotes(tt.ws)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("warningNotes() = %q, want %q", got, tt.want)
			}
			for _, n := range got {
				if strings.Contains(n, "marker") {
					t.Fatalf("note %q carries an app message", n)
				}
			}
		})
	}
}

func TestMCPSummaryNotes(t *testing.T) {
	fixed := []string{wantPartial, wantMoves}
	withNegative := models.CashflowCategories{Categories: []models.CashflowCategoryTrend{
		{Category: "food", Months: []models.CashflowCategoryMonth{{Month: "2026-11", Cents: 500}, {Month: "2026-12", Cents: -200}}},
	}}
	tests := []struct {
		name    string
		summary models.CashflowSummary
		want    []string
	}{
		{name: "healthy has only the partial-month and moves notes", summary: models.CashflowSummary{}, want: fixed},
		{
			name:    "all positive categories give no negative note",
			summary: models.CashflowSummary{Categories: models.CashflowCategories{Categories: []models.CashflowCategoryTrend{{Category: "food", Months: []models.CashflowCategoryMonth{{Cents: 0}}}}}},
			want:    fixed,
		},
		{
			name:    "a negative month adds the negative note",
			summary: models.CashflowSummary{Categories: withNegative},
			want:    append(append([]string{}, fixed...), wantNegative),
		},
		{
			name:    "a category negative this month adds the negative note",
			summary: models.CashflowSummary{ThisMonth: models.CashflowThisMonth{Categories: []models.CashflowThisMonthCategory{{Category: "food", CurrentCents: -200}}}},
			want:    append(append([]string{}, fixed...), wantNegative),
		},
		{
			name:    "bills add the installment note",
			summary: models.CashflowSummary{Bills: []models.CashflowBill{{BillID: "b1"}}},
			want:    append(append([]string{}, fixed...), wantBills),
		},
		{
			name:    "invested unreliable adds its note before the sync notes",
			summary: models.CashflowSummary{InvestedUnreliable: true, Status: models.CashflowStatus{Failed: true, DataStopsAt: strPtr("2026-12-20")}},
			want: append(append([]string{}, fixed...), wantInvested,
				"The last sync failed. The data stops at 20 Dec 2026 (Brazil time) and may be incomplete."),
		},
		{
			name: "warnings come last",
			summary: models.CashflowSummary{
				Warnings: []models.CashflowWarning{{Code: models.CashflowWarningReserveMissing}},
			},
			want: append(append([]string{}, fixed...), "No emergency reserve is set, so reserve figures are missing."),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := summaryNotes(tt.summary)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("summaryNotes() = %q, want %q", got, tt.want)
			}
		})
	}
}

func intPtr(i int) *int { return &i }
