package services

import (
	"reflect"
	"testing"
)

const (
	cashflowSummaryMonth      = "2026-03"
	cashflowSummaryOtherMonth = "2026-04"
	cashflowSummaryDate       = cashflowSummaryMonth + "-10"
	cashflowSummaryToday      = "2026-12-21"
	cashflowSummaryMarker     = "liquidez"
	cashflowSummaryGroceries  = "Groceries"
	cashflowSummaryDescr      = "Aplicacao liquidez"
)

var (
	cashflowSummarySalary, _      = cashflowSourceCategory(sourceSalary)
	cashflowSummaryRSU, _         = cashflowSourceCategory(sourceRSU)
	cashflowSummaryOtherIncome, _ = cashflowSourceCategory(sourceOtherIncome)
)

func cashflowSummaryRow(bucket cashflowBucket, sub, category string, cents int64) cashflowClassified {
	return cashflowClassified{Result: cashflowResult{
		Bucket: bucket, Sub: sub, Category: category,
		EffectiveMonth: cashflowSummaryMonth, EffectiveDate: cashflowSummaryDate,
		Cents: cents,
	}}
}

// cashflowSummaryRatio mirrors the production division so the expected pointer matches bit for bit.
func cashflowSummaryRatio(num, den int64) *float64 {
	v := float64(num) / float64(den)
	return &v
}

type cashflowSummaryCase struct {
	name string
	rows []cashflowClassified
	want cashflowMonthSummary
}

