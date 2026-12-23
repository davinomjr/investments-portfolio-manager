package services

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/piimask"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Match text comes from testfixture.Description or fake literals; no SQL carries a description.

const (
	cashflowRuleEditPosSQL    = `SELECT position FROM cashflow_rules WHERE id = ?`
	cashflowRuleEditMissing   = "r-fake-missing"
	cashflowRuleEditGoneCat   = "FAKE GONE CATEGORY"
	cashflowRuleEditSecondCat = "FAKE SECOND CATEGORY"
	cashflowRuleEditPIIText   = "FAKE 123.456.789-09"
)

// cashflowRuleEditCreate stores a rule that matches the fixture spend row, with the given values.
func cashflowRuleEditCreate(t *testing.T, svc *Service, fields map[string]any) string {
	t.Helper()
	created, err := svc.CreateCashflowRule(context.Background(), cashflowRuleParse(t, cashflowRuleBody(t, fields)))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	return created.Rule.ID
}

func cashflowRuleEditPosition(t *testing.T, svc *Service, id string) int {
	t.Helper()
	var pos int
	if err := svc.DB.QueryRowContext(context.Background(), cashflowRuleEditPosSQL, id).Scan(&pos); err != nil {
		t.Fatalf("position of %s: %v", id, err)
	}
	return pos
}

func cashflowRuleEditBody(t *testing.T, fields map[string]any) CashflowRuleEdit {
	t.Helper()
	e, err := ParseCashflowRuleEditBody(cashflowRuleBody(t, fields))
	if err != nil {
		t.Fatalf("parse edit: %v", err)
	}
	return e
}

func TestUpdateCashflowRuleStaleRevisionWritesNothing(t *testing.T) {
	svc, spendName := cashflowWriteSetup(t)
	id := cashflowRuleEditCreate(t, svc, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": spendName},
	})
	before := cashflowRuleState(t, svc)
	stale := cashflowRuleEditBody(t, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": spendName},
		"revision": 2,
	})
	if _, err := svc.UpdateCashflowRule(context.Background(), id, stale); !errors.Is(err, errRuleChanged) {
		t.Fatalf("err = %v, want rule changed", err)
	}
	if after := cashflowRuleState(t, svc); after != before {
		t.Fatalf("db changed after a stale edit\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

func TestUpdateAndDeleteCashflowRuleUnknownIDIsNotFound(t *testing.T) {
	svc, spendName := cashflowWriteSetup(t)
	edit := cashflowRuleEditBody(t, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": spendName},
		"revision": 1,
	})
	if _, err := svc.UpdateCashflowRule(context.Background(), cashflowRuleEditMissing, edit); !errors.Is(err, ErrCashflowRuleNotFound) {
		t.Fatalf("update err = %v, want not found", err)
	}
	if err := svc.DeleteCashflowRule(context.Background(), cashflowRuleEditMissing, 1); !errors.Is(err, ErrCashflowRuleNotFound) {
		t.Fatalf("delete err = %v, want not found", err)
	}
}

func TestUpdateCashflowRuleKeepsPlaceAndBumpsRevision(t *testing.T) {
	svc, spendName := cashflowWriteSetup(t)
	match := testfixture.Description("spend")
	older := cashflowRuleEditCreate(t, svc, map[string]any{
		"match": match, "account_type": "BANK", "result": map[string]any{"category": spendName},
	})
	newer := cashflowRuleEditCreate(t, svc, map[string]any{
		"match": match, "account_type": "BANK", "result": map[string]any{"category": spendName},
	})
	posBefore := cashflowRuleEditPosition(t, svc, older)
	if got := cashflowRuleChkRow(t, svc, cashflowWriteSpendID).Result.RuleID; got != newer {
		t.Fatalf("before edit decided by %q, want the newer %q", got, newer)
	}

	edit := cashflowRuleEditBody(t, map[string]any{
		"match": match, "account_type": "BANK", "result": map[string]any{}, "new_category": cashflowRuleEditSecondCat,
		"revision": 1,
	})
	updated, err := svc.UpdateCashflowRule(context.Background(), older, edit)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Rule.Revision != 2 || updated.Rule.Category != cashflowRuleEditSecondCat || !updated.Rule.Editable {
		t.Fatalf("rule = %+v, want revision 2 with the new category", updated.Rule)
	}
	if pos := cashflowRuleEditPosition(t, svc, older); pos != posBefore {
		t.Fatalf("position = %d, want %d kept", pos, posBefore)
	}
	if got := cashflowRuleChkRow(t, svc, cashflowWriteSpendID).Result.RuleID; got != newer {
		t.Fatalf("after edit decided by %q, want the newer %q: an edit must not reorder", got, newer)
	}
	cashflowRuleChkIdentities(t, svc, "after edit")
}

func TestUpdateCashflowRuleRefusesInvalidShapesWithoutWriting(t *testing.T) {
	svc, spendName := cashflowWriteSetup(t)
	id := cashflowRuleEditCreate(t, svc, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": spendName},
	})
	tests := []struct {
		name   string
		fields map[string]any
	}{
		{"match too short", map[string]any{"match": "ab", "account_type": "BANK", "result": map[string]any{"category": spendName}}},
		{"match the mask changes", map[string]any{"match": cashflowRuleEditPIIText, "account_type": "BANK", "result": map[string]any{"category": spendName}}},
		{"unknown category", map[string]any{"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": cashflowRuleEditGoneCat}}},
		{"unknown account type", map[string]any{"match": testfixture.Description("spend"), "account_type": "CARD", "result": map[string]any{"category": spendName}}},
		{"investment move on a card", map[string]any{"match": testfixture.Description("spend"), "account_type": "CREDIT", "result": map[string]any{"class": "investment_move", "move_type": "investment"}}},
		{"move type without class", map[string]any{"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"move_type": "own_transfer"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.fields["revision"] = 1
			before := cashflowRuleState(t, svc)
			_, err := svc.UpdateCashflowRule(context.Background(), id, cashflowRuleEditBody(t, tt.fields))
			if !errors.Is(err, errRuleInvalid) {
				t.Fatalf("err = %v, want invalid rule", err)
			}
			if after := cashflowRuleState(t, svc); after != before {
				t.Fatalf("db changed after a refused edit\nbefore:\n%s\nafter:\n%s", before, after)
			}
		})
	}
}

