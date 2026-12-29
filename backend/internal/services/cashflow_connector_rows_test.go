package services

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"investments-portfolio-manager/backend/internal/models"
	"investments-portfolio-manager/backend/internal/redact"
	"investments-portfolio-manager/backend/internal/testfixture"
)

const (
	connectorRowsGroCat = "fake-cat-rows-gro"
	connectorRowsBankA  = "Nubank [hidden] (1)"
	connectorRowsBankB  = "Nubank [hidden] (2)"
	connectorRowsCard   = "Visa"
)

// connectorRowsService holds the mix on a clock of 2026-12-15: money sent and received, a card
// purchase and its refund, a move, two future installments, a row the owner shifted from
// November to December and a dollar row with no reais amount.
func connectorRowsService(t *testing.T) *Service {
	t.Helper()
	next := 1
	svc := cashflowOracleSeed(t, []cashflowOracleRow{
		{ID: "old", Account: "a", Date: "2026-10-05", Type: txTypeDebit, Cents: -900, CategoryID: connectorRowsGroCat},
		{ID: "sent", Account: "a", Date: "2026-11-10", Type: txTypeDebit, Cents: -15090, CategoryID: connectorRowsGroCat, Desc: "Pix 11122233344"},
		{ID: "recv", Account: "b", Date: "2026-11-12", Type: txTypeCredit, Cents: 20000, Source: sourceSalary},
		{ID: "buy", Account: "c", Date: "2026-11-14", Type: txTypeDebit, Cents: 10000, CategoryID: connectorRowsGroCat},
		{ID: "refund", Account: "c", Date: "2026-11-15", Type: txTypeCredit, Cents: -4000, CategoryID: connectorRowsGroCat},
		{ID: "move", Account: "a", Date: "2026-11-16", Type: txTypeDebit, Cents: -50000, OwnFlag: true},
		{ID: "usd", Account: "a", Date: "2026-11-20", Type: txTypeDebit, Cents: -1200},
		{ID: "shifted", Account: "a", Date: "2026-11-30", Type: txTypeDebit, Cents: -7000, CategoryID: connectorRowsGroCat,
			Override: &cashflowOracleOverride{MonthOffset: &next}},
		{ID: "inst-dec", Account: "c", Date: "2026-12-20", Type: txTypeDebit, Status: txStatusPending, Cents: 2500, CategoryID: connectorRowsGroCat},
		{ID: "inst-jan", Account: "c", Date: "2027-01-10", Type: txTypeDebit, Status: txStatusPending, Cents: 3000, CategoryID: connectorRowsGroCat},
	})
	cfSumMapCategory(t, svc, connectorRowsGroCat, classSpending, "Groceries")
	for _, q := range []string{
		`UPDATE accounts SET name = 'Nubank 12345678' WHERE type = 'BANK'`,
		`UPDATE accounts SET name = 'Visa' WHERE type = 'CREDIT'`,
		`UPDATE transactions SET currency = 'USD' WHERE id = 'usd'`,
	} {
		if _, err := svc.DB.ExecContext(context.Background(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	return svc
}

func connectorRowsWant(date, desc, account, category, bucket, status string, cents int64) models.Transaction {
	return models.Transaction{Date: date, Description: testfixture.Description(desc), Account: account,
		Category: category, Bucket: bucket, Status: status, AmountCents: &cents}
}

// connectorRowsByName is every row of the mix as it must be shown.
func connectorRowsByName() map[string]models.Transaction {
	usd := connectorRowsWant("2026-11-20", "usd", connectorRowsBankA, "", "not_counted_yet", "POSTED", 0)
	usd.AmountCents = nil
	return map[string]models.Transaction{
		"inst-jan": connectorRowsWant("2027-01-10", "inst-jan", connectorRowsCard, "Groceries", "committed", "PENDING", -3000),
		"shifted":  connectorRowsWant("2026-11-30", "shifted", connectorRowsBankA, "Groceries", "spending", "POSTED", -7000),
		"inst-dec": connectorRowsWant("2026-12-20", "inst-dec", connectorRowsCard, "Groceries", "committed", "PENDING", -2500),
		"usd":      usd,
		"move":     connectorRowsWant("2026-11-16", "move", connectorRowsBankA, "", "move", "POSTED", -50000),
		"refund":   connectorRowsWant("2026-11-15", "refund", connectorRowsCard, "Groceries", "spending", "POSTED", 4000),
		"buy":      connectorRowsWant("2026-11-14", "buy", connectorRowsCard, "Groceries", "spending", "POSTED", -10000),
		"recv":     connectorRowsWant("2026-11-12", "recv", connectorRowsBankB, "Salary", "income", "POSTED", 20000),
		"sent":     connectorRowsWant("2026-11-10", "Pix [hidden]", connectorRowsBankA, "Groceries", "spending", "POSTED", -15090),
		"old":      connectorRowsWant("2026-10-05", "old", connectorRowsBankA, "Groceries", "spending", "POSTED", -900),
	}
}

type connectorRowsMoney = map[string]models.MoneyTotals

func connectorRowsSum(rows int, out, in int64) models.MoneyTotals {
	return models.MoneyTotals{Rows: rows, OutCents: out, InCents: in}
}

func connectorRowsJSON(t *testing.T, v models.Transactions) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

func TestConnectorTransactionsFilters(t *testing.T) {
	svc := connectorRowsService(t)
	none := models.MoneyTotals{}
	tests := []struct {
		name      string
		filter    models.TransactionFilter
		dateUsed  string
		rows      []string
		total     models.MoneyTotals
		byBucket  connectorRowsMoney
		committed models.MoneyTotals
		leftOut   int
		named     []string
		moved     bool
	}{
		{name: "none", moved: true, dateUsed: "effective_date",
			rows:  []string{"inst-jan", "inst-dec", "shifted", "usd", "move", "refund", "buy", "recv", "sent", "old"},
			total: connectorRowsSum(8, 82990, 24000),
			byBucket: connectorRowsMoney{"spending": connectorRowsSum(5, 32990, 4000), "income": connectorRowsSum(1, 0, 20000),
				"move": connectorRowsSum(1, 50000, 0), "not_counted_yet": connectorRowsSum(1, 0, 0)},
			committed: connectorRowsSum(2, 5500, 0), leftOut: 1},
		{name: "month left by the shifted row", filter: models.TransactionFilter{Month: "2026-11"}, dateUsed: "effective_month",
			rows:  []string{"usd", "move", "refund", "buy", "recv", "sent"},
			total: connectorRowsSum(6, 75090, 24000),
			byBucket: connectorRowsMoney{"spending": connectorRowsSum(3, 25090, 4000), "income": connectorRowsSum(1, 0, 20000),
				"move": connectorRowsSum(1, 50000, 0), "not_counted_yet": connectorRowsSum(1, 0, 0)},
			committed: none, leftOut: 1},
		{name: "month the shifted row is in", moved: true, filter: models.TransactionFilter{Month: "2026-12"}, dateUsed: "effective_month",
			rows: []string{"inst-dec", "shifted"}, total: connectorRowsSum(1, 7000, 0),
			byBucket: connectorRowsMoney{"spending": connectorRowsSum(1, 7000, 0)}, committed: connectorRowsSum(1, 2500, 0)},
		{name: "date range is inclusive", filter: models.TransactionFilter{From: "2026-11-15", To: "2026-12-20"}, dateUsed: "effective_date",
			rows: []string{"inst-dec", "usd", "move", "refund"}, total: connectorRowsSum(3, 50000, 4000),
			byBucket: connectorRowsMoney{"spending": connectorRowsSum(1, 0, 4000), "move": connectorRowsSum(1, 50000, 0),
				"not_counted_yet": connectorRowsSum(1, 0, 0)},
			committed: connectorRowsSum(1, 2500, 0), leftOut: 1},
		{name: "from only", moved: true, filter: models.TransactionFilter{From: "2026-12-30"}, dateUsed: "effective_date",
			rows: []string{"inst-jan", "shifted"}, total: connectorRowsSum(1, 7000, 0),
			byBucket: connectorRowsMoney{"spending": connectorRowsSum(1, 7000, 0)}, committed: connectorRowsSum(1, 3000, 0)},
		{name: "to only", filter: models.TransactionFilter{To: "2026-11-10"}, dateUsed: "effective_date",
			rows: []string{"sent", "old"}, total: connectorRowsSum(2, 15990, 0),
			byBucket: connectorRowsMoney{"spending": connectorRowsSum(2, 15990, 0)}},
		{name: "category", moved: true, filter: models.TransactionFilter{Category: "Groceries"}, dateUsed: "effective_date",
			rows:  []string{"inst-jan", "inst-dec", "shifted", "refund", "buy", "sent", "old"},
			total: connectorRowsSum(5, 32990, 4000), byBucket: connectorRowsMoney{"spending": connectorRowsSum(5, 32990, 4000)},
			committed: connectorRowsSum(2, 5500, 0)},
		{name: "bucket", moved: true, filter: models.TransactionFilter{Bucket: "spending"}, dateUsed: "effective_date",
			rows:  []string{"shifted", "refund", "buy", "sent", "old"},
			total: connectorRowsSum(5, 32990, 4000), byBucket: connectorRowsMoney{"spending": connectorRowsSum(5, 32990, 4000)}},
		{name: "committed bucket", filter: models.TransactionFilter{Bucket: "committed"}, dateUsed: "effective_date",
			rows: []string{"inst-jan", "inst-dec"}, total: none, byBucket: connectorRowsMoney{}, committed: connectorRowsSum(2, 5500, 0)},
		{name: "account label with its number", filter: models.TransactionFilter{Account: connectorRowsBankB}, dateUsed: "effective_date",
			rows: []string{"recv"}, total: connectorRowsSum(1, 0, 20000),
			byBucket: connectorRowsMoney{"income": connectorRowsSum(1, 0, 20000)}},
		{name: "card", filter: models.TransactionFilter{Account: connectorRowsCard}, dateUsed: "effective_date",
			rows: []string{"inst-jan", "inst-dec", "refund", "buy"}, total: connectorRowsSum(2, 10000, 4000),
			byBucket: connectorRowsMoney{"spending": connectorRowsSum(2, 10000, 4000)}, committed: connectorRowsSum(2, 5500, 0)},
		{name: "minimum amount finds both signs", moved: true, named: []string{"usd"}, filter: models.TransactionFilter{MinCents: 7000}, dateUsed: "effective_date",
			rows:  []string{"shifted", "move", "buy", "recv", "sent"},
			total: connectorRowsSum(5, 82090, 20000),
			byBucket: connectorRowsMoney{"spending": connectorRowsSum(3, 32090, 0), "income": connectorRowsSum(1, 0, 20000),
				"move": connectorRowsSum(1, 50000, 0)},
			leftOut: 1},
		{name: "one centavo never matches no amount", named: []string{"usd"}, filter: models.TransactionFilter{MinCents: 1, Bucket: "not_counted_yet"},
			dateUsed: "effective_date", rows: []string{}, byBucket: connectorRowsMoney{}, leftOut: 1},
		{name: "no amount row outside the other filters is not left out", filter: models.TransactionFilter{MinCents: 1, Category: "Salary"},
			dateUsed: "effective_date", rows: []string{"recv"}, total: connectorRowsSum(1, 0, 20000),
			byBucket: connectorRowsMoney{"income": connectorRowsSum(1, 0, 20000)}},
		{name: "all together", filter: models.TransactionFilter{Month: "2026-11", From: "2026-11-11", To: "2026-11-15",
			Category: "Groceries", Bucket: "spending", Account: connectorRowsCard, MinCents: 5000, Text: "bu 100"},
			dateUsed: "effective_month", rows: []string{"buy"}, total: connectorRowsSum(1, 10000, 0),
			byBucket: connectorRowsMoney{"spending": connectorRowsSum(1, 10000, 0)}},
		{name: "amount with cents", filter: models.TransactionFilter{Text: "150,90"}, dateUsed: "effective_date",
			rows: []string{"sent"}, total: connectorRowsSum(1, 15090, 0),
			byBucket: connectorRowsMoney{"spending": connectorRowsSum(1, 15090, 0)}},
		{name: "a dot is not a decimal mark", filter: models.TransactionFilter{Text: "150.90"}, dateUsed: "effective_date",
			rows: []string{}, byBucket: connectorRowsMoney{}},
		{name: "no amount never matches the word zero", filter: models.TransactionFilter{Text: "0", Bucket: "not_counted_yet"},
			dateUsed: "effective_date", rows: []string{}, byBucket: connectorRowsMoney{}},
		{name: "no amount row found by its text", filter: models.TransactionFilter{Text: "usd"}, dateUsed: "effective_date",
			rows: []string{"usd"}, total: connectorRowsSum(1, 0, 0),
			byBucket: connectorRowsMoney{"not_counted_yet": connectorRowsSum(1, 0, 0)}, leftOut: 1},
		{name: "text and minimum name the no amount row", filter: models.TransactionFilter{Text: "usd", MinCents: 1},
			dateUsed: "effective_date", rows: []string{}, byBucket: connectorRowsMoney{}, leftOut: 1, named: []string{"usd"}},
		{name: "text outside the no amount row does not name it", filter: models.TransactionFilter{Text: "move", MinCents: 1},
			dateUsed: "effective_date", rows: []string{"move"}, total: connectorRowsSum(1, 50000, 0),
			byBucket: connectorRowsMoney{"move": connectorRowsSum(1, 50000, 0)}},
	}
	all := connectorRowsByName()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := svc.Transactions(context.Background(), tt.filter)
			if err != nil {
				t.Fatalf("Transactions: %v", err)
			}
			want := models.Transactions{DateUsed: tt.dateUsed, Rows: []models.Transaction{},
				Total: len(tt.rows), Page: 1, PageSize: 100,
				Totals: models.TransactionTotals{MoneyTotals: tt.total, ByBucket: tt.byBucket,
					Committed: tt.committed, LeftOutNoAmount: tt.leftOut},
				LeftOut: []models.Transaction{}, MovedMonth: tt.moved}
			for _, name := range tt.named {
				want.LeftOut = append(want.LeftOut, all[name])
			}
			for _, name := range tt.rows {
				want.Rows = append(want.Rows, all[name])
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got  %s\nwant %s", connectorRowsJSON(t, got), connectorRowsJSON(t, want))
			}
		})
	}
}

