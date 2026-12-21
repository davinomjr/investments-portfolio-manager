package services

import (
	"strings"
	"testing"
)

// Floors are about half of the counts measured on the full enumeration:
// refunds 816 bank and 107,712 card; card debits 127,296; own-account bank rows 84,864;
// foreign rows 53,856 card credit, 63,648 card debit and 127,296 bank; empty-source own-flag rows 8,160.
const (
	cfPropFloorRefundBank       = 400
	cfPropFloorRefundCard       = 53000
	cfPropFloorCardDebit        = 63000
	cfPropFloorOwnRouted        = 42000
	cfPropFloorForeignCardCr    = 26000
	cfPropFloorForeignCardDr    = 31000
	cfPropFloorForeignBank      = 63000
	cfPropFloorOwnFlagClassRule = 4000
)

// cfPropOpenRow is a row with no kind override that is not a future pending row, so the classifier resolves it by rule.
func cfPropOpenRow(in cashflowInput) bool {
	_, set := cfPropKind(in)
	return !set && !cfPropCommittedRow(in)
}

// cfPropClassOf is the class the row's category id maps to, or "" when the id is unmapped or empty.
func cfPropClassOf(in cashflowInput) string {
	return in.Classes[in.Row.PluggyCategoryID].Class
}

// cfPropCardRefund is a card credit that is neither a card payment nor a cash transfer: a refund or chargeback.
func cfPropCardRefund(in cashflowInput) bool {
	if in.AccountType != "CREDIT" || in.Row.Type != "CREDIT" {
		return false
	}
	class := cfPropClassOf(in)
	return class != "card_payment" && class != "cash_transfer"
}

// cfPropBankPlainCredit is a bank credit on a spending class with no source class and no ownership flag.
func cfPropBankPlainCredit(in cashflowInput) bool {
	return in.AccountType == "BANK" && in.Row.Type == "CREDIT" && cfPropClassOf(in) == "spending" &&
		in.Row.SourceClass == "" && !in.Row.OwnTransfer
}

// cfPropOwnRouted is a bank row tagged as moving between the owner's own accounts.
func cfPropOwnRouted(in cashflowInput) bool {
	if in.AccountType != "BANK" {
		return false
	}
	return in.Row.SourceClass == "own_connected" || in.Row.SourceClass == "own_elsewhere"
}

// cfPropOwnFlagClassRule is a bank row with no source class and the ownership flag set, on a class the class rules own.
func cfPropOwnFlagClassRule(in cashflowInput) bool {
	if in.AccountType != "BANK" || in.Row.SourceClass != "" || !in.Row.OwnTransfer {
		return false
	}
	switch cfPropClassOf(in) {
	case "card_payment", "investment_tax", "automatic_sweep", "investment_move", "investment_income":
		return true
	}
	return false
}

func TestCfPropRefundsNeverIncome(t *testing.T) {
	k := cfPropCheck{t: t, property: "card refunds and plain bank credits on spending classes are spending with positive cents"}
	bankSeen, cardSeen := 0, 0
	cfPropForEach(func(c cfPropCase) {
		if !cfPropOpenRow(c.In) {
			return
		}
		card := cfPropCardRefund(c.In)
		bank := cfPropBankPlainCredit(c.In)
		if !card && !bank {
			return
		}
		if card {
			cardSeen++
		} else {
			bankSeen++
		}
		res := classifyCashflow(c.In)
		if res.Bucket != bucketSpending {
			k.failf(c, res, "want bucket %q", bucketSpending)
		}
		if res.Cents <= 0 {
			k.failf(c, res, "cents %d: want positive", res.Cents)
		}
	})
	if bankSeen < cfPropFloorRefundBank {
		t.Fatalf("%s: checked %d bank cases, want at least %d", k.property, bankSeen, cfPropFloorRefundBank)
	}
	if cardSeen < cfPropFloorRefundCard {
		t.Fatalf("%s: checked %d card cases, want at least %d", k.property, cardSeen, cfPropFloorRefundCard)
	}
}

func TestCfPropCardDebitIsSpending(t *testing.T) {
	k := cfPropCheck{t: t, property: "every card debit is spending with negative cents"}
	cfPropForEach(func(c cfPropCase) {
		if !cfPropOpenRow(c.In) || c.In.AccountType != "CREDIT" || c.In.Row.Type != "DEBIT" {
			return
		}
		k.checked++
		res := classifyCashflow(c.In)
		if res.Bucket != bucketSpending {
			k.failf(c, res, "want bucket %q", bucketSpending)
		}
		if res.Cents >= 0 {
			k.failf(c, res, "cents %d: want negative", res.Cents)
		}
	})
	k.require(cfPropFloorCardDebit)
}

