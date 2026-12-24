package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/config"
	"investments-portfolio-manager/backend/internal/testfixture"
)

// Fake identifiers. The provider, employer and broker appear only by role.
const (
	goldItemBank        = "gold-item-bank"
	goldItemCard        = "gold-item-card"
	goldAccBank         = "gold-acc-bank"
	goldAccSavings      = "gold-acc-savings"
	goldAccCard         = "gold-acc-card"
	goldTaxNumber       = "11111111111"
	goldSalaryISPB      = "12345678"
	goldProviderCompany = "12345678000190"
	goldProviderISPB    = "23456789"
	goldConnectedISPB   = "34567890"
	goldMarketplaceISPB = "45678901"
	goldLiquidityTicker = "GOLDLIQ"
	goldLiquidityMarker = "GOLDLIQMARK"
	goldSalaryCat       = "fake-cat-salary"
	goldReserveCents    = int64(8000000)

	goldCatGroceries = "10000000"
	goldCatEating    = "11000000"
	goldCatShopping  = "08000000"
	goldCatLeisure   = "07030000"
	goldCatInvest    = "03000000"
	goldCatCardPay   = "05100000"
	goldCatGeneric   = "05000000"
	goldCatUnmapped  = "00000000"
	goldCatIncome    = "01000000"

	goldFirstMonth = 9
	goldLastMonth  = 12
	goldBillDay    = 5
	goldDueDay     = 10
	goldFXCents    = 4250
	goldFXCardCent = 23000
	goldDateLayout = "2006-01-02"
	goldMonthKey   = "gold-%02d-%s"
	goldBillIDFmt  = "gold-bill-%02d"
	goldBillLabel  = "creditCardMetadata"
)

// goldNow is the fixed clock of the service: the API and the sync read the same day.
var goldNow = time.Date(2026, time.December, 15, 12, 0, 0, 0, snapshotLocation)

// goldTx is one fake Pluggy transaction, given per month. Amounts are signed as the bank reports them.
type goldTx struct {
	slug, desc, cat, typ string
	day                  int
	cents                int64
	payerDoc, payerISPB  string
	receiverDoc          string
	receiverISPB         string
	noCurrency           bool
	currency             string
	fxCents              int64
}

const (
	goldCredit = "CREDIT"
	goldDebit  = "DEBIT"
)

// goldBankMonthly is the checking account of every month. Each row is a case the page classifies differently.
var goldBankMonthly = []goldTx{
	{slug: "salary", day: 5, typ: goldCredit, cat: goldSalaryCat, desc: "salary deposit", cents: 500000, payerDoc: goldTaxNumber, payerISPB: goldSalaryISPB},
	{slug: "provider-company", day: 9, typ: goldCredit, cat: goldCatIncome, desc: "rsu vest", cents: 150000, payerDoc: goldProviderCompany},
	{slug: "provider-account", day: 11, typ: goldCredit, cat: goldCatIncome, desc: "provider account credit", cents: 80000, payerDoc: goldTaxNumber, payerISPB: goldProviderISPB},
	{slug: "provider-out", day: 13, typ: goldDebit, cat: goldCatGeneric, desc: "provider withdrawal", cents: -300000, receiverDoc: goldTaxNumber, receiverISPB: goldProviderISPB},
	{slug: "own-out", day: 14, typ: goldDebit, cat: goldCatGeneric, desc: "own account move", cents: -200000, receiverDoc: goldTaxNumber, receiverISPB: goldConnectedISPB},
	{slug: "own-in", day: 16, typ: goldCredit, cat: goldCatGeneric, desc: "own account return", cents: 100000, payerDoc: goldTaxNumber, payerISPB: goldConnectedISPB},
	{slug: "investment", day: 15, typ: goldDebit, cat: goldCatInvest, desc: "investment contribution", cents: -100000},
	{slug: "fund-marker", day: 17, typ: goldDebit, cat: goldCatInvest, desc: "gold fund " + goldLiquidityMarker, cents: -50000},
	{slug: "marketplace", day: 18, typ: goldCredit, cat: goldCatIncome, desc: "marketplace payout", cents: 10000, payerDoc: goldTaxNumber, payerISPB: goldMarketplaceISPB},
	{slug: "foreign-bank", day: 20, typ: goldDebit, cat: goldCatShopping, desc: "gold foreign bank shop", cents: -15000, fxCents: 3000, currency: "USD"},
	{slug: "taxi", day: 7, typ: goldDebit, cat: goldCatLeisure, desc: "gold taxi ride", cents: -8000},
	{slug: "refund", day: 19, typ: goldCredit, cat: goldCatShopping, desc: "gold refund shop", cents: 4500},
	{slug: "no-currency", day: 21, typ: goldDebit, cat: goldCatGroceries, desc: "gold no currency debit", cents: -2500, noCurrency: true},
	{slug: "manual-edit", day: 22, typ: goldDebit, cat: goldCatEating, desc: "gold manual edit", cents: -3100},
	{slug: "kind-edit", day: 23, typ: goldDebit, cat: goldCatGeneric, desc: "gold kind edit", cents: -3300},
	{slug: "unmapped", day: 25, typ: goldDebit, cat: goldCatUnmapped, desc: "gold unmapped debit", cents: -1500},
	{slug: "groceries", day: 3, typ: goldDebit, cat: goldCatGroceries, desc: "groceries", cents: -42000},
	{slug: "eating", day: 6, typ: goldDebit, cat: goldCatEating, desc: "eating out", cents: -9000},
	{slug: "shopping", day: 14, typ: goldDebit, cat: goldCatShopping, desc: "shopping", cents: -22000},
}

