package services

import "testing"

// Every bucket the classifier can return must be a valid filter value, including committed.
func TestCashflowTransactionsValidBuckets(t *testing.T) {
	valid := []cashflowBucket{
		bucketIncome, bucketSpending, bucketMove, bucketInvestmentIncome, bucketNotCounted, bucketCommitted,
	}
	for _, b := range valid {
		if !ValidCashflowBucket(string(b)) {
			t.Fatalf("ValidCashflowBucket(%q) = false, want true", b)
		}
	}
	for _, bad := range []string{"", "bogus", "Committed"} {
		if ValidCashflowBucket(bad) {
			t.Fatalf("ValidCashflowBucket(%q) = true, want false", bad)
		}
	}
}
