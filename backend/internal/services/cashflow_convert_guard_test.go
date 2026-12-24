package services

import (
	"context"
	"fmt"
	"math/rand"
	"testing"
	"time"
)

// A row with no currency in the active dollar account has no reais amount, even with a manual income kind.
func TestCashflowConvertEmptyCurrencyHasNoAmount(t *testing.T) {
	svc, _ := cashflowConvertFixture(t, true, true)
	cashflowConvertRow(t, svc, "fake-usd-nocur", cfConvRateDay, 1000, "")
	if _, err := svc.DB.ExecContext(context.Background(),
		`INSERT INTO transaction_overrides(transaction_id, category, kind, updated_at) VALUES('fake-usd-nocur', '', ?, '2026-12-01T00:00:00Z')`, kindIncome); err != nil {
		t.Fatalf("set kind: %v", err)
	}
	if _, err := cashflowSummaryWithin(t, svc, cashflowSnapshotTimeout); err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	d, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("loadCashflow: %v", err)
	}
	got := noAmountByID(d.classifyAll())["fake-usd-nocur"].Result
	if !got.NoAmount || got.Cents != 0 || got.Bucket != bucketNotCounted || got.ReviewReason != reasonNoReaisAmount {
		t.Errorf("row with no currency = %+v, want no amount, no cents, not counted, reason %q", got, reasonNoReaisAmount)
	}
}

// Rows of a generated set, each on its own day ten days apart, with a rate stored 0 to 9 days before it (or none
// reached within 7 days). Amounts and rates are one-decimal and two-decimal, so exact halves of both signs occur.
// The loader and the conservation query must agree on every row, and the summary must not fail.
func TestCashflowConvertGeneratedRowsConserve(t *testing.T) {
	svc, _ := cashflowConvertFixture(t, true, true)
	rng := rand.New(rand.NewSource(7))
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	want := map[string]int64{}
	for i := 0; i < 300; i++ {
		day := base.AddDate(0, 0, i*10)
		rowDay := day.Format("2006-01-02")
		gap := rng.Intn(10)
		intPart, tenth := 4+rng.Intn(3), rng.Intn(10)
		cents := int64(rng.Intn(20001) - 10000)
		id := fmt.Sprintf("fake-gen-%03d", i)
		cashflowConvertRow(t, svc, id, rowDay, float64(cents)/100, fxDollarCurrency)
		if gap <= 7 {
			cashflowConvertStoreRate(t, svc, day.AddDate(0, 0, -gap).Format("2006-01-02"), fmt.Sprintf("%d.%d", intPart, tenth))
			// cents = amount * buy * 100 = c * p / 10, with buy = p / 10; halves away from zero.
			p := int64(intPart*10 + tenth)
			want[id] = roundHalfAwayInts(cents*p, 10)
		}
	}
	if _, err := cashflowSummaryWithin(t, svc, cashflowSnapshotTimeout); err != nil {
		t.Fatalf("CashflowSummary over generated rows: %v", err)
	}
	d, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("loadCashflow: %v", err)
	}
	rows := noAmountByID(d.classifyAll())
	for i := 0; i < 300; i++ {
		id := fmt.Sprintf("fake-gen-%03d", i)
		res := rows[id].Result
		cents, ok := want[id]
		if ok == res.NoAmount || (ok && res.Cents != cents) {
			t.Errorf("%s: cents %d no amount %v, want cents %d (rate found %v)", id, res.Cents, res.NoAmount, cents, ok)
		}
	}
}

// roundHalfAwayInts rounds num/den to the nearest integer, halves away from zero. den is positive.
func roundHalfAwayInts(num, den int64) int64 {
	abs := num
	if abs < 0 {
		abs = -abs
	}
	r := (2*abs + den) / (2 * den)
	if num < 0 {
		return -r
	}
	return r
}