func TestCashflowMonthSummaryLineItems(t *testing.T) {
	cases := []cashflowSummaryCase{
		{
			name: "income by category",
			rows: []cashflowClassified{
				cashflowSummaryRow(bucketIncome, "", cashflowSummarySalary, 500000),
				cashflowSummaryRow(bucketIncome, "", cashflowSummaryRSU, 200000),
				cashflowSummaryRow(bucketIncome, "", cashflowSummaryOtherIncome, 30000),
				cashflowSummaryRow(bucketSpending, "", cashflowSummaryGroceries, -100000),
			},
			want: cashflowMonthSummary{
				Month:               cashflowSummaryMonth,
				IncomeCents:         730000,
				IncomeByCategory:    map[string]int64{cashflowSummarySalary: 500000, cashflowSummaryRSU: 200000, cashflowSummaryOtherIncome: 30000},
				SpendingCents:       100000,
				SpendingByCategory:  map[string]int64{cashflowSummaryGroceries: 100000},
				SurplusCents:        630000,
				SavingsRate:         cashflowSummaryRatio(630000, 730000),
				LeftInAccountsCents: 630000,
			},
		},
		{
			name: "spending by category including uncategorized",
			rows: []cashflowClassified{
				cashflowSummaryRow(bucketSpending, "", cashflowSummaryGroceries, -300000),
				cashflowSummaryRow(bucketSpending, "", categoryUncategorized, -50000),
				cashflowSummaryRow(bucketSpending, "", cashflowSummaryGroceries, -20000),
			},
			want: cashflowMonthSummary{
				Month:               cashflowSummaryMonth,
				IncomeByCategory:    map[string]int64{},
				SpendingCents:       370000,
				SpendingByCategory:  map[string]int64{cashflowSummaryGroceries: 320000, categoryUncategorized: 50000},
				SurplusCents:        -370000,
				LeftInAccountsCents: -370000,
			},
		},
		{
			name: "refund reduces spending and leaves income alone",
			rows: []cashflowClassified{
				cashflowSummaryRow(bucketIncome, "", cashflowSummarySalary, 1000000),
				cashflowSummaryRow(bucketSpending, "", cashflowSummaryGroceries, -300000),
				cashflowSummaryRow(bucketSpending, "", cashflowSummaryGroceries, 100000),
			},
			want: cashflowMonthSummary{
				Month:               cashflowSummaryMonth,
				IncomeCents:         1000000,
				IncomeByCategory:    map[string]int64{cashflowSummarySalary: 1000000},
				SpendingCents:       200000,
				SpendingByCategory:  map[string]int64{cashflowSummaryGroceries: 200000},
				SurplusCents:        800000,
				SavingsRate:         cashflowSummaryRatio(800000, 1000000),
				LeftInAccountsCents: 800000,
			},
		},
		{
			name: "investment income is shown but not income",
			rows: []cashflowClassified{
				cashflowSummaryRow(bucketInvestmentIncome, "", "", 40000),
			},
			want: cashflowMonthSummary{
				Month:                 cashflowSummaryMonth,
				IncomeByCategory:      map[string]int64{},
				SpendingByCategory:    map[string]int64{},
				InvestmentIncomeCents: 40000,
			},
		},
		{
			name: "invested applied and redeemed",
			rows: []cashflowClassified{
				cashflowSummaryRow(bucketIncome, "", cashflowSummarySalary, 1000000),
				cashflowSummaryRow(bucketMove, subInvestmentIn, "", -1000000),
				cashflowSummaryRow(bucketMove, subInvestmentOut, "", 300000),
			},
			want: cashflowMonthSummary{
				Month:                 cashflowSummaryMonth,
				IncomeCents:           1000000,
				IncomeByCategory:      map[string]int64{cashflowSummarySalary: 1000000},
				SpendingByCategory:    map[string]int64{},
				SurplusCents:          1000000,
				SavingsRate:           cashflowSummaryRatio(1000000, 1000000),
				InvestedAppliedCents:  1000000,
				InvestedRedeemedCents: 300000,
				InvestedNetCents:      700000,
				LeftInAccountsCents:   300000,
			},
		},
		{
			name: "liquidity applied and redeemed",
			rows: []cashflowClassified{
				cashflowSummaryRow(bucketIncome, "", cashflowSummarySalary, 1000000),
				cashflowSummaryRow(bucketMove, subLiquidityIn, "", -200000),
				cashflowSummaryRow(bucketMove, subLiquidityOut, "", 50000),
			},
			want: cashflowMonthSummary{
				Month:                      cashflowSummaryMonth,
				IncomeCents:                1000000,
				IncomeByCategory:           map[string]int64{cashflowSummarySalary: 1000000},
				SpendingByCategory:         map[string]int64{},
				SurplusCents:               1000000,
				SavingsRate:                cashflowSummaryRatio(1000000, 1000000),
				IntoLiquidityAppliedCents:  200000,
				IntoLiquidityRedeemedCents: 50000,
				IntoLiquidityNetCents:      150000,
				LeftInAccountsCents:        850000,
			},
		},
		{
			name: "invested and liquidity stay separate",
			rows: []cashflowClassified{
				cashflowSummaryRow(bucketIncome, "", cashflowSummarySalary, 1000000),
				cashflowSummaryRow(bucketMove, subInvestmentIn, "", -100000),
				cashflowSummaryRow(bucketMove, subLiquidityIn, "", -300000),
			},
			want: cashflowMonthSummary{
				Month:                     cashflowSummaryMonth,
				IncomeCents:               1000000,
				IncomeByCategory:          map[string]int64{cashflowSummarySalary: 1000000},
				SpendingByCategory:        map[string]int64{},
				SurplusCents:              1000000,
				SavingsRate:               cashflowSummaryRatio(1000000, 1000000),
				InvestedAppliedCents:      100000,
				InvestedNetCents:          100000,
				IntoLiquidityAppliedCents: 300000,
				IntoLiquidityNetCents:     300000,
				LeftInAccountsCents:       600000,
			},
		},
		{
			name: "automatic sweep, own transfer, card payment, tax and manual move are in no line",
			rows: []cashflowClassified{
				cashflowSummaryRow(bucketIncome, "", cashflowSummarySalary, 1000000),
				cashflowSummaryRow(bucketMove, subAutomaticSweep, "", -500000),
				cashflowSummaryRow(bucketMove, subOwnTransfer, "", 500000),
				cashflowSummaryRow(bucketMove, subCardPayment, "", -200000),
				cashflowSummaryRow(bucketMove, subInvestmentTax, "", -1000),
				cashflowSummaryRow(bucketMove, subOtherManual, "", 5000),
			},
			want: cashflowMonthSummary{
				Month:               cashflowSummaryMonth,
				IncomeCents:         1000000,
				IncomeByCategory:    map[string]int64{cashflowSummarySalary: 1000000},
				SpendingByCategory:  map[string]int64{},
				SurplusCents:        1000000,
				SavingsRate:         cashflowSummaryRatio(1000000, 1000000),
				LeftInAccountsCents: 1000000,
			},
		},
		{
			name: "committed rows are excluded",
			rows: []cashflowClassified{
				cashflowSummaryRow(bucketIncome, "", cashflowSummarySalary, 100000),
				cashflowSummaryRow(bucketCommitted, "", cashflowSummaryGroceries, -999999),
			},
			want: cashflowMonthSummary{
				Month:               cashflowSummaryMonth,
				IncomeCents:         100000,
				IncomeByCategory:    map[string]int64{cashflowSummarySalary: 100000},
				SpendingByCategory:  map[string]int64{},
				SurplusCents:        100000,
				SavingsRate:         cashflowSummaryRatio(100000, 100000),
				LeftInAccountsCents: 100000,
			},
		},
		{
			name: "savings rate is nil for zero income",
			rows: []cashflowClassified{
				cashflowSummaryRow(bucketSpending, "", cashflowSummaryGroceries, -30000),
			},
			want: cashflowMonthSummary{
				Month:               cashflowSummaryMonth,
				IncomeByCategory:    map[string]int64{},
				SpendingCents:       30000,
				SpendingByCategory:  map[string]int64{cashflowSummaryGroceries: 30000},
				SurplusCents:        -30000,
				LeftInAccountsCents: -30000,
			},
		},
		{
			name: "savings rate is nil for negative income",
			rows: []cashflowClassified{
				cashflowSummaryRow(bucketIncome, "", cashflowSummarySalary, -50000),
			},
			want: cashflowMonthSummary{
				Month:               cashflowSummaryMonth,
				IncomeCents:         -50000,
				IncomeByCategory:    map[string]int64{cashflowSummarySalary: -50000},
				SpendingByCategory:  map[string]int64{},
				SurplusCents:        -50000,
				LeftInAccountsCents: -50000,
			},
		},
		{
			name: "savings rate is a value when income is positive",
			rows: []cashflowClassified{
				cashflowSummaryRow(bucketIncome, "", cashflowSummarySalary, 1000000),
				cashflowSummaryRow(bucketSpending, "", cashflowSummaryGroceries, -400000),
			},
			want: cashflowMonthSummary{
				Month:               cashflowSummaryMonth,
				IncomeCents:         1000000,
				IncomeByCategory:    map[string]int64{cashflowSummarySalary: 1000000},
				SpendingCents:       400000,
				SpendingByCategory:  map[string]int64{cashflowSummaryGroceries: 400000},
				SurplusCents:        600000,
				SavingsRate:         cashflowSummaryRatio(600000, 1000000),
				LeftInAccountsCents: 600000,
			},
		},
		{
			name: "negative left in accounts is allowed",
			rows: []cashflowClassified{
				cashflowSummaryRow(bucketIncome, "", cashflowSummarySalary, 100000),
				cashflowSummaryRow(bucketSpending, "", cashflowSummaryGroceries, -500000),
			},
			want: cashflowMonthSummary{
				Month:               cashflowSummaryMonth,
				IncomeCents:         100000,
				IncomeByCategory:    map[string]int64{cashflowSummarySalary: 100000},
				SpendingCents:       500000,
				SpendingByCategory:  map[string]int64{cashflowSummaryGroceries: 500000},
				SurplusCents:        -400000,
				SavingsRate:         cashflowSummaryRatio(-400000, 100000),
				LeftInAccountsCents: -400000,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := cashflowMonthSummaries(tc.rows)[cashflowSummaryMonth]
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("summary mismatch\n got: %+v\nwant: %+v", got, tc.want)
			}
		})
	}
}

