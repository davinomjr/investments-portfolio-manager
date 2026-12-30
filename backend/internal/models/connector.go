package models

// ReviewAverage is the average spending of the months before the reviewed month.
// The reviewed month is never in its own average.
type ReviewAverage struct {
	ReviewedMonth   string           `json:"reviewed_month"`
	IsPreviousMonth bool             `json:"is_previous_month"`
	MonthsAveraged  []string         `json:"months_averaged"`
	TotalCents      *int64           `json:"total_cents"`
	CategoriesCents map[string]int64 `json:"categories_cents"`
}

// Cashflow is what the cash flow connector tools return. ReviewAverage is nil
// when there is no full month. Its TotalCents is null with only one full month.
type Cashflow struct {
	Summary       CashflowSummary `json:"summary"`
	ReviewAverage *ReviewAverage  `json:"review_average"`
	AccountLabels []AccountLabel  `json:"account_labels"`
}

// AccountLabel is a masked display name for an account id.
type AccountLabel struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}
