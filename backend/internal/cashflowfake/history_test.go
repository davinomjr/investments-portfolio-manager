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

func TestMCPHistoryScenarioData(t *testing.T) {
	ctx := context.Background()
	today, err := ParseToday("")
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	path := filepath.Join(t.TempDir(), "history.db")
	if _, err := Build(ctx, Options{DBPath: path, Today: today}); err != nil {
		t.Fatalf("build: %v", err)
	}
	database, err := db.OpenSQLite(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer database.Close()
	if err := Apply(ctx, database, ScenarioHistory, today); err != nil {
		t.Fatalf("apply: %v", err)
	}
	list, err := services.New(database, config.Config{DefaultUserID: 1}).HistoryList(ctx, models.HistoryQuery{})
	if err != nil {
		t.Fatalf("history: %v", err)
	}

	severalTypes := 0
	for _, p := range list.Points {
		if len(p.ByAssetType) > 2 {
			severalTypes++
		}
	}
	if severalTypes != olderSnapshotMonths {
		t.Errorf("%d points of several types, want %d", severalTypes, olderSnapshotMonths)
	}
	priced := map[string]bool{}
	for _, r := range list.Removed {
		priced[r.Ticker] = r.ValueBRL != nil
	}
	want := []struct {
		ticker string
		priced bool
	}{{removedTicker, false}, {fakeLiquidityTicker, true}}
	for _, tt := range want {
		if got, listed := priced[tt.ticker]; !listed || got != tt.priced {
			t.Errorf("%s: listed %v, has a value %v, want %v", tt.ticker, listed, got, tt.priced)
		}
	}
	if len(priced) != len(want) {
		t.Errorf("removed = %v", priced)
	}
}