func TestCashflowMonthSummaryProviderOutDebitIsInvested(t *testing.T) {
	in := cashflowInput{
		Row: cashflowRow{
			ID: "fake-sum-provider-out", AccountID: "fake-sum-bank", Date: cashflowSummaryDate,
			Description: cashflowSummaryDescr, Type: txTypeDebit, Status: txStatusPosted,
			SourceClass: sourceProviderOut, Amount: -250.00,
		},
		AccountType: accountTypeBank,
		Markers:     []string{cashflowSummaryMarker},
		Today:       cashflowSummaryToday,
	}
	res := classifyCashflow(in)
	if res.ReviewReason != "" {
		t.Fatalf("provider_out debit went to review: %q", res.ReviewReason)
	}
	got := cashflowMonthSummaries([]cashflowClassified{{Input: in, Result: res}})[cashflowSummaryMonth]
	want := cashflowMonthSummary{
		Month:                cashflowSummaryMonth,
		IncomeByCategory:     map[string]int64{},
		SpendingByCategory:   map[string]int64{},
		InvestedAppliedCents: 25000,
		InvestedNetCents:     25000,
		LeftInAccountsCents:  -25000,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("summary mismatch\n got: %+v\nwant: %+v", got, want)
	}
}

func TestCashflowMonthSummariesKeysEveryMonthWithRows(t *testing.T) {
	rows := []cashflowClassified{
		cashflowSummaryRow(bucketIncome, "", cashflowSummarySalary, 100),
		{Result: cashflowResult{Bucket: bucketCommitted, EffectiveMonth: cashflowSummaryOtherMonth, Cents: -5}},
	}
	got := cashflowMonthSummaries(rows)
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2 months", len(got))
	}
	if got[cashflowSummaryOtherMonth].Month != cashflowSummaryOtherMonth {
		t.Fatalf("committed-only month missing from summaries")
	}
	if len(cashflowMonthSummaries(nil)) != 0 {
		t.Fatalf("nil rows must give no months")
	}
}

