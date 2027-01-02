package services

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/models"
)

// namesExec runs one statement on the service's database.
func namesExec(t *testing.T, svc *Service, query string, args ...any) {
	t.Helper()
	if _, err := svc.DB.Exec(query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

// namesName gives an asset its company name.
func namesName(t *testing.T, svc *Service, ticker, name string) {
	t.Helper()
	namesExec(t, svc, `INSERT INTO asset_metadata(asset_id, company_name, last_updated)
		VALUES((SELECT id FROM assets WHERE ticker = ?), ?, '2041-03-15T12:00:00Z')`, ticker, name)
}

// namesAsset stores an asset that holds nothing, with a company name when it has one.
func namesAsset(t *testing.T, svc *Service, ticker, assetType, name string) {
	t.Helper()
	namesExec(t, svc, `INSERT INTO assets(ticker, asset_type, currency) VALUES(?, ?, 'BRL')`, ticker, assetType)
	if name != "" {
		namesName(t, svc, ticker, name)
	}
}

// namesShown reads the shown tickers of the stored assets and of the given rows.
func namesShown(t *testing.T, svc *Service, rows ...tickerRow) (map[string]string, []string) {
	t.Helper()
	st, err := svc.readShownTickers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byStored := map[string]string{}
	for ticker, a := range st.byStored {
		byStored[ticker] = a.ticker
	}
	return byStored, st.shown(rows)
}

func TestConnectorNamesBuiltTicker(t *testing.T) {
	tests := []struct {
		name, want string
	}{
		// A clean name is built too, so the stored ticker never shows.
		{"Fake Fund Alpha", "FAKEFUNDALPHA"},
		{"Mixed Case-Name/9", "MIXEDCASENAME9"},
		{"", connectorUnnamed},
		{" \t ", connectorUnnamed},
		{"+55 (11) 90000-0000", "HIDDEN"},
		{"Fund 1234567 X", "FUNDHIDDENX"},
		{"Made Up Fund a.b@example.com", "MADEUPFUNDHIDDEN"},
		// Not hex, so the random-key rule does not take it.
		{strings.Repeat("G", 45), strings.Repeat("G", connectorTickerMax)},
	}
	for _, tt := range tests {
		if got := builtTicker(tt.name); got != tt.want {
			t.Errorf("builtTicker(%q) = %q, want %q", tt.name, got, tt.want)
		}
	}
}

// A built ticker is letters and digits only, and at most the cut length.
func FuzzConnectorBuiltTicker(f *testing.F) {
	for _, seed := range []string{"Fake Fund Alpha", "+55 (11) 90000-0000", "a.b@example.com", "", "pedido 155 11 9000 0000"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, name string) {
		got := builtTicker(name)
		if got == connectorUnnamed {
			return
		}
		if len(got) > connectorTickerMax {
			t.Fatalf("%q builds %d characters", name, len(got))
		}
		for _, r := range got {
			if !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
				t.Fatalf("%q builds %q, with %q", name, got, r)
			}
		}
	})
}

// The shown ticker of a fund comes from the name alone.
func TestConnectorNamesStoredTickerNeverShown(t *testing.T) {
	svc := connectorSyncService(t)
	connectorInsertPosition(t, svc, connectorCostPosition{"USERATEXAMPLECOM", "fund", "pluggy", 1, 100, false})
	namesName(t, svc, "USERATEXAMPLECOM", "Fake Fund Alpha")
	got, err := svc.PositionList(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Positions) != 1 || got.Positions[0].Ticker != "FAKEFUNDALPHA" {
		t.Fatalf("positions = %+v", got.Positions)
	}
	if strings.Contains(string(body), "EXAMPLE") {
		t.Errorf("the answer holds the stored ticker: %s", body)
	}
}

// Equal results are numbered in id order, whatever their tickers are, and a built ticker equal to
// an exchange ticker takes the number while the exchange ticker keeps its text.
func TestConnectorNamesNumbersInIDOrder(t *testing.T) {
	svc := connectorSyncService(t)
	namesAsset(t, svc, "ZZFUND", "fund", "Dup Name")
	namesAsset(t, svc, "AAFUND", "fund", "Dup Name")
	namesAsset(t, svc, "DUPNAME", "stock", "")
	namesAsset(t, svc, "NONAMEA", "other", "")
	namesAsset(t, svc, "NONAMEB", "fixed_income", "")
	byStored, _ := namesShown(t, svc)
	want := map[string]string{"ZZFUND": "DUPNAME (1)", "AAFUND": "DUPNAME (2)", "DUPNAME": "DUPNAME",
		"NONAMEA": "UNNAMED (1)", "NONAMEB": "UNNAMED (2)"}
	for ticker, label := range want {
		if byStored[ticker] != label {
			t.Errorf("%s shows %q, want %q", ticker, byStored[ticker], label)
		}
	}
}