func TestConnectorTransactionsTotalsCoverEveryPage(t *testing.T) {
	svc := connectorRowsService(t)
	got, err := svc.Transactions(context.Background(), models.TransactionFilter{Page: 2, PageSize: 3})
	if err != nil {
		t.Fatalf("Transactions: %v", err)
	}
	all := connectorRowsByName()
	want := []models.Transaction{all["usd"], all["move"], all["refund"]}
	if !reflect.DeepEqual(got.Rows, want) {
		t.Errorf("rows = %s", connectorRowsJSON(t, got))
	}
	if got.Total != 10 || got.Page != 2 || got.PageSize != 3 || got.Totals.MoneyTotals != connectorRowsSum(8, 82990, 24000) {
		t.Errorf("got %s", connectorRowsJSON(t, got))
	}
}

func TestConnectorTransactionsEqualThePageEveryMonth(t *testing.T) {
	svc := connectorRowsService(t)
	page, err := svc.CashflowSummary(context.Background())
	if err != nil {
		t.Fatalf("CashflowSummary: %v", err)
	}
	buckets := cashflowBucketTotals(cashflowOracleClassify(t, svc))
	months := map[string]models.CashflowMonth{}
	for _, m := range page.Months {
		months[m.Month] = m
	}
	for _, month := range []string{"2026-10", "2026-11", "2026-12", "2027-01"} {
		got, err := svc.Transactions(context.Background(), models.TransactionFilter{Month: month})
		if err != nil {
			t.Fatalf("%s: %v", month, err)
		}
		net := map[cashflowBucket]int64{}
		for name, m := range got.Totals.ByBucket {
			net[cashflowBucket(name)] = m.InCents - m.OutCents
		}
		if c := got.Totals.Committed; c.Rows > 0 {
			net[bucketCommitted] = c.InCents - c.OutCents
		}
		if !maps.Equal(net, buckets[month]) {
			t.Errorf("%s buckets = %v, page %v", month, net, buckets[month])
		}
		if m, ok := months[month]; ok {
			if net[bucketIncome] != m.IncomeCents || -net[bucketSpending] != m.SpendingCents || net[bucketInvestmentIncome] != m.InvestmentIncomeCents {
				t.Errorf("%s: %v differs from the summary month %+v", month, net, m)
			}
		}
	}
	if months["2026-11"].SpendingCents != 21090 {
		t.Errorf("November spending on the page = %d, want 21090", months["2026-11"].SpendingCents)
	}
}