func TestParseCashflowRuleEditBodyRejectsMalformed(t *testing.T) {
	bodies := []string{
		`{"match":"FAKE TEXT","account_type":"BANK","result":{},"revision":1,"transaction_id":"x"}`,
		`{"match":"FAKE TEXT","account_type":"BANK","result":{},"revision":1,"month_offset":0}`,
		`{"match":"FAKE TEXT","account_type":"BANK","result":{},"revision":1,"revision":1}`,
		`{"match":"FAKE TEXT","account_type":"BANK","result":{}}`,
		`{"match":"FAKE TEXT","account_type":"BANK","result":{},"revision":0}`,
		`{"match":"FAKE TEXT","account_type":"BANK","result":{},"revision":"1"}`,
		`{"match":"FAKE TEXT","account_type":"BANK","result":{},"revision":null}`,
		`{"match":"FAKE TEXT","account_type":"BANK","result":{},"revision":1.5}`,
	}
	for _, b := range bodies {
		if _, err := ParseCashflowRuleEditBody([]byte(b)); !errors.Is(err, errRuleInvalid) {
			t.Fatalf("parse %s: err = %v, want invalid rule", b, err)
		}
	}
	for _, b := range []string{`{"revision":0}`, `{"revision":2,"extra":1}`, `{"revision":1,"revision":1}`, `{}`, `[]`, ``} {
		if _, err := ParseCashflowRuleRevision([]byte(b)); !errors.Is(err, errRuleInvalid) {
			t.Fatalf("revision %s: err = %v, want invalid rule", b, err)
		}
	}
	if rev, err := ParseCashflowRuleRevision([]byte(`{"revision":3}`)); err != nil || rev != 3 {
		t.Fatalf("revision = %d, %v; want 3", rev, err)
	}
}

func TestUpdateCashflowRuleStoredInexpressibleRefused(t *testing.T) {
	svc, spendName := cashflowWriteSetup(t)
	// A stored shape the form cannot show: a credit-card rule that moves money between own accounts.
	if _, err := svc.DB.ExecContext(context.Background(), cashflowTestStoreRuleSQL,
		"r-0a0a01", 1, testfixture.Description("odd"), "CREDIT", "", config.ClassSamePersonTransfer, ""); err != nil {
		t.Fatalf("store rule: %v", err)
	}
	before := cashflowRuleState(t, svc)
	edit := cashflowRuleEditBody(t, map[string]any{
		"match": testfixture.Description("odd"), "account_type": "BANK", "result": map[string]any{"category": spendName}, "revision": 1,
	})
	if _, err := svc.UpdateCashflowRule(context.Background(), "r-0a0a01", edit); !errors.Is(err, errRuleInvalid) {
		t.Fatalf("update err = %v, want invalid rule", err)
	}
	if after := cashflowRuleState(t, svc); after != before {
		t.Fatalf("db changed after a refused edit\nbefore:\n%s\nafter:\n%s", before, after)
	}
	// Delete works for a rule the form cannot edit.
	if err := svc.DeleteCashflowRule(context.Background(), "r-0a0a01", 1); err != nil {
		t.Fatalf("delete inexpressible rule: %v", err)
	}
}