// goldCardMonthly are the card purchases, positive as the card account reports them.
var goldCardMonthly = []goldTx{
	{slug: "card-groceries", day: 4, typ: goldDebit, cat: goldCatGroceries, desc: "card groceries", cents: 26000},
	{slug: "card-shopping", day: 11, typ: goldDebit, cat: goldCatShopping, desc: "card shopping", cents: 31000},
	{slug: "card-dinner", day: 15, typ: goldDebit, cat: goldCatEating, desc: "card dinner", cents: 8500},
	{slug: "card-merchant", day: 12, typ: goldDebit, cat: goldCatShopping, desc: "gold merchant coffee", cents: 4321},
}

// goldSavingsMonthly is the second bank account of the bank item, with no currency field.
var goldSavingsMonthly = []goldTx{
	{slug: "interest", day: 2, typ: goldCredit, desc: "gold interest", cents: 1234, noCurrency: true},
	{slug: "savings-out", day: 18, typ: goldDebit, cat: goldCatGeneric, desc: "gold savings withdrawal", cents: -2000, receiverDoc: goldTaxNumber, receiverISPB: goldConnectedISPB, noCurrency: true},
}

// goldDataset is the fake Pluggy data and the stored settings the golden is recorded from.
type goldDataset struct {
	bank, card, savings []string
	bills               []string
}

// goldDay is the date of a row in month m, or false when it is after the fixed clock.
func goldDay(m time.Month, day int) (string, bool) {
	d := time.Date(goldNow.Year(), m, day, 0, 0, 0, 0, snapshotLocation)
	return d.Format(goldDateLayout), !d.After(goldNow)
}

// add appends one transaction. Rows with no currency field have it removed after the fake builds them.
func (ds *goldDataset) add(t *testing.T, dst *[]string, id, date, status string, g goldTx, billID string) {
	t.Helper()
	in := testfixture.PluggyTxInput{
		ID: id, Date: date, Type: g.typ, Status: status, Amount: float64(g.cents) / 100,
		CategoryID: g.cat, Description: g.desc, PayerDocument: g.payerDoc, PayerISPB: g.payerISPB,
		ReceiverDocument: g.receiverDoc, ReceiverISPB: g.receiverISPB,
	}
	if g.fxCents != 0 {
		fx := float64(g.fxCents) / 100
		in.AmountInAccountCurrency = &fx
	}
	body, err := testfixture.FullPluggyTransaction(t, in)
	if err != nil {
		t.Fatalf("build transaction %s: %v", id, err)
	}
	var tx map[string]any
	if err := json.Unmarshal([]byte(body), &tx); err != nil {
		t.Fatalf("decode transaction %s: %v", id, err)
	}
	if g.noCurrency {
		delete(tx, "currencyCode")
	}
	if g.currency != "" {
		tx["currencyCode"] = g.currency
	}
	if billID != "" {
		tx[goldBillLabel] = map[string]any{"billId": billID}
	}
	out, err := json.Marshal(tx)
	if err != nil {
		t.Fatalf("encode transaction %s: %v", id, err)
	}
	*dst = append(*dst, string(out))
}

