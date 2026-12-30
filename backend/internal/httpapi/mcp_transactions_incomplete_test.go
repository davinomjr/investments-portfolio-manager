package httpapi

import (
	"slices"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/cashflowfake"
)

const mcpTxIncompleteNote = "The data for these past months is incomplete, so their rows and totals may be missing money: "

// mcpTxIncomplete returns the months the note names, with its runs written out.
func mcpTxIncomplete(t *testing.T, page mcpTxPage) []string {
	t.Helper()
	var out []string
	for _, note := range page.Notes {
		list, ok := strings.CutPrefix(note, mcpTxIncompleteNote)
		if !ok {
			continue
		}
		if out != nil {
			t.Fatalf("two notes: %q", page.Notes)
		}
		for _, run := range strings.Split(strings.TrimSuffix(list, "."), ", ") {
			first, last, isRange := strings.Cut(run, " to ")
			if !isRange {
				last = first
			}
			start, err := time.Parse("2006-01", first)
			if err != nil {
				t.Fatalf("note %q: %v", note, err)
			}
			for m := start; m.Format("2006-01") <= last; m = m.AddDate(0, 1, 0) {
				out = append(out, m.Format("2006-01"))
			}
		}
	}
	return out
}

func TestMCPTransactionsNamesIncompleteMonths(t *testing.T) {
	h, cfg := mcpScenarioHandler(t, cashflowfake.ScenarioPartialAccounts)
	call := mcpTxClient(t, h)
	today, err := cashflowfake.ParseToday("")
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	first := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	month := func(back int) string { return first.AddDate(0, -back, 0).Format("2006-01") }
	day := func(back, d int) string { return first.AddDate(0, -back, d-1).Format(time.DateOnly) }
	named := func(args map[string]any) []string {
		t.Helper()
		_, page := call(args)
		return mcpTxIncomplete(t, page)
	}

	// Every stored past month, each decided by asking for it alone and checked against the page's flag.
	full := map[string]bool{}
	for _, v := range mcpList(mcpSummaryPage(t, h, cfg)["months"]) {
		m := mcpObject(v)
		full[m["month"].(string)] = m["full"].(bool)
	}
	stored := mcpTxValidMonths(call)
	var want []string
	for m := stored[0]; m < month(0); {
		alone := named(map[string]any{"month": m})
		if isFull, onPage := full[m]; onPage && isFull != (alone == nil) {
			t.Errorf("%s: full %v, note names %q", m, isFull, alone)
		}
		if alone != nil && !slices.Equal(alone, []string{m}) {
			t.Errorf("%s: note names %q", m, alone)
		}
		want = append(want, alone...)
		next, err := time.Parse("2006-01", m)
		if err != nil {
			t.Fatalf("month %q: %v", m, err)
		}
		m = next.AddDate(0, 1, 0).Format("2006-01")
	}
	// The added account starts on the tenth, three months back.
	if !slices.Contains(want, month(3)) || slices.Contains(want, month(2)) || slices.Contains(want, month(1)) {
		t.Fatalf("incomplete months = %q", want)
	}
	upTo := func(last string) []string {
		return slices.DeleteFunc(slices.Clone(want), func(m string) bool { return m > last })
	}

	tests := []struct {
		name string
		args map[string]any
		want []string
	}{
		{"no period", nil, want},
		{"incomplete month", map[string]any{"month": month(3)}, []string{month(3)}},
		{"full month", map[string]any{"month": month(1)}, nil},
		{"current month", map[string]any{"month": month(0)}, nil},
		{"range inside it", map[string]any{"from": day(3, 12), "to": day(3, 13)}, []string{month(3)}},
		{"range starting on its last day", map[string]any{"from": day(2, 0), "to": day(1, 5)}, []string{month(3)}},
		{"range ending on its first day", map[string]any{"from": day(3, 1), "to": day(3, 1)}, []string{month(3)}},
		{"range after it", map[string]any{"from": day(2, 1), "to": day(0, 1)}, nil},
		{"open start", map[string]any{"to": day(3, 1)}, upTo(month(3))},
		{"open start before it", map[string]any{"to": day(3, 0)}, upTo(month(4))},
		{"open end", map[string]any{"from": day(3, 28)}, []string{month(3)}},
		{"open end after it", map[string]any{"from": day(2, 1)}, nil},
	}
	for _, tt := range tests {
		if got := named(tt.args); !slices.Equal(got, tt.want) {
			t.Errorf("%s %v: names %q, want %q", tt.name, tt.args, got, tt.want)
		}
	}
}

func TestMCPTransactionsIncompleteNoteOnEveryPage(t *testing.T) {
	h, _, _ := mcpTxSeed(t)
	call := mcpTxClient(t, h)
	_, first := call(nil)
	want := mcpTxIncomplete(t, first)
	if want == nil || first.Next == "" {
		t.Fatalf("notes %q, next %q: want the note and a second page", first.Notes, first.Next)
	}
	_, second := call(map[string]any{"next": first.Next})
	if got := mcpTxIncomplete(t, second); len(second.Sections) == 0 || !slices.Equal(got, want) {
		t.Errorf("second page names %q, want %q", got, want)
	}
}
