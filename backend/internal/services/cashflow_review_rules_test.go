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
	rqRuleGTID     = "rq_card_gt"
	rqRuleExchText = "review exch text"
	rqRuleMoveText = "review move text"
	rqRuleGTText   = "card generic text"
	rqRowExch      = "rq-row-exch"
	rqRowMove      = "rq-row-move"
	rqRowFlag      = "rq-row-flag"
	rqRowBillPay   = "rq-row-bill-payment"
	rqRowCardGT    = "rq-card-gt"
	rqRowCardPlain = "rq-card-plain"
	rqRowCardRule  = "rq-card"
	rqRowFutPend   = "rq-card-future-pending"
	rqRowFutPlain  = "rq-card-future-plain"
	rqCatGroc      = "Groceries"
	rqSpendPC      = "10000000"
	rqBankFeesPC   = "16000000"
	rqGenericPC    = "05000000"
	rqFutureDate   = "2027-06-01"
	rqFuturePlain  = "2027-06-02"

	rqOverrideCountSQL    = `SELECT COUNT(*) FROM transaction_overrides WHERE transaction_id = ?`
	rqOverrideCategorySQL = `SELECT category FROM transaction_overrides WHERE transaction_id = ?`
	rqOverrideKindSQL     = `INSERT INTO transaction_overrides(transaction_id, category, updated_at, kind) VALUES(?, ?, '2026-12-01T00:00:00Z', ?)`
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

func rqRows() []cashflowOracleRow {
	return []cashflowOracleRow{
		{ID: "K00", Account: "a", Date: "2026-10-01", Type: txTypeDebit, Cents: -100, CategoryID: rqSpendPC, Desc: "opening text"},
		{ID: "K00c", Account: "c", Date: "2026-10-01", Type: txTypeDebit, Cents: 100, CategoryID: rqSpendPC, Desc: "opening card text"},
		{ID: rqRowExch, Account: "a", Date: "2026-11-05", Type: txTypeDebit, Cents: -1500, CategoryID: rqSpendPC, Desc: rqRuleExchText},
		{ID: rqRowMove, Account: "a", Date: "2026-11-06", Type: txTypeDebit, Cents: -2500, CategoryID: rqSpendPC, Desc: rqRuleMoveText},
		{ID: rqRowFlag, Account: "a", Date: "2026-11-07", Type: txTypeDebit, Cents: -700, CategoryID: rqGenericPC, Desc: "plain flagged text"},
		{ID: rqRowBillPay, Account: "a", Date: "2026-11-08", Type: txTypeDebit, Cents: -20000, CategoryID: rqGenericPC, Desc: casesRuleBill},
		{ID: rqRowCardRule, Account: "c", Date: "2026-11-09", Type: txTypeDebit, Cents: 4000, CategoryID: rqBankFeesPC, Desc: casesRuleMerchant},
		{ID: rqRowCardGT, Account: "c", Date: "2026-11-10", Type: txTypeDebit, Cents: 3000, CategoryID: rqGenericPC, Desc: rqRuleGTText},
		{ID: rqRowCardPlain, Account: "c", Date: "2026-11-11", Type: txTypeDebit, Cents: 1200, CategoryID: rqSpendPC, Desc: "plain card text"},
		{ID: rqRowFutPend, Account: "c", Date: rqFutureDate, Type: txTypeDebit, Status: txStatusPending, Cents: 4000, CategoryID: rqBankFeesPC, Desc: casesRuleMerchant},
		{ID: rqRowFutPlain, Account: "c", Date: rqFuturePlain, Type: txTypeDebit, Status: txStatusPending, Cents: 1200, CategoryID: rqSpendPC, Desc: "plain future card text"},
	}
}

// rqSeed seeds the rows and, when rules is set, the rule set. Each reviewed entry is a stored
// override with the given category and the reviewed mark.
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
	if err := svc.DB.QueryRow(rqOverrideCountSQL, id).Scan(&n); err != nil {
		t.Fatalf("count overrides: %v", err)
	}
	return n
}

