package services

import (
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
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

const (
	categoryUncategorized = "Uncategorized"
	subOwnTransfer        = "own_transfer"
	classExchange         = "exchange"
)

const (
	reasonOwnAccountElsewhere = "own_account_elsewhere"
	reasonExchange            = classExchange
	reasonBankTransfers       = "bank_transfers"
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
	res := cashflowResult{EffectiveMonth: month, EffectiveDate: date, Cents: cents}

	// Order matters: a future pending row stays committed even under a kind override.
	if in.Today != "" && in.Row.Status == "PENDING" && in.Row.Date > in.Today {
		res.Bucket = bucketCommitted
		res.Category = cashflowCategoryFor(in)
		return res
	}
	if in.Override != nil && in.Override.Kind != nil {
		switch *in.Override.Kind {
		case "spending":
			res.Bucket, res.Category = bucketSpending, cashflowCategoryFor(in)
			return res
		case "income":
			res.Bucket, res.Category = bucketIncome, cashflowCategoryFor(in)
			return res
		case "move":
			res.Bucket, res.Sub = bucketMove, "other_manual"
			return res
		case "investment_income":
			res.Bucket = bucketInvestmentIncome
			return res
		}
	}
	if in.AccountType == "CREDIT" {
		cashflowCardRule(in, &res)
		return res
	}
	if in.AccountType == "BANK" && in.Row.Type == "CREDIT" {
		if category, ok := cashflowSourceCategory(in.Row.SourceClass); ok {
			res.Bucket, res.Category = bucketIncome, category
			return res
		}
	}

	// A provider_out row is a real investment move, whatever its class, marker or own-transfer flag.
	if in.AccountType == "BANK" && in.Row.SourceClass == "provider_out" {
		res.Bucket, res.Sub = bucketMove, cashflowInvestmentSub(cents)
		return res
	}
	if in.AccountType == "BANK" {
		if bucket, sub, ok := cashflowBankClassRule(in, cents); ok {
			res.Bucket, res.Sub = bucket, sub
			return res
		}
		if cashflowBankRemainderRule(in, &res) {
			return res
		}
	}

	res.Bucket = bucketSpending
	res.Category = cashflowOverrideOrUncategorized(in)
	res.ReviewReason = "uncategorized"
	return res
}

// Card rows skip the bank rules. A card purchase is spending whatever its class;
// a card payment is a move, and any other credit (refund, chargeback) reduces spending.
func cashflowCardRule(in cashflowInput, res *cashflowResult) {
	entry, mapped := in.Classes[in.Row.PluggyCategoryID]
	if in.Row.Type == "CREDIT" && mapped && (entry.Class == "card_payment" || entry.Class == "cash_transfer") {
		res.Bucket, res.Sub = bucketMove, "card_payment"
		return
	}
	res.Bucket = bucketSpending
	if mapped && entry.Class == "spending" && entry.Category != "" {
		res.Category = cashflowCategoryFor(in)
		return
	}
	res.Category = cashflowOverrideOrUncategorized(in)
	res.ReviewReason = "uncategorized"
}

// A row whose class supplies no category (transfers, card purchases, refunds) can only
// take the owner's override or fall back to Uncategorized.
func cashflowOverrideOrUncategorized(in cashflowInput) string {
	if in.Override != nil && in.Override.Category != "" {
		return in.Override.Category
	}
	return categoryUncategorized
}

// cashflowBankClassRule applies only to BANK rows. Class rules must win over the own-transfer flag.
func cashflowBankClassRule(in cashflowInput, cents int64) (cashflowBucket, string, bool) {
	entry, ok := in.Classes[in.Row.PluggyCategoryID]
	if !ok {
		return "", "", false
	}
	switch entry.Class {
	case "card_payment":
		return bucketMove, "card_payment", true
	case "investment_tax":
		return bucketMove, "investment_tax", true
	case "investment_income":
		return bucketInvestmentIncome, "", true
	case "automatic_sweep":
		return bucketMove, "automatic_sweep", true
	case "investment_move":
		liquidity := cashflowHasMarker(in.Row.Description, in.Markers)
		switch {
		case liquidity && cents < 0:
			return bucketMove, "liquidity_in", true
		case liquidity:
			return bucketMove, "liquidity_out", true
		}
		return bucketMove, cashflowInvestmentSub(cents), true
	}
	return "", "", false
}

// cashflowInvestmentSub is the sub of a non-liquidity investment move: money going in when the cents are negative.
func cashflowInvestmentSub(cents int64) string {
	if cents < 0 {
		return "investment_in"
	}
	return "investment_out"
}

// cashflowBankRemainderRule runs after the class rules, so card payments, investment
// moves and sweeps keep their bucket even when the row is between own accounts.
func cashflowBankRemainderRule(in cashflowInput, res *cashflowResult) bool {
	entry, mapped := in.Classes[in.Row.PluggyCategoryID]
	switch in.Row.SourceClass {
	case "own_connected":
		res.Bucket, res.Sub = bucketMove, subOwnTransfer
		return true
	case "own_elsewhere":
		res.Bucket, res.Category, res.ReviewReason = bucketNotCounted, categoryUncategorized, reasonOwnAccountElsewhere
		return true
	case "":
		if in.Row.OwnTransfer || (mapped && entry.Class == "same_person_transfer") {
			res.Bucket, res.Sub = bucketMove, subOwnTransfer
			return true
		}
	}
	if !mapped {
		return false
	}
	switch entry.Class {
	case classExchange:
		res.Bucket, res.Category, res.ReviewReason = bucketNotCounted, categoryUncategorized, reasonExchange
		return true
	case "generic_transfer", "cash_transfer":
		res.Bucket, res.Category, res.ReviewReason = bucketSpending, cashflowOverrideOrUncategorized(in), reasonBankTransfers
		return true
	case "income":
		if in.Row.Type == "CREDIT" && entry.Category != "" {
			res.Bucket, res.Category = bucketIncome, cashflowCategoryFor(in)
			return true
		}
	case "spending":
		if entry.Category != "" {
			res.Bucket, res.Category = bucketSpending, cashflowCategoryFor(in)
			return true
		}
	}
	return false
}

// cashflowHasMarker ignores blank markers: an empty needle would match every description.
func cashflowHasMarker(description string, markers []string) bool {
	folded := cashflowFold(description)
	for _, marker := range markers {
		needle := cashflowFold(strings.TrimSpace(marker))
		if needle != "" && strings.Contains(folded, needle) {
			return true
		}
	}
	return false
}

// cashflowFold lowercases and strips diacritics so "Aplicação" matches "aplicacao".
func cashflowFold(s string) string {
	folded, _, err := transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC), strings.ToLower(s))
	if err != nil {
		return strings.ToLower(s)
	}
	return folded
}

// Only spending and income classes supply a category; any other class falls back to Uncategorized.
func cashflowCategoryFor(in cashflowInput) string {
	if in.Override != nil && in.Override.Category != "" {
		return in.Override.Category
	}
	if entry, ok := in.Classes[in.Row.PluggyCategoryID]; ok && (entry.Class == "spending" || entry.Class == "income") && entry.Category != "" {
		return entry.Category
	}
	return "Uncategorized"
}

func cashflowSourceCategory(sourceClass string) (string, bool) {
	switch sourceClass {
	case "salary":
		return "Salary", true
	case "rsu":
		return "RSU", true
	case "other_income":
		return "Other income", true
	}
	return "", false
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
