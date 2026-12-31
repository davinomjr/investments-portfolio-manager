package services

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/models"
)

type connectorSnapshot struct {
	day, ticker, assetType, status string
	value                          float64
}

// Each row's cost is far from its value, so a cost that leaks into a value shows.
func connectorHistoryService(t *testing.T, now time.Time, rows ...connectorSnapshot) *Service {
	t.Helper()
	svc := connectorSyncService(t)
	newConnectorClock(svc, now)
	for _, r := range rows {
		if _, err := svc.DB.Exec(`INSERT INTO position_snapshots(snapshot_date, ticker, asset_type, currency, quantity, avg_price, cost_basis_brl, market_value_brl, quote_status, captured_at)
			VALUES(?, ?, ?, 'BRL', 3, 7777, 23331, ?, ?, '2041-03-15T12:00:00Z')`,
			r.day, r.ticker, r.assetType, r.value, r.status); err != nil {
			t.Fatal(err)
		}
	}
	return svc
}

func connectorReadHistory(t *testing.T, svc *Service, query models.HistoryQuery) models.HistoryList {
	t.Helper()
	got, err := svc.HistoryList(context.Background(), query)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// 2041-03-15T12:00:00Z
var connectorHistoryNow = time.Date(2041, 3, 15, 12, 0, 0, 0, time.UTC)

// January has three different days and ends before its last one. FAKE3 and FAKE11 are stored,
// so none of them is a removed position.
func connectorMonths(t *testing.T) *Service {
	t.Helper()
	svc := connectorHistoryService(t, connectorHistoryNow,
		connectorSnapshot{"2041-01-05", "FAKE3", "stock", "live", 100},
		connectorSnapshot{"2041-01-05", "FAKE11", "fii", "live", 10},
		connectorSnapshot{"2041-01-12", "FAKE3", "stock", "live", 900},
		connectorSnapshot{"2041-01-12", "FAKE11", "fii", "live", 90},
		connectorSnapshot{"2041-01-20", "FAKE3", "stock", "live", 200},
		connectorSnapshot{"2041-01-20", "FAKE4", "stock", "stale", 50},
		connectorSnapshot{"2041-01-20", "FAKE11", "fii", "missing", 20},
		connectorSnapshot{"2041-02-03", "FAKE3", "stock", "live", 300},
	)
	for _, ticker := range []string{"FAKE3", "FAKE4", "FAKE11"} {
		connectorInsertPosition(t, svc, connectorCostPosition{ticker: ticker, assetType: "stock", source: "pluggy", quantity: 1, avg: 1})
	}
	return svc
}

func connectorPoint(date string, total float64, byType map[string]float64) models.ValuePoint {
	return models.ValuePoint{Date: date, ValueBRL: total, ByAssetType: byType}
}

var (
	connectorJan5  = connectorPoint("2041-01-05", 110, map[string]float64{"stock": 100, "fii": 10})
	connectorJan12 = connectorPoint("2041-01-12", 990, map[string]float64{"stock": 900, "fii": 90})
	connectorJan20 = connectorPoint("2041-01-20", 270, map[string]float64{"stock": 250, "fii": 20})
	connectorFeb3  = connectorPoint("2041-02-03", 300, map[string]float64{"stock": 300})
)

func TestConnectorHistoryPoints(t *testing.T) {
	tests := []struct {
		name  string
		query models.HistoryQuery
		want  []models.ValuePoint
	}{
		{"a day is the sum of its positions, total and by type", models.HistoryQuery{From: "2041-01-01", To: "2041-02-28", Daily: true},
			[]models.ValuePoint{connectorJan5, connectorJan12, connectorJan20, connectorFeb3}},
		{"a month is its last snapshot, not its last day", models.HistoryQuery{From: "2041-01-01", To: "2041-02-28"},
			[]models.ValuePoint{connectorJan20, connectorFeb3}},
		{"both range edges are included", models.HistoryQuery{From: "2041-01-12", To: "2041-01-20", Daily: true},
			[]models.ValuePoint{connectorJan12, connectorJan20}},
		{"a month cut by the range is its last snapshot inside it", models.HistoryQuery{From: "2041-01-01", To: "2041-01-19"},
			[]models.ValuePoint{connectorJan12}},
		{"a range with no snapshot has an empty list", models.HistoryQuery{From: "2041-01-21", To: "2041-02-02"},
			[]models.ValuePoint{}},
	}
	svc := connectorMonths(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := connectorReadHistory(t, svc, tt.query)
			if !reflect.DeepEqual(got.Points, tt.want) {
				t.Errorf("points %+v, want %+v", got.Points, tt.want)
			}
		})
	}
}

func TestConnectorHistoryDefaultRange(t *testing.T) {
	tests := []struct {
		name     string
		now      time.Time
		query    models.HistoryQuery
		from, to string
		points   []string
	}{
		{"no dates give twelve months ending today, one point each", connectorHistoryNow, models.HistoryQuery{},
			"2040-04-01", "2041-03-15", []string{"2040-04-01", "2041-03-15"}},
		{"today is the day in Brazil", time.Date(2041, 4, 1, 2, 59, 59, 0, time.UTC), models.HistoryQuery{},
			"2040-04-01", "2041-03-31", []string{"2040-04-01", "2041-03-16"}},
		{"a last day alone ends its own twelve months", connectorHistoryNow, models.HistoryQuery{To: "2041-02-28"},
			"2040-03-01", "2041-02-28", []string{"2040-03-31", "2040-04-01"}},
		{"a first day alone runs to today", connectorHistoryNow, models.HistoryQuery{From: "2041-03-16"},
			"2041-03-16", "2041-03-15", []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var rows []connectorSnapshot
			for _, day := range []string{"2040-03-31", "2040-04-01", "2041-03-15", "2041-03-16"} {
				rows = append(rows, connectorSnapshot{day, "FAKE3", "stock", "live", 100})
			}
			got := connectorReadHistory(t, connectorHistoryService(t, tt.now, rows...), tt.query)
			dates := []string{}
			for _, p := range got.Points {
				dates = append(dates, p.Date)
			}
			if got.From != tt.from || got.To != tt.to || !reflect.DeepEqual(dates, tt.points) {
				t.Errorf("from %s to %s points %v, want from %s to %s points %v", got.From, got.To, dates, tt.from, tt.to, tt.points)
			}
		})
	}
}

