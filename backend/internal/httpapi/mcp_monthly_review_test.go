package httpapi

import (
	"context"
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
)

const (
	mcpReviewDoc = "../../../docs/monthly-review.md"
	// Names that appear only in some results: a paged result, a changed list, and a zero balance.
	mcpReviewConditional = "data_changed next zero_balance"
)

var (
	mcpReviewBacktick = regexp.MustCompile("`([^`\n]+)`")
	mcpReviewName     = regexp.MustCompile("^[a-z][a-z0-9_]*$")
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

// The reviewed month's savings rate must be a number. This fails on the investments fixture, whose
// months have no income, so the rate is null: the fixture needs income for this check to pass.
func TestMCPMonthlyReviewSavingsRateHasValue(t *testing.T) {
	t.Parallel()
	d, _ := seedMCPDatabase(t)
	mcpAddCommitted(t, d, mcpFutureDates(t))
	cfg := mcpServiceConfig(t, d, "")
	cfg.DefaultUserID, cfg.AuthJWTSecret, cfg.AuthJWTExpiry = 1, "fake-jwt-secret", time.Hour
	cfg.MCPKeySHA256 = mcpTestHash(mcpTestKey)
	cs := mcpReviewSession(t, New(services.New(d, cfg), cfg))

	overview := mcpReviewRead(t, cs, "get_cash_flow_overview")
	reviewed, _ := mcpObject(overview["review_average_spending"])["reviewed_month"].(string)
	if reviewed == "" {
		t.Fatal("no reviewed month")
	}
	for _, m := range mcpList(overview["months"]) {
		if mcpObject(m)["month"] == reviewed && mcpObject(m)["savings_rate_percent"] != nil {
			return
		}
	}
	t.Errorf("reviewed month %q has no savings rate", reviewed)
}

// mcpReviewKeys adds every name a result can show: keys at any depth, section names, and the
// tools the server registers.
func mcpReviewKeys(v any, into map[string]bool) {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			into[k] = true
			if k == "sections" {
				for _, s := range mcpList(child) {
					if name, ok := mcpObject(s)["name"].(string); ok {
						into[name] = true
					}
				}
			}
			mcpReviewKeys(child, into)
		}
	case []any:
		for _, child := range x {
			mcpReviewKeys(child, into)
		}
	}
}

// mcpReviewMissing returns each backticked name in the review text that no result shows.
func mcpReviewMissing(doc string, known map[string]bool) []string {
	var missing []string
	for _, m := range mcpReviewBacktick.FindAllStringSubmatch(doc, -1) {
		name := m[1]
		if !mcpReviewName.MatchString(name) {
			continue
		}
		if !known[name] && !slices.Contains(strings.Fields(mcpReviewConditional), name) {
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

	known := map[string]bool{}
	tools, err := cs.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	for _, tool := range tools.Tools {
		known[tool.Name] = true
	}
	for _, name := range []string{"get_cash_flow_overview", "get_spending_by_category", "get_commitments", "get_fixed_income_lots"} {
		mcpReviewKeys(mcpReviewRead(t, cs, name), known)
	}

	doc, err := os.ReadFile(mcpReviewDoc)
	if err != nil {
		t.Fatalf("read review: %v", err)
	}
	if missing := mcpReviewMissing(string(doc), known); len(missing) > 0 {
		t.Errorf("names in the review that no result shows: %q", missing)
	}
}
