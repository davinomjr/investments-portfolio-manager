package services

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"slices"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/piimask"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Rows carry the fake description prefix; the category names are fake too.

const (
	cashflowPreviewNewCat   = "FAKE PREVIEW CATEGORY"
	cashflowPreviewGhost    = "FAKE GHOST CATEGORY"
	cashflowPreviewGhostID  = "r-0123456789abcdef"
	cashflowPreviewFitID    = "fake-prev-fit"
	cashflowPreviewNonFitID = "fake-prev-nonfit"
	cashflowPreviewPlainID  = "fake-prev-plain"
	cashflowPreviewGhostRow = "fake-prev-ghost"
	cashflowPreviewKindSQL  = `SELECT name FROM cashflow_category_kinds WHERE kind = ? ORDER BY name LIMIT 1`
	cashflowPreviewRowsMax  = 500
)

// cashflowPreviewSetup is the write fixture with a reviewed manual edit on the spending row, three more bank
// debits with the same text (a category edit that fits the spending result, one that does not, and a row
// with no edit), a stored rule skipped for its unknown category, and a row that rule would take once the
// category exists.
func cashflowPreviewSetup(t *testing.T) (*Service, string, string) {
	t.Helper()
	svc, spendName := cashflowRuleSetup(t)
	spendCat := cashflowWriteClassID(t, svc, classSpending)
	var incomeName string
	if err := svc.DB.QueryRowContext(context.Background(), cashflowPreviewKindSQL, kindIncome).Scan(&incomeName); err != nil {
		t.Fatalf("seed income category name: %v", err)
	}
	for _, id := range []string{cashflowPreviewFitID, cashflowPreviewNonFitID, cashflowPreviewPlainID} {
		cashflowLoadTx(t, svc, testfixture.Row{ID: id, AccountID: cashflowWriteBankID, Date: "2026-12-08",
			Description: testfixture.Description("spend"), Amount: -25, Type: txTypeDebit, Status: txStatusPosted,
			PluggyCategoryID: spendCat}, "")
	}
	cashflowLoadTx(t, svc, testfixture.Row{ID: cashflowPreviewGhostRow, AccountID: cashflowWriteBankID, Date: "2026-12-09",
		Description: testfixture.Description("ghost"), Amount: -15, Type: txTypeDebit, Status: txStatusPosted,
		PluggyCategoryID: spendCat}, "")
	for id, cat := range map[string]string{cashflowPreviewFitID: spendName, cashflowPreviewNonFitID: incomeName} {
		if _, err := svc.DB.ExecContext(context.Background(),
			`INSERT INTO transaction_overrides(transaction_id, category, updated_at) VALUES(?, ?, ?)`,
			id, cat, cashflowWriteStamp); err != nil {
			t.Fatalf("seed category edit: %v", err)
		}
	}
	if err := cashflowPreviewStoreGhostRule(svc, testfixture.Description("ghost")); err != nil {
		t.Fatalf("seed skipped rule: %v", err)
	}
	return svc, spendName, incomeName
}

// cashflowPreviewStoreGhostRule stores a rule whose category does not exist, so the validator skips it.
func cashflowPreviewStoreGhostRule(svc *Service, match string) error {
	pos, err := db.NextCashflowRulePosition(svc.DB)
	if err != nil {
		return err
	}
	return db.InsertCashflowRule(svc.DB, db.CashflowRule{ID: cashflowPreviewGhostID, Position: pos, Match: match,
		AccountType: string(accountTypeBank), Category: cashflowPreviewGhost, Revision: 1, CreatedAt: cashflowWriteStamp})
}

// cashflowPreviewObserved classifies the stored state the way the page does.
func cashflowPreviewObserved(t *testing.T, svc *Service) ([]cashflowClassified, map[string]cashflowMonthSummary) {
	t.Helper()
	d, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	rows := d.classifyAll()
	return rows, cashflowMonthSummaries(rows)
}

// cashflowPreviewDiff is what a save changed, row by row and month by month.
func cashflowPreviewDiff(before, after []cashflowClassified) (changed int, months []string) {
	seen := map[string]bool{}
	for i := range before {
		if cashflowPreviewSame(before[i].Result, after[i].Result) {
			continue
		}
		changed++
		for _, m := range []string{before[i].Result.EffectiveMonth, after[i].Result.EffectiveMonth} {
			if m != "" && !seen[m] {
				seen[m] = true
				months = append(months, m)
			}
		}
	}
	slices.Sort(months)
	return changed, months
}

