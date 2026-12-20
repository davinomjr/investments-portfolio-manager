package services

import (
	"fmt"
	"testing"
	"time"
)

// cfPropCheck reports each failing case and stops the test after five failures.
type cfPropCheck struct {
	t        *testing.T
	property string
	failures int
}

func (k *cfPropCheck) failf(c cfPropCase, res cashflowResult, format string, args ...any) {
	k.t.Helper()
	k.failures++
	kind := "none"
	if c.In.Override != nil && c.In.Override.Kind != nil {
		kind = *c.In.Override.Kind
	}
	k.t.Errorf("%s: class %q (id %q) account %s source %q kind %s status %s date %s: bucket %q sub %q: %s",
		k.property, c.ClassName, c.In.Row.PluggyCategoryID, c.In.AccountType, c.In.Row.SourceClass,
		kind, c.In.Row.Status, c.In.Row.Date, res.Bucket, res.Sub, fmt.Sprintf(format, args...))
	if k.failures == 5 {
		k.t.Fatalf("%s: stopping after 5 failures", k.property)
	}
}

func cfPropKind(in cashflowInput) (string, bool) {
	if in.Override != nil && in.Override.Kind != nil {
		return *in.Override.Kind, true
	}
	return "", false
}

// cfPropCommittedRow mirrors the rule that a future pending row is committed before any override applies.
func cfPropCommittedRow(in cashflowInput) bool {
	return in.Row.Status == "PENDING" && in.Row.Date > in.Today
}

// cfPropIncomeSourceCredit is a bank credit whose source class is an income source.
func cfPropIncomeSourceCredit(in cashflowInput) bool {
	if in.AccountType != "BANK" || in.Row.Type != "CREDIT" {
		return false
	}
	_, ok := cfPropSourceIncome[in.Row.SourceClass]
	return ok
}

var cfPropSourceIncome = map[string]string{
	"salary":       "Salary",
	"rsu":          "RSU",
	"other_income": "Other income",
}

var cfPropKindBucket = map[string]cashflowBucket{
	"spending":          bucketSpending,
	"income":            bucketIncome,
	"move":              bucketMove,
	"investment_income": bucketInvestmentIncome,
}

// cfPropRuleClass is a class the bank class rules act on before any source rule.
func cfPropRuleClass(class string) bool {
	switch class {
	case "card_payment", "investment_tax", "investment_income", "automatic_sweep", "investment_move":
		return true
	}
	return false
}

// cfPropNotCountedRow says a bank row with no kind override should resolve to not_counted_yet.
// A class rule or an own-transfer flag on a row with no source class wins before the exchange class.
func cfPropNotCountedRow(in cashflowInput) bool {
	if in.AccountType != "BANK" || cfPropCommittedRow(in) || cfPropIncomeSourceCredit(in) {
		return false
	}
	entry, mapped := in.Classes[in.Row.PluggyCategoryID]
	class := ""
	if mapped {
		class = entry.Class
	}
	if cfPropRuleClass(class) {
		return false
	}
	switch in.Row.SourceClass {
	case "own_connected":
		return false
	case "own_elsewhere":
		return true
	case "":
		if in.Row.OwnTransfer || class == "same_person_transfer" {
			return false
		}
	}
	return class == "exchange"
}

// cfPropSignedValue is the amount the classifier reads, with the stored sign.
func cfPropSignedValue(in cashflowInput) float64 {
	if in.Row.AmountAccountCurrency != nil {
		return *in.Row.AmountAccountCurrency
	}
	return in.Row.Amount
}

func cfPropClassify(in cashflowInput) (res cashflowResult, panicked any) {
	defer func() { panicked = recover() }()
	return classifyCashflow(in), nil
}

func TestCfPropCommittedWhenPendingFuture(t *testing.T) {
	k := cfPropCheck{t: t, property: "pending future row is committed"}
	cfPropForEach(func(c cfPropCase) {
		if !cfPropCommittedRow(c.In) {
			return
		}
		res := classifyCashflow(c.In)
		if res.Bucket != bucketCommitted {
			k.failf(c, res, "want committed")
		}
	})
}

func TestCfPropKindOverrideWins(t *testing.T) {
	k := cfPropCheck{t: t, property: "kind override sets the bucket"}
	cfPropForEach(func(c cfPropCase) {
		kind, set := cfPropKind(c.In)
		if cfPropCommittedRow(c.In) || !set {
			return
		}
		res := classifyCashflow(c.In)
		if want := cfPropKindBucket[kind]; res.Bucket != want {
			k.failf(c, res, "kind %q: want bucket %q", kind, want)
		}
	})
}

