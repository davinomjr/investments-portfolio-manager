package services

import (
	"math"
	"strings"
	"testing"
)

// The inputs mirror TestCashflowSearchMatch, so the prepared matcher is checked on the same
// cases as the function it replaces in the row loop.
func TestCashflowSearchQueryAgreesWithMatch(t *testing.T) {
	tests := []struct {
		name        string
		description string
		cents       int64
		query       string
	}{
		{name: "4.350,00 positive lower bound", description: "MERCADO", cents: 435000, query: "4.350,00"},
		{name: "4.350,00 negative", description: "MERCADO", cents: -435050, query: "4.350,00"},
		{name: "4350 spelling", description: "MERCADO", cents: 435000, query: "4350"},
		{name: "R$ 435,00 does not match 4.350", description: "MERCADO", cents: 43500, query: "4.350,00"},
		{name: "R$ 43.500,00 does not match 4.350", description: "MERCADO", cents: 4350000, query: "4.350,00"},
		{name: "4.350 does not match negative R$ 435", description: "MERCADO", cents: -43500, query: "4350"},
		{name: "4.35 is description only: amount 4,00", description: "LOJA", cents: 400, query: "4.35"},
		{name: "4.35 is description only: text found", description: "PARCELA 4.35", cents: 0, query: "4.35"},
		{name: "uber is description only: no text", description: "LOJA", cents: 0, query: "uber"},
		{name: "uber is description only: text found", description: "UBER TRIP", cents: 0, query: "uber"},
		{name: "amount term matches description text", description: "PAGAMENTO 50 REF", cents: 999, query: "50"},
		{name: "amount term matches amount", description: "LOJA", cents: 5000, query: "50"},
		{name: "uber 50 with amount 50,25", description: "UBER", cents: 5025, query: "uber 50"},
		{name: "uber 50 with text 50 and amount 7", description: "UBER 50 VIAGEM", cents: 700, query: "uber 50"},
		{name: "uber 50 with uber only and amount 7", description: "UBER VIAGEM", cents: 700, query: "uber 50"},
		{name: "uber 50 with amount 50 and no uber", description: "LOJA", cents: 5000, query: "uber 50"},
		{name: "accent-insensitive term", description: "CAFÉ DA ESQUINA", cents: 1000, query: "cafe"},
		{name: "accented term matches plain text", description: "ACAO", cents: 0, query: "ação"},
		{name: "accented description matches accented term", description: "AÇÃO", cents: 0, query: "ação"},
		{name: "case-insensitive term", description: "Uber Eats", cents: 0, query: "UBER"},
		{name: "NFD accented term matches NFD description", description: "AÇÃO", cents: 0, query: "ação"},
		{name: "NBSP separates terms", description: "UBER", cents: 5025, query: "uber 50"},
		{name: "ideographic space separates terms", description: "UBER", cents: 5025, query: "uber　50"},
		{name: "min int64 cents does not panic or match small amount", description: "LOJA", cents: math.MinInt64, query: "50"},
		{name: "min int64 cents matches its own description", description: "LOJA", cents: math.MinInt64, query: "loja"},
		{name: "empty query never matches", description: "UBER", cents: 5000, query: ""},
		{name: "blank query never matches", description: "UBER", cents: 5000, query: "   "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			terms := cashflowSearchTerms(tt.query)
			want := cashflowSearchMatch(tt.description, tt.cents, terms)
			got := newCashflowSearchQuery(terms).match(tt.description, tt.cents)
			if got != want {
				t.Fatalf("prepared match(%q, %d, %q) = %v, cashflowSearchMatch = %v", tt.description, tt.cents, tt.query, got, want)
			}
		})
	}
}

func TestCashflowSearchTermCap(t *testing.T) {
	atCap := strings.Repeat("uber ", cashflowSearchMaxTerms)
	overCap := strings.Repeat("uber ", cashflowSearchMaxTerms+1)
	if !ValidCashflowSearchTerms(atCap) {
		t.Fatalf("%d terms rejected, want accepted", cashflowSearchMaxTerms)
	}
	if ValidCashflowSearchTerms(overCap) {
		t.Fatalf("%d terms accepted, want rejected", cashflowSearchMaxTerms+1)
	}
	if !ValidCashflowSearchTerms("") {
		t.Fatal("empty query rejected by the term cap; the handler owns blank rejection")
	}
}
