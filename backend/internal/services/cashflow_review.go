package services

// cashflowReviewSummary is the review queue as counts. ByReason always has every known reason.
type cashflowReviewSummary struct {
	Total    int
	ByReason map[string]int
}

// cashflowKnownReviewReasons are the reasons the queue lists by name. A row flagged with
// any other reason still counts in the total.
var cashflowKnownReviewReasons = []string{reasonBankTransfers, reasonUncategorized, reasonExchange, reasonOwnAccountElsewhere}

// cashflowInReview decides queue membership for one classified row. A reviewed row leaves
// the queue only while its owner category is still in the seed: a category removed from
// the seed sends the row back, so the owner sees it again.
func cashflowInReview(c cashflowClassified, seed map[string]bool) bool {
	if c.Result.ReviewReason == "" {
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
		if !cashflowInReview(r, seed) {
			continue
		}
		out.Total++
		if _, known := out.ByReason[r.Result.ReviewReason]; known {
			out.ByReason[r.Result.ReviewReason]++
		}
	}
	return out
}
