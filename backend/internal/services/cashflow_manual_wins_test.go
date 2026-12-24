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

const cashflowManualDropID = "tx-manual-drop"

// cashflowManualDropRow loads a posted bank debit whose seed class is class, with the text
// desc, and stores a typed category on it the way an earlier save did.
func cashflowManualDropRow(t *testing.T, svc *Service, cat, class, desc, date, status string) {
	t.Helper()
	cashflowLoadTx(t, svc, testfixture.Row{
		ID: cashflowManualDropID, AccountID: cashflowWriteBankID, Date: date,
		Description: testfixture.Description(desc), Amount: -40, Type: txTypeDebit, Status: status,
		PluggyCategoryID: cashflowWriteClassID(t, svc, class),
	}, "")
	if _, err := svc.DB.ExecContext(context.Background(), cashflowReviewInsertSQL, cashflowManualDropID, cat, cashflowWriteStamp, nil, nil, nil); err != nil {
		t.Fatalf("store typed category: %v", err)
	}
}

// Marking reviewed a row with a typed category that does not fit its kind must not hand the row
// to a rule: the category is kept and the save is rejected. With no rule that decides the row,
// the category is dropped as before.
func TestPatchCashflowOverrideReviewedDropsTypedCategoryOnlyWithoutRule(t *testing.T) {
	const posted, future = txStatusPosted, txStatusPending
	tests := []struct {
		name, class, desc, date, status string
		rule                            *config.CashflowRule
		wantReject                      bool
	}{
		{"exchange rule would decide the row", classExchange, "drop exchange", "2026-12-12", posted, &config.CashflowRule{
			ID: "drop_exchange", Match: testfixture.Description("drop exchange"), AccountType: config.RuleAccountBank,
			Direction: config.RuleDirectionDebit, Class: classExchange}, true},
		{"card payment rule would decide the row", classCardPayment, "drop card bill", "2026-12-12", posted, &config.CashflowRule{
			ID: "drop_card", Match: testfixture.Description("drop card bill"), AccountType: config.RuleAccountBank,
			Direction: config.RuleDirectionDebit, Class: classCardPayment}, true},
		{"card payment rule would decide the row once a future pending row posts", classCardPayment, "drop pending bill", "2026-12-30", future, &config.CashflowRule{
			ID: "drop_pending", Match: testfixture.Description("drop pending bill"), AccountType: config.RuleAccountBank,
			Direction: config.RuleDirectionDebit, Class: classCardPayment}, true},
		{"no rule decides the row", classGenericTransfer, "drop plain", "2026-12-12", posted, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Salary is an income category, so it does not fit a row whose kind is not income.
			svc, _ := cashflowWriteSetup(t)
			ctx := context.Background()
			const cat = "Salary"
			cashflowManualDropRow(t, svc, cat, tt.class, tt.desc, tt.date, tt.status)
			if tt.rule != nil {
				resolved, err := db.ResolveCashflowRules(svc.DB, []config.CashflowRule{*tt.rule})
				if err != nil {
					t.Fatalf("ResolveCashflowRules: %v", err)
				}
				svc.CashflowRules = resolved
			}
			before := cashflowWriteDump(t, svc)
			_, err := svc.PatchCashflowOverride(ctx, cashflowManualDropID, cashflowWriteParse(t, `{"reviewed":true}`))
			if tt.wantReject {
				if !errors.Is(err, errOverrideReviewedNeedsKind) {
					t.Fatalf("reviewed: err = %v, want %v", err, errOverrideReviewedNeedsKind)
				}
				if after := cashflowWriteDump(t, svc); after != before {
					t.Fatalf("rejected save changed the row:\nbefore:\n%s\nafter:\n%s", before, after)
				}
				got, ok := cashflowWriteRead(t, svc, cashflowManualDropID)
				if !ok || got.Category != cat || got.Reviewed != nil || got.Kind != nil {
					t.Fatalf("stored %+v ok=%v, want the typed category %q and no reviewed mark", got, ok, cat)
				}
				return
			}
			if err != nil {
				t.Fatalf("reviewed without a deciding rule: %v", err)
			}
			got, ok := cashflowWriteRead(t, svc, cashflowManualDropID)
			if !ok || got.Category != "" || got.Reviewed == nil || *got.Reviewed != 1 {
				t.Fatalf("stored %+v ok=%v, want the category dropped and reviewed 1", got, ok)
			}
		})
	}
}

