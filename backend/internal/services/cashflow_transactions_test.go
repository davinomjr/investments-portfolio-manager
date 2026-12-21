package services

import (
	"context"
	"sort"
	"testing"

	"investments-portfolio-manager/backend/internal/models"
)

// Fake data only. Account names are fake labels set by the test.
const (
	cashflowTxFakeAccountName = "Fake checking"
	cashflowTxRawIDsSQL       = `SELECT t.id FROM transactions t
		JOIN accounts a ON a.id = t.account_id
		WHERE a.item_id = ?`
	cashflowTxSetNameSQL = `UPDATE accounts SET name = ? WHERE id = ?`
)

// cashflowTxRun loads the seeded rows through the real loader and applies the filter.
func cashflowTxRun(t *testing.T, svc *Service, f CashflowTransactionFilter) ([]models.CashflowTransaction, int) {
	t.Helper()
	data, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("loadCashflow: %v", err)
	}
	items, total := cashflowTransactionRows(data, data.classifyAll(), f)
	if items == nil {
		t.Fatalf("items must never be nil")
	}
	return items, total
}

func cashflowTxIDs(items []models.CashflowTransaction) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.ID)
	}
	return out
}

func cashflowTxEqual(t *testing.T, what string, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: got %v, want %v", what, got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("%s: got %v, want %v", what, got, want)
		}
	}
}

// cashflowTxCollect pages through one filter at the maximum page size and returns every id.
func cashflowTxCollect(t *testing.T, svc *Service, f CashflowTransactionFilter) []string {
	t.Helper()
	var ids []string
	f.PageSize = cashflowTxMaxPageSize
	for page := 1; ; page++ {
		f.Page = page
		items, total := cashflowTxRun(t, svc, f)
		ids = append(ids, cashflowTxIDs(items)...)
		if len(items) == 0 || len(ids) >= total {
			return ids
		}
	}
}

func cashflowTxRawIDs(t *testing.T, svc *Service) []string {
	t.Helper()
	rows, err := svc.DB.QueryContext(context.Background(), cashflowTxRawIDsSQL, cashflowLoadItem)
	if err != nil {
		t.Fatalf("query raw transaction ids: %v", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan raw transaction id: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate raw transaction ids: %v", err)
	}
	return ids
}

func cashflowTxOracleRows() []cashflowOracleRow {
	return []cashflowOracleRow{
		{ID: "tx-a1", Account: "a", Date: "2026-11-10", Type: "DEBIT", Cents: -5000,
			Override: &cashflowOracleOverride{Category: "Groceries", Kind: cashflowOracleKind(string(kindSpending))}},
		{ID: "tx-a2", Account: "a", Date: "2026-11-28", Type: "DEBIT", Cents: -7000,
			Override: &cashflowOracleOverride{Category: "Groceries", MonthOffset: cashflowOracleOffset(1), Kind: cashflowOracleKind(string(kindSpending))}},
		{ID: "tx-b1", Account: "b", Date: "2026-11-15", Type: "CREDIT", Cents: 20000,
			Override: &cashflowOracleOverride{Category: "Salary", Kind: cashflowOracleKind(string(kindIncome))}},
		{ID: "tx-b2", Account: "b", Date: "2026-11-20", Type: "DEBIT", Cents: -3000},
		{ID: "tx-c1", Account: "c", Date: "2026-11-05", Type: "DEBIT", Cents: 4000,
			Override: &cashflowOracleOverride{Category: "Groceries", Kind: cashflowOracleKind(string(kindSpending))}},
	}
}

func cashflowTxOracleSeed(t *testing.T) *Service {
	t.Helper()
	svc := cashflowOracleSeed(t, cashflowTxOracleRows())
	if _, err := svc.DB.ExecContext(context.Background(),
		cashflowTxSetNameSQL, cashflowTxFakeAccountName, cashflowOracleAccounts["a"].ID); err != nil {
		t.Fatalf("set fake account name: %v", err)
	}
	return svc
}

func TestCashflowTransactionsUnionCoversGeneratedRowsOnce(t *testing.T) {
	svc := cashflowTotalsDataset(t)
	want := cashflowTxRawIDs(t, svc)
	sort.Strings(want)

	buckets := []string{
		string(bucketIncome), string(bucketSpending), string(bucketMove),
		string(bucketInvestmentIncome), string(bucketNotCounted), string(bucketCommitted),
	}
	var byBucket []string
	for _, b := range buckets {
		ids := cashflowTxCollect(t, svc, CashflowTransactionFilter{Bucket: b})
		if len(ids) == 0 {
			t.Fatalf("bucket %s has no rows in the generated dataset", b)
		}
		byBucket = append(byBucket, ids...)
	}
	sort.Strings(byBucket)
	cashflowTxEqual(t, "union over buckets", byBucket, want)

	data, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("loadCashflow: %v", err)
	}
	months := map[string]bool{}
	for _, r := range data.classifyAll() {
		months[r.Result.EffectiveMonth] = true
	}
	var byMonth []string
	for m := range months {
		byMonth = append(byMonth, cashflowTxCollect(t, svc, CashflowTransactionFilter{Month: m})...)
	}
	sort.Strings(byMonth)
	cashflowTxEqual(t, "union over months", byMonth, want)
}