func TestConnectorTransactionsCleaningChangesNoFigure(t *testing.T) {
	d := cashflowLoadMust(t, connectorRowsService(t))
	rows := d.classifyAll()
	raw := func(s string) redact.Cleaned { return redact.Cleaned{Text: s, Segments: []string{s}} }
	on := connectorTransactions(d, rows, models.TransactionFilter{}, redact.Description)
	off := connectorTransactions(d, rows, models.TransactionFilter{}, raw)
	if off.Rows[8].Description != "FAKE TX: Pix 11122233344" {
		t.Fatalf("cleaning off shows %q", off.Rows[8].Description)
	}
	off.Rows[8].Description = "FAKE TX: Pix [hidden]"
	if !reflect.DeepEqual(on, off) {
		t.Errorf("on  %s\noff %s", connectorRowsJSON(t, on), connectorRowsJSON(t, off))
	}
}

// A date that does not parse has no effective day, and rows of one day need a fixed order.
func TestConnectorTransactionsNoDateAndSameDay(t *testing.T) {
	row := func(id, date string) cashflowClassified {
		return cashflowClassified{
			Input:  cashflowInput{Row: cashflowRow{ID: id, Description: id}},
			Result: cashflowResult{Bucket: bucketSpending, EffectiveDate: date, Cents: -100},
		}
	}
	rows := []cashflowClassified{row("undated", ""), row("b", "2026-11-01"), row("a", "2026-11-01")}
	tests := []struct {
		name   string
		filter models.TransactionFilter
		want   []string
	}{
		{"no date filter keeps it last", models.TransactionFilter{}, []string{"a", "b", "undated"}},
		{"to leaves it out", models.TransactionFilter{To: "2026-12-31"}, []string{"a", "b"}},
		{"from leaves it out", models.TransactionFilter{From: "2026-01-01"}, []string{"a", "b"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := []string{}
			for _, r := range connectorTransactions(cashflowData{}, rows, tt.filter, redact.Description).Rows {
				got = append(got, r.Description)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("rows = %v, want %v", got, tt.want)
			}
		})
	}
}

