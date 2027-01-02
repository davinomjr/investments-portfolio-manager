package services

import (
	"bytes"
	"context"
	"log"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"investments-portfolio-manager/backend/internal/connector"
)

func connectorHistoryText(t *testing.T, svc *Service, args map[string]any) string {
	t.Helper()
	ts := httptest.NewServer(connector.New(time.Now, log.New(&bytes.Buffer{}, "", 0), svc))
	t.Cleanup(ts.Close)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: ts.URL}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { cs.Close() })
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_portfolio_history", Arguments: args})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if res.IsError {
		t.Fatalf("result is an error: %+v", res.Content[0])
	}
	return res.Content[0].(*mcp.TextContent).Text
}

// The months fixture with two positions sold five days before the fixed day, one of them
// stored without a price, and both syncs and a deposit stored that morning.
func connectorHistoryToolService(t *testing.T) *Service {
	t.Helper()
	svc := connectorMonths(t)
	for _, query := range []string{
		`INSERT INTO assets(ticker, asset_type, currency) VALUES('FAKE9', 'stock', 'BRL')`,
		`INSERT INTO asset_metadata(asset_id, company_name, last_updated)
			SELECT id, 'Made Up Gone', '2041-03-10T12:00:00Z' FROM assets WHERE ticker = 'FAKE9'`,
		`INSERT INTO position_snapshots(snapshot_date, ticker, asset_type, currency, quantity, avg_price, cost_basis_brl, market_value_brl, quote_status, captured_at) VALUES
			('2041-03-10', 'FAKE9', 'stock', 'BRL', 3, 7777, 23331, 40.5, 'live', '2041-03-10T12:00:00Z'),
			('2041-03-10', 'FAKE1', 'fund', 'BRL', 2, 500, 1000, 1000, 'missing', '2041-03-10T12:00:00Z')`,
	} {
		if _, err := svc.DB.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	for _, source := range []string{connectorPluggySource, connectorIBKRSource} {
		connectorJob(t, svc, source, "completed", "2041-03-15T10:00:00Z", "2041-03-15T10:05:00Z")
	}
	// Stored by that sync, so the deposits are not reported as outdated.
	connectorLot(t, svc, "fake-lot", "2041-03-15T10:01:00Z")
	return svc
}

// Every figure is worked out by hand from the rows of the fixtures.
func TestConnectorHistoryToolWholeResult(t *testing.T) {
	const (
		head = `{"currency":"BRL","period":{"from":"2040-04-01","to":"2041-03-15"},`
		sync = `"investment_sync":{"pluggy":{"stale":false,"failed":false,"data_stops_at":"2041-03-15"},` +
			`"ibkr":{"stale":false,"failed":false,"data_stops_at":"2041-03-15"},"deposits_may_be_outdated":false},`
		notes = `"Value also changes with deposits and withdrawals, so growth is not return.",` +
			`"Read every value with care: any point may count a position at its cost when its price was missing, ` +
			`or use an old price or the estimated dollar rate, or still count a position that was already sold."`
		jan5    = `{"by_asset_type":{"fii":10.00,"stock":100.00},"date":"2041-01-05","value_brl":110.00}`
		jan12   = `{"by_asset_type":{"fii":90.00,"stock":900.00},"date":"2041-01-12","value_brl":990.00}`
		jan20   = `{"by_asset_type":{"fii":20.00,"stock":250.00},"date":"2041-01-20","value_brl":270.00}`
		feb3    = `{"by_asset_type":{"stock":300.00},"date":"2041-02-03","value_brl":300.00}`
		mar10   = `{"by_asset_type":{"fund":1000.00,"stock":40.50},"date":"2041-03-10","value_brl":1040.50}`
		removed = `{"name":"removed_positions","rows":[` +
			`{"asset_type":"stock","currency":"BRL","last_seen":"2041-03-10","name":"Made Up Gone","quantity":3,"ticker":"FAKE9","value_brl":40.50},` +
			`{"asset_type":"fund","currency":"BRL","last_seen":"2041-03-10","name":"","quantity":2,"ticker":"UNNAMED (1)","value_brl":null}]}`
	)
	tests := []struct {
		name string
		args map[string]any
		want string
	}{
		{"monthly", nil, head + sync + `"notes":[` + notes + `],"sections":[{"name":"points","rows":[` +
			jan20 + `,` + feb3 + `,` + mar10 + `]},` + removed + `]}`},
		{"daily", map[string]any{"interval": "daily"}, head + sync + `"notes":[` + notes + `],"sections":[{"name":"points","rows":[` +
			jan5 + `,` + jan12 + `,` + jan20 + `,` + feb3 + `,` + mar10 + `]},` + removed + `]}`},
		{"empty range", map[string]any{"from": "2040-01-01", "to": "2040-01-31"},
			`{"currency":"BRL","period":{"from":"2040-01-01","to":"2040-01-31"},` + sync + `"notes":[` + notes +
				`,"No portfolio value is stored for any day in this date range."],"sections":[` + removed + `]}`},
	}
	svc := connectorHistoryToolService(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := connectorHistoryText(t, svc, tt.args); got != tt.want {
				t.Errorf("result =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}