// build fills the datasets for every month from goldFirstMonth to goldLastMonth, and the committed row.
func (ds *goldDataset) build(t *testing.T) {
	t.Helper()
	for m := goldFirstMonth; m <= goldLastMonth; m++ {
		month := time.Month(m)
		var cardTotal int64
		var purchases []goldTx
		purchases = append(purchases, goldCardMonthly...)
		if m == 11 {
			purchases = append(purchases, goldTx{slug: "foreign", day: 12, typ: goldDebit, cat: goldCatShopping,
				desc: "gold foreign shop", cents: goldFXCardCent, fxCents: goldFXCents, currency: "USD"})
		}
		billID := fmt.Sprintf(goldBillIDFmt, m)
		for _, g := range purchases {
			date, ok := goldDay(month, g.day)
			if !ok {
				continue
			}
			ds.add(t, &ds.card, fmt.Sprintf(goldMonthKey, m, g.slug), date, "", g, billID)
			cardTotal += g.cents
		}
		for _, g := range goldBankMonthly {
			date, ok := goldDay(month, g.day)
			if !ok {
				continue
			}
			ds.add(t, &ds.bank, fmt.Sprintf(goldMonthKey, m, g.slug), date, "", g, "")
		}
		// The savings account starts a month after the others, so the first month has accounts that are not covered.
		for _, g := range goldSavingsMonthly {
			if m == goldFirstMonth {
				break
			}
			date, ok := goldDay(month, g.day)
			if !ok {
				continue
			}
			ds.add(t, &ds.savings, fmt.Sprintf(goldMonthKey, m, "sav-"+g.slug), date, "", g, "")
		}
		payDate, ok := goldDay(month, goldDueDay)
		if ok {
			pay := goldTx{typ: goldDebit, cat: goldCatCardPay, desc: "card bill payment", cents: -cardTotal}
			ds.add(t, &ds.bank, fmt.Sprintf(goldMonthKey, m, "card-payment"), payDate, "", pay, "")
			credit := goldTx{typ: goldCredit, cat: goldCatCardPay, desc: "card bill payment", cents: cardTotal}
			ds.add(t, &ds.card, fmt.Sprintf(goldMonthKey, m, "card-payment-card"), payDate, "", credit, "")
		}
		total := fmt.Sprintf("%.2f", float64(cardTotal)/100)
		closing := time.Date(goldNow.Year(), month, goldBillDay, 0, 0, 0, 0, snapshotLocation).Format(goldDateLayout)
		due := time.Date(goldNow.Year(), month, goldDueDay, 0, 0, 0, 0, snapshotLocation).Format(goldDateLayout)
		ds.bills = append(ds.bills, fmt.Sprintf(`{"id":%q,"billClosingDate":%q,"dueDate":%q,"totalAmount":%s,"totalAmountCurrencyCode":"BRL"}`,
			billID, closing, due, total))
	}
	ds.add(t, &ds.bank, "gold-12-committed", "2026-12-20", "PENDING",
		goldTx{typ: goldDebit, cat: goldCatEating, desc: "gold committed later", cents: -700}, "")
}

// goldAccount is the JSON of one account, with the currency left out when none is given.
func goldAccount(t *testing.T, id, typ, subtype, name, currency string) string {
	t.Helper()
	acc := map[string]any{"id": id, "type": typ, "subtype": subtype, "name": name, "balance": 1000.5, "taxNumber": goldTaxNumber}
	if currency != "" {
		acc["currencyCode"] = currency
	}
	body, err := json.Marshal(acc)
	if err != nil {
		t.Fatalf("encode account: %v", err)
	}
	return string(body)
}

