package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/piimask"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Rows carry the fake description prefix; the rule texts are fake words.

// cashflowModesSetup stores rules "alpha" (oldest), "delta" (middle) and "gamma" (newest) on four rows.
// Rule texts are plain fake words, so they are substrings of the row descriptions.
func cashflowModesSetup(t *testing.T) (svc *Service, first, second, older, edited, newest string) {
	t.Helper()
	ctx := context.Background()
	svc = cashflowLoadService(t, []string{cashflowWriteItem}, []string{cashflowWriteMarker})
	svc.now = func() time.Time { return cashflowWriteToday }
	cashflowLoadAccount(t, svc, cashflowWriteBankID, cashflowWriteItem, accountTypeBank, "", nil, nil)
	spendCat := cashflowWriteClassID(t, svc, classSpending)
	rows, err := svc.DB.QueryContext(ctx, `SELECT name FROM cashflow_category_kinds WHERE kind = ? ORDER BY name LIMIT 2`, kindSpending)
	if err != nil {
		t.Fatalf("spending names: %v", err)
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatalf("scan name: %v", err)
		}
		names = append(names, n)
	}
	if err := rows.Close(); err != nil || len(names) != 2 {
		t.Fatalf("want two spending names, got %v (%v)", names, err)
	}
	first, second = names[0], names[1]
	for id, text := range map[string]string{"fake-md-a": "alpha gamma", "fake-md-b": "gamma only", "fake-md-c": "alpha only", "fake-md-d": "delta only"} {
		cashflowLoadTx(t, svc, testfixture.Row{ID: id, AccountID: cashflowWriteBankID, Date: "2026-12-08",
			Description: testfixture.Description(text), Amount: -25, Type: txTypeDebit, Status: txStatusPosted,
			PluggyCategoryID: spendCat}, "")
	}
	older = cashflowModesCreate(t, svc, "alpha", first)
	edited = cashflowModesCreate(t, svc, "delta", second)
	newest = cashflowModesCreate(t, svc, "gamma", first)
	return svc, first, second, older, edited, newest
}

// cashflowModesCreate stores a rule on the bank and returns its id.
func cashflowModesCreate(t *testing.T, svc *Service, match, category string) string {
	t.Helper()
	created, err := svc.CreateCashflowRule(context.Background(), cashflowRuleParse(t, cashflowRuleBody(t, map[string]any{
		"match": match, "account_type": "BANK", "result": map[string]any{"category": category},
	})))
	if err != nil {
		t.Fatalf("create %s: %v", match, err)
	}
	return created.Rule.ID
}

// cashflowModesEditDraft parses an edit body for a stored rule, as the endpoint does.
func cashflowModesEditDraft(t *testing.T, id, match, category string) (CashflowRuleDraft, string) {
	t.Helper()
	req, err := ParseCashflowRulePreviewBody(cashflowRuleBody(t, map[string]any{
		"rule_id": id, "match": match, "account_type": "BANK", "result": map[string]any{"category": category},
	}))
	if err != nil {
		t.Fatalf("parse edit: %v", err)
	}
	return req.Draft, req.RuleID
}

