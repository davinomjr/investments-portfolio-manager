package services

import (
	"context"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
)

// Fake data only. Match texts are fake needles; every expected value is written by hand, in centavos.

const (
	casesMonthNov       = "2026-11"
	casesCatSubs        = "Subscriptions"
	casesCatGroc        = "Groceries"
	casesCatSalary      = "Salary"
	casesRuleBill       = "issuer c bill"
	casesRuleMerchant   = "merchant m"
	casesRuleGrocer     = "grocer shop"
	casesRuleBillID     = "issuer_c_bill"
	casesRuleMerchantID = "merchant_m"
	casesRuleGrocerID   = "grocer_shop"
)

// casesRules: a class rule on a bank debit, a category rule on a card debit, and a class rule
// on a bank debit whose row carries a non-fitting override (Salary, an income category).
func casesRules() []config.CashflowRule {
	return []config.CashflowRule{
		{ID: casesRuleBillID, Match: casesRuleBill, AccountType: config.RuleAccountBank,
			Direction: config.RuleDirectionDebit, Class: classCardPayment},
		{ID: casesRuleMerchantID, Match: casesRuleMerchant, AccountType: config.RuleAccountCredit,
			Direction: config.RuleDirectionDebit, Category: casesCatSubs},
		{ID: casesRuleGrocerID, Match: casesRuleGrocer, AccountType: config.RuleAccountBank,
			Direction: config.RuleDirectionDebit, Class: classSpending},
	}
}

// casesRows are November rows: bank a, card c. Cents are as stored; a card purchase is positive.
// K01 salary 10000; K02 bank debit of a card bill; K03 grocery debit with a Salary override;
// K06 card debit with a Groceries override (a fitting override beats the rule category);
// K04 card purchase tagged Bank Fees; K05 card payment of the same bill.
var casesRows = []cashflowOracleRow{
	// K00 and K00c open both accounts' history in October: a month is full only when every account started by its first day.
	{ID: "K00", Account: "a", Date: "2026-10-01", Type: txTypeDebit, Cents: -100, CategoryID: "10000000", Desc: "opening text"},
	{ID: "K00c", Account: "c", Date: "2026-10-01", Type: txTypeDebit, Cents: 100, CategoryID: "10000000", Desc: "opening card text"},
	{ID: "K01", Account: "a", Date: "2026-11-10", Type: txTypeCredit, Cents: 10000, CategoryID: "01000000", Source: sourceSalary, Desc: "salary text"},
	{ID: "K02", Account: "a", Date: "2026-11-11", Type: txTypeDebit, Cents: -20000, CategoryID: "05000000", Desc: casesRuleBill},
	{ID: "K03", Account: "a", Date: "2026-11-12", Type: txTypeDebit, Cents: -3000, CategoryID: "10000000", Desc: casesRuleGrocer,
		Override: &cashflowOracleOverride{Category: casesCatSalary}},
	{ID: "K04", Account: "c", Date: "2026-11-14", Type: txTypeDebit, Cents: 5000, CategoryID: "16000000", Desc: casesRuleMerchant},
	{ID: "K05", Account: "c", Date: "2026-11-20", Type: txTypeCredit, Cents: -20000, CategoryID: "05100000", Desc: "card bill payment text"},
	{ID: "K06", Account: "c", Date: "2026-11-22", Type: txTypeDebit, Cents: 2000, CategoryID: "16000000", Desc: casesRuleMerchant,
		Override: &cashflowOracleOverride{Category: casesCatGroc}},
}

func casesSeed(t *testing.T, rows []cashflowOracleRow, rules []config.CashflowRule) *Service {
	t.Helper()
	svc := cashflowOracleSeed(t, rows)
	if rules != nil {
		resolved, err := db.ResolveCashflowRules(svc.DB, rules)
		if err != nil {
			t.Fatalf("ResolveCashflowRules: %v", err)
		}
		svc.CashflowRules = resolved
	}
	return svc
}