// cashflowPreviewSaveAndCompare saves the draft on the state the preview read, then checks every number and
// every matching row's after outcome, changed flag and manual flag against what the save stored.
func cashflowPreviewSaveAndCompare(t *testing.T, svc *Service, draft CashflowRuleDraft, prev models.CashflowRulePreview) {
	t.Helper()
	cashflowPreviewCompareSave(t, svc, prev, func() error {
		_, err := svc.CreateCashflowRule(context.Background(), draft)
		return err
	})
}

// cashflowPreviewCompareSave runs save, which must succeed, and checks the preview against what it stored.
func cashflowPreviewCompareSave(t *testing.T, svc *Service, prev models.CashflowRulePreview, save func() error) {
	t.Helper()
	before, beforeMonths := cashflowPreviewObserved(t, svc)
	if err := save(); err != nil {
		t.Fatalf("save: %v", err)
	}
	after, afterMonths := cashflowPreviewObserved(t, svc)
	changed, months := cashflowPreviewDiff(before, after)

	if prev.Changed != changed {
		t.Fatalf("preview changed=%d, saved changed=%d", prev.Changed, changed)
	}
	if prev.ChangedMonths != len(months) || len(prev.Months) != len(months) {
		t.Fatalf("preview months=%d, saved months=%v", prev.ChangedMonths, months)
	}
	for i, m := range prev.Months {
		if m.Month != months[i] {
			t.Fatalf("month %d = %s, want %s", i, m.Month, months[i])
		}
		b, a := beforeMonths[m.Month], afterMonths[m.Month]
		if m.SpendingBeforeCents != b.SpendingCents || m.SpendingAfterCents != a.SpendingCents ||
			m.InvestedBeforeCents != b.InvestedNetCents || m.InvestedAfterCents != a.InvestedNetCents ||
			m.IntoLiquidityBeforeCents != b.IntoLiquidityNetCents || m.IntoLiquidityAfterCents != a.IntoLiquidityNetCents {
			t.Fatalf("month %s = %+v, saved before %+v after %+v", m.Month, m, b, a)
		}
	}
	beforeByID, afterByID := map[string]cashflowClassified{}, map[string]cashflowClassified{}
	for _, r := range before {
		beforeByID[r.Input.Row.ID] = r
	}
	for _, r := range after {
		afterByID[r.Input.Row.ID] = r
	}
	if len(prev.Rows.Items) != prev.Matches {
		t.Fatalf("rows listed=%d, matches=%d", len(prev.Rows.Items), prev.Matches)
	}
	keep := 0
	for _, item := range prev.Rows.Items {
		a, b := afterByID[item.ID], beforeByID[item.ID]
		if item.Before != cashflowPreviewOutcome(b.Result) || item.After != cashflowPreviewOutcome(a.Result) {
			t.Fatalf("row %s outcome preview %+v -> %+v, saved %+v -> %+v", item.ID, item.Before, item.After,
				cashflowPreviewOutcome(b.Result), cashflowPreviewOutcome(a.Result))
		}
		if item.Changed != !cashflowPreviewSame(b.Result, a.Result) {
			t.Fatalf("row %s changed flag = %v", item.ID, item.Changed)
		}
		manual := cashflowPreviewManual(a.Input)
		if item.ManualEdit != manual {
			t.Fatalf("row %s manual flag = %v, saved %v", item.ID, item.ManualEdit, manual)
		}
		if manual {
			keep++
		}
	}
	if keep != prev.KeepManualEdit {
		t.Fatalf("keep_manual_edit=%d, saved %d", prev.KeepManualEdit, keep)
	}
}

func cashflowPreviewRun(t *testing.T, svc *Service, d CashflowRuleDraft) (models.CashflowRulePreview, error) {
	t.Helper()
	stateBefore := cashflowRuleState(t, svc)
	prev, err := svc.PreviewCashflowRule(context.Background(), d, CashflowRulePreviewFilter{PageSize: cashflowPreviewRowsMax})
	if cashflowRuleState(t, svc) != stateBefore {
		t.Fatal("preview wrote to the database")
	}
	return prev, err
}

