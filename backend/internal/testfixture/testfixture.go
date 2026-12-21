package testfixture

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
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
