package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"investments-portfolio-manager/backend/internal/auth"
	"investments-portfolio-manager/backend/internal/cashflowfake"
	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/services"
)

// mcpFakeScenarios reads the scenario names from the fake data package's source, so a
// scenario added there is compared without being listed here.
func mcpFakeScenarios(t *testing.T) []cashflowfake.Scenario {
	t.Helper()
	files, err := filepath.Glob("../cashflowfake/*.go")
	if err != nil {
		t.Fatalf("list sources: %v", err)
	}
	values := map[string]ast.Expr{}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", file, err)
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			if spec, ok := n.(*ast.ValueSpec); ok {
				for i, name := range spec.Names {
					if i < len(spec.Values) {
						values[name.Name] = spec.Values[i]
					}
				}
			}
			return true
		})
	}
	var out []cashflowfake.Scenario
	for _, name := range slices.Sorted(maps.Keys(values)) {
		if !strings.HasPrefix(name, "Scenario") {
			continue
		}
		expr := values[name]
		if ref, ok := expr.(*ast.Ident); ok {
			expr = values[ref.Name]
		}
		lit, ok := expr.(*ast.BasicLit)
		if !ok {
			t.Fatalf("cannot read the value of %s", name)
		}
		text, err := strconv.Unquote(lit.Value)
		if err != nil {
			t.Fatalf("value of %s: %v", name, err)
		}
		scenario, err := cashflowfake.ParseScenario(text)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out = append(out, scenario)
	}
	if len(out) == 0 {
		t.Fatal("no scenarios found")
	}
	return out
}

// mcpScenarioHandler builds the scenario's database and serves it as the API does at
// startup, with the settings the fake data prints for it, less the omitted ones.
func mcpScenarioHandler(t *testing.T, scenario cashflowfake.Scenario, omit ...string) (http.Handler, config.Config) {
	t.Helper()
	ctx := context.Background()
	today, err := cashflowfake.ParseToday("")
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	path := filepath.Join(t.TempDir(), "scenario.db")
	built, err := cashflowfake.Build(ctx, cashflowfake.Options{DBPath: path, Today: today})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	database, err := db.OpenSQLite(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	applied := today
	// The due-now row needs a later day in the month, which the last day does not have.
	if scenario == cashflowfake.ScenarioDueNow && today.AddDate(0, 0, 1).Month() != today.Month() {
		applied = today.AddDate(0, 0, -1)
	}
	if err := cashflowfake.Apply(ctx, database, scenario, applied); err != nil {
		t.Fatalf("apply: %v", err)
	}
	mcpAddSpendingToday(t, database, today)
	env := map[string]string{}
	for _, e := range cashflowfake.EnvFor(built, scenario, false, false) {
		env[e.Name] = e.Value
	}
	for _, name := range omit {
		delete(env, name)
	}
	cashflow, err := config.LoadCashflowFrom(func(name string) string { return env[name] })
	if err != nil {
		t.Fatalf("settings: %v", err)
	}
	cfg := config.Config{
		DefaultUserID: 1, AuthJWTSecret: env["AUTH_JWT_SECRET"], AuthJWTExpiry: time.Hour,
		PluggyItemIDs: strings.FieldsFunc(env["PLUGGY_ITEM_IDS"], func(r rune) bool { return r == ',' }),
		Cashflow:      cashflow, MCPKeySHA256: mcpTestHash(mcpTestKey),
	}
	if _, err := db.ImportCashflowRules(database, cfg.Cashflow.RulesRaw); err != nil {
		t.Fatalf("import rules: %v", err)
	}
	if _, err := db.ResetHistoryOnSourceChange(database, cfg.Cashflow.SourceComplete(), cfg.Cashflow.SourceFingerprint()); err != nil {
		t.Fatalf("history reset: %v", err)
	}
	listed := slices.Contains(cfg.PluggyItemIDs, cfg.Cashflow.ProviderItemID)
	if _, err := db.SyncProviderActivation(database, cfg.Cashflow.ProviderItemID, listed, time.Now().UTC().Format(time.RFC3339)); err != nil {
		t.Fatalf("provider activation: %v", err)
	}
	return New(services.New(database, cfg), cfg), cfg
}

type mcpKeyTransport struct{ key string }

func (b mcpKeyTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.key)
	return http.DefaultTransport.RoundTrip(r)
}

