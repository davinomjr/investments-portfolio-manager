package services

import (
	"context"
	"testing"
	"time"
)

// connectorRates answers the two rate services; a test changes their statuses to make one fail.
type connectorRates struct{ first, second int }

func connectorRateService(t *testing.T) (*Service, *connectorRates, *connectorClock) {
	t.Helper()
	rates := &connectorRates{first: 200, second: 200}
	svc := newQuoteTestService(t, &fakeTransport{hits: map[string]int{}, routes: map[string]func() (int, string){
		"awesomeapi":  func() (int, string) { return rates.first, `{"USDBRL":{"bid":"5.25"}}` },
		"frankfurter": func() (int, string) { return rates.second, `{"rates":{"BRL":5.75}}` },
	}})
	return svc, rates, newConnectorClock(svc, connectorStart)
}

func checkConnectorRate(t *testing.T, got, want dollarRate) {
	t.Helper()
	if got.Rate != want.Rate || got.Source != want.Source || !got.FetchedAt.Equal(want.FetchedAt) || got.Old != want.Old {
		t.Fatalf("rate=%+v want %+v", got, want)
	}
}

func TestConnectorRateIsOldAfterAnHour(t *testing.T) {
	cases := []struct {
		name  string
		after time.Duration
		old   bool
	}{
		{"59 minutes", 59 * time.Minute, false},
		{"one hour", time.Hour, false},
		{"just over one hour", time.Hour + time.Nanosecond, true},
		{"61 minutes", 61 * time.Minute, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc, _, clock := connectorRateService(t)
			svc.getUSDToBRL(context.Background())
			clock.set(connectorStart.Add(c.after))
			checkConnectorRate(t, svc.currentDollarRate(), dollarRate{Rate: 5.25, Source: "awesomeapi", FetchedAt: connectorStart, Old: c.old})
		})
	}
}

func TestConnectorRateNamesItsSource(t *testing.T) {
	cases := []struct {
		name          string
		first, second int
		want          dollarRate
	}{
		{"first service", 200, 200, dollarRate{Rate: 5.25, Source: "awesomeapi"}},
		{"second service", 503, 200, dollarRate{Rate: 5.75, Source: "frankfurter"}},
	}
	svc, rates, clock := connectorRateService(t)
	// One service in turn, so each answer must replace the source left by the one before.
	for i, c := range append(cases, cases[0]) {
		at := connectorStart.Add(time.Duration(i) * 2 * time.Hour)
		clock.set(at)
		rates.first, rates.second = c.first, c.second
		svc.getUSDToBRL(context.Background())
		c.want.FetchedAt = at
		t.Run(c.name, func(t *testing.T) { checkConnectorRate(t, svc.currentDollarRate(), c.want) })
	}
}

func TestConnectorRateKeptAfterAFailedFetch(t *testing.T) {
	cases := []struct {
		name  string
		first int
		want  dollarRate
	}{
		{"from the first service", 200, dollarRate{Rate: 5.25, Source: "awesomeapi", FetchedAt: connectorStart, Old: true}},
		{"from the second service", 503, dollarRate{Rate: 5.75, Source: "frankfurter", FetchedAt: connectorStart, Old: true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc, rates, clock := connectorRateService(t)
			rates.first = c.first
			svc.getUSDToBRL(context.Background())
			rates.first, rates.second = 503, 503
			clock.set(connectorStart.Add(2 * time.Hour))
			if got := svc.getUSDToBRL(context.Background()); got != c.want.Rate {
				t.Fatalf("page rate=%v want %v", got, c.want.Rate)
			}
			checkConnectorRate(t, svc.currentDollarRate(), c.want)
		})
	}
}

func TestConnectorRateWithoutAnEarlierFetch(t *testing.T) {
	svc, rates, _ := connectorRateService(t)
	rates.first, rates.second = 503, 503
	if got := svc.getUSDToBRL(context.Background()); got != 5.5 {
		t.Fatalf("page rate=%v want 5.5", got)
	}
	checkConnectorRate(t, svc.currentDollarRate(), dollarRate{Rate: 5.5, Source: "fixed_estimate"})
}

func TestConnectorRateAfterARestart(t *testing.T) {
	before, rates, _ := connectorRateService(t)
	before.getUSDToBRL(context.Background())

	after := New(before.DB, before.Config)
	after.Client = before.Client
	newConnectorClock(after, connectorStart.Add(time.Minute))
	rates.first, rates.second = 503, 503
	want := dollarRate{Rate: 5.5, Source: "fixed_estimate"}
	checkConnectorRate(t, after.currentDollarRate(), want)
	if got := after.getUSDToBRL(context.Background()); got != 5.5 {
		t.Fatalf("page rate=%v want 5.5", got)
	}
	checkConnectorRate(t, after.currentDollarRate(), want)
}

func TestConnectorRateEstimateIsNeverOldOrDated(t *testing.T) {
	cases := []struct {
		name  string
		after time.Duration
		fetch bool
	}{
		{"before any fetch", 0, false},
		{"long before any fetch", 48 * time.Hour, false},
		{"at a failed fetch", 0, true},
		{"long after a failed fetch", 48 * time.Hour, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc, rates, clock := connectorRateService(t)
			rates.first, rates.second = 503, 503
			if c.fetch {
				svc.getUSDToBRL(context.Background())
			}
			clock.set(connectorStart.Add(c.after))
			got := svc.currentDollarRate()
			if got.Old || !got.FetchedAt.IsZero() || got.Source != "fixed_estimate" {
				t.Fatalf("estimate=%+v", got)
			}
		})
	}
}
