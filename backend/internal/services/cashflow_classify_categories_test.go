package services

import (
	"testing"

	"investments-portfolio-manager/backend/internal/testfixture"
)

func cashflowClassTestInput(accountType, class, description string, amount float64, markers []string) cashflowInput {
	typ := "CREDIT"
	if amount < 0 {
		typ = "DEBIT"
	}
	in := cashflowInput{
		Row: cashflowRow{
			ID:               "cf-row",
			AccountID:        "cf-account",
			Date:             "2026-05-15",
			Description:      description,
			Type:             typ,
			Status:           "POSTED",
			PluggyCategoryID: "cat-class",
			Amount:           amount,
		},
		AccountType: accountType,
		Markers:     markers,
		Today:       "2026-05-20",
	}
	if class != "" {
		in.Classes = map[string]cashflowClassEntry{"cat-class": {Class: class}}
	}
	return in
}

var cashflowClassRuleCases = []struct {
	name        string
	accountType string
	class       string
	description string
	amount      float64
	markers     []string
	wantBucket  cashflowBucket
	wantSub     string
}{
	{name: "card payment debit", accountType: "BANK", class: "card_payment", description: testfixture.Description("pagamento fatura"), amount: -850.00, wantBucket: bucketMove, wantSub: "card_payment"},
	{name: "card payment credit", accountType: "BANK", class: "card_payment", description: testfixture.Description("pagamento fatura"), amount: 850.00, wantBucket: bucketMove, wantSub: "card_payment"},
	{name: "investment tax debit", accountType: "BANK", class: "investment_tax", description: testfixture.Description("imposto renda"), amount: -12.40, wantBucket: bucketMove, wantSub: "investment_tax"},
	{name: "investment tax credit", accountType: "BANK", class: "investment_tax", description: testfixture.Description("imposto renda"), amount: 12.40, wantBucket: bucketMove, wantSub: "investment_tax"},
	{name: "investment income debit", accountType: "BANK", class: "investment_income", description: testfixture.Description("rendimento cdb"), amount: -30.00, wantBucket: bucketInvestmentIncome},
	{name: "investment income credit", accountType: "BANK", class: "investment_income", description: testfixture.Description("rendimento cdb"), amount: 30.00, wantBucket: bucketInvestmentIncome},
	{name: "automatic sweep debit", accountType: "BANK", class: "automatic_sweep", description: testfixture.Description("sweep automatico"), amount: -500.00, wantBucket: bucketMove, wantSub: "automatic_sweep"},
	{name: "automatic sweep credit", accountType: "BANK", class: "automatic_sweep", description: testfixture.Description("sweep automatico"), amount: 500.00, wantBucket: bucketMove, wantSub: "automatic_sweep"},
	{name: "automatic sweep ignores liquidity marker", accountType: "BANK", class: "automatic_sweep", description: testfixture.Description("aplicacao liquidez"), amount: -500.00, markers: []string{"aplicacao liquidez"}, wantBucket: bucketMove, wantSub: "automatic_sweep"},
	{name: "investment move debit, no markers", accountType: "BANK", class: "investment_move", description: testfixture.Description("aplicacao cdb"), amount: -200.00, wantBucket: bucketMove, wantSub: "investment_in"},
	{name: "investment move credit, no markers", accountType: "BANK", class: "investment_move", description: testfixture.Description("resgate cdb"), amount: 200.00, wantBucket: bucketMove, wantSub: "investment_out"},
	{name: "investment move debit, liquidity marker exact", accountType: "BANK", class: "investment_move", description: testfixture.Description("aplicacao liquidez"), amount: -100.00, markers: []string{"aplicacao liquidez"}, wantBucket: bucketMove, wantSub: "liquidity_in"},
	{name: "investment move credit, liquidity marker exact", accountType: "BANK", class: "investment_move", description: testfixture.Description("resgate liquidez"), amount: 100.00, markers: []string{"resgate liquidez"}, wantBucket: bucketMove, wantSub: "liquidity_out"},
	{name: "investment move uppercase description matches marker", accountType: "BANK", class: "investment_move", description: testfixture.Description("APLICACAO LIQUIDEZ"), amount: -100.00, markers: []string{"aplicacao liquidez"}, wantBucket: bucketMove, wantSub: "liquidity_in"},
	{name: "investment move uppercase marker matches description", accountType: "BANK", class: "investment_move", description: testfixture.Description("aplicacao liquidez"), amount: -100.00, markers: []string{"APLICACAO LIQUIDEZ"}, wantBucket: bucketMove, wantSub: "liquidity_in"},
	{name: "investment move fully uppercase accented description matches plain marker", accountType: "BANK", class: "investment_move", description: testfixture.Description("APLICAÇÃO LIQUIDEZ"), amount: -100.00, markers: []string{"aplicacao liquidez"}, wantBucket: bucketMove, wantSub: "liquidity_in"},
	{name: "investment move accented description matches plain marker", accountType: "BANK", class: "investment_move", description: testfixture.Description("Aplicação Liquidez"), amount: -100.00, markers: []string{"aplicacao liquidez"}, wantBucket: bucketMove, wantSub: "liquidity_in"},
	{name: "investment move plain description matches accented marker", accountType: "BANK", class: "investment_move", description: testfixture.Description("aplicacao liquidez"), amount: -100.00, markers: []string{"Aplicação Liquidez"}, wantBucket: bucketMove, wantSub: "liquidity_in"},
	{name: "investment move accented credit matches plain marker", accountType: "BANK", class: "investment_move", description: testfixture.Description("Resgate Liquidez"), amount: 100.00, markers: []string{"resgate liquidez"}, wantBucket: bucketMove, wantSub: "liquidity_out"},
	{name: "investment move decomposed description matches precomposed marker", accountType: "BANK", class: "investment_move", description: testfixture.Description("aplicação liquidez"), amount: -100.00, markers: []string{"aplicação liquidez"}, wantBucket: bucketMove, wantSub: "liquidity_in"},
	{name: "investment move precomposed description matches decomposed marker", accountType: "BANK", class: "investment_move", description: testfixture.Description("aplicação liquidez"), amount: -100.00, markers: []string{"aplicação liquidez"}, wantBucket: bucketMove, wantSub: "liquidity_in"},
	{name: "investment move no markers configured, liquidity text in description", accountType: "BANK", class: "investment_move", description: testfixture.Description("aplicacao liquidez"), amount: -100.00, wantBucket: bucketMove, wantSub: "investment_in"},
	{name: "investment move only empty markers, debit", accountType: "BANK", class: "investment_move", description: testfixture.Description("aplicacao cdb"), amount: -100.00, markers: []string{"", "   "}, wantBucket: bucketMove, wantSub: "investment_in"},
	{name: "investment move only empty markers, credit", accountType: "BANK", class: "investment_move", description: testfixture.Description("resgate cdb"), amount: 100.00, markers: []string{""}, wantBucket: bucketMove, wantSub: "investment_out"},
	{name: "investment move marker does not occur, debit", accountType: "BANK", class: "investment_move", description: testfixture.Description("aplicacao cdb"), amount: -100.00, markers: []string{"resgate liquidez"}, wantBucket: bucketMove, wantSub: "investment_in"},
	{name: "investment move marker does not occur, credit", accountType: "BANK", class: "investment_move", description: testfixture.Description("resgate cdb"), amount: 100.00, markers: []string{"aplicacao liquidez"}, wantBucket: bucketMove, wantSub: "investment_out"},
	{name: "investment move empty marker next to missing marker", accountType: "BANK", class: "investment_move", description: testfixture.Description("aplicacao cdb"), amount: -100.00, markers: []string{"", "resgate liquidez"}, wantBucket: bucketMove, wantSub: "investment_in"},
}

