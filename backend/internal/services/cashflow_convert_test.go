package services

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/testfixture"
)

const (
	cfConvUSDID      = "fake-acc-usd"
	cfConvRateDay    = "2026-12-10"
	cfConvHalfDay    = "2026-12-11"
	cfConvMissingDay = "2026-11-01"
)

// cashflowConvertFixture is a file database with a BRL bank account and a dollar account, both in the item.
// The item is the provider item when provider is set, and the active input is set when active is.
func cashflowConvertFixture(t *testing.T, provider, active bool) (*Service, string) {
	t.Helper()
	svc, path := cashflowSnapshotService(t)
	cashflowLoadAccount(t, svc, cfConvUSDID, cashflowLoadItem, accountTypeBank, "", cfSumFirstDone, cfSumFirstDone)
	if _, err := svc.DB.ExecContext(context.Background(), `UPDATE accounts SET currency = 'USD' WHERE id = ?`, cfConvUSDID); err != nil {
		t.Fatalf("set dollar account: %v", err)
	}
	if provider {
		svc.Config.Cashflow.ProviderItemID = cashflowLoadItem
	}
	if active {
		cashflowMarkReady(t, svc, cashflowLoadItem)
	}
	return svc, path
}

// cashflowConvertRow stores a row in the dollar account with the given currency; its type follows its sign.
func cashflowConvertRow(t *testing.T, svc *Service, id, date string, amount float64, currency string) {
	t.Helper()
	typ := txTypeCredit
	if amount < 0 {
		typ = txTypeDebit
	}
	cashflowLoadTx(t, svc, testfixture.Row{ID: id, AccountID: cfConvUSDID, Date: date, Amount: amount, Type: typ, Status: txStatusPosted}, "")
	if _, err := svc.DB.ExecContext(context.Background(), `UPDATE transactions SET currency = ? WHERE id = ?`, currency, id); err != nil {
		t.Fatalf("set currency of %s: %v", id, err)
	}
}

func cashflowConvertStoreRate(t *testing.T, svc *Service, day, buy string) {
	t.Helper()
	if err := svc.storeFxRates(context.Background(), fxDollarCurrency, day, []fxRate{{Date: day, Buy: buy}}); err != nil {
		t.Fatalf("store rate %s: %v", day, err)
	}
}

// The loader's conversion, checked against hand-computed centavos. The half-centavo cases go both ways.
func TestCashflowConvertCentavoCases(t *testing.T) {
	cases := []struct {
		name   string
		amount float64
		buy    string
		want   int64
	}{
		{"whole centavos", 10.00, "5.1", 5100},
		{"exact two decimals", 4.20, "5.1", 2142},
		{"negative exact", -7.50, "5.1", -3825},
		{"half centavo rounds away", 0.03, "1.5", 5},
		{"negative half centavo rounds away", -0.03, "1.5", -5},
		{"decimal text, not binary float", 1.005, "1", 101},
		{"rate with four decimals", 10.00, "5.4321", 5432},
		{"rounds down below half", 3.33, "5.1", 1698},
		{"half after the rate's digits", 2.5, "5.5555", 1389},
		{"negative half", -1.01, "0.5", -51},
	}
	svc, _ := cashflowSnapshotService(t)
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			day := fmt.Sprintf("2026-11-%02d", i+1)
			cashflowConvertStoreRate(t, svc, day, c.buy)
			got, err := cashflowConvertDollarRow(context.Background(), svc.DB, cashflowRow{Date: day, Amount: c.amount, Currency: fxDollarCurrency})
			if err != nil {
				t.Fatalf("convert: %v", err)
			}
			if !got.HasRate || got.Cents != c.want {
				t.Fatalf("cents = %d (has rate %v), want %d", got.Cents, got.HasRate, c.want)
			}
		})
	}
}

