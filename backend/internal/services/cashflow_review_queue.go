package services

import (
	"context"
	"sort"

	"investments-portfolio-manager/backend/internal/models"
)

// ValidCashflowReason reports whether a reason is one the queue lists by name. An empty
// string is not a reason; the caller treats an absent parameter as the whole queue.
func ValidCashflowReason(reason string) bool {
	if reason == reasonNoReaisAmount || reason == reasonExchangeRateMissing || reason == reasonForeignAccount {
		return true
	}
	for _, known := range cashflowKnownReviewReasons {
		if known == reason {
			return true
		}
	}
	return false
}

// CashflowReview returns one page of the To Review queue, newest date first. An empty
// reason is the whole queue.
func (s *Service) CashflowReview(ctx context.Context, reason string, page, pageSize int) (models.CashflowReviewPage, error) {
	page, size := cashflowPageBounds(page, pageSize)
	data, err := s.loadCashflow(ctx)
	if err != nil {
		return models.CashflowReviewPage{}, err
	}
	items, total := cashflowReviewRows(data, data.classifyAll(), reason, page, size)
	return models.CashflowReviewPage{Items: items, Total: total, Page: page, PageSize: size}, nil
}

// cashflowQueued is a row in the queue together with the reason it is queued under.
type cashflowQueued struct {
	row    cashflowClassified
	reason string
}

// cashflowReviewRows filters the rows to the queue, then to one reason when reason is set,
// and pages them. Membership and the reason both come from the rules the summary counts
// with, so the page totals match by_reason. The page and size must already be bounded.
func cashflowReviewRows(d cashflowData, rows []cashflowClassified, reason string, page, size int) (items []models.CashflowReviewItem, total int) {
	queued := make([]cashflowQueued, 0, len(rows))
	for _, r := range rows {
		queueReason := cashflowReviewReason(r)
		if !cashflowInQueue(r, queueReason, d.SeedCategories) {
			continue
		}
		if reason != "" && queueReason != reason {
			continue
		}
		queued = append(queued, cashflowQueued{row: r, reason: queueReason})
	}
	sort.SliceStable(queued, func(i, j int) bool { return cashflowNewestFirst(queued[i].row, queued[j].row) })

	names := cashflowAccountNames(d)
	total = len(queued)
	items = make([]models.CashflowReviewItem, 0, size)
	// Checked before multiplying so a huge page number cannot overflow the start index.
	if page-1 >= len(queued) {
		return items, total
	}
	start := (page - 1) * size
	for i := start; i < len(queued) && i < start+size; i++ {
		q := queued[i]
		items = append(items, models.CashflowReviewItem{
			CashflowTransaction: cashflowTransactionView(q.row, names[q.row.Input.Row.AccountID]),
			Reason:              q.reason,
		})
	}
	return items, total
}
