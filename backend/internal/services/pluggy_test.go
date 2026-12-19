package services

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/models"
)

func fp(v float64) *float64 { return &v }

func TestPluggyAssetType(t *testing.T) {
	cases := []struct{ typ, sub, want string }{
		{"EQUITY", "STOCK", "stock"},
		{"EQUITY", "REAL_ESTATE_FUND", "fii"},
		{"EQUITY", "BDR", "bdr"},
		{"EQUITY", "OPTION", ""},
		{"ETF", "ETF", "etf"},
		{"MUTUAL_FUND", "FIXED_INCOME_FUND", "fund"},
		{"MUTUAL_FUND", "MULTIMARKET_FUND", "fund"},
		{"FIXED_INCOME", "TREASURY", "government_bond"},
		{"FIXED_INCOME", "CDB", "fixed_income"},
		{"COE", "", ""},
	}
	for _, c := range cases {
		if got := pluggyAssetType(c.typ, c.sub); got != c.want {
			t.Errorf("pluggyAssetType(%q,%q)=%q want %q", c.typ, c.sub, got, c.want)
		}
	}
}

func TestPluggyDisplayNames(t *testing.T) {
	treasury := []struct {
		inv  PluggyInvestment
		want string
	}{
		{PluggyInvestment{Name: "LFT", RateType: "SELIC", DueDate: "2031-03-01T03:00:00.000Z"}, "TD SELIC 2031"},
		{PluggyInvestment{Name: "NTNB PRINC", RateType: "IPCA", DueDate: "2040-08-15T03:00:00.000Z"}, "TD NTNB 2040"},
		{PluggyInvestment{Name: "NTN-B", RateType: "IPCA", DueDate: "2035-05-15T03:00:00.000Z"}, "TD NTNB JS 2035"},
		{PluggyInvestment{Name: "LTN", DueDate: "2029-01-01T03:00:00.000Z"}, "TD PRE 2029"},
		{PluggyInvestment{Name: "NTN-F", DueDate: "2033-01-01T03:00:00.000Z"}, "TD PRE JS 2033"},
	}
	for _, c := range treasury {
		if got := pluggyTreasuryLabel(c.inv); got != c.want {
			t.Errorf("pluggyTreasuryLabel(%q)=%q want %q", c.inv.Name, got, c.want)
		}
	}
	funds := map[string]string{
		"Sparta Debêntures Incentivadas Inflação FIC de Fundos Incentivados de Investimento Financeiro": "Sparta Debêntures Incentivadas Inflação",
		"Plural Debentures Incentivadas Hedge 30 FIC FIF RF CP RL":                                      "Plural Debentures Incentivadas Hedge",
		"Kinea FIC FIM": "Kinea",
	}
	for in, want := range funds {
		if got := shortFundName(in); got != want {
			t.Errorf("shortFundName(%q)=%q want %q", in, got, want)
		}
	}
}

func TestPluggyTreasuryTicker(t *testing.T) {
	cases := []struct {
		inv  PluggyInvestment
		want string
	}{
		{PluggyInvestment{Name: "LFT", RateType: "SELIC", DueDate: "2031-03-01T03:00:00.000Z"}, "TDSELIC2031"},
		{PluggyInvestment{Name: "NTNB PRINC", RateType: "IPCA", DueDate: "2040-08-15T03:00:00.000Z"}, "TDIPCA2040"},
		{PluggyInvestment{Name: "LTN", DueDate: "2029-01-01T03:00:00.000Z"}, "TDPREFIXADO2029"},
		{PluggyInvestment{Name: "NTN-B", DueDate: "2035-05-15T03:00:00.000Z"}, "TDIPCA2035"},
	}
	for _, c := range cases {
		got := pluggyTreasuryTicker(c.inv)
		if got != c.want {
			t.Errorf("pluggyTreasuryTicker(%+v)=%q want %q", c.inv, got, c.want)
		}
		if _, _, ok := parseTDTicker(got); !ok {
			t.Errorf("%q is not parseable by parseTDTicker", got)
		}
	}
}