// Doubling the rate doubles every dollar row. The amounts convert to whole centavos, so the check is exact.
func TestCashflowConvertDoublingRateDoublesEveryRow(t *testing.T) {
	amounts := []float64{10.00, 4.20, -7.50}
	at := func(buy string) []int64 {
		svc, _ := cashflowSnapshotService(t)
		cashflowConvertStoreRate(t, svc, cfConvRateDay, buy)
		var out []int64
		for _, a := range amounts {
			got, err := cashflowConvertDollarRow(context.Background(), svc.DB, cashflowRow{Date: cfConvRateDay, Amount: a, Currency: fxDollarCurrency})
			if err != nil {
				t.Fatalf("convert %v: %v", a, err)
			}
			out = append(out, got.Cents)
		}
		return out
	}
	single, double := at("5.1"), at("10.2")
	for i := range amounts {
		if double[i] != 2*single[i] {
			t.Errorf("amount %v: doubled rate gave %d, want %d", amounts[i], double[i], 2*single[i])
		}
	}
}

// A dollar row with no rate within 7 days before it has no amount; so does a row with no stored rate at all.
func TestCashflowConvertNoRateHasNoAmount(t *testing.T) {
	svc, _ := cashflowSnapshotService(t)
	cashflowConvertStoreRate(t, svc, cfConvRateDay, "5.1")
	got, err := cashflowConvertDollarRow(context.Background(), svc.DB, cashflowRow{Date: "2026-12-18", Amount: 3, Currency: fxDollarCurrency})
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if got.HasRate || got.Cents != 0 {
		t.Fatalf("row 8 days after the rate = %+v, want no amount", got)
	}
}

// Summary with the active input on a mixed dataset: conservation passes, each row has its converted amount,
// a reais row in the dollar account keeps its own amount, and a row with no rate is in To Review.
func TestCashflowConvertMixedDatasetConserves(t *testing.T) {
	svc, _ := cashflowConvertFixture(t, true, true)
	cashflowConvertStoreRate(t, svc, cfConvRateDay, "5.1")
	cashflowConvertStoreRate(t, svc, cfConvHalfDay, "1.5")
	cashflowConvertRow(t, svc, "fake-usd-debit", cfConvRateDay, -4.20, fxDollarCurrency)
	cashflowConvertRow(t, svc, "fake-usd-credit", cfConvRateDay, 10.00, fxDollarCurrency)
	if _, err := svc.DB.ExecContext(context.Background(), `UPDATE transactions SET amount_account_currency = 999.99 WHERE id = 'fake-usd-credit'`); err != nil {
		t.Fatalf("set account amount: %v", err)
	}
	cashflowConvertRow(t, svc, "fake-usd-half", cfConvHalfDay, 0.03, fxDollarCurrency)
	cashflowConvertRow(t, svc, "fake-reais-own", cfConvRateDay, 33.33, "BRL")
	cashflowConvertRow(t, svc, "fake-usd-missing", cfConvMissingDay, 2.00, fxDollarCurrency)

	summary, err := cashflowSummaryWithin(t, svc, cashflowSnapshotTimeout)
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	if got := summary.Review.ByReason[reasonExchangeRateMissing]; got != 1 {
		t.Errorf("exchange rate missing count = %d, want 1", got)
	}

	d, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("loadCashflow: %v", err)
	}
	rows := noAmountByID(d.classifyAll())
	want := map[string]int64{"fake-usd-debit": -2142, "fake-usd-credit": 5100, "fake-usd-half": 5, "fake-reais-own": 3333}
	for id, cents := range want {
		if got := rows[id].Result.Cents; got != cents || rows[id].Result.NoAmount {
			t.Errorf("%s: cents = %d (no amount %v), want %d", id, got, rows[id].Result.NoAmount, cents)
		}
	}
	missing := rows["fake-usd-missing"].Result
	if !missing.NoAmount || missing.ReviewReason != reasonExchangeRateMissing {
		t.Errorf("row without a rate = %+v, want no amount with reason %q", missing, reasonExchangeRateMissing)
	}

	page, err := svc.CashflowSearch(context.Background(), "21", 1, 50)
	if err != nil {
		t.Fatalf("CashflowSearch: %v", err)
	}
	if !cashflowSearchHas(t, page.Items, "fake-usd-debit") {
		t.Errorf("search for the converted reais amount did not find the row")
	}
	zero, err := svc.CashflowSearch(context.Background(), "0", 1, 50)
	if err != nil {
		t.Fatalf("CashflowSearch zero: %v", err)
	}
	if cashflowSearchHas(t, zero.Items, "fake-usd-missing") {
		t.Errorf("search for 0 matched the row with no amount")
	}
}

