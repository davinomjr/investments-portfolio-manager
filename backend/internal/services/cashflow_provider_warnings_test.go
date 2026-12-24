package services

import (
	"strings"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/models"
)

const provWarnToday = "2026-12-24"

// provWarnDate is the date n days before the test's today.
func provWarnDate(t *testing.T, n int) string {
	t.Helper()
	day, err := time.Parse(cashflowDayLayout, provWarnToday)
	if err != nil {
		t.Fatal(err)
	}
	return day.AddDate(0, 0, -n).Format(cashflowDayLayout)
}

// provWarnRow is a stored row of an account, with its amount as the sync stores it.
func provWarnRow(date, desc, typ, currency string, amount float64) cashflowRow {
	return cashflowRow{ID: "fake-row", AccountID: "fake-acc", Date: date, Description: desc, Type: typ, Status: txStatusPosted, Amount: amount, Currency: currency, ActiveForeign: currency != defaultCurrency}
}

// provWarnDollarRSU is a dollar credit of a dollar provider account with the fake RSU text.
func provWarnDollarRSU(date string) cashflowClassified {
	in := provStepInput(provWarnRow(date, provStepRSUText, txTypeCredit, fxDollarCurrency, 10), accountTypeBank, fxDollarCurrency)
	return cashflowClassified{Input: in}
}

// provWarnBankCredit is a reais credit of a bank account of the owner, not the provider's.
func provWarnBankCredit(date string, cents int64) cashflowClassified {
	row := provWarnRow(date, "fake transfer in", txTypeCredit, defaultCurrency, float64(cents)/100)
	return cashflowClassified{Input: cashflowInput{Row: row, AccountType: accountTypeBank, AccountCurrency: defaultCurrency, Today: provWarnToday}}
}

// provWarnBankDebit is a reais debit of a bank account; it only marks where the bank history starts.
func provWarnBankDebit(date string) cashflowClassified {
	row := provWarnRow(date, "fake payment", txTypeDebit, defaultCurrency, -1)
	return cashflowClassified{Input: cashflowInput{Row: row, AccountType: accountTypeBank, AccountCurrency: defaultCurrency, Today: provWarnToday}}
}

// provWarnConversion is a reais row of the active dollar account: money converted and sent to Brazil.
func provWarnConversion(date string, cents int64) cashflowClassified {
	row := provWarnRow(date, "fake conversion", txTypeCredit, defaultCurrency, float64(cents)/100)
	in := provStepInput(row, accountTypeBank, fxDollarCurrency)
	return cashflowClassified{Input: in}
}

// provWarnBase is the bank history start, which every conversion case needs before it is counted.
func provWarnBase(t *testing.T) []cashflowClassified {
	t.Helper()
	return []cashflowClassified{provWarnBankDebit(provWarnDate(t, 400))}
}

func provWarnData(rows ...cashflowClassified) (cashflowData, []cashflowClassified) {
	return cashflowData{Today: provWarnToday, ActiveItem: "fake-item", ProviderRSUMarkers: []string{provStepRSUText}}, rows
}

func TestCashflowProviderRSUStale(t *testing.T) {
	cases := []struct {
		name  string
		rows  func(*testing.T) []cashflowClassified
		stale bool
	}{
		{name: "match 99 days ago is fresh", rows: func(t *testing.T) []cashflowClassified {
			return []cashflowClassified{provWarnDollarRSU(provWarnDate(t, 99))}
		}},
		{name: "match 100 days ago is stale", rows: func(t *testing.T) []cashflowClassified {
			return []cashflowClassified{provWarnDollarRSU(provWarnDate(t, 100))}
		}, stale: true},
		{name: "match 101 days ago is stale", rows: func(t *testing.T) []cashflowClassified {
			return []cashflowClassified{provWarnDollarRSU(provWarnDate(t, 101))}
		}, stale: true},
		{name: "newest match decides", rows: func(t *testing.T) []cashflowClassified {
			return []cashflowClassified{provWarnDollarRSU(provWarnDate(t, 300)), provWarnDollarRSU(provWarnDate(t, 5))}
		}},
		{name: "no match at all is stale", rows: func(t *testing.T) []cashflowClassified { return provWarnBase(t) }, stale: true},
		{name: "debit with the RSU text does not match", rows: func(t *testing.T) []cashflowClassified {
			in := provStepInput(provWarnRow(provWarnDate(t, 1), provStepRSUText, txTypeDebit, fxDollarCurrency, -10), accountTypeBank, fxDollarCurrency)
			return []cashflowClassified{{Input: in}}
		}, stale: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, rows := provWarnData(tc.rows(t)...)
			if got := providerRSUStale(d, rows); got != tc.stale {
				t.Fatalf("stale = %v, want %v", got, tc.stale)
			}
		})
	}
}

