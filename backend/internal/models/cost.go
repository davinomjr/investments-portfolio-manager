package models

// CostReason says why a position has no real cost, and so no profit.
type CostReason string

const (
	CostReal CostReason = ""
	// The source stores a price or balance as cost when it sends none, and nothing records that it did.
	CostNotReported        CostReason = "source_reports_no_cost"
	CostMissingFromBroker  CostReason = "broker_reports_no_cost"
	CostDepositsOutdated   CostReason = "deposits_may_be_outdated"
	CostNoDeposit          CostReason = "no_deposit_counts"
	CostDepositNoAmount    CostReason = "deposit_without_amount"
	CostDepositsDoNotAddUp CostReason = "deposits_do_not_add_up"
)
