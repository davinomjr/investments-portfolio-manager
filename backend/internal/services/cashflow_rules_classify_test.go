package services

import (
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/testfixture"
)

const (
	ruleTestCatSeedSpending  = "cat-seed-spending"
	ruleTestCatSeedGeneric   = "cat-seed-generic"
	ruleTestCatSeedSamePers  = "cat-seed-same-person"
	ruleTestCatSeedCard      = "cat-seed-card-payment"
	ruleTestCatSeedSalary    = "cat-seed-salary"
	ruleTestCatSeedCash      = "cat-seed-cash"
	ruleTestCatSeedInvest    = "cat-seed-invest"
	ruleTestCatSeedExchange  = "cat-seed-exchange"
	ruleTestCatSeedSweep     = "cat-seed-sweep"
	ruleTestCatSeedInvIncome = "cat-seed-inv-income"
	ruleTestCatSeedInvTax    = "cat-seed-inv-tax"
)

func ruleTestClasses() map[string]cashflowClassEntry {
	return map[string]cashflowClassEntry{
		ruleTestCatSeedSpending:  {Class: classSpending, Category: "Groceries"},
		ruleTestCatSeedGeneric:   {Class: classGenericTransfer},
		ruleTestCatSeedSamePers:  {Class: classSamePersonTransfer},
		ruleTestCatSeedCard:      {Class: classCardPayment},
		ruleTestCatSeedSalary:    {Class: classIncome, Category: "Salary"},
		ruleTestCatSeedCash:      {Class: classCashTransfer},
		ruleTestCatSeedInvest:    {Class: classInvestmentMove},
		ruleTestCatSeedExchange:  {Class: classExchange},
		ruleTestCatSeedSweep:     {Class: classAutomaticSweep},
		ruleTestCatSeedInvIncome: {Class: classInvestmentIncome},
		ruleTestCatSeedInvTax:    {Class: classInvestmentTax},
	}
}

func ruleTestRule(id, match string, acct config.RuleAccountType, dir config.RuleDirection, class, category string) db.ResolvedCashflowRule {
	return db.ResolvedCashflowRule{
		Rule:     config.CashflowRule{ID: id, Match: match, AccountType: acct, Direction: dir, Class: class, Category: category},
		Class:    class,
		Category: category,
	}
}

func ruleTestRow(desc, typ, source, catID string) cashflowRow {
	return cashflowRow{
		ID:               "cf-rule-row",
		AccountID:        "cf-rule-account",
		Date:             "2026-05-15",
		Description:      testfixture.Description(desc),
		Type:             typ,
		Status:           txStatusPosted,
		PluggyCategoryID: catID,
		SourceClass:      source,
		Amount:           50,
	}
}

func ruleTestInput(acct string, row cashflowRow, rules ...db.ResolvedCashflowRule) cashflowInput {
	return cashflowInput{
		Row:                row,
		AccountType:        acct,
		Classes:            ruleTestClasses(),
		Today:              "2026-05-20",
		Rules:              rules,
		SpendingCategories: map[string]bool{"Groceries": true, "Subscriptions": true, "Bank Fees": true},
		IncomeCategories:   map[string]bool{"Salary": true, "RSU": true, "Other income": true},
	}
}

