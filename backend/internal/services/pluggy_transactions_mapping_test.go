package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Fake data only: the documents below are 111.111.111-11, 222.222.222-22
// and third parties 333.333.333-33 / 444.444.444-44.

const txMappingRunAt = "2026-12-18T12:00:00Z"

type storedPluggyTransaction struct {
	AccountID             string
	Date                  string
	PurchaseDate          string
	BillPostDate          string
	BillForecastMonth     string
	Description           string
	DescriptionRaw        string
	Amount                float64
	AmountAccountCurrency sql.NullFloat64
	Currency              string
	Type                  string
	Status                string
	PluggyCategory        string
	PluggyCategoryID      string
	InstallmentNumber     sql.NullInt64
	TotalInstallments     sql.NullInt64
	BillID                string
	OwnTransfer           int
	PaymentMethod         string
	PayeeMCC              string
	OperationType         string
	UpdatedAt             sql.NullString
	SyncedAt              string
}

func loadStoredTransaction(t *testing.T, svc *Service, id string) storedPluggyTransaction {
	t.Helper()
	var row storedPluggyTransaction
	err := svc.DB.QueryRowContext(context.Background(), `
		SELECT account_id, date, purchase_date, bill_post_date,
			bill_forecast_month, description, description_raw, amount,
			amount_account_currency, currency, type, status,
			pluggy_category, pluggy_category_id, installment_number,
			total_installments, bill_id, own_transfer, payment_method,
			payee_mcc, operation_type, updated_at, synced_at
		FROM transactions WHERE id=?`, id).
		Scan(&row.AccountID, &row.Date, &row.PurchaseDate, &row.BillPostDate,
			&row.BillForecastMonth, &row.Description, &row.DescriptionRaw,
			&row.Amount, &row.AmountAccountCurrency, &row.Currency,
			&row.Type, &row.Status, &row.PluggyCategory, &row.PluggyCategoryID,
			&row.InstallmentNumber, &row.TotalInstallments, &row.BillID,
			&row.OwnTransfer, &row.PaymentMethod, &row.PayeeMCC,
			&row.OperationType, &row.UpdatedAt, &row.SyncedAt)
	if err != nil {
		t.Fatalf("load transaction %s: %v", id, err)
	}
	return row
}

