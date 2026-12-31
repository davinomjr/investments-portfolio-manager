package services

import (
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
)

// connectorService names one outside service the fake market answers for.
type connectorService string

const (
	firstRateService  connectorService = "awesomeapi"
	secondRateService connectorService = "frankfurter"
	treasuryService   connectorService = "tesouro"
	petrService       connectorService = "PETR4"
	appleService      connectorService = "AAPL"
	valeService       connectorService = "VALE3"
)

// connectorMarket answers every price and rate request. A held service does not answer until released.
type connectorMarket struct {
	mu     sync.Mutex
	held   map[connectorService]chan struct{}
	hits   map[connectorService]int
	active int
}

func connectorServiceOf(url string) connectorService {
	for _, s := range []connectorService{firstRateService, secondRateService, treasuryService, petrService, appleService, valeService} {
		if strings.Contains(url, string(s)) {
			return s
		}
	}
	return connectorService(url)
}

func (m *connectorMarket) RoundTrip(req *http.Request) (*http.Response, error) {
	name := connectorServiceOf(req.URL.String())
	m.mu.Lock()
	m.hits[name]++
	m.active++
	held := m.held[name]
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.active--
		m.mu.Unlock()
	}()
	if held != nil {
		select {
		case <-held:
		case <-req.Context().Done():
		}
	}
	if err := req.Context().Err(); err != nil {
		return nil, err
	}
	var body string
	switch name {
	case firstRateService:
		body = `{"USDBRL":{"bid":"5.25"}}`
	case secondRateService:
		body = `{"rates":{"BRL":5.75}}`
	case treasuryService:
		body = connectorTreasuryCSV
	case appleService:
		body = yahooBody("USD", 40)
	default:
		body = yahooBody("BRL", 40)
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: req}, nil
}

// hold must run inside the test's bubble, which owns the channels.
func (m *connectorMarket) hold(services ...connectorService) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range services {
		m.held[s] = make(chan struct{})
	}
}

func (m *connectorMarket) release() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.held {
		close(c)
	}
	clear(m.held)
}

func (m *connectorMarket) requests() map[connectorService]int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return maps.Clone(m.hits)
}

func (m *connectorMarket) running() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.active
}

