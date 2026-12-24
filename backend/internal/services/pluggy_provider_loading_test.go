package services

import (
	"strings"
	"testing"
	"time"
)

// setItemStatus sets the status Pluggy reports for one item in the fake.
func setItemStatus(env *accountsJobEnv, itemID, status string) {
	env.fake.configure(func(f *accountsJobFake) {
		f.itemBody[itemID] = accountsJobItemJSON(itemID, status)
	})
}

// fullFetchesSince reports, for one account, how many transactions requests recorded after mark were full fetches
// and how many were windowed.
func fullFetchesSince(env *accountsJobEnv, mark int, account string) (full, windowed int) {
	for _, r := range requestsTo(env.fake.recorded()[mark:], "txfrom:"+account+":") {
		if strings.HasSuffix(r, ":") {
			full++
		} else {
			windowed++
		}
	}
	return full, windowed
}

// A fetch while the provider item is still loading keeps its rows but is not the complete history, so the next
// sync, once the item is UPDATED, fetches in full again.
func TestProviderFetchWhileLoadingIsNotComplete(t *testing.T) {
	env := newAccountsJobEnv(t, accJobItemA, accJobItemB)
	env.svc.Config.Cashflow.ProviderItemID = accJobItemA
	accountsJobWorld(env)
	setItemStatus(env, accJobItemA, "UPDATING")

	if out := env.runJob(); out.status != "completed" || out.err != nil {
		t.Fatalf("loading run: status=%q err=%v detail=%q, want completed", out.status, out.err, out.detail)
	}
	for _, acc := range []string{accJobBankA, accJobCardA} {
		if env.accountHistory(acc) {
			t.Errorf("history_complete_at set for provider account %s by a fetch while the item was loading", acc)
		}
	}
	if !env.accountHistory(accJobBankB) {
		t.Errorf("bank account history_complete_at is NULL after a completed run; bank items must be unchanged")
	}

	env.clock = env.clock.Add(24 * time.Hour)
	setItemStatus(env, accJobItemA, "UPDATED")
	mark := len(env.fake.recorded())
	if out := env.runJob(); out.status != "completed" || out.err != nil {
		t.Fatalf("updated run: status=%q err=%v detail=%q, want completed", out.status, out.err, out.detail)
	}
	for _, acc := range []string{accJobBankA, accJobCardA} {
		full, windowed := fullFetchesSince(env, mark, acc)
		if full == 0 || windowed != 0 {
			t.Errorf("updated run for %s: full=%d windowed=%d, want a full fetch only", acc, full, windowed)
		}
		if !env.accountHistory(acc) {
			t.Errorf("history_complete_at for %s still NULL after the updated run", acc)
		}
	}
}

// After a long outage, a sync while the provider item is loading must not record the outage as recovered: the
// next UPDATED sync still fetches in full, while the bank item keeps its window.
func TestProviderOutageFetchWhileLoadingStaysOpen(t *testing.T) {
	env := newAccountsJobEnv(t, accJobItemA, accJobItemB)
	env.svc.Config.Cashflow.ProviderItemID = accJobItemA
	accountsJobWorld(env)
	if out := env.runJob(); out.status != "completed" || out.err != nil {
		t.Fatalf("first run: status=%q err=%v detail=%q, want completed", out.status, out.err, out.detail)
	}
	var lastBefore string
	if err := env.svc.DB.QueryRow(`SELECT COALESCE(last_complete_fetch_at, '') FROM accounts WHERE id = ?`, accJobBankA).Scan(&lastBefore); err != nil {
		t.Fatal(err)
	}

	env.clock = env.clock.Add(90 * 24 * time.Hour)
	setItemStatus(env, accJobItemA, "UPDATING")
	mark := len(env.fake.recorded())
	if out := env.runJob(); out.status != "completed" || out.err != nil {
		t.Fatalf("outage run while loading: status=%q err=%v detail=%q, want completed", out.status, out.err, out.detail)
	}
	if full, _ := fullFetchesSince(env, mark, accJobBankA); full == 0 {
		t.Errorf("provider account not fetched in full after a 90-day outage")
	}
	if _, windowed := fullFetchesSince(env, mark, accJobBankB); windowed == 0 {
		t.Errorf("bank account lost its window during the outage run")
	}
	var lastAfter string
	if err := env.svc.DB.QueryRow(`SELECT COALESCE(last_complete_fetch_at, '') FROM accounts WHERE id = ?`, accJobBankA).Scan(&lastAfter); err != nil {
		t.Fatal(err)
	}
	if lastAfter != lastBefore {
		t.Errorf("last_complete_fetch_at moved from %q to %q by a fetch while loading", lastBefore, lastAfter)
	}
	if env.accountHistory(accJobBankA) {
		t.Errorf("history_complete_at for the provider account still set after a fetch while loading")
	}

	env.clock = env.clock.Add(24 * time.Hour)
	setItemStatus(env, accJobItemA, "UPDATED")
	mark = len(env.fake.recorded())
	if out := env.runJob(); out.status != "completed" || out.err != nil {
		t.Fatalf("updated run: status=%q err=%v detail=%q, want completed", out.status, out.err, out.detail)
	}
	if full, windowed := fullFetchesSince(env, mark, accJobBankA); full == 0 || windowed != 0 {
		t.Errorf("updated run after the loading run: full=%d windowed=%d, want a full fetch", full, windowed)
	}
}
