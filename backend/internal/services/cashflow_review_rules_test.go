package services

import (
	"context"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
)

// Fake data only. Match texts are fake needles; expected values are hand-written.

const (
	rqRuleExchID   = "rq_exch"
	rqRuleMoveID   = "rq_move"
	rqRuleExchText = "review exch text"
	rqRuleMoveText = "review move text"
	rqRowExch      = "rq-row-exch"
	rqRowMove      = "rq-row-move"
	rqRowFlag      = "rq-row-flag"
	rqRowCase2     = "rq-row-case2"
	rqCatGroc      = "Groceries"
	rqSpendPC      = "10000000"
	rqBankFeesPC   = "16000000"
	rqRowGT        = "rq-card-gt"
	rqRowCardPlain = "rq-card-plain"
	rqRuleGTID     = "rq_card_gt"
	rqRuleGTText   = "card generic text"
	rqGenericPC    = "05000000"
)

func rqRules() []config.CashflowRule {
	return []config.CashflowRule{
		{ID: rqRuleExchID, Match: rqRuleExchText, AccountType: config.RuleAccountBank,
			Direction: config.RuleDirectionDebit, Class: classExchange},
		{ID: rqRuleMoveID, Match: rqRuleMoveText, AccountType: config.RuleAccountBank,
			Direction: config.RuleDirectionDebit, Class: classCardPayment},
		{ID: rqRuleGTID, Match: rqRuleGTText, AccountType: config.RuleAccountCredit,
			Direction: config.RuleDirectionDebit, Category: casesCatSubs},
	}
}

// rqPatchBody applies a JSON patch to one row and returns the error; nothing is written on error.
func rqPatchBody(t *testing.T, svc *Service, id, body string) error {
	t.Helper()
	p, err := ParseCashflowOverridePatch([]byte(body))
	if err != nil {
		t.Fatalf("ParseCashflowOverridePatch(%s): %v", body, err)
	}
	_, err = svc.PatchCashflowOverride(context.Background(), id, p)
	return err
}

func rqOverrideCount(t *testing.T, svc *Service, id string) int {
	t.Helper()
	var n int
	if err := svc.DB.QueryRow(`SELECT COUNT(*) FROM transaction_overrides WHERE transaction_id = ?`, id).Scan(&n); err != nil {
		t.Fatalf("count overrides: %v", err)
	}
	return n
}

func rqRows() []cashflowOracleRow {
	return []cashflowOracleRow{
		{ID: "K00", Account: "a", Date: "2026-10-01", Type: txTypeDebit, Cents: -100, CategoryID: "10000000", Desc: "opening text"},
		{ID: "K00c", Account: "c", Date: "2026-10-01", Type: txTypeDebit, Cents: 100, CategoryID: "10000000", Desc: "opening card text"},
		{ID: rqRowExch, Account: "a", Date: "2026-11-05", Type: txTypeDebit, Cents: -1500, CategoryID: rqSpendPC, Desc: rqRuleExchText},
		{ID: rqRowMove, Account: "a", Date: "2026-11-06", Type: txTypeDebit, Cents: -2500, CategoryID: rqSpendPC, Desc: rqRuleMoveText},
		{ID: rqRowFlag, Account: "a", Date: "2026-11-07", Type: txTypeDebit, Cents: -700, CategoryID: "05000000", Desc: "plain flagged text"},
		{ID: rqRowCase2, Account: "a", Date: "2026-11-08", Type: txTypeDebit, Cents: -20000, CategoryID: "05000000", Desc: casesRuleBill},
		{ID: "rq-card", Account: "c", Date: "2026-11-09", Type: txTypeDebit, Cents: 4000, CategoryID: rqBankFeesPC, Desc: casesRuleMerchant},
		{ID: rqRowGT, Account: "c", Date: "2026-11-10", Type: txTypeDebit, Cents: 3000, CategoryID: rqGenericPC, Desc: rqRuleGTText},
		{ID: rqRowCardPlain, Account: "c", Date: "2026-11-11", Type: txTypeDebit, Cents: 1200, CategoryID: rqSpendPC, Desc: "plain card text"},
	}
}

