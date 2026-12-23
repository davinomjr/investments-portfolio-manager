package services

import (
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
)

// Property test over every combination of the inputs that decide a row. Fake data only.
// The expected outcome of each row is derived here from the account type, direction, row
// type and the exclusions, not from the classifier.
func TestCashflowRulesProperties(t *testing.T) {
	const today = "2026-05-20"
	accounts := []string{accountTypeBank, accountTypeCredit}
	types := []string{txTypeDebit, txTypeCredit}
	statuses := []string{txStatusPosted, txStatusPending}
	sources := []string{"", sourceSalary, sourceRSU, sourceOtherIncome, sourceProviderOut, sourceOwnConnected, sourceOwnElsewhere}
	seeds := []string{
		"", ruleTestCatSeedSpending, ruleTestCatSeedGeneric, ruleTestCatSeedCash, ruleTestCatSeedCard,
		ruleTestCatSeedSamePers, ruleTestCatSeedSalary, ruleTestCatSeedInvest, ruleTestCatSeedExchange,
		ruleTestCatSeedSweep, ruleTestCatSeedInvIncome, ruleTestCatSeedInvTax,
	}
	type ruleShape struct{ class, category string }
	bankShapes := []ruleShape{
		{classSpending, ""}, {classSpending, "Subscriptions"}, {classSpending, "Groceries"},
		{classIncome, ""}, {classIncome, "Salary"}, {classIncome, "RSU"},
		{classGenericTransfer, ""}, {classCashTransfer, ""}, {classCardPayment, ""},
		{classSamePersonTransfer, ""}, {classInvestmentMove, ""}, {classExchange, ""},
		{classAutomaticSweep, ""}, {classInvestmentIncome, ""}, {classInvestmentTax, ""},
	}
	// Allowed effects on CREDIT rows, per the rule table: a debit (or no direction) takes only
	// spending; a credit takes card_payment, cash_transfer, spending or a spending category.
	cardDebitShapes := []ruleShape{{classSpending, ""}, {classSpending, "Subscriptions"}, {classSpending, "Groceries"}}
	cardCreditShapes := []ruleShape{
		{classCardPayment, ""}, {classCashTransfer, ""}, {classSpending, ""}, {classSpending, "Subscriptions"},
	}
	directions := []config.RuleDirection{"", config.RuleDirectionDebit, config.RuleDirectionCredit}
	overrideCats := []string{"", "Groceries", "Salary", "Subscriptions"}
	overrideKinds := []*string{nil, ptrString(kindMove), ptrString(kindIncome)}

	spending := map[string]bool{"Groceries": true, "Subscriptions": true, "Bank Fees": true}
	income := map[string]bool{"Salary": true, "RSU": true, "Other income": true}

	for _, acct := range accounts {
		for _, dir := range directions {
			shapes := bankShapes
			if acct == accountTypeCredit {
				shapes = cardDebitShapes
				if dir == config.RuleDirectionCredit {
					shapes = cardCreditShapes
				}
			}
			for _, typ := range types {
				for _, status := range statuses {
					for _, source := range sources {
						for _, seed := range seeds {
							for _, shape := range shapes {
								for _, ownTransfer := range []bool{false, true} {
									for _, ovCat := range overrideCats {
										for _, ovKind := range overrideKinds {
											row := ruleTestRow("merchant m charge", typ, source, seed)
											row.Status = status
											row.OwnTransfer = ownTransfer
											if status == txStatusPending {
												row.Date = "2026-06-01"
											}
											rule := ruleTestRule("r_prop", "merchant m", config.RuleAccountType(acct), dir, shape.class, shape.category)
											in := ruleTestInput(acct, row, rule)
											in.SpendingCategories, in.IncomeCategories = spending, income
											if ovCat != "" || ovKind != nil {
												in.Override = &cashflowOverride{Category: ovCat, Kind: ovKind}
											}
											checkRuleProperties(t, in, spending, income, today)
										}
									}
								}
							}
						}
					}
				}
			}
		}
	}
}

func ptrString(s string) *string { return &s }

