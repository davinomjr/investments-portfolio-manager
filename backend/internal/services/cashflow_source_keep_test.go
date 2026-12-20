package services

import (
	"context"
	"encoding/json"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake values only. Transactions go through testfixture for descriptions, and
// documents and ISPBs come from the shared fake constants.

const (
	keepSourceBankAccount = "acc-keep-bank"
	keepSourceCardAccount = "acc-keep-card"
	keepSourceStored      = "salary"
)

func keepSourceService(t *testing.T) *Service {
	t.Helper()
	svc := newTestService(t)
	for _, seed := range []struct{ id, accountType string }{
		{keepSourceBankAccount, "BANK"},
		{keepSourceCardAccount, "CREDIT"},
	} {
		if _, err := svc.DB.ExecContext(context.Background(),
			`INSERT INTO accounts(id, item_id, type, synced_at) VALUES(?, 'item-1', ?, '2026-12-01T00:00:00Z')`,
			seed.id, seed.accountType); err != nil {
			t.Fatalf("seed account %s: %v", seed.id, err)
		}
	}
	return svc
}

func keepSourceRaw(t *testing.T, id, txType string, payer, receiver map[string]any) json.RawMessage {
	t.Helper()
	description := testfixture.Description("keep " + id)
	payload := map[string]any{
		"id":             id,
		"date":           "2026-12-18T15:00:00Z",
		"description":    description,
		"descriptionRaw": description,
		"amount":         10,
		"currencyCode":   "BRL",
		"type":           txType,
		"status":         "POSTED",
		"paymentData": map[string]any{
			"paymentMethod": "PIX",
			"payer":         payer,
			"receiver":      receiver,
		},
	}
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal fake transaction %s: %v", id, err)
	}
	return data
}

// keepSourceSalaryRaw is an own CPF paid at the salary ISPB: "salary" under the full config.
func keepSourceSalaryRaw(t *testing.T, id string) json.RawMessage {
	t.Helper()
	return keepSourceRaw(t, id, "CREDIT",
		srcSyncParty("CPF", testOwnCPF, testSalaryISPB), srcSyncParty("CPF", testOtherCPF, testUnlistedISPB))
}

func keepSourceConfigIncomplete() config.CashflowConfig {
	cfg := testSourceConfig()
	cfg.SalaryISPBs = nil
	return cfg
}

func keepSourceUpsert(t *testing.T, svc *Service, accountID string, bank bool, cfg config.CashflowConfig, own map[string]struct{}, raws ...json.RawMessage) {
	t.Helper()
	if _, err := upsertPluggyTransactionsForAccount(context.Background(), svc.DB, accountID, bank, raws, own, cfg, txMappingRunAt); err != nil {
		t.Fatalf("upsert: %v", err)
	}
}

func keepSourceRead(t *testing.T, svc *Service, id string) (sourceClass string, ownTransfer int) {
	t.Helper()
	if err := svc.DB.QueryRowContext(context.Background(),
		`SELECT source_class, own_transfer FROM transactions WHERE id = ?`, id).Scan(&sourceClass, &ownTransfer); err != nil {
		t.Fatalf("read %s: %v", id, err)
	}
	return sourceClass, ownTransfer
}

func keepSourceExpect(t *testing.T, svc *Service, id, wantSource string) {
	t.Helper()
	got, _ := keepSourceRead(t, svc, id)
	if got != wantSource {
		t.Errorf("stored source_class for %s = %q, want %q", id, got, wantSource)
	}
}

func TestKeepSourceIncompleteConfigKeepsStoredClass(t *testing.T) {
	svc := keepSourceService(t)
	stored := keepSourceSalaryRaw(t, "keep-a-stored")
	keepSourceUpsert(t, svc, keepSourceBankAccount, true, testSourceConfig(), testOwnSet, stored)
	keepSourceExpect(t, svc, "keep-a-stored", keepSourceStored)

	keepSourceUpsert(t, svc, keepSourceBankAccount, true, keepSourceConfigIncomplete(), testOwnSet, stored)
	keepSourceExpect(t, svc, "keep-a-stored", keepSourceStored)

	keepSourceUpsert(t, svc, keepSourceBankAccount, true, keepSourceConfigIncomplete(), testOwnSet,
		keepSourceSalaryRaw(t, "keep-a-new"))
	keepSourceExpect(t, svc, "keep-a-new", "")
}

func TestKeepSourceEmptyOwnSetKeepsStoredClass(t *testing.T) {
	svc := keepSourceService(t)
	stored := keepSourceSalaryRaw(t, "keep-b-stored")
	keepSourceUpsert(t, svc, keepSourceBankAccount, true, testSourceConfig(), testOwnSet, stored)
	keepSourceExpect(t, svc, "keep-b-stored", keepSourceStored)

	emptyOwn := map[string]struct{}{}
	keepSourceUpsert(t, svc, keepSourceBankAccount, true, testSourceConfig(), emptyOwn, stored)
	keepSourceExpect(t, svc, "keep-b-stored", keepSourceStored)

	keepSourceUpsert(t, svc, keepSourceBankAccount, true, testSourceConfig(), emptyOwn,
		keepSourceSalaryRaw(t, "keep-b-new"))
	keepSourceExpect(t, svc, "keep-b-new", "")
}

