package connector

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"math/rand"
	"strings"
	"testing"
)

const (
	wantNoteStartAgain = "the data changed since the earlier page, so no rows are sent; start again without next"
	wantNoteLive       = "figures that move by themselves changed since the earlier page; these rows are of one moment, so start again without next for a fresh set"
)

type pageView struct {
	Sections []struct {
		Name string           `json:"name"`
		Rows []map[string]any `json:"rows"`
	} `json:"sections"`
	Totals        map[string]any `json:"totals"`
	Notes         []string       `json:"notes"`
	Next          string         `json:"next"`
	DataChanged   bool           `json:"data_changed"`
	PricesChanged bool           `json:"prices_changed"`
	Note          string         `json:"note"`
}

func decodePage(t *testing.T, text string) pageView {
	t.Helper()
	var v pageView
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatalf("page is not JSON: %v", err)
	}
	return v
}

func idsOf(v pageView) []string {
	var ids []string
	for _, s := range v.Sections {
		for _, r := range s.Rows {
			ids = append(ids, r["id"].(string))
		}
	}
	return ids
}

// sizedRows makes one row per size, each with a filler text of that many characters.
func sizedRows(sizes []int) []row {
	rows := make([]row, len(sizes))
	for i, n := range sizes {
		rows[i] = row{section: "items", fields: map[string]any{
			"id":   fmt.Sprintf("row-%05d", i),
			"text": strings.Repeat("a", n),
		}}
	}
	return rows
}

// readAll reads every page to the end and returns the ids in the order received.
func readAll(t *testing.T, args map[string]any, rows []row) []string {
	t.Helper()
	var ids []string
	next := ""
	for i := 0; i < 100_000; i++ {
		text, err := pageRows(args, header{}, rows, next)
		if err != nil {
			t.Fatalf("page: %v", err)
		}
		if len(text) >= maxResultChars {
			t.Fatalf("page is %d characters, want under %d", len(text), maxResultChars)
		}
		v := decodePage(t, text)
		if v.DataChanged || v.PricesChanged {
			t.Fatalf("unchanged data reported as changed: %+v", v)
		}
		ids = append(ids, idsOf(v)...)
		if v.Next == "" {
			return ids
		}
		next = v.Next
	}
	t.Fatal("paging did not end")
	return nil
}

func TestMCPPagingReadsToTheEnd(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	sizes := make([]int, 400)
	for i := range sizes {
		sizes[i] = rng.Intn(1500)
	}
	rows := sizedRows(sizes)
	want := make([]string, len(rows))
	for i, r := range rows {
		want[i] = r.fields["id"].(string)
	}
	got := readAll(t, map[string]any{"month": "2026-01"}, rows)
	if len(got) != len(want) {
		t.Fatalf("got %d rows, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("row %d is %q, want %q", i, got[i], want[i])
		}
	}
}

func TestMCPPagingCutsAtRowsNotCharacters(t *testing.T) {
	rows := sizedRows([]int{50_000, 50_000, 10})
	first, err := pageRows(nil, header{}, rows, "")
	if err != nil {
		t.Fatalf("first page: %v", err)
	}
	v := decodePage(t, first)
	if v.Next == "" {
		t.Fatal("first page has no next, want the page cut before the second big row")
	}
	if got := idsOf(v); len(got) != 1 || got[0] != "row-00000" {
		t.Fatalf("first page rows = %v, want [row-00000]", got)
	}
}

func TestMCPPageAtLimitBoundary(t *testing.T) {
	base := func(rows []row) int {
		text, err := pageRows(nil, header{}, rows, "")
		if err != nil {
			t.Fatalf("measure: %v", err)
		}
		return len(text)
	}
	zero := sizedRows([]int{0})
	fill := 99_999 - base(zero)
	text, err := pageRows(nil, header{}, sizedRows([]int{fill}), "")
	if err != nil {
		t.Fatalf("99,999 characters refused: %v", err)
	}
	if len(text) != 99_999 {
		t.Fatalf("text is %d characters, want 99,999", len(text))
	}
	if v := decodePage(t, text); v.Next != "" {
		t.Fatalf("complete page has next %q", v.Next)
	}

	tooLong := sizedRows([]int{100_001 - base(zero)})
	if _, err := pageRows(nil, header{}, tooLong, ""); !errors.Is(err, errTooLong) {
		t.Fatalf("100,001 characters: err = %v, want errTooLong", err)
	}
}