// A reviewed row whose category a rule has made unfit stays out of the queue once the owner
// marks it reviewed again; the kind and the sub stay.
func TestCashflowReviewedRowLeavesQueueWhenMarkedReviewed(t *testing.T) {
	tests := []struct {
		name     string
		id       string
		category string
		wantSub  string
	}{
		{"move row a rule made card payment", rqRowMove, rqCatGroc, classCardPayment},
		{"spending row with an income category", rqRowFlag, casesCatSalary, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := rqSeed(t, true, map[string]string{tt.id: tt.category})
			if _, in := rqQueueIDs(t, svc)[tt.id]; !in {
				t.Fatalf("row with an unfit stored category is not queued")
			}
			if err := rqPatchBody(t, svc, tt.id, `{"reviewed":true}`); err != nil {
				t.Fatalf("PATCH reviewed:true: %v", err)
			}
			if _, in := rqQueueIDs(t, svc)[tt.id]; in {
				t.Errorf("row still queued after marking it reviewed")
			}
			tx, err := svc.cashflowTransactionByID(context.Background(), tt.id)
			if err != nil {
				t.Fatalf("cashflowTransactionByID: %v", err)
			}
			if tx.Sub != tt.wantSub {
				t.Errorf("sub = %q, want %q", tx.Sub, tt.wantSub)
			}
			if tx.Category == tt.category {
				t.Errorf("category = %q after reviewing, the unfit category should be gone", tx.Category)
			}
		})
	}
}

// A stored category that does not fit the row's kind is ignored when no rule decides the row,
// and the row shows its mapped category or Uncategorized. A kind override keeps its category.
func TestCashflowUnfitOverrideCategoryIgnoredWithoutRule(t *testing.T) {
	tests := []struct {
		name string
		id   string
	}{
		{"spending row with an income category", rqRowFlag},
		{"card row with an income category", rqRowCardPlain},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			before, err := rqSeed(t, false, nil).cashflowTransactionByID(ctx, tt.id)
			if err != nil {
				t.Fatalf("before: %v", err)
			}
			after, err := rqSeed(t, false, map[string]string{tt.id: casesCatSalary}).cashflowTransactionByID(ctx, tt.id)
			if err != nil {
				t.Fatalf("after: %v", err)
			}
			if after.Category != before.Category {
				t.Errorf("category with unfit override = %q, want the no-override %q", after.Category, before.Category)
			}
		})
	}

	t.Run("kind override keeps its fitting category", func(t *testing.T) {
		svc := rqSeed(t, false, nil)
		if _, err := svc.DB.Exec(rqOverrideKindSQL, rqRowFlag, rqCatGroc, kindSpending); err != nil {
			t.Fatalf("seed kind override: %v", err)
		}
		tx, err := svc.cashflowTransactionByID(context.Background(), rqRowFlag)
		if err != nil {
			t.Fatalf("cashflowTransactionByID: %v", err)
		}
		if tx.Category != rqCatGroc || tx.Bucket != kindSpending {
			t.Errorf("bucket, category = %q, %q; want spending, %q", tx.Bucket, tx.Category, rqCatGroc)
		}
	})
}

// A spending kind with no category is accepted when the category the classifier shows under that
// kind equals the rule-aware mapped category, and rejected with 400 when they differ. Future
// pending rows take the same decision as their posted twin.
func TestCashflowPatchKindWithoutCategoryMatchesClassifier(t *testing.T) {
	tests := []struct {
		name     string
		id       string
		accepted bool
	}{
		{"rule category differs from seed, posted", rqRowCardRule, false},
		{"rule category differs from seed, future pending", rqRowFutPend, false},
		{"same category, posted", rqRowCardPlain, true},
		{"same category, future pending", rqRowFutPlain, true},
		{"generic transfer card debit with a category-only rule", rqRowCardGT, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := rqSeed(t, true, nil)
			err := rqPatchBody(t, svc, tt.id, `{"kind":"spending"}`)
			if tt.accepted {
				if err != nil {
					t.Fatalf("kind without category: error = %v, want accepted", err)
				}
				return
			}
			if _, ok := CashflowOverrideRejection(err); !ok {
				t.Fatalf("kind without category: error = %v, want a 400 rejection", err)
			}
			if n := rqOverrideCount(t, svc, tt.id); n != 0 {
				t.Errorf("rejected PATCH wrote %d override rows, want 0", n)
			}
		})
	}

	t.Run("generic transfer card debit with the rule category is accepted", func(t *testing.T) {
		svc := rqSeed(t, true, nil)
		if err := rqPatchBody(t, svc, rqRowCardGT, `{"kind":"spending","category":"`+casesCatSubs+`"}`); err != nil {
			t.Errorf("kind with the rule category: error = %v, want accepted", err)
		}
	})
}

