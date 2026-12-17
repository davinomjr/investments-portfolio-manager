package services

import (
	"slices"
	"testing"
)

func TestYahooSymbolCandidates(t *testing.T) {
	// This test mutates the package-global yahooSymbolOverrides, so it
	// must not use t.Parallel.
	originalOverrides := yahooSymbolOverrides
	yahooSymbolOverrides = map[string]string{
		"OVR":  "OVR.L",
		"SELF": "SELF",
	}
	t.Cleanup(func() { yahooSymbolOverrides = originalOverrides })

	cases := []struct {
		name      string
		ticker    string
		currency  string
		assetType string
		want      []string
	}{
		{"brazilian stock gets SA suffix", "PETR4", "BRL", "stock", []string{"PETR4.SA"}},
		{"empty currency defaults to SA suffix", "PETR4", "", "stock", []string{"PETR4.SA"}},
		// yahooSymbol matches "BRL" exactly, so lowercase "brl" gets no .SA
		// suffix; fetchYahooQuote compares currencies case-insensitively
		// (strings.EqualFold), but that does not affect symbol construction.
		{"lowercase brl gets no SA suffix", "PETR4", "brl", "stock", []string{"PETR4"}},
		{"us stock used as-is", "AAPL", "USD", "stock", []string{"AAPL"}},
		{"foreign etf without international type used as-is", "IWDA", "EUR", "etf", []string{"IWDA"}},
		{"international etf tries london listing", "ZZZX", "USD", "international_etf", []string{"ZZZX", "ZZZX.L"}},
		{"international stock tries london listing", "ZZZY", "USD", "international_stock", []string{"ZZZY", "ZZZY.L"}},
		{"international etf in EUR tries london listing", "ZZZX", "EUR", "international_etf", []string{"ZZZX", "ZZZX.L"}},
		{"override wins over international fallback", "OVR", "USD", "international_etf", []string{"OVR.L"}},
		{"override wins over SA suffix", "OVR", "BRL", "international_etf", []string{"OVR.L"}},
		{"self override suppresses london fallback", "SELF", "USD", "international_etf", []string{"SELF"}},
		{"SA suffix suppresses london fallback", "PETR4", "BRL", "international_etf", []string{"PETR4.SA"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := yahooSymbolCandidates(c.ticker, c.currency, c.assetType)
			if !slices.Equal(got, c.want) {
				t.Errorf("yahooSymbolCandidates(%q,%q,%q)=%v want %v", c.ticker, c.currency, c.assetType, got, c.want)
			}
		})
	}
}
