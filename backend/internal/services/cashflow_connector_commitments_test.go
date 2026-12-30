package services

import (
	"bytes"
	"context"
	"log"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"investments-portfolio-manager/backend/internal/connector"
	"investments-portfolio-manager/backend/internal/testfixture"
)

const (
	connectorCommitCardA = "fake-acc-commit-a"
	connectorCommitCardB = "fake-acc-commit-b"
)

func connectorCommitText(t *testing.T, svc *Service) string {
	t.Helper()
	ts := httptest.NewServer(connector.New(time.Now, log.New(&bytes.Buffer{}, "", 0), svc))
	t.Cleanup(ts.Close)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: ts.URL}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { cs.Close() })
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_commitments"})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if res.IsError {
		t.Fatalf("result is an error: %+v", res.Content[0])
	}
	return res.Content[0].(*mcp.TextContent).Text
}

// connectorCommitFixture adds to the spending rows two cards of one name, their future
// installments, and a matched, a mismatched, an open and an unknown-total bill.
func connectorCommitFixture(t *testing.T) *Service {
	t.Helper()
	svc := connectorSpendingFixture(t)
	// The second card is inserted first, so numbering cannot follow insertion order.
	for _, id := range []string{connectorCommitCardB, connectorCommitCardA} {
		connectorOverviewExec(t, svc, cfBillsAccountSQL, id, cashflowLoadItem, accountTypeCredit,
			cashflowBillFixtureSubtype, "Fake Card 12345678")
		connectorOverviewExec(t, svc, `UPDATE accounts SET history_complete_at = ?, history_first_complete_at = ? WHERE id = ?`,
			cfSumFirstDone, cfSumFirstDone, id)
	}
	for _, r := range []struct {
		id, date, status, category, bill string
		amount                           float64
	}{
		{"fake-inst-12", "2026-12-28", txStatusPending, connectorSpendingTravelCat, "", 60.5},
		{"fake-inst-01", "2027-01-15", txStatusPending, connectorSpendingTravelCat, "", 30},
		{"fake-inst-01b", "2027-01-20", txStatusPending, cfSumTransportCat, "", 15},
		{"fake-inst-02", "2027-02-15", txStatusPending, connectorSpendingTravelCat, "", 30},
		{"fake-billed", "2026-12-10", txStatusPosted, cfSumGroceriesCat, "fake-bill-match", 79},
	} {
		cashflowLoadTx(t, svc, testfixture.Row{
			ID: r.id, AccountID: connectorCommitCardA, Date: r.date, Description: testfixture.Description(cfSumInvestDesc),
			Amount: r.amount, Type: txTypeDebit, Status: r.status, PluggyCategoryID: r.category, BillID: r.bill,
		}, "")
	}
	cfBillsSeedBill(t, svc, "fake-bill-match", connectorCommitCardA, "2027-01-10", "2026-12-20", 79.0)
	cfBillsSeedBill(t, svc, "fake-bill-mismatch", connectorCommitCardB, "2027-01-10", "2026-12-20", 50.25)
	cfBillsSeedBill(t, svc, "fake-bill-null", connectorCommitCardB, "2026-12-10", "2026-11-20", nil)
	cfBillsSeedBill(t, svc, "fake-bill-open", connectorCommitCardA, "2027-02-10", "2027-01-05", 12.0)
	return svc
}

// connectorCommitWant is worked out by hand: today is 2026-12-21.
const connectorCommitWant = `{
	"currency": "BRL",
	"sync": {"syncing": false, "stale": true, "failed": true, "data_stops_at": "2026-12-18", "connections_needing_attention": 1},
	"totals": {"due_now": 100.50, "future_months": 100.00},
	"sections": [
		{"name": "due_now", "rows": [
			{"month": "2026-12", "category": "Groceries", "amount": 40.00, "count": 1},
			{"month": "2026-12", "category": "Travel", "amount": 60.50, "count": 1}
		]},
		{"name": "future_months", "rows": [
			{"month": "2027-01", "category": "Groceries", "amount": 25.00, "count": 1},
			{"month": "2027-01", "category": "Transport", "amount": 15.00, "count": 1},
			{"month": "2027-01", "category": "Travel", "amount": 30.00, "count": 1},
			{"month": "2027-02", "category": "Travel", "amount": 30.00, "count": 1}
		]},
		{"name": "card_bills", "rows": [
			{"card": "Fake Card [hidden] (1)", "due_date": "2027-02-10", "status": "open", "total": 12.00, "total_unknown": false},
			{"card": "Fake Card [hidden] (1)", "due_date": "2027-01-10", "status": "closed", "total": 79.00, "total_unknown": false},
			{"card": "Fake Card [hidden] (2)", "due_date": "2027-01-10", "status": "closed", "total": 50.25, "total_unknown": false},
			{"card": "Fake Card [hidden] (2)", "due_date": "2026-12-10", "status": "closed", "total": null, "total_unknown": true}
		]}
	],
	"notes": [
		"The current month is partial: it stops today, so compare it only with the same part of earlier months.",
		"Moves between own accounts are neither income nor spending.",
		"A card bill may already contain installments; do not add them to the future installments again.",
		"The last sync failed. The data stops at 18 Dec 2026 (Brazil time) and may be incomplete.",
		"The data is stale. It stops at 18 Dec 2026 (Brazil time).",
		"1 connection(s) need attention; their data may be incomplete.",
		"Salary income is not classified, so income may be understated and spending may look lower than it was.",
		"The settings that recognise one income source are incomplete, so its income is not classified.",
		"Marketplace income is not classified, so income may be understated and spending may look lower than it was.",
		"The settings that recognise money from the owner's connected accounts are missing, so some transfers may be classified wrongly."
	]
}`

func TestConnectorCommitmentsFigures(t *testing.T) {
	text := connectorCommitText(t, connectorCommitFixture(t))
	got := connectorOverviewDecode(t, text)
	want := connectorOverviewDecode(t, connectorCommitWant)
	if len(got) != len(want) {
		t.Errorf("result has %d fields, want %d", len(got), len(want))
	}
	connectorOverviewSame(t, got, connectorCommitWant)
	for _, hidden := range []string{"mkr", "12345678", cashflowLoadItem, "fake-"} {
		if strings.Contains(text, hidden) {
			t.Errorf("result contains %q", hidden)
		}
	}
}

func TestConnectorCommitmentsEmpty(t *testing.T) {
	text := connectorCommitText(t, cfSumService(t))
	got := connectorOverviewDecode(t, text)
	connectorOverviewSame(t, got, `{
		"totals": {"due_now": 0.00, "future_months": 0.00},
		"sync": {"syncing": false, "stale": true, "failed": false, "data_stops_at": null, "connections_needing_attention": 0}
	}`)
	if _, ok := got["sections"]; ok {
		t.Errorf("result has sections with no data: %s", text)
	}
	if strings.Contains(text, "A card bill") {
		t.Errorf("bill note without bills: %s", text)
	}
}
