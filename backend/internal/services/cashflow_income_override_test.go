package services

import (
	"context"
	"testing"

	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only.

const (
	cfioIncomeCat   = "fake-cfio-income"
	cfioSpendingCat = "fake-cfio-spending"
	cfioRowID       = "fake-cfio-salary"
)

func TestCashflowIncomeSourceOverrideCategory(t *testing.T) {
	income := map[string]bool{cfioIncomeCat: true}
	tests := []struct {
		name         string
		sourceClass  string
		override     *cashflowOverride
		wantBucket   cashflowBucket
		wantCategory string
	}{
		{
			name:         "salary keeps its category without an override",
			sourceClass:  sourceSalary,
			wantBucket:   bucketIncome,
			wantCategory: "Salary",
		},
		{
			name:         "income override category wins over salary",
			sourceClass:  sourceSalary,
			override:     cashflowSrcOverride(cfioIncomeCat, nil),
			wantBucket:   bucketIncome,
			wantCategory: cfioIncomeCat,
		},
		{
			name:         "income override category wins over RSU",
			sourceClass:  sourceRSU,
			override:     cashflowSrcOverride(cfioIncomeCat, nil),
			wantBucket:   bucketIncome,
			wantCategory: cfioIncomeCat,
		},
		{
			name:         "income override category wins over other income",
			sourceClass:  sourceOtherIncome,
			override:     cashflowSrcOverride(cfioIncomeCat, nil),
			wantBucket:   bucketIncome,
			wantCategory: cfioIncomeCat,
		},
		{
			name:         "spending category on an income row keeps the source category",
			sourceClass:  sourceSalary,
			override:     cashflowSrcOverride(cfioSpendingCat, nil),
			wantBucket:   bucketIncome,
			wantCategory: "Salary",
		},
		{
			name:         "spending kind override still uses its own category",
			sourceClass:  sourceSalary,
			override:     cashflowSrcOverride(cfioSpendingCat, cashflowSrcPtr(kindSpending)),
			wantBucket:   bucketSpending,
			wantCategory: cfioSpendingCat,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := cashflowInput{
				Row:              cashflowSrcRow("2026-05-10", txTypeCredit, txStatusPosted, tc.sourceClass, 1000),
				AccountType:      accountTypeBank,
				Override:         tc.override,
				IncomeCategories: income,
			}
			got := classifyCashflow(in)
			if got.Bucket != tc.wantBucket || got.Category != tc.wantCategory {
				t.Fatalf("bucket/category = %q/%q, want %q/%q", got.Bucket, got.Category, tc.wantBucket, tc.wantCategory)
			}
			if got.Cents != 100000 {
				t.Fatalf("cents = %d, want 100000", got.Cents)
			}
		})
	}
}

// The override must not change the month's income total, only the category split.
func TestCashflowIncomeSourceOverrideMonthTotals(t *testing.T) {
	svc := cfdService(t, cfdCompleteConfig())
	ctx := context.Background()
	month := cfdRecent[:7]
	if _, err := svc.DB.ExecContext(ctx, `INSERT INTO cashflow_categories(name, kind) VALUES(?, 'income')`, cfioIncomeCat); err != nil {
		t.Fatalf("seed income category: %v", err)
	}
	cashflowLoadAccount(t, svc, cfdBankID, cashflowLoadItem, accountTypeBank, "", cfSumFirstDone, cfSumFirstDone)
	cashflowLoadTx(t, svc, testfixture.Row{
		ID: cfioRowID, AccountID: cfdBankID, Date: cfdRecent, Description: testfixture.Description(cfioRowID),
		Amount: 1000, Type: txTypeCredit, Status: cfdStatusPosted,
	}, sourceSalary)

	before := cfioMonth(t, svc, month)
	if _, err := svc.PatchCashflowOverride(ctx, cfioRowID, cashflowWriteParse(t, `{"category":"`+cfioIncomeCat+`"}`)); err != nil {
		t.Fatalf("patch income category: %v", err)
	}
	after := cfioMonth(t, svc, month)

	// The total is the same; the split follows the category, so the row leaves Salary.
	if before.IncomeCents != 100000 || after.IncomeCents != 100000 {
		t.Fatalf("income_cents before %d after %d, want 100000 both times", before.IncomeCents, after.IncomeCents)
	}
	if before.SalaryCents != 100000 || after.SalaryCents != 0 {
		t.Fatalf("salary_cents before %d after %d, want 100000 then 0", before.SalaryCents, after.SalaryCents)
	}
	if got := cfioCategoryTotal(t, svc, month, cfioIncomeCat); got != 1 {
		t.Fatalf("rows under %q = %d, want 1", cfioIncomeCat, got)
	}
	if got := cfioCategoryTotal(t, svc, month, "Salary"); got != 0 {
		t.Fatalf("rows under Salary = %d, want 0 after the override", got)
	}
}

func cfioMonth(t *testing.T, svc *Service, month string) models.CashflowMonth {
	t.Helper()
	for _, m := range cfSumMust(t, svc).Months {
		if m.Month == month {
			return m
		}
	}
	t.Fatalf("summary has no month %s", month)
	return models.CashflowMonth{}
}

func cfioCategoryTotal(t *testing.T, svc *Service, month, category string) int {
	t.Helper()
	page, err := svc.CashflowTransactions(context.Background(), CashflowTransactionFilter{Month: month, Category: category})
	if err != nil {
		t.Fatalf("CashflowTransactions: %v", err)
	}
	return page.Total
}
