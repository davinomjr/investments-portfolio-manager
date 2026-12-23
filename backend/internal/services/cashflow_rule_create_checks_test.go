package services

import (
	"context"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Descriptions come from testfixture.Description.

const (
	cashflowRuleChkCard      = "tx-rule-chk-card"
	cashflowRuleChkTransfer  = "tx-rule-chk-transfer"
	cashflowRuleChkInvest    = "tx-rule-chk-invest"
	cashflowRuleChkOwn       = "tx-rule-chk-own"
	cashflowRuleChkStatusSQL = `SELECT status FROM transactions WHERE id = ?`
)

// cashflowRuleChkRow returns the classifier's view of one row, as the page sees it.
func cashflowRuleChkRow(t *testing.T, svc *Service, id string) cashflowClassified {
	t.Helper()
	data, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	for _, row := range data.classifyAll() {
		if row.Input.Row.ID == id {
			return row
		}
	}
	t.Fatalf("row %s not in scope", id)
	return cashflowClassified{}
}

// cashflowRuleChkIdentities runs the summary, whose own conservation and split checks fail it on a
// mismatch, and the conservation check over the stored rows.
func cashflowRuleChkIdentities(t *testing.T, svc *Service, label string) {
	t.Helper()
	ctx := context.Background()
	if _, err := svc.CashflowSummary(ctx); err != nil {
		t.Fatalf("%s: summary identity failed: %v", label, err)
	}
	d, err := svc.loadCashflow(ctx)
	if err != nil {
		t.Fatalf("%s: load: %v", label, err)
	}
	raw, err := svc.cashflowRawSums(ctx)
	if err != nil {
		t.Fatalf("%s: raw sums: %v", label, err)
	}
	if err := cashflowConservation(d.classifyAll(), raw); err != nil {
		t.Fatalf("%s: conservation: %v", label, err)
	}
}

// Each move type and a month change, created in turn with its row, keeps conservation, the split and the totals.
func TestCreateCashflowRuleInvariantsAcrossMoveTypes(t *testing.T) {
	svc, spendName := cashflowWriteSetup(t)
	for _, r := range []testfixture.Row{
		{ID: cashflowRuleChkCard, AccountID: cashflowWriteBankID, Date: "2026-12-09", Description: testfixture.Description("card pay"), Amount: -200, Type: txTypeDebit, Status: txStatusPosted},
		{ID: cashflowRuleChkTransfer, AccountID: cashflowWriteBankID, Date: "2026-12-08", Description: testfixture.Description("move savings"), Amount: -300, Type: txTypeDebit, Status: txStatusPosted},
		{ID: cashflowRuleChkInvest, AccountID: cashflowWriteBankID, Date: "2026-12-07", Description: testfixture.Description("fund buy"), Amount: -400, Type: txTypeDebit, Status: txStatusPosted},
	} {
		cashflowLoadTx(t, svc, r, "")
	}
	cashflowRuleChkIdentities(t, svc, "before")

	steps := []struct {
		name, txID string
		fields     map[string]any
	}{
		{"card payment", cashflowRuleChkCard, map[string]any{"match": testfixture.Description("card pay"), "account_type": "BANK", "direction": "debit", "result": map[string]any{"class": "card_payment", "move_type": "card_payment"}}},
		{"own transfer", cashflowRuleChkTransfer, map[string]any{"match": testfixture.Description("move savings"), "account_type": "BANK", "result": map[string]any{"class": "same_person_transfer", "move_type": "own_transfer"}}},
		{"investment", cashflowRuleChkInvest, map[string]any{"match": testfixture.Description("fund buy"), "account_type": "BANK", "result": map[string]any{"class": "investment_move", "move_type": "investment"}}},
	}
	for _, s := range steps {
		s.fields["transaction_id"] = s.txID
		created, err := svc.CreateCashflowRule(context.Background(), cashflowRuleParse(t, cashflowRuleBody(t, s.fields)))
		if err != nil {
			t.Fatalf("%s: create: %v", s.name, err)
		}
		if got := cashflowRuleChkRow(t, svc, s.txID).Result.RuleID; got != created.Rule.ID {
			t.Fatalf("%s: row decided by %q, want %q", s.name, got, created.Rule.ID)
		}
		cashflowRuleChkIdentities(t, svc, s.name)
	}

	// A spending rule with a month change moves the row's spending from one month to the next.
	spendRow := cashflowWriteSpendID
	monthOf := func() (string, int64) {
		row := cashflowRuleChkRow(t, svc, spendRow)
		return row.Result.EffectiveMonth, row.Result.Cents
	}
	beforeMonth, beforeCents := monthOf()
	body := cashflowRuleBody(t, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK",
		"result": map[string]any{"category": spendName}, "transaction_id": spendRow, "month_offset": 1,
	})
	if _, err := svc.CreateCashflowRule(context.Background(), cashflowRuleParse(t, body)); err != nil {
		t.Fatalf("spending with month: %v", err)
	}
	afterMonth, afterCents := monthOf()
	if afterMonth == beforeMonth || afterCents != beforeCents {
		t.Fatalf("month %s -> %s, cents %d -> %d: want the month to move and the amount to stay", beforeMonth, afterMonth, beforeCents, afterCents)
	}
	cashflowRuleChkIdentities(t, svc, "month change")
}