// mcpDecode keeps numbers as written, so no amount passes through a float.
func mcpDecode(t *testing.T, text string) map[string]any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var out map[string]any
	if err := dec.Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out
}

func mcpOverviewAndPage(t *testing.T, h http.Handler, cfg config.Config) (tool, page map[string]any) {
	t.Helper()
	return mcpToolAndPage(t, h, cfg, "get_cash_flow_overview")
}

// mcpToolAndPage calls a tool and the page's summary route on one handler.
func mcpToolAndPage(t *testing.T, h http.Handler, cfg config.Config, name string) (tool, page map[string]any) {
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
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name})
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

func mcpObject(v any) map[string]any { m, _ := v.(map[string]any); return m }

func mcpList(v any) []any { l, _ := v.([]any); return l }

func mcpInt(t *testing.T, v any) int64 {
	t.Helper()
	n, err := v.(json.Number).Int64()
	if err != nil {
		t.Fatalf("not centavos: %v", v)
	}
	return n
}

// mcpMoney writes the page's centavos as reais by moving the decimal point in the text.
func mcpMoney(t *testing.T, v any) any {
	t.Helper()
	if v == nil {
		return nil
	}
	digits, negative := strings.CutPrefix(strconv.FormatInt(mcpInt(t, v), 10), "-")
	digits = strings.Repeat("0", max(0, 3-len(digits))) + digits
	out := digits[:len(digits)-2] + "." + digits[len(digits)-2:]
	if negative {
		out = "-" + out
	}
	return json.Number(out)
}

// mcpPercent is a page number times scale; it is compared as a float, not as text.
func mcpPercent(t *testing.T, v any, scale float64) any {
	t.Helper()
	if v == nil {
		return nil
	}
	f, err := v.(json.Number).Float64()
	if err != nil {
		t.Fatalf("not a number: %v", v)
	}
	return f * scale
}

// mcpReviewFromPage works the review average out from the page's own months: the page
// has no such figure. It is the mean of up to six full months before the latest one.
func mcpReviewFromPage(t *testing.T, page map[string]any) any {
	t.Helper()
	var full []string
	for _, m := range mcpList(mcpObject(page["outputs"])["months"]) {
		full = append(full, mcpObject(m)["month"].(string))
	}
	if len(full) == 0 {
		return nil
	}
	reviewed := full[len(full)-1]
	current, err := time.Parse("2006-01", mcpObject(page["this_month"])["month"].(string))
	if err != nil {
		t.Fatalf("current month: %v", err)
	}
	averaged := full[max(0, len(full)-7) : len(full)-1]
	months := []any{}
	var sum int64
	for _, m := range mcpList(page["months"]) {
		if month := mcpObject(m)["month"].(string); slices.Contains(averaged, month) {
			months = append(months, month)
			sum += mcpInt(t, mcpObject(m)["spending_cents"])
		}
	}
	if len(months) != len(averaged) {
		t.Fatalf("page months lack some of %v", averaged)
	}
	var total any
	if n := int64(len(months)); n > 0 {
		half := n / 2
		if sum < 0 {
			half = -half
		}
		total = mcpMoney(t, json.Number(strconv.FormatInt((sum+half)/n, 10)))
	}
	return map[string]any{
		"reviewed_month": reviewed, "reviewed_month_is_previous_month": reviewed == current.AddDate(0, -1, 0).Format("2006-01"),
		"months_averaged": months, "total": total,
	}
}