// A row with no usable asset is numbered after the UNNAMED assets, in stored ticker order, and
// it never shows a stored ticker of a built type. The label of an asset does not move.
func TestConnectorNamesRowsWithoutAnAsset(t *testing.T) {
	svc := connectorSyncService(t)
	namesAsset(t, svc, "NONAME", "fund", "")
	namesAsset(t, svc, "STOCKX", "stock", "")
	rows := []tickerRow{
		{"USERATEXAMPLECOM", "other"},
		{"FAKE1", "fund"},
		{"FAKE9", "stock"},
		{"NONAME", "fund"},
		{"STOCKX", "fund"},
		{"GHOST", "fixed_income"},
	}
	byStored, shown := namesShown(t, svc, rows...)
	// The rows without an asset, in stored ticker order: FAKE1, GHOST, STOCKX, then the last one.
	want := []string{"UNNAMED (5)", "UNNAMED (2)", "FAKE9", "UNNAMED", "UNNAMED (4)", "UNNAMED (3)"}
	if !slices.Equal(shown, want) {
		t.Errorf("shown = %q, want %q", shown, want)
	}
	if byStored["NONAME"] != connectorUnnamed || byStored["STOCKX"] != "STOCKX" {
		t.Errorf("asset labels = %v", byStored)
	}
	if _, rest := namesShown(t, svc, rows[3:4]...); !slices.Equal(rest, []string{"UNNAMED"}) {
		t.Errorf("the unnamed asset alone shows %q", rest)
	}
}

// Exchange, broker and Tesouro tickers are kept as stored, for every type that is not built.
func TestConnectorNamesKeepExchangeTickers(t *testing.T) {
	svc := connectorSyncService(t)
	types := []string{"stock", "fii", "etf_or_fii", "etf", "bdr", "government_bond", "international_stock",
		"international_etf", "international_bond", "international_option", "international_future",
		"international_cash", "international_warrant"}
	var rows []tickerRow
	for i, assetType := range types {
		ticker := fmt.Sprintf("KEEP%02d", i)
		namesAsset(t, svc, ticker, assetType, "Fake Name Of A Company")
		rows = append(rows, tickerRow{ticker, assetType})
	}
	_, shown := namesShown(t, svc, rows...)
	for i, row := range rows {
		if shown[i] != row.stored {
			t.Errorf("%s shows %q", row.stored, shown[i])
		}
	}
}

// Every figure of the positions is the one the valuation gives, row by row. Only the ticker,
// the company name and the broker change, and a fund keeps its price while its ticker is shown
// as a built one.
func TestConnectorPositionsKeepFigures(t *testing.T) {
	svc := oneOfEachType(t)
	valued, err := svc.ValuedPositions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	list, err := svc.PositionList(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Positions) != len(valued.Positions) || len(list.Positions) == 0 {
		t.Fatalf("%d positions, %d valued", len(list.Positions), len(valued.Positions))
	}
	for i, p := range list.Positions {
		want := valued.Positions[i]
		p.Ticker, p.CompanyName, p.Broker = "", "", ""
		want.Ticker, want.CompanyName, want.Broker = "", "", ""
		if !reflect.DeepEqual(p, want) {
			t.Errorf("row %d = %+v, valued %+v", i, p, want)
		}
	}
	if !reflect.DeepEqual(list.Totals, valued.Totals) || !reflect.DeepEqual(list.ByAssetType, valued.ByAssetType) ||
		!reflect.DeepEqual(list.DollarRate, valued.DollarRate) {
		t.Errorf("totals, split or dollar rate differ: %+v, valued %+v", list.ValuedPositions, valued)
	}
	// The stored ticker finds the fund, so a valuation under another ticker fails here.
	fund := slices.IndexFunc(valued.Positions, func(p models.ValuedPosition) bool { return p.Ticker == "FUNDO" })
	if fund < 0 || valued.Positions[fund].LastPrice == nil || valued.Positions[fund].ValueBRL == nil {
		t.Errorf("the valuation of FUNDO has no price: %+v", valued.Positions)
	}
}

// Removed positions keep every figure of the stored snapshot, and the shown tickers replace
// only the ticker and the name.
func TestConnectorHistoryKeepsFigures(t *testing.T) {
	svc := connectorRemovedNeighbours(t)
	removed, err := svc.RecentlyRemovedPositions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.HistoryList(context.Background(), models.HistoryQuery{})
	if err != nil {
		t.Fatal(err)
	}
	figures := func(r models.RemovedPosition) string {
		value := "null"
		if r.QuoteStatus != quoteStatusMissing {
			value = fmt.Sprint(r.MarketValue)
		}
		return fmt.Sprint(r.AssetType, r.Currency, r.Quantity, r.LastSeen, value)
	}
	var want, have []string
	for _, r := range removed {
		want = append(want, figures(r))
	}
	for _, r := range got.Removed {
		value := "null"
		if r.ValueBRL != nil {
			value = fmt.Sprint(*r.ValueBRL)
		}
		have = append(have, fmt.Sprint(r.AssetType, r.Currency, r.Quantity, r.LastSeen, value))
	}
	slices.Sort(want)
	slices.Sort(have)
	if !slices.Equal(have, want) {
		t.Errorf("removed figures = %q, want %q", have, want)
	}
}

// A removed holding of a built type with no asset row shows UNNAMED (n), and the answer
// holds no stored ticker of that holding. A stock keeps its ticker.
func TestConnectorHistoryRemovedHidesStoredTicker(t *testing.T) {
	svc := connectorHistoryService(t, connectorHistoryNow,
		connectorSnapshot{"2041-03-10", "USERATEXAMPLECOM", "other", "live", 100},
		connectorSnapshot{"2041-03-10", "FAKE9", "stock", "live", 200},
	)
	got, err := svc.HistoryList(context.Background(), models.HistoryQuery{})
	if err != nil {
		t.Fatal(err)
	}
	var tickers []string
	for _, r := range got.Removed {
		tickers = append(tickers, r.Ticker)
	}
	if want := []string{"FAKE9", "UNNAMED (1)"}; !slices.Equal(tickers, want) {
		t.Errorf("removed tickers = %q, want %q", tickers, want)
	}
	body, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "EXAMPLE") {
		t.Errorf("the answer holds the stored ticker: %s", body)
	}
}