// Shapes mirror real MeuPluggy responses: equities carry a closing price in
// `value` but no amountOriginal; treasury carries ISIN + amountOriginal.
func TestMapPluggyInvestments(t *testing.T) {
	inv := []PluggyInvestment{
		{Code: "BBAS3", Name: "BBAS3", Type: "EQUITY", Subtype: "STOCK", Status: "ACTIVE", Quantity: fp(1300), Value: fp(14.69), Balance: 19097},
		{Code: "XPML11", Name: "XPML11", Type: "EQUITY", Subtype: "REAL_ESTATE_FUND", Status: "ACTIVE", Quantity: fp(190), Value: fp(86.97), Balance: 16524.3},
		{Code: "BRSTNCNTB666", Name: "NTNB PRINC", Type: "FIXED_INCOME", Subtype: "TREASURY", Status: "ACTIVE", Quantity: fp(20), Value: fp(1745.42), AmountOriginal: fp(36000), Balance: 34908.4, RateType: "IPCA", DueDate: "2040-08-15T03:00:00.000Z"},
		{Code: "30.178.843/0001-43", Name: "Plural Debentures Incentivadas Hedge 30", Type: "MUTUAL_FUND", Subtype: "MULTIMARKET_FUND", Status: "ACTIVE", Quantity: fp(2519.65), Value: fp(1.98), Balance: 4993.03},
		{Code: "HGRU11", Type: "EQUITY", Subtype: "REAL_ESTATE_FUND", Status: "TOTAL_WITHDRAWAL", Quantity: fp(0)},
		{Code: "PETRA30", Type: "EQUITY", Subtype: "OPTION", Status: "ACTIVE", Quantity: fp(100)},
	}
	holdings, skipped := mapPluggyInvestments(inv)
	if len(holdings) != 4 || len(skipped) != 2 {
		t.Fatalf("got %d holdings, %d skipped: %+v %+v", len(holdings), len(skipped), holdings, skipped)
	}
	byTicker := map[string]models.HoldingPayload{}
	for _, h := range holdings {
		byTicker[h.Ticker] = h
	}
	if h := byTicker["BBAS3"]; h.AssetType != "stock" || h.Quantity != 1300 || h.AveragePrice != 14.69 {
		t.Errorf("BBAS3: %+v", h)
	}
	if h := byTicker["XPML11"]; h.AssetType != "fii" {
		t.Errorf("XPML11: %+v", h)
	}
	if h := byTicker["TDIPCA2040"]; h.AssetType != "government_bond" || h.AveragePrice != 1800 {
		t.Errorf("treasury should use amountOriginal/quantity: %+v", h)
	}
	if h := byTicker["PLURALDEBENTURESINCENTIVADASHEDGE30"]; h.AssetType != "fund" {
		t.Errorf("fund ticker from name: %+v", byTicker)
	}
}

func TestMapPluggyMergesSameTicker(t *testing.T) {
	holdings, _ := mapPluggyInvestments([]PluggyInvestment{
		{Code: "PETR4", Type: "EQUITY", Subtype: "STOCK", Quantity: fp(100), Value: fp(30)},
		{Code: "PETR4", Type: "EQUITY", Subtype: "STOCK", Quantity: fp(100), Value: fp(40)},
	})
	if len(holdings) != 1 || holdings[0].Quantity != 200 || holdings[0].AveragePrice != 35 {
		t.Fatalf("unexpected merge: %+v", holdings)
	}
}

func TestManualAvgPriceSurvivesSync(t *testing.T) {
	svc := newTestServiceWithConfig(t, config.Config{DefaultUserID: 1})
	ctx := context.Background()
	sync := func(price float64) {
		t.Helper()
		if err := svc.upsertHoldings(ctx, []models.HoldingPayload{{Ticker: "BBAS3", Quantity: 1300, AveragePrice: price, AssetType: "stock"}}, "pluggy"); err != nil {
			t.Fatal(err)
		}
	}
	avg := func() (float64, bool) {
		t.Helper()
		var v float64
		var manual bool
		if err := svc.DB.QueryRowContext(ctx, `SELECT avg_price, avg_price_manual IS NOT NULL FROM positions`).Scan(&v, &manual); err != nil {
			t.Fatal(err)
		}
		return v, manual
	}

	sync(14.69)
	if err := svc.SetManualAvgPrice(ctx, "bbas3", fp(21.5)); err != nil {
		t.Fatal(err)
	}
	sync(15.10)
	if v, manual := avg(); v != 21.5 || !manual {
		t.Fatalf("manual price lost after sync: %v manual=%v", v, manual)
	}

	if err := svc.SetManualAvgPrice(ctx, "BBAS3", nil); err != nil {
		t.Fatal(err)
	}
	sync(15.20)
	if v, manual := avg(); v != 15.20 || manual {
		t.Fatalf("cleared override should restore source price: %v manual=%v", v, manual)
	}

	if err := svc.SetManualAvgPrice(ctx, "XXXX3", fp(1)); !errors.Is(err, ErrPositionNotFound) {
		t.Fatalf("want ErrPositionNotFound, got %v", err)
	}
	if err := svc.SetManualAvgPrice(ctx, "BBAS3", fp(-1)); err == nil {
		t.Fatal("negative price should be rejected")
	}
}