func TestCashflowTransactionsFilters(t *testing.T) {
	svc := cashflowTxOracleSeed(t)
	cases := []struct {
		name   string
		filter CashflowTransactionFilter
		want   []string
	}{
		{"month moved by offset", CashflowTransactionFilter{Month: "2026-12"}, []string{"tx-a2"}},
		{"month without moved rows", CashflowTransactionFilter{Month: "2026-11"}, []string{"tx-b2", "tx-b1", "tx-a1", "tx-c1"}},
		{"category", CashflowTransactionFilter{Category: "Groceries"}, []string{"tx-a2", "tx-a1", "tx-c1"}},
		{"bucket income", CashflowTransactionFilter{Bucket: string(bucketIncome)}, []string{"tx-b1"}},
		{"bucket spending", CashflowTransactionFilter{Bucket: string(bucketSpending)}, []string{"tx-a2", "tx-b2", "tx-a1", "tx-c1"}},
		{"combined month and category", CashflowTransactionFilter{Month: "2026-11", Category: "Groceries"}, []string{"tx-a1", "tx-c1"}},
		{"combined bucket and month", CashflowTransactionFilter{Month: "2026-12", Bucket: string(bucketIncome)}, nil},
		{"unknown category", CashflowTransactionFilter{Category: "nope"}, nil},
		{"unknown bucket", CashflowTransactionFilter{Bucket: "bogus"}, nil},
		{"unknown month", CashflowTransactionFilter{Month: "1999-01"}, nil},
		{"no filter in date order", CashflowTransactionFilter{}, []string{"tx-a2", "tx-b2", "tx-b1", "tx-a1", "tx-c1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			items, total := cashflowTxRun(t, svc, tc.filter)
			cashflowTxEqual(t, "ids", cashflowTxIDs(items), tc.want)
			if total != len(tc.want) {
				t.Fatalf("total: got %d, want %d", total, len(tc.want))
			}
		})
	}
}

func TestCashflowTransactionsPaging(t *testing.T) {
	svc := cashflowTxOracleSeed(t)
	cases := []struct {
		name   string
		filter CashflowTransactionFilter
		want   []string
	}{
		{"page 1 of size 2", CashflowTransactionFilter{Page: 1, PageSize: 2}, []string{"tx-a2", "tx-b2"}},
		{"page 2 of size 2", CashflowTransactionFilter{Page: 2, PageSize: 2}, []string{"tx-b1", "tx-a1"}},
		{"last partial page", CashflowTransactionFilter{Page: 3, PageSize: 2}, []string{"tx-c1"}},
		{"page beyond the end", CashflowTransactionFilter{Page: 9, PageSize: 2}, nil},
		{"zero page defaults to first", CashflowTransactionFilter{Page: 0, PageSize: 2}, []string{"tx-a2", "tx-b2"}},
		{"zero size defaults to all rows", CashflowTransactionFilter{Page: 1, PageSize: 0}, []string{"tx-a2", "tx-b2", "tx-b1", "tx-a1", "tx-c1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			items, total := cashflowTxRun(t, svc, tc.filter)
			cashflowTxEqual(t, "ids", cashflowTxIDs(items), tc.want)
			if total != 5 {
				t.Fatalf("total: got %d, want 5", total)
			}
		})
	}
}

