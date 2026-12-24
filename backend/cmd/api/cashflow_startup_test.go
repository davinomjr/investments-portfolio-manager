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

// storedIDs returns the IDs of the rules in the database, highest position first.
func storedIDs(t *testing.T, database *sql.DB) []string {
	t.Helper()
	rules, _, err := db.LoadCashflowRules(context.Background(), database)
	if err != nil {
		t.Fatalf("load stored rules: %v", err)
	}
	var ids []string
	for _, r := range rules {
		ids = append(ids, r.Rule.ID)
	}
	return ids
}

func checkStart(t *testing.T, database *sql.DB, err error, wantIDs []string, wantErr string) {
	t.Helper()
	if wantErr == "" && err != nil {
		t.Fatalf("error = %v, want nil", err)
	}
	if wantErr != "" && (err == nil || !strings.Contains(err.Error(), wantErr)) {
		t.Fatalf("error = %v, want it to contain %q", err, wantErr)
	}
	if got := storedIDs(t, database); !slices.Equal(got, wantIDs) {
		t.Fatalf("stored rules = %v, want %v", got, wantIDs)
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
		{name: "forced insert failure stores none", raw: twoRulesRaw, forceFailure: true, wantErr: databaseErrTxt},
		{name: "parse failure stores none", raw: parseBadRaw, wantErr: parseErrText},
		{name: "unknown category stores none", raw: seedBadRaw, wantErr: seedErrText},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			database := migratedDB(t)
			if tt.forceFailure {
				if _, err := database.Exec(failRulesTriggerSQL); err != nil {
					t.Fatalf("create trigger: %v", err)
				}
			}
			err := startCashflowRules(database, rulesConfig(t, tt.raw))
			checkStart(t, database, err, tt.wantIDs, tt.wantErr)
		})
	}
}

func TestStartCashflowRulesSecondStartAndBadValueAfterImport(t *testing.T) {
	database := migratedDB(t)
	cfg := rulesConfig(t, twoRulesRaw)

	checkStart(t, database, startCashflowRules(database, cfg), twoRuleIDs, "")
	checkStart(t, database, startCashflowRules(database, cfg), twoRuleIDs, "")

	// The variable is not read after the import, so a bad edit neither fails startup nor changes the stored rules.
	checkStart(t, database, startCashflowRules(database, rulesConfig(t, parseBadRaw)), twoRuleIDs, "")
}

// The rules must reach the page: the summary lists the stored rules the service reads.
func TestStartCashflowRulesReachSummary(t *testing.T) {
	tests := []struct {
		name        string
		raw         string
		wantIDs     []string
		wantFailure bool
	}{
		{name: "valid", raw: twoRulesRaw, wantIDs: twoRuleIDs},
		{name: "bad value stores none", raw: parseBadRaw, wantIDs: nil, wantFailure: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			database := migratedDB(t)
			cfg := config.Config{Cashflow: rulesConfig(t, tt.raw)}
			failure := startCashflowRules(database, cfg.Cashflow)
			svc := buildService(database, cfg, failure)

			if (svc.CashflowRuleFailure != nil) != tt.wantFailure {
				t.Fatalf("service failure = %v, want failure %v", svc.CashflowRuleFailure, tt.wantFailure)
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
