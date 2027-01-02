package httpapi

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"investments-portfolio-manager/backend/internal/auth"
	"investments-portfolio-manager/backend/internal/cashflowfake"
	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/services"
)

const (
	posNoteTypes    = "The split by asset type uses the types the app stores."
	posNoteTreasury = "Tesouro positions have no day change, because the app keeps no earlier price for them."
	posNoteUnpriced = "%d position(s) have no price: their value and profit are null, and they are left out of the value total, the weights and the profit."
	posNoteCurrency = "Some positions are in a currency the app doesn't convert: their amounts are counted as if they were reais, so those amounts, and any total or weight that includes them, are wrong."
	posNoteMissing  = "%d position(s) were not in the latest completed investment sync, and are marked missing_from_latest_sync. They are still counted in the totals but may already be sold."
	posNoteOld      = "The day change is left out for prices marked old, because it could compare two different days."
	posNoteShare    = "The share of the portfolio that the profit covers is left out, because it can't be given as 0 to 100%."

	posTreasury = "TDIPCA2035"
	posFund     = "FAKE FUND ALPHA"
)

// posPrices is the fake price services with what a test changes. Set it before the first request.
type posPrices struct {
	positionsPrices
	tableAge            int
	tableDown, rateDown bool
	down                map[string]bool
	price               map[string]string
}