func TestKeepSourceCompleteConfigRecomputesStoredClass(t *testing.T) {
	tests := []struct {
		name      string
		recompute json.RawMessage
		want      string
	}{
		{
			name: "replaced by own_elsewhere",
			recompute: keepSourceRaw(t, "keep-c-1", "CREDIT",
				srcSyncParty("CPF", testOwnCPF, testUnlistedISPB), srcSyncParty("CPF", testOtherCPF, testUnlistedISPB)),
			want: "own_elsewhere",
		},
		{
			name: "replaced by empty when nothing matches",
			recompute: keepSourceRaw(t, "keep-c-1", "CREDIT",
				srcSyncParty("CPF", testOtherCPF, testSalaryISPB), srcSyncParty("CPF", testOtherCPF, testUnlistedISPB)),
			want: "",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := keepSourceService(t)
			keepSourceUpsert(t, svc, keepSourceBankAccount, true, testSourceConfig(), testOwnSet, keepSourceSalaryRaw(t, "keep-c-1"))
			keepSourceExpect(t, svc, "keep-c-1", keepSourceStored)

			keepSourceUpsert(t, svc, keepSourceBankAccount, true, testSourceConfig(), testOwnSet, tc.recompute)
			keepSourceExpect(t, svc, "keep-c-1", tc.want)
		})
	}
}

func TestKeepSourceCardRowsAlwaysEndEmpty(t *testing.T) {
	svc := keepSourceService(t)
	id := "keep-d-card"
	keepSourceUpsert(t, svc, keepSourceCardAccount, false, testSourceConfig(), testOwnSet, keepSourceSalaryRaw(t, id))
	if _, err := svc.DB.ExecContext(context.Background(),
		`UPDATE transactions SET source_class = ? WHERE id = ?`, keepSourceStored, id); err != nil {
		t.Fatalf("seed stored class: %v", err)
	}

	keepSourceUpsert(t, svc, keepSourceCardAccount, false, keepSourceConfigIncomplete(), testOwnSet, keepSourceSalaryRaw(t, id))
	keepSourceExpect(t, svc, id, "")

	keepSourceUpsert(t, svc, keepSourceCardAccount, false, testSourceConfig(), testOwnSet, keepSourceSalaryRaw(t, "keep-d-new"))
	keepSourceExpect(t, svc, "keep-d-new", "")

	t.Run("empty own set still ends empty", func(t *testing.T) {
		svc := keepSourceService(t)
		id := "keep-d-empty-own"
		keepSourceUpsert(t, svc, keepSourceCardAccount, false, testSourceConfig(), testOwnSet, keepSourceSalaryRaw(t, id))
		if _, err := svc.DB.ExecContext(context.Background(),
			`UPDATE transactions SET source_class = ? WHERE id = ?`, keepSourceStored, id); err != nil {
			t.Fatalf("seed stored class: %v", err)
		}
		keepSourceUpsert(t, svc, keepSourceCardAccount, false, testSourceConfig(), map[string]struct{}{}, keepSourceSalaryRaw(t, id))
		keepSourceExpect(t, svc, id, "")
	})
}

func TestKeepSourceOwnTransferIsIndependentOfSourceFlag(t *testing.T) {
	ownPayer := keepSourceRaw(t, "keep-e-own", "CREDIT",
		srcSyncParty("CPF", testOwnCPF, testUnlistedISPB), srcSyncParty("CPF", testOtherCPF, testUnlistedISPB))
	otherPayer := keepSourceRaw(t, "keep-e-own", "CREDIT",
		srcSyncParty("CPF", testOtherCPF, testUnlistedISPB), srcSyncParty("CPF", testOtherCPF, testUnlistedISPB))

	t.Run("non-empty own set updates own_transfer under incomplete config", func(t *testing.T) {
		svc := keepSourceService(t)
		keepSourceUpsert(t, svc, keepSourceBankAccount, true, testSourceConfig(), testOwnSet, ownPayer)
		if _, own := keepSourceRead(t, svc, "keep-e-own"); own != 1 {
			t.Fatalf("own_transfer = %d, want 1", own)
		}
		keepSourceUpsert(t, svc, keepSourceBankAccount, true, keepSourceConfigIncomplete(), testOwnSet, otherPayer)
		source, own := keepSourceRead(t, svc, "keep-e-own")
		if own != 0 {
			t.Errorf("own_transfer = %d, want 0", own)
		}
		if source != "own_elsewhere" {
			t.Errorf("source_class = %q, want kept %q", source, "own_elsewhere")
		}
	})

	t.Run("empty own set keeps own_transfer under incomplete config", func(t *testing.T) {
		svc := keepSourceService(t)
		keepSourceUpsert(t, svc, keepSourceBankAccount, true, testSourceConfig(), testOwnSet, ownPayer)
		if _, own := keepSourceRead(t, svc, "keep-e-own"); own != 1 {
			t.Fatalf("own_transfer = %d, want 1", own)
		}
		keepSourceUpsert(t, svc, keepSourceBankAccount, true, keepSourceConfigIncomplete(), map[string]struct{}{}, otherPayer)
		source, own := keepSourceRead(t, svc, "keep-e-own")
		if own != 1 {
			t.Errorf("own_transfer = %d, want kept 1", own)
		}
		if source != "own_elsewhere" {
			t.Errorf("source_class = %q, want kept %q", source, "own_elsewhere")
		}
	})
}
