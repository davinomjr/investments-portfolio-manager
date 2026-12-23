package config

import "testing"

// The exact text pins each problem and, for rules with two problems, which one is reported first.
func TestLoadCashflowRulesExactErrorText(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "empty id", raw: `[{"id":"","match":"fake tx","account_type":"BANK","class":"card_payment"}]`, want: "CASHFLOW_RULES rule 1: id missing or invalid"},
		{name: "page id is not an imported id", raw: `[{"id":"r-0a1b","match":"fake tx","account_type":"BANK","class":"card_payment"}]`, want: "CASHFLOW_RULES rule 1: id missing or invalid"},
		{name: "duplicate id on second rule", raw: `[` + validRule + `,` + validRule + `]`, want: "CASHFLOW_RULES rule 2: duplicate id"},
		{name: "match under 3 characters", raw: `[{"id":"a_1","match":"ab","account_type":"BANK","class":"card_payment"}]`, want: "CASHFLOW_RULES rule 1: match missing or under 3 characters"},
		{name: "account type invalid", raw: `[{"id":"a_1","match":"fake tx","account_type":"NOPE","class":"card_payment"}]`, want: "CASHFLOW_RULES rule 1: account_type missing or invalid"},
		{name: "direction invalid", raw: `[{"id":"a_1","match":"fake tx","account_type":"BANK","direction":"both","class":"card_payment"}]`, want: "CASHFLOW_RULES rule 1: invalid direction"},
		{name: "direction present but empty", raw: `[{"id":"a_1","match":"fake tx","account_type":"BANK","direction":"","class":"card_payment"}]`, want: "CASHFLOW_RULES rule 1: invalid direction"},
		{name: "class present but empty", raw: `[{"id":"a_1","match":"fake tx","account_type":"BANK","class":""}]`, want: "CASHFLOW_RULES rule 1: unknown class"},
		{name: "category present but empty", raw: `[{"id":"a_1","match":"fake tx","account_type":"BANK","category":""}]`, want: "CASHFLOW_RULES rule 1: unknown category"},
		{name: "no effect", raw: `[{"id":"a_1","match":"fake tx","account_type":"BANK"}]`, want: "CASHFLOW_RULES rule 1: no effect: set class or category"},
		{name: "id before match", raw: `[{"id":"a-b","match":"ab","account_type":"BANK","class":"card_payment"}]`, want: "CASHFLOW_RULES rule 1: id missing or invalid"},
		{name: "match before account type", raw: `[{"id":"a_1","match":"ab","account_type":"NOPE","class":"card_payment"}]`, want: "CASHFLOW_RULES rule 1: match missing or under 3 characters"},
		{name: "direction before empty class", raw: `[{"id":"a_1","match":"fake tx","account_type":"BANK","direction":"both","class":""}]`, want: "CASHFLOW_RULES rule 1: invalid direction"},
		{name: "empty class before no effect", raw: `[{"id":"a_1","match":"fake tx","account_type":"BANK","class":"","category":""}]`, want: "CASHFLOW_RULES rule 1: unknown class"},
		{name: "duplicate id before short match", raw: `[` + validRule + `,{"id":"issuer_c_bill","match":"ab","account_type":"BANK","class":"card_payment"}]`, want: "CASHFLOW_RULES rule 2: duplicate id"},
		{name: "fails on the second rule only", raw: `[` + validRule + `,{"id":"a_1","match":"fake tx","account_type":"BANK"}]`, want: "CASHFLOW_RULES rule 2: no effect: set class or category"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := LoadCashflowFrom(mapEnv(map[string]string{"CASHFLOW_RULES": tt.raw}))
			if err == nil {
				t.Fatal("expected an error")
			}
			if err.Error() != tt.want {
				t.Fatalf("error = %q, want %q", err.Error(), tt.want)
			}
		})
	}
}