func TestCashflowMonthSummariesSplitIdentityOnGeneratedDataset(t *testing.T) {
	svc := cashflowTotalsDataset(t)
	classified := cashflowLoadMust(t, svc).classifyAll()
	summaries := cashflowMonthSummaries(classified)
	if len(summaries) == 0 {
		t.Fatal("generated dataset produced no months")
	}
	for month, s := range summaries {
		if s.InvestedNetCents+s.IntoLiquidityNetCents+s.LeftInAccountsCents != s.SurplusCents {
			t.Errorf("month %s: invested + liquidity + left != surplus", month)
		}
		var spending, income int64
		for _, v := range s.SpendingByCategory {
			spending += v
		}
		for _, v := range s.IncomeByCategory {
			income += v
		}
		if spending != s.SpendingCents {
			t.Errorf("month %s: spending by category sums to %d, want %d", month, spending, s.SpendingCents)
		}
		if income != s.IncomeCents {
			t.Errorf("month %s: income by category sums to %d, want %d", month, income, s.IncomeCents)
		}
	}
}

// cashflowSummaryIndependentNets sums the move rows directly: applied is the negated cents of
// the "in" subs, redeemed is the cents of the "out" subs, and net is applied minus redeemed.
func cashflowSummaryIndependentNets(rows []cashflowClassified, inSub, outSub string) map[string]int64 {
	applied, redeemed := map[string]int64{}, map[string]int64{}
	for _, r := range rows {
		if r.Result.Bucket != bucketMove {
			continue
		}
		switch r.Result.Sub {
		case inSub:
			applied[r.Result.EffectiveMonth] -= r.Result.Cents
		case outSub:
			redeemed[r.Result.EffectiveMonth] += r.Result.Cents
		}
	}
	net := map[string]int64{}
	for m, v := range applied {
		net[m] += v
	}
	for m, v := range redeemed {
		net[m] -= v
	}
	return net
}

