package models

// AccountResponse is one synced Pluggy account as GET /accounts returns it.
// It carries no document, number or owner fields: those are never stored.
// Nullable amounts are pointers so a NULL column is null and a stored 0
// stays 0. Date-like fields are null when the stored text is empty.
type AccountResponse struct {
	ID                   string   `json:"id"`
	ItemID               string   `json:"item_id"`
	Type                 string   `json:"type"`
	Subtype              string   `json:"subtype"`
	Name                 string   `json:"name"`
	MarketingName        string   `json:"marketing_name"`
	Currency             string   `json:"currency"`
	Balance              *float64 `json:"balance"`
	CreditLimit          *float64 `json:"credit_limit"`
	AvailableCreditLimit *float64 `json:"available_credit_limit"`
	BalanceDueDate       *string  `json:"balance_due_date"`
	BalanceCloseDate     *string  `json:"balance_close_date"`
	MinimumPayment       *float64 `json:"minimum_payment"`
	UpdatedAt            *string  `json:"updated_at"`
	SyncedAt             string   `json:"synced_at"`
	HistoryCompleteAt    *string  `json:"history_complete_at"`
	// Configured reports whether the account's item is in PLUGGY_ITEM_IDS.
	// It is always true unless the caller asked for all accounts.
	Configured bool `json:"configured"`
}

// AccountsResponse is the GET /accounts body. Items is never nil, so an
// empty result encodes as [].
type AccountsResponse struct {
	Items []AccountResponse `json:"items"`
}
