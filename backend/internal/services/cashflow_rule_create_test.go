package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/piimask"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Match text comes from testfixture.Description.

var errRuleFaultFake = errors.New("fake forced failure")

const (
	cashflowRuleCreateNewCat   = "FAKE CREATED CATEGORY"
	cashflowRuleCreateSQL      = `SELECT COUNT(*) FROM cashflow_rules`
	cashflowRuleCreateOwnerSQL = `SELECT COUNT(*) FROM cashflow_owner_categories`
	cashflowRuleCreateRowSQL   = `SELECT id FROM cashflow_rules ORDER BY position DESC, id LIMIT 1`
)

// cashflowRuleBody builds a request body from a map, so every value is JSON-escaped.
func cashflowRuleBody(t *testing.T, fields map[string]any) []byte {
	t.Helper()
	b, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	return b
}

func cashflowRuleParse(t *testing.T, body []byte) CashflowRuleDraft {
	t.Helper()
	d, err := ParseCashflowRuleBody(body)
	if err != nil {
		t.Fatalf("parse %s: %v", body, err)
	}
	return d
}

// cashflowRuleState is every table a failed save must leave as it found it.
func cashflowRuleState(t *testing.T, svc *Service) string {
	t.Helper()
	var rules, owners int
	if err := svc.DB.QueryRowContext(context.Background(), cashflowRuleCreateSQL).Scan(&rules); err != nil {
		t.Fatalf("count rules: %v", err)
	}
	if err := svc.DB.QueryRowContext(context.Background(), cashflowRuleCreateOwnerSQL).Scan(&owners); err != nil {
		t.Fatalf("count owner categories: %v", err)
	}
	return fmt.Sprintf("rules=%d owners=%d\n%s", rules, owners, cashflowWriteDump(t, svc))
}

// cashflowRuleSetup is the write fixture with a reviewed manual edit on the spending row, which a rule clears.
func cashflowRuleSetup(t *testing.T) (*Service, string) {
	t.Helper()
	svc, spendName := cashflowWriteSetup(t)
	_, err := svc.DB.ExecContext(context.Background(),
		`INSERT INTO transaction_overrides(transaction_id, category, updated_at, reviewed) VALUES(?, ?, ?, 1)`,
		cashflowWriteSpendID, spendName, cashflowWriteStamp)
	if err != nil {
		t.Fatalf("seed manual edit: %v", err)
	}
	return svc, spendName
}

func TestCreateCashflowRuleClearsRowAndKeepsMonth(t *testing.T) {
	svc, spendName := cashflowRuleSetup(t)
	match := testfixture.Description("spend")
	body := cashflowRuleBody(t, map[string]any{
		"match": match, "account_type": "BANK", "result": map[string]any{"category": spendName},
		"transaction_id": cashflowWriteSpendID, "month_offset": 1,
	})
	created, err := svc.CreateCashflowRule(context.Background(), cashflowRuleParse(t, body))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Rule.Match != match || created.Rule.Revision != 1 || !created.Rule.Editable {
		t.Fatalf("rule = %+v", created.Rule)
	}
	if created.Counts.Applied != 1 {
		t.Fatalf("applied = %d, want 1", created.Counts.Applied)
	}
	st, ok := cashflowWriteRead(t, svc, cashflowWriteSpendID)
	if !ok {
		t.Fatal("override row was removed; month offset must stay")
	}
	if st.Category != "" || st.Kind != nil || st.Reviewed != nil {
		t.Fatalf("override not cleared: %+v", st)
	}
	if st.MonthOffset == nil || *st.MonthOffset != 1 {
		t.Fatalf("month offset = %v, want 1", st.MonthOffset)
	}
}