func TestMCPPageCutBeforeLimitIsNotSent(t *testing.T) {
	two0 := sizedRows([]int{50_000, 0})
	pad := 100_001 - base2(t, two0)
	rows := sizedRows([]int{50_000, pad})
	first, err := pageRows(nil, header{}, rows, "")
	if err != nil {
		t.Fatalf("first page: %v", err)
	}
	if len(first) >= 100_000 {
		t.Fatalf("first page is %d characters", len(first))
	}
	v := decodePage(t, first)
	if got := idsOf(v); len(got) != 1 {
		t.Fatalf("first page rows = %v, want only the first row", got)
	}
	if v.Next == "" {
		t.Fatal("first page has no next")
	}
	second, err := pageRows(nil, header{}, rows, v.Next)
	if err != nil {
		t.Fatalf("second page: %v", err)
	}
	if got := idsOf(decodePage(t, second)); len(got) != 1 || got[0] != "row-00001" {
		t.Fatalf("second page rows = %v, want [row-00001]", got)
	}
}

func base2(t *testing.T, rows []row) int {
	t.Helper()
	text, err := pageRows(nil, header{}, rows, "")
	if err != nil {
		t.Fatalf("measure: %v", err)
	}
	return len(text)
}

// changedRows returns a copy of rows with change applied to the copy's fields.
func changedRows(rows []row, change func([]row)) []row {
	out := make([]row, len(rows))
	for i, r := range rows {
		f := make(map[string]any, len(r.fields))
		for k, v := range r.fields {
			f[k] = v
		}
		out[i] = row{section: r.section, fields: f, live: r.live}
	}
	if change != nil {
		change(out)
	}
	return out
}

func TestMCPChangesBetweenPagesAreReported(t *testing.T) {
	args := map[string]any{"month": "2026-01"}
	base := []row{
		{section: "items", fields: map[string]any{"id": "a", "amount": reais(150), "flag": true}},
		{section: "items", fields: map[string]any{"id": "b", "amount": reais(-5), "flag": false}},
		{section: "items", fields: map[string]any{"id": "c", "amount": reais(0), "flag": false, "text": strings.Repeat("a", 60_000)}},
		{section: "items", fields: map[string]any{"id": "d", "amount": reais(1), "flag": true, "text": strings.Repeat("a", 60_000)}},
	}
	first, err := pageRows(args, header{}, base, "")
	if err != nil {
		t.Fatalf("first page: %v", err)
	}
	next := decodePage(t, first).Next
	if next == "" {
		t.Fatal("first page has no next")
	}

	tests := []struct {
		name string
		rows []row
		args map[string]any
	}{
		{"row added", append(changedRows(base, nil), row{section: "items", fields: map[string]any{"id": "d"}}), args},
		{"row removed", base[1:], args},
		{"rows swapped", changedRows(base, func(r []row) { r[0], r[1] = r[1], r[0] }), args},
		{"id changed", changedRows(base, func(r []row) { r[1].fields["id"] = "x" }), args},
		{"amount changed", changedRows(base, func(r []row) { r[1].fields["amount"] = reais(7) }), args},
		{"flag changed", changedRows(base, func(r []row) { r[0].fields["flag"] = false }), args},
		{"section changed", changedRows(base, func(r []row) { r[2].section = "other" }), args},
		{"next used with other arguments", base, map[string]any{"month": "2026-02"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text, err := pageRows(tt.args, header{}, tt.rows, next)
			if err != nil {
				t.Fatalf("page: %v", err)
			}
			v := decodePage(t, text)
			if !v.DataChanged || len(v.Sections) != 0 || v.Next != "" {
				t.Errorf("got %+v, want data_changed with no rows and no next", v)
			}
			if v.Note != wantNoteStartAgain {
				t.Errorf("note = %q, want %q", v.Note, wantNoteStartAgain)
			}
		})
	}
}

func TestMCPHeaderCountsTowardLimit(t *testing.T) {
	head := header{Totals: map[string]any{"count": 2}, Notes: []string{strings.Repeat("n", 90_000)}}
	rows := sizedRows([]int{5_000, 5_000})
	text, err := pageRows(nil, head, rows, "")
	if err != nil {
		t.Fatalf("first page: %v", err)
	}
	if len(text) >= maxResultChars {
		t.Fatalf("page is %d characters, want under %d", len(text), maxResultChars)
	}
	v := decodePage(t, text)
	if got := idsOf(v); len(got) != 1 || got[0] != "row-00000" {
		t.Fatalf("rows = %v, want [row-00000]: the header should leave room for one row only", got)
	}
	if v.Next == "" {
		t.Fatal("no next, want the second row on another page")
	}
	if len(v.Notes) != 1 || len(v.Notes[0]) != 90_000 {
		t.Errorf("notes not repeated on the page")
	}
	if v.Totals["count"] != float64(2) {
		t.Errorf("totals = %v, want count 2", v.Totals)
	}
}