// newSharedPriceService must run inside a synctest bubble. Its cleanup lets every fetch end before the
// database closes.
func newSharedPriceService(t *testing.T) (*Service, *connectorMarket, *connectorClock) {
	t.Helper()
	database, err := db.OpenSQLite(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := db.Migrate(database); err != nil {
		t.Fatal(err)
	}
	svc := New(database, config.Config{DefaultUserID: 1, QuotesEnabled: true, QuotesTTL: time.Minute, QuotesHTTPTimeout: 10 * time.Minute,
		QuotesConcurrency: 8, TesouroDiretoTTL: 6 * time.Hour, DataCacheDir: t.TempDir()})
	market := &connectorMarket{held: map[connectorService]chan struct{}{}, hits: map[connectorService]int{}}
	svc.Client = &http.Client{Transport: market}
	t.Cleanup(func() {
		market.release()
		synctest.Wait()
	})
	return svc, market, newConnectorClock(svc, connectorStart)
}

func seedSharedPosition(t *testing.T, svc *Service, ticker, assetType, currency string) {
	t.Helper()
	seedFullPosition(t, svc, ticker, assetType, 1, 1, "", "pluggy", false, 0)
	if _, err := svc.DB.Exec(`UPDATE assets SET currency = ? WHERE ticker = ?`, currency, ticker); err != nil {
		t.Fatal(err)
	}
}

func seedSharedQuote(t *testing.T, svc *Service, ticker string, price float64) {
	t.Helper()
	if _, err := svc.DB.Exec(`INSERT INTO asset_quotes(asset_id, last_price, currency, fetched_at)
		SELECT id, ?, currency, '2041-03-14T12:00:00Z' FROM assets WHERE ticker = ?`, price, ticker); err != nil {
		t.Fatal(err)
	}
}

type connectorRead struct {
	rate   dollarRate
	quotes map[string]Quote
	err    error
	took   time.Duration
}

func readShared(t *testing.T, svc *Service, ctx context.Context) connectorRead {
	t.Helper()
	rows, err := svc.readPositionRows(context.Background())
	if err != nil {
		t.Error(err)
	}
	start := time.Now()
	rate, quotes, err := svc.sharedPositionPrices(ctx, rows)
	return connectorRead{rate, quotes, err, time.Since(start)}
}

// priceSeen is what a test expects of one price.
type priceSeen struct {
	price float64
	old   bool
}

func checkSharedPrices(t *testing.T, got map[string]Quote, want map[string]priceSeen) {
	t.Helper()
	seen := map[string]priceSeen{}
	for ticker, q := range got {
		seen[ticker] = priceSeen{q.LastPrice, q.Stale}
	}
	if !maps.Equal(seen, want) {
		t.Fatalf("prices=%+v want %+v", seen, want)
	}
}

func TestConnectorSharedCallsMakeOneRequestEach(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, market, _ := newSharedPriceService(t)
		seedSharedPosition(t, svc, "PETR4", "stock", "BRL")
		seedSharedPosition(t, svc, "AAPL", "international_stock", "USD")
		seedSharedPosition(t, svc, "TDSELIC2029", "government_bond", "BRL")
		market.hold(firstRateService, treasuryService, petrService, appleService)

		reads := make(chan connectorRead, 2)
		for range 2 {
			go func() { reads <- readShared(t, svc, context.Background()) }()
			synctest.Wait()
		}
		want := map[connectorService]int{firstRateService: 1, treasuryService: 1, petrService: 1, appleService: 1}
		if got := market.requests(); !maps.Equal(got, want) {
			t.Fatalf("requests=%v want %v", got, want)
		}
		market.release()
		for range 2 {
			got := <-reads
			if got.err != nil || got.rate.Rate != 5.25 || got.rate.Source != "awesomeapi" || !got.rate.FetchedAt.Equal(connectorStart) {
				t.Fatalf("rate=%+v err=%v", got.rate, got.err)
			}
			checkSharedPrices(t, got.quotes, map[string]priceSeen{"PETR4": {40, false}, "AAPL": {40, false}})
		}
		synctest.Wait()
		if got := market.requests(); !maps.Equal(got, want) {
			t.Fatalf("requests after release=%v want %v", got, want)
		}
	})
}

func TestConnectorSharedCallFetchesOnlyWhatNoFetchHas(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, market, _ := newSharedPriceService(t)
		seedSharedPosition(t, svc, "PETR4", "stock", "BRL")
		market.hold(petrService, valeService)

		reads := make(chan connectorRead, 2)
		go func() { reads <- readShared(t, svc, context.Background()) }()
		synctest.Wait()
		seedSharedPosition(t, svc, "VALE3", "stock", "BRL")
		go func() { reads <- readShared(t, svc, context.Background()) }()
		synctest.Wait()

		want := map[connectorService]int{firstRateService: 1, petrService: 1, valeService: 1}
		if got := market.requests(); !maps.Equal(got, want) {
			t.Fatalf("requests=%v want %v", got, want)
		}
		market.release()
		counts := []int{len((<-reads).quotes), len((<-reads).quotes)}
		slices.Sort(counts)
		if !slices.Equal(counts, []int{1, 2}) {
			t.Fatalf("prices per call=%v want one call with 1 and one with 2", counts)
		}
	})
}

