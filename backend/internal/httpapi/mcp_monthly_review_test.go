package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"investments-portfolio-manager/backend/internal/cashflowfake"
	"investments-portfolio-manager/backend/internal/services"
	"investments-portfolio-manager/backend/internal/testfixture"
)

const (
	mcpReviewDoc = "../../../docs/monthly-review.md"
	// Names that appear only in some results: a paged result, a changed list, and a zero balance.
	mcpReviewConditional = "data_changed next zero_balance"
)

var (
	mcpReviewBacktick = regexp.MustCompile("`([^`\n]+)`")
	mcpReviewName     = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)*$`)
)

const (
	// Its first bank account that is not the provider's, which the fixture rewrites to a marker.
	mcpReviewAccountSQL  = `SELECT id FROM accounts WHERE type = 'BANK' AND item_id <> (SELECT item_id FROM cashflow_provider_activation) ORDER BY id LIMIT 1`
	mcpReviewCategorySQL = `SELECT pluggy_category_id FROM cashflow_category_map WHERE class = 'income' LIMIT 1`
)

// mcpReviewSession connects to h the way an AI agent does, with the key.
func mcpReviewSession(t *testing.T, h http.Handler) *mcp.ClientSession {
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
	return cs
}

// mcpReviewRead calls one tool once, with no arguments, and returns its JSON.
func mcpReviewRead(t *testing.T, cs *mcp.ClientSession, name string) map[string]any {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name})
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	if res.IsError {
		t.Fatalf("%s failed: %+v", name, res.Content[0])
	}
	return mcpDecode(t, res.Content[0].(*mcp.TextContent).Text)
}

// mcpReviewSectionRows returns the rows of one named section of a result, or nil when it is left out.
func mcpReviewSectionRows(res map[string]any, name string) []map[string]any {
	var rows []map[string]any
	for _, s := range mcpList(res["sections"]) {
		if mcpObject(s)["name"] == name {
			for _, r := range mcpList(mcpObject(s)["rows"]) {
				rows = append(rows, mcpObject(r))
			}
		}
	}
	return rows
}

// The review's figures must come from real values: a null average, a missing month or an empty
// group would make the text say nothing true.
func TestMCPMonthlyReviewFieldsHaveValues(t *testing.T) {
	t.Parallel()
	d, _ := seedMCPDatabase(t)
	today, err := cashflowfake.ParseToday("")
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	mcpAddCommitted(t, d, mcpFutureDates(t))
	cfg := mcpServiceConfig(t, d, "")
	cfg.DefaultUserID, cfg.AuthJWTSecret, cfg.AuthJWTExpiry = 1, "fake-jwt-secret", time.Hour
	cfg.MCPKeySHA256 = mcpTestHash(mcpTestKey)
	cs := mcpReviewSession(t, New(services.New(d, cfg), cfg))

	overview := mcpReviewRead(t, cs, "get_cash_flow_overview")
	commitments := mcpReviewRead(t, cs, "get_commitments")
	lots := mcpReviewRead(t, cs, "get_fixed_income_lots")
	mcpReviewRead(t, cs, "get_spending_by_category")

	review := mcpObject(overview["review_average_spending"])
	if review == nil || review["total"] == nil {
		t.Fatalf("review average is null: %v", review)
	}
	if len(mcpList(review["months_averaged"])) == 0 {
		t.Errorf("review average names no months: %v", review)
	}
	if len(mcpReviewSectionRows(commitments, "future_months")) == 0 {
		t.Error("no future_months row")
	}
	todayText := today.Format(time.DateOnly)
	bills := 0
	for _, row := range mcpReviewSectionRows(commitments, "card_bills") {
		if due, _ := row["due_date"].(string); due >= todayText {
			bills++
		}
	}
	if bills == 0 {
		t.Error("no card bill due today or later")
	}

	horizon := today.Add(60 * 24 * time.Hour).Format(time.DateOnly)
	dueSoon := 0
	for _, row := range mcpReviewSectionRows(lots, "active") {
		if due, _ := row["due_date"].(string); due >= todayText && due <= horizon {
			dueSoon++
		}
	}
	if dueSoon == 0 {
		t.Error("no active deposit due within 60 days")
	}
}

// mcpReviewedIncome is the one income credit the savings rate test adds to the reviewed month.
const mcpReviewedIncome = 1000.0

// mcpAddReviewedIncome adds one income credit to a bank account that is not the provider's, on the 15th of
// the previous calendar month, and returns that month's first day.
func mcpAddReviewedIncome(t *testing.T, d *sql.DB, today time.Time) time.Time {
	t.Helper()
	var account, category string
	if err := d.QueryRow(mcpReviewAccountSQL).Scan(&account); err != nil {
		t.Fatalf("bank account: %v", err)
	}
	if err := d.QueryRow(mcpReviewCategorySQL).Scan(&category); err != nil {
		t.Fatalf("income category: %v", err)
	}
	day := time.Date(today.Year(), today.Month(), 15, 0, 0, 0, 0, today.Location()).AddDate(0, -1, 0)
	if err := testfixture.InsertTransaction(t, d, testfixture.Row{
		ID: "fake-tx-reviewed-income", AccountID: account, Date: day.Format(time.DateOnly),
		Description: testfixture.Description("income for the review"), Amount: mcpReviewedIncome, Type: "CREDIT",
		Status: "POSTED", PluggyCategoryID: category,
	}); err != nil {
		t.Fatalf("add income: %v", err)
	}
	return day
}

// mcpReviewNumber reads a number the result sends as written, and fails when it is missing or null.
func mcpReviewNumber(t *testing.T, v any) float64 {
	t.Helper()
	n, ok := v.(json.Number)
	if !ok {
		t.Fatalf("want a number, got %v", v)
	}
	f, err := n.Float64()
	if err != nil {
		t.Fatalf("number %v: %v", n, err)
	}
	return f
}

// The reviewed month's savings rate is the surplus over its income, and the surplus is the income less
// the spending the same result reports. The income is the credit this test adds, so the rate is a real
// number on every calendar date, whatever the fixture spends in that month.
func TestMCPMonthlyReviewSavingsRateHasValue(t *testing.T) {
	t.Parallel()
	d, _ := seedMCPDatabase(t)
	today, err := cashflowfake.ParseToday("")
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	mcpAddCommitted(t, d, mcpFutureDates(t))
	reviewed := mcpAddReviewedIncome(t, d, today).Format("2006-01")
	cfg := mcpServiceConfig(t, d, "")
	cfg.DefaultUserID, cfg.AuthJWTSecret, cfg.AuthJWTExpiry = 1, "fake-jwt-secret", time.Hour
	cfg.MCPKeySHA256 = mcpTestHash(mcpTestKey)
	cs := mcpReviewSession(t, New(services.New(d, cfg), cfg))

	overview := mcpReviewRead(t, cs, "get_cash_flow_overview")
	if got, _ := mcpObject(overview["review_average_spending"])["reviewed_month"].(string); got != reviewed {
		t.Fatalf("reviewed month %q, want %q", got, reviewed)
	}
	var month map[string]any
	for _, m := range mcpList(overview["months"]) {
		if mcpObject(m)["month"] == reviewed {
			month = mcpObject(m)
		}
	}
	if month == nil {
		t.Fatalf("no row for %s", reviewed)
	}
	income := mcpReviewNumber(t, month["income"])
	spending := mcpReviewNumber(t, month["spending"])
	rate := mcpReviewNumber(t, month["savings_rate_percent"])
	if income != mcpReviewedIncome {
		t.Errorf("income %v, want %v", income, mcpReviewedIncome)
	}
	if want := (income - spending) / income * 100; math.Abs(rate-want) > 1e-9 {
		t.Errorf("savings rate %v, want %v", rate, want)
	}
}

// mcpReviewKeys records what a result shows: every key by its own name and by its dotted path from
// the top of the result, and each section's name. Arrays add no path segment.
func mcpReviewKeys(v any, path string, names, paths map[string]bool) {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			p := k
			if path != "" {
				p = path + "." + k
			}
			names[k] = true
			paths[p] = true
			if k == "sections" {
				for _, s := range mcpList(child) {
					if name, ok := mcpObject(s)["name"].(string); ok {
						names[name] = true
					}
				}
			}
			mcpReviewKeys(child, p, names, paths)
		}
	case []any:
		for _, child := range x {
			mcpReviewKeys(child, path, names, paths)
		}
	}
}

// mcpReviewMissing returns each backticked name in the review text that no result shows. A dotted name
// must be a path that exists, so a misspelt last part fails even when each part exists somewhere.
func mcpReviewMissing(doc string, names, paths map[string]bool) []string {
	var missing []string
	for _, m := range mcpReviewBacktick.FindAllStringSubmatch(doc, -1) {
		name := m[1]
		if !mcpReviewName.MatchString(name) {
			continue
		}
		known := names[name]
		if strings.Contains(name, ".") {
			known = paths[name]
		}
		if !known && !slices.Contains(strings.Fields(mcpReviewConditional), name) {
			missing = append(missing, name)
		}
	}
	return missing
}

// Every name the review puts in backticks must be a name the four tools really return.
func TestMCPMonthlyReviewNamesAreReal(t *testing.T) {
	t.Parallel()
	d, _ := seedMCPDatabase(t)
	mcpAddCommitted(t, d, mcpFutureDates(t))
	cfg := mcpServiceConfig(t, d, "")
	cfg.DefaultUserID, cfg.AuthJWTSecret, cfg.AuthJWTExpiry = 1, "fake-jwt-secret", time.Hour
	cfg.MCPKeySHA256 = mcpTestHash(mcpTestKey)
	cs := mcpReviewSession(t, New(services.New(d, cfg), cfg))

	names, paths := map[string]bool{}, map[string]bool{}
	tools, err := cs.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	for _, tool := range tools.Tools {
		names[tool.Name] = true
	}
	for _, name := range []string{"get_cash_flow_overview", "get_spending_by_category", "get_commitments", "get_fixed_income_lots"} {
		mcpReviewKeys(mcpReviewRead(t, cs, name), "", names, paths)
	}

	doc, err := os.ReadFile(mcpReviewDoc)
	if err != nil {
		t.Fatalf("read review: %v", err)
	}
	if missing := mcpReviewMissing(string(doc), names, paths); len(missing) > 0 {
		t.Errorf("names in the review that no result shows: %q", missing)
	}
}
