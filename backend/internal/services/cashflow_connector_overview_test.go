package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"investments-portfolio-manager/backend/internal/connector"
	"investments-portfolio-manager/backend/internal/testfixture"
)

func connectorOverviewText(t *testing.T, svc *Service) string {
	t.Helper()
	return connectorToolText(t, svc, "get_cash_flow_overview")
}

func connectorToolText(t *testing.T, svc *Service, name string) string {
	t.Helper()
	ts := httptest.NewServer(connector.New(time.Now, log.New(&bytes.Buffer{}, "", 0), svc))
	t.Cleanup(ts.Close)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: ts.URL}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { cs.Close() })
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if res.IsError {
		t.Fatalf("result is an error: %+v", res.Content[0])
	}
	return res.Content[0].(*mcp.TextContent).Text
}

// connectorOverviewFixture adds to the page fixture current-month income and investment moves,
// a reserve with one liquidity snapshot, and a connection needing attention whose texts must not be sent.
func connectorOverviewFixture(t *testing.T, reserve int64) *Service {
	t.Helper()
	svc := cfSumFixture(t)
	svc.Config.Cashflow.ReserveCents = &reserve
	svc.Config.Cashflow.LiquidityTickers = []string{"FAKELIQ"}
	for _, r := range []cfSumRow{
		{id: "fake-sal-12", date: "2026-12-01", source: sourceSalary, amount: 1000},
		{id: "fake-rsu-12", date: "2026-12-02", source: sourceRSU, amount: 200},
		{id: "fake-oth-12", date: "2026-12-03", source: sourceOtherIncome, amount: 70},
		{id: "fake-inv-12", date: "2026-12-04", category: cfSumInvestCat, amount: -400},
		{id: "fake-red-12", date: "2026-12-06", category: cfSumInvestCat, amount: 90},
	} {
		cashflowLoadTx(t, svc, testfixture.Row{
			ID: r.id, AccountID: cashflowLoadBankID, Date: r.date,
			Description: testfixture.Description(cfSumInvestDesc), Amount: r.amount, Type: cfSumTxType(r.amount),
			Status: txStatusPosted, PluggyCategoryID: r.category,
		}, r.source)
	}
	connectorOverviewExec(t, svc, cfLiqSeedSQL, "2026-12-10", "FAKELIQ", 800.5)
	connectorOverviewExec(t, svc, cfStatusInsertItem, cashflowLoadItem, "mkrbankname", "LOGIN_ERROR", "mkrreason",
		"2026-12-18T15:00:00Z", "2026-12-21T09:00:00Z")
	return svc
}

func connectorOverviewExec(t *testing.T, svc *Service, query string, args ...any) {
	t.Helper()
	if _, err := svc.DB.ExecContext(context.Background(), query, args...); err != nil {
		t.Fatalf("seed: %v", err)
	}
}

func connectorOverviewJob(t *testing.T, svc *Service, status, at string) {
	t.Helper()
	connectorOverviewExec(t, svc, cfStatusInsertJobSQL, pluggyAccountsSource, status, "mkrdetail", at, at)
}

