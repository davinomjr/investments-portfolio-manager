package services

import (
	"math"
	"testing"
	"time"
)

// Floors are about half of the counts measured on the full enumeration:
// all cases 3,032,640; month offset cases 2,246,400; reviewed cases 1,497,600;
// unknown or empty id on a bank account 13,056; on a card account 39,168.
const (
	cfPropFloorEveryCase   = 1500000
	cfPropFloorOffsetCases = 1100000
	cfPropFloorReviewCases = 740000
	cfPropFloorUnknownBank = 6500
	cfPropFloorUnknownCard = 19500
)

// The BRL amount when set, else the amount, in centavos; a card account flips the sign.
func cfPropExpectedCents(in cashflowInput) int64 {
	cents := int64(math.Round(cfPropSignedValue(in) * 100))
	if in.AccountType == "CREDIT" {
		cents = -cents
	}
	return cents
}

func cfPropOffset(in cashflowInput) int {
	if in.Override != nil && in.Override.MonthOffset != nil {
		return *in.Override.MonthOffset
	}
	return 0
}

// cfPropWithoutOverrideField returns a copy of the input whose override has one field cleared.
// The shared override pointer is never written, so other cases see the original value.
func cfPropWithoutOverrideField(in cashflowInput, clear func(o *cashflowOverride)) cashflowInput {
	override := *in.Override
	clear(&override)
	in.Override = &override
	return in
}

// cfPropBankRouted is a bank row that a source or ownership rule routes before the uncategorized fallback.
func cfPropBankRouted(in cashflowInput) bool {
	switch in.Row.SourceClass {
	case "own_connected", "own_elsewhere":
		return true
	case "":
		if in.Row.OwnTransfer {
			return true
		}
	}
	return cfPropIncomeSourceCredit(in)
}

func TestCfPropCentsFollowStoredSign(t *testing.T) {
	k := cfPropCheck{t: t, property: "cents are the BRL amount in centavos, with the card sign flipped"}
	cfPropForEach(func(c cfPropCase) {
		k.checked++
		res := classifyCashflow(c.In)
		if want := cfPropExpectedCents(c.In); res.Cents != want {
			k.failf(c, res, "cents %d: want %d", res.Cents, want)
		}
	})
	k.require(cfPropFloorEveryCase)
}

// The oracle models only month offsets -1, 0 and +1, the only values the generator produces;
// production maps any other offset to 0. Generated days 10, 20 and 28 fit every target month,
// so the oracle does not clamp the day.
func TestCfPropMonthFollowsOffset(t *testing.T) {
	k := cfPropCheck{t: t, property: "effective month and date are the row date shifted by the month offset"}
	seen := map[string]int{}
	cfPropForEach(func(c cfPropCase) {
		k.checked++
		res := classifyCashflow(c.In)
		date, err := time.Parse("2006-01-02", c.In.Row.Date)
		if err != nil {
			t.Fatalf("%s: generated date %q does not parse: %v", k.property, c.In.Row.Date, err)
		}
		want := time.Date(date.Year(), date.Month()+time.Month(cfPropOffset(c.In)), date.Day(), 0, 0, 0, 0, time.UTC)
		seen[want.Format("2006-01")]++
		if res.EffectiveMonth != want.Format("2006-01") {
			k.failf(c, res, "effective month %q: want %q", res.EffectiveMonth, want.Format("2006-01"))
		}
		if res.EffectiveDate != want.Format("2006-01-02") {
			k.failf(c, res, "effective date %q: want %q", res.EffectiveDate, want.Format("2006-01-02"))
		}
	})
	k.require(cfPropFloorEveryCase)
	for _, month := range []string{"2026-11", "2027-01"} {
		if seen[month] == 0 {
			t.Fatalf("%s: no case landed in %s, so the year rollover is untested", k.property, month)
		}
	}
}

func TestCfPropOffsetIsolated(t *testing.T) {
	k := cfPropCheck{t: t, property: "a month offset changes only the effective month and date"}
	cfPropForEach(func(c cfPropCase) {
		if c.In.Override == nil || c.In.Override.MonthOffset == nil {
			return
		}
		k.checked++
		res := classifyCashflow(c.In)
		want := classifyCashflow(cfPropWithoutOverrideField(c.In, func(o *cashflowOverride) { o.MonthOffset = nil }))
		res.EffectiveMonth, res.EffectiveDate = "", ""
		want.EffectiveMonth, want.EffectiveDate = "", ""
		if res != want {
			k.failf(c, res, "without the offset: want %+v", want)
		}
	})
	k.require(cfPropFloorOffsetCases)
}

func TestCfPropReviewedIsInert(t *testing.T) {
	k := cfPropCheck{t: t, property: "the reviewed flag changes nothing in the result"}
	cfPropForEach(func(c cfPropCase) {
		if c.In.Override == nil || c.In.Override.Reviewed == nil {
			return
		}
		k.checked++
		res := classifyCashflow(c.In)
		want := classifyCashflow(cfPropWithoutOverrideField(c.In, func(o *cashflowOverride) { o.Reviewed = nil }))
		if res != want {
			k.failf(c, res, "without reviewed: want %+v", want)
		}
	})
	k.require(cfPropFloorReviewCases)
}

func TestCfPropUnknownIDsUncategorized(t *testing.T) {
	k := cfPropCheck{t: t, property: "unknown or empty category id with no rule is uncategorized spending"}
	seen := map[string]int{}
	cfPropForEach(func(c cfPropCase) {
		id := c.In.Row.PluggyCategoryID
		if id != cfPropUnknownID && id != "" {
			return
		}
		if _, set := cfPropKind(c.In); set || cfPropCommittedRow(c.In) {
			return
		}
		if c.In.AccountType == "BANK" && cfPropBankRouted(c.In) {
			return
		}
		k.checked++
		seen[c.In.AccountType]++
		res, panicked := cfPropClassify(c.In)
		if panicked != nil {
			k.failf(c, res, "panic: %v", panicked)
			return
		}
		wantCategory := "Uncategorized"
		if c.In.Override != nil && c.In.Override.Category != "" {
			wantCategory = c.In.Override.Category
		}
		if res.Bucket != bucketSpending {
			k.failf(c, res, "want bucket %q", bucketSpending)
		}
		if res.ReviewReason != "uncategorized" {
			k.failf(c, res, "review reason %q: want %q", res.ReviewReason, "uncategorized")
		}
		if res.Category != wantCategory {
			k.failf(c, res, "category %q: want %q", res.Category, wantCategory)
		}
	})
	if seen["BANK"] < cfPropFloorUnknownBank {
		t.Fatalf("%s: checked %d bank cases, want at least %d", k.property, seen["BANK"], cfPropFloorUnknownBank)
	}
	if seen["CREDIT"] < cfPropFloorUnknownCard {
		t.Fatalf("%s: checked %d card cases, want at least %d", k.property, seen["CREDIT"], cfPropFloorUnknownCard)
	}
}