func TestCashflowTransactionsFieldsAndCents(t *testing.T) {
	svc := cashflowTxOracleSeed(t)
	items, _ := cashflowTxRun(t, svc, CashflowTransactionFilter{})
	byID := map[string]models.CashflowTransaction{}
	for _, it := range items {
		byID[it.ID] = it
	}

	data, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("loadCashflow: %v", err)
	}
	for _, c := range data.classifyAll() {
		got, ok := byID[c.Input.Row.ID]
		if !ok {
			t.Fatalf("row %s missing from items", c.Input.Row.ID)
		}
		if got.Cents != c.Result.Cents {
			t.Fatalf("%s cents: got %d, want %d", got.ID, got.Cents, c.Result.Cents)
		}
		if got.Bucket != string(c.Result.Bucket) || got.Category != c.Result.Category || got.EffectiveMonth != c.Result.EffectiveMonth {
			t.Fatalf("%s result fields not carried: %+v", got.ID, got)
		}
	}

	a2 := byID["tx-a2"]
	if a2.Override == nil || a2.Override.Category != "Groceries" || a2.Override.MonthOffset == nil || *a2.Override.MonthOffset != 1 ||
		a2.Override.Kind == nil || *a2.Override.Kind != string(kindSpending) || a2.Override.Reviewed == nil || *a2.Override.Reviewed {
		t.Fatalf("tx-a2 override not carried: %+v", a2.Override)
	}
	if a2.EffectiveMonth != "2026-12" || a2.Date != "2026-11-28" {
		t.Fatalf("tx-a2 month/date: got %s %s", a2.EffectiveMonth, a2.Date)
	}
	if a2.Account != cashflowTxFakeAccountName || a2.AccountType != accountTypeBank || a2.AccountID != cashflowOracleAccounts["a"].ID {
		t.Fatalf("tx-a2 account fields: %+v", a2)
	}
	if byID["tx-b2"].Override != nil {
		t.Fatalf("tx-b2 has no override row, want nil override: %+v", byID["tx-b2"].Override)
	}
}

func TestCashflowTransactionsMethodNormalizesPage(t *testing.T) {
	svc := cashflowTxOracleSeed(t)
	page, err := svc.CashflowTransactions(context.Background(), CashflowTransactionFilter{Month: "2026-12"})
	if err != nil {
		t.Fatalf("CashflowTransactions: %v", err)
	}
	cashflowTxEqual(t, "ids", cashflowTxIDs(page.Items), []string{"tx-a2"})
	if page.Total != 1 || page.Page != 1 || page.PageSize != cashflowTxDefaultPageSize {
		t.Fatalf("paging: got total=%d page=%d size=%d", page.Total, page.Page, page.PageSize)
	}

	big, err := svc.CashflowTransactions(context.Background(), CashflowTransactionFilter{PageSize: 9999})
	if err != nil {
		t.Fatalf("CashflowTransactions: %v", err)
	}
	if big.PageSize != cashflowTxMaxPageSize {
		t.Fatalf("page size clamp: got %d, want %d", big.PageSize, cashflowTxMaxPageSize)
	}
}

func TestCashflowValidBucket(t *testing.T) {
	cases := map[string]bool{
		string(bucketIncome):    true,
		string(bucketSpending):  true,
		string(bucketMove):      true,
		string(bucketCommitted): true,
		"":                      false,
		"bogus":                 false,
	}
	for in, want := range cases {
		if got := ValidCashflowBucket(in); got != want {
			t.Fatalf("ValidCashflowBucket(%q) = %v, want %v", in, got, want)
		}
	}
}
