package services

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/testfixture"
)

const (
	cashflowMvToday     = "2026-12-21"
	cashflowMvAccountID = "cf-mv-account"
	cashflowMvCardID    = "cf-mv-card"
	cashflowMvCardPay   = "cf-mv-card-payment"
	cashflowMvTaxID     = "cf-mv-tax"
	cashflowMvSweepID   = "cf-mv-sweep"
	cashflowMvInvestID  = "cf-mv-invest"
	cashflowMvSalaryID  = "cf-mv-salary"
	cashflowMvMarker    = "liquidez"
)

var cashflowMvClasses = map[string]cashflowClassEntry{
	cashflowMvCardPay:  {Class: classCardPayment},
	cashflowMvTaxID:    {Class: classInvestmentTax},
	cashflowMvSweepID:  {Class: classAutomaticSweep},
	cashflowMvInvestID: {Class: classInvestmentMove},
	cashflowMvSalaryID: {Class: classIncome, Category: "Salary"},
}

// cashflowMvLines is the fixed order of the moves section.
var cashflowMvLines = []string{
	"card_payments", "own_transfers", "into_liquidity", "out_of_liquidity",
	"into_investments", "investment_taxes", "automatic_sweeps", "other_manual",
}

type cashflowMvSpec struct {
	name        string
	date        string
	accountType string
	typ         string
	amount      float64
	categoryID  string
	sourceClass string
	description string
	kind        *string
}

func cashflowMvPtr(s string) *string { return &s }

// cashflowMvRow classifies one row with the real classifier, so the subs are the production ones.
func cashflowMvRow(s cashflowMvSpec) cashflowClassified {
	in := cashflowInput{
		Row: cashflowRow{
			ID:               s.name,
			AccountID:        cashflowMvAccountID,
			Date:             s.date,
			Description:      testfixture.Description(s.description),
			Type:             s.typ,
			Status:           txStatusPosted,
			PluggyCategoryID: s.categoryID,
			SourceClass:      s.sourceClass,
			Amount:           s.amount,
		},
		AccountType: s.accountType,
		Classes:     cashflowMvClasses,
		Markers:     []string{cashflowMvMarker},
		Today:       cashflowMvToday,
	}
	if s.kind != nil {
		in.Override = &cashflowOverride{Kind: s.kind}
	}
	return cashflowClassified{Input: in, Result: classifyCashflow(in)}
}

func cashflowMvAccount(firstDate string) cashflowAccount {
	return cashflowMonthsAcct(cashflowMvAccountID, firstDate, cashflowAvgDone)
}

// cashflowMvRows covers every move sub in the window 2026-06..2026-11, plus rows outside it.
func cashflowMvRows() []cashflowClassified {
	const aug = "2026-08-10"
	specs := []cashflowMvSpec{
		{name: "card-pay-bank", date: aug, accountType: accountTypeBank, typ: txTypeDebit, amount: -1000, categoryID: cashflowMvCardPay, description: "card payment"},
		{name: "card-pay-card", date: aug, accountType: accountTypeCredit, typ: txTypeCredit, amount: 1000, categoryID: cashflowMvCardPay, description: "card payment received"},
		{name: "own-out", date: aug, accountType: accountTypeBank, typ: txTypeDebit, amount: -200, sourceClass: sourceOwnConnected, description: "own transfer out"},
		{name: "own-in", date: aug, accountType: accountTypeBank, typ: txTypeCredit, amount: 200, sourceClass: sourceOwnConnected, description: "own transfer in"},
		{name: "liq-in", date: aug, accountType: accountTypeBank, typ: txTypeDebit, amount: -50, categoryID: cashflowMvInvestID, description: cashflowMvMarker + " aplicacao"},
		{name: "liq-out", date: aug, accountType: accountTypeBank, typ: txTypeCredit, amount: 30, categoryID: cashflowMvInvestID, description: cashflowMvMarker + " resgate"},
		{name: "invest-in", date: aug, accountType: accountTypeBank, typ: txTypeDebit, amount: -400, categoryID: cashflowMvInvestID, description: "fundo aplicacao"},
		{name: "provider-out", date: aug, accountType: accountTypeBank, typ: txTypeDebit, amount: -70, sourceClass: sourceProviderOut, description: "provider debit"},
		{name: "tax-paid", date: aug, accountType: accountTypeBank, typ: txTypeDebit, amount: -20, categoryID: cashflowMvTaxID, description: "imposto"},
		{name: "tax-refund", date: aug, accountType: accountTypeBank, typ: txTypeCredit, amount: 5, categoryID: cashflowMvTaxID, description: "imposto restituido"},
		{name: "sweep-out", date: aug, accountType: accountTypeBank, typ: txTypeDebit, amount: -100, categoryID: cashflowMvSweepID, description: "sweep out"},
		{name: "sweep-in", date: aug, accountType: accountTypeBank, typ: txTypeCredit, amount: 40, categoryID: cashflowMvSweepID, description: "sweep in"},
		{name: "manual-move", date: aug, accountType: accountTypeBank, typ: txTypeDebit, amount: -30, description: "manual move", kind: cashflowMvPtr(kindMove)},
		{name: "salary", date: aug, accountType: accountTypeBank, typ: txTypeCredit, amount: 500, categoryID: cashflowMvSalaryID, sourceClass: sourceSalary, description: "salario"},
		{name: "spend", date: aug, accountType: accountTypeBank, typ: txTypeDebit, amount: -10, description: "padaria"},
		{name: "own-out-jun", date: "2026-06-03", accountType: accountTypeBank, typ: txTypeDebit, amount: -1, sourceClass: sourceOwnConnected, description: "own transfer june"},
		{name: "card-pay-may", date: "2026-05-03", accountType: accountTypeBank, typ: txTypeDebit, amount: -999, categoryID: cashflowMvCardPay, description: "card payment before window"},
		{name: "own-out-dec", date: "2026-12-02", accountType: accountTypeBank, typ: txTypeDebit, amount: -888, sourceClass: sourceOwnConnected, description: "own transfer this month"},
	}
	out := make([]cashflowClassified, 0, len(specs))
	for _, s := range specs {
		out = append(out, cashflowMvRow(s))
	}
	return out
}

