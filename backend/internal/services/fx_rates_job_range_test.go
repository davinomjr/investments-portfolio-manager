package services

import (
	"context"
	"strings"
	"testing"
	"time"
)

// The request ends on the BRT day: 01:00 UTC on the 24th is still the 23rd in Brasília.
func TestDollarRatesRequestEndsOnBRTDay(t *testing.T) {
	env, ptax := newFxEnv(t)
	env.clock = time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)
	seedFxAccount(t, env, "acc-usd", "USD")
	seedFxRow(t, env, "tx-1", "acc-usd", "2026-12-20", "USD")
	if out := env.runJob(); out.status != "completed" {
		t.Fatalf("status = %s, detail %q", out.status, out.detail)
	}
	want := []string{ptaxURI("12-13-2026", "12-23-2026")}
	if got := ptax.recorded(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("requests = %q, want %q", got, want)
	}
}

// A reply with a rate dated after the requested days refuses the whole reply: nothing is stored and the detail says so.
func TestDollarRatesRefuseReplyWithRateOutsideRange(t *testing.T) {
	env, ptax := newFxEnv(t)
	env.clock = time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
	seedFxAccount(t, env, "acc-usd", "USD")
	seedFxRow(t, env, "tx-1", "acc-usd", "2026-12-20", "USD")
	ptax.setRates(map[string]string{"2026-12-20": "5.68010"})
	ptax.extra = []string{`{"cotacaoCompra":5.1,"cotacaoVenda":9.9,"dataHoraCotacao":"2062-12-21 13:07:31.17371"}`}
	out := env.runJob()
	if !strings.Contains(out.detail, "exchange rates not updated") {
		t.Fatalf("detail %q, want the rates failure", out.detail)
	}
	var stored int
	if err := env.svc.DB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM fx_rates`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 0 {
		t.Fatalf("stored rates = %d, want 0", stored)
	}
	if _, covered, err := readFxCoverage(context.Background(), env.svc.DB, "USD"); err != nil || covered {
		t.Fatalf("coverage covered=%v err=%v, want none", covered, err)
	}
}
