package services

import (
	"context"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Descriptions come from testfixture.Description.

const (
	cashflowReviewItem      = "item-review"
	cashflowReviewAccount   = "fake-acc-review"
	cashflowReviewDate      = "2026-12-10"
	cashflowReviewToday     = "2026-12-21"
	cashflowReviewPickSeed  = `SELECT name FROM cashflow_categories ORDER BY name LIMIT 1`
	cashflowReviewDropSeed  = `DELETE FROM cashflow_categories WHERE name = ?`
	cashflowReviewOverride  = `INSERT INTO transaction_overrides(transaction_id, category, updated_at, reviewed) VALUES(?, ?, '2026-12-01T00:00:00Z', ?)`
	cashflowReviewTxID      = "fake-tx-review"
	cashflowReviewPluggyCat = "fake-pluggy-review"
)

var cashflowReviewKnownReasons = []string{reasonBankTransfers, reasonUncategorized, reasonExchange, reasonOwnAccountElsewhere}

func cashflowReviewBool(b bool) *bool { return &b }

// cashflowReviewRow builds a row the classifier flags with the given reason, so membership
// is checked on the same path the summary uses. An empty reason is an unflagged spending row.
func cashflowReviewRow(reason string, override *cashflowOverride) cashflowClassified {
	pc, source := cashflowReasonPCSpend, ""
	switch reason {
	case reasonExchange:
		pc = cashflowReasonPCExchange
	case reasonOwnAccountElsewhere:
		pc, source = cashflowReasonPCTransfer, sourceOwnElsewhere
	case reasonBankTransfers:
		pc = cashflowReasonPCTransfer
	case reasonUncategorized:
		pc = cashflowReasonPCUnmapped
	}
	return cashflowReasonRow(cashflowReasonInput("row-"+reason, pc, source, override))
}

func TestCashflowInReviewMembership(t *testing.T) {
	seed := map[string]bool{"in-seed": true}
	tests := []struct {
		name string
		row  cashflowClassified
		want bool
	}{
		{"flagged and unreviewed without override is in", cashflowReviewRow(reasonUncategorized, nil), true},
		{"flagged with override but reviewed nil is in", cashflowReviewRow(reasonUncategorized, &cashflowOverride{}), true},
		{"flagged with reviewed false is in", cashflowReviewRow(reasonBankTransfers, &cashflowOverride{Reviewed: cashflowReviewBool(false)}), true},
		{"not counted yet with no kind stays in even when reviewed with no category", cashflowReviewRow(reasonExchange, &cashflowOverride{Reviewed: cashflowReviewBool(true)}), true},
		{"not counted yet with no kind stays in when reviewed with seed category", cashflowReviewRow(reasonExchange, &cashflowOverride{Category: "in-seed", Reviewed: cashflowReviewBool(true)}), true},
		{"flagged, reviewed, category not in seed is in", cashflowReviewRow(reasonExchange, &cashflowOverride{Category: "orphan", Reviewed: cashflowReviewBool(true)}), true},
		{"unflagged unreviewed is never in", cashflowReviewRow("", nil), false},
		{"unflagged with orphan category is never in", cashflowReviewRow("", &cashflowOverride{Category: "orphan"}), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := cashflowInReview(tt.row, seed); got != tt.want {
				t.Errorf("cashflowInReview() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCashflowReviewCountsByReasonAndTotal(t *testing.T) {
	seed := map[string]bool{"in-seed": true}
	rows := []cashflowClassified{
		cashflowReviewRow(reasonUncategorized, nil),
		cashflowReviewRow(reasonUncategorized, nil),
		cashflowReviewRow(reasonExchange, nil),
		cashflowReviewRow(reasonOwnAccountElsewhere, &cashflowOverride{Category: "orphan", Reviewed: cashflowReviewBool(true)}),
		cashflowReviewRow(reasonExchange, &cashflowOverride{Category: "in-seed", Reviewed: cashflowReviewBool(true)}),
		cashflowReviewRow("", &cashflowOverride{Category: "orphan"}),
	}
	got := cashflowReviewCounts(rows, seed)

	wantByReason := map[string]int{
		reasonBankTransfers:       0,
		reasonUncategorized:       2,
		reasonExchange:            2,
		reasonOwnAccountElsewhere: 1,
	}
	if len(got.ByReason) != len(wantByReason) {
		t.Fatalf("len(ByReason) = %d, want %d: %v", len(got.ByReason), len(wantByReason), got.ByReason)
	}
	sum := 0
	for reason, want := range wantByReason {
		if got.ByReason[reason] != want {
			t.Errorf("ByReason[%s] = %d, want %d", reason, got.ByReason[reason], want)
		}
		sum += got.ByReason[reason]
	}
	if got.Total != sum {
		t.Errorf("Total = %d, want %d (sum of the known reasons)", got.Total, sum)
	}
}

func TestCashflowReviewCountsEmptyHasAllKnownKeys(t *testing.T) {
	got := cashflowReviewCounts(nil, nil)
	if got.Total != 0 {
		t.Errorf("Total = %d, want 0", got.Total)
	}
	for _, reason := range cashflowReviewKnownReasons {
		v, ok := got.ByReason[reason]
		if !ok {
			t.Errorf("ByReason missing key %s", reason)
		}
		if v != 0 {
			t.Errorf("ByReason[%s] = %d, want 0", reason, v)
		}
	}
}

func TestCashflowReviewClassifiedRowsEnterQueue(t *testing.T) {
	const (
		pcExchange = "pc-review-exchange"
		pcTransfer = "pc-review-transfer"
		pcUnmapped = "pc-review-unmapped"
	)
	classes := map[string]cashflowClassEntry{
		pcExchange: {Class: classExchange},
		pcTransfer: {Class: classGenericTransfer},
	}
	base := func(id, pc, sourceClass string) cashflowInput {
		return cashflowInput{
			Row: cashflowRow{
				ID: id, Date: cashflowReviewDate, Description: testfixture.Description(id),
				Type: txTypeDebit, Status: "POSTED", PluggyCategoryID: pc, SourceClass: sourceClass, Amount: -100,
			},
			AccountType: accountTypeBank,
			Classes:     classes,
			Today:       cashflowReviewToday,
		}
	}
	tests := []struct {
		name   string
		in     cashflowInput
		reason string
	}{
		{"exchange", base("ex", pcExchange, ""), reasonExchange},
		{"own account elsewhere", base("oe", pcTransfer, sourceOwnElsewhere), reasonOwnAccountElsewhere},
		{"generic transfer", base("gt", pcTransfer, ""), reasonBankTransfers},
		{"unmapped", base("um", pcUnmapped, ""), reasonUncategorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := classifyCashflow(tt.in)
			if res.ReviewReason != tt.reason {
				t.Fatalf("ReviewReason = %q, want %q", res.ReviewReason, tt.reason)
			}
			row := cashflowClassified{Input: tt.in, Result: res}
			if !cashflowInReview(row, map[string]bool{}) {
				t.Errorf("unreviewed %s row is not in the queue", tt.name)
			}
		})
	}
}

func TestCashflowReviewNotCountedStaysQueuedAcrossSeedRemoval(t *testing.T) {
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
		t.Fatalf("seed override: %v", err)
	}

	inQueue := func() int {
		t.Helper()
		d := cashflowLoadMust(t, svc)
		return cashflowReviewCounts(d.classifyAll(), d.SeedCategories).Total
	}
	// Not counted yet with no kind: the reviewed mark does not take it out of the queue.
	if got := inQueue(); got != 1 {
		t.Fatalf("not counted yet, reviewed, no kind: total = %d, want 1", got)
	}
	if _, err := svc.DB.ExecContext(ctx, cashflowReviewDropSeed, seedName); err != nil {
		t.Fatalf("drop seed category: %v", err)
	}
	if got := inQueue(); got != 1 {
		t.Errorf("after removing %s from the seed: total = %d, want 1", seedName, got)
	}
}
