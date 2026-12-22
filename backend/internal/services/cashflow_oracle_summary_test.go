package services

import (
	"context"
	"fmt"
	"math"
	"testing"

	"investments-portfolio-manager/backend/internal/models"
)

// Hand-computed expectations for the whole oracle month: bank rows, card rows and one
// extra October bank row. Every money value is centavos; months are YYYY-MM.
// Each mismatch is reported with its field path; no expectation is adjusted to match the code.

const (
	cashflowOracleSummaryTolerance = 1e-9
	cashflowOracleSummaryMonths    = 12
	cashflowOracleSummaryAccounts  = 3
	cashflowOracleBillCents        = 23500
	cashflowOracleNovSpending      = -126409
	cashflowOracleNovIncome        = 717000
	cashflowOracleNovSurplus       = 843409
	cashflowOracleNovInvestedNet   = -909
	cashflowOracleNovIntoLiquidity = 25000
	cashflowOracleNovLeftInAccts   = 819318
	cashflowOracleNovInvIncome     = 4567
	cashflowOracleMonthDay         = 15
	cashflowOracleDueNowCents      = 18900
	cashflowOracleDueNowCount      = 2
	cashflowOracleNovInvApplied    = 230000
	cashflowOracleNovInvRedeemed   = 230909
	cashflowOracleNovLiqApplied    = 40000
	cashflowOracleNovLiqRedeemed   = 15000
	cashflowOracleUncatRows        = 23
	cashflowOracleReviewTotal      = 24
	cashflowOracleRecentCredits    = 10
	cashflowOraclePctFloat         = 100
	cashflowOracleCardName         = "FAKE CARD C"
	cashflowOracleCardNameSQL      = `UPDATE accounts SET name = ? WHERE id = ?`
	cashflowOracleStampFirst       = "2026-01-01T00:00:00Z"
	cashflowOracleBankA            = "oracle-bank-a"
	cashflowOracleCardC            = "oracle-card-c"
)

// cashflowOracleSummaryExtra is the extra October bank row that starts bank B's history before November.
var cashflowOracleSummaryExtra = []cashflowOracleRow{
	{ID: "B36", Account: "b", Date: "2026-10-15", Type: txTypeDebit, Cents: -1000, CategoryID: "10000000"},
}

// Fixed notice texts from the configuration checks; the fixture sets every source and reserve value to missing.
var cashflowOracleWarningTexts = []struct {
	code    models.CashflowWarningCode
	message string
}{
	{models.CashflowWarningSalarySourceMissing, "Salary income is not classified: set CASHFLOW_SALARY_ISPBS."},
	{models.CashflowWarningProviderSourceIncomplete, "Provider income is not classified: set CASHFLOW_PROVIDER_COMPANY_IDS and CASHFLOW_PROVIDER_ISPBS."},
	{models.CashflowWarningMarketplaceSourceMissing, "Marketplace income is not classified: set CASHFLOW_MARKETPLACE_ISPBS."},
	{models.CashflowWarningConnectedSourceMissing, "Connected-account income is not classified: set CASHFLOW_CONNECTED_ISPBS."},
	{models.CashflowWarningReserveMissing, "No emergency reserve is set: set CASHFLOW_RESERVE_BRL."},
}

// cashflowOracleSummarySeed is the full fixture: bank rows, card rows, the extra row, the card extras and the card's name.
func cashflowOracleSummarySeed(t *testing.T) *Service {
	t.Helper()
	svc := cashflowOracleSeed(t, cashflowOracleBankRows, cashflowOracleCardRows, cashflowOracleSummaryExtra)
	cashflowOracleApplyCardExtras(t, svc)
	if _, err := svc.DB.ExecContext(context.Background(), cashflowOracleCardNameSQL, cashflowOracleCardName, cashflowOracleCardC); err != nil {
		t.Fatalf("name oracle card: %v", err)
	}
	return svc
}

func cashflowOracleSummaryLoad(t *testing.T) (*Service, models.CashflowSummary) {
	t.Helper()
	svc := cashflowOracleSummarySeed(t)
	summary, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	return svc, summary
}

func cashflowOracleEq[T comparable](t *testing.T, path string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %v, want %v", path, got, want)
	}
}

