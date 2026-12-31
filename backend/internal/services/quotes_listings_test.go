package services

import (
	"context"
	"net/http"
	"testing"
)

// zzzqListings answers the Yahoo symbols of the fake ticker ZZZQ. Route keys
// end with `?` so `/chart/ZZZQ?` does not also match `/chart/ZZZQ.AS?`.
func zzzqListings(routes map[string]func() (int, string)) *fakeTransport {
	return &fakeTransport{hits: map[string]int{}, routes: routes}
}

func zzzqNotListed() (int, string) { return http.StatusNotFound, "" }

func zzzqQuote(currency string, price float64) func() (int, string) {
	return func() (int, string) { return http.StatusOK, yahooBody(currency, price) }
}

func TestYahooFallbackListings(t *testing.T) {
	ctx := context.Background()

	t.Run("usd ticker priced from amsterdam listing", func(t *testing.T) {
		ft := zzzqListings(map[string]func() (int, string){
			"/chart/ZZZQ?":    zzzqNotListed,
			"/chart/ZZZQ.L?":  zzzqNotListed,
			"/chart/ZZZQ.AS?": zzzqQuote("USD", 10),
		})
		q, err := newQuoteTestService(t, ft).fetchYahooQuote(ctx, "ZZZQ", "USD", "international_etf")
		if err != nil || q.LastPrice != 10 || q.Currency != "USD" {
			t.Fatalf("got %+v, %v; want price 10 from .AS", q, err)
		}
	})

	t.Run("usd ticker priced from swiss listing", func(t *testing.T) {
		ft := zzzqListings(map[string]func() (int, string){
			"/chart/ZZZQ?":    zzzqNotListed,
			"/chart/ZZZQ.L?":  zzzqNotListed,
			"/chart/ZZZQ.AS?": zzzqNotListed,
			"/chart/ZZZQ.SW?": zzzqQuote("USD", 20),
		})
		q, err := newQuoteTestService(t, ft).fetchYahooQuote(ctx, "ZZZQ", "USD", "international_stock")
		if err != nil || q.LastPrice != 20 || q.Currency != "USD" {
			t.Fatalf("got %+v, %v; want price 20 from .SW", q, err)
		}
	})

	t.Run("amsterdam wins when swiss also quotes usd", func(t *testing.T) {
		ft := zzzqListings(map[string]func() (int, string){
			"/chart/ZZZQ?":    zzzqNotListed,
			"/chart/ZZZQ.L?":  zzzqNotListed,
			"/chart/ZZZQ.AS?": zzzqQuote("USD", 10),
			"/chart/ZZZQ.SW?": zzzqQuote("USD", 20),
		})
		q, err := newQuoteTestService(t, ft).fetchYahooQuote(ctx, "ZZZQ", "USD", "international_etf")
		if err != nil || q.LastPrice != 10 {
			t.Fatalf("got %+v, %v; want price 10 from .AS", q, err)
		}
		if ft.count("/chart/ZZZQ.SW?") != 0 {
			t.Fatalf(".SW must not be requested once .AS answers: %v", ft.hits)
		}
	})

	t.Run("non usd fallbacks are skipped before a usd listing", func(t *testing.T) {
		ft := zzzqListings(map[string]func() (int, string){
			"/chart/ZZZQ?":    zzzqNotListed,
			"/chart/ZZZQ.L?":  zzzqQuote("GBP", 30),
			"/chart/ZZZQ.AS?": zzzqQuote("CHF", 40),
			"/chart/ZZZQ.SW?": zzzqQuote("USD", 50),
		})
		q, err := newQuoteTestService(t, ft).fetchYahooQuote(ctx, "ZZZQ", "USD", "international_etf")
		if err != nil || q.LastPrice != 50 || q.Currency != "USD" {
			t.Fatalf("got %+v, %v; want price 50 from .SW", q, err)
		}
	})

	t.Run("no usd listing means no price", func(t *testing.T) {
		ft := zzzqListings(map[string]func() (int, string){
			"/chart/ZZZQ?":    zzzqNotListed,
			"/chart/ZZZQ.L?":  zzzqQuote("GBP", 30),
			"/chart/ZZZQ.AS?": zzzqQuote("CHF", 40),
			"/chart/ZZZQ.SW?": zzzqQuote("CHF", 50),
		})
		if q, err := newQuoteTestService(t, ft).fetchYahooQuote(ctx, "ZZZQ", "USD", "international_etf"); err == nil {
			t.Fatalf("got %+v; want no price when no listing is in USD", q)
		}
	})

	t.Run("gbp position rejects a pence quote", func(t *testing.T) {
		ft := zzzqListings(map[string]func() (int, string){
			"/chart/ZZZQ?":   zzzqNotListed,
			"/chart/ZZZQ.L?": zzzqQuote("GBp", 450),
		})
		if q, err := newQuoteTestService(t, ft).fetchYahooQuote(ctx, "ZZZQ", "GBP", "international_etf"); err == nil {
			t.Fatalf("got %+v; a GBp quote must not price a GBP position", q)
		}
	})

	t.Run("gbp position accepts an exact gbp quote", func(t *testing.T) {
		ft := zzzqListings(map[string]func() (int, string){
			"/chart/ZZZQ?":   zzzqNotListed,
			"/chart/ZZZQ.L?": zzzqQuote("GBP", 4.5),
		})
		q, err := newQuoteTestService(t, ft).fetchYahooQuote(ctx, "ZZZQ", "GBP", "international_etf")
		if err != nil || q.LastPrice != 4.5 {
			t.Fatalf("got %+v, %v; want price 4.5 from .L", q, err)
		}
	})

	t.Run("eur position never asks amsterdam or swiss", func(t *testing.T) {
		ft := zzzqListings(map[string]func() (int, string){
			"/chart/ZZZQ?":    zzzqNotListed,
			"/chart/ZZZQ.L?":  zzzqNotListed,
			"/chart/ZZZQ.AS?": zzzqQuote("EUR", 10),
			"/chart/ZZZQ.SW?": zzzqQuote("EUR", 20),
		})
		if q, err := newQuoteTestService(t, ft).fetchYahooQuote(ctx, "ZZZQ", "EUR", "international_etf"); err == nil {
			t.Fatalf("got %+v; want no price for a EUR position with no .L listing", q)
		}
		if ft.count("/chart/ZZZQ.AS?") != 0 || ft.count("/chart/ZZZQ.SW?") != 0 {
			t.Fatalf("EUR position must not request .AS or .SW: %v", ft.hits)
		}
	})

	t.Run("remembered listing answering in another currency gives no price", func(t *testing.T) {
		ft := zzzqListings(map[string]func() (int, string){
			"/chart/ZZZQ?":    zzzqNotListed,
			"/chart/ZZZQ.L?":  zzzqNotListed,
			"/chart/ZZZQ.AS?": zzzqNotListed,
			"/chart/ZZZQ.SW?": zzzqSequence(zzzqQuote("USD", 20), zzzqQuote("CHF", 20)),
		})
		svc := newQuoteTestService(t, ft)
		if q, err := svc.fetchYahooQuote(ctx, "ZZZQ", "USD", "international_etf"); err != nil || q.LastPrice != 20 {
			t.Fatalf("first lookup got %+v, %v; want price 20 from .SW", q, err)
		}
		if q, err := svc.fetchYahooQuote(ctx, "ZZZQ", "USD", "international_etf"); err == nil {
			t.Fatalf("second lookup got %+v; a CHF answer from the remembered .SW must not price a USD position", q)
		}
	})

	t.Run("later lookup after a rejected remembered listing tries all listings again", func(t *testing.T) {
		ft := zzzqListings(map[string]func() (int, string){
			"/chart/ZZZQ?":    zzzqNotListed,
			"/chart/ZZZQ.L?":  zzzqNotListed,
			"/chart/ZZZQ.AS?": zzzqSequence(zzzqQuote("USD", 10), zzzqQuote("CHF", 10), zzzqQuote("CHF", 10)),
			"/chart/ZZZQ.SW?": zzzqQuote("USD", 30),
		})
		svc := newQuoteTestService(t, ft)
		if q, err := svc.fetchYahooQuote(ctx, "ZZZQ", "USD", "international_etf"); err != nil || q.LastPrice != 10 {
			t.Fatalf("first lookup got %+v, %v; want price 10 from .AS", q, err)
		}
		if _, err := svc.fetchYahooQuote(ctx, "ZZZQ", "USD", "international_etf"); err == nil {
			t.Fatal("second lookup must not price a USD position from a CHF .AS answer")
		}
		q, err := svc.fetchYahooQuote(ctx, "ZZZQ", "USD", "international_etf")
		if err != nil || q.LastPrice != 30 || q.Currency != "USD" {
			t.Fatalf("third lookup got %+v, %v; want price 30 from .SW after forgetting .AS: %v", q, err, ft.hits)
		}
		if ft.count("/chart/ZZZQ.SW?") == 0 {
			t.Fatalf(".SW must be tried again once the remembered .AS is forgotten: %v", ft.hits)
		}
	})
}

// zzzqSequence answers with each response in turn, then repeats the last one.
func zzzqSequence(responses ...func() (int, string)) func() (int, string) {
	n := 0
	return func() (int, string) {
		r := responses[len(responses)-1]
		if n < len(responses) {
			r = responses[n]
		}
		n++
		return r()
	}
}