func cashflowMvData() cashflowData {
	return cashflowData{Today: cashflowMvToday, Accounts: []cashflowAccount{cashflowMvAccount("2026-04-01")}}
}

func cashflowMvLine(m models.CashflowMoves, name string) []int64 {
	for _, l := range m.Lines {
		if l.Line == name {
			return l.Cents
		}
	}
	return nil
}

func TestCashflowMovesLinesByMonth(t *testing.T) {
	// Months are 2026-06..2026-11; the 2026-05 and 2026-12 rows must not appear.
	tests := []struct {
		name string
		line string
		want []int64
	}{
		{name: "card payment counts the bank debit once", line: "card_payments", want: []int64{0, 0, 100000, 0, 0, 0}},
		{name: "own transfer counts only the outflow side", line: "own_transfers", want: []int64{100, 0, 20000, 0, 0, 0}},
		{name: "liquidity application is gross", line: "into_liquidity", want: []int64{0, 0, 5000, 0, 0, 0}},
		{name: "liquidity redemption is gross", line: "out_of_liquidity", want: []int64{0, 0, 3000, 0, 0, 0}},
		{name: "investment application includes provider debit", line: "into_investments", want: []int64{0, 0, 47000, 0, 0, 0}},
		{name: "investment tax is net of refunds", line: "investment_taxes", want: []int64{0, 0, 1500, 0, 0, 0}},
		{name: "sweeps count both directions", line: "automatic_sweeps", want: []int64{0, 0, 14000, 0, 0, 0}},
		{name: "manual move override goes to other manual only", line: "other_manual", want: []int64{0, 0, 3000, 0, 0, 0}},
	}
	// The row rules apply to every month; only the 2026-08 column is populated by the fixtures.
	d := cashflowMvData()
	got := d.movesSection(cashflowMvRows())
	if !slices.Equal(got.Months, []string{"2026-06", "2026-07", "2026-08", "2026-09", "2026-10", "2026-11"}) {
		t.Fatalf("Months = %v", got.Months)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if cents := cashflowMvLine(got, tt.line); !slices.Equal(cents, tt.want) {
				t.Fatalf("%s = %v, want %v", tt.line, cents, tt.want)
			}
		})
	}
}

func TestCashflowMovesEightFullMonthsWindow(t *testing.T) {
	// With history from 2026-04 there are eight full months; only the last six count.
	d := cashflowData{Today: cashflowMvToday, Accounts: []cashflowAccount{cashflowMvAccount("2026-04-01")}}
	rows := []cashflowClassified{
		cashflowMvRow(cashflowMvSpec{name: "apr", date: "2026-04-05", accountType: accountTypeBank, typ: txTypeDebit, amount: -7, sourceClass: sourceOwnConnected, description: "apr"}),
		cashflowMvRow(cashflowMvSpec{name: "may", date: "2026-05-05", accountType: accountTypeBank, typ: txTypeDebit, amount: -9, sourceClass: sourceOwnConnected, description: "may"}),
		cashflowMvRow(cashflowMvSpec{name: "jun", date: "2026-06-05", accountType: accountTypeBank, typ: txTypeDebit, amount: -11, sourceClass: sourceOwnConnected, description: "jun"}),
	}
	got := d.movesSection(rows)
	if !slices.Equal(got.Months, []string{"2026-06", "2026-07", "2026-08", "2026-09", "2026-10", "2026-11"}) {
		t.Fatalf("Months = %v", got.Months)
	}
	if want := []int64{1100, 0, 0, 0, 0, 0}; !slices.Equal(cashflowMvLine(got, "own_transfers"), want) {
		t.Fatalf("own_transfers = %v, want %v", cashflowMvLine(got, "own_transfers"), want)
	}
}

