package services

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

// connectorClock fixes the service clock far from the real one and lets a test move it.
type connectorClock struct{ at atomic.Pointer[time.Time] }

func newConnectorClock(svc *Service, at time.Time) *connectorClock {
	c := &connectorClock{}
	c.set(at)
	svc.now = func() time.Time { return *c.at.Load() }
	return c
}

func (c *connectorClock) set(at time.Time) { c.at.Store(&at) }

var connectorStart = time.Date(2041, 3, 15, 12, 0, 0, 0, time.UTC)

const connectorTreasuryCSV = "Tipo Titulo;Data Vencimento;Data Base;Taxa Compra Manha;Taxa Venda Manha;PU Compra Manha;PU Venda Manha;PU Base Manha\n" +
	"Tesouro Selic;01/03/2029;01/09/2026;0,1;0,2;15000,00;14990,00;14990,00\n"

// waitConnectorRefresh waits for a background table download to finish.
func waitConnectorRefresh(t *testing.T, svc *Service) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		svc.tdMu.Lock()
		running := svc.tdRefreshing
		svc.tdMu.Unlock()
		if !running {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("table download did not finish")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestConnectorPriceExpiresAtItsLimit(t *testing.T) {
	cached := []struct {
		name  string
		after time.Duration
		hits  int
	}{
		{"just before", time.Minute - time.Nanosecond, 1},
		{"at the limit", time.Minute, 1},
		{"just after", time.Minute + time.Nanosecond, 2},
	}
	for _, c := range cached {
		t.Run("cached "+c.name, func(t *testing.T) {
			ft := &fakeTransport{hits: map[string]int{}, routes: map[string]func() (int, string){
				"/chart/PETR4.SA": func() (int, string) { return 200, yahooBody("BRL", 40) },
			}}
			svc := newQuoteTestService(t, ft)
			clock := newConnectorClock(svc, connectorStart)
			req := []quoteRequest{{AssetID: 1, Ticker: "PETR4", Currency: "BRL", AssetType: "stock"}}
			got := svc.FetchQuotes(context.Background(), req)["PETR4"]
			if !got.FetchedAt.Equal(connectorStart) {
				t.Fatalf("FetchedAt=%v want %v", got.FetchedAt, connectorStart)
			}
			clock.set(connectorStart.Add(c.after))
			svc.FetchQuotes(context.Background(), req)
			if n := ft.count("/chart/PETR4.SA"); n != c.hits {
				t.Fatalf("fetches=%d want %d", n, c.hits)
			}
		})
	}

	imported := []struct {
		name   string
		after  time.Duration
		status string
	}{
		{"just before", 48*time.Hour - time.Second, "live"},
		{"at the limit", 48 * time.Hour, "live"},
		{"just after", 48*time.Hour + time.Second, "stale"},
	}
	for _, c := range imported {
		t.Run("imported "+c.name, func(t *testing.T) {
			svc := newTestService(t)
			seedFullPosition(t, svc, "FUNDO", "fund", 1, 1, "", "pluggy", false, 0)
			if _, err := svc.DB.Exec(`INSERT INTO asset_quotes(asset_id, last_price, currency, fetched_at) VALUES(1, 2, 'BRL', '2041-03-15T12:00:00Z')`); err != nil {
				t.Fatal(err)
			}
			newConnectorClock(svc, connectorStart.Add(c.after))
			got, err := svc.GetPositions(context.Background())
			if err != nil || len(got) != 1 || got[0].QuoteStatus != c.status {
				t.Fatalf("got %+v, %v; want status %s", got, err, c.status)
			}
		})
	}
}

func TestConnectorRateExpiresAtItsLimit(t *testing.T) {
	cases := []struct {
		name   string
		status int
		limit  time.Duration
		want   float64
	}{
		{"fetched rate", 200, time.Hour, 5.25},
		{"failed fetch", 503, 15 * time.Minute, 5.5},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ft := &fakeTransport{hits: map[string]int{}, routes: map[string]func() (int, string){
				"awesomeapi":  func() (int, string) { return c.status, `{"USDBRL":{"bid":"5.25"}}` },
				"frankfurter": func() (int, string) { return 503, "" },
			}}
			svc := newQuoteTestService(t, ft)
			clock := newConnectorClock(svc, connectorStart)
			for _, step := range []struct {
				after time.Duration
				hits  int
			}{{0, 1}, {c.limit - time.Nanosecond, 1}, {c.limit, 2}} {
				clock.set(connectorStart.Add(step.after))
				if rate := svc.getUSDToBRL(context.Background()); rate != c.want {
					t.Fatalf("after %v: rate=%v want %v", step.after, rate, c.want)
				}
				if n := ft.count("awesomeapi"); n != step.hits {
					t.Fatalf("after %v: fetches=%d want %d", step.after, n, step.hits)
				}
			}
		})
	}
}