// mcpOverviewFromPage is every field the tool must return except its notes, built
// from the page's summary alone.
func mcpOverviewFromPage(t *testing.T, page map[string]any) map[string]any {
	t.Helper()
	money := func(v any) any { return mcpMoney(t, v) }
	compared := func(v any) map[string]any {
		card := mcpObject(v)
		return map[string]any{
			"current": money(card["current_cents"]), "usual": money(card["usual_cents"]),
			"change_percent": mcpPercent(t, mcpObject(card["delta"])["pct"], 1),
		}
	}
	this := mcpObject(page["this_month"])
	categories := []any{}
	for _, c := range mcpList(this["categories"]) {
		row := compared(c)
		row["category"] = mcpObject(c)["category"]
		categories = append(categories, row)
	}
	months := []any{}
	for _, v := range mcpList(page["months"]) {
		m := mcpObject(v)
		months = append(months, map[string]any{
			"month": m["month"], "current": m["current"], "full": m["full"],
			"accounts_covered": m["accounts_covered"], "accounts_in_scope": m["accounts_in_scope"],
			"income": money(m["income_cents"]), "salary": money(m["salary_cents"]), "rsu": money(m["rsu_cents"]),
			"other_income": money(m["other_income_cents"]), "spending": money(m["spending_cents"]),
			"surplus": money(m["surplus_cents"]), "savings_rate_percent": mcpPercent(t, m["savings_rate"], 100),
			"invested": money(m["invested_net_cents"]), "into_liquidity": money(m["into_liquidity_net_cents"]),
		})
	}
	outputs, liquidity, status := mcpObject(page["outputs"]), mcpObject(page["liquidity"]), mcpObject(page["status"])
	return map[string]any{
		"currency": "BRL",
		"this_month": map[string]any{
			"month": this["month"], "through_day": this["day"], "usual_months_used": this["months_used"],
			"income": compared(this["income"]), "spending": compared(this["spending"]),
			"surplus": compared(this["surplus"]), "invested": compared(this["invested_net"]),
			"salary": money(this["salary_cents"]), "rsu": money(this["rsu_cents"]), "other_income": money(this["other_income_cents"]),
			"invested_applied": money(this["invested_applied_cents"]), "invested_redeemed": money(this["invested_redeemed_cents"]),
			"spending_categories": categories,
		},
		"months": months,
		"page_average_spending": map[string]any{
			"total": money(outputs["average_monthly_spending_cents"]), "months_used": outputs["months_used"],
			"months": mcpObject(page["categories"])["months"],
		},
		"review_average_spending": mcpReviewFromPage(t, page),
		"reserve": map[string]any{
			"liquidity_configured": liquidity["configured"], "balance_as_of": liquidity["as_of_date"],
			"liquidity_balance": money(liquidity["balance_cents"]), "reserve_target": money(liquidity["reserve_setting_cents"]),
			"emergency_reserve": money(liquidity["emergency_reserve_cents"]), "available_above_reserve": money(liquidity["available_cents"]),
			"missing_from_reserve": money(liquidity["missing_cents"]), "coverage_months": mcpPercent(t, liquidity["coverage_months"], 1),
		},
		"sync": map[string]any{
			"syncing": status["syncing"], "stale": status["stale"], "failed": status["failed"],
			"data_stops_at": status["data_stops_at"], "connections_needing_attention": json.Number(strconv.Itoa(len(mcpList(status["unhealthy_items"])))),
		},
	}
}

// mcpDiff names every place got differs from want, including fields only one side has.
func mcpDiff(path string, got, want any) []string {
	var out []string
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s = %v, want an object", path, got)}
		}
		for key := range g {
			if _, known := w[key]; !known {
				out = append(out, path+"."+key+" has nothing on the page to compare with")
			}
		}
		for key, value := range w {
			if _, present := g[key]; !present {
				out = append(out, path+"."+key+" is missing")
				continue
			}
			out = append(out, mcpDiff(path+"."+key, g[key], value)...)
		}
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return []string{fmt.Sprintf("%s has %d entries, want %d", path, len(mcpList(got)), len(w))}
		}
		for i := range w {
			out = append(out, mcpDiff(fmt.Sprintf("%s[%d]", path, i), g[i], w[i])...)
		}
	case float64:
		n, ok := got.(json.Number)
		f, err := n.Float64()
		if !ok || err != nil || f != w {
			out = append(out, fmt.Sprintf("%s = %v, want %v", path, got, w))
		}
	default:
		if got != want {
			out = append(out, fmt.Sprintf("%s = %v, want %v", path, got, want))
		}
	}
	return out
}

// mcpSyncState is what the fake data does to the sync in one scenario.
type mcpSyncState struct {
	syncing, stale, failed bool
	unhealthy              int
}

// Scenarios not listed leave the sync healthy.
var mcpSyncStates = map[cashflowfake.Scenario]mcpSyncState{
	cashflowfake.ScenarioFailed:    {failed: true},
	cashflowfake.ScenarioRunning:   {syncing: true},
	cashflowfake.ScenarioStale:     {stale: true},
	cashflowfake.ScenarioUnhealthy: {failed: true, unhealthy: 1},
	cashflowfake.ScenarioItemOnly:  {unhealthy: 1},
}

