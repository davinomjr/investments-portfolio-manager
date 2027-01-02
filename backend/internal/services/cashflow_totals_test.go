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

// cashflowTotalsToday is fixed: the dataset spans 455 days from its start, and the rows are classified against the clock.
var cashflowTotalsToday = time.Date(2026, time.December, 15, 12, 0, 0, 0, snapshotLocation)

const (
	cashflowTotalsSeed                       = 20261221
	cashflowTotalsRows                       = 300
	cashflowTotalsOutRows                    = 5
	cashflowTotalsMaxCents                   = 1_000_000
	cashflowTotalsForeignDiff                = 37
	cashflowTotalsDaySpan                    = 455
	cashflowTotalsStart                      = "2026-01-01"
	cashflowTotalsDate                       = "2026-10-10"
	cashflowTotalsOtherDate                  = "2026-10-05"
	cashflowTotalsMonth                      = "2026-10"
	cashflowTotalsNextMonth                  = "2026-11"
	cashflowTotalsLastMonth                  = "2026-12"
	cashflowTotalsBankID                     = "fake-tot-bank"
	cashflowTotalsCardID                     = "fake-tot-card"
	cashflowTotalsOtherAcc                   = "fake-tot-other-acc"
	cashflowTotalsHandAcc                    = "fake-tot-hand-acc"
	cashflowTotalsUnmapped                   = "fake-tot-unmapped"
	cashflowTotalsMarker                     = "liquidez"
	cashflowTotalsCategory                   = "Groceries"
	cashflowTotalsStamp                      = "2026-12-01T00:00:00Z"
	cashflowTotalsBack                       = -1
	cashflowTotalsForward                    = 1
	cashflowTotalsOutOfRange                 = 2
	cashflowTotalsReviewedYes                = 1
	cashflowTotalsReviewedNo                 = 0
	cashflowTotalsIDPrefix                   = "fake-tot-"
	cashflowTotalsRowFmt                     = cashflowTotalsIDPrefix + "%03d"
	cashflowTotalsOutRowFmt                  = "fake-tot-out-%03d"
	cashflowTotalsEmptyBucket cashflowBucket = ""
	cashflowTotalsUnknown     cashflowBucket = "fake-bucket"
	cashflowTotalsCategorySQL                = `SELECT pluggy_category_id FROM cashflow_category_map WHERE class = ? ORDER BY pluggy_category_id LIMIT 1`
	cashflowTotalsOverrideSQL                = `INSERT INTO transaction_overrides(transaction_id, category, updated_at, month_offset, kind, reviewed) VALUES(?, ?, ?, ?, ?, ?)`
	cashflowTotalsShiftSQL                   = `INSERT INTO transaction_overrides(transaction_id, category, updated_at, month_offset) VALUES(?, '', ?, ?)`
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

type cashflowTotalsOverride struct {
	category string
	offset   int
	kind     any
	reviewed any
}

// cashflowTotalsOverrideCombos is the cross product of override fields; the dataset
// gives one combination to each of the first rows.
func cashflowTotalsOverrideCombos() []cashflowTotalsOverride {
	var out []cashflowTotalsOverride
	for _, category := range []string{"", cashflowTotalsCategory} {
		for _, offset := range []int{cashflowTotalsBack, 0, cashflowTotalsForward, cashflowTotalsOutOfRange} {
			for _, kind := range []any{nil, kindSpending, kindIncome, kindMove, kindInvestmentIncome} {
				for _, reviewed := range []any{nil, cashflowTotalsReviewedYes, cashflowTotalsReviewedNo} {
					out = append(out, cashflowTotalsOverride{category: category, offset: offset, kind: kind, reviewed: reviewed})
				}
			}
		}
	}
	return out
}

func cashflowTotalsRowID(i int) string { return fmt.Sprintf(cashflowTotalsRowFmt, i) }

func cashflowTotalsFlat(m map[string]map[cashflowBucket]int64) map[cashflowTotalsKey]int64 {
	out := map[cashflowTotalsKey]int64{}
	for month, buckets := range m {
		for b, cents := range buckets {
			out[cashflowTotalsKey{month, b}] = cents
		}
	}
	return out
}

func cashflowTotalsDeref[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}

func cashflowTotalsTuple(o *cashflowOverride) string {
	return fmt.Sprintf("%q %v %v %v", o.Category, cashflowTotalsDeref(o.MonthOffset), cashflowTotalsDeref(o.Kind), cashflowTotalsDeref(o.Reviewed))
}

// cashflowTotalsDataset seeds a deterministic mix of rows and overrides in scope,
// plus a few rows in an out-of-scope item, and checks that the mix is complete.
func cashflowTotalsDataset(t *testing.T) *Service {
	t.Helper()
	svc := cashflowLoadService(t, []string{cashflowLoadItem}, []string{cashflowTotalsMarker})
	svc.now = func() time.Time { return cashflowTotalsToday }
	cashflowLoadAccount(t, svc, cashflowTotalsBankID, cashflowLoadItem, accountTypeBank, "", nil, nil)
	cashflowLoadAccount(t, svc, cashflowTotalsCardID, cashflowLoadItem, accountTypeCredit, "CREDIT_CARD", nil, nil)
	cashflowLoadAccount(t, svc, cashflowTotalsOtherAcc, cashflowLoadOtherItem, accountTypeBank, "", nil, nil)

	ids := make([]string, 0, len(cashflowTotalsClasses)+1)
	for _, class := range cashflowTotalsClasses {
		var id string
		if err := svc.DB.QueryRowContext(context.Background(), cashflowTotalsCategorySQL, class).Scan(&id); err != nil {
			t.Fatalf("seed category id for class %s: %v", class, err)
		}
		ids = append(ids, id)
	}
	ids = append(ids, cashflowTotalsUnmapped)

	base, err := time.Parse(cashflowDayLayout, cashflowTotalsStart)
	if err != nil {
		t.Fatalf("parse start date: %v", err)
	}
	rng := rand.New(rand.NewSource(cashflowTotalsSeed))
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
			ID: cashflowTotalsRowID(i), AccountID: acct,
			Date:        base.AddDate(0, 0, rng.Intn(cashflowTotalsDaySpan)).Format(cashflowDayLayout),
			Description: testfixture.Description(desc), Amount: float64(cents) / 100, AmountAccountCurrency: foreign,
			Type: typ, Status: status, PluggyCategoryID: ids[rng.Intn(len(ids))], OwnTransfer: ownTransfer,
		}
		cashflowLoadTx(t, svc, row, cashflowTotalsSourceClasses[rng.Intn(len(cashflowTotalsSourceClasses))])
	}

	combos := cashflowTotalsOverrideCombos()
	if len(combos) > cashflowTotalsRows {
		t.Fatalf("%d override combinations do not fit in %d rows", len(combos), cashflowTotalsRows)
	}
	for i, c := range combos {
		if _, err := svc.DB.ExecContext(context.Background(), cashflowTotalsOverrideSQL,
			cashflowTotalsRowID(i), c.category, cashflowTotalsStamp, c.offset, c.kind, c.reviewed); err != nil {
			t.Fatalf("seed override %d: %v", i, err)
		}
	}

	for i := range cashflowTotalsOutRows {
		cashflowLoadTx(t, svc, testfixture.Row{
			ID: fmt.Sprintf(cashflowTotalsOutRowFmt, i), AccountID: cashflowTotalsOtherAcc, Date: cashflowTotalsOtherDate,
			Description: testfixture.Description("other item"), Amount: -1, Type: txTypeDebit, Status: txStatusPosted,
		}, "")
	}
	cashflowTotalsCovered(t, svc)
	return svc
}