// rqSeed seeds the rows and, when rules is set, the rule set. Rows named in reviewed get a
// reviewed override with the given category.
func rqSeed(t *testing.T, rules bool, reviewed map[string]string) *Service {
	t.Helper()
	svc := cashflowOracleSeed(t, rqRows())
	if rules {
		resolved, err := db.ResolveCashflowRules(svc.DB, append(rqRules(), casesRules()...))
		if err != nil {
			t.Fatalf("ResolveCashflowRules: %v", err)
		}
		svc.CashflowRules = resolved
	}
	for id, cat := range reviewed {
		if _, err := svc.DB.Exec(cashflowReviewOverride, id, cat, cashflowReviewedStored); err != nil {
			t.Fatalf("seed override %s: %v", id, err)
		}
	}
	return svc
}

func rqQueueIDs(t *testing.T, svc *Service) map[string]string {
	t.Helper()
	page, err := svc.CashflowReview(context.Background(), "", 1, 500)
	if err != nil {
		t.Fatalf("CashflowReview: %v", err)
	}
	out := map[string]string{}
	for _, it := range page.Items {
		out[it.ID] = it.Reason
	}
	return out
}

// rules-8: a reviewed category-only override is valid before a rule and returns to the
// queue once a rule turns the row into a move; the category is then ignored.
func TestCashflowReviewRule8ReviewedOverrideReturnsToQueue(t *testing.T) {
	reviewed := map[string]string{rqRowMove: rqCatGroc}

	before := rqSeed(t, false, reviewed)
	if _, in := rqQueueIDs(t, before)[rqRowMove]; in {
		t.Fatalf("reviewed Groceries row is queued before any rule")
	}

	after := rqSeed(t, true, reviewed)
	queue := rqQueueIDs(t, after)
	reason, in := queue[rqRowMove]
	if !in {
		t.Fatalf("reviewed row turned into a move by a rule is not in the queue")
	}
	if reason != reasonUncategorized {
		t.Errorf("reason = %q, want %q", reason, reasonUncategorized)
	}

	s, err := after.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	if s.Review.Total != len(queue) {
		t.Errorf("summary review total = %d, GET review rows = %d", s.Review.Total, len(queue))
	}
	for _, m := range s.Months {
		if m.Month != casesMonthNov {
			continue
		}
		cashflowOracleEq(t, "rules8.split_identity", m.SurplusCents,
			m.InvestedNetCents+m.IntoLiquidityNetCents+m.LeftInAccountsCents)
		cashflowOracleEq(t, "rules8.surplus_is_income_less_spending", m.SurplusCents,
			m.IncomeCents-m.SpendingCents)
	}
}

// A reviewed row that a rule turns into exchange with no kind is queued under exchange.
func TestCashflowReviewRuleExchangeNoKindIsQueued(t *testing.T) {
	svc := rqSeed(t, true, map[string]string{rqRowExch: rqCatGroc})
	reason, in := rqQueueIDs(t, svc)[rqRowExch]
	if !in {
		t.Fatalf("reviewed row a rule turned into exchange with no kind is not queued")
	}
	if reason != reasonExchange {
		t.Errorf("reason = %q, want %q", reason, reasonExchange)
	}
}

// A flagged row that no rule touches and that is not reviewed stays queued.
func TestCashflowReviewFlaggedUntouchedStaysQueued(t *testing.T) {
	svc := rqSeed(t, true, nil)
	if _, in := rqQueueIDs(t, svc)[rqRowFlag]; !in {
		t.Fatalf("flagged, not-reviewed row no rule touches is not queued")
	}
}

// rules-6 (PATCH part): a Case 2 row's natural kind is move, so a spending category without a
// kind is rejected and nothing is written.
func TestCashflowRulesPatchCase2RejectsSpendingCategoryWithoutKind(t *testing.T) {
	svc := rqSeed(t, true, nil)
	p, err := ParseCashflowOverridePatch([]byte(`{"category":"` + rqCatGroc + `"}`))
	if err != nil {
		t.Fatalf("ParseCashflowOverridePatch: %v", err)
	}
	_, err = svc.PatchCashflowOverride(context.Background(), rqRowCase2, p)
	if _, ok := CashflowOverrideRejection(err); !ok {
		t.Fatalf("PATCH error = %v, want a client rejection", err)
	}
	var n int
	if err := svc.DB.QueryRow(`SELECT COUNT(*) FROM transaction_overrides WHERE transaction_id = ?`, rqRowCase2).Scan(&n); err != nil {
		t.Fatalf("count overrides: %v", err)
	}
	if n != 0 {
		t.Errorf("rejected PATCH wrote %d override rows, want 0", n)
	}
}