func TestCashflowMovesCurrentMonthExcluded(t *testing.T) {
	d := cashflowMvData()
	rows := []cashflowClassified{
		cashflowMvRow(cashflowMvSpec{name: "dec", date: "2026-12-02", accountType: accountTypeBank, typ: txTypeDebit, amount: -888, sourceClass: sourceOwnConnected, description: "dec"}),
	}
	got := d.movesSection(rows)
	for _, l := range got.Lines {
		if slices.Contains(l.Cents, 88800) {
			t.Fatalf("current month leaked into %s: %v", l.Line, l.Cents)
		}
	}
}

func TestCashflowMovesNoDataMarshalsEveryKey(t *testing.T) {
	d := cashflowMvData()
	raw, err := json.Marshal(models.CashflowSummary{Moves: d.movesSection(nil)})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Moves struct {
			Months []string `json:"months"`
			Lines  []struct {
				Line  string  `json:"line"`
				Cents []int64 `json:"cents"`
			} `json:"lines"`
		} `json:"moves"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Moves.Months == nil || len(doc.Moves.Months) != 6 {
		t.Fatalf("months = %v, want six months", doc.Moves.Months)
	}
	if len(doc.Moves.Lines) != len(cashflowMvLines) {
		t.Fatalf("got %d lines, want %d", len(doc.Moves.Lines), len(cashflowMvLines))
	}
	for i, l := range doc.Moves.Lines {
		if l.Line != cashflowMvLines[i] {
			t.Fatalf("line %d = %q, want %q", i, l.Line, cashflowMvLines[i])
		}
		if l.Cents == nil || len(l.Cents) != len(doc.Moves.Months) {
			t.Fatalf("%s cents = %v, want %d zeros", l.Line, l.Cents, len(doc.Moves.Months))
		}
	}
	if !strings.Contains(string(raw), `"cents":[0,0,0,0,0,0]`) {
		t.Fatalf("zero months not encoded as arrays: %s", raw)
	}
}

func TestCashflowMovesEmptyWindow(t *testing.T) {
	got := cashflowData{Today: cashflowMvToday}.movesSection(nil)
	if got.Months == nil || len(got.Months) != 0 {
		t.Fatalf("Months = %#v, want empty non-nil slice", got.Months)
	}
	if len(got.Lines) != len(cashflowMvLines) {
		t.Fatalf("got %d lines, want %d", len(got.Lines), len(cashflowMvLines))
	}
	for _, l := range got.Lines {
		if l.Cents == nil || len(l.Cents) != 0 {
			t.Fatalf("%s cents = %#v, want empty non-nil slice", l.Line, l.Cents)
		}
	}
}

func TestCashflowMovesLeaveIncomeSpendingAndSurplusUnchanged(t *testing.T) {
	all := cashflowMvRows()
	var withoutMoves []cashflowClassified
	for _, r := range all {
		if r.Result.Bucket != bucketMove {
			withoutMoves = append(withoutMoves, r)
		}
	}
	before := cashflowMonthSummaries(withoutMoves)
	after := cashflowMonthSummaries(all)
	// A month that only has move rows is absent from before, which reads as all zeros.
	for month, a := range after {
		b := before[month]
		if a.IncomeCents != b.IncomeCents || a.SpendingCents != b.SpendingCents || a.SurplusCents != b.SurplusCents {
			t.Fatalf("%s: income/spending/surplus changed: before %+v after %+v", month, b, a)
		}
	}
	if _, ok := before["2026-08"]; !ok {
		t.Fatalf("fixture lost its income and spending month")
	}
}

func TestCashflowMovesCardPaymentNotDoubleCounted(t *testing.T) {
	d := cashflowMvData()
	rows := []cashflowClassified{
		cashflowMvRow(cashflowMvSpec{name: "bank", date: "2026-08-10", accountType: accountTypeBank, typ: txTypeDebit, amount: -1000, categoryID: cashflowMvCardPay, description: "pay"}),
		cashflowMvRow(cashflowMvSpec{name: "card", date: "2026-08-10", accountType: accountTypeCredit, typ: txTypeCredit, amount: 1000, categoryID: cashflowMvCardPay, description: "pay received"}),
	}
	got := cashflowMvLine(d.movesSection(rows), "card_payments")
	if want := []int64{0, 0, 100000, 0, 0, 0}; !slices.Equal(got, want) {
		t.Fatalf("card_payments = %v, want %v", got, want)
	}
}