func storedTransactionCount(t *testing.T, svc *Service) int {
	t.Helper()
	var n int
	if err := svc.DB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM transactions`).Scan(&n); err != nil {
		t.Fatalf("count transactions: %v", err)
	}
	return n
}

// txRawWithDescriptions builds one otherwise-valid bank DEBIT transaction
// carrying description in both description fields.
func txRawWithDescriptions(description string) json.RawMessage {
	encoded, err := json.Marshal(description)
	if err != nil {
		panic(err)
	}
	return json.RawMessage(fmt.Sprintf(
		`{"id":"tx-mask","date":"2026-12-01T03:00:00.000Z","description":%s,"descriptionRaw":%s,"amount":-10,"currencyCode":"BRL","type":"DEBIT","status":"POSTED"}`,
		encoded, encoded))
}

func TestTxMappingBankAndCardSignsStoredAsSent(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	raws := []json.RawMessage{
		// Bank DEBIT: negative as sent. The payload accountId must be
		// ignored in favour of the accountID argument.
		json.RawMessage(`{"id":"tx-bank-debit","accountId":"acc-from-payload","date":"2026-12-01T03:00:00.000Z","description":"Fake bank debit","descriptionRaw":"Fake bank debit raw","currencyCode":"BRL","amount":-50.25,"category":"fake-category","categoryId":"cat-1","status":"POSTED","type":"DEBIT","operationType":"PIX","paymentData":{"paymentMethod":"PIX","payer":null,"receiver":null},"updatedAt":"2026-12-02T10:00:00Z"}`),
		// Bank CREDIT: positive as sent.
		json.RawMessage(`{"id":"tx-bank-credit","date":"2026-12-01T03:00:00.000Z","description":"Fake bank credit","currencyCode":"BRL","amount":123.5,"amountInAccountCurrency":123.5,"category":"fake-category","categoryId":"cat-2","status":"POSTED","type":"CREDIT","operationType":"TED","updatedAt":"2026-12-02T10:00:00Z"}`),
		// Card DEBIT: positive as sent (no sign flipping), with full
		// credit card metadata.
		json.RawMessage(`{"id":"tx-card-debit","date":"2026-12-05T03:00:00.000Z","description":"Fake card purchase","currencyCode":"BRL","amount":75.5,"amountInAccountCurrency":75.5,"status":"PENDING","type":"DEBIT","creditCardMetadata":{"purchaseDate":"2026-11-20T03:00:00.000Z","billPostDate":"2026-12-10","billForecastDate":"2026-12","installmentNumber":2,"totalInstallments":3,"payeeMCC":"5411","billId":"bill-1"},"updatedAt":"2026-12-05T11:00:00Z"}`),
		// Card CREDIT: negative as sent.
		json.RawMessage(`{"id":"tx-card-credit","date":"2026-12-06T03:00:00.000Z","description":"Fake card refund","amount":-30.25,"status":"POSTED","type":"CREDIT","creditCardMetadata":{"purchaseDate":"2026-12-01T03:00:00.000Z","billPostDate":"2026-12-10","billForecastDate":"2026-12","installmentNumber":1,"totalInstallments":1,"payeeMCC":"5411","billId":"bill-1"}}`),
	}

	skipped, err := upsertPluggyTransactions(ctx, svc.DB, "acc-1", raws, nil, txMappingRunAt)
	if err != nil {
		t.Fatalf("upsertPluggyTransactions: %v", err)
	}
	if skipped != 0 {
		t.Fatalf("skipped=%d, want 0", skipped)
	}
	if got := storedTransactionCount(t, svc); got != 4 {
		t.Fatalf("transactions rows=%d, want 4", got)
	}

	bankDebit := loadStoredTransaction(t, svc, "tx-bank-debit")
	if bankDebit.Amount != -50.25 {
		t.Errorf("bank DEBIT amount=%v, want -50.25 stored as sent", bankDebit.Amount)
	}
	if bankDebit.Type != "DEBIT" || bankDebit.Status != "POSTED" {
		t.Errorf("bank DEBIT type/status=%q/%q, want DEBIT/POSTED as sent", bankDebit.Type, bankDebit.Status)
	}
	if bankDebit.AccountID != "acc-1" {
		t.Errorf("bank DEBIT account_id=%q, want the argument acc-1, not the payload accountId", bankDebit.AccountID)
	}
	if bankDebit.AmountAccountCurrency.Valid {
		t.Errorf("bank DEBIT amount_account_currency=%+v, want NULL when absent", bankDebit.AmountAccountCurrency)
	}
	if bankDebit.PurchaseDate != "" || bankDebit.BillPostDate != "" || bankDebit.BillForecastMonth != "" {
		t.Errorf("bank DEBIT card dates=%q/%q/%q, want ''/''/''", bankDebit.PurchaseDate, bankDebit.BillPostDate, bankDebit.BillForecastMonth)
	}
	if bankDebit.InstallmentNumber.Valid || bankDebit.TotalInstallments.Valid {
		t.Errorf("bank DEBIT installments=%+v/%+v, want NULL/NULL", bankDebit.InstallmentNumber, bankDebit.TotalInstallments)
	}
	if bankDebit.BillID != "" || bankDebit.PayeeMCC != "" {
		t.Errorf("bank DEBIT bill_id/payee_mcc=%q/%q, want ''/''", bankDebit.BillID, bankDebit.PayeeMCC)
	}
	if bankDebit.PluggyCategory != "fake-category" || bankDebit.PluggyCategoryID != "cat-1" {
		t.Errorf("bank DEBIT category=%q/%q, want fake-category/cat-1", bankDebit.PluggyCategory, bankDebit.PluggyCategoryID)
	}
	if bankDebit.OperationType != "PIX" || bankDebit.PaymentMethod != "PIX" {
		t.Errorf("bank DEBIT operation_type/payment_method=%q/%q, want PIX/PIX", bankDebit.OperationType, bankDebit.PaymentMethod)
	}
	if !bankDebit.UpdatedAt.Valid || bankDebit.UpdatedAt.String != "2026-12-02T10:00:00Z" {
		t.Errorf("bank DEBIT updated_at=%+v, want the sent 2026-12-02T10:00:00Z", bankDebit.UpdatedAt)
	}

	bankCredit := loadStoredTransaction(t, svc, "tx-bank-credit")
	if bankCredit.Amount != 123.5 || bankCredit.Type != "CREDIT" || bankCredit.Status != "POSTED" {
		t.Errorf("bank CREDIT amount/type/status=%v/%q/%q, want 123.5/CREDIT/POSTED as sent",
			bankCredit.Amount, bankCredit.Type, bankCredit.Status)
	}
	if !bankCredit.AmountAccountCurrency.Valid || bankCredit.AmountAccountCurrency.Float64 != 123.5 {
		t.Errorf("bank CREDIT amount_account_currency=%+v, want valid 123.5", bankCredit.AmountAccountCurrency)
	}

	cardDebit := loadStoredTransaction(t, svc, "tx-card-debit")
	if cardDebit.Amount != 75.5 {
		t.Errorf("card DEBIT amount=%v, want 75.5 stored as sent (positive)", cardDebit.Amount)
	}
	if cardDebit.Type != "DEBIT" || cardDebit.Status != "PENDING" {
		t.Errorf("card DEBIT type/status=%q/%q, want DEBIT/PENDING as sent", cardDebit.Type, cardDebit.Status)
	}
	if cardDebit.PurchaseDate != "2026-11-20" {
		t.Errorf("card DEBIT purchase_date=%q, want 2026-11-20", cardDebit.PurchaseDate)
	}
	if cardDebit.BillPostDate != "2026-12-10" {
		t.Errorf("card DEBIT bill_post_date=%q, want 2026-12-10 stored as sent", cardDebit.BillPostDate)
	}
	if cardDebit.BillForecastMonth != "2026-12" {
		t.Errorf("card DEBIT bill_forecast_month=%q, want 2026-12 stored as sent", cardDebit.BillForecastMonth)
	}
	if !cardDebit.InstallmentNumber.Valid || cardDebit.InstallmentNumber.Int64 != 2 ||
		!cardDebit.TotalInstallments.Valid || cardDebit.TotalInstallments.Int64 != 3 {
		t.Errorf("card DEBIT installments=%+v/%+v, want 2/3", cardDebit.InstallmentNumber, cardDebit.TotalInstallments)
	}
	if cardDebit.BillID != "bill-1" || cardDebit.PayeeMCC != "5411" {
		t.Errorf("card DEBIT bill_id/payee_mcc=%q/%q, want bill-1/5411", cardDebit.BillID, cardDebit.PayeeMCC)
	}
	if cardDebit.Currency != "BRL" {
		t.Errorf("card DEBIT currency=%q, want BRL", cardDebit.Currency)
	}

	cardCredit := loadStoredTransaction(t, svc, "tx-card-credit")
	if cardCredit.Amount != -30.25 {
		t.Errorf("card CREDIT amount=%v, want -30.25 stored as sent (negative)", cardCredit.Amount)
	}
	if cardCredit.Type != "CREDIT" || cardCredit.Status != "POSTED" {
		t.Errorf("card CREDIT type/status=%q/%q, want CREDIT/POSTED as sent", cardCredit.Type, cardCredit.Status)
	}
	if cardCredit.Currency != "BRL" {
		t.Errorf("card CREDIT currency=%q, want BRL default when currencyCode is absent", cardCredit.Currency)
	}
	if cardCredit.UpdatedAt.Valid {
		t.Errorf("card CREDIT updated_at=%+v, want NULL when Pluggy sends none", cardCredit.UpdatedAt)
	}
}

func TestTxMappingDatesBRT(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	tests := []struct {
		name      string
		id        string
		date      string
		purchase  string
		wantDate  string
		wantPurch string
	}{
		{name: "03:00:00.000Z same day", id: "tx-date-1", date: "2026-12-01T03:00:00.000Z", wantDate: "2026-12-01"},
		{name: "02:59:59Z previous day", id: "tx-date-2", date: "2026-12-01T02:59:59Z", wantDate: "2026-11-30"},
		{name: "fractional at boundary", id: "tx-date-3", date: "2026-12-01T02:59:59.999Z", wantDate: "2026-11-30"},
		{name: "fractional midday", id: "tx-date-4", date: "2026-12-01T15:04:05.123456Z", wantDate: "2026-12-01"},
		{name: "purchase previous day", id: "tx-date-5", date: "2026-12-10T03:00:00Z", purchase: "2026-12-01T02:59:59Z", wantDate: "2026-12-10", wantPurch: "2026-11-30"},
		{name: "purchase same day fractional", id: "tx-date-6", date: "2026-12-10T03:00:00.500Z", purchase: "2026-12-01T03:00:00.500Z", wantDate: "2026-12-10", wantPurch: "2026-12-01"},
	}

	raws := make([]json.RawMessage, 0, len(tests))
	for _, tc := range tests {
		meta := ""
		if tc.purchase != "" {
			meta = fmt.Sprintf(`,"creditCardMetadata":{"purchaseDate":%q}`, tc.purchase)
		}
		raws = append(raws, json.RawMessage(fmt.Sprintf(
			`{"id":%q,"date":%q,"description":"Fake dated","amount":-10,"type":"DEBIT","status":"POSTED"%s}`,
			tc.id, tc.date, meta)))
	}

	if _, err := upsertPluggyTransactions(ctx, svc.DB, "acc-1", raws, nil, txMappingRunAt); err != nil {
		t.Fatalf("upsertPluggyTransactions: %v", err)
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			row := loadStoredTransaction(t, svc, tc.id)
			if row.Date != tc.wantDate {
				t.Errorf("date=%q, want %q (BRT conversion of %s)", row.Date, tc.wantDate, tc.date)
			}
			if row.PurchaseDate != tc.wantPurch {
				t.Errorf("purchase_date=%q, want %q", row.PurchaseDate, tc.wantPurch)
			}
			if row.SyncedAt != txMappingRunAt {
				t.Errorf("synced_at=%q, want runAt %q", row.SyncedAt, txMappingRunAt)
			}
		})
	}
}

func TestTxMappingUpsertIsIdempotent(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	first := []json.RawMessage{
		json.RawMessage(`{"id":"tx-1","accountId":"acc-from-payload","date":"2026-12-01T03:00:00.000Z","description":"first version","amount":-10,"type":"DEBIT","status":"POSTED"}`),
		json.RawMessage(`{"id":"tx-2","date":"2026-12-01T03:00:00.000Z","description":"stable","amount":20,"type":"CREDIT","status":"POSTED"}`),
	}
	if _, err := upsertPluggyTransactions(ctx, svc.DB, "acc-1", first, nil, txMappingRunAt); err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	if got := storedTransactionCount(t, svc); got != 2 {
		t.Fatalf("rows=%d after first run, want 2", got)
	}

	// Second run: tx-1 changed amount and description; the accountID
	// argument differs and must win over both the payload and the
	// previously stored account_id. Run it inside a caller-owned
	// transaction to prove the pluggyExecer path a *sql.Tx takes.
	second := []json.RawMessage{
		json.RawMessage(`{"id":"tx-1","accountId":"acc-from-payload-2","date":"2026-12-01T03:00:00.000Z","description":"second version","amount":-99.5,"type":"DEBIT","status":"POSTED"}`),
		json.RawMessage(`{"id":"tx-2","date":"2026-12-01T03:00:00.000Z","description":"stable","amount":20,"type":"CREDIT","status":"POSTED"}`),
	}
	tx, err := svc.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	if _, err := upsertPluggyTransactions(ctx, tx, "acc-2", second, nil, txMappingRunAt); err != nil {
		_ = tx.Rollback()
		t.Fatalf("second upsert inside tx: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit tx: %v", err)
	}

	if got := storedTransactionCount(t, svc); got != 2 {
		t.Errorf("rows=%d after second run, want 2 (idempotent)", got)
	}
	changed := loadStoredTransaction(t, svc, "tx-1")
	if changed.Description != "second version" || changed.Amount != -99.5 {
		t.Errorf("tx-1 after second run description/amount=%q/%v, want second version/-99.5", changed.Description, changed.Amount)
	}
	if changed.AccountID != "acc-2" {
		t.Errorf("tx-1 account_id=%q, want the argument acc-2", changed.AccountID)
	}
	stable := loadStoredTransaction(t, svc, "tx-2")
	if stable.Description != "stable" || stable.Amount != 20 || stable.AccountID != "acc-2" {
		t.Errorf("tx-2 after second run=%q/%v/account %q, want stable/20/acc-2", stable.Description, stable.Amount, stable.AccountID)
	}
}

// Re-upserting an existing id must rewrite every updatable column, in
// both SQL variants. The second version below differs from the first in
// every stored column; the known-set variant also rewrites own_transfer
// (1 -> 0, third-party CREDIT payer), while the empty-set variant must
// leave the stored own_transfer (1) untouched.
func TestTxMappingUpsertUpdatesEveryColumn(t *testing.T) {
	const firstRunAt = "2026-12-18T12:00:00Z"
	const secondRunAt = "2026-12-19T12:00:00Z"
	own := map[string]struct{}{"11111111111": {}}

	first := json.RawMessage(`{"id":"tx-update-all","date":"2026-12-01T03:00:00.000Z","description":"first description","descriptionRaw":"first raw description","currencyCode":"BRL","amount":-10.5,"amountInAccountCurrency":-10.5,"category":"first-category","categoryId":"cat-first","status":"PENDING","type":"DEBIT","operationType":"PIX","paymentData":{"paymentMethod":"PIX","payer":{"documentNumber":{"type":"CPF","value":"333.333.333-33"}},"receiver":{"documentNumber":{"type":"CPF","value":"111.111.111-11"}}},"creditCardMetadata":{"purchaseDate":"2026-11-20T03:00:00.000Z","billPostDate":"2026-12-10","billForecastDate":"2026-12","installmentNumber":1,"totalInstallments":2,"payeeMCC":"5411","billId":"bill-first"},"updatedAt":"2026-12-01T10:00:00Z"}`)
	second := json.RawMessage(`{"id":"tx-update-all","date":"2026-12-05T15:00:00.000Z","description":"second description 111.111.111-11","descriptionRaw":"second raw description","currencyCode":"USD","amount":42.25,"category":"second-category","categoryId":"cat-second","status":"POSTED","type":"CREDIT","operationType":"CARD_PURCHASE","paymentData":{"paymentMethod":"CARD","payer":{"documentNumber":{"type":"CPF","value":"333.333.333-33"}},"receiver":{"documentNumber":{"type":"CPF","value":"111.111.111-11"}}},"creditCardMetadata":{"purchaseDate":"2026-12-02T15:00:00.000Z","billPostDate":"2027-01-10","billForecastDate":"2027-01","installmentNumber":3,"totalInstallments":4,"payeeMCC":"5999","billId":"bill-second"},"updatedAt":"2026-12-06T10:00:00Z"}`)

	assertSecondVersion := func(t *testing.T, row storedPluggyTransaction, wantOwnTransfer int) {
		t.Helper()
		if row.AccountID != "acc-new" {
			t.Errorf("account_id=%q, want acc-new", row.AccountID)
		}
		if row.Date != "2026-12-05" {
			t.Errorf("date=%q, want 2026-12-05", row.Date)
		}
		if row.PurchaseDate != "2026-12-02" {
			t.Errorf("purchase_date=%q, want 2026-12-02", row.PurchaseDate)
		}
		if row.BillPostDate != "2027-01-10" {
			t.Errorf("bill_post_date=%q, want 2027-01-10", row.BillPostDate)
		}
		if row.BillForecastMonth != "2027-01" {
			t.Errorf("bill_forecast_month=%q, want 2027-01", row.BillForecastMonth)
		}
		if row.Description != "second description ***.***.***-**" {
			t.Errorf("description=%q, want the masked second description", row.Description)
		}
		if row.DescriptionRaw != "second raw description" {
			t.Errorf("description_raw=%q, want second raw description", row.DescriptionRaw)
		}
		if row.Amount != 42.25 {
			t.Errorf("amount=%v, want 42.25", row.Amount)
		}
		if row.AmountAccountCurrency.Valid {
			t.Errorf("amount_account_currency=%+v, want NULL in the second version", row.AmountAccountCurrency)
		}
		if row.Currency != "USD" {
			t.Errorf("currency=%q, want USD", row.Currency)
		}
		if row.Type != "CREDIT" {
			t.Errorf("type=%q, want CREDIT", row.Type)
		}
		if row.Status != "POSTED" {
			t.Errorf("status=%q, want POSTED", row.Status)
		}
		if row.PluggyCategory != "second-category" || row.PluggyCategoryID != "cat-second" {
			t.Errorf("pluggy_category/pluggy_category_id=%q/%q, want second-category/cat-second", row.PluggyCategory, row.PluggyCategoryID)
		}
		if !row.InstallmentNumber.Valid || row.InstallmentNumber.Int64 != 3 ||
			!row.TotalInstallments.Valid || row.TotalInstallments.Int64 != 4 {
			t.Errorf("installments=%+v/%+v, want 3/4", row.InstallmentNumber, row.TotalInstallments)
		}
		if row.BillID != "bill-second" {
			t.Errorf("bill_id=%q, want bill-second", row.BillID)
		}
		if row.OwnTransfer != wantOwnTransfer {
			t.Errorf("own_transfer=%d, want %d", row.OwnTransfer, wantOwnTransfer)
		}
		if row.PaymentMethod != "CARD" {
			t.Errorf("payment_method=%q, want CARD", row.PaymentMethod)
		}
		if row.PayeeMCC != "5999" {
			t.Errorf("payee_mcc=%q, want 5999", row.PayeeMCC)
		}
		if row.OperationType != "CARD_PURCHASE" {
			t.Errorf("operation_type=%q, want CARD_PURCHASE", row.OperationType)
		}
		if !row.UpdatedAt.Valid || row.UpdatedAt.String != "2026-12-06T10:00:00Z" {
			t.Errorf("updated_at=%+v, want the second version 2026-12-06T10:00:00Z", row.UpdatedAt)
		}
		if row.SyncedAt != secondRunAt {
			t.Errorf("synced_at=%q, want %q", row.SyncedAt, secondRunAt)
		}
	}

	tests := []struct {
		name            string
		own             map[string]struct{}
		wantOwnTransfer int
	}{
		{name: "known own set", own: own, wantOwnTransfer: 0},
		{name: "empty own set", own: map[string]struct{}{}, wantOwnTransfer: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := newTestService(t)
			ctx := context.Background()
			if _, err := upsertPluggyTransactions(ctx, svc.DB, "acc-old", []json.RawMessage{first}, own, firstRunAt); err != nil {
				t.Fatalf("first upsert: %v", err)
			}
			initial := loadStoredTransaction(t, svc, "tx-update-all")
			if initial.OwnTransfer != 1 || initial.Status != "PENDING" || initial.SyncedAt != firstRunAt {
				t.Fatalf("initial own_transfer/status/synced_at=%d/%q/%q, want 1/PENDING/%s",
					initial.OwnTransfer, initial.Status, initial.SyncedAt, firstRunAt)
			}
			if _, err := upsertPluggyTransactions(ctx, svc.DB, "acc-new", []json.RawMessage{second}, tc.own, secondRunAt); err != nil {
				t.Fatalf("second upsert: %v", err)
			}
			if got := storedTransactionCount(t, svc); got != 1 {
				t.Fatalf("rows=%d, want 1 (the re-upsert updates in place)", got)
			}
			assertSecondVersion(t, loadStoredTransaction(t, svc, "tx-update-all"), tc.wantOwnTransfer)
		})
	}
}

// The same id twice in one batch: records are written in order, so the
// last version wins and the row count is still one per id.
func TestTxMappingRepeatedIDInOneBatchLastWins(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	own := map[string]struct{}{"11111111111": {}}

	first := json.RawMessage(`{"id":"tx-repeat","date":"2026-12-01T03:00:00.000Z","description":"first version","amount":-10,"type":"DEBIT","status":"PENDING","paymentData":{"paymentMethod":"PIX","payer":{"documentNumber":{"type":"CPF","value":"333.333.333-33"}},"receiver":{"documentNumber":{"type":"CPF","value":"111.111.111-11"}}}}`)
	second := json.RawMessage(`{"id":"tx-repeat","date":"2026-12-01T03:00:00.000Z","description":"second version","amount":-20.5,"type":"DEBIT","status":"POSTED","paymentData":{"paymentMethod":"PIX","payer":{"documentNumber":{"type":"CPF","value":"333.333.333-33"}},"receiver":{"documentNumber":{"type":"CPF","value":"444.444.444-44"}}}}`)
	other := json.RawMessage(`{"id":"tx-other","date":"2026-12-01T03:00:00.000Z","description":"other row","amount":5,"type":"CREDIT","status":"POSTED"}`)

	skipped, err := upsertPluggyTransactions(ctx, svc.DB, "acc-1",
		[]json.RawMessage{first, second, other}, own, txMappingRunAt)
	if err != nil {
		t.Fatalf("upsertPluggyTransactions: %v", err)
	}
	if skipped != 0 {
		t.Fatalf("skipped=%d, want 0", skipped)
	}
	if got := storedTransactionCount(t, svc); got != 2 {
		t.Fatalf("rows=%d, want 2 (one per distinct id)", got)
	}
	row := loadStoredTransaction(t, svc, "tx-repeat")
	if row.Description != "second version" || row.Amount != -20.5 || row.Status != "POSTED" {
		t.Errorf("repeated id row description/amount/status=%q/%v/%q, want the last version second version/-20.5/POSTED",
			row.Description, row.Amount, row.Status)
	}
	if row.OwnTransfer != 0 {
		t.Errorf("repeated id row own_transfer=%d, want 0 from the last version (third-party receiver)", row.OwnTransfer)
	}
	_ = loadStoredTransaction(t, svc, "tx-other")
}

// With a known own set, a re-upsert rewrites own_transfer in both
// directions: stored 1 with third-party documents becomes 0, and stored
// 0 with an own counterparty becomes 1.
func TestTxMappingOwnTransferUpdatesWithKnownSet(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	own := map[string]struct{}{"11111111111": {}}

	party := func(value string) string {
		return fmt.Sprintf(`{"documentNumber":{"type":"CPF","value":%q}}`, value)
	}
	raw := func(id, txType, payerDoc, receiverDoc string) json.RawMessage {
		return json.RawMessage(fmt.Sprintf(
			`{"id":%q,"date":"2026-12-01T03:00:00.000Z","description":"Fake transfer","amount":-10,"type":%q,"status":"POSTED","paymentData":{"paymentMethod":"PIX","payer":%s,"receiver":%s}}`,
			id, txType, party(payerDoc), party(receiverDoc)))
	}
	assertOwn := func(id string, want int) {
		t.Helper()
		if got := loadStoredTransaction(t, svc, id).OwnTransfer; got != want {
			t.Errorf("%s own_transfer=%d, want %d", id, got, want)
		}
	}

	if _, err := upsertPluggyTransactions(ctx, svc.DB, "acc-1", []json.RawMessage{
		raw("tx-own-down", "DEBIT", "333.333.333-33", "111.111.111-11"),
		raw("tx-own-up", "DEBIT", "333.333.333-33", "444.444.444-44"),
	}, own, txMappingRunAt); err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	assertOwn("tx-own-down", 1)
	assertOwn("tx-own-up", 0)

	if _, err := upsertPluggyTransactions(ctx, svc.DB, "acc-1", []json.RawMessage{
		raw("tx-own-down", "CREDIT", "333.333.333-33", "111.111.111-11"),
		raw("tx-own-up", "DEBIT", "333.333.333-33", "111.111.111-11"),
	}, own, txMappingRunAt); err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	assertOwn("tx-own-down", 0)
	assertOwn("tx-own-up", 1)
	if got := storedTransactionCount(t, svc); got != 2 {
		t.Errorf("rows=%d, want 2", got)
	}
}

func TestTxMappingSkipsTransactionsWithoutID(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	raws := []json.RawMessage{
		json.RawMessage(`{"date":"2026-12-01T03:00:00.000Z","description":"missing id","amount":-1,"type":"DEBIT","status":"POSTED"}`),
		json.RawMessage(`{"id":"","date":"2026-12-01T03:00:00.000Z","description":"empty id","amount":-2,"type":"DEBIT","status":"POSTED"}`),
		json.RawMessage(`{"id":null,"date":"2026-12-01T03:00:00.000Z","description":"null id","amount":-3,"type":"DEBIT","status":"POSTED"}`),
		json.RawMessage(`{"id":"tx-kept-1","date":"2026-12-01T03:00:00.000Z","description":"kept one","amount":-4,"type":"DEBIT","status":"POSTED"}`),
		json.RawMessage(`{"id":"tx-kept-2","date":"2026-12-01T03:00:00.000Z","description":"kept two","amount":5,"type":"CREDIT","status":"POSTED"}`),
	}

	skipped, err := upsertPluggyTransactions(ctx, svc.DB, "acc-1", raws, nil, txMappingRunAt)
	if err != nil {
		t.Fatalf("upsertPluggyTransactions: %v", err)
	}
	if skipped != 3 {
		t.Errorf("skipped=%d, want 3 id-less records counted", skipped)
	}
	if got := storedTransactionCount(t, svc); got != 2 {
		t.Fatalf("rows=%d, want 2 (only the identified records)", got)
	}
	var emptyID int
	if err := svc.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM transactions WHERE id=''`).Scan(&emptyID); err != nil {
		t.Fatalf("count empty-id rows: %v", err)
	}
	if emptyID != 0 {
		t.Errorf("rows with empty id=%d, want 0", emptyID)
	}
	_ = loadStoredTransaction(t, svc, "tx-kept-1")

	// The mapper itself reports the skip: ok=false and no error.
	row, ok, err := mapPluggyTransaction(raws[0], "acc-1", nil, txMappingRunAt)
	if err != nil || ok {
		t.Errorf("mapPluggyTransaction(id-less) = ok=%v err=%v row=%+v, want ok=false err=nil", ok, err, row)
	}
}