func TestUpdateCashflowRuleImportedMaskedTextStaysEditable(t *testing.T) {
	svc, spendName := cashflowWriteSetup(t)
	// Imported text is stored as it was; the mask would change it, but an edit that keeps it is not refused.
	if _, err := svc.DB.ExecContext(context.Background(), cashflowTestStoreRuleSQL,
		"r-0a0a02", 1, cashflowRuleEditPIIText, "BANK", "", classSpending, spendName); err != nil {
		t.Fatalf("store rule: %v", err)
	}
	if piimask.Description(cashflowRuleEditPIIText) == cashflowRuleEditPIIText {
		t.Fatal("the PII fixture is not masked; the test would prove nothing")
	}
	edit := cashflowRuleEditBody(t, map[string]any{
		"match": cashflowRuleEditPIIText, "account_type": "BANK", "result": map[string]any{"category": spendName}, "revision": 1,
	})
	if _, err := svc.UpdateCashflowRule(context.Background(), "r-0a0a02", edit); err != nil {
		t.Fatalf("edit keeping the stored text: %v", err)
	}
	changed := cashflowRuleEditBody(t, map[string]any{
		"match": cashflowRuleEditPIIText + " FAKE", "account_type": "BANK", "result": map[string]any{"category": spendName}, "revision": 2,
	})
	if _, err := svc.UpdateCashflowRule(context.Background(), "r-0a0a02", changed); !errors.Is(err, errRuleInvalid) {
		t.Fatalf("new masked text err = %v, want invalid rule", err)
	}
}

func TestUpdateCashflowRuleFaultAtEachStepLeavesDBIdentical(t *testing.T) {
	steps := []string{cashflowRuleStepCategory, cashflowRuleStepUpdate}
	for _, step := range steps {
		t.Run(step, func(t *testing.T) {
			svc, spendName := cashflowWriteSetup(t)
			id := cashflowRuleEditCreate(t, svc, map[string]any{
				"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": spendName},
			})
			before := cashflowRuleState(t, svc)
			svc.cashflowRuleFault = func(s string) error {
				if s == step {
					return errRuleFaultFake
				}
				return nil
			}
			edit := cashflowRuleEditBody(t, map[string]any{
				"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{},
				"new_category": cashflowRuleEditSecondCat, "revision": 1,
			})
			if _, err := svc.UpdateCashflowRule(context.Background(), id, edit); !errors.Is(err, errRuleFaultFake) {
				t.Fatalf("err = %v, want the forced failure", err)
			}
			if after := cashflowRuleState(t, svc); after != before {
				t.Fatalf("db changed after a failed edit\nbefore:\n%s\nafter:\n%s", before, after)
			}
		})
	}
}

