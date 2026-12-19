package services

import (
	"context"
	"fmt"
	"testing"
)

// Privacy test for zero-padded CPFs in transaction descriptions (PR 14b,
// option A). Fake data only: the own CPF is 111.111.111-11 and the third
// party is 333.333.333-33. Their padded forms are "000" + the 11 digits,
// which is 14 digits, so they are NOT caught by the 11-digit CPF pass
// (decision D5). This test reuses the PR 13 accounts job environment and
// the shared scan: it only overrides the fake's /v2/transactions pages.

// padPrivTx is one fake transaction. desc and raw are the description and
// descriptionRaw Pluggy sends; expDesc and expRaw are the stored values.
type padPrivTx struct {
	suffix  string
	date    string
	status  string
	typ     string
	amount  string
	desc    string
	raw     string
	expDesc string
	expRaw  string
}

var padPrivTxs = []padPrivTx{
	{
		suffix: "1", date: "2026-12-05T15:00:00.000Z", status: "POSTED", typ: "DEBIT", amount: "-10.5",
		desc:    "12 34:56 00011111111111 NOME SOBRENOME",
		raw:     "PIX 00033333333333 ref 111.111.111-11",
		expDesc: "12 34:56 ************** NOME SOBRENOME",
		expRaw:  "PIX ************** ref ***.***.***-**",
	},
	{
		suffix: "2", date: "2026-12-16T15:00:00.000Z", status: "PENDING", typ: "CREDIT", amount: "42.25",
		desc:    "PIX recebido 00033333333333 de 00011111111111",
		raw:     "00011111111111",
		expDesc: "PIX recebido ************** de **************",
		expRaw:  "**************",
	},
}

// padPrivTxJSON is one transaction for account acc. The id carries the
// account suffix so each account has its own rows.
func padPrivTxJSON(acc string, tx padPrivTx) string {
	return fmt.Sprintf(`{"id":%q,"date":%q,"description":%q,"descriptionRaw":%q,"amount":%s,"currencyCode":"BRL","category":"Categoria Fake","categoryId":"cat-fake-1","type":%q,"status":%q,"operationType":"PIX","updatedAt":"2026-12-06T10:00:00Z"}`,
		"tx-"+acc+"-pad-"+tx.suffix, tx.date, tx.desc, tx.raw, tx.amount, tx.typ, tx.status)
}

// paddedPrivacyNeedles: each fake CPF (own and third party) in its padded
// 14-digit form, its digits-only form and its formatted form. The digits
// needle also matches inside a padded run, so a padded value that leaks
// into the database is a hit under every spelling.
func paddedPrivacyNeedles() []piiNeedle {
	var needles []piiNeedle
	for _, cpf := range []struct {
		label     string
		digits    string
		formatted string
	}{
		{label: "own", digits: "11111111111", formatted: "111.111.111-11"},
		{label: "third party", digits: "33333333333", formatted: "333.333.333-33"},
	} {
		needles = append(needles,
			piiNeedle{label: cpf.label + " padded", match: literalNeedle("000" + cpf.digits)},
			piiNeedle{label: cpf.label + " digits", match: literalNeedle(cpf.digits)},
			piiNeedle{label: cpf.label + " formatted", match: literalNeedle(cpf.formatted)},
		)
	}
	return needles
}

func TestPrivacyPaddedCPFInDescriptionsIsMasked(t *testing.T) {
	env := newAccountsJobEnv(t, accJobItemA, accJobItemB)
	accountsJobWorld(env)

	accounts := []string{accJobBankA, accJobCardA, accJobBankB, accJobCardB}
	env.fake.configure(func(f *accountsJobFake) {
		for _, acc := range accounts {
			raws := make([]string, 0, len(padPrivTxs))
			for _, tx := range padPrivTxs {
				raws = append(raws, padPrivTxJSON(acc, tx))
			}
			f.txPages[acc] = map[string]string{"": accountsJobTxPage("", raws...)}
		}
	})

	// Coverage: the scan requires rows in every PR 13 table, so seed the
	// lot and override rows the same way the PR 13 scenarios do.
	writePrivacyLotsAndOverride(t, &privacyEnv{accountsJobEnv: env})

	logs := captureStandardLog(t)
	out := env.runJob()
	requireJobStatus(t, out, "completed")
	if !requestRecorded(env.fake.recorded(), "tx:"+accJobBankA+":") {
		t.Fatalf("fake did not receive the transactions request for %s", accJobBankA)
	}

	// Mismatches print lengths only: the stored values are never printed.
	checked := 0
	for _, acc := range accounts {
		for _, tx := range padPrivTxs {
			id := "tx-" + acc + "-pad-" + tx.suffix
			var desc, raw string
			if err := env.svc.DB.QueryRowContext(context.Background(),
				`SELECT description, description_raw FROM transactions WHERE id = ?`, id).Scan(&desc, &raw); err != nil {
				t.Fatalf("load transaction %s: %v", id, err)
			}
			if desc != tx.expDesc {
				t.Errorf("transaction %s: stored description differs from the expected masked form (stored %d bytes, expected %d; still holds a padded or formatted CPF: %t)",
					id, len(desc), len(tx.expDesc), paddedPrivacyHasMarker(desc))
			}
			if raw != tx.expRaw {
				t.Errorf("transaction %s: stored description_raw differs from the expected masked form (stored %d bytes, expected %d; still holds a padded or formatted CPF: %t)",
					id, len(raw), len(tx.expRaw), paddedPrivacyHasMarker(raw))
			}
			checked++
		}
	}
	if want := len(accounts) * len(padPrivTxs); checked != want {
		t.Fatalf("checked %d transactions, want %d", checked, want)
	}

	needles := paddedPrivacyNeedles()
	report := scanDatabaseForPII(t, env.svc.DB, needles, 0)
	requirePrivacyCoverage(t, env.svc.DB, report, privacyNewTables...)
	report.scanText("run job detail", out.detail, needles)
	report.scanText("captured log", logs.String(), needles)
	if report.hitCount() > 0 {
		t.Errorf("padded CPF privacy scan found values:\n%s", report)
	}
}

// paddedPrivacyHasMarker reports whether text still carries any padded,
// digits-only or formatted fake CPF.
func paddedPrivacyHasMarker(text string) bool {
	for _, needle := range paddedPrivacyNeedles() {
		if needle.match(text) {
			return true
		}
	}
	return false
}