func TestTxMappingOwnTransferStored(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	own := map[string]struct{}{"11111111111": {}}

	payer := func(value string) string {
		return fmt.Sprintf(`{"documentNumber":{"type":"CPF","value":%q}}`, value)
	}

	tests := []struct {
		name      string
		id        string
		txType    string
		payerJSON string
		recvJSON  string
		want      int
	}{
		{name: "debit to own receiver", id: "tx-own-1", txType: "DEBIT", payerJSON: payer("333.333.333-33"), recvJSON: payer("111.111.111-11"), want: 1},
		{name: "credit from own payer", id: "tx-own-2", txType: "CREDIT", payerJSON: payer("11111111111"), recvJSON: payer("333.333.333-33"), want: 1},
		{name: "third party", id: "tx-own-3", txType: "DEBIT", payerJSON: payer("333.333.333-33"), recvJSON: payer("444.444.444-44"), want: 0},
		{name: "counterparty null", id: "tx-own-4", txType: "DEBIT", payerJSON: payer("333.333.333-33"), recvJSON: "null", want: 0},
		{name: "counterparty document null", id: "tx-own-5", txType: "CREDIT", payerJSON: `{"documentNumber":null}`, recvJSON: payer("333.333.333-33"), want: 0},
		{name: "masked counterparty", id: "tx-own-6", txType: "DEBIT", payerJSON: payer("333.333.333-33"), recvJSON: payer("***.111.111-**"), want: 0},
		{name: "cnpj counterparty", id: "tx-own-7", txType: "DEBIT", payerJSON: payer("333.333.333-33"), recvJSON: `{"documentNumber":{"type":"CNPJ","value":"11.111.111/0001-11"}}`, want: 0},
		{name: "both sides absent", id: "tx-own-8", txType: "CREDIT", payerJSON: "null", recvJSON: "null", want: 0},
	}

	raws := make([]json.RawMessage, 0, len(tests))
	for _, tc := range tests {
		raws = append(raws, json.RawMessage(fmt.Sprintf(
			`{"id":%q,"date":"2026-12-01T03:00:00.000Z","description":"Fake transfer","amount":-10,"type":%q,"status":"POSTED","paymentData":{"paymentMethod":"PIX","payer":%s,"receiver":%s}}`,
			tc.id, tc.txType, tc.payerJSON, tc.recvJSON)))
	}
	if _, err := upsertPluggyTransactions(ctx, svc.DB, "acc-1", raws, own, txMappingRunAt); err != nil {
		t.Fatalf("upsertPluggyTransactions: %v", err)
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			row := loadStoredTransaction(t, svc, tc.id)
			if row.OwnTransfer != tc.want {
				t.Errorf("own_transfer=%d, want %d", row.OwnTransfer, tc.want)
			}
		})
	}
	if got := loadStoredTransaction(t, svc, "tx-own-1").PaymentMethod; got != "PIX" {
		t.Errorf("payment_method=%q, want PIX stored as sent", got)
	}
}