func TestPreviewCashflowRuleOverlapCounts(t *testing.T) {
	cases := []struct {
		name string
		// edit is set when the case edits the middle rule; otherwise it creates a new rule.
		edit    bool
		match   string
		want    models.CashflowRulePreviewOverlap
		changed int
	}{
		// The draft is newest, so it wins every row it reaches, and every stored rule is older. Changed counts
		// the rows whose category moves to the second name. "gamma" repeats the newest rule's text, so both its rows overlap.
		{name: "create alpha", match: "alpha", want: models.CashflowRulePreviewOverlap{AlsoMatchedOlderRows: 2}, changed: 2},
		{name: "create gamma", match: "gamma", want: models.CashflowRulePreviewOverlap{AlsoMatchedOlderRows: 2}, changed: 2},
		// The edited rule keeps its place. Under "alpha", the newest rule wins "alpha gamma" and the edited rule wins "alpha only".
		{name: "edit to alpha", edit: true, match: "alpha", want: models.CashflowRulePreviewOverlap{AlsoMatchedOlderRows: 1, NewerRules: 1, NewerRows: 1}, changed: 2},
		// Under "gamma", the newest rule wins both rows the edited rule reaches, so neither changes.
		{name: "edit to gamma", edit: true, match: "gamma", want: models.CashflowRulePreviewOverlap{NewerRules: 1, NewerRows: 2}, changed: 1},
		{name: "edit same text", edit: true, match: "delta", want: models.CashflowRulePreviewOverlap{}, changed: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, second, _, edited, _ := cashflowModesSetup(t)
			ctx := context.Background()
			filter := CashflowRulePreviewFilter{PageSize: cashflowPreviewRowsMax}
			if tc.edit {
				draft, id := cashflowModesEditDraft(t, edited, tc.match, second)
				prev, err := svc.PreviewCashflowRuleEdit(ctx, id, draft, filter)
				if err != nil {
					t.Fatalf("preview edit: %v", err)
				}
				if prev.Overlap == nil || *prev.Overlap != tc.want || prev.Changed != tc.changed {
					t.Fatalf("overlap=%+v changed=%d, want %+v and %d", prev.Overlap, prev.Changed, tc.want, tc.changed)
				}
				cashflowPreviewCompareSave(t, svc, prev, func() error {
					_, err := svc.UpdateCashflowRule(ctx, edited, CashflowRuleEdit{Draft: draft, Revision: 1})
					return err
				})
				return
			}
			draft := cashflowRuleParse(t, cashflowRuleBody(t, map[string]any{
				"match": tc.match, "account_type": "BANK", "result": map[string]any{"category": second},
			}))
			prev, err := svc.PreviewCashflowRule(ctx, draft, filter)
			if err != nil {
				t.Fatalf("preview create: %v", err)
			}
			if prev.Overlap == nil || *prev.Overlap != tc.want || prev.Changed != tc.changed {
				t.Fatalf("overlap=%+v changed=%d, want %+v and %d", prev.Overlap, prev.Changed, tc.want, tc.changed)
			}
			cashflowPreviewSaveAndCompare(t, svc, draft, prev)
		})
	}
}

// TestPreviewCashflowRuleDeleteSplit: deleting a rule sends each row it decides to an older matching rule or to no rule.
func TestPreviewCashflowRuleDeleteSplit(t *testing.T) {
	cases := []struct {
		name         string
		pick         func(older, edited, newest string) string
		matches      int
		wantOriginal int
		wantOlder    int
	}{
		// The newest rule decides "alpha gamma" (the oldest also matches it) and "gamma only" (nothing else does).
		{"newest", func(_, _, n string) string { return n }, 2, 1, 1},
		// The middle rule decides only "delta only".
		{"middle", func(_, e, _ string) string { return e }, 1, 1, 0},
		// The oldest rule decides only "alpha only"; "alpha gamma" is decided by the newest rule.
		{"oldest", func(o, _, _ string) string { return o }, 1, 1, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, _, older, edited, newest := cashflowModesSetup(t)
			ctx := context.Background()
			id := tc.pick(older, edited, newest)
			before := cashflowRuleState(t, svc)
			prev, err := svc.PreviewCashflowRuleDelete(ctx, id, CashflowRulePreviewFilter{PageSize: cashflowPreviewRowsMax})
			if err != nil {
				t.Fatalf("preview delete: %v", err)
			}
			if cashflowRuleState(t, svc) != before {
				t.Fatal("delete preview wrote to the database")
			}
			if prev.Matches != tc.matches || prev.Delete == nil || prev.Delete.ToOriginal != tc.wantOriginal || prev.Delete.ToOlderRule != tc.wantOlder {
				t.Fatalf("matches=%d delete=%+v, want %d and {%d %d}", prev.Matches, prev.Delete, tc.matches, tc.wantOriginal, tc.wantOlder)
			}
			cashflowPreviewCompareSave(t, svc, prev, func() error { return svc.DeleteCashflowRule(ctx, id, 1) })
		})
	}
}

