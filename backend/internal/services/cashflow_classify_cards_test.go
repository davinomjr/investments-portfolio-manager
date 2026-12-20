package services

import (
	"testing"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// cardClassifyClasses maps one Pluggy category id per class. Non-spending classes
// carry a "Shopping" category on purpose: only the spending class may supply it to a card row.
func cardClassifyClasses() map[string]cashflowClassEntry {
	return map[string]cashflowClassEntry{
		"cat-card-payment":        {Class: "card_payment", Category: "Shopping"},
		"cat-investment-tax":      {Class: "investment_tax", Category: "Shopping"},
		"cat-investment-income":   {Class: "investment_income", Category: "Shopping"},
		"cat-automatic-sweep":     {Class: "automatic_sweep", Category: "Shopping"},
		"cat-investment-move":     {Class: "investment_move", Category: "Shopping"},
		"cat-exchange":            {Class: "exchange", Category: "Shopping"},
		"cat-generic-transfer":    {Class: "generic_transfer", Category: "Shopping"},
		"cat-cash-transfer":       {Class: "cash_transfer", Category: "Shopping"},
		"cat-income":              {Class: "income", Category: "Shopping"},
		"cat-spending":            {Class: "spending", Category: "Shopping"},
		"cat-same-person":         {Class: "same_person_transfer", Category: "Shopping"},
		"cat-spending-no-mapping": {Class: "spending"},
	}
}

func cardClassifyRow(id, typ, status, date string, amount float64, brl *float64) cashflowRow {
	return cashflowRow{
		ID:                    "cf-card-row",
		AccountID:             "cf-card-account",
		Date:                  date,
		Description:           testfixture.Description("card row"),
		Type:                  typ,
		Status:                status,
		Amount:                amount,
		AmountAccountCurrency: brl,
		PluggyCategoryID:      id,
	}
}

func cardClassifyF64(v float64) *float64 { return &v }

func cardClassifyStr(v string) *string { return &v }

func TestCashflowCardRules(t *testing.T) {
	classes := cardClassifyClasses()
	const today = "2026-05-20"

	tests := []struct {
		name   string
		input  cashflowInput
		bucket cashflowBucket
		sub    string
		cat    string
		reason string
		cents  int64
	}{
		// Card debits (purchases) are spending for every class.
		{
			name:   "card debit with card_payment class is spending",
			input:  cashflowInput{Row: cardClassifyRow("cat-card-payment", "DEBIT", "POSTED", "2026-05-15", 50, nil), AccountType: "CREDIT", Classes: classes, Today: today},
			bucket: bucketSpending, cat: "Uncategorized", reason: "uncategorized", cents: -5000,
		},
		{
			name:   "card debit with investment_tax class is spending",
			input:  cashflowInput{Row: cardClassifyRow("cat-investment-tax", "DEBIT", "POSTED", "2026-05-15", 50, nil), AccountType: "CREDIT", Classes: classes, Today: today},
			bucket: bucketSpending, cat: "Uncategorized", reason: "uncategorized", cents: -5000,
		},
		{
			name:   "card debit with investment_income class is spending",
			input:  cashflowInput{Row: cardClassifyRow("cat-investment-income", "DEBIT", "POSTED", "2026-05-15", 50, nil), AccountType: "CREDIT", Classes: classes, Today: today},
			bucket: bucketSpending, cat: "Uncategorized", reason: "uncategorized", cents: -5000,
		},
		{
			name:   "card debit with automatic_sweep class is spending",
			input:  cashflowInput{Row: cardClassifyRow("cat-automatic-sweep", "DEBIT", "POSTED", "2026-05-15", 50, nil), AccountType: "CREDIT", Classes: classes, Today: today},
			bucket: bucketSpending, cat: "Uncategorized", reason: "uncategorized", cents: -5000,
		},
		{
			name:   "card debit with investment_move class is spending",
			input:  cashflowInput{Row: cardClassifyRow("cat-investment-move", "DEBIT", "POSTED", "2026-05-15", 50, nil), AccountType: "CREDIT", Classes: classes, Today: today},
			bucket: bucketSpending, cat: "Uncategorized", reason: "uncategorized", cents: -5000,
		},
		{
			name:   "card debit with exchange class is spending",
			input:  cashflowInput{Row: cardClassifyRow("cat-exchange", "DEBIT", "POSTED", "2026-05-15", 50, nil), AccountType: "CREDIT", Classes: classes, Today: today},
			bucket: bucketSpending, cat: "Uncategorized", reason: "uncategorized", cents: -5000,
		},
		{
			name:   "card debit with generic_transfer class is spending",
			input:  cashflowInput{Row: cardClassifyRow("cat-generic-transfer", "DEBIT", "POSTED", "2026-05-15", 50, nil), AccountType: "CREDIT", Classes: classes, Today: today},
			bucket: bucketSpending, cat: "Uncategorized", reason: "uncategorized", cents: -5000,
		},
		{
			name:   "card debit with cash_transfer class is spending",
			input:  cashflowInput{Row: cardClassifyRow("cat-cash-transfer", "DEBIT", "POSTED", "2026-05-15", 50, nil), AccountType: "CREDIT", Classes: classes, Today: today},
			bucket: bucketSpending, cat: "Uncategorized", reason: "uncategorized", cents: -5000,
		},
		{
			name:   "card debit with income class is spending",
			input:  cashflowInput{Row: cardClassifyRow("cat-income", "DEBIT", "POSTED", "2026-05-15", 50, nil), AccountType: "CREDIT", Classes: classes, Today: today},
			bucket: bucketSpending, cat: "Uncategorized", reason: "uncategorized", cents: -5000,
		},
		{
			name:   "card debit with same_person_transfer class is spending",
			input:  cashflowInput{Row: cardClassifyRow("cat-same-person", "DEBIT", "POSTED", "2026-05-15", 50, nil), AccountType: "CREDIT", Classes: classes, Today: today},
			bucket: bucketSpending, cat: "Uncategorized", reason: "uncategorized", cents: -5000,
		},
		{
			name:   "card debit with unknown category id is spending",
			input:  cashflowInput{Row: cardClassifyRow("cat-unknown", "DEBIT", "POSTED", "2026-05-15", 50, nil), AccountType: "CREDIT", Classes: classes, Today: today},
			bucket: bucketSpending, cat: "Uncategorized", reason: "uncategorized", cents: -5000,
		},
		{
			name:   "card debit with spending class and mapped category takes that category",
			input:  cashflowInput{Row: cardClassifyRow("cat-spending", "DEBIT", "POSTED", "2026-05-15", 50, nil), AccountType: "CREDIT", Classes: classes, Today: today},
			bucket: bucketSpending, cat: "Shopping", reason: "", cents: -5000,
		},
		{
			name:   "card debit with spending class and no mapped category is uncategorized",
			input:  cashflowInput{Row: cardClassifyRow("cat-spending-no-mapping", "DEBIT", "POSTED", "2026-05-15", 50, nil), AccountType: "CREDIT", Classes: classes, Today: today},
			bucket: bucketSpending, cat: "Uncategorized", reason: "uncategorized", cents: -5000,
		},
		{
			name: "card debit with unmapped class and owner category takes the owner category",
			input: cashflowInput{
				Row:         cardClassifyRow("cat-unknown", "DEBIT", "POSTED", "2026-05-15", 50, nil),
				AccountType: "CREDIT",
				Override:    &cashflowOverride{Category: "Travel"},
				Classes:     classes,
				Today:       today,
			},
			bucket: bucketSpending, cat: "Travel", reason: "uncategorized", cents: -5000,
		},
		{
			name: "card debit with kind override move still wins",
			input: cashflowInput{
				Row:         cardClassifyRow("cat-spending", "DEBIT", "POSTED", "2026-05-15", 50, nil),
				AccountType: "CREDIT",
				Override:    &cashflowOverride{Kind: cardClassifyStr("move")},
				Classes:     classes,
				Today:       today,
			},
			bucket: bucketMove, sub: "other_manual", cents: -5000,
		},
		{
			name: "future pending card debit is committed",
			input: cashflowInput{
				Row:         cardClassifyRow("cat-spending", "DEBIT", "PENDING", "2026-06-02", 50, nil),
				AccountType: "CREDIT",
				Classes:     classes,
				Today:       today,
			},
			bucket: bucketCommitted, cat: "Shopping", cents: -5000,
		},
		{
			name: "future pending card debit stays committed under a kind override",
			input: cashflowInput{
				Row:         cardClassifyRow("cat-spending", "DEBIT", "PENDING", "2026-06-02", 50, nil),
				AccountType: "CREDIT",
				Override:    &cashflowOverride{Kind: cardClassifyStr("income")},
				Classes:     classes,
				Today:       today,
			},
			bucket: bucketCommitted, cat: "Shopping", cents: -5000,
		},
		{
			name: "foreign card purchase uses the account-currency amount",
			input: cashflowInput{
				Row:         cardClassifyRow("cat-spending", "DEBIT", "POSTED", "2026-05-15", 100, cardClassifyF64(512.34)),
				AccountType: "CREDIT",
				Classes:     classes,
				Today:       today,
			},
			bucket: bucketSpending, cat: "Shopping", reason: "", cents: -51234,
		},

		// Card credits: payments move, refunds reduce spending, nothing is income.
		{
			name:   "card credit with card_payment class is a card_payment move",
			input:  cashflowInput{Row: cardClassifyRow("cat-card-payment", "CREDIT", "POSTED", "2026-05-15", -500, nil), AccountType: "CREDIT", Classes: classes, Today: today},
			bucket: bucketMove, sub: "card_payment", cents: 50000,
		},
		{
			name:   "card credit with cash_transfer class is a card_payment move",
			input:  cashflowInput{Row: cardClassifyRow("cat-cash-transfer", "CREDIT", "POSTED", "2026-05-15", -500, nil), AccountType: "CREDIT", Classes: classes, Today: today},
			bucket: bucketMove, sub: "card_payment", cents: 50000,
		},
		{
			name:   "card credit with spending class is a refund in the mapped category",
			input:  cashflowInput{Row: cardClassifyRow("cat-spending", "CREDIT", "POSTED", "2026-05-15", -80, nil), AccountType: "CREDIT", Classes: classes, Today: today},
			bucket: bucketSpending, cat: "Shopping", reason: "", cents: 8000,
		},
		{
			name:   "card credit with income class is spending uncategorized, not income",
			input:  cashflowInput{Row: cardClassifyRow("cat-income", "CREDIT", "POSTED", "2026-05-15", -80, nil), AccountType: "CREDIT", Classes: classes, Today: today},
			bucket: bucketSpending, cat: "Uncategorized", reason: "uncategorized", cents: 8000,
		},
		{
			name:   "card credit with investment_move class is spending uncategorized, not income",
			input:  cashflowInput{Row: cardClassifyRow("cat-investment-move", "CREDIT", "POSTED", "2026-05-15", -80, nil), AccountType: "CREDIT", Classes: classes, Today: today},
			bucket: bucketSpending, cat: "Uncategorized", reason: "uncategorized", cents: 8000,
		},
		{
			name:   "card credit with exchange class is spending uncategorized, not income",
			input:  cashflowInput{Row: cardClassifyRow("cat-exchange", "CREDIT", "POSTED", "2026-05-15", -80, nil), AccountType: "CREDIT", Classes: classes, Today: today},
			bucket: bucketSpending, cat: "Uncategorized", reason: "uncategorized", cents: 8000,
		},
		{
			name:   "card credit with unknown category id is spending uncategorized, not income",
			input:  cashflowInput{Row: cardClassifyRow("cat-unknown", "CREDIT", "POSTED", "2026-05-15", -80, nil), AccountType: "CREDIT", Classes: classes, Today: today},
			bucket: bucketSpending, cat: "Uncategorized", reason: "uncategorized", cents: 8000,
		},
		{
			name: "foreign card refund uses the account-currency amount",
			input: cashflowInput{
				Row:         cardClassifyRow("cat-spending", "CREDIT", "POSTED", "2026-05-15", -80, cardClassifyF64(-401.50)),
				AccountType: "CREDIT",
				Classes:     classes,
				Today:       today,
			},
			bucket: bucketSpending, cat: "Shopping", reason: "", cents: 40150,
		},

		// Source classes and the own-transfer flag are bank-only.
		{
			name: "salary source class on a card row changes nothing",
			input: cashflowInput{
				Row:         withSourceAndOwn(cardClassifyRow("cat-spending", "DEBIT", "POSTED", "2026-05-15", 50, nil), "salary", false),
				AccountType: "CREDIT",
				Classes:     classes,
				Today:       today,
			},
			bucket: bucketSpending, cat: "Shopping", reason: "", cents: -5000,
		},
		{
			name: "own-transfer flag on a card row changes nothing",
			input: cashflowInput{
				Row:         withSourceAndOwn(cardClassifyRow("cat-spending", "CREDIT", "POSTED", "2026-05-15", -80, nil), "", true),
				AccountType: "CREDIT",
				Classes:     classes,
				Today:       today,
			},
			bucket: bucketSpending, cat: "Shopping", reason: "", cents: 8000,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := classifyCashflow(tt.input)
			if got.Bucket != tt.bucket {
				t.Errorf("bucket = %q, want %q", got.Bucket, tt.bucket)
			}
			if got.Sub != tt.sub {
				t.Errorf("sub = %q, want %q", got.Sub, tt.sub)
			}
			if got.Category != tt.cat {
				t.Errorf("category = %q, want %q", got.Category, tt.cat)
			}
			if got.ReviewReason != tt.reason {
				t.Errorf("review reason = %q, want %q", got.ReviewReason, tt.reason)
			}
			if got.Cents != tt.cents {
				t.Errorf("cents = %d, want %d", got.Cents, tt.cents)
			}
		})
	}
}

// Same row with and without the bank-only fields must classify identically.
func TestCashflowCardBankOnlyFieldsIgnored(t *testing.T) {
	classes := cardClassifyClasses()
	plain := cardClassifyRow("cat-same-person", "DEBIT", "POSTED", "2026-05-15", 50, nil)
	base := classifyCashflow(cashflowInput{Row: plain, AccountType: "CREDIT", Classes: classes, Today: "2026-05-20"})

	for _, row := range []cashflowRow{
		withSourceAndOwn(plain, "salary", false),
		withSourceAndOwn(plain, "own_connected", true),
		withSourceAndOwn(plain, "", true),
	} {
		got := classifyCashflow(cashflowInput{Row: row, AccountType: "CREDIT", Classes: classes, Today: "2026-05-20"})
		if got != base {
			t.Errorf("classification with bank-only fields = %+v, want %+v", got, base)
		}
	}
}

func withSourceAndOwn(row cashflowRow, sourceClass string, ownTransfer bool) cashflowRow {
	row.SourceClass = sourceClass
	row.OwnTransfer = ownTransfer
	return row
}
