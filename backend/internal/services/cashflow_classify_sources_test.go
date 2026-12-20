package services

import (
	"testing"

	"investments-portfolio-manager/backend/internal/testfixture"
)

const cashflowSrcCategoryID = "cf-src-category"

func cashflowSrcRow(date, typ, status, sourceClass string, amount float64) cashflowRow {
	return cashflowRow{
		ID:               "cf-src-row",
		AccountID:        "cf-src-account",
		Date:             date,
		Description:      testfixture.Description("cashflow source row"),
		Type:             typ,
		Status:           status,
		PluggyCategoryID: cashflowSrcCategoryID,
		SourceClass:      sourceClass,
		Amount:           amount,
	}
}

func cashflowSrcPtr(s string) *string { return &s }

func cashflowSrcMapping(class, category string) map[string]cashflowClassEntry {
	return map[string]cashflowClassEntry{cashflowSrcCategoryID: {Class: class, Category: category}}
}

func cashflowSrcOverride(category string, kind *string) *cashflowOverride {
	return &cashflowOverride{Category: category, Kind: kind}
}

func TestCashflowSourcesCommitted(t *testing.T) {
	const today = "2026-05-15"
	tests := []struct {
		name         string
		input        cashflowInput
		wantMonth    string
		wantDate     string
		wantCategory string
		wantCents    int64
	}{
		{
			name:         "pending row dated after today is committed",
			input:        cashflowInput{Row: cashflowSrcRow("2026-05-16", "DEBIT", "PENDING", "", -42.10), AccountType: "BANK", Today: today},
			wantMonth:    "2026-05",
			wantDate:     "2026-05-16",
			wantCategory: "Uncategorized",
			wantCents:    -4210,
		},
		{
			name: "pending future salary credit is committed, not income",
			input: cashflowInput{
				Row:         cashflowSrcRow("2026-05-16", "CREDIT", "PENDING", "salary", 1000),
				AccountType: "BANK",
				Today:       today,
			},
			wantMonth:    "2026-05",
			wantDate:     "2026-05-16",
			wantCategory: "Uncategorized",
			wantCents:    100000,
		},
		{
			name: "pending future committed uses mapped spending category",
			input: cashflowInput{
				Row:         cashflowSrcRow("2026-05-16", "DEBIT", "PENDING", "", -10),
				AccountType: "BANK",
				Classes:     cashflowSrcMapping("spending", "Groceries"),
				Today:       today,
			},
			wantMonth:    "2026-05",
			wantDate:     "2026-05-16",
			wantCategory: "Groceries",
			wantCents:    -1000,
		},
		{
			name: "pending future committed uses override category first",
			input: cashflowInput{
				Row:         cashflowSrcRow("2026-05-16", "DEBIT", "PENDING", "", -10),
				AccountType: "BANK",
				Override:    cashflowSrcOverride("Travel", nil),
				Classes:     cashflowSrcMapping("spending", "Groceries"),
				Today:       today,
			},
			wantMonth:    "2026-05",
			wantDate:     "2026-05-16",
			wantCategory: "Travel",
			wantCents:    -1000,
		},
		{
			name: "committed row ignores mapped investment_move class",
			input: cashflowInput{
				Row:         cashflowSrcRow("2026-05-16", "DEBIT", "PENDING", "", -10),
				AccountType: "BANK",
				Classes:     cashflowSrcMapping("investment_move", "Transfers"),
				Today:       today,
			},
			wantMonth:    "2026-05",
			wantDate:     "2026-05-16",
			wantCategory: "Uncategorized",
			wantCents:    -1000,
		},
		{
			name: "kind override does not stop a future pending row being committed",
			input: cashflowInput{
				Row:         cashflowSrcRow("2026-05-16", "DEBIT", "PENDING", "", -10),
				AccountType: "BANK",
				Override:    &cashflowOverride{Kind: cashflowSrcPtr("move")},
				Today:       today,
			},
			wantMonth:    "2026-05",
			wantDate:     "2026-05-16",
			wantCategory: "Uncategorized",
			wantCents:    -1000,
		},
		{
			name: "committed row applies month offset +1",
			input: cashflowInput{
				Row:         cashflowSrcRow("2026-05-31", "DEBIT", "PENDING", "", -10),
				AccountType: "BANK",
				Override:    &cashflowOverride{MonthOffset: cashflowTestInt(1)},
				Today:       today,
			},
			wantMonth:    "2026-06",
			wantDate:     "2026-06-30",
			wantCategory: "Uncategorized",
			wantCents:    -1000,
		},
		{
			name: "card account pending future row is committed and sign flipped",
			input: cashflowInput{
				Row:         cashflowSrcRow("2026-05-16", "DEBIT", "PENDING", "", 25),
				AccountType: "CREDIT",
				Today:       today,
			},
			wantMonth:    "2026-05",
			wantDate:     "2026-05-16",
			wantCategory: "Uncategorized",
			wantCents:    -2500,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyCashflow(tc.input)
			if got.Bucket != bucketCommitted {
				t.Fatalf("bucket = %q, want %q", got.Bucket, bucketCommitted)
			}
			if got.Category != tc.wantCategory {
				t.Fatalf("category = %q, want %q", got.Category, tc.wantCategory)
			}
			if got.EffectiveMonth != tc.wantMonth || got.EffectiveDate != tc.wantDate {
				t.Fatalf("effective = %s %s, want %s %s", got.EffectiveMonth, got.EffectiveDate, tc.wantMonth, tc.wantDate)
			}
			if got.Cents != tc.wantCents {
				t.Fatalf("cents = %d, want %d", got.Cents, tc.wantCents)
			}
		})
	}
}

