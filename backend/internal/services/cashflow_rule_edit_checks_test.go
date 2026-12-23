package services

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Rows and match text come from testfixture; no SQL carries a description.

const (
	cashflowRuleEditChkStoredID = "r-0a0a04"
	cashflowRuleEditChkOwnerOne = "FAKE OWNER ONE"
	cashflowRuleEditChkJudged   = "FAKE JUDGED FIRST"
)

// cashflowRuleEditRows classifies every in-scope row and keys the results by row id.
func cashflowRuleEditRows(t *testing.T, svc *Service) map[string]cashflowResult {
	t.Helper()
	data, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	out := map[string]cashflowResult{}
	for _, row := range data.classifyAll() {
		out[row.Input.Row.ID] = row.Result
	}
	return out
}

// Each cancelled call finishes and the next write on the same database goes through, so a cancel cannot leave
// the lock held. Without the detach, the locked queries fail with context canceled.
func TestUpdateCashflowRuleSurvivesCancelDuringLock(t *testing.T) {
	svc, spendName := cashflowRuleSetup(t)
	id := cashflowRuleEditCreate(t, svc, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": spendName},
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.cashflowRuleFault = func(step string) error {
		if step == cashflowRuleStepUpdate {
			cancel()
		}
		return nil
	}
	edit := cashflowRuleEditBody(t, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": spendName},
		"revision": 1,
	})
	if _, err := svc.UpdateCashflowRule(ctx, id, edit); err != nil {
		t.Fatalf("edit after the client cancelled: %v", err)
	}
	svc.cashflowRuleFault = nil
	if _, err := svc.CreateCashflowRule(context.Background(), cashflowRuleParse(t, cashflowRuleBody(t, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": spendName},
	}))); err != nil {
		t.Fatalf("following write: %v", err)
	}
}

func TestDeleteCashflowRuleSurvivesCancelDuringLock(t *testing.T) {
	svc, spendName := cashflowRuleSetup(t)
	id := cashflowRuleEditCreate(t, svc, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": spendName},
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.cashflowRuleFault = func(step string) error {
		if step == cashflowRuleStepDelete {
			cancel()
		}
		return nil
	}
	if err := svc.DeleteCashflowRule(ctx, id, 1); err != nil {
		t.Fatalf("delete after the client cancelled: %v", err)
	}
	svc.cashflowRuleFault = nil
	if _, err := svc.CreateCashflowRule(context.Background(), cashflowRuleParse(t, cashflowRuleBody(t, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": spendName},
	}))); err != nil {
		t.Fatalf("following write: %v", err)
	}
}

// A PUT that changes every field is what the edit form sends. The response and the rules list must both show
// the new shape, and the mutations that keep the old match or drop direction or move type must fail here.
func TestUpdateCashflowRuleEveryFieldMatchesList(t *testing.T) {
	svc, spendName := cashflowRuleSetup(t)
	id := cashflowRuleEditCreate(t, svc, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "direction": "debit",
		"result": map[string]any{"category": spendName},
	})
	newMatch := testfixture.Description("card pay")
	edit := cashflowRuleEditBody(t, map[string]any{
		"match": newMatch, "account_type": "CREDIT", "direction": "credit",
		"result": map[string]any{"class": "card_payment", "move_type": "card_payment"}, "revision": 1,
	})
	updated, err := svc.UpdateCashflowRule(context.Background(), id, edit)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	got := updated.Rule
	if got.Match != newMatch || got.AccountType != "CREDIT" || got.Direction != "credit" ||
		got.Class != "card_payment" || got.Category != "" || got.MoveType != "card_payment" || got.Revision != 2 {
		t.Fatalf("response rule = %+v, want every field changed", got)
	}
	list, err := svc.CashflowRulesList(context.Background())
	if err != nil {
		t.Fatalf("rules list: %v", err)
	}
	var listed *models.CashflowRuleView
	for i := range list.Rules {
		if list.Rules[i].ID == id {
			listed = &list.Rules[i]
		}
	}
	if listed == nil {
		t.Fatal("updated rule missing from the rules list")
	}
	if !reflect.DeepEqual(*listed, got) {
		t.Fatalf("list %+v does not match response %+v", *listed, got)
	}
}

