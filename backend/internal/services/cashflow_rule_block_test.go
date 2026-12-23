package services

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Rows carry the fake description prefix; the needles are fake text.

const (
	cashflowBlockCardID   = "write-card"
	cashflowBlockSalaryID = "tx-block-salary"
	cashflowBlockRSUID    = "tx-block-rsu"
	cashflowBlockOtherID  = "tx-block-other"
	cashflowBlockProvider = "tx-block-provider"
	cashflowBlockOwnID    = "tx-block-own"
	cashflowBlockOwnSrcID = "tx-block-own-source"
	cashflowBlockCardRow  = "tx-block-card"
	cashflowBlockPlainID  = "tx-block-plain"
	cashflowBlockCountSQL = `SELECT COUNT(*) FROM cashflow_rules`
)

// cashflowBlockSetup adds one row per reason, and a plain bank debit that takes any rule.
func cashflowBlockSetup(t *testing.T) (*Service, string) {
	t.Helper()
	svc, spendName := cashflowWriteSetup(t)
	cashflowLoadAccount(t, svc, cashflowBlockCardID, cashflowWriteItem, accountTypeCredit, "", nil, nil)
	spendCat := cashflowWriteClassID(t, svc, classSpending)
	rows := []struct {
		row    testfixture.Row
		source string
	}{
		{testfixture.Row{ID: cashflowBlockSalaryID, AccountID: cashflowWriteBankID, Date: "2026-12-06", Description: testfixture.Description("salary deposit"), Amount: 900, Type: txTypeCredit, Status: txStatusPosted, PluggyCategoryID: spendCat}, sourceSalary},
		{testfixture.Row{ID: cashflowBlockRSUID, AccountID: cashflowWriteBankID, Date: "2026-12-06", Description: testfixture.Description("rsu vest"), Amount: 300, Type: txTypeCredit, Status: txStatusPosted, PluggyCategoryID: spendCat}, sourceRSU},
		{testfixture.Row{ID: cashflowBlockOtherID, AccountID: cashflowWriteBankID, Date: "2026-12-06", Description: testfixture.Description("marketplace payout"), Amount: 80, Type: txTypeCredit, Status: txStatusPosted, PluggyCategoryID: spendCat}, sourceOtherIncome},
		{testfixture.Row{ID: cashflowBlockProvider, AccountID: cashflowWriteBankID, Date: "2026-12-06", Description: testfixture.Description("provider withdrawal"), Amount: -70, Type: txTypeDebit, Status: txStatusPosted, PluggyCategoryID: spendCat}, sourceProviderOut},
		{testfixture.Row{ID: cashflowBlockOwnID, AccountID: cashflowWriteBankID, Date: "2026-12-06", Description: testfixture.Description("own move"), Amount: -60, Type: txTypeDebit, Status: txStatusPosted, PluggyCategoryID: spendCat, OwnTransfer: 1}, ""},
		{testfixture.Row{ID: cashflowBlockOwnSrcID, AccountID: cashflowWriteBankID, Date: "2026-12-06", Description: testfixture.Description("own account wire"), Amount: -55, Type: txTypeDebit, Status: txStatusPosted, PluggyCategoryID: spendCat}, sourceOwnConnected},
		{testfixture.Row{ID: cashflowBlockCardRow, AccountID: cashflowBlockCardID, Date: "2026-12-06", Description: testfixture.Description("card shop"), Amount: 45, Type: txTypeDebit, Status: txStatusPosted, PluggyCategoryID: spendCat}, ""},
		{testfixture.Row{ID: cashflowBlockPlainID, AccountID: cashflowWriteBankID, Date: "2026-12-06", Description: testfixture.Description("corner shop"), Amount: -12, Type: txTypeDebit, Status: txStatusPosted, PluggyCategoryID: spendCat}, ""},
	}
	for _, r := range rows {
		cashflowLoadTx(t, svc, r.row, r.source)
	}
	return svc, spendName
}

