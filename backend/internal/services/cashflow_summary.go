package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"

	"investments-portfolio-manager/backend/internal/models"
)

const (
	// The summary always shows this many months, ending with the current one.
	cashflowSummaryWindowMonths = 12
	// The JSON value for a delta that is not coloured.
	cashflowSummaryFlagNone       = ""
	cashflowSummaryUnavailableMsg = "cash flow summary unavailable: conservation check failed"
)

// errCashflowSummaryUnavailable is returned instead of numbers that fail conservation.
// Its text carries no amounts or ids.
var errCashflowSummaryUnavailable = errors.New(cashflowSummaryUnavailableMsg)

// CashflowSummary loads, classifies and checks the cash flow, then assembles the summary.
// A conservation mismatch fails the whole call rather than showing wrong numbers.
func (s *Service) CashflowSummary(ctx context.Context) (models.CashflowSummary, error) {
	d, raw, err := s.cashflowSnapshot(ctx)
	if err != nil {
		return models.CashflowSummary{}, err
	}
	return s.summaryFrom(ctx, d, raw)
}

// summaryFrom builds the summary from one snapshot. The other loaders read on their own,
// as before.
func (s *Service) summaryFrom(ctx context.Context, d cashflowData, raw map[cashflowAccountMonth]cashflowSum) (models.CashflowSummary, error) {
	rows := d.classifyAll()
	if err := cashflowSummaryGate(rows, raw); err != nil {
		return models.CashflowSummary{}, err
	}
	status, err := s.cashflowStatus(ctx, providerState{Held: d.ProviderHeld, Active: d.ActiveItem})
	if err != nil {
		return models.CashflowSummary{}, err
	}
	snapshots, err := s.loadCashflowSnapshots(ctx)
	if err != nil {
		return models.CashflowSummary{}, err
	}
	summary := assembleCashflowSummary(d, rows)
	summary.Status = status
	cfg := s.Config.Cashflow
	summary.Liquidity = cashflowLiquidityModel(snapshots, cfg.LiquidityTickers, cfg.ReserveCents, summary.Outputs.AverageMonthlySpendingCents, d.Today)
	applyCashflowLiquidityOutputs(&summary.Outputs, summary.Liquidity, cfg.ReserveCents)
	bills, err := s.loadCashflowBills(ctx, d.billItems())
	if err != nil {
		return models.CashflowSummary{}, err
	}
	missingTickers, err := s.cashflowMissingLiquidityTickers(ctx)
	if err != nil {
		return models.CashflowSummary{}, err
	}
	summary.Warnings, summary.InvestedUnreliable = cashflowConfigWarnings(cfg, missingTickers)
	summary.Outputs.InvestedUnreliable = summary.InvestedUnreliable
	summary.Warnings = append(summary.Warnings, cashflowRowWarnings(d, rows, cfg.SourceComplete())...)
	summary.Warnings = append(summary.Warnings, cashflowHeldOutWarnings(d)...)
	summary.Warnings = append(summary.Warnings, cashflowProviderNotListedWarnings(d)...)
	summary.Warnings = append(summary.Warnings, cashflowProviderNotReadyWarnings(d)...)
	summary.Warnings = append(summary.Warnings, cashflowProviderWarnings(d, rows)...)
	summary.Rules = d.cashflowRuleCounts(rows)
	summary.Warnings = append(summary.Warnings, cashflowSkippedRuleWarnings(d.SkippedRules)...)
	summary.RulesImport = cashflowRulesImportStatus(s.CashflowRuleFailure)
	if summary.Observability, err = s.cashflowObservability(ctx, d, rows); err != nil {
		return models.CashflowSummary{}, err
	}
	if summary.OverrideCategories, err = s.cashflowOverrideCategories(ctx); err != nil {
		return models.CashflowSummary{}, err
	}
	summary.Bills = cashflowBillMatches(bills, rows, d.Today)
	review := cashflowReviewCounts(rows, d.SeedCategories)
	summary.Review = models.CashflowReview{Total: review.Total, ByReason: review.ByReason}
	return summary, nil
}