// An untouched bank spending row does not take an income category: the PATCH is rejected.
func TestCashflowRulesPatchIncomeCategoryOnSpendingRowRejected(t *testing.T) {
	svc := rqSeed(t, true, nil)
	p, err := ParseCashflowOverridePatch([]byte(`{"category":"` + casesCatSalary + `"}`))
	if err != nil {
		t.Fatalf("ParseCashflowOverridePatch: %v", err)
	}
	_, err = svc.PatchCashflowOverride(context.Background(), rqRowFlag, p)
	if _, ok := CashflowOverrideRejection(err); !ok {
		t.Fatalf("PATCH error = %v, want a client rejection", err)
	}
}

// rules-10: a flagged step (bank transfer with no rule) stays in the queue; a card debit that a
// category-only rule turns into spending is not flagged and does not queue.
func TestCashflowRules10FlaggedStaysQueuedUnflaggedDoesNot(t *testing.T) {
	svc := rqSeed(t, true, nil)
	queue := rqQueueIDs(t, svc)
	if reason, in := queue[rqRowFlag]; !in || reason != reasonBankTransfers {
		t.Errorf("flagged bank transfer: queued=%v reason=%q, want queued with %q", in, reason, reasonBankTransfers)
	}
	if _, in := queue[rqRowGT]; in {
		t.Errorf("card debit a category-only rule made spending is queued; it must not be flagged")
	}
	tx, err := svc.cashflowTransactionByID(context.Background(), rqRowGT)
	if err != nil {
		t.Fatalf("cashflowTransactionByID: %v", err)
	}
	if tx.Category != casesCatSubs {
		t.Errorf("rule-decided card debit category = %q, want %q", tx.Category, casesCatSubs)
	}
	s, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	if s.Review.Total != len(queue) {
		t.Errorf("summary review total = %d, GET review rows = %d", s.Review.Total, len(queue))
	}
}

// rules-6 PATCH context: a Case 1 row's mapped category is the rule's (Subscriptions), not its seed's.
func TestCashflowRules6Case1MappedCategoryIsRuleAware(t *testing.T) {
	svc := rqSeed(t, true, nil)
	data, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("loadCashflow: %v", err)
	}
	in, ok := cashflowFindInput(data, "rq-card")
	if !ok {
		t.Fatalf("rq-card not found")
	}
	if got := cashflowMappedCategory(in); got != casesCatSubs {
		t.Errorf("mapped category = %q, want %q", got, casesCatSubs)
	}
}

// A spending kind with no category is accepted when the classifier's kind category equals the
// rule-aware mapped category, and rejected with 400 when it differs.
func TestCashflowRulesPatchKindWithoutCategoryMatchesClassifier(t *testing.T) {
	svc := rqSeed(t, true, nil)

	// Case 1: rule says Subscriptions, the classifier under a kind shows the seed's Bank Fees.
	err := rqPatchBody(t, svc, "rq-card", `{"kind":"spending"}`)
	if _, ok := CashflowOverrideRejection(err); !ok {
		t.Errorf("Case 1 kind without category: error = %v, want 400", err)
	}
	if n := rqOverrideCount(t, svc, "rq-card"); n != 0 {
		t.Errorf("rejected Case 1 PATCH wrote %d rows", n)
	}

	// Same category on both sides: a plain card debit with no rule maps to its seed category.
	if err := rqPatchBody(t, svc, rqRowCardPlain, `{"kind":"spending"}`); err != nil {
		t.Errorf("plain card debit kind without category: error = %v, want accepted", err)
	}

	// Generic transfer card debit with a category-only rule: rule says Subscriptions, seed has none.
	err = rqPatchBody(t, svc, rqRowGT, `{"kind":"spending"}`)
	if _, ok := CashflowOverrideRejection(err); !ok {
		t.Errorf("generic_transfer card debit kind without category: error = %v, want 400", err)
	}
	if n := rqOverrideCount(t, svc, rqRowGT); n != 0 {
		t.Errorf("rejected generic_transfer PATCH wrote %d rows", n)
	}
	if err := rqPatchBody(t, svc, rqRowGT, `{"kind":"spending","category":"`+casesCatSubs+`"}`); err != nil {
		t.Errorf("generic_transfer card debit kind with the rule category: error = %v, want accepted", err)
	}
}
