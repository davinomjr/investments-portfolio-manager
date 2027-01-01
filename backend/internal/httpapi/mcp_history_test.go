package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"investments-portfolio-manager/backend/internal/cashflowfake"
	"investments-portfolio-manager/backend/internal/db"
)

const (
	histNoteNotReturn = "Value also changes with deposits and withdrawals, so growth is not return."
	histNoteQuality   = "Read every value with care: any point may count a position at its cost when its price was missing, or use an old price or the estimated dollar rate, or still count a position that was already sold."
	histNoteEmpty     = "No portfolio value is stored for any day in this date range."

	histUnpriced = "FAKEGONE3"
	histPriced   = "FAKELIQ"
	histNamed    = "CDBFAKEREDEEMED"
	histName     = "Fake Redeemed Deposit"

	histSnapshot = `INSERT OR IGNORE INTO position_snapshots(snapshot_date, ticker, asset_type, currency, quantity, avg_price,
		cost_basis_brl, market_value_brl, quote_status, captured_at) VALUES(?, ?, ?, 'BRL', 1, 1, 1, ?, 'live', ?)`
)

var histBRT = time.FixedZone("BRT", -3*60*60)

// histDay is a day in Brazil, counted back from today.
func histDay(daysAgo int) string {
	return time.Now().In(histBRT).AddDate(0, 0, -daysAgo).Format(time.DateOnly)
}

