package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Descriptions come from testfixture.Description.

const (
	cfSumNowClock      = "2026-12-21T12:00:00Z"
	cfSumCurrent       = "2026-12"
	cfSumFirstDone     = "2026-01-01T00:00:00Z"
	cfSumGroceriesCat  = "fake-cat-groceries"
	cfSumGroceries     = "Groceries"
	cfSumTransportCat  = "fake-cat-transport"
	cfSumTransport     = "Transport"
	cfSumInvestCat     = "fake-cat-invest"
	cfSumInvtIncomeCat = "fake-cat-invtinc"
	cfSumLiquidityTag  = "reserva"
	cfSumLiquidityDesc = "Reserva emergencia"
	cfSumInvestDesc    = "Aplicacao CDB"
	cfSumCommitDue     = "2026-12-30"
	cfSumCommitNext    = "2027-01-10"
	cfSumMapSQL        = `INSERT INTO cashflow_category_map(pluggy_category_id, class, owner_category) VALUES (?, ?, ?)`
)

func cfSumService(t *testing.T) *Service {
	t.Helper()
	svc := newTestServiceWithConfig(t, config.Config{
		DefaultUserID: 1,
		PluggyItemIDs: []string{cashflowLoadItem},
		Cashflow:      config.CashflowConfig{LiquidityMarkers: []string{cfSumLiquidityTag}},
	})
	clock, err := time.Parse(time.RFC3339, cfSumNowClock)
	if err != nil {
		t.Fatalf("parse clock: %v", err)
	}
	txWindowClock(svc, clock)
	return svc
}

// cfSumRow is one fixture transaction. An empty desc uses the id as the description;
// an empty source leaves source_class unset.
type cfSumRow struct {
	id, date, status, source, category, desc string
	amount                                   float64
}

func cfSumTxType(amount float64) string {
	if amount > 0 {
		return txTypeCredit
	}
	return txTypeDebit
}

func cfSumMapCategory(t *testing.T, svc *Service, id, class, owner string) {
	t.Helper()
	if _, err := svc.DB.ExecContext(context.Background(), cfSumMapSQL, id, class, owner); err != nil {
		t.Fatalf("seed category %s: %v", id, err)
	}
}

// cfSumFixture: a bank account with full history from September 2026. Each full month has
// a salary and two spending categories. October also has an RSU credit, an other-income
// credit, an investment application, a liquidity application and redemption, and an
// investment income credit. The current month has one spending row and two future pending rows.
func cfSumFixture(t *testing.T) *Service {
	t.Helper()
	svc := cfSumService(t)
	cashflowLoadAccount(t, svc, cashflowLoadBankID, cashflowLoadItem, accountTypeBank, "", cfSumFirstDone, cfSumFirstDone)
	cfSumMapCategory(t, svc, cfSumGroceriesCat, classSpending, cfSumGroceries)
	cfSumMapCategory(t, svc, cfSumTransportCat, classSpending, cfSumTransport)
	cfSumMapCategory(t, svc, cfSumInvestCat, classInvestmentMove, "")
	cfSumMapCategory(t, svc, cfSumInvtIncomeCat, classInvestmentIncome, "")
	rows := []cfSumRow{
		{id: "fake-sal-09", date: "2026-09-01", status: txStatusPosted, source: sourceSalary, amount: 3000},
		{id: "fake-sal-10", date: "2026-10-01", status: txStatusPosted, source: sourceSalary, amount: 3000},
		{id: "fake-sal-11", date: "2026-11-01", status: txStatusPosted, source: sourceSalary, amount: 3000},
		{id: "fake-gro-09", date: "2026-09-10", status: txStatusPosted, category: cfSumGroceriesCat, amount: -100},
		{id: "fake-tra-09", date: "2026-09-20", status: txStatusPosted, category: cfSumTransportCat, amount: -50},
		{id: "fake-rsu-10", date: "2026-10-05", status: txStatusPosted, source: sourceRSU, amount: 500},
		{id: "fake-oth-10", date: "2026-10-06", status: txStatusPosted, source: sourceOtherIncome, amount: 200},
		{id: "fake-gro-10", date: "2026-10-10", status: txStatusPosted, category: cfSumGroceriesCat, amount: -200},
		{id: "fake-tra-10", date: "2026-10-20", status: txStatusPosted, category: cfSumTransportCat, amount: -30},
		{id: "fake-inv-10", date: "2026-10-07", status: txStatusPosted, category: cfSumInvestCat, desc: cfSumInvestDesc, amount: -400},
		{id: "fake-liq-in-10", date: "2026-10-08", status: txStatusPosted, category: cfSumInvestCat, desc: cfSumLiquidityDesc, amount: -300},
		{id: "fake-liq-out-10", date: "2026-10-09", status: txStatusPosted, category: cfSumInvestCat, desc: cfSumLiquidityDesc, amount: 100},
		{id: "fake-invinc-10", date: "2026-10-10", status: txStatusPosted, category: cfSumInvtIncomeCat, amount: 25},
		{id: "fake-gro-11", date: "2026-11-10", status: txStatusPosted, category: cfSumGroceriesCat, amount: -90},
		{id: "fake-tra-11", date: "2026-11-20", status: txStatusPosted, category: cfSumTransportCat, amount: -60},
		{id: "fake-gro-12", date: "2026-12-05", status: txStatusPosted, category: cfSumGroceriesCat, amount: -50},
		{id: "fake-pend-due", date: cfSumCommitDue, status: txStatusPending, category: cfSumGroceriesCat, amount: -40},
		{id: "fake-pend-next", date: cfSumCommitNext, status: txStatusPending, category: cfSumGroceriesCat, amount: -25},
	}
	for _, r := range rows {
		desc := r.desc
		if desc == "" {
			desc = r.id
		}
		cashflowLoadTx(t, svc, testfixture.Row{
			ID: r.id, AccountID: cashflowLoadBankID, Date: r.date,
			Description: testfixture.Description(desc), Amount: r.amount, Type: cfSumTxType(r.amount), Status: r.status,
			PluggyCategoryID: r.category,
		}, r.source)
	}
	return svc
}

