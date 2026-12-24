package cashflowfake

import (
	"testing"
	"time"
)

// The invested scenario adds one more than a page of Put In rows and one
// redemption to this month, on top of the healthy data.
func TestInvestedScenarioAddsBothDirections(t *testing.T) {
	healthy := dataScenarioSummary(t, ScenarioHealthy)
	invested := dataScenarioSummary(t, ScenarioInvested)

	wantPutIn := int64(investedPutInCount) * -investedPutInCents
	if got := invested.ThisMonth.InvestedAppliedCents - healthy.ThisMonth.InvestedAppliedCents; got != wantPutIn {
		t.Fatalf("put in added = %d, want %d", got, wantPutIn)
	}
	if got := invested.ThisMonth.InvestedRedeemedCents - healthy.ThisMonth.InvestedRedeemedCents; got != investedOutCents {
		t.Fatalf("taken out added = %d, want %d", got, investedOutCents)
	}
}

// The last full month gets one redemption, and nothing else in the invested
// scenario touches it, so its net rises by exactly that amount less.
func TestInvestedScenarioRedeemsInLastFullMonth(t *testing.T) {
	now := time.Now().In(brt)
	lastFull := time.Date(now.Year(), now.Month()-1, 1, 0, 0, 0, 0, brt).Format("2006-01")

	healthy := dataScenarioSummary(t, ScenarioHealthy)
	invested := dataScenarioSummary(t, ScenarioInvested)

	before, okBefore := healthy.MonthReview[lastFull]
	after, okAfter := invested.MonthReview[lastFull]
	if !okBefore || !okAfter {
		t.Fatalf("month review for %s missing: healthy=%v invested=%v", lastFull, okBefore, okAfter)
	}
	if got := after.InvestedNetCents - before.InvestedNetCents; got != -investedOutCents {
		t.Fatalf("last month net changed by %d, want %d", got, -investedOutCents)
	}
}

func TestParseScenarioInvested(t *testing.T) {
	got, err := ParseScenario(string(ScenarioInvested))
	if err != nil || got != ScenarioInvested {
		t.Fatalf("got %q, %v; want %q", got, err, ScenarioInvested)
	}
}
