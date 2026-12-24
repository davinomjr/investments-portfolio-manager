package services

import (
	"context"
	"fmt"
	"math/rand"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// bankSideInput is a row of a bank account in another item while the provider item is read.
func bankSideInput(desc, typ string, amount float64, sourceClass string, active bool) cashflowInput {
	return cashflowInput{
		Row: cashflowRow{
			ID: "fake-bank-row", AccountID: "fake-acc-bank", Date: provStepDay, Description: desc,
			Type: typ, Status: txStatusPosted, Amount: amount, Currency: defaultCurrency, SourceClass: sourceClass,
		},
		AccountType:     accountTypeBank,
		AccountCurrency: defaultCurrency,
		Today:           noAmountToday,
		ProviderActive:  active,
	}
}

func TestCashflowBankSideWhileActive(t *testing.T) {
	kindIn := kindIncome
	tests := []struct {
		name   string
		in     cashflowInput
		bucket cashflowBucket
		sub    string
		cat    string
	}{
		{name: "provider credit is own transfer while active", in: bankSideInput("fake provider", txTypeCredit, 500, sourceRSU, true), bucket: bucketMove, sub: subOwnTransfer},
		{name: "provider credit is income while inactive", in: bankSideInput("fake provider", txTypeCredit, 500, sourceRSU, false), bucket: bucketIncome, cat: "RSU"},
		{name: "provider debit is own transfer while active", in: bankSideInput("fake provider", txTypeDebit, -300, sourceProviderOut, true), bucket: bucketMove, sub: subOwnTransfer},
		{name: "provider debit is investment while inactive", in: bankSideInput("fake provider", txTypeDebit, -300, sourceProviderOut, false), bucket: bucketMove, sub: subInvestmentIn},
		{name: "salary credit is unchanged while active", in: bankSideInput("fake salary", txTypeCredit, 900, sourceSalary, true), bucket: bucketIncome, cat: "Salary"},
		{name: "manual income kind wins while active", in: withOverride(bankSideInput("fake provider", txTypeCredit, 500, sourceRSU, true), cashflowOverride{Kind: &kindIn, Category: "Salary"}, nil), bucket: bucketIncome, cat: "Salary"},
		{name: "category-only edit has no effect", in: withOverride(bankSideInput("fake provider", txTypeCredit, 500, sourceRSU, true), cashflowOverride{Category: "Salary"}, []string{"Salary"}), bucket: bucketMove, sub: subOwnTransfer},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyCashflow(tc.in)
			if got.Bucket != tc.bucket || got.Sub != tc.sub || (tc.cat != "" && got.Category != tc.cat) {
				t.Fatalf("got bucket %q sub %q category %q, want bucket %q sub %q category %q", got.Bucket, got.Sub, got.Category, tc.bucket, tc.sub, tc.cat)
			}
		})
	}
}

// A rule never changes a bank row that the provider item turns into an own transfer.
func TestCashflowBankSideRulesNeverTouch(t *testing.T) {
	in := bankSideInput("fake provider rule", txTypeCredit, 500, sourceRSU, true)
	in.Rules = []db.ResolvedCashflowRule{{
		Rule:  config.CashflowRule{ID: "r-0a02", Match: "fake provider", AccountType: accountTypeBank},
		Class: classSpending, Category: "Shopping",
	}}
	got := classifyCashflow(in)
	if got.Bucket != bucketMove || got.Sub != subOwnTransfer || got.RuleID != "" {
		t.Fatalf("rule changed a provider credit: %+v", got)
	}
}

// A category-only edit on a row of the provider account: the RSU keeps an income category only when it is one,
// the broker row keeps its move, and a step 7 row stays in To Review.
func TestCashflowProviderCategoryOnlyEdits(t *testing.T) {
	tests := []struct {
		name     string
		in       cashflowInput
		bucket   cashflowBucket
		sub, cat string
		reason   string
		queued   bool
	}{
		{name: "RSU with a non-income category keeps RSU", in: withOverride(provStepDollar(provStepRSUText, txTypeCredit, 10, 5100), cashflowOverride{Category: "fake other"}, []string{"Salary"}), bucket: bucketIncome, cat: "RSU"},
		{name: "RSU with an income category takes it", in: withOverride(provStepDollar(provStepRSUText, txTypeCredit, 10, 5100), cashflowOverride{Category: "Salary"}, []string{"Salary"}), bucket: bucketIncome, cat: "Salary"},
		{name: "broker row keeps its move", in: withOverride(provStepDollar(provStepBrokerText, txTypeDebit, -20, -10200), cashflowOverride{Category: "fake other"}, nil), bucket: bucketMove, sub: subInvestmentIn},
		{name: "step 7 row stays in review", in: withOverride(provStepDollar("fake other", txTypeCredit, 7, 3500), cashflowOverride{Category: "Salary"}, []string{"Salary"}), bucket: bucketNotCounted, cat: categoryUncategorized, reason: reasonForeignAccount, queued: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := cashflowClassified{Input: tc.in, Result: classifyCashflow(tc.in)}
			if c.Result.Bucket != tc.bucket || c.Result.Sub != tc.sub || c.Result.ReviewReason != tc.reason || (tc.cat != "" && c.Result.Category != tc.cat) {
				t.Fatalf("result %+v, want bucket %q sub %q reason %q category %q", c.Result, tc.bucket, tc.sub, tc.reason, tc.cat)
			}
			if got := cashflowInReview(c, nil); got != tc.queued {
				t.Errorf("in review = %v, want %v", got, tc.queued)
			}
		})
	}
}

