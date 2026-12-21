package testfixture

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const DescriptionPrefix = "FAKE TX: "

func Description(s string) string { return DescriptionPrefix + s }
func HasPrefix(s string) bool     { return strings.HasPrefix(s, DescriptionPrefix) }

type Helper interface {
	Helper()
	Fatalf(format string, args ...any)
}
type Row struct {
	ID                    string
	AccountID             string
	Date                  string
	Description           string
	Amount                float64
	AmountAccountCurrency *float64
	Type                  string
	Status                string
	PluggyCategoryID      string
	BillID                string
	OwnTransfer           int
}

func InsertTransaction(h Helper, db *sql.DB, r Row) error {
	h.Helper()
	if r.Description != "" && !HasPrefix(r.Description) {
		h.Fatalf("description %q lacks the %q prefix", r.Description, DescriptionPrefix)
		// testing.T.Fatalf never returns; this error covers helpers whose Fatalf does.
		return fmt.Errorf("description %q lacks the %q prefix", r.Description, DescriptionPrefix)
	}
	_, err := db.Exec(`INSERT INTO transactions
		(id, account_id, date, description, amount, amount_account_currency, type, status, pluggy_category_id, bill_id, own_transfer, synced_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`,
		r.ID, r.AccountID, r.Date, r.Description, r.Amount, r.AmountAccountCurrency, r.Type, r.Status, r.PluggyCategoryID, r.BillID, r.OwnTransfer)
	return err
}
func PluggyTransaction(h Helper, description string, amount float64) (string, error) {
	h.Helper()
	if description != "" && !HasPrefix(description) {
		h.Fatalf("description %q lacks the %q prefix", description, DescriptionPrefix)
		// testing.T.Fatalf never returns; this error covers helpers whose Fatalf does.
		return "", fmt.Errorf("description %q lacks the %q prefix", description, DescriptionPrefix)
	}
	data, err := json.Marshal(map[string]any{
		"description": description,
		"amount":      amount,
	})
	return string(data), err
}

// PluggyTxInput describes one fake Pluggy transaction. Description is a suffix:
// the fake prefix is added. Empty Status means POSTED. Empty party fields omit
// that party; a party with no fields omits paymentData entirely.
type PluggyTxInput struct {
	ID                      string
	Date                    string // YYYY-MM-DD
	Type                    string // CREDIT or DEBIT
	Status                  string
	Amount                  float64
	AmountInAccountCurrency *float64
	CategoryID              string
	Description             string
	PayerDocument           string
	PayerISPB               string
	ReceiverDocument        string
	ReceiverISPB            string
}

const (
	fakeTxDefaultStatus = "POSTED"
	fakeTxCurrency      = "BRL"
	fakeTxDocumentType  = "CPF"
	// The sync reads dates as RFC3339 and maps them to BRT; T03:00:00Z is BRT midnight.
	fakeTxTimeSuffix = "T03:00:00Z"
)

type fakeTxParty struct {
	DocumentNumber *fakeTxDocument `json:"documentNumber,omitempty"`
	ISPB           string          `json:"routingNumberISPB,omitempty"`
}

type fakeTxDocument struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

type fakeTxPaymentData struct {
	Payer    *fakeTxParty `json:"payer,omitempty"`
	Receiver *fakeTxParty `json:"receiver,omitempty"`
}

// FullPluggyTransaction returns the raw JSON of one transaction in the shape
// the accounts sync maps. The description always carries the fake prefix.
func FullPluggyTransaction(h Helper, in PluggyTxInput) (string, error) {
	h.Helper()
	if in.Type != "CREDIT" && in.Type != "DEBIT" {
		h.Fatalf("transaction type %q is neither CREDIT nor DEBIT", in.Type)
		return "", fmt.Errorf("transaction type %q is invalid", in.Type)
	}
	if _, err := time.Parse(time.DateOnly, in.Date); err != nil {
		h.Fatalf("transaction date %q is not YYYY-MM-DD", in.Date)
		return "", fmt.Errorf("transaction date %q is invalid", in.Date)
	}
	status := in.Status
	if status == "" {
		status = fakeTxDefaultStatus
	}
	type tx struct {
		ID                      string             `json:"id"`
		Date                    string             `json:"date"`
		Description             string             `json:"description"`
		CurrencyCode            string             `json:"currencyCode"`
		Amount                  float64            `json:"amount"`
		AmountInAccountCurrency *float64           `json:"amountInAccountCurrency,omitempty"`
		CategoryID              string             `json:"categoryId,omitempty"`
		Status                  string             `json:"status"`
		Type                    string             `json:"type"`
		PaymentData             *fakeTxPaymentData `json:"paymentData,omitempty"`
	}
	out := tx{
		ID:                      in.ID,
		Date:                    in.Date + fakeTxTimeSuffix,
		Description:             Description(in.Description),
		CurrencyCode:            fakeTxCurrency,
		Amount:                  in.Amount,
		AmountInAccountCurrency: in.AmountInAccountCurrency,
		CategoryID:              in.CategoryID,
		Status:                  status,
		Type:                    in.Type,
	}
	payer := fakeTxPartyOf(fakeTxDocumentType, in.PayerDocument, in.PayerISPB)
	receiver := fakeTxPartyOf(fakeTxDocumentType, in.ReceiverDocument, in.ReceiverISPB)
	if payer != nil || receiver != nil {
		out.PaymentData = &fakeTxPaymentData{Payer: payer, Receiver: receiver}
	}
	data, err := json.Marshal(out)
	return string(data), err
}

func fakeTxPartyOf(docType, document, ispb string) *fakeTxParty {
	if document == "" && ispb == "" {
		return nil
	}
	party := &fakeTxParty{ISPB: ispb}
	if document != "" {
		party.DocumentNumber = &fakeTxDocument{Type: docType, Value: document}
	}
	return party
}
