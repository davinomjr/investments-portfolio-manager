package cashflowfake

import "testing"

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

func TestParseScenarioInvested(t *testing.T) {
	got, err := ParseScenario(string(ScenarioInvested))
	if err != nil || got != ScenarioInvested {
		t.Fatalf("got %q, %v; want %q", got, err, ScenarioInvested)
	}
}