// goldCashflowConfig is the provider and liquidity setup the golden runs with.
func goldCashflowConfig() config.CashflowConfig {
	reserve := goldReserveCents
	return config.CashflowConfig{
		SalaryISPBs:        []string{goldSalaryISPB},
		ProviderCompanyIDs: []string{goldProviderCompany},
		ProviderISPBs:      []string{goldProviderISPB},
		ConnectedISPBs:     []string{goldConnectedISPB},
		MarketplaceISPBs:   []string{goldMarketplaceISPB},
		LiquidityTickers:   []string{goldLiquidityTicker},
		LiquidityMarkers:   []string{goldLiquidityMarker},
		ReserveCents:       &reserve,
	}
}

// goldRules are stored through the page's table, newest position first, so the first matching one wins.
func goldRules() []config.CashflowRule {
	return []config.CashflowRule{
		{ID: "gold_provider", Match: "provider account", AccountType: config.RuleAccountBank, Direction: config.RuleDirectionCredit, Category: "Shopping"},
		{ID: "gold_taxi", Match: "gold taxi", AccountType: config.RuleAccountBank, Direction: config.RuleDirectionDebit, Category: "Travel"},
		{ID: "gold_fund", Match: "gold fund", AccountType: config.RuleAccountBank, Direction: config.RuleDirectionDebit, Class: classInvestmentMove},
		{ID: "gold_refund", Match: "gold refund", AccountType: config.RuleAccountBank, Direction: config.RuleDirectionCredit, Category: "Shopping"},
		{ID: "gold_merchant", Match: "gold merchant", AccountType: config.RuleAccountCredit, Direction: config.RuleDirectionDebit, Category: "Shopping"},
		{ID: "gold_kind", Match: "gold kind", AccountType: config.RuleAccountBank, Direction: config.RuleDirectionDebit, Category: "Eating Out"},
	}
}

// goldOverride is one manual edit: a category, a kind, the reviewed mark or a month offset.
type goldOverride struct {
	id, category, kind string
	reviewed           *int
	monthOffset        *int
}

// goldOverrides covers the edits the rules and the classifier treat differently.
func goldOverrides() []goldOverride {
	one := 1
	shift := 1
	return []goldOverride{
		{id: "gold-11-manual-edit", category: "Groceries"},
		{id: "gold-11-kind-edit", kind: "spending"},
		{id: "gold-11-groceries", reviewed: &one},
		{id: "gold-10-eating", monthOffset: &shift},
		{id: "gold-12-committed", category: "Eating Out"},
		{id: "gold-11-foreign", category: "Groceries"},
		{id: "gold-11-provider-out", kind: "spending"},
	}
}

// goldSnapshots writes one liquidity balance per month, rising across the window.
func goldSnapshots(t *testing.T, svc *Service) {
	t.Helper()
	for i, m := range []time.Month{9, 10, 11, 12} {
		day := time.Date(goldNow.Year(), m, 28, 0, 0, 0, 0, snapshotLocation).Format(goldDateLayout)
		value := float64(60000 + i*10000)
		if _, err := svc.DB.ExecContext(context.Background(), `INSERT OR REPLACE INTO position_snapshots
			(snapshot_date, ticker, asset_type, currency, quantity, avg_price, last_price, cost_basis_brl, market_value_brl, quote_status, captured_at)
			VALUES (?, ?, 'FAKE', 'BRL', 1, ?, ?, ?, ?, 'fake', ?)`,
			day, goldLiquidityTicker, value, value, value, value, day+"T12:00:00Z"); err != nil {
			t.Fatalf("write liquidity snapshot: %v", err)
		}
	}
}

// goldSetUp runs the real accounts sync against the fake Pluggy server, twice as the page's history
// needs, and stores the rules, overrides and liquidity the golden reads. It returns the service on the fixed clock.
func goldSetUp(t *testing.T) *Service {
	t.Helper()
	return goldSetUpWith(t, false)
}

