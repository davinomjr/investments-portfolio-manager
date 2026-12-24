package services

import "testing"

// A shifted provider row counts in the month it is moved to, and keeps its step.
func TestCashflowProviderStepsHonourMonthOffset(t *testing.T) {
	shift := 1
	in := withOverride(provStepDollar(provStepRSUText, txTypeCredit, 10, 5100), cashflowOverride{MonthOffset: &shift}, nil)
	got := classifyCashflow(in)
	if got.Bucket != bucketIncome || got.Category != "RSU" {
		t.Fatalf("bucket %q category %q, want RSU income", got.Bucket, got.Category)
	}
	if got.EffectiveMonth != "2027-01" {
		t.Errorf("effective month = %q, want 2027-01", got.EffectiveMonth)
	}
}

// A category-only edit on a provider-out debit of a bank account changes nothing and does not queue the row.
func TestCashflowBankSideProviderOutCategoryOnlyNotQueued(t *testing.T) {
	in := withOverride(bankSideInput("fake provider", txTypeDebit, -300, sourceProviderOut, true), cashflowOverride{Category: "Salary"}, []string{"Salary"})
	c := cashflowClassified{Input: in, Result: classifyCashflow(in)}
	if c.Result.Bucket != bucketMove || c.Result.Sub != subOwnTransfer {
		t.Errorf("result %+v, want an own transfer", c.Result)
	}
	if c.Result.ReviewReason != "" || cashflowInReview(c, nil) {
		t.Errorf("category-only edit on a provider debit queued it: %+v", c.Result)
	}
}
