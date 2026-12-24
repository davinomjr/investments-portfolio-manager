package services

import (
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
)

const (
	provStepRSUText    = "fake rsu text"
	provStepBrokerText = "fake broker text"
	provStepRuleText   = "fake merchant"
	provStepDay        = "2026-12-10"
)

// provStepRow is a stored row of the provider account, its amount as the sync stores it.
func provStepRow(desc, typ, currency string, amount float64, conv *cashflowConversion) cashflowRow {
	return cashflowRow{
		ID: "fake-row", AccountID: "fake-acc", Date: provStepDay, Description: desc,
		Type: typ, Status: txStatusPosted, Amount: amount, Currency: currency, Conversion: conv,
	}
}

// provStepInput is a row of the active provider account. accountCurrency and accountType describe that account.
func provStepInput(row cashflowRow, accountType, accountCurrency string) cashflowInput {
	row.ActiveForeign = accountCurrency != defaultCurrency
	return cashflowInput{
		Row:             row,
		AccountType:     accountType,
		AccountCurrency: accountCurrency,
		Today:           noAmountToday,
		ProviderActive:  true,
		Provider:        true,
		ProviderRSU:     []string{provStepRSUText},
		ProviderBroker:  []string{provStepBrokerText},
	}
}

// provStepDollar is a dollar row of a dollar account, converted to the given centavos.
func provStepDollar(desc, typ string, amount float64, cents int64) cashflowInput {
	conv := &cashflowConversion{Cents: cents, HasRate: true}
	return provStepInput(provStepRow(desc, typ, fxDollarCurrency, amount, conv), accountTypeBank, fxDollarCurrency)
}

func TestCashflowProviderStepsTable(t *testing.T) {
	kindSpend := kindSpending
	cases := []struct {
		name     string
		in       cashflowInput
		bucket   cashflowBucket
		sub      string
		category string
		reason   string
		cents    int64
	}{
		{
			name:   "step 1 reais account, any row is own transfer",
			in:     provStepInput(provStepRow("fake transfer", txTypeCredit, "BRL", 100, nil), accountTypeBank, defaultCurrency),
			bucket: bucketMove, sub: subOwnTransfer, cents: 10000,
		},
		{
			name:   "step 2 dollar account, reais row is own transfer",
			in:     provStepInput(provStepRow("fake conversion", txTypeCredit, "BRL", 50, nil), accountTypeBank, fxDollarCurrency),
			bucket: bucketMove, sub: subOwnTransfer, cents: 5000,
		},
		{
			name:   "step 3 dollar credit with a debit sign is not counted",
			in:     provStepDollar("fake rsu text", txTypeCredit, -5, -2500),
			bucket: bucketNotCounted, category: categoryUncategorized, reason: reasonForeignAccount, cents: -2500,
		},
		{
			name:   "step 3 dollar debit with a credit sign is not counted",
			in:     provStepDollar("fake broker text", txTypeDebit, 5, 2500),
			bucket: bucketNotCounted, category: categoryUncategorized, reason: reasonForeignAccount, cents: 2500,
		},
		{
			name:   "step 4 dollar RSU credit is income",
			in:     provStepDollar("fake rsu text", txTypeCredit, 10, 5100),
			bucket: bucketIncome, category: "RSU", cents: 5100,
		},
		{
			name:   "step 4 keeps an income category the owner set",
			in:     withOverride(provStepDollar("fake rsu text", txTypeCredit, 10, 5100), cashflowOverride{Category: "fake income"}, []string{"fake income"}),
			bucket: bucketIncome, category: "fake income", cents: 5100,
		},
		{
			name:   "step 4 RSU text on a debit is not income",
			in:     provStepDollar("fake rsu text", txTypeDebit, -10, -5100),
			bucket: bucketNotCounted, category: categoryUncategorized, reason: reasonForeignAccount, cents: -5100,
		},
		{
			name:   "step 5 broker debit is Put In",
			in:     provStepDollar("fake broker text", txTypeDebit, -20, -10200),
			bucket: bucketMove, sub: subInvestmentIn, cents: -10200,
		},
		{
			name:   "step 5 broker credit is Taken Out",
			in:     provStepDollar("fake broker text", txTypeCredit, 20, 10200),
			bucket: bucketMove, sub: subInvestmentOut, cents: 10200,
		},
		{
			name:   "step 7 dollar credit with no marker is not counted",
			in:     provStepDollar("fake other", txTypeCredit, 7, 3500),
			bucket: bucketNotCounted, category: categoryUncategorized, reason: reasonForeignAccount, cents: 3500,
		},
		{
			name:   "a missing row currency has no reais amount, so no step counts it",
			in:     provStepInput(provStepRow("fake other", txTypeCredit, "", 7, nil), accountTypeBank, fxDollarCurrency),
			bucket: bucketNotCounted, reason: reasonNoReaisAmount,
		},
		{
			name:   "step 7 unknown account currency with a reais row is not own transfer",
			in:     provStepInput(provStepRow("fake transfer", txTypeCredit, "BRL", 100, nil), accountTypeBank, ""),
			bucket: bucketNotCounted, category: categoryUncategorized, reason: reasonForeignAccount, cents: 10000,
		},
		{
			name:   "step 7 non-bank provider account",
			in:     provStepInput(provStepRow("fake card purchase", txTypeDebit, fxDollarCurrency, -3, &cashflowConversion{Cents: -1500, HasRate: true}), accountTypeCredit, fxDollarCurrency),
			bucket: bucketNotCounted, category: categoryUncategorized, reason: reasonForeignAccount, cents: 1500,
		},
		{
			name:   "committed row stays committed",
			in:     withPending(provStepDollar("fake rsu text", txTypeCredit, 10, 5100)),
			bucket: bucketCommitted, cents: 5100,
		},
		{
			name:   "manual spending kind wins over step 4",
			in:     withOverride(provStepDollar("fake rsu text", txTypeCredit, 10, 5100), cashflowOverride{Kind: &kindSpend, Category: "fake spend"}, nil),
			bucket: bucketSpending, category: "fake spend", cents: 5100,
		},
		{
			name:   "manual move kind wins over step 5",
			in:     withOverride(provStepDollar("fake broker text", txTypeDebit, -20, -10200), cashflowOverride{Kind: fakeKind(kindMove), MoveType: string(config.MoveOwnTransfer)}, nil),
			bucket: bucketMove, sub: subOwnTransfer, cents: -10200,
		},
		{
			name:   "manual kind wins over step 7",
			in:     withOverride(provStepDollar("fake other", txTypeCredit, 7, 3500), cashflowOverride{Kind: &kindSpend, Category: "fake spend"}, nil),
			bucket: bucketSpending, category: "fake spend", cents: 3500,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyCashflow(tc.in)
			if got.Bucket != tc.bucket || got.Sub != tc.sub || got.ReviewReason != tc.reason || got.Cents != tc.cents {
				t.Fatalf("got bucket %q sub %q reason %q cents %d, want bucket %q sub %q reason %q cents %d",
					got.Bucket, got.Sub, got.ReviewReason, got.Cents, tc.bucket, tc.sub, tc.reason, tc.cents)
			}
			if tc.category != "" && got.Category != tc.category {
				t.Fatalf("category %q, want %q", got.Category, tc.category)
			}
		})
	}
}

