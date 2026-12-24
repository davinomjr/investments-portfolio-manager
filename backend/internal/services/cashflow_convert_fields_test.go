package services

import (
	"context"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

// Fake rates and amounts only.
func TestCashflowConvertDollarRowFields(t *testing.T) {
	tests := []struct {
		name        string
		rates       [][2]string // date, buy
		day         string
		amount      float64
		wantDollars int64
		wantCents   int64
		wantHasRate bool
		wantRate    string
		wantProv    bool
	}{
		{name: "same day rate is final", rates: [][2]string{{"2026-12-10", "5.00"}}, day: "2026-12-10", amount: 10, wantDollars: 1000, wantCents: 5000, wantHasRate: true, wantRate: "5.00"},
		{name: "rate only before the day is provisional", rates: [][2]string{{"2026-12-08", "5.10"}}, day: "2026-12-10", amount: 10, wantDollars: 1000, wantCents: 5100, wantHasRate: true, wantRate: "5.10", wantProv: true},
		{name: "later rate makes the earlier row final", rates: [][2]string{{"2026-12-08", "5.10"}, {"2026-12-11", "5.20"}}, day: "2026-12-10", amount: 10, wantDollars: 1000, wantCents: 5100, wantHasRate: true, wantRate: "5.10"},
		{name: "half centavo rounds away from zero", rates: [][2]string{{"2026-12-10", "5.00"}}, day: "2026-12-10", amount: 1.005, wantDollars: 101, wantCents: 503, wantHasRate: true, wantRate: "5.00"},
		{name: "negative half centavo", rates: [][2]string{{"2026-12-10", "5.00"}}, day: "2026-12-10", amount: -1.005, wantDollars: -101, wantCents: -503, wantHasRate: true, wantRate: "5.00"},
		{name: "no rate keeps the dollar amount", day: "2026-12-10", amount: 3.5, wantDollars: 350, wantHasRate: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := newTestServiceWithConfig(t, config.Config{})
			for _, r := range tt.rates {
				if _, err := svc.DB.ExecContext(context.Background(), `INSERT INTO fx_rates(currency, date, buy) VALUES('USD', ?, ?)`, r[0], r[1]); err != nil {
					t.Fatalf("insert rate: %v", err)
				}
			}
			got, err := cashflowConvertDollarRow(context.Background(), svc.DB, cashflowRow{Date: tt.day, Amount: tt.amount, Currency: "USD"})
			if err != nil {
				t.Fatalf("convert: %v", err)
			}
			if got.DollarCents != tt.wantDollars {
				t.Errorf("dollar cents = %d, want %d", got.DollarCents, tt.wantDollars)
			}
			if got.HasRate != tt.wantHasRate {
				t.Fatalf("has rate = %v, want %v", got.HasRate, tt.wantHasRate)
			}
			if !tt.wantHasRate {
				if got.Rate != "" || got.Cents != 0 {
					t.Errorf("no rate: rate %q cents %d, want empty and 0", got.Rate, got.Cents)
				}
				return
			}
			if got.Cents != tt.wantCents || got.Rate != tt.wantRate || got.Provisional != tt.wantProv {
				t.Errorf("cents %d rate %q provisional %v, want %d %q %v", got.Cents, got.Rate, got.Provisional, tt.wantCents, tt.wantRate, tt.wantProv)
			}
		})
	}
}

// The view carries the dollar fields only for a converted row, and the rate only when one exists.
func TestCashflowTransactionViewDollarFields(t *testing.T) {
	conv := func(c cashflowConversion) cashflowClassified {
		return cashflowClassified{Input: cashflowInput{Row: cashflowRow{Conversion: &c}}}
	}
	view := cashflowTransactionView(conv(cashflowConversion{DollarCents: 1000, Cents: 5100, HasRate: true, Rate: "5.10", Provisional: true}), cashflowAccount{})
	if view.DollarCents == nil || *view.DollarCents != 1000 || view.Rate == nil || *view.Rate != "5.10" || view.RateProvisional == nil || !*view.RateProvisional {
		t.Fatalf("converted row view = dollars %v rate %v provisional %v", view.DollarCents, view.Rate, view.RateProvisional)
	}
	view = cashflowTransactionView(conv(cashflowConversion{DollarCents: 350}), cashflowAccount{})
	if view.DollarCents == nil || *view.DollarCents != 350 || view.Rate != nil || view.RateProvisional != nil {
		t.Fatalf("no-rate row view = dollars %v rate %v provisional %v", view.DollarCents, view.Rate, view.RateProvisional)
	}
	view = cashflowTransactionView(cashflowClassified{}, cashflowAccount{})
	if view.DollarCents != nil || view.Rate != nil || view.RateProvisional != nil {
		t.Fatalf("reais row view carries dollar fields")
	}
}