func TestConnectorTreasuryTableExpiresAtItsLimit(t *testing.T) {
	const ttl = 6 * time.Hour
	cases := []struct {
		name  string
		after time.Duration
		hits  int
	}{
		{"just before", ttl - time.Nanosecond, 1},
		{"at the limit", ttl, 1},
		{"just after", ttl + time.Nanosecond, 2},
	}
	setup := func(t *testing.T, dir string) (*Service, *fakeTransport, *connectorClock) {
		ft := &fakeTransport{hits: map[string]int{}, routes: map[string]func() (int, string){
			"PrecoTaxaTesouroDireto": func() (int, string) { return 200, connectorTreasuryCSV },
		}}
		svc := newQuoteTestService(t, ft)
		svc.Config.TesouroDiretoTTL = ttl
		svc.Config.DataCacheDir = dir
		return svc, ft, newConnectorClock(svc, connectorStart)
	}
	for _, c := range cases {
		t.Run("in memory "+c.name, func(t *testing.T) {
			svc, ft, clock := setup(t, t.TempDir())
			svc.refreshTesouroDireto()
			clock.set(connectorStart.Add(c.after))
			q, err := svc.fetchTesouroDiretoQuote(context.Background(), "TDSELIC2029")
			if err != nil || q.LastPrice != 14990 || !q.FetchedAt.Equal(connectorStart.Add(c.after)) {
				t.Fatalf("got %+v, %v", q, err)
			}
			waitConnectorRefresh(t, svc)
			if n := ft.count("PrecoTaxaTesouroDireto"); n != c.hits {
				t.Fatalf("downloads=%d want %d", n, c.hits)
			}
		})
		t.Run("from disk "+c.name, func(t *testing.T) {
			dir := t.TempDir()
			first, _, _ := setup(t, dir)
			first.refreshTesouroDireto()
			data, err := os.ReadFile(first.tesouroDiretoCachePath())
			var entry tdDiskEntry
			if err == nil {
				err = json.Unmarshal(data, &entry)
			}
			if err != nil || !entry.SnapshotAt.Equal(connectorStart) {
				t.Fatalf("saved at %v, %v; want %v", entry.SnapshotAt, err, connectorStart)
			}
			svc, ft, clock := setup(t, dir)
			clock.set(connectorStart.Add(c.after))
			svc.WarmTesouroDireto()
			waitConnectorRefresh(t, svc)
			if n := ft.count("PrecoTaxaTesouroDireto"); n != c.hits-1 {
				t.Fatalf("downloads=%d want %d", n, c.hits-1)
			}
		})
	}
}

func TestConnectorFailureMarkExpiresAtItsLimit(t *testing.T) {
	cases := []struct {
		name  string
		after time.Duration
		hits  int
	}{
		{"just before", 30*time.Minute - time.Nanosecond, 1},
		{"at the limit", 30 * time.Minute, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ft := &fakeTransport{hits: map[string]int{}, routes: map[string]func() (int, string){
				"/chart/PETR4.SA": func() (int, string) { return http.StatusServiceUnavailable, "" },
			}}
			svc := newQuoteTestService(t, ft)
			clock := newConnectorClock(svc, connectorStart)
			req := []quoteRequest{{AssetID: 1, Ticker: "PETR4", Currency: "BRL", AssetType: "stock"}}
			svc.FetchQuotes(context.Background(), req)
			clock.set(connectorStart.Add(c.after))
			svc.FetchQuotes(context.Background(), req)
			if n := ft.count("/chart/PETR4.SA"); n != c.hits {
				t.Fatalf("fetches=%d want %d", n, c.hits)
			}
		})
	}
}