// A description rule may decide only step 6, so a rule matching a row of steps 1 to 5 changes none of them.
func TestCashflowProviderRuleChangesOnlyStepSix(t *testing.T) {
	rule := db.ResolvedCashflowRule{
		Rule:     config.CashflowRule{ID: "fake-rule", Match: provStepRuleText, AccountType: accountTypeBank},
		Class:    classSpending,
		Category: "fake spend",
	}
	rows := []cashflowInput{
		provStepDollar(provStepRuleText+" "+provStepRSUText, txTypeCredit, 10, 5100),
		provStepDollar(provStepRuleText+" "+provStepBrokerText, txTypeDebit, -20, -10200),
		provStepDollar(provStepRuleText+" "+provStepBrokerText, txTypeCredit, 20, 10200),
		provStepInput(provStepRow(provStepRuleText, txTypeCredit, "BRL", 100, nil), accountTypeBank, fxDollarCurrency),
		provStepInput(provStepRow(provStepRuleText, txTypeDebit, fxDollarCurrency, -10, &cashflowConversion{Cents: -5000, HasRate: true}), accountTypeBank, defaultCurrency),
		provStepDollar(provStepRuleText, txTypeCredit, -10, -5000),
	}
	for _, in := range rows {
		without := classifyCashflow(in)
		in.Rules = []db.ResolvedCashflowRule{rule}
		with := classifyCashflow(in)
		if with.Bucket != without.Bucket || with.Sub != without.Sub || with.Category != without.Category || with.RuleID != "" {
			t.Errorf("rule changed a step 1 to 5 row: without %+v, with %+v", without, with)
		}
	}
}

// A description rule decides a step 6 row: a dollar row of a dollar account that no step above counts.
func TestCashflowProviderRuleDecidesStepSix(t *testing.T) {
	in := provStepDollar(provStepRuleText, txTypeDebit, -4, -2000)
	in.Rules = []db.ResolvedCashflowRule{{
		Rule:     config.CashflowRule{ID: "fake-rule", Match: provStepRuleText, AccountType: accountTypeBank},
		Class:    classSpending,
		Category: "fake spend",
	}}
	got := classifyCashflow(in)
	if got.Bucket != bucketSpending || got.Category != "fake spend" || got.RuleID != "fake-rule" {
		t.Fatalf("step 6 rule result = %+v, want spending with the rule's category", got)
	}
}

func TestCashflowProviderInactiveKeepsClassicPath(t *testing.T) {
	in := provStepDollar("fake other", txTypeCredit, 7, 3500)
	in.ProviderActive, in.Provider = false, false
	got := classifyCashflow(in)
	if got.ReviewReason == reasonForeignAccount {
		t.Fatalf("inactive provider row reached the provider steps: %+v", got)
	}
}

func withOverride(in cashflowInput, o cashflowOverride, seedIncome []string) cashflowInput {
	in.Override = &o
	if seedIncome != nil {
		in.IncomeCategories = map[string]bool{}
		for _, c := range seedIncome {
			in.IncomeCategories[c] = true
		}
	}
	return in
}

func withPending(in cashflowInput) cashflowInput {
	in.Row.Status = txStatusPending
	in.Row.Date = "2026-12-31"
	return in
}

func fakeKind(k string) *string { return &k }
