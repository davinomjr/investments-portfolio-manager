package services

import (
	"context"
	"encoding/json"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

const pluggyTxUpdatedItem = "fake-item-tx-updated"

func TestPluggyTransactionsUpdated(t *testing.T) {
	cases := []struct {
		name    string
		payload string
		want    bool
	}{
		{"updated and success", `{"status":"UPDATED","executionStatus":"SUCCESS"}`, true},
		{"partial with transactions updated", `{"status":"UPDATED","executionStatus":"PARTIAL_SUCCESS","statusDetail":{"accounts":{"isUpdated":false},"transactions":{"isUpdated":true}}}`, true},
		{"partial with transactions failed", `{"status":"UPDATED","executionStatus":"PARTIAL_SUCCESS","statusDetail":{"accounts":{"isUpdated":true},"transactions":{"isUpdated":false}}}`, false},
		{"partial without transactions detail", `{"status":"UPDATED","executionStatus":"PARTIAL_SUCCESS","statusDetail":{"accounts":{"isUpdated":true}}}`, false},
		{"partial without any detail", `{"status":"UPDATED","executionStatus":"PARTIAL_SUCCESS"}`, false},
		{"still updating", `{"status":"UPDATING","executionStatus":"TRANSACTIONS_IN_PROGRESS"}`, false},
		{"outdated after success", `{"status":"OUTDATED","executionStatus":"SUCCESS"}`, false},
		{"unknown execution", `{"status":"UPDATED","executionStatus":"ERROR"}`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var item pluggyItemPayload
			if err := json.Unmarshal([]byte(c.payload), &item); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if got := pluggyTransactionsUpdated(item); got != c.want {
				t.Fatalf("pluggyTransactionsUpdated = %v, want %v", got, c.want)
			}
		})
	}
}

// The stored flag is written with the item health row, and a fetch of the provider item counts as complete only
// when that flag and the health are both good.
func TestProviderFetchMarksCompleteReadsTransactionsUpdated(t *testing.T) {
	svc := newTestServiceWithConfig(t, config.Config{
		DefaultUserID: 1,
		PluggyItemIDs: []string{pluggyTxUpdatedItem},
		Cashflow:      config.CashflowConfig{ProviderItemID: pluggyTxUpdatedItem},
	})
	ctx := context.Background()
	partialFailed := `{"status":"UPDATED","executionStatus":"PARTIAL_SUCCESS","statusDetail":{"transactions":{"isUpdated":false}}}`
	var failed pluggyItemPayload
	if err := json.Unmarshal([]byte(partialFailed), &failed); err != nil {
		t.Fatal(err)
	}
	if err := svc.upsertPluggyItemHealth(ctx, pluggyTxUpdatedItem, failed, "", "2026-12-20T00:00:00Z"); err != nil {
		t.Fatalf("store partial: %v", err)
	}
	if complete, err := svc.providerFetchMarksComplete(ctx, pluggyTxUpdatedItem); err != nil || complete {
		t.Fatalf("partial run with transactions failed: complete=%v err=%v, want not complete", complete, err)
	}

	success := pluggyItemPayload{Status: "UPDATED", ExecutionStatus: "SUCCESS"}
	if err := svc.upsertPluggyItemHealth(ctx, pluggyTxUpdatedItem, success, "", "2026-12-21T00:00:00Z"); err != nil {
		t.Fatalf("store success: %v", err)
	}
	if complete, err := svc.providerFetchMarksComplete(ctx, pluggyTxUpdatedItem); err != nil || !complete {
		t.Fatalf("successful run: complete=%v err=%v, want complete", complete, err)
	}
}
