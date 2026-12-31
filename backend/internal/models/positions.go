package models

// PriceDateMeaning says what the date of a price is.
type PriceDateMeaning string

const (
	// PriceDateTable is the day of the Tesouro price table.
	PriceDateTable PriceDateMeaning = "price_table_date"
	// PriceDateRecorded is the day the app recorded the price.
	PriceDateRecorded PriceDateMeaning = "recorded_by_app"
)

// ValuedPosition is a position without the figures that would mislead: a nil figure is unknown.
// AvgPrice and LastPrice are in the position's currency, the BRL figures in reais.
type ValuedPosition struct {
	Ticker         string   `json:"ticker"`
	CompanyName    string   `json:"company_name,omitempty"`
	AssetType      string   `json:"asset_type"`
	Broker         string   `json:"broker,omitempty"`
	Currency       string   `json:"currency"`
	Quantity       float64  `json:"quantity"`
	AvgPrice       *float64 `json:"avg_price"`
	AvgPriceManual bool     `json:"avg_price_manual"`
	LastPrice      *float64 `json:"last_price"`
	CostBRL        *float64 `json:"cost_brl"`
	// CostNullReason is empty when the cost is real.
	CostNullReason CostReason `json:"cost_null_reason,omitempty"`
	ValueBRL       *float64   `json:"value_brl"`
	// Weight is the fraction of the priced total, nil with no price or a total of zero or less.
	Weight       *float64 `json:"weight"`
	DayChangePct *float64 `json:"day_change_pct"`
	PnLBRL       *float64 `json:"pnl_brl"`
	PnLPct       *float64 `json:"pnl_pct"`
	// PriceDate is nil with no price, and for a price whose date is unknown.
	PriceDate        *string          `json:"price_date"`
	PriceDateMeaning PriceDateMeaning `json:"price_date_meaning,omitempty"`
	PriceOld         bool             `json:"price_old"`
	// MissingFromLatestSync means the latest completed sync of its source did not write it.
	MissingFromLatestSync bool `json:"missing_from_latest_sync,omitempty"`
}

// UsedRate is the dollar rate the BRL figures were worked out with. Date is nil for the fixed estimate.
type UsedRate struct {
	Rate   float64 `json:"rate"`
	Source string  `json:"source"`
	Date   *string `json:"date"`
	Old    bool    `json:"old"`
}

// PortfolioTotals adds up the positions. A nil figure is unknown.
type PortfolioTotals struct {
	// ValueBRL covers the priced positions only.
	ValueBRL              *float64 `json:"value_brl"`
	UnpricedPositions     int      `json:"unpriced_positions"`
	MissingFromLatestSync int      `json:"missing_from_latest_sync"`
	// CostBRL, PnLBRL and PnLPct cover only the positions that have both a price and a real cost.
	CostBRL *float64 `json:"cost_brl"`
	PnLBRL  *float64 `json:"pnl_brl"`
	PnLPct  *float64 `json:"pnl_pct"`
	// ProfitShare is the fraction of ValueBRL those positions make up, nil outside 0 to 1.
	ProfitShare *float64 `json:"profit_share"`
}

// AssetTypeTotal is the part of the portfolio stored under one asset type.
type AssetTypeTotal struct {
	AssetType         string   `json:"asset_type"`
	ValueBRL          *float64 `json:"value_brl"`
	Weight            *float64 `json:"weight"`
	UnpricedPositions int      `json:"unpriced_positions"`
}

// PositionList is the valued positions with the state of the syncs that bring them.
type PositionList struct {
	Syncs InvestmentSyncs
	ValuedPositions
}

// ValuedPositions is every stored position, their totals and the dollar rate used for them.
type ValuedPositions struct {
	Positions  []ValuedPosition `json:"positions"`
	DollarRate UsedRate         `json:"dollar_rate"`
	Totals     PortfolioTotals  `json:"totals"`
	// ByAssetType is ordered by asset type.
	ByAssetType []AssetTypeTotal `json:"by_asset_type"`
}