// Class rules keep their bucket ahead of the own-account rules; every other class falls through to them.
func TestCfPropOwnAccountOrdering(t *testing.T) {
	k := cfPropCheck{t: t, property: "bank own-account rows: class rules first, otherwise own transfer or not counted yet"}
	seen := map[string]int{}
	cfPropForEach(func(c cfPropCase) {
		if !cfPropOpenRow(c.In) || !cfPropOwnRouted(c.In) {
			return
		}
		k.checked++
		seen[string(c.ClassName)]++
		res := classifyCashflow(c.In)
		switch c.ClassName {
		case "investment_move":
			if res.Bucket != bucketMove || !(strings.HasPrefix(res.Sub, "liquidity_") || strings.HasPrefix(res.Sub, "investment_")) {
				k.failf(c, res, "want bucket move with sub liquidity_* or investment_*")
			}
		case "card_payment", "investment_tax", "automatic_sweep":
			if res.Bucket != bucketMove || res.Sub != string(c.ClassName) {
				k.failf(c, res, "want bucket move with sub %q", c.ClassName)
			}
		case "investment_income":
			if res.Bucket != bucketInvestmentIncome {
				k.failf(c, res, "want bucket %q", bucketInvestmentIncome)
			}
		default:
			switch c.In.Row.SourceClass {
			case "own_connected":
				if res.Bucket != bucketMove || res.Sub != "own_transfer" {
					k.failf(c, res, "want bucket move with sub \"own_transfer\"")
				}
			case "own_elsewhere":
				if res.Bucket != bucketNotCounted || res.ReviewReason != reasonOwnAccountElsewhere {
					k.failf(c, res, "want bucket %q with review reason %q", bucketNotCounted, reasonOwnAccountElsewhere)
				}
			}
		}
	})
	k.require(cfPropFloorOwnRouted)
	for _, class := range []string{"investment_move", "card_payment", "investment_tax", "automatic_sweep", "investment_income", "spending", "income", "generic_transfer", "cash_transfer", "exchange", "same_person_transfer", ""} {
		if seen[class] == 0 {
			t.Fatalf("%s: no case exercised class %q", k.property, class)
		}
	}
}

// With the source class empty, a class rule wins over the ownership flag, so the class's own sub is kept.
func TestCfPropOwnFlagYieldsToClassRule(t *testing.T) {
	k := cfPropCheck{t: t, property: "bank rows with an empty source and the ownership flag keep their class rule"}
	seen := map[string]int{}
	cfPropForEach(func(c cfPropCase) {
		if !cfPropOpenRow(c.In) || !cfPropOwnFlagClassRule(c.In) {
			return
		}
		k.checked++
		seen[string(c.ClassName)]++
		res := classifyCashflow(c.In)
		switch c.ClassName {
		case "investment_income":
			if res.Bucket != bucketInvestmentIncome {
				k.failf(c, res, "want bucket %q", bucketInvestmentIncome)
			}
		case "investment_move":
			if res.Bucket != bucketMove || !(strings.HasPrefix(res.Sub, "liquidity_") || strings.HasPrefix(res.Sub, "investment_")) {
				k.failf(c, res, "want bucket move with sub liquidity_* or investment_*")
			}
		default:
			if res.Bucket != bucketMove || res.Sub != string(c.ClassName) {
				k.failf(c, res, "want bucket move with sub %q", c.ClassName)
			}
		}
		if res.Sub == "own_transfer" {
			k.failf(c, res, "sub own_transfer: the ownership flag must not override the class rule")
		}
	})
	k.require(cfPropFloorOwnFlagClassRule)
	for _, class := range []string{"card_payment", "investment_tax", "automatic_sweep", "investment_move", "investment_income"} {
		if seen[class] == 0 {
			t.Fatalf("%s: no case exercised class %q", k.property, class)
		}
	}
}

// Foreign rows use the BRL amount: 10150 centavos, never the foreign 20.00.
func TestCfPropForeignAmountCents(t *testing.T) {
	k := cfPropCheck{t: t, property: "foreign-amount rows carry the BRL amount in cents"}
	cardCredit, cardDebit, bank := 0, 0, 0
	cfPropForEach(func(c cfPropCase) {
		if !cfPropOpenRow(c.In) || c.In.Row.AmountAccountCurrency == nil {
			return
		}
		switch {
		case cfPropCardRefund(c.In):
			cardCredit++
			res := classifyCashflow(c.In)
			if res.Bucket != bucketSpending {
				k.failf(c, res, "want bucket %q", bucketSpending)
			}
			if res.Cents != 10150 {
				k.failf(c, res, "cents %d: want 10150", res.Cents)
			}
		case c.In.AccountType == "CREDIT" && c.In.Row.Type == "DEBIT":
			cardDebit++
			res := classifyCashflow(c.In)
			if res.Cents != -10150 {
				k.failf(c, res, "cents %d: want -10150", res.Cents)
			}
		case c.In.AccountType == "BANK":
			bank++
			res := classifyCashflow(c.In)
			if res.Cents != 10150 && res.Cents != -10150 {
				k.failf(c, res, "cents %d: want absolute value 10150", res.Cents)
			}
		}
	})
	if cardCredit < cfPropFloorForeignCardCr {
		t.Fatalf("%s: checked %d card credit cases, want at least %d", k.property, cardCredit, cfPropFloorForeignCardCr)
	}
	if cardDebit < cfPropFloorForeignCardDr {
		t.Fatalf("%s: checked %d card debit cases, want at least %d", k.property, cardDebit, cfPropFloorForeignCardDr)
	}
	if bank < cfPropFloorForeignBank {
		t.Fatalf("%s: checked %d bank cases, want at least %d", k.property, bank, cfPropFloorForeignBank)
	}
}