func cfSumMust(t *testing.T, svc *Service) models.CashflowSummary {
	t.Helper()
	s, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	return s
}

func cfSumMonth(t *testing.T, s models.CashflowSummary, month string) models.CashflowMonth {
	t.Helper()
	for _, m := range s.Months {
		if m.Month == month {
			return m
		}
	}
	t.Fatalf("no months entry for %s", month)
	return models.CashflowMonth{}
}

var cfSumFullMonths = []string{"2026-09", "2026-10", "2026-11"}

func TestCashflowSummaryMonthsWindow(t *testing.T) {
	s := cfSumMust(t, cfSumFixture(t))
	if len(s.Months) != 12 {
		t.Fatalf("len(Months) = %d, want 12", len(s.Months))
	}
	last := s.Months[len(s.Months)-1]
	if last.Month != cfSumCurrent || !last.Current {
		t.Errorf("last month = %q current %v, want %q current true", last.Month, last.Current, cfSumCurrent)
	}
	for i := 1; i < len(s.Months); i++ {
		if s.Months[i-1].Month >= s.Months[i].Month {
			t.Errorf("months not ascending at %d: %q then %q", i, s.Months[i-1].Month, s.Months[i].Month)
		}
		if s.Months[i-1].Current {
			t.Errorf("month %q marked current", s.Months[i-1].Month)
		}
	}
	for _, m := range s.Months {
		want := slices.Contains(cfSumFullMonths, m.Month)
		if m.Full != want {
			t.Errorf("month %s full = %v, want %v", m.Month, m.Full, want)
		}
	}
}

func TestCashflowSummaryMonthReviewKeys(t *testing.T) {
	s := cfSumMust(t, cfSumFixture(t))
	var got []string
	for k := range s.MonthReview {
		got = append(got, k)
	}
	slices.Sort(got)
	if !slices.Equal(got, cfSumFullMonths) {
		t.Errorf("month_review keys = %v, want %v", got, cfSumFullMonths)
	}
}

func TestCashflowSummarySplitIdentity(t *testing.T) {
	s := cfSumMust(t, cfSumFixture(t))
	for _, m := range s.Months {
		if got := m.InvestedNetCents + m.IntoLiquidityNetCents + m.LeftInAccountsCents; got != m.SurplusCents {
			t.Errorf("months %s: invested+liquidity+left = %d, surplus = %d", m.Month, got, m.SurplusCents)
		}
	}
	for _, o := range s.Outputs.Months {
		if got := o.InvestedNetCents + o.IntoLiquidityNetCents + o.LeftInAccountsCents; got != o.SurplusCents {
			t.Errorf("outputs %s: invested+liquidity+left = %d, surplus = %d", o.Month, got, o.SurplusCents)
		}
	}
	for month, r := range s.MonthReview {
		sp := r.Split
		if got := sp.InvestedNetCents + sp.IntoLiquidityNetCents + sp.LeftInAccountsCents; got != sp.SurplusCents || sp.SurplusCents != r.SurplusCents {
			t.Errorf("month_review %s split identity broken: %+v", month, sp)
		}
	}
}

