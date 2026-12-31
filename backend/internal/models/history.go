package models

// HistoryQuery asks for the portfolio's value over a range of days, written as 2006-01-02.
// An empty To is today, an empty From gives the 12 months ending with To's.
type HistoryQuery struct {
	From  string
	To    string
	Daily bool
}

// HistoryList is the portfolio's past value with the state of the syncs that bring positions.
type HistoryList struct {
	Syncs   InvestmentSyncs `json:"-"`
	From    string          `json:"from"`
	To      string          `json:"to"`
	Points  []ValuePoint    `json:"points"`
	Removed []RemovedValue  `json:"removed"`
}

// ValuePoint is the value stored for one day, in total and by asset type.
type ValuePoint struct {
	Date        string             `json:"date"`
	ValueBRL    float64            `json:"value_brl"`
	ByAssetType map[string]float64 `json:"by_asset_type"`
}

// RemovedValue is a recently removed position. ValueBRL is nil when it had no price.
type RemovedValue struct {
	Ticker      string   `json:"ticker"`
	CompanyName string   `json:"company_name,omitempty"`
	AssetType   string   `json:"asset_type"`
	Currency    string   `json:"currency"`
	Quantity    float64  `json:"quantity"`
	ValueBRL    *float64 `json:"value_brl"`
	LastSeen    string   `json:"last_seen"`
}