// Only left-out rows match here, so the moved note can come from nowhere else.
func TestConnectorTransactionsNamesEveryLeftOutRow(t *testing.T) {
	svc := connectorRowsService(t)
	next := 1
	for _, r := range []cashflowOracleRow{
		{ID: "usd-old", Account: "a", Date: "2026-10-02", Type: txTypeDebit, Cents: -300},
		{ID: "usd-moved", Account: "a", Date: "2026-11-25", Type: txTypeDebit, Cents: -400,
			Override: &cashflowOracleOverride{MonthOffset: &next}},
	} {
		cashflowOracleInsert(t, svc, r)
	}
	if _, err := svc.DB.ExecContext(context.Background(), `UPDATE transactions SET currency = 'USD' WHERE id LIKE 'usd-%'`); err != nil {
		t.Fatalf("set currency: %v", err)
	}
	got, err := svc.Transactions(context.Background(), models.TransactionFilter{Bucket: "not_counted_yet", MinCents: 1})
	if err != nil {
		t.Fatalf("Transactions: %v", err)
	}
	left := func(date, desc string) models.Transaction {
		row := connectorRowsWant(date, desc, connectorRowsBankA, "", "not_counted_yet", "POSTED", 0)
		row.AmountCents = nil
		return row
	}
	want := models.Transactions{DateUsed: "effective_date", Rows: []models.Transaction{},
		Page: 1, PageSize: 100, MovedMonth: true,
		Totals:  models.TransactionTotals{ByBucket: connectorRowsMoney{}, LeftOutNoAmount: 3},
		LeftOut: []models.Transaction{left("2026-11-25", "usd-moved"), left("2026-11-20", "usd"), left("2026-10-02", "usd-old")}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %s\nwant %s", connectorRowsJSON(t, got), connectorRowsJSON(t, want))
	}
}

