package services

import (
	"context"
	"maps"
	"slices"

	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
)

// CashflowRulePreviewFilter pages the matching rows of a preview. A zero page size takes the row default.
type CashflowRulePreviewFilter struct {
	Page, PageSize int
}

// PreviewCashflowRule classifies every row as stored and again with the draft saved, and reports the
// difference. It reads only: no write lock is taken and nothing is stored. The checks run in the order
// create runs them, so a refusal names the same error. A draft whose row the save would refuse reports no change.
func (s *Service) PreviewCashflowRule(ctx context.Context, d CashflowRuleDraft, f CashflowRulePreviewFilter) (models.CashflowRulePreview, error) {
	if err := checkCashflowRuleDraft(d); err != nil {
		return models.CashflowRulePreview{}, err
	}
	data, err := s.loadCashflow(ctx)
	if err != nil {
		return models.CashflowRulePreview{}, err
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
	rowIndex := -1
	if d.TransactionIDSet {
		if rowIndex = cashflowInputIndex(data, d.TransactionID); rowIndex < 0 {
			return models.CashflowRulePreview{}, ErrCashflowTransactionNotFound
		}
	}
	id, err := db.NewCashflowRuleID()
	if err != nil {
		return models.CashflowRulePreview{}, err
	}
	resolved, err := resolveCashflowRuleDraft(d, id, kinds)
	if err != nil {
		return models.CashflowRulePreview{}, err
	}

	draft := data.withDraftState(cashflowPreviewRules(data, resolved, kinds), newCategory, d, rowIndex)
	before := data.classifyAll()
	out := models.CashflowRulePreview{AccountType: string(d.AccountType)}
	decided := true
	if rowIndex >= 0 {
		decided = checkRuleDecidesRow(data.Inputs[rowIndex], resolved, draft) == nil
		out.TransactionDecided = &decided
	}
	// A refused save leaves the stored state as it is, so the comparison and the keep count read that state.
	after, inputs := before, data.Inputs
	if decided {
		after, inputs = draft.classifyAll(), draft.Inputs
	}

	changedMonths := map[string]bool{}
	var matched []int
	for i, row := range data.Inputs {
		if row.AccountType == string(d.AccountType) {
			out.Total++
		}
		if cashflowPreviewMatches(row, resolved) {
			matched = append(matched, i)
			out.Matches++
			if cashflowPreviewManual(inputs[i]) {
				out.KeepManualEdit++
			}
		}
		if cashflowPreviewSame(before[i].Result, after[i].Result) {
			continue
		}
		out.Changed++
		for _, m := range []string{before[i].Result.EffectiveMonth, after[i].Result.EffectiveMonth} {
			if m != "" {
				changedMonths[m] = true
			}
		}
	}
	out.Months = cashflowPreviewMonths(changedMonths, cashflowMonthSummaries(before), cashflowMonthSummaries(after))
	out.ChangedMonths = len(out.Months)
	out.Rows = cashflowPreviewRows(matched, inputs, before, after, f)
	return out, nil
}

// cashflowPreviewRules is the rule list after the save: the draft first, then every stored rule the kinds now
// accept, in stored order. A stored rule skipped for an unknown category comes back when the save creates it.
func cashflowPreviewRules(data cashflowData, draft db.ResolvedCashflowRule, kinds map[string]string) []db.ResolvedCashflowRule {
	out := []db.ResolvedCashflowRule{draft}
	for _, st := range data.StoredRules {
		if r, problem := db.ValidateStoredCashflowRule(st.Stored, kinds); problem == "" {
			out = append(out, r)
		}
	}
	return out
}

// withDraftState is the state after the save: the rule list, the new category known, and the named row with
// its manual edit cleared and its month offset replaced, as a save leaves it.
func (d cashflowData) withDraftState(rules []db.ResolvedCashflowRule, newCategory string, draft CashflowRuleDraft, rowIndex int) cashflowData {
	out := d
	out.Rules = rules
	out.SpendingCategories = maps.Clone(d.SpendingCategories)
	out.SeedCategories = maps.Clone(d.SeedCategories)
	if newCategory != "" {
		out.SpendingCategories[newCategory] = true
		out.SeedCategories[newCategory] = true
	}
	out.Inputs = slices.Clone(d.Inputs)
	for i := range out.Inputs {
		out.Inputs[i].Rules = rules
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

// cashflowPreviewRows returns one page of the matching rows, newest first, the order of the transactions list.
// matched holds indexes into the loaded rows; inputs, before and after are indexed the same way.
func cashflowPreviewRows(matched []int, inputs []cashflowInput, before, after []cashflowClassified, f CashflowRulePreviewFilter) models.CashflowRulePreviewRows {
	page, size := cashflowPageBounds(f.Page, f.PageSize)
	out := models.CashflowRulePreviewRows{Page: page, PageSize: size, Total: len(matched), Items: []models.CashflowRulePreviewRow{}}
	// The loader sorts rows by date then id ascending, so walking it backwards gives the list order.
	newestFirst := slices.Clone(matched)
	slices.Reverse(newestFirst)
	start, end := cashflowPageSpan(len(newestFirst), page, size)
	for _, idx := range newestFirst[start:end] {
		in := inputs[idx]
		out.Items = append(out.Items, models.CashflowRulePreviewRow{
			ID:          in.Row.ID,
			Date:        in.Row.Date,
			Description: in.Row.Description,
			ManualEdit:  cashflowPreviewManual(in),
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
