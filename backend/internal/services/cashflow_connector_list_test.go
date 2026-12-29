package services

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/models"
)

func TestConnectorTransactionListReturnsEveryMatchAndTheNames(t *testing.T) {
	svc := connectorRowsService(t)
	// The list is not paged, so a page size must not cut it.
	got, err := svc.TransactionList(context.Background(), models.TransactionFilter{Page: 2, PageSize: 3})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got.Rows) != 10 || got.Total != 10 || got.Page != 1 || got.PageSize != 10 {
		t.Errorf("%d rows, total %d, page %d of %d; want all 10", len(got.Rows), got.Total, got.Page, got.PageSize)
	}
	want := []string{"Groceries", "Salary"}
	if !slices.Equal(got.Categories, want) {
		t.Errorf("categories = %q, want %q", got.Categories, want)
	}
	if want := []string{"2026-10", "2026-11", "2026-12", "2027-01"}; !slices.Equal(got.Months, want) {
		t.Errorf("months = %q, want %q", got.Months, want)
	}
	if want := []string{connectorRowsBankA, connectorRowsBankB, connectorRowsCard}; !slices.Equal(got.Accounts, want) {
		t.Errorf("accounts = %q, want %q", got.Accounts, want)
	}
	if !got.Status.Stale || got.Status.UnhealthyItems == nil {
		t.Errorf("status = %+v, want the summary's status", got.Status)
	}
}

func TestConnectorTransactionListNamesIgnoreTheFilterAndNoEmptyAccount(t *testing.T) {
	svc := connectorRowsService(t)
	if _, err := svc.DB.ExecContext(context.Background(), `UPDATE accounts SET name = '' WHERE type = 'CREDIT'`); err != nil {
		t.Fatalf("clear name: %v", err)
	}
	got, err := svc.TransactionList(context.Background(), models.TransactionFilter{Category: "nothing"})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got.Rows) != 0 || len(got.Categories) != 2 || len(got.Months) != 4 {
		t.Errorf("rows %d, categories %q, months %q", len(got.Rows), got.Categories, got.Months)
	}
	if want := []string{connectorRowsBankA, connectorRowsBankB}; !slices.Equal(got.Accounts, want) {
		t.Errorf("accounts = %q, want %q", got.Accounts, want)
	}
}

func TestConnectorTransactionListRefusesLongText(t *testing.T) {
	svc := connectorRowsService(t)
	for _, text := range []string{strings.Repeat("a ", 21), strings.Repeat("é", 101)} {
		_, err := svc.TransactionList(context.Background(), models.TransactionFilter{Text: text})
		if !errors.Is(err, models.ErrTextTooLong) {
			t.Errorf("%q: err = %v", text, err)
		}
	}
}

func TestConnectorTransactionListCarriesTheSummaryWarnings(t *testing.T) {
	svc := connectorRowsService(t)
	summary, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	got, err := svc.TransactionList(context.Background(), models.TransactionFilter{Category: "nothing"})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(summary.Warnings) == 0 || !reflect.DeepEqual(got.Warnings, summary.Warnings) {
		t.Errorf("warnings = %+v, want the summary's %+v", got.Warnings, summary.Warnings)
	}
}

// The list is what the tool reads, so cleaning is proved on it, in both what is shown and searched.
func TestConnectorTransactionListCleansWhatItShowsAndSearches(t *testing.T) {
	svc := connectorRowsService(t)
	all := connectorRowsByName()
	got, err := svc.TransactionList(context.Background(), models.TransactionFilter{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	var want []models.Transaction
	for _, name := range []string{"inst-jan", "inst-dec", "shifted", "usd", "move", "refund", "buy", "recv", "sent", "old"} {
		want = append(want, all[name])
	}
	if !reflect.DeepEqual(got.Rows, want) {
		t.Errorf("rows = %+v\nwant %+v", got.Rows, want)
	}
	for _, text := range []string{"11122233344", "den", "hidden", "[hidden]", "["} {
		found, err := svc.TransactionList(context.Background(), models.TransactionFilter{Text: text})
		if err != nil {
			t.Fatalf("list %q: %v", text, err)
		}
		if len(found.Rows) != 0 || found.Totals.Rows != 0 {
			t.Errorf("%q found %+v", text, found.Rows)
		}
	}
}
