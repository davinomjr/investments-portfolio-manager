package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/models"
)

// bannerNeedle is fake rule text that a bad value carries. It must reach neither the logs nor the banner.
const bannerNeedle = "needlezq"

func TestCashflowRulesImportStatusInSummary(t *testing.T) {
	wrongTypeRaw := `[` + validRule + `,{"id":"needle_id","match":5,"account_type":"BANK","class":"card_payment"}]`
	tests := []struct {
		name         string
		raw          string
		forceFailure bool
		want         models.CashflowRulesImport
	}{
		{name: "no failure", raw: twoRulesRaw, want: models.CashflowRulesImport{}},
		{name: "validation failure names its rule", raw: seedBadRaw, want: models.CashflowRulesImport{Failed: true, Rule: 2}},
		{name: "database failure names no rule", raw: twoRulesRaw, forceFailure: true, want: models.CashflowRulesImport{Failed: true}},
		{name: "parse failure names no rule", raw: parseBadRaw, want: models.CashflowRulesImport{Failed: true}},
		{name: "wrong value type names no rule", raw: wrongTypeRaw, want: models.CashflowRulesImport{Failed: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logBuf bytes.Buffer
			prevOut := log.Writer()
			log.SetOutput(&logBuf)
			defer log.SetOutput(prevOut)

			database := migratedDB(t)
			if tt.forceFailure {
				if _, err := database.Exec(failRulesTriggerSQL); err != nil {
					t.Fatalf("create trigger: %v", err)
				}
			}
			cfg := config.Config{Cashflow: rulesConfig(t, tt.raw)}
			failure := startCashflowRules(database, cfg.Cashflow)
			svc := buildService(database, cfg, failure)

			summary, err := svc.CashflowSummary(context.Background())
			if err != nil {
				t.Fatalf("CashflowSummary: %v", err)
			}
			if summary.RulesImport != tt.want {
				t.Fatalf("rules_import = %+v, want %+v", summary.RulesImport, tt.want)
			}

			// The JSON the page reads: the banner object is only the flag and the number.
			var fields map[string]json.RawMessage
			body, err := json.Marshal(summary)
			if err != nil {
				t.Fatalf("marshal summary: %v", err)
			}
			if err := json.Unmarshal(body, &fields); err != nil {
				t.Fatalf("decode summary: %v", err)
			}
			if strings.Contains(string(fields["rules_import"]), bannerNeedle) {
				t.Errorf("rules_import carries rule text: %s", fields["rules_import"])
			}
			if strings.Contains(logBuf.String(), bannerNeedle) {
				t.Errorf("startup log carries rule text: %q", logBuf.String())
			}
			if failure != nil && strings.Contains(failure.Error(), bannerNeedle) {
				t.Errorf("import error carries rule text: %q", failure.Error())
			}
		})
	}
}

func TestCashflowRulesImportStatusJSON(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "no failure", raw: twoRulesRaw, want: `{"failed":false,"rule":0}`},
		{name: "validation failure", raw: seedBadRaw, want: `{"failed":true,"rule":2}`},
		{name: "parse failure", raw: parseBadRaw, want: `{"failed":true,"rule":0}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			database := migratedDB(t)
			cfg := config.Config{Cashflow: rulesConfig(t, tt.raw)}
			svc := buildService(database, cfg, startCashflowRules(database, cfg.Cashflow))
			summary, err := svc.CashflowSummary(context.Background())
			if err != nil {
				t.Fatalf("CashflowSummary: %v", err)
			}
			got, err := json.Marshal(summary.RulesImport)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if string(got) != tt.want {
				t.Fatalf("rules_import JSON = %s, want %s", got, tt.want)
			}
		})
	}
}