// Hand-computed with rules: income 10000 (K01); spending 8000 = K04 5000 in Subscriptions
// plus K03 3000 and K06 2000 in Groceries (K03's Salary override is dropped; K06's Groceries override wins). K02 and K05 are moves.
// Surplus 2000 (income less spending), all of it left in the accounts.
func TestCashflowRulesCasesOracleSummary(t *testing.T) {
	svc := casesSeed(t, casesRows, casesRules())
	s, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	found := false
	for _, m := range s.Months {
		if m.Month != casesMonthNov {
			continue
		}
		found = true
		cashflowOracleEq(t, "nov.income_cents", m.IncomeCents, 10000)
		cashflowOracleEq(t, "nov.spending_cents", m.SpendingCents, 10000)
		cashflowOracleEq(t, "nov.surplus_cents", m.SurplusCents, 0)
		cashflowOracleEq(t, "nov.invested_net_cents", m.InvestedNetCents, 0)
		cashflowOracleEq(t, "nov.into_liquidity_net_cents", m.IntoLiquidityNetCents, 0)
		cashflowOracleEq(t, "nov.left_in_accounts_cents", m.LeftInAccountsCents, 0)
		cashflowOracleEq(t, "nov.split_identity_holds", m.SurplusCents,
			m.InvestedNetCents+m.IntoLiquidityNetCents+m.LeftInAccountsCents)
		cashflowOracleEqFloat(t, "nov.savings_rate", m.SavingsRate, 0)
	}
	if !found {
		t.Fatalf("no %s month", casesMonthNov)
	}

	// The bank debit K02 is a card-payment move, counted on the bank side only (-cents); card K05 adds nothing.
	wantCardPayments := map[string]int64{"2026-10": 0, casesMonthNov: 20000}
	cardPaymentsFound := false
	for _, l := range s.Moves.Lines {
		if l.Line != models.CashflowMoveCardPayments {
			continue
		}
		cardPaymentsFound = true
		for i, m := range s.Moves.Months {
			cashflowOracleEq(t, "moves.card_payments["+m+"]", l.Cents[i], wantCardPayments[m])
		}
	}
	if !cardPaymentsFound {
		t.Fatalf("moves has no %s line", models.CashflowMoveCardPayments)
	}
	cashflowOracleEq(t, "moves.lines", len(s.Moves.Lines), len(cashflowMoveLineOrder))

	// Categories over Oct and Nov: Groceries 200 + 5000, Subscriptions 0 + 5000; averages over two months.
	cashflowOracleEq(t, "categories.months_used", s.Categories.MonthsUsed, 2)
	wantAvg := map[string]int64{casesCatGroc: 2600, casesCatSubs: 2500}
	wantNov := map[string]int64{casesCatGroc: 5000, casesCatSubs: 5000}
	if len(s.Categories.Categories) != len(wantAvg) {
		t.Errorf("categories has %d rows, want %d", len(s.Categories.Categories), len(wantAvg))
	}
	for _, c := range s.Categories.Categories {
		w, ok := wantAvg[c.Category]
		if !ok {
			t.Errorf("unexpected category %q", c.Category)
			continue
		}
		cashflowOracleEq(t, "categories["+c.Category+"].average_cents", c.AverageCents, w)
		for _, cm := range c.Months {
			if cm.Month == casesMonthNov {
				cashflowOracleEq(t, "categories["+c.Category+"].nov_cents", cm.Cents, wantNov[c.Category])
			}
		}
	}

	ctx := context.Background()
	d, err := svc.loadCashflow(ctx)
	if err != nil {
		t.Fatalf("loadCashflow: %v", err)
	}
	raw, err := svc.cashflowRawSums(ctx)
	if err != nil {
		t.Fatalf("cashflowRawSums: %v", err)
	}
	if err := cashflowConservation(d.classifyAll(), raw); err != nil {
		t.Errorf("conservation failed: %v", err)
	}
}