func TestCashflowRulePrecedence(t *testing.T) {
	spendingRule := ruleTestRule("r_subs", "merchant m", accountTypeBank, "", classSpending, "Subscriptions")
	tests := []struct {
		name       string
		in         cashflowInput
		wantBucket cashflowBucket
		wantSub    string
		wantCat    string
		wantReason string
		wantRule   string
	}{
		{
			name:       "rule beats seed class",
			in:         ruleTestInput(accountTypeBank, ruleTestRow("merchant m charge", txTypeDebit, "", ruleTestCatSeedGeneric), spendingRule),
			wantBucket: bucketSpending, wantCat: "Subscriptions", wantRule: "r_subs",
		},
		{
			name: "existing override beats rule",
			in: func() cashflowInput {
				in := ruleTestInput(accountTypeBank, ruleTestRow("merchant m charge", txTypeDebit, "", ruleTestCatSeedGeneric), spendingRule)
				in.Override = &cashflowOverride{Category: "Groceries"}
				return in
			}(),
			wantBucket: bucketSpending, wantCat: "Groceries", wantReason: reasonBankTransfers,
		},
		{
			name: "existing non-fitting override takes no rule",
			in: func() cashflowInput {
				in := ruleTestInput(accountTypeBank, ruleTestRow("merchant m charge", txTypeDebit, "", ruleTestCatSeedGeneric), spendingRule)
				in.Override = &cashflowOverride{Category: "Salary"}
				return in
			}(),
			wantBucket: bucketSpending, wantCat: categoryUncategorized, wantReason: reasonBankTransfers,
		},
		{
			name: "kind override beats rule",
			in: func() cashflowInput {
				in := ruleTestInput(accountTypeBank, ruleTestRow("merchant m charge", txTypeDebit, "", ruleTestCatSeedGeneric), spendingRule)
				kind := kindMove
				in.Override = &cashflowOverride{Kind: &kind}
				return in
			}(),
			wantBucket: bucketMove, wantSub: subOtherManual,
		},
		{
			name: "committed beats rule",
			in: func() cashflowInput {
				row := ruleTestRow("merchant m charge", txTypeDebit, "", ruleTestCatSeedGeneric)
				row.Status, row.Date = txStatusPending, "2026-06-01"
				return ruleTestInput(accountTypeBank, row, spendingRule)
			}(),
			wantBucket: bucketCommitted, wantCat: "Uncategorized",
		},
		{
			name:       "salary is unaffected",
			in:         ruleTestInput(accountTypeBank, ruleTestRow("merchant m salary", txTypeCredit, sourceSalary, ""), spendingRule),
			wantBucket: bucketIncome, wantCat: "Salary",
		},
		{
			name:       "rsu is unaffected",
			in:         ruleTestInput(accountTypeBank, ruleTestRow("merchant m rsu", txTypeCredit, sourceRSU, ""), spendingRule),
			wantBucket: bucketIncome, wantCat: "RSU",
		},
		{
			name:       "other income is unaffected",
			in:         ruleTestInput(accountTypeBank, ruleTestRow("merchant m other", txTypeCredit, sourceOtherIncome, ""), spendingRule),
			wantBucket: bucketIncome, wantCat: "Other income",
		},
		{
			name:       "provider-W debit is unaffected",
			in:         ruleTestInput(accountTypeBank, ruleTestRow("merchant m provider", txTypeDebit, sourceProviderOut, ruleTestCatSeedGeneric), spendingRule),
			wantBucket: bucketMove, wantSub: subInvestmentOut,
		},
		{
			name:       "own connected is unaffected",
			in:         ruleTestInput(accountTypeBank, ruleTestRow("merchant m own", txTypeDebit, sourceOwnConnected, ruleTestCatSeedGeneric), spendingRule),
			wantBucket: bucketMove, wantSub: subOwnTransfer,
		},
		{
			name:       "own elsewhere is unaffected",
			in:         ruleTestInput(accountTypeBank, ruleTestRow("merchant m elsewhere", txTypeDebit, sourceOwnElsewhere, ruleTestCatSeedGeneric), spendingRule),
			wantBucket: bucketNotCounted, wantCat: categoryUncategorized, wantReason: reasonOwnAccountElsewhere,
		},
		{
			name:       "same-person fallback is unaffected",
			in:         ruleTestInput(accountTypeBank, ruleTestRow("merchant m same", txTypeDebit, "", ruleTestCatSeedSamePers), spendingRule),
			wantBucket: bucketMove, wantSub: subOwnTransfer,
		},
		{
			name: "own transfer flag is unaffected",
			in: ruleTestInput(accountTypeBank, func() cashflowRow {
				r := ruleTestRow("merchant m flag", txTypeDebit, "", ruleTestCatSeedGeneric)
				r.OwnTransfer = true
				return r
			}(), spendingRule),
			wantBucket: bucketMove, wantSub: subOwnTransfer,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := classifyCashflow(tt.in)
			if got.Bucket != tt.wantBucket || got.Sub != tt.wantSub || got.Category != tt.wantCat || got.ReviewReason != tt.wantReason {
				t.Errorf("got bucket=%q sub=%q cat=%q reason=%q, want bucket=%q sub=%q cat=%q reason=%q",
					got.Bucket, got.Sub, got.Category, got.ReviewReason, tt.wantBucket, tt.wantSub, tt.wantCat, tt.wantReason)
			}
			if got.RuleID != tt.wantRule {
				t.Errorf("rule id = %q, want %q", got.RuleID, tt.wantRule)
			}
		})
	}
}

