package services

import (
	"context"
	"testing"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// Hand-computed expectations for the bank half of the oracle month (2026-11).
// They were derived from the rules, not copied from the classifier.

const (
	cashflowOracleBankCount = 35
	cashflowOracleMonthNov  = "2026-11"
	cashflowOracleMonthDec  = "2026-12"
	cashflowOracleCatSalary = "Salary"
	cashflowOracleCatRSU    = "RSU"
	cashflowOracleCatOther  = "Other income"
	cashflowOracleCatGroc   = "Groceries"
	cashflowOracleCatUncat  = "Uncategorized"
	cashflowOracleCatEat    = "Eating Out"
)

func cashflowOracleKind(k string) *string { return &k }
func cashflowOracleOffset(n int) *int     { return &n }

// cashflowOracleBankRows lists the bank transactions. Source "" means Pluggy sent no source class.
var cashflowOracleBankRows = []cashflowOracleRow{
	{ID: "B01", Account: "a", Date: "2026-11-05", Type: txTypeCredit, Cents: 500000, CategoryID: "04000000", Source: sourceSalary},
	{ID: "B02", Account: "a", Date: "2026-11-06", Type: txTypeCredit, Cents: 200000, CategoryID: "03000000", Source: sourceRSU},
	{ID: "B03", Account: "a", Date: "2026-11-07", Type: txTypeCredit, Cents: 10000, CategoryID: "05000000", Source: sourceOtherIncome},
	{ID: "B04", Account: "a", Date: "2026-11-08", Type: txTypeDebit, Cents: -80000, CategoryID: "05100000"},
	{ID: "B05", Account: "a", Date: "2026-11-09", Type: txTypeDebit, Cents: -1234, CategoryID: "15020000"},
	{ID: "B06", Account: "a", Date: "2026-11-10", Type: txTypeCredit, Cents: 4567, CategoryID: "03060000"},
	{ID: "B07", Account: "a", Date: "2026-11-11", Type: txTypeDebit, Cents: -30000, CategoryID: "03010000"},
	{ID: "B08", Account: "a", Date: "2026-11-12", Type: txTypeDebit, Cents: -100000, CategoryID: "03020000"},
	{ID: "B09", Account: "a", Date: "2026-11-13", Type: txTypeDebit, Cents: -40000, CategoryID: "03000000", Desc: "PocketX deposit"},
	{ID: "B10", Account: "a", Date: "2026-11-14", Type: txTypeCredit, Cents: 15000, CategoryID: "03000000", Desc: "PocketX withdrawal"},
	{ID: "B11", Account: "a", Date: "2026-11-15", Type: txTypeCredit, Cents: 25000, CategoryID: "03020000"},
	{ID: "B12", Account: "a", Date: "2026-11-16", Type: txTypeDebit, Cents: -60000, CategoryID: "04000000", Source: sourceProviderOut},
	{ID: "B13", Account: "a", Date: "2026-11-17", Type: txTypeDebit, Cents: -70000, CategoryID: "03020000", Source: sourceOwnConnected},
	{ID: "B14", Account: "a", Date: "2026-11-18", Type: txTypeDebit, Cents: -50000, CategoryID: "05100000", Source: sourceOwnConnected},
	{ID: "B15", Account: "a", Date: "2026-11-19", Type: txTypeDebit, Cents: -20000, CategoryID: "04000000", Source: sourceOwnConnected},
	{ID: "B16", Account: "b", Date: "2026-11-19", Type: txTypeCredit, Cents: 20000, CategoryID: "05000000", Source: sourceOwnConnected},
	{ID: "B17", Account: "a", Date: "2026-11-20", Type: txTypeDebit, Cents: -9000, CategoryID: "04000000", Source: sourceOwnElsewhere},
	{ID: "B18", Account: "a", Date: "2026-11-21", Type: txTypeDebit, Cents: -5500, CategoryID: "05000000", OwnFlag: true},
	{ID: "B19", Account: "a", Date: "2026-11-22", Type: txTypeCredit, Cents: 3300, CategoryID: "04000000"},
	{ID: "B20", Account: "a", Date: "2026-11-23", Type: txTypeDebit, Cents: -8000, CategoryID: "05050000"},
	{ID: "B21", Account: "a", Date: "2026-11-24", Type: txTypeDebit, Cents: -6000, CategoryID: "05000000"},
	{ID: "B22", Account: "b", Date: "2026-11-24", Type: txTypeCredit, Cents: 6000, CategoryID: "05000000"},
	{ID: "B23", Account: "a", Date: "2026-11-25", Type: txTypeDebit, Cents: -2500, CategoryID: "05020000"},
	{ID: "B24", Account: "a", Date: "2026-11-26", Type: txTypeDebit, Cents: -15000, CategoryID: "10000000"},
	{ID: "B25", Account: "a", Date: "2026-11-27", Type: txTypeCredit, Cents: 2000, CategoryID: "10000000"},
	{ID: "B26", Account: "a", Date: "2026-11-28", Type: txTypeCredit, Cents: 7000, CategoryID: "01010000"},
	{ID: "B27", Account: "a", Date: "2026-11-28", Type: txTypeDebit, Cents: -1000, CategoryID: "01010000"},
	{ID: "B28", Account: "a", Date: "2026-11-29", Type: txTypeDebit, Cents: -4000, CategoryID: "99999990"},
	{ID: "B29", Account: "a", Date: "2026-11-29", Type: txTypeCredit, Cents: 1500, CategoryID: ""},
	{ID: "B30", Account: "a", Date: "2026-11-04", Type: txTypeCredit, Cents: 205909, CategoryID: "03000000"},
	{ID: "B31", Account: "b", Date: "2026-11-04", Type: txTypeCredit, Cents: 205909, CategoryID: "05000000"},
	{ID: "B32", Account: "a", Date: "2026-12-20", Status: txStatusPending, Type: txTypeDebit, Cents: -9900, CategoryID: "10000000"},
	{ID: "B33", Account: "a", Date: "2026-11-03", Type: txTypeDebit, Cents: -12000, CategoryID: "05000000",
		Override: &cashflowOracleOverride{Category: cashflowOracleCatEat, Kind: cashflowOracleKind(kindSpending)}},
	{ID: "B34", Account: "a", Date: "2026-11-30", Type: txTypeDebit, Cents: -3000, CategoryID: "10000000",
		Override: &cashflowOracleOverride{MonthOffset: cashflowOracleOffset(1)}},
	{ID: "B35", Account: "a", Date: "2026-10-31", Type: txTypeDebit, Cents: -4500, CategoryID: "10000000",
		Override: &cashflowOracleOverride{MonthOffset: cashflowOracleOffset(1)}},
}

// cashflowOracleBankWant is keyed by row ID. Sub and Category are set only where asserted.
var cashflowOracleBankWant = map[string]cashflowOracleExpect{
	"B01": {Bucket: bucketIncome, Category: cashflowOracleCatSalary, CategoryChecked: true, Month: cashflowOracleMonthNov, Cents: 500000},
	"B02": {Bucket: bucketIncome, Category: cashflowOracleCatRSU, CategoryChecked: true, Month: cashflowOracleMonthNov, Cents: 200000},
	"B03": {Bucket: bucketIncome, Category: cashflowOracleCatOther, CategoryChecked: true, Month: cashflowOracleMonthNov, Cents: 10000},
	"B04": {Bucket: bucketMove, Sub: subCardPayment, SubChecked: true, Month: cashflowOracleMonthNov, Cents: -80000},
	"B05": {Bucket: bucketMove, Sub: subInvestmentTax, SubChecked: true, Month: cashflowOracleMonthNov, Cents: -1234},
	"B06": {Bucket: bucketInvestmentIncome, Month: cashflowOracleMonthNov, Cents: 4567},
	"B07": {Bucket: bucketMove, Sub: subAutomaticSweep, SubChecked: true, Month: cashflowOracleMonthNov, Cents: -30000},
	"B08": {Bucket: bucketMove, Sub: subInvestmentIn, SubChecked: true, Month: cashflowOracleMonthNov, Cents: -100000},
	"B09": {Bucket: bucketMove, Sub: subLiquidityIn, SubChecked: true, Month: cashflowOracleMonthNov, Cents: -40000},
	"B10": {Bucket: bucketMove, Sub: subLiquidityOut, SubChecked: true, Month: cashflowOracleMonthNov, Cents: 15000},
	"B11": {Bucket: bucketMove, Sub: subInvestmentOut, SubChecked: true, Month: cashflowOracleMonthNov, Cents: 25000},
	"B12": {Bucket: bucketMove, Sub: subInvestmentIn, SubChecked: true, Month: cashflowOracleMonthNov, Cents: -60000},
	"B13": {Bucket: bucketMove, Sub: subInvestmentIn, SubChecked: true, Month: cashflowOracleMonthNov, Cents: -70000},
	"B14": {Bucket: bucketMove, Sub: subCardPayment, SubChecked: true, Month: cashflowOracleMonthNov, Cents: -50000},
	"B15": {Bucket: bucketMove, Sub: subOwnTransfer, SubChecked: true, Month: cashflowOracleMonthNov, Cents: -20000},
	"B16": {Bucket: bucketMove, Sub: subOwnTransfer, SubChecked: true, Month: cashflowOracleMonthNov, Cents: 20000},
	"B17": {Bucket: bucketNotCounted, Category: cashflowOracleCatUncat, CategoryChecked: true, Reason: reasonOwnAccountElsewhere, Month: cashflowOracleMonthNov, Cents: -9000},
	"B18": {Bucket: bucketMove, Sub: subOwnTransfer, SubChecked: true, Month: cashflowOracleMonthNov, Cents: -5500},
	"B19": {Bucket: bucketMove, Sub: subOwnTransfer, SubChecked: true, Month: cashflowOracleMonthNov, Cents: 3300},
	"B20": {Bucket: bucketNotCounted, Category: cashflowOracleCatUncat, CategoryChecked: true, Reason: reasonExchange, Month: cashflowOracleMonthNov, Cents: -8000},
	"B21": {Bucket: bucketSpending, Category: cashflowOracleCatUncat, CategoryChecked: true, Reason: reasonBankTransfers, Month: cashflowOracleMonthNov, Cents: -6000},
	"B22": {Bucket: bucketSpending, Category: cashflowOracleCatUncat, CategoryChecked: true, Reason: reasonBankTransfers, Month: cashflowOracleMonthNov, Cents: 6000},
	"B23": {Bucket: bucketSpending, Category: cashflowOracleCatUncat, CategoryChecked: true, Reason: reasonBankTransfers, Month: cashflowOracleMonthNov, Cents: -2500},
	"B24": {Bucket: bucketSpending, Category: cashflowOracleCatGroc, CategoryChecked: true, Month: cashflowOracleMonthNov, Cents: -15000},
	"B25": {Bucket: bucketSpending, Category: cashflowOracleCatGroc, CategoryChecked: true, Month: cashflowOracleMonthNov, Cents: 2000},
	"B26": {Bucket: bucketIncome, Category: cashflowOracleCatSalary, CategoryChecked: true, Month: cashflowOracleMonthNov, Cents: 7000},
	"B27": {Bucket: bucketSpending, Category: cashflowOracleCatUncat, CategoryChecked: true, Reason: reasonUncategorized, Month: cashflowOracleMonthNov, Cents: -1000},
	"B28": {Bucket: bucketSpending, Category: cashflowOracleCatUncat, CategoryChecked: true, Reason: reasonUncategorized, Month: cashflowOracleMonthNov, Cents: -4000},
	"B29": {Bucket: bucketSpending, Category: cashflowOracleCatUncat, CategoryChecked: true, Reason: reasonUncategorized, Month: cashflowOracleMonthNov, Cents: 1500},
	"B30": {Bucket: bucketMove, Sub: subInvestmentOut, SubChecked: true, Month: cashflowOracleMonthNov, Cents: 205909},
	"B31": {Bucket: bucketSpending, Category: cashflowOracleCatUncat, CategoryChecked: true, Reason: reasonBankTransfers, Month: cashflowOracleMonthNov, Cents: 205909},
	"B32": {Bucket: bucketCommitted, Month: cashflowOracleMonthDec, Cents: -9900},
	"B33": {Bucket: bucketSpending, Category: cashflowOracleCatEat, CategoryChecked: true, Month: cashflowOracleMonthNov, Cents: -12000},
	"B34": {Bucket: bucketSpending, Category: cashflowOracleCatGroc, CategoryChecked: true, Month: cashflowOracleMonthDec, Cents: -3000},
	"B35": {Bucket: bucketSpending, Category: cashflowOracleCatGroc, CategoryChecked: true, Month: cashflowOracleMonthNov, Cents: -4500},
}

func TestCashflowOracleBankRowsClassifyAsExpected(t *testing.T) {
	svc := cashflowOracleSeed(t, cashflowOracleBankRows)
	byID := map[string]cashflowClassified{}
	for _, c := range cashflowOracleClassify(t, svc) {
		byID[c.Input.Row.ID] = c
	}
	for _, r := range cashflowOracleBankRows {
		want, ok := cashflowOracleBankWant[r.ID]
		if !ok {
			t.Fatalf("row %s has no expectation", r.ID)
		}
		t.Run(r.ID, func(t *testing.T) {
			c, ok := byID[r.ID]
			if !ok {
				t.Fatalf("row %s missing from classifyAll", r.ID)
			}
			got := c.Result
			if got.Bucket != want.Bucket {
				t.Errorf("bucket = %q, want %q", got.Bucket, want.Bucket)
			}
			if want.SubChecked && got.Sub != want.Sub {
				t.Errorf("sub = %q, want %q", got.Sub, want.Sub)
			}
			if want.CategoryChecked && got.Category != want.Category {
				t.Errorf("category = %q, want %q", got.Category, want.Category)
			}
			if got.ReviewReason != want.Reason {
				t.Errorf("review reason = %q, want %q", got.ReviewReason, want.Reason)
			}
			if got.EffectiveMonth != want.Month {
				t.Errorf("effective month = %q, want %q", got.EffectiveMonth, want.Month)
			}
			if got.Cents != want.Cents {
				t.Errorf("cents = %d, want %d", got.Cents, want.Cents)
			}
		})
	}
}

func TestCashflowOracleBankRowsAppearOnce(t *testing.T) {
	if len(cashflowOracleBankRows) != cashflowOracleBankCount {
		t.Fatalf("fixture has %d rows, want %d", len(cashflowOracleBankRows), cashflowOracleBankCount)
	}
	svc := cashflowOracleSeed(t, cashflowOracleBankRows)
	classified := cashflowOracleClassify(t, svc)
	if len(classified) != cashflowOracleBankCount {
		t.Fatalf("classifyAll returned %d rows, want %d", len(classified), cashflowOracleBankCount)
	}
	seen := map[string]int{}
	for _, c := range classified {
		seen[c.Input.Row.ID]++
	}
	for _, r := range cashflowOracleBankRows {
		if seen[r.ID] != 1 {
			t.Errorf("row %s appears %d times in classifyAll, want 1", r.ID, seen[r.ID])
		}
	}
}

func TestCashflowOracleBankCoversEverySeedClassAndSource(t *testing.T) {
	svc := cashflowOracleSeed(t, cashflowOracleBankRows)
	data, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("loadCashflow: %v", err)
	}
	classSeen := map[string]bool{}
	sourceSeen := map[string]bool{}
	for _, r := range cashflowOracleBankRows {
		if entry, ok := data.Classes[r.CategoryID]; ok {
			classSeen[entry.Class] = true
		}
		sourceSeen[r.Source] = true
	}
	for _, class := range []string{
		classSpending, classIncome, classCardPayment, classCashTransfer, classGenericTransfer,
		classSamePersonTransfer, classInvestmentMove, classAutomaticSweep, classExchange,
		classInvestmentIncome, classInvestmentTax,
	} {
		if !classSeen[class] {
			t.Errorf("no bank row uses seed class %q", class)
		}
	}
	for _, source := range []string{"", sourceSalary, sourceRSU, sourceOtherIncome, sourceProviderOut, sourceOwnConnected, sourceOwnElsewhere} {
		if !sourceSeen[source] {
			t.Errorf("no bank row uses source %q", source)
		}
	}
}

func TestCashflowOracleBankDescriptionsCarryFakePrefix(t *testing.T) {
	for _, r := range cashflowOracleBankRows {
		if d := cashflowOracleDescription(r); !testfixture.HasPrefix(d) {
			t.Errorf("row %s description %q lacks the fake prefix", r.ID, d)
		}
	}
	svc := cashflowOracleSeed(t, cashflowOracleBankRows)
	for _, c := range cashflowOracleClassify(t, svc) {
		if !testfixture.HasPrefix(c.Input.Row.Description) {
			t.Errorf("stored row %s description lacks the fake prefix", c.Input.Row.ID)
		}
	}
}