// TestPreviewCashflowRuleMatchesSavedDifference saves each draft after a preview and checks the preview's
// numbers and rows against what the save changed.
func TestPreviewCashflowRuleMatchesSavedDifference(t *testing.T) {
	match := testfixture.Description("spend")
	cases := []struct {
		name        string
		fields      func(spendName, newCat string) map[string]any
		wantMatches int
		wantKeep    int
		wantDecided *bool
	}{
		{"category only fits", func(s, _ string) map[string]any {
			return map[string]any{"match": match, "account_type": "BANK", "result": map[string]any{"category": s}}
		}, 4, 3, nil},
		{"new category revives a skipped rule", func(_, _ string) map[string]any {
			return map[string]any{"match": match, "account_type": "BANK", "result": map[string]any{}, "new_category": cashflowPreviewGhost}
		}, 4, 3, nil},
		{"transaction month shift", func(s, _ string) map[string]any {
			return map[string]any{"match": match, "account_type": "BANK", "result": map[string]any{"category": s},
				"transaction_id": cashflowWriteSpendID, "month_offset": 1}
		}, 4, 2, boolPtr(true)},
		{"transaction card payment", func(_, _ string) map[string]any {
			return map[string]any{"match": match, "account_type": "BANK", "direction": "debit",
				"result":         map[string]any{"class": "card_payment", "move_type": "card_payment"},
				"transaction_id": cashflowWriteSpendID}
		}, 4, 2, boolPtr(true)},
		{"transaction own transfer", func(_, _ string) map[string]any {
			return map[string]any{"match": match, "account_type": "BANK",
				"result":         map[string]any{"class": "same_person_transfer", "move_type": "own_transfer"},
				"transaction_id": cashflowWriteSpendID}
		}, 4, 2, boolPtr(true)},
		{"transaction investment", func(_, _ string) map[string]any {
			return map[string]any{"match": match, "account_type": "BANK",
				"result":         map[string]any{"class": "investment_move", "move_type": "investment"},
				"transaction_id": cashflowWriteSpendID}
		}, 4, 2, boolPtr(true)},
		{"new category on the row", func(_, newCat string) map[string]any {
			return map[string]any{"match": match, "account_type": "BANK", "result": map[string]any{},
				"new_category": newCat, "transaction_id": cashflowWriteSpendID}
		}, 4, 2, boolPtr(true)},
		{"row the text does not reach", func(_, _ string) map[string]any {
			return map[string]any{"match": match, "account_type": "BANK", "result": map[string]any{"class": "card_payment"},
				"transaction_id": cashflowWriteExchange}
		}, 4, 3, boolPtr(false)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, spendName, _ := cashflowPreviewSetup(t)
			draft := cashflowRuleParse(t, cashflowRuleBody(t, tc.fields(spendName, cashflowPreviewNewCat)))
			prev, err := cashflowPreviewRun(t, svc, draft)
			if err != nil {
				t.Fatalf("preview: %v", err)
			}
			if prev.Matches != tc.wantMatches || prev.KeepManualEdit != tc.wantKeep {
				t.Fatalf("matches=%d keep=%d, want %d and %d", prev.Matches, prev.KeepManualEdit, tc.wantMatches, tc.wantKeep)
			}
			if tc.wantDecided == nil {
				if prev.Changed == 0 && tc.name != "category only fits" {
					t.Fatal("the draft changed no row, so the comparison proves nothing")
				}
			}
			if tc.wantDecided != nil {
				if *prev.TransactionDecided != *tc.wantDecided {
					t.Fatalf("transaction_decided = %v", *prev.TransactionDecided)
				}
			}
			if prev.TransactionDecided != nil && !*prev.TransactionDecided {
				if prev.Changed != 0 || len(prev.Months) != 0 {
					t.Fatalf("refused save reports changed=%d months=%d", prev.Changed, len(prev.Months))
				}
				if _, err := svc.CreateCashflowRule(context.Background(), draft); !errors.Is(err, errRuleNotDecided) {
					t.Fatalf("create err = %v, want errRuleNotDecided", err)
				}
				return
			}
			cashflowPreviewSaveAndCompare(t, svc, draft, prev)
		})
	}
}

func boolPtr(b bool) *bool { return &b }

