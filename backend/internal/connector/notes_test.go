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
	wantInvested = "Invested amounts are unreliable: the cost or value of some positions is missing."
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
			name:   "instant just after UTC midnight is the previous day in Brazil",
			status: models.CashflowStatus{Stale: true, DataStopsAt: strPtr("2026-12-29T02:30:00Z")},
			want:   []string{"The data is stale. It stops at 28 Dec 2026 23:30 (Brazil time)."},
		},
		{
			name:   "instant after noon UTC keeps its day",
			status: models.CashflowStatus{Stale: true, DataStopsAt: strPtr("2026-12-29T15:00:00Z")},
			want:   []string{"The data is stale. It stops at 29 Dec 2026 12:00 (Brazil time)."},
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
				LastTerminal:   &models.CashflowLastTerminal{Detail: "MARKER-DETAIL"},
				UnhealthyItems: []models.CashflowUnhealthyItem{{Name: "MARKER-NAME", Reason: "MARKER-REASON"}},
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
		name string
		code models.CashflowWarningCode
		want string
	}{
		{"salary", models.CashflowWarningSalarySourceMissing, "No salary source is set, so income may be understated."},
		{"credits", models.CashflowWarningCreditsWithoutSource, "Some recent credits have no source, so income may be understated."},
		{"double count", models.CashflowWarningProviderDoubleCount, "A transaction may be counted twice across sources."},
		{"unknown code gets general note", "a_new_code", wantUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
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
				{Code: models.CashflowWarningReserveMissing, Message: "MARKER-1"},
				{Code: models.CashflowWarningReserveMissing, Message: "MARKER-2", Count: intPtr(4)},
			},
			want: []string{"No reserve is set, so the reserve figure is missing."},
		},
		{
			name: "messages and counts never come out",
			ws: []models.CashflowWarning{
				{Code: models.CashflowWarningUnparsedDates, Message: "MARKER-3", Count: intPtr(7)},
				{Code: models.CashflowWarningRuleSkipped, Message: "MARKER-4 rule text"},
			},
			want: []string{
				"Some rows have dates that could not be read, so they are left out of months.",
				"A description rule was skipped, so some rows keep their earlier category.",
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
				if strings.Contains(n, "MARKER") {
					t.Fatalf("note %q carries an app message", n)
				}
			}
		})
	}
}

func TestMCPSummaryNotes(t *testing.T) {
	fixed := []string{wantPartial, wantMoves, wantNegative, wantBills}
	tests := []struct {
		name    string
		summary models.CashflowSummary
		want    []string
	}{
		{name: "healthy has only fixed notes", summary: models.CashflowSummary{}, want: fixed},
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
			want: append(append([]string{}, fixed...), "No reserve is set, so the reserve figure is missing."),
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