func TestCashflowRuleBlockReasonsPreviewAndSave(t *testing.T) {
	svc, spendName := cashflowBlockSetup(t)
	match := testfixture.Description("corner")
	spend := map[string]any{"category": spendName}
	cardMove := map[string]any{"class": config.ClassCardPayment, "move_type": string(config.MoveCardPayment)}
	cases := []struct {
		name        string
		row         string
		accountType string
		match       string
		result      map[string]any
		want        string
	}{
		{"salary", cashflowBlockSalaryID, "BANK", match, spend, cashflowBlockIncomeSource},
		{"rsu", cashflowBlockRSUID, "BANK", match, spend, cashflowBlockIncomeSource},
		{"other income", cashflowBlockOtherID, "BANK", match, spend, cashflowBlockIncomeSource},
		{"provider W", cashflowBlockProvider, "BANK", match, spend, cashflowBlockIncomeSource},
		{"own flag", cashflowBlockOwnID, "BANK", match, spend, cashflowBlockOwnAccount},
		{"own source", cashflowBlockOwnSrcID, "BANK", match, spend, cashflowBlockOwnAccount},
		{"card purchase given a move", cashflowBlockCardRow, "CREDIT", match, cardMove, cashflowBlockCardPurchase},
		{"no result", cashflowBlockPlainID, "BANK", match, map[string]any{}, cashflowBlockNoResult},
		{"short text", cashflowBlockPlainID, "BANK", "ab", spend, cashflowBlockShortText},
		{"no text and no result", cashflowBlockPlainID, "BANK", "", map[string]any{}, cashflowBlockNoResult},
		{"no text, salary row", cashflowBlockSalaryID, "BANK", "", spend, cashflowBlockIncomeSource},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fields := map[string]any{"account_type": tc.accountType, "result": tc.result, "transaction_id": tc.row}
			if tc.match != "" {
				fields["match"] = tc.match
			}
			req, err := ParseCashflowRulePreviewBody(cashflowRuleBody(t, fields))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			prev, err := cashflowPreviewRun(t, svc, req.Draft)
			if err != nil {
				t.Fatalf("preview: %v", err)
			}
			if prev.TransactionReason == nil || *prev.TransactionReason != tc.want {
				t.Fatalf("reason = %v, want %q", prev.TransactionReason, tc.want)
			}
			if prev.TransactionDecided == nil || *prev.TransactionDecided || prev.Changed != 0 {
				t.Fatalf("decided = %v changed = %d, want refused with no change", prev.TransactionDecided, prev.Changed)
			}

			before := cashflowRuleState(t, svc)
			count := cashflowBlockRules(t, svc)
			if _, err := svc.CreateCashflowRule(context.Background(), req.Draft); err == nil {
				t.Fatal("forced save was accepted")
			}
			if got := cashflowBlockRules(t, svc); got != count || cashflowRuleState(t, svc) != before {
				t.Fatalf("refused save wrote: rules %d -> %d", count, got)
			}
		})
	}
}

// cashflowBlockRules counts the stored rules, to show a refused save wrote none.
func cashflowBlockRules(t *testing.T, svc *Service) int {
	t.Helper()
	var n int
	if err := svc.DB.QueryRowContext(context.Background(), cashflowBlockCountSQL).Scan(&n); err != nil {
		t.Fatalf("count rules: %v", err)
	}
	return n
}

func TestCashflowRuleBlockSuggestsWithoutTextAndAllowsAFittingRow(t *testing.T) {
	svc, spendName := cashflowBlockSetup(t)
	ctx := context.Background()

	// A plain row with no text gets the suggested text and no reason; no rule is decided until text is typed.
	req, err := ParseCashflowRulePreviewBody(cashflowRuleBody(t, map[string]any{
		"account_type": "BANK", "transaction_id": cashflowBlockPlainID, "result": map[string]any{"category": spendName},
	}))
	if err != nil {
		t.Fatalf("parse without text: %v", err)
	}
	prev, err := svc.PreviewCashflowRule(ctx, req.Draft, CashflowRulePreviewFilter{})
	if err != nil {
		t.Fatalf("preview without text: %v", err)
	}
	// The description has no varying word, so the suggestion is the whole description.
	if prev.SuggestedMatch == nil || *prev.SuggestedMatch != testfixture.Description("corner shop") {
		t.Fatalf("suggested = %v", prev.SuggestedMatch)
	}
	if prev.TransactionReason != nil {
		t.Fatalf("reason = %q, want none", *prev.TransactionReason)
	}

	// The same row with its suggested text takes the rule, and the reason stays empty.
	req, err = ParseCashflowRulePreviewBody(cashflowRuleBody(t, map[string]any{
		"match": *prev.SuggestedMatch, "account_type": "BANK", "transaction_id": cashflowBlockPlainID,
		"result": map[string]any{"category": spendName},
	}))
	if err != nil {
		t.Fatalf("parse with text: %v", err)
	}
	prev, err = cashflowPreviewRun(t, svc, req.Draft)
	if err != nil {
		t.Fatalf("preview with text: %v", err)
	}
	if prev.TransactionReason != nil || prev.TransactionDecided == nil || !*prev.TransactionDecided {
		t.Fatalf("reason = %v decided = %v, want the row to take the rule", prev.TransactionReason, prev.TransactionDecided)
	}
	if prev.SuggestedMatch != nil {
		t.Fatalf("suggested text %q set on a draft with text", *prev.SuggestedMatch)
	}
}

