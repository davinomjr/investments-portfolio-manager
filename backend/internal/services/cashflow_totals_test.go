package services

import (
	"context"
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Descriptions come from testfixture.Description.

const (
	cashflowTotalsSeed        = 20261221
	cashflowTotalsRows        = 300
	cashflowTotalsOutRows     = 5
	cashflowTotalsMaxCents    = 1_000_000
	cashflowTotalsForeignDiff = 37
	cashflowTotalsDaySpan     = 455
	cashflowTotalsBankID      = "fake-tot-bank"
	cashflowTotalsCardID      = "fake-tot-card"
	cashflowTotalsOtherAcc    = "fake-tot-other-acc"
	cashflowTotalsUnmapped    = "fake-tot-unmapped"
	cashflowTotalsMarker      = "liquidez"
	cashflowTotalsCategory    = "Groceries"
	cashflowTotalsStamp       = "2026-12-01T00:00:00Z"
	cashflowTotalsBack        = -1
	cashflowTotalsForward     = 1
	cashflowTotalsMonth       = "2026-10"
	cashflowTotalsCategorySQL = `SELECT pluggy_category_id FROM cashflow_category_map WHERE class = ? ORDER BY pluggy_category_id LIMIT 1`
	cashflowTotalsOverrideSQL = `INSERT INTO transaction_overrides(transaction_id, category, updated_at, month_offset, kind) VALUES(?, ?, ?, ?, ?)`
	cashflowTotalsShiftSQL    = `INSERT INTO transaction_overrides(transaction_id, category, updated_at, month_offset) VALUES(?, '', ?, ?)`
)

var (
	cashflowTotalsClasses = []string{
		classSpending, classIncome, classCardPayment, classCashTransfer, classGenericTransfer,
		classSamePersonTransfer, classExchange, classInvestmentMove, classAutomaticSweep,
		classInvestmentIncome, classInvestmentTax,
	}
	cashflowTotalsSourceClasses = []string{
		"", sourceSalary, sourceRSU, sourceOtherIncome, sourceProviderOut, sourceOwnConnected, sourceOwnElsewhere,
	}
)

type cashflowTotalsKey struct {
	Month  string
	Bucket cashflowBucket
}

func cashflowTotalsFlat(m map[string]map[cashflowBucket]int64) map[cashflowTotalsKey]int64 {
	out := map[cashflowTotalsKey]int64{}
	for month, buckets := range m {
		for b, cents := range buckets {
			out[cashflowTotalsKey{month, b}] = cents
		}
	}
	return out
}

// cashflowTotalsDataset seeds a deterministic mix of rows and overrides in scope,
// plus a few rows in an out-of-scope item.
func cashflowTotalsDataset(t *testing.T) *Service {
	t.Helper()
	svc := cashflowLoadService(t, []string{cashflowLoadItem}, []string{cashflowTotalsMarker})
	cashflowLoadAccount(t, svc, cashflowTotalsBankID, cashflowLoadItem, "BANK", "", nil, nil)
	cashflowLoadAccount(t, svc, cashflowTotalsCardID, cashflowLoadItem, "CREDIT", "CREDIT_CARD", nil, nil)
	cashflowLoadAccount(t, svc, cashflowTotalsOtherAcc, cashflowLoadOtherItem, "BANK", "", nil, nil)

	ids := make([]string, 0, len(cashflowTotalsClasses)+1)
	for _, class := range cashflowTotalsClasses {
		var id string
		if err := svc.DB.QueryRowContext(context.Background(), cashflowTotalsCategorySQL, class).Scan(&id); err != nil {
			t.Fatalf("seed category id for class %s: %v", class, err)
		}
		ids = append(ids, id)
	}
	ids = append(ids, cashflowTotalsUnmapped)

	rng := rand.New(rand.NewSource(cashflowTotalsSeed))
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range cashflowTotalsRows {
		acct := cashflowTotalsBankID
		if rng.Intn(2) == 0 {
			acct = cashflowTotalsCardID
		}
		cents := rng.Int63n(2*cashflowTotalsMaxCents+1) - cashflowTotalsMaxCents
		var foreign *float64
		if rng.Intn(4) == 0 {
			foreign = cashflowLoadFloat(float64(cents+cashflowTotalsForeignDiff) / 100)
		}
		status := txStatusPosted
		if rng.Intn(3) == 0 {
			status = txStatusPending
		}
		typ := txTypeDebit
		if rng.Intn(2) == 0 {
			typ = txTypeCredit
		}
		desc := fmt.Sprintf("gen %03d", i)
		if rng.Intn(4) == 0 {
			desc += " " + cashflowTotalsMarker
		}
		ownTransfer := 0
		if rng.Intn(5) == 0 {
			ownTransfer = 1
		}
		row := testfixture.Row{
			ID: fmt.Sprintf("fake-tot-%03d", i), AccountID: acct,
			Date:        base.AddDate(0, 0, rng.Intn(cashflowTotalsDaySpan)).Format(cashflowDayLayout),
			Description: testfixture.Description(desc), Amount: float64(cents) / 100, AmountAccountCurrency: foreign,
			Type: typ, Status: status, PluggyCategoryID: ids[rng.Intn(len(ids))], OwnTransfer: ownTransfer,
		}
		cashflowLoadTx(t, svc, row, cashflowTotalsSourceClasses[rng.Intn(len(cashflowTotalsSourceClasses))])
	}

	covered := map[string]bool{}
	offsets := []any{nil, cashflowTotalsBack, 0, cashflowTotalsForward}
	kinds := []any{nil, kindSpending, kindIncome, kindMove, kindInvestmentIncome}
	for i := range cashflowTotalsRows {
		if rng.Intn(2) == 0 {
			continue
		}
		offset := offsets[rng.Intn(len(offsets))]
		kind := kinds[rng.Intn(len(kinds))]
		category := ""
		if rng.Intn(2) == 0 {
			category = cashflowTotalsCategory
		}
		covered[fmt.Sprintf("offset %v", offset)] = true
		covered[fmt.Sprintf("kind %v", kind)] = true
		if _, err := svc.DB.ExecContext(context.Background(), cashflowTotalsOverrideSQL,
			fmt.Sprintf("fake-tot-%03d", i), category, cashflowTotalsStamp, offset, kind); err != nil {
			t.Fatalf("seed override %d: %v", i, err)
		}
	}
	for _, want := range []string{
		fmt.Sprintf("offset %d", cashflowTotalsBack), "offset 0", fmt.Sprintf("offset %d", cashflowTotalsForward),
		"kind " + kindSpending, "kind " + kindIncome, "kind " + kindMove, "kind " + kindInvestmentIncome,
	} {
		if !covered[want] {
			t.Fatalf("generated overrides never produced %q", want)
		}
	}

	for i := range cashflowTotalsOutRows {
		cashflowLoadTx(t, svc, testfixture.Row{
			ID: fmt.Sprintf("fake-tot-out-%03d", i), AccountID: cashflowTotalsOtherAcc, Date: "2026-10-05",
			Description: testfixture.Description("other item"), Amount: -1, Type: txTypeDebit, Status: txStatusPosted,
		}, "")
	}
	return svc
}

func TestCashflowBucketTotalsSumsPerMonthAndBucket(t *testing.T) {
	row := func(month string, bucket cashflowBucket, cents int64) cashflowClassified {
		return cashflowClassified{Input: cashflowInput{Row: cashflowRow{AccountID: "fake-tot-acc"}}, Result: cashflowResult{Bucket: bucket, EffectiveMonth: month, Cents: cents}}
	}
	tests := []struct {
		name string
		rows []cashflowClassified
		want map[string]map[cashflowBucket]int64
	}{
		{
			name: "no rows give no months",
			rows: nil,
			want: map[string]map[cashflowBucket]int64{},
		},
		{
			name: "same month and bucket add up",
			rows: []cashflowClassified{row(cashflowTotalsMonth, bucketSpending, 10000), row(cashflowTotalsMonth, bucketSpending, -4000)},
			want: map[string]map[cashflowBucket]int64{cashflowTotalsMonth: {bucketSpending: 6000}},
		},
		{
			name: "months and buckets stay apart",
			rows: []cashflowClassified{
				row(cashflowTotalsMonth, bucketIncome, 50000),
				row("2026-11", bucketIncome, 700),
				row(cashflowTotalsMonth, bucketSpending, -2000),
				row(cashflowTotalsMonth, bucketMove, 30000),
				row(cashflowTotalsMonth, bucketIncome, 100),
			},
			want: map[string]map[cashflowBucket]int64{
				cashflowTotalsMonth: {bucketIncome: 50100, bucketSpending: -2000, bucketMove: 30000},
				"2026-11":           {bucketIncome: 700},
			},
		},
		{
			name: "zero cents keep their bucket",
			rows: []cashflowClassified{row("2026-12", bucketCommitted, 0)},
			want: map[string]map[cashflowBucket]int64{"2026-12": {bucketCommitted: 0}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := cashflowBucketTotals(tt.rows)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("cashflowBucketTotals = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCashflowTotalsFractionalCentsSumExactly(t *testing.T) {
	tests := []struct {
		name    string
		amounts []float64
		want    int64
	}{
		{name: "tenth and fifth", amounts: []float64{0.1, 0.2}, want: 30},
		{name: "ten tenths", amounts: []float64{0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1}, want: 100},
		{name: "mixed repeats", amounts: []float64{0.2, 0.2, 0.2, 0.1}, want: 70},
		{name: "negative fractions", amounts: []float64{-0.1, -0.2}, want: -30},
		{name: "half cent rounds up before summing", amounts: []float64{1.005, 0.1}, want: 111},
	}
	kind := kindSpending
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var inputs []cashflowInput
			for i, amount := range tt.amounts {
				inputs = append(inputs, cashflowInput{
					Row:      cashflowRow{ID: fmt.Sprintf("fake-frac-%d", i), AccountID: "fake-frac-acc", Date: "2026-10-10", Type: txTypeDebit, Status: txStatusPosted, Amount: amount},
					Override: &cashflowOverride{Kind: &kind},
					// Account type BANK keeps the amount's sign as stored.
					AccountType: accountTypeBank,
				})
			}
			totals := cashflowBucketTotals(cashflowData{Inputs: inputs}.classifyAll())
			if got := totals[cashflowTotalsMonth][bucketSpending]; got != tt.want {
				t.Fatalf("spending cents = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestCashflowTotalsConserveOnGeneratedDataset(t *testing.T) {
	svc := cashflowTotalsDataset(t)
	data := cashflowLoadMust(t, svc)
	if len(data.Inputs) != cashflowTotalsRows {
		t.Fatalf("len(Inputs) = %d, want %d in-scope rows", len(data.Inputs), cashflowTotalsRows)
	}
	classified := data.classifyAll()
	raw, err := svc.cashflowRawSums(context.Background())
	if err != nil {
		t.Fatalf("cashflowRawSums: %v", err)
	}
	if err := cashflowConservation(classified, raw); err != nil {
		t.Fatalf("cashflowConservation: %v", err)
	}

	got := cashflowClassifiedSums(classified)
	rows := 0
	for key, want := range raw {
		g := got[key]
		if g.Cents-want.Cents != 0 || g.Rows != want.Rows {
			t.Errorf("account-month differs: cents diff %d, rows %d vs %d", g.Cents-want.Cents, g.Rows, want.Rows)
		}
		rows += g.Rows
	}
	if rows != cashflowTotalsRows {
		t.Fatalf("classified rows = %d, want %d", rows, cashflowTotalsRows)
	}
}

func TestCashflowConservationFailsOnDroppedRow(t *testing.T) {
	svc := cashflowTotalsDataset(t)
	classified := cashflowLoadMust(t, svc).classifyAll()
	raw, err := svc.cashflowRawSums(context.Background())
	if err != nil {
		t.Fatalf("cashflowRawSums: %v", err)
	}
	err = cashflowConservation(classified[1:], raw)
	if err == nil {
		t.Fatal("cashflowConservation passed with one classified row dropped")
	}
	if !strings.HasPrefix(err.Error(), "cash flow conservation failed") {
		t.Fatalf("error = %q, want the fixed conservation text", err)
	}
	if strings.Contains(err.Error(), "fake-tot") {
		t.Fatalf("error leaks a row id: %q", err)
	}
}

func TestCashflowTotalsMoveOneRowByMonthOffset(t *testing.T) {
	svc := cashflowTotalsDataset(t)
	ctx := context.Background()
	classified := cashflowLoadMust(t, svc).classifyAll()
	before := cashflowBucketTotals(classified)

	var target *cashflowClassified
	for i := range classified {
		c := &classified[i]
		if c.Input.Override == nil && c.Result.Cents != 0 && c.Result.EffectiveMonth != "" {
			target = c
			break
		}
	}
	if target == nil {
		t.Fatal("no override-free row with cents to move")
	}
	moved := target.Result.Cents
	from := target.Result.EffectiveMonth
	to := cashflowAddMonths(from, cashflowTotalsForward)

	if _, err := svc.DB.ExecContext(ctx, cashflowTotalsShiftSQL, target.Input.Row.ID, cashflowTotalsStamp, cashflowTotalsForward); err != nil {
		t.Fatalf("write month_offset override: %v", err)
	}
	after := cashflowBucketTotals(cashflowLoadMust(t, svc).classifyAll())

	b, a := cashflowTotalsFlat(before), cashflowTotalsFlat(after)
	want := map[cashflowTotalsKey]int64{
		{from, target.Result.Bucket}: -moved,
		{to, target.Result.Bucket}:   moved,
	}
	keys := map[cashflowTotalsKey]bool{}
	for k := range b {
		keys[k] = true
	}
	for k := range a {
		keys[k] = true
	}
	var sumBefore, sumAfter int64
	for k := range keys {
		diff := a[k] - b[k]
		if diff != want[k] {
			t.Errorf("%s/%s changed by %d, want %d", k.Month, k.Bucket, diff, want[k])
		}
		sumBefore += b[k]
		sumAfter += a[k]
	}
	if sumBefore != sumAfter {
		t.Fatalf("total across months changed from %d to %d", sumBefore, sumAfter)
	}
}