func (p *posPrices) RoundTrip(r *http.Request) (*http.Response, error) {
	// The Pluggy fake is a local server.
	if strings.HasPrefix(r.URL.Host, "127.0.0.1") {
		return http.DefaultTransport.RoundTrip(r)
	}
	answer := func(status int, body string) (*http.Response, error) {
		return &http.Response{StatusCode: status, Status: http.StatusText(status), Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
	}
	switch r.URL.Host {
	case "query1.finance.yahoo.com":
		symbol := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		if p.down[symbol] {
			return answer(http.StatusServiceUnavailable, "")
		}
		if price, ok := p.price[symbol]; ok {
			currency := "USD"
			if strings.HasSuffix(symbol, ".SA") {
				currency = "BRL"
			}
			return answer(http.StatusOK, `{"chart":{"result":[{"meta":{"currency":"`+currency+`","regularMarketPrice":`+price+`,"chartPreviousClose":10}}]}}`)
		}
	case "economia.awesomeapi.com.br", "api.frankfurter.dev":
		if p.rateDown {
			return answer(http.StatusServiceUnavailable, "")
		}
	case "www.tesourotransparente.gov.br":
		if p.tableDown {
			return answer(http.StatusServiceUnavailable, "")
		}
		day := time.Now().In(time.FixedZone("BRT", -3*60*60)).AddDate(0, 0, -p.tableAge).Format("02/01/2006")
		return answer(http.StatusOK, "Tipo Titulo;Data Vencimento;Data Base;Taxa Compra;Taxa Venda;PU Compra;PU Venda\n"+
			"Tesouro IPCA+;15/05/2035;"+day+";6,10;6,20;3215,00;3210,50\n")
	}
	return p.positionsPrices.RoundTrip(r)
}

// posDatabase is a private copy of the investments scenario.
func posDatabase(t *testing.T) *sql.DB {
	t.Helper()
	today, err := cashflowfake.ParseToday("")
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	path := filepath.Join(t.TempDir(), "positions.db")
	mcpBuildFake(t, path, today)
	d, err := db.OpenSQLite(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	if err := cashflowfake.Apply(context.Background(), d, cashflowfake.ScenarioInvestments, time.Now()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	return d
}

func posExec(t *testing.T, d *sql.DB, query string, args ...any) {
	t.Helper()
	res, err := d.Exec(query, args...)
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		t.Fatalf("%s: changed nothing (%v)", query, err)
	}
}

const posTickerID = `(SELECT id FROM assets WHERE ticker = ?)`

// posShownTickers are the tickers the tools show for the holdings whose stored ticker is not
// the one shown. Written out, so the test checks the rule's output rather than repeating it.
var posShownTickers = map[string]string{posFund: "FAKEFUNDALPHA", "FAKEOTHER": "FAKEOTHERHOLDING"}

// posShown is the ticker a tool row carries for a holding named by its stored ticker.
func posShown(ticker string) string {
	if shown, ok := posShownTickers[ticker]; ok {
		return shown
	}
	return ticker
}

// posSite is one start of the app over a database: the site's routes and the connector.
type posSite struct {
	t      *testing.T
	svc    *services.Service
	h      http.Handler
	cfg    config.Config
	client *mcp.ClientSession
}

func posStart(t *testing.T, d *sql.DB, prices posPrices, configure ...func(*config.Config)) *posSite {
	t.Helper()
	cfg := mcpServiceConfig(t, d, "")
	cfg.AuthJWTSecret, cfg.AuthJWTExpiry = "fake-positions-secret", time.Hour
	cfg.MCPKeySHA256 = mcpTestHash(mcpTestKey)
	for _, c := range configure {
		c(&cfg)
	}
	svc := services.New(d, cfg)
	prices.t, prices.rate = t, cmp.Or(prices.rate, `{"USDBRL":{"bid":"5.25"},"rates":{"BRL":5.25}}`)
	svc.Client = &http.Client{Transport: &prices}
	t.Cleanup(func() { posSettle(t, d) })
	// As at startup, the Tesouro table loads before the first request.
	svc.WarmTesouroDireto()
	posSettle(t, d)

	h := New(svc, cfg)
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	client, err := mcp.NewClient(&mcp.Implementation{Name: "check", Version: "1"}, nil).Connect(context.Background(),
		&mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp", HTTPClient: &http.Client{Transport: mcpKeyTransport{mcpTestKey}}}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { client.Close() })
	return &posSite{t: t, svc: svc, h: h, cfg: cfg, client: client}
}

func posSettle(t *testing.T, d *sql.DB) {
	t.Helper()
	if err := waitForImports(d); err != nil {
		t.Error(err)
	}
	if err := waitForServiceWork(); err != nil {
		t.Error(err)
	}
}

// request calls one of the site's routes as the signed-in owner.
func (s *posSite) request(method, route, body string, status int) string {
	s.t.Helper()
	token, err := auth.GenerateToken(s.cfg.AuthJWTSecret, s.cfg.DefaultUserID, s.cfg.AuthJWTExpiry)
	if err != nil {
		s.t.Fatalf("token: %v", err)
	}
	rec := serve(s.h, method, route, "", &http.Cookie{Name: "auth_token", Value: token}, body)
	if rec.Code != status {
		s.t.Fatalf("%s %s: status %d: %s", method, route, rec.Code, rec.Body)
	}
	return rec.Body.String()
}

// page returns the site's positions by ticker, in the order sent, and its portfolio.
func (s *posSite) page() ([]map[string]any, map[string]any) {
	s.t.Helper()
	var positions []map[string]any
	if err := json.Unmarshal([]byte(s.request(http.MethodGet, "/positions", "", http.StatusOK)), &positions); err != nil {
		s.t.Fatalf("positions: %v", err)
	}
	var portfolio map[string]any
	if err := json.Unmarshal([]byte(s.request(http.MethodGet, "/portfolio", "", http.StatusOK)), &portfolio); err != nil {
		s.t.Fatalf("portfolio: %v", err)
	}
	if len(positions) == 0 {
		s.t.Fatal("the page has no positions")
	}
	return positions, portfolio
}

func (s *posSite) pageRow(ticker string) map[string]any {
	s.t.Helper()
	positions, _ := s.page()
	for _, p := range positions {
		if p["ticker"] == ticker {
			return p
		}
	}
	s.t.Fatalf("the page has no %s", ticker)
	return nil
}

// one calls the tool once and returns the decoded result, with numbers as float64.
func (s *posSite) one(next string) map[string]any {
	s.t.Helper()
	args := map[string]any{}
	if next != "" {
		args["next"] = next
	}
	res, err := s.client.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_positions", Arguments: args})
	if err != nil {
		s.t.Fatalf("call: %v", err)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if res.IsError {
		s.t.Fatalf("tool failed: %s", text)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		s.t.Fatalf("decode: %v", err)
	}
	return out
}

func posRows(page map[string]any) []map[string]any {
	var out []map[string]any
	for _, section := range mcpList(page["sections"]) {
		for _, row := range mcpList(mcpObject(section)["rows"]) {
			out = append(out, mcpObject(row))
		}
	}
	return out
}

func posNotes(page map[string]any) []string {
	var out []string
	for _, n := range mcpList(page["notes"]) {
		out = append(out, n.(string))
	}
	return out
}

type posResult struct {
	pages   []map[string]any
	tickers []string
	rows    map[string]map[string]any
	totals  map[string]any
	byType  []any
	notes   []string
}

// read follows next to the end. Every page must carry the same notes and no change mark.
func (s *posSite) read() posResult {
	s.t.Helper()
	out := posResult{rows: map[string]map[string]any{}}
	for next := ""; ; {
		page := s.one(next)
		if page["data_changed"] != nil || page["prices_changed"] != nil {
			s.t.Fatalf("page %d says something changed: %v", len(out.pages), page["note"])
		}
		if len(out.pages) == 0 {
			out.notes, out.totals, out.byType = posNotes(page), mcpObject(page["totals"]), mcpList(page["by_asset_type"])
		} else if !slices.Equal(out.notes, posNotes(page)) {
			s.t.Errorf("page %d notes = %q, want %q", len(out.pages), posNotes(page), out.notes)
		}
		out.pages = append(out.pages, page)
		for _, row := range posRows(page) {
			ticker := row["ticker"].(string)
			out.tickers = append(out.tickers, ticker)
			out.rows[ticker] = row
		}
		next, _ = page["next"].(string)
		if next == "" || len(out.pages) > 50 {
			break
		}
	}
	if len(out.rows) == 0 {
		s.t.Fatal("the tool sent no positions")
	}
	return out
}

func (r posResult) marked() []string {
	var out []string
	for _, ticker := range r.tickers {
		if r.rows[ticker]["missing_from_latest_sync"] == true {
			out = append(out, ticker)
		}
	}
	return out
}

// posCents is how a page figure must be written: rounded to centavos.
func posCents(v float64) float64 { return math.Round(v*100) / 100 }

func posNear(got any, want float64) bool {
	g, ok := got.(float64)
	return ok && math.Abs(g-want) <= 1e-9*math.Max(1, math.Abs(want))
}

// posAllPriced gives the two positions the scenario leaves unpriced a price.
func posAllPriced(t *testing.T, d *sql.DB, prices *posPrices) {
	t.Helper()
	prices.price = map[string]string{"FAKN3.SA": "13.37"}
	posExec(t, d, `INSERT INTO asset_quotes(asset_id, last_price, previous_close, currency, fetched_at) VALUES(`+posTickerID+`, 99.5, NULL, 'USD', ?)`,
		"FKBOND", time.Now().UTC().Format(time.RFC3339))
}

// Every figure is the page's, except: cost and profit without a real cost, value
// without a price, and the day change of Tesouro and of prices marked old.
func TestMCPPositionsEqualThePages(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*testing.T, *sql.DB, *posPrices)
	}{
		{"investments", func(*testing.T, *sql.DB, *posPrices) {}},
		{"old prices", func(_ *testing.T, _ *sql.DB, p *posPrices) {
			p.tableAge, p.down = 6, map[string]bool{"FAKS3.SA": true, "FKUS": true}
		}},
		{"every price present", posAllPriced},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := posDatabase(t)
			var prices posPrices
			tt.setup(t, d, &prices)
			s := posStart(t, d, prices)
			tool := s.read()
			positions, portfolio := s.page()
			if len(positions) != len(tool.rows) || len(tool.tickers) != len(tool.rows) || !slices.IsSorted(tool.tickers) {
				t.Fatalf("tool has %d rows %v, page %d", len(tool.tickers), tool.tickers, len(positions))
			}

			var value, covered, cost, unpricedCost float64
			byType := map[string]float64{}
			unpriced, dayChanges := 0, 0
			for _, p := range positions {
				ticker := p["ticker"].(string)
				row := tool.rows[posShown(ticker)]
				if row == nil {
					t.Fatalf("no row for %s", ticker)
				}
				same := func(field string, want any) {
					t.Helper()
					if got := row[field]; got != want {
						t.Errorf("%s %s = %v, want %v", ticker, field, got, want)
					}
				}
				realCost := row["cost_null_reason"] == nil
				priced := p["last_price"] != nil
				same("name", p["company_name"])
				same("asset_type", p["asset_type"])
				broker, _ := p["broker"].(string)
				same("broker", broker)
				same("currency", p["currency"])
				same("quantity", p["quantity"])
				same("average_price_typed", p["avg_price_manual"])
				same("last_price", p["last_price"])
				if realCost {
					same("average_price", p["avg_price"])
					same("cost_brl", posCents(p["cost_basis_brl"].(float64)))
				} else {
					same("average_price", nil)
					same("cost_brl", nil)
				}
				if priced {
					v := p["market_value_brl"].(float64)
					same("value_brl", posCents(v))
					value += v
					byType[p["asset_type"].(string)] += v
				} else {
					unpriced++
					unpricedCost += p["cost_basis_brl"].(float64)
					same("value_brl", nil)
					same("weight_percent", nil)
				}
				if priced && realCost {
					same("profit_brl", posCents(p["pnl_brl"].(float64)))
					same("profit_percent", p["pnl_pct"])
					covered += p["market_value_brl"].(float64)
					cost += p["cost_basis_brl"].(float64)
				} else {
					same("profit_brl", nil)
					same("profit_percent", nil)
				}
				// The page's stale flag is the app's; a Tesouro table can be old on top of it.
				old := p["quote_status"] == "stale"
				if p["asset_type"] != "government_bond" {
					same("price_old", old)
				} else if old && row["price_old"] != true {
					t.Errorf("%s is stale on the page and not old in the tool", ticker)
				}
				if p["asset_type"] == "government_bond" || row["price_old"] == true {
					same("day_change_percent", nil)
				} else {
					same("day_change_percent", p["day_change_pct"])
					if p["day_change_pct"] != nil {
						dayChanges++
					}
				}
			}
			if dayChanges == 0 || covered == 0 {
				t.Fatal("nothing to compare: no day change or no profit")
			}
			for _, p := range positions {
				if p["last_price"] != nil {
					row := tool.rows[posShown(p["ticker"].(string))]
					if !posNear(row["weight_percent"], p["market_value_brl"].(float64)/value*100) {
						t.Errorf("%v weight = %v", p["ticker"], row["weight_percent"])
					}
				}
			}

			totals := map[string]float64{"value_brl": posCents(value), "cost_brl": posCents(cost), "profit_brl": posCents(covered - cost),
				"unpriced_positions": float64(unpriced), "missing_from_latest_sync": 0}
			for name, want := range totals {
				if tool.totals[name] != want {
					t.Errorf("total %s = %v, want %v", name, tool.totals[name], want)
				}
			}
			if !posNear(tool.totals["profit_percent"], (covered-cost)/cost*100) || !posNear(tool.totals["profit_share_percent"], covered/value*100) {
				t.Errorf("totals = %v", tool.totals)
			}
			// /portfolio counts an unpriced position at its cost.
			if market := portfolio["market_value_brl"].(float64); math.Abs(market-unpricedCost-value) > 1e-6 {
				t.Errorf("value %v, /portfolio %v with %v unpriced", value, market, unpricedCost)
			}
			if unpriced == 0 {
				if tool.totals["value_brl"] != posCents(portfolio["market_value_brl"].(float64)) {
					t.Errorf("value_brl = %v, /portfolio %v", tool.totals["value_brl"], portfolio["market_value_brl"])
				}
				for _, a := range mcpList(portfolio["allocations"]) {
					alloc := mcpObject(a)
					if got := tool.rows[posShown(alloc["ticker"].(string))]["weight_percent"]; !posNear(got, alloc["weight"].(float64)*100) {
						t.Errorf("%v weight = %v, /portfolio %v", alloc["ticker"], got, alloc["weight"])
					}
				}
			} else if tt.name == "every price present" {
				t.Fatalf("%d positions still unpriced", unpriced)
			}
			if len(tool.byType) < 10 {
				t.Fatalf("split has %d types", len(tool.byType))
			}
			for _, v := range tool.byType {
				part := mcpObject(v)
				sum, priced := byType[part["asset_type"].(string)]
				if !priced {
					if part["value_brl"] != nil || part["weight_percent"] != nil {
						t.Errorf("split of an unpriced type = %v", part)
					}
				} else if part["value_brl"] != posCents(sum) || !posNear(part["weight_percent"], sum/value*100) {
					t.Errorf("split = %v, want value %v", part, sum)
				}
			}
		})
	}
}