func cashflowOracleEqPtr[T comparable](t *testing.T, path string, got *T, want T) {
	t.Helper()
	if got == nil {
		t.Errorf("%s = nil, want %v", path, want)
		return
	}
	cashflowOracleEq(t, path, *got, want)
}

func cashflowOracleNilPtr[T any](t *testing.T, path string, got *T) {
	t.Helper()
	if got != nil {
		t.Errorf("%s = %v, want null", path, *got)
	}
}

func cashflowOracleEqFloat(t *testing.T, path string, got *float64, want float64) {
	t.Helper()
	if got == nil {
		t.Errorf("%s = nil, want %v", path, want)
		return
	}
	if math.Abs(*got-want) > cashflowOracleSummaryTolerance {
		t.Errorf("%s = %v, want %v", path, *got, want)
	}
}

func cashflowOracleDelta(t *testing.T, path string, got models.CashflowDelta, flag string, isNew bool, pct float64) {
	t.Helper()
	cashflowOracleEq(t, path+".flag", got.Flag, flag)
	cashflowOracleEq(t, path+".is_new", got.IsNew, isNew)
	cashflowOracleEqFloat(t, path+".pct", got.Pct, pct)
}

func cashflowOracleMonthIDs() []string {
	out := make([]string, 0, cashflowOracleSummaryMonths)
	for m := 1; m <= cashflowOracleSummaryMonths; m++ {
		out = append(out, fmt.Sprintf("2026-%02d", m))
	}
	return out
}

