package services

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"unicode"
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
	cashflowBlockShortID  = "tx-block-short"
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
		{testfixture.Row{ID: cashflowBlockShortID, AccountID: cashflowWriteBankID, Date: "2026-12-06", Amount: -5, Type: txTypeDebit, Status: txStatusPosted, PluggyCategoryID: spendCat}, ""},
	}
	for _, r := range rows {
		cashflowLoadTx(t, svc, r.row, r.source)
	}
	return svc, spendName
}

// cashflowBlockDesc is each fixture row's stored description: a typed text that matches the row.
var cashflowBlockDesc = map[string]string{
	cashflowBlockSalaryID: testfixture.Description("salary deposit"),
	cashflowBlockRSUID:    testfixture.Description("rsu vest"),
	cashflowBlockOtherID:  testfixture.Description("marketplace payout"),
	cashflowBlockProvider: testfixture.Description("provider withdrawal"),
	cashflowBlockOwnID:    testfixture.Description("own move"),
	cashflowBlockOwnSrcID: testfixture.Description("own account wire"),
	cashflowBlockCardRow:  testfixture.Description("card shop"),
	cashflowBlockPlainID:  testfixture.Description("corner shop"),
}

func TestCashflowRuleBlockReasonsPreviewAndSave(t *testing.T) {
	svc, spendName := cashflowBlockSetup(t)
	spend := map[string]any{"category": spendName}
	cardMove := map[string]any{"class": config.ClassCardPayment, "move_type": string(config.MoveCardPayment)}
	cases := []struct {
		name        string
		row         string
		accountType string
		withText    bool
		result      map[string]any
		want        string
	}{
		{"salary", cashflowBlockSalaryID, "BANK", true, spend, cashflowBlockIncomeSource},
		{"rsu", cashflowBlockRSUID, "BANK", true, spend, cashflowBlockIncomeSource},
		{"other income", cashflowBlockOtherID, "BANK", true, spend, cashflowBlockIncomeSource},
		{"provider W", cashflowBlockProvider, "BANK", true, spend, cashflowBlockIncomeSource},
		{"own flag", cashflowBlockOwnID, "BANK", true, spend, cashflowBlockOwnAccount},
		{"own source", cashflowBlockOwnSrcID, "BANK", true, spend, cashflowBlockOwnAccount},
		{"card purchase given a move", cashflowBlockCardRow, "CREDIT", true, cardMove, cashflowBlockCardPurchase},
		{"no result", cashflowBlockPlainID, "BANK", true, map[string]any{}, cashflowBlockNoResult},
		{"no text and no result", cashflowBlockPlainID, "BANK", false, map[string]any{}, cashflowBlockNoResult},
		{"no text, salary row", cashflowBlockSalaryID, "BANK", false, spend, cashflowBlockIncomeSource},
		{"short row with text", cashflowBlockShortID, "BANK", true, spend, cashflowBlockShortText},
		{"short row without text", cashflowBlockShortID, "BANK", false, spend, cashflowBlockShortText},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fields := map[string]any{"account_type": tc.accountType, "result": tc.result, "transaction_id": tc.row}
			if tc.withText {
				fields["match"] = cashflowBlockDesc[tc.row]
			}
			if tc.row == cashflowBlockShortID && tc.withText {
				fields["match"] = testfixture.Description("corner")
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
			if tc.row == cashflowBlockShortID && prev.SuggestedMatch != nil {
				t.Fatalf("short row got suggestion %q", *prev.SuggestedMatch)
			}
			// A draft that resolves is still compared, so its matching rows are counted.
			if tc.withText && tc.want != cashflowBlockNoResult && tc.want != cashflowBlockCardPurchase && prev.Matches == 0 {
				t.Fatalf("refused draft with text reported no matches: %+v", prev)
			}

			before := cashflowRuleState(t, svc)
			count := cashflowBlockRules(t, svc)
			if _, err := svc.CreateCashflowRule(context.Background(), req.Draft); !errors.Is(err, errRuleNotDecided) {
				t.Fatalf("forced save: err = %v, want errRuleNotDecided", err)
			}
			if got := cashflowBlockRules(t, svc); got != count || cashflowRuleState(t, svc) != before {
				t.Fatalf("refused save wrote: rules %d -> %d", count, got)
			}
		})
	}
}

// TestCashflowRuleBlockTypedShortTextIsInvalid checks that a typed text under 3 characters on a normal row is the
// ordinary invalid rule, not a reason, in both the preview and the save.
func TestCashflowRuleBlockTypedShortTextIsInvalid(t *testing.T) {
	svc, spendName := cashflowBlockSetup(t)
	req, err := ParseCashflowRulePreviewBody(cashflowRuleBody(t, map[string]any{
		"match": "ab", "account_type": "BANK", "transaction_id": cashflowBlockPlainID,
		"result": map[string]any{"category": spendName},
	}))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if _, err := cashflowPreviewRun(t, svc, req.Draft); !errors.Is(err, errRuleInvalid) {
		t.Fatalf("preview err = %v, want errRuleInvalid", err)
	}
	if _, err := svc.CreateCashflowRule(context.Background(), req.Draft); !errors.Is(err, errRuleInvalid) {
		t.Fatalf("save err = %v, want errRuleInvalid", err)
	}
}