func TestCashflowSummaryCategoriesMatchSpending(t *testing.T) {
	s := cfSumMust(t, cfSumFixture(t))
	if !slices.Equal(s.Categories.Months, cfSumFullMonths) {
		t.Errorf("categories months = %v, want %v", s.Categories.Months, cfSumFullMonths)
	}
	for _, month := range cfSumFullMonths {
		var sum int64
		for _, c := range s.Categories.Categories {
			for _, m := range c.Months {
				if m.Month == month {
					sum += m.Cents
				}
			}
		}
		if want := cfSumMonth(t, s, month).SpendingCents; sum != want {
			t.Errorf("month %s: category sum = %d, spending_cents = %d", month, sum, want)
		}
	}
}

// October by hand: income 3000 + 500 RSU + 200 other = 3700.00; spending 200 + 30 = 230.00;
// surplus 3700 - 230 = 3470.00. Invested applied 400.00; liquidity applied 300.00, redeemed
// 100.00, net 200.00; left 3470 - 400 - 200 = 2870.00; investment income 25.00.
func TestCashflowSummaryOctoberExactValues(t *testing.T) {
	s := cfSumMust(t, cfSumFixture(t))
	oct := cfSumMonth(t, s, "2026-10")
	wantRate := float64(347000) / float64(370000)
	if oct.SavingsRate == nil || *oct.SavingsRate != wantRate {
		t.Errorf("2026-10 savings_rate = %v, want %v", oct.SavingsRate, wantRate)
	}
	oct.SavingsRate = nil
	wantMonth := models.CashflowMonth{
		Month: "2026-10", Full: true, AccountsCovered: 1, AccountsInScope: 1,
		IncomeCents: 370000, SalaryCents: 300000, RSUCents: 50000, OtherIncomeCents: 20000,
		SpendingCents: 23000, SurplusCents: 347000,
		InvestedNetCents: 40000, IntoLiquidityNetCents: 20000, LeftInAccountsCents: 287000,
		InvestmentIncomeCents: 2500,
	}
	if oct != wantMonth {
		t.Errorf("2026-10 months entry = %+v\nwant %+v", oct, wantMonth)
	}

	review := s.MonthReview["2026-10"]
	wantPct := float64(40000) * 100 / float64(347000)
	if review.InvestedPctOfSurplus == nil || *review.InvestedPctOfSurplus != wantPct {
		t.Errorf("invested_pct_of_surplus = %v, want %v", review.InvestedPctOfSurplus, wantPct)
	}
	if review.SurplusCents != 347000 || review.InvestedNetCents != 40000 || review.InvestmentIncomeCents != 2500 {
		t.Errorf("review totals = %+v", review)
	}
	wantIncome := models.CashflowIncomeLines{SalaryCents: 300000, RSUCents: 50000, OtherIncomeCents: 20000, TotalCents: 370000}
	if review.Income != wantIncome {
		t.Errorf("review income = %+v, want %+v", review.Income, wantIncome)
	}
	wantSplit := models.CashflowMonthSplit{InvestedNetCents: 40000, IntoLiquidityNetCents: 20000, LeftInAccountsCents: 287000, SurplusCents: 347000}
	if review.Split != wantSplit {
		t.Errorf("review split = %+v, want %+v", review.Split, wantSplit)
	}

	var out models.CashflowOutputMonth
	for _, o := range s.Outputs.Months {
		if o.Month == "2026-10" {
			out = o
		}
	}
	wantOut := models.CashflowOutputMonth{
		Month: "2026-10", SurplusCents: 347000,
		InvestedNetCents: 40000, InvestedAppliedCents: 40000, InvestedRedeemedCents: 0,
		IntoLiquidityNetCents: 20000, IntoLiquidityAppliedCents: 30000, IntoLiquidityRedeemedCents: 10000,
		LeftInAccountsCents: 287000,
	}
	if out != wantOut {
		t.Errorf("outputs 2026-10 = %+v\nwant %+v", out, wantOut)
	}
}

// Full months are September, October and November. Income per month: 3000, 3700, 3000.
// Surplus per month: 2850, 3470, 2850. Over the three months to November: 9170 / 9700.
// Over the two to October: 6320 / 6700.
func TestCashflowSummarySavingsRate6mOverSeveralFullMonths(t *testing.T) {
	s := cfSumMust(t, cfSumFixture(t))
	if got, want := s.MonthReview["2026-11"].SavingsRate6m, ptrFloat(float64(917000)/float64(970000)); got == nil || *got != *want {
		t.Errorf("2026-11 savings_rate_6m = %v, want %v", got, *want)
	}
	if got, want := s.MonthReview["2026-10"].SavingsRate6m, ptrFloat(float64(632000)/float64(670000)); got == nil || *got != *want {
		t.Errorf("2026-10 savings_rate_6m = %v, want %v", got, *want)
	}
}