func TestCreateCashflowRuleNewCategoryIsStoredWithRule(t *testing.T) {
	svc, _ := cashflowWriteSetup(t)
	body := cashflowRuleBody(t, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "direction": "debit",
		"result": map[string]any{}, "new_category": "  " + cashflowRuleCreateNewCat + " ",
	})
	created, err := svc.CreateCashflowRule(context.Background(), cashflowRuleParse(t, body))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Rule.Category != cashflowRuleCreateNewCat {
		t.Fatalf("category = %q, want the trimmed new name", created.Rule.Category)
	}
	var n int
	if err := svc.DB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM cashflow_owner_categories WHERE name = ?`, cashflowRuleCreateNewCat).Scan(&n); err != nil || n != 1 {
		t.Fatalf("owner category rows = %d, err %v", n, err)
	}
}

// Each step is forced to fail in turn. The save must return the error and leave every table as it was.
func TestCreateCashflowRuleFaultAtEachStepLeavesDBIdentical(t *testing.T) {
	steps := []struct {
		name, step string
		fields     map[string]any
	}{
		{"category insert", cashflowRuleStepCategory, map[string]any{"new_category": cashflowRuleCreateNewCat, "result": map[string]any{}}},
		{"rule insert", cashflowRuleStepRule, nil},
		{"override clear", cashflowRuleStepClear, nil},
		{"month change", cashflowRuleStepMonth, nil},
	}
	for _, tt := range steps {
		t.Run(tt.name, func(t *testing.T) {
			svc, spendName := cashflowRuleSetup(t)
			before := cashflowRuleState(t, svc)
			fields := map[string]any{
				"match": testfixture.Description("spend"), "account_type": "BANK",
				"result": map[string]any{"category": spendName}, "transaction_id": cashflowWriteSpendID, "month_offset": 1,
			}
			if tt.fields != nil {
				fields["new_category"] = tt.fields["new_category"]
				fields["result"] = map[string]any{}
			}
			svc.cashflowRuleFault = func(step string) error {
				if step == tt.step {
					return errRuleFaultFake
				}
				return nil
			}
			_, err := svc.CreateCashflowRule(context.Background(), cashflowRuleParse(t, cashflowRuleBody(t, fields)))
			if !errors.Is(err, errRuleFaultFake) {
				t.Fatalf("err = %v, want the forced failure", err)
			}
			if after := cashflowRuleState(t, svc); after != before {
				t.Fatalf("db changed after a failed save\nbefore:\n%s\nafter:\n%s", before, after)
			}
		})
	}
}

// Rejections write nothing and return the fixed text the API maps to a status.
func TestCreateCashflowRuleRejectsWithoutWriting(t *testing.T) {
	tests := []struct {
		name   string
		fields map[string]any
		want   error
	}{
		{"text the row does not have", map[string]any{"match": "FAKE NOWHERE", "account_type": "BANK", "result": map[string]any{"category": "%SPEND%"}, "transaction_id": cashflowWriteSpendID}, errRuleNotDecided},
		{"card purchase given a move", map[string]any{"match": testfixture.Description("spend"), "account_type": "CREDIT", "direction": "debit", "result": map[string]any{"move_type": "investment", "class": "investment_move"}, "transaction_id": cashflowWriteSpendID}, errRuleInvalid},
		{"pii in match", map[string]any{"match": "FAKE 123.456.789-09", "account_type": "BANK", "result": map[string]any{"category": "%SPEND%"}}, errRuleInvalid},
		{"short match", map[string]any{"match": "ab", "account_type": "BANK", "result": map[string]any{"category": "%SPEND%"}}, errRuleInvalid},
		{"unknown category", map[string]any{"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": "FAKE GONE"}}, errRuleInvalid},
		{"duplicate category", map[string]any{"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{}, "new_category": "%SPEND_LOWER%"}, errRuleCategoryTake},
		{"uncategorized name", map[string]any{"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{}, "new_category": "uncategorized"}, errRuleCategoryName},
		{"month without row", map[string]any{"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": "%SPEND%"}, "month_offset": 1}, errRuleInvalid},
		{"month out of range", map[string]any{"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": "%SPEND%"}, "transaction_id": cashflowWriteSpendID, "month_offset": 2}, errRuleInvalid},
		{"unknown transaction", map[string]any{"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": "%SPEND%"}, "transaction_id": "tx-missing"}, ErrCashflowTransactionNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, spendName := cashflowRuleSetup(t)
			before := cashflowRuleState(t, svc)
			fields := cashflowRuleSubstitute(tt.fields, spendName)
			_, err := svc.CreateCashflowRule(context.Background(), cashflowRuleParse(t, cashflowRuleBody(t, fields)))
			if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if after := cashflowRuleState(t, svc); after != before {
				t.Fatalf("a rejected save wrote something\nbefore:\n%s\nafter:\n%s", before, after)
			}
		})
	}
}

// cashflowRuleSubstitute fills the placeholders the table uses for real fake names of the fixture.
func cashflowRuleSubstitute(fields map[string]any, spendName string) map[string]any {
	out := map[string]any{}
	for k, v := range fields {
		if s, ok := v.(string); ok {
			s = strings.ReplaceAll(s, "%SPEND%", spendName)
			s = strings.ReplaceAll(s, "%SPEND_LOWER%", strings.ToLower(spendName))
			v = s
		}
		if m, ok := v.(map[string]any); ok {
			inner := map[string]any{}
			for ik, iv := range m {
				if s, ok := iv.(string); ok {
					iv = strings.ReplaceAll(s, "%SPEND%", spendName)
				}
				inner[ik] = iv
			}
			v = inner
		}
		out[k] = v
	}
	return out
}

func TestCreateCashflowRuleFixtureMaskCase(t *testing.T) {
	if piimask.Description("FAKE 123.456.789-09") == "FAKE 123.456.789-09" {
		t.Fatal("the PII fixture is not masked; the rejection test would prove nothing")
	}
}

func TestParseCashflowRuleBodyRejectsMalformed(t *testing.T) {
	tests := []struct{ name, body string }{
		{"unknown top key", `{"match":"FAKE ABC","account_type":"BANK","result":{"category":"X"},"extra":1}`},
		{"duplicate top key", `{"match":"FAKE ABC","match":"FAKE ABD","account_type":"BANK","result":{"category":"X"}}`},
		{"unknown result key", `{"match":"FAKE ABC","account_type":"BANK","result":{"category":"X","other":"y"}}`},
		{"duplicate result key", `{"match":"FAKE ABC","account_type":"BANK","result":{"class":"a","class":"b"}}`},
		{"null match", `{"match":null,"account_type":"BANK","result":{"category":"X"}}`},
		{"missing result", `{"match":"FAKE ABC","account_type":"BANK"}`},
		{"null result", `{"match":"FAKE ABC","account_type":"BANK","result":null}`},
		{"wrong type", `{"match":3,"account_type":"BANK","result":{"category":"X"}}`},
		{"trailing data", `{"match":"FAKE ABC","account_type":"BANK","result":{"category":"X"}} {}`},
		{"not an object", `["FAKE ABC"]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := ParseCashflowRuleBody([]byte(tt.body)); !errors.Is(err, errRuleInvalid) {
				t.Fatalf("err = %v, want invalid rule", err)
			}
		})
	}
}

