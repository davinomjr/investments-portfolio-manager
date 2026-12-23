package services

import (
	"strconv"
	"strings"
	"time"

	"investments-portfolio-manager/backend/internal/db"
	"investments-portfolio-manager/backend/internal/textfold"
)

type cashflowBucket string

const (
	bucketIncome           cashflowBucket = classIncome
	bucketSpending         cashflowBucket = classSpending
	bucketMove             cashflowBucket = kindMove
	bucketInvestmentIncome cashflowBucket = classInvestmentIncome
	bucketNotCounted       cashflowBucket = "not_counted_yet"
	bucketCommitted        cashflowBucket = "committed"
)

const (
	categoryUncategorized = "Uncategorized"
	subOwnTransfer        = "own_transfer"
	subOtherManual        = "other_manual"
	subCardPayment        = classCardPayment
	subInvestmentTax      = classInvestmentTax
	subAutomaticSweep     = classAutomaticSweep
	subLiquidityIn        = "liquidity_in"
	subLiquidityOut       = "liquidity_out"
	subInvestmentIn       = "investment_in"
	subInvestmentOut      = "investment_out"
	classExchange         = "exchange"
)

const (
	reasonOwnAccountElsewhere = "own_account_elsewhere"
	reasonExchange            = classExchange
	reasonBankTransfers       = "bank_transfers"
	reasonUncategorized       = "uncategorized"
)

// Account types as the Pluggy API spells them. Matched exactly, not case-folded.
const (
	accountTypeBank   = "BANK"
	accountTypeCredit = txTypeCredit
)

// Owner kind overrides, matched exactly.
const (
	kindSpending         = classSpending
	kindIncome           = classIncome
	kindMove             = "move"
	kindInvestmentIncome = classInvestmentIncome
)

// Seed classes stored on Pluggy categories. They are compared against the stored text.
const (
	classSpending           = "spending"
	classIncome             = "income"
	classCardPayment        = "card_payment"
	classCashTransfer       = "cash_transfer"
	classGenericTransfer    = "generic_transfer"
	classSamePersonTransfer = "same_person_transfer"
	classInvestmentMove     = "investment_move"
	classAutomaticSweep     = "automatic_sweep"
	classInvestmentIncome   = "investment_income"
	classInvestmentTax      = "investment_tax"
)

// Transaction types and statuses as Pluggy stores them.
const (
	txTypeCredit    = "CREDIT"
	txTypeDebit     = "DEBIT"
	txStatusPending = "PENDING"
	txStatusPosted  = "POSTED"
)

// cashflowRow is one stored transaction. Date is the BRT calendar day.
type cashflowRow struct {
	ID, AccountID, Date, Description, Type, Status, PluggyCategoryID, SourceClass string
	// Empty when the row belongs to no bill.
	BillID                string
	Amount                float64
	AmountAccountCurrency *float64
	OwnTransfer           bool
	// Nil when Pluggy sends no installment plan for the row.
	InstallmentNumber, TotalInstallments *int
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
	// Seed categories of kind income. An override category in this set replaces a source income category.
	IncomeCategories map[string]bool
	// Seed categories of kind spending. A rule-decided row keeps an override only when it is in this set or IncomeCategories.
	SpendingCategories map[string]bool
	// Resolved description rules, first match wins. Empty means no rules.
	Rules []db.ResolvedCashflowRule
}

type cashflowResult struct {
	Bucket                        cashflowBucket
	Sub, Category, ReviewReason   string
	EffectiveMonth, EffectiveDate string // YYYY-MM, YYYY-MM-DD
	Cents                         int64
	// RuleID is the applied rule's id, empty when no rule decided the row.
	RuleID string
}

