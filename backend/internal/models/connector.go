package models

import "errors"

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
	// Each says that tool's amounts include one whose dollar rate may still change.
	ProvisionalOverview    bool `json:"provisional_overview,omitempty"`
	ProvisionalSpending    bool `json:"provisional_spending,omitempty"`
	ProvisionalCommitments bool `json:"provisional_commitments,omitempty"`
}

// AccountLabel is a masked display name for an account id.
type AccountLabel struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// Transaction is one matched row. Date is its own stored date and AmountCents the
// cash effect on the owner, null when the row has no amount in reais.
type Transaction struct {
	Date        string `json:"date"`
	Description string `json:"description"`
	Account     string `json:"account"`
	Category    string `json:"category"`
	Bucket      string `json:"bucket"`
	Status      string `json:"status"`
	AmountCents *int64 `json:"amount_cents"`
}

// MoneyTotals counts rows and sums money out and in, both positive and never netted.
type MoneyTotals struct {
	Rows     int   `json:"rows"`
	OutCents int64 `json:"out_cents"`
	InCents  int64 `json:"in_cents"`
}

// TransactionTotals covers every match, not only the page. Committed rows are only
// in Committed. LeftOutNoAmount counts rows that pass every filter but have no reais amount.
type TransactionTotals struct {
	MoneyTotals
	ByBucket        map[string]MoneyTotals `json:"by_bucket"`
	Committed       MoneyTotals            `json:"committed"`
	LeftOutNoAmount int                    `json:"left_out_no_amount"`
}

// Transactions is one page of matched rows, newest first; Total counts all pages.
// LeftOut names every row a minimum amount dropped for having no reais amount. MovedMonth
// says a matched or left-out row counts in another month than its date.
type Transactions struct {
	DateUsed   string            `json:"date_used"`
	Rows       []Transaction     `json:"rows"`
	Total      int               `json:"total"`
	Page       int               `json:"page"`
	PageSize   int               `json:"page_size"`
	Totals     TransactionTotals `json:"totals"`
	LeftOut    []Transaction     `json:"left_out"`
	MovedMonth bool              `json:"moved_month"`
	// RateProvisional is true when any match, on any page, has a dollar rate that may still change.
	RateProvisional bool `json:"rate_provisional,omitempty"`
}

// ErrTextTooLong is a bad argument: the words are never cut to fit.
var ErrTextTooLong = errors.New("text is too long: use at most 20 words and 200 bytes")

// TransactionFilter narrows the rows; a zero field does not filter. From and To are
// inclusive effective days, Account is a masked label and MinCents ignores the sign.
// Text takes the page's search words and matches them on the cleaned description.
type TransactionFilter struct {
	Month, From, To           string
	Category, Bucket, Account string
	MinCents                  int64
	Text                      string
	Page, PageSize            int
	// All returns every matched row instead of one page.
	All bool
}

// TransactionList is every matched row with the sync status, the setup warnings and
// the names a filter can use: the categories and months that have rows, and the accounts that have a label.
type TransactionList struct {
	Transactions
	Status   CashflowStatus
	Warnings []CashflowWarning
	// RulesImport reports the startup import of the rules.
	RulesImport CashflowRulesImport
	Categories  []string
	Months      []string
	Accounts    []string
	// IncompleteMonths are the past months of the filter's period that are not full, oldest first.
	IncompleteMonths []string
}
