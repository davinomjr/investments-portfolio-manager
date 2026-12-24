package config

import (
	"reflect"
	"strings"
	"testing"
)

const validRule = `{"id":"issuer_c_bill","match":"FAKE TX: needle bill","account_type":"BANK","direction":"debit","class":"card_payment"}`

func TestLoadCashflowRulesValid(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want []CashflowRule
	}{
		{
			name: "class effect on bank debit",
			raw:  `[` + validRule + `]`,
			want: []CashflowRule{{ID: "issuer_c_bill", Match: "FAKE TX: needle bill", AccountType: "BANK", Direction: "debit", Class: "card_payment"}},
		},
		{
			name: "category effect on card debit, order kept",
			raw:  `[{"id":"merchant_m","match":"merchant m","account_type":"CREDIT","category":"Subscriptions"},{"id":"a1_b2","match":"  padded  ","account_type":"BANK","class":"generic_transfer","direction":"credit"}]`,
			want: []CashflowRule{
				{ID: "merchant_m", Match: "merchant m", AccountType: "CREDIT", Category: "Subscriptions"},
				{ID: "a1_b2", Match: "  padded  ", AccountType: "BANK", Class: "generic_transfer", Direction: "credit"},
			},
		},
		{
			name: "empty array is no rules",
			raw:  `[]`,
			want: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := LoadCashflowFrom(mapEnv(map[string]string{"CASHFLOW_RULES": tt.raw}))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(cfg.Rules, tt.want) {
				t.Fatalf("rules = %#v, want %#v", cfg.Rules, tt.want)
			}
		})
	}
}

