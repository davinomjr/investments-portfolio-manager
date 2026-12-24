package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"os"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/models"
)

const cashflowGoldenFile = "testdata/cashflow_golden.json"

// updateCashflowGolden rewrites the golden from the current code. Off by default: a changed value is a
// behaviour change to explain, not a file to re-record.
var updateCashflowGolden = flag.Bool("update-cashflow-golden", false, "rewrite "+cashflowGoldenFile+" from the current code")

// cashflowGolden is everything the page and its API show for the fake dataset. Its JSON names are the file's contract.
type cashflowGolden struct {
	Rows    []cashflowBaselineLine                     `json:"rows"`
	Summary models.CashflowSummary                     `json:"summary"`
	Search  map[string]models.CashflowTransactionsPage `json:"search"`
	Review  map[string]models.CashflowReviewPage       `json:"review"`
	Drill   map[string]models.CashflowTransactionsPage `json:"drill_down"`
}

// cashflowGoldenCapture reads every output of the dataset through the service's exported methods.
func cashflowGoldenCapture(t *testing.T, svc *Service) cashflowGolden {
	t.Helper()
	ctx := context.Background()
	d, rows := cashflowBaselineClassify(t, svc)
	summary, err := svc.CashflowSummary(ctx)
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	summary = goldenNormalizeSyncStamps(t, summary)
	out := cashflowGolden{
		Rows:    cashflowBaselineLines(rows, d.SeedCategories),
		Summary: summary,
		Search:  map[string]models.CashflowTransactionsPage{},
		Review:  map[string]models.CashflowReviewPage{},
		Drill:   map[string]models.CashflowTransactionsPage{},
	}
	for _, q := range []string{"gold", "foreign"} {
		page, err := svc.CashflowSearch(ctx, q, 1, 200)
		if err != nil {
			t.Fatalf("CashflowSearch %q: %v", q, err)
		}
		out.Search[q] = page
	}
	for _, reason := range []string{"", reasonBankTransfers} {
		page, err := svc.CashflowReview(ctx, reason, 1, 200)
		if err != nil {
			t.Fatalf("CashflowReview %q: %v", reason, err)
		}
		out.Review[reason] = page
	}
	drill := map[string]CashflowTransactionFilter{
		"month_11_spending": {Month: "2026-11", Bucket: "spending", Page: 1, PageSize: 200},
		"rule_gold_taxi":    {RuleID: "gold_taxi", Page: 1, PageSize: 200},
	}
	for name, f := range drill {
		page, err := svc.CashflowTransactions(ctx, f)
		if err != nil {
			t.Fatalf("CashflowTransactions %s: %v", name, err)
		}
		out.Drill[name] = page
	}
	return out
}

// goldenSyncStamp replaces the sync job's own timestamps. The job writes them from the real clock, so
// the golden holds this placeholder; the test still checks each one is set and parses.
const (
	goldenSyncStamp = "<sync time>"
	goldenSyncDate  = "<sync date>"
)

// goldenNormalizeSyncStamps checks the job timestamps are set, that data_stops_at is the day of the sync,
// and replaces all of them with placeholders. The job writes them from the real clock.
func goldenNormalizeSyncStamps(t *testing.T, s models.CashflowSummary) models.CashflowSummary {
	t.Helper()
	if s.Status.LastCompletedAt == nil {
		t.Fatal("status.last_completed_at is unset after the sync")
	}
	completed, err := time.Parse(time.RFC3339, *s.Status.LastCompletedAt)
	if err != nil {
		t.Fatalf("status.last_completed_at %q: %v", *s.Status.LastCompletedAt, err)
	}
	if s.Status.DataStopsAt == nil {
		t.Fatal("status.data_stops_at is unset after the sync")
	}
	if want := completed.In(snapshotLocation).Format(cashflowDayLayout); *s.Status.DataStopsAt != want {
		t.Fatalf("status.data_stops_at %q, want the day of last_completed_at %q", *s.Status.DataStopsAt, want)
	}
	placeholder := goldenSyncStamp
	s.Status.LastCompletedAt = &placeholder
	date := goldenSyncDate
	s.Status.DataStopsAt = &date
	if s.Status.LastTerminal == nil {
		t.Fatal("status.last_terminal is unset after the sync")
	}
	if _, err := time.Parse(time.RFC3339, s.Status.LastTerminal.At); err != nil {
		t.Fatalf("status.last_terminal.at %q: %v", s.Status.LastTerminal.At, err)
	}
	s.Status.LastTerminal.At = goldenSyncStamp
	return s
}

// cashflowGoldenJSON is the golden in the form the comparison reads.
func cashflowGoldenJSON(t *testing.T, g cashflowGolden) any {
	t.Helper()
	b, err := json.Marshal(g)
	if err != nil {
		t.Fatalf("encode golden: %v", err)
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("decode golden: %v", err)
	}
	return v
}