func TestConnectorHistoryDailyPointsEqualThePages(t *testing.T) {
	svc := connectorMonths(t)
	page, err := svc.GetPortfolioHistory(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	got := connectorReadHistory(t, svc, models.HistoryQuery{Daily: true})
	if len(got.Points) != 4 || len(page.Points) != 4 {
		t.Fatalf("points %d, page %d, want 4", len(got.Points), len(page.Points))
	}
	for i, p := range page.Points {
		if want := connectorPoint(p.Date, p.MarketValueBRL, p.ByAssetType); !reflect.DeepEqual(got.Points[i], want) {
			t.Errorf("point %+v, page %+v", got.Points[i], want)
		}
	}
}

func TestConnectorHistoryRemovedValueIsNullWithNoPrice(t *testing.T) {
	tests := []struct {
		status string
		want   *float64
	}{
		{"live", connectorNum(120)},
		{"stale", connectorNum(120)},
		{"missing", nil},
	}
	for _, tt := range tests {
		t.Run(tt.status, func(t *testing.T) {
			svc := connectorHistoryService(t, connectorHistoryNow, connectorSnapshot{"2041-03-10", "FAKE3", "stock", tt.status, 120})
			got := connectorReadHistory(t, svc, models.HistoryQuery{})
			want := []models.RemovedValue{{Ticker: "FAKE3", AssetType: "stock", Currency: "BRL", Quantity: 3, ValueBRL: tt.want, LastSeen: "2041-03-10"}}
			if !reflect.DeepEqual(got.Removed, want) {
				t.Errorf("removed %+v, want %+v", got.Removed, want)
			}
		})
	}
}

// The range asked for is far from the removed position, which is listed all the same.
func TestConnectorHistoryRemovedWithinFourteenDays(t *testing.T) {
	tests := []struct {
		name, lastSeen string
		want           int
	}{
		{"14 days ago", "2041-03-01", 1},
		{"15 days ago", "2041-02-28", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := connectorHistoryService(t, connectorHistoryNow, connectorSnapshot{tt.lastSeen, "FAKE3", "stock", "live", 120})
			got := connectorReadHistory(t, svc, models.HistoryQuery{From: "2040-01-01", To: "2040-01-31"})
			if got.Removed == nil || len(got.Removed) != tt.want {
				t.Errorf("removed %+v, want %d", got.Removed, tt.want)
			}
		})
	}
}

func TestConnectorHistoryRemovedPageAnswerIsUnchanged(t *testing.T) {
	svc := connectorHistoryService(t, connectorHistoryNow, connectorSnapshot{"2041-03-10", "FAKE3", "stock", "missing", 120})
	removed, err := svc.RecentlyRemovedPositions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(removed)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"ticker":"FAKE3","asset_type":"stock","currency":"BRL","quantity":3,"avg_price":7777,"market_value_brl":120,"last_seen":"2041-03-10"}]`
	if string(got) != want {
		t.Errorf("removed %s, want %s", got, want)
	}
}

func TestConnectorHistoryCarriesTheSyncState(t *testing.T) {
	svc := connectorHistoryService(t, connectorHistoryNow)
	connectorJob(t, svc, connectorPluggySource, "completed", "2041-03-15T10:00:00Z", "2041-03-15T10:05:00Z")
	want, err := svc.InvestmentSyncs(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := connectorReadHistory(t, svc, models.HistoryQuery{})
	if !reflect.DeepEqual(got.Syncs, want) || reflect.DeepEqual(got.Syncs, models.InvestmentSyncs{}) {
		t.Errorf("syncs %+v, want %+v", got.Syncs, want)
	}
}

// By value the order is FAKE3, FAKE1, FAKE2, and FAKE1 has no price, so its value is its cost.
func connectorRemovedNeighbours(t *testing.T) *Service {
	t.Helper()
	return connectorHistoryService(t, connectorHistoryNow,
		connectorSnapshot{"2041-03-10", "FAKE3", "stock", "live", 1010},
		connectorSnapshot{"2041-03-10", "FAKE1", "fund", "missing", 1000},
		connectorSnapshot{"2041-03-10", "FAKE2", "stock", "live", 990},
	)
}

func TestConnectorHistoryRemovedOrderHidesTheMissingValue(t *testing.T) {
	got := connectorReadHistory(t, connectorRemovedNeighbours(t), models.HistoryQuery{})
	tickers := []string{}
	for _, r := range got.Removed {
		tickers = append(tickers, r.Ticker)
	}
	if want := []string{"FAKE2", "FAKE3", "UNNAMED (1)"}; !reflect.DeepEqual(tickers, want) {
		t.Errorf("removed %v, want %v", tickers, want)
	}
}

func TestConnectorHistoryRemovedPageOrderIsByValue(t *testing.T) {
	removed, err := connectorRemovedNeighbours(t).RecentlyRemovedPositions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	tickers := []string{}
	for _, r := range removed {
		tickers = append(tickers, r.Ticker)
	}
	if want := []string{"FAKE3", "FAKE1", "FAKE2"}; !reflect.DeepEqual(tickers, want) {
		t.Errorf("removed %v, want %v", tickers, want)
	}
}
