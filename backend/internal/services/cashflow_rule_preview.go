package services

import (
	"context"
	"maps"
	"slices"

	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/piimask"
)

// CashflowRulePreviewFilter pages the matching rows of a preview. A zero page size takes the row default.
type CashflowRulePreviewFilter struct {
	Page, PageSize int
}

// cashflowPreviewSpec says which rows a preview reaches and how the saved rule sits in the list.
type cashflowPreviewSpec struct {
	accountType string
	// reach is the draft as a rule. It is nil for a delete.
	reach *db.ResolvedCashflowRule
	// deleteID is the rule a delete removes. Its rows are the rows it decides now.
	deleteID string
	// draftID is the id of the rule being created or edited. Empty for a delete.
	draftID string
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
	newCategory, err := s.cashflowPreviewCategory(&d, kinds)
	if err != nil {
		return models.CashflowRulePreview{}, err
	}
	rowIndex := -1
	reason := ""
	if d.TransactionIDSet {
		if rowIndex = cashflowInputIndex(data, d.TransactionID); rowIndex < 0 {
			return models.CashflowRulePreview{}, ErrCashflowTransactionNotFound
		}
		if !cashflowRuleShapeValid(d) {
			return models.CashflowRulePreview{}, errRuleInvalid
		}
		reason = cashflowRuleBlock(data.Inputs[rowIndex], d, kinds)
		// A draft without text gets the reason and the suggested text only; no rule is compared yet.
		if d.Match == "" {
			return cashflowBlockedPreview(data, d, reason, f), nil
		}
	}
	id, err := db.NewCashflowRuleID()
	if err != nil {
		return models.CashflowRulePreview{}, err
	}
	resolved, err := resolveCashflowRuleDraft(d, id, kinds)
	if err != nil {
		if reason != "" {
			return cashflowBlockedPreview(data, d, reason, f), nil
		}
		return models.CashflowRulePreview{}, err
	}

	// The draft is the newest rule, so it sits first.
	rules := append([]db.ResolvedCashflowRule{resolved}, cashflowPreviewStoredRules(data, kinds, "", nil)...)
	draft := data.withDraftState(rules, newCategory, d, rowIndex)
	decided := reason == ""
	if rowIndex >= 0 && decided {
		decided = checkRuleDecidesRow(data.Inputs[rowIndex], resolved, draft) == nil
	}
	// A refused draft is still compared, without applying it, so the matching rows are shown.
	out := cashflowComparePreview(data, draft, cashflowPreviewSpec{accountType: string(d.AccountType), reach: &resolved, draftID: id}, decided, f)
	if rowIndex >= 0 {
		out.TransactionDecided = &decided
		if reason != "" {
			out.TransactionReason = &reason
		}
	}
	return out, nil
}

// cashflowBlockedPreview answers a create preview whose draft has no text, or whose named row cannot take a draft
// that does not resolve. Nothing is compared: the counts would be zero. A draft without text gets the suggested
// text, from the named row.
func cashflowBlockedPreview(data cashflowData, d CashflowRuleDraft, reason string, f CashflowRulePreviewFilter) models.CashflowRulePreview {
	decided := false
	out := models.CashflowRulePreview{
		AccountType:        string(d.AccountType),
		TransactionDecided: &decided,
		Months:             []models.CashflowRulePreviewMonth{},
		Rows:               cashflowPreviewRows(nil, data.Inputs, nil, nil, f),
		Overlap:            &models.CashflowRulePreviewOverlap{},
	}
	for _, in := range data.Inputs {
		if in.AccountType == string(d.AccountType) {
			out.Total++
		}
	}
	if reason != "" {
		out.TransactionReason = &reason
	}
	// A row with too short a description has no suggestion: no piece of it can reach three characters.
	if d.Match == "" && reason != cashflowBlockShortText {
		suggested := cashflowSuggestMatch(data.Inputs[cashflowInputIndex(data, d.TransactionID)], data.Inputs)
		out.SuggestedMatch = &suggested
	}
	return out
}

