package services

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"testing"

	"investments-portfolio-manager/backend/internal/models"
)

// totalsShown writes figures as text rounded to 6 decimals, so they can be compared with a literal.
func totalsShown(t *testing.T, figures ...any) string {
	t.Helper()
	for i, f := range figures {
		if p, ok := f.(*float64); ok && p != nil {
			rounded := math.Round(*p*1e6) / 1e6
			figures[i] = &rounded
		}
	}
	data, err := json.Marshal(figures)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// pricedPosition is a position of type stock with a typed average, so its cost is real.
type pricedPosition struct {
	ticker        string
	quantity, avg float64
	price         string
}

func totalsService(t *testing.T, positions ...pricedPosition) *Service {
	t.Helper()
	routes := map[string]func() (int, string){}
	for _, p := range positions {
		if p.price != "" {
			routes["/chart/"+p.ticker+".SA"] = positionsQuoteBody(p.price, "0")
		}
	}
	svc, _ := positionsService(t, routes)
	for _, p := range positions {
		connectorInsertPosition(t, svc, connectorCostPosition{p.ticker, "stock", "pluggy", p.quantity, p.avg, true})
	}
	return svc
}

func TestConnectorTotalValueCoversPricedPositionsOnly(t *testing.T) {
	_, got := readValued(t, oneOfEachType(t))
	if s, want := totalsShown(t, got.Totals.ValueBRL), `[11490]`; s != want {
		t.Fatalf("got %s want %s", s, want)
	}
}

func TestConnectorTotalCountsUnpricedPositions(t *testing.T) {
	_, got := readValued(t, oneOfEachType(t))
	if got.Totals.UnpricedPositions != 6 {
		t.Fatalf("unpriced=%d want 6", got.Totals.UnpricedPositions)
	}
}

func TestConnectorTotalWeightsAreOfThePricedTotal(t *testing.T) {
	want := map[string]string{
		"PETR4": `[0.021758]`, "HGLG11": `[0.019147]`, "FUNDO": `[0.087032]`, "CDB": `[0.088773]`,
		"TDSELIC2029": `[0.652742]`, "VT": `[0.109661]`, "AAPL": `[0.018277]`, "VALE3": `[0.002611]`,
		"AAPL34": `[null]`, "BOVA11": `[null]`, "BOND": `[null]`, "NODEP": `[null]`, "NOAMOUNT": `[null]`, "SHORT": `[null]`,
	}
	got, _ := readValued(t, oneOfEachType(t))
	for ticker, shown := range want {
		if s := totalsShown(t, got[ticker].Weight); s != shown {
			t.Errorf("%s: got %s want %s", ticker, s, shown)
		}
	}
}

func TestConnectorTotalSplitsByStoredAssetType(t *testing.T) {
	_, got := readValued(t, oneOfEachType(t))
	data, err := json.Marshal(got.ByAssetType)
	if err != nil {
		t.Fatal(err)
	}
	var split []models.AssetTypeTotal
	if err := json.Unmarshal(data, &split); err != nil {
		t.Fatal(err)
	}
	// type, value, weight, unpriced
	want := []string{
		`["bdr",null,null,1]`,
		`["etf",null,null,1]`,
		`["fii",220,0.019147,0]`,
		`["fixed_income",1020,0.088773,3]`,
		`["fund",1000,0.087032,0]`,
		`["government_bond",7500,0.652742,0]`,
		`["international_bond",null,null,1]`,
		`["international_etf",1260,0.109661,0]`,
		`["international_stock",210,0.018277,0]`,
		`["stock",280,0.024369,0]`,
	}
	if len(split) != len(want) {
		t.Fatalf("split=%s", data)
	}
	for i, w := range split {
		if s := totalsShown(t, w.AssetType, w.ValueBRL, w.Weight, w.UnpricedPositions); s != want[i] {
			t.Errorf("got %s want %s", s, want[i])
		}
	}
}

func TestConnectorTotalProfitCoversOnlyRealCostsWithAPrice(t *testing.T) {
	// cost, profit, profit %
	_, got := readValued(t, oneOfEachType(t))
	if s, want := totalsShown(t, got.Totals.CostBRL, got.Totals.PnLBRL, got.Totals.PnLPct), `[9280,780,8.405172]`; s != want {
		t.Fatalf("got %s want %s", s, want)
	}
}

func TestConnectorTotalProfitLeavesOutARealCostWithNoPrice(t *testing.T) {
	svc := totalsService(t, pricedPosition{"SEEN3", 10, 5, "8"}, pricedPosition{"DARK3", 100, 7, ""})
	got, all := readValued(t, svc)
	if got["DARK3"].CostBRL == nil {
		t.Fatal("DARK3 should have a real cost")
	}
	if s, want := totalsShown(t, all.Totals.CostBRL, all.Totals.PnLBRL, all.Totals.PnLPct, all.Totals.ProfitShare), `[50,30,60,1]`; s != want {
		t.Fatalf("got %s want %s", s, want)
	}
}

func TestConnectorTotalProfitShareIsOfThePricedTotal(t *testing.T) {
	_, got := readValued(t, oneOfEachType(t))
	// 10060 of 11490.
	if s, want := totalsShown(t, got.Totals.ProfitShare), `[0.875544]`; s != want {
		t.Fatalf("got %s want %s", s, want)
	}
}

// checkPagesTotals compares the value and every weight, to the last bit, with the page's.
func checkPagesTotals(t *testing.T, svc *Service) models.ValuedPositions {
	t.Helper()
	got, all := readValued(t, svc)
	page, err := svc.GetPortfolio(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if all.Totals.UnpricedPositions != 0 || len(page.Allocations) != len(got) {
		t.Fatalf("unpriced=%d positions=%d page=%d", all.Totals.UnpricedPositions, len(got), len(page.Allocations))
	}
	if all.Totals.ValueBRL == nil || *all.Totals.ValueBRL != page.MarketValueBRL {
		t.Fatalf("value=%s page %v", totalsShown(t, all.Totals.ValueBRL), page.MarketValueBRL)
	}
	for _, w := range page.Allocations {
		if g := got[w.Ticker].Weight; g == nil || *g != w.Weight {
			t.Errorf("%s: weight %s page %v", w.Ticker, totalsShown(t, g), w.Weight)
		}
	}
	return all
}

func TestConnectorTotalEqualsThePagesWithEveryPrice(t *testing.T) {
	svc := totalsService(t, pricedPosition{"AAAA3", 3, 0.1, "0.1"}, pricedPosition{"BBBB3", 7, 1.1, "1.3"}, pricedPosition{"CCCC3", 11, 2, "2.7"})
	all := checkPagesTotals(t, svc)
	page, err := svc.GetPortfolio(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Every cost is real here, so the cost and the profit are the page's too.
	if *all.Totals.CostBRL != page.EstimatedCostBasis || *all.Totals.PnLBRL != page.PnLBRL || *all.Totals.PnLPct != *page.PnLPct {
		t.Fatalf("got %s page %+v", totalsShown(t, all.Totals.CostBRL, all.Totals.PnLBRL, all.Totals.PnLPct), page)
	}
}

func TestConnectorTotalKeepsPositionsMissingFromTheSync(t *testing.T) {
	svc, _ := positionsService(t, map[string]func() (int, string){
		"/chart/OLD1.SA": positionsQuoteBody("25", "20"),
		"/chart/OLD2.SA": positionsQuoteBody("15", "20"),
		"/chart/SEEN.SA": positionsQuoteBody("30", "20"),
	})
	positionsAt(t, svc, "OLD1", "pluggy", "2041-03-15T09:59:59Z")
	positionsAt(t, svc, "OLD2", "pluggy", "2041-03-15T09:59:59Z")
	positionsAt(t, svc, "SEEN", "pluggy", "2041-03-15T10:00:30Z")
	all := checkPagesTotals(t, svc)
	if all.Totals.MissingFromLatestSync != 2 {
		t.Fatalf("missing=%d want 2", all.Totals.MissingFromLatestSync)
	}
}

func TestConnectorTotalIsNullWithNoPricedPosition(t *testing.T) {
	cases := []struct {
		name      string
		positions []pricedPosition
		want      string
	}{
		{"no position", nil, `[null,null,null,null,null]`},
		{"no price", []pricedPosition{{"DARK3", 10, 5, ""}}, `[null,null,null,null,null]`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, all := readValued(t, totalsService(t, c.positions...))
			total := all.Totals
			if s := totalsShown(t, total.ValueBRL, total.CostBRL, total.PnLBRL, total.PnLPct, total.ProfitShare); s != c.want {
				t.Fatalf("got %s want %s", s, c.want)
			}
			for _, p := range all.Positions {
				if p.Weight != nil {
					t.Fatalf("weight=%v", *p.Weight)
				}
			}
			for _, a := range all.ByAssetType {
				if a.ValueBRL != nil || a.Weight != nil {
					t.Fatalf("split=%s", totalsShown(t, a.ValueBRL, a.Weight))
				}
			}
			if all.ByAssetType == nil {
				t.Fatal("the split must be a list")
			}
		})
	}
}

func TestConnectorTotalProfitIsNullWithNoRealCost(t *testing.T) {
	svc, _ := positionsService(t, map[string]func() (int, string){"/chart/HGLG11.SA": positionsQuoteBody("110", "100")})
	connectorInsertPosition(t, svc, connectorCostPosition{"HGLG11", "fii", "pluggy", 2, 100, false})
	_, all := readValued(t, svc)
	total := all.Totals
	want := `[220,null,null,null,null]`
	if s := totalsShown(t, total.ValueBRL, total.CostBRL, total.PnLBRL, total.PnLPct, total.ProfitShare); s != want {
		t.Fatalf("got %s want %s", s, want)
	}
}

func TestConnectorTotalWithShortAndZeroValues(t *testing.T) {
	long, short := pricedPosition{"LONG3", 10, 5, "10"}, pricedPosition{"SHRT3", -2, 10, "30"}
	cases := []struct {
		name      string
		positions []pricedPosition
		// value, cost, profit, profit %, share
		want    string
		weights map[string]string
	}{
		{"short inside a positive total", []pricedPosition{long, short}, `[40,30,10,33.333333,1]`,
			map[string]string{"LONG3": `[2.5]`, "SHRT3": `[-1.5]`}},
		{"zero total", []pricedPosition{{"LONG3", 6, 5, "10"}, short}, `[0,10,-10,-100,null]`,
			map[string]string{"LONG3": `[null]`, "SHRT3": `[null]`}},
		{"negative total", []pricedPosition{short}, `[-60,-20,-40,null,null]`,
			map[string]string{"SHRT3": `[null]`}},
		{"zero cost", []pricedPosition{{"FREE3", 4, 0, "5"}}, `[20,0,20,null,1]`,
			map[string]string{"FREE3": `[1]`}},
		{"zero quantity", []pricedPosition{{"NONE3", 0, 5, "10"}}, `[0,0,0,null,null]`,
			map[string]string{"NONE3": `[null]`}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, all := readValued(t, totalsService(t, c.positions...))
			total := all.Totals
			if s := totalsShown(t, total.ValueBRL, total.CostBRL, total.PnLBRL, total.PnLPct, total.ProfitShare); s != c.want {
				t.Fatalf("got %s want %s", s, c.want)
			}
			for ticker, want := range c.weights {
				if s := totalsShown(t, got[ticker].Weight); s != want {
					t.Errorf("%s: weight %s want %s", ticker, s, want)
				}
			}
		})
	}
}

// sharePosition is one unit, or quantity units, of a position in reais. Without a typed
// average its cost is not real.
type sharePosition struct {
	ticker   string
	quantity float64
	price    string
	real     bool
}

func TestConnectorTotalProfitShareIsNullPastTheWhole(t *testing.T) {
	svc, _ := positionsService(t, map[string]func() (int, string){
		"/chart/LONG3.SA": positionsQuoteBody("10", "0"),
		"/chart/AAPL?":    positionsQuoteBody("5", "0"),
	})
	connectorInsertPosition(t, svc, connectorCostPosition{"LONG3", "stock", "pluggy", 10, 5, true})
	connectorInsertPosition(t, svc, connectorCostPosition{"AAPL", "international_stock", "ibkr", -2, 0, false})
	positionsExec(t, svc, `UPDATE assets SET currency = 'USD' WHERE ticker = 'AAPL'`)
	got, all := readValued(t, svc)
	if got["AAPL"].CostNullReason != models.CostMissingFromBroker {
		t.Fatalf("reason=%q", got["AAPL"].CostNullReason)
	}
	// 100 of 47.5 would be 210%.
	total := all.Totals
	want := `[47.5,50,50,100,null]`
	if s := totalsShown(t, total.ValueBRL, total.CostBRL, total.PnLBRL, total.PnLPct, total.ProfitShare); s != want {
		t.Fatalf("got %s want %s", s, want)
	}
	if s, want := totalsShown(t, got["LONG3"].Weight, got["AAPL"].Weight), `[2.105263,-1.105263]`; s != want {
		t.Fatalf("weights %s want %s", s, want)
	}
}

func TestConnectorTotalProfitShareStaysWithinTheWhole(t *testing.T) {
	null, zero, one := (*float64)(nil), connectorNum(0), connectorNum(1)
	cases := []struct {
		name string
		// Read in this order.
		positions []sharePosition
		want      *float64
	}{
		{"below 0", []sharePosition{{"SHRT3", -2, "30", true}, {"HELD3", 10, "10", false}}, null},
		{"just past 100%", []sharePosition{{"LONG3", 1000, "10", true}, {"SHRT3", -1, "0.01", false}}, null},
		{"just below 0", []sharePosition{{"SHRT3", -1, "0.01", true}, {"HELD3", 1000, "10", false}}, null},
		{"exactly 0%", []sharePosition{{"NONE3", 0, "10", true}, {"HELD3", 10, "10", false}}, zero},
		{"every cost real", []sharePosition{{"AAAA3", 1, "0.1", true}, {"BBBB3", 1, "0.2", true}, {"CCCC3", 1, "0.3", true}}, one},
		{"every cost real, other order", []sharePosition{{"CCCC3", 1, "0.3", true}, {"BBBB3", 1, "0.2", true}, {"AAAA3", 1, "0.1", true}}, one},
		// In floating point, 0.1 + 0.4 - 0.4 is less than 0.1.
		{"the rest cancels out", []sharePosition{{"LONG3", 1, "0.1", true}, {"HELD3", 1, "0.4", false}, {"SHRT3", -1, "0.4", false}}, one},
		// And 0.1 + 0.2 - 0.3 is not 0.
		{"the covered ones cancel out", []sharePosition{{"SHRT3", -1, "0.3", true}, {"AAAA3", 1, "0.1", true}, {"BBBB3", 1, "0.2", true}, {"HELD3", 1, "10", false}}, zero},
		{"below 0 only by rounding", []sharePosition{{"SHRT3", -1, "0.8", true}, {"AAAA3", 1, "0.7", true}, {"BBBB3", 1, "0.1", true}, {"HELD3", 1, "10", false}}, zero},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			routes := map[string]func() (int, string){}
			for _, p := range c.positions {
				routes["/chart/"+p.ticker+".SA"] = positionsQuoteBody(p.price, "0")
			}
			svc, _ := positionsService(t, routes)
			for i, p := range c.positions {
				connectorInsertPosition(t, svc, connectorCostPosition{p.ticker, "stock", "pluggy", p.quantity, 5, p.real})
				positionsExec(t, svc, `UPDATE positions SET last_updated = ? WHERE asset_id = (SELECT id FROM assets WHERE ticker = ?)`,
					fmt.Sprintf("2041-03-15T11:00:%02dZ", 59-i), p.ticker)
			}
			_, all := readValued(t, svc)
			got := all.Totals.ProfitShare
			if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
				t.Fatalf("share=%s want %s", exactly(t, got), exactly(t, c.want))
			}
		})
	}
}

// exactly writes a figure with no rounding.
func exactly(t *testing.T, figure *float64) string {
	t.Helper()
	data, err := json.Marshal(figure)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
