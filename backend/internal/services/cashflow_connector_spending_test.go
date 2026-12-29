package services

import (
	"bytes"
	"context"
	"log"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"investments-portfolio-manager/backend/internal/connector"
	"investments-portfolio-manager/backend/internal/testfixture"
)

const (
	connectorSpendingTool      = "get_spending_by_category"
	connectorSpendingTravelCat = "fake-cat-travel"
	connectorSpendingNegative  = "A negative category means money came back; it is not spending."
)

func connectorSpendingText(t *testing.T, svc *Service) string {
	t.Helper()
	ts := httptest.NewServer(connector.New(time.Now, log.New(&bytes.Buffer{}, "", 0), svc))
	t.Cleanup(ts.Close)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: ts.URL}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { cs.Close() })
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: connectorSpendingTool})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if res.IsError {
		t.Fatalf("result is an error: %+v", res.Content[0])
	}
	return res.Content[0].(*mcp.TextContent).Text
}

func connectorSpendingRow(t *testing.T, svc *Service, id, date, category string, amount float64) {
	t.Helper()
	cashflowLoadTx(t, svc, testfixture.Row{
		ID: id, AccountID: cashflowLoadBankID, Date: date, Description: testfixture.Description(cfSumInvestDesc),
		Amount: amount, Type: cfSumTxType(amount), Status: txStatusPosted, PluggyCategoryID: category,
	}, "")
}

// connectorSpendingFixture extends the overview rows back to May, so May is averaged for
// the review but is too old for the page, and holds a category found nowhere else.
func connectorSpendingFixture(t *testing.T) *Service {
	t.Helper()
	svc := connectorOverviewFixture(t, 500_00)
	cfSumMapCategory(t, svc, connectorSpendingTravelCat, classSpending, "Travel")
	connectorSpendingRow(t, svc, "fake-trv-05", "2026-05-01", connectorSpendingTravelCat, -120)
	connectorOverviewJob(t, svc, cashflowJobCompleted, "2026-12-19T15:00:00Z")
	connectorOverviewJob(t, svc, cashflowJobFailed, "2026-12-21T09:00:00Z")
	return svc
}

// connectorSpendingWant is worked out by hand. The page averages June to November and the
// review average May to October, each over 6 months with the empty ones as zero.
const connectorSpendingWant = `{
	"currency": "BRL",
	"this_month": {"month": "2026-12", "through_day": 21},
	"page_average_spending": {"months_used": 6, "months": ["2026-06", "2026-07", "2026-08", "2026-09", "2026-10", "2026-11"]},
	"review_average_spending": {
		"reviewed_month": "2026-11", "reviewed_month_is_previous_month": true,
		"months_averaged": ["2026-05", "2026-06", "2026-07", "2026-08", "2026-09", "2026-10"]
	},
	"categories": [
		{"category": "Groceries", "months": [
			{"month": "2026-06", "amount": 0.00}, {"month": "2026-07", "amount": 0.00}, {"month": "2026-08", "amount": 0.00},
			{"month": "2026-09", "amount": 100.00}, {"month": "2026-10", "amount": 200.00}, {"month": "2026-11", "amount": 90.00}
		], "page_average": 65.00, "review_average": 50.00, "this_month_so_far": 50.00},
		{"category": "Transport", "months": [
			{"month": "2026-06", "amount": 0.00}, {"month": "2026-07", "amount": 0.00}, {"month": "2026-08", "amount": 0.00},
			{"month": "2026-09", "amount": 50.00}, {"month": "2026-10", "amount": 30.00}, {"month": "2026-11", "amount": 60.00}
		], "page_average": 23.33, "review_average": 13.33, "this_month_so_far": 0.00},
		{"category": "Travel", "months": [
			{"month": "2026-06", "amount": 0.00}, {"month": "2026-07", "amount": 0.00}, {"month": "2026-08", "amount": 0.00},
			{"month": "2026-09", "amount": 0.00}, {"month": "2026-10", "amount": 0.00}, {"month": "2026-11", "amount": 0.00}
		], "page_average": 0.00, "review_average": 20.00, "this_month_so_far": 0.00}
	],
	"sync": {"syncing": false, "stale": true, "failed": true, "data_stops_at": "2026-12-18", "connections_needing_attention": 1},
	"notes": [
		"The current month is partial: it stops today, so compare it only with the same part of earlier months.",
		"Moves between own accounts are neither income nor spending.",
		"The last sync failed. The data stops at 18 Dec 2026 (Brazil time) and may be incomplete.",
		"The data is stale. It stops at 18 Dec 2026 (Brazil time).",
		"1 connection(s) need attention; their data may be incomplete.",
		"Salary income is not classified, so income may be understated and spending may look lower than it was.",
		"The settings that recognise one income source are incomplete, so its income is not classified.",
		"Marketplace income is not classified, so income may be understated and spending may look lower than it was.",
		"The settings that recognise money from the owner's connected accounts are missing, so some transfers may be classified wrongly."
	]
}`