// TestCashflowGoldenMatchesFile runs the real accounts sync on the fake provider data and compares the
// whole page output with testdata/cashflow_golden.json. Run with -update-cashflow-golden only to record it.
func TestCashflowGoldenMatchesFile(t *testing.T) {
	svc := goldSetUp(t)
	got := cashflowGoldenCapture(t, svc)
	if *updateCashflowGolden {
		b, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatalf("encode golden: %v", err)
		}
		if err := os.WriteFile(cashflowGoldenFile, append(b, '\n'), 0o600); err != nil {
			t.Fatalf("write %s: %v", cashflowGoldenFile, err)
		}
		t.Logf("wrote %s", cashflowGoldenFile)
		return
	}
	raw, err := os.ReadFile(cashflowGoldenFile)
	if err != nil {
		t.Fatalf("read %s (record it with -update-cashflow-golden): %v", cashflowGoldenFile, err)
	}
	var want any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatalf("parse %s: %v", cashflowGoldenFile, err)
	}
	diffs := goldenDiffs(cashflowGoldenJSON(t, got), want, "")
	const maxShown = 40
	for i, d := range diffs {
		if i == maxShown {
			t.Errorf("... %d more differences", len(diffs)-maxShown)
			break
		}
		t.Error(d)
	}
}

// TestCashflowGoldenDatasetCoverage fails if the fake data stops having a case the golden exists to protect.
func TestCashflowGoldenDatasetCoverage(t *testing.T) {
	svc := goldSetUp(t)
	d, rows := cashflowBaselineClassify(t, svc)
	lines := cashflowBaselineLines(rows, d.SeedCategories)
	seen := map[string]bool{}
	for _, l := range lines {
		seen[l.ID] = true
	}
	for _, id := range []string{
		"gold-11-salary", "gold-11-provider-company", "gold-11-provider-account", "gold-11-provider-out",
		"gold-11-own-out", "gold-11-own-in", "gold-11-investment", "gold-11-fund-marker", "gold-11-taxi",
		"gold-11-no-currency", "gold-11-manual-edit", "gold-11-kind-edit", "gold-11-groceries", "gold-11-unmapped",
		"gold-11-card-groceries", "gold-11-foreign", "gold-11-card-payment", "gold-11-card-payment-card", "gold-11-sav-interest",
		"gold-12-committed",
	} {
		if !seen[id] {
			t.Errorf("row %s missing from the golden dataset", id)
		}
	}
	months := map[string]bool{}
	for _, l := range lines {
		months[l.EffectiveMonth] = true
	}
	if len(months) < 4 {
		t.Errorf("dataset spans %d effective months, want at least 4", len(months))
	}
	var withAmount, pending int
	if err := svc.DB.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM transactions WHERE amount_account_currency IS NOT NULL`).Scan(&withAmount); err != nil {
		t.Fatalf("count foreign rows: %v", err)
	}
	if withAmount == 0 {
		t.Error("no row has an amount in account currency")
	}
	wantClass := map[string]string{
		"gold-11-salary":           sourceSalary,
		"gold-11-provider-company": sourceRSU,
		"gold-11-provider-account": sourceRSU,
		"gold-11-provider-out":     sourceProviderOut,
		"gold-11-own-out":          sourceOwnConnected,
		"gold-11-own-in":           sourceOwnConnected,
		"gold-11-marketplace":      sourceOtherIncome,
		"gold-11-sav-savings-out":  sourceOwnConnected,
	}
	for id, want := range wantClass {
		var got string
		if err := svc.DB.QueryRowContext(context.Background(), `SELECT source_class FROM transactions WHERE id = ?`, id).Scan(&got); err != nil {
			t.Fatalf("source class of %s: %v", id, err)
		}
		if got != want {
			t.Errorf("row %s has source class %q, want %q", id, got, want)
		}
	}
	var foreignCurrency string
	var foreignAmount sql.NullFloat64
	if err := svc.DB.QueryRowContext(context.Background(),
		`SELECT currency, amount_account_currency FROM transactions WHERE id = ?`, "gold-11-foreign").Scan(&foreignCurrency, &foreignAmount); err != nil {
		t.Fatalf("read foreign row: %v", err)
	}
	if foreignCurrency == "BRL" || !foreignAmount.Valid {
		t.Errorf("foreign row has currency %q and account amount valid=%v, want a non-BRL currency and an account amount", foreignCurrency, foreignAmount.Valid)
	}
	var noCurrency string
	if err := svc.DB.QueryRowContext(context.Background(), `SELECT currency FROM transactions WHERE id = ?`, "gold-11-no-currency").Scan(&noCurrency); err != nil {
		t.Fatalf("read row without currency: %v", err)
	}
	if noCurrency != "" && noCurrency != "BRL" {
		t.Errorf("row without currency is stored as %q, want empty or the BRL default", noCurrency)
	}
	summary, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	partial := false
	for _, m := range summary.Months {
		if m.AccountsCovered > 0 && m.AccountsCovered < m.AccountsInScope {
			partial = true
		}
	}
	if !partial {
		t.Error("no month is covered by only some accounts")
	}
	if err := svc.DB.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM transactions WHERE status = 'PENDING'`).Scan(&pending); err != nil {
		t.Fatalf("count committed rows: %v", err)
	}
	if pending == 0 {
		t.Error("no committed (pending) row in the dataset")
	}
}

// TestCashflowNoCurrencyRowsCounted checks every synced row with an empty currency is read as BRL and counted once.
func TestCashflowNoCurrencyRowsCounted(t *testing.T) {
	svc := goldSetUp(t)
	var empty int
	if err := svc.DB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM transactions WHERE currency = ''`).Scan(&empty); err != nil {
		t.Fatalf("count empty-currency rows: %v", err)
	}
	if empty == 0 {
		t.Fatal("the fake dataset has no empty-currency row")
	}
	summary, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	if got := summary.Observability.RowsWithoutCurrency; got != empty {
		t.Errorf("rows_without_currency=%d, want %d", got, empty)
	}
}