func TestTxMappingOwnTransferSurvivesEmptyOwnSet(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	own := map[string]struct{}{"11111111111": {}}

	ownRaw := func(id, description string, amount string) json.RawMessage {
		return json.RawMessage(fmt.Sprintf(
			`{"id":%q,"date":"2026-12-01T03:00:00.000Z","description":%q,"amount":%s,"type":"DEBIT","status":"POSTED","paymentData":{"paymentMethod":"PIX","payer":{"documentNumber":{"type":"CPF","value":"333.333.333-33"}},"receiver":{"documentNumber":{"type":"CPF","value":"111.111.111-11"}}}}`,
			id, description, amount))
	}

	// Stored own_transfer=1 by a run that knows the own documents.
	if _, err := upsertPluggyTransactions(ctx, svc.DB, "acc-1",
		[]json.RawMessage{ownRaw("tx-own", "first description", "-10")}, own, txMappingRunAt); err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	if got := loadStoredTransaction(t, svc, "tx-own").OwnTransfer; got != 1 {
		t.Fatalf("own_transfer=%d after first run, want 1", got)
	}

	// Re-upserted with an empty own set and a changed description and
	// amount: own_transfer must survive, everything else must update.
	// A brand-new row under the empty set gets the column default 0.
	empty := map[string]struct{}{}
	if _, err := upsertPluggyTransactions(ctx, svc.DB, "acc-1",
		[]json.RawMessage{
			ownRaw("tx-own", "second description", "-20"),
			ownRaw("tx-new", "brand new row", "-5"),
		}, empty, txMappingRunAt); err != nil {
		t.Fatalf("second upsert with empty own set: %v", err)
	}

	survivor := loadStoredTransaction(t, svc, "tx-own")
	if survivor.OwnTransfer != 1 {
		t.Errorf("own_transfer=%d after empty-set upsert, want stored 1 preserved", survivor.OwnTransfer)
	}
	if survivor.Description != "second description" || survivor.Amount != -20 {
		t.Errorf("survivor description/amount=%q/%v, want second description/-20 (update still applied)",
			survivor.Description, survivor.Amount)
	}
	if got := loadStoredTransaction(t, svc, "tx-new").OwnTransfer; got != 0 {
		t.Errorf("new row own_transfer=%d under empty own set, want 0", got)
	}
	if got := storedTransactionCount(t, svc); got != 2 {
		t.Errorf("rows=%d, want 2", got)
	}
}