// TestPreviewCashflowRuleRefusesInvalidDrafts checks each refusal names the same error create gives, and that
// the category is judged before the row is looked up.
func TestPreviewCashflowRuleRefusesInvalidDrafts(t *testing.T) {
	pii := "123.456.789-09 " + testfixture.Description("pii")
	if piimask.Description(pii) == pii {
		t.Fatal("fixture is not masked")
	}
	match := testfixture.Description("spend")
	cases := []struct {
		name   string
		fields map[string]any
		want   error
	}{
		{"short match", map[string]any{"match": "ab", "account_type": "BANK", "result": map[string]any{"category": "x"}}, errRuleInvalid},
		{"pii match", map[string]any{"match": pii, "account_type": "BANK", "result": map[string]any{"category": "x"}}, errRuleInvalid},
		{"unknown category", map[string]any{"match": match, "account_type": "BANK", "result": map[string]any{"category": "FAKE NO SUCH"}}, errRuleInvalid},
		{"month without row", map[string]any{"match": match, "account_type": "BANK", "result": map[string]any{"category": "x"}, "month_offset": 1}, errRuleInvalid},
		{"taken category", map[string]any{"match": match, "account_type": "BANK", "result": map[string]any{}, "new_category": "SPEND", "transaction_id": cashflowWriteSpendID}, errRuleCategoryTake},
		{"invalid category", map[string]any{"match": match, "account_type": "BANK", "result": map[string]any{}, "new_category": "  ", "transaction_id": cashflowWriteSpendID}, errRuleCategoryName},
		{"taken category before unknown row", map[string]any{"match": match, "account_type": "BANK", "result": map[string]any{}, "new_category": "SPEND", "transaction_id": "fake-missing"}, errRuleCategoryTake},
		{"unknown row", map[string]any{"match": match, "account_type": "BANK", "result": map[string]any{"class": "card_payment"}, "transaction_id": "fake-missing"}, ErrCashflowTransactionNotFound},
	}
	svc, spendName, _ := cashflowPreviewSetup(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.fields["new_category"] == "SPEND" {
				tc.fields["new_category"] = spendName
			}
			draft := cashflowRuleParse(t, cashflowRuleBody(t, tc.fields))
			before := cashflowRuleState(t, svc)
			_, err := svc.PreviewCashflowRule(context.Background(), draft, CashflowRulePreviewFilter{})
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if cashflowRuleState(t, svc) != before {
				t.Fatal("refused preview wrote to the database")
			}
			_, cerr := svc.CreateCashflowRule(context.Background(), draft)
			if !errors.Is(cerr, tc.want) {
				t.Fatalf("create err = %v, want %v", cerr, tc.want)
			}
		})
	}
}

// TestCashflowPageSpanHugePage: a page past the end is empty, and a huge page number cannot overflow.
func TestCashflowPageSpanHugePage(t *testing.T) {
	cases := []struct {
		name               string
		n, page, size      int
		wantStart, wantEnd int
	}{
		{"first page", 5, 1, 2, 0, 2},
		{"last partial page", 5, 3, 2, 4, 5},
		{"past the end", 5, 4, 2, 5, 5},
		{"empty set", 0, 1, 100, 0, 0},
		{"max page", 5, math.MaxInt, 500, 5, 5},
		{"max page on max size", 5, math.MaxInt, math.MaxInt, 5, 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			start, end := cashflowPageSpan(tc.n, tc.page, tc.size)
			if start != tc.wantStart || end != tc.wantEnd {
				t.Fatalf("span = [%d,%d), want [%d,%d)", start, end, tc.wantStart, tc.wantEnd)
			}
		})
	}
}

// TestCashflowRowPagesHugePageIsEmpty runs the two row endpoints with a huge page: they answer an empty page.
func TestCashflowRowPagesHugePageIsEmpty(t *testing.T) {
	svc, _, _ := cashflowPreviewSetup(t)
	page, err := svc.CashflowTransactions(context.Background(), CashflowTransactionFilter{Page: math.MaxInt, PageSize: 500})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("transactions huge page: items=%d err=%v", len(page.Items), err)
	}
	prev, err := svc.PreviewCashflowRule(context.Background(), cashflowRuleParse(t, cashflowRuleBody(t, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"class": "card_payment"},
	})), CashflowRulePreviewFilter{Page: math.MaxInt, PageSize: 500})
	if err != nil || len(prev.Rows.Items) != 0 || prev.Rows.Total == 0 {
		t.Fatalf("preview huge page: items=%d total=%d err=%v", len(prev.Rows.Items), prev.Rows.Total, err)
	}
}

