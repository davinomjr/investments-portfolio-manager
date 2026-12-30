package services

import "time"

// rateSource says where a dollar rate came from.
type rateSource string

const (
	rateSourceAwesomeAPI  rateSource = "awesomeapi"
	rateSourceFrankfurter rateSource = "frankfurter"
	// rateSourceEstimate is the fixed rate used when none has been fetched since the start.
	rateSourceEstimate rateSource = "fixed_estimate"
)

// dollarRate is the last USD→BRL rate fetched, or the fixed estimate, and how far it can be trusted.
type dollarRate struct {
	Rate   float64
	Source rateSource
	// FetchedAt is zero for the fixed estimate.
	FetchedAt time.Time
	// Old means fetched longer ago than the refresh time. The estimate is never old.
	Old bool
}

// currentDollarRate reads the rate in memory. It never fetches.
func (s *Service) currentDollarRate() dollarRate {
	s.fxMu.Lock()
	defer s.fxMu.Unlock()
	if s.fxRate <= 0 {
		return dollarRate{Rate: fallbackUSDToBRL, Source: rateSourceEstimate}
	}
	return dollarRate{
		Rate:      s.fxRate,
		Source:    s.fxSource,
		FetchedAt: s.fxFetchedAt,
		Old:       s.pluggyNow().Sub(s.fxFetchedAt) > usdToBRLCacheTTL,
	}
}
