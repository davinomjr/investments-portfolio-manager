package services

import (
	"context"
	"encoding/json"
	"sort"
	"testing"
)

// Fake data only.

const (
	cfocInsertCategorySQL = `INSERT INTO cashflow_categories(name, kind) VALUES(?, ?)`
	cfocDeleteAllSQL      = `DELETE FROM cashflow_categories`
	cfocSpendingNameA     = "fake-cfoc-spending-a"
	cfocSpendingNameZ     = "fake-cfoc-spending-z"
	cfocIncomeNameB       = "fake-cfoc-income-b"
)

func TestCashflowOverrideCategoriesListsSeedByKindSorted(t *testing.T) {
	svc := cfdService(t, cfdCompleteConfig())
	ctx := context.Background()
	if _, err := svc.DB.ExecContext(ctx, cfocInsertCategorySQL, cfocSpendingNameZ, kindSpending); err != nil {
		t.Fatalf("insert spending: %v", err)
	}
	if _, err := svc.DB.ExecContext(ctx, cfocInsertCategorySQL, cfocSpendingNameA, kindSpending); err != nil {
		t.Fatalf("insert spending: %v", err)
	}
	if _, err := svc.DB.ExecContext(ctx, cfocInsertCategorySQL, cfocIncomeNameB, kindIncome); err != nil {
		t.Fatalf("insert income: %v", err)
	}

	got := cfSumMust(t, svc).OverrideCategories
	for _, name := range got.Spending {
		if name == cfocIncomeNameB {
			t.Errorf("spending list holds income category %q", name)
		}
	}
	if !cfocContains(got.Spending, cfocSpendingNameA) || !cfocContains(got.Spending, cfocSpendingNameZ) {
		t.Errorf("spending = %v, want both fake spending categories", got.Spending)
	}
	if !cfocContains(got.Income, cfocIncomeNameB) {
		t.Errorf("income = %v, want %q", got.Income, cfocIncomeNameB)
	}
	if !sort.StringsAreSorted(got.Spending) || !sort.StringsAreSorted(got.Income) {
		t.Errorf("lists not sorted by name: spending=%v income=%v", got.Spending, got.Income)
	}
	if cfocContains(got.Spending, categoryUncategorized) || cfocContains(got.Income, categoryUncategorized) {
		t.Errorf("lists include %q: spending=%v income=%v", categoryUncategorized, got.Spending, got.Income)
	}
}

func TestCashflowOverrideCategoriesEmptyListsAreNotNull(t *testing.T) {
	svc := cfdService(t, cfdCompleteConfig())
	if _, err := svc.DB.ExecContext(context.Background(), cfocDeleteAllSQL); err != nil {
		t.Fatalf("clear categories: %v", err)
	}
	got, err := svc.cashflowOverrideCategories(context.Background())
	if err != nil {
		t.Fatalf("cashflowOverrideCategories: %v", err)
	}
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(data) != `{"spending":[],"income":[]}` {
		t.Errorf("json = %s, want empty non-null arrays", data)
	}
}

func cfocContains(list []string, name string) bool {
	for _, v := range list {
		if v == name {
			return true
		}
	}
	return false
}
