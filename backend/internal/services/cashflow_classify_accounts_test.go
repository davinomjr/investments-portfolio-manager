package services

import (
	"fmt"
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

// The grid pins rule order: for every bank row shape the own-account source and
// the owner's class decide the result, whichever rule happens to run first.
func TestCashflowBankRuleOrderGrid(t *testing.T) {
	shapes := []struct {
		typ    string
		amount float64
	}{{"DEBIT", -100}, {"CREDIT", 100}}
	sources := []string{"", "own_connected", "own_elsewhere"}
	classes := []string{
		"spending", "income", "card_payment", "cash_transfer", "generic_transfer",
		"same_person_transfer", "exchange", "investment_move", "automatic_sweep",
		"investment_income", "investment_tax", "",
	}
	// Classes that rule 9 must hold as not counted yet when the source is own_elsewhere.
	heldByOwnElsewhere := map[string]bool{
		"spending": true, "income": true, "cash_transfer": true, "generic_transfer": true,
		"same_person_transfer": true, "exchange": true, "": true,
	}
	// Classes that rule 8 must move as own transfers when the source is own_connected.
	movedByOwnConnected := heldByOwnElsewhere

	for _, shape := range shapes {
		for _, src := range sources {
			for _, ownFlag := range []bool{false, true} {
				for _, class := range classes {
					category := ""
					switch class {
					case "spending":
						category = "Groceries"
					case "income":
						category = "Bonus"
					}
					name := fmt.Sprintf("%s/%s/flag=%t/%s", shape.typ, src, ownFlag, class)
					if class == "" {
						name = fmt.Sprintf("%s/%s/flag=%t/unknown_id", shape.typ, src, ownFlag)
					}
					t.Run(name, func(t *testing.T) {
						in := cashflowAcctInput(shape.typ, src, class, category, shape.amount)
						in.Row.OwnTransfer = ownFlag
						got := classifyCashflow(in)

						if got.Bucket == bucketMove && got.Category != "" {
							t.Fatalf("move with category %q, want empty", got.Category)
						}
						if got.Bucket == bucketIncome && (class != "income" || src != "") {
							t.Fatalf("bucket income for class %q source %q, want income only for an income class without own source", class, src)
						}
						if src == "own_elsewhere" && got.Bucket == bucketMove && got.Sub == "own_transfer" {
							t.Fatalf("own_elsewhere became an own transfer")
						}
						if src == "own_elsewhere" && heldByOwnElsewhere[class] {
							if got.Bucket != bucketNotCounted || got.ReviewReason != "own_account_elsewhere" {
								t.Fatalf("got bucket %q reason %q, want not_counted_yet own_account_elsewhere", got.Bucket, got.ReviewReason)
							}
						}
						if src == "own_connected" && movedByOwnConnected[class] {
							if got.Bucket != bucketMove || got.Sub != "own_transfer" {
								t.Fatalf("got bucket %q sub %q, want move own_transfer", got.Bucket, got.Sub)
							}
						}
						switch class {
						case "card_payment", "automatic_sweep", "investment_tax":
							if got.Bucket != bucketMove || got.Sub != class {
								t.Fatalf("got bucket %q sub %q, want move %s", got.Bucket, got.Sub, class)
							}
						case "investment_move":
							want := "investment_out"
							if shape.amount < 0 {
								want = "investment_in"
							}
							if got.Bucket != bucketMove || got.Sub != want {
								t.Fatalf("got bucket %q sub %q, want move %s", got.Bucket, got.Sub, want)
							}
						case "investment_income":
							if got.Bucket != bucketInvestmentIncome {
								t.Fatalf("got bucket %q, want investment_income", got.Bucket)
							}
						}
					})
				}
			}
		}
	}
}

func TestCashflowOwnElsewhereHoldsSpendingAndSamePerson(t *testing.T) {
	tests := []struct {
		name  string
		input cashflowInput
	}{
		{
			name:  "own elsewhere with same person transfer class is not counted yet",
			input: cashflowAcctInput("CREDIT", "own_elsewhere", "same_person_transfer", "", 75),
		},
		{
			name:  "own elsewhere with spending class is not counted yet",
			input: cashflowAcctInput("DEBIT", "own_elsewhere", "spending", "Groceries", -40),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyCashflow(tc.input)
			if got.Bucket != bucketNotCounted || got.Category != "Uncategorized" || got.ReviewReason != "own_account_elsewhere" {
				t.Fatalf("got bucket %q category %q reason %q, want not_counted_yet Uncategorized own_account_elsewhere",
					got.Bucket, got.Category, got.ReviewReason)
			}
		})
	}
}