// TestPreviewCashflowRuleEditAndDeleteRefusals: every refusal names the save's error, and nothing is written.
func TestPreviewCashflowRuleEditAndDeleteRefusals(t *testing.T) {
	svc, first, second, _, edited, _ := cashflowModesSetup(t)
	ctx := context.Background()
	filter := CashflowRulePreviewFilter{}
	masked := "123.456.789-09 " + testfixture.Description("pii")
	if piimask.Description(masked) == masked {
		t.Fatal("fixture is not masked")
	}
	if err := cashflowPreviewStoreGhostRule(svc, testfixture.Description("ghost")); err != nil {
		t.Fatalf("seed skipped rule: %v", err)
	}
	// A stored rule whose text the mask would change: an edit that keeps the text is allowed.
	if err := db.InsertCashflowRule(svc.DB, db.CashflowRule{ID: "fake_pii_rule", Position: 1000, Match: masked,
		AccountType: string(accountTypeBank), Category: first, Revision: 1, CreatedAt: cashflowWriteStamp}); err != nil {
		t.Fatalf("seed masked rule: %v", err)
	}
	draft := func(match, category string) CashflowRuleDraft {
		d, _ := cashflowModesEditDraft(t, edited, match, category)
		return d
	}
	cases := []struct {
		name string
		run  func() error
		want error
	}{
		{"unknown edit", func() error {
			_, err := svc.PreviewCashflowRuleEdit(ctx, "r-0000000000000000", draft("alpha", second), filter)
			return err
		}, ErrCashflowRuleNotFound},
		{"unknown delete", func() error {
			_, err := svc.PreviewCashflowRuleDelete(ctx, "r-0000000000000000", filter)
			return err
		}, ErrCashflowRuleNotFound},
		{"edit a skipped rule", func() error {
			_, err := svc.PreviewCashflowRuleEdit(ctx, cashflowPreviewGhostID, draft("alpha", second), filter)
			return err
		}, errRuleInvalid},
		{"edit with a masked new text", func() error {
			_, err := svc.PreviewCashflowRuleEdit(ctx, edited, draft(masked, second), filter)
			return err
		}, errRuleInvalid},
		{"edit with a taken category", func() error {
			d, id := cashflowModesEditDraft(t, edited, "alpha", second)
			d.NewCategory, d.NewCategorySet = second, true
			_, err := svc.PreviewCashflowRuleEdit(ctx, id, d, filter)
			return err
		}, errRuleCategoryTake},
		{"edit to a category that does not exist", func() error {
			_, err := svc.PreviewCashflowRuleEdit(ctx, edited, draft("alpha", "FAKE NO SUCH"), filter)
			return err
		}, errRuleInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := cashflowRuleState(t, svc)
			if err := tc.run(); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if cashflowRuleState(t, svc) != before {
				t.Fatal("refused preview wrote to the database")
			}
		})
	}
	t.Run("edit keeps a masked stored text", func(t *testing.T) {
		d, _ := cashflowModesEditDraft(t, "fake_pii_rule", "alpha", second)
		d.Match = masked
		prev, err := svc.PreviewCashflowRuleEdit(ctx, "fake_pii_rule", d, filter)
		if err != nil {
			t.Fatalf("preview of an unchanged imported text: %v", err)
		}
		if prev.Overlap == nil {
			t.Fatal("edit preview has no overlap block")
		}
	})
	t.Run("delete a skipped rule changes nothing", func(t *testing.T) {
		prev, err := svc.PreviewCashflowRuleDelete(ctx, cashflowPreviewGhostID, filter)
		if err != nil || prev.Matches != 0 || prev.Changed != 0 || prev.Delete == nil {
			t.Fatalf("delete skipped: prev=%+v err=%v", prev, err)
		}
	})
}

// TestParseCashflowRulePreviewBody covers the three request shapes and the keys each one refuses.
func TestParseCashflowRulePreviewBody(t *testing.T) {
	cases := []struct {
		name       string
		body       string
		wantErr    bool
		wantDelete bool
		wantID     string
	}{
		{"create", `{"match":"fake create","account_type":"BANK","result":{"category":"x"}}`, false, false, ""},
		{"delete", `{"rule_id":"fake-rule"}`, false, true, "fake-rule"},
		{"edit", `{"rule_id":"fake-rule","match":"fake edit","account_type":"BANK","result":{"category":"x"}}`, false, false, "fake-rule"},
		{"empty rule id", `{"rule_id":""}`, true, false, ""},
		{"null rule id", `{"rule_id":null,"match":"fake create","account_type":"BANK","result":{"category":"x"}}`, true, false, ""},
		{"revision is not a preview key", `{"rule_id":"fake-rule","revision":1}`, true, false, ""},
		{"edit with a transaction", `{"rule_id":"fake-rule","match":"fake edit","account_type":"BANK","result":{"category":"x"},"transaction_id":"fake-tx"}`, true, false, ""},
		{"edit with a month", `{"rule_id":"fake-rule","match":"fake edit","account_type":"BANK","result":{"category":"x"},"month_offset":1}`, true, false, ""},
		{"delete with a draft key", `{"rule_id":"fake-rule","account_type":"BANK"}`, true, false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := ParseCashflowRulePreviewBody([]byte(tc.body))
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if err != nil {
				if !errors.Is(err, ErrCashflowRuleInvalid) {
					t.Fatalf("err = %v, want the fixed invalid rule", err)
				}
				return
			}
			if req.Delete != tc.wantDelete || req.RuleID != tc.wantID {
				t.Fatalf("req = %+v", req)
			}
		})
	}
}