// TestPreviewCashflowRuleSeededRandomMatchesSave: random rows (cards, committed and pending rows, edits, income
// results), stored rules (one skipped), and random drafts. Every draft is previewed, then saved when it can be.
func TestPreviewCashflowRuleSeededRandomMatchesSave(t *testing.T) {
	var refused, saved, changedSaves, skippedRevived int
	var edits, editChanges, deletes, deleteChanges int
	for seed := int64(1); seed <= 80; seed++ {
		t.Run(fmt.Sprintf("seed-%d", seed), func(t *testing.T) {
			rng := rand.New(rand.NewSource(seed))
			svc, spendName, incomeName, rowIDs := cashflowPreviewRandomFixture(t, rng)
			ctx := context.Background()
			for i := range 4 {
				draft := cashflowRuleParse(t, cashflowRuleBody(t, cashflowPreviewRandomDraft(rng, spendName, incomeName, rowIDs)))
				prev, perr := cashflowPreviewRun(t, svc, draft)
				if perr != nil || (prev.TransactionDecided != nil && !*prev.TransactionDecided) {
					refused++
					want := perr
					if want == nil {
						want = errRuleNotDecided
					}
					pre := cashflowRuleState(t, svc)
					if _, serr := svc.CreateCashflowRule(ctx, draft); !errors.Is(serr, want) {
						t.Fatalf("draft %d: preview said %v, save said %v", i, want, serr)
					}
					if cashflowRuleState(t, svc) != pre {
						t.Fatalf("draft %d: refused save wrote", i)
					}
					if prev.Overlap != nil && *prev.Overlap != (models.CashflowRulePreviewOverlap{}) {
						t.Fatalf("draft %d: refused preview reports overlap %+v", i, *prev.Overlap)
					}
					continue
				}
				saved++
				if prev.Changed > 0 {
					changedSaves++
				}
				if draft.NewCategorySet && draft.NewCategory == cashflowPreviewGhost && prev.Changed > 0 {
					skippedRevived++
				}
				cashflowPreviewSaveAndCompare(t, svc, draft, prev)
				cashflowPreviewCheckOverlap(t, svc, prev, "")
			}
			e, ec, d, dc := cashflowPreviewRandomStored(t, svc, rng, spendName, incomeName, rowIDs)
			edits, editChanges, deletes, deleteChanges = edits+e, editChanges+ec, deletes+d, deleteChanges+dc
		})
	}
	t.Logf("drafts refused or undecided=%d saved=%d saves that changed rows=%d revived-skipped-rule saves=%d", refused, saved, changedSaves, skippedRevived)
	t.Logf("edits saved=%d that changed rows=%d; deletes saved=%d that changed rows=%d", edits, editChanges, deletes, deleteChanges)
	if saved < 40 || changedSaves < 20 || skippedRevived < 1 {
		t.Fatalf("random run exercises too little: saved=%d changed=%d revived=%d", saved, changedSaves, skippedRevived)
	}
	if edits < 40 || editChanges < 10 || deletes < 40 || deleteChanges < 10 {
		t.Fatalf("random run exercises too few edits or deletes: edits=%d changed=%d deletes=%d changed=%d", edits, editChanges, deletes, deleteChanges)
	}
}

// cashflowPreviewRandomStored edits and deletes random stored rules. Each is previewed first; a refused edit
// must be refused by the save with the same error, and every other save must match its preview and the
// observed rows. It returns the saves made and how many changed rows.
func cashflowPreviewRandomStored(t *testing.T, svc *Service, rng *rand.Rand, spendName, incomeName string, ids []string) (edits, editChanges, deletes, deleteChanges int) {
	t.Helper()
	ctx := context.Background()
	for range 2 {
		st := cashflowPreviewRandomRule(t, svc, rng)
		fields := cashflowPreviewRandomDraft(rng, spendName, incomeName, ids)
		delete(fields, "transaction_id")
		delete(fields, "month_offset")
		fields["rule_id"] = st.Stored.ID
		req, err := ParseCashflowRulePreviewBody(cashflowRuleBody(t, fields))
		if err != nil {
			t.Fatalf("parse edit body: %v", err)
		}
		prev, perr := svc.PreviewCashflowRuleEdit(ctx, req.RuleID, req.Draft, CashflowRulePreviewFilter{PageSize: cashflowPreviewRowsMax})
		if perr != nil {
			pre := cashflowRuleState(t, svc)
			if _, serr := svc.UpdateCashflowRule(ctx, st.Stored.ID, CashflowRuleEdit{Draft: req.Draft, Revision: st.Stored.Revision}); !errors.Is(serr, perr) {
				t.Fatalf("edit preview said %v, save said %v", perr, serr)
			}
			if cashflowRuleState(t, svc) != pre {
				t.Fatal("refused edit wrote")
			}
			continue
		}
		cashflowPreviewCompareSave(t, svc, prev, func() error {
			_, err := svc.UpdateCashflowRule(ctx, st.Stored.ID, CashflowRuleEdit{Draft: req.Draft, Revision: st.Stored.Revision})
			return err
		})
		cashflowPreviewCheckOverlap(t, svc, prev, st.Stored.ID)
		edits++
		if prev.Changed > 0 {
			editChanges++
		}
	}
	for range 2 {
		st := cashflowPreviewRandomRule(t, svc, rng)
		prev, err := svc.PreviewCashflowRuleDelete(ctx, st.Stored.ID, CashflowRulePreviewFilter{PageSize: cashflowPreviewRowsMax})
		if err != nil {
			t.Fatalf("delete preview: %v", err)
		}
		before, _ := cashflowPreviewObserved(t, svc)
		cashflowPreviewCompareSave(t, svc, prev, func() error {
			return svc.DeleteCashflowRule(ctx, st.Stored.ID, st.Stored.Revision)
		})
		after, _ := cashflowPreviewObserved(t, svc)
		cashflowPreviewCheckDeleteSplit(t, prev, st.Stored.ID, before, after)
		deletes++
		if prev.Changed > 0 {
			deleteChanges++
		}
	}
	return edits, editChanges, deletes, deleteChanges
}

