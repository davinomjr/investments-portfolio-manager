package cashflowfake

import (
	"encoding/json"
	"fmt"
	"time"

	"investments-portfolio-manager/backend/internal/testfixture"
)

// Pluggy category ids from the cash flow seed.
const (
	catGroceries   = "10000000"
	catEatingOut   = "11000000"
	catShopping    = "08000000"
	catClothing    = "08010000"
	catLeisure     = "07030000"
	catCardPayment = "05100000"
	catInvestment  = "03000000"
)

const (
	salaryDay     = 5
	rsuDay        = 9
	cardPayDay    = 10
	investmentDay = 15
	billDueDay    = 10
	billCloseDay  = 5
	salaryCents   = int64(300000)
	rsuCents      = int64(150000)
	investCents   = int64(-100000)
	txIDFormat    = "fake-tx-%04d"
	billIDFormat  = "fake-bill-%03d"

	// Shopping (catClothing) and Leisure (catLeisure) carry the colour shape.
	// Shopping is named the same as catShopping, whose rows add 53000 a month,
	// so its solve is on the category total: 153000 a month, 215000 last month,
	// 31% over the six-month average. Leisure is 60000 a month, 48000 last
	// month, 17% under the average.
	shapeDayA    = 19
	shapeDayB    = 8
	shapeSteadyA = int64(-100000)
	shapeLastA   = int64(-162000)
	shapeSteadyB = int64(-60000)
	shapeLastB   = int64(-48000)
	lastFullOff  = -1

	// Bills outside the matched state: a total that differs by this many cents,
	// a null total, and the open bill that closes after today.
	billMismatchOff   = -2
	billMismatchCents = int64(5000)
	billNullOff       = -3
	billOpenOff       = 1

	fieldCardMeta = "creditCardMetadata"
	fieldBillID   = "billId"
	accountType   = "BANK"
	accountCredit = "CREDIT"
	subtypeChk    = "CHECKING_ACCOUNT"
	subtypeCard   = "CREDIT_CARD"
	fieldID       = "id"
	fieldType     = "type"
	fieldSubtype  = "subtype"
	fieldName     = "name"
	fieldCurrency = "currencyCode"
	fieldTax      = "taxNumber"
	fieldStatus   = "status"
	fieldDue      = "dueDate"
	fieldClosing  = "billClosingDate"
	fieldTotal    = "totalAmount"
	fieldTotalCur = "totalAmountCurrencyCode"
	updatedStatus = "UPDATED"
	fieldBalance  = "balance"
	fakeBalance   = 1000.5
)

// template is one recurring fake row: a day of the month, a Pluggy category
// and a base amount in cents (negative for debits).
type template struct {
	day   int
	cat   string
	label string
	cents int64
}

// Every template is constant from month to month. Shopping and Leisure rows
// come from the shape constants instead, so their last month can be solved.
var bankSpending = []template{
	{3, catGroceries, "groceries", -42000},
	{6, catEatingOut, "eating out", -9000},
	{12, catGroceries, "groceries top-up", -18000},
	{14, catShopping, "shopping", -22000},
	{17, catEatingOut, "eating out weekend", -12000},
}

var cardPurchases = []template{
	{4, catGroceries, "card groceries", -26000},
	{11, catShopping, "card shopping", -31000},
	{15, catEatingOut, "card dinner", -8500},
}

// generator collects the fake Pluggy bodies for the bank and card accounts.
type generator struct {
	h     testfixture.Helper
	today time.Time
	seq   int
	bank  []string
	card  []string
	bills []string
}

// loadFake fills the fake Pluggy server with the rows and bills for the
// months before today, the current month up to today, and the open bill
// that closes next month.
func loadFake(h testfixture.Helper, fake *testfixture.FakePluggy, today time.Time) {
	g := &generator{h: h, today: startOfDay(today)}
	for off := -monthsBack; off <= billOpenOff; off++ {
		g.month(off)
	}
	fake.SetItems(map[string]string{
		fakeItemBank: itemJSON(fakeItemBank),
		fakeItemCard: itemJSON(fakeItemCard),
	})
	fake.SetAccounts(fakeItemBank, accountJSON(fakeAccBank, accountType, subtypeChk, fakeBankName))
	fake.SetAccounts(fakeItemCard, accountJSON(fakeAccCard, accountCredit, subtypeCard, fakeCardName))
	fake.SetTransactions(fakeAccBank, g.bank...)
	fake.SetTransactions(fakeAccCard, g.card...)
	fake.SetBills(fakeAccCard, g.bills...)
}

func startOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, brt)
}

