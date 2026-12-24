package services

import (
	"context"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. The reconciliation runs on a fixed clock that is not a month end: today is
// 2026-12-18, so the current month has rows after the cut on both sides.

const (
	invListClock       = "2026-12-18T12:00:00Z"
	invListHistoryFrom = "2026-01-01T00:00:00Z"
	invListInvestCat   = "fake-cat-inv-list"
	invListSpendCat    = "fake-cat-inv-spend"
	invListSpendOwner  = "Groceries"
	invListMarker      = "reserva"
	invListPage        = 2
	invListMonthOffSQL = `INSERT INTO transaction_overrides(transaction_id, category, updated_at, month_offset) VALUES(?, '', '2026-12-01T00:00:00Z', ?)`
	invListKindSQL     = `INSERT INTO transaction_overrides(transaction_id, category, updated_at, kind, move_type) VALUES(?, '', '2026-12-01T00:00:00Z', 'move', 'investment')`
)

// invListService builds the fixture: both directions in three full months and the current
// month, a liquidity pair, a row moved into September from October, an overridden spending
// row, a committed row, and in December a POSTED row in each direction dated after today.
func invListService(t *testing.T) *Service {
	t.Helper()
	svc := newTestServiceWithConfig(t, config.Config{
		DefaultUserID: 1,
		PluggyItemIDs: []string{cashflowLoadItem},
		Cashflow:      config.CashflowConfig{LiquidityMarkers: []string{invListMarker}},
	})
	clock, err := time.Parse(time.RFC3339, invListClock)
	if err != nil {
		t.Fatalf("parse clock: %v", err)
	}
	txWindowClock(svc, clock)
	cashflowLoadAccount(t, svc, cashflowLoadBankID, cashflowLoadItem, accountTypeBank, "", invListHistoryFrom, invListHistoryFrom)
	cfSumMapCategory(t, svc, invListInvestCat, classInvestmentMove, "")
	cfSumMapCategory(t, svc, invListSpendCat, classSpending, invListSpendOwner)

	rows := []struct {
		id, date, status, category, desc string
		amount                           float64
	}{
		{id: "fake-inv-09a", date: "2026-09-01", status: txStatusPosted, category: invListInvestCat, amount: -1000.00},
		{id: "fake-inv-09b", date: "2026-09-20", status: txStatusPosted, category: invListInvestCat, amount: -250.50},
		{id: "fake-inv-out-09", date: "2026-09-12", status: txStatusPosted, category: invListInvestCat, amount: 400.00},
		{id: "fake-liq-09", date: "2026-09-14", status: txStatusPosted, category: invListInvestCat, desc: invListMarker + " emergencia", amount: -300.00},
		{id: "fake-moved-10-09", date: "2026-10-01", status: txStatusPosted, category: invListInvestCat, amount: -600.00},
		{id: "fake-inv-10", date: "2026-10-07", status: txStatusPosted, category: invListInvestCat, amount: -800.00},
		{id: "fake-inv-out-10a", date: "2026-10-10", status: txStatusPosted, category: invListInvestCat, amount: 150.25},
		{id: "fake-inv-out-10b", date: "2026-10-11", status: txStatusPosted, category: invListInvestCat, amount: 50.00},
		{id: "fake-over-10", date: "2026-10-15", status: txStatusPosted, category: invListSpendCat, amount: -90.00},
		{id: "fake-liq-out-10", date: "2026-10-16", status: txStatusPosted, category: invListInvestCat, desc: invListMarker, amount: 70.00},
		{id: "fake-inv-11", date: "2026-11-03", status: txStatusPosted, category: invListInvestCat, amount: -1234.56},
		{id: "fake-inv-out-11", date: "2026-11-25", status: txStatusPosted, category: invListInvestCat, amount: 999.99},
		{id: "fake-inv-12a", date: "2026-12-02", status: txStatusPosted, category: invListInvestCat, amount: -500.00},
		{id: "fake-inv-out-12a", date: "2026-12-10", status: txStatusPosted, category: invListInvestCat, amount: 100.00},
		{id: "fake-inv-12-after", date: "2026-12-25", status: txStatusPosted, category: invListInvestCat, amount: -300.00},
		{id: "fake-inv-out-12-after", date: "2026-12-28", status: txStatusPosted, category: invListInvestCat, amount: 200.00},
		{id: "fake-committed-12", date: "2026-12-30", status: txStatusPending, category: invListInvestCat, amount: -700.00},
		{id: "fake-inv-12-day18", date: "2026-12-18", status: txStatusPosted, category: invListInvestCat, amount: -200.00},
		{id: "fake-committed-moved-12", date: "2027-01-05", status: txStatusPending, category: invListInvestCat, amount: -400.00},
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
		}, "")
	}
	for _, sql := range []struct {
		query string
		args  []any
	}{
		{invListMonthOffSQL, []any{"fake-moved-10-09", -1}},
		{invListMonthOffSQL, []any{"fake-committed-moved-12", -1}},
		{invListKindSQL, []any{"fake-over-10"}},
	} {
		if _, err := svc.DB.ExecContext(context.Background(), sql.query, sql.args...); err != nil {
			t.Fatalf("seed override: %v", err)
		}
	}
	return svc
}

