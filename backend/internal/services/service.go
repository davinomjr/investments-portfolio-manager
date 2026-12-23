package services

import (
	"archive/zip"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"math"
	"math/rand"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/encoding/charmap"
	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
)

type Service struct {
	DB     *sql.DB
	Config config.Config
	Client *http.Client

	// now, when set, supplies the current time to the Pluggy accounts sync
	// (window dates and run stamps); nil means time.Now. Tests inject it.
	now func() time.Time

	fxMu        sync.Mutex
	fxRate      float64
	fxFetchedAt time.Time
	fxFailedAt  time.Time
	fxFetchMu   sync.Mutex // one FX fetch at a time

	quotesMu      sync.RWMutex
	quotesCache   map[string]quoteCacheEntry
	quoteFailures map[string]time.Time // ticker → last failed fetch
	yahooResolved map[string]string    // ticker → Yahoo symbol that worked

	tdMu         sync.Mutex
	tdSnapshot   map[string]tdProduct
	tdSnapshotAt time.Time
	tdRefreshing bool

	snapshotMu sync.Mutex

	// jobStartMu makes "is a job of this source running?" and the creation of
	// the new job one step. It is held by the scheduler (runSource) and by
	// ImportPluggyAccounts for every job start, and never during a run.
	jobStartMu sync.Mutex

	// CashflowRules are the resolved CASHFLOW_RULES, set once at startup. Nil means no rules.
	CashflowRules []db.ResolvedCashflowRule
}

func New(db *sql.DB, cfg config.Config) *Service {
	return &Service{
		DB:            db,
		Config:        cfg,
		Client:        &http.Client{Timeout: 60 * time.Second},
		quotesCache:   map[string]quoteCacheEntry{},
		quoteFailures: map[string]time.Time{},
		yahooResolved: map[string]string{},
	}
}

func ParseMonteCarloParams(yearsRaw, simulationsRaw, expectedReturnRaw, volatilityRaw string) models.MonteCarloParams {
	params := models.MonteCarloParams{}
	if years, err := strconv.Atoi(strings.TrimSpace(yearsRaw)); err == nil {
		params.Years = years
	}
	if simulations, err := strconv.Atoi(strings.TrimSpace(simulationsRaw)); err == nil {
		params.Simulations = simulations
	}
	if expectedReturn, err := strconv.ParseFloat(strings.TrimSpace(expectedReturnRaw), 64); err == nil {
		params.ExpectedReturn = normalizeRate(expectedReturn)
	}
	if volatility, err := strconv.ParseFloat(strings.TrimSpace(volatilityRaw), 64); err == nil {
		params.Volatility = math.Abs(normalizeRate(volatility))
	}
	return params
}

func normalizeRate(value float64) float64 {
	if math.Abs(value) > 1 {
		return value / 100
	}
	return value
}

func (s *Service) ibkrConfigured() error {
	if s.Config.IBKRFlexToken == "" || s.Config.IBKRFlexQueryID == "" {
		return fmt.Errorf("IBKR_FLEX_TOKEN and IBKR_FLEX_QUERY_ID must be configured")
	}
	return nil
}

// ImportIBKR starts an IBKR Flex sync in the background (202 + job).
func (s *Service) ImportIBKR(ctx context.Context) (models.ImportJobResponse, error) {
	if err := s.ibkrConfigured(); err != nil {
		return models.ImportJobResponse{}, err
	}
	jobID, job, err := s.createJob(ctx, "ibkr", "running", "IBKR import started")
	if err != nil {
		return models.ImportJobResponse{}, err
	}
	go func() { _ = s.runIBKRJob(context.Background(), jobID) }()
	return job, nil
}

// runIBKRJob runs an IBKR sync synchronously, recording the outcome on jobID.
func (s *Service) runIBKRJob(ctx context.Context, jobID int64) error {
	holdings, err := s.runWorkerWithEnv(ctx, []string{"import-ibkr", "--json"}, map[string]string{
		"IBKR_FLEX_TOKEN":    s.Config.IBKRFlexToken,
		"IBKR_FLEX_QUERY_ID": s.Config.IBKRFlexQueryID,
	})
	if err == nil {
		err = s.upsertHoldings(ctx, holdings, "ibkr")
	}
	if err != nil {
		// Redact once so the log, the job record and the scheduler's own
		// log line (which prints the returned error) never carry the token.
		err = errors.New(s.redactIBKRSecrets(err.Error()))
		log.Printf("ibkr sync job %d failed: %v", jobID, err)
		s.updateJob(ctx, jobID, "failed", err.Error())
		return err
	}
	log.Printf("ibkr sync job %d completed: %d positions", jobID, len(holdings))
	s.updateJob(ctx, jobID, "completed", fmt.Sprintf("Imported %d positions from IBKR", len(holdings)))
	s.snapshotAfterImport()
	return nil
}

// redactIBKRSecrets keeps the Flex token out of log lines.
func (s *Service) redactIBKRSecrets(msg string) string {
	if s.Config.IBKRFlexToken == "" {
		return msg
	}
	return strings.ReplaceAll(msg, s.Config.IBKRFlexToken, "<redacted>")
}

// lastCompletedImport returns when the newest completed job for source
// finished; ok is false when that source never completed a sync.
func (s *Service) lastCompletedImport(ctx context.Context, source string) (time.Time, bool, error) {
	var updated string
	err := s.DB.QueryRowContext(ctx, `SELECT updated_at FROM import_jobs WHERE source=? AND status='completed' ORDER BY id DESC LIMIT 1`, source).Scan(&updated)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	t, err := time.Parse(time.RFC3339, updated)
	if err != nil {
		return time.Time{}, false, err
	}
	return t, true, nil
}

func (s *Service) GetPositions(ctx context.Context) ([]models.PositionResponse, error) {
	return s.loadEnrichedPositions(ctx)
}