// cashflowSnapshot reads the loader and the conservation query in one read transaction, so
// a write between them cannot make the check fail. The pool has one connection: nothing
// else may use s.DB until the transaction is closed, which happens before this returns.
func (s *Service) cashflowSnapshot(ctx context.Context) (cashflowData, map[cashflowAccountMonth]cashflowSum, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return cashflowData{}, nil, fmt.Errorf("begin cashflow snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	d, err := s.loadCashflowOn(ctx, tx)
	if err != nil {
		return cashflowData{}, nil, err
	}
	if s.cashflowSnapshotHook != nil {
		s.cashflowSnapshotHook()
	}
	raw, err := s.cashflowRawSumsOn(ctx, tx, providerState{Held: d.ProviderHeld, Active: d.ActiveItem})
	if err != nil {
		return cashflowData{}, nil, err
	}
	// Nothing was written, so the deferred rollback is the only close: it runs before this function returns,
	// and it also releases the connection when a read fails.
	return d, raw, nil
}

func cashflowSummaryGate(rows []cashflowClassified, raw map[cashflowAccountMonth]cashflowSum) error {
	if cashflowConservation(rows, raw) != nil {
		return errCashflowSummaryUnavailable
	}
	return nil
}

// assembleCashflowSummary is pure: it builds the summary from already-loaded data.
func assembleCashflowSummary(d cashflowData, rows []cashflowClassified) models.CashflowSummary {
	summaries := cashflowMonthSummaries(rows)
	full := d.fullMonths()
	averages := d.spendingAverages(summaries)
	soFar := d.thisMonthSoFar(rows)
	committed := d.committedList(rows)
	return models.CashflowSummary{
		ThisMonth:   cashflowThisMonthModel(soFar),
		Months:      cashflowMonthsModel(d, summaries),
		MonthReview: cashflowMonthReviewModel(full, summaries),
		Categories:  cashflowCategoriesModel(summaries, averages),
		Committed:   cashflowCommittedModel(committed),
		Outputs:     cashflowOutputsModel(full, summaries, averages),
		Moves:       d.movesSection(rows),
	}
}

// The classifier calls the uncoloured flag "none", but the JSON contract is an empty
// string: clients colour a card only when the flag is "good" or "bad".
func cashflowDeltaModel(d cashflowDelta) models.CashflowDelta {
	flag := string(d.Flag)
	if d.Flag == cashflowFlagNone {
		flag = cashflowSummaryFlagNone
	}
	return models.CashflowDelta{Flag: flag, IsNew: d.IsNew, Pct: d.Pct}
}

func cashflowCardModel(m cashflowSoFarMetric) models.CashflowCard {
	return models.CashflowCard{CurrentCents: m.Current, UsualCents: m.Usual, Delta: cashflowDeltaModel(m.Delta)}
}

func cashflowThisMonthModel(sf cashflowSoFar) models.CashflowThisMonth {
	cats := make([]models.CashflowThisMonthCategory, 0, len(sf.Categories))
	for _, name := range slices.Sorted(maps.Keys(sf.Categories)) {
		m := sf.Categories[name]
		cats = append(cats, models.CashflowThisMonthCategory{
			Category:     name,
			CurrentCents: m.Current,
			UsualCents:   m.Usual,
			Delta:        cashflowDeltaModel(m.Delta),
		})
	}
	return models.CashflowThisMonth{
		Day:                   sf.Day,
		Month:                 sf.Month,
		MonthsUsed:            sf.MonthsUsed,
		Income:                cashflowCardModel(sf.Income),
		Spending:              cashflowCardModel(sf.Spending),
		Surplus:               cashflowCardModel(sf.Surplus),
		InvestedNet:           cashflowCardModel(sf.InvestedNet),
		InvestedAppliedCents:  sf.InvestedAppliedCents,
		InvestedRedeemedCents: sf.InvestedRedeemedCents,
		SalaryCents:           sf.SalaryCents,
		RSUCents:              sf.RSUCents,
		OtherIncomeCents:      sf.OtherIncomeCents,
		Categories:            cats,
	}
}

// cashflowSourceIncome reads one owner income category. A class with no owner category reads zero.
func cashflowSourceIncome(byCategory map[string]int64, sourceClass string) int64 {
	name, _ := cashflowSourceCategory(sourceClass)
	return byCategory[name]
}

// cashflowMonthsModel lists the window in ascending order. An empty current month, which
// happens when today does not parse, yields no months.
func cashflowMonthsModel(d cashflowData, summaries map[string]cashflowMonthSummary) []models.CashflowMonth {
	out := []models.CashflowMonth{}
	current := cashflowMonthOf(d.Today)
	if current == "" {
		return out
	}
	start := cashflowAddMonths(current, -(cashflowSummaryWindowMonths - 1))
	for i := range cashflowSummaryWindowMonths {
		month := cashflowAddMonths(start, i)
		s := summaries[month]
		cov := d.monthCoverage(month)
		out = append(out, models.CashflowMonth{
			Month:                 month,
			Current:               month == current,
			Full:                  cov.Full,
			AccountsCovered:       cov.AccountsCovered,
			AccountsInScope:       cov.AccountsInScope,
			IncomeCents:           s.IncomeCents,
			SalaryCents:           cashflowSourceIncome(s.IncomeByCategory, sourceSalary),
			RSUCents:              cashflowSourceIncome(s.IncomeByCategory, sourceRSU),
			OtherIncomeCents:      cashflowSourceIncome(s.IncomeByCategory, sourceOtherIncome),
			SpendingCents:         s.SpendingCents,
			SurplusCents:          s.SurplusCents,
			InvestedNetCents:      s.InvestedNetCents,
			IntoLiquidityNetCents: s.IntoLiquidityNetCents,
			LeftInAccountsCents:   s.LeftInAccountsCents,
			SavingsRate:           s.SavingsRate,
			InvestmentIncomeCents: s.InvestmentIncomeCents,
		})
	}
	return out
}

func cashflowMonthReviewModel(full []string, summaries map[string]cashflowMonthSummary) map[string]models.CashflowMonthReview {
	out := make(map[string]models.CashflowMonthReview, len(full))
	for i, month := range full {
		s := summaries[month]
		r := models.CashflowMonthReview{
			SurplusCents:     s.SurplusCents,
			InvestedNetCents: s.InvestedNetCents,
			SavingsRate:      s.SavingsRate,
			SavingsRate6m:    cashflowSavingsRate6m(full[max(0, i-cashflowAverageMonths+1):i+1], summaries),
			Income: models.CashflowIncomeLines{
				SalaryCents:      cashflowSourceIncome(s.IncomeByCategory, sourceSalary),
				RSUCents:         cashflowSourceIncome(s.IncomeByCategory, sourceRSU),
				OtherIncomeCents: cashflowSourceIncome(s.IncomeByCategory, sourceOtherIncome),
				TotalCents:       s.IncomeCents,
			},
			InvestmentIncomeCents: s.InvestmentIncomeCents,
			Split: models.CashflowMonthSplit{
				InvestedNetCents:      s.InvestedNetCents,
				IntoLiquidityNetCents: s.IntoLiquidityNetCents,
				LeftInAccountsCents:   s.LeftInAccountsCents,
				SurplusCents:          s.SurplusCents,
			},
		}
		if s.SurplusCents > 0 {
			pct := float64(s.InvestedNetCents) * cashflowPctScale / float64(s.SurplusCents)
			r.InvestedPctOfSurplus = &pct
		}
		out[month] = r
	}
	return out
}

// cashflowSavingsRate6m is total surplus over total income for the window. Without
// positive income in the window a rate means nothing, so it is nil.
func cashflowSavingsRate6m(window []string, summaries map[string]cashflowMonthSummary) *float64 {
	var surplus, income int64
	for _, m := range window {
		surplus += summaries[m].SurplusCents
		income += summaries[m].IncomeCents
	}
	if income <= 0 {
		return nil
	}
	rate := float64(surplus) / float64(income)
	return &rate
}

// cashflowCategoriesModel covers the same window the averages use, so each category's
// average and its monthly values come from one set of months.
func cashflowCategoriesModel(summaries map[string]cashflowMonthSummary, averages cashflowAverages) models.CashflowCategories {
	months := append([]string{}, averages.Months...)
	names := map[string]struct{}{}
	for _, m := range months {
		for c := range summaries[m].SpendingByCategory {
			names[c] = struct{}{}
		}
	}
	out := models.CashflowCategories{
		Categories:       make([]models.CashflowCategoryTrend, 0, len(names)),
		BiggestIncreases: []models.CashflowIncrease{},
		MonthsUsed:       averages.MonthsUsed,
		Months:           months,
	}
	for _, c := range slices.Sorted(maps.Keys(names)) {
		avg := averages.CategoryCents[c]
		trend := models.CashflowCategoryTrend{
			Category:     c,
			Months:       make([]models.CashflowCategoryMonth, 0, len(months)),
			AverageCents: avg,
		}
		for _, m := range months {
			cents := summaries[m].SpendingByCategory[c]
			trend.Months = append(trend.Months, models.CashflowCategoryMonth{
				Month: m,
				Cents: cents,
				Delta: cashflowDeltaModel(cashflowCategoryDelta(cents, avg)),
			})
		}
		if n := len(trend.Months); n > 0 {
			trend.LastMonthDelta = trend.Months[n-1].Delta
		}
		out.Categories = append(out.Categories, trend)
	}
	var last map[string]int64
	if n := len(months); n > 0 {
		last = summaries[months[n-1]].SpendingByCategory
	}
	for _, inc := range cashflowBiggestIncreases(last, averages.CategoryCents) {
		out.BiggestIncreases = append(out.BiggestIncreases, models.CashflowIncrease{Category: inc.Category, IncreaseCents: inc.Cents})
	}
	return out
}

func cashflowCommittedModel(l cashflowCommittedList) models.CashflowCommitted {
	out := models.CashflowCommitted{Months: make([]models.CashflowCommittedMonth, 0, len(l.Months)), TotalCents: l.TotalCents}
	if l.DueNow != nil {
		m := cashflowCommittedMonthModel(*l.DueNow)
		out.DueNow = &m
	}
	for _, g := range l.Months {
		out.Months = append(out.Months, cashflowCommittedMonthModel(g))
	}
	return out
}

func cashflowCommittedMonthModel(g cashflowCommittedMonth) models.CashflowCommittedMonth {
	rows := make([]models.CashflowCommittedRow, 0, len(g.Rows))
	for _, r := range g.Rows {
		rows = append(rows, models.CashflowCommittedRow{
			ID:                r.ID,
			AccountID:         r.AccountID,
			Date:              r.Date,
			EffectiveDate:     r.EffectiveDate,
			Category:          r.Category,
			Sub:               r.Sub,
			Kind:              r.Kind,
			Cents:             r.Cents,
			InstallmentNumber: r.InstallmentNumber,
			InstallmentTotal:  r.TotalInstallments,
		})
	}
	return models.CashflowCommittedMonth{Month: g.Month, Cents: g.Cents, Count: g.Count, Rows: rows}
}

// cashflowOutputsModel holds the per-month figures for every full month. The reserve
// fields are not computed yet, so they stay nil and marshal as null.
func cashflowOutputsModel(full []string, summaries map[string]cashflowMonthSummary, averages cashflowAverages) models.CashflowOutputs {
	out := models.CashflowOutputs{
		Months:                      make([]models.CashflowOutputMonth, 0, len(full)),
		AverageMonthlySpendingCents: averages.SpendingCents,
		MonthsUsed:                  averages.MonthsUsed,
	}
	for _, m := range full {
		s := summaries[m]
		out.Months = append(out.Months, models.CashflowOutputMonth{
			Month:                      m,
			SurplusCents:               s.SurplusCents,
			InvestedNetCents:           s.InvestedNetCents,
			InvestedAppliedCents:       s.InvestedAppliedCents,
			InvestedRedeemedCents:      s.InvestedRedeemedCents,
			IntoLiquidityNetCents:      s.IntoLiquidityNetCents,
			IntoLiquidityAppliedCents:  s.IntoLiquidityAppliedCents,
			IntoLiquidityRedeemedCents: s.IntoLiquidityRedeemedCents,
			LeftInAccountsCents:        s.LeftInAccountsCents,
		})
	}
	return out
}
