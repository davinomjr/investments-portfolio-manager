package services

import (
	"context"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
)

// Oracle dataset plus two November rows, one rule each: R01 (bank debit) is a card-payment move,
// R02 (card debit) is Subscriptions spending. Spending is -cash, so R02 adds +4321 to spending.

const (
	rulesOracleRowBankID  = "R01"
	rulesOracleRowCardID  = "R02"
	rulesOracleBillMatch  = "issuer c bill"
	rulesOracleCardMatch  = "merchant m"
	rulesOracleBillRuleID = "issuer_c_bill"
	rulesOracleCardRuleID = "merchant_m"
	rulesOracleCatSubs    = "Subscriptions"
	rulesOracleCatBankFee = "Bank Fees"
)

var rulesOracleNewRows = []cashflowOracleRow{
	{ID: rulesOracleRowBankID, Account: "a", Date: "2026-11-28", Type: txTypeDebit, Cents: -12345, CategoryID: "05000000", Desc: rulesOracleBillMatch},
	{ID: rulesOracleRowCardID, Account: "c", Date: "2026-11-29", Type: txTypeDebit, Cents: 4321, CategoryID: "16000000", Desc: rulesOracleCardMatch},
}

func rulesOracleRules() []config.CashflowRule {
	return []config.CashflowRule{
		{ID: rulesOracleBillRuleID, Match: rulesOracleBillMatch, AccountType: config.RuleAccountBank,
			Direction: config.RuleDirectionDebit, Class: classCardPayment},
		{ID: rulesOracleCardRuleID, Match: rulesOracleCardMatch, AccountType: config.RuleAccountCredit,
			Direction: config.RuleDirectionDebit, Category: rulesOracleCatSubs},
	}
}

func rulesOracleSummaryLoad(t *testing.T) models.CashflowSummary {
	t.Helper()
	svc := cashflowOracleSeed(t, cashflowOracleBankRows, cashflowOracleCardRows, cashflowOracleSummaryExtra, rulesOracleNewRows)
	cashflowOracleApplyCardExtras(t, svc)
	if _, err := svc.DB.ExecContext(context.Background(), cashflowOracleCardNameSQL, cashflowOracleCardName, cashflowOracleCardC); err != nil {
		t.Fatalf("name oracle card: %v", err)
	}
	resolved, err := db.ResolveCashflowRules(svc.DB, rulesOracleRules())
	if err != nil {
		t.Fatalf("ResolveCashflowRules: %v", err)
	}
	svc.CashflowRules = resolved
	s, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	return s
}

const (
	rulesOracleNovSpending      = -122088
	rulesOracleNovSurplus       = 839088
	rulesOracleNovLeftInAccts   = 814997
	rulesOracleNovAvgSpending   = -122088
	rulesOracleNovSubsCents     = 4321
	rulesOracleNovCardPayments  = 142345
	rulesOracleNovIncomeTotal   = 717000
	rulesOracleNovInvestedNet   = -909
	rulesOracleNovIntoLiquidity = 25000
	rulesOracleBankFeeCents     = 4321
	rulesOracleBeforeSpending   = -109743
)

