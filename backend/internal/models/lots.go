package models

// LotGroup is the one list a deposit belongs to. A finished deposit can keep an active
// status and a reconnected bank can store one twice, so groups are never added together.
type LotGroup string

const (
	LotsActive          LotGroup = "active"
	LotsActiveNoDueDate LotGroup = "active_no_due_date"
	LotsWithdrawn       LotGroup = "withdrawn"
	LotsOtherStatus     LotGroup = "other_status"
	LotsNotInLatestSync LotGroup = "not_in_latest_sync"
)

// LotStatus is the source's status in our own words, never its text.
type LotStatus string

const (
	LotActive    LotStatus = "active"
	LotWithdrawn LotStatus = "withdrawn"
	LotOther     LotStatus = "other"
)

// FixedIncomeLot is one fixed income or Tesouro deposit. A nil field is unknown.
// The stored data has no currency.
type FixedIncomeLot struct {
	Product        string   `json:"product"`
	Issuer         string   `json:"issuer"`
	AmountApplied  *float64 `json:"amount_applied"`
	CurrentBalance *float64 `json:"current_balance"`
	// ZeroBalance flags a balance of 0, which the sync also stores when the source sends none.
	ZeroBalance     bool     `json:"zero_balance"`
	Rate            *float64 `json:"rate"`
	Index           string   `json:"index"`
	FixedAnnualRate *float64 `json:"fixed_annual_rate"`
	// The dates are Brazil calendar days, 2006-01-02.
	IssueDate     *string  `json:"issue_date"`
	DueDate       *string  `json:"due_date"`
	LiquidityDate *string  `json:"liquidity_date"`
	Taxes         *float64 `json:"taxes"`
	OtherTaxes    *float64 `json:"other_taxes"`
	// Status is nil when the source sent none.
	Status   *LotStatus `json:"status"`
	LastSeen *string    `json:"last_seen"`
}

// LotList is the deposits of one group.
type LotList struct {
	Group LotGroup         `json:"group"`
	Lots  []FixedIncomeLot `json:"lots"`
}

// DepositList is every group of deposits with what is known about its completeness.
type DepositList struct {
	Syncs  InvestmentSyncs
	Groups []LotList
	// SomeMayBeMissing is left false while the lots may be out of date.
	SomeMayBeMissing bool
}
