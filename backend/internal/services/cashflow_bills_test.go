package services

import (
	"reflect"
	"testing"

	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake data only. Descriptions come from testfixture.Description.

const (
	cashflowBillFixtureBillID    = "fake-bill-1"
	cashflowBillFixtureCardID    = "fake-acc-card"
	cashflowBillFixtureBankID    = "fake-acc-bank"
	cashflowBillFixtureCard      = "fake-card"
	cashflowBillFixtureDueDate   = "2027-01-10"
	cashflowBillFixtureClosing   = "2026-12-20"
	cashflowBillFixtureToday     = "2026-12-21"
	cashflowBillFixturePayCatID  = "fake-cat-card-pay"
	cashflowBillFixtureXferCatID = "fake-cat-cash-xfer"
	cashflowBillFixtureCardLabel = "Fake Card"
	cashflowBillFixtureSubtype   = "CREDIT_CARD"
)

var cashflowBillFixtureClasses = map[string]cashflowClassEntry{
	cashflowBillFixturePayCatID:  {Class: classCardPayment},
	cashflowBillFixtureXferCatID: {Class: classCashTransfer},
}

func cashflowBillFixtureCardRowWithOverride(row cashflowRow, override cashflowOverride) cashflowClassified {
	return cashflowBillFixtureClassify(cashflowInput{Row: row, AccountType: accountTypeCredit, Classes: cashflowBillFixtureClasses, Today: cashflowBillFixtureToday, Override: &override})
}

func cashflowBillFixtureInt(v int64) *int64 { return &v }
func cashflowBillFixtureBool(v bool) *bool  { return &v }
func cashflowBillFixtureFloat(v float64) *float64 {
	return &v
}

func cashflowBillFixtureRecord(closing string, total *int64) cashflowBillRecord {
	return cashflowBillRecord{
		ID: cashflowBillFixtureBillID, AccountID: cashflowBillFixtureCardID, Card: cashflowBillFixtureCard,
		DueDate: cashflowBillFixtureDueDate, ClosingDate: closing, TotalCents: total,
	}
}

func cashflowBillFixtureRow(id string, amount float64, typ string) cashflowRow {
	return cashflowRow{
		ID: id, AccountID: cashflowBillFixtureCardID, Date: "2026-12-10",
		Description: testfixture.Description(id), Amount: amount, Type: typ, Status: txStatusPosted,
		BillID: cashflowBillFixtureBillID,
	}
}

func cashflowBillFixtureCardRow(row cashflowRow) cashflowClassified {
	return cashflowBillFixtureClassify(cashflowInput{Row: row, AccountType: accountTypeCredit, Classes: cashflowBillFixtureClasses, Today: cashflowBillFixtureToday})
}

func cashflowBillFixtureBankRow(row cashflowRow) cashflowClassified {
	return cashflowBillFixtureClassify(cashflowInput{Row: row, AccountType: accountTypeBank, Classes: cashflowBillFixtureClasses, Today: cashflowBillFixtureToday})
}

func cashflowBillFixtureClassify(in cashflowInput) cashflowClassified {
	return cashflowClassified{Input: in, Result: classifyCashflow(in)}
}

// cashflowBillFixtureBuy is a 79.00 card purchase: it adds 7900 centavos to the expected total.
func cashflowBillFixtureBuy() cashflowClassified {
	return cashflowBillFixtureCardRow(cashflowBillFixtureRow("fake-tx-buy", 79, txTypeDebit))
}

func cashflowBillFixtureWant(closing, status string, total *int64, matches *bool, diff *int64) models.CashflowBill {
	return models.CashflowBill{
		BillID: cashflowBillFixtureBillID, AccountID: cashflowBillFixtureCardID, Card: cashflowBillFixtureCard,
		DueDate: cashflowBillFixtureDueDate, ClosingDate: closing, Status: status,
		TotalCents: total, Matches: matches, DiffCents: diff,
	}
}

func TestCashflowBillMatchesCompareClosedTotals(t *testing.T) {
	refund := cashflowBillFixtureRow("fake-tx-refund", -30, txTypeCredit)
	payment := cashflowBillFixtureRow("fake-tx-payment", 500, txTypeCredit)
	payment.PluggyCategoryID = cashflowBillFixturePayCatID
	foreign := cashflowBillFixtureRow("fake-tx-foreign", 999, txTypeDebit)
	foreign.AmountAccountCurrency = cashflowBillFixtureFloat(79)
	unknown := cashflowBillFixtureRow("fake-tx-unknown", -5, txTypeDebit)
	unknown.AccountID = cashflowBillFixtureBankID
	unknown.BillID = "fake-bill-other"
	otherAccount := cashflowBillFixtureRow("fake-tx-other-account", -5, txTypeDebit)
	otherAccount.AccountID = cashflowBillFixtureBankID

	kindMoveValue := kindMove
	kindOverridePayment := cashflowBillFixtureRow("fake-tx-kind-payment", 500, txTypeCredit)
	kindOverridePayment.PluggyCategoryID = cashflowBillFixturePayCatID
	pendingPayment := cashflowBillFixtureRow("fake-tx-pending-payment", 300, txTypeCredit)
	pendingPayment.PluggyCategoryID = cashflowBillFixturePayCatID
	pendingPayment.Status = txStatusPending
	pendingPayment.Date = "2026-12-30"
	transferPayment := cashflowBillFixtureRow("fake-tx-transfer-payment", 200, txTypeCredit)
	transferPayment.PluggyCategoryID = cashflowBillFixtureXferCatID

	tests := []struct {
		name  string
		bills []cashflowBillRecord
		rows  []cashflowClassified
		want  []models.CashflowBill
	}{
		{
			name:  "exact match",
			bills: []cashflowBillRecord{cashflowBillFixtureRecord(cashflowBillFixtureClosing, cashflowBillFixtureInt(7900))},
			rows:  []cashflowClassified{cashflowBillFixtureBuy()},
			want: []models.CashflowBill{cashflowBillFixtureWant(cashflowBillFixtureClosing, cashflowBillClosed,
				cashflowBillFixtureInt(7900), cashflowBillFixtureBool(true), cashflowBillFixtureInt(0))},
		},
		{
			name:  "card payment carrying the bill id is not counted",
			bills: []cashflowBillRecord{cashflowBillFixtureRecord(cashflowBillFixtureClosing, cashflowBillFixtureInt(7900))},
			rows:  []cashflowClassified{cashflowBillFixtureBuy(), cashflowBillFixtureCardRow(payment)},
			want: []models.CashflowBill{cashflowBillFixtureWant(cashflowBillFixtureClosing, cashflowBillClosed,
				cashflowBillFixtureInt(7900), cashflowBillFixtureBool(true), cashflowBillFixtureInt(0))},
		},
		{
			name:  "foreign purchase counted at amount_account_currency",
			bills: []cashflowBillRecord{cashflowBillFixtureRecord(cashflowBillFixtureClosing, cashflowBillFixtureInt(7900))},
			rows:  []cashflowClassified{cashflowBillFixtureCardRow(foreign)},
			want: []models.CashflowBill{cashflowBillFixtureWant(cashflowBillFixtureClosing, cashflowBillClosed,
				cashflowBillFixtureInt(7900), cashflowBillFixtureBool(true), cashflowBillFixtureInt(0))},
		},
		{
			name:  "refund reduces the expected total",
			bills: []cashflowBillRecord{cashflowBillFixtureRecord(cashflowBillFixtureClosing, cashflowBillFixtureInt(4900))},
			rows:  []cashflowClassified{cashflowBillFixtureBuy(), cashflowBillFixtureCardRow(refund)},
			want: []models.CashflowBill{cashflowBillFixtureWant(cashflowBillFixtureClosing, cashflowBillClosed,
				cashflowBillFixtureInt(4900), cashflowBillFixtureBool(true), cashflowBillFixtureInt(0))},
		},
		{
			name:  "mismatch reports the exact difference",
			bills: []cashflowBillRecord{cashflowBillFixtureRecord(cashflowBillFixtureClosing, cashflowBillFixtureInt(8000))},
			rows:  []cashflowClassified{cashflowBillFixtureBuy()},
			want: []models.CashflowBill{cashflowBillFixtureWant(cashflowBillFixtureClosing, cashflowBillClosed,
				cashflowBillFixtureInt(8000), cashflowBillFixtureBool(false), cashflowBillFixtureInt(100))},
		},
		{
			name:  "row with an unknown bill id is ignored",
			bills: []cashflowBillRecord{cashflowBillFixtureRecord(cashflowBillFixtureClosing, cashflowBillFixtureInt(7900))},
			rows:  []cashflowClassified{cashflowBillFixtureBuy(), cashflowBillFixtureBankRow(unknown)},
			want: []models.CashflowBill{cashflowBillFixtureWant(cashflowBillFixtureClosing, cashflowBillClosed,
				cashflowBillFixtureInt(7900), cashflowBillFixtureBool(true), cashflowBillFixtureInt(0))},
		},
		{
			name:  "bank row with the bill id in another account is not counted",
			bills: []cashflowBillRecord{cashflowBillFixtureRecord(cashflowBillFixtureClosing, cashflowBillFixtureInt(7900))},
			rows:  []cashflowClassified{cashflowBillFixtureBuy(), cashflowBillFixtureBankRow(otherAccount)},
			want: []models.CashflowBill{cashflowBillFixtureWant(cashflowBillFixtureClosing, cashflowBillClosed,
				cashflowBillFixtureInt(7900), cashflowBillFixtureBool(true), cashflowBillFixtureInt(0))},
		},
		{
			name:  "card payment with a kind override is not counted",
			bills: []cashflowBillRecord{cashflowBillFixtureRecord(cashflowBillFixtureClosing, cashflowBillFixtureInt(7900))},
			rows: []cashflowClassified{cashflowBillFixtureBuy(),
				cashflowBillFixtureCardRowWithOverride(kindOverridePayment, cashflowOverride{Kind: &kindMoveValue})},
			want: []models.CashflowBill{cashflowBillFixtureWant(cashflowBillFixtureClosing, cashflowBillClosed,
				cashflowBillFixtureInt(7900), cashflowBillFixtureBool(true), cashflowBillFixtureInt(0))},
		},
		{
			name:  "future pending card payment with the bill id is not counted",
			bills: []cashflowBillRecord{cashflowBillFixtureRecord(cashflowBillFixtureClosing, cashflowBillFixtureInt(7900))},
			rows:  []cashflowClassified{cashflowBillFixtureBuy(), cashflowBillFixtureCardRow(pendingPayment)},
			want: []models.CashflowBill{cashflowBillFixtureWant(cashflowBillFixtureClosing, cashflowBillClosed,
				cashflowBillFixtureInt(7900), cashflowBillFixtureBool(true), cashflowBillFixtureInt(0))},
		},
		{
			name:  "cash_transfer class payment is not counted",
			bills: []cashflowBillRecord{cashflowBillFixtureRecord(cashflowBillFixtureClosing, cashflowBillFixtureInt(7900))},
			rows:  []cashflowClassified{cashflowBillFixtureBuy(), cashflowBillFixtureCardRow(transferPayment)},
			want: []models.CashflowBill{cashflowBillFixtureWant(cashflowBillFixtureClosing, cashflowBillClosed,
				cashflowBillFixtureInt(7900), cashflowBillFixtureBool(true), cashflowBillFixtureInt(0))},
		},
		{
			name:  "closing date equal to today is closed",
			bills: []cashflowBillRecord{cashflowBillFixtureRecord(cashflowBillFixtureToday, cashflowBillFixtureInt(7900))},
			rows:  []cashflowClassified{cashflowBillFixtureBuy()},
			want: []models.CashflowBill{cashflowBillFixtureWant(cashflowBillFixtureToday, cashflowBillClosed,
				cashflowBillFixtureInt(7900), cashflowBillFixtureBool(true), cashflowBillFixtureInt(0))},
		},
		{
			name:  "nil total leaves flags null",
			bills: []cashflowBillRecord{cashflowBillFixtureRecord(cashflowBillFixtureClosing, nil)},
			rows:  []cashflowClassified{cashflowBillFixtureBuy()},
			want:  []models.CashflowBill{cashflowBillFixtureWant(cashflowBillFixtureClosing, cashflowBillClosed, nil, nil, nil)},
		},
		{
			name:  "empty closing date is open",
			bills: []cashflowBillRecord{cashflowBillFixtureRecord("", cashflowBillFixtureInt(7900))},
			rows:  []cashflowClassified{cashflowBillFixtureBuy()},
			want:  []models.CashflowBill{cashflowBillFixtureWant("", cashflowBillOpen, cashflowBillFixtureInt(7900), nil, nil)},
		},
		{
			name:  "closing date after today is open",
			bills: []cashflowBillRecord{cashflowBillFixtureRecord("2026-12-22", cashflowBillFixtureInt(7900))},
			rows:  []cashflowClassified{cashflowBillFixtureBuy()},
			want:  []models.CashflowBill{cashflowBillFixtureWant("2026-12-22", cashflowBillOpen, cashflowBillFixtureInt(7900), nil, nil)},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := cashflowBillMatches(tt.bills, tt.rows, cashflowBillFixtureToday)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("cashflowBillMatches() = %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestCashflowBillMatchesOrdersByDueDateThenID(t *testing.T) {
	bills := []cashflowBillRecord{
		{ID: "fake-bill-b", DueDate: "2027-01-10"},
		{ID: "fake-bill-a", DueDate: "2027-02-10"},
		{ID: "fake-bill-0", DueDate: "2027-01-10"},
	}
	got := cashflowBillMatches(bills, nil, cashflowBillFixtureToday)
	want := []string{"fake-bill-a", "fake-bill-0", "fake-bill-b"}
	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].BillID != want[i] {
			t.Errorf("position %d = %s, want %s", i, got[i].BillID, want[i])
		}
	}
}

func TestCashflowBillMatchesEmptyIsNotNil(t *testing.T) {
	got := cashflowBillMatches(nil, nil, cashflowBillFixtureToday)
	if got == nil {
		t.Fatal("cashflowBillMatches(nil, nil) = nil, want empty slice")
	}
	if len(got) != 0 {
		t.Errorf("len = %d, want 0", len(got))
	}
}