func TestConnectorRemovedWindowExpiresAtItsLimit(t *testing.T) {
	// 01:00 UTC on 2041-03-30 is still 2041-03-29 in Brazil.
	lastDay := time.Date(2041, 3, 30, 1, 0, 0, 0, time.UTC)
	cases := []struct {
		name    string
		now     time.Time
		removed int
	}{
		{"last day", lastDay, 1},
		{"last instant", time.Date(2041, 3, 30, 2, 59, 59, 0, time.UTC), 1},
		{"at the limit", time.Date(2041, 3, 30, 3, 0, 0, 0, time.UTC), 0},
	}
	seed := func(t *testing.T, now time.Time) *Service {
		svc := newTestService(t)
		if _, err := svc.DB.Exec(`INSERT INTO position_snapshots(snapshot_date, ticker, asset_type, currency, quantity, avg_price, cost_basis_brl, market_value_brl, quote_status, captured_at)
			VALUES('2041-03-15', 'PETR4', 'stock', 'BRL', 1, 10, 10, 12, 'live', '2041-03-15T12:00:00Z')`); err != nil {
			t.Fatal(err)
		}
		newConnectorClock(svc, now)
		return svc
	}
	text := func(t *testing.T, svc *Service, query string) string {
		var got string
		if err := svc.DB.QueryRow(query).Scan(&got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	ctx := context.Background()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := seed(t, c.now).RecentlyRemovedPositions(ctx)
			if err != nil || len(got) != c.removed {
				t.Fatalf("got %+v, %v; want %d", got, err, c.removed)
			}
		})
	}
	t.Run("dismissal stamp", func(t *testing.T) {
		svc := seed(t, lastDay)
		if err := svc.DismissRemovedPosition(ctx, "PETR4"); err != nil {
			t.Fatal(err)
		}
		if got := text(t, svc, `SELECT dismissed_at FROM dismissed_removed_positions`); got != "2041-03-30T01:00:00Z" {
			t.Fatalf("dismissed_at=%s", got)
		}
	})
	t.Run("restore stamp", func(t *testing.T) {
		svc := seed(t, lastDay)
		// Never unlocked: the background snapshot after a restore must not run against a closing database.
		svc.snapshotMu.Lock()
		if err := svc.RestorePosition(ctx, "PETR4"); err != nil {
			t.Fatal(err)
		}
		if got := text(t, svc, `SELECT last_updated FROM positions`); got != "2041-03-30T01:00:00Z" {
			t.Fatalf("last_updated=%s", got)
		}
	})
	t.Run("snapshot day and history window", func(t *testing.T) {
		svc := newTestService(t)
		seedFullPosition(t, svc, "PETR4", "stock", 1, 10, "", "pluggy", false, 0)
		clock := newConnectorClock(svc, lastDay)
		if err := svc.SnapshotPortfolio(ctx); err != nil {
			t.Fatal(err)
		}
		got := text(t, svc, `SELECT snapshot_date || ' ' || captured_at FROM position_snapshots`)
		if got != "2041-03-29 2041-03-30T01:00:00Z" {
			t.Fatalf("snapshot=%s", got)
		}
		for _, step := range []struct {
			now    time.Time
			points int
		}{
			{time.Date(2041, 3, 31, 2, 59, 59, 0, time.UTC), 1},
			{time.Date(2041, 3, 31, 3, 0, 0, 0, time.UTC), 0},
		} {
			clock.set(step.now)
			resp, err := svc.GetPortfolioHistory(ctx, 2)
			if err != nil || len(resp.Points) != step.points {
				t.Fatalf("at %v: got %+v, %v; want %d points", step.now, resp.Points, err, step.points)
			}
		}
	})
}

func TestConnectorPriceAndRateAddresses(t *testing.T) {
	cases := []struct{ name, got, want string }{
		{"stock prices", yahooChartURL, "https://query1.finance.yahoo.com/v8/finance/chart/%s?interval=1d&range=1d"},
		{"first rate", awesomeUSDBRLURL, "https://economia.awesomeapi.com.br/json/last/USD-BRL"},
		{"second rate", frankfurterUSDBRLURL, "https://api.frankfurter.dev/v1/latest?from=USD&to=BRL"},
		{"treasury table", tesouroDiretoCSVURL, "https://www.tesourotransparente.gov.br/ckan/dataset/df56aa42-484a-4a59-8184-7676580c81e3/resource/796d2059-14e9-44e3-80c9-2d9e30b405c1/download/PrecoTaxaTesouroDireto.csv"},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s: %q want %q", c.name, c.got, c.want)
		}
	}
}
