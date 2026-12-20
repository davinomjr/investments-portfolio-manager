package services

import (
	"testing"

	"investments-portfolio-manager/backend/internal/testfixture"
)

const cashflowAcctCategoryID = "cf-acct-category"

// cashflowAcctInput builds a BANK row. An empty class leaves the category id unmapped.
func cashflowAcctInput(typ, sourceClass, class, category string, amount float64) cashflowInput {
	in := cashflowInput{
		Row: cashflowRow{
			ID:               "cf-acct-row",
			AccountID:        "cf-acct-account",
			Date:             "2026-05-10",
			Description:      testfixture.Description("cashflow account row"),
			Type:             typ,
			Status:           "POSTED",
			PluggyCategoryID: cashflowAcctCategoryID,
			SourceClass:      sourceClass,
			Amount:           amount,
		},
		AccountType: "BANK",
		Today:       "2026-05-15",
	}
	if class != "" {
		in.Classes = map[string]cashflowClassEntry{cashflowAcctCategoryID: {Class: class, Category: category}}
	}
	return in
}

func TestCashflowBankAccountRules(t *testing.T) {
	ownTransfer := func(in cashflowInput) cashflowInput { in.Row.OwnTransfer = true; return in }
	reviewPending := func(in cashflowInput) cashflowInput {
		in.Row.Status = "PENDING"
		in.Row.Date = "2026-05-16"
		return in
	}
	withOverride := func(kind string) func(cashflowInput) cashflowInput {
		return func(in cashflowInput) cashflowInput {
			in.Override = &cashflowOverride{Kind: cashflowSrcPtr(kind)}
			return in
		}
	}

	tests := []struct {
		name         string
		input        cashflowInput
		wantBucket   cashflowBucket
		wantSub      string
		wantCategory string
		wantReason   string
		wantCents    int64
	}{
		{
			name:       "own connected credit is an own transfer move",
			input:      cashflowAcctInput("CREDIT", "own_connected", "", "", 500),
			wantBucket: bucketMove, wantSub: "own_transfer", wantCents: 50000,
		},
		{
			name:       "own connected debit is an own transfer move",
			input:      cashflowAcctInput("DEBIT", "own_connected", "", "", -200),
			wantBucket: bucketMove, wantSub: "own_transfer", wantCents: -20000,
		},
		{
			name:         "own elsewhere credit is not counted yet",
			input:        cashflowAcctInput("CREDIT", "own_elsewhere", "", "", 500),
			wantBucket:   bucketNotCounted,
			wantCategory: "Uncategorized",
			wantReason:   "own_account_elsewhere",
			wantCents:    50000,
		},
		{
			name:         "own elsewhere debit is not counted yet",
			input:        cashflowAcctInput("DEBIT", "own_elsewhere", "", "", -200),
			wantBucket:   bucketNotCounted,
			wantCategory: "Uncategorized",
			wantReason:   "own_account_elsewhere",
			wantCents:    -20000,
		},
		{
			name:       "empty source with own transfer flag is an own transfer move",
			input:      ownTransfer(cashflowAcctInput("DEBIT", "", "", "", -75)),
			wantBucket: bucketMove, wantSub: "own_transfer", wantCents: -7500,
		},
		{
			name:       "empty source with same person transfer class is an own transfer move",
			input:      cashflowAcctInput("CREDIT", "", "same_person_transfer", "", 75),
			wantBucket: bucketMove, wantSub: "own_transfer", wantCents: 7500,
		},
		{
			name:         "own elsewhere source beats own transfer flag",
			input:        ownTransfer(cashflowAcctInput("DEBIT", "own_elsewhere", "", "", -75)),
			wantBucket:   bucketNotCounted,
			wantCategory: "Uncategorized",
			wantReason:   "own_account_elsewhere",
			wantCents:    -7500,
		},
		{
			name:       "own connected with investment move class stays an investment out move",
			input:      cashflowAcctInput("DEBIT", "own_connected", "investment_move", "", -200),
			wantBucket: bucketMove, wantSub: "investment_in", wantCents: -20000,
		},
		{
			name:       "own connected with card payment class stays a card payment",
			input:      cashflowAcctInput("DEBIT", "own_connected", "card_payment", "", -200),
			wantBucket: bucketMove, wantSub: "card_payment", wantCents: -20000,
		},
		{
			name:       "own elsewhere with investment move debit stays a move",
			input:      cashflowAcctInput("DEBIT", "own_elsewhere", "investment_move", "", -200),
			wantBucket: bucketMove, wantSub: "investment_in", wantCents: -20000,
		},
		{
			name:       "own elsewhere with investment move credit stays a move",
			input:      cashflowAcctInput("CREDIT", "own_elsewhere", "investment_move", "", 200),
			wantBucket: bucketMove, wantSub: "investment_out", wantCents: 20000,
		},
		{
			name:       "own elsewhere with automatic sweep stays a move",
			input:      cashflowAcctInput("DEBIT", "own_elsewhere", "automatic_sweep", "", -200),
			wantBucket: bucketMove, wantSub: "automatic_sweep", wantCents: -20000,
		},
		{
			name:       "own elsewhere with investment tax stays a move",
			input:      cashflowAcctInput("DEBIT", "own_elsewhere", "investment_tax", "", -200),
			wantBucket: bucketMove, wantSub: "investment_tax", wantCents: -20000,
		},
		{
			name:         "exchange credit is not counted yet",
			input:        cashflowAcctInput("CREDIT", "", "exchange", "", 300),
			wantBucket:   bucketNotCounted,
			wantCategory: "Uncategorized",
			wantReason:   "exchange",
			wantCents:    30000,
		},
		{
			name:         "exchange debit is not counted yet",
			input:        cashflowAcctInput("DEBIT", "", "exchange", "", -300),
			wantBucket:   bucketNotCounted,
			wantCategory: "Uncategorized",
			wantReason:   "exchange",
			wantCents:    -30000,
		},
		{
			name:         "generic transfer debit is spending with bank transfers reason",
			input:        cashflowAcctInput("DEBIT", "", "generic_transfer", "", -120),
			wantBucket:   bucketSpending,
			wantCategory: "Uncategorized",
			wantReason:   "bank_transfers",
			wantCents:    -12000,
		},
		{
			name:         "generic transfer credit reduces spending with bank transfers reason",
			input:        cashflowAcctInput("CREDIT", "", "generic_transfer", "", 120),
			wantBucket:   bucketSpending,
			wantCategory: "Uncategorized",
			wantReason:   "bank_transfers",
			wantCents:    12000,
		},
		{
			name:         "cash transfer debit is spending with bank transfers reason",
			input:        cashflowAcctInput("DEBIT", "", "cash_transfer", "", -120),
			wantBucket:   bucketSpending,
			wantCategory: "Uncategorized",
			wantReason:   "bank_transfers",
			wantCents:    -12000,
		},
		{
			name:         "cash transfer credit reduces spending with bank transfers reason",
			input:        cashflowAcctInput("CREDIT", "", "cash_transfer", "", 120),
			wantBucket:   bucketSpending,
			wantCategory: "Uncategorized",
			wantReason:   "bank_transfers",
			wantCents:    12000,
		},
		{
			name:         "spending debit uses the mapped category",
			input:        cashflowAcctInput("DEBIT", "", "spending", "Groceries", -40),
			wantBucket:   bucketSpending,
			wantCategory: "Groceries",
			wantCents:    -4000,
		},
		{
			name:         "spending credit is a refund in the same category",
			input:        cashflowAcctInput("CREDIT", "", "spending", "Groceries", 40),
			wantBucket:   bucketSpending,
			wantCategory: "Groceries",
			wantCents:    4000,
		},
		{
			name:         "income credit uses the mapped category",
			input:        cashflowAcctInput("CREDIT", "", "income", "Freelance", 1000),
			wantBucket:   bucketIncome,
			wantCategory: "Freelance",
			wantCents:    100000,
		},
		{
			name:         "income debit falls through to uncategorized",
			input:        cashflowAcctInput("DEBIT", "", "income", "Freelance", -50),
			wantBucket:   bucketSpending,
			wantCategory: "Uncategorized",
			wantReason:   "uncategorized",
			wantCents:    -5000,
		},
		{
			name:         "unknown class falls through to uncategorized",
			input:        cashflowAcctInput("CREDIT", "", "mystery_class", "", 10),
			wantBucket:   bucketSpending,
			wantCategory: "Uncategorized",
			wantReason:   "uncategorized",
			wantCents:    1000,
		},
		{
			name:         "unmapped category id falls through to uncategorized",
			input:        cashflowAcctInput("DEBIT", "", "", "", -10),
			wantBucket:   bucketSpending,
			wantCategory: "Uncategorized",
			wantReason:   "uncategorized",
			wantCents:    -1000,
		},
		{
			name:         "kind override beats own elsewhere",
			input:        withOverride("spending")(cashflowAcctInput("DEBIT", "own_elsewhere", "", "", -200)),
			wantBucket:   bucketSpending,
			wantCategory: "Uncategorized",
			wantCents:    -20000,
		},
		{
			name:       "kind override move beats exchange",
			input:      withOverride("move")(cashflowAcctInput("CREDIT", "", "exchange", "", 300)),
			wantBucket: bucketMove, wantSub: "other_manual", wantCents: 30000,
		},
		{
			name:         "pending future row stays committed over own connected",
			input:        reviewPending(cashflowAcctInput("DEBIT", "own_connected", "", "", -200)),
			wantBucket:   bucketCommitted,
			wantCategory: "Uncategorized",
			wantCents:    -20000,
		},
		{
			name:         "salary credit beats same person transfer class",
			input:        cashflowAcctInput("CREDIT", "salary", "same_person_transfer", "", 1000),
			wantBucket:   bucketIncome,
			wantCategory: "Salary",
			wantCents:    100000,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyCashflow(tc.input)
			if got.Bucket != tc.wantBucket || got.Sub != tc.wantSub || got.Category != tc.wantCategory ||
				got.ReviewReason != tc.wantReason || got.Cents != tc.wantCents {
				t.Fatalf("got bucket %q sub %q category %q reason %q cents %d; want bucket %q sub %q category %q reason %q cents %d",
					got.Bucket, got.Sub, got.Category, got.ReviewReason, got.Cents,
					tc.wantBucket, tc.wantSub, tc.wantCategory, tc.wantReason, tc.wantCents)
			}
		})
	}
}