func TestDeleteCashflowRuleFaultLeavesDBIdentical(t *testing.T) {
	svc, spendName := cashflowWriteSetup(t)
	id := cashflowRuleEditCreate(t, svc, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": spendName},
	})
	before := cashflowRuleState(t, svc)
	svc.cashflowRuleFault = func(s string) error {
		if s == cashflowRuleStepDelete {
			return errRuleFaultFake
		}
		return nil
	}
	if err := svc.DeleteCashflowRule(context.Background(), id, 1); !errors.Is(err, errRuleFaultFake) {
		t.Fatalf("err = %v, want the forced failure", err)
	}
	if after := cashflowRuleState(t, svc); after != before {
		t.Fatalf("db changed after a failed delete\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

func TestDeleteCashflowRuleStaleRevisionWritesNothing(t *testing.T) {
	svc, spendName := cashflowWriteSetup(t)
	id := cashflowRuleEditCreate(t, svc, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": spendName},
	})
	before := cashflowRuleState(t, svc)
	if err := svc.DeleteCashflowRule(context.Background(), id, 7); !errors.Is(err, errRuleChanged) {
		t.Fatalf("err = %v, want rule changed", err)
	}
	if after := cashflowRuleState(t, svc); after != before {
		t.Fatalf("db changed after a stale delete\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// A row with a reviewed category edit is cleared by a create with a transaction; deleting the rule must not
// bring the edit back, and the row must classify as it does with no rule at all.
func TestDeleteCashflowRuleRestoresUneditedRow(t *testing.T) {
	fresh, _ := cashflowWriteSetup(t)
	want := cashflowRuleChkRow(t, fresh, cashflowWriteSpendID).Result

	svc, spendName := cashflowRuleSetup(t)
	created, err := svc.CreateCashflowRule(context.Background(), cashflowRuleParse(t, cashflowRuleBody(t, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": spendName},
		"transaction_id": cashflowWriteSpendID,
	})))
	if err != nil {
		t.Fatalf("create with transaction: %v", err)
	}
	if _, ok := cashflowWriteRead(t, svc, cashflowWriteSpendID); ok {
		t.Fatal("the create did not clear the reviewed edit")
	}
	if err := svc.DeleteCashflowRule(context.Background(), created.Rule.ID, created.Rule.Revision); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, ok := cashflowWriteRead(t, svc, cashflowWriteSpendID); ok {
		t.Fatal("delete brought the cleared edit back")
	}
	if got := cashflowRuleChkRow(t, svc, cashflowWriteSpendID).Result; !reflect.DeepEqual(got, want) {
		t.Fatalf("row after delete = %+v, want the classification with no rule %+v", got, want)
	}
	cashflowRuleChkIdentities(t, svc, "after delete")
}

func TestDeleteCashflowRuleRestoresOlderRule(t *testing.T) {
	svc, spendName := cashflowWriteSetup(t)
	match := testfixture.Description("spend")
	older := cashflowRuleEditCreate(t, svc, map[string]any{
		"match": match, "account_type": "BANK", "result": map[string]any{"category": spendName},
	})
	newer := cashflowRuleEditCreate(t, svc, map[string]any{
		"match": match, "account_type": "BANK", "result": map[string]any{"category": spendName},
	})
	if err := svc.DeleteCashflowRule(context.Background(), newer, 1); err != nil {
		t.Fatalf("delete newer: %v", err)
	}
	if got := cashflowRuleChkRow(t, svc, cashflowWriteSpendID).Result.RuleID; got != older {
		t.Fatalf("after delete decided by %q, want the older %q", got, older)
	}
	cashflowRuleChkIdentities(t, svc, "after delete of newer")
}

// Manual edits survive a rule's create, edit and delete, and the rule counts neither applied nor changed for
// them.
func TestCashflowRuleManualEditsSurviveAndCountInNeither(t *testing.T) {
	svc, spendName := cashflowRuleSetup(t)
	edited, ok := cashflowWriteRead(t, svc, cashflowWriteSpendID)
	if !ok {
		t.Fatal("setup has no manual edit")
	}
	id := cashflowRuleEditCreate(t, svc, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": spendName},
	})
	assertEdited := func(label string) {
		t.Helper()
		got, ok := cashflowWriteRead(t, svc, cashflowWriteSpendID)
		if !ok || !reflect.DeepEqual(got, edited) {
			t.Fatalf("%s: manual edit = %+v (kept %v), want %+v", label, got, ok, edited)
		}
		list, err := svc.CashflowRulesList(context.Background())
		if err != nil {
			t.Fatalf("%s: rules list: %v", label, err)
		}
		for _, r := range list.Rules {
			if r.ID == id && (r.Count != 0 || r.LastMatchDate != nil) {
				t.Fatalf("%s: rule counts %d rows, want 0 for an edited row", label, r.Count)
			}
		}
	}
	assertEdited("after create")
	edit := cashflowRuleEditBody(t, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": spendName}, "revision": 1,
	})
	if _, err := svc.UpdateCashflowRule(context.Background(), id, edit); err != nil {
		t.Fatalf("edit: %v", err)
	}
	assertEdited("after edit")
	if err := svc.DeleteCashflowRule(context.Background(), id, 2); err != nil {
		t.Fatalf("delete: %v", err)
	}
	assertEdited("after delete")
}

// Deleting a rule that names a category which no longer exists works, and so does editing it only once the
// shape is valid again.
func TestDeleteCashflowRuleSkippedRuleWorks(t *testing.T) {
	svc, _ := cashflowWriteSetup(t)
	if _, err := svc.DB.ExecContext(context.Background(), cashflowTestStoreRuleSQL,
		"r-0a0a03", 1, testfixture.Description("gone"), "BANK", "", classSpending, cashflowRuleEditGoneCat); err != nil {
		t.Fatalf("store rule: %v", err)
	}
	if err := svc.DeleteCashflowRule(context.Background(), "r-0a0a03", 1); err != nil {
		t.Fatalf("delete skipped rule: %v", err)
	}
	if n := cashflowRuleCount(t, svc); n != 0 {
		t.Fatalf("rules = %d after delete, want 0", n)
	}
}