func TestTxMappingStoresNoDocuments(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()

	raws := []json.RawMessage{
		json.RawMessage(`{"id":"tx-doc-1","date":"2026-12-01T03:00:00.000Z","description":"Fake transfer one","amount":-10,"type":"DEBIT","status":"POSTED","paymentData":{"paymentMethod":"PIX","payer":{"documentNumber":{"type":"CPF","value":"111.111.111-11"}},"receiver":{"documentNumber":{"type":"CPF","value":"222.222.222-22"}}}}`),
		json.RawMessage(`{"id":"tx-doc-2","date":"2026-12-01T03:00:00.000Z","description":"Fake transfer two","amount":10,"type":"CREDIT","status":"POSTED","paymentData":{"paymentMethod":"PIX","payer":{"documentNumber":{"type":"CPF","value":"11111111111"}},"receiver":{"documentNumber":{"type":"CPF","value":"22222222222"}}}}`),
	}
	own := map[string]struct{}{"11111111111": {}, "22222222222": {}}
	if _, err := upsertPluggyTransactions(ctx, svc.DB, "acc-1", raws, own, txMappingRunAt); err != nil {
		t.Fatalf("upsertPluggyTransactions: %v", err)
	}
	if got := storedTransactionCount(t, svc); got != 2 {
		t.Fatalf("rows=%d, want 2 (the document scan must not be vacuous)", got)
	}

	forbidden := []string{"111.111.111-11", "11111111111", "222.222.222-22", "22222222222"}
	values := accountsSyncTextColumnValues(t, svc, "transactions")
	if len(values) == 0 {
		t.Fatal("scanned no text values in transactions; the scan would be vacuous")
	}
	for _, value := range values {
		for _, secret := range forbidden {
			if strings.Contains(value, secret) {
				t.Errorf("transactions text value %q contains payer/receiver document %q", value, secret)
			}
		}
	}
	for _, column := range accountsSyncTableColumns(t, svc, "transactions") {
		switch strings.ToLower(column) {
		case "document", "documentnumber", "document_number", "cpf", "cnpj",
			"taxnumber", "tax_number", "payer", "receiver",
			"payer_document", "receiver_document", "payerdocument", "receiverdocument":
			t.Errorf("transactions has forbidden document column %q", column)
		}
	}
}

