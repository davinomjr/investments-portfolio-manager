package services

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

type connectorCallerKey struct{}

// connectorPrices answers the rate and price requests, and records each one
// with the caller's mark found on its context.
type connectorPrices struct {
	seen    []string
	onPrice func()
}

func (p *connectorPrices) RoundTrip(req *http.Request) (*http.Response, error) {
	mark, _ := req.Context().Value(connectorCallerKey{}).(string)
	body, name := `{"USDBRL":{"bid":"5"}}`, "rate"
	if strings.Contains(req.URL.Path, "/chart/") {
		body, name = yahooBody("BRL", 40), "price"
		if p.onPrice != nil {
			p.onPrice()
		}
	}
	p.seen = append(p.seen, name+" "+mark)
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
}

func connectorLoaderService(t *testing.T, prices *connectorPrices) *Service {
	t.Helper()
	svc := newQuoteTestService(t, &fakeTransport{hits: map[string]int{}})
	svc.Client.Transport = prices
	seedFullPosition(t, svc, "PETR4", "stock", 1, 1, "", "pluggy", false, 0)
	seedFullPosition(t, svc, "FUNDO", "fund", 1, 1, "", "pluggy", false, 0)
	if _, err := svc.DB.Exec(`INSERT INTO asset_quotes(asset_id, last_price, currency, fetched_at)
		SELECT id, 2, 'BRL', '2041-03-15T12:00:00Z' FROM assets WHERE ticker = 'FUNDO'`); err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestConnectorPriceRequestsCarryTheCaller(t *testing.T) {
	cases := []struct {
		name string
		load func(*Service, context.Context) error
	}{
		{"page", func(s *Service, ctx context.Context) error { _, err := s.GetPositions(ctx); return err }},
		{"daily snapshot", (*Service).SnapshotPortfolio},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			prices := &connectorPrices{}
			svc := connectorLoaderService(t, prices)
			if err := c.load(svc, context.WithValue(context.Background(), connectorCallerKey{}, "caller")); err != nil {
				t.Fatal(err)
			}
			if want := []string{"rate caller", "price caller"}; !slices.Equal(prices.seen, want) {
				t.Fatalf("requests=%q want %q", prices.seen, want)
			}
		})
	}
}

func TestConnectorLoadStopsWithTheCaller(t *testing.T) {
	cases := []struct {
		name       string
		leaveEarly bool
		wantErr    error
		fundStatus string
	}{
		{"before the positions are read", true, context.Canceled, ""},
		// The stored price is read for the caller too, so it is not found.
		{"during the price fetch", false, nil, "missing"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			prices := &connectorPrices{onPrice: cancel}
			svc := connectorLoaderService(t, prices)
			if c.leaveEarly {
				cancel()
			}
			got, err := svc.GetPositions(ctx)
			if !errors.Is(err, c.wantErr) {
				t.Fatalf("err=%v want %v", err, c.wantErr)
			}
			status := ""
			for _, p := range got {
				if p.Ticker == "FUNDO" {
					status = p.QuoteStatus
				}
			}
			if status != c.fundStatus {
				t.Fatalf("fund status=%q want %q", status, c.fundStatus)
			}
		})
	}
}

func TestConnectorNoPositionsIsAnEmptyList(t *testing.T) {
	got, err := newTestService(t).GetPositions(context.Background())
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("got %#v, %v; want an empty list", got, err)
	}
}