func TestCashflowClassRules(t *testing.T) {
	for _, tc := range cashflowClassRuleCases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyCashflow(cashflowClassTestInput(tc.accountType, tc.class, tc.description, tc.amount, tc.markers))
			if got.Bucket != tc.wantBucket || got.Sub != tc.wantSub {
				t.Fatalf("bucket/sub = %s/%q, want %s/%q", got.Bucket, got.Sub, tc.wantBucket, tc.wantSub)
			}
			if got.Category != "" || got.ReviewReason != "" {
				t.Fatalf("category/reason = %q/%q, want empty", got.Category, got.ReviewReason)
			}
		})
	}
}

func TestCashflowClassIgnoresOwnTransferFlags(t *testing.T) {
	for _, tc := range cashflowClassRuleCases {
		t.Run(tc.name, func(t *testing.T) {
			base := classifyCashflow(cashflowClassTestInput(tc.accountType, tc.class, tc.description, tc.amount, tc.markers))
			in := cashflowClassTestInput(tc.accountType, tc.class, tc.description, tc.amount, tc.markers)
			in.Row.OwnTransfer = true
			in.Row.SourceClass = "own_connected"
			if got := classifyCashflow(in); got != base {
				t.Fatalf("with own-transfer flags = %+v, want %+v", got, base)
			}
		})
	}
}

// Card accounts get no class rule from this change, so these rows must never
// land in the bank-only buckets.
func TestCashflowClassCardAccountsSkipBankRules(t *testing.T) {
	classes := []string{"investment_tax", "automatic_sweep", "investment_income", "investment_move"}
	for _, class := range classes {
		for _, amount := range []float64{-100.00, 100.00} {
			t.Run(class, func(t *testing.T) {
				in := cashflowClassTestInput("CREDIT", class, testfixture.Description("aplicacao liquidez"), amount, []string{"aplicacao liquidez"})
				got := classifyCashflow(in)
				if got.Bucket == bucketMove || got.Bucket == bucketInvestmentIncome {
					t.Fatalf("amount %v: card row got bucket %s sub %q, want neither move nor investment_income", amount, got.Bucket, got.Sub)
				}
			})
		}
	}
}

// Unlisted classes fall through to the fallback, whose result later rules may change;
// this only asserts that none of the labels this change adds is produced.
func TestCashflowClassUnlistedNotLabelled(t *testing.T) {
	for _, class := range []string{"spending", "income", "generic_transfer", "unknown"} {
		for _, amount := range []float64{-40.00, 40.00} {
			t.Run(class, func(t *testing.T) {
				in := cashflowClassTestInput("BANK", class, testfixture.Description("aplicacao liquidez"), amount, []string{"aplicacao liquidez"})
				got := classifyCashflow(in)
				if got.Bucket == bucketInvestmentIncome {
					t.Fatalf("amount %v: got investment_income", amount)
				}
				if got.Bucket == bucketMove {
					switch got.Sub {
					case "card_payment", "investment_tax", "automatic_sweep", "liquidity_in", "liquidity_out", "investment_in", "investment_out":
						t.Fatalf("amount %v: got labelled move sub %q", amount, got.Sub)
					}
				}
			})
		}
	}
}