// loadEnrichedPositions returns every stored position with cost basis, market
// value (using real-time quotes when available), and P&L fields populated.
// Returns positions ordered by most-recently-updated first.
func (s *Service) loadEnrichedPositions(ctx context.Context) ([]models.PositionResponse, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT a.id, a.ticker, COALESCE(am.company_name,''), a.asset_type, p.quantity, p.avg_price, p.avg_price_manual IS NOT NULL, a.currency, COALESCE(p.broker,''), p.source, p.last_updated, p.hidden
		FROM positions p
		JOIN assets a ON a.id = p.asset_id
		LEFT JOIN asset_metadata am ON am.asset_id = a.id
		ORDER BY datetime(p.last_updated) DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type rowData struct {
		assetID int64
		pos     models.PositionResponse
	}
	rowsData := make([]rowData, 0)
	requests := make([]quoteRequest, 0)
	for rows.Next() {
		var rd rowData
		if err := rows.Scan(&rd.assetID, &rd.pos.Ticker, &rd.pos.CompanyName, &rd.pos.AssetType, &rd.pos.Quantity, &rd.pos.AvgPrice, &rd.pos.AvgPriceManual, &rd.pos.Currency, &rd.pos.Broker, &rd.pos.Source, &rd.pos.LastUpdated, &rd.pos.Hidden); err != nil {
			return nil, err
		}
		rowsData = append(rowsData, rd)
		if isQuotableAssetType(rd.pos.AssetType) {
			requests = append(requests, quoteRequest{AssetID: rd.assetID, Ticker: rd.pos.Ticker, Currency: rd.pos.Currency, AssetType: rd.pos.AssetType})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	usdToBRL := s.getUSDToBRL(ctx)
	fetchStart := time.Now()
	quotes := s.FetchQuotes(ctx, requests)
	if d := time.Since(fetchStart); d > 200*time.Millisecond {
		log.Printf("quote fan-out: %d requests, %d resolved, %v", len(requests), len(quotes), d.Round(time.Millisecond))
	}
	// Assets without a market quote (fixed income, funds) are valued at the
	// price their import last reported, if any.
	for _, rd := range rowsData {
		if isQuotableAssetType(rd.pos.AssetType) {
			continue
		}
		if q, ok := s.loadDBQuote(ctx, rd.assetID, rd.pos.Ticker); ok {
			q.Stale = !q.FetchedAt.IsZero() && time.Since(q.FetchedAt) > importPriceMaxAge
			if quotes == nil {
				quotes = map[string]Quote{}
			}
			quotes[rd.pos.Ticker] = q
		}
	}

	out := make([]models.PositionResponse, 0, len(rowsData))
	for _, rd := range rowsData {
		item := rd.pos
		fx := 1.0
		if item.Currency == "USD" {
			fx = usdToBRL
		}
		item.CostBasisBRL = item.Quantity * item.AvgPrice * fx
		if q, ok := quotes[item.Ticker]; ok && q.LastPrice > 0 {
			last := q.LastPrice
			item.LastPrice = &last
			item.MarketValueBRL = item.Quantity * last * fx
			if q.PreviousClose > 0 {
				change := (last - q.PreviousClose) / q.PreviousClose * 100
				item.DayChangePct = &change
			}
			if q.Stale {
				item.QuoteStatus = "stale"
			} else {
				item.QuoteStatus = "live"
			}
			if !q.FetchedAt.IsZero() {
				item.QuoteFetchedAt = q.FetchedAt.UTC().Format(time.RFC3339)
			}
		} else {
			item.MarketValueBRL = item.CostBasisBRL
			item.QuoteStatus = "missing"
		}
		item.PnLBRL = item.MarketValueBRL - item.CostBasisBRL
		if item.CostBasisBRL > 0 {
			pct := item.PnLBRL / item.CostBasisBRL * 100
			item.PnLPct = &pct
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Service) SetPositionsVisibility(ctx context.Context, visible bool) error {
	hidden := 0
	if !visible {
		hidden = 1
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE positions SET hidden = ?`, hidden)
	return err
}

// fallbackUSDToBRL is used when the FX API is unreachable and no rate has
// been cached yet. A 1.0 fallback (the old behavior) silently treats USD
// holdings as BRL and distorts allocation weights, so we pick a recent
// realistic rate instead.
const fallbackUSDToBRL = 5.5

// usdToBRLCacheTTL caps how often the FX API is hit. A cached rate is reused
// within this window so /portfolio doesn't make an outbound request on every
// page load.
const usdToBRLCacheTTL = time.Hour

// getUSDToBRL returns the USD→BRL exchange rate, cached in memory for
// usdToBRLCacheTTL. On API failure it returns the most recent cached rate,
// or fallbackUSDToBRL if the API has never succeeded.
func (s *Service) getUSDToBRL(ctx context.Context) float64 {
	if rate, ok := s.cachedUSDToBRL(); ok {
		return rate
	}
	// Serialise fetches so concurrent page loads (/portfolio + /positions)
	// don't each hit the FX APIs; later callers reuse the first result.
	s.fxFetchMu.Lock()
	defer s.fxFetchMu.Unlock()
	if rate, ok := s.cachedUSDToBRL(); ok {
		return rate
	}

	rate, err := s.fetchUSDToBRL(ctx)
	s.fxMu.Lock()
	defer s.fxMu.Unlock()
	if err != nil {
		log.Printf("usd-brl fetch failed: %v", err)
		s.fxFailedAt = time.Now()
		if s.fxRate > 0 {
			return s.fxRate
		}
		return fallbackUSDToBRL
	}
	s.fxRate = rate
	s.fxFetchedAt = time.Now()
	return rate
}

// cachedUSDToBRL returns a rate without hitting the network: the cached rate
// while fresh, or — right after a failed fetch — the last known (or
// fallback) rate, so a rate-limited API isn't retried on every request.
func (s *Service) cachedUSDToBRL() (float64, bool) {
	s.fxMu.Lock()
	defer s.fxMu.Unlock()
	if s.fxRate > 0 && time.Since(s.fxFetchedAt) < usdToBRLCacheTTL {
		return s.fxRate, true
	}
	if !s.fxFailedAt.IsZero() && time.Since(s.fxFailedAt) < fxFailureBackoff {
		if s.fxRate > 0 {
			return s.fxRate, true
		}
		return fallbackUSDToBRL, true
	}
	return 0, false
}

// fxFailureBackoff is how long after a failed FX fetch we skip retrying.
const fxFailureBackoff = 15 * time.Minute

func (s *Service) fetchUSDToBRL(ctx context.Context) (float64, error) {
	if r, err := s.fetchUSDToBRLAwesome(ctx); err == nil {
		return r, nil
	} else {
		log.Printf("usd-brl awesomeapi failed: %v; trying frankfurter", err)
	}
	return s.fetchUSDToBRLFrankfurter(ctx)
}

func (s *Service) fetchUSDToBRLAwesome(ctx context.Context) (float64, error) {
	type awesomeResp struct {
		USDBRL struct {
			Bid string `json:"bid"`
		} `json:"USDBRL"`
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://economia.awesomeapi.com.br/json/last/USD-BRL", nil)
	if err != nil {
		return 0, err
	}
	resp, err := s.Client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return 0, fmt.Errorf("status %d", resp.StatusCode)
	}
	var data awesomeResp
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return 0, err
	}
	rate, err := strconv.ParseFloat(data.USDBRL.Bid, 64)
	if err != nil {
		return 0, err
	}
	if rate <= 0 {
		return 0, fmt.Errorf("non-positive rate %v", rate)
	}
	return rate, nil
}

func (s *Service) fetchUSDToBRLFrankfurter(ctx context.Context) (float64, error) {
	type frankfurterResp struct {
		Rates map[string]float64 `json:"rates"`
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.frankfurter.dev/v1/latest?from=USD&to=BRL", nil)
	if err != nil {
		return 0, err
	}
	resp, err := s.Client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return 0, fmt.Errorf("status %d", resp.StatusCode)
	}
	var data frankfurterResp
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return 0, err
	}
	rate := data.Rates["BRL"]
	if rate <= 0 {
		return 0, fmt.Errorf("non-positive rate %v", rate)
	}
	return rate, nil
}

func (s *Service) GetPortfolio(ctx context.Context) (models.PortfolioResponse, error) {
	positions, err := s.loadEnrichedPositions(ctx)
	if err != nil {
		return models.PortfolioResponse{}, err
	}

	costBasis := 0.0
	marketValue := 0.0
	liveCount := 0
	missingCount := 0
	staleCount := 0
	allocations := make([]models.AllocationItem, 0, len(positions))
	for _, p := range positions {
		costBasis += p.CostBasisBRL
		marketValue += p.MarketValueBRL
		switch p.QuoteStatus {
		case "live":
			liveCount++
		case "stale":
			staleCount++
		case "missing":
			// Funds and international bonds have no quote source at all;
			// they shouldn't make the dashboard read "Partial quotes".
			if isQuotableAssetType(p.AssetType) {
				missingCount++
			}
		}
		allocations = append(allocations, models.AllocationItem{
			Ticker:      p.Ticker,
			CompanyName: p.CompanyName,
			AssetType:   p.AssetType,
			Source:      p.Source,
			MarketValue: p.MarketValueBRL,
		})
	}
	for i := range allocations {
		if marketValue > 0 {
			allocations[i].Weight = allocations[i].MarketValue / marketValue
		}
	}
	sort.Slice(allocations, func(i, j int) bool { return allocations[i].MarketValue > allocations[j].MarketValue })

	pnl := marketValue - costBasis
	var pnlPct *float64
	if costBasis > 0 {
		pct := pnl / costBasis * 100
		pnlPct = &pct
	}

	status := "live"
	switch {
	case liveCount == 0 && staleCount == 0:
		status = "unavailable"
	case missingCount > 0 || staleCount > 0:
		status = "partial"
	}

	return models.PortfolioResponse{
		TotalPositions:     len(positions),
		EstimatedCostBasis: costBasis,
		MarketValueBRL:     marketValue,
		PnLBRL:             pnl,
		PnLPct:             pnlPct,
		QuotesStatus:       status,
		Allocations:        allocations,
	}, nil
}

func (s *Service) GetMonteCarloSimulation(ctx context.Context, params models.MonteCarloParams) (models.MonteCarloResponse, error) {
	portfolio, err := s.GetPortfolio(ctx)
	if err != nil {
		return models.MonteCarloResponse{}, err
	}
	initial := portfolio.EstimatedCostBasis
	if params.Years <= 0 {
		params.Years = 10
	}
	if params.Simulations <= 0 {
		params.Simulations = 1000
	}
	if params.ExpectedReturn == 0 {
		params.ExpectedReturn = 0.10
	}
	if params.Volatility == 0 {
		params.Volatility = 0.18
	}
	if params.Years > 40 {
		params.Years = 40
	}
	if params.Simulations > 20000 {
		params.Simulations = 20000
	}
	if params.Volatility < 0 {
		params.Volatility = math.Abs(params.Volatility)
	}
	if params.Volatility > 3 {
		params.Volatility = 3
	}
	if params.ExpectedReturn < -0.99 {
		params.ExpectedReturn = -0.99
	}
	if params.ExpectedReturn > 3 {
		params.ExpectedReturn = 3
	}
	if initial <= 0 {
		return models.MonteCarloResponse{
			InitialValue: 0,
			Params:       params,
			Timeline:     []models.MonteCarloYearPoint{},
			Message:      "Import positions first so the simulator has an initial portfolio value.",
		}, nil
	}

	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	paths := make([][]float64, params.Years)
	for year := 0; year < params.Years; year++ {
		paths[year] = make([]float64, params.Simulations)
	}

	drift := params.ExpectedReturn - 0.5*params.Volatility*params.Volatility
	for i := 0; i < params.Simulations; i++ {
		value := initial
		for year := 0; year < params.Years; year++ {
			z := rng.NormFloat64()
			shock := math.Exp(drift + params.Volatility*z)
			value *= shock
			paths[year][i] = value
		}
	}

	timeline := make([]models.MonteCarloYearPoint, 0, params.Years)
	for year := 0; year < params.Years; year++ {
		values := append([]float64(nil), paths[year]...)
		sort.Float64s(values)
		sum := 0.0
		positive := 0
		for _, v := range values {
			sum += v
			if v >= initial {
				positive++
			}
		}
		idx10 := int(math.Floor(float64(len(values)-1) * 0.10))
		idx50 := int(math.Floor(float64(len(values)-1) * 0.50))
		idx90 := int(math.Floor(float64(len(values)-1) * 0.90))
		timeline = append(timeline, models.MonteCarloYearPoint{
			Year:         year + 1,
			P10:          values[idx10],
			P50:          values[idx50],
			P90:          values[idx90],
			Average:      sum / float64(len(values)),
			BestCase:     values[len(values)-1],
			WorstCase:    values[0],
			ProbPositive: float64(positive) / float64(len(values)),
		})
	}

	return models.MonteCarloResponse{
		InitialValue: initial,
		Params:       params,
		Timeline:     timeline,
		Message:      "Annualized geometric Brownian motion simulation using current cost basis as the starting value.",
	}, nil
}

func (s *Service) GetLatestQuarterlyResults(ctx context.Context) (models.QuarterlyResultsResponse, error) {
	tracked, err := s.loadTrackedAssets(ctx)
	if err != nil {
		return models.QuarterlyResultsResponse{}, err
	}
	if len(tracked) == 0 {
		return models.QuarterlyResultsResponse{
			Provider: "cvm_itr", Configured: true, Message: "No stock positions were found in the imported portfolio.", Items: []models.QuarterlyResultItem{},
		}, nil
	}
	needsMetadata := true
	for _, item := range tracked {
		if item.CompanyName != "" || item.TaxID != "" {
			needsMetadata = false
			break
		}
	}
	if needsMetadata {
		items := make([]models.QuarterlyResultItem, 0, len(tracked))
		for _, asset := range tracked {
			items = append(items, models.QuarterlyResultItem{
				Ticker: asset.Ticker, AssetType: asset.AssetType, Highlights: []string{}, Status: "metadata_missing", Message: "Issuer metadata is missing for this position.",
			})
		}
		return models.QuarterlyResultsResponse{
			Provider: "cvm_itr", Configured: true, Message: "Issuer metadata is missing; run a Pluggy sync so company names are stored before CVM matching runs.", Items: items,
		}, nil
	}
	rows, year, err := s.loadLatestITRRows(ctx)
	if err != nil || len(rows) == 0 {
		items := make([]models.QuarterlyResultItem, 0, len(tracked))
		for _, asset := range tracked {
			items = append(items, models.QuarterlyResultItem{
				Ticker: asset.Ticker, CompanyName: asset.CompanyName, AssetType: asset.AssetType, Highlights: []string{}, Status: "unavailable", Message: "CVM ITR dataset unavailable.",
			})
		}
		return models.QuarterlyResultsResponse{Provider: "cvm_itr", Configured: true, Message: "CVM quarterly files could not be loaded right now.", Items: items}, nil
	}
	taxIndex := indexByTaxID(rows)
	nameIndex := indexByName(rows)
	tickers := make([]string, 0, len(tracked))
	for _, asset := range tracked {
		tickers = append(tickers, asset.Ticker)
	}
	dyMap := s.fetchFundamentusDividendYields(ctx, tickers)
	items := make([]models.QuarterlyResultItem, 0, len(tracked))
	for _, asset := range tracked {
		items = append(items, s.buildQuarterlyResult(ctx, asset, taxIndex, nameIndex, dyMap))
	}
	return models.QuarterlyResultsResponse{
		Provider:   "cvm_itr",
		Configured: true,
		Message:    fmt.Sprintf("Source: CVM ITR %d. Latest reported quarter is inferred from filing periods.", year),
		Items:      items,
	}, nil
}

func (s *Service) GetTickerSentiment(ctx context.Context, ticker string) (*models.TickerSentiment, error) {
	var asset models.TrackedAsset
	err := s.DB.QueryRowContext(ctx, `
		SELECT a.id, a.ticker, a.asset_type, COALESCE(m.company_name,''), COALESCE(m.tax_id,'')
		FROM assets a
		LEFT JOIN asset_metadata m ON m.asset_id = a.id
		WHERE a.ticker=?`, strings.ToUpper(ticker)).
		Scan(&asset.AssetID, &asset.Ticker, &asset.AssetType, &asset.CompanyName, &asset.TaxID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	sentiment := s.GetOrRefreshSentiment(ctx, asset)
	return sentiment, nil
}

func (s *Service) GetLatestImportJob(ctx context.Context, sources []string) (models.ImportJobResponse, error) {
	var resp models.ImportJobResponse
	query := `SELECT id, source, status, COALESCE(detail,''), created_at, updated_at FROM import_jobs`
	args := []any{}
	if len(sources) > 0 {
		placeholders := strings.Repeat("?,", len(sources))
		placeholders = placeholders[:len(placeholders)-1]
		query += " WHERE source IN (" + placeholders + ")"
		for _, src := range sources {
			args = append(args, src)
		}
	}
	query += " ORDER BY id DESC LIMIT 1"
	err := s.DB.QueryRowContext(ctx, query, args...).
		Scan(&resp.ID, &resp.Source, &resp.Status, &resp.Detail, &resp.CreatedAt, &resp.UpdatedAt)
	if err != nil {
		return models.ImportJobResponse{}, err
	}
	return resp, nil
}

func (s *Service) createJob(ctx context.Context, source, status, detail string) (int64, models.ImportJobResponse, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	result, err := s.DB.ExecContext(ctx, `INSERT INTO import_jobs(source,status,detail,created_at,updated_at) VALUES(?,?,?,?,?)`, source, status, detail, now, now)
	if err != nil {
		return 0, models.ImportJobResponse{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, models.ImportJobResponse{}, err
	}
	return id, models.ImportJobResponse{ID: id, Source: source, Status: status, Detail: detail, CreatedAt: now, UpdatedAt: now}, nil
}

func (s *Service) updateJob(ctx context.Context, id int64, status, detail string) (models.ImportJobResponse, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := s.DB.ExecContext(ctx, `UPDATE import_jobs SET status=?, detail=?, updated_at=? WHERE id=?`, status, detail, now, id); err != nil {
		return models.ImportJobResponse{}, err
	}
	var resp models.ImportJobResponse
	err := s.DB.QueryRowContext(ctx, `SELECT id, source, status, COALESCE(detail,''), created_at, updated_at FROM import_jobs WHERE id=?`, id).
		Scan(&resp.ID, &resp.Source, &resp.Status, &resp.Detail, &resp.CreatedAt, &resp.UpdatedAt)
	return resp, err
}

func (s *Service) runWorkerWithEnv(ctx context.Context, args []string, extraEnv map[string]string) ([]models.HoldingPayload, error) {
	workerCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	go func() {
		select {
		case <-ctx.Done():
			cancel()
		case <-workerCtx.Done():
		}
	}()
	all := append([]string{"-m", s.Config.WorkerModule}, args...)
	cmd := exec.CommandContext(workerCtx, s.Config.WorkerPython, all...)
	cmd.Dir = s.Config.WorkerDir
	env := os.Environ()
	for k, v := range extraEnv {
		env = append(env, k+"="+v)
	}
	cmd.Env = env
	output, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(output))
		if msg == "" {
			msg = err.Error()
		}
		return nil, errors.New(msg)
	}
	var payload models.WorkerImportResponse
	if err := json.Unmarshal(output, &payload); err != nil {
		return nil, err
	}
	for i := range payload.Holdings {
		payload.Holdings[i].Ticker = strings.ToUpper(payload.Holdings[i].Ticker)
		if payload.Holdings[i].Currency == "" {
			payload.Holdings[i].Currency = "USD"
		}
	}
	return payload.Holdings, nil
}

var importTickerDenylist = map[string]struct{}{
	"CDB4268T1LL": {},
}

func (s *Service) upsertHoldings(ctx context.Context, holdings []models.HoldingPayload, source string) error {
	return s.upsertHoldingsMode(ctx, holdings, source, true)
}

// upsertHoldingsMode writes holdings for source. With removeMissing, the
// source's positions absent from holdings are deleted (subject to the
// incomplete-import guard); without it, they are left untouched so the caller
// can decide (Pluggy only removes positions it explicitly reports as sold).
func (s *Service) upsertHoldingsMode(ctx context.Context, holdings []models.HoldingPayload, source string, removeMissing bool) error {
	filtered := make([]models.HoldingPayload, 0, len(holdings))
	for _, h := range holdings {
		if _, skip := importTickerDenylist[h.Ticker]; skip {
			continue
		}
		filtered = append(filtered, h)
	}
	holdings = filtered
	if len(holdings) == 0 {
		return nil
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UTC().Format(time.RFC3339)
	seenAssetIDs := make([]int64, 0, len(holdings))
	for _, holding := range holdings {
		var assetID int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM assets WHERE ticker=?`, holding.Ticker).Scan(&assetID)
		if errors.Is(err, sql.ErrNoRows) {
			res, err := tx.ExecContext(ctx, `INSERT INTO assets(ticker,asset_type,currency) VALUES(?,?,?)`, holding.Ticker, holding.AssetType, defaultString(holding.Currency, "BRL"))
			if err != nil {
				return err
			}
			assetID, _ = res.LastInsertId()
		} else if err != nil {
			return err
		} else {
			if _, err := tx.ExecContext(ctx, `UPDATE assets SET asset_type=?, currency=? WHERE id=?`, holding.AssetType, defaultString(holding.Currency, "BRL"), assetID); err != nil {
				return err
			}
		}

		var metadataID int64
		err = tx.QueryRowContext(ctx, `SELECT id FROM asset_metadata WHERE asset_id=?`, assetID).Scan(&metadataID)
		if errors.Is(err, sql.ErrNoRows) {
			if _, err := tx.ExecContext(ctx, `INSERT INTO asset_metadata(asset_id, company_name, tax_id, last_updated) VALUES(?,?,?,?)`, assetID, nullIfEmpty(holding.CompanyName), nullIfEmpty(holding.TaxID), now); err != nil {
				return err
			}
		} else if err == nil {
			if _, err := tx.ExecContext(ctx, `UPDATE asset_metadata SET company_name=COALESCE(?, company_name), tax_id=COALESCE(?, tax_id), last_updated=? WHERE asset_id=?`, nullIfEmpty(holding.CompanyName), nullIfEmpty(holding.TaxID), now, assetID); err != nil {
				return err
			}
		} else {
			return err
		}

		var posID int64
		err = tx.QueryRowContext(ctx, `SELECT id FROM positions WHERE user_id=? AND asset_id=?`, s.Config.DefaultUserID, assetID).Scan(&posID)
		if errors.Is(err, sql.ErrNoRows) {
			if _, err := tx.ExecContext(ctx, `INSERT INTO positions(user_id,asset_id,quantity,avg_price,broker,source,last_updated) VALUES(?,?,?,?,?,?,?)`, s.Config.DefaultUserID, assetID, holding.Quantity, holding.AveragePrice, nullIfEmpty(holding.Broker), source, now); err != nil {
				return err
			}
		} else if err == nil {
			if _, err := tx.ExecContext(ctx, `UPDATE positions SET quantity=?, avg_price=COALESCE(avg_price_manual, ?), broker=COALESCE(?, broker), source=?, last_updated=? WHERE id=?`, holding.Quantity, holding.AveragePrice, nullIfEmpty(holding.Broker), source, now, posID); err != nil {
				return err
			}
		} else {
			return err
		}
		if holding.LastPrice > 0 {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO asset_quotes(asset_id, last_price, previous_close, currency, fetched_at)
				VALUES(?, ?, NULL, ?, ?)
				ON CONFLICT(asset_id) DO UPDATE SET
					last_price = excluded.last_price,
					currency = excluded.currency,
					fetched_at = excluded.fetched_at`,
				assetID, holding.LastPrice, defaultString(holding.Currency, "BRL"), now); err != nil {
				return err
			}
		}
		seenAssetIDs = append(seenAssetIDs, assetID)
	}

	if !removeMissing {
		return tx.Commit()
	}

	var existingCount int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM positions WHERE user_id=? AND source=?`, s.Config.DefaultUserID, source).Scan(&existingCount); err != nil {
		return err
	}
	staleCount := existingCount - len(seenAssetIDs)
	// A sync that would wipe out a large slice of previously known positions
	// almost always means the extractor returned an incomplete holdings list
	// (partial page load, failed download, table pagination, parser miss) —
	// not that the user actually sold most of their portfolio in one sync.
	// Refuse to delete in that case rather than silently destroying data.
	// The absolute floor keeps small, legitimate sell-offs (e.g. 1 of 2
	// positions) from being blocked.
	if staleCount >= minStaleCountForGuard && float64(staleCount)/float64(existingCount) > maxStalePositionRatio {
		return fmt.Errorf(
			"refusing to remove %d of %d existing '%s' positions: this sync only returned %d holdings, which looks like an incomplete import rather than real sell-offs — no changes were made, please retry the sync",
			staleCount, existingCount, source, len(holdings),
		)
	}

	placeholders := strings.Repeat("?,", len(seenAssetIDs))
	placeholders = placeholders[:len(placeholders)-1]
	args := make([]any, 0, len(seenAssetIDs)+2)
	args = append(args, s.Config.DefaultUserID, source)
	for _, id := range seenAssetIDs {
		args = append(args, id)
	}
	query := fmt.Sprintf(`DELETE FROM positions WHERE user_id=? AND source=? AND asset_id NOT IN (%s)`, placeholders)
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return err
	}

	return tx.Commit()
}

// maxStalePositionRatio caps the fraction of a source's existing positions
// that a single sync is allowed to delete as "no longer present". Above this,
// combined with minStaleCountForGuard, the sync is treated as incomplete
// rather than a legitimate mass sell-off.
const maxStalePositionRatio = 0.3

// minStaleCountForGuard is the smallest number of positions the ratio guard
// above will act on, so selling 1 of 2 holdings (a small, legitimate 50%
// drop) is never blocked.
const minStaleCountForGuard = 3

// SetManualAvgPrice stores a user-entered average price for a ticker. Syncs
// keep it instead of overwriting with the source's value. A nil price clears
// the override (the next sync restores the source's value).
func (s *Service) SetManualAvgPrice(ctx context.Context, ticker string, price *float64) error {
	ticker = strings.ToUpper(strings.TrimSpace(ticker))
	if price != nil && *price <= 0 {
		return fmt.Errorf("avg_price must be positive")
	}
	var res sql.Result
	var err error
	if price == nil {
		res, err = s.DB.ExecContext(ctx, `UPDATE positions SET avg_price_manual=NULL WHERE user_id=? AND asset_id=(SELECT id FROM assets WHERE ticker=?)`, s.Config.DefaultUserID, ticker)
	} else {
		res, err = s.DB.ExecContext(ctx, `UPDATE positions SET avg_price_manual=?, avg_price=? WHERE user_id=? AND asset_id=(SELECT id FROM assets WHERE ticker=?)`, *price, *price, s.Config.DefaultUserID, ticker)
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrPositionNotFound
	}
	return nil
}

// ErrPositionNotFound is returned when a ticker has no stored position.
var ErrPositionNotFound = errors.New("position not found")

// removedPositionsLookbackDays is how far back the daily snapshots are
// searched for positions that are no longer held.
const removedPositionsLookbackDays = 14

// ErrPositionExists is returned when restoring a ticker that is still held.
var ErrPositionExists = errors.New("position already exists")

// RecentlyRemovedPositions lists tickers present in a daily snapshot within
// the lookback window that are not currently held, with their last snapshot.
func (s *Service) RecentlyRemovedPositions(ctx context.Context) ([]models.RemovedPosition, error) {
	since := time.Now().In(snapshotLocation).AddDate(0, 0, -removedPositionsLookbackDays).Format("2006-01-02")
	rows, err := s.DB.QueryContext(ctx, `
		SELECT ps.ticker, COALESCE(am.company_name, ''), ps.asset_type, ps.currency, ps.quantity, ps.avg_price, ps.market_value_brl, ps.snapshot_date
		FROM position_snapshots ps
		JOIN (SELECT ticker, MAX(snapshot_date) AS d FROM position_snapshots WHERE snapshot_date >= ? GROUP BY ticker) latest
			ON latest.ticker = ps.ticker AND latest.d = ps.snapshot_date
		LEFT JOIN assets a ON a.ticker = ps.ticker
		LEFT JOIN asset_metadata am ON am.asset_id = a.id
		LEFT JOIN dismissed_removed_positions d ON d.ticker = ps.ticker
		WHERE ps.ticker NOT IN (
			SELECT a2.ticker FROM positions p JOIN assets a2 ON a2.id = p.asset_id WHERE p.user_id = ?
		)
		AND (d.last_seen IS NULL OR d.last_seen < ps.snapshot_date)
		ORDER BY ps.market_value_brl DESC`, since, s.Config.DefaultUserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]models.RemovedPosition, 0)
	for rows.Next() {
		var r models.RemovedPosition
		if err := rows.Scan(&r.Ticker, &r.CompanyName, &r.AssetType, &r.Currency, &r.Quantity, &r.AvgPrice, &r.MarketValue, &r.LastSeen); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// importPriceMaxAge is how old an import-reported price may be before the
// position is shown as stale (syncs run at least daily).
const importPriceMaxAge = 48 * time.Hour

// RemovePosition deletes a held position (any source) on the user's request,
// e.g. a holding the source no longer reports, and keeps it out of the
// "Recently removed" list. A sync that still reports it will add it back.
func (s *Service) RemovePosition(ctx context.Context, ticker string) error {
	ticker = strings.ToUpper(strings.TrimSpace(ticker))
	res, err := s.DB.ExecContext(ctx, `DELETE FROM positions WHERE user_id=? AND asset_id IN (SELECT id FROM assets WHERE ticker=?)`, s.Config.DefaultUserID, ticker)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrPositionNotFound
	}
	if err := s.DismissRemovedPosition(ctx, ticker); err != nil && !errors.Is(err, ErrPositionNotFound) {
		return err
	}
	s.snapshotAfterImport()
	return nil
}

// DismissRemovedPosition hides a removed position from the "Recently
// removed" list. It reappears only if the ticker is held and removed again.
func (s *Service) DismissRemovedPosition(ctx context.Context, ticker string) error {
	ticker = strings.ToUpper(strings.TrimSpace(ticker))
	removed, err := s.RecentlyRemovedPositions(ctx)
	if err != nil {
		return err
	}
	for _, r := range removed {
		if r.Ticker != ticker {
			continue
		}
		_, err := s.DB.ExecContext(ctx, `
			INSERT INTO dismissed_removed_positions(ticker, last_seen, dismissed_at) VALUES(?, ?, ?)
			ON CONFLICT(ticker) DO UPDATE SET last_seen = excluded.last_seen, dismissed_at = excluded.dismissed_at`,
			ticker, r.LastSeen, time.Now().UTC().Format(time.RFC3339))
		return err
	}
	return ErrPositionNotFound
}

// RestorePosition re-creates a removed position from its most recent daily
// snapshot (within the lookback window). Brazilian holdings come back as
// source 'pluggy', international ones as 'ibkr', so the next sync of that
// source keeps managing them.
func (s *Service) RestorePosition(ctx context.Context, ticker string) error {
	ticker = strings.ToUpper(strings.TrimSpace(ticker))
	removed, err := s.RecentlyRemovedPositions(ctx)
	if err != nil {
		return err
	}
	var snap *models.RemovedPosition
	for i := range removed {
		if removed[i].Ticker == ticker {
			snap = &removed[i]
			break
		}
	}
	if snap == nil {
		var held int
		if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM positions p JOIN assets a ON a.id = p.asset_id WHERE p.user_id=? AND a.ticker=?`, s.Config.DefaultUserID, ticker).Scan(&held); err != nil {
			return err
		}
		if held > 0 {
			return ErrPositionExists
		}
		return ErrPositionNotFound
	}
	source := "pluggy"
	if strings.HasPrefix(snap.AssetType, "international_") || snap.Currency == "USD" {
		source = "ibkr"
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var assetID int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM assets WHERE ticker=?`, ticker).Scan(&assetID)
	if errors.Is(err, sql.ErrNoRows) {
		res, err := tx.ExecContext(ctx, `INSERT INTO assets(ticker,asset_type,currency) VALUES(?,?,?)`, ticker, snap.AssetType, defaultString(snap.Currency, "BRL"))
		if err != nil {
			return err
		}
		assetID, _ = res.LastInsertId()
	} else if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := tx.ExecContext(ctx, `INSERT INTO positions(user_id,asset_id,quantity,avg_price,source,last_updated) VALUES(?,?,?,?,?,?)`,
		s.Config.DefaultUserID, assetID, snap.Quantity, snap.AvgPrice, source, now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.snapshotAfterImport()
	return nil
}

// positionTickersBySource lists the tickers of every position from source.
func (s *Service) positionTickersBySource(ctx context.Context, source string) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT a.ticker FROM positions p JOIN assets a ON a.id = p.asset_id WHERE p.user_id=? AND p.source=? ORDER BY a.ticker`, s.Config.DefaultUserID, source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]string, 0)
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// positionTypesBySource maps each of source's position tickers to its asset type.
func (s *Service) positionTypesBySource(ctx context.Context, source string) (map[string]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT a.ticker, a.asset_type FROM positions p JOIN assets a ON a.id = p.asset_id WHERE p.user_id=? AND p.source=?`, s.Config.DefaultUserID, source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var t, typ string
		if err := rows.Scan(&t, &typ); err != nil {
			return nil, err
		}
		out[t] = typ
	}
	return out, rows.Err()
}

// removePositionsByTickers deletes source's positions for the given tickers,
// returning how many rows went away.
func (s *Service) removePositionsByTickers(ctx context.Context, source string, tickers []string) (int64, error) {
	if len(tickers) == 0 {
		return 0, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(tickers)), ",")
	args := make([]any, 0, len(tickers)+2)
	args = append(args, s.Config.DefaultUserID, source)
	for _, t := range tickers {
		args = append(args, t)
	}
	res, err := s.DB.ExecContext(ctx, `DELETE FROM positions WHERE user_id=? AND source=? AND asset_id IN (SELECT id FROM assets WHERE ticker IN (`+placeholders+`))`, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// removePositionsBySource deletes every position from one import source,
// returning how many rows went away. Used to drop leftover B3 positions now
// that Pluggy (Open Finance) is the only source for Brazilian holdings.
func (s *Service) removePositionsBySource(ctx context.Context, source string) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM positions WHERE user_id=? AND source=?`, s.Config.DefaultUserID, source)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func nullIfEmpty(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

type cvmRow map[string]string

func (s *Service) loadTrackedAssets(ctx context.Context) ([]models.TrackedAsset, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT DISTINCT a.id, a.ticker, a.asset_type, COALESCE(m.company_name,''), COALESCE(m.tax_id,'')
		FROM assets a
		JOIN positions p ON p.asset_id = a.id
		LEFT JOIN asset_metadata m ON m.asset_id = a.id
		WHERE a.currency='BRL' AND a.asset_type IN ('stock','bdr')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.TrackedAsset
	for rows.Next() {
		var item models.TrackedAsset
		if err := rows.Scan(&item.AssetID, &item.Ticker, &item.AssetType, &item.CompanyName, &item.TaxID); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Service) loadLatestITRRows(ctx context.Context) ([]cvmRow, int, error) {
	year := time.Now().Year()
	for _, candidate := range []int{year, year - 1, year - 2} {
		path, err := s.ensureITRZip(ctx, candidate)
		if err != nil {
			continue
		}
		rows, err := readDRERows(path)
		if err == nil && len(rows) > 0 {
			return rows, candidate, nil
		}
	}
	return nil, 0, errors.New("no ITR rows available")
}

func (s *Service) ensureITRZip(ctx context.Context, year int) (string, error) {
	if err := os.MkdirAll(s.Config.DataCacheDir, 0o755); err != nil {
		return "", err
	}
	target := filepath.Join(s.Config.DataCacheDir, fmt.Sprintf("itr_cia_aberta_%d.zip", year))
	if _, err := os.Stat(target); err == nil {
		return target, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/itr_cia_aberta_%d.zip", s.Config.CVMITRBaseURL, year), nil)
	if err != nil {
		return "", err
	}
	resp, err := s.Client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("cvm returned status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	return target, os.WriteFile(target, body, 0o644)
}

func readDRERows(zipPath string) ([]cvmRow, error) {
	reader, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	var files []*zip.File
	for _, file := range reader.File {
		if strings.Contains(file.Name, "DRE_con") {
			files = append(files, file)
		}
	}
	if len(files) == 0 {
		for _, file := range reader.File {
			if strings.Contains(file.Name, "DRE_ind") {
				files = append(files, file)
			}
		}
	}
	var rows []cvmRow
	for _, file := range files {
		rc, err := file.Open()
		if err != nil {
			return nil, err
		}
		content, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return nil, err
		}
		reader := csv.NewReader(strings.NewReader(decodeLatin1(content)))
		reader.Comma = ';'
		reader.LazyQuotes = true
		headers, err := reader.Read()
		if err != nil {
			return nil, err
		}
		for {
			record, err := reader.Read()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, err
			}
			row := cvmRow{}
			for i, header := range headers {
				if i < len(record) {
					row[header] = strings.TrimSpace(record[i])
				}
			}
			rows = append(rows, row)
		}
	}
	return rows, nil
}

func indexByTaxID(rows []cvmRow) map[string][]cvmRow {
	out := map[string][]cvmRow{}
	for _, row := range rows {
		taxID := normalizeTaxID(row["CNPJ_CIA"])
		if taxID == "" {
			continue
		}
		out[taxID] = append(out[taxID], row)
	}
	return out
}

func indexByName(rows []cvmRow) map[string][]cvmRow {
	out := map[string][]cvmRow{}
	for _, row := range rows {
		key := normalizeCompanyName(row["DENOM_CIA"])
		if key == "" {
			continue
		}
		out[key] = append(out[key], row)
	}
	return out
}

// fetchFundamentusDividendYields fetches the trailing dividend yield for each
// ticker from Fundamentus concurrently. It returns an empty map (never nil)
// so callers can degrade gracefully when data is unavailable.
func (s *Service) fetchFundamentusDividendYields(ctx context.Context, tickers []string) map[string]*float64 {
	out := make(map[string]*float64, len(tickers))
	if len(tickers) == 0 {
		return out
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, ticker := range tickers {
		wg.Add(1)
		go func(t string) {
			defer wg.Done()
			dy := s.scrapeFundamentusDY(ctx, t)
			if dy != nil {
				mu.Lock()
				out[strings.ToUpper(t)] = dy
				mu.Unlock()
			}
		}(ticker)
	}
	wg.Wait()
	return out
}

// scrapeFundamentusDY fetches a single ticker page from Fundamentus and
// extracts the "Div. Yield" value. Returns nil on any error.
func (s *Service) scrapeFundamentusDY(ctx context.Context, ticker string) *float64 {
	url := "https://www.fundamentus.com.br/detalhes.php?papel=" + strings.ToUpper(ticker)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		log.Printf("fundamentus: build request %s: %v", ticker, err)
		return nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36")
	resp, err := s.Client.Do(req)
	if err != nil {
		log.Printf("fundamentus: request %s: %v", ticker, err)
		return nil
	}
	defer resp.Body.Close()
	decoder := charmap.ISO8859_1.NewDecoder()
	reader := decoder.Reader(resp.Body)
	body, err := io.ReadAll(reader)
	if err != nil {
		log.Printf("fundamentus: read %s: %v", ticker, err)
		return nil
	}
	html := string(body)
	anchor := `<span class="txt">Div. Yield</span>`
	idx := strings.Index(html, anchor)
	if idx < 0 {
		log.Printf("fundamentus: Div. Yield not found for %s", ticker)
		return nil
	}
	sub := html[idx+len(anchor):]
	spanIdx := strings.Index(sub, `<span class="txt">`)
	if spanIdx < 0 {
		return nil
	}
	sub = sub[spanIdx+len(`<span class="txt">`):]
	endIdx := strings.Index(sub, "</span>")
	if endIdx < 0 {
		return nil
	}
	raw := strings.TrimSpace(sub[:endIdx]) // e.g. "7,3%"
	raw = strings.ReplaceAll(raw, "%", "")
	raw = strings.ReplaceAll(raw, ",", ".")
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		log.Printf("fundamentus: parse DY %q for %s: %v", raw, ticker, err)
		return nil
	}
	return &v
}

type fiiScrapedData struct {
	DividendYield   *float64
	PVP             *float64
	FFOYield        *float64
	DividendPerUnit *float64
	CapRate         *float64
	VacancyRate     *float64
	AvgDailyVolume  *float64
}

func (s *Service) scrapeFundamentusFII(ctx context.Context, ticker string) *fiiScrapedData {
	url := "https://www.fundamentus.com.br/detalhes.php?papel=" + strings.ToUpper(ticker)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		log.Printf("fundamentus fii: build request %s: %v", ticker, err)
		return nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36")
	resp, err := s.Client.Do(req)
	if err != nil {
		log.Printf("fundamentus fii: request %s: %v", ticker, err)
		return nil
	}
	defer resp.Body.Close()
	decoder := charmap.ISO8859_1.NewDecoder()
	reader := decoder.Reader(resp.Body)
	body, err := io.ReadAll(reader)
	if err != nil {
		log.Printf("fundamentus fii: read %s: %v", ticker, err)
		return nil
	}
	html := string(body)
	out := &fiiScrapedData{}
	out.DividendYield = scrapeFundamentusField(html, "Div. Yield", true)
	out.PVP = scrapeFundamentusField(html, "P/VP", false)
	out.FFOYield = scrapeFundamentusField(html, "FFO Yield", true)
	out.DividendPerUnit = scrapeFundamentusField(html, "Dividendo/cota", false)
	out.CapRate = scrapeFundamentusField(html, "Cap Rate", true)
	out.VacancyRate = scrapeFundamentusField(html, "Vacância Média", true)
	out.AvgDailyVolume = scrapeFundamentusVolume(html, "Vol $ méd (2m)")
	if out.DividendYield == nil && out.PVP == nil && out.FFOYield == nil && out.DividendPerUnit == nil {
		return nil
	}
	return out
}

// scrapeFundsExplorerFII fetches public FII metrics from fundsexplorer.com.br.
// It is more production-friendly than Status Invest on Railway.
func (s *Service) scrapeFundsExplorerFII(ctx context.Context, ticker string) *fiiScrapedData {
	url := "https://www.fundsexplorer.com.br/funds/" + strings.ToLower(ticker)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		log.Printf("fundsexplorer fii: build request %s: %v", ticker, err)
		return nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")
	req.Header.Set("Accept-Language", "pt-BR,pt;q=0.9")
	resp, err := s.Client.Do(req)
	if err != nil {
		log.Printf("fundsexplorer fii: request %s: %v", ticker, err)
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		log.Printf("fundsexplorer fii: unexpected status %s for %s", resp.Status, ticker)
		return nil
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Printf("fundsexplorer fii: read %s: %v", ticker, err)
		return nil
	}
	text := normalizeStatusInvestText(string(body))
	out := &fiiScrapedData{
		DividendYield:   scrapeFundsExplorerPercent(text, "dividend yield", "patrimonio liquido"),
		PVP:             scrapeFundsExplorerNumber(text, "p/vp", "vale a pena investir"),
		DividendPerUnit: scrapeFundsExplorerCurrency(text, "ultimo rendimento", "dividend yield"),
		AvgDailyVolume:  scrapeFundsExplorerAbbrevCurrency(text, "liquidez media diaria", "ultimo rendimento"),
	}
	if out.DividendYield == nil && out.PVP == nil {
		log.Printf("fundsexplorer fii: no parsable data for %s status=%s final_url=%s", ticker, resp.Status, resp.Request.URL.String())
		return nil
	}
	return out
}

// fundamentusValueWindow returns the plain-text content following a
// "<span class="txt">label</span>" anchor, bounded to a short window and with
// all markup stripped. A previous version grabbed the raw contents of
// whatever "<span class="txt">" tag happened to come next, which silently
// returns the wrong number whenever Fundamentus wraps the value cell in an
// extra element first (a conditional highlight span, a help-tooltip icon,
// etc.) — that's how fields like "Vacância Média" could resolve to an
// unrelated value elsewhere on the page instead of the adjacent data cell.
// Stripping tags and reading the first matching token from a tight window is
// resilient to that markup drifting.
func fundamentusValueWindow(rawHTML, label string) string {
	anchor := `<span class="txt">` + label + `</span>`
	// Use LastIndex because some fields (e.g. "Div. Yield", "P/VP") appear in both the
	// general stock section and the FII-specific section of detalhes.php. The last
	// occurrence is always the FII section, which carries the correct trailing 12M values.
	idx := strings.LastIndex(rawHTML, anchor)
	if idx < 0 {
		return ""
	}
	window := rawHTML[idx+len(anchor):]
	if len(window) > 300 {
		window = window[:300]
	}
	noTags := regexp.MustCompile(`(?s)<[^>]+>`).ReplaceAllString(window, " ")
	return html.UnescapeString(noTags)
}

func scrapeFundamentusField(htmlBody, label string, isPercent bool) *float64 {
	text := fundamentusValueWindow(htmlBody, label)
	if text == "" {
		return nil
	}
	if isPercent {
		return findFirstPercent(text)
	}
	return findFirstNumber(text)
}

// scrapeFundamentusVolume scrapes a volume/currency field where dots are
// thousands separators (e.g. "6.100.890") rather than decimal points.
func scrapeFundamentusVolume(htmlBody, label string) *float64 {
	text := fundamentusValueWindow(htmlBody, label)
	if text == "" {
		return nil
	}
	match := regexp.MustCompile(`(-|[0-9]{1,3}(?:\.[0-9]{3})+(?:,[0-9]+)?|[0-9]+(?:,[0-9]+)?)`).FindStringSubmatch(text)
	if len(match) < 2 || match[1] == "-" {
		return nil
	}
	raw := strings.ReplaceAll(match[1], ".", "")
	raw = strings.ReplaceAll(raw, ",", ".")
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return nil
	}
	return &v
}

func findFirstPercent(text string) *float64 {
	match := regexp.MustCompile(`(-|[0-9]{1,3}(?:\.[0-9]{3})*(?:,[0-9]+)?|[0-9]+(?:,[0-9]+)?)\s*%`).FindStringSubmatch(text)
	if len(match) < 2 || match[1] == "-" {
		return nil
	}
	return parseBrazilianNumber(match[1])
}

// scrapeStatusInvestFII fetches primary FII metrics from statusinvest.com.br.
// Fundamentus remains the fallback when Status Invest is unavailable.
func (s *Service) scrapeStatusInvestFII(ctx context.Context, ticker string) *fiiScrapedData {
	url := "https://statusinvest.com.br/fundos-imobiliarios/" + strings.ToLower(ticker)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		log.Printf("statusinvest fii: build request %s: %v", ticker, err)
		return nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")
	req.Header.Set("Accept-Language", "pt-BR,pt;q=0.9")
	resp, err := s.Client.Do(req)
	if err != nil {
		log.Printf("statusinvest fii: request %s: %v", ticker, err)
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		log.Printf("statusinvest fii: unexpected status %s for %s", resp.Status, ticker)
		return nil
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Printf("statusinvest fii: read %s: %v", ticker, err)
		return nil
	}
	html := string(body)
	text := normalizeStatusInvestText(html)
	out := &fiiScrapedData{}
	out.DividendYield = scrapeStatusInvestDividendYield(text)
	out.PVP = scrapeStatusInvestPVP(text)
	out.DividendPerUnit = scrapeStatusInvestLastDividend(text)
	out.AvgDailyVolume = scrapeStatusInvestLiquidity(text)
	out.VacancyRate = scrapeStatusInvestVacancy(text)
	// FFO Yield and Cap Rate are not published on Status Invest.
	if out.DividendYield == nil && out.PVP == nil {
		logStatusInvestNoData(ticker, resp, text, html)
		return nil
	}
	return out
}

func logStatusInvestNoData(ticker string, resp *http.Response, normalizedText, rawHTML string) {
	snippet := normalizedText
	if len(snippet) > 240 {
		snippet = snippet[:240]
	}
	flags := []string{}
	for _, marker := range []string{
		"cloudflare",
		"attention required",
		"captcha",
		"access denied",
		"forbidden",
		"blocked",
		"bot",
		"challenge",
		"just a moment",
	} {
		if strings.Contains(normalizedText, marker) || strings.Contains(strings.ToLower(rawHTML), marker) {
			flags = append(flags, marker)
		}
	}
	log.Printf(
		"statusinvest fii: no parsable data for %s status=%s final_url=%s has_dividend_yield=%t has_pvp=%t has_ultimo_rendimento=%t has_liquidez=%t flags=%v snippet=%q",
		ticker,
		resp.Status,
		resp.Request.URL.String(),
		strings.Contains(normalizedText, "dividend yield"),
		strings.Contains(normalizedText, "p/vp"),
		strings.Contains(normalizedText, "ultimo rendimento"),
		strings.Contains(normalizedText, "liquidez media diaria"),
		flags,
		snippet,
	)
}

func normalizeStatusInvestText(rawHTML string) string {
	withoutScripts := regexp.MustCompile(`(?is)<script[^>]*>.*?</script>`).ReplaceAllString(rawHTML, " ")
	withoutStyles := regexp.MustCompile(`(?is)<style[^>]*>.*?</style>`).ReplaceAllString(withoutScripts, " ")
	textOnly := regexp.MustCompile(`(?s)<[^>]+>`).ReplaceAllString(withoutStyles, " ")
	textOnly = html.UnescapeString(textOnly)
	textOnly = strings.ToLower(textOnly)
	textOnly = strings.NewReplacer(
		"á", "a",
		"à", "a",
		"ã", "a",
		"â", "a",
		"é", "e",
		"ê", "e",
		"í", "i",
		"ó", "o",
		"ô", "o",
		"õ", "o",
		"ú", "u",
		"ç", "c",
	).Replace(textOnly)
	return strings.Join(strings.Fields(textOnly), " ")
}

func scrapeStatusInvestDividendYield(text string) *float64 {
	section := statusInvestSection(text, "dividend yield", "valorizacao (12m)")
	return findLastPercent(section)
}

func scrapeStatusInvestPVP(text string) *float64 {
	section := statusInvestSection(text, "p/vp", "valor em caixa")
	return findFirstNumber(section)
}

func scrapeStatusInvestLastDividend(text string) *float64 {
	section := statusInvestSection(text, "ultimo rendimento", "proximo rendimento")
	return findFirstCurrency(section)
}

func scrapeStatusInvestLiquidity(text string) *float64 {
	section := statusInvestSection(text, "liquidez media diaria", "participacao no ifix")
	return findFirstCurrency(section)
}

func scrapeStatusInvestVacancy(text string) *float64 {
	section := statusInvestSection(text, "vacancia", "numero de imoveis")
	if section == "" {
		section = statusInvestSection(text, "vacancia", "gestao")
	}
	return findLastPercent(section)
}

func statusInvestSection(text, start, end string) string {
	startIdx := strings.Index(text, start)
	if startIdx < 0 {
		return ""
	}
	sub := text[startIdx:]
	endIdx := strings.Index(sub, end)
	if endIdx < 0 {
		return sub
	}
	return sub[:endIdx]
}

func findLastPercent(text string) *float64 {
	matches := regexp.MustCompile(`([0-9]{1,3}(?:\.[0-9]{3})*(?:,[0-9]+)?|[0-9]+(?:,[0-9]+)?)\s*%`).FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return nil
	}
	return parseBrazilianNumber(matches[len(matches)-1][1])
}

func findFirstNumber(text string) *float64 {
	match := regexp.MustCompile(`(-|[0-9]{1,3}(?:\.[0-9]{3})*(?:,[0-9]+)?|[0-9]+(?:,[0-9]+)?)`).FindStringSubmatch(text)
	if len(match) < 2 || match[1] == "-" {
		return nil
	}
	return parseBrazilianNumber(match[1])
}

func findFirstCurrency(text string) *float64 {
	match := regexp.MustCompile(`r\$\s*(-|[0-9]{1,3}(?:\.[0-9]{3})*(?:,[0-9]+)?|[0-9]+(?:,[0-9]+)?)`).FindStringSubmatch(text)
	if len(match) < 2 || match[1] == "-" {
		return nil
	}
	return parseBrazilianNumber(match[1])
}

func parseBrazilianNumber(raw string) *float64 {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "-" {
		return nil
	}
	if strings.Contains(raw, ",") {
		raw = strings.ReplaceAll(raw, ".", "")
		raw = strings.ReplaceAll(raw, ",", ".")
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return nil
	}
	return &v
}

func scrapeFundsExplorerPercent(text, start, end string) *float64 {
	section := statusInvestSection(text, start, end)
	match := regexp.MustCompile(`([0-9]{1,3}(?:\.[0-9]{3})*(?:,[0-9]+)?|[0-9]+(?:,[0-9]+)?)\s*%`).FindStringSubmatch(section)
	if len(match) < 2 {
		return nil
	}
	return parseBrazilianNumber(match[1])
}

func scrapeFundsExplorerNumber(text, start, end string) *float64 {
	section := statusInvestSection(text, start, end)
	return findFirstNumber(section)
}

func scrapeFundsExplorerCurrency(text, start, end string) *float64 {
	section := statusInvestSection(text, start, end)
	return findFirstCurrency(section)
}

func scrapeFundsExplorerAbbrevCurrency(text, start, end string) *float64 {
	section := statusInvestSection(text, start, end)
	match := regexp.MustCompile(`([0-9]{1,3}(?:,[0-9]+)?)\s*([kmb])`).FindStringSubmatch(section)
	if len(match) < 3 {
		return findFirstCurrency(section)
	}
	value := parseBrazilianNumber(match[1])
	if value == nil {
		return nil
	}
	multiplier := 1.0
	switch match[2] {
	case "k":
		multiplier = 1_000
	case "m":
		multiplier = 1_000_000
	case "b":
		multiplier = 1_000_000_000
	}
	v := *value * multiplier
	return &v
}

func fillFIIMissingSupplementalFields(dst, src *fiiScrapedData) {
	if dst == nil || src == nil {
		return
	}
	if dst.FFOYield == nil {
		dst.FFOYield = src.FFOYield
	}
	if dst.CapRate == nil {
		dst.CapRate = src.CapRate
	}
	if dst.VacancyRate == nil {
		dst.VacancyRate = src.VacancyRate
	}
}

func (s *Service) fetchFIIMetrics(ctx context.Context, tickers []string) map[string]*fiiScrapedData {
	out := make(map[string]*fiiScrapedData, len(tickers))
	if len(tickers) == 0 {
		return out
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, ticker := range tickers {
		wg.Add(1)
		go func(t string) {
			defer wg.Done()
			data := s.scrapeFundsExplorerFII(ctx, t)
			fundamentus := s.scrapeFundamentusFII(ctx, t)
			if data != nil {
				fillFIIMissingSupplementalFields(data, fundamentus)
			}
			if data == nil {
				log.Printf("fundsexplorer fii: no data for %s, falling back to Fundamentus", t)
				data = fundamentus
			}
			if data != nil {
				mu.Lock()
				out[strings.ToUpper(t)] = data
				mu.Unlock()
			}
		}(ticker)
	}
	wg.Wait()
	return out
}

func (s *Service) GetLatestFIIResults(ctx context.Context) (models.FIIResultsResponse, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT DISTINCT a.id, a.ticker, a.asset_type, COALESCE(m.company_name,''), COALESCE(m.tax_id,'')
		FROM positions p JOIN assets a ON p.asset_id = a.id
		LEFT JOIN asset_metadata m ON a.id = m.asset_id
		WHERE a.currency='BRL' AND a.asset_type IN ('fii','etf_or_fii','fund') AND a.ticker LIKE '%11'`)
	if err != nil {
		return models.FIIResultsResponse{}, err
	}
	defer rows.Close()
	var tracked []models.TrackedAsset
	for rows.Next() {
		var item models.TrackedAsset
		if err := rows.Scan(&item.AssetID, &item.Ticker, &item.AssetType, &item.CompanyName, &item.TaxID); err != nil {
			return models.FIIResultsResponse{}, err
		}
		tracked = append(tracked, item)
	}
	if err := rows.Err(); err != nil {
		return models.FIIResultsResponse{}, err
	}
	if len(tracked) == 0 {
		return models.FIIResultsResponse{Items: []models.FIIResultItem{}}, nil
	}
	tickers := make([]string, 0, len(tracked))
	quoteRequests := make([]quoteRequest, 0, len(tracked))
	for _, asset := range tracked {
		tickers = append(tickers, asset.Ticker)
		quoteRequests = append(quoteRequests, quoteRequest{AssetID: asset.AssetID, Ticker: asset.Ticker, Currency: "BRL", AssetType: asset.AssetType})
	}
	metricsMap := s.fetchFIIMetrics(ctx, tickers)
	quotes := s.FetchQuotes(ctx, quoteRequests)
	items := make([]models.FIIResultItem, 0, len(tracked))
	for _, asset := range tracked {
		scraped := metricsMap[strings.ToUpper(asset.Ticker)]
		item := models.FIIResultItem{
			Ticker:      asset.Ticker,
			CompanyName: asset.CompanyName,
			AssetType:   asset.AssetType,
			Status:      "ok",
		}
		if q, ok := quotes[asset.Ticker]; ok && q.LastPrice > 0 {
			price := q.LastPrice
			item.Price = &price
		}
		if scraped != nil {
			item.DividendYield = scraped.DividendYield
			item.PVP = scraped.PVP
			item.FFOYield = scraped.FFOYield
			item.DividendPerUnit = scraped.DividendPerUnit
			item.CapRate = scraped.CapRate
			item.VacancyRate = scraped.VacancyRate
			item.AvgDailyVolume = scraped.AvgDailyVolume
		} else {
			item.Status = "unavailable"
			item.Message = "Fundamentus data could not be loaded for this FII."
		}
		items = append(items, item)
	}
	return models.FIIResultsResponse{Items: items}, nil
}

func (s *Service) buildQuarterlyResult(ctx context.Context, asset models.TrackedAsset, taxIndex map[string][]cvmRow, nameIndex map[string][]cvmRow, dyMap map[string]*float64) models.QuarterlyResultItem {
	sentiment := s.GetOrRefreshSentiment(ctx, asset)
	var companyRows []cvmRow
	if asset.TaxID != "" {
		companyRows = taxIndex[asset.TaxID]
	}
	if len(companyRows) == 0 && asset.CompanyName != "" {
		companyRows = matchCompanyRows(asset.CompanyName, nameIndex)
	}
	if len(companyRows) == 0 {
		return models.QuarterlyResultItem{Ticker: asset.Ticker, CompanyName: asset.CompanyName, AssetType: asset.AssetType, Sentiment: sentiment, Highlights: []string{}, Status: "unavailable", Message: "No matching company was found in CVM ITR data for this holding."}
	}
	quarterRows := selectLatestQuarterRows(companyRows)
	if len(quarterRows) == 0 {
		return models.QuarterlyResultItem{Ticker: asset.Ticker, CompanyName: asset.CompanyName, AssetType: asset.AssetType, Sentiment: sentiment, Highlights: []string{}, Status: "unavailable", Message: "No quarter-length DRE rows were found for the latest filing period."}
	}
	revenue := extractRevenueMetric(quarterRows)
	netIncome := extractMetric(quarterRows, map[string]bool{"3.11": true, "3.13": true, "3.11.01": true}, []string{"LUCRO", "PREJU", "PERIODO"})
	reportDate := firstNonEmpty(quarterRows[0]["DT_FIM_EXERC"], quarterRows[0]["DT_REFER"])
	var margin *float64
	if revenue != nil && netIncome != nil && *revenue != 0 {
		v := (*netIncome / *revenue) * 100
		margin = &v
	}
	if revenue == nil && netIncome == nil {
		return models.QuarterlyResultItem{
			Ticker: asset.Ticker, CompanyName: firstNonEmpty(asset.CompanyName, quarterRows[0]["DENOM_CIA"]), AssetType: asset.AssetType, ReportDate: reportDate,
			Sentiment: sentiment, Highlights: []string{}, Status: "unavailable", Message: "Matched CVM company, but revenue and net income were not found in the latest DRE quarter rows.",
		}
	}
	return models.QuarterlyResultItem{
		Ticker: asset.Ticker, CompanyName: firstNonEmpty(asset.CompanyName, quarterRows[0]["DENOM_CIA"]), AssetType: asset.AssetType, ReportDate: reportDate,
		Revenue: revenue, NetIncome: netIncome, NetMargin: margin, DividendYield12M: dyMap[strings.ToUpper(asset.Ticker)], Sentiment: sentiment, Highlights: buildHighlights(revenue, netIncome, margin), Status: "ok",
	}
}

func matchCompanyRows(company string, idx map[string][]cvmRow) []cvmRow {
	key := normalizeCompanyName(company)
	if rows, ok := idx[key]; ok {
		return rows
	}
	target := tokenSet(key)
	best := ""
	bestScore := 0.0
	for candidate := range idx {
		score := jaccard(target, tokenSet(candidate))
		if score > bestScore {
			bestScore = score
			best = candidate
		}
	}
	if best != "" && bestScore >= 0.45 {
		return idx[best]
	}
	return nil
}

func selectLatestQuarterRows(rows []cvmRow) []cvmRow {
	var latest time.Time
	for _, row := range rows {
		if dt := parseDate(firstNonEmpty(row["DT_FIM_EXERC"], row["DT_REFER"])); dt.After(latest) {
			latest = dt
		}
	}
	if latest.IsZero() {
		return nil
	}
	var current []cvmRow
	for _, row := range rows {
		if parseDate(firstNonEmpty(row["DT_FIM_EXERC"], row["DT_REFER"])).Equal(latest) && normalizeUpper(row["ORDEM_EXERC"]) == "ULTIMO" {
			current = append(current, row)
		}
	}
	if len(current) == 0 {
		for _, row := range rows {
			if parseDate(firstNonEmpty(row["DT_FIM_EXERC"], row["DT_REFER"])).Equal(latest) {
				current = append(current, row)
			}
		}
	}
	grouped := map[string][]cvmRow{}
	for _, row := range current {
		key := row["DT_INI_EXERC"] + "|" + firstNonEmpty(row["DT_FIM_EXERC"], row["DT_REFER"])
		grouped[key] = append(grouped[key], row)
	}
	type group struct {
		days int
		rows []cvmRow
	}
	var quarterGroups []group
	for key, rows := range grouped {
		parts := strings.Split(key, "|")
		if len(parts) != 2 {
			continue
		}
		start, end := parseDate(parts[0]), parseDate(parts[1])
		if start.IsZero() || end.IsZero() {
			continue
		}
		days := int(end.Sub(start).Hours() / 24)
		if days >= 70 && days <= 120 {
			quarterGroups = append(quarterGroups, group{days: days, rows: rows})
		}
	}
	if len(quarterGroups) > 0 {
		sort.Slice(quarterGroups, func(i, j int) bool { return quarterGroups[i].days < quarterGroups[j].days })
		return latestVersionRows(quarterGroups[0].rows)
	}
	return latestVersionRows(current)
}

func latestVersionRows(rows []cvmRow) []cvmRow {
	best := 0
	for _, row := range rows {
		if v, _ := strconv.Atoi(strings.TrimSpace(row["VERSAO"])); v > best {
			best = v
		}
	}
	var out []cvmRow
	for _, row := range rows {
		if v, _ := strconv.Atoi(strings.TrimSpace(row["VERSAO"])); v == best {
			out = append(out, row)
		}
	}
	return out
}

func extractMetric(rows []cvmRow, codes map[string]bool, tokens []string) *float64 {
	for _, row := range rows {
		if codes[strings.TrimSpace(row["CD_CONTA"])] {
			if value := rowValue(row); value != nil {
				return value
			}
		}
	}
	for _, row := range rows {
		desc := normalizeCompanyName(row["DS_CONTA"])
		match := true
		for _, token := range tokens {
			if !strings.Contains(desc, normalizeCompanyName(token)) {
				match = false
				break
			}
		}
		if match {
			if value := rowValue(row); value != nil {
				return value
			}
		}
	}
	return nil
}

func extractRevenueMetric(rows []cvmRow) *float64 {
	if value := extractMetric(rows, map[string]bool{"3.01": true}, []string{"RECEITA"}); value != nil && *value != 0 {
		return value
	}
	type candidate struct {
		value float64
		desc  string
	}
	var candidates []candidate
	for _, row := range rows {
		desc := normalizeCompanyName(row["DS_CONTA"])
		if !strings.Contains(desc, "RECEITA") || strings.Contains(desc, "FINANCEIRA") {
			continue
		}
		value := rowValue(row)
		if value == nil || *value <= 0 {
			continue
		}
		candidates = append(candidates, candidate{value: *value, desc: desc})
	}
	if len(candidates) == 0 {
		return nil
	}
	priorities := [][]string{
		{"PRESTACAO", "SERVICOS"},
		{"OUTRAS", "RECEITAS", "OPERACIONAIS"},
		{"RECEITAS", "OPERACIONAIS"},
	}
	for _, tokens := range priorities {
		best := -1.0
		for _, cand := range candidates {
			match := true
			for _, token := range tokens {
				if !strings.Contains(cand.desc, token) {
					match = false
					break
				}
			}
			if match && cand.value > best {
				best = cand.value
			}
		}
		if best >= 0 {
			return &best
		}
	}
	best := candidates[0].value
	for _, cand := range candidates[1:] {
		if cand.value > best {
			best = cand.value
		}
	}
	return &best
}

func rowValue(row cvmRow) *float64 {
	raw := strings.TrimSpace(row["VL_CONTA"])
	if raw == "" {
		return nil
	}
	value, err := parseCVMNumber(raw)
	if err != nil {
		return nil
	}
	scale := 1.0
	switch normalizeUpper(row["ESCALA_MOEDA"]) {
	case "MIL", "MILHAR", "MILHARES", "R$ MIL":
		scale = 1000
	case "MILHAO", "MILHOES", "R$ MILHOES":
		scale = 1_000_000
	}
	result := value * scale
	return &result
}

func parseCVMNumber(raw string) (float64, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return 0, errors.New("empty")
	}
	if strings.Contains(text, ",") && strings.Contains(text, ".") {
		text = strings.ReplaceAll(text, ".", "")
		text = strings.ReplaceAll(text, ",", ".")
	} else if strings.Contains(text, ",") {
		text = strings.ReplaceAll(text, ".", "")
		text = strings.ReplaceAll(text, ",", ".")
	}
	return strconv.ParseFloat(text, 64)
}

