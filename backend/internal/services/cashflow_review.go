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
// of the queue. The input is copied, not changed.
func cashflowReviewReason(c cashflowClassified) string {
	in := c.Input
	if in.Override != nil && in.Override.Kind != nil {
		o := *in.Override
		o.Kind = nil
		in.Override = &o
	}
	return classifyCashflow(in).ReviewReason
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
		if _, known := out.ByReason[reason]; known {
			out.ByReason[reason]++
		}
	}
	return out
}
