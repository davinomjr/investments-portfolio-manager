package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"investments-portfolio-manager/backend/internal/auth"
	"investments-portfolio-manager/backend/internal/cashflowfake"
	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/services"
)

var updatePositionsGolden = flag.Bool("update-positions-golden", false, "rewrite testdata/positions_golden.json")

const positionsGoldenPath = "testdata/positions_golden.json"

// positionsPrices answers for the four price and rate services. No request
// leaves the process.
type positionsPrices struct {
	t             *testing.T
	delay         time.Duration
	failing       bool
	rate, tesouro string
}

func (p *positionsPrices) RoundTrip(r *http.Request) (*http.Response, error) {
	stocks := map[string][2]string{
		"FAKS3.SA": {"35.15", "34.00"}, "FAKT4.SA": {"22.05", "22.50"}, "FAKF11.SA": {"103.40", "102.10"},
		"FAKM11.SA": {"91.75", "91.00"}, "FAKE11.SA": {"128.90", "127.30"}, "FAKB34.SA": {"63.05", "62.00"},
		"FAKEOTHER.SA": {"415.00", "412.00"}, "FKUS": {"210.40", "207.10"}, "FKIE": {"108.30", "107.00"},
		"FKOPT": {"6.15", "5.90"}, "FKFUT": {"331.00", "328.00"}, "FKCASH": {"1.00", "1.00"}, "FKWAR": {"3.05", "2.90"},
	}
	var body string
	status := http.StatusOK
	switch r.URL.Host {
	case "query1.finance.yahoo.com":
		symbol := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		currency := "USD"
		if strings.HasSuffix(symbol, ".SA") {
			currency = "BRL"
		}
		if q, ok := stocks[symbol]; ok {
			body = `{"chart":{"result":[{"meta":{"currency":"` + currency + `","regularMarketPrice":` + q[0] + `,"chartPreviousClose":` + q[1] + `}}]}}`
		} else {
			status = http.StatusNotFound
		}
	case "economia.awesomeapi.com.br", "api.frankfurter.dev":
		body = p.rate
	case "www.tesourotransparente.gov.br":
		body = p.tesouro
	default:
		p.t.Errorf("unexpected request to %s", r.URL.Host)
		status = http.StatusNotFound
	}
	// A request given up on gets no answer, as with a real service. The wait is a
	// context deadline: waiting on a timer channel inside synctest crashes the
	// runtime under the race detector.
	wait, done := context.WithTimeout(r.Context(), p.delay)
	defer done()
	<-wait.Done()
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	if p.failing {
		status, body = http.StatusServiceUnavailable, ""
	}
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
}

// positionsMode is how the price services behave. With failLater they answer
// first, and fail once the app has to fetch again.
type positionsMode struct {
	name               string
	delay              time.Duration
	failing, failLater bool
}

// Longer than every price, rate and table cache the app keeps.
const positionsCacheAge = 25 * time.Hour

type positionsAnswer func(t *testing.T, svc *services.Service, get func(route string, into any))

// positionsServe runs one request on its own database and its own service, so
// nothing an earlier request fetched or stored can answer it.
func positionsServe(t *testing.T, scenario cashflowfake.Scenario, mode positionsMode, answer positionsAnswer) {
	t.Helper()
	today, err := cashflowfake.ParseToday("")
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	path := filepath.Join(t.TempDir(), "positions.db")
	mcpBuildFake(t, path, today)
	database, err := db.OpenSQLite(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	err = cashflowfake.Apply(context.Background(), database, scenario, today)
	database.Close()
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	start := time.Now().Round(0)

	// The clock here is fake: waiting costs nothing, and caches expire on demand.
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(start))
		database, err := db.OpenSQLite(path)
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		defer database.Close()
		cfg := config.Config{
			DefaultUserID: 1, AuthJWTSecret: "fake-positions-secret", AuthJWTExpiry: time.Hour,
			QuotesEnabled: true, QuotesTTL: time.Hour, QuotesHTTPTimeout: 30 * time.Second, QuotesConcurrency: 32,
			TesouroDiretoTTL: 24 * time.Hour, DataCacheDir: t.TempDir(),
		}
		prices := &positionsPrices{
			t: t, delay: mode.delay, failing: mode.failing,
			rate:    `{"USDBRL":{"bid":"5.25"},"rates":{"BRL":5.25}}`,
			tesouro: "Tipo Titulo;Data Vencimento;Data Base;Taxa Compra;Taxa Venda;PU Compra;PU Venda\nTesouro IPCA+;15/05/2035;02/01/2026;6,10;6,20;3215,00;3210,50\n",
		}
		svc := services.New(database, cfg)
		svc.Client = &http.Client{Transport: prices}
		// As at startup, the Tesouro table loads before the first request.
		svc.WarmTesouroDireto()
		time.Sleep(time.Minute)

		h := New(svc, cfg)
		get := func(route string, into any) {
			token, err := auth.GenerateToken(cfg.AuthJWTSecret, cfg.DefaultUserID, cfg.AuthJWTExpiry)
			if err != nil {
				t.Fatalf("token: %v", err)
			}
			rec := serve(h, http.MethodGet, route, "", &http.Cookie{Name: "auth_token", Value: token}, "")
			if rec.Code != http.StatusOK {
				t.Fatalf("%s: status %d", route, rec.Code)
			}
			if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
				t.Fatalf("%s: %v", route, err)
			}
		}
		if mode.failLater {
			answer(t, svc, get)
			time.Sleep(positionsCacheAge)
			prices.failing = true
		}
		answer(t, svc, get)
		// A table refresh may still be running.
		time.Sleep(time.Minute)
	})
}