func TestTxMappingErrorsHaveNoRawData(t *testing.T) {
	t.Run("unparsable date", func(t *testing.T) {
		svc := newTestService(t)
		raw := json.RawMessage(`{"id":"tx-bad-date","date":"not-a-date 111.111.111-11","description":"Fake secret 111.111.111-11 marker-word","amount":-10,"type":"DEBIT","status":"POSTED"}`)

		_, ok, err := mapPluggyTransaction(raw, "acc-1", nil, txMappingRunAt)
		if err == nil {
			t.Fatal("want an error for an unparsable date")
		}
		if ok {
			t.Error("ok=true on a decode error, want false")
		}
		if want := "pluggy transaction invalid"; err.Error() != want {
			t.Errorf("error=%q, want fixed text %q", err.Error(), want)
		}
		for _, leaked := range []string{string(raw), "111.111.111-11", "11111111111", "marker-word", "not-a-date"} {
			if strings.Contains(err.Error(), leaked) {
				t.Errorf("error %q leaks record content %q", err.Error(), leaked)
			}
		}

		// Through the upsert the same fixed error surfaces and nothing
		// is written.
		if _, err := upsertPluggyTransactions(context.Background(), svc.DB, "acc-1",
			[]json.RawMessage{raw}, nil, txMappingRunAt); err == nil {
			t.Fatal("want an error from the upsert for an unparsable date")
		} else if want := "pluggy transaction invalid"; err.Error() != want {
			t.Errorf("upsert error=%q, want fixed text %q", err.Error(), want)
		}
		if got := storedTransactionCount(t, svc); got != 0 {
			t.Errorf("rows=%d, want 0 (a decode failure writes nothing)", got)
		}
	})

	t.Run("non-numeric amount", func(t *testing.T) {
		cases := []json.RawMessage{
			json.RawMessage(`{"id":"tx-bad-amount-1","date":"2026-12-01T03:00:00.000Z","description":"Fake secret 111.111.111-11 marker-word","amount":"-10 111.111.111-11","type":"DEBIT","status":"POSTED"}`),
			json.RawMessage(`{"id":"tx-bad-amount-2","date":"2026-12-01T03:00:00.000Z","description":"Fake secret 111.111.111-11 marker-word","type":"DEBIT","status":"POSTED"}`),
			json.RawMessage(`{"id":"tx-bad-amount-3","date":"2026-12-01T03:00:00.000Z","description":"Fake secret 111.111.111-11 marker-word","amount":null,"type":"DEBIT","status":"POSTED"}`),
		}
		for i, raw := range cases {
			_, ok, err := mapPluggyTransaction(raw, "acc-1", nil, txMappingRunAt)
			if err == nil {
				t.Fatalf("case %d: want an error for a missing/non-numeric amount", i+1)
			}
			if ok {
				t.Errorf("case %d: ok=true on a decode error, want false", i+1)
			}
			if want := "pluggy transaction invalid"; err.Error() != want {
				t.Errorf("case %d: error=%q, want fixed text %q", i+1, err.Error(), want)
			}
			for _, leaked := range []string{string(raw), "111.111.111-11", "11111111111", "marker-word"} {
				if strings.Contains(err.Error(), leaked) {
					t.Errorf("case %d: error %q leaks record content %q", i+1, err.Error(), leaked)
				}
			}
		}
	})

	t.Run("db failure is sentinel", func(t *testing.T) {
		svc := newTestService(t)
		ctx := context.Background()
		if _, err := svc.DB.ExecContext(ctx, `DROP TABLE transactions`); err != nil {
			t.Fatalf("drop transactions: %v", err)
		}
		raw := json.RawMessage(`{"id":"tx-db-fail","date":"2026-12-01T03:00:00.000Z","description":"Fake secret 111.111.111-11 marker-word","amount":-10,"type":"DEBIT","status":"POSTED"}`)

		_, err := upsertPluggyTransactions(ctx, svc.DB, "acc-1", []json.RawMessage{raw}, nil, txMappingRunAt)
		if err == nil {
			t.Fatal("want an error when the transactions upsert fails")
		}
		if !errors.Is(err, errPluggyTransactionsUpsert) {
			t.Errorf("error %v does not wrap errPluggyTransactionsUpsert", err)
		}
		if want := "transactions upsert failed"; err.Error() != want {
			t.Errorf("error=%q, want exactly the sentinel text %q", err.Error(), want)
		}
		for _, leaked := range []string{"no such table", "sqlite", "111.111.111-11", "11111111111", "marker-word", string(raw)} {
			if strings.Contains(err.Error(), leaked) {
				t.Errorf("error %q leaks driver/record text %q", err.Error(), leaked)
			}
		}
	})
}

// pluggyFlexInt accepts only 0..9999, however the integer is spelled.
// Negatives, a leading plus in a string, out-of-range values and
// saturated magnitudes are the fixed-text decode error.
func TestTxMappingFlexIntRangeAndSpellings(t *testing.T) {
	tests := []struct {
		name    string
		token   string
		want    int
		wantErr bool
	}{
		{name: "zero", token: `0`, want: 0},
		{name: "plain integer", token: `3`, want: 3},
		{name: "maximum", token: `9999`, want: 9999},
		{name: "integral float spelling", token: `3.0`, want: 3},
		{name: "exponent spelling", token: `1e2`, want: 100},
		{name: "string digits", token: `"3"`, want: 3},
		{name: "string digits with spaces", token: `" 3 "`, want: 3},
		{name: "negative", token: `-1`, wantErr: true},
		{name: "negative string", token: `"-1"`, wantErr: true},
		{name: "plus string", token: `"+3"`, wantErr: true},
		{name: "above maximum", token: `10000`, wantErr: true},
		{name: "above maximum string", token: `"10000"`, wantErr: true},
		{name: "above maximum float spelling", token: `10000.0`, wantErr: true},
		{name: "saturated integer", token: `999999999999999999999`, wantErr: true},
		{name: "saturated float spelling", token: `1e30`, wantErr: true},
		{name: "non-integral", token: `3.5`, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			raw := json.RawMessage(fmt.Sprintf(
				`{"id":"tx-flex-int","date":"2026-12-01T03:00:00.000Z","description":"Fake flex","amount":-10,"type":"DEBIT","status":"POSTED","creditCardMetadata":{"installmentNumber":%s}}`,
				tc.token))
			row, ok, err := mapPluggyTransaction(raw, "acc-1", nil, txMappingRunAt)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("installmentNumber=%s: want a decode error, got row %+v", tc.token, row)
				}
				if ok {
					t.Errorf("installmentNumber=%s: ok=true on a decode error, want false", tc.token)
				}
				if !errors.Is(err, errPluggyTransactionInvalid) {
					t.Errorf("installmentNumber=%s: error=%v, want errPluggyTransactionInvalid", tc.token, err)
				}
				if want := "pluggy transaction invalid"; err.Error() != want {
					t.Errorf("installmentNumber=%s: error=%q, want fixed text %q", tc.token, err.Error(), want)
				}
				return
			}
			if err != nil {
				t.Fatalf("installmentNumber=%s: %v", tc.token, err)
			}
			if !ok || row.InstallmentNumber == nil || *row.InstallmentNumber != tc.want {
				t.Errorf("installmentNumber=%s: row=%+v ok=%v, want installment %d", tc.token, row, ok, tc.want)
			}
		})
	}

	// The range applies to totalInstallments too (same type).
	raw := json.RawMessage(`{"id":"tx-flex-int-total","date":"2026-12-01T03:00:00.000Z","description":"Fake flex","amount":-10,"type":"DEBIT","status":"POSTED","creditCardMetadata":{"totalInstallments":10000}}`)
	if _, ok, err := mapPluggyTransaction(raw, "acc-1", nil, txMappingRunAt); err == nil || ok {
		t.Errorf("totalInstallments=10000: ok=%v err=%v, want the fixed-text decode error", ok, err)
	} else if !errors.Is(err, errPluggyTransactionInvalid) {
		t.Errorf("totalInstallments=10000: error=%v, want errPluggyTransactionInvalid", err)
	}
}

