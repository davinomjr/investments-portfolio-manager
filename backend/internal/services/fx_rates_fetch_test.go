package services

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// ptaxFake stands in for the Central Bank. It answers from its rates for the
// requested days and records every request URI.
type ptaxFake struct {
	mu       sync.Mutex
	rates    map[string]string // YYYY-MM-DD → buy text, as the service writes it
	status   int               // 0 → 200
	hang     bool              // true: wait until the client gives up
	requests []string
	extra    []string // raw items appended to every reply
}

func (f *ptaxFake) serve(w http.ResponseWriter, r *http.Request) {
	if f.hang {
		<-r.Context().Done()
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.URL.RequestURI())
	if f.status != 0 && f.status != http.StatusOK {
		w.WriteHeader(f.status)
		return
	}
	from := r.URL.Query().Get("@dataInicial")
	to := r.URL.Query().Get("@dataFinalCotacao")
	fromDay := strings.Trim(from, "'")
	toDay := strings.Trim(to, "'")
	parse := func(mdy string) string {
		parsed, err := time.Parse("01-02-2006", mdy)
		if err != nil {
			return ""
		}
		return parsed.Format("2006-01-02")
	}
	lo, hi := parse(fromDay), parse(toDay)
	var items []string
	for day := lo; day != "" && day <= hi; {
		if buy, ok := f.rates[day]; ok {
			items = append(items, fmt.Sprintf(`{"cotacaoCompra":%s,"cotacaoVenda":9.9,"dataHoraCotacao":"%s 13:07:31.17371"}`, buy, day))
		}
		next, _ := time.Parse("2006-01-02", day)
		day = next.AddDate(0, 0, 1).Format("2006-01-02")
	}
	items = append(items, f.extra...)
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"@odata.context":"x","value":[%s]}`, strings.Join(items, ","))
}

func (f *ptaxFake) setRates(rates map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rates = rates
}

func (f *ptaxFake) recorded() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...)
}

// ptaxURI is the exact request the service must send for a day range.
func ptaxURI(fromMDY, toMDY string) string {
	return "/olinda/servico/PTAX/versao/v1/odata/CotacaoDolarPeriodo(dataInicial=@dataInicial,dataFinalCotacao=@dataFinalCotacao)" +
		"?@dataInicial='" + fromMDY + "'&@dataFinalCotacao='" + toMDY + "'&$format=json&$select=cotacaoCompra,dataHoraCotacao"
}

// newFxEnv is an accounts job environment with one healthy item that has no
// accounts (the seeded rows are the test's own), and a fake Central Bank.
func newFxEnv(t *testing.T) (*accountsJobEnv, *ptaxFake) {
	t.Helper()
	env := newAccountsJobEnv(t, "item-a")
	env.fake.configure(func(f *accountsJobFake) {
		f.itemBody["item-a"] = accountsJobItemJSON("item-a", "UPDATED")
		f.accountsBody["item-a"] = accountsJobPage()
	})
	ptax := &ptaxFake{rates: map[string]string{}}
	srv := httptest.NewServer(http.HandlerFunc(ptax.serve))
	t.Cleanup(srv.Close)
	env.svc.fxBaseURL = srv.URL
	return env, ptax
}

func seedFxAccount(t *testing.T, env *accountsJobEnv, id, currency string) {
	t.Helper()
	if _, err := env.svc.DB.Exec(`INSERT INTO accounts (id, item_id, type, currency, synced_at) VALUES (?, 'item-a', 'BANK', ?, '2026-12-24T00:00:00Z')`, id, currency); err != nil {
		t.Fatalf("seed account: %v", err)
	}
}

func seedFxRow(t *testing.T, env *accountsJobEnv, id, accountID, date, currency string) {
	t.Helper()
	if _, err := env.svc.DB.Exec(`INSERT INTO transactions (id, account_id, date, amount, currency, type, status, synced_at)
		VALUES (?, ?, ?, 10, ?, 'CREDIT', 'POSTED', '2026-12-24T00:00:00Z')`, id, accountID, date, currency); err != nil {
		t.Fatalf("seed transaction: %v", err)
	}
}

func TestDollarRatesMakeNoRequestWithoutForeignDollarRow(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, env *accountsJobEnv)
	}{
		{name: "no rows at all", setup: func(t *testing.T, env *accountsJobEnv) {}},
		{name: "dollar row in a reais account", setup: func(t *testing.T, env *accountsJobEnv) {
			seedFxAccount(t, env, "acc-brl", "BRL")
			seedFxRow(t, env, "tx-1", "acc-brl", "2026-12-20", "USD")
		}},
		{name: "dollar row in an account with no currency read as reais", setup: func(t *testing.T, env *accountsJobEnv) {
			seedFxAccount(t, env, "acc-empty", "")
			seedFxRow(t, env, "tx-1", "acc-empty", "2026-12-20", "USD")
		}},
		{name: "reais row in a dollar account", setup: func(t *testing.T, env *accountsJobEnv) {
			seedFxAccount(t, env, "acc-usd", "USD")
			seedFxRow(t, env, "tx-1", "acc-usd", "2026-12-20", "BRL")
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env, ptax := newFxEnv(t)
			env.clock = time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
			tc.setup(t, env)
			out := env.runJob()
			if out.status != "completed" {
				t.Fatalf("status = %s, detail %q", out.status, out.detail)
			}
			if n := len(ptax.recorded()); n != 0 {
				t.Fatalf("central bank requests = %d, want 0", n)
			}
		})
	}
}

func TestDollarRatesRequestDatesOnlyFromSevenDaysBefore(t *testing.T) {
	env, ptax := newFxEnv(t)
	env.clock = time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
	seedFxAccount(t, env, "acc-usd", "USD")
	seedFxRow(t, env, "tx-1", "acc-usd", "2026-12-20", "USD")
	ptax.setRates(map[string]string{
		"2026-12-18": "5.68010",
		"2026-12-23": "5.67530",
	})
	if out := env.runJob(); out.status != "completed" {
		t.Fatalf("status = %s, detail %q", out.status, out.detail)
	}
	got := ptax.recorded()
	want := []string{ptaxURI("12-13-2026", "12-24-2026")}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("requests = %q, want %q", got, want)
	}
	lookup, ok, err := fxRateFor(context.Background(), env.svc.DB, "USD", "2026-12-20")
	if err != nil || !ok {
		t.Fatalf("lookup: ok %v err %v", ok, err)
	}
	// The 23rd is stored and dated after the row's day, so the rate is final.
	if lookup.Buy != "5.68010" || lookup.Date != "2026-12-18" || !lookup.Final {
		t.Fatalf("lookup = %+v, want 5.68010 of 2026-12-18 final", lookup)
	}
}

func TestDollarRatesEndUpOnOwnDayAcrossSyncs(t *testing.T) {
	env, ptax := newFxEnv(t)
	seedFxAccount(t, env, "acc-usd", "USD")
	seedFxRow(t, env, "tx-1", "acc-usd", "2026-12-24", "USD")
	ctx := context.Background()

	// Morning of the 24th: the day's rate is not published yet.
	env.clock = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	ptax.setRates(map[string]string{"2026-12-23": "5.10000"})
	if out := env.runJob(); out.status != "completed" {
		t.Fatalf("morning run: %s %q", out.status, out.detail)
	}
	before, _, _ := fxRateFor(ctx, env.svc.DB, "USD", "2026-12-24")
	if before.Buy != "5.10000" || before.Final {
		t.Fatalf("before publication = %+v, want provisional 5.10000", before)
	}

	// Afternoon of the 24th: the day's rate is out and is fetched from the day after the last covered one.
	env.clock = time.Date(2026, 12, 24, 18, 0, 0, 0, time.UTC)
	ptax.setRates(map[string]string{"2026-12-23": "5.10000", "2026-12-24": "5.20000"})
	if out := env.runJob(); out.status != "completed" {
		t.Fatalf("afternoon run: %s %q", out.status, out.detail)
	}
	after, _, _ := fxRateFor(ctx, env.svc.DB, "USD", "2026-12-24")
	if after.Buy != "5.20000" || after.Date != "2026-12-24" || !after.Final {
		t.Fatalf("after publication = %+v, want final 5.20000 of 24th", after)
	}

	// The 25th: a stored rate never changes, even if the service now says otherwise.
	env.clock = time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	ptax.setRates(map[string]string{"2026-12-23": "7.00000", "2026-12-24": "7.00000"})
	if out := env.runJob(); out.status != "completed" {
		t.Fatalf("next day run: %s %q", out.status, out.detail)
	}
	kept, _, _ := fxRateFor(ctx, env.svc.DB, "USD", "2026-12-24")
	if kept.Buy != "5.20000" {
		t.Fatalf("stored rate changed to %s", kept.Buy)
	}

	want := []string{
		ptaxURI("12-17-2026", "12-24-2026"),
		ptaxURI("12-24-2026", "12-24-2026"),
		ptaxURI("12-25-2026", "12-25-2026"),
	}
	if got := ptax.recorded(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("requests = %q, want %q", got, want)
	}
}

func TestDollarRatesFailureOnlyInJobDetail(t *testing.T) {
	tests := []struct {
		name  string
		fake  func(f *ptaxFake)
		setup func()
	}{
		{name: "non-200 reply", fake: func(f *ptaxFake) { f.status = http.StatusInternalServerError }},
		{name: "timeout", fake: func(f *ptaxFake) { f.hang = true }, setup: func() {
			old := fxRatesTimeout
			fxRatesTimeout = 50 * time.Millisecond
			t.Cleanup(func() { fxRatesTimeout = old })
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.setup != nil {
				tc.setup()
			}
			env, ptax := newFxEnv(t)
			env.clock = time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
			seedFxAccount(t, env, "acc-usd", "USD")
			seedFxRow(t, env, "tx-1", "acc-usd", "2026-12-20", "USD")
			tc.fake(ptax)
			out := env.runJob()
			if out.status != "completed" {
				t.Fatalf("status = %s, want completed (detail %q)", out.status, out.detail)
			}
			if !strings.Contains(out.detail, pluggyAccountsJobRatesFailed) {
				t.Fatalf("detail %q lacks the rates text", out.detail)
			}
			for _, leak := range []string{"olinda", "CotacaoDolar", "2026", "5.", "tx-1", "acc-usd"} {
				if strings.Contains(out.detail, leak) {
					t.Fatalf("detail %q leaks %q", out.detail, leak)
				}
			}
		})
	}
}

func TestDollarRatesRunAfterAnUnhealthyItem(t *testing.T) {
	env, ptax := newFxEnv(t)
	env.fake.configure(func(f *accountsJobFake) { f.itemStatus["item-a"] = http.StatusInternalServerError })
	env.clock = time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
	seedFxAccount(t, env, "acc-usd", "USD")
	seedFxRow(t, env, "tx-1", "acc-usd", "2026-12-20", "USD")
	ptax.setRates(map[string]string{"2026-12-18": "5.68010"})
	out := env.runJob()
	if out.status != "failed" {
		t.Fatalf("status = %s, want failed by the item", out.status)
	}
	if n := len(ptax.recorded()); n != 1 {
		t.Fatalf("central bank requests = %d, want 1 even though an item failed", n)
	}
	if strings.Contains(out.detail, pluggyAccountsJobRatesFailed) {
		t.Fatalf("rates text in detail %q although the fetch worked", out.detail)
	}
}

// ratesDownURL stands in for the Central Bank with a host that always fails. Test services get it by default,
// so no test sends a rate request outside the test process.
func ratesDownURL(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}