// connectorOverviewWant is worked out by hand from the fixture. Spending through day 21 was 150, 230
// and 150 from September to November, so the usual and the page average are 530/3.
const connectorOverviewWant = `{
	"currency": "BRL",
	"this_month": {
		"month": "2026-12", "through_day": 21, "usual_months_used": 3,
		"income": {"current": 1270.00, "usual": 3233.33, "change_percent": -60.72160899134948},
		"salary": 1000.00, "rsu": 200.00, "other_income": 70.00,
		"spending": {"current": 50.00, "usual": 176.67, "change_percent": -71.69864719533594},
		"surplus": {"current": 1220.00, "usual": 3056.67, "change_percent": -60.0872845285883},
		"invested": {"current": 310.00, "usual": 133.33, "change_percent": 132.50581264531613},
		"invested_applied": 400.00, "invested_redeemed": 90.00,
		"spending_categories": [
			{"category": "Groceries", "current": 50.00, "usual": 130.00, "change_percent": -61.53846153846154},
			{"category": "Transport", "current": 0.00, "usual": 46.67, "change_percent": -100}
		]
	},
	"months": [
		{"month":"2026-01","current":false,"full":false,"accounts_covered":0,"accounts_in_scope":1,"income":0.00,"salary":0.00,"rsu":0.00,"other_income":0.00,"spending":0.00,"surplus":0.00,"savings_rate_percent":null,"invested":0.00,"into_liquidity":0.00},
		{"month":"2026-02","current":false,"full":false,"accounts_covered":0,"accounts_in_scope":1,"income":0.00,"salary":0.00,"rsu":0.00,"other_income":0.00,"spending":0.00,"surplus":0.00,"savings_rate_percent":null,"invested":0.00,"into_liquidity":0.00},
		{"month":"2026-03","current":false,"full":false,"accounts_covered":0,"accounts_in_scope":1,"income":0.00,"salary":0.00,"rsu":0.00,"other_income":0.00,"spending":0.00,"surplus":0.00,"savings_rate_percent":null,"invested":0.00,"into_liquidity":0.00},
		{"month":"2026-04","current":false,"full":false,"accounts_covered":0,"accounts_in_scope":1,"income":0.00,"salary":0.00,"rsu":0.00,"other_income":0.00,"spending":0.00,"surplus":0.00,"savings_rate_percent":null,"invested":0.00,"into_liquidity":0.00},
		{"month":"2026-05","current":false,"full":false,"accounts_covered":0,"accounts_in_scope":1,"income":0.00,"salary":0.00,"rsu":0.00,"other_income":0.00,"spending":0.00,"surplus":0.00,"savings_rate_percent":null,"invested":0.00,"into_liquidity":0.00},
		{"month":"2026-06","current":false,"full":false,"accounts_covered":0,"accounts_in_scope":1,"income":0.00,"salary":0.00,"rsu":0.00,"other_income":0.00,"spending":0.00,"surplus":0.00,"savings_rate_percent":null,"invested":0.00,"into_liquidity":0.00},
		{"month":"2026-07","current":false,"full":false,"accounts_covered":0,"accounts_in_scope":1,"income":0.00,"salary":0.00,"rsu":0.00,"other_income":0.00,"spending":0.00,"surplus":0.00,"savings_rate_percent":null,"invested":0.00,"into_liquidity":0.00},
		{"month":"2026-08","current":false,"full":false,"accounts_covered":0,"accounts_in_scope":1,"income":0.00,"salary":0.00,"rsu":0.00,"other_income":0.00,"spending":0.00,"surplus":0.00,"savings_rate_percent":null,"invested":0.00,"into_liquidity":0.00},
		{"month":"2026-09","current":false,"full":true,"accounts_covered":1,"accounts_in_scope":1,"income":3000.00,"salary":3000.00,"rsu":0.00,"other_income":0.00,"spending":150.00,"surplus":2850.00,"savings_rate_percent":95,"invested":0.00,"into_liquidity":0.00},
		{"month":"2026-10","current":false,"full":true,"accounts_covered":1,"accounts_in_scope":1,"income":3700.00,"salary":3000.00,"rsu":500.00,"other_income":200.00,"spending":230.00,"surplus":3470.00,"savings_rate_percent":93.78378378378378,"invested":400.00,"into_liquidity":200.00},
		{"month":"2026-11","current":false,"full":true,"accounts_covered":1,"accounts_in_scope":1,"income":3000.00,"salary":3000.00,"rsu":0.00,"other_income":0.00,"spending":150.00,"surplus":2850.00,"savings_rate_percent":95,"invested":0.00,"into_liquidity":0.00},
		{"month":"2026-12","current":true,"full":false,"accounts_covered":1,"accounts_in_scope":1,"income":1270.00,"salary":1000.00,"rsu":200.00,"other_income":70.00,"spending":50.00,"surplus":1220.00,"savings_rate_percent":96.06299212598425,"invested":310.00,"into_liquidity":0.00}
	],
	"page_average_spending": {"total": 176.67, "months_used": 3, "months": ["2026-09", "2026-10", "2026-11"]},
	"review_average_spending": {"reviewed_month": "2026-11", "reviewed_month_is_previous_month": true, "months_averaged": ["2026-09", "2026-10"], "total": 190.00},
	"reserve": {
		"liquidity_configured": true, "balance_as_of": "2026-12-10", "liquidity_balance": 800.50, "reserve_target": 500.00,
		"emergency_reserve": 500.00, "available_above_reserve": 300.50, "missing_from_reserve": 0.00, "coverage_months": 2.8301352804664064
	},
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

// With no data, every unknown figure is null, never 0.
const connectorOverviewEmptyThisMonth = `{
	"month": "2026-12", "through_day": 21, "usual_months_used": 0,
	"income": {"current": 0.00, "usual": null, "change_percent": null},
	"salary": 0.00, "rsu": 0.00, "other_income": 0.00,
	"spending": {"current": 0.00, "usual": null, "change_percent": null},
	"surplus": {"current": 0.00, "usual": null, "change_percent": null},
	"invested": {"current": 0.00, "usual": null, "change_percent": null},
	"invested_applied": 0.00, "invested_redeemed": 0.00, "spending_categories": []
}`

// connectorOverviewDecode keeps numbers as written, so 50.00 and 50 differ.
func connectorOverviewDecode(t *testing.T, text string) map[string]any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var out map[string]any
	if err := dec.Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out
}

// connectorOverviewSame compares each named field of want with the same field of got.
func connectorOverviewSame(t *testing.T, got map[string]any, want string) {
	t.Helper()
	for key, value := range connectorOverviewDecode(t, want) {
		if !reflect.DeepEqual(got[key], value) {
			g, _ := json.Marshal(got[key])
			w, _ := json.Marshal(value)
			t.Errorf("%s =\n%s\nwant\n%s", key, g, w)
		}
	}
}

func TestConnectorCashFlowOverviewFigures(t *testing.T) {
	svc := connectorOverviewFixture(t, 500_00)
	connectorOverviewJob(t, svc, cashflowJobCompleted, "2026-12-19T15:00:00Z")
	connectorOverviewJob(t, svc, cashflowJobFailed, "2026-12-21T09:00:00Z")
	text := connectorOverviewText(t, svc)
	got := connectorOverviewDecode(t, text)
	want := connectorOverviewDecode(t, connectorOverviewWant)
	if len(got) != len(want) {
		t.Errorf("result has %d fields, want %d", len(got), len(want))
	}
	connectorOverviewSame(t, got, connectorOverviewWant)
	for _, hidden := range []string{"mkr", cashflowLoadBankID, cashflowLoadItem, "fake-sal"} {
		if strings.Contains(text, hidden) {
			t.Errorf("result contains %q", hidden)
		}
	}
}

func TestConnectorCashFlowOverviewUnknownsAreNull(t *testing.T) {
	got := connectorOverviewDecode(t, connectorOverviewText(t, cfSumService(t)))
	connectorOverviewSame(t, got, `{
		"this_month": `+connectorOverviewEmptyThisMonth+`,
		"page_average_spending": {"total": null, "months_used": 0, "months": []},
		"review_average_spending": null,
		"reserve": {
			"liquidity_configured": false, "balance_as_of": null, "liquidity_balance": null, "reserve_target": null,
			"emergency_reserve": null, "available_above_reserve": null, "missing_from_reserve": null, "coverage_months": null
		},
		"sync": {"syncing": false, "stale": true, "failed": false, "data_stops_at": null, "connections_needing_attention": 0}
	}`)
}

func TestConnectorCashFlowOverviewReserveBelowTarget(t *testing.T) {
	got := connectorOverviewDecode(t, connectorOverviewText(t, connectorOverviewFixture(t, 900_00)))
	connectorOverviewSame(t, got, `{"reserve": {
		"liquidity_configured": true, "balance_as_of": "2026-12-10", "liquidity_balance": 800.50, "reserve_target": 900.00,
		"emergency_reserve": 800.50, "available_above_reserve": 0.00, "missing_from_reserve": 99.50, "coverage_months": 4.531046584026717
	}}`)
}

func TestConnectorCashFlowOverviewSyncStates(t *testing.T) {
	tests := []struct {
		name string
		jobs [][2]string
		want string
	}{
		{
			name: "running after a recent sync",
			jobs: [][2]string{{cashflowJobCompleted, "2026-12-21T10:00:00Z"}, {"running", "2026-12-21T11:59:00Z"}},
			want: `{"syncing": true, "stale": false, "failed": false, "data_stops_at": "2026-12-21", "connections_needing_attention": 0}`,
		},
		{
			name: "failed after a recent sync",
			jobs: [][2]string{{cashflowJobCompleted, "2026-12-21T10:00:00Z"}, {cashflowJobFailed, "2026-12-21T11:00:00Z"}},
			want: `{"syncing": false, "stale": false, "failed": true, "data_stops_at": "2026-12-21", "connections_needing_attention": 0}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := cfSumFixture(t)
			for _, j := range tt.jobs {
				connectorOverviewJob(t, svc, j[0], j[1])
			}
			got := connectorOverviewDecode(t, connectorOverviewText(t, svc))
			connectorOverviewSame(t, got, `{"sync": `+tt.want+`}`)
		})
	}
}