// Each case changes the scenario in one way. The notes are written out whole, so
// a note that appears without its case fails, as does a missing one.
func TestMCPPositionsMarksReasonsAndNotes(t *testing.T) {
	unpriced := func(n int) string { return fmt.Sprintf(posNoteUnpriced, n) }
	usual := []string{posNoteTypes, posNoteTreasury, unpriced(2)}
	with := func(extra ...string) []string { return append(slices.Clone(usual), extra...) }
	type want = map[string]map[string]any
	tests := []struct {
		name  string
		setup func(*testing.T, *sql.DB, *posPrices)
		notes []string
		rows  want
	}{
		{"as it is", nil, usual, want{
			"FAKN3":             {"value_brl": nil, "profit_brl": nil, "last_price": nil, "price_null_reason": "No price is available for this position, so its value and profit are unknown."},
			"FKBOND":            {"value_brl": nil},
			"FAKS3":             {"cost_null_reason": "source_reports_no_cost", "price_old": false, "price_date_meaning": "recorded_by_app"},
			"FAKT4":             {"cost_null_reason": nil, "average_price_typed": true},
			"CDBFAKENOORIGINAL": {"cost_null_reason": "deposit_without_amount", "cost_brl": nil},
			"CDBFAKEMIXED":      {"cost_null_reason": "deposits_do_not_add_up"},
			posTreasury:         {"price_old": false, "price_date_meaning": "price_table_date"},
		}},
		{"no Tesouro", func(t *testing.T, d *sql.DB, _ *posPrices) {
			posExec(t, d, `DELETE FROM positions WHERE asset_id = `+posTickerID, posTreasury)
		}, []string{posNoteTypes, unpriced(2)}, nil},
		{"every price present", posAllPriced, []string{posNoteTypes, posNoteTreasury},
			want{"FAKN3": {"last_price": 13.37, "price_null_reason": nil}}},
		{"one unpriced", func(_ *testing.T, _ *sql.DB, p *posPrices) { p.price = map[string]string{"FAKN3.SA": "13.37"} },
			[]string{posNoteTypes, posNoteTreasury, unpriced(1)}, nil},
		{"unconverted currency", func(t *testing.T, d *sql.DB, _ *posPrices) {
			posExec(t, d, `UPDATE assets SET currency = 'EUR' WHERE ticker = 'FKUS'`)
		}, with(posNoteCurrency), want{"FKUS": {"currency": "EUR"}}},
		// With no price it is in no total, which the note must not call wrong.
		{"unpriced unconverted currency", func(t *testing.T, d *sql.DB, _ *posPrices) {
			posExec(t, d, `UPDATE assets SET currency = 'EUR' WHERE ticker = 'FKBOND'`)
		}, with(posNoteCurrency), want{"FKBOND": {"currency": "EUR", "value_brl": nil}}},
		{"old stock price", func(_ *testing.T, _ *sql.DB, p *posPrices) { p.down = map[string]bool{"FAKS3.SA": true} },
			with(posNoteOld), want{"FAKS3": {"price_old": true}, "FAKT4": {"price_old": false}}},
		{"old import price", func(t *testing.T, d *sql.DB, _ *posPrices) {
			posExec(t, d, `UPDATE asset_quotes SET fetched_at = '2000-01-01T00:00:00Z' WHERE asset_id = `+posTickerID, posFund)
		}, with(posNoteOld), want{posFund: {"price_old": true, "price_date": "1999-12-31"}}},
		// A Tesouro price alone being old adds no note.
		{"Tesouro table of 5 days", func(_ *testing.T, _ *sql.DB, p *posPrices) { p.tableAge = 5 }, usual,
			want{posTreasury: {"price_old": false}}},
		{"Tesouro table of 6 days", func(_ *testing.T, _ *sql.DB, p *posPrices) { p.tableAge = 6 }, usual,
			want{posTreasury: {"price_old": true}}},
		{"stored Tesouro price", func(_ *testing.T, _ *sql.DB, p *posPrices) { p.tableDown = true }, usual,
			want{posTreasury: {"price_old": true, "price_date": nil, "price_date_meaning": "unknown", "last_price": 3150.0}}},
		{"estimated dollar rate", func(_ *testing.T, _ *sql.DB, p *posPrices) { p.rateDown = true }, usual, want{
			"FKUS": {"dollar_rate": map[string]any{"rate": 5.5, "source": "fixed_estimate", "date": nil, "old": false}},
		}},
		{"broker without cost", func(t *testing.T, d *sql.DB, _ *posPrices) {
			posExec(t, d, `UPDATE positions SET avg_price = 0 WHERE asset_id = `+posTickerID, "FKUS")
		}, usual, want{"FKUS": {"cost_null_reason": "broker_reports_no_cost", "cost_brl": nil, "profit_brl": nil}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := posDatabase(t)
			var prices posPrices
			if tt.setup != nil {
				tt.setup(t, d, &prices)
			}
			got := posStart(t, d, prices).read()
			if !slices.Equal(got.notes, tt.notes) {
				t.Errorf("notes = %q\nwant %q", got.notes, tt.notes)
			}
			nullValues := 0
			for _, row := range got.rows {
				if row["value_brl"] == nil {
					nullValues++
				}
			}
			if got.totals["unpriced_positions"] != float64(nullValues) {
				t.Errorf("unpriced_positions = %v, %d rows have no value", got.totals["unpriced_positions"], nullValues)
			}
			for ticker, fields := range tt.rows {
				row := got.rows[posShown(ticker)]
				if row == nil {
					t.Fatalf("no row for %s", ticker)
				}
				for field, value := range fields {
					if fmt.Sprint(row[field]) != fmt.Sprint(value) {
						t.Errorf("%s %s = %v, want %v", ticker, field, row[field], value)
					}
				}
			}
		})
	}
}

