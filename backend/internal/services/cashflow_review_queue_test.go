package services

import (
	"context"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Descriptions come from testfixture.Description.

const (
	cashflowQueueDefaultPage  = 1
	cashflowQueueWholePage    = 500
	cashflowQueueKindRowID    = "fake-queue-kind"
	cashflowQueueKindDate     = "2026-12-10"
	cashflowQueueKindCents    = -5000
	cashflowQueueBankAccount  = "a"
	cashflowQueueSeedTotal    = 1
	cashflowQueueNoReasonWant = ""
)

func cashflowQueueFind(items []models.CashflowReviewItem, id string) (models.CashflowReviewItem, bool) {
	for _, it := range items {
		if it.ID == id {
			return it, true
		}
	}
	return models.CashflowReviewItem{}, false
}

func TestCashflowReviewQueueMatchesSummaryOracle(t *testing.T) {
	svc, summary := cashflowOracleSummaryLoad(t)
	ctx := context.Background()

	whole, err := svc.CashflowReview(ctx, cashflowQueueNoReasonWant, cashflowQueueDefaultPage, cashflowQueueWholePage)
	if err != nil {
		t.Fatalf("CashflowReview whole queue: %v", err)
	}
	if whole.Total != summary.Review.Total {
		t.Errorf("whole queue total = %d, want review.total %d", whole.Total, summary.Review.Total)
	}

	for _, reason := range cashflowKnownReviewReasons {
		page, err := svc.CashflowReview(ctx, reason, cashflowQueueDefaultPage, cashflowQueueWholePage)
		if err != nil {
			t.Fatalf("CashflowReview(%s): %v", reason, err)
		}
		if page.Total != summary.Review.ByReason[reason] {
			t.Errorf("%s total = %d, want by_reason %d", reason, page.Total, summary.Review.ByReason[reason])
		}
		for i, it := range page.Items {
			if it.Reason != reason {
				t.Errorf("%s item %s has reason %q", reason, it.ID, it.Reason)
			}
			if !testfixture.HasPrefix(it.Description) {
				t.Errorf("%s item %s has no description", reason, it.ID)
			}
			if i > 0 {
				prev := page.Items[i-1]
				if prev.Date < it.Date || (prev.Date == it.Date && prev.ID > it.ID) {
					t.Errorf("%s items out of order at %d: %s/%s before %s/%s", reason, i, prev.Date, prev.ID, it.Date, it.ID)
				}
			}
		}
	}
}

func TestCashflowReviewQueueKindOverrideReturnsToRuleReason(t *testing.T) {
	svc := cashflowOracleSeed(t, []cashflowOracleRow{{
		ID: cashflowQueueKindRowID, Account: cashflowQueueBankAccount, Date: cashflowQueueKindDate,
		Type: txTypeDebit, Cents: cashflowQueueKindCents,
		Override: &cashflowOracleOverride{Kind: cashflowOracleKind(kindMove)},
	}})
	ctx := context.Background()

	var row cashflowClassified
	for _, c := range cashflowLoadMust(t, svc).classifyAll() {
		if c.Input.Row.ID == cashflowQueueKindRowID {
			row = c
		}
	}
	want := cashflowReviewReason(row)
	if want == cashflowQueueNoReasonWant {
		t.Fatalf("rule reason is empty; the fixture does not flag the row")
	}

	page, err := svc.CashflowReview(ctx, cashflowQueueNoReasonWant, cashflowQueueDefaultPage, cashflowQueueWholePage)
	if err != nil {
		t.Fatalf("CashflowReview: %v", err)
	}
	it, ok := cashflowQueueFind(page.Items, cashflowQueueKindRowID)
	if !ok {
		t.Fatalf("unreviewed row with a kind override is missing from the queue")
	}
	if it.Reason != want {
		t.Errorf("queue reason = %q, want the rule reason %q", it.Reason, want)
	}
}

func TestCashflowReviewQueueSeedRemovalAddsRowToSummaryAndQueue(t *testing.T) {
	svc := newTestServiceWithConfig(t, config.Config{
		DefaultUserID: 1,
		PluggyItemIDs: []string{cashflowReviewItem},
	})
	ctx := context.Background()
	cashflowLoadAccount(t, svc, cashflowReviewAccount, cashflowReviewItem, accountTypeBank, "", "2026-12-01", "2026-12-01")
	cashflowLoadTx(t, svc, testfixture.Row{
		ID: cashflowReviewTxID, AccountID: cashflowReviewAccount, Date: cashflowReviewDate,
		Description: testfixture.Description(cashflowReviewTxID), Amount: -50, Type: txTypeDebit,
		Status: "POSTED", PluggyCategoryID: cashflowReviewPluggyCat,
	}, sourceOwnElsewhere)

	var seedName string
	if err := svc.DB.QueryRowContext(ctx, cashflowReviewPickSeed).Scan(&seedName); err != nil {
		t.Fatalf("pick seed category: %v", err)
	}
	if _, err := svc.DB.ExecContext(ctx, cashflowReviewOverride, cashflowReviewTxID, seedName, 1); err != nil {
		t.Fatalf("seed reviewed override: %v", err)
	}

	before, err := svc.CashflowReview(ctx, cashflowQueueNoReasonWant, cashflowQueueDefaultPage, cashflowQueueWholePage)
	if err != nil {
		t.Fatalf("CashflowReview before: %v", err)
	}
	// Not counted yet with no kind stays queued whatever its reviewed mark says (R9a).
	if _, ok := cashflowQueueFind(before.Items, cashflowReviewTxID); !ok || before.Total != 1 {
		t.Fatalf("not counted yet, reviewed, no kind: not queued, total = %d", before.Total)
	}

	if _, err := svc.DB.ExecContext(ctx, cashflowReviewDropSeed, seedName); err != nil {
		t.Fatalf("drop seed category: %v", err)
	}

	after, err := svc.CashflowReview(ctx, cashflowQueueNoReasonWant, cashflowQueueDefaultPage, cashflowQueueWholePage)
	if err != nil {
		t.Fatalf("CashflowReview after: %v", err)
	}
	if _, ok := cashflowQueueFind(after.Items, cashflowReviewTxID); !ok || after.Total != cashflowQueueSeedTotal {
		t.Errorf("after removing %s from the seed: total = %d, row listed = %v", seedName, after.Total, ok)
	}

	summary, err := svc.CashflowSummary(ctx)
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	if summary.Review.Total != cashflowQueueSeedTotal {
		t.Errorf("summary review.total = %d, want %d", summary.Review.Total, cashflowQueueSeedTotal)
	}
	sum := 0
	for _, n := range summary.Review.ByReason {
		sum += n
	}
	if sum != cashflowQueueSeedTotal {
		t.Errorf("summary by_reason sums to %d, want %d", sum, cashflowQueueSeedTotal)
	}
	for _, reason := range cashflowKnownReviewReasons {
		page, err := svc.CashflowReview(ctx, reason, cashflowQueueDefaultPage, cashflowQueueWholePage)
		if err != nil {
			t.Fatalf("CashflowReview(%s): %v", reason, err)
		}
		if page.Total != summary.Review.ByReason[reason] {
			t.Errorf("%s: queue total = %d, want by_reason %d", reason, page.Total, summary.Review.ByReason[reason])
		}
	}
}

func TestValidCashflowReason(t *testing.T) {
	tests := []struct {
		name, reason string
		want         bool
	}{
		{"bank transfers is known", reasonBankTransfers, true},
		{"uncategorized is known", reasonUncategorized, true},
		{"exchange is known", reasonExchange, true},
		{"own account elsewhere is known", reasonOwnAccountElsewhere, true},
		{"empty is not a reason", cashflowQueueNoReasonWant, false},
		{"unknown is not a reason", "bogus", false},
		{"case must match", "Uncategorized", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidCashflowReason(tt.reason); got != tt.want {
				t.Errorf("ValidCashflowReason(%q) = %v, want %v", tt.reason, got, tt.want)
			}
		})
	}
}
