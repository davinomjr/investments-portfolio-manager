package services

// cashflowReviewSummary is the review queue as counts. ByReason always has every known reason.
type cashflowReviewSummary struct {
	Total    int
	ByReason map[string]int
}

// cashflowKnownReviewReasons are the reasons the queue lists by name. A row flagged with
// any other reason still counts in the total, so by_reason can be short of it.
var cashflowKnownReviewReasons = []string{reasonBankTransfers, reasonUncategorized, reasonExchange, reasonOwnAccountElsewhere}

// cashflowReviewReason is the rule reason the row gets without the owner's kind override.
// The kind would otherwise hide the reason, and the owner's kind must not take a row out
// of the queue. The input is copied, not changed. A row whose stored category no longer
// fits its result kind has no rule reason, so it is listed as uncategorized.
func cashflowReviewReason(c cashflowClassified) string {
	in := c.Input
	if in.Override != nil && in.Override.Kind != nil {
		o := *in.Override
		o.Kind = nil
		in.Override = &o
		// The kind is a manual edit: stripping it must not let a rule decide the row.
		in.Rules = nil
	}
	reason := classifyCashflow(in).ReviewReason
	if reason == "" && cashflowCategoryUnfit(c) {
		return reasonUncategorized
	}
	return reason
}

// cashflowCategoryUnfit reports a seed category that the classifier's result kind does not
// take. The classifier ignores such a category when no kind override is set, so the row needs
// the owner to choose again. An orphan category (in no seed kind) is handled by the reviewed rule.
func cashflowCategoryUnfit(c cashflowClassified) bool {
	o := c.Input.Override
	if o == nil || o.Category == "" || cashflowProviderSideRow(c.Input) {
		return false
	}
	// No seed kinds loaded (no fit context) means no check, as effectiveInput does for an empty seed.
	if len(c.Input.SpendingCategories) == 0 && len(c.Input.IncomeCategories) == 0 {
		return false
	}
	if !c.Input.SpendingCategories[o.Category] && !c.Input.IncomeCategories[o.Category] {
		return false
	}
	switch c.Result.Bucket {
	case bucketSpending, bucketIncome, bucketMove, bucketInvestmentIncome:
		return !cashflowCategoryFits(c.Input, string(c.Result.Bucket), o.Category)
	}
	return false
}

// cashflowNotCountedNoKind reports a row that is not counted yet with no kind in effect. Its
// reviewed mark does not count, so it stays queued until the owner gives it a kind.
func cashflowNotCountedNoKind(c cashflowClassified) bool {
	o := c.Input.Override
	// A row with no amount in reais takes no kind; its reviewed mark decides its queue membership.
	return c.Result.Bucket == bucketNotCounted && !c.Result.NoAmount && (o == nil || o.Kind == nil)
}

// cashflowDollarWithoutAmount reports a row with no reais amount that cannot be reviewed. It stays in To
// Review whatever mark or kind it carries, until it has an amount.
func cashflowDollarWithoutAmount(c cashflowClassified) bool {
	return c.Result.NoAmount && !cashflowReviewableCurrency(c.Input.Row)
}

// cashflowInReview decides queue membership for one classified row. A reviewed row leaves
// the queue only while its owner category is still in the seed: a category removed from
// the seed sends the row back, so the owner sees it again.
func cashflowInReview(c cashflowClassified, seed map[string]bool) bool {
	return cashflowInQueue(c, cashflowReviewReason(c), seed)
}

func cashflowInQueue(c cashflowClassified, reason string, seed map[string]bool) bool {
	if reason == "" {
		return false
	}
	if cashflowNotCountedNoKind(c) || cashflowCategoryUnfit(c) || cashflowDollarWithoutAmount(c) {
		return true
	}
	o := c.Input.Override
	if o == nil || o.Reviewed == nil || !*o.Reviewed {
		return true
	}
	return o.Category != "" && !seed[o.Category]
}

// cashflowReviewCounts counts the queue. The total includes rows whose reason is not known.
func cashflowReviewCounts(rows []cashflowClassified, seed map[string]bool) cashflowReviewSummary {
	out := cashflowReviewSummary{ByReason: make(map[string]int, len(cashflowKnownReviewReasons))}
	for _, reason := range cashflowKnownReviewReasons {
		out.ByReason[reason] = 0
	}
	for _, r := range rows {
		reason := cashflowReviewReason(r)
		if !cashflowInQueue(r, reason, seed) {
			continue
		}
		out.Total++
		// The no-amount key is created only by a row that has it, so it is omitted at zero.
		if ValidCashflowReason(reason) {
			out.ByReason[reason]++
		}
	}
	return out
}
