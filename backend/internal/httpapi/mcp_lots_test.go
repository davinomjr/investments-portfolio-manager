package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	lotsNoteMissing  = "Some deposits may be missing from the list: a fixed income or Tesouro position has no deposit that counts for it, or its deposits don't add up to it."
	lotsNoteOutdated = "Fixed income and Tesouro deposits may be out of date, and the list of deposits may be incomplete."
	lotsNoteFailed   = "The last Pluggy investment sync failed."
	lotsNoteStale    = "The Pluggy investment data is stale."

	lotsActive   = "active"
	lotsNoDue    = "active_no_due_date"
	lotsGone     = "reported_as_withdrawn_by_bank"
	lotsOther    = "other_status"
	lotsNotSeen  = "not_in_latest_sync"
	lotsItem     = "fake-item-bank"
	lotsDueSoon  = 60 * 24 * time.Hour
	lotsInsert   = `INSERT INTO fixed_income_lots(id, item_id, position_ticker, name, issuer, due_date, amount_original, amount, balance, status, synced_at) VALUES(?, ?, ?, ?, 'Fake Bank', '', ?, ?, ?, 'ACTIVE', ?)`
	lotsPosition = `INSERT INTO positions(user_id, asset_id, quantity, avg_price, avg_price_manual, source, last_updated, hidden)
		VALUES(1, ` + posTickerID + `, 1, ?, ?, 'pluggy', ?, 0)`
	lotsJob         = `INSERT INTO import_jobs(source, status, detail, created_at, updated_at) VALUES('pluggy', ?, 'fake', ?, ?)`
	lotsStampAll    = `UPDATE fixed_income_lots SET synced_at = ?`
	lotsStampJobs   = `UPDATE import_jobs SET created_at = ?, updated_at = ? WHERE source = 'pluggy'`
	lotsNoPositions = `DELETE FROM positions`
	lotsNoLots      = `DELETE FROM fixed_income_lots`
	lotsAsset       = `INSERT INTO assets(ticker, asset_type, currency) VALUES(?, ?, 'BRL')`
	lotsLatestSync  = `SELECT MAX(synced_at) FROM fixed_income_lots`
	lotsNewBalance  = `UPDATE fixed_income_lots SET balance = 2 WHERE name = 'Many 0899'`
)

// Every stored id that must never be in a result.
var lotsIDQueries = []string{`SELECT id FROM fixed_income_lots`, `SELECT item_id FROM fixed_income_lots`,
	`SELECT item_id FROM accounts`, `SELECT id FROM accounts`}

type lotsResult struct {
	text     string
	sections map[string][]map[string]any
	rows     []map[string]any
	notes    []string
	outdated bool
	next     string
	changed  bool
}

func lotsRead(s *posSite, args map[string]any) lotsResult {
	s.t.Helper()
	res, err := s.client.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_fixed_income_lots", Arguments: args})
	if err != nil {
		s.t.Fatalf("call: %v", err)
	}
	var text string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			text += tc.Text
		}
	}
	if res.IsError {
		s.t.Fatalf("tool error: %s", text)
	}
	var page struct {
		Sync *struct {
			Outdated bool `json:"deposits_may_be_outdated"`
		} `json:"investment_sync"`
		Notes    []string `json:"notes"`
		Sections []struct {
			Name string           `json:"name"`
			Rows []map[string]any `json:"rows"`
		} `json:"sections"`
		Next    string `json:"next"`
		Changed bool   `json:"data_changed"`
	}
	if err := json.Unmarshal([]byte(text), &page); err != nil {
		s.t.Fatalf("decode: %v", err)
	}
	out := lotsResult{text: text, sections: map[string][]map[string]any{}, notes: page.Notes, next: page.Next, changed: page.Changed}
	if page.Sync != nil {
		out.outdated = page.Sync.Outdated
	} else if !page.Changed {
		s.t.Fatalf("no sync state: %s", text)
	}
	for _, sec := range page.Sections {
		out.sections[sec.Name] = append(out.sections[sec.Name], sec.Rows...)
		out.rows = append(out.rows, sec.Rows...)
	}
	return out
}

// lotsKeys names each row of a section by product and amount applied, sorted.
func lotsKeys(rows []map[string]any) []string {
	var keys []string
	for _, r := range rows {
		keys = append(keys, fmt.Sprintf("%v %v", r["product"], r["amount_applied"]))
	}
	slices.Sort(keys)
	return keys
}

