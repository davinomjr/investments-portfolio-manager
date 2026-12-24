package httpapi

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/services"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// GET /cashflow/transactions with sub. Fake data only. Every row is a POSTED bank row in the
// previous month, so the rows need no clock and no day cut.

const (
	cashflowSubHTTPMarker      = "reserva"
	cashflowSubHTTPInvestClass = "investment_move"
	cashflowSubHTTPTaxClass    = "investment_tax"
	cashflowSubHTTPSweepClass  = "automatic_sweep"
	cashflowSubHTTPCardClass   = "card_payment"
	cashflowSubHTTPInvestCat   = "fake-cat-sub-invest"
	cashflowSubHTTPTaxCat      = "fake-cat-sub-tax"
	cashflowSubHTTPSweepCat    = "fake-cat-sub-sweep"
	cashflowSubHTTPCardCat     = "fake-cat-sub-card"
	cashflowSubHTTPKindSQL     = `INSERT INTO transaction_overrides(transaction_id, category, updated_at, kind) VALUES(?, '', '2026-12-18T12:00:00Z', 'move')`
)

// The sub fixture rows, one per sub, plus a spending row that no sub filter returns.
const (
	cashflowSubHTTPInID    = "fake-sub-in"
	cashflowSubHTTPOutID   = "fake-sub-out"
	cashflowSubHTTPLiqInID = "fake-sub-liq-in"
	cashflowSubHTTPLiqOutI = "fake-sub-liq-out"
	cashflowSubHTTPCardID  = "fake-sub-card"
	cashflowSubHTTPTaxID   = "fake-sub-tax"
	cashflowSubHTTPSweepID = "fake-sub-sweep"
	cashflowSubHTTPOwnID   = "fake-sub-own"
	cashflowSubHTTPOtherID = "fake-sub-other"
	cashflowSubHTTPSpendID = "fake-sub-spend"
	// A second investment_in row, used only by the paging test.
	cashflowSubHTTPInExtraID = "fake-sub-in-extra"
)

// seedCashflowSubFixture seeds one row per sub in the previous month and returns that month.
func seedCashflowSubFixture(t *testing.T, database *sql.DB) time.Time {
	t.Helper()
	seedAccount(t, database, accountSeed{ID: cashflowHTTPBank, ItemID: cashflowHTTPItem, Type: cashflowHTTPBankType, Subtype: cashflowHTTPBankSubtype, HistoryCompleteAt: cashflowHTTPHistoryDone})
	if _, err := database.Exec(cashflowHTTPSetHistorySQL, cashflowHTTPHistoryDone, cashflowHTTPBank); err != nil {
		t.Fatalf("set history_first_complete_at: %v", err)
	}
	for _, m := range []struct{ id, class, owner string }{
		{cashflowSubHTTPInvestCat, cashflowSubHTTPInvestClass, ""},
		{cashflowSubHTTPTaxCat, cashflowSubHTTPTaxClass, ""},
		{cashflowSubHTTPSweepCat, cashflowSubHTTPSweepClass, ""},
		{cashflowSubHTTPCardCat, cashflowSubHTTPCardClass, ""},
		{cashflowHTTPGroceriesCat, cashflowHTTPSpendingClass, cashflowHTTPGroceries},
	} {
		if _, err := database.Exec(cashflowHTTPMapSQL, m.id, m.class, m.owner); err != nil {
			t.Fatalf("seed category %s: %v", m.id, err)
		}
	}
	now := time.Now().In(cashflowHTTPBRT)
	prev := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, cashflowHTTPBRT).AddDate(0, -1, 0)
	day := func(n int) time.Time { return prev.AddDate(0, 0, n) }

	seedCashflowTx(t, database, cashflowSubHTTPInID, day(1), -500, cashflowSubHTTPInvestCat, "")
	seedCashflowTx(t, database, cashflowSubHTTPOutID, day(2), 300, cashflowSubHTTPInvestCat, "")
	insertSubRow(t, database, cashflowSubHTTPLiqInID, day(3), -250, cashflowSubHTTPInvestCat, cashflowSubHTTPMarker+" emergencia", 0)
	insertSubRow(t, database, cashflowSubHTTPLiqOutI, day(4), 90, cashflowSubHTTPInvestCat, cashflowSubHTTPMarker, 0)
	seedCashflowTx(t, database, cashflowSubHTTPCardID, day(5), -200, cashflowSubHTTPCardCat, "")
	seedCashflowTx(t, database, cashflowSubHTTPTaxID, day(6), -10, cashflowSubHTTPTaxCat, "")
	seedCashflowTx(t, database, cashflowSubHTTPSweepID, day(7), -20, cashflowSubHTTPSweepCat, "")
	insertSubRow(t, database, cashflowSubHTTPOwnID, day(8), -700, "", "", 1)
	seedCashflowTx(t, database, cashflowSubHTTPOtherID, day(9), -40, "", "")
	seedCashflowTx(t, database, cashflowSubHTTPSpendID, day(10), -90, cashflowHTTPGroceriesCat, "")

	if _, err := database.Exec(cashflowSubHTTPKindSQL, cashflowSubHTTPOtherID); err != nil {
		t.Fatalf("seed move override: %v", err)
	}
	return prev
}

// insertSubRow seeds one POSTED bank row with its description (set through the fixture helper,
// which owns the description prefix) and own-transfer flag.
func insertSubRow(t *testing.T, database *sql.DB, id string, date time.Time, amount float64, category, desc string, ownTransfer int) {
	t.Helper()
	typ := cashflowHTTPTxDebit
	if amount > 0 {
		typ = cashflowHTTPTxCredit
	}
	if desc != "" {
		desc = testfixture.Description(desc)
	}
	if err := testfixture.InsertTransaction(t, database, testfixture.Row{
		ID: id, AccountID: cashflowHTTPBank, Date: date.Format(cashflowHTTPDateLayout), Description: desc,
		Amount: amount, Type: typ, Status: "POSTED", PluggyCategoryID: category, OwnTransfer: ownTransfer,
	}); err != nil {
		t.Fatalf("seed %s: %v", id, err)
	}
}