func TestCfPropIncomeSourcesWin(t *testing.T) {
	k := cfPropCheck{t: t, property: "income source credit on a bank account is income"}
	cfPropForEach(func(c cfPropCase) {
		if _, set := cfPropKind(c.In); set || cfPropCommittedRow(c.In) {
			return
		}
		if !cfPropIncomeSourceCredit(c.In) {
			return
		}
		res := classifyCashflow(c.In)
		want := cfPropSourceIncome[c.In.Row.SourceClass]
		if res.Bucket != bucketIncome || res.Category != want {
			k.failf(c, res, "want income with category %q", want)
		}
	})
}

func TestCfPropMoveClassesOnBank(t *testing.T) {
	k := cfPropCheck{t: t, property: "bank move classes resolve outside spending and income"}
	cfPropForEach(func(c cfPropCase) {
		if _, set := cfPropKind(c.In); set || cfPropCommittedRow(c.In) || c.In.AccountType != "BANK" {
			return
		}
		switch c.In.Row.SourceClass {
		case "", "own_connected", "own_elsewhere":
		default:
			return
		}
		var want cashflowBucket
		switch c.ClassName {
		case "card_payment", "investment_tax", "investment_move", "automatic_sweep":
			want = bucketMove
		case "investment_income":
			want = bucketInvestmentIncome
		default:
			return
		}
		res := classifyCashflow(c.In)
		if res.Bucket != want {
			k.failf(c, res, "want bucket %q", want)
		}
	})
}

func TestCfPropLiquidityVersusInvestment(t *testing.T) {
	k := cfPropCheck{t: t, property: "investment move sub depends on the liquidity marker, sweep never does"}
	cfPropForEach(func(c cfPropCase) {
		if _, set := cfPropKind(c.In); set || cfPropCommittedRow(c.In) || c.In.AccountType != "BANK" || cfPropIncomeSourceCredit(c.In) {
			return
		}
		if c.ClassName != "investment_move" && c.ClassName != "automatic_sweep" {
			return
		}
		res := classifyCashflow(c.In)
		if res.Bucket != bucketMove {
			k.failf(c, res, "want bucket move")
			return
		}
		if c.ClassName == "automatic_sweep" {
			if res.Sub != "automatic_sweep" {
				k.failf(c, res, "want sub automatic_sweep")
			}
			return
		}
		liquidity := len(c.In.Markers) > 0 && c.MarkerInDescription
		inbound := cfPropSignedValue(c.In) < 0
		var want string
		switch {
		case liquidity && inbound:
			want = "liquidity_in"
		case liquidity:
			want = "liquidity_out"
		case inbound:
			want = "investment_in"
		default:
			want = "investment_out"
		}
		if res.Sub != want {
			k.failf(c, res, "want sub %q", want)
		}
	})
}

func TestCfPropNotCountedYet(t *testing.T) {
	k := cfPropCheck{t: t, property: "own elsewhere or exchange rows are not counted yet"}
	cfPropForEach(func(c cfPropCase) {
		if !cfPropNotCountedRow(c.In) {
			return
		}
		res := classifyCashflow(c.In)
		kind, set := cfPropKind(c.In)
		if !set {
			if res.Bucket != bucketNotCounted {
				k.failf(c, res, "want not_counted_yet")
			}
			return
		}
		if res.Bucket != cfPropKindBucket[kind] {
			k.failf(c, res, "kind %q overrides: want bucket %q", kind, cfPropKindBucket[kind])
		}
	})
}

func TestCfPropBucketAndMonthAlwaysValid(t *testing.T) {
	known := map[cashflowBucket]bool{
		bucketIncome:           true,
		bucketSpending:         true,
		bucketMove:             true,
		bucketInvestmentIncome: true,
		bucketNotCounted:       true,
		bucketCommitted:        true,
	}
	k := cfPropCheck{t: t, property: "every case returns a known bucket and a YYYY-MM month without panicking"}
	cfPropForEach(func(c cfPropCase) {
		res, panicked := cfPropClassify(c.In)
		if panicked != nil {
			k.failf(c, res, "panic: %v", panicked)
			return
		}
		if !known[res.Bucket] {
			k.failf(c, res, "unknown bucket")
		}
		if _, err := time.Parse("2006-01", res.EffectiveMonth); err != nil || len(res.EffectiveMonth) != 7 {
			k.failf(c, res, "effective month %q is not YYYY-MM", res.EffectiveMonth)
		}
	})
}