// month adds one calendar month, offset from the current one. The current
// month keeps only the rows on or before today.
func (g *generator) month(off int) {
	first := time.Date(g.today.Year(), g.today.Month()+time.Month(off), 1, 0, 0, 0, 0, brt)
	bill := billID(off)

	g.add(&g.bank, first, salaryDay, creditType, fakeSalaryCat, "salary", fakeTaxNumber, fakeSalaryISPB, "", salaryCents)
	g.add(&g.bank, first, rsuDay, creditType, "", "RSU", fakeProviderCompany, "", "", rsuCents)
	g.add(&g.bank, first, investmentDay, debitType, catInvestment, "investment contribution", "", "", "", investCents)
	for _, t := range bankSpending {
		g.add(&g.bank, first, t.day, debitType, t.cat, t.label, "", "", "", t.cents)
	}
	shapeA, shapeB := shapeSteadyA, shapeSteadyB
	if off == lastFullOff {
		shapeA, shapeB = shapeLastA, shapeLastB
	}
	g.add(&g.bank, first, shapeDayA, debitType, catClothing, "clothing", "", "", "", shapeA)
	g.add(&g.bank, first, shapeDayB, debitType, catLeisure, "leisure", "", "", "", shapeB)

	// The bill total is the sum of the card rows that reached the database,
	// so a current month cut at today still matches its own bill. Card
	// purchases are positive on the card account, unlike bank debits.
	var cardTotal int64
	for _, t := range cardPurchases {
		if g.add(&g.card, first, t.day, debitType, t.cat, t.label, "", "", bill, -t.cents) {
			cardTotal += t.cents
		}
	}
	g.add(&g.bank, first, cardPayDay, debitType, catCardPayment, "card bill payment", "", "", "", cardTotal)
	g.add(&g.card, first, cardPayDay, creditType, catCardPayment, "card bill payment", "", "", "", -cardTotal)
	g.bill(first, off, cardTotal)
}

// add appends one transaction on the given day of the month, unless that day
// is after today. A non-empty bill tags the row to that card bill.
func (g *generator) add(dst *[]string, first time.Time, day int, typ, cat, label, payerDoc, payerISPB, bill string, cents int64) bool {
	date := first.AddDate(0, 0, day-1)
	if date.After(g.today) {
		return false
	}
	g.seq++
	body, err := testfixture.FullPluggyTransaction(g.h, testfixture.PluggyTxInput{
		ID: fmt.Sprintf(txIDFormat, g.seq), Date: date.Format(time.DateOnly), Type: typ,
		Amount: float64(cents) / centsPerUnit, CategoryID: cat, Description: label,
		PayerDocument: payerDoc, PayerISPB: payerISPB,
	})
	if err != nil {
		g.h.Fatalf("build fake transaction: %v", err)
		return false
	}
	if bill != "" {
		body = withBill(g.h, body, bill)
	}
	*dst = append(*dst, body)
	return true
}

// withBill sets the card metadata bill id the sync maps onto the row.
func withBill(h testfixture.Helper, body, bill string) string {
	var tx map[string]any
	if err := json.Unmarshal([]byte(body), &tx); err != nil {
		h.Fatalf("decode fake transaction: %v", err)
		return ""
	}
	tx[fieldCardMeta] = map[string]any{fieldBillID: bill}
	return mustJSON(h, tx)
}

// billID numbers bills from the oldest month, so the first is fake-bill-001.
func billID(off int) string {
	return fmt.Sprintf(billIDFormat, off+monthsBack+1)
}

// bill writes the statement for one month. Its total is the sum of the card
// rows, except for the seeded mismatch, the null total, and the open bill,
// which has no total until it closes.
func (g *generator) bill(first time.Time, off int, cardTotal int64) {
	closing := first.AddDate(0, 0, billCloseDay-1)
	due := first.AddDate(0, 0, billDueDay-1)
	var total any
	switch off {
	case billOpenOff, billNullOff:
	case billMismatchOff:
		total = centsToUnits(-cardTotal + billMismatchCents)
	default:
		total = centsToUnits(-cardTotal)
	}
	g.bills = append(g.bills, mustJSON(g.h, map[string]any{
		fieldID:       billID(off),
		fieldClosing:  closing.Format(time.DateOnly),
		fieldDue:      due.Format(time.DateOnly),
		fieldTotal:    total,
		fieldTotalCur: fakeCurrency,
	}))
}

func centsToUnits(cents int64) float64 {
	return float64(cents) / centsPerUnit
}

func itemJSON(id string) string {
	return fmt.Sprintf(`{"%s":"%s","%s":"%s"}`, fieldID, id, fieldStatus, updatedStatus)
}

func accountJSON(id, typ, subtype, name string) string {
	return fmt.Sprintf(`{"%s":"%s","%s":"%s","%s":"%s","%s":"%s","%s":"%s","%s":%g,"%s":"%s"}`,
		fieldID, id, fieldType, typ, fieldSubtype, subtype, fieldName, name,
		fieldCurrency, fakeCurrency, fieldBalance, fakeBalance, fieldTax, fakeTaxNumber)
}

func mustJSON(h testfixture.Helper, v any) string {
	body, err := json.Marshal(v)
	if err != nil {
		h.Fatalf("encode fake bill: %v", err)
		return ""
	}
	return string(body)
}
