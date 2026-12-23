package services

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only: the exchange row's text and the rule that matches it come from testfixture.

// cashflowManualSetup gives the exchange row, which no rule would count without its class, a rule
// that makes it spending. Without rules the row is not counted yet.
func cashflowManualSetup(t *testing.T) (*Service, string) {
	t.Helper()
	svc, cat := cashflowWriteSetup(t)
	rules := []config.CashflowRule{{
		ID: "manual_exchange", Match: testfixture.Description("exchange"), AccountType: config.RuleAccountBank,
		Direction: config.RuleDirectionDebit, Class: classSpending,
	}}
	resolved, err := db.ResolveCashflowRules(svc.DB, rules)
	if err != nil {
		t.Fatalf("ResolveCashflowRules: %v", err)
	}
	svc.CashflowRules = resolved
	return svc, cat
}

// A concurrent category set lands after the load: the merged override keeps the category, so the
// edit is judged without rules, where the row is not counted and reviewed needs a kind.
func TestPatchCashflowOverrideConcurrentCategorySetJudgedWithoutRules(t *testing.T) {
	svc, cat := cashflowManualSetup(t)
	ctx := context.Background()
	concurrent := func() {
		if _, err := svc.DB.ExecContext(ctx, cashflowReviewInsertSQL, cashflowWriteExchange, cat, cashflowWriteStamp, nil, nil, nil); err != nil {
			t.Errorf("concurrent set: %v", err)
		}
	}
	_, err := svc.patchCashflowOverride(ctx, cashflowWriteExchange, cashflowWriteParse(t, `{"reviewed":true}`), concurrent)
	if !errors.Is(err, errOverrideReviewedNeedsKind) {
		t.Fatalf("reviewed after a concurrent category set: err = %v, want %v", err, errOverrideReviewedNeedsKind)
	}
}

// A concurrent category clear lands after the load: the merged override keeps neither kind nor
// category, so the edit is judged with the rule and the row is counted as spending.
func TestPatchCashflowOverrideConcurrentCategoryClearJudgedWithRules(t *testing.T) {
	svc, cat := cashflowManualSetup(t)
	ctx := context.Background()
	if _, err := svc.DB.ExecContext(ctx, cashflowReviewInsertSQL, cashflowWriteExchange, cat, cashflowWriteStamp, nil, nil, nil); err != nil {
		t.Fatalf("seed category: %v", err)
	}
	clear := func() {
		if _, err := svc.DB.ExecContext(ctx, `DELETE FROM transaction_overrides WHERE transaction_id = ?`, cashflowWriteExchange); err != nil {
			t.Errorf("concurrent clear: %v", err)
		}
	}
	if _, err := svc.patchCashflowOverride(ctx, cashflowWriteExchange, cashflowWriteParse(t, `{"reviewed":true}`), clear); err != nil {
		t.Fatalf("reviewed after a concurrent clear: %v", err)
	}
	got, ok := cashflowWriteRead(t, svc, cashflowWriteExchange)
	if !ok || got.Reviewed == nil || *got.Reviewed != 1 {
		t.Fatalf("stored %+v ok=%v, want reviewed 1", got, ok)
	}
}

// The review queue's reason for a manually edited row is the one without rules, even when the
// owner's kind is stripped for the probe.
func TestCashflowReviewReasonKindEditTakesNoRule(t *testing.T) {
	svc := cashflowBaselineSeedRows(t)
	cashflowBaselineSetRules(t, svc, cashflowBaselineRules())
	_, rows := cashflowBaselineClassify(t, svc)
	for _, c := range rows {
		if c.Input.Override == nil || c.Input.Override.Kind == nil {
			continue
		}
		stripped := c.Input
		o := *stripped.Override
		o.Kind = nil
		stripped.Override = &o
		stripped.Rules = nil
		want := classifyCashflowNoRule(stripped).ReviewReason
		if got := cashflowReviewReason(c); got != want {
			t.Errorf("%s: review reason = %q, want %q (without rules)", c.Input.Row.ID, got, want)
		}
	}
}

// Every category the form offers for a rule-decided row is accepted by PATCH, so the form never
// offers a choice the API rejects.
func TestCashflowRuleDecidedRowsOfferOnlyAcceptedCategories(t *testing.T) {
	svc := cashflowBaselineSeedRows(t)
	cashflowBaselineSetRules(t, svc, cashflowBaselineRules())
	ctx := context.Background()
	offers, err := svc.cashflowOverrideCategories(ctx)
	if err != nil {
		t.Fatalf("cashflowOverrideCategories: %v", err)
	}
	_, rows := cashflowBaselineClassify(t, svc)
	checked := 0
	for _, c := range rows {
		id := c.Input.Row.ID
		if c.Result.RuleID == "" {
			continue
		}
		var offered []string
		switch cashflowNaturalKind(c.Input) {
		case kindSpending:
			offered = offers.Spending
		case kindIncome:
			offered = offers.Income
		}
		for _, cat := range offered {
			if _, err := svc.PatchCashflowOverride(ctx, id, cashflowWriteParse(t, fmt.Sprintf(`{"category":%q}`, cat))); err != nil {
				t.Errorf("%s: offered category %q rejected: %v", id, cat, err)
			}
			if _, err := svc.DB.ExecContext(ctx, `DELETE FROM transaction_overrides WHERE transaction_id = ?`, id); err != nil {
				t.Fatalf("reset %s: %v", id, err)
			}
			checked++
		}
	}
	if checked == 0 {
		t.Fatalf("no rule-decided row offered a category")
	}
}