// A rule created later is newest, so it takes the row over an older rule that also matches.
func TestCreateCashflowRuleNewestWins(t *testing.T) {
	svc, spendName := cashflowWriteSetup(t)
	match := testfixture.Description("spend")
	older := cashflowRuleBody(t, map[string]any{"match": match, "account_type": "BANK", "result": map[string]any{"category": spendName}})
	first, err := svc.CreateCashflowRule(context.Background(), cashflowRuleParse(t, older))
	if err != nil {
		t.Fatalf("older: %v", err)
	}
	newer := cashflowRuleBody(t, map[string]any{"match": match, "account_type": "BANK", "result": map[string]any{"category": spendName}})
	second, err := svc.CreateCashflowRule(context.Background(), cashflowRuleParse(t, newer))
	if err != nil {
		t.Fatalf("newer: %v", err)
	}
	var top string
	if err := svc.DB.QueryRowContext(context.Background(), cashflowRuleCreateRowSQL).Scan(&top); err != nil {
		t.Fatalf("top rule: %v", err)
	}
	if top != second.Rule.ID || top == first.Rule.ID {
		t.Fatalf("top rule = %s, want the newer %s", top, second.Rule.ID)
	}
	data, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	for _, row := range data.classifyAll() {
		if row.Input.Row.ID == cashflowWriteSpendID && row.Result.RuleID != second.Rule.ID {
			t.Fatalf("row decided by %q, want the newer rule %q", row.Result.RuleID, second.Rule.ID)
		}
	}
}

// A committed (future-dated) row can take a rule: the rule applies from its date.
func TestCreateCashflowRuleCommittedRow(t *testing.T) {
	svc, spendName := cashflowWriteSetup(t)
	body := cashflowRuleBody(t, map[string]any{
		"match": testfixture.Description("pending"), "account_type": "BANK",
		"result": map[string]any{"category": spendName}, "transaction_id": cashflowWritePending,
	})
	if _, err := svc.CreateCashflowRule(context.Background(), cashflowRuleParse(t, body)); err != nil {
		t.Fatalf("committed row: %v", err)
	}
}
