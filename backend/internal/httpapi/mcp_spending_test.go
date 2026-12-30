package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"investments-portfolio-manager/backend/internal/auth"
	"investments-portfolio-manager/backend/internal/config"
)

// mcpSpendingAndPage calls the spending tool and the page's summary route on one handler.
func mcpSpendingAndPage(t *testing.T, h http.Handler, cfg config.Config) (tool, page map[string]any) {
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
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_spending_by_category"})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if res.IsError {
		t.Fatalf("tool failed: %+v", res.Content[0])
	}
	token, err := auth.GenerateToken(cfg.AuthJWTSecret, cfg.DefaultUserID, cfg.AuthJWTExpiry)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	rec := serve(h, http.MethodGet, "/cashflow/summary", "", &http.Cookie{Name: "auth_token", Value: token}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("summary status %d", rec.Code)
	}
	return mcpDecode(t, res.Content[0].(*mcp.TextContent).Text), mcpDecode(t, rec.Body.String())
}

// mcpSpendingFromPage is every field the tool must return except its notes, built from
// the page's summary and transaction list.
func mcpSpendingFromPage(t *testing.T, h http.Handler, cfg config.Config, page map[string]any) map[string]any {
	t.Helper()
	trends := mcpObject(page["categories"])
	months := mcpList(trends["months"])
	this, status := mcpObject(page["this_month"]), mcpObject(page["status"])

	byName := func(list any) map[string]map[string]any {
		out := map[string]map[string]any{}
		for _, v := range mcpList(list) {
			out[mcpObject(v)["category"].(string)] = mcpObject(v)
		}
		return out
	}
	trend, current := byName(trends["categories"]), byName(this["categories"])
	names := map[string]bool{}
	for name := range trend {
		names[name] = true
	}
	for name := range current {
		names[name] = true
	}

	// The page has no review average, so it is worked out from the page's own months.
	review, _ := mcpReviewFromPage(t, page).(map[string]any)
	reviewTotals := map[string]int64{}
	if review != nil {
		averaged := review["months_averaged"].([]any)
		delete(review, "total")
		for _, m := range append(slices.Clone(averaged), review["reviewed_month"]) {
			for name, cents := range mcpPageCategoryMonth(t, h, cfg, m.(string)) {
				names[name] = true
				if slices.Contains(averaged, m) {
					reviewTotals[name] += cents
				}
			}
		}
	}

	categories := []any{}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		amounts := []any{}
		for _, m := range months {
			cents := json.Number("0")
			for _, v := range mcpList(trend[name]["months"]) {
				if mcpObject(v)["month"] == m {
					cents = mcpObject(v)["cents"].(json.Number)
				}
			}
			amounts = append(amounts, map[string]any{"month": m, "amount": mcpMoney(t, cents)})
		}
		row := map[string]any{
			"category": name, "months": amounts,
			"page_average": nil, "review_average": nil, "this_month_so_far": json.Number("0.00"),
		}
		if len(months) > 0 {
			average, found := trend[name]["average_cents"]
			if !found {
				average = json.Number("0")
			}
			row["page_average"] = mcpMoney(t, average)
		}
		if review != nil {
			if n := int64(len(review["months_averaged"].([]any))); n > 0 {
				sum := reviewTotals[name]
				half := n / 2
				if sum < 0 {
					half = -half
				}
				row["review_average"] = mcpMoney(t, json.Number(strconv.FormatInt((sum+half)/n, 10)))
			}
		}
		if c, found := current[name]; found {
			row["this_month_so_far"] = mcpMoney(t, c["current_cents"])
		}
		categories = append(categories, row)
	}
	var reviewScope any
	if review != nil {
		reviewScope = review
	}
	return map[string]any{
		"currency":                "BRL",
		"this_month":              map[string]any{"month": this["month"], "through_day": this["day"]},
		"page_average_spending":   map[string]any{"months_used": trends["months_used"], "months": months},
		"review_average_spending": reviewScope,
		"categories":              categories,
		"sync": map[string]any{
			"syncing": status["syncing"], "stale": status["stale"], "failed": status["failed"],
			"data_stops_at": status["data_stops_at"], "connections_needing_attention": json.Number(strconv.Itoa(len(mcpList(status["unhealthy_items"])))),
		},
	}
}

// mcpPageCategoryMonth is one month's spending by category, added up from the rows of the
// page's transaction list. The review average reaches further back than the page's category table.
func mcpPageCategoryMonth(t *testing.T, h http.Handler, cfg config.Config, month string) map[string]int64 {
	t.Helper()
	token, err := auth.GenerateToken(cfg.AuthJWTSecret, cfg.DefaultUserID, cfg.AuthJWTExpiry)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	out := map[string]int64{}
	for page := 1; ; page++ {
		path := fmt.Sprintf("/cashflow/transactions?bucket=spending&month=%s&page=%d", month, page)
		rec := serve(h, http.MethodGet, path, "", &http.Cookie{Name: "auth_token", Value: token}, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("transactions status %d", rec.Code)
		}
		items := mcpList(mcpDecode(t, rec.Body.String())["items"])
		if len(items) == 0 {
			return out
		}
		for _, v := range items {
			out[mcpObject(v)["category"].(string)] -= mcpInt(t, mcpObject(v)["cents"])
		}
	}
}

func TestMCPSpendingByCategoryEqualsSummaryPage(t *testing.T) {
	t.Parallel()
	for _, scenario := range mcpFakeScenarios(t) {
		t.Run(string(scenario), func(t *testing.T) {
			t.Parallel()
			h, cfg := mcpScenarioHandler(t, scenario)
			tool, page := mcpSpendingAndPage(t, h, cfg)
			// Without data the comparison would pass while looking at nothing.
			if !slices.ContainsFunc(mcpList(tool["categories"]), func(c any) bool {
				row := mcpObject(c)
				return row["page_average"] != nil && row["page_average"] != json.Number("0.00") &&
					row["review_average"] != nil && row["review_average"] != json.Number("0.00")
			}) {
				t.Fatal("no category has both averages")
			}
			mcpCheckSync(t, tool, mcpSyncStates[scenario])
			figures := maps.Clone(tool)
			delete(figures, "notes")
			for _, problem := range mcpDiff("result", figures, mcpSpendingFromPage(t, h, cfg, page)) {
				t.Error(problem)
			}
		})
	}
}