func cashflowSearchHas(t *testing.T, items []models.CashflowTransaction, id string) bool {
	t.Helper()
	raw, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(raw), `"id":"`+id+`"`)
}

// The rate read in the summary's snapshot is the one the conversion used. A rate inserted between the two reads, on
// the row's day, must not break conservation; a read outside the snapshot would see it and fail.
func TestCashflowConvertRateWrittenBetweenReads(t *testing.T) {
	svc, path := cashflowConvertFixture(t, true, true)
	cashflowConvertStoreRate(t, svc, "2026-12-09", "5.1")
	// The probe is decided by a description rule (step 6), so its reais amount reaches the months.
	cashflowLoadTx(t, svc, testfixture.Row{ID: "fake-usd-debit", AccountID: cfConvUSDID, Date: cfConvRateDay, Description: testfixture.Description("fake probe"), Amount: -4.20, Type: txTypeDebit, Status: txStatusPosted}, "")
	if _, err := svc.DB.ExecContext(context.Background(), `UPDATE transactions SET currency = ? WHERE id = ?`, fxDollarCurrency, "fake-usd-debit"); err != nil {
		t.Fatalf("set currency: %v", err)
	}
	cashflowTestStoreRules(t, svc, []config.CashflowRule{{ID: "r-0a01", Match: "fake probe", AccountType: accountTypeBank, Class: classSpending, Category: "Shopping"}})
	before, err := cashflowSummaryWithin(t, svc, cashflowSnapshotTimeout)
	if err != nil {
		t.Fatalf("CashflowSummary before: %v", err)
	}
	svc.cashflowSnapshotHook = func() { cashflowConvertInsertRate(t, path, cfConvRateDay, "6.0") }
	during, err := cashflowSummaryWithin(t, svc, cashflowSnapshotTimeout)
	svc.cashflowSnapshotHook = nil
	if err != nil {
		t.Fatalf("CashflowSummary with a rate written between the reads: %v", err)
	}
	wantMonths, _ := json.Marshal(before.Months)
	gotMonths, _ := json.Marshal(during.Months)
	if string(wantMonths) != string(gotMonths) {
		t.Fatalf("summary changed with a rate written between the reads")
	}
	after, err := cashflowSummaryWithin(t, svc, cashflowSnapshotTimeout)
	if err != nil {
		t.Fatalf("CashflowSummary after: %v", err)
	}
	afterMonths, _ := json.Marshal(after.Months)
	if string(afterMonths) == string(wantMonths) {
		t.Fatalf("the rate did not reach the next summary; the test proves nothing")
	}
}

// cashflowConvertInsertRate writes a rate through its own handle, as another connection would, under a timeout.
func cashflowConvertInsertRate(t *testing.T, path, day, buy string) {
	t.Helper()
	other, err := db.OpenSQLite(path)
	if err != nil {
		t.Errorf("open second handle: %v", err)
		return
	}
	defer other.Close()
	ctx, cancel := context.WithTimeout(context.Background(), cashflowSnapshotTimeout)
	defer cancel()
	if _, err := other.ExecContext(ctx, `INSERT INTO fx_rates (currency, date, buy) VALUES (?, ?, ?)`, fxDollarCurrency, day, buy); err != nil {
		t.Errorf("second handle rate insert: %v", err)
	}
}

// Without the active input the provider item stays held out, and no dollar row is converted.
func TestCashflowConvertInactiveStaysHeldOut(t *testing.T) {
	svc, _ := cashflowConvertFixture(t, true, false)
	cashflowConvertStoreRate(t, svc, cfConvRateDay, "5.1")
	cashflowConvertRow(t, svc, "fake-usd-debit", cfConvRateDay, -4.20, fxDollarCurrency)
	d, err := svc.loadCashflow(context.Background())
	if err != nil {
		t.Fatalf("loadCashflow: %v", err)
	}
	if len(d.InScopeItems) != 0 || len(d.HeldOutItems) != 1 {
		t.Fatalf("in scope %v, held out %v; want the item held out", d.InScopeItems, d.HeldOutItems)
	}
	for _, in := range d.Inputs {
		if in.Row.Conversion != nil {
			t.Fatalf("row %s converted while the item is held out", in.Row.ID)
		}
	}
}