func normalizeTaxID(value string) string {
	var b strings.Builder
	for _, r := range value {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func normalizeCompanyName(value string) string {
	text := strings.ToUpper(strings.TrimSpace(value))
	replacements := map[string]string{
		"S.A.":  "SA",
		"S/A":   "SA",
		" BCO ": " BANCO ",
		" CIA ": " COMPANHIA ",
	}
	for old, newValue := range replacements {
		text = strings.ReplaceAll(text, old, newValue)
	}
	text = removeAccents(text)
	reg := regexp.MustCompile(`[^A-Z0-9 ]`)
	text = reg.ReplaceAllString(text, " ")
	return strings.Join(strings.Fields(text), " ")
}

func normalizeUpper(value string) string {
	return strings.ReplaceAll(removeAccents(strings.ToUpper(strings.TrimSpace(value))), "Ú", "U")
}

func removeAccents(value string) string {
	replacer := strings.NewReplacer(
		"Á", "A", "À", "A", "Â", "A", "Ã", "A", "Ä", "A",
		"É", "E", "È", "E", "Ê", "E", "Ë", "E",
		"Í", "I", "Ì", "I", "Î", "I", "Ï", "I",
		"Ó", "O", "Ò", "O", "Ô", "O", "Õ", "O", "Ö", "O",
		"Ú", "U", "Ù", "U", "Û", "U", "Ü", "U",
		"Ç", "C",
	)
	return replacer.Replace(value)
}

func decodeLatin1(content []byte) string {
	runes := make([]rune, len(content))
	for i, b := range content {
		runes[i] = rune(b)
	}
	return string(runes)
}

func parseDate(value string) time.Time {
	for _, layout := range []string{"2006-01-02", "02/01/2006"} {
		if dt, err := time.Parse(layout, value); err == nil {
			return dt
		}
	}
	return time.Time{}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func buildHighlights(revenue, netIncome, margin *float64) []string {
	var out []string
	if revenue != nil {
		out = append(out, "Revenue "+formatBRL(*revenue))
	}
	if netIncome != nil {
		out = append(out, "Net income "+formatBRL(*netIncome))
	}
	if margin != nil {
		out = append(out, fmt.Sprintf("Net margin %.1f%%", *margin))
	}
	return out
}

func formatBRL(value float64) string {
	sign := ""
	if value < 0 {
		sign = "-"
		value = math.Abs(value)
	}
	switch {
	case value >= 1_000_000_000:
		return fmt.Sprintf("%sR$ %.2fB", sign, value/1_000_000_000)
	case value >= 1_000_000:
		return fmt.Sprintf("%sR$ %.2fM", sign, value/1_000_000)
	case value >= 1_000:
		return fmt.Sprintf("%sR$ %.1fK", sign, value/1_000)
	default:
		return fmt.Sprintf("%sR$ %.2f", sign, value)
	}
}

func tokenSet(value string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, token := range strings.Fields(value) {
		out[token] = struct{}{}
	}
	return out
}

func jaccard(a, b map[string]struct{}) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	union := map[string]struct{}{}
	for key := range a {
		union[key] = struct{}{}
		if _, ok := b[key]; ok {
			inter++
		}
	}
	for key := range b {
		union[key] = struct{}{}
	}
	return float64(inter) / float64(len(union))
}
