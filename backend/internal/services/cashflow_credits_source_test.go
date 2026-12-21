package services

import (
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/models"
)

// Fake data only. Recent dates fall inside the 60-day window ending 2026-12-21.

const cfcRecent = "2026-12-10"

type cfcTx struct {
	id, date, source string
}

// cfcRun seeds one bank account with the given credits and returns the summary.
func cfcRun(t *testing.T, cfg config.CashflowConfig, txs []cfcTx) models.CashflowSummary {
	t.Helper()
	svc := cfdService(t, cfg)
	cashflowLoadAccount(t, svc, cfdBankID, cashflowLoadItem, accountTypeBank, "", cfSumFirstDone, cfSumFirstDone)
	for _, tx := range txs {
		cfdTx(t, svc, tx.id, cfdBankID, tx.date, txTypeCredit, tx.source, 15)
	}
	return cfSumMust(t, svc)
}

func TestCashflowCreditsWarningOnlyWhenNothingIsSourced(t *testing.T) {
	cases := []struct {
		name      string
		cfg       config.CashflowConfig
		txs       []cfcTx
		wantWarn  bool
		wantCount int
	}{
		{
			name: "third-party credits with one salary credit",
			cfg:  cfdCompleteConfig(),
			txs: []cfcTx{
				{"fake-cfc-a", cfcRecent, ""},
				{"fake-cfc-b", "2026-12-11", ""},
				{"fake-cfc-salary", "2026-12-12", sourceSalary},
			},
			wantWarn:  false,
			wantCount: 2,
		},
		{
			name: "every recent credit unsourced with complete config",
			cfg:  cfdCompleteConfig(),
			txs: []cfcTx{
				{"fake-cfc-c", cfcRecent, ""},
				{"fake-cfc-d", "2026-12-11", ""},
			},
			wantWarn:  true,
			wantCount: 2,
		},
		{
			name: "every recent credit unsourced with incomplete config",
			cfg: func() config.CashflowConfig {
				cfg := cfdCompleteConfig()
				cfg.SalaryISPBs = nil
				return cfg
			}(),
			txs: []cfcTx{
				{"fake-cfc-e", cfcRecent, ""},
				{"fake-cfc-f", "2026-12-11", ""},
			},
			wantWarn:  false,
			wantCount: 2,
		},
		{
			name: "no recent credits",
			cfg:  cfdCompleteConfig(),
			txs: []cfcTx{
				{"fake-cfc-old", cfdDay61, ""},
			},
			wantWarn:  false,
			wantCount: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			summary := cfcRun(t, tc.cfg, tc.txs)
			got := cfdFind(summary.Warnings, models.CashflowWarningCreditsWithoutSource)
			if tc.wantWarn {
				if len(got) != 1 || got[0].Count == nil || *got[0].Count != tc.wantCount {
					t.Errorf("credits_without_source = %+v, want one warning with count %d", got, tc.wantCount)
				}
			} else if len(got) != 0 {
				t.Errorf("credits_without_source = %+v, want none", got)
			}
			if n := summary.Observability.RecentCreditsWithoutSource; n != tc.wantCount {
				t.Errorf("recent_credits_without_source = %d, want %d", n, tc.wantCount)
			}
		})
	}
}
