package models

import "encoding/json"

// CashflowReviewItem is one row of the To Review queue. Reason is the rule reason the row
// is queued under, without the owner's kind override.
type CashflowReviewItem struct {
	CashflowTransaction
	Reason string `json:"reason"`
}

// MarshalJSON keeps the transaction's null cents when the item is embedded in the queue.
func (i CashflowReviewItem) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		cashflowTransactionWire
		Reason string `json:"reason"`
	}{i.CashflowTransaction.wire(), i.Reason})
}

// CashflowReviewPage is one page of the To Review queue. Items is never nil.
type CashflowReviewPage struct {
	Items    []CashflowReviewItem `json:"items"`
	Total    int                  `json:"total"`
	Page     int                  `json:"page"`
	PageSize int                  `json:"page_size"`
}