// checkNothingFailed cuts a call off while the services hang, then loads the page.
func checkNothingFailed(t *testing.T, cutOff func() (context.Context, context.CancelFunc), wantErr error) {
	synctest.Test(t, func(t *testing.T) {
		svc, market, clock := newSharedPriceService(t)
		seedSharedPosition(t, svc, "PETR4", "stock", "BRL")
		seedSharedPosition(t, svc, "AAPL", "international_stock", "USD")
		seedSharedQuote(t, svc, "PETR4", 30)
		seedSharedQuote(t, svc, "AAPL", 20)
		market.hold(firstRateService, petrService, appleService)

		ctx, cancel := cutOff()
		defer cancel()
		got := readShared(t, svc, ctx)
		if !errors.Is(got.err, wantErr) || got.took != time.Second {
			t.Fatalf("err=%v after %v, want %v after 1s", got.err, got.took, wantErr)
		}
		synctest.Wait()
		if n := market.running(); n != 3 {
			t.Fatalf("requests still running=%d want 3", n)
		}
		market.release()
		synctest.Wait()

		// Past the price cache, so the page asks again unless a failure was marked.
		clock.set(connectorStart.Add(2 * time.Minute))
		positions, err := svc.GetPositions(context.Background())
		if err != nil || len(positions) != 2 {
			t.Fatalf("positions=%+v err=%v", positions, err)
		}
		values := map[string]float64{"PETR4": 40, "AAPL": 210}
		for _, p := range positions {
			if p.QuoteStatus != "live" || p.MarketValueBRL != values[p.Ticker] {
				t.Fatalf("%s: status=%s value=%v want live %v", p.Ticker, p.QuoteStatus, p.MarketValueBRL, values[p.Ticker])
			}
		}
		if rate := svc.currentDollarRate(); rate.Rate != 5.25 || rate.Source != "awesomeapi" {
			t.Fatalf("rate=%+v", rate)
		}
		want := map[connectorService]int{firstRateService: 1, petrService: 2, appleService: 2}
		if got := market.requests(); !maps.Equal(got, want) {
			t.Fatalf("requests=%v want %v", got, want)
		}
	})
}

func TestConnectorSharedCallCutOffByItsTimeLimitMarksNothingFailed(t *testing.T) {
	checkNothingFailed(t, func() (context.Context, context.CancelFunc) {
		return context.WithTimeout(context.Background(), time.Second)
	}, context.DeadlineExceeded)
}

func TestConnectorSharedCallLeftByTheClientMarksNothingFailed(t *testing.T) {
	checkNothingFailed(t, func() (context.Context, context.CancelFunc) {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(time.Second, cancel)
		return ctx, cancel
	}, context.Canceled)
}

func TestConnectorSharedCallUsesStoredPricesWhenServicesHang(t *testing.T) {
	cases := []struct {
		name     string
		held     []connectorService
		disabled bool
		took     time.Duration
		want     map[string]priceSeen
	}{
		{"every price hangs", []connectorService{petrService, appleService}, false, 2 * time.Second,
			map[string]priceSeen{"PETR4": {30, true}, "AAPL": {20, true}, "FUNDO": {7, false}}},
		{"one price arrives", []connectorService{appleService}, false, 2 * time.Second,
			map[string]priceSeen{"PETR4": {40, false}, "AAPL": {20, true}, "FUNDO": {7, false}}},
		{"nothing hangs", nil, false, 0,
			map[string]priceSeen{"PETR4": {40, false}, "AAPL": {40, false}, "FUNDO": {7, false}}},
		{"quotes disabled", nil, true, 0, map[string]priceSeen{"FUNDO": {7, false}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				svc, market, clock := newSharedPriceService(t)
				clock.set(time.Date(2041, 3, 15, 0, 0, 0, 0, time.UTC))
				svc.priceWait = 2 * time.Second
				svc.Config.QuotesEnabled = !c.disabled
				seedSharedPosition(t, svc, "PETR4", "stock", "BRL")
				seedSharedPosition(t, svc, "AAPL", "international_stock", "USD")
				seedSharedPosition(t, svc, "FUNDO", "fund", "BRL")
				seedSharedPosition(t, svc, "VALE3", "stock", "BRL")
				seedSharedQuote(t, svc, "PETR4", 30)
				seedSharedQuote(t, svc, "AAPL", 20)
				seedSharedQuote(t, svc, "FUNDO", 7)
				// VALE3 has no stored price, so it has none while its fetch hangs.
				market.hold(append(c.held, valeService)...)

				got := readShared(t, svc, context.Background())
				want := c.took
				if !c.disabled {
					want = 2 * time.Second
				}
				if got.err != nil || got.took != want {
					t.Fatalf("err=%v after %v, want after %v", got.err, got.took, want)
				}
				checkSharedPrices(t, got.quotes, c.want)
			})
		})
	}
}

