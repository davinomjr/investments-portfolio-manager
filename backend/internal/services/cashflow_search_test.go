package services

import (
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestCashflowSearchTerms(t *testing.T) {
	tests := []struct {
		name  string
		query string
		want  []string
	}{
		{name: "empty", query: "", want: nil},
		{name: "blank", query: " \t  ", want: nil},
		{name: "single", query: "uber", want: []string{"uber"}},
		{name: "mixed whitespace", query: "  uber \t 50\n4.350,00 ", want: []string{"uber", "50", "4.350,00"}},
		{name: "NBSP", query: "uber 50", want: []string{"uber", "50"}},
		{name: "ideographic space", query: "uber　 50", want: []string{"uber", "50"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := cashflowSearchTerms(tt.query)
			if len(got) == 0 && len(tt.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("cashflowSearchTerms(%q) = %q, want %q", tt.query, got, tt.want)
			}
		})
	}
}

func TestCashflowParseAmount(t *testing.T) {
	tests := []struct {
		term   string
		reais  int64
		wantOK bool
	}{
		{"4350", 4350, true},
		{"4.350", 4350, true},
		{"4350,00", 4350, true},
		{"4.350,00", 4350, true},
		{"4.350,5", 4350, true},
		{"43.500", 43500, true},
		{"435,00", 435, true},
		{"0,50", 0, true},
		{"0", 0, true},
		{"0050", 50, true},
		{"12,5", 12, true},
		{"1.234.567", 1234567, true},
		{"1.234.567,89", 1234567, true},
		{"1.234.567.890.123", 1234567890123, true},
		{"999999999999999", 999999999999999, true},

		{"4.35", 0, false},
		{"4.3500", 0, false},
		{"1234.567", 0, false},
		{"4.350.00", 0, false},
		{"4..350", 0, false},
		{".350", 0, false},
		{"0.350", 0, false},
		{"00.350", 0, false},
		{"0.350,00", 0, false},
		{"1,2,3", 0, false},
		{",5", 0, false},
		{"4.350,", 0, false},
		{"abc", 0, false},
		{"uber", 0, false},
		{"R$ 50", 0, false},
		{"R$50", 0, false},
		{".", 0, false},
		{"", 0, false},
		{"1234567890123456", 0, false},
		{"1.234.567.890.123.456", 0, false},
		{"-50", 0, false},
		{"+50", 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.term, func(t *testing.T) {
			reais, ok := cashflowParseAmount(tt.term)
			if ok != tt.wantOK {
				t.Fatalf("cashflowParseAmount(%q) ok = %v, want %v", tt.term, ok, tt.wantOK)
			}
			if ok && reais != tt.reais {
				t.Fatalf("cashflowParseAmount(%q) = %d, want %d", tt.term, reais, tt.reais)
			}
		})
	}
}

func TestCashflowSearchMatch(t *testing.T) {
	tests := []struct {
		name        string
		description string
		cents       int64
		query       string
		want        bool
	}{
		{name: "4.350,00 positive lower bound", description: "MERCADO", cents: 435000, query: "4.350,00", want: true},
		{name: "4.350,00 positive upper bound", description: "MERCADO", cents: 435099, query: "4.350,00", want: true},
		{name: "4.350,00 negative", description: "MERCADO", cents: -435050, query: "4.350,00", want: true},
		{name: "4350 spelling", description: "MERCADO", cents: 435000, query: "4350", want: true},
		{name: "4.350 spelling", description: "MERCADO", cents: -435000, query: "4.350", want: true},
		{name: "4350,00 spelling", description: "MERCADO", cents: 435000, query: "4350,00", want: true},
		{name: "R$ 435,00 does not match 4.350", description: "MERCADO", cents: 43500, query: "4.350,00", want: false},
		{name: "R$ 43.500,00 does not match 4.350", description: "MERCADO", cents: 4350000, query: "4.350,00", want: false},
		{name: "4.350 does not match negative R$ 435", description: "MERCADO", cents: -43500, query: "4350", want: false},

		{name: "4.35 is description only: amount 4,00", description: "LOJA", cents: 400, query: "4.35", want: false},
		{name: "4.35 is description only: text found", description: "PARCELA 4.35", cents: 0, query: "4.35", want: true},
		{name: "uber is description only: no text", description: "LOJA", cents: 0, query: "uber", want: false},
		{name: "uber is description only: text found", description: "UBER TRIP", cents: 0, query: "uber", want: true},

		{name: "amount term matches description text", description: "PAGAMENTO 50 REF", cents: 999, query: "50", want: true},
		{name: "amount term matches amount", description: "LOJA", cents: 5000, query: "50", want: true},

		{name: "uber 50 with amount 50,25", description: "UBER", cents: 5025, query: "uber 50", want: true},
		{name: "uber 50 with text 50 and amount 7", description: "UBER 50 VIAGEM", cents: 700, query: "uber 50", want: true},
		{name: "uber 50 with uber only and amount 7", description: "UBER VIAGEM", cents: 700, query: "uber 50", want: false},
		{name: "uber 50 with amount 50 and no uber", description: "LOJA", cents: 5000, query: "uber 50", want: false},

		{name: "accent-insensitive term", description: "CAFÉ DA ESQUINA", cents: 1000, query: "cafe", want: true},
		{name: "accented term matches plain text", description: "ACAO", cents: 0, query: "ação", want: true},
		{name: "accented description matches accented term", description: "AÇÃO", cents: 0, query: "ação", want: true},
		{name: "case-insensitive term", description: "Uber Eats", cents: 0, query: "UBER", want: true},

		{name: "NFD accented term matches plain text", description: "ACAO", cents: 0, query: "ação", want: true},
		{name: "NFD accented term matches NFD description", description: "AÇÃO", cents: 0, query: "ação", want: true},
		{name: "NBSP separates terms", description: "UBER", cents: 5025, query: "uber 50", want: true},
		{name: "ideographic space separates terms", description: "UBER", cents: 5025, query: "uber　50", want: true},
		{name: "min int64 cents does not panic or match small amount", description: "LOJA", cents: math.MinInt64, query: "50", want: false},
		{name: "min int64 cents matches its own description", description: "LOJA", cents: math.MinInt64, query: "loja", want: true},

		{name: "empty query never matches", description: "UBER", cents: 5000, query: "", want: false},
		{name: "blank query never matches", description: "UBER", cents: 5000, query: "   ", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := cashflowSearchMatch(tt.description, tt.cents, cashflowSearchTerms(tt.query))
			if got != tt.want {
				t.Fatalf("cashflowSearchMatch(%q, %d, %q) = %v, want %v", tt.description, tt.cents, tt.query, got, tt.want)
			}
		})
	}
}