// posBrokerImport runs the broker sync with a worker that reports every stored
// broker position, and a new price for ticker.
func posBrokerImport(t *testing.T, s *posSite, script, ticker string, price float64) {
	t.Helper()
	rows, err := s.svc.DB.Query(`SELECT a.ticker, p.quantity, p.avg_price, a.asset_type, a.currency
		FROM positions p JOIN assets a ON a.id = p.asset_id WHERE p.source = 'ibkr'`)
	if err != nil {
		t.Fatalf("broker positions: %v", err)
	}
	var holdings []map[string]any
	for rows.Next() {
		var name, assetType, currency string
		var quantity, avg float64
		if err := rows.Scan(&name, &quantity, &avg, &assetType, &currency); err != nil {
			t.Fatalf("scan: %v", err)
		}
		h := map[string]any{"ticker": name, "quantity": quantity, "average_price": avg, "asset_type": assetType, "currency": currency}
		if name == ticker {
			h["last_price"] = price
		}
		holdings = append(holdings, h)
	}
	rows.Close()
	body, err := json.Marshal(map[string]any{"holdings": holdings})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if err := os.WriteFile(script+".json", body, 0o600); err != nil {
		t.Fatalf("write holdings: %v", err)
	}
	s.request(http.MethodPost, "/portfolio/import-ibkr", "", http.StatusAccepted)
	posSettle(t, s.svc.DB)
}

