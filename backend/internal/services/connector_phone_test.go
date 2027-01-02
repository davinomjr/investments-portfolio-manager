package services

import (
	"reflect"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/redact"
)

// Phone numbers in descriptions and account names are hidden in the rows and in search, and
// cleaning changes no amount or total.
func TestConnectorPhoneNumbersHiddenInRowsAndSearch(t *testing.T) {
	d := cashflowLoadMust(t, connectorRowsService(t))
	rows := d.classifyAll()
	for i := range rows {
		if rows[i].Input.Row.ID == "sent" {
			rows[i].Input.Row.Description = "Pix (11) 90000-0000 pedido 55 11 90000-0000"
		}
	}
	raw := func(s string) redact.Cleaned { return redact.Cleaned{Text: s, Segments: []string{s}} }
	on := connectorTransactions(d, rows, models.TransactionFilter{}, redact.Description)
	off := connectorTransactions(d, rows, models.TransactionFilter{}, raw)
	if !connectorRowsContain(off, "(11) 90000-0000") {
		t.Fatalf("cleaning off does not show the phone number: %s", connectorRowsJSON(t, off))
	}
	if connectorRowsContain(on, "90000") || connectorRowsContain(on, "55 11") {
		t.Errorf("cleaned rows show a number: %s", connectorRowsJSON(t, on))
	}
	off.Rows, on.Rows, off.LeftOut, on.LeftOut = nil, nil, nil, nil
	if !reflect.DeepEqual(on, off) {
		t.Errorf("totals differ with cleaning on: %s", connectorRowsJSON(t, on))
	}
	for _, text := range []string{"90000", "0000", "55 11"} {
		f := models.TransactionFilter{Text: text}
		if got := connectorTransactions(d, rows, f, redact.Description); got.Total != 0 {
			t.Errorf("search %q found %d rows", text, got.Total)
		}
	}
	if got := connectorTransactions(d, rows, models.TransactionFilter{Text: "pedido"}, redact.Description); got.Total != 1 {
		t.Errorf("search for real text found %d rows, want 1", got.Total)
	}
}

func TestConnectorPhoneNumbersHiddenInAccountNames(t *testing.T) {
	d := cashflowLoadMust(t, connectorRowsService(t))
	for i := range d.Accounts {
		d.Accounts[i].Name = "Conta (11) 90000-0000"
	}
	labels := cashflowAccountLabels(d)
	if len(labels) == 0 {
		t.Fatal("no account labels")
	}
	for _, l := range labels {
		if !strings.HasPrefix(l.Label, "Conta [hidden]") || strings.Contains(l.Label, "90000") {
			t.Errorf("label %q, want it to start with Conta [hidden]", l.Label)
		}
	}
}

func connectorRowsContain(t models.Transactions, text string) bool {
	for _, r := range t.Rows {
		if strings.Contains(r.Description, text) {
			return true
		}
	}
	return false
}