func ptrFloat(v float64) *float64 { return &v }

func TestCashflowSummaryThisMonth(t *testing.T) {
	s := cfSumMust(t, cfSumFixture(t))
	tm := s.ThisMonth
	if tm.Day != 21 || tm.Month != cfSumCurrent || tm.MonthsUsed != 3 {
		t.Fatalf("this_month header = day %d month %q months_used %d", tm.Day, tm.Month, tm.MonthsUsed)
	}
	// Spending through day 21 of each full month: 150, 230, 150 (in whole reais) -> usual 176.67.
	if tm.Spending.CurrentCents != 5000 || tm.Spending.UsualCents == nil || *tm.Spending.UsualCents != 17667 {
		t.Errorf("spending card = %+v", tm.Spending)
	}
	if tm.Spending.Delta.Flag != "good" || tm.Spending.Delta.Pct == nil || *tm.Spending.Delta.Pct != float64(5000-17667)*100/float64(17667) {
		t.Errorf("spending delta = %+v", tm.Spending.Delta)
	}
	// Income through day 21: 3000, 3700, 3000 -> usual 3233.33 with nothing received yet this month.
	if tm.Income.CurrentCents != 0 || tm.Income.UsualCents == nil || *tm.Income.UsualCents != 323333 || tm.Income.Delta.Flag != "bad" {
		t.Errorf("income card = %+v", tm.Income)
	}
	var groceries *models.CashflowThisMonthCategory
	for i := range tm.Categories {
		if tm.Categories[i].Category == cfSumGroceries {
			groceries = &tm.Categories[i]
		}
	}
	if groceries == nil {
		t.Fatalf("this_month has no %s category: %+v", cfSumGroceries, tm.Categories)
	}
	// Groceries usual: (100 + 200 + 90) / 3 = 130.00.
	if groceries.CurrentCents != 5000 || groceries.UsualCents == nil || *groceries.UsualCents != 13000 || groceries.Delta.Flag != "good" {
		t.Errorf("groceries this_month = %+v", *groceries)
	}
}

func TestCashflowSummaryAverageAndMonthsUsed(t *testing.T) {
	s := cfSumMust(t, cfSumFixture(t))
	if s.Outputs.MonthsUsed != 3 || s.Categories.MonthsUsed != 3 {
		t.Errorf("months_used = outputs %d categories %d, want 3", s.Outputs.MonthsUsed, s.Categories.MonthsUsed)
	}
	// (15000 + 23000 + 15000) / 3 = 17666.67, which rounds half away from zero to 17667.
	if s.Outputs.AverageMonthlySpendingCents == nil || *s.Outputs.AverageMonthlySpendingCents != 17667 {
		t.Errorf("average_monthly_spending_cents = %v, want 17667", s.Outputs.AverageMonthlySpendingCents)
	}
	for _, c := range s.Categories.Categories {
		if c.Category == cfSumGroceries && c.AverageCents != 13000 {
			t.Errorf("Groceries average = %d, want 13000", c.AverageCents)
		}
	}
}

func TestCashflowSummaryCommitted(t *testing.T) {
	s := cfSumMust(t, cfSumFixture(t))
	if s.Committed.DueNow == nil {
		t.Fatal("due_now is nil, want the current-month pending row")
	}
	if due := s.Committed.DueNow; due.Month != cfSumCurrent || due.Cents != 4000 || due.Count != 1 || len(due.Rows) != 1 {
		t.Errorf("due_now = %+v", due)
	}
	if len(s.Committed.Months) != 1 {
		t.Fatalf("committed months = %d, want 1", len(s.Committed.Months))
	}
	next := s.Committed.Months[0]
	if next.Month != "2027-01" || next.Cents != 2500 || next.Count != 1 {
		t.Errorf("later committed month = %+v", next)
	}
	if s.Committed.TotalCents != 6500 {
		t.Errorf("committed total = %d, want 6500", s.Committed.TotalCents)
	}
}