// classifyCashflowWithoutRules is the result the row would get with no rules configured.
func classifyCashflowWithoutRules(in cashflowInput) cashflowResult {
	in.Rules = nil
	return classifyCashflow(in)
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
	if in.AccountType == accountTypeCredit {
		cents = -cents
	}

	month, date := cashflowEffectiveDate(in.Row.Date, cashflowMonthOffset(in.Override))
	res := cashflowResult{EffectiveMonth: month, EffectiveDate: date, Cents: cents}

	// Order matters: a future pending row stays committed even under a kind override.
	if in.Today != "" && in.Row.Status == txStatusPending && in.Row.Date > in.Today {
		res.Bucket = bucketCommitted
		res.Category = cashflowCategoryFor(in)
		return res
	}
	if in.Override != nil && in.Override.Kind != nil {
		switch *in.Override.Kind {
		case kindSpending:
			res.Bucket, res.Category = bucketSpending, cashflowCategoryFor(in)
			return res
		case kindIncome:
			res.Bucket, res.Category = bucketIncome, cashflowCategoryFor(in)
			return res
		case kindMove:
			res.Bucket, res.Sub = bucketMove, subOtherManual
			return res
		case kindInvestmentIncome:
			res.Bucket = bucketInvestmentIncome
			return res
		}
	}
	if in.AccountType == accountTypeCredit {
		if rule, ok := cashflowMatchRule(in); ok {
			in = cashflowApplyRule(in, rule)
			res.RuleID = rule.Rule.ID
		}
		cashflowCardRule(in, &res)
		return res
	}
	if in.AccountType == accountTypeBank && in.Row.Type == txTypeCredit {
		if category, ok := cashflowSourceCategory(in.Row.SourceClass); ok {
			res.Bucket, res.Category = bucketIncome, category
			if in.Override != nil && in.IncomeCategories[in.Override.Category] {
				res.Category = in.Override.Category
			}
			return res
		}
	}

	// A provider_out debit is a real investment move, whatever its class, marker or own-transfer flag.
	if in.AccountType == accountTypeBank && in.Row.Type == txTypeDebit && in.Row.SourceClass == sourceProviderOut {
		res.Bucket, res.Sub = bucketMove, cashflowInvestmentSub(cents)
		return res
	}
	if in.AccountType == accountTypeBank {
		if rule, ok := cashflowMatchRule(in); ok && !cashflowOwnAccountRow(in) {
			in = cashflowApplyRule(in, rule)
			res.RuleID = rule.Rule.ID
		}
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
	res.ReviewReason = reasonUncategorized
	return res
}

// Card rows skip the bank rules. A card purchase is spending whatever its class;
// a card payment is a move, and any other credit (refund, chargeback) reduces spending.
func cashflowCardRule(in cashflowInput, res *cashflowResult) {
	entry, mapped := in.Classes[in.Row.PluggyCategoryID]
	if in.Row.Type == txTypeCredit && mapped && (entry.Class == classCardPayment || entry.Class == classCashTransfer) {
		res.Bucket, res.Sub = bucketMove, subCardPayment
		return
	}
	res.Bucket = bucketSpending
	if mapped && entry.Class == classSpending && entry.Category != "" {
		res.Category = cashflowCategoryFor(in)
		return
	}
	res.Category = cashflowOverrideOrUncategorized(in)
	res.ReviewReason = reasonUncategorized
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
	case classCardPayment:
		return bucketMove, subCardPayment, true
	case classInvestmentTax:
		return bucketMove, subInvestmentTax, true
	case classInvestmentIncome:
		return bucketInvestmentIncome, "", true
	case classAutomaticSweep:
		return bucketMove, subAutomaticSweep, true
	case classInvestmentMove:
		liquidity := cashflowHasMarker(in.Row.Description, in.Markers)
		switch {
		case liquidity && cents < 0:
			return bucketMove, subLiquidityIn, true
		case liquidity:
			return bucketMove, subLiquidityOut, true
		}
		return bucketMove, cashflowInvestmentSub(cents), true
	}
	return "", "", false
}

func cashflowInvestmentSub(cents int64) string {
	if cents < 0 {
		return subInvestmentIn
	}
	return subInvestmentOut
}