// A reviewed row that a rule turns into a move leaves the category ignored and returns to the
// queue as uncategorized; totals still identify.
func TestCashflowReviewedCategoryReturnsToQueueWhenRuleMakesMove(t *testing.T) {
	reviewed := map[string]string{rqRowMove: rqCatGroc}

	before := rqSeed(t, false, reviewed)
	if _, in := rqQueueIDs(t, before)[rqRowMove]; in {
		t.Fatalf("reviewed Groceries row is queued before any rule")
	}

	after := rqSeed(t, true, reviewed)
	queue := rqQueueIDs(t, after)
	reason, in := queue[rqRowMove]
	if !in {
		t.Fatalf("reviewed row a rule turned into a move is not in the queue")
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
		cashflowOracleEq(t, "split identity", m.SurplusCents,
			m.InvestedNetCents+m.IntoLiquidityNetCents+m.LeftInAccountsCents)
		cashflowOracleEq(t, "surplus is income less spending", m.SurplusCents,
			m.IncomeCents-m.SpendingCents)
	}
}

// A reviewed row that a rule turns into exchange with no kind stays queued under exchange.
func TestCashflowExchangeWithoutKindQueuedWhenReviewed(t *testing.T) {
	svc := rqSeed(t, true, map[string]string{rqRowExch: rqCatGroc})
	reason, in := rqQueueIDs(t, svc)[rqRowExch]
	if !in {
		t.Fatalf("reviewed exchange row with no kind is not queued")
	}
	if reason != reasonExchange {
		t.Errorf("reason = %q, want %q", reason, reasonExchange)
	}
}

// A flagged row that no rule touches and that is not reviewed stays queued, and a card debit
// that a category-only rule makes spending is not flagged.
func TestCashflowFlaggedRowsQueueMembership(t *testing.T) {
	svc := rqSeed(t, true, nil)
	queue := rqQueueIDs(t, svc)
	if reason, in := queue[rqRowFlag]; !in || reason != reasonBankTransfers {
		t.Errorf("flagged bank transfer: queued=%v reason=%q, want queued with %q", in, reason, reasonBankTransfers)
	}
	if _, in := queue[rqRowCardGT]; in {
		t.Errorf("card debit a category-only rule made spending is queued; it must not be flagged")
	}
	tx, err := svc.cashflowTransactionByID(context.Background(), rqRowCardGT)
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

// A move row's natural kind is move, so a spending category without a kind is rejected and
// nothing is written.
func TestCashflowPatchRejectsSpendingCategoryWithoutKindOnMoveRow(t *testing.T) {
	svc := rqSeed(t, true, nil)
	err := rqPatchBody(t, svc, rqRowBillPay, `{"category":"`+rqCatGroc+`"}`)
	if _, ok := CashflowOverrideRejection(err); !ok {
		t.Fatalf("PATCH error = %v, want a client rejection", err)
	}
	if n := rqOverrideCount(t, svc, rqRowBillPay); n != 0 {
		t.Errorf("rejected PATCH wrote %d override rows, want 0", n)
	}
}

// An untouched bank spending row does not take an income category: the PATCH is rejected.
func TestCashflowPatchRejectsIncomeCategoryOnSpendingRow(t *testing.T) {
	svc := rqSeed(t, true, nil)
	err := rqPatchBody(t, svc, rqRowFlag, `{"category":"`+casesCatSalary+`"}`)
	if _, ok := CashflowOverrideRejection(err); !ok {
		t.Fatalf("PATCH error = %v, want a client rejection", err)
	}
}

// The validation context's mapped category for a card debit is the rule's category, not the seed's.
func TestCashflowPatchMappedCategoryUsesRule(t *testing.T) {
	svc := rqSeed(t, true, nil)
	data, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("loadCashflow: %v", err)
	}
	in, ok := cashflowFindInput(data, rqRowCardRule)
	if !ok {
		t.Fatalf("%s not found", rqRowCardRule)
	}
	if got := cashflowMappedCategory(in); got != casesCatSubs {
		t.Errorf("mapped category = %q, want %q", got, casesCatSubs)
	}
}