// A shape the validator accepts but the form does not offer is refused, as is each invalid field value.
func TestUpdateCashflowRuleRefusesUnofferedAndInvalidFields(t *testing.T) {
	svc, spendName := cashflowRuleSetup(t)
	id := cashflowRuleEditCreate(t, svc, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": spendName},
	})
	cashflowRuleEditCreate(t, svc, map[string]any{
		"match": testfixture.Description("other"), "account_type": "BANK", "result": map[string]any{},
		"new_category": cashflowRuleEditChkOwnerOne,
	})
	match := testfixture.Description("spend")
	tests := []struct {
		name   string
		fields map[string]any
		want   error
	}{
		{"exchange class is not offered", map[string]any{"match": match, "account_type": "BANK", "result": map[string]any{"class": "exchange"}}, errRuleInvalid},
		{"unknown direction", map[string]any{"match": match, "account_type": "BANK", "direction": "sideways", "result": map[string]any{"category": spendName}}, errRuleInvalid},
		{"unknown class", map[string]any{"match": match, "account_type": "BANK", "result": map[string]any{"class": "bogus"}}, errRuleInvalid},
		{"unknown move type", map[string]any{"match": match, "account_type": "BANK", "result": map[string]any{"class": "investment_move", "move_type": "bogus"}}, errRuleInvalid},
		{"duplicate owner category", map[string]any{"match": match, "account_type": "BANK", "result": map[string]any{}, "new_category": cashflowRuleEditChkOwnerOne}, errRuleCategoryTake},
		{"empty new category", map[string]any{"match": match, "account_type": "BANK", "result": map[string]any{}, "new_category": "   "}, errRuleCategoryName},
		{"new category too long", map[string]any{"match": match, "account_type": "BANK", "result": map[string]any{}, "new_category": strings.Repeat("F", 31)}, errRuleCategoryName},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.fields["revision"] = 1
			before := cashflowRuleState(t, svc)
			_, err := svc.UpdateCashflowRule(context.Background(), id, cashflowRuleEditBody(t, tt.fields))
			if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if after := cashflowRuleState(t, svc); after != before {
				t.Fatalf("db changed after a refused edit\nbefore:\n%s\nafter:\n%s", before, after)
			}
		})
	}
}

