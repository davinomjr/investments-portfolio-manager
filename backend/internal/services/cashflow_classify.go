package services

import (
	"strconv"
	"strings"
	"time"
)

type cashflowBucket string

const (
	bucketIncome           cashflowBucket = "income"
	bucketSpending         cashflowBucket = "spending"
	bucketMove             cashflowBucket = "move"
	bucketInvestmentIncome cashflowBucket = "investment_income"
	bucketNotCounted       cashflowBucket = "not_counted_yet"
	bucketCommitted        cashflowBucket = "committed"
)

// cashflowRow is one stored transaction. Date is the BRT calendar day.
type cashflowRow struct {
	ID, AccountID, Date, Description, Type, Status, PluggyCategoryID, SourceClass string
	Amount                                                                        float64
	AmountAccountCurrency                                                         *float64
	OwnTransfer                                                                   bool
}

// cashflowOverride is the owner's edit to one row. An empty Category is unset.
type cashflowOverride struct {
	Category    string
	MonthOffset *int
	Kind        *string
	Reviewed    *bool
}

type cashflowClassEntry struct {
	Class, Category string
}

type cashflowInput struct {
	Row         cashflowRow
	AccountType string
	Override    *cashflowOverride
	Classes     map[string]cashflowClassEntry
	Markers     []string
	Today       string // BRT YYYY-MM-DD
}

type cashflowResult struct {
	Bucket                        cashflowBucket
	Sub, Category, ReviewReason   string
	EffectiveMonth, EffectiveDate string // YYYY-MM, YYYY-MM-DD
	Cents                         int64
}

// classifyCashflow is pure: the clock is Input.Today and nothing is logged.
// Each amount is rounded to cents before any summing, and a CREDIT (card)
// account flips the stored sign so the result is the cash effect on the owner.
func classifyCashflow(in cashflowInput) cashflowResult {
	amount := in.Row.Amount
	if in.Row.AmountAccountCurrency != nil {
		amount = *in.Row.AmountAccountCurrency
	}
	cents := cashflowCentavos(amount)
	if in.AccountType == "CREDIT" {
		cents = -cents
	}

	month, date := cashflowEffectiveDate(in.Row.Date, cashflowMonthOffset(in.Override))
	return cashflowResult{
		Bucket:         bucketSpending,
		Category:       "Uncategorized",
		ReviewReason:   "uncategorized",
		EffectiveMonth: month,
		EffectiveDate:  date,
		Cents:          cents,
	}
}

func cashflowMonthOffset(o *cashflowOverride) int {
	if o == nil || o.MonthOffset == nil {
		return 0
	}
	switch *o.MonthOffset {
	case -1, 1:
		return *o.MonthOffset
	}
	return 0
}

// cashflowCentavos rounds the shortest decimal text of a, half away from zero,
// so 1.005 is 101 cents; a float product would give 100.
func cashflowCentavos(amount float64) int64 {
	s := strconv.FormatFloat(amount, 'f', -1, 64)
	neg := strings.HasPrefix(s, "-")
	whole, frac, _ := strings.Cut(strings.TrimPrefix(s, "-"), ".")
	for len(frac) < 3 {
		frac += "0"
	}
	cents, err := strconv.ParseInt(whole+frac[:2], 10, 64)
	if err != nil {
		return 0
	}
	if frac[2] >= '5' {
		cents++
	}
	if neg {
		cents = -cents
	}
	return cents
}

// cashflowEffectiveDate moves date by offset months, keeping the day and
// clamping it to the target month's last day. An unparseable date gives "".
func cashflowEffectiveDate(date string, offset int) (string, string) {
	d, err := time.Parse("2006-01-02", date)
	if err != nil {
		return "", ""
	}
	first := time.Date(d.Year(), d.Month()+time.Month(offset), 1, 0, 0, 0, 0, time.UTC)
	lastDay := first.AddDate(0, 1, -1).Day()
	day := min(d.Day(), lastDay)
	eff := time.Date(first.Year(), first.Month(), day, 0, 0, 0, 0, time.UTC)
	return eff.Format("2006-01"), eff.Format("2006-01-02")
}