// PreviewCashflowRuleEdit previews an edit of a stored rule. The draft takes the rule's place in the list, and
// the refusals are the ones the edit save gives. It reads only, and it takes no revision: the save checks that.
func (s *Service) PreviewCashflowRuleEdit(ctx context.Context, id string, d CashflowRuleDraft, f CashflowRulePreviewFilter) (models.CashflowRulePreview, error) {
	data, err := s.loadCashflow(ctx)
	if err != nil {
		return models.CashflowRulePreview{}, err
	}
	stored, ok := cashflowStatusByID(data, id)
	if !ok {
		return models.CashflowRulePreview{}, ErrCashflowRuleNotFound
	}
	if d.MonthSet || d.TransactionIDSet {
		return models.CashflowRulePreview{}, errRuleInvalid
	}
	// The PII mask applies to new text only, as the edit save applies it.
	if d.Match != stored.Stored.Match && piimask.Description(d.Match) != d.Match {
		return models.CashflowRulePreview{}, errRuleInvalid
	}
	kinds := cashflowRuleKinds(data)
	if !db.CashflowStoredRuleEditable(stored.Stored, kinds) {
		return models.CashflowRulePreview{}, errRuleInvalid
	}
	newCategory, err := s.cashflowPreviewCategory(&d, kinds)
	if err != nil {
		return models.CashflowRulePreview{}, err
	}
	resolved, err := resolveCashflowRuleDraft(d, id, kinds)
	if err != nil {
		return models.CashflowRulePreview{}, err
	}
	rules := cashflowPreviewStoredRules(data, kinds, id, &resolved)
	draft := data.withDraftState(rules, newCategory, CashflowRuleDraft{}, -1)
	return cashflowComparePreview(data, draft, cashflowPreviewSpec{accountType: string(d.AccountType), reach: &resolved, draftID: id}, true, f), nil
}

// PreviewCashflowRuleDelete previews a delete of a stored rule: the rows it decides go back to their
// classification without it, or to an older rule that also matches. Manual edits are not touched.
func (s *Service) PreviewCashflowRuleDelete(ctx context.Context, id string, f CashflowRulePreviewFilter) (models.CashflowRulePreview, error) {
	data, err := s.loadCashflow(ctx)
	if err != nil {
		return models.CashflowRulePreview{}, err
	}
	stored, ok := cashflowStatusByID(data, id)
	if !ok {
		return models.CashflowRulePreview{}, ErrCashflowRuleNotFound
	}
	rules := cashflowPreviewStoredRules(data, cashflowRuleKinds(data), id, nil)
	draft := data.withDraftState(rules, "", CashflowRuleDraft{}, -1)
	return cashflowComparePreview(data, draft, cashflowPreviewSpec{accountType: stored.Stored.AccountType, deleteID: id}, true, f), nil
}

// cashflowPreviewCategory checks a new category name the way the save does, settles d on the stored name and
// adds the name to kinds, so the draft sees it. It returns "" when the draft names no new category.
func (s *Service) cashflowPreviewCategory(d *CashflowRuleDraft, kinds map[string]string) (string, error) {
	if !d.NewCategorySet {
		return "", nil
	}
	stored, err := db.ValidateNewCashflowCategoryName(s.DB, d.NewCategory)
	if err != nil {
		return "", cashflowRuleCategoryError(err)
	}
	if err := settleCashflowRuleCategory(d, stored); err != nil {
		return "", err
	}
	kinds[stored] = kindSpending
	return stored, nil
}

// cashflowStatusByID returns the stored rule with this id, valid or not.
func cashflowStatusByID(data cashflowData, id string) (db.CashflowRuleStatus, bool) {
	for _, st := range data.StoredRules {
		if st.Stored.ID == id {
			return st, true
		}
	}
	return db.CashflowRuleStatus{}, false
}

