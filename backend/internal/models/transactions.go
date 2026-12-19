package models

// TransactionResponse is one synced Pluggy transaction as GET /transactions
// returns it. Amounts are returned as stored: bank and card sign conventions
// differ (a bank DEBIT is negative, a card DEBIT is positive), so the API
// does not normalise them. Nullable columns are pointers: a NULL or empty
// date/text column is null and a stored 0 stays 0.
type TransactionResponse struct {
	ID                    string   `json:"id"`
	AccountID             string   `json:"account_id"`
	Date                  string   `json:"date"`
	PurchaseDate          *string  `json:"purchase_date"`
	BillPostDate          *string  `json:"bill_post_date"`
	BillForecastMonth     *string  `json:"bill_forecast_month"`
	Description           string   `json:"description"`
	DescriptionRaw        string   `json:"description_raw"`
	Amount                float64  `json:"amount"`
	AmountAccountCurrency *float64 `json:"amount_account_currency"`
	Currency              string   `json:"currency"`
	Type                  string   `json:"type"`
	Status                string   `json:"status"`
	// Category is the effective category: the user's override when one
	// exists, otherwise PluggyCategory.
	Category          string  `json:"category"`
	PluggyCategory    string  `json:"pluggy_category"`
	Override          *string `json:"override"`
	PluggyCategoryID  string  `json:"pluggy_category_id"`
	InstallmentNumber *int    `json:"installment_number"`
	TotalInstallments *int    `json:"total_installments"`
	BillID            *string `json:"bill_id"`
	OwnTransfer       bool    `json:"own_transfer"`
	PaymentMethod     string  `json:"payment_method"`
	PayeeMCC          string  `json:"payee_mcc"`
	OperationType     string  `json:"operation_type"`
	UpdatedAt         *string `json:"updated_at"`
	SyncedAt          string  `json:"synced_at"`
}

// TransactionsResponse is the GET /transactions body. Items is never nil, so
// an empty page encodes as []. Total counts every row that matches the
// filters, not only the rows on this page.
type TransactionsResponse struct {
	Items    []TransactionResponse `json:"items"`
	Total    int                   `json:"total"`
	Page     int                   `json:"page"`
	PageSize int                   `json:"page_size"`
}