func TestCashflowRuleOrder(t *testing.T) {
	first := ruleTestRule("r_first", "merchant m", accountTypeBank, "", classSpending, "Subscriptions")
	second := ruleTestRule("r_second", "merchant", accountTypeBank, "", classSpending, "Groceries")
	row := ruleTestRow("merchant m charge", txTypeDebit, "", ruleTestCatSeedGeneric)

	tests := []struct {
		name     string
		rules    []db.ResolvedCashflowRule
		wantRule string
		wantCat  string
	}{
		{name: "first listed wins", rules: []db.ResolvedCashflowRule{first, second}, wantRule: "r_first", wantCat: "Subscriptions"},
		{name: "swapped order swaps the winner", rules: []db.ResolvedCashflowRule{second, first}, wantRule: "r_second", wantCat: "Groceries"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := classifyCashflow(ruleTestInput(accountTypeBank, row, tt.rules...))
			if got.RuleID != tt.wantRule || got.Category != tt.wantCat {
				t.Errorf("rule = %q cat = %q, want %q %q", got.RuleID, got.Category, tt.wantRule, tt.wantCat)
			}
		})
	}
}

func TestCashflowRuleScope(t *testing.T) {
	bankDebit := ruleTestRule("r_bank_debit", "onibus", accountTypeBank, config.RuleDirectionDebit, classSpending, "Subscriptions")
	bankAny := ruleTestRule("r_bank_any", "onibus", accountTypeBank, "", classSpending, "Subscriptions")
	cardDebit := ruleTestRule("r_card_debit", "onibus", accountTypeCredit, config.RuleDirectionDebit, "", "Subscriptions")
	cardCredit := ruleTestRule("r_card_credit", "onibus", accountTypeCredit, config.RuleDirectionCredit, classCardPayment, "")

	tests := []struct {
		name     string
		acct     string
		typ      string
		rules    []db.ResolvedCashflowRule
		wantRule string
	}{
		{name: "bank rule ignores credit row", acct: accountTypeCredit, typ: txTypeDebit, rules: []db.ResolvedCashflowRule{bankAny}},
		{name: "card rule ignores bank row", acct: accountTypeBank, typ: txTypeDebit, rules: []db.ResolvedCashflowRule{cardDebit}},
		{name: "debit direction ignores credit row", acct: accountTypeBank, typ: txTypeCredit, rules: []db.ResolvedCashflowRule{bankDebit}},
		{name: "credit direction ignores debit row", acct: accountTypeCredit, typ: txTypeDebit, rules: []db.ResolvedCashflowRule{cardCredit}},
		{name: "debit direction matches debit row", acct: accountTypeBank, typ: txTypeDebit, rules: []db.ResolvedCashflowRule{bankDebit}, wantRule: "r_bank_debit"},
		{name: "credit direction matches credit card row", acct: accountTypeCredit, typ: txTypeCredit, rules: []db.ResolvedCashflowRule{cardCredit}, wantRule: "r_card_credit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Folded match: accented, mixed-case description still contains "onibus".
			row := ruleTestRow("Pagamento ÔNIBUS", tt.typ, "", ruleTestCatSeedGeneric)
			got := classifyCashflow(ruleTestInput(tt.acct, row, tt.rules...))
			if got.RuleID != tt.wantRule {
				t.Errorf("rule = %q, want %q", got.RuleID, tt.wantRule)
			}
		})
	}
}