// histDatabase is a private copy of the history scenario, with a third removed position that
// has a name and sits between the other two in both ticker and value order.
func histDatabase(t *testing.T) *sql.DB {
	t.Helper()
	today, err := cashflowfake.ParseToday("")
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	path := filepath.Join(t.TempDir(), "history.db")
	mcpBuildFake(t, path, today)
	d, err := db.OpenSQLite(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	if err := cashflowfake.Apply(context.Background(), d, cashflowfake.ScenarioHistory, today); err != nil {
		t.Fatalf("apply: %v", err)
	}
	posExec(t, d, `INSERT INTO asset_metadata(asset_id, company_name, last_updated) VALUES(`+posTickerID+`, ?, ?)`,
		histNamed, histName, time.Now().UTC().Format(time.RFC3339))
	posExec(t, d, histSnapshot, histDay(5), histNamed, "fixed_income", 400.125, time.Now().UTC().Format(time.RFC3339))
	return d
}

type histResult struct {
	whole           map[string]any
	points, removed []map[string]any
	notes           []string
	next            string
}

// call runs the tool once. Every result must be under the size limit and hold only these fields.
func (s *posSite) histCall(args map[string]any) histResult {
	s.t.Helper()
	res, err := s.client.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_portfolio_history", Arguments: args})
	if err != nil {
		s.t.Fatalf("call: %v", err)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if res.IsError || len(text) >= 100_000 {
		s.t.Fatalf("failed %v, %d characters: %.500s", res.IsError, len(text), text)
	}
	out := histResult{}
	if err := json.Unmarshal([]byte(text), &out.whole); err != nil {
		s.t.Fatalf("decode: %v", err)
	}
	only := func(where string, got map[string]any, allowed ...string) {
		s.t.Helper()
		for key := range got {
			if !slices.Contains(allowed, key) {
				s.t.Errorf("%s has the field %q", where, key)
			}
		}
	}
	only("result", out.whole, "currency", "period", "investment_sync", "notes", "sections", "next", "data_changed", "note")
	for _, section := range mcpList(out.whole["sections"]) {
		name := mcpObject(section)["name"]
		for _, item := range mcpList(mcpObject(section)["rows"]) {
			row := mcpObject(item)
			switch name {
			case "points":
				only("a point", row, "date", "value_brl", "by_asset_type")
				out.points = append(out.points, row)
			case "removed_positions":
				only("a removed position", row, "ticker", "name", "asset_type", "currency", "quantity", "value_brl", "last_seen")
				out.removed = append(out.removed, row)
			default:
				s.t.Fatalf("unknown section %v", name)
			}
		}
	}
	out.notes = posNotes(out.whole)
	out.next, _ = out.whole["next"].(string)
	return out
}

// read follows next to the end. Every page must carry both notes, written out here.
func (s *posSite) histRead(args map[string]any, extra ...string) (all histResult, pages int) {
	s.t.Helper()
	args = maps.Clone(args)
	if args == nil {
		args = map[string]any{}
	}
	want := append([]string{histNoteNotReturn, histNoteQuality}, extra...)
	for pages < 20 {
		got := s.histCall(args)
		pages++
		if !slices.Equal(got.notes, want) {
			s.t.Errorf("%v page %d notes = %q, want %q", args, pages, got.notes, want)
		}
		all.points = append(all.points, got.points...)
		all.removed = append(all.removed, got.removed...)
		if got.next == "" {
			return all, pages
		}
		args["next"] = got.next
	}
	s.t.Fatal("the pages do not end")
	return all, pages
}

// histPage reads one of the site's lists, which must not be empty.
func (s *posSite) histPage(route, field string) []map[string]any {
	s.t.Helper()
	body := s.request(http.MethodGet, route, "", http.StatusOK)
	var out []map[string]any
	if field == "" {
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			s.t.Fatalf("%s: %v", route, err)
		}
	} else {
		var whole map[string]any
		if err := json.Unmarshal([]byte(body), &whole); err != nil {
			s.t.Fatalf("%s: %v", route, err)
		}
		for _, item := range mcpList(whole[field]) {
			out = append(out, mcpObject(item))
		}
	}
	if len(out) == 0 {
		s.t.Fatalf("%s is empty", route)
	}
	return out
}

// histSamePoints compares points with the page's, whose cost is the one figure left out.
func histSamePoints(t *testing.T, got, page []map[string]any) {
	t.Helper()
	if len(got) != len(page) {
		t.Fatalf("%d points, the page has %d", len(got), len(page))
	}
	for i, p := range page {
		byType := mcpObject(got[i]["by_asset_type"])
		pageTypes := mcpObject(p["by_asset_type"])
		same := got[i]["date"] == p["date"] && got[i]["value_brl"] == posCents(p["market_value_brl"].(float64)) &&
			len(byType) == len(pageTypes)
		for assetType, value := range pageTypes {
			same = same && byType[assetType] == posCents(value.(float64))
		}
		if !same {
			t.Errorf("point %v, page %v", got[i], p)
		}
	}
}

// histShownOf is the ticker the tool shows for a removed position with this stored ticker.
func histShownOf(ticker string) string {
	if ticker == histNamed {
		return "FAKEREDEEMEDDEPOSIT"
	}
	return ticker
}

// Points are the page's without cost. Removed positions are the page's without the average
// price, with no value when the price was missing, and in ticker order.
func TestMCPHistoryEqualsThePages(t *testing.T) {
	d := histDatabase(t)
	s := posStart(t, d, posPrices{})
	before, err := snapshotTables(d)
	if err != nil {
		t.Fatal(err)
	}
	page := s.histPage("/portfolio/history", "points")
	first := page[0]["date"].(string)
	types := 0
	for _, p := range page {
		types = max(types, len(mcpObject(p["by_asset_type"])))
	}
	if len(page) < 10 || types < 3 {
		t.Fatalf("%d points with at most %d types", len(page), types)
	}

	daily, _ := s.histRead(map[string]any{"interval": "daily", "from": "2000-01-01"})
	histSamePoints(t, daily.points, page)

	var lastOfMonth []map[string]any
	for i, p := range page {
		if i == len(page)-1 || page[i+1]["date"].(string)[:7] != p["date"].(string)[:7] {
			lastOfMonth = append(lastOfMonth, p)
		}
	}
	monthly, _ := s.histRead(map[string]any{"from": first})
	histSamePoints(t, monthly.points, lastOfMonth)

	removed := s.histPage("/positions/removed", "")
	pageRows := map[string]map[string]any{}
	for _, r := range removed {
		pageRows[histShownOf(r["ticker"].(string))] = r
		if r["avg_price"] == nil {
			t.Errorf("the page has no average price to leave out: %v", r)
		}
	}
	tickers := []string{}
	for _, r := range daily.removed {
		ticker := r["ticker"].(string)
		tickers = append(tickers, ticker)
		p := pageRows[ticker]
		if p == nil {
			t.Errorf("the page does not list %s", ticker)
			continue
		}
		name, _ := p["company_name"].(string)
		var value any
		if ticker != histUnpriced {
			value = posCents(p["market_value_brl"].(float64))
		}
		got, present := r["value_brl"]
		if !present || got != value || r["name"] != name || r["asset_type"] != p["asset_type"] ||
			r["currency"] != p["currency"] || r["quantity"] != p["quantity"] || r["last_seen"] != p["last_seen"] {
			t.Errorf("removed %v, page %v", r, p)
		}
	}
	if want := []string{histUnpriced, histPriced, "FAKEREDEEMEDDEPOSIT"}; !slices.Equal(tickers, want) || len(removed) != len(want) {
		t.Errorf("removed %v, page has %d, want %v", tickers, len(removed), want)
	}
	if pageRows[histUnpriced]["market_value_brl"] == nil || pageRows[histShownOf(histNamed)]["company_name"] != histName {
		t.Errorf("the page rows are not the ones set up: %v", pageRows)
	}

	after, err := snapshotTables(d)
	if err != nil {
		t.Fatal(err)
	}
	for _, problem := range diffTables("(history)", before, after) {
		t.Error(problem)
	}
}

func TestMCPHistoryEmptyRange(t *testing.T) {
	s := posStart(t, histDatabase(t), posPrices{})
	tests := []struct {
		name     string
		interval string
	}{
		{"monthly", "monthly"},
		{"daily", "daily"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s.t = t
			got, _ := s.histRead(map[string]any{"from": "2000-01-01", "to": "2000-12-31", "interval": tt.interval}, histNoteEmpty)
			if len(got.points) != 0 || len(got.removed) == 0 {
				t.Errorf("%d points, %d removed positions", len(got.points), len(got.removed))
			}
		})
	}
}

