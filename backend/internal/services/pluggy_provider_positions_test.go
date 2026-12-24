package services

import (
	"context"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

// The positions sync skips the provider item even when its health check would fail, so the other item's
// positions still import.
func TestPositionsSyncSkipsUnreachableProviderItem(t *testing.T) {
	srv := newPluggyServer(t, "UPDATED")
	svc := newTestServiceWithConfig(t, config.Config{
		DefaultUserID:      1,
		PluggyClientID:     "id",
		PluggyClientSecret: "secret",
		PluggyItemIDs:      []string{"item-p", "item-1"},
		PluggyBaseURL:      srv.URL,
		Cashflow:           config.CashflowConfig{ProviderItemID: "item-p"},
	})
	got, err := svc.fetchPluggyInvestments(context.Background())
	if err != nil {
		t.Fatalf("positions with the provider item unreachable: %v", err)
	}
	if len(got) == 0 {
		t.Errorf("no positions from the other item")
	}
}
