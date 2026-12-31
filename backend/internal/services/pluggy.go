package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"investments-portfolio-manager/backend/internal/models"
)

// Pluggy (Open Finance aggregator) integration via "Meu Pluggy": the user
// connects their own brokers at meu.pluggy.ai and the backend reads the
// resulting items through the Pluggy API with the dashboard app's client
// credentials. Runs entirely server-side, no browser needed.

const defaultPluggyBaseURL = "https://api.pluggy.ai"

// PluggyInvestment is the subset of Pluggy's /investments item we use.
type PluggyInvestment struct {
	ID              string   `json:"id"`
	ItemID          string   `json:"itemId"`
	Name            string   `json:"name"`
	Code            string   `json:"code"`
	ISIN            string   `json:"isin"`
	Type            string   `json:"type"`
	Subtype         string   `json:"subtype"`
	Status          string   `json:"status"`
	Quantity        *float64 `json:"quantity"`
	Value           *float64 `json:"value"`
	Amount          *float64 `json:"amount"`
	AmountOriginal  *float64 `json:"amountOriginal"`
	Balance         float64  `json:"balance"`
	CurrencyCode    string   `json:"currencyCode"`
	Issuer          string   `json:"issuer"`
	DueDate         string   `json:"dueDate"`
	RateType        string   `json:"rateType"`
	IssueDate       string   `json:"issueDate"`
	GracePeriodDate string   `json:"gracePeriodDate"`
	Taxes           *float64 `json:"taxes"`
	Taxes2          *float64 `json:"taxes2"`
	Rate            *float64 `json:"rate"`
	FixedAnnualRate *float64 `json:"fixedAnnualRate"`
	UpdatedAt       string   `json:"updatedAt"`
	Institution     *struct {
		Name   string `json:"name"`
		Number string `json:"number"`
	} `json:"institution"`
}

// PluggyPreview is returned by the preview endpoint so the mapping can be
// compared against the B3 sync before switching sources.
type PluggyPreview struct {
	Holdings []models.HoldingPayload `json:"holdings"`
	Skipped  []PluggySkipped         `json:"skipped"`
	Raw      []PluggyInvestment      `json:"raw,omitempty"`
}

type PluggySkipped struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Subtype string `json:"subtype"`
	Reason  string `json:"reason"`
}

func (s *Service) pluggyBaseURL() string {
	if s.Config.PluggyBaseURL != "" {
		return strings.TrimRight(s.Config.PluggyBaseURL, "/")
	}
	return defaultPluggyBaseURL
}

// ErrPluggyNotConfigured is returned when the Pluggy settings are missing. Its
// text is the one ImportPluggy has always returned; callers test it with
// errors.Is, so the handler can answer 400 for it and 500 for other errors.
var ErrPluggyNotConfigured = errors.New("PLUGGY_CLIENT_ID, PLUGGY_CLIENT_SECRET and PLUGGY_ITEM_IDS must be configured")

func (s *Service) pluggyConfigured() error {
	if s.Config.PluggyClientID == "" || s.Config.PluggyClientSecret == "" || len(s.Config.PluggyItemIDs) == 0 {
		return ErrPluggyNotConfigured
	}
	return nil
}