func TestCashflowSearchMatchNoTerms(t *testing.T) {
	if cashflowSearchMatch("UBER", 5000, nil) {
		t.Fatal("nil terms matched")
	}
	if cashflowSearchMatch("UBER", 5000, []string{}) {
		t.Fatal("empty terms matched")
	}
}

func TestCashflowParseAmountValueIsIntegerPart(t *testing.T) {
	for _, term := range []string{"4.350,00", "4350", "43.500", "435,99", "0050", "1.234.567.890.123", "999999999999999,9"} {
		want, err := strconv.ParseInt(strings.ReplaceAll(strings.SplitN(term, ",", 2)[0], ".", ""), 10, 64)
		if err != nil {
			t.Fatalf("setup %q: %v", term, err)
		}
		got, ok := cashflowParseAmount(term)
		if !ok || got != want {
			t.Fatalf("cashflowParseAmount(%q) = %d, %v; want %d, true", term, got, ok, want)
		}
	}
}

func FuzzCashflowParseAmountValue(f *testing.F) {
	for _, seed := range []string{"4.350,00", "4350", "43.500", "435,00", "0050", "0,50"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, term string) {
		got, ok := cashflowParseAmount(term)
		if !ok {
			return
		}
		want, err := strconv.ParseInt(strings.ReplaceAll(strings.SplitN(term, ",", 2)[0], ".", ""), 10, 64)
		if err != nil {
			t.Fatalf("accepted %q but integer part does not parse: %v", term, err)
		}
		if got != want {
			t.Fatalf("cashflowParseAmount(%q) = %d, want %d", term, got, want)
		}
	})
}

func FuzzCashflowParseAmount(f *testing.F) {
	for _, seed := range []string{"4.350,00", "4350", "43.500", "4.35", "1,2,3", "", ".", ",", "-1", "9999999999999999"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, term string) {
		reais, ok := cashflowParseAmount(term)
		if !ok {
			return
		}
		for _, r := range term {
			if !(r >= '0' && r <= '9') && r != '.' && r != ',' {
				t.Fatalf("cashflowParseAmount(%q) accepted rune %q", term, r)
			}
		}
		if reais < 0 {
			t.Fatalf("cashflowParseAmount(%q) = %d, want non-negative", term, reais)
		}
	})
}