// The day change is null for Tesouro and for a stock whose stored price is old,
// also when a sync replaced that price. A current price keeps it.
func TestMCPPositionsDayChange(t *testing.T) {
	d := posDatabase(t)
	script := filepath.Join(t.TempDir(), "worker")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ncat \"$0.json\"\n"), 0o700); err != nil {
		t.Fatalf("write worker: %v", err)
	}
	s := posStart(t, d, posPrices{down: map[string]bool{"FAKS3.SA": true, "FKUS": true}}, func(cfg *config.Config) {
		cfg.WorkerPython, cfg.WorkerDir, cfg.WorkerModule = script, filepath.Dir(script), "app.main"
	})
	const replaced = 250.0
	posBrokerImport(t, s, script, "FKUS", replaced)
	var previous, stored float64
	if err := d.QueryRow(`SELECT previous_close, last_price FROM asset_quotes WHERE asset_id = `+posTickerID, "FKUS").Scan(&previous, &stored); err != nil || stored != replaced || previous != 199 {
		t.Fatalf("stored %v after %v (%v), want the sync's price after the earlier previous close", stored, previous, err)
	}

	got := s.read()
	for _, ticker := range []string{"FAKS3", "FKUS", posTreasury} {
		page := s.pageRow(ticker)
		if page["day_change_pct"] == nil {
			t.Fatalf("the page gives no day change for %s, so null proves nothing", ticker)
		}
		row := got.rows[ticker]
		if row["day_change_percent"] != nil {
			t.Errorf("%s day change = %v, want null", ticker, row["day_change_percent"])
		}
		if ticker != posTreasury && (row["price_old"] != true || row["last_price"] != page["last_price"]) {
			t.Errorf("%s row = %v", ticker, row)
		}
	}
	current := s.pageRow("FAKT4")
	if row := got.rows["FAKT4"]; current["day_change_pct"] == nil || row["day_change_percent"] != current["day_change_pct"] || row["price_old"] != false {
		t.Errorf("FAKT4 row = %v, page change %v", row, current["day_change_pct"])
	}
	if !slices.Contains(got.notes, posNoteOld) || !slices.Contains(got.notes, posNoteTreasury) {
		t.Errorf("notes = %q", got.notes)
	}
}