// Rules are read at classify time, so a rule added later changes past rows with no sync.
func TestCashflowRuleRetroactive(t *testing.T) {
	row := ruleTestRow("merchant m charge", txTypeDebit, "", ruleTestCatSeedGeneric)
	rule := ruleTestRule("r_subs", "merchant m", accountTypeBank, "", classSpending, "Subscriptions")

	before := classifyCashflowNoRule(ruleTestInput(accountTypeBank, row))
	after := classifyCashflow(ruleTestInput(accountTypeBank, row, rule))
	if before.Category != categoryUncategorized || before.RuleID != "" {
		t.Fatalf("without rule: cat = %q rule = %q", before.Category, before.RuleID)
	}
	if after.Category != "Subscriptions" || after.RuleID != "r_subs" {
		t.Fatalf("with rule: cat = %q rule = %q", after.Category, after.RuleID)
	}
	if before.EffectiveMonth != after.EffectiveMonth || before.Cents != after.Cents {
		t.Errorf("rule changed month or amount: %q/%d vs %q/%d", before.EffectiveMonth, before.Cents, after.EffectiveMonth, after.Cents)
	}
}

func TestCashflowRuleCardRows(t *testing.T) {
	subs := ruleTestRule("r_card_subs", "merchant m", accountTypeCredit, config.RuleDirectionDebit, classSpending, "Subscriptions")
	tests := []struct {
		name       string
		typ        string
		catID      string
		wantBucket cashflowBucket
		wantSub    string
		wantCat    string
		wantReason string
		wantRule   string
	}{
		{name: "card debit takes rule category", typ: txTypeDebit, catID: ruleTestCatSeedGeneric, wantBucket: bucketSpending, wantCat: "Subscriptions", wantRule: "r_card_subs"},
		{name: "generic transfer card debit is spending in the rule category, not flagged", typ: txTypeDebit, catID: ruleTestCatSeedGeneric, wantBucket: bucketSpending, wantCat: "Subscriptions", wantRule: "r_card_subs"},
		{name: "card debit with seed card payment class stays spending", typ: txTypeDebit, catID: ruleTestCatSeedCard, wantBucket: bucketSpending, wantCat: "Subscriptions", wantRule: "r_card_subs"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			row := ruleTestRow("merchant m charge", tt.typ, "", tt.catID)
			got := classifyCashflow(ruleTestInput(accountTypeCredit, row, subs))
			if got.Bucket != tt.wantBucket || got.Sub != tt.wantSub || got.Category != tt.wantCat || got.ReviewReason != tt.wantReason || got.RuleID != tt.wantRule {
				t.Errorf("got bucket=%q sub=%q cat=%q reason=%q rule=%q", got.Bucket, got.Sub, got.Category, got.ReviewReason, got.RuleID)
			}
		})
	}
}

