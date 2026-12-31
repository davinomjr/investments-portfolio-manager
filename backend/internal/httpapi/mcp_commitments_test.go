package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"investments-portfolio-manager/backend/internal/auth"
	"investments-portfolio-manager/backend/internal/cashflowfake"
	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/services"
	"investments-portfolio-manager/backend/internal/testfixture"
)

const (
	mcpBillNote  = "A card bill may already contain installments; do not add them to the future installments again."
	mcpTwinCard  = "a-twin-card" // sorts before the seeded card, so it takes the first number
	mcpTwinTotal = "123.45"
)

// mcpCommitments connects to h and returns a function that calls the tool once.
func mcpCommitments(t *testing.T, h http.Handler) func() map[string]any {
	t.Helper()
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	client := mcp.NewClient(&mcp.Implementation{Name: "check", Version: "1"}, nil)
	cs, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: ts.URL + "/mcp", HTTPClient: &http.Client{Transport: mcpKeyTransport{mcpTestKey}},
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { cs.Close() })
	return func() map[string]any {
		t.Helper()
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_commitments"})
		if err != nil {
			t.Fatalf("call: %v", err)
		}
		if res.IsError {
			t.Fatalf("tool failed: %+v", res.Content[0])
		}
		return mcpDecode(t, res.Content[0].(*mcp.TextContent).Text)
	}
}

func mcpSummaryPage(t *testing.T, h http.Handler, cfg config.Config) map[string]any {
	t.Helper()
	token, err := auth.GenerateToken(cfg.AuthJWTSecret, cfg.DefaultUserID, cfg.AuthJWTExpiry)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	rec := serve(h, http.MethodGet, "/cashflow/summary", "", &http.Cookie{Name: "auth_token", Value: token}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("summary status %d", rec.Code)
	}
	return mcpDecode(t, rec.Body.String())
}

// mcpCommitmentsFromPage is every field the tool must return except its notes, built from
// the page's summary. card gives the label expected for one of the page's bills.
func mcpCommitmentsFromPage(t *testing.T, page map[string]any, card func(bill map[string]any) any) map[string]any {
	t.Helper()
	sections := []any{}
	add := func(name string, rows []any) {
		if len(rows) > 0 {
			sections = append(sections, map[string]any{"name": name, "rows": rows})
		}
	}
	byCategory := func(month any) []any {
		cents, counts := map[string]int64{}, map[string]int{}
		for _, v := range mcpList(mcpObject(month)["rows"]) {
			name := mcpObject(v)["category"].(string)
			cents[name] += mcpInt(t, mcpObject(v)["cents"])
			counts[name]++
		}
		out := []any{}
		for _, name := range slices.Sorted(maps.Keys(cents)) {
			out = append(out, map[string]any{
				"month": mcpObject(month)["month"], "category": name, "count": json.Number(strconv.Itoa(counts[name])),
				"amount": mcpMoney(t, json.Number(strconv.FormatInt(cents[name], 10))),
			})
		}
		return out
	}
	committed, status := mcpObject(page["committed"]), mcpObject(page["status"])
	dueCents, laterCents := json.Number("0"), int64(0)
	if due := committed["due_now"]; due != nil {
		dueCents = mcpObject(due)["cents"].(json.Number)
		add("due_now", byCategory(due))
	}
	later := []any{}
	for _, m := range mcpList(committed["months"]) {
		laterCents += mcpInt(t, mcpObject(m)["cents"])
		later = append(later, byCategory(m)...)
	}
	add("future_months", later)
	bills := []any{}
	for _, v := range mcpList(page["bills"]) {
		b := mcpObject(v)
		bills = append(bills, map[string]any{
			"card": card(b), "due_date": b["due_date"], "status": b["status"],
			"total": mcpMoney(t, b["total_cents"]), "total_unknown": b["total_cents"] == nil,
		})
	}
	add("card_bills", bills)
	return map[string]any{
		"currency": "BRL",
		"totals": map[string]any{
			"due_now": mcpMoney(t, dueCents), "future_months": mcpMoney(t, json.Number(strconv.FormatInt(laterCents, 10))),
		},
		"sections": sections,
		"sync": map[string]any{
			"syncing": status["syncing"], "stale": status["stale"], "failed": status["failed"],
			"data_stops_at": status["data_stops_at"], "connections_needing_attention": json.Number(strconv.Itoa(len(mcpList(status["unhealthy_items"])))),
		},
	}
}