func TestMCPPositionsShortPositionLeavesShareOut(t *testing.T) {
	d := posDatabase(t)
	before := posStart(t, d, posPrices{}).read()
	value, _ := before.totals["value_brl"].(float64)
	share, ok := before.totals["profit_share_percent"].(float64)
	if !ok || share >= 100 || slices.Contains(before.notes, posNoteShare) {
		t.Fatalf("totals = %v, notes %q", before.totals, before.notes)
	}
	// Worth more than what has no profit, so the covered part is larger than the whole.
	short := value*(1-share/100) + value*0.1
	const price, rate = 100.0, 5.25
	posExec(t, d, `INSERT INTO assets(ticker, asset_type, currency) VALUES('FKSHORT', 'international_stock', 'USD')`)
	posExec(t, d, `INSERT INTO positions(user_id, asset_id, quantity, avg_price, source, last_updated, hidden)
		VALUES(1, `+posTickerID+`, ?, ?, 'ibkr', ?, 0)`, "FKSHORT", -short/(price*rate), price, time.Now().UTC().Format(time.RFC3339))
	posExec(t, d, `INSERT INTO asset_quotes(asset_id, last_price, previous_close, currency, fetched_at) VALUES(`+posTickerID+`, ?, NULL, 'USD', ?)`,
		"FKSHORT", price, time.Now().UTC().Format(time.RFC3339))

	got := posStart(t, d, posPrices{price: map[string]string{"FKSHORT": "100"}}).read()
	if got.totals["profit_share_percent"] != nil || got.totals["profit_brl"] == nil || got.totals["value_brl"].(float64) <= 0 {
		t.Errorf("totals = %v, want a profit with no share", got.totals)
	}
	if !slices.Contains(got.notes, posNoteShare) {
		t.Errorf("notes = %q, want the share note", got.notes)
	}
}

