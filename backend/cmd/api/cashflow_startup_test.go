package main

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
)

const (
	secondRule     = `{"id":"b_2","match":"fake other","account_type":"BANK","class":"card_payment"}`
	twoRulesRaw    = `[` + validRule + `,` + secondRule + `]`
	parseBadRaw    = `[` + validRule + `,{"id":"needle_id","match":"needlezq text","account_type":"BANK","directon":"debit","class":"card_payment"}]`
	seedBadRaw     = `[` + validRule + `,{"id":"needle_id","match":"needlezq text","account_type":"BANK","category":"No Such Category needlezq"}]`
	parseErrText   = "CASHFLOW_RULES rule 2: unknown key"
	seedErrText    = "CASHFLOW_RULES rule 2: unknown category"
	databaseErrTxt = "CASHFLOW_RULES import: database error"
)

var twoRuleIDs = []string{"a_1", "b_2"}

func migratedDB(t *testing.T) *sql.DB {
	t.Helper()
	database, err := db.OpenSQLite(filepath.Join(t.TempDir(), "portfolio.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := db.Migrate(database); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return database
}

func rulesConfig(t *testing.T, raw string) config.CashflowConfig {
	t.Helper()
	cfg, err := config.LoadCashflowFrom(func(name string) string {
		if name == config.CashflowRulesEnv {
			return raw
		}
		return ""
	})
	if err != nil {
		t.Fatalf("load cashflow config: %v", err)
	}
	return cfg
}

func ruleIDs(rules []db.ResolvedCashflowRule) []string {
	var ids []string
	for _, r := range rules {
		ids = append(ids, r.Rule.ID)
	}
	return ids
}

func countRows(t *testing.T, database *sql.DB, query string) int {
	t.Helper()
	var n int
	if err := database.QueryRow(query).Scan(&n); err != nil {
		t.Fatalf("query: %v", err)
	}
	return n
}

func checkStart(t *testing.T, rules []db.ResolvedCashflowRule, err error, wantIDs []string, wantErr string) {
	t.Helper()
	if wantErr == "" && err != nil {
		t.Fatalf("error = %v, want nil", err)
	}
	if wantErr != "" && (err == nil || !strings.Contains(err.Error(), wantErr)) {
		t.Fatalf("error = %v, want it to contain %q", err, wantErr)
	}
	if got := ruleIDs(rules); !slices.Equal(got, wantIDs) {
		t.Fatalf("rules = %v, want %v", got, wantIDs)
	}
}

func TestStartCashflowRulesFirstStart(t *testing.T) {
	tests := []struct {
		name         string
		raw          string
		forceFailure bool
		wantIDs      []string
		wantErr      string
	}{
		{name: "valid", raw: twoRulesRaw, wantIDs: twoRuleIDs},
		{name: "forced insert failure keeps the rules", raw: twoRulesRaw, forceFailure: true, wantIDs: twoRuleIDs, wantErr: databaseErrTxt},
		{name: "parse failure applies none", raw: parseBadRaw, wantErr: parseErrText},
		{name: "unknown category applies none", raw: seedBadRaw, wantErr: seedErrText},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			database := migratedDB(t)
			if tt.forceFailure {
				if _, err := database.Exec(failRulesTriggerSQL); err != nil {
					t.Fatalf("create trigger: %v", err)
				}
			}
			rules, err := startCashflowRules(database, rulesConfig(t, tt.raw))
			checkStart(t, rules, err, tt.wantIDs, tt.wantErr)
		})
	}
}

func TestStartCashflowRulesSecondStartAndBadValueAfterImport(t *testing.T) {
	database := migratedDB(t)
	cfg := rulesConfig(t, twoRulesRaw)

	rules, err := startCashflowRules(database, cfg)
	checkStart(t, rules, err, twoRuleIDs, "")

	rules, err = startCashflowRules(database, cfg)
	checkStart(t, rules, err, twoRuleIDs, "")
	if n := countRows(t, database, ruleCountSQL); n != 2 {
		t.Fatalf("stored rules after second start = %d, want 2", n)
	}

	rules, err = startCashflowRules(database, rulesConfig(t, parseBadRaw))
	checkStart(t, rules, err, nil, parseErrText)
	if n := countRows(t, database, ruleCountSQL); n != 2 {
		t.Fatalf("stored rules after bad value = %d, want 2", n)
	}
}

// The rules must reach the service: the summary lists every rule the service holds.
func TestStartCashflowRulesReachService(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		wantIDs []string
	}{
		{name: "valid", raw: twoRulesRaw, wantIDs: twoRuleIDs},
		{name: "bad value applies none", raw: parseBadRaw, wantIDs: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			database := migratedDB(t)
			cfg := config.Config{Cashflow: rulesConfig(t, tt.raw)}
			rules, failure := startCashflowRules(database, cfg.Cashflow)
			svc := buildService(database, cfg, rules, failure)

			if (failure != nil) != (tt.wantIDs == nil) {
				t.Fatalf("service failure = %v, want failure %v", failure, tt.wantIDs == nil)
			}
			summary, err := svc.CashflowSummary(context.Background())
			if err != nil {
				t.Fatalf("CashflowSummary: %v", err)
			}
			var ids []string
			for _, r := range summary.Rules {
				ids = append(ids, r.ID)
			}
			if !slices.Equal(ids, tt.wantIDs) {
				t.Fatalf("summary rules = %v, want %v", ids, tt.wantIDs)
			}
		})
	}
}