func TestCashflowMonthSummaryNetsMatchIndependentSumsOnGeneratedDataset(t *testing.T) {
	svc := cashflowTotalsDataset(t)
	classified := cashflowLoadMust(t, svc).classifyAll()
	summaries := cashflowMonthSummaries(classified)
	invested := cashflowSummaryIndependentNets(classified, subInvestmentIn, subInvestmentOut)
	liquidity := cashflowSummaryIndependentNets(classified, subLiquidityIn, subLiquidityOut)
	for month, s := range summaries {
		if s.InvestedNetCents != invested[month] {
			t.Errorf("month %s: InvestedNetCents = %d, independent sum %d", month, s.InvestedNetCents, invested[month])
		}
		if s.IntoLiquidityNetCents != liquidity[month] {
			t.Errorf("month %s: IntoLiquidityNetCents = %d, independent sum %d", month, s.IntoLiquidityNetCents, liquidity[month])
		}
	}
	for month := range invested {
		if _, ok := summaries[month]; !ok {
			t.Errorf("month %s has invested rows but no summary", month)
		}
	}
	for month := range liquidity {
		if _, ok := summaries[month]; !ok {
			t.Errorf("month %s has liquidity rows but no summary", month)
		}
	}
}

// Hand-built set: a liquidity row and a sweep must each stay out of InvestedNet, and a
// provider_out debit must stay out of IntoLiquidity even when its description has the marker.
func TestCashflowMonthSummaryIndependentSplitHandBuilt(t *testing.T) {
	classes := map[string]cashflowClassEntry{
		"fake-sum-move":  {Class: classInvestmentMove},
		"fake-sum-sweep": {Class: classAutomaticSweep},
	}
	bank := func(id, class, pluggyID, desc, typ string, amount float64) cashflowClassified {
		in := cashflowInput{
			Row: cashflowRow{
				ID: id, AccountID: "fake-sum-bank", Date: cashflowSummaryDate, Description: desc,
				Type: typ, Status: txStatusPosted, SourceClass: class, PluggyCategoryID: pluggyID, Amount: amount,
			},
			AccountType: accountTypeBank,
			Classes:     classes,
			Markers:     []string{cashflowSummaryMarker},
			Today:       cashflowSummaryToday,
		}
		return cashflowClassified{Input: in, Result: classifyCashflow(in)}
	}
	rows := []cashflowClassified{
		bank("fake-sum-1", "", "fake-sum-move", cashflowSummaryDescr, txTypeDebit, -2000),
		bank("fake-sum-2", "", "fake-sum-move", cashflowSummaryDescr, txTypeCredit, 500),
		bank("fake-sum-3", "", "fake-sum-move", "Compra fundo", txTypeDebit, -1000),
		bank("fake-sum-4", "", "fake-sum-sweep", "Sweep", txTypeDebit, -700),
		bank("fake-sum-5", sourceProviderOut, "", "Aplicacao liquidez", txTypeDebit, -300),
		bank("fake-sum-6", "", "fake-sum-move", "Resgate", txTypeCredit, 400),
	}
	for _, r := range rows {
		if r.Result.ReviewReason != "" {
			t.Fatalf("row %s went to review: %q", r.Input.Row.ID, r.Result.ReviewReason)
		}
	}
	s := cashflowMonthSummaries(rows)[cashflowSummaryMonth]
	// Invested: 1000 (fund buy) + 300 (provider_out, marker ignored) applied, 400 redeemed.
	// Liquidity: 2000 applied, 500 redeemed. The 700 sweep is in neither. Amounts above are reais.
	const wantInvested, wantLiquidity = (1000 + 300 - 400) * 100, (2000 - 500) * 100
	if s.InvestedNetCents != wantInvested {
		t.Errorf("InvestedNetCents = %d, want %d", s.InvestedNetCents, wantInvested)
	}
	if s.IntoLiquidityNetCents != wantLiquidity {
		t.Errorf("IntoLiquidityNetCents = %d, want %d", s.IntoLiquidityNetCents, wantLiquidity)
	}
	if want := int64(-wantInvested - wantLiquidity); s.LeftInAccountsCents != want {
		t.Errorf("LeftInAccountsCents = %d, want %d (sweep must stay here)", s.LeftInAccountsCents, want)
	}
}

