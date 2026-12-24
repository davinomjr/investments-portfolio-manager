package services

import (
	"context"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// A refetch that sends no currency must not erase a known foreign code, while a stored BRL or an
// empty value is replaced by what Pluggy sends, including nothing.
func TestCurrencyUpsertKeepsKnownForeignCode(t *testing.T) {
	fake := testfixture.NewFakePluggy(t)
	svc := newTestServiceWithConfig(t, config.Config{
		DefaultUserID:      1,
		PluggyClientID:     testfixture.FakePluggyClientID,
		PluggyClientSecret: testfixture.FakePluggyClientSecret,
		PluggyBaseURL:      fake.URL(),
		PluggyItemIDs:      []string{goldItemBank},
	})
	svc.now = func() time.Time { return goldNow }
	fake.SetItems(map[string]string{goldItemBank: `{"id":"` + goldItemBank + `","status":"UPDATED"}`})

	steps := []struct {
		name, currency, wantStored string
	}{
		{"foreign code stored", "USD", "USD"},
		{"refetch sends no currency keeps it", "", "USD"},
		{"stored foreign code replaced by BRL", "BRL", "BRL"},
		{"stored BRL replaced by nothing", "", ""},
	}
	for _, st := range steps {
		ds := &goldDataset{}
		var rows []string
		ds.add(t, &rows, "gold-upsert-tx", "2026-12-01", "", goldTx{
			typ: goldDebit, cat: goldCatGroceries, desc: "upsert row", cents: -1000,
			currency: st.currency, noCurrency: st.currency == "",
		}, "")
		fake.SetAccounts(goldItemBank, goldAccount(t, goldAccBank, "BANK", "CHECKING_ACCOUNT", "Checking", st.currency))
		fake.SetTransactions(goldAccBank, rows...)
		goldSync(t, svc)

		var accountCurrency, rowCurrency string
		ctx := context.Background()
		if err := svc.DB.QueryRowContext(ctx, `SELECT currency FROM accounts WHERE id = ?`, goldAccBank).Scan(&accountCurrency); err != nil {
			t.Fatalf("%s: read account: %v", st.name, err)
		}
		if err := svc.DB.QueryRowContext(ctx, `SELECT currency FROM transactions WHERE id = ?`, "gold-upsert-tx").Scan(&rowCurrency); err != nil {
			t.Fatalf("%s: read row: %v", st.name, err)
		}
		if accountCurrency != st.wantStored {
			t.Errorf("%s: account currency=%q, want %q", st.name, accountCurrency, st.wantStored)
		}
		if rowCurrency != st.wantStored {
			t.Errorf("%s: row currency=%q, want %q", st.name, rowCurrency, st.wantStored)
		}
	}
}
