package services

import (
	"slices"
	"testing"

	"investments-portfolio-manager/backend/internal/models"
)

// History starts on the first of January, and two later accounts start inside March and May.
func TestConnectorIncompleteMonths(t *testing.T) {
	account := func(first string) cashflowAccount {
		return cashflowAccount{FirstDate: first, HistoryFirstCompleteAt: "2026-06-01T00:00:00Z"}
	}
	d := cashflowData{Today: "2026-06-15",
		Accounts: []cashflowAccount{account("2026-01-01"), account("2026-03-10"), account("2026-05-02")}}
	stored := []string{"2026-01", "2026-03", "2026-06", "2026-07"}
	tests := []struct {
		name   string
		f      models.TransactionFilter
		stored []string
		want   []string
	}{
		{"incomplete month", models.TransactionFilter{Month: "2026-03"}, stored, []string{"2026-03"}},
		{"full month", models.TransactionFilter{Month: "2026-04"}, stored, nil},
		{"current month", models.TransactionFilter{Month: "2026-06"}, stored, nil},
		{"future month", models.TransactionFilter{Month: "2026-07"}, stored, nil},
		{"before history", models.TransactionFilter{Month: "2025-12"}, stored, []string{"2025-12"}},
		{"no period", models.TransactionFilter{}, stored, []string{"2026-03", "2026-05"}},
		{"nothing stored", models.TransactionFilter{}, nil, nil},
		{"from the last day", models.TransactionFilter{From: "2026-03-31"}, stored, []string{"2026-03", "2026-05"}},
		{"from the day after", models.TransactionFilter{From: "2026-04-01"}, stored, []string{"2026-05"}},
		{"from this month", models.TransactionFilter{From: "2026-06-01"}, stored, nil},
		{"to the first day", models.TransactionFilter{To: "2026-03-01"}, stored, []string{"2026-03"}},
		{"to the day before", models.TransactionFilter{To: "2026-02-28"}, stored, nil},
		{"to the future", models.TransactionFilter{To: "2026-12-31"}, stored, []string{"2026-03", "2026-05"}},
		{"to before history", models.TransactionFilter{To: "2025-11-30"}, stored, []string{"2025-11"}},
		{"part of two months", models.TransactionFilter{From: "2026-03-15", To: "2026-05-01"}, stored, []string{"2026-03", "2026-05"}},
		{"full months only", models.TransactionFilter{From: "2026-04-01", To: "2026-04-30"}, stored, nil},
		{"from before history", models.TransactionFilter{From: "2025-11-20", To: "2026-01-31"}, stored, []string{"2025-11", "2025-12"}},
	}
	for _, tt := range tests {
		if got := d.connectorIncompleteMonths(tt.f, tt.stored); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}
