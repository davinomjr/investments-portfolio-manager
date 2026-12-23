package services

import (
	"context"
	"maps"
	"slices"

	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
)

// Paging of the matching rows in a preview. A zero size takes the default; a larger one is clamped.
const (
	cashflowPreviewDefaultPageSize = 100
	cashflowPreviewMaxPageSize     = 500
)

// CashflowRulePreviewFilter pages the matching rows of a preview.
type CashflowRulePreviewFilter struct {
	Page, PageSize int
}

// PreviewCashflowRule classifies every row twice, as stored and with the draft applied, and reports the
// difference. It reads only: no write lock is taken and nothing is stored. A category the draft names is
// checked as on create, but not stored; the draft's row, when named, loses its manual edit in the second pass.
func (s *Service) PreviewCashflowRule(ctx context.Context, d CashflowRuleDraft, f CashflowRulePreviewFilter) (models.CashflowRulePreview, error) {
	if err := checkCashflowRuleDraft(d); err != nil {
		return models.CashflowRulePreview{}, err
	}
	data, err := s.loadCashflow(ctx)
	if err != nil {
		return models.CashflowRulePreview{}, err
	}
	var in cashflowInput
	rowIndex := -1
	if d.TransactionIDSet {
		rowIndex = cashflowInputIndex(data, d.TransactionID)
		if rowIndex < 0 {
			return models.CashflowRulePreview{}, ErrCashflowTransactionNotFound
		}
		in = data.Inputs[rowIndex]
	}
	kinds := cashflowRuleKinds(data)
	newCategory := ""
	if d.NewCategorySet {
		stored, err := db.ValidateNewCashflowCategoryName(s.DB, d.NewCategory)
		if err != nil {
			return models.CashflowRulePreview{}, cashflowRuleCategoryError(err)
		}
		if err := settleCashflowRuleCategory(&d, stored); err != nil {
			return models.CashflowRulePreview{}, err
		}
		newCategory = stored
		kinds[stored] = kindSpending
	}
	id, err := db.NewCashflowRuleID()
	if err != nil {
		return models.CashflowRulePreview{}, err
	}
	resolved, err := resolveCashflowRuleDraft(d, id, kinds)
	if err != nil {
		return models.CashflowRulePreview{}, err
	}

	after := data.withDraftRule(resolved, newCategory, d, rowIndex)
	before := data.classifyAll()
	withDraft := after.classifyAll()
	beforeMonths := cashflowMonthSummaries(before)
	afterMonths := cashflowMonthSummaries(withDraft)

	out := models.CashflowRulePreview{AccountType: string(d.AccountType)}
	if d.TransactionIDSet {
		decided := checkRuleDecidesRow(in, resolved, after) == nil
		out.TransactionDecided = &decided
	}
	changedMonths := map[string]bool{}
	var matched []int
	for i, row := range data.Inputs {
		if row.AccountType == string(d.AccountType) {
			out.Total++
		}
		isMatch := cashflowPreviewMatches(row, resolved)
		if isMatch {
			matched = append(matched, i)
			out.Matches++
			if i != rowIndex && cashflowPreviewManual(row) {
				out.KeepManualEdit++
			}
		}
		if cashflowPreviewSame(before[i].Result, withDraft[i].Result) {
			continue
		}
		out.Changed++
		for _, m := range []string{before[i].Result.EffectiveMonth, withDraft[i].Result.EffectiveMonth} {
			if m != "" {
				changedMonths[m] = true
			}
		}
	}
	out.Months = cashflowPreviewMonths(changedMonths, beforeMonths, afterMonths)
	out.ChangedMonths = len(out.Months)
	out.Rows = cashflowPreviewPage(data, matched, before, withDraft, rowIndex, f)
	return out, nil
}

// withDraftRule is the state with the draft as the newest rule, its category known and, for the named row,
// the manual edit cleared and the month offset replaced, as a save would leave it.
func (d cashflowData) withDraftRule(rule db.ResolvedCashflowRule, newCategory string, draft CashflowRuleDraft, rowIndex int) cashflowData {
	out := d
	out.Rules = append([]db.ResolvedCashflowRule{rule}, d.Rules...)
	out.SpendingCategories = maps.Clone(d.SpendingCategories)
	out.SeedCategories = maps.Clone(d.SeedCategories)
	if newCategory != "" {
		out.SpendingCategories[newCategory] = true
		out.SeedCategories[newCategory] = true
	}
	out.Inputs = slices.Clone(d.Inputs)
	for i := range out.Inputs {
		out.Inputs[i].Rules = out.Rules
		out.Inputs[i].SpendingCategories = out.SpendingCategories
		if i == rowIndex {
			out.Inputs[i].Override = cashflowDraftOverride(d.Inputs[i], draft)
		}
	}
	return out
}