func TestCashflowSourcesNotCommitted(t *testing.T) {
	tests := []struct {
		name  string
		input cashflowInput
	}{
		{
			name:  "pending dated today is not committed",
			input: cashflowInput{Row: cashflowSrcRow("2026-05-15", "DEBIT", "PENDING", "", -10), AccountType: "BANK", Today: "2026-05-15"},
		},
		{
			name:  "pending dated before today is not committed",
			input: cashflowInput{Row: cashflowSrcRow("2026-05-14", "DEBIT", "PENDING", "", -10), AccountType: "BANK", Today: "2026-05-15"},
		},
		{
			name:  "posted future-dated row is not committed",
			input: cashflowInput{Row: cashflowSrcRow("2026-05-16", "DEBIT", "POSTED", "", -10), AccountType: "BANK", Today: "2026-05-15"},
		},
		{
			name:  "empty today never commits",
			input: cashflowInput{Row: cashflowSrcRow("2026-05-16", "DEBIT", "PENDING", "", -10), AccountType: "BANK", Today: ""},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyCashflow(tc.input); got.Bucket == bucketCommitted {
				t.Fatalf("bucket = %q, want anything but %q", got.Bucket, bucketCommitted)
			}
		})
	}
}

func TestCashflowSourcesKindOverride(t *testing.T) {
	tests := []struct {
		name         string
		input        cashflowInput
		wantBucket   cashflowBucket
		wantSub      string
		wantCategory string
		wantCents    int64
		anyReason    bool
	}{
		{
			name:         "spending override ignores mapped investment_move class",
			input:        cashflowInput{Row: cashflowSrcRow("2026-05-10", "DEBIT", "POSTED", "", -10), AccountType: "BANK", Override: &cashflowOverride{Kind: cashflowSrcPtr("spending")}, Classes: cashflowSrcMapping("investment_move", "Transfers")},
			wantBucket:   bucketSpending,
			wantCategory: "Uncategorized",
			wantCents:    -1000,
			anyReason:    true,
		},
		{
			name:         "income override takes category from income class",
			input:        cashflowInput{Row: cashflowSrcRow("2026-05-10", "CREDIT", "POSTED", "", 50), AccountType: "BANK", Override: &cashflowOverride{Kind: cashflowSrcPtr("income")}, Classes: cashflowSrcMapping("income", "Bonus")},
			wantBucket:   bucketIncome,
			wantCategory: "Bonus",
			wantCents:    5000,
		},
		{
			name:         "spending override uses override category",
			input:        cashflowInput{Row: cashflowSrcRow("2026-05-10", "DEBIT", "POSTED", "", -10), AccountType: "BANK", Override: cashflowSrcOverride("Home", cashflowSrcPtr("spending")), Classes: cashflowSrcMapping("spending", "Groceries")},
			wantBucket:   bucketSpending,
			wantCategory: "Home",
			wantCents:    -1000,
		},
		{
			name:         "spending override falls back to mapped category",
			input:        cashflowInput{Row: cashflowSrcRow("2026-05-10", "DEBIT", "POSTED", "", -10), AccountType: "BANK", Override: &cashflowOverride{Kind: cashflowSrcPtr("spending")}, Classes: cashflowSrcMapping("spending", "Groceries")},
			wantBucket:   bucketSpending,
			wantCategory: "Groceries",
			wantCents:    -1000,
		},
		{
			name:         "spending override with nothing mapped is Uncategorized",
			input:        cashflowInput{Row: cashflowSrcRow("2026-05-10", "DEBIT", "POSTED", "", -10), AccountType: "BANK", Override: &cashflowOverride{Kind: cashflowSrcPtr("spending")}},
			wantBucket:   bucketSpending,
			wantCategory: "Uncategorized",
			wantCents:    -1000,
			anyReason:    true,
		},
		{
			name:         "income override on bank debit is income with negative cents",
			input:        cashflowInput{Row: cashflowSrcRow("2026-05-10", "DEBIT", "POSTED", "", -50), AccountType: "BANK", Override: &cashflowOverride{Kind: cashflowSrcPtr("income")}},
			wantBucket:   bucketIncome,
			wantCents:    -5000,
			wantCategory: "Uncategorized",
		},
		{
			name:         "move override is other_manual with no category",
			input:        cashflowInput{Row: cashflowSrcRow("2026-05-10", "DEBIT", "POSTED", "", -10), AccountType: "BANK", Override: cashflowSrcOverride("Home", cashflowSrcPtr("move")), Classes: cashflowSrcMapping("spending", "Groceries")},
			wantBucket:   bucketMove,
			wantSub:      "other_manual",
			wantCategory: "",
			wantCents:    -1000,
		},
		{
			name:         "investment_income override has no category",
			input:        cashflowInput{Row: cashflowSrcRow("2026-05-10", "CREDIT", "POSTED", "", 30), AccountType: "BANK", Override: cashflowSrcOverride("Home", cashflowSrcPtr("investment_income"))},
			wantBucket:   bucketInvestmentIncome,
			wantCategory: "",
			wantCents:    3000,
		},
		{
			name:         "kind override wins over salary source class",
			input:        cashflowInput{Row: cashflowSrcRow("2026-05-10", "CREDIT", "POSTED", "salary", 1000), AccountType: "BANK", Override: &cashflowOverride{Kind: cashflowSrcPtr("spending")}},
			wantBucket:   bucketSpending,
			wantCategory: "Uncategorized",
			wantCents:    100000,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyCashflow(tc.input)
			if got.Bucket != tc.wantBucket {
				t.Fatalf("bucket = %q, want %q", got.Bucket, tc.wantBucket)
			}
			if got.Sub != tc.wantSub {
				t.Fatalf("sub = %q, want %q", got.Sub, tc.wantSub)
			}
			if got.Category != tc.wantCategory {
				t.Fatalf("category = %q, want %q", got.Category, tc.wantCategory)
			}
			if got.Cents != tc.wantCents {
				t.Fatalf("cents = %d, want %d", got.Cents, tc.wantCents)
			}
			if !tc.anyReason && got.ReviewReason != "" {
				t.Fatalf("review reason = %q, want empty", got.ReviewReason)
			}
		})
	}
}