// pluggyFlexString trims surrounding spaces of string values and
// normalises integer numeric literals ("5411.0" -> "5411"), while
// non-integer numeric literals stay exactly as written.
func TestTxMappingFlexStringTrimAndNormalise(t *testing.T) {
	tests := []struct {
		name     string
		category string // raw JSON token for categoryId
		payeeMCC string // raw JSON token for payeeMCC
		billID   string // raw JSON token for billId
		wantCat  string
		wantMCC  string
		wantBill string
	}{
		{name: "string values trimmed", category: `" cat-9 "`, payeeMCC: `" 5411 "`, billID: `" bill-9 "`, wantCat: "cat-9", wantMCC: "5411", wantBill: "bill-9"},
		{name: "integer numeric literal", category: `123`, payeeMCC: `5411`, billID: `77`, wantCat: "123", wantMCC: "5411", wantBill: "77"},
		{name: "integral float literal normalised", category: `123.0`, payeeMCC: `5411.0`, billID: `77.0`, wantCat: "123", wantMCC: "5411", wantBill: "77"},
		{name: "non-integer literal as written", category: `123.50`, payeeMCC: `5411.50`, billID: `77.5`, wantCat: "123.50", wantMCC: "5411.50", wantBill: "77.5"},
		{name: "exponent literal kept as written", category: `123e2`, payeeMCC: `5411e0`, billID: `77E1`, wantCat: "123e2", wantMCC: "5411e0", wantBill: "77E1"},
		{name: "exactly 18 digits normalised", category: `12345678901234567.0`, payeeMCC: `54110000000000000.0`, billID: `77.0`, wantCat: "12345678901234567", wantMCC: "54110000000000000", wantBill: "77"},
		{name: "more than 18 digits kept as written", category: `123456789012345678.0`, payeeMCC: `5411000000000000000.0`, billID: `77.0`, wantCat: "123456789012345678.0", wantMCC: "5411000000000000000.0", wantBill: "77"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			raw := json.RawMessage(fmt.Sprintf(
				`{"id":"tx-flex-string","date":"2026-12-01T03:00:00.000Z","description":"Fake flex","amount":-10,"categoryId":%s,"type":"DEBIT","status":"POSTED","creditCardMetadata":{"payeeMCC":%s,"billId":%s}}`,
				tc.category, tc.payeeMCC, tc.billID))
			row, ok, err := mapPluggyTransaction(raw, "acc-1", nil, txMappingRunAt)
			if err != nil {
				t.Fatalf("mapPluggyTransaction: %v", err)
			}
			if !ok {
				t.Fatal("mapPluggyTransaction ok=false, want a mapped row")
			}
			if row.PluggyCategoryID != tc.wantCat {
				t.Errorf("pluggy_category_id=%q, want %q", row.PluggyCategoryID, tc.wantCat)
			}
			if row.PayeeMCC != tc.wantMCC {
				t.Errorf("payee_mcc=%q, want %q", row.PayeeMCC, tc.wantMCC)
			}
			if row.BillID != tc.wantBill {
				t.Errorf("bill_id=%q, want %q", row.BillID, tc.wantBill)
			}
		})
	}
}

// A huge exponent must be kept exactly as written and handled fast:
// expanding 1e999999 into an integer would take orders of magnitude
// longer (and megabytes more) than the 50ms bound asserted here.
func TestTxMappingFlexStringHugeExponentKeptFast(t *testing.T) {
	raw := json.RawMessage(`{"id":"tx-flex-huge","date":"2026-12-01T03:00:00.000Z","description":"Fake flex","amount":-10,"type":"DEBIT","status":"POSTED","creditCardMetadata":{"payeeMCC":1e999999}}`)
	started := time.Now()
	row, ok, err := mapPluggyTransaction(raw, "acc-1", nil, txMappingRunAt)
	elapsed := time.Since(started)
	if err != nil {
		t.Fatalf("mapPluggyTransaction: %v", err)
	}
	if !ok {
		t.Fatal("mapPluggyTransaction ok=false, want a mapped row")
	}
	if row.PayeeMCC != "1e999999" {
		t.Errorf("payee_mcc=%q, want exactly %q as written", row.PayeeMCC, "1e999999")
	}
	if elapsed >= 50*time.Millisecond {
		t.Errorf("mapping 1e999999 took %s, want <50ms (the exponent must not be expanded)", elapsed)
	}
}

func TestTxMaskCPFLikeDescriptions(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "formatted", in: "111.111.111-11", want: "***.***.***-**"},
		{name: "bare", in: "11111111111", want: "***********"},
		{name: "mixed separator dash in last gap", in: "123456789-01", want: "***.***.***-**"},
		{name: "mixed separator dot in first gap", in: "123.45678901", want: "***.***.***-**"},
		{name: "space separators", in: "123 456 789 01", want: "***.***.***-**"},
		{name: "bare phone number", in: "11987654321", want: "***********"},
		{name: "bare phone in text", in: "call 11987654321 now", want: "call *********** now"},
		{name: "ten digit run unchanged", in: "1234567890", want: "1234567890"},
		{name: "twelve digit run unchanged", in: "123456789012", want: "123456789012"},
		{name: "formatted ten digits unchanged", in: "111.111.111-1", want: "111.111.111-1"},
		{name: "formatted twelve digits unchanged", in: "111.111.111-111", want: "111.111.111-111"},
		{name: "formatted cnpj unchanged", in: "11.111.111/0001-11", want: "11.111.111/0001-11"},
		{name: "bare fourteen digit cnpj unchanged", in: "11111111000111", want: "11111111000111"},
		{name: "already masked unchanged", in: "***.***.***-**", want: "***.***.***-**"},
		{name: "already masked bare unchanged", in: "***********", want: "***********"},
		{name: "partly masked unchanged", in: "***.123.456-**", want: "***.123.456-**"},
		{name: "two cpfs one space", in: "111.111.111-11 222.222.222-22", want: "***.***.***-** ***.***.***-**"},
		{name: "two cpfs comma", in: "111.111.111-11,222.222.222-22", want: "***.***.***-**,***.***.***-**"},
		{name: "two bare cpfs semicolon", in: "11111111111;22222222222", want: "***********;***********"},
		{name: "two cpfs slash", in: "111.111.111-11/222.222.222-22", want: "***.***.***-**/***.***.***-**"},
		{name: "at start", in: "111.111.111-11 payment", want: "***.***.***-** payment"},
		{name: "at end", in: "payment 111.111.111-11", want: "payment ***.***.***-**"},
		{name: "letter before and after", in: "a111.111.111-11b", want: "a***.***.***-**b"},
		{name: "thirteen digit run unchanged", in: "1111111111112", want: "1111111111112"},
		{name: "digit before formatted unchanged", in: "9111.111.111-11", want: "9111.111.111-11"},
		{name: "digit after formatted unchanged", in: "111.111.111-119", want: "111.111.111-119"},
		{name: "double separator unchanged", in: "111..111.111-11", want: "111..111.111-11"},
		{name: "double space separator unchanged", in: "111  111.111-11", want: "111  111.111-11"},
		{name: "non-breaking space separator unchanged", in: "111 111.111-11", want: "111 111.111-11"},
		{name: "tab separator unchanged", in: "111\t111.111-11", want: "111\t111.111-11"},
		{name: "full-width digits unchanged", in: strings.Repeat("１", 11), want: strings.Repeat("１", 11)},
		{name: "embedded after digit and dot", in: "9.111.111.111-11", want: "9.***.***.***-**"},
		{name: "boleto line unchanged", in: "00190000090123456789012345678901012340000012345", want: "00190000090123456789012345678901012340000012345"},
		{name: "unicode preserved", in: "Pagamento café ☕ 111.111.111-11 fim 🎉", want: "Pagamento café ☕ ***.***.***-** fim 🎉"},
		{name: "surrounding text preserved", in: "PIX 123.456.789-01 received!", want: "PIX ***.***.***-** received!"},
		{name: "empty", in: "", want: ""},
		{name: "no digits", in: "no document here", want: "no document here"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := maskCPFLikeDigits(tc.in)
			if got != tc.want {
				t.Errorf("maskCPFLikeDigits(%q) = %q, want %q", tc.in, got, tc.want)
			}
			if twice := maskCPFLikeDigits(got); twice != got {
				t.Errorf("masking is not idempotent for %q: once %q, twice %q", tc.in, got, twice)
			}

			// End to end: the mapper masks both description fields.
			row, ok, err := mapPluggyTransaction(txRawWithDescriptions(tc.in), "acc-1", nil, txMappingRunAt)
			if err != nil {
				t.Fatalf("mapPluggyTransaction: %v", err)
			}
			if !ok {
				t.Fatal("mapPluggyTransaction ok=false, want a mapped row")
			}
			if row.Description != tc.want {
				t.Errorf("stored description=%q, want masked %q", row.Description, tc.want)
			}
			if row.DescriptionRaw != tc.want {
				t.Errorf("stored description_raw=%q, want masked %q", row.DescriptionRaw, tc.want)
			}
		})
	}
}