func newPluggyServer(t *testing.T, itemStatus string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth" {
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["clientId"] != "id" || body["clientSecret"] != "secret" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"apiKey": "k"})
			return
		}
		if r.Header.Get("X-API-KEY") != "k" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/items/item-1":
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "item-1", "status": itemStatus, "lastUpdatedAt": "2026-11-26T11:44:00Z"})
		case "/investments":
			page := r.URL.Query().Get("page")
			code := map[string]string{"1": "ITSA4", "2": "BBAS3"}[page]
			_ = json.NewEncoder(w).Encode(map[string]any{
				"totalPages": 2,
				"results":    []map[string]any{{"code": code, "type": "EQUITY", "subtype": "STOCK", "status": "ACTIVE", "quantity": 1, "value": 10, "balance": 10}},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFetchPluggyInvestmentsAuthAndPagination(t *testing.T) {
	srv := newPluggyServer(t, "UPDATED")
	svc := &Service{Config: config.Config{PluggyClientID: "id", PluggyClientSecret: "secret", PluggyItemIDs: []string{"item-1"}, PluggyBaseURL: srv.URL}}
	got, err := svc.fetchPluggyInvestments(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Code != "ITSA4" || got[1].Code != "BBAS3" || got[0].ItemID != "item-1" {
		t.Fatalf("unexpected investments: %+v", got)
	}

	svc.Config.PluggyClientSecret = "wrong"
	if _, err := svc.fetchPluggyInvestments(context.Background()); err == nil {
		t.Fatal("expected auth error")
	}
}

func TestFetchPluggyRejectsUnhealthyItem(t *testing.T) {
	srv := newPluggyServer(t, "LOGIN_ERROR")
	svc := &Service{Config: config.Config{PluggyClientID: "id", PluggyClientSecret: "secret", PluggyItemIDs: []string{"item-1"}, PluggyBaseURL: srv.URL}}
	if _, err := svc.fetchPluggyInvestments(context.Background()); err == nil {
		t.Fatal("expected error for LOGIN_ERROR item")
	}
}

func TestImportPluggyRemovesLeftoverB3(t *testing.T) {
	srv := newPluggyServer(t, "UPDATED")
	svc := newTestServiceWithConfig(t, config.Config{DefaultUserID: 1, PluggyClientID: "id", PluggyClientSecret: "secret", PluggyItemIDs: []string{"item-1"}, PluggyBaseURL: srv.URL})
	ctx := context.Background()
	if err := svc.upsertHoldings(ctx, []models.HoldingPayload{
		{Ticker: "BBAS3", Quantity: 5, AveragePrice: 9, AssetType: "stock"},
		{Ticker: "OLD3", Quantity: 1, AveragePrice: 1, AssetType: "stock"},
	}, "b3"); err != nil {
		t.Fatal(err)
	}
	if err := svc.upsertHoldings(ctx, []models.HoldingPayload{{Ticker: "AAPL", Quantity: 1, AveragePrice: 100, AssetType: "international_stock", Currency: "USD"}}, "ibkr"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ImportPluggy(ctx); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		var status string
		_ = svc.DB.QueryRowContext(ctx, `SELECT status FROM import_jobs ORDER BY id DESC LIMIT 1`).Scan(&status)
		if status == "completed" {
			break
		}
		if status == "failed" || time.Now().After(deadline) {
			t.Fatalf("job status %q", status)
		}
		time.Sleep(20 * time.Millisecond)
	}

	rows, err := svc.DB.QueryContext(ctx, `SELECT a.ticker, p.source FROM positions p JOIN assets a ON a.id=p.asset_id ORDER BY a.ticker`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]string{}
	for rows.Next() {
		var ticker, source string
		_ = rows.Scan(&ticker, &source)
		got[ticker] = source
	}
	want := map[string]string{"AAPL": "ibkr", "BBAS3": "pluggy", "ITSA4": "pluggy"}
	if len(got) != len(want) {
		t.Fatalf("positions: got %v want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("positions: got %v want %v", got, want)
		}
	}
}

func TestLoadTrackedAssetsIncludesPluggyPositions(t *testing.T) {
	svc := newTestServiceWithConfig(t, config.Config{DefaultUserID: 1})
	ctx := context.Background()
	if err := svc.upsertHoldings(ctx, []models.HoldingPayload{
		{Ticker: "BBAS3", Quantity: 5, AveragePrice: 9, AssetType: "stock", Currency: "BRL", CompanyName: "BANCO DO BRASIL S.A."},
	}, "pluggy"); err != nil {
		t.Fatal(err)
	}
	if err := svc.upsertHoldings(ctx, []models.HoldingPayload{
		{Ticker: "AAPL", Quantity: 1, AveragePrice: 100, AssetType: "stock", Currency: "USD"},
	}, "ibkr"); err != nil {
		t.Fatal(err)
	}
	tracked, err := svc.loadTrackedAssets(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(tracked) != 1 || tracked[0].Ticker != "BBAS3" || tracked[0].CompanyName != "BANCO DO BRASIL S.A." {
		t.Fatalf("tracked assets: got %+v, want only BBAS3 with its company name", tracked)
	}
}

func TestPluggyWithdrawn(t *testing.T) {
	got := pluggyWithdrawn([]PluggyInvestment{
		{ID: "a", Code: "HGRU11", Type: "EQUITY", Subtype: "REAL_ESTATE_FUND", Status: "TOTAL_WITHDRAWAL"},
		{ID: "b", Code: "BBAS3", Type: "EQUITY", Subtype: "STOCK", Status: "ACTIVE", Quantity: fp(10)},
		{ID: "c", Name: "LTN", Type: "FIXED_INCOME", Subtype: "TREASURY", Status: "TOTAL_WITHDRAWAL", DueDate: "2029-01-01T03:00:00.000Z"},
		{ID: "d", Name: "LTN", Type: "FIXED_INCOME", Subtype: "TREASURY", Status: "TOTAL_WITHDRAWAL", DueDate: "2029-01-01T03:00:00.000Z"},
		{ID: "e", Code: "PETRA30", Type: "EQUITY", Subtype: "OPTION", Status: "TOTAL_WITHDRAWAL"},
	})
	if len(got) != 2 || strings.Join(got["HGRU11"], ",") != "a" || strings.Join(got["TDPREFIXADO2029"], ",") != "c,d" {
		t.Fatalf("got %v", got)
	}
}

// Reproduces the production incident: Pluggy reported two held NTN-B bonds as
// TOTAL_WITHDRAWAL with no sale. They must be kept; a withdrawn FII with a
// recent SELL transaction is removed; an unreported position is kept.
func TestImportPluggyOnlyRemovesConfirmedSales(t *testing.T) {
	recent := time.Now().Add(-48 * time.Hour).UTC().Format(time.RFC3339)
	old := time.Now().Add(-200 * 24 * time.Hour).UTC().Format(time.RFC3339)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth":
			_ = json.NewEncoder(w).Encode(map[string]string{"apiKey": "k"})
		case "/items/item-1":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "UPDATED"})
		case "/investments":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"totalPages": 1,
				"results": []map[string]any{
					{"id": "bbas", "code": "BBAS3", "type": "EQUITY", "subtype": "STOCK", "status": "ACTIVE", "quantity": 1300, "value": 16.9, "balance": 21970},
					{"id": "hgru", "code": "HGRU11", "type": "EQUITY", "subtype": "REAL_ESTATE_FUND", "status": "TOTAL_WITHDRAWAL", "quantity": 0},
					{"id": "ntnb32", "name": "NTNB PRINC", "type": "FIXED_INCOME", "subtype": "TREASURY", "status": "TOTAL_WITHDRAWAL", "rateType": "IPCA", "dueDate": "2032-08-15T03:00:00.000Z", "quantity": 0},
					{"id": "ntnb40", "name": "NTNB PRINC", "type": "FIXED_INCOME", "subtype": "TREASURY", "status": "TOTAL_WITHDRAWAL", "rateType": "IPCA", "dueDate": "2040-08-15T03:00:00.000Z", "quantity": 0},
					// Active bond without a quantity: skipped, reported in the job detail.
					{"id": "lft", "name": "LFT", "type": "FIXED_INCOME", "subtype": "TREASURY", "status": "ACTIVE", "rateType": "SELIC", "dueDate": "2031-03-01T03:00:00.000Z", "balance": 29000},
				},
			})
		case "/investments/hgru/transactions":
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{{"type": "SELL", "date": recent}}})
		case "/investments/ntnb32/transactions":
			// Only an old sale: doesn't confirm today's withdrawal.
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{{"type": "SELL", "date": old}, {"type": "BUY", "date": recent}}})
		case "/investments/ntnb40/transactions":
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	svc := newTestServiceWithConfig(t, config.Config{DefaultUserID: 1, PluggyClientID: "id", PluggyClientSecret: "secret", PluggyItemIDs: []string{"item-1"}, PluggyBaseURL: srv.URL})
	ctx := context.Background()
	if err := svc.upsertHoldings(ctx, []models.HoldingPayload{
		{Ticker: "BBAS3", Quantity: 1300, AveragePrice: 14, AssetType: "stock"},
		{Ticker: "HGRU11", Quantity: 10, AveragePrice: 120, AssetType: "fii"},
		{Ticker: "TDIPCA2032", Quantity: 21.2, AveragePrice: 3124, AssetType: "government_bond"},
		{Ticker: "TDIPCA2040", Quantity: 23.19, AveragePrice: 1788, AssetType: "government_bond"},
		{Ticker: "TDSELIC2031", Quantity: 1.47, AveragePrice: 20241, AssetType: "government_bond"},
	}, "pluggy"); err != nil {
		t.Fatal(err)
	}

	jobID, _, err := svc.createJob(ctx, "pluggy", "running", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.runPluggyJob(ctx, jobID); err != nil {
		t.Fatal(err)
	}

	tickers, err := svc.positionTickersBySource(ctx, "pluggy")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(tickers, ","), "BBAS3,TDIPCA2032,TDIPCA2040,TDSELIC2031"; got != want {
		t.Fatalf("positions: got %s want %s", got, want)
	}
	job, _ := svc.GetLatestImportJob(ctx, []string{"pluggy"})
	for _, frag := range []string{
		"removed 1 sold (HGRU11)",
		"kept 2 marked withdrawn without a sale (TDIPCA2032, TDIPCA2040)",
		"kept 1 not reported by Pluggy (TDSELIC2031)",
		"skipped active: LFT (zero quantity)",
	} {
		if !strings.Contains(job.Detail, frag) {
			t.Errorf("job detail %q missing %q", job.Detail, frag)
		}
	}
}

