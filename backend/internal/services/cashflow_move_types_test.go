package services

import (
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Descriptions come from testfixture.Description and no description contains another.
const (
	mtAccountID = "cf-mt-account"
	mtDate      = "2026-08-10"
	mtMonth     = "2026-08"
	mtToday     = "2026-12-21"
	mtMarker    = "liquidez"
)

// mtSpec is one fake row, its owner type and the result each way of typing it must give.
type mtSpec struct {
	name, accountType, typ, desc, direction string
	amount                                  float64
	moveType, class                         string
	wantSub                                 string
	wantLine                                models.CashflowMoveLineKey
	wantCents, wantInvested, wantIntoLiq    int64
}

var mtSpecs = []mtSpec{
	{name: "card-out", accountType: accountTypeBank, typ: txTypeDebit, desc: "card pay out", amount: -1000,
		moveType: string(config.MoveCardPayment), class: classCardPayment, wantSub: subCardPayment, wantLine: models.CashflowMoveCardPayments, wantCents: 100000},
	{name: "card-in", accountType: accountTypeBank, typ: txTypeCredit, desc: "card pay in", amount: 300,
		moveType: string(config.MoveCardPayment), class: classCardPayment, wantSub: subCardPayment, wantLine: models.CashflowMoveCardPayments, wantCents: -30000},
	{name: "card-credit", accountType: accountTypeCredit, typ: txTypeCredit, direction: "credit", desc: "card pay on card", amount: 1000,
		moveType: string(config.MoveCardPayment), class: classCardPayment, wantSub: subCardPayment},
	{name: "own-out", accountType: accountTypeBank, typ: txTypeDebit, desc: "own move out", amount: -200,
		moveType: string(config.MoveOwnTransfer), class: classSamePersonTransfer, wantSub: subOwnTransfer, wantLine: models.CashflowMoveOwnTransfers, wantCents: 20000},
	{name: "own-in", accountType: accountTypeBank, typ: txTypeCredit, desc: "own move in", amount: 200,
		moveType: string(config.MoveOwnTransfer), class: classSamePersonTransfer, wantSub: subOwnTransfer},
	{name: "invest-out", accountType: accountTypeBank, typ: txTypeDebit, desc: "liquidez aplicacao fundo", amount: -400,
		moveType: string(config.MoveInvestment), class: classInvestmentMove, wantSub: subInvestmentIn, wantLine: models.CashflowMoveIntoInvestments, wantCents: 40000, wantInvested: 40000},
	{name: "invest-in", accountType: accountTypeBank, typ: txTypeCredit, desc: "liquidez resgate fundo", amount: 100,
		moveType: string(config.MoveInvestment), class: classInvestmentMove, wantSub: subInvestmentOut, wantLine: models.CashflowMoveOutOfInvestments, wantCents: 10000, wantInvested: -10000},
	{name: "invest-unmarked", accountType: accountTypeBank, typ: txTypeDebit, desc: "fundo aplicacao cdb", amount: -250,
		moveType: string(config.MoveInvestment), class: classInvestmentMove, wantSub: subInvestmentIn, wantLine: models.CashflowMoveIntoInvestments, wantCents: 25000, wantInvested: 25000},
}

func mtBaseInput(s mtSpec) cashflowInput {
	return cashflowInput{
		Row: cashflowRow{
			ID:          s.name,
			AccountID:   mtAccountID,
			Date:        mtDate,
			Description: testfixture.Description(s.desc),
			Type:        s.typ,
			Status:      txStatusPosted,
			Amount:      s.amount,
		},
		AccountType: s.accountType,
		Markers:     []string{mtMarker},
		Today:       mtToday,
	}
}

func mtOverrideInput(s mtSpec) cashflowInput {
	in := mtBaseInput(s)
	in.Override = &cashflowOverride{Kind: cashflowMvPtr(kindMove), MoveType: s.moveType}
	return in
}

func mtRuleInput(s mtSpec) cashflowInput {
	in := mtBaseInput(s)
	in.Rules = []db.ResolvedCashflowRule{{
		Rule: config.CashflowRule{
			ID:          "fake-" + s.name,
			Match:       testfixture.Description(s.desc),
			AccountType: config.RuleAccountType(s.accountType),
			Direction:   config.RuleDirection(s.direction),
		},
		Class:    s.class,
		MoveType: s.moveType,
	}}
	return in
}

// mtBareRuleInput is a bare investment_move rule (an import): a marker still makes it liquidity.
func mtBareRuleInput(desc string, amount float64) cashflowInput {
	s := mtSpec{name: "bare-" + desc, accountType: accountTypeBank, typ: txTypeDebit, desc: desc, amount: amount}
	in := mtBaseInput(s)
	in.Rules = []db.ResolvedCashflowRule{{
		Rule:  config.CashflowRule{ID: "fake-bare", Match: testfixture.Description(desc), AccountType: config.RuleAccountBank},
		Class: classInvestmentMove,
	}}
	return in
}

func mtClassify(in cashflowInput) cashflowClassified {
	return cashflowClassified{Input: in, Result: classifyCashflow(in)}
}

// mtLineTotal sums one moves line over the window.
func mtLineTotal(m models.CashflowMoves, key models.CashflowMoveLineKey) int64 {
	var total int64
	for _, v := range cashflowMvLine(m, key) {
		total += v
	}
	return total
}

func TestCashflowMoveTypesByOverrideAndRule(t *testing.T) {
	via := []struct {
		name  string
		input func(mtSpec) cashflowInput
	}{
		{"override", mtOverrideInput},
		{"rule", mtRuleInput},
	}
	for _, s := range mtSpecs {
		for _, v := range via {
			t.Run(s.name+" by "+v.name, func(t *testing.T) {
				c := mtClassify(v.input(s))
				if c.Result.Bucket != bucketMove || c.Result.Sub != s.wantSub {
					t.Fatalf("bucket %q sub %q, want move %q", c.Result.Bucket, c.Result.Sub, s.wantSub)
				}
				moves := cashflowMvData().movesSection([]cashflowClassified{c})
				for _, line := range cashflowMoveLineOrder {
					want := int64(0)
					if line == s.wantLine {
						want = s.wantCents
					}
					if got := mtLineTotal(moves, line); got != want {
						t.Errorf("line %s = %d, want %d", line, got, want)
					}
				}
				sum := cashflowMonthSummaries([]cashflowClassified{c})[mtMonth]
				if sum.InvestedNetCents != s.wantInvested {
					t.Errorf("invested net = %d, want %d", sum.InvestedNetCents, s.wantInvested)
				}
				if sum.IntoLiquidityNetCents != s.wantIntoLiq {
					t.Errorf("into liquidity net = %d, want %d", sum.IntoLiquidityNetCents, s.wantIntoLiq)
				}
			})
		}
	}
}

func TestCashflowMoveTypeInvestmentIgnoresLiquidityMarker(t *testing.T) {
	typed := mtClassify(mtOverrideInput(mtSpec{name: "marked-typed", accountType: accountTypeBank, typ: txTypeDebit, desc: "liquidez typed", amount: -50, moveType: string(config.MoveInvestment)}))
	if typed.Result.Sub != subInvestmentIn {
		t.Fatalf("typed investment sub = %q, want %q", typed.Result.Sub, subInvestmentIn)
	}
	untyped := mtClassify(mtOverrideInput(mtSpec{name: "marked-untyped", accountType: accountTypeBank, typ: txTypeDebit, desc: "liquidez untyped", amount: -50}))
	if untyped.Result.Sub != subOtherManual {
		t.Fatalf("untyped move sub = %q, want %q", untyped.Result.Sub, subOtherManual)
	}
}

func TestCashflowMoveTypeUntypedOverrideStaysOtherManual(t *testing.T) {
	c := mtClassify(mtOverrideInput(mtSpec{name: "untyped", accountType: accountTypeBank, typ: txTypeDebit, desc: "untyped move", amount: -30}))
	moves := cashflowMvData().movesSection([]cashflowClassified{c})
	if c.Result.Sub != subOtherManual || mtLineTotal(moves, models.CashflowMoveOtherManual) != 3000 {
		t.Fatalf("sub %q, other manual %d; want other_manual with 3000", c.Result.Sub, mtLineTotal(moves, models.CashflowMoveOtherManual))
	}
}

func TestCashflowMoveTypeBareInvestmentRuleKeepsMarker(t *testing.T) {
	c := mtClassify(mtBareRuleInput("liquidez bare", -50))
	if c.Result.Sub != subLiquidityIn {
		t.Fatalf("bare investment_move with marker sub = %q, want %q", c.Result.Sub, subLiquidityIn)
	}
	sum := cashflowMonthSummaries([]cashflowClassified{c})[mtMonth]
	if sum.IntoLiquidityNetCents != 5000 || sum.InvestedNetCents != 0 {
		t.Fatalf("into liquidity %d invested %d, want 5000 and 0", sum.IntoLiquidityNetCents, sum.InvestedNetCents)
	}
}

// Typing a marked money-out row Investment moves it from Into liquidity to Invested; Left in the accounts stays put.
func TestCashflowMoveTypeInvestmentMovesFromLiquidity(t *testing.T) {
	bare := cashflowMonthSummaries([]cashflowClassified{mtClassify(mtBareRuleInput("liquidez shift", -50))})[mtMonth]
	typed := cashflowMonthSummaries([]cashflowClassified{mtClassify(mtOverrideInput(mtSpec{name: "shift-typed", accountType: accountTypeBank, typ: txTypeDebit, desc: "liquidez shift", amount: -50, moveType: string(config.MoveInvestment)}))})[mtMonth]
	if typed.InvestedNetCents-bare.InvestedNetCents != 5000 || bare.IntoLiquidityNetCents-typed.IntoLiquidityNetCents != 5000 {
		t.Fatalf("invested moved by %d, into liquidity moved by %d, want 5000 each",
			typed.InvestedNetCents-bare.InvestedNetCents, bare.IntoLiquidityNetCents-typed.IntoLiquidityNetCents)
	}
	if typed.LeftInAccountsCents != bare.LeftInAccountsCents {
		t.Fatalf("left in accounts %d, want unchanged %d", typed.LeftInAccountsCents, bare.LeftInAccountsCents)
	}
}

// Every row of every type, by override and by rule, lands on exactly the line its type names,
// and the surplus split and totals identities hold on the combined month.
func TestCashflowMoveTypesConservationAndSplit(t *testing.T) {
	var rows []cashflowClassified
	wantLines := map[models.CashflowMoveLineKey]int64{}
	var wantInvested, wantIntoLiq int64
	for _, s := range mtSpecs {
		for _, in := range []cashflowInput{mtOverrideInput(s), mtRuleInput(s)} {
			rows = append(rows, mtClassify(in))
			wantLines[s.wantLine] += s.wantCents
			wantInvested += s.wantInvested
		}
	}
	bare := mtClassify(mtBareRuleInput("liquidez combined", -50))
	rows = append(rows, bare)
	wantLines[models.CashflowMoveIntoLiquidity] += 5000
	wantIntoLiq += 5000

	untyped := mtClassify(mtOverrideInput(mtSpec{name: "combined-untyped", accountType: accountTypeBank, typ: txTypeDebit, desc: "combined untyped", amount: -30}))
	rows = append(rows, untyped)
	wantLines[models.CashflowMoveOtherManual] += 3000

	rows = append(rows,
		mtClassify(cashflowInput{Row: cashflowRow{ID: "combined-salary", AccountID: mtAccountID, Date: mtDate, Description: testfixture.Description("combined salary"), Type: txTypeCredit, Status: txStatusPosted, Amount: 5000, SourceClass: sourceSalary}, AccountType: accountTypeBank, Today: mtToday}),
		mtClassify(cashflowInput{Row: cashflowRow{ID: "combined-spend", AccountID: mtAccountID, Date: mtDate, Description: testfixture.Description("combined spend"), Type: txTypeDebit, Status: txStatusPosted, Amount: -1000}, AccountType: accountTypeBank, Today: mtToday}),
	)

	moves := cashflowMvData().movesSection(rows)
	var gotTotal, wantTotal int64
	for _, line := range cashflowMoveLineOrder {
		got := mtLineTotal(moves, line)
		if got != wantLines[line] {
			t.Errorf("line %s = %d, want %d", line, got, wantLines[line])
		}
		gotTotal += got
		wantTotal += wantLines[line]
	}
	if gotTotal != wantTotal {
		t.Errorf("moves total %d, want %d: a row landed on the wrong number of lines", gotTotal, wantTotal)
	}

	sum := cashflowMonthSummaries(rows)[mtMonth]
	if sum.SurplusCents != sum.IncomeCents-sum.SpendingCents {
		t.Errorf("surplus %d, want income %d minus spending %d", sum.SurplusCents, sum.IncomeCents, sum.SpendingCents)
	}
	if sum.InvestedNetCents != wantInvested || sum.IntoLiquidityNetCents != wantIntoLiq {
		t.Errorf("invested %d into liquidity %d, want %d and %d", sum.InvestedNetCents, sum.IntoLiquidityNetCents, wantInvested, wantIntoLiq)
	}
	if sum.InvestedNetCents+sum.IntoLiquidityNetCents+sum.LeftInAccountsCents != sum.SurplusCents {
		t.Errorf("invested %d + into liquidity %d + left %d != surplus %d",
			sum.InvestedNetCents, sum.IntoLiquidityNetCents, sum.LeftInAccountsCents, sum.SurplusCents)
	}
}