func TestCashflowSummaryJSONShape(t *testing.T) {
	s := cfSumMust(t, cfSumFixture(t))
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal summary: %v", err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatalf("unmarshal summary: %v", err)
	}
	for _, k := range []string{"this_month", "months", "month_review", "categories", "committed", "outputs"} {
		if _, ok := top[k]; !ok {
			t.Errorf("summary JSON lacks key %q", k)
		}
	}
	var outputs map[string]json.RawMessage
	if err := json.Unmarshal(top["outputs"], &outputs); err != nil {
		t.Fatalf("unmarshal outputs: %v", err)
	}
	for _, k := range []string{"liquidity_balance_cents", "reserve_setting_cents", "emergency_reserve_cents", "reserve_coverage_months"} {
		v, ok := outputs[k]
		if !ok {
			t.Errorf("outputs lacks key %q", k)
			continue
		}
		if string(v) != "null" {
			t.Errorf("outputs %q = %s, want null", k, v)
		}
	}
}

func TestCashflowSummaryNoAccountsIsEmptyWindow(t *testing.T) {
	svc := cfSumService(t)
	s := cfSumMust(t, svc)
	if len(s.Months) != 12 || s.Months[11].Month != cfSumCurrent {
		t.Fatalf("months = %d entries ending %q, want 12 ending %q", len(s.Months), s.Months[len(s.Months)-1].Month, cfSumCurrent)
	}
	if len(s.MonthReview) != 0 || s.Outputs.MonthsUsed != 0 || s.Outputs.AverageMonthlySpendingCents != nil || s.Committed.DueNow != nil {
		t.Errorf("empty scope should have no full months, average or due_now: %+v", s.Outputs)
	}
}

func TestCashflowSummaryGateFailsWithFixedText(t *testing.T) {
	svc := cfSumFixture(t)
	d := cashflowLoadMust(t, svc)
	rows := d.classifyAll()
	raw, err := svc.cashflowRawSums(context.Background())
	if err != nil {
		t.Fatalf("cashflowRawSums: %v", err)
	}
	if err := cashflowSummaryGate(rows, raw); err != nil {
		t.Fatalf("gate on consistent data: %v", err)
	}

	tampered := slices.Clone(rows[1:])
	err = cashflowSummaryGate(tampered, raw)
	if !errors.Is(err, errCashflowSummaryUnavailable) {
		t.Fatalf("gate error = %v, want errCashflowSummaryUnavailable", err)
	}
	if err.Error() != cashflowSummaryUnavailableMsg {
		t.Errorf("gate error text = %q, want %q", err.Error(), cashflowSummaryUnavailableMsg)
	}
}

// Pure assembly with a partial month inside the history. July starts on the 15th, so it is
// not full and its income must stay out of every window. The window for September is the
// last six full months: March, April, May, June, August, September.
func TestCashflowSummarySavingsRate6mSkipsPartialMonth(t *testing.T) {
	d := cashflowData{Today: "2026-12-21", Accounts: []cashflowAccount{
		{ID: "a", FirstDate: "2026-01-01", HistoryFirstCompleteAt: cfSumFirstDone, TxCount: 1},
		{ID: "b", FirstDate: "2026-07-15", HistoryFirstCompleteAt: cfSumFirstDone, TxCount: 1},
	}}
	var rows []cashflowClassified
	for m := 1; m <= 9; m++ {
		month := fmt.Sprintf("2026-%02d", m)
		income := int64(100000)
		if m == 7 {
			income = 999999
		}
		rows = append(rows,
			cfSumPureRow(bucketIncome, month, "Salary", income),
			cfSumPureRow(bucketSpending, month, cfSumGroceries, -int64(m)*10000),
		)
	}
	s := assembleCashflowSummary(d, rows)
	if _, ok := s.MonthReview["2026-07"]; ok {
		t.Fatal("July is partial and must not be in month_review")
	}
	tests := []struct {
		month string
		want  float64
	}{
		// Jan..Jun: surplus 600000 - 210000 over income 600000.
		{"2026-06", float64(390000) / float64(600000)},
		// Feb..Jun plus August: surplus 600000 - 280000.
		{"2026-08", float64(320000) / float64(600000)},
		// Mar..Jun plus August and September: surplus 600000 - 350000.
		{"2026-09", float64(250000) / float64(600000)},
	}
	for _, tt := range tests {
		got := s.MonthReview[tt.month].SavingsRate6m
		if got == nil || *got != tt.want {
			t.Errorf("%s savings_rate_6m = %v, want %v", tt.month, got, tt.want)
		}
	}
}

func cfSumPureRow(bucket cashflowBucket, month, category string, cents int64) cashflowClassified {
	return cashflowClassified{Result: cashflowResult{
		Bucket: bucket, Category: category, Cents: cents,
		EffectiveMonth: month, EffectiveDate: month + "-01",
	}}
}