func TestRestoreRemovedPosition(t *testing.T) {
	svc := newTestServiceWithConfig(t, config.Config{DefaultUserID: 1})
	ctx := context.Background()
	if err := svc.upsertHoldings(ctx, []models.HoldingPayload{
		{Ticker: "BBAS3", Quantity: 1300, AveragePrice: 14, AssetType: "stock"},
		{Ticker: "TDIPCA2040", Quantity: 23.19, AveragePrice: 1788, AssetType: "government_bond", CompanyName: "TD NTNB 2040"},
	}, "pluggy"); err != nil {
		t.Fatal(err)
	}
	if err := svc.SnapshotPortfolio(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.removePositionsByTickers(ctx, "pluggy", []string{"TDIPCA2040"}); err != nil {
		t.Fatal(err)
	}

	removed, err := svc.RecentlyRemovedPositions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0].Ticker != "TDIPCA2040" || removed[0].Quantity != 23.19 || removed[0].CompanyName != "TD NTNB 2040" {
		t.Fatalf("removed: %+v", removed)
	}

	if err := svc.RestorePosition(ctx, "tdipca2040"); err != nil {
		t.Fatal(err)
	}
	var qty, avg float64
	var source string
	if err := svc.DB.QueryRowContext(ctx, `SELECT p.quantity, p.avg_price, p.source FROM positions p JOIN assets a ON a.id=p.asset_id WHERE a.ticker='TDIPCA2040'`).Scan(&qty, &avg, &source); err != nil {
		t.Fatal(err)
	}
	if qty != 23.19 || avg != 1788 || source != "pluggy" {
		t.Fatalf("restored: qty=%v avg=%v source=%s", qty, avg, source)
	}
	if removed, _ := svc.RecentlyRemovedPositions(ctx); len(removed) != 0 {
		t.Fatalf("restored position still listed as removed: %+v", removed)
	}
	if err := svc.RestorePosition(ctx, "TDIPCA2040"); !errors.Is(err, ErrPositionExists) {
		t.Fatalf("second restore: want ErrPositionExists, got %v", err)
	}
	if err := svc.RestorePosition(ctx, "XXXX3"); !errors.Is(err, ErrPositionNotFound) {
		t.Fatalf("unknown ticker: want ErrPositionNotFound, got %v", err)
	}
}