// A class-only rule keeps the mapped category only when it fits the rule's class kind.
func TestCashflowRuleClassOnlyCategory(t *testing.T) {
	tests := []struct {
		name       string
		acct, typ  string
		catID      string
		rule       db.ResolvedCashflowRule
		wantBucket cashflowBucket
		wantCat    string
		wantReason string
	}{
		{
			name: "income class on a debit row mapped to spending falls to Uncategorized",
			acct: accountTypeBank, typ: txTypeDebit, catID: ruleTestCatSeedSpending,
			rule:       ruleTestRule("r_inc", "merchant m", accountTypeBank, "", classIncome, ""),
			wantBucket: bucketSpending, wantCat: categoryUncategorized, wantReason: reasonUncategorized,
		},
		{
			name: "income class on a credit row mapped to spending falls to Uncategorized",
			acct: accountTypeBank, typ: txTypeCredit, catID: ruleTestCatSeedSpending,
			rule:       ruleTestRule("r_inc", "merchant m", accountTypeBank, "", classIncome, ""),
			wantBucket: bucketSpending, wantCat: categoryUncategorized, wantReason: reasonUncategorized,
		},
		{
			name: "income class on an unmapped credit row falls to Uncategorized",
			acct: accountTypeBank, typ: txTypeCredit, catID: "",
			rule:       ruleTestRule("r_inc", "merchant m", accountTypeBank, "", classIncome, ""),
			wantBucket: bucketSpending, wantCat: categoryUncategorized, wantReason: reasonUncategorized,
		},
		{
			name: "income class keeps a mapped income category",
			acct: accountTypeBank, typ: txTypeCredit, catID: ruleTestCatSeedSalary,
			rule:       ruleTestRule("r_inc", "merchant m", accountTypeBank, "", classIncome, ""),
			wantBucket: bucketIncome, wantCat: "Salary",
		},
		{
			name: "spending class keeps a mapped spending category",
			acct: accountTypeBank, typ: txTypeDebit, catID: ruleTestCatSeedSpending,
			rule:       ruleTestRule("r_spend", "merchant m", accountTypeBank, "", classSpending, ""),
			wantBucket: bucketSpending, wantCat: "Groceries",
		},
		{
			name: "spending class on a row mapped to income falls to Uncategorized",
			acct: accountTypeBank, typ: txTypeDebit, catID: ruleTestCatSeedSalary,
			rule:       ruleTestRule("r_spend", "merchant m", accountTypeBank, "", classSpending, ""),
			wantBucket: bucketSpending, wantCat: categoryUncategorized, wantReason: reasonUncategorized,
		},
		{
			name: "income category rule on a credit row",
			acct: accountTypeBank, typ: txTypeCredit, catID: "",
			rule:       ruleTestRule("r_inc_cat", "merchant m", accountTypeBank, "", classIncome, "Salary"),
			wantBucket: bucketIncome, wantCat: "Salary",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			row := ruleTestRow("merchant m charge", tt.typ, "", tt.catID)
			got := classifyCashflow(ruleTestInput(tt.acct, row, tt.rule))
			if got.Bucket != tt.wantBucket || got.Category != tt.wantCat || got.ReviewReason != tt.wantReason {
				t.Errorf("got bucket=%q cat=%q reason=%q, want bucket=%q cat=%q reason=%q",
					got.Bucket, got.Category, got.ReviewReason, tt.wantBucket, tt.wantCat, tt.wantReason)
			}
			if got.RuleID != tt.rule.Rule.ID {
				t.Errorf("rule id = %q, want %q", got.RuleID, tt.rule.Rule.ID)
			}
		})
	}
}

// A rule added after rows were loaded changes past months' summary with no sync.
func TestCashflowRulesRetroactiveSummary(t *testing.T) {
	svc := cfSumFixture(t)
	cashflowLoadTx(t, svc, testfixture.Row{
		ID: "fake-bill-09", AccountID: cashflowLoadBankID, Date: "2026-09-15",
		Description: testfixture.Description("bill payment text of issuer c"),
		Amount:      -70, Type: txTypeDebit, Status: txStatusPosted,
	}, "")
	before := cfSumMonth(t, cfSumMust(t, svc), "2026-09")

	rules, err := db.ResolveCashflowRules(svc.DB, []config.CashflowRule{{
		ID: "issuer_c_bill", Match: "bill payment text", AccountType: config.RuleAccountBank,
		Direction: config.RuleDirectionDebit, Class: classCardPayment,
	}})
	if err != nil {
		t.Fatalf("ResolveCashflowRules: %v", err)
	}
	svc.CashflowRules = rules
	after := cfSumMonth(t, cfSumMust(t, svc), "2026-09")

	if got := before.SpendingCents - after.SpendingCents; got != 7000 {
		t.Errorf("spending dropped by %d cents, want 7000", got)
	}
	if got := after.SurplusCents - before.SurplusCents; got != 7000 {
		t.Errorf("surplus rose by %d cents, want 7000", got)
	}
}