// Each rule changes the class or category of one row; the classifier is checked per row, with and without the rule.
func TestCashflowRulesCasesClassify(t *testing.T) {
	billRule := ruleTestRule(casesRuleBillID, casesRuleBill, accountTypeBank, "", classCardPayment, "")
	subsRule := ruleTestRule(casesRuleMerchantID, casesRuleMerchant, accountTypeCredit, "", classSpending, casesCatSubs)
	groceryRule := ruleTestRule(casesRuleGrocerID, casesRuleGrocer, accountTypeBank, "", classSpending, "")
	// Stored text of a card's own bill-payment row, to be a move with no rules.
	cardBillRow := ruleTestRow("card bill payment text", txTypeCredit, "", ruleTestCatSeedCard)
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
			name:       "bank debit of a card bill, no rules: spending",
			in:         ruleTestInput(accountTypeBank, ruleTestRow(casesRuleBill, txTypeDebit, "", ruleTestCatSeedGeneric)),
			wantBucket: bucketSpending, wantCat: categoryUncategorized, wantReason: reasonBankTransfers,
		},
		{
			name:       "bank debit of a card bill, class rule: card payment move",
			in:         ruleTestInput(accountTypeBank, ruleTestRow(casesRuleBill, txTypeDebit, "", ruleTestCatSeedGeneric), billRule),
			wantBucket: bucketMove, wantSub: subCardPayment, wantRule: casesRuleBillID,
		},
		{
			name:       "card credit of the same bill: card payment move, rules do not touch the card side",
			in:         ruleTestInput(accountTypeCredit, cardBillRow),
			wantBucket: bucketMove, wantSub: subCardPayment,
		},
		{
			name:       "card debit tagged bank fees, category rule: spending in Subscriptions, not flagged",
			in:         ruleTestInput(accountTypeCredit, ruleTestRow(casesRuleMerchant, txTypeDebit, "", ruleTestCatSeedSpending), subsRule),
			wantBucket: bucketSpending, wantCat: casesCatSubs, wantRule: casesRuleMerchantID,
		},
		{
			name:       "card debit with generic transfer class, category rule: spending in Subscriptions, not flagged",
			in:         ruleTestInput(accountTypeCredit, ruleTestRow(casesRuleMerchant, txTypeDebit, "", ruleTestCatSeedGeneric), subsRule),
			wantBucket: bucketSpending, wantCat: casesCatSubs, wantRule: casesRuleMerchantID,
		},
		{
			name: "non-fitting override is dropped under a bank class rule: mapped category applies",
			in: func() cashflowInput {
				in := ruleTestInput(accountTypeBank, ruleTestRow(casesRuleGrocer, txTypeDebit, "", ruleTestCatSeedSpending), groceryRule)
				in.Override = &cashflowOverride{Category: casesCatSalary}
				return in
			}(),
			wantBucket: bucketSpending, wantCat: casesCatGroc, wantRule: casesRuleGrocerID,
		},
		{
			name: "non-fitting override is dropped under a card category rule: rule category applies",
			in: func() cashflowInput {
				in := ruleTestInput(accountTypeCredit, ruleTestRow(casesRuleMerchant, txTypeDebit, "", ruleTestCatSeedSpending), subsRule)
				in.Override = &cashflowOverride{Category: casesCatSalary}
				return in
			}(),
			wantBucket: bucketSpending, wantCat: casesCatSubs, wantRule: casesRuleMerchantID,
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

// A bank bill debit that becomes a card payment leaves spending and raises surplus by exactly its amount.
func TestCashflowRulesCasesBillDelta(t *testing.T) {
	ctx := context.Background()
	before, err := casesSeed(t, casesRows, nil).CashflowSummary(ctx)
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	after, err := casesSeed(t, casesRows, casesRules()).CashflowSummary(ctx)
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	var b, a int
	for i := range before.Months {
		if before.Months[i].Month == casesMonthNov {
			b = i
		}
	}
	for i := range after.Months {
		if after.Months[i].Month == casesMonthNov {
			a = i
		}
	}
	bm, am := before.Months[b], after.Months[a]
	// Without rules K02 is spending (-20000) and K03 keeps its Salary override in spending; with rules K02 is a move.
	cashflowOracleEq(t, "bill delta: spending", am.SpendingCents-bm.SpendingCents, int64(-20000))
	cashflowOracleEq(t, "bill delta: surplus", am.SurplusCents-bm.SurplusCents, int64(20000))
}
