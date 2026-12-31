package services

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/models"
)

func positionsQuoteBody(price, previous string) func() (int, string) {
	return func() (int, string) {
		return 200, `{"chart":{"result":[{"meta":{"currency":"BRL","regularMarketPrice":` + price + `,"chartPreviousClose":` + previous + `}}]}}`
	}
}

// positionsService is connectorCostService with quotes on and a market that only knows what routes say.
func positionsService(t *testing.T, routes map[string]func() (int, string)) (*Service, *fakeTransport) {
	t.Helper()
	svc := connectorCostService(t)
	svc.Config.QuotesEnabled, svc.Config.QuotesTTL, svc.Config.QuotesHTTPTimeout = true, time.Minute, time.Second
	svc.Config.QuotesConcurrency, svc.Config.TesouroDiretoTTL, svc.Config.DataCacheDir = 4, 6*time.Hour, t.TempDir()
	all := map[string]func() (int, string){"awesomeapi": func() (int, string) { return 200, `{"USDBRL":{"bid":"5.25"}}` }}
	for k, v := range routes {
		all[k] = v
	}
	market := &fakeTransport{hits: map[string]int{}, routes: all}
	svc.Client = &http.Client{Transport: market}
	return svc, market
}

func positionsExec(t *testing.T, svc *Service, query string, args ...any) {
	t.Helper()
	if _, err := svc.DB.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func positionsStoredPrice(t *testing.T, svc *Service, ticker string, price float64, at string) {
	t.Helper()
	positionsExec(t, svc, `INSERT INTO asset_quotes(asset_id, last_price, currency, fetched_at)
		SELECT id, ?, currency, ? FROM assets WHERE ticker = ?`, price, at, ticker)
}

func positionsTable(t *testing.T, svc *Service, asOf time.Time) {
	t.Helper()
	svc.tdMu.Lock()
	defer svc.tdMu.Unlock()
	svc.tdSnapshot = map[string]tdProduct{"Tesouro Selic (2029)": {PUVenda: 15000, AsOfDate: asOf}}
	svc.tdSnapshotAt = svc.pluggyNow()
}

func readValued(t *testing.T, svc *Service) (map[string]models.ValuedPosition, models.ValuedPositions) {
	t.Helper()
	got, err := svc.ValuedPositions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byTicker := map[string]models.ValuedPosition{}
	for _, p := range got.Positions {
		byTicker[p.Ticker] = p
	}
	return byTicker, got
}

// positionsShown writes a position's figures as text, so a whole one can be compared with a literal.
func positionsShown(t *testing.T, p models.ValuedPosition) string {
	t.Helper()
	for _, f := range []*float64{p.AvgPrice, p.LastPrice, p.CostBRL, p.ValueBRL, p.DayChangePct, p.PnLBRL, p.PnLPct} {
		if f != nil {
			*f = math.Round(*f*1e6) / 1e6
		}
	}
	data, err := json.Marshal([]any{p.AvgPrice, p.LastPrice, p.CostBRL, p.CostNullReason, p.ValueBRL, p.DayChangePct, p.PnLBRL, p.PnLPct, p.PriceDate, p.PriceDateMeaning, p.PriceOld})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// oneOfEachType holds one position of each type, and one for each further reason a cost is null.
func oneOfEachType(t *testing.T) *Service {
	t.Helper()
	svc, _ := positionsService(t, map[string]func() (int, string){
		"/chart/PETR4.SA":   positionsQuoteBody("25", "20"),
		"/chart/HGLG11.SA":  positionsQuoteBody("110", "100"),
		"/chart/VT?":        positionsQuoteBody("120", "100"),
		"/chart/AAPL?":      positionsQuoteBody("40", "50"),
		"/chart/VALE3.SA":   positionsQuoteBody("30", "0"),
		"/chart/AAPL34.SA?": func() (int, string) { return 500, "" },
	})
	for _, p := range []connectorCostPosition{
		{"PETR4", "stock", "pluggy", 10, 20, true},
		{"HGLG11", "fii", "pluggy", 2, 100, false},
		{"AAPL34", "bdr", "pluggy", 4, 50, false},
		{"BOVA11", "etf", "pluggy", 3, 100, true},
		{"FUNDO", "fund", "pluggy", 1, 900, false},
		{"CDB", "fixed_income", "pluggy", 1, 1000, false},
		{"TDSELIC2029", "government_bond", "pluggy", 0.5, 14000, false},
		{"VT", "international_etf", "ibkr", 2, 100, false},
		{"AAPL", "international_stock", "ibkr", 1, 0, false},
		{"BOND", "international_bond", "ibkr", 1, 90, false},
		{"NODEP", "fixed_income", "pluggy", 1, 500, false},
		{"NOAMOUNT", "fixed_income", "pluggy", 1, 500, false},
		{"SHORT", "fixed_income", "pluggy", 1, 500, false},
		{"VALE3", "stock", "pluggy", 1, 30, true},
	} {
		connectorInsertPosition(t, svc, p)
	}
	positionsExec(t, svc, `UPDATE assets SET currency = 'USD' WHERE ticker IN ('VT', 'AAPL', 'BOND')`)
	lot := func(ticker string, original *float64) connectorCostLot {
		return connectorEdit(connectorDeposit(1000), func(l *connectorCostLot) { l.ticker, l.original = ticker, original })
	}
	connectorInsertLots(t, svc, []connectorCostLot{lot("CDB", connectorNum(1000)), lot("TDSELIC2029", connectorNum(7000)),
		lot("NOAMOUNT", nil), lot("SHORT", connectorNum(200))})
	positionsStoredPrice(t, svc, "FUNDO", 1000, "2041-03-10T12:00:00Z")
	// 02:00 UTC is still the day before in Brazil.
	positionsStoredPrice(t, svc, "CDB", 1020, "2041-03-15T02:00:00Z")
	positionsTable(t, svc, time.Date(2041, 3, 10, 0, 0, 0, 0, time.UTC))
	return svc
}

func TestConnectorPositionValuesByTypeAndNullReason(t *testing.T) {
	// avg price, last price, cost, cost null reason, value, day change, profit, profit %, price date, its meaning, old
	want := map[string]string{
		"PETR4":       `[20,25,200,"",250,25,50,25,"2041-03-15","recorded_by_app",false]`,
		"HGLG11":      `[null,110,null,"source_reports_no_cost",220,10,null,null,"2041-03-15","recorded_by_app",false]`,
		"AAPL34":      `[null,null,null,"source_reports_no_cost",null,null,null,null,null,"",false]`,
		"BOVA11":      `[100,null,300,"",null,null,null,null,null,"",false]`,
		"FUNDO":       `[null,1000,null,"source_reports_no_cost",1000,null,null,null,"2041-03-10","recorded_by_app",true]`,
		"CDB":         `[1000,1020,1000,"",1020,null,20,2,"2041-03-14","recorded_by_app",false]`,
		"TDSELIC2029": `[14000,15000,7000,"",7500,null,500,7.142857,"2041-03-10","price_table_date",false]`,
		"VT":          `[100,120,1050,"",1260,20,210,20,"2041-03-15","recorded_by_app",false]`,
		"AAPL":        `[null,40,null,"broker_reports_no_cost",210,-20,null,null,"2041-03-15","recorded_by_app",false]`,
		"BOND":        `[90,null,472.5,"",null,null,null,null,null,"",false]`,
		"NODEP":       `[null,null,null,"no_deposit_counts",null,null,null,null,null,"",false]`,
		"NOAMOUNT":    `[null,null,null,"deposit_without_amount",null,null,null,null,null,"",false]`,
		"SHORT":       `[null,null,null,"deposits_do_not_add_up",null,null,null,null,null,"",false]`,
		"VALE3":       `[30,30,30,"",30,null,0,0,"2041-03-15","recorded_by_app",false]`,
	}
	got, _ := readValued(t, oneOfEachType(t))
	if len(got) != len(want) {
		t.Fatalf("positions=%d want %d", len(got), len(want))
	}
	for ticker, shown := range want {
		if s := positionsShown(t, got[ticker]); s != shown {
			t.Errorf("%s: got %s want %s", ticker, s, shown)
		}
	}
}

func TestConnectorPositionLotCostIsNullWhileDepositsMayBeOutdated(t *testing.T) {
	svc, _ := positionsService(t, nil)
	connectorInsertPosition(t, svc, connectorCostPosition{"CDB", "fixed_income", "pluggy", 1, 1000, false})
	connectorInsertLots(t, svc, []connectorCostLot{connectorEdit(connectorDeposit(1000), func(l *connectorCostLot) { l.syncedAt = connectorOlderSync })})
	positionsStoredPrice(t, svc, "CDB", 1020, "2041-03-15T11:00:00Z")
	got, _ := readValued(t, svc)
	want := `[null,1020,null,"deposits_may_be_outdated",1020,null,null,null,"2041-03-15","recorded_by_app",false]`
	if s := positionsShown(t, got["CDB"]); s != want {
		t.Fatalf("got %s want %s", s, want)
	}
}

func TestConnectorPositionFiguresEqualThePages(t *testing.T) {
	svc := oneOfEachType(t)
	got, _ := readValued(t, svc)
	page, err := svc.GetPositions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	compared := 0
	for _, w := range page {
		g := got[w.Ticker]
		if g.AvgPrice == nil || g.LastPrice == nil || g.CostBRL == nil || g.ValueBRL == nil || g.PnLBRL == nil || g.PnLPct == nil {
			continue
		}
		compared++
		if *g.AvgPrice != w.AvgPrice || *g.LastPrice != *w.LastPrice || *g.CostBRL != w.CostBasisBRL || *g.ValueBRL != w.MarketValueBRL ||
			*g.PnLBRL != w.PnLBRL || *g.PnLPct != *w.PnLPct {
			t.Errorf("%s: got %s page %+v", w.Ticker, positionsShown(t, g), w)
		}
		if g.DayChangePct != nil && *g.DayChangePct != *w.DayChangePct {
			t.Errorf("%s: day change %v page %v", w.Ticker, *g.DayChangePct, *w.DayChangePct)
		}
	}
	if compared != 5 {
		t.Fatalf("compared %d positions, want 5", compared)
	}
}

func TestConnectorPositionTreasuryPriceDateAndAge(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2041, 3, d, 0, 0, 0, 0, time.UTC) }
	cases := []struct {
		name   string
		now    time.Time
		table  *time.Time
		stored bool
		want   string
	}{
		{"5 days", connectorStart, ptrTime(day(10)), false, `"2041-03-10","price_table_date",false`},
		{"6 days", connectorStart, ptrTime(day(9)), false, `"2041-03-09","price_table_date",true`},
		// 01:00 UTC on the 15th is still the 14th in Brazil.
		{"5 days in Brazil", time.Date(2041, 3, 15, 1, 0, 0, 0, time.UTC), ptrTime(day(9)), false, `"2041-03-09","price_table_date",false`},
		{"table with no date", connectorStart, &time.Time{}, false, `null,"",true`},
		{"stored price", connectorStart, nil, true, `null,"",true`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc, _ := positionsService(t, nil)
			newConnectorClock(svc, c.now)
			connectorInsertPosition(t, svc, connectorCostPosition{"TDSELIC2029", "government_bond", "pluggy", 1, 1, false})
			if c.table != nil {
				positionsTable(t, svc, *c.table)
			}
			if c.stored {
				// A recording time that must not be shown as the price's date.
				positionsStoredPrice(t, svc, "TDSELIC2029", 15000, "2041-03-15T11:00:00Z")
			}
			got, _ := readValued(t, svc)
			waitConnectorRefresh(t, svc)
			p := got["TDSELIC2029"]
			data, err := json.Marshal([]any{p.PriceDate, p.PriceDateMeaning, p.PriceOld})
			if err != nil || string(data) != "["+c.want+"]" {
				t.Fatalf("got %s, %v; want [%s]", data, err, c.want)
			}
		})
	}
}