// A category-only edit on a bank row the provider item turns into an own transfer changes nothing and does not queue it.
func TestCashflowBankSideCategoryOnlyNotQueued(t *testing.T) {
	in := withOverride(bankSideInput("fake provider", txTypeCredit, 500, sourceRSU, true), cashflowOverride{Category: "Salary"}, []string{"Salary"})
	c := cashflowClassified{Input: in, Result: classifyCashflow(in)}
	if c.Result.ReviewReason != "" || cashflowInReview(c, nil) {
		t.Errorf("category-only edit on a provider credit queued it: %+v", c.Result)
	}
}

// Generated provider sets, in any order and across months: RSU income equals the arrivals, Put In equals the broker
// debits, both in reais, and the bank side of the same money counts once.
func TestCashflowProviderGeneratedSetsCountOnce(t *testing.T) {
	svc, _ := cashflowConvertFixture(t, true, true)
	svc.Config.PluggyItemIDs = append(svc.Config.PluggyItemIDs, cashflowLoadOtherItem)
	svc.Config.Cashflow.ProviderRSUMarkers = []string{"fake rsu"}
	svc.Config.Cashflow.ProviderBrokerMarkers = []string{"fake broker"}
	cashflowLoadAccount(t, svc, "fake-acc-bank-w3", cashflowLoadOtherItem, accountTypeBank, "", cfSumFirstDone, cfSumFirstDone)
	if _, err := svc.DB.ExecContext(context.Background(), `UPDATE accounts SET currency = 'BRL' WHERE id = 'fake-acc-bank-w3'`); err != nil {
		t.Fatalf("set bank currency: %v", err)
	}
	rng := rand.New(rand.NewSource(11))
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	rates := map[string]int64{}
	storeRate := func(day string) int64 {
		if p, ok := rates[day]; ok {
			return p
		}
		p := int64(40 + rng.Intn(20))
		if _, err := svc.DB.ExecContext(context.Background(), `INSERT INTO fx_rates(date, currency, buy) VALUES(?, 'USD', ?)`, day, fmt.Sprintf("%d.%d", p/10, p%10)); err != nil {
			t.Fatalf("store rate %s: %v", day, err)
		}
		rates[day] = p
		return p
	}
	var wantIncome, wantPutIn int64
	for i := 0; i < 80; i++ {
		day := base.AddDate(0, 0, rng.Intn(730)).Format("2006-01-02")
		p := storeRate(day)
		id := fmt.Sprintf("fake-w3-%03d", i)
		switch rng.Intn(5) {
		case 4: // converted money sent to Brazil: a reais credit in the dollar account, an own transfer
			c := int64(1 + rng.Intn(20000))
			cashflowConvertRow(t, svc, id, day, float64(c)/100, defaultCurrency)
		case 0: // arrival of RSU at the provider
			c := int64(1 + rng.Intn(20000))
			wantIncome += roundHalfAwayInts(c*p, 10)
			w3DollarRow(t, svc, id, day, testfixture.Description("fake rsu"), txTypeCredit, float64(c)/100)
		case 1: // broker debit from the provider
			c := int64(1 + rng.Intn(20000))
			wantPutIn += roundHalfAwayInts(-c*p, 10)
			w3DollarRow(t, svc, id, day, testfixture.Description("fake broker"), txTypeDebit, -float64(c)/100)
		case 2: // the same money arriving at the bank: own transfer while active
			cashflowLoadTx(t, svc, testfixture.Row{ID: id, AccountID: "fake-acc-bank-w3", Date: day, Description: testfixture.Description("fake provider"), Amount: 100, Type: txTypeCredit, Status: txStatusPosted}, sourceRSU)
		case 3: // the same money leaving the bank for the provider: own transfer while active
			cashflowLoadTx(t, svc, testfixture.Row{ID: id, AccountID: "fake-acc-bank-w3", Date: day, Description: testfixture.Description("fake provider"), Amount: -100, Type: txTypeDebit, Status: txStatusPosted}, sourceProviderOut)
		}
	}
	if _, err := cashflowSummaryWithin(t, svc, cashflowSnapshotTimeout); err != nil {
		t.Fatalf("CashflowSummary over generated sets: %v", err)
	}
	d, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("loadCashflow: %v", err)
	}
	var gotIncome, gotPutIn int64
	for _, c := range d.classifyAll() {
		if c.Result.Bucket == bucketIncome {
			gotIncome += c.Result.Cents
		}
		if c.Result.Bucket == bucketMove && c.Result.Sub == subInvestmentIn {
			gotPutIn += c.Result.Cents
		}
	}
	if gotIncome != wantIncome {
		t.Errorf("RSU income = %d centavos, want the arrivals %d", gotIncome, wantIncome)
	}
	if gotPutIn != wantPutIn {
		t.Errorf("Put In = %d centavos, want the broker debits %d", gotPutIn, wantPutIn)
	}
}

// w3DollarRow stores a dollar row of the provider account with its description.
func w3DollarRow(t *testing.T, svc *Service, id, day, desc, typ string, amount float64) {
	t.Helper()
	cashflowLoadTx(t, svc, testfixture.Row{ID: id, AccountID: cfConvUSDID, Date: day, Description: desc, Amount: amount, Type: typ, Status: txStatusPosted}, "")
	if _, err := svc.DB.ExecContext(context.Background(), `UPDATE transactions SET currency = ? WHERE id = ?`, fxDollarCurrency, id); err != nil {
		t.Fatalf("set currency of %s: %v", id, err)
	}
}
