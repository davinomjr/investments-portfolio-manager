package services

import (
	"context"
	"fmt"

	"investments-portfolio-manager/backend/internal/models"
)

const (
	cashflowRealDataPass         = "PASS"
	cashflowRealDataFail         = "FAIL"
	cashflowRealDataOverallLabel = "overall"
)

// cashflowRealDataResult holds only counts, so the report can never print amounts, ids or names.
type cashflowRealDataResult struct {
	Accounts, InScopeRows, ClassifiedRows, AccountMonthsChecked, ConservationMismatches, MonthsChecked, SplitFailures, CategoryTotalFailures int
	SummaryFailed                                                                                                                            bool
}

// cashflowRealDataInScopeSQL counts transactions of in-scope accounts with its own query,
// so the row check does not reuse the loader's slice.
const cashflowRealDataInScopeSQL = `SELECT COUNT(*) FROM transactions t
		JOIN accounts a ON a.id = t.account_id
		WHERE a.item_id IN (%s)`

func (s *Service) cashflowRealDataInScopeRows(ctx context.Context) (int, error) {
	items := s.Config.PluggyItemIDs
	if len(items) == 0 {
		return 0, nil
	}
	placeholders, args := cashflowInScope(items)
	var n int
	if err := s.DB.QueryRowContext(ctx, fmt.Sprintf(cashflowRealDataInScopeSQL, placeholders), args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("count in-scope rows: %w", err)
	}
	return n, nil
}

// cashflowRealDataReport runs every check against the service's database. Summary errors
// become a failed line; only load and count errors are returned, and their text is not shown.
func cashflowRealDataReport(ctx context.Context, svc *Service) (cashflowRealDataResult, error) {
	d, err := svc.loadCashflow(ctx)
	if err != nil {
		return cashflowRealDataResult{}, err
	}
	rows := d.classifyAll()
	raw, err := svc.cashflowRawSums(ctx)
	if err != nil {
		return cashflowRealDataResult{}, err
	}
	inScope, err := svc.cashflowRealDataInScopeRows(ctx)
	if err != nil {
		return cashflowRealDataResult{}, err
	}
	summary, summaryErr := svc.CashflowSummary(ctx)
	return cashflowRealDataCheck(d, rows, raw, inScope, summary, summaryErr), nil
}

// cashflowRealDataClassified counts rows whose bucket is one of the classifier's known buckets.
func cashflowRealDataClassified(rows []cashflowClassified) int {
	n := 0
	for _, r := range rows {
		if cashflowKnownBuckets[r.Result.Bucket] {
			n++
		}
	}
	return n
}

// cashflowRealDataCheck is pure so tests can plant failures in any of its inputs.
func cashflowRealDataCheck(d cashflowData, rows []cashflowClassified, raw map[cashflowAccountMonth]cashflowSum, inScopeRows int, summary models.CashflowSummary, summaryErr error) cashflowRealDataResult {
	r := cashflowRealDataResult{
		Accounts:       len(d.Accounts),
		InScopeRows:    inScopeRows,
		ClassifiedRows: cashflowRealDataClassified(rows),
		SummaryFailed:  summaryErr != nil,
	}
	r.AccountMonthsChecked, r.ConservationMismatches = cashflowRealDataConservation(rows, raw)
	r.MonthsChecked, r.SplitFailures = cashflowRealDataSplit(summary)
	r.CategoryTotalFailures = cashflowRealDataCategories(summary)
	return r
}

// cashflowRealDataConservation runs the conservation gate once per account-month, so the
// count of failing account-months comes from the same check the summary relies on.
func cashflowRealDataConservation(rows []cashflowClassified, raw map[cashflowAccountMonth]cashflowSum) (int, int) {
	groups := map[cashflowAccountMonth][]cashflowClassified{}
	for _, r := range rows {
		k := cashflowAccountMonth{AccountID: r.Input.Row.AccountID, Month: r.Result.EffectiveMonth}
		groups[k] = append(groups[k], r)
	}
	keys := make(map[cashflowAccountMonth]struct{}, len(groups)+len(raw))
	for k := range groups {
		keys[k] = struct{}{}
	}
	for k := range raw {
		keys[k] = struct{}{}
	}
	mismatches := 0
	for k := range keys {
		one := map[cashflowAccountMonth]cashflowSum{}
		if s, ok := raw[k]; ok {
			one[k] = s
		}
		if cashflowConservation(groups[k], one) != nil {
			mismatches++
		}
	}
	return len(keys), mismatches
}