// cashflowDraftOverride is the row's override after a save: the category, kind, move type and review mark are
// cleared; the month offset stays unless the draft sets one, and zero removes it.
func cashflowDraftOverride(in cashflowInput, draft CashflowRuleDraft) *cashflowOverride {
	var month *int
	if draft.MonthSet {
		if draft.MonthOffset != nil && *draft.MonthOffset != 0 {
			m := *draft.MonthOffset
			month = &m
		}
	} else if in.Override != nil {
		month = in.Override.MonthOffset
	}
	if month == nil {
		return nil
	}
	return &cashflowOverride{MonthOffset: month}
}

// cashflowInputIndex returns the position of the row with this id in data.Inputs, or -1.
func cashflowInputIndex(data cashflowData, id string) int {
	for i, in := range data.Inputs {
		if in.Row.ID == id {
			return i
		}
	}
	return -1
}

// cashflowPreviewMatches reports whether the draft's account type, direction and match text fit the row.
// It ignores the rules that already exist and the row's manual edit: it counts what the text reaches.
func cashflowPreviewMatches(in cashflowInput, rule db.ResolvedCashflowRule) bool {
	_, ok := cashflowRuleMatch(cashflowInput{AccountType: in.AccountType, Row: in.Row, Rules: []db.ResolvedCashflowRule{rule}})
	return ok
}

// cashflowPreviewManual reports whether no rule can change the row, because it keeps a kind or an existing category.
func cashflowPreviewManual(in cashflowInput) bool {
	return in.Override != nil && (in.Override.Kind != nil || cashflowCategoryExists(in))
}

// cashflowPreviewSame compares what the owner sees of a row, its outcome and its months.
func cashflowPreviewSame(a, b cashflowResult) bool {
	return cashflowSameOutcome(a, b) && a.EffectiveMonth == b.EffectiveMonth && a.EffectiveDate == b.EffectiveDate && a.Cents == b.Cents
}

// cashflowPreviewMonths lists the changed months in order, with spending, invested and into-liquidity
// totals before and after the draft.
func cashflowPreviewMonths(changed map[string]bool, before, after map[string]cashflowMonthSummary) []models.CashflowRulePreviewMonth {
	out := []models.CashflowRulePreviewMonth{}
	for _, m := range slices.Sorted(maps.Keys(changed)) {
		b, a := before[m], after[m]
		out = append(out, models.CashflowRulePreviewMonth{
			Month:                    m,
			SpendingBeforeCents:      b.SpendingCents,
			SpendingAfterCents:       a.SpendingCents,
			InvestedBeforeCents:      b.InvestedNetCents,
			InvestedAfterCents:       a.InvestedNetCents,
			IntoLiquidityBeforeCents: b.IntoLiquidityNetCents,
			IntoLiquidityAfterCents:  a.IntoLiquidityNetCents,
		})
	}
	return out
}

// cashflowPreviewPage returns one page of the matching rows, newest first, the order of the transactions list.
func cashflowPreviewPage(data cashflowData, matched []int, before, after []cashflowClassified, rowIndex int, f CashflowRulePreviewFilter) models.CashflowRulePreviewRows {
	size := f.PageSize
	if size <= 0 {
		size = cashflowPreviewDefaultPageSize
	}
	size = min(size, cashflowPreviewMaxPageSize)
	page := max(f.Page, 1)
	out := models.CashflowRulePreviewRows{Page: page, PageSize: size, Total: len(matched), Items: []models.CashflowRulePreviewRow{}}
	// The loader sorts rows by date then id ascending, so walking it backwards gives the list order.
	newestFirst := slices.Clone(matched)
	slices.Reverse(newestFirst)
	start := (page - 1) * size
	for i := start; i < len(newestFirst) && i < start+size; i++ {
		idx := newestFirst[i]
		in := data.Inputs[idx]
		out.Items = append(out.Items, models.CashflowRulePreviewRow{
			ID:          in.Row.ID,
			Date:        in.Row.Date,
			Description: in.Row.Description,
			ManualEdit:  idx != rowIndex && cashflowPreviewManual(in),
			Changed:     !cashflowPreviewSame(before[idx].Result, after[idx].Result),
			Before:      cashflowPreviewOutcome(before[idx].Result),
			After:       cashflowPreviewOutcome(after[idx].Result),
		})
	}
	return out
}

func cashflowPreviewOutcome(r cashflowResult) models.CashflowRulePreviewOutcome {
	return models.CashflowRulePreviewOutcome{Bucket: string(r.Bucket), Category: r.Category, Month: r.EffectiveMonth}
}