// positionsRecord returns what the two pages and the day's snapshot answer for
// the scenario with fixed prices.
func positionsRecord(t *testing.T, scenario cashflowfake.Scenario, mode positionsMode) string {
	t.Helper()
	var positions, allocations, snapshot []map[string]any
	var portfolio map[string]any
	positionsServe(t, scenario, mode, func(t *testing.T, _ *services.Service, get func(string, any)) {
		positions = nil
		get("/positions", &positions)
	})
	positionsServe(t, scenario, mode, func(t *testing.T, _ *services.Service, get func(string, any)) {
		portfolio = nil
		get("/portfolio", &portfolio)
	})
	positionsServe(t, scenario, mode, func(t *testing.T, svc *services.Service, _ func(string, any)) {
		if err := svc.SnapshotPortfolio(context.Background()); err != nil {
			t.Fatalf("snapshot: %v", err)
		}
		snapshot = positionsSnapshot(t, svc)
	})

	for _, p := range positions {
		delete(p, "last_updated")
		delete(p, "quote_fetched_at")
	}
	for _, a := range mcpList(portfolio["allocations"]) {
		allocations = append(allocations, mcpObject(a))
	}
	delete(portfolio, "allocations")
	// The table has no order of its own; the pages' order is part of what they answer.
	slices.SortFunc(snapshot, func(a, b map[string]any) int {
		return strings.Compare(a["ticker"].(string), b["ticker"].(string))
	})

	var out bytes.Buffer
	out.WriteString("{\n    \"positions\": [")
	positionsWriteRows(t, &out, positions)
	out.WriteString("],\n    \"portfolio\": ")
	positionsWriteLine(t, &out, portfolio)
	out.WriteString(",\n    \"allocations\": [")
	positionsWriteRows(t, &out, allocations)
	out.WriteString("],\n    \"snapshot\": [")
	positionsWriteRows(t, &out, snapshot)
	out.WriteString("]\n  }")
	return out.String()
}

const positionsSnapshotSQL = `SELECT json_object('ticker', ticker, 'asset_type', asset_type, 'currency', currency,
		'quantity', quantity, 'avg_price', avg_price, 'last_price', last_price, 'cost_basis_brl', cost_basis_brl,
		'market_value_brl', market_value_brl, 'quote_status', quote_status)
	FROM position_snapshots WHERE snapshot_date = (SELECT MAX(snapshot_date) FROM position_snapshots)`

// positionsSnapshot reads the latest day's rows, without the day and capture time.
func positionsSnapshot(t *testing.T, svc *services.Service) []map[string]any {
	t.Helper()
	rows, err := svc.DB.Query(positionsSnapshotSQL)
	if err != nil {
		t.Fatalf("snapshot rows: %v", err)
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var text string
		var row map[string]any
		if err := rows.Scan(&text); err != nil {
			t.Fatalf("scan snapshot: %v", err)
		}
		if err := json.Unmarshal([]byte(text), &row); err != nil {
			t.Fatalf("decode snapshot: %v", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("snapshot rows: %v", err)
	}
	return out
}

// positionsWriteRows writes one row per line, in the order given.
func positionsWriteRows(t *testing.T, out *bytes.Buffer, rows []map[string]any) {
	t.Helper()
	for i, row := range rows {
		if i > 0 {
			out.WriteByte(',')
		}
		out.WriteString("\n      ")
		positionsWriteLine(t, out, row)
	}
}

// positionsWriteLine rounds numbers to six decimals: some processors fuse a
// multiply and a subtract, which moves the last bit of a float.
func positionsWriteLine(t *testing.T, out *bytes.Buffer, row map[string]any) {
	t.Helper()
	for key, v := range row {
		if f, ok := v.(float64); ok {
			row[key] = math.Round(f*1e6)/1e6 + 0
		}
	}
	line, err := json.Marshal(row)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	out.Write(line)
}

// The pages and the daily snapshot must keep answering as recorded, whatever
// the price services do.
func TestMCPPositionsBaseline(t *testing.T) {
	// Longer than a wait of 20 seconds, within the price timeout set above.
	const slow = 25 * time.Second
	cases := []positionsMode{
		{name: "healthy"},
		{name: "slow", delay: slow},
		{name: "failing", failing: true},
		{name: "slow_then_failing", delay: slow, failLater: true},
	}
	recorded := map[string]json.RawMessage{}
	if !*updatePositionsGolden {
		data, err := os.ReadFile(positionsGoldenPath)
		if err != nil {
			t.Fatalf("read the recorded results: %v", err)
		}
		if err := json.Unmarshal(data, &recorded); err != nil {
			t.Fatalf("decode the recorded results: %v", err)
		}
	}
	var written []string
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			got := positionsRecord(t, cashflowfake.ScenarioInvestments, tt)
			if *updatePositionsGolden {
				written = append(written, `  "`+tt.name+`": `+got)
				return
			}
			want := strings.Split(string(recorded[tt.name]), "\n")
			lines := strings.Split(got, "\n")
			for i := range max(len(want), len(lines)) {
				var w, g string
				if i < len(want) {
					w = want[i]
				}
				if i < len(lines) {
					g = lines[i]
				}
				if w != g {
					t.Fatalf("line %d differs\n got: %s\nwant: %s", i+1, g, w)
				}
			}
		})
	}
	if *updatePositionsGolden {
		if len(written) != len(cases) {
			t.Fatal("not every case ran; nothing written")
		}
		data := []byte("{\n" + strings.Join(written, ",\n") + "\n}\n")
		if err := os.MkdirAll(filepath.Dir(positionsGoldenPath), 0o755); err != nil {
			t.Fatalf("make testdata: %v", err)
		}
		if err := os.WriteFile(positionsGoldenPath, data, 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
}