// The words are matched on what is shown, so hidden text and placeholders are never found.
func TestConnectorTransactionsTextWords(t *testing.T) {
	row := func(id, desc string, cents int64) cashflowClassified {
		return cashflowClassified{
			Input:  cashflowInput{Row: cashflowRow{ID: id, Date: "2026-11-01", Description: desc}},
			Result: cashflowResult{Bucket: bucketSpending, EffectiveMonth: "2026-11", Cents: cents},
		}
	}
	rows := []cashflowClassified{
		row("a", "Padaria São João", -15090),
		row("b", "Pix Denise 11122233344 ana@example.com", 15000),
		row("c", "Pix 11122233344", -700),
	}
	tests := []struct {
		text string
		want []string
	}{
		{"   ", []string{"a", "b", "c"}},
		{"adar", []string{"a"}},
		{"SAO joao", []string{"a"}},
		{"pix", []string{"b", "c"}},
		{"pix denise", []string{"b"}},
		{"pix padaria", []string{}},
		{"den", []string{"b"}},
		{"150", []string{"a", "b"}},
		{"150,00", []string{"a", "b"}},
		{"pix 150", []string{"b"}},
		{"7", []string{"c"}},
		{"hidden", []string{}},
		{"[hidden]", []string{}},
		{"]", []string{}},
		{"11122233344", []string{}},
		{"222", []string{}},
		{"ana@example.com", []string{}},
		{"example", []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.text, func(t *testing.T) {
			got := []string{}
			filter := models.TransactionFilter{Text: tt.text}
			for _, r := range connectorTransactions(cashflowData{}, rows, filter, redact.Description).Rows {
				for _, in := range rows {
					if redact.Description(in.Input.Row.Description).Text == r.Description {
						got = append(got, in.Input.Row.ID)
					}
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("rows for %q = %v, want %v", tt.text, got, tt.want)
			}
		})
	}
}

func TestConnectorTransactionsTextLimits(t *testing.T) {
	svc := connectorRowsService(t)
	const tooLong = "text is too long: use at most 20 words and 200 bytes"
	tests := []struct {
		name, text string
		refused    bool
		total      int
	}{
		{"20 words", strings.Repeat("buy ", 20), false, 1},
		{"21 words", strings.Repeat("buy ", 21), true, 0},
		{"the 20th word counts", strings.Repeat("buy ", 19) + "move", false, 0},
		{"200 bytes", strings.Repeat("z", 200), false, 0},
		{"201 bytes", strings.Repeat("z", 201), true, 0},
		{"bytes not letters", strings.Repeat("é", 101), true, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := svc.Transactions(context.Background(), models.TransactionFilter{Text: tt.text})
			if !tt.refused {
				if err != nil || got.Total != tt.total {
					t.Fatalf("total = %d, err = %v, want %d", got.Total, err, tt.total)
				}
				return
			}
			if !errors.Is(err, models.ErrTextTooLong) || err.Error() != tooLong {
				t.Fatalf("err = %v, want %q", err, tooLong)
			}
		})
	}
}