func TestConnectorSpendingByCategoryFigures(t *testing.T) {
	text := connectorSpendingText(t, connectorSpendingFixture(t))
	got := connectorOverviewDecode(t, text)
	want := connectorOverviewDecode(t, connectorSpendingWant)
	if len(got) != len(want) {
		t.Errorf("result has %d fields, want %d", len(got), len(want))
	}
	connectorOverviewSame(t, got, connectorSpendingWant)
	for _, hidden := range []string{"mkr", cashflowLoadBankID, cashflowLoadItem, "fake-"} {
		if strings.Contains(text, hidden) {
			t.Errorf("result contains %q", hidden)
		}
	}
}

func TestConnectorSpendingByCategoryNegativeNote(t *testing.T) {
	tests := []struct {
		name, date, field string
		want              any
	}{
		{"only in the review average", "2026-05-02", "review_average", "-63.33"},
		{"only this month", "2026-12-07", "this_month_so_far", "-500.00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := connectorSpendingFixture(t)
			connectorSpendingRow(t, svc, "fake-refund", tt.date, connectorSpendingTravelCat, 500)
			got := connectorOverviewDecode(t, connectorSpendingText(t, svc))
			travel := got["categories"].([]any)[2].(map[string]any)
			if n := travel[tt.field]; !reflect.DeepEqual(n, connectorOverviewDecode(t, `{"n": `+tt.want.(string)+`}`)["n"]) {
				t.Errorf("Travel %s = %v, want %v", tt.field, n, tt.want)
			}
			if !slices.Contains(got["notes"].([]any), any(connectorSpendingNegative)) {
				t.Errorf("notes lack the negative category note: %v", got["notes"])
			}
		})
	}
}

func TestConnectorSpendingByCategoryUnknownsAreNull(t *testing.T) {
	t.Run("no data", func(t *testing.T) {
		got := connectorOverviewDecode(t, connectorSpendingText(t, cfSumService(t)))
		connectorOverviewSame(t, got, `{
			"page_average_spending": {"months_used": 0, "months": []},
			"review_average_spending": null,
			"categories": [],
			"sync": {"syncing": false, "stale": true, "failed": false, "data_stops_at": null, "connections_needing_attention": 0}
		}`)
	})
	tests := []struct {
		name, date, want string
	}{
		{"one full month has no review average", "2026-11-01",
			`[{"category": "Groceries", "months": [{"month": "2026-11", "amount": 10.00}],
			"page_average": 10.00, "review_average": null, "this_month_so_far": 0.00}]`},
		{"no full month has no average", "2026-12-02",
			`[{"category": "Groceries", "months": [], "page_average": null, "review_average": null, "this_month_so_far": 10.00}]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := cfSumService(t)
			cashflowLoadAccount(t, svc, cashflowLoadBankID, cashflowLoadItem, accountTypeBank, "", cfSumFirstDone, cfSumFirstDone)
			cfSumMapCategory(t, svc, cfSumGroceriesCat, classSpending, cfSumGroceries)
			connectorSpendingRow(t, svc, "fake-first", tt.date, cfSumGroceriesCat, -10)
			got := connectorOverviewDecode(t, connectorSpendingText(t, svc))
			connectorOverviewSame(t, got, `{"categories": `+tt.want+`}`)
		})
	}
}