// TestCashflowRuleBlockShapeChecksBeforeNoText checks that an account type or direction a rule cannot have is
// refused with the invalid rule text before the no-text answer, in the preview and the save.
func TestCashflowRuleBlockShapeChecksBeforeNoText(t *testing.T) {
	svc, spendName := cashflowBlockSetup(t)
	cases := []map[string]any{
		{"account_type": "CASH", "transaction_id": cashflowBlockPlainID, "result": map[string]any{"category": spendName}},
		{"account_type": "BANK", "direction": "up", "transaction_id": cashflowBlockSalaryID, "result": map[string]any{"category": spendName}},
	}
	for _, fields := range cases {
		req, err := ParseCashflowRulePreviewBody(cashflowRuleBody(t, fields))
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		if _, err := cashflowPreviewRun(t, svc, req.Draft); !errors.Is(err, errRuleInvalid) {
			t.Fatalf("preview %v: err = %v, want errRuleInvalid", fields, err)
		}
		if _, err := svc.CreateCashflowRule(context.Background(), req.Draft); !errors.Is(err, errRuleInvalid) {
			t.Fatalf("save %v: err = %v, want errRuleInvalid", fields, err)
		}
	}
}

// TestCashflowRuleBlockCardSpendingClassSaves checks that a card purchase may take a spending class with a
// spending category, as it could before the reason check.
func TestCashflowRuleBlockCardSpendingClassSaves(t *testing.T) {
	svc, spendName := cashflowBlockSetup(t)
	req, err := ParseCashflowRulePreviewBody(cashflowRuleBody(t, map[string]any{
		"match": cashflowBlockDesc[cashflowBlockCardRow], "account_type": "CREDIT", "transaction_id": cashflowBlockCardRow,
		"result": map[string]any{"class": classSpending, "category": spendName},
	}))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	prev, err := cashflowPreviewRun(t, svc, req.Draft)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if prev.TransactionReason != nil {
		t.Fatalf("reason = %q, want none", *prev.TransactionReason)
	}
	if _, err := svc.CreateCashflowRule(context.Background(), req.Draft); err != nil {
		t.Fatalf("save: %v", err)
	}
}

