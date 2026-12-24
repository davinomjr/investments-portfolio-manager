package services

import (
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
)

const noAmountToday = "2026-12-24"

func noAmountRule() db.ResolvedCashflowRule {
	return db.ResolvedCashflowRule{
		Rule:  config.CashflowRule{ID: "fake-rule", Match: "fake merchant", AccountType: accountTypeBank},
		Class: classSpending,
	}
}

func noAmountInput(row cashflowRow, accountCurrency string, override *cashflowOverride) cashflowInput {
	return cashflowInput{
		Row:             row,
		AccountType:     accountTypeBank,
		AccountCurrency: accountCurrency,
		Override:        override,
		Today:           noAmountToday,
		Rules:           []db.ResolvedCashflowRule{noAmountRule()},
	}
}

func noAmountRowFixture(currency string, amountAccount *float64) cashflowRow {
	description := "fake merchant purchase"
	return cashflowRow{
		ID:                    "fake-tx-1",
		AccountID:             "fake-acc-1",
		Date:                  "2026-12-10",
		Description:           description,
		Type:                  txTypeDebit,
		Status:                txStatusPosted,
		Amount:                -42.5,
		AmountAccountCurrency: amountAccount,
		Currency:              currency,
	}
}

func TestCashflowNoReaisAmountIsInNoTotal(t *testing.T) {
	account := func(v float64) *float64 { return &v }
	kindIncome := kindIncome
	kindMove := kindMove
	pendingFuture := noAmountRowFixture("EUR", nil)
	pendingFuture.Status = txStatusPending
	pendingFuture.Date = "2026-12-30"

	tests := []struct {
		name         string
		in           cashflowInput
		wantNoAmount bool
		wantCents    int64
		wantRuleID   string
	}{
		{
			name:         "foreign row in a BRL account without account amount, manual income",
			in:           noAmountInput(noAmountRowFixture("EUR", nil), "BRL", &cashflowOverride{Kind: &kindIncome}),
			wantNoAmount: true,
		},
		{
			name:         "foreign row, matching rule",
			in:           noAmountInput(noAmountRowFixture("EUR", nil), "BRL", nil),
			wantNoAmount: true,
		},
		{
			name:         "foreign row, committed status",
			in:           noAmountInput(pendingFuture, "BRL", nil),
			wantNoAmount: true,
		},
		{
			name:         "dollar row in a BRL account without account amount, manual move",
			in:           noAmountInput(noAmountRowFixture("USD", nil), "BRL", &cashflowOverride{Kind: &kindMove}),
			wantNoAmount: true,
		},
		{
			name:         "unknown row currency with no account amount",
			in:           noAmountInput(noAmountRowFixture("XYZ", nil), "", nil),
			wantNoAmount: true,
		},
		{
			name:         "dollar row in a dollar account, account amount filled",
			in:           noAmountInput(noAmountRowFixture("USD", account(-200)), "USD", nil),
			wantNoAmount: true,
		},
		{
			name:         "dollar row of a BRL account with account amount counts that amount",
			in:           noAmountInput(noAmountRowFixture("USD", account(-212.34)), "BRL", nil),
			wantNoAmount: false,
			wantCents:    -21234,
		},
		{
			name:         "reais row in a dollar account uses its own amount, not the account amount",
			in:           noAmountInput(noAmountRowFixture("BRL", account(-999)), "USD", &cashflowOverride{Kind: &kindMove}),
			wantNoAmount: false,
			wantCents:    -4250,
		},
		{
			name:         "reais row in a BRL account with a manual move is not affected",
			in:           noAmountInput(noAmountRowFixture("", nil), "", &cashflowOverride{Kind: &kindMove}),
			wantNoAmount: false,
			wantCents:    -4250,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := classifyCashflow(tt.in)
			if res.NoAmount != tt.wantNoAmount {
				t.Fatalf("NoAmount = %v, want %v (bucket %s, reason %q)", res.NoAmount, tt.wantNoAmount, res.Bucket, res.ReviewReason)
			}
			if tt.wantNoAmount {
				if res.Bucket != bucketNotCounted || res.Cents != 0 || res.RuleID != "" || res.ReviewReason != reasonNoReaisAmount {
					t.Errorf("no-amount result = %+v, want not counted, zero cents, no rule, reason %s", res, reasonNoReaisAmount)
				}
				return
			}
			if res.Cents != tt.wantCents {
				t.Errorf("Cents = %d, want %d", res.Cents, tt.wantCents)
			}
		})
	}
}

// The rule is real: the same row with a reais amount is decided by it. Without this the
// no-amount cases above could pass with no rule ever matching.
func TestCashflowRuleDecidesRowWithReaisAmount(t *testing.T) {
	in := noAmountInput(noAmountRowFixture("BRL", nil), "BRL", nil)
	res := classifyCashflow(in)
	if res.NoAmount || res.RuleID != "fake-rule" {
		t.Fatalf("control row: NoAmount = %v, RuleID = %q; want the rule to decide it", res.NoAmount, res.RuleID)
	}
}

func TestCashflowNoAmountRowsLeaveTheSums(t *testing.T) {
	kindIncome := kindIncome
	noAmount := classifyCashflow(noAmountInput(noAmountRowFixture("EUR", nil), "BRL", &cashflowOverride{Kind: &kindIncome}))
	counted := classifyCashflow(noAmountInput(noAmountRowFixture("BRL", nil), "BRL", nil))
	rows := []cashflowClassified{
		{Input: noAmountInput(noAmountRowFixture("EUR", nil), "BRL", nil), Result: noAmount},
		{Input: noAmountInput(noAmountRowFixture("BRL", nil), "BRL", nil), Result: counted},
	}
	sums := cashflowClassifiedSums(rows)
	var total cashflowSum
	for _, s := range sums {
		total.Cents += s.Cents
		total.Rows += s.Rows
	}
	if total.Rows != 1 || total.Cents != counted.Cents {
		t.Errorf("classified sums = %+v, want only the counted row (%d cents)", total, counted.Cents)
	}
	if n := cashflowObservabilityFromRows(cashflowData{Today: noAmountToday}, rows).RowsWithoutReaisAmount; n != 1 {
		t.Errorf("RowsWithoutReaisAmount = %d, want 1", n)
	}
}