// cashflowPreviewStoredRules is the stored rules the kinds accept, in stored order. The rule with id is replaced
// by edited in the same place, or left out when edited is nil. An empty id keeps every rule.
func cashflowPreviewStoredRules(data cashflowData, kinds map[string]string, id string, edited *db.ResolvedCashflowRule) []db.ResolvedCashflowRule {
	var out []db.ResolvedCashflowRule
	for _, st := range data.StoredRules {
		if id != "" && st.Stored.ID == id {
			if edited != nil {
				out = append(out, *edited)
			}
			continue
		}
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

// cashflowPreviewMatches reports whether the rule's account type, direction and match text fit the row.
// It ignores the rules that already exist and the row's manual edit: it counts what the text reaches.
func cashflowPreviewMatches(in cashflowInput, rule db.ResolvedCashflowRule) bool {
	if cashflowRuleBarred(in) {
		return false
	}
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

// cashflowComparePreview classifies the stored state (data) and the state after the save (draft) and reports the
// difference. apply false means the save is refused, so the after state is the stored one.
func cashflowComparePreview(data, draft cashflowData, spec cashflowPreviewSpec, apply bool, f CashflowRulePreviewFilter) models.CashflowRulePreview {
	before := data.classifyAll()
	out := models.CashflowRulePreview{AccountType: spec.accountType}
	after, inputs := before, data.Inputs
	if apply {
		after, inputs = draft.classifyAll(), draft.Inputs
	}

	changedMonths := map[string]bool{}
	var matched []int
	for i, row := range data.Inputs {
		if row.AccountType == spec.accountType {
			out.Total++
		}
		reached := false
		if spec.deleteID != "" {
			reached = before[i].Result.RuleID == spec.deleteID
		} else {
			reached = cashflowPreviewMatches(row, *spec.reach)
		}
		if reached {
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

	if spec.deleteID != "" {
		out.Delete = &models.CashflowRulePreviewDelete{}
		for _, idx := range matched {
			if after[idx].Result.RuleID != "" {
				out.Delete.ToOlderRule++
			} else {
				out.Delete.ToOriginal++
			}
		}
	}
	if spec.draftID != "" {
		ov := models.CashflowRulePreviewOverlap{}
		if apply {
			ov = cashflowPreviewOverlap(draft.Rules, spec.draftID, matched, inputs, after)
		}
		out.Overlap = &ov
	}
	return out
}

// cashflowPreviewOverlap counts, over the rows the saved rule reaches: the rows it decides that an older rule
// also matches, and the rows and rules a newer rule decides instead. rules is the list after the save.
func cashflowPreviewOverlap(rules []db.ResolvedCashflowRule, draftID string, matched []int, inputs []cashflowInput, after []cashflowClassified) models.CashflowRulePreviewOverlap {
	k := slices.IndexFunc(rules, func(r db.ResolvedCashflowRule) bool { return r.Rule.ID == draftID })
	if k < 0 {
		return models.CashflowRulePreviewOverlap{}
	}
	newer := map[string]bool{}
	for _, r := range rules[:k] {
		newer[r.Rule.ID] = true
	}
	older := rules[k+1:]
	var ov models.CashflowRulePreviewOverlap
	winners, olderWinners := map[string]bool{}, map[string]bool{}
	for _, idx := range matched {
		switch id := after[idx].Result.RuleID; {
		case id == draftID:
			hit := false
			for _, r := range older {
				if cashflowPreviewMatches(inputs[idx], r) {
					olderWinners[r.Rule.ID] = true
					hit = true
				}
			}
			if hit {
				ov.AlsoMatchedOlderRows++
			}
		case newer[id]:
			ov.NewerRows++
			winners[id] = true
		}
	}
	ov.AlsoMatchedOlderRules = len(olderWinners)
	ov.NewerRules = len(winners)
	return ov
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
	return models.CashflowRulePreviewOutcome{Bucket: string(r.Bucket), Sub: r.Sub, Category: r.Category, Month: r.EffectiveMonth}
}