func TestConnectorSharedCallAfterARestartMarksTheEstimate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		before, market, clock := newSharedPriceService(t)
		seedSharedPosition(t, before, "PETR4", "stock", "BRL")
		if got := readShared(t, before, context.Background()); got.rate.Rate != 5.25 {
			t.Fatalf("rate before=%+v", got.rate)
		}
		synctest.Wait()

		after := New(before.DB, before.Config)
		after.Client = before.Client
		after.now = before.now
		clock.set(connectorStart.Add(time.Minute))
		market.hold(firstRateService, petrService)
		got := readShared(t, after, context.Background())
		if want := (dollarRate{Rate: 5.5, Source: "fixed_estimate"}); got.err != nil || got.rate != want {
			t.Fatalf("rate=%+v err=%v want %+v", got.rate, got.err, want)
		}
		checkSharedPrices(t, got.quotes, map[string]priceSeen{"PETR4": {40, true}})
		market.release()
		synctest.Wait()
	})
}

func TestConnectorSharedCallDefaultLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, market, _ := newSharedPriceService(t)
		seedSharedPosition(t, svc, "PETR4", "stock", "BRL")
		market.hold(petrService)
		if got := readShared(t, svc, context.Background()); got.err != nil || got.took != 20*time.Second {
			t.Fatalf("err=%v after %v, want after 20s", got.err, got.took)
		}
		time.Sleep(3*time.Minute - 20*time.Second - time.Nanosecond)
		synctest.Wait()
		if n := market.running(); n != 1 {
			t.Fatalf("running before the limit=%d want 1", n)
		}
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		if n := market.running(); n != 0 {
			t.Fatalf("running at the limit=%d want 0", n)
		}
	})
}

func TestConnectorSharedFetchEndsAtItsLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, market, clock := newSharedPriceService(t)
		svc.priceWait, svc.priceFetchLimit = time.Second, 5*time.Second
		seedSharedPosition(t, svc, "PETR4", "stock", "BRL")
		seedSharedPosition(t, svc, "AAPL", "international_stock", "USD")
		market.hold(firstRateService, secondRateService, petrService, appleService)

		readShared(t, svc, context.Background())
		time.Sleep(4*time.Second - time.Nanosecond)
		synctest.Wait()
		if n := market.running(); n != 3 {
			t.Fatalf("running before the limit=%d want 3", n)
		}
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		if n := market.running(); n != 0 || len(svc.priceFlights) != 0 || svc.rateFlight != nil {
			t.Fatalf("left at the limit: requests=%d prices=%d rate running=%t", n, len(svc.priceFlights), svc.rateFlight != nil)
		}

		market.release()
		clock.set(connectorStart.Add(31 * time.Minute))
		before := market.requests()
		got := readShared(t, svc, context.Background())
		if got.err != nil || got.rate.Rate != 5.25 || got.rate.Source != "awesomeapi" {
			t.Fatalf("rate=%+v err=%v", got.rate, got.err)
		}
		checkSharedPrices(t, got.quotes, map[string]priceSeen{"PETR4": {40, false}, "AAPL": {40, false}})
		after := market.requests()
		for _, s := range []connectorService{firstRateService, petrService, appleService} {
			if after[s] != before[s]+1 {
				t.Fatalf("%s: requests=%d want %d", s, after[s], before[s]+1)
			}
		}
	})
}
