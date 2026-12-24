package services

import (
	"strconv"
	"strings"
	"time"

	"investments-portfolio-manager/backend/internal/config"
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
	categoryUncategorized = db.UncategorizedCategory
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

// cashflowKnownSubs is the closed set of subs the classifier can return. The sub filter
// accepts exactly these; the empty sub of income, spending and other non-move rows is not one.
var cashflowKnownSubs = map[string]bool{
	subOwnTransfer:    true,
	subOtherManual:    true,
	subCardPayment:    true,
	subInvestmentTax:  true,
	subAutomaticSweep: true,
	subLiquidityIn:    true,
	subLiquidityOut:   true,
	subInvestmentIn:   true,
	subInvestmentOut:  true,
}

const (
	reasonOwnAccountElsewhere = "own_account_elsewhere"
	reasonExchange            = classExchange
	reasonBankTransfers       = "bank_transfers"
	reasonUncategorized       = "uncategorized"
	// A row with no amount in reais; it is in no total whatever its kind, rule or status.
	reasonNoReaisAmount = "no_reais_amount"
	// A dollar row with no usable rate yet; it leaves the queue once a rate exists.
	reasonExchangeRateMissing = "exchange_rate_missing"
	// A dollar row of the provider item that no step counts yet.
	reasonForeignAccount = "foreign_account_transaction"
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
	// The stored currency, empty when Pluggy sent none. Readers apply the default; the loader does not.
	Currency string
	// Set on a row of the active provider item in an account that is not in reais. Only a row in reais has an amount.
	ActiveForeign bool
	// Nil when Pluggy sends no installment plan for the row.
	InstallmentNumber, TotalInstallments *int
	// Set by the loader on a dollar row of a foreign account; the classifier then uses it instead of the amount.
	Conversion *cashflowConversion
}

// cashflowOverride is the owner's edit to one row. An empty Category is unset.
type cashflowOverride struct {
	Category    string
	MonthOffset *int
	Kind        *string
	Reviewed    *bool
	// Read only when Kind is move. Empty is an untyped move.
	MoveType string
}

type cashflowClassEntry struct {
	Class, Category string
	// Set by a rule with a move type. Tells an Investment rule from a bare investment_move class.
	MoveType string
}

type cashflowInput struct {
	Row         cashflowRow
	AccountType string
	// Stored currency of the row's account, empty when Pluggy sent none.
	AccountCurrency string
	Override        *cashflowOverride
	Classes         map[string]cashflowClassEntry
	Markers         []string
	// ProviderActive is set while the provider item is read. Provider is set on its own accounts' rows.
	ProviderActive bool
	Provider       bool
	// Provider markers, matched by providerMarkerMatch.
	ProviderRSU, ProviderBroker []string
	Today                       string // BRT YYYY-MM-DD
	// Seed categories of kind income. An override category in this set replaces a source income category.
	IncomeCategories map[string]bool
	// Seed categories of kind spending. Without a kind override, a spending row keeps its stored category only when it is in this set.
	SpendingCategories map[string]bool
	// Resolved description rules, first match wins. Empty means no rules.
	Rules []db.ResolvedCashflowRule
	// Set only while a rule decides the row: the rule's class entry replaces the seed entry.
	ruleEntry *cashflowClassEntry
}

// seedEntry is the row's class entry: the rule's when a rule decides it, else the seed's.
func (in cashflowInput) seedEntry() (cashflowClassEntry, bool) {
	if in.ruleEntry != nil {
		return *in.ruleEntry, true
	}
	entry, ok := in.Classes[in.Row.PluggyCategoryID]
	return entry, ok
}

type cashflowResult struct {
	Bucket                        cashflowBucket
	Sub, Category, ReviewReason   string
	EffectiveMonth, EffectiveDate string // YYYY-MM, YYYY-MM-DD
	Cents                         int64
	// NoAmount is set when the row has no amount in reais. Its Cents is zero and it is in no sum.
	NoAmount bool
	// RuleID is the applied rule's id, empty when no rule decided the row. RuleMatch is its match text.
	RuleID    string
	RuleMatch string
}

// cashflowReaisAmount is the row's amount in reais and whether it has one. In a BRL account the
// account-currency amount is reais when Pluggy sent it; otherwise only a reais row has one. In any
// other account only a reais row has one, and its own amount is used, never the account amount.
func cashflowReaisAmount(accountCurrency string, row cashflowRow) (float64, bool) {
	// An empty currency is unknown here, so it never counts as reais, and the account amount is not reais.
	if row.ActiveForeign {
		return row.Amount, row.Currency == defaultCurrency
	}
	rowReais := currencyOrDefault(row.Currency) == defaultCurrency
	if currencyOrDefault(accountCurrency) == defaultCurrency && row.AmountAccountCurrency != nil {
		return *row.AmountAccountCurrency, true
	}
	if rowReais {
		return row.Amount, true
	}
	return 0, false
}

// cashflowReaisCents is the row's reais amount in centavos and whether it has one. A converted row uses its
// converted amount; a missing rate leaves it without one.
func cashflowReaisCents(accountCurrency string, row cashflowRow) (int64, bool) {
	if row.Conversion != nil {
		return row.Conversion.Cents, row.Conversion.HasRate
	}
	amount, ok := cashflowReaisAmount(accountCurrency, row)
	return cashflowCentavos(amount), ok
}

// cashflowReviewableCurrency reports a currency the page does not convert. Only its row with no reais
// amount may be marked reviewed; a dollar row waits for its amount and stays in To Review.
func cashflowReviewableCurrency(row cashflowRow) bool {
	cur := currencyOrDefault(row.Currency)
	return cur != defaultCurrency && cur != "USD"
}

// cashflowNoAmountResult is the result of a row with no reais amount. It takes no kind, rule or status.
func cashflowNoAmountResult(in cashflowInput) (cashflowResult, bool) {
	if _, ok := cashflowReaisCents(in.AccountCurrency, in.Row); ok {
		return cashflowResult{}, false
	}
	reason := reasonNoReaisAmount
	if in.Row.Conversion != nil {
		reason = reasonExchangeRateMissing
	}
	month, date := cashflowEffectiveDate(in.Row.Date, cashflowMonthOffset(in.Override))
	return cashflowResult{
		Bucket:         bucketNotCounted,
		ReviewReason:   reason,
		EffectiveMonth: month,
		EffectiveDate:  date,
		NoAmount:       true,
	}, true
}

// classifyCashflow is pure: the clock is Input.Today and nothing is logged.
// Each amount is rounded to cents before any summing, and a CREDIT (card)
// account flips the stored sign so the result is the cash effect on the owner.
// The first matching rule may decide the row. A row with a kind or an existing category
// override takes no rule (cashflowRuleExcluded).
func classifyCashflow(in cashflowInput) cashflowResult {
	if res, ok := cashflowNoAmountResult(in); ok {
		return res
	}
	if in.Provider && !cashflowIsCommitted(in) && !cashflowKindOverridden(in) {
		if res, decided := cashflowProviderSteps(in); decided {
			return res
		}
	}
	rule, ok := cashflowRuleFor(in)
	if !ok {
		return classifyCashflowNoRule(in)
	}
	ruled := in
	ruled.Rules = nil
	entry := cashflowRuledEntry(in, rule)
	ruled.ruleEntry = &entry
	if in.Override != nil && in.Override.Category != "" {
		o := *in.Override
		o.Category = ""
		ruled.Override = &o
	}
	res := classifyCashflowNoRule(ruled)
	res.RuleID = rule.Rule.ID
	res.RuleMatch = rule.Rule.Match
	return res
}

// classifyCashflowNoRule classifies a row with no rule applied: the seed class and
// mapped category decide, and the override category is used as the step allows.
func classifyCashflowNoRule(in cashflowInput) cashflowResult {
	if res, ok := cashflowNoAmountResult(in); ok {
		return res
	}
	cents, _ := cashflowReaisCents(in.AccountCurrency, in.Row)
	if in.AccountType == accountTypeCredit {
		cents = -cents
	}

	month, date := cashflowEffectiveDate(in.Row.Date, cashflowMonthOffset(in.Override))
	res := cashflowResult{EffectiveMonth: month, EffectiveDate: date, Cents: cents}

	// Order matters: a future pending row stays committed even under a kind override.
	if cashflowIsCommitted(in) {
		res.Bucket = bucketCommitted
		res.Category = cashflowCategoryFor(in, "")
		return res
	}
	if in.Override != nil && in.Override.Kind != nil {
		switch *in.Override.Kind {
		case kindSpending:
			res.Bucket, res.Category = bucketSpending, cashflowCategoryFor(in, kindSpending)
			return res
		case kindIncome:
			res.Bucket, res.Category = bucketIncome, cashflowCategoryFor(in, kindIncome)
			return res
		case kindMove:
			res.Bucket, res.Sub = bucketMove, cashflowMoveTypeSub(in.Override.MoveType, cents)
			return res
		case kindInvestmentIncome:
			res.Bucket = bucketInvestmentIncome
			return res
		}
	}
	if in.AccountType == accountTypeCredit {
		cashflowCardRule(in, &res)
		return res
	}
	// While the provider item is read, its credits are own transfers: the income counts on arrival there.
	if in.ProviderActive && in.AccountType == accountTypeBank && in.Row.Type == txTypeCredit && in.Row.SourceClass == sourceRSU {
		res.Bucket, res.Sub = bucketMove, subOwnTransfer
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

	// While the provider item is read, money sent to it is an own transfer: its investment counts at the provider.
	if in.AccountType == accountTypeBank && in.Row.Type == txTypeDebit && in.Row.SourceClass == sourceProviderOut {
		res.Bucket, res.Sub = bucketMove, cashflowInvestmentSub(cents)
		if in.ProviderActive {
			res.Sub = subOwnTransfer
		}
		return res
	}
	if in.AccountType == accountTypeBank {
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
	entry, mapped := in.seedEntry()
	if in.Row.Type == txTypeCredit && mapped && (entry.Class == classCardPayment || entry.Class == classCashTransfer) {
		res.Bucket, res.Sub = bucketMove, subCardPayment
		return
	}
	res.Bucket = bucketSpending
	if mapped && entry.Class == classSpending && entry.Category != "" {
		res.Category = cashflowCategoryFor(in, kindSpending)
		return
	}
	res.Category = cashflowOverrideOrUncategorized(in)
	res.ReviewReason = reasonUncategorized
}

// A row whose class supplies no category (transfers, card purchases, refunds) can only
// take the owner's usable override or fall back to Uncategorized.
func cashflowOverrideOrUncategorized(in cashflowInput) string {
	if category, ok := cashflowOverrideCategory(in, kindSpending); ok {
		return category
	}
	return categoryUncategorized
}

// cashflowOverrideCategory is the stored category when the classifier may use it under the
// kind it gives the row; kind "" is a committed row, which takes either kind's category. A kind
// override keeps its category. Otherwise the category must fit the kind when seed kinds are
// loaded; a category no seed kind knows is left to the review queue, so it is used here.
func cashflowOverrideCategory(in cashflowInput, kind string) (string, bool) {
	o := in.Override
	if o == nil || o.Category == "" {
		return "", false
	}
	if o.Kind != nil || kind == "" {
		return o.Category, true
	}
	if len(in.SpendingCategories) == 0 && len(in.IncomeCategories) == 0 {
		return o.Category, true
	}
	if !in.SpendingCategories[o.Category] && !in.IncomeCategories[o.Category] {
		return o.Category, true
	}
	if cashflowCategoryFits(in, kind, o.Category) {
		return o.Category, true
	}
	return "", false
}

// cashflowBankClassRule applies only to BANK rows. Class rules must win over the own-transfer flag.
func cashflowBankClassRule(in cashflowInput, cents int64) (cashflowBucket, string, bool) {
	entry, ok := in.seedEntry()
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
		// A typed Investment is an investment whatever the text says.
		if entry.MoveType == string(config.MoveInvestment) {
			return bucketMove, cashflowInvestmentSub(cents), true
		}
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

// cashflowMoveTypeSub is the sub of an owner's move override. An untyped move stays other manual.
func cashflowMoveTypeSub(moveType string, cents int64) string {
	switch moveType {
	case string(config.MoveCardPayment):
		return subCardPayment
	case string(config.MoveOwnTransfer):
		return subOwnTransfer
	case string(config.MoveInvestment):
		return cashflowInvestmentSub(cents)
	}
	return subOtherManual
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
	entry, mapped := in.seedEntry()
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
			res.Bucket, res.Category = bucketIncome, cashflowCategoryFor(in, kindIncome)
			return true
		}
	case classSpending:
		if entry.Category != "" {
			res.Bucket, res.Category = bucketSpending, cashflowCategoryFor(in, kindSpending)
			return true
		}
	}
	return false
}

// cashflowRuleFor returns the rule that decides a row, if one may.
func cashflowRuleFor(in cashflowInput) (db.ResolvedCashflowRule, bool) {
	if len(in.Rules) == 0 || cashflowRuleExcluded(in) {
		return db.ResolvedCashflowRule{}, false
	}
	return cashflowRuleMatch(in)
}

// cashflowRuleSkipped is the first rule a category-only edit keeps from a row: the rule
// would decide it, were the edit not an existing category. Every other exclusion still applies.
func cashflowRuleSkipped(in cashflowInput) (db.ResolvedCashflowRule, bool) {
	if len(in.Rules) == 0 || !cashflowCategoryExists(in) || cashflowRuleExcludedExceptCategory(in) {
		return db.ResolvedCashflowRule{}, false
	}
	return cashflowRuleMatch(in)
}

// cashflowRuleMatch returns the first rule whose account type, direction and match text fit the row.
func cashflowRuleMatch(in cashflowInput) (db.ResolvedCashflowRule, bool) {
	folded := cashflowFold(in.Row.Description)
	for _, rule := range in.Rules {
		if cashflowRuleFits(in, folded, rule) {
			return rule, true
		}
	}
	return db.ResolvedCashflowRule{}, false
}

// cashflowRuleFits reports the account type, direction and match text of a rule, not what else takes the row.
// folded is the row's description after cashflowFold, so callers fold it once per row.
// An empty needle is contained in every description, so a rule without match text never fits.
func cashflowRuleFits(in cashflowInput, folded string, rule db.ResolvedCashflowRule) bool {
	if string(rule.Rule.AccountType) != in.AccountType {
		return false
	}
	if rule.Rule.Direction != "" && strings.ToUpper(string(rule.Rule.Direction)) != in.Row.Type {
		return false
	}
	needle := cashflowFold(rule.Rule.Match)
	return strings.TrimSpace(needle) != "" && strings.Contains(folded, needle)
}

// cashflowRuleExcluded holds the rows no rule may touch: committed rows, manual edits (a kind,
// or a category that still exists), bank income sources, provider-W debits and own-account rows.
// The test runs on the stored override, so the review queue's probe is covered as well.
func cashflowRuleExcluded(in cashflowInput) bool {
	return cashflowCategoryExists(in) || cashflowRuleExcludedExceptCategory(in)
}

// cashflowRuleExcludedExceptCategory is cashflowRuleExcluded without the existing-category test.
func cashflowRuleExcludedExceptCategory(in cashflowInput) bool {
	return cashflowIsCommitted(in) || cashflowKindOverridden(in) || cashflowProtectedRow(in) || cashflowRuleBarred(in)
}

// cashflowIsCommitted is a pending row dated after today: it stays committed until its date.
func cashflowIsCommitted(in cashflowInput) bool {
	return in.Today != "" && in.Row.Status == txStatusPending && in.Row.Date > in.Today
}

// cashflowKindOverridden reports a kind override the classifier acts on. Rules never change such a row.
func cashflowKindOverridden(in cashflowInput) bool {
	if in.Override == nil || in.Override.Kind == nil {
		return false
	}
	switch *in.Override.Kind {
	case kindSpending, kindIncome, kindMove, kindInvestmentIncome:
		return true
	}
	return false
}

// cashflowProtectedRow is a bank income source, provider-W debit or own-account row. Rules never change them.
func cashflowProtectedRow(in cashflowInput) bool {
	return in.AccountType == accountTypeBank && (cashflowIncomeSourceRow(in) || cashflowOwnAccountRow(in))
}

// cashflowRuledEntry is the class entry a rule gives the row. The seed category is kept only
// when it fits the rule's class; a rule category replaces it.
func cashflowRuledEntry(in cashflowInput, rule db.ResolvedCashflowRule) cashflowClassEntry {
	seed, _ := in.seedEntry()
	entry := cashflowClassEntry{Class: rule.Class, Category: seed.Category, MoveType: rule.MoveType}
	switch {
	case rule.Category != "":
		entry.Category = rule.Category
	case !cashflowCategoryFits(in, rule.Class, seed.Category):
		entry.Category = ""
	}
	return entry
}

// cashflowCategoryExists reports an override category that is a seed or owner category. A
// vanished category is not a manual edit, so it does not block a rule.
func cashflowCategoryExists(in cashflowInput) bool {
	if in.Override == nil || in.Override.Category == "" {
		return false
	}
	c := in.Override.Category
	return in.SpendingCategories[c] || in.IncomeCategories[c]
}

// cashflowCategoryFits reports whether category is in the seed kind that kind names.
// Kinds without categories (transfers, moves) never fit. Bucket names equal class names
// for spending and income, so a result bucket can be passed as kind.
func cashflowCategoryFits(in cashflowInput, kind, category string) bool {
	switch kind {
	case classSpending:
		return in.SpendingCategories[category]
	case classIncome:
		return in.IncomeCategories[category]
	}
	return false
}

// cashflowOwnAccountRow reports an own-account row: an own-connected or own-elsewhere source,
// the own-transfer flag, or the same-person class. Rules skip every such row, including one a
// class step would decide, so no rule can pull a row out of an own-account step.
func cashflowOwnAccountRow(in cashflowInput) bool {
	entry, mapped := in.seedEntry()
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
func cashflowCategoryFor(in cashflowInput, kind string) string {
	if category, ok := cashflowOverrideCategory(in, kind); ok {
		return category
	}
	if entry, ok := in.seedEntry(); ok && (entry.Class == classSpending || entry.Class == classIncome) && entry.Category != "" {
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
