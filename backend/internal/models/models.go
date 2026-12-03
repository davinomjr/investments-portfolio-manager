package models

type ImportJobResponse struct {
	ID        int64  `json:"id"`
	Source    string `json:"source"`
	Status    string `json:"status"`
	Detail    string `json:"detail,omitempty"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type PositionResponse struct {
	Ticker         string   `json:"ticker"`
	CompanyName    string   `json:"company_name,omitempty"`
	AssetType      string   `json:"asset_type"`
	Quantity       float64  `json:"quantity"`
	AvgPrice       float64  `json:"avg_price"`
	AvgPriceManual bool     `json:"avg_price_manual"`
	Currency       string   `json:"currency"`
	Broker         string   `json:"broker,omitempty"`
	Source         string   `json:"source"`
	LastUpdated    string   `json:"last_updated"`
	Hidden         bool     `json:"hidden"`
	MarketValueBRL float64  `json:"market_value_brl"`
	CostBasisBRL   float64  `json:"cost_basis_brl"`
	LastPrice      *float64 `json:"last_price"`
	DayChangePct   *float64 `json:"day_change_pct"`
	PnLBRL         float64  `json:"pnl_brl"`
	PnLPct         *float64 `json:"pnl_pct"`
	QuoteStatus    string   `json:"quote_status"`
	QuoteFetchedAt string   `json:"quote_fetched_at,omitempty"`
}

type PortfolioHistoryPoint struct {
	Date           string             `json:"date"`
	MarketValueBRL float64            `json:"market_value_brl"`
	CostBasisBRL   float64            `json:"cost_basis_brl"`
	ByAssetType    map[string]float64 `json:"by_asset_type"`
}

type PortfolioHistoryResponse struct {
	Points []PortfolioHistoryPoint `json:"points"`
}

type AllocationItem struct {
	Ticker      string  `json:"ticker"`
	CompanyName string  `json:"company_name,omitempty"`
	AssetType   string  `json:"asset_type"`
	Source      string  `json:"source"`
	MarketValue float64 `json:"market_value"`
	Weight      float64 `json:"weight"`
}

type PortfolioResponse struct {
	TotalPositions     int              `json:"total_positions"`
	EstimatedCostBasis float64          `json:"estimated_cost_basis"`
	MarketValueBRL     float64          `json:"market_value_brl"`
	PnLBRL             float64          `json:"pnl_brl"`
	PnLPct             *float64         `json:"pnl_pct"`
	QuotesStatus       string           `json:"quotes_status"`
	Allocations        []AllocationItem `json:"allocations"`
}

type QuarterlyResultItem struct {
	Ticker      string           `json:"ticker"`
	CompanyName string           `json:"company_name,omitempty"`
	AssetType   string           `json:"asset_type"`
	ReportDate  string           `json:"report_date,omitempty"`
	Revenue          *float64         `json:"revenue"`
	NetIncome        *float64         `json:"net_income"`
	NetMargin        *float64         `json:"net_margin"`
	DividendYield12M *float64         `json:"dividend_yield_12m"`
	Sentiment   *TickerSentiment `json:"sentiment"`
	Highlights  []string         `json:"highlights"`
	Status      string           `json:"status"`
	Message     string           `json:"message,omitempty"`
}

type QuarterlyResultsResponse struct {
	Provider   string                `json:"provider"`
	Configured bool                  `json:"configured"`
	Message    string                `json:"message,omitempty"`
	Items      []QuarterlyResultItem `json:"items"`
}

type MonteCarloParams struct {
	Years          int     `json:"years"`
	Simulations    int     `json:"simulations"`
	ExpectedReturn float64 `json:"expected_return"`
	Volatility     float64 `json:"volatility"`
}

type MonteCarloYearPoint struct {
	Year         int     `json:"year"`
	P10          float64 `json:"p10"`
	P50          float64 `json:"p50"`
	P90          float64 `json:"p90"`
	Average      float64 `json:"average"`
	BestCase     float64 `json:"best_case"`
	WorstCase    float64 `json:"worst_case"`
	ProbPositive float64 `json:"prob_positive"`
}

type MonteCarloResponse struct {
	InitialValue float64               `json:"initial_value"`
	Params       MonteCarloParams      `json:"params"`
	Timeline     []MonteCarloYearPoint `json:"timeline"`
	Message      string                `json:"message"`
}

type HoldingPayload struct {
	Ticker       string  `json:"ticker"`
	Quantity     float64 `json:"quantity"`
	AveragePrice float64 `json:"average_price"`
	Broker       string  `json:"broker"`
	AssetType    string  `json:"asset_type"`
	Currency     string  `json:"currency"`
	CompanyName  string  `json:"company_name"`
	TaxID        string  `json:"tax_id"`
	// LastPrice is the source's current unit price (Pluggy). Stored as the
	// asset's quote: the price of record for assets without a market quote
	// (fixed income, funds) and a fallback for the rest.
	LastPrice float64 `json:"last_price,omitempty"`
}

type WorkerImportResponse struct {
	Holdings []HoldingPayload `json:"holdings"`
	Source   string           `json:"source"`
}

type TrackedAsset struct {
	AssetID     int64
	Ticker      string
	AssetType   string
	CompanyName string
	TaxID       string
}

type FIIResultItem struct {
	Ticker          string   `json:"ticker"`
	CompanyName     string   `json:"company_name,omitempty"`
	AssetType       string   `json:"asset_type"`
	Price           *float64 `json:"price"`
	DividendYield   *float64 `json:"dividend_yield"`
	PVP             *float64 `json:"pvp"`
	FFOYield        *float64 `json:"ffo_yield"`
	DividendPerUnit *float64 `json:"dividend_per_unit"`
	CapRate         *float64 `json:"cap_rate"`
	VacancyRate     *float64 `json:"vacancy_rate"`
	AvgDailyVolume  *float64 `json:"avg_daily_volume"`
	Status          string   `json:"status"`
	Message         string   `json:"message,omitempty"`
}

type FIIResultsResponse struct {
	Items []FIIResultItem `json:"items"`
}

type SentimentSource struct {
	SourceType  string   `json:"source_type"`
	Provider    string   `json:"provider"`
	Title       string   `json:"title"`
	URL         string   `json:"url"`
	PublishedAt string   `json:"published_at,omitempty"`
	Excerpt     string   `json:"excerpt,omitempty"`
	Score       *float64 `json:"score"`
	Weight      float64  `json:"weight"`
}

type TickerSentiment struct {
	Status          string            `json:"status"`
	Label           string            `json:"label,omitempty"`
	Score           *float64          `json:"score"`
	Confidence      *float64          `json:"confidence"`
	Trend           string            `json:"trend,omitempty"`
	SourceCount     int               `json:"source_count"`
	LastRefreshedAt string            `json:"last_refreshed_at,omitempty"`
	IsStale         bool              `json:"is_stale"`
	Message         string            `json:"message,omitempty"`
	Sources         []SentimentSource `json:"sources"`
}

// RemovedPosition is a position held recently (per the daily snapshots) that
// is no longer stored, e.g. one a sync removed.
type RemovedPosition struct {
	Ticker      string  `json:"ticker"`
	CompanyName string  `json:"company_name,omitempty"`
	AssetType   string  `json:"asset_type"`
	Currency    string  `json:"currency"`
	Quantity    float64 `json:"quantity"`
	AvgPrice    float64 `json:"avg_price"`
	MarketValue float64 `json:"market_value_brl"`
	LastSeen    string  `json:"last_seen"`
}
