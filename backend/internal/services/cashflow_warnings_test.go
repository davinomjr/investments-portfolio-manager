package services

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/models"
)

// Fake values only. Warning texts must never echo any of them.

const (
	cfwTickerA   = "FAKEWA11"
	cfwTickerB   = "FAKEWB11"
	cfwOtherTick = "FAKEWX11"
	cfwOldDay    = "2026-12-18"
	cfwLatestDay = "2026-12-20"
)

func cfwReserve() *int64 {
	v := int64(100000)
	return &v
}

// cfwFullConfig configures every input, so no warning should fire.
func cfwFullConfig() config.CashflowConfig {
	return config.CashflowConfig{
		SalaryISPBs:        []string{"FAKESAL1"},
		ProviderCompanyIDs: []string{"FAKEPRV1"},
		ProviderISPBs:      []string{"FAKEPRV2"},
		MarketplaceISPBs:   []string{"FAKEMKT1"},
		ConnectedISPBs:     []string{"FAKECON1"},
		LiquidityMarkers:   []string{"FAKEMARK"},
		ReserveCents:       cfwReserve(),
	}
}

func cfwCodes(ws []models.CashflowWarning) []models.CashflowWarningCode {
	out := []models.CashflowWarningCode{}
	for _, w := range ws {
		out = append(out, w.Code)
	}
	return out
}

func cfwMarshal(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(data)
}

func TestCashflowConfigWarningsEachConditionAlone(t *testing.T) {
	cases := []struct {
		name       string
		mutate     func(*config.CashflowConfig)
		missing    int
		want       models.CashflowWarningCode
		unreliable bool
	}{
		{"salary source missing", func(c *config.CashflowConfig) { c.SalaryISPBs = nil }, 0, models.CashflowWarningSalarySourceMissing, false},
		{"provider companies missing", func(c *config.CashflowConfig) { c.ProviderCompanyIDs = nil }, 0, models.CashflowWarningProviderSourceIncomplete, false},
		{"provider ispbs missing", func(c *config.CashflowConfig) { c.ProviderISPBs = nil }, 0, models.CashflowWarningProviderSourceIncomplete, false},
		{"marketplace source missing", func(c *config.CashflowConfig) { c.MarketplaceISPBs = nil }, 0, models.CashflowWarningMarketplaceSourceMissing, false},
		{"connected source missing", func(c *config.CashflowConfig) { c.ConnectedISPBs = nil }, 0, models.CashflowWarningConnectedSourceMissing, false},
		{"liquidity markers missing", func(c *config.CashflowConfig) { c.LiquidityMarkers = nil }, 0, models.CashflowWarningLiquidityMarkersMissing, true},
		{"reserve missing", func(c *config.CashflowConfig) { c.ReserveCents = nil }, 0, models.CashflowWarningReserveMissing, false},
		{"liquidity ticker missing", func(c *config.CashflowConfig) { c.LiquidityTickers = []string{cfwTickerA} }, 1, models.CashflowWarningLiquidityTickerMissing, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := cfwFullConfig()
			tc.mutate(&cfg)
			got, unreliable := cashflowConfigWarnings(cfg, tc.missing)
			if codes := cfwCodes(got); !slices.Equal(codes, []models.CashflowWarningCode{tc.want}) {
				t.Fatalf("codes = %v, want only %v", codes, tc.want)
			}
			if unreliable != tc.unreliable {
				t.Errorf("unreliable = %v, want %v", unreliable, tc.unreliable)
			}
		})
	}
}

func TestCashflowConfigWarningsFullyConfiguredIsEmptyNotNil(t *testing.T) {
	got, unreliable := cashflowConfigWarnings(cfwFullConfig(), 0)
	if got == nil || len(got) != 0 {
		t.Fatalf("warnings = %#v, want empty non-nil slice", got)
	}
	if unreliable {
		t.Error("unreliable = true with markers configured")
	}
	if s := cfwMarshal(t, got); s != "[]" {
		t.Errorf("marshaled = %s, want []", s)
	}
}

func TestCashflowConfigWarningsOrder(t *testing.T) {
	got, unreliable := cashflowConfigWarnings(config.CashflowConfig{LiquidityTickers: []string{cfwTickerA}}, 1)
	want := []models.CashflowWarningCode{
		models.CashflowWarningSalarySourceMissing,
		models.CashflowWarningProviderSourceIncomplete,
		models.CashflowWarningMarketplaceSourceMissing,
		models.CashflowWarningConnectedSourceMissing,
		models.CashflowWarningLiquidityMarkersMissing,
		models.CashflowWarningReserveMissing,
		models.CashflowWarningLiquidityTickerMissing,
	}
	if codes := cfwCodes(got); !slices.Equal(codes, want) {
		t.Fatalf("codes = %v, want %v", codes, want)
	}
	if !unreliable {
		t.Error("unreliable = false without markers")
	}
	last := got[len(got)-1]
	if last.Count == nil || *last.Count != 1 {
		t.Errorf("ticker count = %v, want 1", last.Count)
	}
	for _, w := range got[:len(got)-1] {
		if w.Count != nil {
			t.Errorf("warning %s has count, want nil", w.Code)
		}
	}
}

func TestCashflowConfigWarningsTickerNotConfiguredNoWarning(t *testing.T) {
	cfg := cfwFullConfig()
	got, _ := cashflowConfigWarnings(cfg, 0)
	if len(got) != 0 {
		t.Fatalf("codes = %v, want none", cfwCodes(got))
	}
}