// posLeaveOut records a completed Pluggy sync that reported every position but these.
func posLeaveOut(t *testing.T, d *sql.DB, tickers ...string) {
	t.Helper()
	now := time.Now().UTC()
	at, before := now.Format(time.RFC3339), now.Add(-time.Hour).Format(time.RFC3339)
	posExec(t, d, `INSERT INTO import_jobs(source, status, detail, created_at, updated_at) VALUES('pluggy', 'completed', 'fake', ?, ?)`, at, at)
	posExec(t, d, `UPDATE positions SET last_updated = ? WHERE source = 'pluggy'`, at)
	posExec(t, d, `UPDATE fixed_income_lots SET synced_at = ? WHERE synced_at = (SELECT MAX(synced_at) FROM fixed_income_lots)`, at)
	for _, ticker := range tickers {
		posExec(t, d, `UPDATE positions SET last_updated = ? WHERE asset_id = `+posTickerID, before, ticker)
	}
}

func posHasMissingNote(notes []string) bool {
	return slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, "not in the latest completed investment sync") })
}

func TestMCPPositionsMissingFromSync(t *testing.T) {
	d := posDatabase(t)
	var prices posPrices
	posAllPriced(t, d, &prices)
	pluggy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(pluggy.Close)
	s := posStart(t, d, prices, func(cfg *config.Config) { cfg.PluggyBaseURL = pluggy.URL })

	healthy := s.read()
	if posHasMissingNote(healthy.notes) || len(healthy.marked()) != 0 || healthy.totals["missing_from_latest_sync"] != 0.0 {
		t.Fatalf("healthy sync: marks %v, notes %q", healthy.marked(), healthy.notes)
	}

	left := []string{"FAKF11", "FAKS3"}
	posLeaveOut(t, d, left...)
	check := func(step string, want []string) {
		t.Helper()
		got := s.read()
		_, portfolio := s.page()
		if !slices.Equal(got.marked(), want) || got.totals["missing_from_latest_sync"] != float64(len(want)) {
			t.Errorf("%s: marks %v, total %v, want %v", step, got.marked(), got.totals["missing_from_latest_sync"], want)
		}
		if !slices.Contains(got.notes, fmt.Sprintf(posNoteMissing, len(want))) {
			t.Errorf("%s: notes = %q", step, got.notes)
		}
		if got.totals["unpriced_positions"] != 0.0 || got.totals["value_brl"] != posCents(portfolio["market_value_brl"].(float64)) {
			t.Errorf("%s: totals %v, /portfolio %v", step, got.totals, portfolio["market_value_brl"])
		}
		for _, a := range mcpList(portfolio["allocations"]) {
			alloc := mcpObject(a)
			if weight := got.rows[posShown(alloc["ticker"].(string))]["weight_percent"]; !posNear(weight, alloc["weight"].(float64)*100) {
				t.Errorf("%s: %v weight = %v, /portfolio %v", step, alloc["ticker"], weight, alloc["weight"])
			}
		}
		// The restore gives a position back without its broker's figures, so cost is compared before it only.
		if len(want) == 2 {
			for _, name := range []string{"cost_brl", "profit_brl", "value_brl"} {
				if got.totals[name] != healthy.totals[name] {
					t.Errorf("%s: %s = %v, was %v", step, name, got.totals[name], healthy.totals[name])
				}
			}
		}
	}
	check("after the sync", left)

	positions := posDump(t, d, "positions")
	s.request(http.MethodPost, "/portfolio/import-pluggy", "", http.StatusAccepted)
	posSettle(t, d)
	var status string
	if err := d.QueryRow(`SELECT status FROM import_jobs WHERE source = 'pluggy' ORDER BY id DESC LIMIT 1`).Scan(&status); err != nil || status != "failed" {
		t.Fatalf("latest sync is %q (%v), want failed", status, err)
	}
	if posDump(t, d, "positions") != positions {
		t.Fatal("the failed sync saved positions")
	}
	check("after a failed sync", left)

	if err := s.svc.SnapshotPortfolio(context.Background()); err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	posExec(t, d, `DELETE FROM positions WHERE asset_id = `+posTickerID, "FAKS3")
	s.request(http.MethodPost, "/positions/FAKS3/restore", "", http.StatusNoContent)
	posSettle(t, d)
	check("after a restore", []string{"FAKF11"})
	if row := s.read().rows["FAKS3"]; row == nil || row["missing_from_latest_sync"] != nil {
		t.Errorf("restored row = %v", row)
	}
}

func posDump(t *testing.T, d *sql.DB, table string) string {
	t.Helper()
	dump, err := dumpTable(d, table)
	if err != nil {
		t.Fatalf("dump %s: %v", table, err)
	}
	return dump
}

const posBulk = 600