func checkRuleProperties(t *testing.T, in cashflowInput, spending, income map[string]bool, today string) {
	t.Helper()
	base := classifyCashflowNoRule(in)
	got := classifyCashflow(in)
	rule := in.Rules[0]
	label := in.AccountType + "/" + in.Row.Type + "/" + in.Row.Status + "/src=" + in.Row.SourceClass +
		"/own=" + map[bool]string{true: "1", false: "0"}[in.Row.OwnTransfer] +
		"/seed=" + in.Row.PluggyCategoryID + "/rule=" + rule.Rule.Class + "+" + rule.Rule.Category + "/dir=" + string(rule.Rule.Direction)
	if in.Override != nil {
		label += "/ov=" + in.Override.Category
		if in.Override.Kind != nil {
			label += "/kind=" + *in.Override.Kind
		}
	}

	// Rules never change the amount, the effective month or the day.
	if got.Cents != base.Cents || got.EffectiveMonth != base.EffectiveMonth || got.EffectiveDate != base.EffectiveDate {
		t.Fatalf("%s: cents/month changed: got %d %s, base %d %s", label, got.Cents, got.EffectiveMonth, base.Cents, base.EffectiveMonth)
	}

	// A card debit is spending whatever the rule says, unless the owner set a kind.
	kindSet := in.Override != nil && in.Override.Kind != nil
	committed := in.Row.Status == txStatusPending && in.Row.Date > today
	if in.AccountType == accountTypeCredit && in.Row.Type == txTypeDebit && !kindSet && !committed && got.Bucket != bucketSpending {
		t.Fatalf("%s: card debit bucket = %q", label, got.Bucket)
	}

	// The rule decides exactly the rows it may: its account type and direction match, and no
	// exclusion applies. Every other row is unchanged, with no rule id.
	matches := string(rule.Rule.AccountType) == in.AccountType &&
		(rule.Rule.Direction == "" || (rule.Rule.Direction == config.RuleDirectionDebit) == (in.Row.Type == txTypeDebit))
	// An override category that exists is a manual edit, so no rule decides the row.
	manualCategory := in.Override != nil && (spending[in.Override.Category] || income[in.Override.Category])
	excluded := committed || kindSet || manualCategory || identityRow(in)
	if !matches || excluded {
		if got.RuleID != "" || got != base {
			t.Fatalf("%s: row must be unchanged: got %+v, base %+v", label, got, base)
		}
		return
	}
	if got.RuleID != rule.Rule.ID {
		t.Fatalf("%s: rule %q should decide, got rule id %q (%+v)", label, rule.Rule.ID, got.RuleID, got)
	}

	// The category fits the bucket, or is Uncategorized (or empty for buckets without one).
	switch got.Bucket {
	case bucketSpending:
		if got.Category != categoryUncategorized && !spending[got.Category] {
			t.Fatalf("%s: spending category %q", label, got.Category)
		}
	case bucketIncome:
		if !income[got.Category] {
			t.Fatalf("%s: income category %q", label, got.Category)
		}
	default:
		if got.Category != "" && got.Category != categoryUncategorized {
			t.Fatalf("%s: %q bucket has category %q", label, got.Bucket, got.Category)
		}
	}

	// An override category that fits the resulting bucket is honoured.
	if in.Override != nil && in.Override.Category != "" {
		fits := (got.Bucket == bucketSpending && spending[in.Override.Category]) || (got.Bucket == bucketIncome && income[in.Override.Category])
		if fits && got.Category != in.Override.Category {
			t.Fatalf("%s: existing override %q not honoured: got %q", label, in.Override.Category, got.Category)
		}
	}
}

// identityRow mirrors the rows no rule may decide: bank income sources, provider-W debits and
// every own-account row, whether or not a class step would decide it.
func identityRow(in cashflowInput) bool {
	if in.AccountType != accountTypeBank {
		return false
	}
	switch in.Row.SourceClass {
	case sourceSalary, sourceRSU, sourceOtherIncome:
		return in.Row.Type == txTypeCredit
	case sourceProviderOut:
		return in.Row.Type == txTypeDebit
	case sourceOwnConnected, sourceOwnElsewhere:
		return true
	case "":
		entry, mapped := in.Classes[in.Row.PluggyCategoryID]
		return in.Row.OwnTransfer || (mapped && entry.Class == classSamePersonTransfer)
	}
	return false
}