func TestCashflowConfigWarningsMessagesHoldNoConfiguredValues(t *testing.T) {
	cfg := config.CashflowConfig{
		ProviderCompanyIDs: []string{"FAKEPROVIDERID"},
		ProviderISPBs:      []string{"FAKEPROVISPB"},
		MarketplaceISPBs:   []string{"FAKEMKTPLACE"},
		ConnectedISPBs:     []string{"FAKECONNECT"},
		LiquidityTickers:   []string{"FAKETICKER"},
		LiquidityMarkers:   []string{"FAKEMARKER"},
	}
	got, _ := cashflowConfigWarnings(cfg, 1)
	if len(got) == 0 {
		t.Fatal("expected warnings")
	}
	out := cfwMarshal(t, got)
	for _, v := range []string{"FAKEPROVIDERID", "FAKEPROVISPB", "FAKEMKTPLACE", "FAKECONNECT", "FAKETICKER", "FAKEMARKER", "100000", "123"} {
		if strings.Contains(out, v) {
			t.Errorf("warnings leak configured value %q: %s", v, out)
		}
	}
}

func cfwSeedSnapshot(t *testing.T, svc *Service, day, ticker string) {
	t.Helper()
	if _, err := svc.DB.ExecContext(context.Background(), cfLiqSeedSQL, day, ticker, 100.0); err != nil {
		t.Fatalf("seed snapshot: %v", err)
	}
}

func cfwSummaryCodes(t *testing.T, cfg config.CashflowConfig, seed func(*Service)) models.CashflowSummary {
	t.Helper()
	svc := newTestServiceWithConfig(t, config.Config{Cashflow: cfg})
	if seed != nil {
		seed(svc)
	}
	summary, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	return summary
}

func TestCashflowSummaryWarningsFullyConfigured(t *testing.T) {
	summary := cfwSummaryCodes(t, cfwFullConfig(), nil)
	if summary.Warnings == nil || len(summary.Warnings) != 0 {
		t.Fatalf("warnings = %#v, want empty non-nil", summary.Warnings)
	}
	if summary.InvestedUnreliable || summary.Outputs.InvestedUnreliable {
		t.Error("invested_unreliable set with markers configured")
	}
	if s := cfwMarshal(t, summary.Warnings); s != "[]" {
		t.Errorf("marshaled warnings = %s, want []", s)
	}
}

func TestCashflowSummaryMarkersMissingSetsUnreliable(t *testing.T) {
	cfg := cfwFullConfig()
	cfg.LiquidityMarkers = nil
	summary := cfwSummaryCodes(t, cfg, nil)
	if !summary.InvestedUnreliable || !summary.Outputs.InvestedUnreliable {
		t.Error("invested_unreliable not set when markers are missing")
	}
	if codes := cfwCodes(summary.Warnings); !slices.Equal(codes, []models.CashflowWarningCode{models.CashflowWarningLiquidityMarkersMissing}) {
		t.Errorf("codes = %v", codes)
	}
}

func TestCashflowSummaryMissingTickerOnLatestDay(t *testing.T) {
	cfg := cfwFullConfig()
	cfg.LiquidityTickers = []string{cfwTickerA, cfwTickerB}
	cases := []struct {
		name  string
		seed  func(*Service)
		count *int
	}{
		{"no snapshots", nil, nil},
		{"latest day lacks one ticker", func(s *Service) {
			cfwSeedSnapshot(t, s, cfwOldDay, cfwTickerA)
			cfwSeedSnapshot(t, s, cfwOldDay, cfwTickerB)
			cfwSeedSnapshot(t, s, cfwLatestDay, cfwTickerA)
		}, cfwCount(1)},
		{"older day holding it does not help", func(s *Service) {
			cfwSeedSnapshot(t, s, cfwOldDay, cfwTickerB)
			cfwSeedSnapshot(t, s, cfwLatestDay, cfwOtherTick)
		}, cfwCount(2)},
		{"latest day holds all tickers", func(s *Service) {
			cfwSeedSnapshot(t, s, cfwLatestDay, cfwTickerA)
			cfwSeedSnapshot(t, s, cfwLatestDay, cfwTickerB)
		}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			summary := cfwSummaryCodes(t, cfg, tc.seed)
			ticker := []models.CashflowWarning{}
			for _, w := range summary.Warnings {
				if w.Code == models.CashflowWarningLiquidityTickerMissing {
					ticker = append(ticker, w)
				}
			}
			if tc.count == nil {
				if len(ticker) != 0 {
					t.Fatalf("unexpected ticker warning: %+v", ticker)
				}
				return
			}
			if len(ticker) != 1 || ticker[0].Count == nil || *ticker[0].Count != *tc.count {
				t.Fatalf("ticker warnings = %+v, want one with count %d", ticker, *tc.count)
			}
		})
	}
}

func TestCashflowSummaryTickersNotConfiguredNoTickerWarning(t *testing.T) {
	summary := cfwSummaryCodes(t, cfwFullConfig(), func(s *Service) {
		cfwSeedSnapshot(t, s, cfwLatestDay, cfwOtherTick)
	})
	for _, w := range summary.Warnings {
		if w.Code == models.CashflowWarningLiquidityTickerMissing {
			t.Fatalf("ticker warning without configured tickers: %+v", w)
		}
	}
}

func cfwCount(n int) *int { return &n }