// mcpCompareCommitments checks the whole result against the page, each month's rows
// against the page's own month total, and the bill note.
func mcpCompareCommitments(t *testing.T, tool, page map[string]any, card func(map[string]any) any) {
	t.Helper()
	figures := maps.Clone(tool)
	delete(figures, "notes")
	for _, problem := range mcpDiff("result", figures, mcpCommitmentsFromPage(t, page, card)) {
		t.Error(problem)
	}

	sums := map[string]int64{}
	for _, s := range mcpList(tool["sections"]) {
		name := mcpObject(s)["name"].(string)
		if name == "card_bills" {
			continue
		}
		for _, r := range mcpList(mcpObject(s)["rows"]) {
			// Two decimal places, so dropping the point gives centavos without a float.
			digits := strings.Replace(mcpObject(r)["amount"].(json.Number).String(), ".", "", 1)
			sums[name+" "+mcpObject(r)["month"].(string)] += mcpInt(t, json.Number(digits))
		}
	}
	want := map[string]int64{}
	committed := mcpObject(page["committed"])
	if due := mcpObject(committed["due_now"]); due != nil {
		want["due_now "+due["month"].(string)] = mcpInt(t, due["cents"])
	}
	for _, m := range mcpList(committed["months"]) {
		want["future_months "+mcpObject(m)["month"].(string)] = mcpInt(t, mcpObject(m)["cents"])
	}
	if !maps.Equal(sums, want) {
		t.Errorf("month sums = %v, page has %v", sums, want)
	}

	if len(mcpList(page["bills"])) == 0 || !slices.Contains(mcpList(tool["notes"]), any(mcpBillNote)) {
		t.Errorf("%d bills, notes %v; want bills and their note", len(mcpList(page["bills"])), tool["notes"])
	}
}

// Without these three bills the comparison could pass while never seeing one of them.
func mcpCheckBillKinds(t *testing.T, page map[string]any) {
	t.Helper()
	bills := mcpList(page["bills"])
	for name, is := range map[string]func(map[string]any) bool{
		"open":       func(b map[string]any) bool { return b["status"] == "open" },
		"null total": func(b map[string]any) bool { return b["status"] == "closed" && b["total_cents"] == nil },
		"mismatched": func(b map[string]any) bool { return b["matches"] == false },
	} {
		if !slices.ContainsFunc(bills, func(v any) bool { return is(mcpObject(v)) }) {
			t.Errorf("page has no %s bill", name)
		}
	}
}

func TestMCPCommitmentsEqualSummaryPage(t *testing.T) {
	t.Parallel()
	// The fake cards have distinct names with nothing to mask, so the label is the name.
	pageCard := func(b map[string]any) any { return b["card"] }
	for _, scenario := range mcpFakeScenarios(t) {
		t.Run(string(scenario), func(t *testing.T) {
			t.Parallel()
			h, cfg := mcpScenarioHandler(t, scenario)
			tool, page := mcpCommitments(t, h)(), mcpSummaryPage(t, h, cfg)
			mcpCheckBillKinds(t, page)
			mcpCheckSync(t, tool, mcpSyncStates[scenario])
			mcpCompareCommitments(t, tool, page, pageCard)
		})
	}
}

// mcpAddCommitted adds a pending card purchase on each date, all after today.
func mcpAddCommitted(t *testing.T, d *sql.DB, dates []time.Time) {
	t.Helper()
	var card, category string
	if err := d.QueryRow(`SELECT id FROM accounts WHERE type = 'CREDIT' AND id <> ?`, mcpTwinCard).Scan(&card); err != nil {
		t.Fatalf("card: %v", err)
	}
	if err := d.QueryRow(`SELECT pluggy_category_id FROM transactions WHERE account_id = ?
		AND pluggy_category_id IN (SELECT pluggy_category_id FROM cashflow_category_map WHERE class = 'spending') LIMIT 1`, card).Scan(&category); err != nil {
		t.Fatalf("category: %v", err)
	}
	for i, date := range dates {
		if err := testfixture.InsertTransaction(t, d, testfixture.Row{
			ID: "fake-tx-committed-" + strconv.Itoa(i), AccountID: card, Date: date.Format(time.DateOnly),
			Description: testfixture.Description("installment"), Amount: 10.05 * float64(i+1), Type: "DEBIT", Status: "PENDING",
			PluggyCategoryID: category,
		}); err != nil {
			t.Fatalf("add committed: %v", err)
		}
	}
}

