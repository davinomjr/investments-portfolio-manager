package cashflowfake

import (
	"context"
	"database/sql"
	"math"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/db"
)

func investmentsDB(t *testing.T) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), testDBFile)
	testBuild(t, path, testToday())
	database, err := db.OpenSQLite(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := Apply(context.Background(), database, ScenarioInvestments, time.Now()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	return database
}

func investmentsStrings(t *testing.T, database *sql.DB, query string) []string {
	t.Helper()
	rows, err := database.Query(query)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	return out
}

func TestInvestmentsScenarioCases(t *testing.T) {
	database := investmentsDB(t)
	tests := []struct {
		name, query string
		want        []string
	}{
		{"asset types", `SELECT DISTINCT a.asset_type FROM positions p JOIN assets a ON a.id = p.asset_id ORDER BY 1`,
			[]string{"bdr", "etf", "etf_or_fii", "fii", "fixed_income", "fund", "government_bond", "international_bond", "international_cash",
				"international_etf", "international_future", "international_option", "international_stock", "international_warrant", "other", "stock"}},
		{"positions written before their import started", `SELECT a.ticker FROM positions p JOIN assets a ON a.id = p.asset_id
			JOIN import_jobs j ON j.source = p.source AND j.status = 'completed' WHERE p.last_updated < j.created_at ORDER BY 1`, nil},
		{"completed imports", `SELECT source FROM import_jobs WHERE source IN ('pluggy','ibkr') AND status = 'completed' ORDER BY 1`, []string{"ibkr", "pluggy"}},
		{"typed averages", `SELECT a.ticker FROM positions p JOIN assets a ON a.id = p.asset_id WHERE p.avg_price_manual IS NOT NULL ORDER BY 1`, []string{"FAKE11", "FAKT4"}},
		{"no stored price", `SELECT a.ticker FROM positions p JOIN assets a ON a.id = p.asset_id LEFT JOIN asset_quotes q ON q.asset_id = a.id WHERE q.asset_id IS NULL ORDER BY 1`, []string{"FAKN3", "FKBOND"}},
		{"no original amount", `SELECT id FROM fixed_income_lots WHERE amount_original IS NULL`, []string{"fake-lot-no-original"}},
		{"empty status", `SELECT id FROM fixed_income_lots WHERE status = ''`, []string{"fake-lot-lci-empty-status"}},
		{"unconfigured connection", `SELECT id FROM fixed_income_lots WHERE item_id = 'fake-item-unlinked'`, []string{"fake-lot-cdb-unlinked"}},
		{"skipped connection", `SELECT id FROM fixed_income_lots WHERE item_id = 'fake-item-provider'`, []string{"fake-lot-cdb-skipped"}},
		{"older than the latest import, still active", `SELECT id FROM fixed_income_lots WHERE status = 'ACTIVE' AND synced_at < (SELECT created_at FROM import_jobs WHERE source = 'pluggy')`,
			[]string{"fake-lot-cdb-finished"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := investmentsStrings(t, database, tt.query); !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// Every fixed income and Tesouro position's lots add up to its cost, except the
// two made not to. Lots the latest import did not read are left out.
func TestInvestmentsScenarioLotsAddUp(t *testing.T) {
	database := investmentsDB(t)
	rows, err := database.Query(`SELECT a.ticker, p.quantity * p.avg_price,
			COALESCE((SELECT SUM(l.amount_original) FROM fixed_income_lots l WHERE l.position_ticker = a.ticker
				AND l.item_id IN ('fake-item-bank','fake-item-card')
				AND l.synced_at >= (SELECT created_at FROM import_jobs WHERE source = 'pluggy')), 0)
		FROM positions p JOIN assets a ON a.id = p.asset_id
		WHERE a.asset_type IN ('fixed_income','government_bond') ORDER BY 1`)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	defer func() { _ = rows.Close() }()
	gaps := map[string]float64{"CDBFAKEMIXED": 500, "CDBFAKENOORIGINAL": 2100}
	seen := 0
	for rows.Next() {
		var ticker string
		var cost, lots float64
		if err := rows.Scan(&ticker, &cost, &lots); err != nil {
			t.Fatalf("scan: %v", err)
		}
		seen++
		if math.Abs(cost-lots-gaps[ticker]) > 0.01 {
			t.Errorf("%s: cost %v, lots %v, want a gap of %v", ticker, cost, lots, gaps[ticker])
		}
	}
	if err := rows.Err(); err != nil || seen != 5 {
		t.Fatalf("read %d positions, want 5 (%v)", seen, err)
	}
}

func TestInvestmentsScenarioProviderSettings(t *testing.T) {
	if got, err := ParseScenario("investments"); err != nil || got != ScenarioInvestments {
		t.Fatalf("ParseScenario = %q, %v", got, err)
	}
	if env := ProviderEnv(ScenarioInvestments); len(env) != 4 {
		t.Fatalf("ProviderEnv has %d settings, want 4", len(env))
	}
}