func TestDismissRemovedPosition(t *testing.T) {
	svc := newTestServiceWithConfig(t, config.Config{DefaultUserID: 1})
	ctx := context.Background()
	if err := svc.upsertHoldings(ctx, []models.HoldingPayload{
		{Ticker: "BBAS3", Quantity: 1300, AveragePrice: 14, AssetType: "stock"},
		{Ticker: "HGRU11", Quantity: 10, AveragePrice: 120, AssetType: "fii"},
	}, "pluggy"); err != nil {
		t.Fatal(err)
	}
	if err := svc.SnapshotPortfolio(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.removePositionsByTickers(ctx, "pluggy", []string{"HGRU11"}); err != nil {
		t.Fatal(err)
	}

	if err := svc.DismissRemovedPosition(ctx, "hgru11"); err != nil {
		t.Fatal(err)
	}
	if removed, _ := svc.RecentlyRemovedPositions(ctx); len(removed) != 0 {
		t.Fatalf("dismissed position still listed: %+v", removed)
	}
	if err := svc.DismissRemovedPosition(ctx, "BBAS3"); !errors.Is(err, ErrPositionNotFound) {
		t.Fatalf("held ticker: want ErrPositionNotFound, got %v", err)
	}

	// Held again and removed on a later day → shown again.
	tomorrow := time.Now().In(snapshotLocation).AddDate(0, 0, 1).Format("2006-01-02")
	if _, err := svc.DB.ExecContext(ctx, `INSERT INTO position_snapshots(snapshot_date,ticker,asset_type,currency,quantity,avg_price,cost_basis_brl,market_value_brl,quote_status,captured_at) VALUES(?, 'HGRU11', 'fii', 'BRL', 5, 120, 600, 600, 'missing', ?)`, tomorrow, time.Now().UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	removed, err := svc.RecentlyRemovedPositions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0].Ticker != "HGRU11" || removed[0].Quantity != 5 {
		t.Fatalf("later removal should reappear: %+v", removed)
	}
}

func TestFixedIncomeLabelAndTicker(t *testing.T) {
	cases := []struct {
		inv         PluggyInvestment
		label, tick string
	}{
		// Real Nubank shape: the issuer is embedded in the name.
		{PluggyInvestment{Name: "CDB - NU FINANCEIRA S.A. - SOCIEDADE DE CREDITO, FINANCIAMENTO E INVESTIMENTO", DueDate: "2028-05-10T03:00:00.000Z"}, "CDB - NU FINANCEIRA", "CDBNUFINANCEIRA"},
		// Issuer only in the issuer field.
		{PluggyInvestment{Name: "LCI", Issuer: "BANCO INTER S.A."}, "LCI - BANCO INTER", "LCIBANCOINTER"},
		// Bare name.
		{PluggyInvestment{Name: "CDB"}, "CDB", "CDB"},
	}
	for _, c := range cases {
		if got := pluggyFixedIncomeLabel(c.inv); got != c.label {
			t.Errorf("label(%q)=%q want %q", c.inv.Name, got, c.label)
		}
		if got := pluggyFixedIncomeTicker(c.inv); got != c.tick {
			t.Errorf("ticker(%q)=%q want %q", c.inv.Name, got, c.tick)
		}
	}
}

// Nubank reports each CDB deposit separately (different maturities, odd
// R$ 0,01 unit counts); they collapse into one position per product+issuer.
func TestMapPluggyFixedIncomeGroupsDeposits(t *testing.T) {
	holdings, skipped := mapPluggyInvestments([]PluggyInvestment{
		{Name: "CDB - NU FINANCEIRA S.A. - SOCIEDADE DE CREDITO, FINANCIAMENTO E INVESTIMENTO", Type: "FIXED_INCOME", Subtype: "CDB", Status: "ACTIVE", DueDate: "2028-05-10T03:00:00.000Z",
			Quantity: fp(54303.4), Value: fp(0.01), AmountOriginal: fp(543.40), Balance: 656.14},
		{Name: "CDB - NU FINANCEIRA S.A. - SOCIEDADE DE CREDITO, FINANCIAMENTO E INVESTIMENTO", Type: "FIXED_INCOME", Subtype: "CDB", Status: "ACTIVE", DueDate: "2027-01-02T03:00:00.000Z",
			Quantity: fp(27003), Value: fp(0.01), AmountOriginal: fp(270.03), Balance: 270.12},
		// No amountOriginal: cost falls back to the balance.
		{Name: "CDB - NU FINANCEIRA S.A. - SOCIEDADE DE CREDITO, FINANCIAMENTO E INVESTIMENTO", Type: "FIXED_INCOME", Subtype: "CDB", Status: "ACTIVE", Balance: 83.74},
		{Name: "LCI - BANCO INTER S.A.", Type: "FIXED_INCOME", Subtype: "LCI", Status: "ACTIVE", Balance: 1000},
		{Name: "CDB - NU FINANCEIRA S.A. - SOCIEDADE DE CREDITO, FINANCIAMENTO E INVESTIMENTO", Type: "FIXED_INCOME", Subtype: "CDB", Status: "ACTIVE", Balance: 0},
		{Code: "PLURAL", Name: "Plural Debentures", Type: "MUTUAL_FUND", Subtype: "MULTIMARKET_FUND", Status: "ACTIVE", Quantity: fp(2519.65), Value: fp(1.99), Balance: 5002.38},
	})
	if len(holdings) != 3 || len(skipped) != 1 || skipped[0].Reason != "zero balance" {
		t.Fatalf("holdings=%+v skipped=%+v", holdings, skipped)
	}
	nu := holdings[0]
	if nu.Ticker != "CDBNUFINANCEIRA" || nu.CompanyName != "CDB - NU FINANCEIRA" || nu.AssetType != "fixed_income" || nu.Quantity != 1 {
		t.Errorf("nubank: %+v", nu)
	}
	if nu.AveragePrice != 897.17 || nu.LastPrice != 1010 {
		t.Errorf("nubank cost/value: avg=%v last=%v want 897.17/1010", nu.AveragePrice, nu.LastPrice)
	}
	if inter := holdings[1]; inter.Ticker != "LCIBANCOINTER" || inter.Quantity != 1 || inter.AveragePrice != 1000 {
		t.Errorf("inter: %+v", inter)
	}
	if fund := holdings[2]; fund.AssetType != "fund" || fund.LastPrice != 1.99 {
		t.Errorf("fund: %+v", fund)
	}
}

func TestIsSupersededPluggyRow(t *testing.T) {
	groups := []string{"CDBNUFINANCEIRA"}
	cases := []struct {
		ticker, typ string
		want        bool
	}{
		{"CDB", "other", true},
		{"CDBNUFINANCEIRASASOC20280510", "fixed_income", true},
		{"CDBNUFINANCEIRA", "fixed_income", false},
		{"LCIBANCOINTER", "fixed_income", false},
		{"TDIPCA2032", "government_bond", false},
		{"BBAS3", "stock", false},
	}
	for _, c := range cases {
		if got := isSupersededPluggyRow(c.ticker, c.typ, groups); got != c.want {
			t.Errorf("isSupersededPluggyRow(%q,%q)=%v want %v", c.ticker, c.typ, got, c.want)
		}
	}
}

// The production state after #85: the legacy 42k "CDB" row and per-deposit
// rows are replaced by one grouped position, and don't show as removed.
func TestImportPluggyReplacesOutdatedFixedIncomeRows(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth":
			_ = json.NewEncoder(w).Encode(map[string]string{"apiKey": "k"})
		case "/items/item-1":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "UPDATED"})
		case "/investments":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"totalPages": 1,
				"results": []map[string]any{
					{"id": "a", "name": "CDB - NU FINANCEIRA S.A. - SOCIEDADE DE CREDITO, FINANCIAMENTO E INVESTIMENTO", "type": "FIXED_INCOME", "subtype": "CDB", "status": "ACTIVE", "dueDate": "2028-05-10T03:00:00.000Z", "amountOriginal": 543.40, "balance": 656.14},
					{"id": "b", "name": "CDB - NU FINANCEIRA S.A. - SOCIEDADE DE CREDITO, FINANCIAMENTO E INVESTIMENTO", "type": "FIXED_INCOME", "subtype": "CDB", "status": "ACTIVE", "dueDate": "2027-01-02T03:00:00.000Z", "amountOriginal": 270.03, "balance": 270.12},
					{"id": "c", "code": "BBAS3", "type": "EQUITY", "subtype": "STOCK", "status": "ACTIVE", "quantity": 1300, "value": 17, "balance": 22100},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	svc := newTestServiceWithConfig(t, config.Config{DefaultUserID: 1, PluggyClientID: "id", PluggyClientSecret: "secret", PluggyItemIDs: []string{"item-1"}, PluggyBaseURL: srv.URL})
	ctx := context.Background()
	if err := svc.upsertHoldings(ctx, []models.HoldingPayload{
		{Ticker: "CDB", Quantity: 4286604.34, AveragePrice: 0.01, AssetType: "other"},
		{Ticker: "CDBNUFINANCEIRASASOC20280510", Quantity: 1, AveragePrice: 543.40, AssetType: "fixed_income"},
		{Ticker: "CDBNUFINANCEIRASASOC20270102", Quantity: 1, AveragePrice: 270.03, AssetType: "fixed_income"},
		{Ticker: "BBAS3", Quantity: 1300, AveragePrice: 17, AssetType: "stock"},
		{Ticker: "TDIPCA2032", Quantity: 21.2, AveragePrice: 3124, AssetType: "government_bond"},
	}, "pluggy"); err != nil {
		t.Fatal(err)
	}
	if err := svc.SnapshotPortfolio(ctx); err != nil {
		t.Fatal(err)
	}

	jobID, _, err := svc.createJob(ctx, "pluggy", "running", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.runPluggyJob(ctx, jobID); err != nil {
		t.Fatal(err)
	}

	tickers, _ := svc.positionTickersBySource(ctx, "pluggy")
	if got, want := strings.Join(tickers, ","), "BBAS3,CDBNUFINANCEIRA,TDIPCA2032"; got != want {
		t.Fatalf("positions: got %s want %s (legacy CDB rows replaced, unreported bond kept)", got, want)
	}
	removed, _ := svc.RecentlyRemovedPositions(ctx)
	if len(removed) != 0 {
		t.Fatalf("replaced rows must not show as removed: %+v", removed)
	}
	job, _ := svc.GetLatestImportJob(ctx, []string{"pluggy"})
	if !strings.Contains(job.Detail, "replaced 3 outdated rows") || !strings.Contains(job.Detail, "kept 1 not reported by Pluggy (TDIPCA2032)") {
		t.Errorf("job detail: %s", job.Detail)
	}
}

func TestImportPriceValuesFixedIncome(t *testing.T) {
	svc := newTestServiceWithConfig(t, config.Config{DefaultUserID: 1, QuotesEnabled: true, QuotesTTL: time.Minute})
	ctx := context.Background()
	if err := svc.upsertHoldings(ctx, []models.HoldingPayload{
		{Ticker: "CDBNUFINANCEIRA20280510", Quantity: 1, AveragePrice: 40000, LastPrice: 42866.04, AssetType: "fixed_income", CompanyName: "CDB Nu Financeira 2028"},
	}, "pluggy"); err != nil {
		t.Fatal(err)
	}
	positions, err := svc.GetPositions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p := positions[0]
	if p.MarketValueBRL != 42866.04 || p.CostBasisBRL != 40000 || p.QuoteStatus != "live" {
		t.Fatalf("position: %+v", p)
	}
	if p.PnLBRL < 2866.03 || p.PnLBRL > 2866.05 {
		t.Fatalf("pnl=%v", p.PnLBRL)
	}
}

func TestRemovePosition(t *testing.T) {
	svc := newTestServiceWithConfig(t, config.Config{DefaultUserID: 1})
	ctx := context.Background()
	if err := svc.upsertHoldings(ctx, []models.HoldingPayload{
		{Ticker: "CDB", Quantity: 4286604.34, AveragePrice: 0.01, AssetType: "other"},
		{Ticker: "BBAS3", Quantity: 1300, AveragePrice: 17, AssetType: "stock"},
	}, "pluggy"); err != nil {
		t.Fatal(err)
	}
	if err := svc.SnapshotPortfolio(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.RemovePosition(ctx, "cdb"); err != nil {
		t.Fatal(err)
	}
	tickers, _ := svc.positionTickersBySource(ctx, "pluggy")
	if strings.Join(tickers, ",") != "BBAS3" {
		t.Fatalf("positions: %v", tickers)
	}
	if removed, _ := svc.RecentlyRemovedPositions(ctx); len(removed) != 0 {
		t.Fatalf("a manual removal must not appear in Recently removed: %+v", removed)
	}
	if err := svc.RemovePosition(ctx, "CDB"); !errors.Is(err, ErrPositionNotFound) {
		t.Fatalf("second remove: want ErrPositionNotFound, got %v", err)
	}
}

func TestPluggyInvestmentDecodesLotFields(t *testing.T) {
	var inv PluggyInvestment
	raw := `{"id":"lot-1","issueDate":"2026-01-02T03:00:00.000Z","gracePeriodDate":"2026-07-02T03:00:00.000Z","taxes":0,"taxes2":12.5,"rate":1.25,"fixedAnnualRate":10.75,"updatedAt":"2026-03-04T05:06:07.000Z"}`
	if err := json.Unmarshal([]byte(raw), &inv); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if inv.UpdatedAt != "2026-03-04T05:06:07.000Z" {
		t.Errorf("UpdatedAt = %q, want %q", inv.UpdatedAt, "2026-03-04T05:06:07.000Z")
	}
	if inv.IssueDate != "2026-01-02T03:00:00.000Z" {
		t.Errorf("IssueDate = %q, want %q", inv.IssueDate, "2026-01-02T03:00:00.000Z")
	}
	if inv.GracePeriodDate != "2026-07-02T03:00:00.000Z" {
		t.Errorf("GracePeriodDate = %q, want %q", inv.GracePeriodDate, "2026-07-02T03:00:00.000Z")
	}
	// taxes of 0 must stay a non-nil pointer to 0, distinct from absent/null.
	if inv.Taxes == nil || *inv.Taxes != 0 {
		t.Errorf("Taxes = %v, want non-nil pointer to 0", inv.Taxes)
	}
	if inv.Taxes2 == nil || *inv.Taxes2 != 12.5 {
		t.Errorf("Taxes2 = %v, want non-nil pointer to 12.5", inv.Taxes2)
	}
	if inv.Rate == nil || *inv.Rate != 1.25 {
		t.Errorf("Rate = %v, want non-nil pointer to 1.25", inv.Rate)
	}
	if inv.FixedAnnualRate == nil || *inv.FixedAnnualRate != 10.75 {
		t.Errorf("FixedAnnualRate = %v, want non-nil pointer to 10.75", inv.FixedAnnualRate)
	}
}

func TestPluggyInvestmentLotFieldsNull(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"null", `{"id":"lot-1","issueDate":null,"gracePeriodDate":null,"taxes":null,"taxes2":null,"rate":null,"fixedAnnualRate":null,"updatedAt":null}`},
		{"absent", `{"id":"lot-1"}`},
	}
	for _, c := range cases {
		var inv PluggyInvestment
		if err := json.Unmarshal([]byte(c.raw), &inv); err != nil {
			t.Fatalf("%s: unmarshal: %v", c.name, err)
		}
		if inv.UpdatedAt != "" {
			t.Errorf("%s: UpdatedAt = %q, want empty", c.name, inv.UpdatedAt)
		}
		if inv.IssueDate != "" {
			t.Errorf("%s: IssueDate = %q, want empty", c.name, inv.IssueDate)
		}
		if inv.GracePeriodDate != "" {
			t.Errorf("%s: GracePeriodDate = %q, want empty", c.name, inv.GracePeriodDate)
		}
		if inv.Taxes != nil {
			t.Errorf("%s: Taxes = %v, want nil", c.name, *inv.Taxes)
		}
		if inv.Taxes2 != nil {
			t.Errorf("%s: Taxes2 = %v, want nil", c.name, *inv.Taxes2)
		}
		if inv.Rate != nil {
			t.Errorf("%s: Rate = %v, want nil", c.name, *inv.Rate)
		}
		if inv.FixedAnnualRate != nil {
			t.Errorf("%s: FixedAnnualRate = %v, want nil", c.name, *inv.FixedAnnualRate)
		}
	}
}

func TestPluggyPreviewRawIncludesLotFields(t *testing.T) {
	preview := PluggyPreview{
		Raw: []PluggyInvestment{{
			ID:              "lot-1",
			IssueDate:       "2026-01-02T03:00:00.000Z",
			GracePeriodDate: "2026-07-02T03:00:00.000Z",
			Taxes:           fp(0),
			Taxes2:          fp(12.5),
			Rate:            fp(1.25),
			FixedAnnualRate: fp(10.75),
			UpdatedAt:       "2026-03-04T05:06:07.000Z",
		}},
	}
	out, err := json.Marshal(preview)
	if err != nil {
		t.Fatalf("marshal preview: %v", err)
	}
	// Check keys with their values: a zero must be kept (not dropped), and the
	// values must come through, not just the keys.
	for _, want := range []string{
		`"issueDate":"2026-01-02T03:00:00.000Z"`,
		`"gracePeriodDate":"2026-07-02T03:00:00.000Z"`,
		`"taxes":0`,
		`"taxes2":12.5`,
		`"rate":1.25`,
		`"fixedAnnualRate":10.75`,
		`"updatedAt":"2026-03-04T05:06:07.000Z"`,
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("marshaled PluggyPreview missing %s: %s", want, out)
		}
	}
}