// cashflowPreviewCheckDeleteSplit checks the delete split against the observed rows: every row the rule decided
// goes back to no rule or to a rule that still decides it.
func cashflowPreviewCheckDeleteSplit(t *testing.T, prev models.CashflowRulePreview, id string, before, after []cashflowClassified) {
	t.Helper()
	afterByID := map[string]cashflowClassified{}
	for _, r := range after {
		afterByID[r.Input.Row.ID] = r
	}
	decided, original, older := 0, 0, 0
	for _, r := range before {
		if r.Result.RuleID != id {
			continue
		}
		decided++
		if afterByID[r.Input.Row.ID].Result.RuleID == "" {
			original++
		} else {
			older++
		}
	}
	if prev.Matches != decided || prev.Delete == nil || prev.Delete.ToOriginal != original || prev.Delete.ToOlderRule != older {
		t.Fatalf("delete preview matches=%d split=%+v, observed decided=%d original=%d older=%d", prev.Matches, prev.Delete, decided, original, older)
	}
}

// cashflowPreviewCheckOverlap checks a create or edit preview's overlap against the saved state: the rule with
// id (the newest stored rule when id is empty) and the valid rules around it, as the saved rows classify.
func cashflowPreviewCheckOverlap(t *testing.T, svc *Service, prev models.CashflowRulePreview, id string) {
	t.Helper()
	data, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if id == "" {
		id = data.StoredRules[0].Stored.ID
	}
	k := slices.IndexFunc(data.Rules, func(r db.ResolvedCashflowRule) bool { return r.Rule.ID == id })
	if k < 0 {
		t.Fatalf("saved rule %s is not a valid stored rule", id)
	}
	reach := data.Rules[k]
	older, newer := data.Rules[k+1:], data.Rules[:k]
	classified := data.classifyAll()
	var want models.CashflowRulePreviewOverlap
	olderWinners, newerWinners := map[string]bool{}, map[string]bool{}
	for i, in := range data.Inputs {
		if !cashflowPreviewMatches(in, reach) {
			continue
		}
		switch rid := classified[i].Result.RuleID; {
		case rid == id:
			hit := false
			for _, r := range older {
				if cashflowPreviewMatches(in, r) {
					olderWinners[r.Rule.ID], hit = true, true
				}
			}
			if hit {
				want.AlsoMatchedOlderRows++
			}
		case slices.ContainsFunc(newer, func(r db.ResolvedCashflowRule) bool { return r.Rule.ID == rid }):
			want.NewerRows++
			newerWinners[rid] = true
		}
	}
	want.AlsoMatchedOlderRules, want.NewerRules = len(olderWinners), len(newerWinners)
	if prev.Overlap == nil || *prev.Overlap != want {
		t.Fatalf("overlap preview = %+v, saved state gives %+v", prev.Overlap, want)
	}
}

// cashflowPreviewRandomRule returns a random stored rule, valid or skipped.
func cashflowPreviewRandomRule(t *testing.T, svc *Service, rng *rand.Rand) db.CashflowRuleStatus {
	t.Helper()
	data, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(data.StoredRules) == 0 {
		t.Fatal("no stored rules to pick")
	}
	return data.StoredRules[rng.Intn(len(data.StoredRules))]
}