// cashflowTotalsCovered fails when the generated data misses a case the tests rely on.
func cashflowTotalsCovered(t *testing.T, svc *Service) {
	t.Helper()
	data := cashflowLoadMust(t, svc)
	types, statuses, classes, sources := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	tuples := map[string]bool{}
	foreign := 0
	for _, in := range data.Inputs {
		types[in.AccountType] = true
		statuses[in.Row.Status] = true
		sources[in.Row.SourceClass] = true
		if entry, ok := in.Classes[in.Row.PluggyCategoryID]; ok {
			classes[entry.Class] = true
		}
		if a := in.Row.AmountAccountCurrency; a != nil && *a != in.Row.Amount {
			foreign++
		}
		if in.Override != nil {
			tuples[cashflowTotalsTuple(in.Override)] = true
		}
	}
	for _, at := range []string{accountTypeBank, accountTypeCredit} {
		if !types[at] {
			t.Fatalf("generated data has no %s rows", at)
		}
	}
	for _, s := range []string{txStatusPosted, txStatusPending} {
		if !statuses[s] {
			t.Fatalf("generated data has no %s rows", s)
		}
	}
	for _, c := range cashflowTotalsClasses {
		if !classes[c] {
			t.Fatalf("generated data has no row mapped to class %s", c)
		}
	}
	for _, s := range cashflowTotalsSourceClasses {
		if !sources[s] {
			t.Fatalf("generated data has no row with source class %q", s)
		}
	}
	if foreign == 0 {
		t.Fatal("generated data has no foreign-currency rows")
	}
	if want := len(cashflowTotalsOverrideCombos()); len(tuples) != want {
		t.Fatalf("generated overrides cover %d combinations, want %d", len(tuples), want)
	}
}