func TestConnectorCashFlowOverviewReviewAverage(t *testing.T) {
	tests := []struct {
		name   string
		firsts []string
		want   string
	}{
		{
			name:   "one full month has no total",
			firsts: []string{"2026-11-01"},
			want:   `{"reviewed_month": "2026-11", "reviewed_month_is_previous_month": true, "months_averaged": [], "total": null}`,
		},
		{
			name:   "an account starting mid-month leaves the previous month out",
			firsts: []string{"2026-10-01", "2026-11-15"},
			want:   `{"reviewed_month": "2026-10", "reviewed_month_is_previous_month": false, "months_averaged": [], "total": null}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := cfSumService(t)
			for i, date := range tt.firsts {
				id := fmt.Sprintf("fake-acc-%d", i)
				cashflowLoadAccount(t, svc, id, cashflowLoadItem, accountTypeBank, "", cfSumFirstDone, cfSumFirstDone)
				cashflowLoadTx(t, svc, testfixture.Row{
					ID: "fake-first-" + id, AccountID: id, Date: date, Description: testfixture.Description(cfSumInvestDesc),
					Amount: -10, Type: txTypeDebit, Status: txStatusPosted,
				}, "")
			}
			got := connectorOverviewDecode(t, connectorOverviewText(t, svc))
			connectorOverviewSame(t, got, `{"review_average_spending": `+tt.want+`}`)
		})
	}
}