func ptrTime(at time.Time) *time.Time { return &at }

func TestConnectorPositionTableDateIsNotSentToTheSite(t *testing.T) {
	data, err := json.Marshal(Quote{TableDate: time.Date(2041, 3, 10, 0, 0, 0, 0, time.UTC)})
	if err != nil || strings.Contains(string(data), "2041") {
		t.Fatalf("quote=%s, %v", data, err)
	}
}

func TestConnectorPositionDollarRate(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		staleBy time.Duration
		want    string
	}{
		{"fetched", 200, 0, `{"rate":5.25,"source":"awesomeapi","date":"2041-03-14","old":false}`},
		{"kept after a failure", 200, 2 * time.Hour, `{"rate":5.25,"source":"awesomeapi","date":"2041-03-14","old":true}`},
		{"estimate", 503, 0, `{"rate":5.5,"source":"fixed_estimate","date":null,"old":false}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			status := c.status
			rate := func() (int, string) { return status, `{"USDBRL":{"bid":"5.25"}}` }
			svc, _ := positionsService(t, map[string]func() (int, string){"awesomeapi": rate})
			// 02:00 UTC is still the day before in Brazil.
			at := time.Date(2041, 3, 15, 2, 0, 0, 0, time.UTC)
			clock := newConnectorClock(svc, at)
			connectorInsertPosition(t, svc, connectorCostPosition{"BOND", "international_bond", "ibkr", 2, 10, false})
			positionsStoredPrice(t, svc, "BOND", 10, "2041-03-15T01:00:00Z")
			positionsExec(t, svc, `UPDATE assets SET currency = 'USD'`)
			got, all := readValued(t, svc)
			if c.staleBy > 0 {
				status = 503
				clock.set(at.Add(c.staleBy))
				got, all = readValued(t, svc)
			}
			data, err := json.Marshal(all.DollarRate)
			if err != nil || string(data) != c.want {
				t.Fatalf("rate=%s, %v; want %s", data, err, c.want)
			}
			if value := *got["BOND"].ValueBRL; value != 2*10*all.DollarRate.Rate {
				t.Fatalf("value=%v at rate %v", value, all.DollarRate.Rate)
			}
		})
	}
}

// positionsAt stores one position of source, last written at updated.
func positionsAt(t *testing.T, svc *Service, ticker, source, updated string) {
	t.Helper()
	connectorInsertPosition(t, svc, connectorCostPosition{ticker, "stock", source, 2, 10, false})
	positionsExec(t, svc, `UPDATE positions SET last_updated = ? WHERE asset_id = (SELECT id FROM assets WHERE ticker = ?)`, updated, ticker)
}

func checkMarked(t *testing.T, svc *Service, want ...string) {
	t.Helper()
	_, all := readValued(t, svc)
	got := map[string]bool{}
	for _, p := range all.Positions {
		if p.MissingFromLatestSync {
			got[p.Ticker] = true
		}
	}
	if len(got) != len(want) {
		t.Fatalf("marked=%v want %v", got, want)
	}
	for _, ticker := range want {
		if !got[ticker] {
			t.Fatalf("marked=%v want %v", got, want)
		}
	}
}

func TestConnectorPositionMissingBeforeTheSyncStartIsMarked(t *testing.T) {
	svc, _ := positionsService(t, nil)
	positionsAt(t, svc, "OLD1", "pluggy", "2041-03-15T09:59:59Z")
	positionsAt(t, svc, "OLD2", "pluggy", "2041-03-15T09:59:59Z")
	// The job ends at 10:05: only its start counts.
	positionsAt(t, svc, "SAME", "pluggy", "2041-03-15T10:00:00Z")
	positionsExec(t, svc, `INSERT INTO position_snapshots(snapshot_date, ticker, asset_type, currency, quantity, avg_price, cost_basis_brl, market_value_brl, quote_status, captured_at)
		VALUES('2041-03-14', 'BACK3', 'stock', 'BRL', 1, 10, 10, 10, 'live', '2041-03-14T12:00:00Z')`)
	if err := svc.RestorePosition(context.Background(), "BACK3"); err != nil {
		t.Fatal(err)
	}
	waitForSnapshot(t, svc, "2041-03-15")
	checkMarked(t, svc, "OLD1", "OLD2")
}

// waitForSnapshot waits for the snapshot a restore takes in the background.
func waitForSnapshot(t *testing.T, svc *Service, day string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for n := 0; n == 0; time.Sleep(5 * time.Millisecond) {
		if err := svc.DB.QueryRow(`SELECT COUNT(*) FROM position_snapshots WHERE snapshot_date = ?`, day).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatal("no snapshot")
		}
	}
}

func TestConnectorPositionMissingLooksOnlyAtItsOwnSource(t *testing.T) {
	cases := []struct{ name, newer, marked string }{
		{"newer ibkr sync", "ibkr", "BROKER"},
		{"newer pluggy sync", "pluggy", "BANK"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc, _ := positionsService(t, nil)
			older := "pluggy"
			if c.newer == "pluggy" {
				older = "ibkr"
			}
			positionsExec(t, svc, `DELETE FROM import_jobs`)
			connectorJob(t, svc, older, "completed", "2041-03-15T09:00:00Z", "2041-03-15T09:05:00Z")
			connectorJob(t, svc, c.newer, "completed", "2041-03-15T11:00:00Z", "2041-03-15T11:05:00Z")
			positionsAt(t, svc, "BANK", "pluggy", "2041-03-15T10:00:00Z")
			positionsAt(t, svc, "BROKER", "ibkr", "2041-03-15T10:00:00Z")
			checkMarked(t, svc, c.marked)
		})
	}
}

func TestConnectorPositionMissingAfterAnEmptyBrokerSync(t *testing.T) {
	svc, _ := positionsService(t, nil)
	positionsAt(t, svc, "VT", "ibkr", "2041-03-14T10:00:00Z")
	positionsAt(t, svc, "BND", "ibkr", "2041-03-14T10:00:00Z")
	connectorJob(t, svc, "ibkr", "completed", "2041-03-15T11:00:00Z", "2041-03-15T11:05:00Z")
	checkMarked(t, svc, "VT", "BND")
}

func TestConnectorPositionMissingNeedsACompletedSync(t *testing.T) {
	svc, _ := positionsService(t, nil)
	positionsExec(t, svc, `DELETE FROM import_jobs`)
	connectorJob(t, svc, "pluggy", "failed", "2041-03-15T11:00:00Z", "2041-03-15T11:05:00Z")
	positionsAt(t, svc, "BANK", "pluggy", "2041-03-14T10:00:00Z")
	positionsAt(t, svc, "BROKER", "ibkr", "2041-03-14T10:00:00Z")
	checkMarked(t, svc)
}

func TestConnectorPositionMissingUnchangedByALaterFailedSync(t *testing.T) {
	svc, _ := positionsService(t, nil)
	positionsAt(t, svc, "OLD1", "pluggy", "2041-03-15T09:00:00Z")
	positionsAt(t, svc, "SEEN", "pluggy", "2041-03-15T10:00:30Z")
	checkMarked(t, svc, "OLD1")
	connectorJob(t, svc, "pluggy", "failed", "2041-03-15T11:00:00Z", "2041-03-15T11:05:00Z")
	connectorJob(t, svc, "pluggy", "running", "2041-03-15T11:30:00Z", "2041-03-15T11:30:00Z")
	checkMarked(t, svc, "OLD1")
}

func TestConnectorPositionMissingSurvivesATypedAverage(t *testing.T) {
	svc, _ := positionsService(t, nil)
	positionsAt(t, svc, "OLD1", "pluggy", "2041-03-15T09:00:00Z")
	price := 12.0
	if err := svc.SetManualAvgPrice(context.Background(), "OLD1", &price); err != nil {
		t.Fatal(err)
	}
	checkMarked(t, svc, "OLD1")
}

func TestConnectorPositionMissingChangesNoFigure(t *testing.T) {
	svc, _ := positionsService(t, map[string]func() (int, string){"/chart/OLD1.SA": positionsQuoteBody("25", "20")})
	positionsAt(t, svc, "OLD1", "pluggy", "2041-03-15T09:00:00Z")
	positionsExec(t, svc, `UPDATE positions SET avg_price_manual = avg_price`)
	marked, _ := readValued(t, svc)
	positionsExec(t, svc, `UPDATE positions SET last_updated = '2041-03-15T10:00:30Z'`)
	seen, _ := readValued(t, svc)
	if !marked["OLD1"].MissingFromLatestSync || seen["OLD1"].MissingFromLatestSync {
		t.Fatalf("marks: %v then %v", marked["OLD1"].MissingFromLatestSync, seen["OLD1"].MissingFromLatestSync)
	}
	want := `[10,25,20,"",50,25,30,150,"2041-03-15","recorded_by_app",false]`
	for _, p := range []models.ValuedPosition{marked["OLD1"], seen["OLD1"]} {
		if s := positionsShown(t, p); s != want {
			t.Fatalf("got %s want %s", s, want)
		}
	}
}

// spyConnector runs before ahead of every statement, so a test can act between two reads.
type spyConnector struct {
	driver driver.Driver
	path   string
	before func(query string)
}

func (c spyConnector) Connect(context.Context) (driver.Conn, error) {
	conn, err := c.driver.Open(c.path)
	return spyConn{conn, c.before}, err
}

func (c spyConnector) Driver() driver.Driver { return c.driver }

// spyConn hides the connection's direct query methods, so every statement is prepared.
type spyConn struct {
	driver.Conn
	before func(query string)
}

func (c spyConn) Prepare(query string) (driver.Stmt, error) {
	c.before(query)
	return c.Conn.Prepare(query)
}

func TestConnectorPositionMissingSyncsAreReadBeforePositions(t *testing.T) {
	svc, _ := positionsService(t, nil)
	positionsAt(t, svc, "SEEN", "pluggy", "2041-03-15T10:00:30Z")
	var seq, name, path string
	if err := svc.DB.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &path); err != nil {
		t.Fatal(err)
	}
	direct, finished := svc.DB, false
	svc.DB = sql.OpenDB(spyConnector{direct.Driver(), path, func(query string) {
		// A later sync completes just as the positions are about to be read.
		if !finished && strings.Contains(query, "FROM positions p") && strings.Contains(query, "asset_metadata") {
			finished = true
			connectorJob(t, &Service{DB: direct}, "pluggy", "completed", "2041-03-15T11:00:00Z", "2041-03-15T11:05:00Z")
		}
	}})
	t.Cleanup(func() { _ = svc.DB.Close() })
	checkMarked(t, svc)
	if !finished {
		t.Fatal("the positions query was never seen")
	}
}

func TestConnectorPositionDayChangeNeedsACurrentPrice(t *testing.T) {
	cases := []struct {
		name string
		// synced is the price a sync writes over PETR4's stored one, keeping its previous close.
		synced float64
		last   float64
		// pageChange is the day change the page gives for the old price.
		pageChange float64
	}{
		{"stored price", 0, 25, 25},
		{"price replaced by a sync", 30, 30, 50},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			petr := positionsQuoteBody("25", "20")
			down := false
			svc, _ := positionsService(t, map[string]func() (int, string){
				"/chart/PETR4.SA": func() (int, string) {
					if down {
						return 500, ""
					}
					return petr()
				},
				"/chart/VALE3.SA": positionsQuoteBody("44", "40"),
			})
			clock := newConnectorClock(svc, connectorStart)
			connectorInsertPosition(t, svc, connectorCostPosition{"PETR4", "stock", "pluggy", 1, 10, true})
			connectorInsertPosition(t, svc, connectorCostPosition{"VALE3", "stock", "pluggy", 1, 10, false})
			current, _ := readValued(t, svc)
			if change := current["PETR4"].DayChangePct; change == nil || *change != 25 {
				t.Fatalf("day change while current=%v want 25", change)
			}

			if c.synced > 0 {
				holding := models.HoldingPayload{Ticker: "PETR4", AssetType: "stock", Quantity: 1, AveragePrice: 10, LastPrice: c.synced}
				if err := svc.upsertHoldingsMode(context.Background(), []models.HoldingPayload{holding}, "pluggy", false); err != nil {
					t.Fatal(err)
				}
			}
			down = true
			// Past the price cache.
			clock.set(connectorStart.Add(2 * time.Minute))
			got, _ := readValued(t, svc)

			page, err := svc.GetPositions(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			var shown models.PositionResponse
			for _, p := range page {
				if p.Ticker == "PETR4" {
					shown = p
				}
			}
			// Without a change on the page, a null one would prove nothing.
			if shown.DayChangePct == nil || *shown.DayChangePct != c.pageChange {
				t.Fatalf("page day change=%v want %v", shown.DayChangePct, c.pageChange)
			}

			old := got["PETR4"]
			if old.ValueBRL == nil || old.PnLBRL == nil || old.LastPrice == nil ||
				*old.LastPrice != *shown.LastPrice || *old.ValueBRL != shown.MarketValueBRL || *old.PnLBRL != shown.PnLBRL {
				t.Fatalf("old price: got %s page %+v", positionsShown(t, old), shown)
			}
			if !old.PriceOld || old.LastPrice == nil || *old.LastPrice != c.last || old.DayChangePct != nil {
				t.Errorf("old price: got %s want last %v, old, no day change", positionsShown(t, old), c.last)
			}
			fresh := got["VALE3"]
			if fresh.PriceOld || fresh.DayChangePct == nil || *fresh.DayChangePct != 10 {
				t.Errorf("current price: got %s want day change 10", positionsShown(t, fresh))
			}
		})
	}
}
