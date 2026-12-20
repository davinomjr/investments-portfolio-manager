package config

import (
	"reflect"
	"strings"
	"testing"
)

func mapEnv(values map[string]string) func(string) string {
	return func(key string) string {
		return values[key]
	}
}

func int64Ptr(v int64) *int64 {
	return &v
}

func TestLoadCashflowFromValid(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want CashflowConfig
	}{
		{
			name: "all variables absent",
			env:  map[string]string{},
			want: CashflowConfig{},
		},
		{
			name: "empty variables are absent",
			env: map[string]string{
				"CASHFLOW_SALARY_ISPBS":         "",
				"CASHFLOW_PROVIDER_ISPBS":       "",
				"CASHFLOW_MARKETPLACE_ISPBS":    "",
				"CASHFLOW_CONNECTED_ISPBS":      "",
				"CASHFLOW_PROVIDER_COMPANY_IDS": "",
				"CASHFLOW_LIQUIDITY_TICKERS":    "",
				"CASHFLOW_LIQUIDITY_MARKERS":    "",
				"CASHFLOW_RESERVE_BRL":          "",
			},
			want: CashflowConfig{},
		},
		{
			name: "whitespace-only lists are empty",
			env: map[string]string{
				"CASHFLOW_SALARY_ISPBS":      "  ,  , ",
				"CASHFLOW_LIQUIDITY_TICKERS": " , ",
				"CASHFLOW_RESERVE_BRL":       "   ",
			},
			want: CashflowConfig{},
		},
		{
			name: "salary ispbs trimmed and order kept",
			env:  map[string]string{"CASHFLOW_SALARY_ISPBS": " 12345678 , 87654321 ,"},
			want: CashflowConfig{SalaryISPBs: []string{"12345678", "87654321"}},
		},
		{
			name: "provider ispbs",
			env:  map[string]string{"CASHFLOW_PROVIDER_ISPBS": "11111111"},
			want: CashflowConfig{ProviderISPBs: []string{"11111111"}},
		},
		{
			name: "marketplace ispbs",
			env:  map[string]string{"CASHFLOW_MARKETPLACE_ISPBS": "22222222,33333333"},
			want: CashflowConfig{MarketplaceISPBs: []string{"22222222", "33333333"}},
		},
		{
			name: "connected ispbs",
			env:  map[string]string{"CASHFLOW_CONNECTED_ISPBS": "44444444"},
			want: CashflowConfig{ConnectedISPBs: []string{"44444444"}},
		},
		{
			name: "company id with punctuation is normalized to digits",
			env:  map[string]string{"CASHFLOW_PROVIDER_COMPANY_IDS": " 12.345.678/0001-90 , 98765432000190"},
			want: CashflowConfig{ProviderCompanyIDs: []string{"12345678000190", "98765432000190"}},
		},
		{
			name: "liquidity tickers skip empty entries",
			env:  map[string]string{"CASHFLOW_LIQUIDITY_TICKERS": " , BOVA11 ,  , IVVB11"},
			want: CashflowConfig{LiquidityTickers: []string{"BOVA11", "IVVB11"}},
		},
		{
			name: "liquidity markers are free text",
			env:  map[string]string{"CASHFLOW_LIQUIDITY_MARKERS": "Tesouro Selic, CDB D+0"},
			want: CashflowConfig{LiquidityMarkers: []string{"Tesouro Selic", "CDB D+0"}},
		},
		{
			name: "reserve with two decimals",
			env:  map[string]string{"CASHFLOW_RESERVE_BRL": "50000.00"},
			want: CashflowConfig{ReserveCents: int64Ptr(5000000)},
		},
		{
			name: "reserve without decimals",
			env:  map[string]string{"CASHFLOW_RESERVE_BRL": "7"},
			want: CashflowConfig{ReserveCents: int64Ptr(700)},
		},
		{
			name: "reserve integer",
			env:  map[string]string{"CASHFLOW_RESERVE_BRL": "50000"},
			want: CashflowConfig{ReserveCents: int64Ptr(5000000)},
		},
		{
			name: "reserve with one decimal",
			env:  map[string]string{"CASHFLOW_RESERVE_BRL": "50000.5"},
			want: CashflowConfig{ReserveCents: int64Ptr(5000050)},
		},
		{
			name: "reserve one centavo",
			env:  map[string]string{"CASHFLOW_RESERVE_BRL": "0.01"},
			want: CashflowConfig{ReserveCents: int64Ptr(1)},
		},
		{
			name: "reserve with leading dot",
			env:  map[string]string{"CASHFLOW_RESERVE_BRL": ".5"},
			want: CashflowConfig{ReserveCents: int64Ptr(50)},
		},
		{
			name: "every variable set",
			env: map[string]string{
				"CASHFLOW_SALARY_ISPBS":         "12345678",
				"CASHFLOW_PROVIDER_COMPANY_IDS": "12.345.678/0001-90",
				"CASHFLOW_PROVIDER_ISPBS":       "87654321",
				"CASHFLOW_MARKETPLACE_ISPBS":    "11111111",
				"CASHFLOW_CONNECTED_ISPBS":      "22222222",
				"CASHFLOW_LIQUIDITY_TICKERS":    "BOVA11",
				"CASHFLOW_LIQUIDITY_MARKERS":    "Tesouro Selic",
				"CASHFLOW_RESERVE_BRL":          "1000.10",
			},
			want: CashflowConfig{
				SalaryISPBs:        []string{"12345678"},
				ProviderCompanyIDs: []string{"12345678000190"},
				ProviderISPBs:      []string{"87654321"},
				MarketplaceISPBs:   []string{"11111111"},
				ConnectedISPBs:     []string{"22222222"},
				LiquidityTickers:   []string{"BOVA11"},
				LiquidityMarkers:   []string{"Tesouro Selic"},
				ReserveCents:       int64Ptr(100010),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := LoadCashflowFrom(mapEnv(tt.env))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestLoadCashflowFromMalformed(t *testing.T) {
	const marker = "98765432x"
	tests := []struct {
		name  string
		key   string
		value string
	}{
		{name: "salary ispb with letter", key: "CASHFLOW_SALARY_ISPBS", value: marker},
		{name: "salary ispb too short", key: "CASHFLOW_SALARY_ISPBS", value: "9876543"},
		{name: "salary ispb too long", key: "CASHFLOW_SALARY_ISPBS", value: "987654321"},
		{name: "second salary ispb malformed", key: "CASHFLOW_SALARY_ISPBS", value: "12345678, " + marker},
		{name: "provider ispb with letter", key: "CASHFLOW_PROVIDER_ISPBS", value: marker},
		{name: "marketplace ispb too long", key: "CASHFLOW_MARKETPLACE_ISPBS", value: "987654321"},
		{name: "connected ispb with letter", key: "CASHFLOW_CONNECTED_ISPBS", value: "9876543x"},
		{name: "company id 13 digits", key: "CASHFLOW_PROVIDER_COMPANY_IDS", value: "9876543200019"},
		{name: "company id 15 digits", key: "CASHFLOW_PROVIDER_COMPANY_IDS", value: "987654320001901"},
		{name: "company id with letter", key: "CASHFLOW_PROVIDER_COMPANY_IDS", value: "98.765.432/0001-9x"},
		{name: "reserve not a number", key: "CASHFLOW_RESERVE_BRL", value: "abc"},
		{name: "reserve zero", key: "CASHFLOW_RESERVE_BRL", value: "0"},
		{name: "reserve negative", key: "CASHFLOW_RESERVE_BRL", value: "-5"},
		{name: "reserve NaN", key: "CASHFLOW_RESERVE_BRL", value: "NaN"},
		{name: "reserve Inf", key: "CASHFLOW_RESERVE_BRL", value: "Inf"},
		{name: "reserve comma decimal", key: "CASHFLOW_RESERVE_BRL", value: "1,5"},
		{name: "reserve brazilian thousands separator", key: "CASHFLOW_RESERVE_BRL", value: "50.000"},
		{name: "reserve brazilian thousands and decimal", key: "CASHFLOW_RESERVE_BRL", value: "50.000,00"},
		{name: "reserve three decimals", key: "CASHFLOW_RESERVE_BRL", value: "12.345"},
		{name: "reserve scientific notation", key: "CASHFLOW_RESERVE_BRL", value: "1e6"},
		{name: "reserve rounds to zero centavos", key: "CASHFLOW_RESERVE_BRL", value: "0.001"},
		{name: "reserve overflows int64 centavos", key: "CASHFLOW_RESERVE_BRL", value: "99999999999999999999"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := LoadCashflowFrom(mapEnv(map[string]string{tt.key: tt.value}))
			if err == nil {
				t.Fatalf("expected error for %s", tt.key)
			}
			if err.Error() != "invalid "+tt.key {
				t.Fatalf("error %q, want %q", err, "invalid "+tt.key)
			}
			if strings.Contains(err.Error(), tt.value) {
				t.Fatalf("error %q leaks the value", err)
			}
		})
	}
}

func FuzzLoadCashflowFromErrorHidesValue(f *testing.F) {
	for _, seed := range []string{"", "98765432x", "12345678", "abc", "0", "-5", "NaN", "Inf", " , ", "12.345.678/0001-9"} {
		f.Add(seed)
	}
	names := []string{
		"CASHFLOW_SALARY_ISPBS",
		"CASHFLOW_PROVIDER_COMPANY_IDS",
		"CASHFLOW_PROVIDER_ISPBS",
		"CASHFLOW_MARKETPLACE_ISPBS",
		"CASHFLOW_CONNECTED_ISPBS",
		"CASHFLOW_LIQUIDITY_TICKERS",
		"CASHFLOW_LIQUIDITY_MARKERS",
		"CASHFLOW_RESERVE_BRL",
	}
	f.Fuzz(func(t *testing.T, value string) {
		for _, name := range names {
			_, err := LoadCashflowFrom(mapEnv(map[string]string{name: value}))
			if err != nil && err.Error() != "invalid "+name {
				t.Fatalf("%s=%q: error %q is not the fixed message", name, value, err)
			}
		}
	})
}

func TestSourceComplete(t *testing.T) {
	salary := []string{"12345678"}
	companies := []string{"12345678000190"}
	providers := []string{"87654321"}

	tests := []struct {
		name string
		cfg  CashflowConfig
		want bool
	}{
		{name: "none set", cfg: CashflowConfig{}, want: false},
		{name: "only salary", cfg: CashflowConfig{SalaryISPBs: salary}, want: false},
		{name: "only companies", cfg: CashflowConfig{ProviderCompanyIDs: companies}, want: false},
		{name: "only providers", cfg: CashflowConfig{ProviderISPBs: providers}, want: false},
		{name: "salary and companies", cfg: CashflowConfig{SalaryISPBs: salary, ProviderCompanyIDs: companies}, want: false},
		{name: "salary and providers", cfg: CashflowConfig{SalaryISPBs: salary, ProviderISPBs: providers}, want: false},
		{name: "companies and providers", cfg: CashflowConfig{ProviderCompanyIDs: companies, ProviderISPBs: providers}, want: false},
		{
			name: "all three required",
			cfg:  CashflowConfig{SalaryISPBs: salary, ProviderCompanyIDs: companies, ProviderISPBs: providers},
			want: true,
		},
		{
			name: "all three required with optional lists",
			cfg: CashflowConfig{
				SalaryISPBs:        salary,
				ProviderCompanyIDs: companies,
				ProviderISPBs:      providers,
				MarketplaceISPBs:   []string{"11111111"},
				ConnectedISPBs:     []string{"22222222"},
				LiquidityTickers:   []string{"BOVA11"},
				LiquidityMarkers:   []string{"Tesouro Selic"},
				ReserveCents:       int64Ptr(100),
			},
			want: true,
		},
		{
			name: "optional lists alone are not a complete source",
			cfg: CashflowConfig{
				MarketplaceISPBs: []string{"11111111"},
				ConnectedISPBs:   []string{"22222222"},
				LiquidityTickers: []string{"BOVA11"},
				ReserveCents:     int64Ptr(100),
			},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.cfg.SourceComplete(); got != tt.want {
				t.Fatalf("SourceComplete() = %v, want %v", got, tt.want)
			}
		})
	}
}
