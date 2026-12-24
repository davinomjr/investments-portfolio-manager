package config

import (
	"strings"
	"testing"
)

func providerEnv(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

func TestLoadProviderAccountCombinations(t *testing.T) {
	const (
		id     = "CASHFLOW_PROVIDER_ITEM_ID"
		rsu    = "CASHFLOW_PROVIDER_RSU_MARKERS"
		broker = "CASHFLOW_PROVIDER_BROKER_MARKERS"
	)
	all := map[string]string{id: "item-abc", rsu: "RSU TEXT, OTHER", broker: "BROKER TEXT"}
	tests := []struct {
		name       string
		vars       map[string]string
		wantErrVar string
		wantItem   string
		wantRSU    int
		wantBroker int
	}{
		{name: "none set is off", vars: map[string]string{}},
		{name: "blank values count as unset", vars: map[string]string{id: "  ", rsu: " , ", broker: ""}},
		{name: "all three set", vars: all, wantItem: "item-abc", wantRSU: 2, wantBroker: 1},
		{name: "only item set", vars: map[string]string{id: "item-abc"}, wantErrVar: rsu},
		{name: "item and rsu set, broker missing", vars: map[string]string{id: "item-abc", rsu: "RSU TEXT"}, wantErrVar: broker},
		{name: "only broker set", vars: map[string]string{broker: "BROKER TEXT"}, wantErrVar: id},
		{name: "rsu and broker set, item missing", vars: map[string]string{rsu: "RSU TEXT", broker: "BROKER TEXT"}, wantErrVar: id},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := LoadCashflowFrom(providerEnv(tt.vars))
			if tt.wantErrVar != "" {
				if err == nil {
					t.Fatalf("want error naming %s", tt.wantErrVar)
				}
				if !strings.Contains(err.Error(), tt.wantErrVar) {
					t.Errorf("error %q does not name %s", err, tt.wantErrVar)
				}
				for _, value := range tt.vars {
					if value != "" && strings.Contains(err.Error(), value) {
						t.Errorf("error %q carries a configured value", err)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if cfg.ProviderItemID != tt.wantItem {
				t.Errorf("ProviderItemID=%q, want %q", cfg.ProviderItemID, tt.wantItem)
			}
			if len(cfg.ProviderRSUMarkers) != tt.wantRSU || len(cfg.ProviderBrokerMarkers) != tt.wantBroker {
				t.Errorf("markers rsu=%d broker=%d, want %d %d", len(cfg.ProviderRSUMarkers), len(cfg.ProviderBrokerMarkers), tt.wantRSU, tt.wantBroker)
			}
		})
	}
}

func TestProviderAccountVariablesLeaveFingerprintUnchanged(t *testing.T) {
	base, err := LoadCashflowFrom(providerEnv(map[string]string{"CASHFLOW_SALARY_ISPBS": "12345678"}))
	if err != nil {
		t.Fatal(err)
	}
	with, err := LoadCashflowFrom(providerEnv(map[string]string{
		"CASHFLOW_SALARY_ISPBS":            "12345678",
		"CASHFLOW_PROVIDER_ITEM_ID":        "item-abc",
		"CASHFLOW_PROVIDER_RSU_MARKERS":    "RSU TEXT",
		"CASHFLOW_PROVIDER_BROKER_MARKERS": "BROKER TEXT",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if base.SourceFingerprint() != with.SourceFingerprint() {
		t.Error("setting the provider account variables changed the source fingerprint")
	}
}