func TestCashflowOracleSummaryMonths(t *testing.T) {
	_, s := cashflowOracleSummaryLoad(t)
	ids := cashflowOracleMonthIDs()
	if len(s.Months) != cashflowOracleSummaryMonths {
		t.Fatalf("len(months) = %d, want %d", len(s.Months), cashflowOracleSummaryMonths)
	}
	for i, m := range s.Months {
		p := fmt.Sprintf("months[%d](%s)", i, ids[i])
		cashflowOracleEq(t, p+".month", m.Month, ids[i])
		cashflowOracleEq(t, p+".accounts_in_scope", m.AccountsInScope, cashflowOracleSummaryAccounts)
		cashflowOracleEq(t, p+".current", m.Current, ids[i] == cashflowOracleMonthDec)
		cashflowOracleEq(t, p+".full", m.Full, ids[i] == cashflowOracleMonthNov)
		// Salary, RSU and other income are zero in every month except November.
		if ids[i] != cashflowOracleMonthNov {
			cashflowOracleEq(t, p+".salary_cents", m.SalaryCents, 0)
			cashflowOracleEq(t, p+".rsu_cents", m.RSUCents, 0)
			cashflowOracleEq(t, p+".other_income_cents", m.OtherIncomeCents, 0)
		}
		switch ids[i] {
		case cashflowOracleMonthNov:
			cashflowOracleEq(t, p+".accounts_covered", m.AccountsCovered, 3)
			cashflowOracleEq(t, p+".income_cents", m.IncomeCents, cashflowOracleNovIncome)
			cashflowOracleEq(t, p+".salary_cents", m.SalaryCents, 507000)
			cashflowOracleEq(t, p+".rsu_cents", m.RSUCents, 200000)
			cashflowOracleEq(t, p+".other_income_cents", m.OtherIncomeCents, 10000)
			cashflowOracleEq(t, p+".spending_cents", m.SpendingCents, cashflowOracleNovSpending)
			cashflowOracleEq(t, p+".surplus_cents", m.SurplusCents, cashflowOracleNovSurplus)
			cashflowOracleEq(t, p+".invested_net_cents", m.InvestedNetCents, cashflowOracleNovInvestedNet)
			cashflowOracleEq(t, p+".into_liquidity_net_cents", m.IntoLiquidityNetCents, cashflowOracleNovIntoLiquidity)
			cashflowOracleEq(t, p+".left_in_accounts_cents", m.LeftInAccountsCents, cashflowOracleNovLeftInAccts)
			cashflowOracleEqFloat(t, p+".savings_rate", m.SavingsRate, float64(cashflowOracleNovSurplus)/float64(cashflowOracleNovIncome))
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
		cashflowOracleEq(t, p+".split_identity_holds", m.SurplusCents,
			m.InvestedNetCents+m.IntoLiquidityNetCents+m.LeftInAccountsCents)
	}
}

func TestCashflowOracleSummaryMonthReview(t *testing.T) {
	_, s := cashflowOracleSummaryLoad(t)
	if len(s.MonthReview) != 1 {
		t.Fatalf("month_review has %d keys, want 1", len(s.MonthReview))
	}
	r, ok := s.MonthReview[cashflowOracleMonthNov]
	if !ok {
		t.Fatalf("month_review has no %s key", cashflowOracleMonthNov)
	}
	cashflowOracleEq(t, "month_review.surplus_cents", r.SurplusCents, cashflowOracleNovSurplus)
	cashflowOracleEq(t, "month_review.invested_net_cents", r.InvestedNetCents, cashflowOracleNovInvestedNet)
	cashflowOracleEq(t, "month_review.income.salary_cents", r.Income.SalaryCents, 507000)
	cashflowOracleEq(t, "month_review.income.rsu_cents", r.Income.RSUCents, 200000)
	cashflowOracleEq(t, "month_review.income.other_income_cents", r.Income.OtherIncomeCents, 10000)
	cashflowOracleEq(t, "month_review.income.total_cents", r.Income.TotalCents, cashflowOracleNovIncome)
	cashflowOracleEq(t, "month_review.investment_income_cents", r.InvestmentIncomeCents, cashflowOracleNovInvIncome)
	cashflowOracleEq(t, "month_review.split.invested_net_cents", r.Split.InvestedNetCents, cashflowOracleNovInvestedNet)
	cashflowOracleEq(t, "month_review.split.into_liquidity_net_cents", r.Split.IntoLiquidityNetCents, cashflowOracleNovIntoLiquidity)
	cashflowOracleEq(t, "month_review.split.left_in_accounts_cents", r.Split.LeftInAccountsCents, cashflowOracleNovLeftInAccts)
	cashflowOracleEq(t, "month_review.split.surplus_cents", r.Split.SurplusCents, cashflowOracleNovSurplus)
	want := float64(cashflowOracleNovSurplus) / float64(cashflowOracleNovIncome)
	cashflowOracleEqFloat(t, "month_review.savings_rate", r.SavingsRate, want)
	cashflowOracleEqFloat(t, "month_review.savings_rate_6m", r.SavingsRate6m, want)
	pct := float64(cashflowOracleNovInvestedNet) * cashflowOraclePctFloat / float64(cashflowOracleNovSurplus)
	cashflowOracleEqFloat(t, "month_review.invested_pct_of_surplus", r.InvestedPctOfSurplus, pct)
}

func TestCashflowOracleSummaryCategories(t *testing.T) {
	_, s := cashflowOracleSummaryLoad(t)
	cashflowOracleEq(t, "categories.months_used", s.Categories.MonthsUsed, 1)
	if len(s.Categories.Months) != 1 || s.Categories.Months[0] != cashflowOracleMonthNov {
		t.Errorf("categories.months = %v, want [%s]", s.Categories.Months, cashflowOracleMonthNov)
	}
	if len(s.Categories.BiggestIncreases) != 0 {
		t.Errorf("categories.biggest_increases has %d entries, want 0", len(s.Categories.BiggestIncreases))
	}
	want := map[string]int64{
		cashflowOracleCatEat:      26000,
		cashflowOracleCatGroc:     35200,
		cashflowOracleCardCatShop: 3500,
		cashflowOracleCatUncat:    -191109,
	}
	if len(s.Categories.Categories) != len(want) {
		t.Errorf("categories has %d rows, want %d", len(s.Categories.Categories), len(want))
	}
	var sum int64
	for _, c := range s.Categories.Categories {
		w, ok := want[c.Category]
		if !ok {
			t.Errorf("unexpected category row %q", c.Category)
			continue
		}
		p := "categories[" + c.Category + "]"
		if len(c.Months) != 1 || c.Months[0].Month != cashflowOracleMonthNov {
			t.Errorf("%s months = %+v, want one %s entry", p, c.Months, cashflowOracleMonthNov)
			continue
		}
		cashflowOracleEq(t, p+".months[0].cents", c.Months[0].Cents, w)
		cashflowOracleDelta(t, p+".months[0].delta", c.Months[0].Delta, cashflowSummaryFlagNone, false, 0)
		cashflowOracleEq(t, p+".average_cents", c.AverageCents, w)
		cashflowOracleDelta(t, p+".last_month_delta", c.LastMonthDelta, cashflowSummaryFlagNone, false, 0)
		sum += c.Months[0].Cents
	}
	cashflowOracleEq(t, "categories sum", sum, cashflowOracleNovSpending)
}

func TestCashflowOracleSummaryThisMonth(t *testing.T) {
	_, s := cashflowOracleSummaryLoad(t)
	tm := s.ThisMonth
	cashflowOracleEq(t, "this_month.day", tm.Day, cashflowOracleMonthDay)
	cashflowOracleEq(t, "this_month.month", tm.Month, cashflowOracleMonthDec)
	cashflowOracleEq(t, "this_month.months_used", tm.MonthsUsed, 1)
	cards := []struct {
		name  string
		got   models.CashflowCard
		cur   int64
		usual int64
		flag  string
		pct   float64
	}{
		{"income", tm.Income, 0, 710000, string(cashflowFlagBad), -100},
		{"spending", tm.Spending, 0, -161209, string(cashflowFlagBad), 100},
		{"surplus", tm.Surplus, 0, 871209, string(cashflowFlagBad), -100},
		{"invested_net", tm.InvestedNet, 0, -130909, string(cashflowFlagGood), 100},
	}
	for _, c := range cards {
		p := "this_month." + c.name
		cashflowOracleEq(t, p+".current_cents", c.got.CurrentCents, c.cur)
		cashflowOracleEqPtr(t, p+".usual_cents", c.got.UsualCents, c.usual)
		cashflowOracleDelta(t, p+".delta", c.got.Delta, c.flag, false, c.pct)
	}
	wantCats := map[string]struct {
		cur, usual int64
		flag       string
		pct        float64
	}{
		cashflowOracleCatEat:   {0, 20000, string(cashflowFlagGood), -100},
		cashflowOracleCatGroc:  {0, 10000, string(cashflowFlagGood), -100},
		cashflowOracleCatUncat: {0, -191209, string(cashflowFlagBad), 100},
	}
	if len(tm.Categories) != len(wantCats) {
		t.Errorf("this_month.categories has %d rows, want %d", len(tm.Categories), len(wantCats))
	}
	for _, c := range tm.Categories {
		w, ok := wantCats[c.Category]
		if !ok {
			t.Errorf("unexpected this_month category %q", c.Category)
			continue
		}
		p := "this_month.categories[" + c.Category + "]"
		cashflowOracleEq(t, p+".current_cents", c.CurrentCents, w.cur)
		cashflowOracleEqPtr(t, p+".usual_cents", c.UsualCents, w.usual)
		cashflowOracleDelta(t, p+".delta", c.Delta, w.flag, false, w.pct)
	}
}

func TestCashflowOracleSummaryCommitted(t *testing.T) {
	_, s := cashflowOracleSummaryLoad(t)
	if s.Committed.DueNow == nil {
		t.Fatalf("committed.due_now is null, want %s", cashflowOracleMonthDec)
	}
	due := s.Committed.DueNow
	cashflowOracleEq(t, "committed.due_now.month", due.Month, cashflowOracleMonthDec)
	cashflowOracleEq(t, "committed.due_now.cents", due.Cents, cashflowOracleDueNowCents)
	cashflowOracleEq(t, "committed.due_now.count", due.Count, cashflowOracleDueNowCount)
	if len(due.Rows) != cashflowOracleDueNowCount {
		t.Fatalf("committed.due_now.rows has %d, want %d", len(due.Rows), cashflowOracleDueNowCount)
	}
	b32, c21 := due.Rows[0], due.Rows[1]

	cashflowOracleEq(t, "committed.due_now.rows[0].id", b32.ID, "B32")
	cashflowOracleEq(t, "committed.due_now.rows[0].account_id", b32.AccountID, cashflowOracleBankA)
	cashflowOracleEq(t, "committed.due_now.rows[0].date", b32.Date, "2026-12-20")
	cashflowOracleEq(t, "committed.due_now.rows[0].effective_date", b32.EffectiveDate, "2026-12-20")
	cashflowOracleEq(t, "committed.due_now.rows[0].category", b32.Category, cashflowOracleCatGroc)
	cashflowOracleEq(t, "committed.due_now.rows[0].sub", b32.Sub, "")
	cashflowOracleEq(t, "committed.due_now.rows[0].kind", b32.Kind, "")
	cashflowOracleEq(t, "committed.due_now.rows[0].cents", b32.Cents, 9900)
	cashflowOracleNilPtr(t, "committed.due_now.rows[0].installment_number", b32.InstallmentNumber)
	cashflowOracleNilPtr(t, "committed.due_now.rows[0].installment_total", b32.InstallmentTotal)

	cashflowOracleEq(t, "committed.due_now.rows[1].id", c21.ID, "C21")
	cashflowOracleEq(t, "committed.due_now.rows[1].account_id", c21.AccountID, cashflowOracleCardC)
	cashflowOracleEq(t, "committed.due_now.rows[1].date", c21.Date, "2026-12-22")
	cashflowOracleEq(t, "committed.due_now.rows[1].effective_date", c21.EffectiveDate, "2026-12-22")
	cashflowOracleEq(t, "committed.due_now.rows[1].category", c21.Category, cashflowOracleCatGroc)
	cashflowOracleEq(t, "committed.due_now.rows[1].sub", c21.Sub, "")
	cashflowOracleEq(t, "committed.due_now.rows[1].kind", c21.Kind, "")
	cashflowOracleEq(t, "committed.due_now.rows[1].cents", c21.Cents, 9000)
	cashflowOracleEqPtr(t, "committed.due_now.rows[1].installment_number", c21.InstallmentNumber, cashflowOracleInstallNo)
	cashflowOracleEqPtr(t, "committed.due_now.rows[1].installment_total", c21.InstallmentTotal, cashflowOracleInstallTotal)

	if len(s.Committed.Months) != 0 {
		t.Errorf("committed.months has %d entries, want 0", len(s.Committed.Months))
	}
	cashflowOracleEq(t, "committed.total_cents", s.Committed.TotalCents, cashflowOracleDueNowCents)
}

func TestCashflowOracleSummaryOutputs(t *testing.T) {
	_, s := cashflowOracleSummaryLoad(t)
	if len(s.Outputs.Months) != 1 {
		t.Fatalf("outputs.months has %d entries, want 1", len(s.Outputs.Months))
	}
	o := s.Outputs.Months[0]
	cashflowOracleEq(t, "outputs.months[0].month", o.Month, cashflowOracleMonthNov)
	cashflowOracleEq(t, "outputs.months[0].surplus_cents", o.SurplusCents, cashflowOracleNovSurplus)
	cashflowOracleEq(t, "outputs.months[0].invested_net_cents", o.InvestedNetCents, cashflowOracleNovInvestedNet)
	cashflowOracleEq(t, "outputs.months[0].invested_applied_cents", o.InvestedAppliedCents, cashflowOracleNovInvApplied)
	cashflowOracleEq(t, "outputs.months[0].invested_redeemed_cents", o.InvestedRedeemedCents, cashflowOracleNovInvRedeemed)
	cashflowOracleEq(t, "outputs.months[0].into_liquidity_net_cents", o.IntoLiquidityNetCents, cashflowOracleNovIntoLiquidity)
	cashflowOracleEq(t, "outputs.months[0].into_liquidity_applied_cents", o.IntoLiquidityAppliedCents, cashflowOracleNovLiqApplied)
	cashflowOracleEq(t, "outputs.months[0].into_liquidity_redeemed_cents", o.IntoLiquidityRedeemedCents, cashflowOracleNovLiqRedeemed)
	cashflowOracleEq(t, "outputs.months[0].left_in_accounts_cents", o.LeftInAccountsCents, cashflowOracleNovLeftInAccts)
	cashflowOracleEqPtr(t, "outputs.average_monthly_spending_cents", s.Outputs.AverageMonthlySpendingCents, cashflowOracleNovSpending)
	cashflowOracleEq(t, "outputs.months_used", s.Outputs.MonthsUsed, 1)
	cashflowOracleNilPtr(t, "outputs.liquidity_balance_cents", s.Outputs.LiquidityBalanceCents)
	cashflowOracleNilPtr(t, "outputs.reserve_setting_cents", s.Outputs.ReserveSettingCents)
	cashflowOracleNilPtr(t, "outputs.emergency_reserve_cents", s.Outputs.EmergencyReserveCents)
	cashflowOracleNilPtr(t, "outputs.reserve_coverage_months", s.Outputs.ReserveCoverageMonths)
	cashflowOracleEq(t, "outputs.invested_unreliable", s.Outputs.InvestedUnreliable, false)
	cashflowOracleEq(t, "outputs.months[0].split_identity_holds", o.SurplusCents,
		o.InvestedNetCents+o.IntoLiquidityNetCents+o.LeftInAccountsCents)
}

func TestCashflowOracleSummaryLiquidity(t *testing.T) {
	_, s := cashflowOracleSummaryLoad(t)
	l := s.Liquidity
	cashflowOracleEq(t, "liquidity.configured", l.Configured, false)
	cashflowOracleNilPtr(t, "liquidity.as_of_date", l.AsOfDate)
	cashflowOracleNilPtr(t, "liquidity.balance_cents", l.BalanceCents)
	cashflowOracleNilPtr(t, "liquidity.reserve_setting_cents", l.ReserveSettingCents)
	cashflowOracleNilPtr(t, "liquidity.emergency_reserve_cents", l.EmergencyReserveCents)
	cashflowOracleNilPtr(t, "liquidity.available_cents", l.AvailableCents)
	cashflowOracleNilPtr(t, "liquidity.missing_cents", l.MissingCents)
	cashflowOracleNilPtr(t, "liquidity.coverage_months", l.CoverageMonths)
	ids := cashflowOracleMonthIDs()
	if len(l.History) != cashflowOracleSummaryMonths {
		t.Fatalf("liquidity.history has %d entries, want %d", len(l.History), cashflowOracleSummaryMonths)
	}
	for i, h := range l.History {
		cashflowOracleEq(t, fmt.Sprintf("liquidity.history[%d].month", i), h.Month, ids[i])
		cashflowOracleNilPtr(t, fmt.Sprintf("liquidity.history[%d].balance_cents", i), h.BalanceCents)
	}
}

func TestCashflowOracleSummaryBills(t *testing.T) {
	_, s := cashflowOracleSummaryLoad(t)
	if len(s.Bills) != 1 {
		t.Fatalf("bills has %d entries, want 1", len(s.Bills))
	}
	b := s.Bills[0]
	cashflowOracleEq(t, "bills[0].bill_id", b.BillID, cashflowOracleBillID)
	cashflowOracleEq(t, "bills[0].account_id", b.AccountID, cashflowOracleCardC)
	cashflowOracleEq(t, "bills[0].card", b.Card, cashflowOracleCardName)
	cashflowOracleEq(t, "bills[0].due_date", b.DueDate, cashflowOracleBillDue)
	cashflowOracleEq(t, "bills[0].closing_date", b.ClosingDate, cashflowOracleBillClosing)
	cashflowOracleEq(t, "bills[0].status", b.Status, cashflowBillClosed)
	cashflowOracleEqPtr(t, "bills[0].total_cents", b.TotalCents, cashflowOracleBillCents)
	cashflowOracleEqPtr(t, "bills[0].matches", b.Matches, true)
	cashflowOracleEqPtr(t, "bills[0].diff_cents", b.DiffCents, 0)
}

func TestCashflowOracleSummaryMoves(t *testing.T) {
	_, s := cashflowOracleSummaryLoad(t)
	if len(s.Moves.Months) != 1 || s.Moves.Months[0] != cashflowOracleMonthNov {
		t.Errorf("moves.months = %v, want [%s]", s.Moves.Months, cashflowOracleMonthNov)
	}
	want := map[models.CashflowMoveLineKey]int64{
		models.CashflowMoveCardPayments:     130000,
		models.CashflowMoveOwnTransfers:     25500,
		models.CashflowMoveIntoLiquidity:    40000,
		models.CashflowMoveOutOfLiquidity:   15000,
		models.CashflowMoveIntoInvestments:  230000,
		models.CashflowMoveOutOfInvestments: 230909,
		models.CashflowMoveInvestmentTaxes:  1234,
		models.CashflowMoveAutoSweeps:       30000,
		models.CashflowMoveOtherManual:      4000,
	}
	if len(s.Moves.Lines) != len(want) {
		t.Errorf("moves.lines has %d entries, want %d", len(s.Moves.Lines), len(want))
	}
	for _, l := range s.Moves.Lines {
		w, ok := want[l.Line]
		if !ok {
			t.Errorf("unexpected moves line %q", l.Line)
			continue
		}
		if len(l.Cents) != 1 {
			t.Errorf("moves.%s has %d cents, want 1", l.Line, len(l.Cents))
			continue
		}
		cashflowOracleEq(t, "moves."+string(l.Line), l.Cents[0], w)
	}
}

func TestCashflowOracleSummaryReview(t *testing.T) {
	_, s := cashflowOracleSummaryLoad(t)
	cashflowOracleEq(t, "review.total", s.Review.Total, cashflowOracleReviewTotal)
	// B33 keeps its kind=spending override, yet stays queued: queue membership ignores overrides.
	wantReason := map[string]int{"bank_transfers": 5, "uncategorized": 17, "exchange": 1, "own_account_elsewhere": 1}
	sum := 0
	for k, w := range wantReason {
		cashflowOracleEq(t, "review.by_reason["+k+"]", s.Review.ByReason[k], w)
		sum += s.Review.ByReason[k]
	}
	if len(s.Review.ByReason) != len(wantReason) {
		t.Errorf("review.by_reason has %d keys, want %d", len(s.Review.ByReason), len(wantReason))
	}
	cashflowOracleEq(t, "review.total equals sum(by_reason)", s.Review.Total, sum)
}

func TestCashflowOracleSummaryStatusWarningsObservability(t *testing.T) {
	_, s := cashflowOracleSummaryLoad(t)

	st := s.Status
	cashflowOracleEq(t, "status.syncing", st.Syncing, false)
	cashflowOracleEq(t, "status.stale", st.Stale, true)
	cashflowOracleEq(t, "status.failed", st.Failed, false)
	cashflowOracleNilPtr(t, "status.last_completed_at", st.LastCompletedAt)
	if st.LastTerminal != nil {
		t.Errorf("status.last_terminal = %+v, want null", *st.LastTerminal)
	}
	cashflowOracleNilPtr(t, "status.data_stops_at", st.DataStopsAt)
	if len(st.UnhealthyItems) != 0 {
		t.Errorf("status.unhealthy_items has %d entries, want 0", len(st.UnhealthyItems))
	}

	if len(s.Warnings) != len(cashflowOracleWarningTexts) {
		t.Fatalf("warnings has %d entries, want %d", len(s.Warnings), len(cashflowOracleWarningTexts))
	}
	for i, w := range cashflowOracleWarningTexts {
		got := s.Warnings[i]
		p := fmt.Sprintf("warnings[%d]", i)
		cashflowOracleEq(t, p+".code", got.Code, w.code)
		cashflowOracleEq(t, p+".message", got.Message, w.message)
		cashflowOracleNilPtr(t, p+".count", got.Count)
	}

	ob := s.Observability
	cashflowOracleEq(t, "observability.uncategorized_rows", ob.UncategorizedRows, cashflowOracleUncatRows)
	cashflowOracleEq(t, "observability.orphan_overrides", ob.OrphanOverrides, 0)
	cashflowOracleEq(t, "observability.override_categories_not_in_seed", ob.OverrideCategoriesNotInSeed, 0)
	cashflowOracleEq(t, "observability.recent_credits_without_source", ob.RecentCreditsWithoutSource, cashflowOracleRecentCredits)
	if len(ob.Accounts) != cashflowOracleSummaryAccounts {
		t.Fatalf("observability.accounts has %d entries, want %d", len(ob.Accounts), cashflowOracleSummaryAccounts)
	}
	wantAccounts := []struct {
		typ string
	}{{accountTypeBank}, {accountTypeBank}, {accountTypeCredit}}
	for i, a := range ob.Accounts {
		p := fmt.Sprintf("observability.accounts[%d]", i)
		cashflowOracleEq(t, p+".type", a.Type, wantAccounts[i].typ)
		cashflowOracleEq(t, p+".subtype", a.Subtype, "")
		cashflowOracleEq(t, p+".history_complete_at", a.HistoryCompleteAt, cashflowOracleStampFirst)
		cashflowOracleEq(t, p+".history_first_complete_at", a.HistoryFirstCompleteAt, cashflowOracleStampFirst)
		cashflowOracleEq(t, p+".has_transactions", a.HasTransactions, true)
	}

	cashflowOracleEq(t, "invested_unreliable", s.InvestedUnreliable, false)
}

// The summary must pass conservation over the same loaded rows it reports on.
func TestCashflowOracleSummaryConservationHolds(t *testing.T) {
	svc := cashflowOracleSummarySeed(t)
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
