package cashflowfake

import (
	"context"
	"path/filepath"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/services"
)

const (
	shapeCatBad       = "Shopping"
	shapeCatGood      = "Leisure"
	shapeFlagNone     = ""
	shapeFlagBad      = "bad"
	shapeFlagGood     = "good"
	shapeMinBadPct    = 30.0
	shapeMaxGoodPct   = -15.0
	shapeStatusOpen   = "open"
	shapeStatusClosed = "closed"
)

func shapeSummary(t *testing.T) models.CashflowSummary {
	t.Helper()
	path := filepath.Join(t.TempDir(), testDBFile)
	res := testBuild(t, path, testToday())
	cashflow, err := config.LoadCashflowFrom(envGetter(res.Env))
	if err != nil {
		t.Fatalf("load cashflow env: %v", err)
	}
	database, err := db.OpenSQLite(path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	cfg := config.Config{DefaultUserID: 1, PluggyItemIDs: buildConfig().PluggyItemIDs, Cashflow: cashflow}
	summary, err := services.New(database, cfg).CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("cashflow summary: %v", err)
	}
	return summary
}

func shapeCategory(t *testing.T, s models.CashflowSummary, name string) models.CashflowCategoryTrend {
	t.Helper()
	for _, c := range s.Categories.Categories {
		if c.Category == name {
			return c
		}
	}
	t.Fatalf("category %q missing from the summary", name)
	return models.CashflowCategoryTrend{}
}

func shapePct(t *testing.T, d models.CashflowDelta) float64 {
	t.Helper()
	if d.Pct == nil {
		t.Fatalf("flag %q has no pct", d.Flag)
	}
	return *d.Pct
}

func TestBaseDatasetCategoryShape(t *testing.T) {
	s := shapeSummary(t)

	bad := shapeCategory(t, s, shapeCatBad).LastMonthDelta
	if bad.Flag != shapeFlagBad || shapePct(t, bad) < shapeMinBadPct {
		t.Errorf("%s last month = flag %q pct %v, want bad and at least %v", shapeCatBad, bad.Flag, shapePct(t, bad), shapeMinBadPct)
	}

	good := shapeCategory(t, s, shapeCatGood).LastMonthDelta
	if good.Flag != shapeFlagGood || shapePct(t, good) > shapeMaxGoodPct {
		t.Errorf("%s last month = flag %q pct %v, want good and at most %v", shapeCatGood, good.Flag, shapePct(t, good), shapeMaxGoodPct)
	}

	uncoloured := false
	for _, c := range s.Categories.Categories {
		if c.LastMonthDelta.Flag == shapeFlagNone {
			uncoloured = true
		}
	}
	if !uncoloured {
		t.Errorf("no category has flag none in the last month")
	}
}

func TestBaseDatasetBillStates(t *testing.T) {
	s := shapeSummary(t)

	var matched, mismatched, open, nullTotal bool
	for _, b := range s.Bills {
		switch {
		case b.Status == shapeStatusOpen:
			open = true
		case b.Status == shapeStatusClosed && b.TotalCents == nil && b.Matches == nil && b.DiffCents == nil:
			nullTotal = true
		case b.Status == shapeStatusClosed && b.Matches != nil && *b.Matches:
			matched = true
		case b.Status == shapeStatusClosed && b.Matches != nil && !*b.Matches && b.DiffCents != nil:
			mismatched = true
		}
	}
	for name, ok := range map[string]bool{
		"matched closed bill":         matched,
		"mismatched closed bill":      mismatched,
		"open bill":                   open,
		"closed bill with null total": nullTotal,
	} {
		if !ok {
			t.Errorf("base dataset has no %s", name)
		}
	}
}
