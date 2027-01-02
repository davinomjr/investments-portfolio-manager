package httpapi

import (
	"slices"
	"strconv"
	"testing"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// Phone numbers in descriptions are hidden from list_transactions, and a search for any
// part of one finds no row. A date after a bracketed area code stays.
func TestMCPPhoneNumbersHiddenFromTransactions(t *testing.T) {
	t.Parallel()
	h, _, d := mcpTxSeed(t)
	var account string
	if err := d.QueryRow(`SELECT id FROM accounts WHERE type = 'BANK' ORDER BY id LIMIT 1`).Scan(&account); err != nil {
		t.Fatalf("account: %v", err)
	}
	for i, description := range []string{
		"pedido (11) 90000-0000",
		"fim 55 11 90000-0000",
		"doc (11) 2012-1130",
		"venc (12) 2030-01-15",
	} {
		if err := testfixture.InsertTransaction(t, d, testfixture.Row{
			ID: "mkrtransactionsid-phone-" + strconv.Itoa(i), AccountID: account, Date: "2019-02-0" + strconv.Itoa(i+1),
			Description: testfixture.Description(description), Amount: -1, Type: "DEBIT", Status: "POSTED",
		}); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	call := mcpTxClient(t, h)
	shown := func(text string) []string {
		t.Helper()
		args := map[string]any{"month": "2019-02"}
		if text != "" {
			args["text"] = text
		}
		_, page := call(args)
		out := []string{}
		for _, s := range page.Sections {
			for _, r := range s.Rows {
				out = append(out, r.Description)
			}
		}
		return out
	}
	want := []string{
		testfixture.Description("venc (12) 2030-01-15"),
		testfixture.Description("doc [hidden]"),
		testfixture.Description("fim [hidden]"),
		testfixture.Description("pedido [hidden]"),
	}
	if got := shown(""); !slices.Equal(got, want) {
		t.Errorf("descriptions = %q, want %q", got, want)
	}
	for _, text := range []string{"90000", "0000", "11 9", "55 11", "2012", "1130", "(11)"} {
		if got := shown(text); len(got) != 0 {
			t.Errorf("%q found %q", text, got)
		}
	}
	if got := shown("2030"); !slices.Equal(got, want[:1]) {
		t.Errorf(`"2030" found %q, want only the date`, got)
	}
}
