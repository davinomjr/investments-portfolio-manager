package connector

import "testing"

func TestMonthRuns(t *testing.T) {
	tests := []struct {
		months []string
		want   string
	}{
		{[]string{"2026-03"}, "2026-03"},
		{[]string{"2026-03", "2026-05"}, "2026-03, 2026-05"},
		{[]string{"2025-11", "2025-12", "2026-01"}, "2025-11 to 2026-01"},
		{[]string{"2025-12", "2026-01", "2026-04", "2026-06", "2026-07"}, "2025-12 to 2026-01, 2026-04, 2026-06 to 2026-07"},
	}
	for _, tt := range tests {
		if got := monthRuns(tt.months); got != tt.want {
			t.Errorf("%q: %q, want %q", tt.months, got, tt.want)
		}
	}
}