// An empty mapped category does not supply one, so the row falls back.
// The owner's category override wins over a mapped category.
func TestCashflowRemainderCategories(t *testing.T) {
	withOverride := func(in cashflowInput, category string) cashflowInput {
		in.Override = &cashflowOverride{Category: category}
		return in
	}
	tests := []struct {
		name         string
		input        cashflowInput
		wantBucket   cashflowBucket
		wantCategory string
		wantReason   string
		wantCents    int64
	}{
		{
			name:         "spending class with empty mapped category falls back",
			input:        cashflowAcctInput("DEBIT", "", "spending", "", -40),
			wantBucket:   bucketSpending,
			wantCategory: "Uncategorized",
			wantReason:   "uncategorized",
			wantCents:    -4000,
		},
		{
			name:         "income credit with empty mapped category falls back",
			input:        cashflowAcctInput("CREDIT", "", "income", "", 1000),
			wantBucket:   bucketSpending,
			wantCategory: "Uncategorized",
			wantReason:   "uncategorized",
			wantCents:    100000,
		},
		{
			name:         "owner override beats mapped category on a spending row",
			input:        withOverride(cashflowAcctInput("DEBIT", "", "spending", "Dining", -40), "Groceries"),
			wantBucket:   bucketSpending,
			wantCategory: "Groceries",
			wantCents:    -4000,
		},
		{
			name:         "generic transfer debit takes the owner override category",
			input:        withOverride(cashflowAcctInput("DEBIT", "", "generic_transfer", "", -120), "Groceries"),
			wantBucket:   bucketSpending,
			wantCategory: "Groceries",
			wantReason:   "bank_transfers",
			wantCents:    -12000,
		},
		{
			name:         "generic transfer credit takes the owner override category",
			input:        withOverride(cashflowAcctInput("CREDIT", "", "generic_transfer", "", 120), "Groceries"),
			wantBucket:   bucketSpending,
			wantCategory: "Groceries",
			wantReason:   "bank_transfers",
			wantCents:    12000,
		},
		{
			name:         "cash transfer debit takes the owner override category",
			input:        withOverride(cashflowAcctInput("DEBIT", "", "cash_transfer", "", -120), "Groceries"),
			wantBucket:   bucketSpending,
			wantCategory: "Groceries",
			wantReason:   "bank_transfers",
			wantCents:    -12000,
		},
		{
			name:         "unknown id takes the owner override category in the fallback",
			input:        withOverride(cashflowAcctInput("DEBIT", "", "", "", -10), "Groceries"),
			wantBucket:   bucketSpending,
			wantCategory: "Groceries",
			wantReason:   "uncategorized",
			wantCents:    -1000,
		},
		{
			name:         "own elsewhere keeps Uncategorized despite an override",
			input:        withOverride(cashflowAcctInput("CREDIT", "own_elsewhere", "", "", 500), "Groceries"),
			wantBucket:   bucketNotCounted,
			wantCategory: "Uncategorized",
			wantReason:   "own_account_elsewhere",
			wantCents:    50000,
		},
		{
			name:         "exchange keeps Uncategorized despite an override",
			input:        withOverride(cashflowAcctInput("DEBIT", "", "exchange", "", -300), "Groceries"),
			wantBucket:   bucketNotCounted,
			wantCategory: "Uncategorized",
			wantReason:   "exchange",
			wantCents:    -30000,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyCashflow(tc.input)
			if got.Bucket != tc.wantBucket || got.Category != tc.wantCategory || got.ReviewReason != tc.wantReason || got.Cents != tc.wantCents {
				t.Fatalf("got bucket %q category %q reason %q cents %d; want bucket %q category %q reason %q cents %d",
					got.Bucket, got.Category, got.ReviewReason, got.Cents,
					tc.wantBucket, tc.wantCategory, tc.wantReason, tc.wantCents)
			}
		})
	}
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
			name:       "own connected with investment move class on a debit is an investment in move",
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