func TestCashflowSuggestMatchCases(t *testing.T) {
	bank := func(desc, typ string) cashflowInput {
		return cashflowInput{AccountType: accountTypeBank, Row: cashflowRow{Description: desc, Type: typ}}
	}
	cases := []struct {
		name string
		row  string
		rows []cashflowInput
		want string
	}{
		{
			name: "shared bank wording is longer but matches more rows",
			row:  "TRANSFERENCIA RECEBIDA PELO PIX 11/12 MARIA SOUZA",
			rows: []cashflowInput{
				bank("TRANSFERENCIA RECEBIDA PELO PIX 11/12 MARIA SOUZA", txTypeCredit),
				bank("TRANSFERENCIA RECEBIDA PELO PIX 03/12 JOAO LIMA", txTypeCredit),
				bank("TRANSFERENCIA RECEBIDA PELO PIX 04/12 ANA PAULA", txTypeCredit),
				bank("TRANSFERENCIA RECEBIDA PELO PIX 05/12 PEDRO ALVES", txTypeCredit),
			},
			want: "MARIA SOUZA",
		},
		{
			name: "equal counts take the longer piece",
			row:  "LOJA ALFA 12 ZETA",
			rows: []cashflowInput{bank("LOJA ALFA 12 ZETA", txTypeDebit)},
			want: "LOJA ALFA",
		},
		{
			name: "equal counts and lengths take the first piece",
			row:  "AAA 12 BBB",
			rows: []cashflowInput{bank("AAA 12 BBB", txTypeDebit)},
			want: "AAA",
		},
		{
			name: "mostly digits leave the short word",
			row:  "0012 3456 789 PAG 0099",
			rows: []cashflowInput{bank("0012 3456 789 PAG 0099", txTypeDebit)},
			want: "PAG",
		},
		{
			name: "all digits fall back to the whole description",
			row:  "1234 5678 90",
			rows: []cashflowInput{bank("1234 5678 90", txTypeDebit)},
			want: "1234 5678 90",
		},
		{
			name: "masked run splits the pieces",
			row:  "COMPRA LOJA ***.***.***-** ALFA",
			rows: []cashflowInput{bank("COMPRA LOJA ***.***.***-** ALFA", txTypeDebit)},
			want: "COMPRA LOJA",
		},
		{
			name: "no piece of three characters falls back to the whole description",
			row:  "AB 12 CD",
			rows: []cashflowInput{bank("AB 12 CD", txTypeDebit)},
			want: "AB 12 CD",
		},
		{
			name: "matching folds accents and the piece keeps its text",
			row:  "COMPRA NOVA 12 JOSÉ 13 ANA",
			rows: []cashflowInput{
				bank("COMPRA NOVA 12 JOSÉ 13 ANA", txTypeDebit),
				bank("COMPRA NOVA 14 JOSE 15 BIA", txTypeDebit),
				bank("COMPRA NOVA 16 BIA", txTypeDebit),
			},
			want: "ANA",
		},
		{
			name: "the other direction is not counted",
			row:  "PIX 12 MARIA SOUZA",
			rows: []cashflowInput{
				bank("PIX 12 MARIA SOUZA", txTypeDebit),
				bank("PIX 13 SOUZA", txTypeCredit),
			},
			want: "MARIA SOUZA",
		},
		{
			name: "surrounding space is trimmed",
			row:  "  PIX 12 MARIA  ",
			rows: []cashflowInput{bank("  PIX 12 MARIA  ", txTypeDebit)},
			want: "MARIA",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			row := tc.rows[0]
			if row.Row.Description != tc.row {
				t.Fatalf("fixture row %q, want %q", row.Row.Description, tc.row)
			}
			if got := cashflowSuggestMatch(row, tc.rows); got != tc.want {
				t.Fatalf("suggestion = %q, want %q", got, tc.want)
			}
		})
	}
}

// FuzzCashflowSuggestMatch checks the rule for every description: the suggestion is a contiguous piece of the
// trimmed description, it matches the row under folding, and it has at least 3 characters whenever the
// description does.
func FuzzCashflowSuggestMatch(f *testing.F) {
	for _, seed := range []string{"FAKE TX: PIX 12 MARIA", "***.***.***-**", "1234 5678", "JOSÉ 12 ANA", "AB", "  "} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, desc string) {
		row := cashflowInput{AccountType: accountTypeBank, Row: cashflowRow{Description: desc, Type: txTypeDebit}}
		got := cashflowSuggestMatch(row, []cashflowInput{row})
		trimmed := strings.TrimSpace(desc)
		if !strings.Contains(trimmed, got) {
			t.Fatalf("suggestion %q is not a substring of %q", got, desc)
		}
		if !strings.Contains(cashflowFold(trimmed), cashflowFold(got)) {
			t.Fatalf("suggestion %q does not match %q under folding", got, desc)
		}
		if utf8.RuneCountInString(trimmed) >= cashflowRuleMinRunes && utf8.RuneCountInString(got) < cashflowRuleMinRunes {
			t.Fatalf("suggestion %q has under %d characters for %q", got, cashflowRuleMinRunes, desc)
		}
	})
}
