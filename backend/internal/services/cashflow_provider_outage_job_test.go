package services

import (
	"strings"
	"testing"
	"time"
)

// The outage rule reads when the transactions were last fetched completely. The accounts sync
// refreshes synced_at on every run, so a rule reading synced_at would never see an outage.
func TestAccountsJobProviderOutageReadsLastCompleteFetch(t *testing.T) {
	env := newAccountsJobEnv(t, accJobItemA, accJobItemB)
	env.svc.Config.Cashflow.ProviderItemID = accJobItemA
	accountsJobWorld(env)
	if out := env.runJob(); out.status != "completed" || out.err != nil {
		t.Fatalf("first run: status=%q err=%v detail=%q, want completed", out.status, out.err, out.detail)
	}

	env.clock = env.clock.Add(90 * 24 * time.Hour)
	mark := len(env.fake.recorded())
	if out := env.runJob(); out.status != "completed" || out.err != nil {
		t.Fatalf("second run: status=%q err=%v detail=%q, want completed", out.status, out.err, out.detail)
	}
	from := requestsTo(env.fake.recorded()[mark:], "txfrom:")

	for _, acc := range []string{accJobBankA, accJobCardA} {
		got := requestsTo(from, "txfrom:"+acc+":")
		if len(got) == 0 {
			t.Fatalf("no transactions request for provider account %s on the second run", acc)
		}
		for _, r := range got {
			if !strings.HasSuffix(r, ":") {
				t.Errorf("provider account %s request %q, want a full fetch with no dateFrom", acc, r)
			}
		}
	}
	got := requestsTo(from, "txfrom:"+accJobBankB+":")
	if len(got) == 0 {
		t.Fatalf("no transactions request for bank account %s on the second run", accJobBankB)
	}
	for _, r := range got {
		if strings.HasSuffix(r, ":") {
			t.Errorf("bank account %s request %q, want the windowed fetch", accJobBankB, r)
		}
	}
}