// Rows with a date that cannot be parsed have no effective month, so they get no summary entry.
// Bucket totals keep them under the empty month; that difference is intentional.
func TestCashflowMonthSummarySkipsUnparsedDate(t *testing.T) {
	rows := []cashflowClassified{
		cashflowSummaryRow(bucketIncome, "", cashflowSummarySalary, 100000),
		{Result: cashflowResult{Bucket: bucketIncome, Category: cashflowSummarySalary, Cents: 999}},
	}
	got := cashflowMonthSummaries(rows)
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1 month", len(got))
	}
	if _, ok := got[""]; ok {
		t.Fatal("unparseable date produced a summary under the empty month")
	}
	if got[cashflowSummaryMonth].IncomeCents != 100000 {
		t.Fatalf("IncomeCents = %d, want 100000", got[cashflowSummaryMonth].IncomeCents)
	}
}

const cashflowSummaryShapeCount = 9

func cashflowSummaryShape(sel uint8, cents int64) cashflowClassified {
	switch sel % cashflowSummaryShapeCount {
	case 0:
		return cashflowSummaryRow(bucketIncome, "", cashflowSummarySalary, cents)
	case 1:
		return cashflowSummaryRow(bucketSpending, "", cashflowSummaryGroceries, cents)
	case 2:
		return cashflowSummaryRow(bucketSpending, "", categoryUncategorized, cents)
	case 3:
		return cashflowSummaryRow(bucketMove, subInvestmentIn, "", cents)
	case 4:
		return cashflowSummaryRow(bucketMove, subInvestmentOut, "", cents)
	case 5:
		return cashflowSummaryRow(bucketMove, subLiquidityIn, "", cents)
	case 6:
		return cashflowSummaryRow(bucketMove, subLiquidityOut, "", cents)
	case 7:
		return cashflowSummaryRow(bucketInvestmentIncome, "", "", cents)
	default:
		return cashflowSummaryRow(bucketMove, subAutomaticSweep, "", cents)
	}
}

func FuzzCashflowMonthSummary(f *testing.F) {
	f.Add(uint8(0), int64(100), uint8(1), int64(-50), uint8(4), int64(-20))
	f.Add(uint8(3), int64(-7), uint8(6), int64(9), uint8(8), int64(1))
	f.Fuzz(func(t *testing.T, s1 uint8, c1 int64, s2 uint8, c2 int64, s3 uint8, c3 int64) {
		const bound = 1_000_000_000_000
		rows := []cashflowClassified{
			cashflowSummaryShape(s1, c1%bound),
			cashflowSummaryShape(s2, c2%bound),
			cashflowSummaryShape(s3, c3%bound),
		}
		s := cashflowMonthSummaries(rows)[cashflowSummaryMonth]
		if s.InvestedNetCents+s.IntoLiquidityNetCents+s.LeftInAccountsCents != s.SurplusCents {
			t.Fatalf("split identity broken: %+v", s)
		}
		var spending int64
		for _, v := range s.SpendingByCategory {
			spending += v
		}
		if spending != s.SpendingCents {
			t.Fatalf("spending by category %d != SpendingCents %d", spending, s.SpendingCents)
		}
	})
}