func TestCashflowRuleBlockShortRowGetsNoSuggestion(t *testing.T) {
	svc, _ := cashflowBlockSetup(t)
	req, err := ParseCashflowRulePreviewBody(cashflowRuleBody(t, map[string]any{
		"account_type": "BANK", "transaction_id": cashflowBlockShortID, "result": map[string]any{"category": "FAKE NOT USED"},
	}))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	prev, err := cashflowPreviewRun(t, svc, req.Draft)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if prev.TransactionReason == nil || *prev.TransactionReason != cashflowBlockShortText || prev.SuggestedMatch != nil {
		t.Fatalf("reason = %v suggestion = %v, want the short reason and no suggestion", prev.TransactionReason, prev.SuggestedMatch)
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
			name: "installment count is kept when two characters would remain",
			row:  "AB 3/10",
			rows: []cashflowInput{bank("AB 3/10", txTypeDebit)},
			want: "AB 3/10",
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
		{
			name: "lone star separates tokens",
			row:  "Ab1*Shop*Item 3/10",
			rows: []cashflowInput{bank("Ab1*Shop*Item 3/10", txTypeDebit)},
			want: "Shop*Item",
		},
		{
			name: "star touching a space keeps the piece's star",
			row:  "Shop* Item 3/10",
			rows: []cashflowInput{bank("Shop* Item 3/10", txTypeDebit)},
			want: "Shop* Item",
		},
		{
			name: "star between spaces keeps the piece's star",
			row:  "Shop * Item 3/10",
			rows: []cashflowInput{bank("Shop * Item 3/10", txTypeDebit)},
			want: "Shop * Item",
		},
		{
			name: "leading star is not part of the piece",
			row:  "*Shop* 3/10",
			rows: []cashflowInput{bank("*Shop* 3/10", txTypeDebit)},
			want: "Shop",
		},
		{
			name: "digit in the name falls back without the count",
			row:  "Shop24 3/10",
			rows: []cashflowInput{bank("Shop24 3/10", txTypeDebit)},
			want: "Shop24",
		},
		{
			name: "non-breaking space before the count falls back without it",
			row:  "Shop24\u00a03/10",
			rows: []cashflowInput{bank("Shop24\u00a03/10", txTypeDebit)},
			want: "Shop24",
		},
		{
			name: "non-breaking space separates pieces",
			row:  "Shop\u00a0Item 3/10",
			rows: []cashflowInput{bank("Shop\u00a0Item 3/10", txTypeDebit)},
			want: "Shop\u00a0Item",
		},
		{
			name: "masked run with a star-separated piece takes the first of equal pieces",
			row:  "Shop ***.***.***-** Item",
			rows: []cashflowInput{bank("Shop ***.***.***-** Item", txTypeDebit)},
			want: "Shop",
		},
		{
			name: "masked run takes the piece that matches fewer rows",
			row:  "Shop ***.***.***-** Item",
			rows: []cashflowInput{
				bank("Shop ***.***.***-** Item", txTypeDebit),
				bank("SHOP OUTRO", txTypeDebit),
				bank("SHOP MAIS", txTypeDebit),
			},
			want: "Item",
		},
		{
			name: "two stars make a masked run and split the pieces",
			row:  "COMPRA**LOJA ALFA BETA 3/10",
			rows: []cashflowInput{bank("COMPRA**LOJA ALFA BETA 3/10", txTypeDebit)},
			want: "ALFA BETA",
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

// TestCashflowSuggestMatchInstallments checks that every installment of a made-up purchase gets the same text,
// with no installment count, and that the text matches all of them.
func TestCashflowSuggestMatchInstallments(t *testing.T) {
	cases := []struct {
		name  string
		shape string
		want  string
	}{
		{name: "no star", shape: "LOJA ALFA %d/10", want: "LOJA ALFA"},
		{name: "lone star", shape: "LOJA*ALFA %d/10", want: "LOJA*ALFA"},
		{name: "star next to a space", shape: "LOJA* ALFA %d/10", want: "LOJA* ALFA"},
		{name: "digit in the first part", shape: "LOJA2 ALFA %d/10", want: "ALFA"},
		{name: "digit in the last part", shape: "LOJA ALFA2 %d/10", want: "LOJA"},
		{name: "digit and masked run", shape: "LOJA2*ALFA ***.***-** %d/10", want: "ALFA"},
		{name: "digit in the name, no star", shape: "SHOP24 %d/10", want: "SHOP24"},
	}
	installment := regexp.MustCompile(`\d+/\d+`)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var rows []cashflowInput
			for n := 1; n <= 10; n++ {
				desc := fmt.Sprintf(tc.shape, n)
				rows = append(rows, cashflowInput{AccountType: accountTypeBank, Row: cashflowRow{Description: desc, Type: txTypeDebit}})
			}
			for _, row := range rows {
				got := cashflowSuggestMatch(row, rows)
				if got != tc.want {
					t.Fatalf("suggestion for %q = %q, want %q", row.Row.Description, got, tc.want)
				}
				if installment.MatchString(got) {
					t.Fatalf("suggestion %q keeps an installment count", got)
				}
				for _, other := range rows {
					if !strings.Contains(cashflowFold(other.Row.Description), cashflowFold(got)) {
						t.Fatalf("suggestion %q does not match %q", got, other.Row.Description)
					}
				}
			}
		})
	}
}

// FuzzCashflowSuggestMatch checks the rule for every description: the suggestion is a contiguous piece of the
// trimmed description, it matches the row under folding, and after folding and trimming it has at least 3
// characters whenever the description does. A suggestion that is not the fallback has no digit, no "**", and
// no '*' or whitespace at either end.
func FuzzCashflowSuggestMatch(f *testing.F) {
	for _, seed := range []string{
		"FAKE TX: PIX 12 MARIA", "***.***.***-**", "1234 5678", "JOSÉ 12 ANA", "AB", "  ",
		"Ab1*Shop*Item 3/10", "Shop* Item 3/10", "Shop * Item 3/10", "*Shop* 3/10", "Shop24\u00a03/10",
		"Shop ***.***.***-** Item", "LOJA*ALFA 1/10", "Shop\u00a0Item", "AB 3/10",
	} {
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
		if cashflowFoldedRunes(desc) >= cashflowRuleMinRunes && cashflowFoldedRunes(got) < cashflowRuleMinRunes {
			t.Fatalf("suggestion %q has under %d characters for %q", got, cashflowRuleMinRunes, desc)
		}
		if len(cashflowSuggestPieces(trimmed)) == 0 {
			return
		}
		first, _ := utf8.DecodeRuneInString(got)
		last, _ := utf8.DecodeLastRuneInString(got)
		if strings.IndexFunc(got, unicode.IsDigit) >= 0 || strings.Contains(got, "**") ||
			first == '*' || last == '*' || unicode.IsSpace(first) || unicode.IsSpace(last) {
			t.Fatalf("piece %q has a digit, a masked run or a separator at its end, for %q", got, desc)
		}
	})
}