// Marking a flagged row reviewed with a category takes it out of the queue; removing that
// category from the seed brings the row back, so the count goes from 0 to 1.
func TestCashflowReviewSeedRemovalReturnsReviewedFlaggedRowToQueue(t *testing.T) {
	ctx := context.Background()
	opening := rqRows()[:2]
	flagged := cashflowOracleRow{ID: rqRowFlag, Account: "a", Date: "2026-11-07", Type: txTypeDebit, Cents: -700, CategoryID: rqGenericPC, Desc: "plain flagged text"}
	svc := cashflowOracleSeed(t, append(opening, flagged))
	if _, err := svc.DB.Exec(cashflowReviewOverride, rqRowFlag, rqCatGroc, cashflowReviewedStored); err != nil {
		t.Fatalf("seed reviewed override: %v", err)
	}

	before, err := svc.CashflowSummary(ctx)
	if err != nil {
		t.Fatalf("CashflowSummary before: %v", err)
	}
	if before.Review.Total != 0 {
		t.Fatalf("reviewed flagged row: review total = %d, want 0", before.Review.Total)
	}
	if _, err := svc.DB.ExecContext(ctx, cashflowReviewDropSeed, rqCatGroc); err != nil {
		t.Fatalf("drop seed category: %v", err)
	}
	after, err := svc.CashflowSummary(ctx)
	if err != nil {
		t.Fatalf("CashflowSummary after: %v", err)
	}
	if after.Review.Total != 1 {
		t.Errorf("after removing %s from the seed: review total = %d, want 1", rqCatGroc, after.Review.Total)
	}
}

// Marking a row reviewed drops an unfit stored category; if the row's kind is then spending or
// income with no category, the patch is rejected and nothing is written.
func TestCashflowReviewedDropLeavingKindWithoutCategoryIsRejected(t *testing.T) {
	svc := rqSeed(t, false, nil)
	if _, err := svc.DB.Exec(rqOverrideKindSQL, rqRowFlag, casesCatSalary, kindSpending); err != nil {
		t.Fatalf("seed kind override: %v", err)
	}
	if err := rqPatchBody(t, svc, rqRowFlag, `{"reviewed":true}`); err != errOverrideNeedsCategory {
		t.Fatalf("PATCH reviewed:true error = %v, want %v", err, errOverrideNeedsCategory)
	}
	var category string
	if err := svc.DB.QueryRow(rqOverrideCategorySQL, rqRowFlag).Scan(&category); err != nil {
		t.Fatalf("read stored category: %v", err)
	}
	if category != casesCatSalary {
		t.Errorf("stored category = %q after rejected PATCH, want %q", category, casesCatSalary)
	}
}

// A reviewed:true patch keeps a stored category that fits the row's kind.
func TestCashflowReviewedPatchKeepsFittingCategory(t *testing.T) {
	svc := rqSeed(t, false, nil)
	if _, err := svc.DB.Exec(cashflowReviewOverride, rqRowFlag, rqCatGroc, nil); err != nil {
		t.Fatalf("seed override: %v", err)
	}
	if err := rqPatchBody(t, svc, rqRowFlag, `{"reviewed":true}`); err != nil {
		t.Fatalf("PATCH reviewed:true: %v", err)
	}
	var category string
	if err := svc.DB.QueryRow(rqOverrideCategorySQL, rqRowFlag).Scan(&category); err != nil {
		t.Fatalf("read stored category: %v", err)
	}
	if category != rqCatGroc {
		t.Errorf("stored category = %q, want %q", category, rqCatGroc)
	}
}

// A month-only patch leaves an unfit stored category in place, and the row stays queued.
func TestCashflowMonthPatchKeepsUnfitCategory(t *testing.T) {
	svc := rqSeed(t, false, map[string]string{rqRowFlag: casesCatSalary})
	if err := rqPatchBody(t, svc, rqRowFlag, `{"month_offset":1}`); err != nil {
		t.Fatalf("PATCH month_offset: %v", err)
	}
	var category string
	if err := svc.DB.QueryRow(rqOverrideCategorySQL, rqRowFlag).Scan(&category); err != nil {
		t.Fatalf("read stored category: %v", err)
	}
	if category != casesCatSalary {
		t.Errorf("stored category = %q after month-only PATCH, want %q", category, casesCatSalary)
	}
	if _, in := rqQueueIDs(t, svc)[rqRowFlag]; !in {
		t.Errorf("row with an unfit category is not queued after a month-only PATCH")
	}
}
