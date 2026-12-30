package services

import (
	"context"
	"time"
)

const (
	defaultPriceWait = 20 * time.Second
	// Longer than the two rate requests together, so their own limits decide first, as on the pages.
	defaultPriceFetchLimit = 3 * time.Minute
)

// priceFlight is one shared price fetch. quotes is read only after done is closed.
type priceFlight struct {
	done   chan struct{}
	quotes map[string]Quote
}

// sharedPositionPrices is positionPrices for callers that may give up: the fetches outlive ctx, so giving up
// marks nothing as failed. It waits up to priceWait, then fills what has not arrived from stored prices.
func (s *Service) sharedPositionPrices(ctx context.Context, rowsData []positionRow) (dollarRate, map[string]Quote, error) {
	requests := positionQuoteRequests(rowsData)
	rateDone := s.startSharedRate(ctx)
	flights := s.startSharedQuotes(ctx, requests)

	waits := []<-chan struct{}{rateDone}
	for _, f := range flights {
		waits = append(waits, f.done)
	}
	timer := time.NewTimer(s.priceWait)
	defer timer.Stop()
wait:
	for _, done := range waits {
		select {
		case <-done:
		case <-timer.C:
			break wait
		case <-ctx.Done():
			break wait
		}
	}
	if err := ctx.Err(); err != nil {
		return dollarRate{}, nil, err
	}

	quotes := map[string]Quote{}
	// Disabled quotes show no market price, stored or not, as on the pages.
	if s.Config.QuotesEnabled {
		for _, r := range requests {
			if q, ok := s.arrivedQuote(ctx, r, flights[r.Ticker]); ok {
				quotes[r.Ticker] = q
			}
		}
	}
	quotes = s.addImportPrices(ctx, rowsData, quotes)
	return s.currentDollarRate(), quotes, ctx.Err()
}

// arrivedQuote is the price the shared fetch has for r by now, or else the stored one, marked old.
func (s *Service) arrivedQuote(ctx context.Context, r quoteRequest, f *priceFlight) (Quote, bool) {
	if f != nil {
		select {
		case <-f.done:
			if q, ok := f.quotes[r.Ticker]; ok {
				return q, true
			}
		default:
		}
	}
	// A fetch still running for other tickers may already have cached this one.
	if q, ok := s.lookupCachedQuote(r.Ticker); ok {
		return q, true
	}
	q, ok := s.loadDBQuote(ctx, r.AssetID, r.Ticker)
	q.Stale = true
	return q, ok
}

// detachedFetchContext keeps ctx's values but not its end.
func (s *Service) detachedFetchContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), s.priceFetchLimit)
}

// startSharedRate starts a dollar rate fetch, or joins the running one. The channel closes when it ends.
func (s *Service) startSharedRate(ctx context.Context) <-chan struct{} {
	s.sharedMu.Lock()
	defer s.sharedMu.Unlock()
	if s.rateFlight != nil {
		return s.rateFlight
	}
	done := make(chan struct{})
	s.rateFlight = done
	fetchCtx, cancel := s.detachedFetchContext(ctx)
	go func() {
		defer cancel()
		s.getUSDToBRL(fetchCtx)
		s.sharedMu.Lock()
		s.rateFlight = nil
		s.sharedMu.Unlock()
		close(done)
	}()
	return done
}

// startSharedQuotes returns the fetch getting each ticker, starting one for those that no fetch has.
func (s *Service) startSharedQuotes(ctx context.Context, requests []quoteRequest) map[string]*priceFlight {
	s.sharedMu.Lock()
	defer s.sharedMu.Unlock()
	flights := make(map[string]*priceFlight, len(requests))
	started := &priceFlight{done: make(chan struct{})}
	var missing []quoteRequest
	for _, r := range requests {
		f, ok := s.priceFlights[r.Ticker]
		if !ok {
			f = started
			s.priceFlights[r.Ticker] = f
			missing = append(missing, r)
		}
		flights[r.Ticker] = f
	}
	if len(missing) == 0 {
		return flights
	}
	fetchCtx, cancel := s.detachedFetchContext(ctx)
	go func() {
		defer cancel()
		started.quotes = s.FetchQuotes(fetchCtx, missing)
		s.sharedMu.Lock()
		for _, r := range missing {
			delete(s.priceFlights, r.Ticker)
		}
		s.sharedMu.Unlock()
		close(started.done)
	}()
	return flights
}