// cashflowBankRemainderRule runs after the class rules, so card payments, investment
// moves and sweeps keep their bucket even when the row is between own accounts.
func cashflowBankRemainderRule(in cashflowInput, res *cashflowResult) bool {
	entry, mapped := in.Classes[in.Row.PluggyCategoryID]
	switch in.Row.SourceClass {
	case sourceOwnConnected:
		res.Bucket, res.Sub = bucketMove, subOwnTransfer
		return true
	case sourceOwnElsewhere:
		res.Bucket, res.Category, res.ReviewReason = bucketNotCounted, categoryUncategorized, reasonOwnAccountElsewhere
		return true
	case "":
		if in.Row.OwnTransfer || (mapped && entry.Class == classSamePersonTransfer) {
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
	case classGenericTransfer, classCashTransfer:
		res.Bucket, res.Category, res.ReviewReason = bucketSpending, cashflowOverrideOrUncategorized(in), reasonBankTransfers
		return true
	case classIncome:
		if in.Row.Type == txTypeCredit && entry.Category != "" {
			res.Bucket, res.Category = bucketIncome, cashflowCategoryFor(in)
			return true
		}
	case classSpending:
		if entry.Category != "" {
			res.Bucket, res.Category = bucketSpending, cashflowCategoryFor(in)
			return true
		}
	}
	return false
}

// cashflowMatchRule returns the first rule for this account type, direction and folded description.
func cashflowMatchRule(in cashflowInput) (db.ResolvedCashflowRule, bool) {
	folded := cashflowFold(in.Row.Description)
	for _, rule := range in.Rules {
		if string(rule.Rule.AccountType) != in.AccountType {
			continue
		}
		if rule.Rule.Direction != "" && strings.ToUpper(string(rule.Rule.Direction)) != in.Row.Type {
			continue
		}
		if !strings.Contains(folded, cashflowFold(rule.Rule.Match)) {
			continue
		}
		return rule, true
	}
	return db.ResolvedCashflowRule{}, false
}

// cashflowApplyRule swaps the row's seed class and mapped category for the rule's. An override
// category that does not fit the resulting kind is dropped, so the mapped category or Uncategorized applies.
func cashflowApplyRule(in cashflowInput, rule db.ResolvedCashflowRule) cashflowInput {
	entry := cashflowClassEntry{Class: rule.Class, Category: in.Classes[in.Row.PluggyCategoryID].Category}
	switch {
	case rule.Category != "":
		entry.Category = rule.Category
	case !cashflowCategoryFitsClass(in, rule.Class, entry.Category):
		// The seed category is kept only when it belongs to the rule's kind.
		entry.Category = ""
	}
	classes := make(map[string]cashflowClassEntry, len(in.Classes)+1)
	for id, e := range in.Classes {
		classes[id] = e
	}
	classes[in.Row.PluggyCategoryID] = entry
	in.Classes = classes
	if o := in.Override; o != nil && o.Category != "" && !cashflowOverrideFits(in, rule.Class) {
		cleared := *o
		cleared.Category = ""
		in.Override = &cleared
	}
	return in
}

func cashflowOverrideFits(in cashflowInput, class string) bool {
	return cashflowCategoryFitsClass(in, class, in.Override.Category)
}

// cashflowCategoryFitsClass reports whether category is of the kind the class takes.
// Classes that take no category never fit.
func cashflowCategoryFitsClass(in cashflowInput, class, category string) bool {
	switch class {
	case classSpending:
		return in.SpendingCategories[category]
	case classIncome:
		return in.IncomeCategories[category]
	}
	return false
}

// cashflowOwnAccountRow reports whether an own-account step (own connected, own elsewhere,
// or the same-person fallback) would decide a bank row without rules. Rules never apply to it.
func cashflowOwnAccountRow(in cashflowInput) bool {
	entry, mapped := in.Classes[in.Row.PluggyCategoryID]
	switch in.Row.SourceClass {
	case sourceOwnConnected, sourceOwnElsewhere:
		return true
	case "":
		return in.Row.OwnTransfer || (mapped && entry.Class == classSamePersonTransfer)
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
	return textfold.Fold(s)
}

// Only spending and income classes supply a category; any other class falls back to Uncategorized.
func cashflowCategoryFor(in cashflowInput) string {
	if in.Override != nil && in.Override.Category != "" {
		return in.Override.Category
	}
	if entry, ok := in.Classes[in.Row.PluggyCategoryID]; ok && (entry.Class == classSpending || entry.Class == classIncome) && entry.Category != "" {
		return entry.Category
	}
	return categoryUncategorized
}

func cashflowSourceCategory(sourceClass string) (string, bool) {
	switch sourceClass {
	case sourceSalary:
		return "Salary", true
	case sourceRSU:
		return "RSU", true
	case sourceOtherIncome:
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
	d, err := time.Parse(cashflowDayLayout, date)
	if err != nil {
		return "", ""
	}
	first := time.Date(d.Year(), d.Month()+time.Month(offset), 1, 0, 0, 0, 0, time.UTC)
	lastDay := first.AddDate(0, 1, -1).Day()
	day := min(d.Day(), lastDay)
	eff := time.Date(first.Year(), first.Month(), day, 0, 0, 0, 0, time.UTC)
	return eff.Format(cashflowMonthLayout), eff.Format(cashflowDayLayout)
}