func TestCashflowSourcesUnknownKindIgnored(t *testing.T) {
	row := cashflowSrcRow("2026-05-10", "DEBIT", "POSTED", "", -10)
	base := classifyCashflow(cashflowInput{Row: row, AccountType: "BANK"})
	withKind := classifyCashflow(cashflowInput{
		Row:         row,
		AccountType: "BANK",
		Override:    &cashflowOverride{Kind: cashflowSrcPtr("not_a_kind")},
	})
	if withKind != base {
		t.Fatalf("unknown kind changed result: got %+v, want %+v", withKind, base)
	}
}

func TestCashflowSourcesIncomeSources(t *testing.T) {
	tests := []struct {
		name         string
		accountType  string
		row          cashflowRow
		classes      map[string]cashflowClassEntry
		wantBucket   cashflowBucket
		wantCategory string
	}{
		{
			name:         "bank credit salary is Salary even when mapped to card_payment",
			accountType:  "BANK",
			row:          cashflowSrcRow("2026-05-10", "CREDIT", "POSTED", "salary", 1000),
			classes:      cashflowSrcMapping("card_payment", "Card payment"),
			wantBucket:   bucketIncome,
			wantCategory: "Salary",
		},
		{
			name:         "bank credit rsu is RSU even when mapped to investment_move",
			accountType:  "BANK",
			row:          cashflowSrcRow("2026-05-10", "CREDIT", "POSTED", "rsu", 1000),
			classes:      cashflowSrcMapping("investment_move", "Investment"),
			wantBucket:   bucketIncome,
			wantCategory: "RSU",
		},
		{
			name:         "bank credit other_income is Other income even when mapped to card_payment",
			accountType:  "BANK",
			row:          cashflowSrcRow("2026-05-10", "CREDIT", "POSTED", "other_income", 1000),
			classes:      cashflowSrcMapping("card_payment", "Card payment"),
			wantBucket:   bucketIncome,
			wantCategory: "Other income",
		},
		{
			name:        "bank debit salary is not income",
			accountType: "BANK",
			row:         cashflowSrcRow("2026-05-10", "DEBIT", "POSTED", "salary", -1000),
			classes:     cashflowSrcMapping("spending", "Groceries"),
		},
		{
			name:        "card account credit salary is not income",
			accountType: "CREDIT",
			row:         cashflowSrcRow("2026-05-10", "CREDIT", "POSTED", "salary", 1000),
		},
		{
			name:        "bank credit with empty source class and investment_move mapping is not income",
			accountType: "BANK",
			row:         cashflowSrcRow("2026-05-10", "CREDIT", "POSTED", "", 1000),
			classes:     cashflowSrcMapping("investment_move", "Transfers"),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.row.OwnTransfer = true
			in := cashflowInput{Row: tc.row, AccountType: tc.accountType, Classes: tc.classes, Today: "2026-05-15"}
			if tc.wantBucket == "" {
				if got := classifyCashflow(in); got.Bucket == bucketIncome {
					t.Fatalf("bucket = %q, want anything but %q", got.Bucket, bucketIncome)
				}
				return
			}
			got := classifyCashflow(in)
			if got.Bucket != tc.wantBucket {
				t.Fatalf("bucket = %q, want %q", got.Bucket, tc.wantBucket)
			}
			if got.Category != tc.wantCategory {
				t.Fatalf("category = %q, want %q", got.Category, tc.wantCategory)
			}
		})
	}
}
