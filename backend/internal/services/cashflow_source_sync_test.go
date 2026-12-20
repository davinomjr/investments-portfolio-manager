package services

import (
	"context"
	"encoding/json"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake values only. Documents and ISPBs come from the shared fake constants.
// Transactions are built as maps so every description goes through testfixture.

// srcSyncParty builds one paymentData party. A nil ispb leaves routingNumberISPB out.
func srcSyncParty(docType, doc string, ispb any) map[string]any {
	party := map[string]any{
		"documentNumber": map[string]any{"type": docType, "value": doc},
	}
	if ispb != nil {
		party["routingNumberISPB"] = ispb
	}
	return party
}

func srcSyncRaw(t *testing.T, id, txType string, amount float64, payer, receiver map[string]any) json.RawMessage {
	t.Helper()
	description := testfixture.Description("pix " + id)
	payload := map[string]any{
		"id":             id,
		"date":           "2026-12-18T15:00:00Z",
		"description":    description,
		"descriptionRaw": description,
		"amount":         amount,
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

type srcSyncCase struct {
	name     string
	txType   string
	payer    map[string]any
	receiver map[string]any
	want     string
}

func srcSyncCases() []srcSyncCase {
	otherReceiver := srcSyncParty("CPF", testOtherCPF, testUnlistedISPB)
	return []srcSyncCase{
		{
			name:     "salary credit from own cpf at salary ispb",
			txType:   "CREDIT",
			payer:    srcSyncParty("CPF", testOwnCPF, testSalaryISPB),
			receiver: otherReceiver,
			want:     "salary",
		},
		{
			name:     "provider company payer",
			txType:   "CREDIT",
			payer:    srcSyncParty("CNPJ", fakeCompanyFormatted, testUnlistedISPB),
			receiver: otherReceiver,
			want:     "rsu",
		},
		{
			name:     "own cpf at provider ispb",
			txType:   "CREDIT",
			payer:    srcSyncParty("CPF", testOwnCPF, testProviderISPB),
			receiver: otherReceiver,
			want:     "rsu",
		},
		{
			name:     "own cpf at marketplace ispb",
			txType:   "CREDIT",
			payer:    srcSyncParty("CPF", testOwnCPF, testMarketISPB),
			receiver: otherReceiver,
			want:     "other_income",
		},
		{
			name:     "own cpf at connected ispb",
			txType:   "CREDIT",
			payer:    srcSyncParty("CPF", testOwnCPF, testConnectedISPB),
			receiver: otherReceiver,
			want:     "own_connected",
		},
		{
			name:     "own cpf at unlisted ispb",
			txType:   "CREDIT",
			payer:    srcSyncParty("CPF", testOwnCPF, testUnlistedISPB),
			receiver: otherReceiver,
			want:     "own_elsewhere",
		},
		{
			name:     "payload without routingNumberISPB",
			txType:   "CREDIT",
			payer:    srcSyncParty("CPF", testOwnCPF, nil),
			receiver: otherReceiver,
			want:     "",
		},
		{
			name:     "ispb sent as a json number",
			txType:   "CREDIT",
			payer:    srcSyncParty("CPF", testOwnCPF, json.Number(testSalaryISPB)),
			receiver: otherReceiver,
			want:     "salary",
		},
		{
			name:     "third party cpf at salary ispb",
			txType:   "CREDIT",
			payer:    srcSyncParty("CPF", testOtherCPF, testSalaryISPB),
			receiver: otherReceiver,
			want:     "",
		},
		{
			name:     "debit to own cpf at connected ispb",
			txType:   "DEBIT",
			payer:    srcSyncParty("CPF", testOtherCPF, testUnlistedISPB),
			receiver: srcSyncParty("CPF", testOwnCPF, testConnectedISPB),
			want:     "own_connected",
		},
		{
			name:     "debit to own cpf at salary ispb is not income",
			txType:   "DEBIT",
			payer:    srcSyncParty("CPF", testOtherCPF, testUnlistedISPB),
			receiver: srcSyncParty("CPF", testOwnCPF, testSalaryISPB),
			want:     "own_elsewhere",
		},
	}
}

func TestSourceSyncMapsClassForBankAccounts(t *testing.T) {
	cfg := testSourceConfig()
	for _, tc := range srcSyncCases() {
		t.Run(tc.name, func(t *testing.T) {
			raw := srcSyncRaw(t, "src-bank", tc.txType, -10, tc.payer, tc.receiver)
			row, ok, err := mapPluggyTransactionForAccount(raw, "acc-1", true, testOwnSet, cfg, txMappingRunAt)
			if err != nil {
				t.Fatalf("map: %v", err)
			}
			if !ok {
				t.Fatal("map skipped a transaction with an id")
			}
			if row.SourceClass != tc.want {
				t.Errorf("source class = %q, want %q", row.SourceClass, tc.want)
			}
		})
	}
}

func TestSourceSyncCardAccountsNeverClassify(t *testing.T) {
	cfg := testSourceConfig()
	for _, tc := range srcSyncCases() {
		t.Run(tc.name, func(t *testing.T) {
			raw := srcSyncRaw(t, "src-card", tc.txType, -10, tc.payer, tc.receiver)
			row, ok, err := mapPluggyTransactionForAccount(raw, "acc-1", false, testOwnSet, cfg, txMappingRunAt)
			if err != nil {
				t.Fatalf("map: %v", err)
			}
			if !ok {
				t.Fatal("map skipped a transaction with an id")
			}
			if row.SourceClass != "" {
				t.Errorf("card source class = %q, want empty", row.SourceClass)
			}
		})
	}
}

func TestSourceSyncZeroConfigForAccount(t *testing.T) {
	tests := []struct {
		name  string
		payer map[string]any
		want  string
	}{
		{
			name:  "own cpf still classifies as own_elsewhere without lists",
			payer: srcSyncParty("CPF", testOwnCPF, testSalaryISPB),
			want:  "own_elsewhere",
		},
		{
			name:  "company payer is not rsu without provider ids",
			payer: srcSyncParty("CNPJ", fakeCompanyFormatted, testProviderISPB),
			want:  "",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			raw := srcSyncRaw(t, "src-zero", "CREDIT", 10, tc.payer, srcSyncParty("CPF", testOtherCPF, testUnlistedISPB))
			row, ok, err := mapPluggyTransactionForAccount(raw, "acc-1", true, testOwnSet, config.CashflowConfig{}, txMappingRunAt)
			if err != nil || !ok {
				t.Fatalf("map: ok=%v err=%v", ok, err)
			}
			if row.SourceClass != tc.want {
				t.Errorf("source class = %q, want %q", row.SourceClass, tc.want)
			}
		})
	}
}

func TestSourceSyncLegacyMapPluggyTransactionStaysCardShaped(t *testing.T) {
	raw := srcSyncRaw(t, "src-legacy", "CREDIT", 10,
		srcSyncParty("CPF", testOwnCPF, testSalaryISPB), srcSyncParty("CPF", testOtherCPF, testUnlistedISPB))
	row, ok, err := mapPluggyTransaction(raw, "acc-1", testOwnSet, txMappingRunAt)
	if err != nil || !ok {
		t.Fatalf("map: ok=%v err=%v", ok, err)
	}
	if row.SourceClass != "" {
		t.Errorf("legacy mapping source class = %q, want empty", row.SourceClass)
	}
}

func TestSourceSyncUpsertForAccountStoresClassForBankOnly(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	for _, seed := range []struct{ id, accountType string }{
		{"acc-src-bank", "BANK"},
		{"acc-src-card", "CREDIT"},
	} {
		if _, err := svc.DB.ExecContext(ctx,
			`INSERT INTO accounts(id, item_id, type, synced_at) VALUES(?, 'item-1', ?, '2026-12-01T00:00:00Z')`,
			seed.id, seed.accountType); err != nil {
			t.Fatalf("seed account %s: %v", seed.id, err)
		}
	}

	cfg := testSourceConfig()
	salary := srcSyncRaw(t, "src-db-bank", "CREDIT", 100,
		srcSyncParty("CPF", testOwnCPF, testSalaryISPB), srcSyncParty("CPF", testOtherCPF, testUnlistedISPB))
	cardSame := srcSyncRaw(t, "src-db-card", "CREDIT", 100,
		srcSyncParty("CPF", testOwnCPF, testSalaryISPB), srcSyncParty("CPF", testOtherCPF, testUnlistedISPB))

	if _, err := upsertPluggyTransactionsForAccount(ctx, svc.DB, "acc-src-bank", true, []json.RawMessage{salary}, testOwnSet, cfg, txMappingRunAt); err != nil {
		t.Fatalf("bank upsert: %v", err)
	}
	if _, err := upsertPluggyTransactionsForAccount(ctx, svc.DB, "acc-src-card", false, []json.RawMessage{cardSame}, testOwnSet, cfg, txMappingRunAt); err != nil {
		t.Fatalf("card upsert: %v", err)
	}
	assertSourceClass(t, svc, "src-db-bank", "salary")
	assertSourceClass(t, svc, "src-db-card", "")

	// A rerun that sees the payer at an unlisted ispb must update the stored class.
	moved := srcSyncRaw(t, "src-db-bank", "CREDIT", 100,
		srcSyncParty("CPF", testOwnCPF, testUnlistedISPB), srcSyncParty("CPF", testOtherCPF, testUnlistedISPB))
	if _, err := upsertPluggyTransactionsForAccount(ctx, svc.DB, "acc-src-bank", true, []json.RawMessage{moved}, testOwnSet, cfg, txMappingRunAt); err != nil {
		t.Fatalf("bank rerun upsert: %v", err)
	}
	assertSourceClass(t, svc, "src-db-bank", "own_elsewhere")
}

func assertSourceClass(t *testing.T, svc *Service, id, want string) {
	t.Helper()
	var got string
	if err := svc.DB.QueryRowContext(context.Background(), `SELECT source_class FROM transactions WHERE id = ?`, id).Scan(&got); err != nil {
		t.Fatalf("read source_class for %s: %v", id, err)
	}
	if got != want {
		t.Errorf("stored source_class for %s = %q, want %q", id, got, want)
	}
}