// histYears stores a value for each day of the last four years that has none for this ticker.
func histYears(t *testing.T, d *sql.DB) (from string) {
	t.Helper()
	const days = 4 * 365
	for i := days - 1; i >= 0; i-- {
		if _, err := d.Exec(histSnapshot, histDay(i), "FAKS3", "stock", float64(1000+i)+0.25, time.Now().UTC().Format(time.RFC3339)); err != nil {
			t.Fatal(err)
		}
	}
	return histDay(days - 1)
}

func TestMCPHistoryReadsYearsOfDaysOnce(t *testing.T) {
	d := histDatabase(t)
	from := histYears(t, d)
	s := posStart(t, d, posPrices{})
	var page []map[string]any
	for _, p := range s.histPage("/portfolio/history", "points") {
		if p["date"].(string) >= from {
			page = append(page, p)
		}
	}
	got, pages := s.histRead(map[string]any{"interval": "daily", "from": from})
	dates := []string{}
	for _, p := range got.points {
		dates = append(dates, p["date"].(string))
	}
	if pages < 2 || len(dates) != 4*365 || !slices.IsSorted(dates) || len(slices.Compact(dates)) != 4*365 {
		t.Fatalf("%d pages, %d points", pages, len(dates))
	}
	histSamePoints(t, got.points, page)
	if len(got.removed) != 3 {
		t.Errorf("%d removed positions", len(got.removed))
	}
}

func TestMCPHistoryChangedBetweenPages(t *testing.T) {
	d := histDatabase(t)
	from := histYears(t, d)
	s := posStart(t, d, posPrices{})
	args := map[string]any{"interval": "daily", "from": from}
	next := s.histCall(args).next
	if next == "" {
		t.Fatal("the first page has no next")
	}
	posExec(t, d, `UPDATE position_snapshots SET market_value_brl = 5 WHERE snapshot_date = ? AND ticker = 'FAKS3'`, histDay(0))
	args["next"] = next
	got := s.histCall(args)
	if got.whole["data_changed"] != true || len(got.points)+len(got.removed) != 0 {
		t.Errorf("result = %v", got.whole)
	}
}

// Each problem of an investment sync adds its note after the two that are always there.
func TestMCPHistorySyncNotes(t *testing.T) {
	now := time.Now().UTC()
	at := func(age time.Duration) string { return now.Add(-age).Format(time.RFC3339) }
	tests := []struct {
		name  string
		query string
		args  []any
		want  string
	}{
		{"healthy", "", nil, ""},
		{"failed", `INSERT INTO import_jobs(source, status, detail, created_at, updated_at) VALUES('pluggy', 'failed', 'fake', ?, ?)`,
			[]any{at(0), at(0)}, "The last Pluggy investment sync failed."},
		{"stale", `UPDATE import_jobs SET created_at = ?, updated_at = ? WHERE source = 'ibkr'`,
			[]any{at(72 * time.Hour), at(72 * time.Hour)}, "The IBKR data is stale."},
		{"deposits not stored", lotsStampAll, []any{at(72 * time.Hour)}, lotsNoteOutdated},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := histDatabase(t)
			if tt.query != "" {
				posExec(t, d, tt.query, tt.args...)
			}
			got := posStart(t, d, posPrices{}).histCall(nil)
			if len(got.notes) < 2 || got.notes[0] != histNoteNotReturn || got.notes[1] != histNoteQuality {
				t.Fatalf("notes = %q", got.notes)
			}
			extra := got.notes[2:]
			if tt.want == "" && len(extra) != 0 || tt.want != "" && (len(extra) != 1 || !strings.HasPrefix(extra[0], tt.want)) {
				t.Errorf("notes = %q, want %q", extra, tt.want)
			}
		})
	}
}