func TestCashflowRulesOracleMonths(t *testing.T) {
	s := rulesOracleSummaryLoad(t)
	ids := cashflowOracleMonthIDs()
	if len(s.Months) != cashflowOracleSummaryMonths {
		t.Fatalf("len(months) = %d, want %d", len(s.Months), cashflowOracleSummaryMonths)
	}
	for i, m := range s.Months {
		p := "months[" + ids[i] + "]"
		cashflowOracleEq(t, p+".month", m.Month, ids[i])
		cashflowOracleEq(t, p+".accounts_in_scope", m.AccountsInScope, cashflowOracleSummaryAccounts)
		cashflowOracleEq(t, p+".current", m.Current, ids[i] == cashflowOracleMonthDec)
		cashflowOracleEq(t, p+".full", m.Full, ids[i] == cashflowOracleMonthNov)
		switch ids[i] {
		case cashflowOracleMonthNov:
			cashflowOracleEq(t, p+".accounts_covered", m.AccountsCovered, 3)
			cashflowOracleEq(t, p+".income_cents", m.IncomeCents, rulesOracleNovIncomeTotal)
			cashflowOracleEq(t, p+".salary_cents", m.SalaryCents, 507000)
			cashflowOracleEq(t, p+".rsu_cents", m.RSUCents, 200000)
			cashflowOracleEq(t, p+".other_income_cents", m.OtherIncomeCents, 10000)
			cashflowOracleEq(t, p+".spending_cents", m.SpendingCents, rulesOracleNovSpending)
			cashflowOracleEq(t, p+".surplus_cents", m.SurplusCents, rulesOracleNovSurplus)
			cashflowOracleEq(t, p+".invested_net_cents", m.InvestedNetCents, rulesOracleNovInvestedNet)
			cashflowOracleEq(t, p+".into_liquidity_net_cents", m.IntoLiquidityNetCents, rulesOracleNovIntoLiquidity)
			cashflowOracleEq(t, p+".left_in_accounts_cents", m.LeftInAccountsCents, rulesOracleNovLeftInAccts)
			cashflowOracleEqFloat(t, p+".savings_rate", m.SavingsRate, float64(rulesOracleNovSurplus)/float64(rulesOracleNovIncomeTotal))
			cashflowOracleEq(t, p+".investment_income_cents", m.InvestmentIncomeCents, cashflowOracleNovInvIncome)
		case cashflowOracleMonthOct:
			cashflowOracleEq(t, p+".accounts_covered", m.AccountsCovered, 3)
			cashflowOracleEq(t, p+".income_cents", m.IncomeCents, 0)
			cashflowOracleEq(t, p+".spending_cents", m.SpendingCents, 1500)
			cashflowOracleEq(t, p+".surplus_cents", m.SurplusCents, -1500)
			cashflowOracleEq(t, p+".invested_net_cents", m.InvestedNetCents, 0)
			cashflowOracleEq(t, p+".into_liquidity_net_cents", m.IntoLiquidityNetCents, 0)
			cashflowOracleEq(t, p+".left_in_accounts_cents", m.LeftInAccountsCents, -1500)
			cashflowOracleNilPtr(t, p+".savings_rate", m.SavingsRate)
			cashflowOracleEq(t, p+".investment_income_cents", m.InvestmentIncomeCents, 0)
		case cashflowOracleMonthDec:
			cashflowOracleEq(t, p+".accounts_covered", m.AccountsCovered, 3)
			cashflowOracleEq(t, p+".income_cents", m.IncomeCents, 0)
			cashflowOracleEq(t, p+".spending_cents", m.SpendingCents, 3000)
			cashflowOracleEq(t, p+".surplus_cents", m.SurplusCents, -3000)
			cashflowOracleEq(t, p+".invested_net_cents", m.InvestedNetCents, 0)
			cashflowOracleEq(t, p+".into_liquidity_net_cents", m.IntoLiquidityNetCents, 0)
			cashflowOracleEq(t, p+".left_in_accounts_cents", m.LeftInAccountsCents, -3000)
			cashflowOracleNilPtr(t, p+".savings_rate", m.SavingsRate)
			cashflowOracleEq(t, p+".investment_income_cents", m.InvestmentIncomeCents, 0)
		default:
			cashflowOracleEq(t, p+".accounts_covered", m.AccountsCovered, 0)
			cashflowOracleEq(t, p+".income_cents", m.IncomeCents, 0)
			cashflowOracleEq(t, p+".spending_cents", m.SpendingCents, 0)
			cashflowOracleEq(t, p+".surplus_cents", m.SurplusCents, 0)
			cashflowOracleEq(t, p+".invested_net_cents", m.InvestedNetCents, 0)
			cashflowOracleEq(t, p+".into_liquidity_net_cents", m.IntoLiquidityNetCents, 0)
			cashflowOracleEq(t, p+".left_in_accounts_cents", m.LeftInAccountsCents, 0)
			cashflowOracleNilPtr(t, p+".savings_rate", m.SavingsRate)
			cashflowOracleEq(t, p+".investment_income_cents", m.InvestmentIncomeCents, 0)
		}
	}
}