func TestCashflowBucketTotalsSumsPerMonthAndBucket(t *testing.T) {
	row := func(month string, bucket cashflowBucket, cents int64) cashflowClassified {
		return cashflowClassified{Input: cashflowInput{Row: cashflowRow{AccountID: cashflowTotalsHandAcc}}, Result: cashflowResult{Bucket: bucket, EffectiveMonth: month, Cents: cents}}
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
				row(cashflowTotalsNextMonth, bucketIncome, 700),
				row(cashflowTotalsMonth, bucketSpending, -2000),
				row(cashflowTotalsMonth, bucketMove, 30000),
				row(cashflowTotalsMonth, bucketIncome, 100),
			},
			want: map[string]map[cashflowBucket]int64{
				cashflowTotalsMonth:     {bucketIncome: 50100, bucketSpending: -2000, bucketMove: 30000},
				cashflowTotalsNextMonth: {bucketIncome: 700},
			},
		},
		{
			name: "zero cents keep their bucket",
			rows: []cashflowClassified{row(cashflowTotalsLastMonth, bucketCommitted, 0)},
			want: map[string]map[cashflowBucket]int64{cashflowTotalsLastMonth: {bucketCommitted: 0}},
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
					Row:      cashflowRow{ID: fmt.Sprintf("fake-frac-%d", i), AccountID: "fake-frac-acc", Date: cashflowTotalsDate, Type: txTypeDebit, Status: txStatusPosted, Amount: amount},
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

func cashflowTotalsCopy(rows []cashflowClassified) []cashflowClassified {
	return append([]cashflowClassified(nil), rows...)
}

// cashflowTotalsRawWithout removes one row's count and cents from a copy of the raw sums.
func cashflowTotalsRawWithout(raw map[cashflowAccountMonth]cashflowSum, r cashflowClassified) map[cashflowAccountMonth]cashflowSum {
	out := make(map[cashflowAccountMonth]cashflowSum, len(raw))
	for k, v := range raw {
		out[k] = v
	}
	key := cashflowAccountMonth{AccountID: r.Input.Row.AccountID, Month: r.Result.EffectiveMonth}
	s := out[key]
	if s.Rows <= 1 {
		delete(out, key)
	} else {
		s.Rows--
		s.Cents -= r.Result.Cents
		out[key] = s
	}
	return out
}

func TestCashflowConservationFailsOnPlantedMismatch(t *testing.T) {
	svc := cashflowTotalsDataset(t)
	classified := cashflowLoadMust(t, svc).classifyAll()
	raw, err := svc.cashflowRawSums(context.Background())
	if err != nil {
		t.Fatalf("cashflowRawSums: %v", err)
	}
	if err := cashflowConservation(classified, raw); err != nil {
		t.Fatalf("control: unmodified data must conserve: %v", err)
	}

	target := -1
	for i, c := range classified {
		if c.Result.Cents != 0 && c.Result.EffectiveMonth != "" {
			target = i
			break
		}
	}
	if target < 0 {
		t.Fatal("no row with cents to plant a mismatch on")
	}
	row := classified[target]

	dropped := cashflowTotalsCopy(classified)
	dropped = append(dropped[:target], dropped[target+1:]...)

	moved := cashflowTotalsCopy(classified)
	moved[target].Result.EffectiveMonth = cashflowAddMonths(row.Result.EffectiveMonth, cashflowTotalsForward)

	emptied := cashflowTotalsCopy(classified)
	emptied[target].Result.Bucket = cashflowTotalsEmptyBucket

	unknown := cashflowTotalsCopy(classified)
	unknown[target].Result.Bucket = cashflowTotalsUnknown

	tests := []struct {
		name       string
		classified []cashflowClassified
		raw        map[cashflowAccountMonth]cashflowSum
	}{
		{"dropped row", dropped, raw},
		{"row counted twice", append(cashflowTotalsCopy(classified), row), raw},
		{"row month changed", moved, raw},
		{"row missing from raw side", classified, cashflowTotalsRawWithout(raw, row)},
		{"row with empty bucket", emptied, raw},
		{"row with unknown bucket", unknown, raw},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := cashflowConservation(tt.classified, tt.raw)
			if err == nil {
				t.Fatal("cashflowConservation passed on planted mismatch")
			}
			if !strings.HasPrefix(err.Error(), cashflowConservationMsg) {
				t.Fatalf("error = %q, want the fixed conservation text", err)
			}
			if strings.Contains(err.Error(), cashflowTotalsIDPrefix) {
				t.Fatalf("error leaks an id: %q", err)
			}
		})
	}
}