// newCashflowSubHandler is the router with the liquidity marker set, which the sub fixture needs.
func newCashflowSubHandler(database *sql.DB) http.Handler {
	cfg := config.Config{
		DefaultUserID: 1,
		AuthJWTSecret: testJWTSecret,
		AuthJWTExpiry: time.Hour,
		CORSOrigins:   []string{"http://localhost:3000"},
		PluggyItemIDs: []string{cashflowHTTPItem},
		Cashflow:      config.CashflowConfig{LiquidityMarkers: []string{cashflowSubHTTPMarker}},
	}
	return New(services.New(database, cfg), cfg)
}

// The nine valid subs, each with the one fixture row it should return. The list is written by
// hand and is not checked against cashflowKnownSubs.
var cashflowSubHTTPWant = []struct {
	sub string
	ids []string
}{
	{"investment_in", []string{cashflowSubHTTPInID}},
	{"investment_out", []string{cashflowSubHTTPOutID}},
	{"liquidity_in", []string{cashflowSubHTTPLiqInID}},
	{"liquidity_out", []string{cashflowSubHTTPLiqOutI}},
	{"card_payment", []string{cashflowSubHTTPCardID}},
	{"investment_tax", []string{cashflowSubHTTPTaxID}},
	{"automatic_sweep", []string{cashflowSubHTTPSweepID}},
	{"own_transfer", []string{cashflowSubHTTPOwnID}},
	{"other_manual", []string{cashflowSubHTTPOtherID}},
}

func TestCashflowTransactionsSubReturnsOnlyItsRows(t *testing.T) {
	database := newTestDB(t)
	seedCashflowSubFixture(t, database)
	h := newCashflowSubHandler(database)
	for _, tc := range cashflowSubHTTPWant {
		t.Run(tc.sub, func(t *testing.T) {
			rec := getCashflowTransactions(t, h, true, "?sub="+tc.sub)
			page := cashflowTxPageOK(t, rec)
			cashflowTxSameIDs(t, "sub "+tc.sub, page.Items, tc.ids...)
			if page.Total != len(tc.ids) {
				t.Fatalf("total = %d, want %d", page.Total, len(tc.ids))
			}
		})
	}
}

func TestCashflowTransactionsSubCombinesWithOtherFilters(t *testing.T) {
	database := newTestDB(t)
	prev := seedCashflowSubFixture(t, database)
	h := newCashflowSubHandler(database)
	month := prev.Format(cashflowHTTPMonthLayout)

	t.Run("month and bucket", func(t *testing.T) {
		rec := getCashflowTransactions(t, h, true, "?sub=investment_in&month="+month+"&bucket=move")
		cashflowTxSameIDs(t, "investment_in in month", cashflowTxPageOK(t, rec).Items, cashflowSubHTTPInID)
	})
	t.Run("sub and a bucket that does not hold it", func(t *testing.T) {
		rec := getCashflowTransactions(t, h, true, "?sub=investment_in&bucket=spending")
		cashflowTxSameIDs(t, "investment_in in spending", cashflowTxPageOK(t, rec).Items)
	})
}

// TestCashflowTransactionsSubPagesAcrossOneSub gives investment_in two rows so that page 2 is
// not empty, and checks that paging returns both, newest first, without repeats.
func TestCashflowTransactionsSubPagesAcrossOneSub(t *testing.T) {
	database := newTestDB(t)
	prev := seedCashflowSubFixture(t, database)
	insertSubRow(t, database, cashflowSubHTTPInExtraID, prev.AddDate(0, 0, 11), -120, cashflowSubHTTPInvestCat, "", 0)
	h := newCashflowSubHandler(database)

	seen := []string{}
	for page := 1; page <= 2; page++ {
		rec := getCashflowTransactions(t, h, true, "?sub=investment_in&page_size=1&page="+strconv.Itoa(page))
		p := cashflowTxPageOK(t, rec)
		if p.Total != 2 {
			t.Fatalf("total = %d, want 2 for investment_in", p.Total)
		}
		if len(p.Items) != 1 {
			t.Fatalf("page %d has %d items, want 1", page, len(p.Items))
		}
		seen = append(seen, cashflowTxIDsOf(p.Items)...)
	}
	want := []string{cashflowSubHTTPInExtraID, cashflowSubHTTPInID}
	if len(seen) != len(want) || seen[0] != want[0] || seen[1] != want[1] {
		t.Fatalf("paged ids = %v, want %v", seen, want)
	}
}

func TestCashflowTransactionsSubInvalidIs400(t *testing.T) {
	database := newTestDB(t)
	seedCashflowSubFixture(t, database)
	h := newCashflowSubHandler(database)
	for _, query := range []string{
		"?sub=",
		"?sub=bogus-sub-value",
		"?sub=Investment_In",
		"?sub=spending",
		"?sub=investment_in,investment_out",
	} {
		t.Run(query, func(t *testing.T) {
			rec := getCashflowTransactions(t, h, true, query)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
			}
			var body struct {
				Detail string `json:"detail"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode 400 body: %v", err)
			}
			if body.Detail != "invalid sub" {
				t.Fatalf("detail = %q, want %q", body.Detail, "invalid sub")
			}
			if q := query[len("?sub="):]; q != "" && strings.Contains(rec.Body.String(), q) {
				t.Fatalf("400 body echoes the value: %s", rec.Body.String())
			}
		})
	}
}
