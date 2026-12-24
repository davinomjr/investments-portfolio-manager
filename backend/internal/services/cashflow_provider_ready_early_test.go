package services

import (
	"context"
	"testing"
)

// A dollar row before the first bank month needs no rate: the gate is still open when the other conditions hold.
func TestProviderReadyIgnoresRateBeforeFirstBankMonth(t *testing.T) {
	svc := seedReady(t, readyOpts{})
	insertReadyRow(t, svc, "tx-early-1", readyDollarAcc, "2026-11-20", "Card purchase", "DEBIT")
	facts, err := svc.providerReadyFactsFor(context.Background(), readyItem, readyActivated, readyNow)
	if err != nil {
		t.Fatalf("providerReadyFactsFor: %v", err)
	}
	if facts.RatesMissing != 0 || !facts.ready() {
		t.Errorf("row before the first bank month: rates missing %d, ready %v; want 0 and ready (facts %+v)", facts.RatesMissing, facts.ready(), facts)
	}
}

// The same row after the first bank month has no rate, so the gate stays closed.
func TestProviderReadyCountsRateAfterFirstBankMonth(t *testing.T) {
	svc := seedReady(t, readyOpts{})
	insertReadyRow(t, svc, "tx-late-2", readyDollarAcc, "2026-12-20", "Card purchase", "DEBIT")
	facts, err := svc.providerReadyFactsFor(context.Background(), readyItem, readyActivated, readyNow)
	if err != nil {
		t.Fatalf("providerReadyFactsFor: %v", err)
	}
	if facts.RatesMissing != 1 || facts.ready() {
		t.Errorf("row after the first bank month: rates missing %d, ready %v; want 1 and not ready", facts.RatesMissing, facts.ready())
	}
}