// The fake data holds every group and case, and deposits that must not count stay out of the list
// or of the active ones: unconfigured (700), skipped by the sync (900) and finished (1100).
func TestMCPLotsGroups(t *testing.T) {
	got := lotsRead(posStart(t, posDatabase(t), posPrices{}), nil)
	want := map[string][]string{
		lotsActive: {"CDBFAKEBANK 3000", "CDBFAKEBANK 5000", "CDBFAKEMIXED 1000", "CDBFAKENOORIGINAL <nil>",
			"TDIPCA2035 3000", "TDIPCA2035 4000.55"},
		lotsNoDue:   {"LCIFAKEBANK 1200"},
		lotsGone:    {"CDBFAKEREDEEMED 400"},
		lotsOther:   {"CDBFAKEREDEEMED 250"},
		lotsNotSeen: {"CDBFAKEBANK 1100"},
	}
	for name, keys := range want {
		if g := lotsKeys(got.sections[name]); !slices.Equal(g, keys) {
			t.Errorf("%s = %q, want %q", name, g, keys)
		}
	}
	if len(got.sections) != len(want) || strings.Contains(got.text, `"totals"`) {
		t.Errorf("want %d sections and no totals: %s", len(want), got.text)
	}

	now := time.Now().In(time.FixedZone("BRT", -3*60*60))
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if !slices.ContainsFunc(got.sections[lotsActive], func(r map[string]any) bool {
		due, ok := r["due_date"].(string)
		day, err := time.Parse(time.DateOnly, due)
		return ok && err == nil && day.After(today) && !day.After(today.Add(lotsDueSoon))
	}) {
		t.Errorf("no active deposit due within 60 days: %v", got.sections[lotsActive])
	}
	for _, r := range got.sections[lotsNoDue] {
		if due, ok := r["due_date"]; !ok || due != nil {
			t.Errorf("due date = %v, want null", due)
		}
	}
	for name, status := range map[string]string{lotsGone: "reported_withdrawn_by_bank", lotsOther: "other"} {
		for _, r := range got.sections[name] {
			if r["status"] != status {
				t.Errorf("%s status = %v, want %s", name, r["status"], status)
			}
		}
	}
	for _, stored := range []string{"TOTAL_WITHDRAWAL", "PENDING", "ACTIVE"} {
		if strings.Contains(got.text, stored) {
			t.Errorf("the stored status %s was sent", stored)
		}
	}
}

// Lots a completed sync did not store give the outdated note in place of the missing one, and a
// failed or old sync gives its own.
func TestMCPLotsSyncNotes(t *testing.T) {
	d := posDatabase(t)
	s := posStart(t, d, posPrices{})
	stamp := func(ago time.Duration) string { return time.Now().UTC().Add(-ago).Format(time.RFC3339) }
	check := func(step string, outdated, failed, stale bool) {
		t.Helper()
		got := lotsRead(s, nil)
		has := func(prefix string) bool {
			return slices.ContainsFunc(got.notes, func(n string) bool { return strings.HasPrefix(n, prefix) })
		}
		if len(got.rows) == 0 || got.outdated != outdated || has(lotsNoteOutdated) != outdated ||
			has(lotsNoteFailed) != failed || has(lotsNoteStale) != stale {
			t.Errorf("%s: %d rows, outdated %v, notes %q", step, len(got.rows), got.outdated, got.notes)
		}
		// The scenario's mixed position is missing a deposit, which only shows while the lots are current.
		if has(lotsNoteMissing) == outdated {
			t.Errorf("%s: notes = %q", step, got.notes)
		}
	}
	check("as built", false, false, false)

	posExec(t, d, lotsStampAll, stamp(time.Hour))
	posExec(t, d, lotsJob, "completed", stamp(0), stamp(0))
	check("lots not stored", true, false, false)

	posLeaveOut(t, d)
	check("healthy sync", false, false, false)

	posExec(t, d, lotsJob, "failed", stamp(0), stamp(0))
	check("failed sync", false, true, false)

	posExec(t, d, lotsStampJobs, stamp(72*time.Hour), stamp(72*time.Hour))
	check("stale sync", false, true, true)
}