// The review queue's reason for a kind-edited transfer is the one without rules: a card-payment
// rule must not turn the row into a move, so it stays queued as a bank transfer.
func TestCashflowReviewReasonKindEditIgnoresMatchingRule(t *testing.T) {
	cardRule := ruleTestRule("r_card_payment", "merchant m", accountTypeBank, "", classCardPayment, "")
	in := ruleTestInput(accountTypeBank, ruleTestRow("merchant m charge", txTypeDebit, "", ruleTestCatSeedGeneric), cardRule)
	in.Override = &cashflowOverride{Kind: ptrString(kindSpending)}
	c := cashflowClassified{Input: in, Result: classifyCashflow(in)}
	if got := cashflowReviewReason(c); got != reasonBankTransfers {
		t.Fatalf("review reason = %q, want %q", got, reasonBankTransfers)
	}
}

// A row a card-payment rule would decide, but whose seed class makes it a move without rules, has
// natural kind move: a category alone is rejected, kind and category are accepted, and clearing
// the edit returns the row to the rule.
func TestCashflowNaturalKindWithoutRulesGatesCategoryEdit(t *testing.T) {
	svc, cat := cashflowWriteSetup(t)
	ctx := context.Background()
	cashflowLoadTx(t, svc, testfixture.Row{
		ID: cashflowManualDropID, AccountID: cashflowWriteBankID, Date: "2026-12-12",
		Description: testfixture.Description("natural bill"), Amount: -40, Type: txTypeDebit, Status: txStatusPosted,
		PluggyCategoryID: cashflowWriteClassID(t, svc, classCardPayment),
	}, "")
	resolved, err := db.ResolveCashflowRules(svc.DB, []config.CashflowRule{{
		ID: "natural_spend", Match: testfixture.Description("natural bill"), AccountType: config.RuleAccountBank,
		Direction: config.RuleDirectionDebit, Class: classSpending,
	}})
	if err != nil {
		t.Fatalf("ResolveCashflowRules: %v", err)
	}
	svc.CashflowRules = resolved

	tx, err := svc.cashflowTransactionByID(ctx, cashflowManualDropID)
	if err != nil {
		t.Fatalf("read row: %v", err)
	}
	if tx.NaturalKind != kindMove || tx.RuleID == nil || tx.Bucket != string(bucketSpending) {
		t.Fatalf("row natural_kind=%q rule=%v bucket=%q, want move, the rule and spending", tx.NaturalKind, tx.RuleID, tx.Bucket)
	}

	_, err = svc.PatchCashflowOverride(ctx, cashflowManualDropID, cashflowWriteParse(t, fmt.Sprintf(`{"category":%q}`, cat)))
	if _, ok := CashflowOverrideRejection(err); !ok {
		t.Fatalf("category alone on a move: err = %v, want a client rejection", err)
	}
	if n := rqOverrideCount(t, svc, cashflowManualDropID); n != 0 {
		t.Fatalf("rejected category wrote %d override rows, want 0", n)
	}

	if _, err := svc.PatchCashflowOverride(ctx, cashflowManualDropID, cashflowWriteParse(t, fmt.Sprintf(`{"kind":"spending","category":%q}`, cat))); err != nil {
		t.Fatalf("kind and category: %v", err)
	}
	got, ok := cashflowWriteRead(t, svc, cashflowManualDropID)
	if !ok || got.Category != cat || got.Kind == nil || *got.Kind != kindSpending {
		t.Fatalf("stored %+v ok=%v, want kind spending with category %q", got, ok, cat)
	}

	tx, err = svc.PatchCashflowOverride(ctx, cashflowManualDropID, cashflowWriteParse(t, `{"kind":null,"category":null,"reviewed":false}`))
	if err != nil {
		t.Fatalf("clear the edit: %v", err)
	}
	if tx.RuleID == nil || tx.Bucket != string(bucketSpending) || tx.Override != nil {
		t.Fatalf("after clearing: rule=%v bucket=%q override=%+v, want the rule back", tx.RuleID, tx.Bucket, tx.Override)
	}
}