func TestCashflowRulesOracleSplitAndReview(t *testing.T) {
	s := rulesOracleSummaryLoad(t)
	r, ok := s.MonthReview[cashflowOracleMonthNov]
	if !ok || len(s.MonthReview) != 1 {
		t.Fatalf("month_review keys = %d, want 1 with %s", len(s.MonthReview), cashflowOracleMonthNov)
	}
	cashflowOracleEq(t, "month_review.surplus_cents", r.SurplusCents, rulesOracleNovSurplus)
	cashflowOracleEq(t, "month_review.invested_net_cents", r.InvestedNetCents, rulesOracleNovInvestedNet)
	cashflowOracleEq(t, "month_review.income.total_cents", r.Income.TotalCents, rulesOracleNovIncomeTotal)
	cashflowOracleEq(t, "month_review.split.invested_net_cents", r.Split.InvestedNetCents, rulesOracleNovInvestedNet)
	cashflowOracleEq(t, "month_review.split.into_liquidity_net_cents", r.Split.IntoLiquidityNetCents, rulesOracleNovIntoLiquidity)
	cashflowOracleEq(t, "month_review.split.left_in_accounts_cents", r.Split.LeftInAccountsCents, rulesOracleNovLeftInAccts)
	cashflowOracleEq(t, "month_review.split.surplus_cents", r.Split.SurplusCents, rulesOracleNovSurplus)
	cashflowOracleEq(t, "month_review.split identity", r.Split.SurplusCents,
		r.Split.InvestedNetCents+r.Split.IntoLiquidityNetCents+r.Split.LeftInAccountsCents)
	cashflowOracleEqFloat(t, "month_review.invested_pct_of_surplus", r.InvestedPctOfSurplus,
		float64(rulesOracleNovInvestedNet)*cashflowOraclePctFloat/float64(rulesOracleNovSurplus))

	// Review is the oracle's: neither new row is queued after the rules.
	cashflowOracleEq(t, "review.total", s.Review.Total, cashflowOracleReviewTotal)
	wantReason := map[string]int{"bank_transfers": 5, "uncategorized": 17, "exchange": 1, "own_account_elsewhere": 1}
	for k, w := range wantReason {
		cashflowOracleEq(t, "review.by_reason["+k+"]", s.Review.ByReason[k], w)
	}
	cashflowOracleEq(t, "review.by_reason count", len(s.Review.ByReason), len(wantReason))
	cashflowOracleEq(t, "observability.uncategorized_rows", s.Observability.UncategorizedRows, cashflowOracleUncatRows)
}

