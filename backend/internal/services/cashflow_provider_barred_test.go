package services

import (
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
)

// barredCase is a row no description rule may decide, with the text of the rule that matches it.
type barredCase struct {
	name string
	in   cashflowInput
	text string
}

func barredRule(text string, accountType string) db.ResolvedCashflowRule {
	return db.ResolvedCashflowRule{
		Rule:  config.CashflowRule{ID: "fake-barred", Match: text, AccountType: config.RuleAccountType(accountType)},
		Class: classSpending,
	}
}

func barredProviderCases() []barredCase {
	return []barredCase{
		{name: "step 1 reais account", text: "fake step one",
			in: provStepInput(provStepRow("fake step one", txTypeCredit, "BRL", 100, nil), accountTypeBank, defaultCurrency)},
		{name: "step 2 reais row in dollar account", text: "fake step two",
			in: provStepInput(provStepRow("fake step two", txTypeCredit, "BRL", 100, nil), accountTypeBank, fxDollarCurrency)},
		{name: "step 3 sign disagrees", text: "fake step three",
			in: provStepDollar("fake step three", txTypeCredit, -10, 0)},
		{name: "step 4 rsu credit", text: provStepRSUText,
			in: provStepDollar(provStepRSUText, txTypeCredit, 10, 5000)},
		{name: "step 5 broker debit", text: provStepBrokerText,
			in: provStepDollar(provStepBrokerText, txTypeDebit, -10, -5000)},
		{name: "bank rsu credit while the provider is read", text: "fake bank credit",
			in: barredBankRow("fake bank credit", txTypeCredit, sourceRSU)},
		{name: "bank provider debit while the provider is read", text: "fake bank debit",
			in: barredBankRow("fake bank debit", txTypeDebit, sourceProviderOut)},
		{name: "step 7 reais row of an account with no currency", text: "fake merchant",
			in: provStepInput(provStepRow("fake merchant", txTypeDebit, defaultCurrency, -10, nil), accountTypeBank, "")},
		{name: "step 7 dollar card of the provider account", text: "fake merchant",
			in: provStepInput(provStepRow("fake merchant", txTypeDebit, fxDollarCurrency, -10, &cashflowConversion{Cents: -1000, HasRate: true}), accountTypeCredit, fxDollarCurrency)},
		{name: "step 7 euro row of a dollar account", text: "fake merchant",
			in: provStepInput(provStepRow("fake merchant", txTypeDebit, "EUR", -10, nil), accountTypeBank, fxDollarCurrency)},
		{name: "step 7 dollar row of an account in euros", text: "fake merchant",
			in: provStepInput(provStepRow("fake merchant", txTypeDebit, fxDollarCurrency, -10, &cashflowConversion{Cents: -1000, HasRate: true}), accountTypeBank, "EUR")},
	}
}

// barredBankRow is a bank row of a reais account while the provider item is read.
func barredBankRow(desc, typ, source string) cashflowInput {
	row := provStepRow(desc, typ, defaultCurrency, 100, nil)
	row.SourceClass = source
	if typ == txTypeDebit {
		row.Amount = -100
	}
	in := provStepInput(row, accountTypeBank, defaultCurrency)
	in.Provider = false
	return in
}

func TestCashflowRuleBarredRows(t *testing.T) {
	for _, tc := range barredProviderCases() {
		t.Run(tc.name, func(t *testing.T) {
			rule := barredRule(tc.text, accountTypeBank)
			plain := tc.in
			withRule := tc.in
			withRule.Rules = []db.ResolvedCashflowRule{rule}

			if !cashflowRuleBarred(withRule) {
				t.Fatalf("row is not barred")
			}
			if got, want := classifyCashflow(withRule), classifyCashflow(plain); !cashflowSameOutcome(got, want) || got.RuleID != "" {
				t.Errorf("classify with rule = %+v, want %+v without rule", got, want)
			}
			if _, ok := cashflowRuleFor(withRule); ok {
				t.Errorf("cashflowRuleFor took the row")
			}
			if cashflowPreviewMatches(withRule, rule) {
				t.Errorf("preview reaches the row")
			}
			if reason := cashflowRuleBlock(withRule, CashflowRuleDraft{Match: tc.text, Class: classSpending}, nil); reason == "" {
				t.Errorf("form accepts the row")
			}
			if err := checkRuleDecidesRow(withRule, rule, cashflowData{}); err != errRuleNotDecided {
				t.Errorf("save error = %v, want %v", err, errRuleNotDecided)
			}
			rows := []cashflowClassified{{Input: withRule, Result: classifyCashflow(withRule)}}
			d := cashflowData{Rules: []db.ResolvedCashflowRule{rule}}
			if facts, ok := cashflowRuleFactsOf(d, rows, rule.Rule.ID); !ok || facts.Fits != 0 {
				t.Errorf("facts fit %d rows, want 0", facts.Fits)
			}
			if counts := d.cashflowRuleCounts(rows); counts[0].Applied != 0 || counts[0].Skipped != 0 {
				t.Errorf("counts applied %d skipped %d, want 0 and 0", counts[0].Applied, counts[0].Skipped)
			}
		})
	}
}

func TestCashflowRuleStillDecidesStepSix(t *testing.T) {
	cases := []barredCase{
		{name: "step 6 dollar row matching a rule", text: "fake merchant",
			in: provStepDollar("fake merchant", txTypeDebit, -10, -5000)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rule := barredRule(tc.text, accountTypeBank)
			if tc.in.AccountType == accountTypeCredit {
				rule = barredRule(tc.text, accountTypeCredit)
			}
			in := tc.in
			in.Rules = []db.ResolvedCashflowRule{rule}
			if cashflowRuleBarred(in) {
				t.Fatalf("row is barred")
			}
			if res := classifyCashflow(in); res.RuleID != rule.Rule.ID {
				t.Errorf("rule id = %q, want %q", res.RuleID, rule.Rule.ID)
			}
		})
	}
}
