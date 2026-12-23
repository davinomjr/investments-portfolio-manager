package services

import (
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
)

// The override category is judged against the kind of the bucket the rule produces,
// not against the rule's class.
func TestCashflowRuleOverrideFitsResultingKind(t *testing.T) {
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
			name: "generic transfer rule keeps a spending override", acct: accountTypeBank, typ: txTypeDebit, catID: ruleTestCatSeedGeneric,
			rule:       ruleTestRule("r_gen", "merchant m", accountTypeBank, "", classGenericTransfer, ""),
			override:   "Groceries",
			wantBucket: bucketSpending, wantCat: "Groceries", wantReason: reasonBankTransfers,
		},
		{
			name: "cash transfer rule keeps a spending override", acct: accountTypeBank, typ: txTypeCredit, catID: ruleTestCatSeedCash,
			rule:       ruleTestRule("r_cash", "merchant m", accountTypeBank, "", classCashTransfer, ""),
			override:   "Groceries",
			wantBucket: bucketSpending, wantCat: "Groceries", wantReason: reasonBankTransfers,
		},
		{
			name: "income class on a debit lands in spending and keeps a spending override", acct: accountTypeBank, typ: txTypeDebit, catID: ruleTestCatSeedGeneric,
			rule:       ruleTestRule("r_inc", "merchant m", accountTypeBank, "", classIncome, ""),
			override:   "Groceries",
			wantBucket: bucketSpending, wantCat: "Groceries", wantReason: reasonUncategorized,
		},
		{
			name: "income class on a credit without a category drops an income override", acct: accountTypeBank, typ: txTypeCredit, catID: "",
			rule:       ruleTestRule("r_inc", "merchant m", accountTypeBank, "", classIncome, ""),
			override:   "Salary",
			wantBucket: bucketSpending, wantCat: categoryUncategorized, wantReason: reasonUncategorized,
		},
		{
			name: "income class on a credit without a category keeps a spending override", acct: accountTypeBank, typ: txTypeCredit, catID: "",
			rule:       ruleTestRule("r_inc", "merchant m", accountTypeBank, "", classIncome, ""),
			override:   "Groceries",
			wantBucket: bucketSpending, wantCat: "Groceries", wantReason: reasonUncategorized,
		},
		{
			name: "same-person rule moves the row and drops the spending override", acct: accountTypeBank, typ: txTypeDebit, catID: ruleTestCatSeedGeneric,
			rule:       ruleTestRule("r_same", "merchant m", accountTypeBank, "", classSamePersonTransfer, ""),
			override:   "Groceries",
			wantBucket: bucketMove, wantSub: subOwnTransfer, wantCat: "",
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
			if got.RuleID != tt.rule.Rule.ID {
				t.Errorf("rule id = %q, want %q", got.RuleID, tt.rule.Rule.ID)
			}
		})
	}
}

// Property test over every combination of the inputs that decide a row. Fake data only.
func TestCashflowRulesProperties(t *testing.T) {
	const today = "2026-05-20"
	accounts := []string{accountTypeBank, accountTypeCredit}
	types := []string{txTypeDebit, txTypeCredit}
	statuses := []string{txStatusPosted, txStatusPending}
	sources := []string{"", sourceSalary, sourceRSU, sourceOtherIncome, sourceProviderOut, sourceOwnConnected, sourceOwnElsewhere}
	seeds := []string{"", ruleTestCatSeedSpending, ruleTestCatSeedGeneric, ruleTestCatSeedCash, ruleTestCatSeedCard, ruleTestCatSeedSamePers, ruleTestCatSeedSalary, ruleTestCatSeedInvest}
	type ruleShape struct{ class, category string }
	shapes := []ruleShape{
		{classSpending, ""}, {classSpending, "Subscriptions"}, {classIncome, ""}, {classIncome, "Salary"},
		{classGenericTransfer, ""}, {classCashTransfer, ""}, {classCardPayment, ""}, {classSamePersonTransfer, ""},
		{classInvestmentMove, ""}, {classSpending, "Groceries"}, {classIncome, "RSU"},
	}
	directions := []config.RuleDirection{"", config.RuleDirectionDebit, config.RuleDirectionCredit}
	overrideCats := []string{"", "Groceries", "Salary", "Subscriptions"}
	overrideKinds := []*string{nil, ptrString(kindMove), ptrString(kindIncome)}

	spending := map[string]bool{"Groceries": true, "Subscriptions": true, "Bank Fees": true}
	income := map[string]bool{"Salary": true, "RSU": true, "Other income": true}

	for _, acct := range accounts {
		for _, typ := range types {
			for _, status := range statuses {
				for _, source := range sources {
					for _, seed := range seeds {
						for _, shape := range shapes {
							for _, dir := range directions {
								for _, ovCat := range overrideCats {
									for _, ovKind := range overrideKinds {
										row := ruleTestRow("merchant m charge", typ, source, seed)
										row.Status = status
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

func ptrString(s string) *string { return &s }

func checkRuleProperties(t *testing.T, in cashflowInput, spending, income map[string]bool, today string) {
	t.Helper()
	base := classifyCashflowWithoutRules(in)
	got := classifyCashflow(in)
	label := in.AccountType + "/" + in.Row.Type + "/" + in.Row.Status + "/src=" + in.Row.SourceClass + "/seed=" + in.Row.PluggyCategoryID + "/rule=" + in.Rules[0].Rule.Class + "+" + in.Rules[0].Category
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

	kindSet := in.Override != nil && in.Override.Kind != nil
	committed := in.Row.Status == txStatusPending && in.Row.Date > today
	identity := committed || kindSet || identityBankRow(in)
	if identity {
		if got.RuleID != "" || got != base {
			t.Fatalf("%s: identity row changed: got %+v (rule %q), base %+v", label, got, got.RuleID, base)
		}
		return
	}

	// A card debit is spending whatever the rule says.
	if in.AccountType == accountTypeCredit && in.Row.Type == txTypeDebit && got.Bucket != bucketSpending {
		t.Fatalf("%s: card debit bucket = %q", label, got.Bucket)
	}

	// A rule-decided row's category fits the bucket, or is Uncategorized (or empty for buckets
	// without one). Rows no rule touches keep the existing override behaviour, so they are not checked here.
	if got.RuleID == "" {
		return
	}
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
	if got.RuleID != "" && in.Override != nil && in.Override.Category != "" {
		fits := (got.Bucket == bucketSpending && spending[in.Override.Category]) || (got.Bucket == bucketIncome && income[in.Override.Category])
		if fits && got.Category != in.Override.Category {
			t.Fatalf("%s: fitting override %q not honoured: got %q", label, in.Override.Category, got.Category)
		}
	}
}

// identityBankRow mirrors the bank rows that no rule may decide: income sources, provider-W
// debits and every own-account row.
func identityBankRow(in cashflowInput) bool {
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