func TestMCPLotsMissingDepositsNote(t *testing.T) {
	type position struct {
		ticker, assetType string
		avg               float64
		typed             bool
	}
	type lot struct {
		ticker   string
		original any
		balance  float64
	}
	cdb := position{ticker: "OWNCDB", assetType: "fixed_income", avg: 100}
	bond := position{ticker: "OWNTD", assetType: "government_bond", avg: 100}
	mixed := position{ticker: "OWNCDB", assetType: "fixed_income", avg: 150}
	typed := position{ticker: "OWNCDB", assetType: "fixed_income", avg: 150, typed: true}
	cdbLot, bondLot := lot{"OWNCDB", 100.0, 110}, lot{"OWNTD", 100.0, 110}
	noOriginal := lot{"OWNCDB", nil, 100}
	tests := []struct {
		name      string
		positions []position
		lots      []lot
		want      bool
	}{
		{"healthy", []position{cdb, bond}, []lot{cdbLot, bondLot}, false},
		{"mixed position", []position{mixed}, []lot{cdbLot}, true},
		{"fixed income with no counted lot", []position{cdb, bond}, []lot{bondLot}, true},
		{"tesouro with no counted lot", []position{cdb, bond}, []lot{cdbLot}, true},
		{"typed average with its lots", []position{typed}, []lot{cdbLot}, false},
		{"typed average with no lot", []position{typed, bond}, []lot{bondLot}, true},
		{"a lot with no original amount", []position{cdb}, []lot{noOriginal}, false},
		{"only an unknown amount, one missing", []position{mixed}, []lot{noOriginal}, true},
		{"known and unknown, one missing", []position{{ticker: "OWNCDB", assetType: "fixed_income", avg: 9200}},
			[]lot{cdbLot, noOriginal}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Only the rows below are stored: the scenario's own are removed.
			d := posDatabase(t)
			posExec(t, d, lotsNoPositions)
			posExec(t, d, lotsNoLots)
			at := time.Now().UTC().Format(time.RFC3339)
			for _, p := range tt.positions {
				posExec(t, d, lotsAsset, p.ticker, p.assetType)
				var manual any
				if p.typed {
					manual = p.avg
				}
				posExec(t, d, lotsPosition, p.ticker, p.avg, manual, at)
			}
			for i, l := range tt.lots {
				posExec(t, d, lotsInsert, fmt.Sprintf("own-lot-%d", i), lotsItem, l.ticker, l.ticker, l.original, l.balance, l.balance, at)
			}
			got := lotsRead(posStart(t, d, posPrices{}), nil)
			if len(got.rows) != len(tt.lots) || got.outdated {
				t.Fatalf("%d rows, outdated %v, want the %d inserted", len(got.rows), got.outdated, len(tt.lots))
			}
			if slices.Contains(got.notes, lotsNoteMissing) != tt.want {
				t.Errorf("notes = %q, want the missing note %v", got.notes, tt.want)
			}
		})
	}
}

// lotsMany adds enough deposits to the latest sync for several pages.
func lotsMany(t *testing.T, d *sql.DB, n int) {
	t.Helper()
	var at string
	if err := d.QueryRow(lotsLatestSync).Scan(&at); err != nil {
		t.Fatalf("latest sync: %v", err)
	}
	for i := range n {
		posExec(t, d, lotsInsert, fmt.Sprintf("secret-lot-%04d", i), lotsItem, "CDBFAKEBANK", fmt.Sprintf("Many %04d", i), 1.0, 1.0, 1.0, at)
	}
}

func TestMCPLotsReadsToTheEndWithNoIDs(t *testing.T) {
	const n = 900
	d := posDatabase(t)
	s := posStart(t, d, posPrices{})
	fake := len(lotsRead(s, nil).rows)
	lotsMany(t, d, n)

	var ids []string
	for _, query := range lotsIDQueries {
		rows, err := d.Query(query)
		if err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		before := len(ids)
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatalf("%s: %v", query, err)
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil || len(ids) == before {
			t.Fatalf("%s: no ids (%v)", query, err)
		}
		rows.Close()
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)

	seen := map[string]int{}
	args := map[string]any{}
	total, pages := 0, 0
	for pages < n {
		got := lotsRead(s, args)
		pages++
		if len(got.text) >= 100_000 || len(got.rows) == 0 {
			t.Fatalf("page %d: %d characters, %d rows", pages, len(got.text), len(got.rows))
		}
		for _, id := range ids {
			if strings.Contains(got.text, id) {
				t.Fatalf("page %d holds the id %s", pages, id)
			}
		}
		for _, r := range got.rows {
			total++
			if name, _ := r["product"].(string); strings.HasPrefix(name, "Many ") {
				seen[name]++
			}
		}
		if got.next == "" {
			break
		}
		args["next"] = got.next
	}
	if pages < 2 || total != n+fake || len(seen) != n {
		t.Errorf("pages %d, %d rows, %d added ones, want %d and %d", pages, total, len(seen), n+fake, n)
	}
	for name, times := range seen {
		if times != 1 {
			t.Errorf("%s was read %d times", name, times)
		}
	}
}

func TestMCPLotsChangedBetweenPages(t *testing.T) {
	d := posDatabase(t)
	lotsMany(t, d, 900)
	s := posStart(t, d, posPrices{})
	next := lotsRead(s, nil).next
	if next == "" {
		t.Fatal("first page has no next")
	}
	posExec(t, d, lotsNewBalance)
	got := lotsRead(s, map[string]any{"next": next})
	if !got.changed || len(got.rows) != 0 {
		t.Errorf("changed %v, %d rows", got.changed, len(got.rows))
	}
}