// mcpFutureDates is tomorrow and the middle of the next two months. On a month's last
// day tomorrow is a later month, so nothing can be due now.
func mcpFutureDates(t *testing.T) []time.Time {
	t.Helper()
	today, err := cashflowfake.ParseToday("")
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	mid := time.Date(today.Year(), today.Month(), 15, 0, 0, 0, 0, today.Location())
	return []time.Time{today.AddDate(0, 0, 1), mid.AddDate(0, 1, 0), mid.AddDate(0, 1, 0), mid.AddDate(0, 2, 0)}
}

// No scenario has a later committed month or two cards of one name, so both are added here.
func TestMCPCommitmentsLaterMonthsAndTwinCards(t *testing.T) {
	t.Parallel()
	d, _ := seedMCPDatabase(t)
	for _, q := range []string{
		`INSERT INTO accounts(id, item_id, type, subtype, name, currency, synced_at, history_complete_at, history_first_complete_at)
			SELECT ?, item_id, type, subtype, name, currency, synced_at, history_complete_at, history_first_complete_at FROM accounts WHERE type = 'CREDIT'`,
		`INSERT INTO credit_card_bills(id, account_id, due_date, closing_date, total_amount, synced_at)
			VALUES('fake-bill-twin', ?, '2020-01-10', '2020-01-05', ` + mcpTwinTotal + `, '2020-01-05T00:00:00Z')`,
	} {
		if _, err := d.Exec(q, mcpTwinCard); err != nil {
			t.Fatalf("add twin card: %v", err)
		}
	}
	dates := mcpFutureDates(t)
	mcpAddCommitted(t, d, dates)
	cfg := mcpServiceConfig(t, d, "")
	cfg.DefaultUserID, cfg.AuthJWTSecret, cfg.AuthJWTExpiry = 1, "fake-jwt-secret", time.Hour
	cfg.MCPKeySHA256 = mcpTestHash(mcpTestKey)
	h := New(services.New(d, cfg), cfg)

	call := mcpCommitments(t, h)
	tool, page := call(), mcpSummaryPage(t, h, cfg)
	committed := mcpObject(page["committed"])
	if len(mcpList(committed["months"])) < 2 {
		t.Fatalf("page has %v later months, want at least 2", committed["months"])
	}
	if dates[0].Month() == dates[0].AddDate(0, 0, -1).Month() && committed["due_now"] == nil {
		t.Fatal("page has nothing due now")
	}
	card := func(b map[string]any) any {
		if b["account_id"] == mcpTwinCard {
			return b["card"].(string) + " (1)"
		}
		return b["card"].(string) + " (2)"
	}
	mcpCheckBillKinds(t, page)
	mcpCompareCommitments(t, tool, page, card)
	for _, problem := range mcpDiff("second call", call(), tool) {
		t.Error(problem)
	}
}

// The shared checks again with committed rows, whose category names are then returned.
func TestMCPCommitmentsSharedChecksWithCommittedRows(t *testing.T) {
	// Category names, which the owner types, are returned as they are.
	category := []string{mcpMarker("cashflow_categories", "name")}
	tg := newMCPTarget(t, connectorHandler,
		mcpToolSpec{name: "check_connection"},
		mcpToolSpec{name: "get_cash_flow_overview", markers: category},
		mcpToolSpec{name: "get_spending_by_category", markers: category},
		mcpToolSpec{name: "get_commitments", args: map[string]string{"next": ""},
			markers: append([]string{mcpMarker("accounts", "name")}, category...)},
		mcpTransactionsSpec(t),
		mcpPositionsSpec(),
		mcpLotsSpec(),
		mcpHistorySpec(),
	)
	mcpAddCommitted(t, tg.db, mcpFutureDates(t))
	if problems := runMCPChecks(tg); len(problems) > 0 {
		t.Fatalf("problems: %v", problems)
	}
}
