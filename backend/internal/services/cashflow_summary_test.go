package services

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Descriptions come from testfixture.Description.

const (
	cfSumNowClock       = "2026-12-21T12:00:00Z"
	cfSumCurrent        = "2026-12"
	cfSumGroceries      = "fake-cat-groceries"
	cfSumTransport      = "fake-cat-transport"
	cfSumFirstDone      = "2026-01-01T00:00:00Z"
	cfSumCommitDue      = "2026-12-30"
	cfSumCommitNext     = "2027-01-10"
	cfSumCategoryMapSQL = `INSERT INTO cashflow_category_map(pluggy_category_id, class, owner_category) VALUES
		(?, 'spending', 'Groceries'), (?, 'spending', 'Transport')`
)

var cfSumFullMonths = []string{"2026-09", "2026-10", "2026-11"}

func cfSumService(t *testing.T) *Service {
	t.Helper()
	svc := newTestServiceWithConfig(t, config.Config{
		DefaultUserID: 1,
		PluggyItemIDs: []string{cashflowLoadItem},
	})
	clock, err := time.Parse(time.RFC3339, cfSumNowClock)
	if err != nil {
		t.Fatalf("parse clock: %v", err)
	}
	txWindowClock(svc, clock)
	return svc
}

// cfSumFixture has a bank account with full history from September 2026, a salary
// and two spending categories in each full month, and two future pending rows.
func cfSumFixture(t *testing.T) *Service {
	t.Helper()
	svc := cfSumService(t)
	cashflowLoadAccount(t, svc, cashflowLoadBankID, cashflowLoadItem, "BANK", "", cfSumFirstDone, cfSumFirstDone)
	if _, err := svc.DB.ExecContext(context.Background(), cfSumCategoryMapSQL, cfSumGroceries, cfSumTransport); err != nil {
		t.Fatalf("seed category map: %v", err)
	}
	type fixtureRow struct {
		id, date, status, source, category string
		amount                             float64
	}
	rows := []fixtureRow{
		{"fake-sal-09", "2026-09-01", txStatusPosted, sourceSalary, "", 3000},
		{"fake-sal-10", "2026-10-01", txStatusPosted, sourceSalary, "", 3000},
		{"fake-sal-11", "2026-11-01", txStatusPosted, sourceSalary, "", 3000},
		{"fake-gro-09", "2026-09-10", txStatusPosted, "", cfSumGroceries, -100},
		{"fake-tra-09", "2026-09-20", txStatusPosted, "", cfSumTransport, -50},
		{"fake-gro-10", "2026-10-10", txStatusPosted, "", cfSumGroceries, -200},
		{"fake-tra-10", "2026-10-20", txStatusPosted, "", cfSumTransport, -30},
		{"fake-gro-11", "2026-11-10", txStatusPosted, "", cfSumGroceries, -90},
		{"fake-tra-11", "2026-11-20", txStatusPosted, "", cfSumTransport, -60},
		{"fake-pend-due", cfSumCommitDue, txStatusPending, "", cfSumGroceries, -40},
		{"fake-pend-next", cfSumCommitNext, txStatusPending, "", cfSumGroceries, -25},
	}
	for _, r := range rows {
		typ := txTypeDebit
		if r.amount > 0 {
			typ = txTypeCredit
		}
		cashflowLoadTx(t, svc, testfixture.Row{
			ID: r.id, AccountID: cashflowLoadBankID, Date: r.date,
			Description: testfixture.Description(r.id), Amount: r.amount, Type: typ, Status: r.status,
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

func TestCashflowSummaryFullMonthValues(t *testing.T) {
	s := cfSumMust(t, cfSumFixture(t))
	sep := cfSumMonth(t, s, "2026-09")
	if sep.IncomeCents != 300000 || sep.SalaryCents != 300000 || sep.SpendingCents != 15000 || sep.SurplusCents != 285000 {
		t.Errorf("2026-09 = income %d salary %d spending %d surplus %d", sep.IncomeCents, sep.SalaryCents, sep.SpendingCents, sep.SurplusCents)
	}
	if sep.SavingsRate == nil || *sep.SavingsRate != 0.95 {
		t.Errorf("2026-09 savings_rate = %v, want 0.95", sep.SavingsRate)
	}
	if jan := cfSumMonth(t, s, "2026-01"); jan.SavingsRate != nil {
		t.Errorf("2026-01 savings_rate = %v, want null without income", *jan.SavingsRate)
	}
	jan := cfSumMonth(t, s, "2026-01")
	if jan.Full || jan.AccountsCovered != 0 || jan.IncomeCents != 0 || jan.SpendingCents != 0 || jan.SurplusCents != 0 {
		t.Errorf("2026-01 should be empty and not full: %+v", jan)
	}
	review := s.MonthReview["2026-09"]
	if review.SavingsRate == nil || *review.SavingsRate != 0.95 {
		t.Errorf("2026-09 review savings_rate = %v, want 0.95", review.SavingsRate)
	}
	if review.InvestedPctOfSurplus == nil || *review.InvestedPctOfSurplus != 0 {
		t.Errorf("2026-09 invested_pct_of_surplus = %v, want 0", review.InvestedPctOfSurplus)
	}
	if review.SavingsRate6m == nil || *review.SavingsRate6m != 0.95 {
		t.Errorf("2026-09 savings_rate_6m = %v, want 0.95", review.SavingsRate6m)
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
		if c.Category == "Groceries" && c.AverageCents != 13000 {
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
