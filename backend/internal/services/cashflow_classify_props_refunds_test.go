package services

import (
	"strings"
	"testing"
)

// Floors are about half of the counts measured on the full enumeration: refunds 108,528;
// card debits 127,296; own-account bank rows 84,864; foreign-amount rows 244,800.
const (
	cfPropFloorRefunds   = 54000
	cfPropFloorCardDebit = 63000
	cfPropFloorOwnRouted = 42000
	cfPropFloorForeign   = 122000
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

// cfPropOwnRouted is a bank row tagged as moving between the owner's own accounts and not an income source credit.
func cfPropOwnRouted(in cashflowInput) bool {
	if in.AccountType != "BANK" || cfPropIncomeSourceCredit(in) {
		return false
	}
	return in.Row.SourceClass == "own_connected" || in.Row.SourceClass == "own_elsewhere"
}

func TestCfPropRefundsNeverIncome(t *testing.T) {
	k := cfPropCheck{t: t, property: "card refunds and plain bank credits on spending classes are spending with positive cents"}
	cfPropForEach(func(c cfPropCase) {
		if !cfPropOpenRow(c.In) || !(cfPropCardRefund(c.In) || cfPropBankPlainCredit(c.In)) {
			return
		}
		k.checked++
		res := classifyCashflow(c.In)
		if res.Bucket != bucketSpending {
			k.failf(c, res, "want bucket %q", bucketSpending)
		}
		if res.Cents <= 0 {
			k.failf(c, res, "cents %d: want positive", res.Cents)
		}
	})
	k.require(cfPropFloorRefunds)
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
		seen[c.ClassName]++
		res := classifyCashflow(c.In)
		switch c.ClassName {
		case "investment_move":
			if res.Bucket != bucketMove || !(strings.HasPrefix(res.Sub, "liquidity_") || strings.HasPrefix(res.Sub, "investment_")) {
				k.failf(c, res, "want bucket move with sub liquidity_* or investment_*")
			}
		case "card_payment", "investment_tax", "automatic_sweep":
			if res.Bucket != bucketMove || res.Sub != c.ClassName {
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

// Foreign rows use the BRL amount: 10150 centavos, never the foreign 20.00.
func TestCfPropForeignAmountCents(t *testing.T) {
	k := cfPropCheck{t: t, property: "foreign-amount rows carry the BRL amount in cents"}
	seen := map[string]int{}
	cfPropForEach(func(c cfPropCase) {
		if !cfPropOpenRow(c.In) || c.In.Row.AmountAccountCurrency == nil {
			return
		}
		switch {
		case cfPropCardRefund(c.In):
			k.checked++
			seen["card credit"]++
			res := classifyCashflow(c.In)
			if res.Bucket != bucketSpending {
				k.failf(c, res, "want bucket %q", bucketSpending)
			}
			if res.Cents != 10150 {
				k.failf(c, res, "cents %d: want 10150", res.Cents)
			}
		case c.In.AccountType == "CREDIT" && c.In.Row.Type == "DEBIT":
			k.checked++
			seen["card debit"]++
			res := classifyCashflow(c.In)
			if res.Cents != -10150 {
				k.failf(c, res, "cents %d: want -10150", res.Cents)
			}
		case c.In.AccountType == "BANK":
			k.checked++
			seen["bank"]++
			res := classifyCashflow(c.In)
			if res.Cents != 10150 && res.Cents != -10150 {
				k.failf(c, res, "cents %d: want absolute value 10150", res.Cents)
			}
		}
	})
	k.require(cfPropFloorForeign)
	for _, shape := range []string{"card credit", "card debit", "bank"} {
		if seen[shape] == 0 {
			t.Fatalf("%s: no case exercised %s", k.property, shape)
		}
	}
}