// cashflowTotalsFindMovable returns an override-free row with cents, on a card with a
// foreign amount when card is set, otherwise on a bank account.
func cashflowTotalsFindMovable(t *testing.T, classified []cashflowClassified, card bool) *cashflowClassified {
	t.Helper()
	for i := range classified {
		c := &classified[i]
		if c.Input.Override != nil || c.Result.Cents == 0 || c.Result.EffectiveMonth == "" {
			continue
		}
		if card {
			if c.Input.AccountType == accountTypeCredit && c.Input.Row.AmountAccountCurrency != nil {
				return c
			}
			continue
		}
		if c.Input.AccountType == accountTypeBank {
			return c
		}
	}
	t.Fatalf("no movable row (card=%v)", card)
	return nil
}

func TestCashflowTotalsMoveOneRowByMonthOffset(t *testing.T) {
	tests := []struct {
		name  string
		shift int
		card  bool
	}{
		{name: "bank row forward", shift: cashflowTotalsForward},
		{name: "bank row back", shift: cashflowTotalsBack},
		{name: "card row with foreign amount forward", shift: cashflowTotalsForward, card: true},
		{name: "card row with foreign amount back", shift: cashflowTotalsBack, card: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := cashflowTotalsDataset(t)
			ctx := context.Background()
			classified := cashflowLoadMust(t, svc).classifyAll()
			before := cashflowTotalsFlat(cashflowBucketTotals(classified))

			target := cashflowTotalsFindMovable(t, classified, tt.card)
			moved := target.Result.Cents
			from := target.Result.EffectiveMonth
			to := cashflowAddMonths(from, tt.shift)

			if _, err := svc.DB.ExecContext(ctx, cashflowTotalsShiftSQL, target.Input.Row.ID, cashflowTotalsStamp, tt.shift); err != nil {
				t.Fatalf("write month_offset override: %v", err)
			}
			after := cashflowLoadMust(t, svc).classifyAll()
			raw, err := svc.cashflowRawSums(ctx)
			if err != nil {
				t.Fatalf("cashflowRawSums: %v", err)
			}
			if err := cashflowConservation(after, raw); err != nil {
				t.Fatalf("cashflowConservation after move: %v", err)
			}
			a := cashflowTotalsFlat(cashflowBucketTotals(after))

			want := map[cashflowTotalsKey]int64{
				{from, target.Result.Bucket}: -moved,
				{to, target.Result.Bucket}:   moved,
			}
			keys := map[cashflowTotalsKey]bool{}
			for k := range before {
				keys[k] = true
			}
			for k := range a {
				keys[k] = true
			}
			var sumBefore, sumAfter int64
			for k := range keys {
				if diff := a[k] - before[k]; diff != want[k] {
					t.Errorf("%s/%s changed by %d, want %d", k.Month, k.Bucket, diff, want[k])
				}
				sumBefore += before[k]
				sumAfter += a[k]
			}
			if sumBefore != sumAfter {
				t.Fatalf("total across months changed from %d to %d", sumBefore, sumAfter)
			}
		})
	}
}

// Each row rounds to a centavo before summing. Summing the floats first gives
// half the total here, so this fails if the raw sum is taken that way.
func TestCashflowTotalsRoundsEachRowBeforeSumming(t *testing.T) {
	const (
		rows       = 200
		rowCentavo = 1
	)
	svc := cashflowLoadService(t, []string{cashflowLoadItem}, nil)
	cashflowLoadAccount(t, svc, cashflowTotalsBankID, cashflowLoadItem, accountTypeBank, "", nil, nil)
	for i := range rows {
		cashflowLoadTx(t, svc, testfixture.Row{
			ID: fmt.Sprintf("fake-tiny-%03d", i), AccountID: cashflowTotalsBankID, Date: cashflowTotalsDate,
			Description: testfixture.Description("tiny amount"), Amount: 0.005, Type: txTypeCredit, Status: txStatusPosted,
		}, "")
	}
	classified := cashflowLoadMust(t, svc).classifyAll()
	raw, err := svc.cashflowRawSums(context.Background())
	if err != nil {
		t.Fatalf("cashflowRawSums: %v", err)
	}
	key := cashflowAccountMonth{AccountID: cashflowTotalsBankID, Month: cashflowTotalsMonth}
	if got := raw[key].Cents; got != rows*rowCentavo {
		t.Fatalf("raw cents = %d, want %d", got, rows*rowCentavo)
	}
	if err := cashflowConservation(classified, raw); err != nil {
		t.Fatalf("cashflowConservation: %v", err)
	}
}