// cashflowPreviewRandomFixture builds a bank and a card with random rows and edits, one stored rule that the
// category check skips, and one valid stored rule. The stored rule that is skipped is the one a new category revives.
func cashflowPreviewRandomFixture(t *testing.T, rng *rand.Rand) (*Service, string, string, []string) {
	t.Helper()
	ctx := context.Background()
	svc := cashflowLoadService(t, []string{cashflowWriteItem}, []string{cashflowWriteMarker})
	svc.now = func() time.Time { return cashflowWriteToday }
	cashflowLoadAccount(t, svc, cashflowWriteBankID, cashflowWriteItem, accountTypeBank, "", nil, nil)
	cashflowLoadAccount(t, svc, "fake-rnd-card", cashflowWriteItem, accountTypeCredit, "", nil, nil)
	spendCat := cashflowWriteClassID(t, svc, classSpending)
	incomeCat := cashflowWriteClassID(t, svc, classIncome)
	spendName := cashflowWriteSpendingName(t, svc)
	var incomeName string
	if err := svc.DB.QueryRowContext(ctx, cashflowPreviewKindSQL, kindIncome).Scan(&incomeName); err != nil {
		t.Fatalf("income name: %v", err)
	}
	words := []string{"alpha", "beta", "gamma", "delta"}
	var ids []string
	for i := range 14 {
		id := fmt.Sprintf("fake-rnd-%02d", i)
		ids = append(ids, id)
		acct, acctType, txType := cashflowWriteBankID, accountTypeBank, txTypeDebit
		if rng.Intn(3) == 0 {
			acct, acctType = "fake-rnd-card", accountTypeCredit
		}
		if rng.Intn(3) == 0 {
			txType = txTypeCredit
		}
		amount := float64(10 + rng.Intn(90))
		if (acctType == accountTypeBank) == (txType == txTypeDebit) {
			amount = -amount
		}
		cat := spendCat
		if txType == txTypeCredit && acctType == accountTypeBank {
			cat = incomeCat
		}
		status := txStatusPosted
		date := fmt.Sprintf("2026-12-%02d", 1+rng.Intn(20))
		if rng.Intn(4) == 0 {
			status, date = txStatusPending, fmt.Sprintf("2026-12-%02d", 20+rng.Intn(11))
		}
		cashflowLoadTx(t, svc, testfixture.Row{ID: id, AccountID: acct, Date: date,
			Description: testfixture.Description(words[rng.Intn(len(words))] + " " + words[rng.Intn(len(words))]),
			Amount:      amount, Type: txType, Status: status, PluggyCategoryID: cat}, "")
		override := ""
		switch rng.Intn(5) {
		case 0:
			override = spendName
		case 1:
			override = incomeName
		case 2:
			// An orphan: it names the category the draft may create, which does not exist yet.
			override = cashflowPreviewGhost
		}
		var month any
		if rng.Intn(4) == 0 {
			month = rng.Intn(3) - 1
		}
		if override != "" || month != nil {
			if _, err := svc.DB.ExecContext(ctx,
				`INSERT INTO transaction_overrides(transaction_id, category, updated_at, month_offset) VALUES(?, ?, ?, ?)`,
				id, override, cashflowWriteStamp, month); err != nil {
				t.Fatalf("seed override: %v", err)
			}
		}
	}
	if err := cashflowPreviewStoreGhostRule(svc, testfixture.Description("alpha")); err != nil {
		t.Fatalf("seed skipped rule: %v", err)
	}
	if _, err := svc.CreateCashflowRule(ctx, cashflowRuleParse(t, cashflowRuleBody(t, map[string]any{
		"match": testfixture.Description("beta"), "account_type": "BANK", "result": map[string]any{"category": spendName},
	}))); err != nil {
		t.Fatalf("seed valid rule: %v", err)
	}
	return svc, spendName, incomeName, ids
}

// cashflowPreviewRandomDraft is a draft in the form the page sends. Some are refused on purpose.
func cashflowPreviewRandomDraft(rng *rand.Rand, spendName, incomeName string, ids []string) map[string]any {
	words := []string{"alpha", "beta", "gamma", "delta"}
	fields := map[string]any{
		"match":        testfixture.Description(words[rng.Intn(len(words))]),
		"account_type": []string{"BANK", "CREDIT"}[rng.Intn(2)],
	}
	switch rng.Intn(3) {
	case 1:
		fields["direction"] = []string{"debit", "credit"}[rng.Intn(2)]
	}
	switch rng.Intn(7) {
	case 0:
		fields["result"] = map[string]any{"category": spendName}
	case 1:
		fields["result"] = map[string]any{"category": incomeName}
	case 2:
		fields["result"] = map[string]any{"class": "card_payment", "move_type": "card_payment"}
	case 3:
		fields["result"] = map[string]any{"class": "same_person_transfer", "move_type": "own_transfer"}
	case 4:
		fields["result"] = map[string]any{"class": "investment_move", "move_type": "investment"}
	default:
		fields["result"] = map[string]any{}
	}
	switch rng.Intn(4) {
	case 0:
		fields["new_category"] = cashflowPreviewGhost
	case 1:
		fields["new_category"] = fmt.Sprintf("FAKE RANDOM %d", rng.Intn(1000))
	}
	if rng.Intn(2) == 0 {
		fields["transaction_id"] = ids[rng.Intn(len(ids))]
		if rng.Intn(2) == 0 {
			fields["month_offset"] = rng.Intn(3) - 1
		}
	}
	return fields
}

