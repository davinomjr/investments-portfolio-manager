package services

import (
	"bytes"
	"context"
	"errors"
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
	provNote      = "Some amounts were converted from dollars with a provisional exchange rate and may still change."
	provRulesNote = "The cash flow rules from the app's settings failed to import at startup and may not be applied, so figures may be wrong."
	provItem      = "fake-item-dollar"
	provAccount   = "fake-acc-dollar"
)

var provTools = []string{"get_cash_flow_overview", "get_spending_by_category", "get_commitments", "list_transactions"}

func provSession(t *testing.T, svc *Service) *mcp.ClientSession {
	t.Helper()
	ts := httptest.NewServer(connector.New(time.Now, log.New(&bytes.Buffer{}, "", 0), svc))
	t.Cleanup(ts.Close)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: ts.URL}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func provCall(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("call %s: %v", tool, err)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if res.IsError {
		t.Fatalf("%s: %s", tool, text)
	}
	return text
}

// provFixture is the summary fixture plus one dollar row in a ready provider account. The only rate
// is of rateDay, so the row is provisional when rateDay is before its date. A provider row counts only
// when something decides it: the owner's kind here, or the broker marker in desc.
func provFixture(t *testing.T, date, rateDay, status, kind, desc string) *Service {
	t.Helper()
	svc := cfSumFixture(t)
	cashflowLoadAccount(t, svc, provAccount, provItem, accountTypeBank, "", cfSumFirstDone, cfSumFirstDone)
	connectorOverviewExec(t, svc, `UPDATE accounts SET currency = 'USD' WHERE id = ?`, provAccount)
	cashflowMarkReady(t, svc, provItem)
	cashflowLoadTx(t, svc, testfixture.Row{
		ID: "fake-dollar", AccountID: provAccount, Date: date, Description: testfixture.Description(desc),
		Amount: -10, Type: txTypeDebit, Status: status,
	}, "")
	connectorOverviewExec(t, svc, `UPDATE transactions SET currency = 'USD' WHERE id = 'fake-dollar'`)
	connectorOverviewExec(t, svc, `INSERT INTO fx_rates(currency, date, buy) VALUES('USD', ?, '5.00')`, rateDay)
	if kind != "" {
		connectorOverviewExec(t, svc, `INSERT INTO transaction_overrides(transaction_id, category, kind, updated_at) VALUES('fake-dollar', '', ?, '')`, kind)
	}
	return svc
}

// Today is 2026-12-21 and the full months are September to November.
func TestConnectorProvisionalRateNote(t *testing.T) {
	const posted, pending = txStatusPosted, txStatusPending
	const plain, broker = "fake dollar row", "broker fake"
	tests := []struct {
		name                                     string
		date, rateDay, status, kind, desc        string
		overview, spending, commitments, listing bool
	}{
		{"spending this month", "2026-12-10", "2026-12-09", posted, kindSpending, plain, true, true, false, true},
		{"final rate", "2026-12-10", "2026-12-10", posted, kindSpending, plain, false, false, false, false},
		{"spending in an averaged month", "2026-10-10", "2026-10-09", posted, kindSpending, plain, true, true, false, true},
		{"spending in a listed month that is not full", "2026-05-10", "2026-05-09", posted, kindSpending, plain, true, false, false, true},
		{"spending later this month than today", "2026-12-28", "2026-12-27", posted, kindSpending, plain, true, false, false, true},
		{"spending older than every figure", "2025-11-10", "2025-11-09", posted, kindSpending, plain, false, false, false, true},
		{"investment", "2026-10-10", "2026-10-09", posted, "", broker, true, false, false, true},
		{"investment income", "2026-10-10", "2026-10-09", posted, kindInvestmentIncome, plain, false, false, false, true},
		{"row not counted yet", "2026-12-10", "2026-12-09", posted, "", plain, false, false, false, true},
		{"committed", "2026-12-30", "2026-12-29", pending, "", plain, false, false, true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cs := provSession(t, provFixture(t, tt.date, tt.rateDay, tt.status, tt.kind, tt.desc))
			for i, want := range []bool{tt.overview, tt.spending, tt.commitments, tt.listing} {
				text := provCall(t, cs, provTools[i], nil)
				if got := strings.Contains(text, provNote); got != want {
					t.Errorf("%s: note = %v, want %v", provTools[i], got, want)
				}
			}
		})
	}
}

