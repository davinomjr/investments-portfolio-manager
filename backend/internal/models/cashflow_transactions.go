package models

import "encoding/json"

// CashflowTransaction is one stored row with its classification. Cents is the cash effect
// on the owner (a card account's stored sign is already flipped).
type CashflowTransaction struct {
	ID          string `json:"id"`
	AccountID   string `json:"account_id"`
	Account     string `json:"account"`
	AccountType string `json:"account_type"`
	Date        string `json:"date"`
	Description string `json:"description"`
	Cents       int64  `json:"cents"`
	Bucket      string `json:"bucket"`
	// NaturalKind is the row's kind without the owner's override or the committed hold-out:
	// spending, income, move, investment_income, or "" when not counted yet.
	NaturalKind    string                       `json:"natural_kind"`
	Sub            string                       `json:"sub"`
	Category       string                       `json:"category"`
	ReviewReason   string                       `json:"review_reason"`
	EffectiveMonth string                       `json:"effective_month"`
	EffectiveDate  string                       `json:"effective_date"`
	Status         string                       `json:"status"`
	Override       *CashflowTransactionOverride `json:"override"`
	// RuleID is the id of the description rule that decided the row, or nil.
	RuleID *string `json:"rule_id"`
	// RuleMatch is that rule's match text, or nil. Authenticated responses only.
	RuleMatch *string `json:"rule_match"`
	// MoveTypes lists the move types this row can take, in display order; empty when it takes none.
	MoveTypes []string `json:"move_types"`
	// CardPurchase is true for a card debit, the only move row that may stay untyped.
	CardPurchase bool `json:"card_purchase"`
	// NoAmount is set when the row has no amount in reais. Its cents are written as null.
	NoAmount bool `json:"-"`
	// DollarCents is the dollar amount of a dollar row of a foreign account, signed; absent for other rows.
	DollarCents *int64 `json:"dollar_cents,omitempty"`
	// Rate is the stored buy rate the row converts with; absent when no rate exists.
	Rate *string `json:"rate,omitempty"`
	// RateProvisional is true while the rate is the last one before the row's day, until a later rate is stored.
	RateProvisional *bool `json:"rate_provisional,omitempty"`
}

// cashflowTransactionPlain drops the method set, so MarshalJSON can encode the same fields.
type cashflowTransactionPlain CashflowTransaction

// cashflowTransactionWire shadows the cents field: the outer tag wins over the embedded one.
type cashflowTransactionWire struct {
	cashflowTransactionPlain
	Cents *int64 `json:"cents"`
}

// wire is the JSON shape: cents is written as null when the row has no amount in reais, never zero.
func (t CashflowTransaction) wire() cashflowTransactionWire {
	w := cashflowTransactionWire{cashflowTransactionPlain: cashflowTransactionPlain(t)}
	if !t.NoAmount {
		cents := t.Cents
		w.Cents = &cents
	}
	return w
}

// MarshalJSON writes the transaction with cents as null when it has no amount in reais.
func (t CashflowTransaction) MarshalJSON() ([]byte, error) {
	return json.Marshal(t.wire())
}

// CashflowTransactionOverride is the owner's edit to one row. A nil field is unset.
type CashflowTransactionOverride struct {
	Category    string  `json:"category"`
	MonthOffset *int    `json:"month_offset"`
	Kind        *string `json:"kind"`
	Reviewed    *bool   `json:"reviewed"`
	// MoveType is the stored move type, nil when the move is untyped or the kind is not move.
	MoveType *string `json:"move_type"`
}

// CashflowTransactionsPage is one page of the row-level drill-down. Items is never nil.
type CashflowTransactionsPage struct {
	Items    []CashflowTransaction `json:"items"`
	Total    int                   `json:"total"`
	Page     int                   `json:"page"`
	PageSize int                   `json:"page_size"`
}