// A row the rule would decide but that is an own-account row is refused, and nothing is written.
func TestCreateCashflowRuleOwnAccountRowRejected(t *testing.T) {
	svc, spendName := cashflowWriteSetup(t)
	own := testfixture.Row{ID: cashflowRuleChkOwn, AccountID: cashflowWriteBankID, Date: "2026-12-06", Description: testfixture.Description("own move"), Amount: -70, Type: txTypeDebit, Status: txStatusPosted, OwnTransfer: 1}
	cashflowLoadTx(t, svc, own, "")
	before := cashflowRuleState(t, svc)
	body := cashflowRuleBody(t, map[string]any{
		"match": testfixture.Description("own move"), "account_type": "BANK",
		"result": map[string]any{"category": spendName}, "transaction_id": cashflowRuleChkOwn,
	})
	_, err := svc.CreateCashflowRule(context.Background(), cashflowRuleParse(t, body))
	if err != errRuleNotDecided {
		t.Fatalf("err = %v, want %v", err, errRuleNotDecided)
	}
	if after := cashflowRuleState(t, svc); after != before {
		t.Fatalf("own-account rejection wrote something\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// A committed row can take a rule. It stays committed (PENDING) and is decided by the rule from its date.
func TestCreateCashflowRuleCommittedRowFollowsRuleOnArrival(t *testing.T) {
	svc, spendName := cashflowWriteSetup(t)
	body := cashflowRuleBody(t, map[string]any{
		"match": testfixture.Description("pending"), "account_type": "BANK",
		"result": map[string]any{"category": spendName}, "transaction_id": cashflowWritePending,
	})
	created, err := svc.CreateCashflowRule(context.Background(), cashflowRuleParse(t, body))
	if err != nil {
		t.Fatalf("create on committed row: %v", err)
	}
	var status string
	if err := svc.DB.QueryRowContext(context.Background(), cashflowRuleChkStatusSQL, cashflowWritePending).Scan(&status); err != nil {
		t.Fatalf("status: %v", err)
	}
	if status != txStatusPending {
		t.Fatalf("row status = %q after the save, want it still committed (%s)", status, txStatusPending)
	}
	if got := cashflowRuleChkRow(t, svc, cashflowWritePending).Result.RuleID; got == created.Rule.ID {
		t.Fatalf("committed row decided by the rule before its date")
	}
	svc.now = func() time.Time { return time.Date(2026, time.December, 31, 12, 0, 0, 0, snapshotLocation) }
	if got := cashflowRuleChkRow(t, svc, cashflowWritePending).Result.RuleID; got != created.Rule.ID {
		t.Fatalf("row decided by %q after its date, want %q", got, created.Rule.ID)
	}
}
