package services

import (
	"context"
	"errors"
	"slices"
	"testing"

	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/piimask"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Rows carry the fake description prefix; the category names are fake too.

const (
	cashflowPreviewNewCat   = "FAKE PREVIEW CATEGORY"
	cashflowPreviewFitID    = "fake-prev-fit"
	cashflowPreviewNonFitID = "fake-prev-nonfit"
	cashflowPreviewPlainID  = "fake-prev-plain"
	cashflowPreviewKindSQL  = `SELECT name FROM cashflow_category_kinds WHERE kind = ? ORDER BY name LIMIT 1`
)

// cashflowPreviewSetup is the write fixture with a reviewed manual edit on the spending row, plus three more
// bank debits with the same text: a category edit that fits the spending result, one that does not (an
// income category), and a row with no edit that a rule changes.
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
	for id, cat := range map[string]string{cashflowPreviewFitID: spendName, cashflowPreviewNonFitID: incomeName} {
		if _, err := svc.DB.ExecContext(context.Background(),
			`INSERT INTO transaction_overrides(transaction_id, category, updated_at) VALUES(?, ?, ?)`,
			id, cat, cashflowWriteStamp); err != nil {
			t.Fatalf("seed category edit: %v", err)
		}
	}
	return svc, spendName, incomeName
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

func cashflowPreviewRun(t *testing.T, svc *Service, body map[string]any) models.CashflowRulePreview {
	t.Helper()
	draft := cashflowRuleParse(t, cashflowRuleBody(t, body))
	preview, err := svc.PreviewCashflowRule(context.Background(), draft, CashflowRulePreviewFilter{})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	return preview
}

// TestPreviewCashflowRuleMatchesSavedDifference saves each draft after a preview and checks the preview's
// numbers against what the save changed. The database must be identical after the preview.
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
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, spendName, _ := cashflowPreviewSetup(t)
			fields := tc.fields(spendName, cashflowPreviewNewCat)
			draft := cashflowRuleParse(t, cashflowRuleBody(t, fields))

			stateBefore := cashflowRuleState(t, svc)
			preview, err := svc.PreviewCashflowRule(context.Background(), draft, CashflowRulePreviewFilter{})
			if err != nil {
				t.Fatalf("preview: %v", err)
			}
			if stateAfter := cashflowRuleState(t, svc); stateAfter != stateBefore {
				t.Fatalf("preview wrote to the database")
			}
			if preview.Matches != tc.wantMatches || preview.KeepManualEdit != tc.wantKeep {
				t.Fatalf("matches=%d keep=%d, want %d and %d", preview.Matches, preview.KeepManualEdit, tc.wantMatches, tc.wantKeep)
			}
			if tc.wantDecided != nil && *preview.TransactionDecided != *tc.wantDecided {
				t.Fatalf("transaction_decided = %v", *preview.TransactionDecided)
			}

			before, beforeMonths := cashflowPreviewObserved(t, svc)
			if _, err := svc.CreateCashflowRule(context.Background(), draft); err != nil {
				t.Fatalf("create: %v", err)
			}
			after, afterMonths := cashflowPreviewObserved(t, svc)
			changed, months := cashflowPreviewDiff(before, after)

			if preview.Changed != changed {
				t.Fatalf("preview changed=%d, saved changed=%d", preview.Changed, changed)
			}
			if tc.wantDecided != nil && changed == 0 {
				t.Fatal("the save changed no row, so the comparison proves nothing")
			}
			if preview.ChangedMonths != len(months) || len(preview.Months) != len(months) {
				t.Fatalf("preview months=%d, saved months=%v", preview.ChangedMonths, months)
			}
			for i, m := range preview.Months {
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
		})
	}
}

func boolPtr(b bool) *bool { return &b }

// TestPreviewCashflowRuleRefusesInvalidDrafts checks each refusal names the same error create gives.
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
		})
	}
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
