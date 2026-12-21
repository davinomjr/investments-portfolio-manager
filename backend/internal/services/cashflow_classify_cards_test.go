package services

import (
	"testing"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// cardClassifyClasses maps one Pluggy category id per class. Non-spending classes
// carry a "Shopping" category on purpose: only a spending class may supply it to a card row.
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

// cardClassifyUnknownID is absent from cardClassifyClasses.
const cardClassifyUnknownID = "cat-unknown"

func cardClassifyRow(categoryID, typ, status, date string, amount float64, brl *float64) cashflowRow {
	return cashflowRow{
		ID:                    "cf-card-row",
		AccountID:             "cf-card-account",
		Date:                  date,
		Description:           testfixture.Description("card row"),
		Type:                  typ,
		Status:                status,
		Amount:                amount,
		AmountAccountCurrency: brl,
		PluggyCategoryID:      categoryID,
	}
}

func cardClassifyStr(v string) *string { return &v }

func cardClassifyWithSource(row cashflowRow, sourceClass string, ownTransfer bool) cashflowRow {
	row.SourceClass = sourceClass
	row.OwnTransfer = ownTransfer
	return row
}

// cardClassifyAllIDs returns every class key plus one id that has no mapping.
func cardClassifyAllIDs() []string {
	classes := cardClassifyClasses()
	ids := make([]string, 0, len(classes)+1)
	for id := range classes {
		ids = append(ids, id)
	}
	return append(ids, cardClassifyUnknownID)
}

func TestCashflowCardRulesEveryClass(t *testing.T) {
	classes := cardClassifyClasses()
	const today = "2026-05-20"

	for _, id := range cardClassifyAllIDs() {
		entry, mapped := classes[id]
		wantCategory, wantReason := "Uncategorized", "uncategorized"
		if mapped && entry.Class == "spending" && entry.Category != "" {
			wantCategory, wantReason = entry.Category, ""
		}

		t.Run(id+"/DEBIT", func(t *testing.T) {
			got := classifyCashflow(cashflowInput{
				Row:         cardClassifyRow(id, "DEBIT", "POSTED", "2026-05-15", 50, nil),
				AccountType: "CREDIT",
				Classes:     classes,
				Today:       today,
			})
			if got.Bucket != bucketSpending || got.Sub != "" {
				t.Fatalf("bucket = %q sub = %q, want spending", got.Bucket, got.Sub)
			}
			if got.Cents != -5000 {
				t.Errorf("cents = %d, want -5000", got.Cents)
			}
			if got.Category != wantCategory || got.ReviewReason != wantReason {
				t.Errorf("category = %q reason = %q, want %q %q", got.Category, got.ReviewReason, wantCategory, wantReason)
			}
		})

		t.Run(id+"/CREDIT", func(t *testing.T) {
			got := classifyCashflow(cashflowInput{
				Row:         cardClassifyRow(id, "CREDIT", "POSTED", "2026-05-15", -80, nil),
				AccountType: "CREDIT",
				Classes:     classes,
				Today:       today,
			})
			if mapped && (entry.Class == "card_payment" || entry.Class == "cash_transfer") {
				if got.Bucket != bucketMove || got.Sub != "card_payment" {
					t.Fatalf("bucket = %q sub = %q, want move card_payment", got.Bucket, got.Sub)
				}
				if got.Cents != 8000 {
					t.Errorf("cents = %d, want 8000", got.Cents)
				}
				return
			}
			if got.Bucket != bucketSpending || got.Sub != "" {
				t.Fatalf("bucket = %q sub = %q, want spending", got.Bucket, got.Sub)
			}
			if got.Cents != 8000 {
				t.Errorf("cents = %d, want 8000", got.Cents)
			}
			if got.Category != wantCategory || got.ReviewReason != wantReason {
				t.Errorf("category = %q reason = %q, want %q %q", got.Category, got.ReviewReason, wantCategory, wantReason)
			}
		})
	}
}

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
		{
			name: "card debit with unmapped class and owner category takes the owner category",
			input: cashflowInput{
				Row:         cardClassifyRow(cardClassifyUnknownID, "DEBIT", "POSTED", "2026-05-15", 50, nil),
				AccountType: "CREDIT",
				Override:    &cashflowOverride{Category: "Travel"},
				Classes:     classes,
				Today:       today,
			},
			bucket: bucketSpending, cat: "Travel", reason: "uncategorized", cents: -5000,
		},
		{
			name: "card debit with spending class and owner category takes the owner category",
			input: cashflowInput{
				Row:         cardClassifyRow("cat-spending", "DEBIT", "POSTED", "2026-05-15", 50, nil),
				AccountType: "CREDIT",
				Override:    &cashflowOverride{Category: "Travel"},
				Classes:     classes,
				Today:       today,
			},
			bucket: bucketSpending, cat: "Travel", reason: "", cents: -5000,
		},
		{
			name: "card credit with spending class and owner category takes the owner category",
			input: cashflowInput{
				Row:         cardClassifyRow("cat-spending", "CREDIT", "POSTED", "2026-05-15", -80, nil),
				AccountType: "CREDIT",
				Override:    &cashflowOverride{Category: "Travel"},
				Classes:     classes,
				Today:       today,
			},
			bucket: bucketSpending, cat: "Travel", reason: "", cents: 8000,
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
				Row:         cardClassifyRow("cat-spending", "DEBIT", "POSTED", "2026-05-15", 100, cashflowTestF64(512.34)),
				AccountType: "CREDIT",
				Classes:     classes,
				Today:       today,
			},
			bucket: bucketSpending, cat: "Shopping", reason: "", cents: -51234,
		},
		{
			name: "foreign card refund uses the account-currency amount",
			input: cashflowInput{
				Row:         cardClassifyRow("cat-spending", "CREDIT", "POSTED", "2026-05-15", -80, cashflowTestF64(-401.50)),
				AccountType: "CREDIT",
				Classes:     classes,
				Today:       today,
			},
			bucket: bucketSpending, cat: "Shopping", reason: "", cents: 40150,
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

func TestCashflowCardBankOnlyFieldsIgnored(t *testing.T) {
	classes := cardClassifyClasses()
	sources := []string{"salary", "rsu", "other_income", "own_connected", "own_elsewhere"}

	for _, id := range cardClassifyAllIDs() {
		for _, typ := range []string{"DEBIT", "CREDIT"} {
			plain := cardClassifyRow(id, typ, "POSTED", "2026-05-15", 50, nil)
			base := classifyCashflow(cashflowInput{Row: plain, AccountType: "CREDIT", Classes: classes, Today: "2026-05-20"})

			for _, source := range sources {
				row := cardClassifyWithSource(plain, source, true)
				got := classifyCashflow(cashflowInput{Row: row, AccountType: "CREDIT", Classes: classes, Today: "2026-05-20"})
				if got != base {
					t.Errorf("%s %s source %q with own transfer = %+v, want %+v", id, typ, source, got, base)
				}
			}
		}
	}
}