// goldSetUpWith is goldSetUp, and with foreign it also configures and syncs the held-out foreign item.
func goldSetUpWith(t *testing.T, foreign bool) *Service {
	t.Helper()
	fake := testfixture.NewFakePluggy(t)
	items := []string{goldItemBank, goldItemCard}
	if foreign {
		items = append(items, goldItemForeign)
	}
	cfg := config.Config{
		DefaultUserID:      1,
		PluggyClientID:     testfixture.FakePluggyClientID,
		PluggyClientSecret: testfixture.FakePluggyClientSecret,
		PluggyBaseURL:      fake.URL(),
		PluggyItemIDs:      items,
		Cashflow:           goldCashflowConfig(),
	}
	svc := newTestServiceWithConfig(t, cfg)
	svc.now = func() time.Time { return goldNow }

	ds := &goldDataset{}
	ds.build(t)
	itemStatus := map[string]string{
		goldItemBank: `{"id":"` + goldItemBank + `","status":"UPDATED"}`,
		goldItemCard: `{"id":"` + goldItemCard + `","status":"UPDATED"}`,
	}
	if foreign {
		itemStatus[goldItemForeign] = `{"id":"` + goldItemForeign + `","status":"UPDATED"}`
	}
	fake.SetItems(itemStatus)
	fake.SetAccounts(goldItemBank,
		goldAccount(t, goldAccBank, "BANK", "CHECKING_ACCOUNT", "Checking", "BRL"),
		goldAccount(t, goldAccSavings, "BANK", "SAVINGS_ACCOUNT", "Savings", ""))
	fake.SetAccounts(goldItemCard, goldAccount(t, goldAccCard, "CREDIT", "CREDIT_CARD", "Card", "BRL"))
	fake.SetTransactions(goldAccBank, ds.bank...)
	fake.SetTransactions(goldAccSavings, ds.savings...)
	fake.SetTransactions(goldAccCard, ds.card...)
	fake.SetBills(goldAccCard, ds.bills...)
	accounts := []string{goldAccBank, goldAccSavings, goldAccCard}
	if foreign {
		accounts = append(accounts, goldAddForeignItem(t, fake)...)
	}

	goldSync(t, svc)
	for _, id := range accounts {
		if _, err := svc.DB.ExecContext(context.Background(), `UPDATE accounts SET history_first_complete_at = ? WHERE id = ?`,
			"2000-01-01T00:00:00Z", id); err != nil {
			t.Fatalf("set history start %s: %v", id, err)
		}
	}
	goldSync(t, svc)

	if _, err := svc.DB.ExecContext(context.Background(), `INSERT INTO cashflow_category_map(pluggy_category_id, class, owner_category) VALUES (?, ?, '')`,
		goldSalaryCat, classSamePersonTransfer); err != nil {
		t.Fatalf("map salary category: %v", err)
	}
	cashflowTestStoreRules(t, svc, goldRules())
	goldApplyOverrides(t, svc)
	goldSnapshots(t, svc)
	return svc
}

// goldApplyOverrides writes the manual edits through the table the page reads.
func goldApplyOverrides(t *testing.T, svc *Service) {
	t.Helper()
	stamp := goldNow.UTC().Format(time.RFC3339)
	for _, o := range goldOverrides() {
		var kind any
		if o.kind != "" {
			kind = o.kind
		}
		var reviewed, shift any
		if o.reviewed != nil {
			reviewed = *o.reviewed
		}
		if o.monthOffset != nil {
			shift = *o.monthOffset
		}
		if _, err := svc.DB.ExecContext(context.Background(), `INSERT INTO transaction_overrides
			(transaction_id, category, updated_at, kind, reviewed, month_offset) VALUES (?, ?, ?, ?, ?, ?)`,
			o.id, o.category, stamp, kind, reviewed, shift); err != nil {
			t.Fatalf("store override %s: %v", o.id, err)
		}
	}
}