// A stored rule the form cannot show is refused before any new category is stored.
func TestUpdateCashflowRuleJudgesStoredRuleBeforeCategory(t *testing.T) {
	svc, _ := cashflowWriteSetup(t)
	if _, err := svc.DB.ExecContext(context.Background(), cashflowTestStoreRuleSQL,
		cashflowRuleEditChkStoredID, 1, testfixture.Description("odd"), "CREDIT", "", "same_person_transfer", ""); err != nil {
		t.Fatalf("store rule: %v", err)
	}
	before := cashflowRuleState(t, svc)
	edit := cashflowRuleEditBody(t, map[string]any{
		"match": testfixture.Description("odd"), "account_type": "BANK", "result": map[string]any{},
		"new_category": cashflowRuleEditChkJudged, "revision": 1,
	})
	if _, err := svc.UpdateCashflowRule(context.Background(), cashflowRuleEditChkStoredID, edit); !errors.Is(err, errRuleInvalid) {
		t.Fatalf("err = %v, want invalid rule", err)
	}
	if after := cashflowRuleState(t, svc); after != before {
		t.Fatalf("a category was stored for a refused edit\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// A kind override, which the rule never changes, survives an edit and a delete, and counts in neither applied
// nor changed.
func TestCashflowRuleKindOverrideSurvivesEditAndDelete(t *testing.T) {
	svc, spendName := cashflowRuleSetup(t)
	mustExecRule(t, svc, `UPDATE transaction_overrides SET kind = ? WHERE transaction_id = ?`, kindSpending, cashflowWriteSpendID)
	edited, ok := cashflowWriteRead(t, svc, cashflowWriteSpendID)
	if !ok || edited.Kind == nil {
		t.Fatal("setup has no kind override")
	}
	created, err := svc.CreateCashflowRule(context.Background(), cashflowRuleParse(t, cashflowRuleBody(t, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": spendName},
	})))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Counts.Applied != 0 || created.Counts.Changed != 0 {
		t.Fatalf("create counts = %+v, want no applied or changed rows for a kind override", created.Counts)
	}
	edit := cashflowRuleEditBody(t, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": spendName}, "revision": 1,
	})
	updated, err := svc.UpdateCashflowRule(context.Background(), created.Rule.ID, edit)
	if err != nil {
		t.Fatalf("edit: %v", err)
	}
	if updated.Counts.Applied != 0 || updated.Counts.Changed != 0 {
		t.Fatalf("edit counts = %+v, want no applied or changed rows for a kind override", updated.Counts)
	}
	if got, _ := cashflowWriteRead(t, svc, cashflowWriteSpendID); !reflect.DeepEqual(got, edited) {
		t.Fatalf("kind override after edit = %+v, want %+v", got, edited)
	}
	if err := svc.DeleteCashflowRule(context.Background(), created.Rule.ID, 2); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if got, _ := cashflowWriteRead(t, svc, cashflowWriteSpendID); !reflect.DeepEqual(got, edited) {
		t.Fatalf("kind override after delete = %+v, want %+v", got, edited)
	}
	if got := cashflowRuleChkRow(t, svc, cashflowWriteSpendID).Result.RuleID; got != "" {
		t.Fatalf("edited row decided by %q after delete, want none", got)
	}
}

// cashflowRuleEditMoveSetup adds one bank row per move type to the write fixture.
func cashflowRuleEditMoveSetup(t *testing.T) (*Service, string) {
	t.Helper()
	svc, spendName := cashflowWriteSetup(t)
	for _, r := range []testfixture.Row{
		{ID: cashflowRuleChkCard, AccountID: cashflowWriteBankID, Date: "2026-12-09", Description: testfixture.Description("card pay"), Amount: -200, Type: txTypeDebit, Status: txStatusPosted},
		{ID: cashflowRuleChkTransfer, AccountID: cashflowWriteBankID, Date: "2026-12-08", Description: testfixture.Description("move savings"), Amount: -300, Type: txTypeDebit, Status: txStatusPosted},
		{ID: cashflowRuleChkInvest, AccountID: cashflowWriteBankID, Date: "2026-12-07", Description: testfixture.Description("fund buy"), Amount: -400, Type: txTypeDebit, Status: txStatusPosted},
	} {
		cashflowLoadTx(t, svc, r, "")
	}
	return svc, spendName
}

// Each move type is created, edited and deleted. After each step the identities hold, the row follows the rule
// when it exists, and after the delete every row classifies exactly as before the rule, with the stored state
// unchanged.
func TestCashflowRuleMoveTypesThroughEditAndDelete(t *testing.T) {
	steps := []struct {
		name, txID string
		fields     map[string]any
	}{
		{"card payment", cashflowRuleChkCard, map[string]any{"match": testfixture.Description("card pay"), "account_type": "BANK", "direction": "debit", "result": map[string]any{"class": "card_payment", "move_type": "card_payment"}}},
		{"own transfer", cashflowRuleChkTransfer, map[string]any{"match": testfixture.Description("move savings"), "account_type": "BANK", "result": map[string]any{"class": "same_person_transfer", "move_type": "own_transfer"}}},
		{"investment", cashflowRuleChkInvest, map[string]any{"match": testfixture.Description("fund buy"), "account_type": "BANK", "result": map[string]any{"class": "investment_move", "move_type": "investment"}}},
	}
	for _, s := range steps {
		t.Run(s.name, func(t *testing.T) {
			svc, _ := cashflowRuleEditMoveSetup(t)
			rowsBefore := cashflowRuleEditRows(t, svc)
			stateBefore := cashflowRuleState(t, svc)
			cashflowRuleChkIdentities(t, svc, "before")

			created, err := svc.CreateCashflowRule(context.Background(), cashflowRuleParse(t, cashflowRuleBody(t, s.fields)))
			if err != nil {
				t.Fatalf("create: %v", err)
			}
			cashflowRuleChkIdentities(t, svc, "after create")

			edit := cashflowRuleEditBody(t, withRevision(s.fields, 1))
			updated, err := svc.UpdateCashflowRule(context.Background(), created.Rule.ID, edit)
			if err != nil {
				t.Fatalf("edit: %v", err)
			}
			if got := cashflowRuleChkRow(t, svc, s.txID).Result.RuleID; got != updated.Rule.ID {
				t.Fatalf("after edit row decided by %q, want %q", got, updated.Rule.ID)
			}
			cashflowRuleChkIdentities(t, svc, "after edit")

			if err := svc.DeleteCashflowRule(context.Background(), created.Rule.ID, 2); err != nil {
				t.Fatalf("delete: %v", err)
			}
			cashflowRuleChkIdentities(t, svc, "after delete")
			if rowsAfter := cashflowRuleEditRows(t, svc); !reflect.DeepEqual(rowsAfter, rowsBefore) {
				t.Fatalf("rows after delete differ from before the rule\nbefore: %+v\nafter: %+v", rowsBefore, rowsAfter)
			}
			if stateAfter := cashflowRuleState(t, svc); stateAfter != stateBefore {
				t.Fatalf("stored state after delete differs\nbefore:\n%s\nafter:\n%s", stateBefore, stateAfter)
			}
		})
	}
}

func withRevision(fields map[string]any, revision int) map[string]any {
	out := make(map[string]any, len(fields)+1)
	for k, v := range fields {
		out[k] = v
	}
	out["revision"] = revision
	return out
}