func TestCashflowProviderWarningsOnlyWhenActive(t *testing.T) {
	rows := []cashflowClassified{provWarnDollarRSU(provWarnDate(t, 200))}
	d, _ := provWarnData(rows...)
	d.ActiveItem = ""
	if got := cashflowProviderWarnings(d, rows); got != nil {
		t.Fatalf("inactive provider account warned: %+v", got)
	}
}

func TestCashflowProviderWarningsCodesAndCounts(t *testing.T) {
	rateRow := provStepInput(provWarnRow(provWarnDate(t, 3), provStepRuleText, txTypeDebit, fxDollarCurrency, -5), accountTypeBank, fxDollarCurrency)
	rateRow.Row.Conversion = &cashflowConversion{HasRate: false}
	rateCls := cashflowClassified{Input: rateRow, Result: cashflowResult{ReviewReason: reasonExchangeRateMissing, NoAmount: true}}
	cases := []struct {
		name  string
		rows  []cashflowClassified
		codes map[models.CashflowWarningCode]int
	}{
		{name: "fresh and rated", rows: []cashflowClassified{provWarnDollarRSU(provWarnDate(t, 1))}},
		{name: "rate missing counts rows", rows: []cashflowClassified{provWarnDollarRSU(provWarnDate(t, 1)), rateCls, rateCls},
			codes: map[models.CashflowWarningCode]int{models.CashflowWarningProviderRateMissing: 2}},
		{name: "stale without a count", rows: []cashflowClassified{provWarnDollarRSU(provWarnDate(t, 120))},
			codes: map[models.CashflowWarningCode]int{models.CashflowWarningProviderRSUStale: 0}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, rows := provWarnData(tc.rows...)
			got := cashflowProviderWarnings(d, rows)
			if len(got) != len(tc.codes) {
				t.Fatalf("got %d warnings, want %d: %+v", len(got), len(tc.codes), got)
			}
			for _, w := range got {
				if strings.Contains(w.Message, provStepRSUText) || strings.Contains(w.Message, provStepRuleText) {
					t.Fatalf("%q message names a marker", w.Code)
				}
				want, ok := tc.codes[w.Code]
				if !ok {
					t.Fatalf("unexpected warning %q", w.Code)
				}
				if want == 0 && w.Count != nil {
					t.Fatalf("%q carries a count %d, want none", w.Code, *w.Count)
				}
				if want > 0 && (w.Count == nil || *w.Count != want) {
					t.Fatalf("%q count = %v, want %d", w.Code, w.Count, want)
				}
			}
		})
	}
}

func TestCashflowProviderUnmatchedConversions(t *testing.T) {
	cases := []struct {
		name string
		rows func(*testing.T) []cashflowClassified
		want int
	}{
		{name: "credit five days after matches", want: 0, rows: func(t *testing.T) []cashflowClassified {
			return append(provWarnBase(t), provWarnConversion(provWarnDate(t, 10), 100000), provWarnBankCredit(provWarnDate(t, 5), 100000))
		}},
		{name: "credit six days after does not match", want: 1, rows: func(t *testing.T) []cashflowClassified {
			return append(provWarnBase(t), provWarnConversion(provWarnDate(t, 12), 100000), provWarnBankCredit(provWarnDate(t, 6), 100000))
		}},
		{name: "credit five days before matches", want: 0, rows: func(t *testing.T) []cashflowClassified {
			return append(provWarnBase(t), provWarnConversion(provWarnDate(t, 10), 100000), provWarnBankCredit(provWarnDate(t, 15), 100000))
		}},
		{name: "conversion five days old is not yet counted", want: 0, rows: func(t *testing.T) []cashflowClassified {
			return append(provWarnBase(t), provWarnConversion(provWarnDate(t, 5), 100000))
		}},
		{name: "conversion six days old is counted", want: 1, rows: func(t *testing.T) []cashflowClassified {
			return append(provWarnBase(t), provWarnConversion(provWarnDate(t, 6), 100000))
		}},
		{name: "conversion before bank history is not counted", want: 0, rows: func(t *testing.T) []cashflowClassified {
			return []cashflowClassified{provWarnBankDebit(provWarnDate(t, 20)), provWarnConversion(provWarnDate(t, 30), 100000)}
		}},
		{name: "two conversions one credit leaves one open", want: 1, rows: func(t *testing.T) []cashflowClassified {
			return append(provWarnBase(t), provWarnConversion(provWarnDate(t, 10), 100000), provWarnConversion(provWarnDate(t, 10), 100000), provWarnBankCredit(provWarnDate(t, 10), 100000))
		}},
		{name: "amount mismatch is open", want: 1, rows: func(t *testing.T) []cashflowClassified {
			return append(provWarnBase(t), provWarnConversion(provWarnDate(t, 10), 100000), provWarnBankCredit(provWarnDate(t, 10), 99900))
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, rows := provWarnData(tc.rows(t)...)
			if got := providerUnmatchedConversions(provWarnToday, rows); got != tc.want {
				t.Fatalf("unmatched = %d, want %d", got, tc.want)
			}
		})
	}
}