func TestMCPPagingIgnoresNextInArgs(t *testing.T) {
	rows := sizedRows([]int{60_000, 60_000, 60_000})
	next := ""
	var ids []string
	for i := 0; i < 10; i++ {
		// The handler's arguments carry the cursor it was given, as a parsed next value would.
		args := map[string]any{"month": "2026-01", "next": next}
		text, err := pageRows(args, header{}, rows, next)
		if err != nil {
			t.Fatalf("page: %v", err)
		}
		v := decodePage(t, text)
		if v.DataChanged {
			t.Fatalf("unchanged data reported as changed on page %d", i+1)
		}
		ids = append(ids, idsOf(v)...)
		if v.Next == "" {
			break
		}
		next = v.Next
	}
	if len(ids) != 3 {
		t.Fatalf("read %v, want all three rows", ids)
	}
}

func TestMCPLiveFieldChangeReturnsRowsWithOwnNote(t *testing.T) {
	mk := func(price int64) []row {
		return []row{
			{section: "items", fields: map[string]any{"id": "a", "name": "x", "price": reais(price)}, live: []string{"price"}},
			{section: "items", fields: map[string]any{"id": "b", "name": "y", "price": reais(100)}, live: []string{"price"}},
		}
	}
	first, err := pageRows(nil, header{}, mk(100), "")
	if err != nil {
		t.Fatalf("first page: %v", err)
	}
	if v := decodePage(t, first); v.Next != "" {
		t.Fatalf("complete page has next %q", v.Next)
	}

	cut := sizedRows([]int{60_000, 60_000})
	for i := range cut {
		cut[i].live = []string{"price"}
		cut[i].fields["price"] = reais(100)
	}
	page1, err := pageRows(nil, header{}, cut, "")
	if err != nil {
		t.Fatalf("cut first page: %v", err)
	}
	next := decodePage(t, page1).Next
	if next == "" {
		t.Fatal("cut page has no next")
	}
	moved := changedRows(cut, func(r []row) { r[1].fields["price"] = reais(101) })
	text, err := pageRows(nil, header{}, moved, next)
	if err != nil {
		t.Fatalf("page after live change: %v", err)
	}
	v := decodePage(t, text)
	if !v.PricesChanged || v.DataChanged {
		t.Fatalf("flags prices_changed=%v data_changed=%v, want prices only", v.PricesChanged, v.DataChanged)
	}
	if v.Note != wantNoteLive {
		t.Errorf("note = %q, want %q", v.Note, wantNoteLive)
	}
	if got := idsOf(v); len(got) != 1 || got[0] != "row-00001" {
		t.Errorf("rows = %v, want [row-00001]", got)
	}
	if v.Next != "" {
		t.Errorf("next = %q after the last row, want none", v.Next)
	}
}

func TestMCPReaisFromCentavos(t *testing.T) {
	tests := []struct {
		name  string
		cents int64
		want  string
	}{
		{"zero", 0, "0.00"},
		{"five centavos", 5, "0.05"},
		{"minus five centavos", -5, "-0.05"},
		{"one real", 100, "1.00"},
		{"largest integer", math.MaxInt64, "92233720368547758.07"},
		{"smallest integer", math.MinInt64, "-92233720368547758.08"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := string(reais(tt.cents)); got != tt.want {
				t.Errorf("reais(%d) = %s, want %s", tt.cents, got, tt.want)
			}
		})
	}
}

func FuzzMCPReais(f *testing.F) {
	f.Add(int64(0))
	f.Add(int64(-5))
	f.Add(int64(math.MaxInt64))
	f.Fuzz(func(t *testing.T, cents int64) {
		s := string(reais(cents))
		_, frac, ok := strings.Cut(s, ".")
		if !ok || len(frac) != 2 {
			t.Fatalf("reais(%d) = %s, want exactly two decimals", cents, s)
		}
		got, ok := new(big.Rat).SetString(s)
		if !ok || got.Cmp(big.NewRat(cents, 100)) != 0 {
			t.Fatalf("reais(%d) = %s, which is not %d centavos", cents, s, cents)
		}
	})
}

func FuzzMCPPageRows(f *testing.F) {
	f.Add([]byte{0, 1, 200, 255})
	f.Add([]byte{255, 255, 255, 255, 255, 255})
	f.Fuzz(func(t *testing.T, data []byte) {
		// Each page re-fingerprints every row, so long inputs make one run take seconds.
		if len(data) > 32 {
			data = data[:32]
		}
		sizes := make([]int, len(data))
		want := make([]string, len(data))
		for i, b := range data {
			sizes[i] = int(b) * 200
			want[i] = fmt.Sprintf("row-%05d", i)
		}
		got := readAll(t, nil, sizedRows(sizes))
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("rows read = %d, want %d in order", len(got), len(want))
		}
	})
}
