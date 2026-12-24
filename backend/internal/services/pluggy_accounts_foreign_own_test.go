package services

import (
	"fmt"
	"testing"
)

const foreignOwnForeignDoc = "222.222.222-22"

// A counterparty known only through the foreign account is not the owner: its PIX stays income
// on the BRL account. The control row pays the BRL account's own document and is an own transfer.
func TestAccountsJobForeignAccountDocumentStaysOutOfOwnSet(t *testing.T) {
	env := newAccountsJobEnv(t, accJobItemA, accJobItemB)
	env.svc.SetRatesBaseURL(goldRatesDown(t))
	accountsJobWorld(env)
	env.fake.configure(func(f *accountsJobFake) {
		f.accountsBody[accJobItemB] = accountsJobPage(fmt.Sprintf(
			`{"id":%q,"type":"BANK","subtype":"CHECKING_ACCOUNT","name":"Foreign Fake","currencyCode":"USD","balance":10,"taxNumber":%q}`,
			accJobBankB, foreignOwnForeignDoc))
		f.txPages[accJobBankA] = map[string]string{"": accountsJobTxPage("",
			foreignOwnTx("tx-foreign-doc-1", foreignOwnForeignDoc),
			foreignOwnTx("tx-own-doc-1", accJobCPF))}
	})

	out := env.runJob()
	if out.status != "completed" || out.err != nil {
		t.Fatalf("status=%q err=%v detail=%q, want completed", out.status, out.err, out.detail)
	}
	if got := env.ownTransfer("tx-foreign-doc-1"); got != 0 {
		t.Errorf("own_transfer for the counterparty known only through the foreign account = %d, want 0", got)
	}
	if got := env.ownTransfer("tx-own-doc-1"); got != 1 {
		t.Errorf("control: own_transfer for the BRL account's own document = %d, want 1", got)
	}
}

func foreignOwnTx(id, doc string) string {
	return fmt.Sprintf(`{"id":%q,"date":"2026-12-05T15:00:00.000Z","description":"PIX ENVIADO ***.***.***-**","amount":-10,"currencyCode":"BRL","type":"DEBIT","status":"POSTED","paymentData":{"receiver":{"documentNumber":{"type":"CPF","value":%q}}}}`, id, doc)
}