// cashflowRealDataSplit checks invested + into liquidity + left in accounts == surplus
// for every month in both the window and the full-month outputs.
func cashflowRealDataSplit(s models.CashflowSummary) (int, int) {
	checked, failures := 0, 0
	for _, m := range s.Months {
		checked++
		if m.InvestedNetCents+m.IntoLiquidityNetCents+m.LeftInAccountsCents != m.SurplusCents {
			failures++
		}
	}
	for _, m := range s.Outputs.Months {
		checked++
		if m.InvestedNetCents+m.IntoLiquidityNetCents+m.LeftInAccountsCents != m.SurplusCents {
			failures++
		}
	}
	return checked, failures
}

// cashflowRealDataCategories compares each month's category total with that month's spending.
func cashflowRealDataCategories(s models.CashflowSummary) int {
	spending := make(map[string]int64, len(s.Months))
	for _, m := range s.Months {
		spending[m.Month] = m.SpendingCents
	}
	sums := map[string]int64{}
	for _, c := range s.Categories.Categories {
		for _, m := range c.Months {
			sums[m.Month] += m.Cents
		}
	}
	failures := 0
	for _, month := range s.Categories.Months {
		if sums[month] != spending[month] {
			failures++
		}
	}
	return failures
}

func (r cashflowRealDataResult) conservationOK() bool {
	return r.ConservationMismatches == 0
}

func (r cashflowRealDataResult) splitOK() bool {
	return r.SplitFailures == 0
}

func (r cashflowRealDataResult) categoriesOK() bool {
	return r.CategoryTotalFailures == 0
}

func (r cashflowRealDataResult) rowsOK() bool {
	return r.ClassifiedRows == r.InScopeRows
}

// scopeOK reports whether the scope holds at least one account and one row. An empty scope
// would otherwise pass every other check vacuously.
func (r cashflowRealDataResult) scopeOK() bool {
	return r.Accounts > 0 && r.InScopeRows > 0
}

// pass reports whether every check is PASS.
func (r cashflowRealDataResult) pass() bool {
	return r.scopeOK() && r.conservationOK() && r.rowsOK() && r.splitOK() && r.categoriesOK() && !r.SummaryFailed
}

// cashflowRealDataCount prints a count when it is non-zero and a FAIL line when it is zero.
func cashflowRealDataCount(label string, n int) string {
	if n == 0 {
		return fmt.Sprintf("%s: %s (0)", label, cashflowRealDataFail)
	}
	return fmt.Sprintf("%s: %d", label, n)
}

func cashflowRealDataVerdict(ok bool) string {
	if ok {
		return cashflowRealDataPass
	}
	return cashflowRealDataFail
}

// lines returns the report. Each template is fixed, and only integers and PASS/FAIL are filled in.
func (r cashflowRealDataResult) lines() []string {
	return []string{
		cashflowRealDataCount("accounts in scope", r.Accounts),
		cashflowRealDataCount("in-scope rows", r.InScopeRows),
		fmt.Sprintf("classified rows: %d", r.ClassifiedRows),
		fmt.Sprintf("conservation: %s (account-months checked: %d, mismatches: %d)",
			cashflowRealDataVerdict(r.conservationOK()), r.AccountMonthsChecked, r.ConservationMismatches),
		fmt.Sprintf("classified rows equal in-scope rows: %s", cashflowRealDataVerdict(r.rowsOK())),
		fmt.Sprintf("split identity: %s (months checked: %d, failures: %d)",
			cashflowRealDataVerdict(r.splitOK()), r.MonthsChecked, r.SplitFailures),
		fmt.Sprintf("category totals equal spending in the category window: %s (failures: %d)",
			cashflowRealDataVerdict(r.categoriesOK()), r.CategoryTotalFailures),
		fmt.Sprintf("summary built: %s", cashflowRealDataVerdict(!r.SummaryFailed)),
		fmt.Sprintf("%s: %s", cashflowRealDataOverallLabel, cashflowRealDataVerdict(r.pass())),
	}
}
