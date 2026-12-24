package services

import (
	"testing"

	"investments-portfolio-manager/backend/internal/testfixture"
)

const heldOwnDoc = "333.333.333-33"

// The held-out provider item is out of every figure, its bank account's document included. Its
// BRL account must not make that counterparty an own transfer. The control pays the other item's own document.
func TestAccountsJobHeldProviderDocumentStaysOutOfOwnSet(t *testing.T) {
	env := newAccountsJobEnv(t, accJobItemA, accJobItemB)
	env.svc.Config.Cashflow.ProviderItemID = accJobItemB
	accountsJobWorld(env)
	env.fake.configure(func(f *accountsJobFake) {
		f.accountsBody[accJobItemB] = accountsJobPage(accountsJobBankJSON(accJobBankB, heldOwnDoc))
		f.txPages[accJobBankA] = map[string]string{"": accountsJobTxPage("",
			heldOwnTx(t, "tx-held-doc-1", heldOwnDoc),
			heldOwnTx(t, "tx-own-doc-1", accJobCPF))}
	})

	out := env.runJob()
	if out.status != "completed" || out.err != nil {
		t.Fatalf("status=%q err=%v detail=%q, want completed", out.status, out.err, out.detail)
	}
	if got := env.ownTransfer("tx-held-doc-1"); got != 0 {
		t.Errorf("own_transfer for a counterparty known only through the held-out item = %d, want 0", got)
	}
	if got := env.ownTransfer("tx-own-doc-1"); got != 1 {
		t.Errorf("control: own_transfer for the other item's own document = %d, want 1", got)
	}
}

func heldOwnTx(t *testing.T, id, doc string) string {
	t.Helper()
	body, err := testfixture.FullPluggyTransaction(t, testfixture.PluggyTxInput{
		ID:               id,
		Date:             "2026-12-05",
		Type:             "DEBIT",
		Amount:           -10,
		Description:      testfixture.Description("pix sent"),
		ReceiverDocument: doc,
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}
