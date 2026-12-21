package services

import (
	"context"
	"fmt"
	"testing"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// Hand-computed expectations for the card half of the oracle month (2026-11).
// Stored amounts are as Pluggy sends them on a card: purchases positive, payments and refunds negative.

const (
	cashflowOracleCardCount    = 26
	cashflowOracleBillID       = "oracle-bill-1"
	cashflowOracleBillAccount  = "oracle-card-c"
	cashflowOracleBillDue      = "2026-12-05"
	cashflowOracleBillClosing  = "2026-11-25"
	cashflowOracleBillTotal    = 235.00
	cashflowOracleBillStamp    = "2026-12-01T00:00:00Z"
	cashflowOracleCardCatShop  = "Shopping"
	cashflowOracleInstallNo    = 2
	cashflowOracleInstallTotal = 3
	cashflowOracleBRLForeignA  = 110.00
	cashflowOracleBRLForeignB  = -55.00
	cashflowOracleTodayDay     = "2026-12-15"
	cashflowOracleMonthOct     = "2026-10"
	cashflowOracleUnseededCat  = "99999990"
	cashflowOracleUnmapped     = "unmapped"
	cashflowOracleCardBillSQL  = `INSERT INTO credit_card_bills(id, account_id, due_date, closing_date, total_amount, currency, synced_at) VALUES(?, ?, ?, ?, ?, 'BRL', ?)`
	cashflowOracleBillIDSQL    = `UPDATE transactions SET bill_id = ? WHERE id = ?`
	cashflowOracleBRLAmountSQL = `UPDATE transactions SET amount_account_currency = ? WHERE id = ?`
	cashflowOracleInstallSQL   = `UPDATE transactions SET installment_number = ?, total_installments = ? WHERE id = ?`
)

// cashflowOracleCardBillRows are the card rows that carry cashflowOracleBillID.
var cashflowOracleCardBillRows = []string{"C01", "C02", "C03", "C04", "C18", "C19"}

// cashflowOracleCardForeignStored is the stored BRL amount of each foreign row, in cents.
// Result.Cents must never equal these values.
var cashflowOracleCardForeignStored = map[string]int64{"C18": 2000, "C19": -1000}

// cashflowOracleSourceValues lists every source class value, including the empty one.
var cashflowOracleSourceValues = []string{"", sourceSalary, sourceRSU, sourceOtherIncome, sourceProviderOut, sourceOwnConnected, sourceOwnElsewhere}

// cashflowOracleCardRows lists the card transactions. Cents is the stored amount on the card account.
var cashflowOracleCardRows = []cashflowOracleRow{
	{ID: "C01", Account: "c", Date: "2026-11-02", Type: txTypeDebit, Cents: 12000, CategoryID: "10000000"},
	{ID: "C02", Account: "c", Date: "2026-11-03", Type: txTypeDebit, Cents: 8000, CategoryID: "11000000"},
	{ID: "C03", Account: "c", Date: "2026-11-04", Type: txTypeCredit, Cents: -2000, CategoryID: "10000000"},
	{ID: "C04", Account: "c", Date: "2026-11-05", Type: txTypeCredit, Cents: -80000, CategoryID: "05100000"},
	{ID: "C05", Account: "c", Date: "2026-11-06", Type: txTypeCredit, Cents: -30000, CategoryID: "05020000"},
	{ID: "C06", Account: "c", Date: "2026-11-07", Type: txTypeDebit, Cents: 4500, CategoryID: "05000000"},
	{ID: "C07", Account: "c", Date: "2026-11-08", Type: txTypeDebit, Cents: 3000, CategoryID: "05100000"},
	{ID: "C08", Account: "c", Date: "2026-11-09", Type: txTypeDebit, Cents: 2500, CategoryID: "04000000"},
	{ID: "C09", Account: "c", Date: "2026-11-10", Type: txTypeDebit, Cents: 1000, CategoryID: "05050000"},
	{ID: "C10", Account: "c", Date: "2026-11-11", Type: txTypeDebit, Cents: 1500, CategoryID: "03000000"},
	{ID: "C11", Account: "c", Date: "2026-11-12", Type: txTypeDebit, Cents: 500, CategoryID: "03060000"},
	{ID: "C12", Account: "c", Date: "2026-11-13", Type: txTypeDebit, Cents: 700, CategoryID: "01010000"},
	{ID: "C13", Account: "c", Date: "2026-11-14", Type: txTypeDebit, Cents: 600, CategoryID: "05020000"},
	{ID: "C14", Account: "c", Date: "2026-11-15", Type: txTypeDebit, Cents: 400, CategoryID: "03010000"},
	{ID: "C15", Account: "c", Date: "2026-11-16", Type: txTypeDebit, Cents: 300, CategoryID: "15020000"},
	{ID: "C16", Account: "c", Date: "2026-11-17", Type: txTypeCredit, Cents: -5000, CategoryID: "01010000"},
	{ID: "C17", Account: "c", Date: "2026-11-18", Type: txTypeCredit, Cents: -1200, CategoryID: "05000000"},
	{ID: "C18", Account: "c", Date: "2026-11-19", Type: txTypeDebit, Cents: 2000, CategoryID: "10000000"},
	{ID: "C19", Account: "c", Date: "2026-11-20", Type: txTypeCredit, Cents: -1000, CategoryID: "10000000"},
	{ID: "C20", Account: "c", Date: "2026-10-31", Type: txTypeDebit, Cents: 6000, CategoryID: "11000000",
		Override: &cashflowOracleOverride{MonthOffset: cashflowOracleOffset(1)}},
	{ID: "C21", Account: "c", Date: "2026-12-22", Status: txStatusPending, Type: txTypeDebit, Cents: 9000, CategoryID: "10000000"},
	{ID: "C22", Account: "c", Date: "2026-11-21", Type: txTypeDebit, Cents: 3500, CategoryID: "10000000",
		Override: &cashflowOracleOverride{Category: cashflowOracleCardCatShop}},
	{ID: "C23", Account: "c", Date: "2026-11-22", Type: txTypeDebit, Cents: 4000, CategoryID: "10000000",
		Override: &cashflowOracleOverride{Kind: cashflowOracleKind(kindMove)}},
	{ID: "C24", Account: "c", Date: "2026-11-23", Type: txTypeDebit, Cents: 2200, CategoryID: "10000000", Source: sourceOwnConnected, OwnFlag: true},
	{ID: "C25", Account: "c", Date: "2026-10-20", Type: txTypeDebit, Cents: 1000, CategoryID: cashflowOracleUnseededCat},
	{ID: "C26", Account: "c", Date: "2026-10-20", Type: txTypeCredit, Cents: -500, CategoryID: ""},
}

// cashflowOracleCardWant is keyed by row ID. Sub and Category are set only where asserted.
var cashflowOracleCardWant = map[string]cashflowOracleExpect{
	"C01": {Bucket: bucketSpending, Category: cashflowOracleCatGroc, CategoryChecked: true, Month: cashflowOracleMonthNov, Cents: -12000},
	"C02": {Bucket: bucketSpending, Category: cashflowOracleCatEat, CategoryChecked: true, Month: cashflowOracleMonthNov, Cents: -8000},
	"C03": {Bucket: bucketSpending, Category: cashflowOracleCatGroc, CategoryChecked: true, Month: cashflowOracleMonthNov, Cents: 2000},
	"C04": {Bucket: bucketMove, Sub: subCardPayment, SubChecked: true, Month: cashflowOracleMonthNov, Cents: 80000},
	"C05": {Bucket: bucketMove, Sub: subCardPayment, SubChecked: true, Month: cashflowOracleMonthNov, Cents: 30000},
	"C06": {Bucket: bucketSpending, Category: cashflowOracleCatUncat, CategoryChecked: true, Reason: reasonUncategorized, Month: cashflowOracleMonthNov, Cents: -4500},
	"C07": {Bucket: bucketSpending, Category: cashflowOracleCatUncat, CategoryChecked: true, Reason: reasonUncategorized, Month: cashflowOracleMonthNov, Cents: -3000},
	"C08": {Bucket: bucketSpending, Category: cashflowOracleCatUncat, CategoryChecked: true, Reason: reasonUncategorized, Month: cashflowOracleMonthNov, Cents: -2500},
	"C09": {Bucket: bucketSpending, Category: cashflowOracleCatUncat, CategoryChecked: true, Reason: reasonUncategorized, Month: cashflowOracleMonthNov, Cents: -1000},
	"C10": {Bucket: bucketSpending, Category: cashflowOracleCatUncat, CategoryChecked: true, Reason: reasonUncategorized, Month: cashflowOracleMonthNov, Cents: -1500},
	"C11": {Bucket: bucketSpending, Category: cashflowOracleCatUncat, CategoryChecked: true, Reason: reasonUncategorized, Month: cashflowOracleMonthNov, Cents: -500},
	"C12": {Bucket: bucketSpending, Category: cashflowOracleCatUncat, CategoryChecked: true, Reason: reasonUncategorized, Month: cashflowOracleMonthNov, Cents: -700},
	"C13": {Bucket: bucketSpending, Category: cashflowOracleCatUncat, CategoryChecked: true, Reason: reasonUncategorized, Month: cashflowOracleMonthNov, Cents: -600},
	"C14": {Bucket: bucketSpending, Category: cashflowOracleCatUncat, CategoryChecked: true, Reason: reasonUncategorized, Month: cashflowOracleMonthNov, Cents: -400},
	"C15": {Bucket: bucketSpending, Category: cashflowOracleCatUncat, CategoryChecked: true, Reason: reasonUncategorized, Month: cashflowOracleMonthNov, Cents: -300},
	"C16": {Bucket: bucketSpending, Category: cashflowOracleCatUncat, CategoryChecked: true, Reason: reasonUncategorized, Month: cashflowOracleMonthNov, Cents: 5000},
	"C17": {Bucket: bucketSpending, Category: cashflowOracleCatUncat, CategoryChecked: true, Reason: reasonUncategorized, Month: cashflowOracleMonthNov, Cents: 1200},
	"C18": {Bucket: bucketSpending, Category: cashflowOracleCatGroc, CategoryChecked: true, Month: cashflowOracleMonthNov, Cents: -11000},
	"C19": {Bucket: bucketSpending, Category: cashflowOracleCatGroc, CategoryChecked: true, Month: cashflowOracleMonthNov, Cents: 5500},
	"C20": {Bucket: bucketSpending, Category: cashflowOracleCatEat, CategoryChecked: true, Month: cashflowOracleMonthNov, Cents: -6000},
	"C21": {Bucket: bucketCommitted, Category: cashflowOracleCatGroc, CategoryChecked: true, Month: cashflowOracleMonthDec, Cents: -9000},
	"C22": {Bucket: bucketSpending, Category: cashflowOracleCardCatShop, CategoryChecked: true, Month: cashflowOracleMonthNov, Cents: -3500},
	"C23": {Bucket: bucketMove, Sub: subOtherManual, SubChecked: true, Month: cashflowOracleMonthNov, Cents: -4000},
	"C24": {Bucket: bucketSpending, Category: cashflowOracleCatGroc, CategoryChecked: true, Month: cashflowOracleMonthNov, Cents: -2200},
	"C25": {Bucket: bucketSpending, Category: cashflowOracleCatUncat, CategoryChecked: true, Reason: reasonUncategorized, Month: cashflowOracleMonthOct, Cents: -1000},
	"C26": {Bucket: bucketSpending, Category: cashflowOracleCatUncat, CategoryChecked: true, Reason: reasonUncategorized, Month: cashflowOracleMonthOct, Cents: 500},
}

// cashflowOracleApplyCardExtras sets what the row builder cannot: bill ids, the bill row,
// foreign-currency amounts and installment numbers. Call it once after cashflowOracleSeed.
func cashflowOracleApplyCardExtras(t *testing.T, svc *Service) {
	t.Helper()
	ctx := context.Background()
	if _, err := svc.DB.ExecContext(ctx, cashflowOracleCardBillSQL, cashflowOracleBillID, cashflowOracleBillAccount,
		cashflowOracleBillDue, cashflowOracleBillClosing, cashflowOracleBillTotal, cashflowOracleBillStamp); err != nil {
		t.Fatalf("seed oracle bill: %v", err)
	}
	for _, id := range cashflowOracleCardBillRows {
		if _, err := svc.DB.ExecContext(ctx, cashflowOracleBillIDSQL, cashflowOracleBillID, id); err != nil {
			t.Fatalf("set bill on %s: %v", id, err)
		}
	}
	if _, err := svc.DB.ExecContext(ctx, cashflowOracleBRLAmountSQL, cashflowOracleBRLForeignA, "C18"); err != nil {
		t.Fatalf("set BRL amount on C18: %v", err)
	}
	if _, err := svc.DB.ExecContext(ctx, cashflowOracleBRLAmountSQL, cashflowOracleBRLForeignB, "C19"); err != nil {
		t.Fatalf("set BRL amount on C19: %v", err)
	}
	if _, err := svc.DB.ExecContext(ctx, cashflowOracleInstallSQL, cashflowOracleInstallNo, cashflowOracleInstallTotal, "C21"); err != nil {
		t.Fatalf("set installment on C21: %v", err)
	}
}

// cashflowOracleCardSeed is the card layer on its own: the card rows in the oracle world, with extras applied.
func cashflowOracleCardSeed(t *testing.T) *Service {
	t.Helper()
	svc := cashflowOracleSeed(t, cashflowOracleCardRows)
	cashflowOracleApplyCardExtras(t, svc)
	return svc
}

func TestCashflowOracleCardRowsClassifyAsExpected(t *testing.T) {
	svc := cashflowOracleCardSeed(t)
	byID := map[string]cashflowClassified{}
	for _, c := range cashflowOracleClassify(t, svc) {
		byID[c.Input.Row.ID] = c
	}
	for _, r := range cashflowOracleCardRows {
		want, ok := cashflowOracleCardWant[r.ID]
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

func TestCashflowOracleCardRowsAppearOnce(t *testing.T) {
	if len(cashflowOracleCardRows) != cashflowOracleCardCount {
		t.Fatalf("fixture has %d rows, want %d", len(cashflowOracleCardRows), cashflowOracleCardCount)
	}
	classified := cashflowOracleClassify(t, cashflowOracleCardSeed(t))
	if len(classified) != cashflowOracleCardCount {
		t.Fatalf("classifyAll returned %d rows, want %d", len(classified), cashflowOracleCardCount)
	}
	seen := map[string]int{}
	for _, c := range classified {
		seen[c.Input.Row.ID]++
	}
	for _, r := range cashflowOracleCardRows {
		if seen[r.ID] != 1 {
			t.Errorf("row %s appears %d times in classifyAll, want 1", r.ID, seen[r.ID])
		}
	}
}

// Coverage is read from the rows' own category ids resolved through the seed.
// An id absent from the seed, or an empty one, counts as unmapped.
func TestCashflowOracleCardCoversEverySeedClassAndUnmapped(t *testing.T) {
	svc := cashflowOracleCardSeed(t)
	data, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("loadCashflow: %v", err)
	}
	classSeen := map[string]bool{}
	for _, r := range cashflowOracleCardRows {
		if entry, ok := data.Classes[r.CategoryID]; ok {
			classSeen[entry.Class] = true
		} else {
			classSeen[cashflowOracleUnmapped] = true
		}
	}
	for _, class := range []string{
		classSpending, classIncome, classCardPayment, classCashTransfer, classGenericTransfer,
		classSamePersonTransfer, classInvestmentMove, classAutomaticSweep, classExchange,
		classInvestmentIncome, classInvestmentTax, cashflowOracleUnmapped,
	} {
		if !classSeen[class] {
			t.Errorf("no card row uses %q", class)
		}
	}
}

// Every seeded category, one unseeded id and the empty id, crossed with every source class and OwnFlag:
// a card DEBIT is spending, whatever the row says.
func TestCashflowOracleCardDebitIsSpendingForEveryClassSourceAndFlag(t *testing.T) {
	svc := cashflowOracleSeed(t)
	ctx := context.Background()
	classes, err := svc.loadCashflowClasses(ctx)
	if err != nil {
		t.Fatalf("loadCashflowClasses: %v", err)
	}
	ids := []string{cashflowOracleUnseededCat, ""}
	for id := range classes {
		ids = append(ids, id)
	}
	for _, id := range ids {
		for _, src := range cashflowOracleSourceValues {
			for _, own := range []bool{false, true} {
				in := cashflowOracleCardInput(classes, id, src, own, txTypeDebit, 1000)
				t.Run(fmt.Sprintf("debit/%s/%q/%v", id, src, own), func(t *testing.T) {
					if got := classifyCashflow(in).Bucket; got != bucketSpending {
						t.Errorf("bucket = %q, want %q", got, bucketSpending)
					}
				})
			}
		}
	}
}

// The same crossing for card credits: a credit is never income, whatever its class or source.
func TestCashflowOracleCardCreditIsNeverIncomeForEveryClassSourceAndFlag(t *testing.T) {
	svc := cashflowOracleSeed(t)
	classes, err := svc.loadCashflowClasses(context.Background())
	if err != nil {
		t.Fatalf("loadCashflowClasses: %v", err)
	}
	ids := []string{cashflowOracleUnseededCat, ""}
	for id := range classes {
		ids = append(ids, id)
	}
	for _, id := range ids {
		for _, src := range cashflowOracleSourceValues {
			for _, own := range []bool{false, true} {
				in := cashflowOracleCardInput(classes, id, src, own, txTypeCredit, -1000)
				t.Run(fmt.Sprintf("credit/%s/%q/%v", id, src, own), func(t *testing.T) {
					if got := classifyCashflow(in).Bucket; got == bucketIncome {
						t.Errorf("card credit classified as income")
					}
				})
			}
		}
	}
}

// cashflowOracleCardInput is a POSTED card row in the oracle world, with no override.
func cashflowOracleCardInput(classes map[string]cashflowClassEntry, categoryID, source string, own bool, rowType string, cents int64) cashflowInput {
	return cashflowInput{
		Row: cashflowRow{
			ID: "prop", AccountID: cashflowOracleAccounts["c"].ID, Date: "2026-11-15",
			Description: testfixture.Description("property"), Type: rowType, Status: txStatusPosted,
			PluggyCategoryID: categoryID, SourceClass: source, OwnTransfer: own, Amount: float64(cents) / 100,
		},
		AccountType: accountTypeCredit,
		Classes:     classes,
		Markers:     []string{cashflowOracleMarker},
		Today:       cashflowOracleTodayDay,
	}
}

// The stored BRL amount of a foreign row must not leak into Result.Cents: the account-currency amount wins.
func TestCashflowOracleCardForeignRowsUseAccountCurrency(t *testing.T) {
	byID := map[string]cashflowClassified{}
	for _, c := range cashflowOracleClassify(t, cashflowOracleCardSeed(t)) {
		byID[c.Input.Row.ID] = c
	}
	for id, stored := range cashflowOracleCardForeignStored {
		got := byID[id].Result.Cents
		if got == stored || got == -stored {
			t.Errorf("row %s Result.Cents = %d uses the stored BRL amount %d", id, got, stored)
		}
	}
}

func TestCashflowOracleCardLoaderReturnsBillAndInstallment(t *testing.T) {
	svc := cashflowOracleCardSeed(t)
	data, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("loadCashflow: %v", err)
	}
	byID := map[string]cashflowInput{}
	for _, in := range data.Inputs {
		byID[in.Row.ID] = in
	}
	for _, id := range cashflowOracleCardBillRows {
		if byID[id].Row.BillID != cashflowOracleBillID {
			t.Errorf("row %s bill id = %q, want %q", id, byID[id].Row.BillID, cashflowOracleBillID)
		}
	}
	if byID["C05"].Row.BillID != "" {
		t.Errorf("row C05 bill id = %q, want empty", byID["C05"].Row.BillID)
	}
	c21 := byID["C21"].Row
	if c21.InstallmentNumber == nil || *c21.InstallmentNumber != cashflowOracleInstallNo ||
		c21.TotalInstallments == nil || *c21.TotalInstallments != cashflowOracleInstallTotal {
		t.Errorf("row C21 installment = %v of %v, want %d of %d", c21.InstallmentNumber, c21.TotalInstallments, cashflowOracleInstallNo, cashflowOracleInstallTotal)
	}
	c18 := byID["C18"].Row
	if c18.AmountAccountCurrency == nil || *c18.AmountAccountCurrency != cashflowOracleBRLForeignA {
		t.Errorf("row C18 account-currency amount = %v, want %v", c18.AmountAccountCurrency, cashflowOracleBRLForeignA)
	}
	if !testfixture.HasPrefix(byID["C01"].Row.Description) {
		t.Errorf("row C01 description lacks the fake prefix")
	}
}