func (s *Service) pluggyAPIKey(ctx context.Context, client *http.Client) (string, error) {
	body, _ := json.Marshal(map[string]string{
		"clientId":     s.Config.PluggyClientID,
		"clientSecret": s.Config.PluggyClientSecret,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.pluggyBaseURL()+"/auth", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("pluggy auth: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("pluggy auth: status %d: %s", resp.StatusCode, truncate(string(raw), 300))
	}
	var out struct {
		APIKey string `json:"apiKey"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.APIKey == "" {
		return "", fmt.Errorf("pluggy auth: no apiKey in response")
	}
	return out.APIKey, nil
}

// checkPluggyItem fails the sync when an item is not healthy (expired
// consent, login error) so stale data never silently replaces positions.
func (s *Service) checkPluggyItem(ctx context.Context, client *http.Client, apiKey, itemID string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.pluggyBaseURL()+"/items/"+url.PathEscape(itemID), nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-API-KEY", apiKey)
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("pluggy item %s: %w", itemID, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("pluggy item %s: status %d: %s", itemID, resp.StatusCode, truncate(string(raw), 300))
	}
	var item struct {
		Status        string `json:"status"`
		LastUpdatedAt string `json:"lastUpdatedAt"`
	}
	if err := json.Unmarshal(raw, &item); err != nil {
		return fmt.Errorf("pluggy item %s: decode: %w", itemID, err)
	}
	switch item.Status {
	case "UPDATED", "UPDATING":
		return nil
	}
	return fmt.Errorf("pluggy item %s is %s (last updated %s) — reconnect it in Meu Pluggy", itemID, item.Status, item.LastUpdatedAt)
}

// fetchPluggyInvestments pages through /investments for every configured item.
func (s *Service) fetchPluggyInvestments(ctx context.Context) ([]PluggyInvestment, error) {
	if err := s.pluggyConfigured(); err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 30 * time.Second}
	apiKey, err := s.pluggyAPIKey(ctx, client)
	if err != nil {
		return nil, err
	}
	all := make([]PluggyInvestment, 0)
	for _, itemID := range s.positionItemIDs() {
		if err := s.checkPluggyItem(ctx, client, apiKey, itemID); err != nil {
			return nil, err
		}
		for page := 1; ; page++ {
			q := url.Values{}
			q.Set("itemId", itemID)
			q.Set("pageSize", "500")
			q.Set("page", strconv.Itoa(page))
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.pluggyBaseURL()+"/investments?"+q.Encode(), nil)
			if err != nil {
				return nil, err
			}
			req.Header.Set("X-API-KEY", apiKey)
			req.Header.Set("Accept", "application/json")
			resp, err := client.Do(req)
			if err != nil {
				return nil, fmt.Errorf("pluggy investments (item %s): %w", itemID, err)
			}
			raw, _ := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return nil, fmt.Errorf("pluggy investments (item %s): status %d: %s", itemID, resp.StatusCode, truncate(string(raw), 300))
			}
			var out struct {
				TotalPages int                `json:"totalPages"`
				Results    []PluggyInvestment `json:"results"`
			}
			if err := json.Unmarshal(raw, &out); err != nil {
				return nil, fmt.Errorf("pluggy investments (item %s): decode: %w", itemID, err)
			}
			for i := range out.Results {
				if out.Results[i].ItemID == "" {
					out.Results[i].ItemID = itemID
				}
			}
			all = append(all, out.Results...)
			if page >= out.TotalPages || len(out.Results) == 0 {
				break
			}
		}
	}
	return all, nil
}

const pluggyWithdrawnStatus = "TOTAL_WITHDRAWAL"

// pluggyActive reports whether an investment status means it is still held. None sent counts as held.
func pluggyActive(status string) bool {
	return status == "" || strings.EqualFold(status, "ACTIVE")
}

// mapPluggyInvestments converts Pluggy investments into the holdings shape
// used by every other import source, merging the same ticker across brokers.
//
// Field semantics observed on real MeuPluggy data:
//   - equities/ETFs/FIIs: `code` is the B3 ticker, `value` the closing price,
//     `amountOriginal` is null (no cost basis), `institution` is null;
//   - treasury: `code` is the ISIN, `name` the bond (LFT, NTNB PRINC...),
//     `rateType` the indexer and `amountOriginal` the real invested amount;
//   - funds: `code` is the CNPJ;
//   - zeroed positions come back with status TOTAL_WITHDRAWAL.
//
// As with the B3 export, equities get the closing price as average price;
// a user-entered price (avg_price_manual) survives the sync in upsertHoldings.
func mapPluggyInvestments(investments []PluggyInvestment) ([]models.HoldingPayload, []PluggySkipped) {
	holdings := make([]models.HoldingPayload, 0, len(investments))
	index := map[string]int{}
	skipped := make([]PluggySkipped, 0)
	for _, inv := range investments {
		skip := func(reason string) {
			skipped = append(skipped, PluggySkipped{Name: inv.Name, Type: inv.Type, Subtype: inv.Subtype, Reason: reason})
		}
		if !pluggyActive(inv.Status) {
			skip("status " + inv.Status)
			continue
		}
		assetType := pluggyAssetType(inv.Type, inv.Subtype)
		if assetType == "" {
			skip("unsupported type")
			continue
		}
		quantity := 0.0
		if inv.Quantity != nil {
			quantity = *inv.Quantity
		}
		// Fixed income (CDB, RDB, LCI…) is held as one unit worth its current
		// balance: brokers report odd unit counts (Nubank: R$ 0,01 units).
		current := inv.Balance
		if current <= 0 && inv.Amount != nil {
			current = *inv.Amount
		}
		if assetType == "fixed_income" {
			if current <= 0 {
				skip("zero balance")
				continue
			}
			quantity = 1
		}
		if quantity <= 0 {
			skip("zero quantity")
			continue
		}

		ticker, displayName := pluggyTickerAndName(inv, assetType)
		if ticker == "" {
			skip("no ticker")
			continue
		}

		var avg float64
		switch {
		case inv.AmountOriginal != nil && *inv.AmountOriginal > 0:
			avg = *inv.AmountOriginal / quantity
		case assetType == "fixed_income":
			avg = current
		case inv.Value != nil && *inv.Value > 0:
			avg = *inv.Value
		case inv.Balance > 0:
			avg = inv.Balance / quantity
		}
		// Current unit price as reported by the institution.
		var last float64
		switch {
		case assetType == "fixed_income":
			last = current
		case inv.Value != nil && *inv.Value > 0:
			last = *inv.Value
		case current > 0:
			last = current / quantity
		}

		broker := ""
		if inv.Institution != nil {
			broker = inv.Institution.Name
		}

		if i, ok := index[ticker]; ok {
			h := &holdings[i]
			if assetType == "fixed_income" {
				// Deposits of the same product/issuer add up into one unit.
				h.AveragePrice += avg
				h.LastPrice += last
				continue
			}
			total := h.Quantity + quantity
			h.AveragePrice = (h.AveragePrice*h.Quantity + avg*quantity) / total
			h.LastPrice = (h.LastPrice*h.Quantity + last*quantity) / total
			h.Quantity = total
			if broker != "" && !strings.Contains(h.Broker, broker) {
				h.Broker = strings.TrimPrefix(h.Broker+", "+broker, ", ")
			}
			continue
		}
		index[ticker] = len(holdings)
		holdings = append(holdings, models.HoldingPayload{
			Ticker:       ticker,
			Quantity:     quantity,
			AveragePrice: avg,
			Broker:       broker,
			AssetType:    assetType,
			Currency:     defaultString(inv.CurrencyCode, "BRL"),
			CompanyName:  displayName,
			LastPrice:    last,
		})
	}
	for i := range holdings {
		holdings[i].AveragePrice = math.Round(holdings[i].AveragePrice*1e6) / 1e6
		holdings[i].LastPrice = math.Round(holdings[i].LastPrice*1e6) / 1e6
	}
	return holdings, skipped
}

// pluggyTickerAndName derives the portfolio ticker and display name for an
// investment of the given (already mapped) asset type.
func pluggyTickerAndName(inv PluggyInvestment, assetType string) (ticker, displayName string) {
	switch assetType {
	case "government_bond":
		return pluggyTreasuryTicker(inv), pluggyTreasuryLabel(inv)
	case "fixed_income":
		return pluggyFixedIncomeTicker(inv), pluggyFixedIncomeLabel(inv)
	case "fund", "other":
		ticker = normalizeTickerText(inv.Name)
		if len(ticker) > 40 {
			ticker = ticker[:40]
		}
		return ticker, shortFundName(inv.Name)
	default:
		return strings.ToUpper(strings.TrimSpace(inv.Code)), inv.Name
	}
}

// pluggyWithdrawn maps each ticker Pluggy reports as TOTAL_WITHDRAWAL to the
// IDs of those investment records. Withdrawn alone is not proof of a sale:
// Open Finance feeds have reported held Tesouro bonds as withdrawn.
func pluggyWithdrawn(investments []PluggyInvestment) map[string][]string {
	out := map[string][]string{}
	for _, inv := range investments {
		if !strings.EqualFold(inv.Status, pluggyWithdrawnStatus) {
			continue
		}
		assetType := pluggyAssetType(inv.Type, inv.Subtype)
		if assetType == "" {
			continue
		}
		if ticker, _ := pluggyTickerAndName(inv, assetType); ticker != "" {
			out[ticker] = append(out[ticker], inv.ID)
		}
	}
	return out
}

// pluggySaleLookback bounds how old a SELL transaction may be to confirm
// that a withdrawn position was really sold.
const pluggySaleLookback = 60 * 24 * time.Hour

// pluggyHasRecentSale reports whether any of the investment records has a
// SELL transaction within pluggySaleLookback. Errors count as "no".
func (s *Service) pluggyHasRecentSale(ctx context.Context, client *http.Client, apiKey string, investmentIDs []string) bool {
	cutoff := time.Now().Add(-pluggySaleLookback)
	for _, id := range investmentIDs {
		if id == "" {
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.pluggyBaseURL()+"/investments/"+url.PathEscape(id)+"/transactions?pageSize=500", nil)
		if err != nil {
			continue
		}
		req.Header.Set("X-API-KEY", apiKey)
		resp, err := client.Do(req)
		if err != nil {
			log.Printf("pluggy transactions %s: %v", id, err)
			continue
		}
		var out struct {
			Results []struct {
				Type string `json:"type"`
				Date string `json:"date"`
			} `json:"results"`
		}
		decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 5<<20)).Decode(&out)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || decodeErr != nil {
			log.Printf("pluggy transactions %s: status %d", id, resp.StatusCode)
			continue
		}
		for _, tx := range out.Results {
			if !strings.EqualFold(tx.Type, "SELL") {
				continue
			}
			if when, err := time.Parse(time.RFC3339, tx.Date); err == nil && when.After(cutoff) {
				return true
			}
		}
	}
	return false
}

func pluggyAssetType(typ, subtype string) string {
	switch strings.ToUpper(typ) {
	case "EQUITY":
		switch strings.ToUpper(subtype) {
		case "STOCK":
			return "stock"
		case "REAL_ESTATE_FUND":
			return "fii"
		case "BDR":
			return "bdr"
		case "ETF":
			return "etf"
		case "DERIVATIVES", "OPTION":
			return ""
		}
		return "stock"
	case "ETF":
		return "etf"
	case "MUTUAL_FUND":
		return "fund"
	case "FIXED_INCOME":
		if strings.EqualFold(subtype, "TREASURY") {
			return "government_bond"
		}
		return "fixed_income"
	}
	return ""
}

// pluggyTreasuryTicker builds the `TD<INDEXER><YEAR>` ticker the B3 worker
// produces (see parseTDTicker), so Tesouro rows keep their asset and quotes.
func pluggyTreasuryTicker(inv PluggyInvestment) string {
	year := ""
	if len(inv.DueDate) >= 4 {
		year = inv.DueDate[:4]
	}
	if year == "" {
		return strings.ToUpper(inv.Code)
	}
	indexer := ""
	switch strings.ToUpper(strings.ReplaceAll(inv.RateType, "-", "_")) {
	case "SELIC":
		indexer = "SELIC"
	case "IPCA":
		indexer = "IPCA"
	case "IGPM", "IGP_M":
		indexer = "IGPM"
	case "PRE_FIXADO", "PREFIXADO", "PRE":
		indexer = "PREFIXADO"
	}
	if indexer == "" {
		name := normalizeTickerText(inv.Name)
		switch {
		case strings.HasPrefix(name, "LFT"):
			indexer = "SELIC"
		case strings.HasPrefix(name, "LTN"), strings.HasPrefix(name, "NTNF"):
			indexer = "PREFIXADO"
		case strings.HasPrefix(name, "NTNB"):
			indexer = "IPCA"
		case strings.HasPrefix(name, "NTNC"):
			indexer = "IGPM"
		default:
			indexer = name
		}
	}
	return "TD" + indexer + year
}

// pluggyTreasuryLabel gives a short, readable name for a Tesouro bond, e.g.
// "TD NTNB 2040" (NTN-B Principal), "TD NTNB JS 2035" (NTN-B with semiannual
// coupons) or "TD SELIC 2031" (LFT).
func pluggyTreasuryLabel(inv PluggyInvestment) string {
	year := ""
	if len(inv.DueDate) >= 4 {
		year = inv.DueDate[:4]
	}
	name := normalizeTickerText(inv.Name)
	bond := ""
	switch {
	case strings.HasPrefix(name, "LFT"):
		bond = "SELIC"
	case strings.HasPrefix(name, "LTN"):
		bond = "PRE"
	case strings.HasPrefix(name, "NTNF"):
		bond = "PRE JS"
	case strings.HasPrefix(name, "NTNBPRINC"):
		bond = "NTNB"
	case strings.HasPrefix(name, "NTNB1"), strings.HasPrefix(name, "NTNB"):
		bond = "NTNB JS"
	case strings.HasPrefix(name, "NTNC"):
		bond = "IGPM"
	default:
		indexer, _, ok := parseTDTicker(pluggyTreasuryTicker(inv))
		if !ok {
			return strings.TrimSpace(inv.Name)
		}
		bond = indexer
	}
	return strings.TrimSpace("TD " + bond + " " + year)
}

// pluggyFixedIncomeTicker groups fixed income by product and issuer: every
// Nubank CDB deposit (one investment per deposit and maturity) lands on the
// same "CDB - NU FINANCEIRA" position.
func pluggyFixedIncomeTicker(inv PluggyInvestment) string {
	ticker := normalizeTickerText(pluggyFixedIncomeLabel(inv))
	if len(ticker) > 40 {
		ticker = ticker[:40]
	}
	return ticker
}

// pluggyFixedIncomeLabel gives "<product> - <issuer>", e.g. "CDB - NU
// FINANCEIRA" from "CDB - NU FINANCEIRA S.A. - SOCIEDADE DE CREDITO, …".
// The issuer comes from the name when it embeds one, else from `issuer`.
func pluggyFixedIncomeLabel(inv PluggyInvestment) string {
	name := strings.TrimSpace(inv.Name)
	product, rest := name, ""
	if i := strings.Index(name, " - "); i > 0 {
		product, rest = strings.TrimSpace(name[:i]), name[i+3:]
	}
	issuer := shortIssuer(rest)
	if issuer == "" {
		issuer = shortIssuer(inv.Issuer)
	}
	if issuer == "" || strings.Contains(strings.ToUpper(product), strings.ToUpper(issuer)) {
		return product
	}
	return product + " - " + issuer
}

// issuerStopWords end the descriptive part of an issuer's legal name.
var issuerStopWords = map[string]bool{"S.A.": true, "S.A.,": true, "S/A": true, "SA": true, "S.A": true, "LTDA": true, "LTDA.": true, "-": true, "SOCIEDADE": true}

// shortIssuer keeps the descriptive start of an issuer's legal name (up to
// four words, original casing): "NU FINANCEIRA S.A. - SOCIEDADE…" → "NU FINANCEIRA".
func shortIssuer(issuer string) string {
	out := make([]string, 0, 4)
	for _, w := range strings.Fields(issuer) {
		if issuerStopWords[strings.ToUpper(w)] {
			break
		}
		trimmed := strings.TrimRight(w, ",")
		if trimmed != "" {
			out = append(out, trimmed)
		}
		if len(out) == 4 || trimmed != w {
			break // a trailing comma ends the name
		}
	}
	return strings.Join(out, " ")
}

// fundNameStopWords mark where a fund's legal name stops being descriptive
// ("Sparta Debêntures Incentivadas Inflação FIC de Fundos ...").
var fundNameStopWords = map[string]struct{}{
	"FIC": {}, "FIF": {}, "FI": {}, "FIM": {}, "FIA": {}, "FIRF": {}, "RF": {}, "CP": {}, "RL": {},
	"DE": {}, "FUNDO": {}, "FUNDOS": {}, "-": {}, "–": {},
}

// shortFundName keeps up to the first four descriptive words of a fund name.
func shortFundName(name string) string {
	words := strings.Fields(name)
	out := make([]string, 0, 4)
	for _, w := range words {
		if _, stop := fundNameStopWords[strings.ToUpper(w)]; stop && len(out) > 0 {
			break
		}
		if len(out) > 0 && strings.IndexFunc(w, func(r rune) bool { return r >= '0' && r <= '9' }) == 0 {
			break // stop before share-class numbers like "Hedge 30"
		}
		out = append(out, w)
		if len(out) == 4 {
			break
		}
	}
	if len(out) == 0 {
		return strings.TrimSpace(name)
	}
	return strings.Join(out, " ")
}

// normalizeTickerText mirrors worker/app/parser.py normalize_ticker.
func normalizeTickerText(value string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(value) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// PreviewPluggy fetches and maps Pluggy investments without touching the DB.
func (s *Service) PreviewPluggy(ctx context.Context, includeRaw bool) (PluggyPreview, error) {
	investments, err := s.fetchPluggyInvestments(ctx)
	if err != nil {
		return PluggyPreview{}, err
	}
	holdings, skipped := mapPluggyInvestments(investments)
	preview := PluggyPreview{Holdings: holdings, Skipped: skipped}
	if includeRaw {
		preview.Raw = investments
	}
	return preview, nil
}

// ImportPluggy syncs positions from Pluggy in the background (202 + job).
func (s *Service) ImportPluggy(ctx context.Context) (models.ImportJobResponse, error) {
	if err := s.pluggyConfigured(); err != nil {
		return models.ImportJobResponse{}, err
	}
	jobID, job, err := s.createJob(ctx, "pluggy", "running", "Pluggy import started")
	if err != nil {
		return models.ImportJobResponse{}, err
	}
	go func() {
		bgCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		_ = s.runPluggyJob(bgCtx, jobID)
	}()
	return job, nil
}

// runPluggyJob runs a Pluggy sync synchronously, recording the outcome on jobID.
func (s *Service) runPluggyJob(ctx context.Context, jobID int64) error {
	fail := func(err error) error {
		s.updateJob(ctx, jobID, "failed", err.Error())
		return err
	}
	investments, err := s.fetchPluggyInvestments(ctx)
	if err != nil {
		return fail(err)
	}
	holdings, skipped := mapPluggyInvestments(investments)
	if len(holdings) == 0 {
		return fail(fmt.Errorf("Pluggy returned no importable positions"))
	}
	// Upsert without deleting missing rows: a position can be absent from one
	// response because a single broker's Open Finance data failed to refresh,
	// and silently deleting it then loses real holdings.
	if err := s.upsertHoldingsMode(ctx, holdings, "pluggy", false); err != nil {
		return fail(err)
	}
	detail := fmt.Sprintf("Imported %d positions from Pluggy (%d skipped)", len(holdings), len(skipped))
	// A lots write failure must not fail the positions sync: log the error
	// text only (never response bodies) and note it in the job detail.
	if err := s.upsertPluggyLots(ctx, investments); err != nil {
		log.Printf("pluggy lots: %v", err)
		detail += fmt.Sprintf(", lots not saved (%v)", err)
	}

	reported := make(map[string]bool, len(holdings))
	for _, h := range holdings {
		reported[h.Ticker] = true
	}
	stored, err := s.positionTickersBySource(ctx, "pluggy")
	if err != nil {
		return fail(err)
	}

	// A held position Pluggy marks as withdrawn is only removed when a SELL
	// transaction confirms it; otherwise it's treated as a feed glitch.
	withdrawn := pluggyWithdrawn(investments)
	sold := make([]string, 0)
	unconfirmed := make([]string, 0)
	if len(withdrawn) > 0 {
		var client *http.Client
		var apiKey string
		for _, t := range stored {
			ids, ok := withdrawn[t]
			if !ok || reported[t] {
				continue
			}
			if client == nil {
				client = &http.Client{Timeout: 30 * time.Second}
				if apiKey, err = s.pluggyAPIKey(ctx, client); err != nil {
					return fail(err)
				}
			}
			if s.pluggyHasRecentSale(ctx, client, apiKey, ids) {
				sold = append(sold, t)
			} else {
				unconfirmed = append(unconfirmed, t)
			}
		}
	}
	removed, err := s.removePositionsByTickers(ctx, "pluggy", sold)
	if err != nil {
		return fail(err)
	}
	if removed > 0 {
		detail += fmt.Sprintf(", removed %d sold (%s)", removed, strings.Join(sold, ", "))
	}
	if len(unconfirmed) > 0 {
		detail += fmt.Sprintf(", kept %d marked withdrawn without a sale (%s)", len(unconfirmed), strings.Join(unconfirmed, ", "))
		log.Printf("pluggy sync: kept %d positions Pluggy marks withdrawn but shows no sale: %s", len(unconfirmed), strings.Join(unconfirmed, ", "))
	}
	isUnconfirmed := make(map[string]bool, len(unconfirmed))
	for _, t := range unconfirmed {
		isUnconfirmed[t] = true
	}

	// Rows left behind by an earlier mapping of the same holdings are
	// replaced, not kept: legacy `other` fixed income (now `fixed_income`)
	// and per-deposit fixed income rows now grouped by product + issuer.
	storedTypes, err := s.positionTypesBySource(ctx, "pluggy")
	if err != nil {
		return fail(err)
	}
	reportedFixedIncome := make([]string, 0)
	for _, h := range holdings {
		if h.AssetType == "fixed_income" {
			reportedFixedIncome = append(reportedFixedIncome, h.Ticker)
		}
	}
	replaced := make([]string, 0)
	kept := make([]string, 0)
	for _, t := range stored {
		if reported[t] || isUnconfirmed[t] || contains(sold, t) {
			continue
		}
		if isSupersededPluggyRow(t, storedTypes[t], reportedFixedIncome) {
			replaced = append(replaced, t)
			continue
		}
		kept = append(kept, t)
	}
	if len(replaced) > 0 {
		if _, err := s.removePositionsByTickers(ctx, "pluggy", replaced); err != nil {
			return fail(err)
		}
		for _, t := range replaced {
			// Not a sale: keep them out of "Recently removed".
			if err := s.DismissRemovedPosition(ctx, t); err != nil && !errors.Is(err, ErrPositionNotFound) {
				return fail(err)
			}
		}
		detail += fmt.Sprintf(", replaced %d outdated rows (%s)", len(replaced), strings.Join(replaced, ", "))
	}
	if len(kept) > 0 {
		detail += fmt.Sprintf(", kept %d not reported by Pluggy (%s)", len(kept), strings.Join(kept, ", "))
		log.Printf("pluggy sync: kept %d positions Pluggy did not report: %s", len(kept), strings.Join(kept, ", "))
	}
	if notes := describeActiveSkips(skipped); notes != "" {
		detail += "; skipped active: " + notes
		log.Printf("pluggy sync: skipped active investments: %s", notes)
	}

	// Nothing writes source='b3' any more (the B3 browser sync was removed),
	// so any such row is a leftover from before the switch to Pluggy.
	leftover, err := s.removePositionsBySource(ctx, "b3")
	if err != nil {
		return fail(err)
	}
	if leftover > 0 {
		detail += fmt.Sprintf(", removed %d leftover B3 positions", leftover)
	}
	s.updateJob(ctx, jobID, "completed", detail)
	s.snapshotAfterImport()
	return nil
}

// describeActiveSkips summarises skipped investments that were not simply
// sold (e.g. an active bond without a quantity), for the job detail.
func describeActiveSkips(skipped []PluggySkipped) string {
	parts := make([]string, 0)
	for _, sk := range skipped {
		if strings.HasPrefix(sk.Reason, "status ") {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s (%s)", strings.TrimSpace(sk.Name), sk.Reason))
	}
	return strings.Join(parts, ", ")
}

// isSupersededPluggyRow reports whether an unreported stored row was produced
// by an earlier mapping of holdings the sync still reports in a new shape.
func isSupersededPluggyRow(ticker, assetType string, reportedFixedIncome []string) bool {
	switch assetType {
	case "other":
		// Pluggy fixed income used to map to `other`; nothing maps there now.
		return true
	case "fixed_income":
		// Per-deposit tickers ("CDBNUFINANCEIRASASOC20280510") start with the
		// grouped product+issuer ticker ("CDBNUFINANCEIRA").
		for _, group := range reportedFixedIncome {
			if ticker != group && strings.HasPrefix(ticker, group) {
				return true
			}
		}
	}
	return false
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