// goldRatesDown is a Central Bank stand-in that always fails, so the rate fetch stores nothing and no request
// leaves the test process.
func goldRatesDown(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// goldSync runs one accounts sync to completion, polling its job as the API does.
func goldSync(t *testing.T, svc *Service) {
	t.Helper()
	ctx := context.Background()
	svc.SetRatesBaseURL(goldRatesDown(t))
	job, err := svc.ImportPluggyAccounts(ctx)
	if err != nil {
		t.Fatalf("start accounts sync: %v", err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		var status, detail string
		if err := svc.DB.QueryRowContext(ctx, `SELECT status, COALESCE(detail,'') FROM import_jobs WHERE id = ?`, job.ID).Scan(&status, &detail); err != nil {
			t.Fatalf("load sync job: %v", err)
		}
		if status == "completed" {
			return
		}
		if status != "running" {
			t.Fatalf("accounts sync ended %q", status)
		}
		if time.Now().After(deadline) {
			t.Fatal("accounts sync still running")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Fake ids of the held-out foreign item. Its rows are invented; the currency is what matters.
const (
	goldItemForeign    = "gold-item-foreign"
	goldAccForeignUSD  = "gold-acc-foreign-usd"
	goldAccForeignBRL  = "gold-acc-foreign-brl"
	goldAccForeignCard = "gold-acc-foreign-card"
)

// goldAddForeignItem gives the fake server a configured item with a dollar account, a reais account and a
// card with a bill, plus an older month that only the dollar account has. It returns the account ids.
func goldAddForeignItem(t *testing.T, fake *testfixture.FakePluggy) []string {
	t.Helper()
	ds := &goldDataset{}
	for _, g := range []goldTx{
		{slug: "fx-debit", day: 10, typ: goldDebit, cat: goldCatShopping, desc: "foreign shop", cents: -10000, fxCents: 1200, currency: "USD"},
	} {
		for m := goldFirstMonth; m <= goldLastMonth; m++ {
			if date, ok := goldDay(time.Month(m), g.day); ok {
				ds.add(t, &ds.bank, fmt.Sprintf(goldMonthKey, m, "foreign-"+g.slug), date, "", g, "")
			}
		}
	}
	ds.add(t, &ds.bank, "gold-foreign-older", "2026-08-10", "", goldTx{typ: goldDebit, cat: goldCatShopping, desc: "older foreign shop", cents: -5000, currency: "USD"}, "")
	ds.add(t, &ds.savings, "gold-foreign-brl-11", "2026-11-12", "", goldTx{typ: goldDebit, cat: goldCatGroceries, desc: "foreign reais groceries", cents: -4000}, "")
	var bills []string
	for m := goldFirstMonth; m <= goldLastMonth; m++ {
		month := time.Month(m)
		date, ok := goldDay(month, 4)
		if !ok {
			continue
		}
		billID := fmt.Sprintf("gold-foreign-bill-%02d", m)
		ds.add(t, &ds.card, fmt.Sprintf(goldMonthKey, m, "foreign-card"), date, "", goldTx{typ: goldDebit, cat: goldCatShopping, desc: "foreign card shop", cents: 20000}, billID)
		closing := time.Date(goldNow.Year(), month, goldBillDay, 0, 0, 0, 0, snapshotLocation).Format(goldDateLayout)
		due := time.Date(goldNow.Year(), month, goldDueDay, 0, 0, 0, 0, snapshotLocation).Format(goldDateLayout)
		bills = append(bills, fmt.Sprintf(`{"id":%q,"billClosingDate":%q,"dueDate":%q,"totalAmount":200.00,"totalAmountCurrencyCode":"BRL"}`, billID, closing, due))
	}
	fake.SetAccounts(goldItemForeign,
		goldAccount(t, goldAccForeignUSD, "BANK", "CHECKING_ACCOUNT", "Foreign", "USD"),
		goldAccount(t, goldAccForeignBRL, "BANK", "SAVINGS_ACCOUNT", "Foreign reais", "BRL"),
		goldAccount(t, goldAccForeignCard, "CREDIT", "CREDIT_CARD", "Foreign card", "BRL"))
	fake.SetTransactions(goldAccForeignUSD, ds.bank...)
	fake.SetTransactions(goldAccForeignBRL, ds.savings...)
	fake.SetTransactions(goldAccForeignCard, ds.card...)
	fake.SetBills(goldAccForeignCard, bills...)
	return []string{goldAccForeignUSD, goldAccForeignBRL, goldAccForeignCard}
}
