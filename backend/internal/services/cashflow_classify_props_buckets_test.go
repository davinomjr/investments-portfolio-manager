package services

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Measured counts on the full enumeration were 606528, 1916928, 63648, 73440, 29376, 155520 and 3032640.
const (
	cfPropFloorCommitted  = 300000
	cfPropFloorKind       = 950000
	cfPropFloorIncome     = 30000
	cfPropFloorMove       = 35000
	cfPropFloorLiquidity  = 14000
	cfPropFloorNotCounted = 75000
	cfPropFloorAll        = 1500000
)

// cfPropCheck counts the cases a property checks, reports each failing case, and
// stops the test after five failures.
type cfPropCheck struct {
	t        *testing.T
	property string
	checked  int
	failures int
}

func (k *cfPropCheck) failf(c cfPropCase, res cashflowResult, format string, args ...any) {
	k.t.Helper()
	k.failures++
	k.t.Errorf("%s: %s: bucket %q sub %q category %q: %s",
		k.property, cfPropDescribe(c), res.Bucket, res.Sub, res.Category, fmt.Sprintf(format, args...))
	if k.failures == 5 {
		k.t.Fatalf("%s: stopping after 5 failures", k.property)
	}
}

// require fails when fewer cases were checked than floor, so a filter that matches nothing cannot pass.
func (k *cfPropCheck) require(floor int) {
	k.t.Helper()
	if k.checked < floor {
		k.t.Fatalf("%s: checked %d cases, want at least %d", k.property, k.checked, floor)
	}
}

// cfPropDescribe names every field a failure depends on.
func cfPropDescribe(c cfPropCase) string {
	in := c.In
	kind := "none"
	if in.Override != nil && in.Override.Kind != nil {
		kind = *in.Override.Kind
	}
	category, offset := "", "none"
	if in.Override != nil {
		category = in.Override.Category
		if in.Override.MonthOffset != nil {
			offset = strconv.Itoa(*in.Override.MonthOffset)
		}
	}
	brl := "nil"
	if in.Row.AmountAccountCurrency != nil {
		brl = strconv.FormatFloat(*in.Row.AmountAccountCurrency, 'f', 2, 64)
	}
	return fmt.Sprintf("class %q (id %q) account %s source %q kind %s status %s date %s row type %s own transfer %t amount %.2f brl %s markers %q marker in description %t override category %q month offset %s",
		c.ClassName, in.Row.PluggyCategoryID, in.AccountType, in.Row.SourceClass, kind,
		in.Row.Status, in.Row.Date, in.Row.Type, in.Row.OwnTransfer, in.Row.Amount, brl,
		in.Markers, c.MarkerInDescription, category, offset)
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

// cfPropRealMarker reports whether any configured marker is non-blank. A blank marker matches nothing.
func cfPropRealMarker(markers []string) bool {
	for _, m := range markers {
		if strings.TrimSpace(m) != "" {
			return true
		}
	}
	return false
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

// Floors are about half of the counts measured on the full enumeration.
func TestCfPropCommittedWhenPendingFuture(t *testing.T) {
	k := cfPropCheck{t: t, property: "pending future row is committed"}
	cfPropForEach(func(c cfPropCase) {
		if !cfPropCommittedRow(c.In) {
			return
		}
		k.checked++
		res := classifyCashflow(c.In)
		if res.Bucket != bucketCommitted {
			k.failf(c, res, "want committed")
		}
	})
	k.require(cfPropFloorCommitted)
}

func TestCfPropKindOverrideWins(t *testing.T) {
	k := cfPropCheck{t: t, property: "kind override sets the bucket"}
	cfPropForEach(func(c cfPropCase) {
		kind, set := cfPropKind(c.In)
		if cfPropCommittedRow(c.In) || !set {
			return
		}
		k.checked++
		res := classifyCashflow(c.In)
		if want := cfPropKindBucket[kind]; res.Bucket != want {
			k.failf(c, res, "kind %q: want bucket %q", kind, want)
		}
	})
	k.require(cfPropFloorKind)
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
		k.checked++
		res := classifyCashflow(c.In)
		want := cfPropSourceIncome[c.In.Row.SourceClass]
		if res.Bucket != bucketIncome || res.Category != want {
			k.failf(c, res, "want income with category %q", want)
		}
	})
	k.require(cfPropFloorIncome)
}

// Only the income-source credit is excluded, so bank debits carrying an income source are checked too.
func TestCfPropMoveClassesOnBank(t *testing.T) {
	k := cfPropCheck{t: t, property: "bank move classes resolve outside spending and income"}
	cfPropForEach(func(c cfPropCase) {
		if _, set := cfPropKind(c.In); set || cfPropCommittedRow(c.In) || c.In.AccountType != "BANK" {
			return
		}
		if cfPropIncomeSourceCredit(c.In) {
			return
		}
		var want cashflowBucket
		switch c.ClassName {
		case cfPropClassCardPayment, cfPropClassInvestmentTax, cfPropClassInvestmentMove, cfPropClassAutomaticSweep:
			want = bucketMove
		case cfPropClassInvestmentIncome:
			want = bucketInvestmentIncome
		default:
			return
		}
		k.checked++
		res := classifyCashflow(c.In)
		if res.Bucket != want {
			k.failf(c, res, "want bucket %q", want)
		}
	})
	k.require(cfPropFloorMove)
}

func TestCfPropLiquidityVersusInvestment(t *testing.T) {
	k := cfPropCheck{t: t, property: "investment move sub depends on a real liquidity marker, sweep never does"}
	subs := map[string]int{}
	cfPropForEach(func(c cfPropCase) {
		if _, set := cfPropKind(c.In); set || cfPropCommittedRow(c.In) || c.In.AccountType != "BANK" || cfPropIncomeSourceCredit(c.In) {
			return
		}
		if c.ClassName != cfPropClassInvestmentMove && c.ClassName != cfPropClassAutomaticSweep {
			return
		}
		k.checked++
		res := classifyCashflow(c.In)
		if res.Bucket != bucketMove {
			k.failf(c, res, "want bucket move")
			return
		}
		if c.ClassName == cfPropClassAutomaticSweep {
			if res.Sub != "automatic_sweep" {
				k.failf(c, res, "want sub automatic_sweep")
			}
			return
		}
		liquidity := cfPropRealMarker(c.In.Markers) && c.MarkerInDescription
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
		subs[want]++
		if res.Sub != want {
			k.failf(c, res, "want sub %q", want)
		}
	})
	k.require(cfPropFloorLiquidity)
	for _, sub := range []string{"liquidity_in", "liquidity_out", "investment_in", "investment_out"} {
		if subs[sub] == 0 {
			t.Fatalf("%s: no case exercised sub %q", k.property, sub)
		}
	}
}

func TestCfPropNotCountedYet(t *testing.T) {
	k := cfPropCheck{t: t, property: "own elsewhere or exchange rows are not counted yet"}
	cfPropForEach(func(c cfPropCase) {
		if !cfPropNotCountedRow(c.In) {
			return
		}
		k.checked++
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
	k.require(cfPropFloorNotCounted)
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
		k.checked++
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
	k.require(cfPropFloorAll)
}