// TestPreviewCashflowRuleUndecidedRowIsReported: a row the draft's text does not reach is reported, not refused.
func TestPreviewCashflowRuleUndecidedRowIsReported(t *testing.T) {
	svc, _, _ := cashflowPreviewSetup(t)
	draft := cashflowRuleParse(t, cashflowRuleBody(t, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK",
		"result": map[string]any{"class": "card_payment"}, "transaction_id": cashflowWriteExchange,
	}))
	preview, err := svc.PreviewCashflowRule(context.Background(), draft, CashflowRulePreviewFilter{})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if preview.TransactionDecided == nil || *preview.TransactionDecided {
		t.Fatalf("transaction_decided = %v, want false", preview.TransactionDecided)
	}
	if _, err := svc.CreateCashflowRule(context.Background(), draft); !errors.Is(err, errRuleNotDecided) {
		t.Fatalf("create err = %v, want errRuleNotDecided", err)
	}
}

// TestPreviewCashflowRulePagesMatchingRows: matching rows are listed newest first and paged.
func TestPreviewCashflowRulePagesMatchingRows(t *testing.T) {
	svc, spendName, _ := cashflowPreviewSetup(t)
	draft := cashflowRuleParse(t, cashflowRuleBody(t, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"category": spendName},
	}))
	page1, err := svc.PreviewCashflowRule(context.Background(), draft, CashflowRulePreviewFilter{Page: 1, PageSize: 2})
	if err != nil {
		t.Fatalf("page 1: %v", err)
	}
	page2, err := svc.PreviewCashflowRule(context.Background(), draft, CashflowRulePreviewFilter{Page: 2, PageSize: 2})
	if err != nil {
		t.Fatalf("page 2: %v", err)
	}
	if page1.Rows.Total != page1.Matches || len(page1.Rows.Items) != 2 || len(page2.Rows.Items) != page1.Matches-2 {
		t.Fatalf("paging: total=%d items=%d/%d matches=%d", page1.Rows.Total, len(page1.Rows.Items), len(page2.Rows.Items), page1.Matches)
	}
	if page1.Rows.Items[0].Date < page1.Rows.Items[1].Date {
		t.Fatal("rows are not newest first")
	}
}

// TestPreviewCashflowRuleUsesClearedEdit: the named row's manual edit is cleared in the draft state, so the row
// is not reported as kept and the rule decides it. Without the clear, this test fails.
func TestPreviewCashflowRuleUsesClearedEdit(t *testing.T) {
	svc, _, _ := cashflowPreviewSetup(t)
	draft := cashflowRuleParse(t, cashflowRuleBody(t, map[string]any{
		"match": testfixture.Description("spend"), "account_type": "BANK", "result": map[string]any{"class": "card_payment"},
		"transaction_id": cashflowWriteSpendID,
	}))
	preview, err := svc.PreviewCashflowRule(context.Background(), draft, CashflowRulePreviewFilter{})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if preview.TransactionDecided == nil || !*preview.TransactionDecided {
		t.Fatalf("transaction_decided = %v, want true: the cleared edit must let the draft decide the row", preview.TransactionDecided)
	}
	if preview.KeepManualEdit != 2 {
		t.Fatalf("keep_manual_edit = %d, want 2 (the named row's edit is cleared, not kept)", preview.KeepManualEdit)
	}
}

// Two moves in the same bucket differ only by sub; the outcome must carry it so the form can tell them apart.
func TestCashflowPreviewOutcomeCarriesSub(t *testing.T) {
	tests := []struct {
		name   string
		result cashflowResult
		want   models.CashflowRulePreviewOutcome
	}{
		{
			name:   "own transfer",
			result: cashflowResult{Bucket: bucketMove, Sub: "own_transfer", EffectiveMonth: "2026-03"},
			want:   models.CashflowRulePreviewOutcome{Bucket: string(bucketMove), Sub: "own_transfer", Month: "2026-03"},
		},
		{
			name:   "investment",
			result: cashflowResult{Bucket: bucketMove, Sub: "investment_in", Category: "", EffectiveMonth: "2026-03"},
			want:   models.CashflowRulePreviewOutcome{Bucket: string(bucketMove), Sub: "investment_in", Month: "2026-03"},
		},
		{
			name:   "spending keeps its category and no sub",
			result: cashflowResult{Bucket: bucketSpending, Category: "Fake Groceries", EffectiveMonth: "2026-04"},
			want:   models.CashflowRulePreviewOutcome{Bucket: string(bucketSpending), Category: "Fake Groceries", Month: "2026-04"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := cashflowPreviewOutcome(tt.result); got != tt.want {
				t.Fatalf("outcome = %+v, want %+v", got, tt.want)
			}
		})
	}
}
