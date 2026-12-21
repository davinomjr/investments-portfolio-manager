package services

import (
	"testing"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Descriptions come from testfixture.Description.

const (
	cashflowReasonPCExchange = "pc-reason-exchange"
	cashflowReasonPCTransfer = "pc-reason-transfer"
	cashflowReasonPCSpend    = "pc-reason-spend"
	cashflowReasonPCUnmapped = "pc-reason-unmapped"
)

var cashflowReasonClasses = map[string]cashflowClassEntry{
	cashflowReasonPCExchange: {Class: classExchange},
	cashflowReasonPCTransfer: {Class: classGenericTransfer},
	cashflowReasonPCSpend:    {Class: classSpending, Category: "reason-spend"},
}

func cashflowReasonInput(id, pc, sourceClass string, override *cashflowOverride) cashflowInput {
	return cashflowInput{
		Row: cashflowRow{
			ID: id, Date: cashflowReviewDate, Description: testfixture.Description(id),
			Type: txTypeDebit, Status: "POSTED", PluggyCategoryID: pc, SourceClass: sourceClass, Amount: -100,
		},
		AccountType: accountTypeBank,
		Classes:     cashflowReasonClasses,
		Override:    override,
		Today:       cashflowReviewToday,
	}
}

func cashflowReasonRow(in cashflowInput) cashflowClassified {
	return cashflowClassified{Input: in, Result: classifyCashflow(in)}
}

// A kind override changes the classified result, but membership must follow the rule
// reason the row gets without it, so the queue does not depend on the owner's kind.
func TestCashflowReviewKindOverrideMembership(t *testing.T) {
	seed := map[string]bool{"in-seed": true}
	kindSpend := kindSpending
	kindIncomeOverride := kindIncome
	tests := []struct {
		name       string
		in         cashflowInput
		wantIn     bool
		wantReason string
	}{
		{
			"exchange with kind and reviewed is out",
			cashflowReasonInput("kx1", cashflowReasonPCExchange, "", &cashflowOverride{Kind: &kindSpend, Reviewed: cashflowReviewBool(true)}),
			false, "",
		},
		{
			"exchange with kind and reviewed false is in",
			cashflowReasonInput("kx2", cashflowReasonPCExchange, "", &cashflowOverride{Kind: &kindSpend, Reviewed: cashflowReviewBool(false)}),
			true, reasonExchange,
		},
		{
			"exchange with kind, reviewed and orphan category is in",
			cashflowReasonInput("kx3", cashflowReasonPCExchange, "", &cashflowOverride{Kind: &kindSpend, Category: "orphan", Reviewed: cashflowReviewBool(true)}),
			true, reasonExchange,
		},
		{
			"own account elsewhere with kind and reviewed is out",
			cashflowReasonInput("ko1", cashflowReasonPCTransfer, sourceOwnElsewhere, &cashflowOverride{Kind: &kindSpend, Reviewed: cashflowReviewBool(true)}),
			false, "",
		},
		{
			"own account elsewhere with kind and reviewed false is in",
			cashflowReasonInput("ko2", cashflowReasonPCTransfer, sourceOwnElsewhere, &cashflowOverride{Kind: &kindSpend, Reviewed: cashflowReviewBool(false)}),
			true, reasonOwnAccountElsewhere,
		},
		{
			"bank transfer with kind and reviewed nil is in",
			cashflowReasonInput("kb1", cashflowReasonPCTransfer, "", &cashflowOverride{Kind: &kindIncomeOverride}),
			true, reasonBankTransfers,
		},
		{
			"kind override on a row with no reason stays out",
			cashflowReasonInput("kn1", cashflowReasonPCSpend, "", &cashflowOverride{Kind: &kindIncomeOverride}),
			false, "",
		},
		{
			"kind override with reviewed and seed category on a bank transfer is out",
			cashflowReasonInput("kb2", cashflowReasonPCTransfer, "", &cashflowOverride{Kind: &kindSpend, Category: "in-seed", Reviewed: cashflowReviewBool(true)}),
			false, "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			row := cashflowReasonRow(tt.in)
			if got := cashflowInReview(row, seed); got != tt.wantIn {
				t.Errorf("cashflowInReview() = %v, want %v", got, tt.wantIn)
			}
			counts := cashflowReviewCounts([]cashflowClassified{row}, seed)
			if !tt.wantIn {
				if counts.Total != 0 {
					t.Errorf("Total = %d, want 0", counts.Total)
				}
				return
			}
			if counts.Total != 1 || counts.ByReason[tt.wantReason] != 1 {
				t.Errorf("counts = %+v, want total 1 and %s 1", counts, tt.wantReason)
			}
		})
	}
}

// Every row the classifier produces carries one of the four known reasons or none, so
// by_reason must add up to the total. Each reason must appear, or the check is vacuous.
func TestCashflowReviewReasonsSumToTotal(t *testing.T) {
	kindIncomeOverride := kindIncome
	inputs := []cashflowInput{
		cashflowReasonInput("s1", cashflowReasonPCExchange, "", nil),
		cashflowReasonInput("s2", cashflowReasonPCTransfer, sourceOwnElsewhere, nil),
		cashflowReasonInput("s3", cashflowReasonPCTransfer, "", nil),
		cashflowReasonInput("s4", cashflowReasonPCUnmapped, "", nil),
		cashflowReasonInput("s5", cashflowReasonPCSpend, "", nil),
		cashflowReasonInput("s6", cashflowReasonPCExchange, "", &cashflowOverride{Kind: &kindIncomeOverride}),
		cashflowReasonInput("s7", cashflowReasonPCUnmapped, "", &cashflowOverride{Category: "orphan"}),
	}
	rows := make([]cashflowClassified, 0, len(inputs))
	for _, in := range inputs {
		rows = append(rows, cashflowReasonRow(in))
	}
	counts := cashflowReviewCounts(rows, map[string]bool{})
	sum := 0
	for _, reason := range cashflowKnownReviewReasons {
		if counts.ByReason[reason] == 0 {
			t.Errorf("no classifier row produced reason %s; the sum check would be vacuous", reason)
		}
		sum += counts.ByReason[reason]
	}
	if sum != counts.Total {
		t.Errorf("sum of by_reason = %d, Total = %d", sum, counts.Total)
	}
}