func TestConnectorProvisionalRateNoteFollowsTheFilter(t *testing.T) {
	cs := provSession(t, provFixture(t, "2026-12-10", "2026-12-09", txStatusPosted, kindSpending, "fake dollar row"))
	tests := []struct {
		name string
		args map[string]any
		want bool
	}{
		{"matching month", map[string]any{"month": "2026-12"}, true},
		{"other month", map[string]any{"month": "2026-10"}, false},
		{"matched and listed apart from the amount", map[string]any{"month": "2026-12", "min_amount": 1000}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := strings.Contains(provCall(t, cs, "list_transactions", tt.args), provNote); got != tt.want {
				t.Errorf("note = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestConnectorRulesImportFailedNote(t *testing.T) {
	for _, tt := range []struct {
		name    string
		failure error
	}{
		{"import worked", nil},
		{"import failed", errors.New("mkrrule")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			svc := cfSumFixture(t)
			svc.CashflowRuleFailure = tt.failure
			cs := provSession(t, svc)
			for _, tool := range provTools {
				text := provCall(t, cs, tool, nil)
				if got := strings.Contains(text, provRulesNote); got != (tt.failure != nil) {
					t.Errorf("%s: note = %v", tool, got)
				}
				if strings.Contains(text, "mkrrule") {
					t.Errorf("%s sends the error text", tool)
				}
			}
			if strings.Contains(provCall(t, cs, "check_connection", nil), provRulesNote) {
				t.Error("check_connection carries the note")
			}
		})
	}
}

// An account whose history never completed leaves only old months full, so the averages reach
// months older than the twelve listed ones.
func TestConnectorProvisionalOldAverages(t *testing.T) {
	d := cashflowData{Today: "2026-12-21", Accounts: []cashflowAccount{
		{FirstDate: "2025-01-01", HistoryFirstCompleteAt: cfSumFirstDone},
		{FirstDate: "2025-09-01"},
	}}
	review := d.reviewAverage(map[string]cashflowMonthSummary{})
	row := func(date string, bucket cashflowBucket, noAmount bool, conv cashflowConversion) []cashflowClassified {
		return []cashflowClassified{{
			Input:  cashflowInput{Row: cashflowRow{Date: date, Conversion: &conv}},
			Result: cashflowResult{Bucket: bucket, EffectiveDate: date, EffectiveMonth: date[:7], NoAmount: noAmount},
		}}
	}
	prov := cashflowConversion{HasRate: true, Provisional: true}
	noMonth := row("2026-12-30", bucketCommitted, false, prov)
	noMonth[0].Result.EffectiveMonth = ""
	tests := []struct {
		name                            string
		rows                            []cashflowClassified
		overview, spending, commitments bool
	}{
		{"average month", row("2025-08-25", bucketSpending, false, prov), true, true, false},
		{"review month before the average", row("2025-02-10", bucketSpending, false, prov), true, true, false},
		{"older than both", row("2025-01-10", bucketSpending, false, prov), false, false, false},
		{"usual month through today's day", row("2025-07-10", bucketIncome, false, prov), true, false, false},
		{"usual month after today's day", row("2025-07-25", bucketIncome, false, prov), false, false, false},
		{"income in an average month that is not usual", row("2025-05-10", bucketIncome, false, prov), false, false, false},
		{"not counted", row("2026-12-10", bucketNotCounted, false, prov), false, false, false},
		{"move between own accounts", row("2026-12-10", bucketMove, false, prov), false, false, false},
		{"no amount", row("2026-12-10", bucketSpending, true, prov), false, false, false},
		{"committed", row("2026-12-30", bucketCommitted, false, prov), false, false, true},
		{"committed with no month is not listed", noMonth, false, false, false},
		{"no rate", row("2026-12-10", bucketSpending, false, cashflowConversion{Provisional: true}), false, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o, s, c := d.connectorProvisional(tt.rows, review)
			if o != tt.overview || s != tt.spending || c != tt.commitments {
				t.Errorf("got %v %v %v, want %v %v %v", o, s, c, tt.overview, tt.spending, tt.commitments)
			}
		})
	}
}

func TestConnectorProvisionalUnreadableToday(t *testing.T) {
	rows := []cashflowClassified{{
		Input:  cashflowInput{Row: cashflowRow{Conversion: &cashflowConversion{HasRate: true, Provisional: true}}},
		Result: cashflowResult{Bucket: bucketCommitted, EffectiveMonth: "2026-12"},
	}}
	if o, s, c := (cashflowData{}).connectorProvisional(rows, nil); o || s || c {
		t.Errorf("got %v %v %v, want none without a current month", o, s, c)
	}
}
