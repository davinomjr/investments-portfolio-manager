package services

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
)

// providerFigures returns the summary without its warnings and sync status, as JSON data. Those two carry the
// held-out notice and the item list, which are expected to differ; every figure must not.
func providerFigures(t *testing.T, svc *Service) map[string]any {
	t.Helper()
	summary, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	raw, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	var figures map[string]any
	if err := json.Unmarshal(raw, &figures); err != nil {
		t.Fatal(err)
	}
	delete(figures, "warnings")
	delete(figures, "status")
	return figures
}

// A listed provider item whose accounts are all BRL is held out whole: every figure equals the figures with that item
// not listed. The conservation check also runs on the same data, so a conservation that does not exclude it fails here.
func TestProviderHeldWholeLeavesFiguresAsUnlisted(t *testing.T) {
	held := goldSetUpWith(t, false)
	held.Config.Cashflow.ProviderItemID = goldItemCard
	heldFigures := providerFigures(t, held)

	unlisted := goldSetUpWith(t, false)
	unlisted.Config.PluggyItemIDs = []string{goldItemBank}
	unlistedFigures := providerFigures(t, unlisted)

	if !reflect.DeepEqual(heldFigures, unlistedFigures) {
		t.Errorf("figures with the provider item held out differ from figures with it not listed")
	}
}
