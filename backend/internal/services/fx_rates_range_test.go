package services

import (
	"context"
	"errors"
	"testing"
)

// A backwards reply that stops before the last covered day stores nothing: the days it lacks would be
// marked covered and their rates never fetched again.
func TestFxStoreRefusesShortBackwardsReply(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	if err := s.storeFxRates(ctx, "USD", "2026-12-10", []fxRate{{Date: "2026-12-10", Buy: "5.1"}, {Date: "2026-12-20", Buy: "5.2"}}); err != nil {
		t.Fatalf("first store: %v", err)
	}
	err := s.storeFxRates(ctx, "USD", "2026-12-01", []fxRate{{Date: "2026-12-01", Buy: "5.0"}, {Date: "2026-12-05", Buy: "5.05"}})
	if !errors.Is(err, errFxIncomplete) {
		t.Fatalf("short backwards reply: err = %v, want errFxIncomplete", err)
	}
	cov, ok, err := readFxCoverage(ctx, s.DB, "USD")
	if err != nil || !ok || cov.FirstDay != "2026-12-10" || cov.LastDay != "2026-12-20" {
		t.Fatalf("coverage = %+v (ok %v, err %v), want 2026-12-10 to 2026-12-20 unchanged", cov, ok, err)
	}
	if _, found, err := fxRateFor(ctx, s.DB, "USD", "2026-12-05"); err != nil || found {
		t.Fatalf("rate of 2026-12-05 found %v (err %v); a refused reply must store nothing", found, err)
	}
}

// A day inside the covered range is never inserted later, so a final rate cannot move.
func TestFxStoreNeverInsertsInsideCoveredRange(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	if err := s.storeFxRates(ctx, "USD", "2026-12-21", []fxRate{{Date: "2026-12-21", Buy: "5.21"}, {Date: "2026-12-23", Buy: "5.23"}}); err != nil {
		t.Fatalf("first store: %v", err)
	}
	if err := s.storeFxRates(ctx, "USD", "2026-12-20", []fxRate{{Date: "2026-12-20", Buy: "5.20"}, {Date: "2026-12-22", Buy: "5.99"}, {Date: "2026-12-23", Buy: "5.99"}}); err != nil {
		t.Fatalf("backwards store: %v", err)
	}
	lookup, found, err := fxRateFor(context.Background(), s.DB, "USD", "2026-12-22")
	if err != nil || !found {
		t.Fatalf("lookup: found %v err %v", found, err)
	}
	if lookup.Buy != "5.21" || lookup.Date != "2026-12-21" || !lookup.Final {
		t.Fatalf("lookup of 2026-12-22 = %+v, want 5.21 of 2026-12-21 final", lookup)
	}
}