// invListWant is the hand-written figure for one month. In and out are the cash effect on
// the owner in centavos: a put in is negative, a taken out positive.
type invListWant struct {
	inCents, outCents int64
	applied, redeemed int64
	net               int64
	throughDay        int
	inRows, outRows   int
}

var invListExpected = map[string]invListWant{
	"2026-09": {inCents: -(100000 + 25050 + 60000), outCents: 40000, applied: 185050, redeemed: 40000, net: 145050, inRows: 3, outRows: 1},
	"2026-10": {inCents: -(80000 + 9000), outCents: 15025 + 5000, applied: 89000, redeemed: 20025, net: 68975, inRows: 2, outRows: 2},
	"2026-11": {inCents: -123456, outCents: 99999, applied: 123456, redeemed: 99999, net: 23457, inRows: 1, outRows: 1},
	"2026-12": {inCents: -70000, outCents: 10000, applied: 70000, redeemed: 10000, net: 60000, throughDay: 18, inRows: 2, outRows: 1},
}

// invListListAll pages through one month's rows of one direction at invListPage rows a page.
func invListListAll(t *testing.T, svc *Service, month, sub string, throughDay int) []models.CashflowTransaction {
	t.Helper()
	var out []models.CashflowTransaction
	for page := 1; ; page++ {
		p, err := svc.CashflowTransactions(context.Background(), CashflowTransactionFilter{
			Month: month, Sub: sub, ThroughDay: throughDay, Page: page, PageSize: invListPage,
		})
		if err != nil {
			t.Fatalf("CashflowTransactions %s %s page %d: %v", month, sub, page, err)
		}
		out = append(out, p.Items...)
		if len(p.Items) == 0 || page*invListPage >= p.Total {
			if len(out) != p.Total {
				t.Fatalf("%s %s: listed %d rows over pages, total says %d", month, sub, len(out), p.Total)
			}
			return out
		}
	}
}

func invListSum(rows []models.CashflowTransaction) int64 {
	var sum int64
	for _, r := range rows {
		sum += r.Cents
	}
	return sum
}

// TestCashflowInvestedListReconciles checks, for the current month through today and every
// full month, that the paged put in and taken out rows match the summary's totals in centavos.
func TestCashflowInvestedListReconciles(t *testing.T) {
	svc := invListService(t)
	summary := cfSumMust(t, svc)

	checkMonth := func(month string, want invListWant, applied, redeemed, net int64) {
		t.Helper()
		in := invListListAll(t, svc, month, "investment_in", want.throughDay)
		out := invListListAll(t, svc, month, "investment_out", want.throughDay)
		if len(in) != want.inRows || len(out) != want.outRows {
			t.Fatalf("%s: rows in=%d out=%d, want %d and %d", month, len(in), len(out), want.inRows, want.outRows)
		}
		sumIn, sumOut := invListSum(in), invListSum(out)
		if sumIn != want.inCents || sumOut != want.outCents {
			t.Fatalf("%s: listed cents in=%d out=%d, want %d and %d", month, sumIn, sumOut, want.inCents, want.outCents)
		}
		if -sumIn != applied || sumOut != redeemed {
			t.Fatalf("%s: listed put in %d and taken out %d, summary applied %d and redeemed %d", month, -sumIn, sumOut, applied, redeemed)
		}
		if -sumIn-sumOut != net {
			t.Fatalf("%s: listed net %d, summary invested net %d", month, -sumIn-sumOut, net)
		}
		if applied != want.applied || redeemed != want.redeemed || net != want.net {
			t.Fatalf("%s: summary applied=%d redeemed=%d net=%d, hand-written %d %d %d", month, applied, redeemed, net, want.applied, want.redeemed, want.net)
		}
	}

	t.Run("current month through today", func(t *testing.T) {
		want := invListExpected["2026-12"]
		checkMonth("2026-12", want,
			summary.ThisMonth.InvestedAppliedCents, summary.ThisMonth.InvestedRedeemedCents, summary.ThisMonth.InvestedNet.CurrentCents)
	})

	seen := map[string]bool{}
	for _, m := range summary.Outputs.Months {
		want, ok := invListExpected[m.Month]
		if !ok || want.throughDay != 0 {
			continue
		}
		seen[m.Month] = true
		t.Run(m.Month, func(t *testing.T) {
			checkMonth(m.Month, want, m.InvestedAppliedCents, m.InvestedRedeemedCents, m.InvestedNetCents)
		})
	}
	for month, want := range invListExpected {
		if want.throughDay == 0 && !seen[month] {
			t.Fatalf("summary has no full month %s", month)
		}
	}
}