func TestCashflowRulesOracleCategoriesMovesOutputs(t *testing.T) {
	s := rulesOracleSummaryLoad(t)

	cashflowOracleEq(t, "categories.months_used", s.Categories.MonthsUsed, 1)
	wantCats := map[string]int64{
		cashflowOracleCatEat:      26000,
		cashflowOracleCatGroc:     35200,
		cashflowOracleCardCatShop: 3500,
		cashflowOracleCatUncat:    -191109,
		rulesOracleCatSubs:        rulesOracleNovSubsCents,
	}
	cashflowOracleEq(t, "categories rows", len(s.Categories.Categories), len(wantCats))
	var sum int64
	for _, c := range s.Categories.Categories {
		w, ok := wantCats[c.Category]
		if !ok {
			t.Errorf("unexpected category %q", c.Category)
			continue
		}
		cashflowOracleEq(t, "categories["+c.Category+"].average_cents", c.AverageCents, w)
		sum += w
	}
	cashflowOracleEq(t, "categories sum", sum, rulesOracleNovSpending)

	wantLines := map[models.CashflowMoveLineKey]int64{
		models.CashflowMoveCardPayments:     rulesOracleNovCardPayments,
		models.CashflowMoveOwnTransfers:     25500,
		models.CashflowMoveIntoLiquidity:    40000,
		models.CashflowMoveOutOfLiquidity:   15000,
		models.CashflowMoveIntoInvestments:  230000,
		models.CashflowMoveOutOfInvestments: 230909,
		models.CashflowMoveInvestmentTaxes:  1234,
		models.CashflowMoveAutoSweeps:       30000,
		models.CashflowMoveOtherManual:      4000,
	}
	cashflowOracleEq(t, "moves.months", len(s.Moves.Months), 1)
	cashflowOracleEq(t, "moves.lines", len(s.Moves.Lines), len(wantLines))
	seen := map[models.CashflowMoveLineKey]bool{}
	for _, l := range s.Moves.Lines {
		w, ok := wantLines[l.Line]
		if !ok {
			t.Errorf("unexpected moves line %q", l.Line)
			continue
		}
		seen[l.Line] = true
		cashflowOracleEq(t, "moves."+string(l.Line), l.Cents[0], w)
	}
	for line := range wantLines {
		if !seen[line] {
			t.Errorf("moves has no %s line", line)
		}
	}

	o := s.Outputs.Months[0]
	cashflowOracleEq(t, "outputs.surplus_cents", o.SurplusCents, rulesOracleNovSurplus)
	cashflowOracleEq(t, "outputs.invested_net_cents", o.InvestedNetCents, rulesOracleNovInvestedNet)
	cashflowOracleEq(t, "outputs.invested_applied_cents", o.InvestedAppliedCents, cashflowOracleNovInvApplied)
	cashflowOracleEq(t, "outputs.invested_redeemed_cents", o.InvestedRedeemedCents, cashflowOracleNovInvRedeemed)
	cashflowOracleEq(t, "outputs.into_liquidity_net_cents", o.IntoLiquidityNetCents, rulesOracleNovIntoLiquidity)
	cashflowOracleEq(t, "outputs.into_liquidity_applied_cents", o.IntoLiquidityAppliedCents, cashflowOracleNovLiqApplied)
	cashflowOracleEq(t, "outputs.into_liquidity_redeemed_cents", o.IntoLiquidityRedeemedCents, cashflowOracleNovLiqRedeemed)
	cashflowOracleEq(t, "outputs.left_in_accounts_cents", o.LeftInAccountsCents, rulesOracleNovLeftInAccts)
	cashflowOracleEqPtr(t, "outputs.average_monthly_spending_cents", s.Outputs.AverageMonthlySpendingCents, rulesOracleNovAvgSpending)
	cashflowOracleEq(t, "outputs.months_used", s.Outputs.MonthsUsed, 1)
	cashflowOracleEq(t, "outputs.split identity", o.SurplusCents,
		o.InvestedNetCents+o.IntoLiquidityNetCents+o.LeftInAccountsCents)
}

// Conservation holds over the oracle dataset with both rule rows applied.
func TestCashflowRulesOracleConservationHolds(t *testing.T) {
	svc := cashflowOracleSeed(t, cashflowOracleBankRows, cashflowOracleCardRows, cashflowOracleSummaryExtra, rulesOracleNewRows)
	cashflowOracleApplyCardExtras(t, svc)
	resolved, err := db.ResolveCashflowRules(svc.DB, rulesOracleRules())
	if err != nil {
		t.Fatalf("ResolveCashflowRules: %v", err)
	}
	svc.CashflowRules = resolved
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

// Before the rules, the card purchase R02 is Bank Fees spending and the bank debit R01 is uncategorized spending.
func TestCashflowRulesOracleBeforeRules(t *testing.T) {
	svc := cashflowOracleSeed(t, cashflowOracleBankRows, cashflowOracleCardRows, cashflowOracleSummaryExtra, rulesOracleNewRows)
	cashflowOracleApplyCardExtras(t, svc)
	s, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	wantCats := map[string]int64{
		cashflowOracleCatEat:      26000,
		cashflowOracleCatGroc:     35200,
		cashflowOracleCardCatShop: 3500,
		cashflowOracleCatUncat:    -178764,
		rulesOracleCatBankFee:     rulesOracleBankFeeCents,
	}
	cashflowOracleEq(t, "categories rows", len(s.Categories.Categories), len(wantCats))
	for _, c := range s.Categories.Categories {
		w, ok := wantCats[c.Category]
		if !ok {
			t.Errorf("unexpected category %q before rules", c.Category)
			continue
		}
		cashflowOracleEq(t, "categories["+c.Category+"].average_cents", c.AverageCents, w)
	}
	for _, m := range s.Months {
		if m.Month == cashflowOracleMonthNov {
			cashflowOracleEq(t, "spending_cents before rules", m.SpendingCents, rulesOracleBeforeSpending)
		}
	}
}