// TestTxMaskCPFLikeAllGapCombinations deterministically covers every
// gap combination the mask grammar allows: all 64 choices of gap
// separator ("", ".", "-" or " ") at the 3 group positions, x fixed
// 11-digit sets, x wrapping texts (none, a prefix, a suffix, and
// digits-free unicode on both sides). A sequence with any separator
// must become "***.***.***-**"; one with none must become 11 stars;
// the wrapping text must be preserved exactly; and masking must be
// idempotent. Unlike the fuzz test below, this coverage does not depend
// on any generator.
func TestTxMaskCPFLikeAllGapCombinations(t *testing.T) {
	gapChoices := []string{"", ".", "-", " "}
	gapNames := map[string]string{"": "empty", ".": "dot", "-": "dash", " ": "space"}
	digitSets := []string{"11111111111", "12345678901", "11987654321"}
	wraps := []struct {
		name   string
		prefix string
		suffix string
	}{
		{name: "none"},
		{name: "prefix", prefix: "pix para "},
		{name: "suffix", suffix: " obrigado"},
		{name: "unicode", prefix: "café ☕ ", suffix: " 🎉"},
	}

	for combo := 0; combo < 64; combo++ {
		gap := []string{
			gapChoices[combo%4],
			gapChoices[(combo/4)%4],
			gapChoices[(combo/16)%4],
		}
		wantMask := "***********"
		if gap[0] != "" || gap[1] != "" || gap[2] != "" {
			wantMask = "***.***.***-**"
		}
		for _, digits := range digitSets {
			if len(digits) != 11 {
				t.Fatalf("digit set %q has %d digits, want 11", digits, len(digits))
			}
			parts := []string{
				digits[0:3], gap[0],
				digits[3:6], gap[1],
				digits[6:9], gap[2],
				digits[9:11],
			}
			generated := strings.Join(parts, "")
			for _, wrap := range wraps {
				name := fmt.Sprintf("combo-%02d-%s-%s-%s-digitset-%s-wrap-%s",
					combo, gapNames[gap[0]], gapNames[gap[1]], gapNames[gap[2]], digits, wrap.name)
				t.Run(name, func(t *testing.T) {
					input := wrap.prefix + generated + wrap.suffix
					got := maskCPFLikeDigits(input)
					want := wrap.prefix + wantMask + wrap.suffix
					if got != want {
						t.Errorf("maskCPFLikeDigits(%q) = %q, want %q", input, got, want)
					}
					if strings.Contains(got, generated) {
						t.Errorf("generated sequence %q survives in output %q", generated, got)
					}
					if strings.Contains(got, digits) {
						t.Errorf("generated digits %q survive in output %q", digits, got)
					}
					if twice := maskCPFLikeDigits(got); twice != got {
						t.Errorf("masking is not idempotent: once %q, twice %q (input %q)", got, twice, input)
					}
				})
			}
		}
	}
}

// maskCPFLikeDigits must be idempotent for every input: masking its own
// output never changes anything, which is also the statement that no
// CPF-like sequence survives in the output. Beyond the idempotence-only
// oracle, every fuzz input also deterministically derives a generated
// CPF-like sequence (11 digits in 3-3-3-2 groups with a random separator
// choice from {"", ".", "-", " "} per gap) wrapped in random non-digit
// prefix/suffix text, checked against an independent reference built
// here in the test: the output must equal prefix+expected-mask+suffix,
// contain neither the generated sequence nor its bare digits, and keep
// the prefix and suffix unchanged.
func FuzzMaskCPFLikeDigits(f *testing.F) {
	for _, seed := range []string{
		"111.111.111-11",
		"11111111111",
		"123 456 789 01",
		"9111.111.111-11",
		"9.111.111.111-11",
		"***.123.456-**",
		"111.111.111-11 222.222.222-22",
		"",
		"no digits",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		once := maskCPFLikeDigits(s)
		if twice := maskCPFLikeDigits(once); twice != once {
			t.Errorf("maskCPFLikeDigits is not idempotent for %q: once %q, twice %q", s, once, twice)
		}

		// Derive the generated case deterministically from s: seed a
		// small xorshift generator with an FNV-style hash of the input
		// bytes (the empty input just uses the hash offset basis).
		state := uint32(2166136261)
		for i := 0; i < len(s); i++ {
			state ^= uint32(s[i])
			state *= 16777619
		}
		next := func() uint32 {
			state ^= state << 13
			state ^= state >> 7
			state ^= state << 17
			return state
		}

		digits := make([]byte, 11)
		for i := range digits {
			digits[i] = byte('0' + next()%10)
		}
		gaps := []string{"", ".", "-", " "}
		gap := []string{gaps[next()%uint32(len(gaps))], gaps[next()%uint32(len(gaps))], gaps[next()%uint32(len(gaps))]}
		// Build the sequence with strings.Join over a slice rather than
		// array concatenation (see TestTxMaskCPFLikeAllGapCombinations
		// for the deterministic coverage of every gap choice).
		parts := []string{
			string(digits[0:3]), gap[0],
			string(digits[3:6]), gap[1],
			string(digits[6:9]), gap[2],
			string(digits[9:11]),
		}
		generated := strings.Join(parts, "")
		hasSeparator := gap[0] != "" || gap[1] != "" || gap[2] != ""
		expectedMask := "***********"
		if hasSeparator {
			expectedMask = "***.***.***-**"
		}

		// Random non-digit wrapping text: no pool entry ends or starts
		// with a digit, so the generated sequence sits at a non-digit
		// boundary on both sides (or a string boundary).
		prefixes := []string{"", "PIX ", "a", "ref:", "café "}
		suffixes := []string{"", " end", "b", ",ok", " 🎉"}
		prefix := prefixes[next()%uint32(len(prefixes))]
		suffix := suffixes[next()%uint32(len(suffixes))]

		input := prefix + generated + suffix
		got := maskCPFLikeDigits(input)
		if strings.Contains(got, generated) {
			t.Errorf("generated sequence %q survives in output %q (input %q, derived from %q)", generated, got, input, s)
		}
		if strings.Contains(got, string(digits)) {
			t.Errorf("generated digits %q survive in output %q (input %q, derived from %q)", digits, got, input, s)
		}
		if !strings.HasPrefix(got, prefix) || !strings.HasSuffix(got, suffix) {
			t.Errorf("prefix/suffix changed: output %q, want prefix %q and suffix %q (input %q)", got, prefix, suffix, input)
		}
		if want := prefix + expectedMask + suffix; got != want {
			t.Errorf("maskCPFLikeDigits(%q) = %q, want %q (generated %q from %q)", input, got, want, generated, s)
		}
		if twice := maskCPFLikeDigits(got); twice != got {
			t.Errorf("masking the generated output is not idempotent: once %q, twice %q (input %q)", got, twice, input)
		}
	})
}
