package services

import (
	"context"
	"net/http"
	"testing"
)

// The detailed accounts sync reports the accounts it wrote (id, type and
// subtype only) and the id-less count, and the PR 6 wrapper returns the same
// own-document set. Fake data only.
func TestAccountsSyncDetailedReportsWrittenAccounts(t *testing.T) {
	fake := &pluggyAccountsSyncFake{
		accountsPages: map[int]string{1: `{"page":1,"total":3,"totalPages":1,"results":[
			{"id":"acc-bank-ba01","type":"BANK","subtype":"CHECKING_ACCOUNT","name":"Conta Fake","taxNumber":"111.111.111-11","currencyCode":"BRL","balance":10},
			{"id":"","type":"CREDIT","subtype":"CREDIT_CARD","name":"Sem Id Fake"},
			{"id":"acc-card-ca02","type":"CREDIT","subtype":"CREDIT_CARD","name":"Cartao Fake","currencyCode":"BRL"}
		]}`},
	}
	srv := newPluggyAccountsSyncFakeServer(t, fake)
	svc := newAccountsSyncService(t, srv)

	res, err := svc.syncPluggyAccountsForItemDetailed(context.Background(), srv.Client(), "k", "item-1", "2026-12-18T12:00:00Z")
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	assertOwnDocuments(t, res.OwnDocs, "11111111111")
	want := []pluggyAccountRef{
		{ID: "acc-bank-ba01", Type: "BANK", Subtype: "CHECKING_ACCOUNT"},
		{ID: "acc-card-ca02", Type: "CREDIT", Subtype: "CREDIT_CARD"},
	}
	if len(res.Accounts) != len(want) {
		t.Fatalf("Accounts=%+v, want %+v", res.Accounts, want)
	}
	for i := range want {
		if res.Accounts[i] != want[i] {
			t.Errorf("Accounts[%d]=%+v, want %+v", i, res.Accounts[i], want[i])
		}
	}
	if res.SkippedNoID != 1 {
		t.Errorf("SkippedNoID=%d, want 1", res.SkippedNoID)
	}

	// The PR 6 wrapper keeps its contract: the same own-document set.
	docs, err := svc.syncPluggyAccountsForItem(context.Background(), srv.Client(), "k", "item-1", "2026-12-18T12:00:00Z")
	if err != nil {
		t.Fatalf("wrapper sync: %v", err)
	}
	assertOwnDocuments(t, docs, "11111111111")
}

func TestAccountsSyncDetailedFailureReturnsZeroResult(t *testing.T) {
	fake := &pluggyAccountsSyncFake{accountsStatus: http.StatusInternalServerError, accountsBody: `{"detail":"fake secret body"}`}
	srv := newPluggyAccountsSyncFakeServer(t, fake)
	svc := newAccountsSyncService(t, srv)

	res, err := svc.syncPluggyAccountsForItemDetailed(context.Background(), srv.Client(), "k", "item-1", "2026-12-18T12:00:00Z")
	if err == nil {
		t.Fatal("want an error for a 500 response")
	}
	if res.OwnDocs != nil || res.Accounts != nil || res.SkippedNoID != 0 {
		t.Errorf("failed sync returned %+v, want the zero result", res)
	}
	if n := syncedAccountsCount(t, svc); n != 0 {
		t.Errorf("accounts rows=%d after a failed sync, want 0", n)
	}
}