// posLarge adds enough funds for several pages. Their tickers sort before the scenario's.
func posLarge(t *testing.T, d *sql.DB) {
	t.Helper()
	now := time.Now().UTC().Format(time.RFC3339)
	for i := range posBulk {
		ticker := fmt.Sprintf("AAA%04d", i)
		posExec(t, d, `INSERT INTO assets(ticker, asset_type, currency) VALUES(?, 'fund', 'BRL')`, ticker)
		// A fund's shown ticker is built from its name, so the name is the ticker.
		posExec(t, d, `INSERT INTO asset_metadata(asset_id, company_name, last_updated) VALUES((SELECT id FROM assets WHERE ticker = ?), ?, ?)`, ticker, ticker, now)
		posExec(t, d, `INSERT INTO positions(user_id, asset_id, quantity, avg_price, source, last_updated, hidden)
			VALUES(1, `+posTickerID+`, 1, 1, 'pluggy', ?, 0)`, ticker, now)
		posExec(t, d, `INSERT INTO asset_quotes(asset_id, last_price, previous_close, currency, fetched_at) VALUES(`+posTickerID+`, 2, NULL, 'BRL', ?)`, ticker, now)
	}
}

func TestMCPPositionsLargePortfolioReadsToTheEnd(t *testing.T) {
	d := posDatabase(t)
	posLarge(t, d)
	posLeaveOut(t, d, "FAKF11", "FAKS3")
	s := posStart(t, d, posPrices{down: map[string]bool{"FAKT4.SA": true}})
	got := s.read()
	positions, _ := s.page()
	if len(got.pages) < 3 || len(positions) <= posBulk {
		t.Fatalf("%d pages for %d positions", len(got.pages), len(positions))
	}
	if len(got.tickers) != len(positions) || len(got.rows) != len(positions) || !slices.IsSorted(got.tickers) {
		t.Errorf("%d rows, %d different, want each of %d once in order", len(got.tickers), len(got.rows), len(positions))
	}
	want := []string{posNoteTypes, posNoteTreasury, fmt.Sprintf(posNoteUnpriced, 2), fmt.Sprintf(posNoteMissing, 2), posNoteOld}
	if !slices.Equal(got.notes, want) {
		t.Errorf("notes = %q\nwant %q", got.notes, want)
	}
	for i, page := range got.pages {
		if !slices.Equal(posNotes(page), want) {
			t.Errorf("page %d notes = %q", i, posNotes(page))
		}
	}
	if marked := got.marked(); !slices.Equal(marked, []string{"FAKF11", "FAKS3"}) {
		t.Errorf("marked %v", marked)
	}
}

func TestMCPPositionsChangesBetweenPages(t *testing.T) {
	type change struct {
		apply  func(*testing.T, *posSite)
		prices *posPrices // when set, the second page is read after a restart with these
	}
	tests := []struct {
		name string
		change
		data, moved bool
	}{
		// Guards the cases that restart: a restart alone changes nothing.
		{"a restart", change{prices: &posPrices{}}, false, false},
		{"average price typed", change{apply: func(_ *testing.T, s *posSite) {
			s.request(http.MethodPatch, "/positions/FAKS3/avg-price", `{"avg_price": 29.5}`, http.StatusNoContent)
		}}, true, false},
		{"quantity", change{apply: func(t *testing.T, s *posSite) {
			posExec(t, s.svc.DB, `UPDATE positions SET quantity = 101 WHERE asset_id = `+posTickerID, "FAKS3")
		}}, true, false},
		{"new price", change{prices: &posPrices{price: map[string]string{"FAKS3.SA": "36.00"}}}, false, true},
		{"new rate", change{prices: &posPrices{positionsPrices: positionsPrices{rate: `{"USDBRL":{"bid":"6.00"},"rates":{"BRL":6}}`}}}, false, true},
		{"price turns old", change{prices: &posPrices{down: map[string]bool{"FAKS3.SA": true}}}, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := posDatabase(t)
			posLarge(t, d)
			s := posStart(t, d, posPrices{})
			first := s.one("")
			next, _ := first["next"].(string)
			if next == "" || len(posRows(first)) == 0 {
				t.Fatal("first page has no rows or no next")
			}
			if tt.apply != nil {
				tt.apply(t, s)
			}
			if tt.prices != nil {
				s = posStart(t, d, *tt.prices)
			}
			got := s.one(next)
			if (got["data_changed"] == true) != tt.data || (got["prices_changed"] == true) != tt.moved {
				t.Errorf("data_changed %v, prices_changed %v", got["data_changed"], got["prices_changed"])
			}
			if (len(posRows(got)) == 0) != tt.data {
				t.Errorf("%d rows", len(posRows(got)))
			}
			note, _ := got["note"].(string)
			if (note != "") != (tt.data || tt.moved) || tt.moved && !strings.Contains(note, "move by themselves") {
				t.Errorf("note = %q", note)
			}
		})
	}
}