// A row whose override category exists takes no rule, whatever the rule's class and the kind the
// rule would give the row; the classifier's result is the one without rules.
func TestCashflowExistingCategoryTakesNoRule(t *testing.T) {
	tests := []struct {
		name       string
		acct, typ  string
		catID      string
		rule       db.ResolvedCashflowRule
		override   string
		wantBucket cashflowBucket
		wantSub    string
		wantCat    string
		wantReason string
	}{
		{
			name: "generic transfer rule takes no row with an existing category", acct: accountTypeBank, typ: txTypeDebit, catID: ruleTestCatSeedGeneric,
			rule:       ruleTestRule("r_gen", "merchant m", accountTypeBank, "", classGenericTransfer, ""),
			override:   "Groceries",
			wantBucket: bucketSpending, wantCat: "Groceries", wantReason: reasonBankTransfers,
		},
		{
			name: "cash transfer rule takes no row with an existing category", acct: accountTypeBank, typ: txTypeCredit, catID: ruleTestCatSeedCash,
			rule:       ruleTestRule("r_cash", "merchant m", accountTypeBank, "", classCashTransfer, ""),
			override:   "Groceries",
			wantBucket: bucketSpending, wantCat: "Groceries", wantReason: reasonBankTransfers,
		},
		{
			name: "income class on a debit takes no row with an existing category", acct: accountTypeBank, typ: txTypeDebit, catID: ruleTestCatSeedGeneric,
			rule:       ruleTestRule("r_inc", "merchant m", accountTypeBank, "", classIncome, ""),
			override:   "Groceries",
			wantBucket: bucketSpending, wantCat: "Groceries", wantReason: reasonBankTransfers,
		},
		{
			name: "income class on a credit without a category takes no row with an income category", acct: accountTypeBank, typ: txTypeCredit, catID: "",
			rule:       ruleTestRule("r_inc", "merchant m", accountTypeBank, "", classIncome, ""),
			override:   "Salary",
			wantBucket: bucketSpending, wantCat: categoryUncategorized, wantReason: reasonUncategorized,
		},
		{
			name: "income class on a credit without a category takes no row with a spending category", acct: accountTypeBank, typ: txTypeCredit, catID: "",
			rule:       ruleTestRule("r_inc", "merchant m", accountTypeBank, "", classIncome, ""),
			override:   "Groceries",
			wantBucket: bucketSpending, wantCat: "Groceries", wantReason: reasonUncategorized,
		},
		{
			name: "same-person rule takes no row with an existing category", acct: accountTypeBank, typ: txTypeDebit, catID: ruleTestCatSeedGeneric,
			rule:       ruleTestRule("r_same", "merchant m", accountTypeBank, "", classSamePersonTransfer, ""),
			override:   "Groceries",
			wantBucket: bucketSpending, wantCat: "Groceries", wantReason: reasonBankTransfers,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := ruleTestInput(tt.acct, ruleTestRow("merchant m charge", tt.typ, "", tt.catID), tt.rule)
			in.Override = &cashflowOverride{Category: tt.override}
			got := classifyCashflow(in)
			if got.Bucket != tt.wantBucket || got.Sub != tt.wantSub || got.Category != tt.wantCat || got.ReviewReason != tt.wantReason {
				t.Errorf("got bucket=%q sub=%q cat=%q reason=%q, want bucket=%q sub=%q cat=%q reason=%q",
					got.Bucket, got.Sub, got.Category, got.ReviewReason, tt.wantBucket, tt.wantSub, tt.wantCat, tt.wantReason)
			}
			// The override category exists, so no rule decides the row.
			if got.RuleID != "" {
				t.Errorf("rule id = %q, want none", got.RuleID)
			}
		})
	}
}

// Hand-written outcome of a BANK debit with no seed category, for each rule class and no override.
func TestCashflowRuleClassOutcome(t *testing.T) {
	tests := []struct {
		class, category string
		wantBucket      cashflowBucket
		wantSub         string
		wantCat         string
		wantReason      string
	}{
		{class: classSpending, wantBucket: bucketSpending, wantCat: categoryUncategorized, wantReason: reasonUncategorized},
		{class: classIncome, wantBucket: bucketSpending, wantCat: categoryUncategorized, wantReason: reasonUncategorized},
		{class: classGenericTransfer, wantBucket: bucketSpending, wantCat: categoryUncategorized, wantReason: reasonBankTransfers},
		{class: classCashTransfer, wantBucket: bucketSpending, wantCat: categoryUncategorized, wantReason: reasonBankTransfers},
		{class: classCardPayment, wantBucket: bucketMove, wantSub: subCardPayment},
		{class: classSamePersonTransfer, wantBucket: bucketMove, wantSub: subOwnTransfer},
		{class: classInvestmentMove, wantBucket: bucketMove, wantSub: subInvestmentOut},
		{class: classExchange, wantBucket: bucketNotCounted, wantCat: categoryUncategorized, wantReason: reasonExchange},
		{class: classAutomaticSweep, wantBucket: bucketMove, wantSub: subAutomaticSweep},
		{class: classInvestmentIncome, wantBucket: bucketInvestmentIncome},
		{class: classInvestmentTax, wantBucket: bucketMove, wantSub: subInvestmentTax},
	}
	for _, tt := range tests {
		t.Run(tt.class, func(t *testing.T) {
			rule := ruleTestRule("r_class", "merchant m", accountTypeBank, "", tt.class, "")
			got := classifyCashflow(ruleTestInput(accountTypeBank, ruleTestRow("merchant m charge", txTypeDebit, "", ""), rule))
			if got.Bucket != tt.wantBucket || got.Sub != tt.wantSub || got.Category != tt.wantCat || got.ReviewReason != tt.wantReason {
				t.Errorf("got bucket=%q sub=%q cat=%q reason=%q, want bucket=%q sub=%q cat=%q reason=%q",
					got.Bucket, got.Sub, got.Category, got.ReviewReason, tt.wantBucket, tt.wantSub, tt.wantCat, tt.wantReason)
			}
			if got.RuleID != "r_class" {
				t.Errorf("rule id = %q, want r_class", got.RuleID)
			}
		})
	}
}