func TestLoadCashflowRulesUnsetGivesNone(t *testing.T) {
	cfg, err := LoadCashflowFrom(mapEnv(map[string]string{}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Rules != nil {
		t.Fatalf("rules = %#v, want nil", cfg.Rules)
	}
	cfg, err = LoadCashflowFrom(mapEnv(map[string]string{"CASHFLOW_RULES": "   "}))
	if err != nil || cfg.Rules != nil {
		t.Fatalf("blank value should be absent, got rules %#v, err %v", cfg.Rules, err)
	}
}

// rulesLoadErr is the parse error of CASHFLOW_RULES. LoadCashflowFrom reports it in RulesErr, not as its own error.
func rulesLoadErr(raw string) error {
	cfg, err := LoadCashflowFrom(mapEnv(map[string]string{"CASHFLOW_RULES": raw}))
	if err != nil {
		return err
	}
	return cfg.RulesErr
}

func TestLoadCashflowRulesRejected(t *testing.T) {
	tests := []struct {
		name      string
		raw       string
		wantIndex string
	}{
		{name: "malformed json", raw: `[{"id":`, wantIndex: ""},
		{name: "not an array", raw: validRule, wantIndex: ""},
		{name: "null element", raw: `[null]`, wantIndex: "rule 1"},
		{name: "trailing data after array", raw: `[` + validRule + `] x`, wantIndex: ""},
		{name: "second array", raw: `[` + validRule + `][]`, wantIndex: ""},
		{name: "unknown key", raw: `[{"id":"a_1","match":"fake tx","account_type":"BANK","class":"card_payment","directon":"debit"}]`, wantIndex: "rule 1"},
		{name: "duplicate key", raw: `[{"id":"a_1","id":"b_2","match":"fake tx","account_type":"BANK","class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "duplicate key on second rule", raw: `[` + validRule + `,{"id":"a_1","match":"fake tx","match":"fake tx","account_type":"BANK","class":"card_payment"}]`, wantIndex: "rule 2"},
		{name: "missing id", raw: `[{"match":"fake tx","account_type":"BANK","class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "id uppercase", raw: `[{"id":"Issuer","match":"fake tx","account_type":"BANK","class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "id over 20 characters", raw: `[{"id":"aaaaaaaaaaaaaaaaaaaaa","match":"fake tx","account_type":"BANK","class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "id other characters", raw: `[{"id":"a-b","match":"fake tx","account_type":"BANK","class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "duplicate id", raw: `[` + validRule + `,{"id":"issuer_c_bill","match":"fake tx","account_type":"BANK","class":"card_payment"}]`, wantIndex: "rule 2"},
		{name: "empty match", raw: `[{"id":"a_1","match":"","account_type":"BANK","class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "match under 3 after folding", raw: `[{"id":"a_1","match":"  Ãé ","account_type":"BANK","class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "decomposed accent folds to two characters", raw: `[{"id":"a_1","match":"a\u0301b","account_type":"BANK","class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "miscased key lowercase class", raw: `[{"id":"a_1","match":"fake tx","account_type":"BANK","Class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "miscased key id", raw: `[{"ID":"a_1","match":"fake tx","account_type":"BANK","class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "miscased key match", raw: `[{"id":"a_1","Match":"fake tx","account_type":"BANK","class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "miscased key account_type", raw: `[{"id":"a_1","match":"fake tx","ACCOUNT_TYPE":"BANK","class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "miscased key direction", raw: `[{"id":"a_1","match":"fake tx","account_type":"BANK","Direction":"debit","class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "miscased key category", raw: `[{"id":"a_1","match":"fake tx","account_type":"BANK","Category":"Subscriptions"}]`, wantIndex: "rule 1"},
		{name: "miscased duplicate class", raw: `[{"id":"a_1","match":"fake tx","account_type":"BANK","class":"card_payment","Class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "miscased duplicate direction", raw: `[{"id":"a_1","match":"fake tx","account_type":"BANK","direction":"debit","DIRECTION":"debit","class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "long s spelling of class", raw: `[{"id":"a_1","match":"fake tx","account_type":"BANK","claſſ":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "null id", raw: `[{"id":null,"match":"fake tx","account_type":"BANK","class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "null match", raw: `[{"id":"a_1","match":null,"account_type":"BANK","class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "null account_type", raw: `[{"id":"a_1","match":"fake tx","account_type":null,"class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "null direction", raw: `[{"id":"a_1","match":"fake tx","account_type":"BANK","direction":null,"class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "null class", raw: `[{"id":"a_1","match":"fake tx","account_type":"BANK","class":null,"category":"Subscriptions"}]`, wantIndex: "rule 1"},
		{name: "empty class", raw: `[{"id":"a_1","match":"fake tx","account_type":"BANK","class":""}]`, wantIndex: "rule 1"},
		{name: "empty class with category", raw: `[{"id":"a_1","match":"fake tx","account_type":"BANK","class":"","category":"Subscriptions"}]`, wantIndex: "rule 1"},
		{name: "empty category", raw: `[{"id":"a_1","match":"fake tx","account_type":"BANK","category":""}]`, wantIndex: "rule 1"},
		{name: "null category", raw: `[{"id":"a_1","match":"fake tx","account_type":"BANK","class":"card_payment","category":null}]`, wantIndex: "rule 1"},
		{name: "match missing", raw: `[{"id":"a_1","account_type":"BANK","class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "missing account_type", raw: `[{"id":"a_1","match":"fake tx","class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "invalid account_type", raw: `[{"id":"a_1","match":"fake tx","account_type":"bank","class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "invalid direction", raw: `[{"id":"a_1","match":"fake tx","account_type":"BANK","direction":"both","class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "empty direction", raw: `[{"id":"a_1","match":"fake tx","account_type":"BANK","direction":"","class":"card_payment"}]`, wantIndex: "rule 1"},
		{name: "no effect", raw: `[{"id":"a_1","match":"fake tx","account_type":"BANK"}]`, wantIndex: "rule 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := rulesLoadErr(tt.raw)
			if err == nil {
				t.Fatal("expected an error")
			}
			msg := err.Error()
			if !strings.Contains(msg, "CASHFLOW_RULES") {
				t.Fatalf("error %q does not name CASHFLOW_RULES", msg)
			}
			if tt.wantIndex != "" && !strings.Contains(msg, tt.wantIndex) {
				t.Fatalf("error %q does not name %q", msg, tt.wantIndex)
			}
		})
	}
}

// Failing configs carry fake match text and id; neither may appear in any error.
func TestLoadCashflowRulesErrorsOmitRuleText(t *testing.T) {
	const fakeMatch = "FAKE TX: needle"
	const fakeID = "fakeid_needle"
	raws := []string{
		`[{"id":"` + fakeID + `","match":"` + fakeMatch + ` x","account_type":"BANK","class":"card_payment","extra":"` + fakeMatch + `"}]`,
		`[{"id":"` + fakeID + `","match":"` + fakeMatch + `","match":"` + fakeMatch + `","account_type":"BANK","class":"card_payment"}]`,
		`[{"id":"` + fakeID + `","match":"` + fakeMatch + `","account_type":"NOPE","class":"card_payment"}]`,
		`[{"id":"` + fakeID + `","match":"` + fakeMatch + `","account_type":"BANK","direction":"` + fakeMatch + `","class":"card_payment"}]`,
		`[{"id":"` + fakeID + `","match":"` + fakeMatch + `","account_type":"BANK"}]`,
		`[{"id":"` + fakeID + `","match":"` + fakeMatch + `","account_type":"BANK","class":"card_payment"},{"id":"` + fakeID + `","match":"x","account_type":"BANK","class":"card_payment"}]`,
		`[{"id":"BAD ` + fakeID + `","match":"` + fakeMatch + `","account_type":"BANK","class":"card_payment"}]`,
		`[{"id":"` + fakeID + `","match":"` + fakeMatch + `","account_type":"BANK","class":"card_payment"`,
		`[{"id":"` + fakeID + `","match":` + fakeMatch + `,"account_type":"BANK","class":"card_payment"}]`,
		`[{"id":"` + fakeID + `","match":"` + fakeMatch + `","account_type":"BANK","class":"card_payment"}] ` + fakeMatch,
		`[{"id":"` + fakeID + `","match":"` + fakeMatch + `","account_type":"BANK","class":"card_payment"}`,
	}
	for i, raw := range raws {
		err := rulesLoadErr(raw)
		if err == nil {
			t.Fatalf("case %d: expected an error", i)
		}
		msg := err.Error()
		for _, needle := range []string{fakeMatch, fakeID, "needle"} {
			if strings.Contains(msg, needle) {
				t.Fatalf("case %d: error %q contains %q", i, msg, needle)
			}
		}
	}
}