func mcpCheckSync(t *testing.T, tool map[string]any, want mcpSyncState) {
	t.Helper()
	sync := mcpObject(tool["sync"])
	unhealthy := json.Number(strconv.Itoa(want.unhealthy))
	if sync["syncing"] != want.syncing || sync["stale"] != want.stale || sync["failed"] != want.failed ||
		sync["connections_needing_attention"] != unhealthy {
		t.Errorf("sync = %v, want %+v", sync, want)
	}
	stops, _ := sync["data_stops_at"].(string)
	day, err := time.Parse(time.DateOnly, stops)
	if err != nil {
		t.Fatalf("data_stops_at = %v, want a date", sync["data_stops_at"])
	}
	var notes []string
	for _, n := range mcpList(tool["notes"]) {
		notes = append(notes, n.(string))
	}
	date := day.Format("02 Jan 2006")
	for _, c := range []struct {
		on           bool
		starts, date string
	}{
		{want.failed, "The last sync failed.", date},
		{want.stale, "The data is stale.", date},
		{want.syncing, "A sync is running.", date},
		{want.unhealthy > 0, "1 connection(s) need attention", ""},
	} {
		found := slices.ContainsFunc(notes, func(n string) bool { return strings.HasPrefix(n, c.starts) && strings.Contains(n, c.date) })
		present := slices.ContainsFunc(notes, func(n string) bool { return strings.HasPrefix(n, c.starts) })
		if found != c.on || present != c.on {
			t.Errorf("note %q: present %v with date %v, want %v; notes %q", c.starts, present, found, c.on, notes)
		}
	}
}

// Without data the comparison would pass while looking at nothing.
func mcpCheckHasData(t *testing.T, tool map[string]any) {
	t.Helper()
	months := mcpList(tool["months"])
	if len(months) != 12 {
		t.Fatalf("%d months, want 12", len(months))
	}
	for _, field := range []string{"income", "spending"} {
		if !slices.ContainsFunc(months, func(m any) bool { return mcpObject(m)[field] != json.Number("0.00") }) {
			t.Errorf("no month has any %s", field)
		}
	}
	if len(mcpList(mcpObject(tool["this_month"])["spending_categories"])) == 0 {
		t.Error("no category this month")
	}
	if mcpObject(tool["page_average_spending"])["total"] == nil || mcpObject(tool["review_average_spending"])["total"] == nil {
		t.Error("an average is null")
	}
}

func TestMCPCashFlowOverviewEqualsSummaryPage(t *testing.T) {
	for _, scenario := range mcpFakeScenarios(t) {
		t.Run(string(scenario), func(t *testing.T) {
			h, cfg := mcpScenarioHandler(t, scenario)
			tool, page := mcpOverviewAndPage(t, h, cfg)
			mcpCheckHasData(t, tool)
			mcpCheckSync(t, tool, mcpSyncStates[scenario])
			figures := maps.Clone(tool)
			delete(figures, "notes")
			for _, problem := range mcpDiff("result", figures, mcpOverviewFromPage(t, page)) {
				t.Error(problem)
			}
		})
	}
}

// Every scenario has all its figures, so the unknown ones need settings taken away.
func TestMCPCashFlowOverviewKeepsPageNulls(t *testing.T) {
	tests := []struct {
		name  string
		omit  string
		nulls [][2]string
	}{
		{"no reserve", "CASHFLOW_RESERVE_BRL", [][2]string{{"reserve", "reserve_target"}, {"reserve", "coverage_months"}}},
		{"no liquidity tickers", "CASHFLOW_LIQUIDITY_TICKERS", [][2]string{{"reserve", "liquidity_balance"}, {"reserve", "balance_as_of"}}},
		{"no connections", "PLUGGY_ITEM_IDS", [][2]string{{"page_average_spending", "total"}, {"reserve", "coverage_months"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, cfg := mcpScenarioHandler(t, cashflowfake.ScenarioHealthy, tt.omit)
			tool, page := mcpOverviewAndPage(t, h, cfg)
			for _, field := range tt.nulls {
				if value, present := mcpObject(tool[field[0]])[field[1]]; !present || value != nil {
					t.Errorf("%s.%s = %v, want null", field[0], field[1], value)
				}
			}
			figures := maps.Clone(tool)
			delete(figures, "notes")
			for _, problem := range mcpDiff("result", figures, mcpOverviewFromPage(t, page)) {
				t.Error(problem)
			}
		})
	}
}
