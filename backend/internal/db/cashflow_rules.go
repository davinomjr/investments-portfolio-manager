package db

import (
	"context"
	"database/sql"
	"fmt"

	"investments-portfolio-manager/backend/internal/config"
)

const cashflowCategoryKindSQL = `SELECT name, kind FROM cashflow_category_kinds`

// ResolvedCashflowRule is a rule whose class is settled. A category-only rule takes the kind of its category.
// A move type rule has an empty Class (investment) or the class its move type names.
type ResolvedCashflowRule struct {
	Rule     config.CashflowRule
	Class    string
	Category string
	MoveType string
}

// SkippedCashflowRule is a stored rule the validator refused. Match is its text, shown in the summary warning.
type SkippedCashflowRule struct {
	Match, Problem string
}

// CashflowRuleStatus is one stored rule with the validator's verdict. Problem is "" when the rule applies.
// Editable is the form's verdict on the stored shape, whether or not the rule applies.
type CashflowRuleStatus struct {
	Stored   CashflowRule
	Resolved ResolvedCashflowRule
	Problem  string
	Editable bool
}

// LoadCashflowRuleStatuses reads every stored rule, highest position first, with the shared validator's verdict.
// A refused rule is reported, not dropped, and does not stop the rules after it.
func LoadCashflowRuleStatuses(ctx context.Context, q cashflowContextQuerier) ([]CashflowRuleStatus, error) {
	stored, err := ListCashflowRules(ctx, q)
	if err != nil {
		return nil, err
	}
	if len(stored) == 0 {
		return nil, nil
	}
	kinds, err := cashflowCategoryKinds(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make([]CashflowRuleStatus, 0, len(stored))
	for _, r := range stored {
		resolved, problem := ValidateStoredCashflowRule(r, kinds)
		out = append(out, CashflowRuleStatus{
			Stored:   r,
			Resolved: resolved,
			Problem:  problem,
			Editable: CashflowRuleEditable(storedRuleFields(r), kinds),
		})
	}
	return out, nil
}

// SplitCashflowRules separates the rules that apply, highest position first, from the refused ones.
func SplitCashflowRules(statuses []CashflowRuleStatus) ([]ResolvedCashflowRule, []SkippedCashflowRule) {
	var rules []ResolvedCashflowRule
	var skipped []SkippedCashflowRule
	for _, st := range statuses {
		if st.Problem != "" {
			skipped = append(skipped, SkippedCashflowRule{Match: st.Stored.Match, Problem: st.Problem})
			continue
		}
		rules = append(rules, st.Resolved)
	}
	return rules, skipped
}

// LoadCashflowRules returns the rules that apply and the stored rules the validator refused.
func LoadCashflowRules(ctx context.Context, q cashflowContextQuerier) ([]ResolvedCashflowRule, []SkippedCashflowRule, error) {
	statuses, err := LoadCashflowRuleStatuses(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	rules, skipped := SplitCashflowRules(statuses)
	return rules, skipped, nil
}

// CashflowRuleEditable is the one check that says whether the transaction form can show and save a rule of this
// shape. The form offers spending and income categories, card payment, own transfer, investment and investment
// income; any other shape is view and delete only. Unknown categories are not editable.
func CashflowRuleEditable(f config.RuleFields, kinds map[string]string) bool {
	bank := f.AccountType == config.RuleAccountBank
	credit := f.AccountType == config.RuleAccountCredit
	if !bank && !credit {
		return false
	}
	if f.Direction != "" && f.Direction != config.RuleDirectionDebit && f.Direction != config.RuleDirectionCredit {
		return false
	}
	moneyIn := f.Direction == config.RuleDirectionCredit
	switch f.MoveType {
	case config.MoveInvestment:
		return bank && f.Class == classInvestmentMoveName && f.Category == ""
	case config.MoveCardPayment:
		return f.Class == cashflowClassCardPayment && f.Category == "" && (bank || moneyIn)
	case config.MoveOwnTransfer:
		return bank && f.Class == classSamePersonTransferName && f.Category == ""
	case "":
	default:
		return false
	}
	if f.Category == "" {
		switch f.Class {
		case cashflowClassCardPayment:
			return bank || moneyIn
		case classSamePersonTransferName:
			return bank
		case classInvestmentIncomeName:
			return bank
		}
		return false
	}
	kind, ok := kinds[f.Category]
	if !ok || (f.Class != "" && f.Class != kind) {
		return false
	}
	switch kind {
	case cashflowKindSpending:
		return true
	case cashflowKindIncome:
		return bank && moneyIn
	}
	return false
}

const (
	classInvestmentMoveName     = config.ClassInvestmentMove
	classSamePersonTransferName = config.ClassSamePersonTransfer
	classInvestmentIncomeName   = "investment_income"
	// An override of a vanished transaction names nothing the owner can clear, so it is left out.
	// A stored rule counts even when the validator skips it, because it still names the category.
	cashflowCategoriesInUseSQL = `SELECT DISTINCT o.category FROM transaction_overrides o
		JOIN transactions t ON t.id = o.transaction_id
		JOIN accounts a ON a.id = t.account_id
		WHERE o.category <> ''
		AND NOT EXISTS (SELECT 1 FROM accounts f WHERE f.item_id = a.item_id AND f.currency NOT IN ('', 'BRL'))
		UNION
		SELECT category FROM cashflow_rules WHERE category <> ''`
	cashflowRulesImportedSQL = `SELECT value FROM cashflow_meta WHERE key = ?`
)

// CashflowCategoriesInUse returns the category names that an override of an existing transaction or any
// stored rule names, matched exactly. The owner-category list and the delete both use it. A name the seed
// also provides is never listed as an owner category, so this set is not consulted for it.
func CashflowCategoriesInUse(ctx context.Context, q cashflowContextQuerier) (map[string]bool, error) {
	rows, err := q.QueryContext(ctx, cashflowCategoriesInUseSQL)
	if err != nil {
		return nil, fmt.Errorf("list categories in use: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("list categories in use: %w", err)
		}
		out[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list categories in use: %w", err)
	}
	return out, nil
}

// CashflowRulesImported reports whether the startup import has set its marker.
func CashflowRulesImported(ctx context.Context, q cashflowContextQuerier) (bool, error) {
	rows, err := q.QueryContext(ctx, cashflowRulesImportedSQL, rulesImportedKey)
	if err != nil {
		return false, fmt.Errorf("read cashflow rules marker: %w", err)
	}
	defer func() { _ = rows.Close() }()
	found := rows.Next()
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("read cashflow rules marker: %w", err)
	}
	return found, nil
}

// ResolveCashflowRules checks the rules against the migrated seed and returns them with their class resolved.
// Errors are a *CashflowImportError: a rule index for a rule that fails, a database error otherwise.
func ResolveCashflowRules(database *sql.DB, rules []config.CashflowRule) ([]ResolvedCashflowRule, error) {
	if len(rules) == 0 {
		return nil, nil
	}
	kinds, err := cashflowCategoryKinds(context.Background(), database)
	if err != nil {
		return nil, databaseImportError()
	}
	out := make([]ResolvedCashflowRule, 0, len(rules))
	for i, rule := range rules {
		resolved, problem := resolveCashflowRule(variableRuleFields(rule), kinds)
		if problem != "" {
			return nil, &CashflowImportError{Rule: i + 1, Validation: true, problem: problem}
		}
		out = append(out, resolved)
	}
	return out, nil
}

func cashflowCategoryKinds(ctx context.Context, database cashflowContextQuerier) (map[string]string, error) {
	rows, err := database.QueryContext(ctx, cashflowCategoryKindSQL)
	if err != nil {
		return nil, fmt.Errorf("load cashflow categories: %w", err)
	}
	defer func() { _ = rows.Close() }()
	kinds := map[string]string{}
	for rows.Next() {
		var name, kind string
		if err := rows.Scan(&name, &kind); err != nil {
			return nil, fmt.Errorf("load cashflow categories: %w", err)
		}
		kinds[name] = kind
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("load cashflow categories: %w", err)
	}
	return kinds, nil
}

// ValidateCashflowRule is the one rule check. It runs the field checks, then the class and category names, the fit
// and the allowed effects against the seed. The problem is a fixed text, or "" when the rule is allowed.
func ValidateCashflowRule(f config.RuleFields, src config.RuleSource, kinds map[string]string) (ResolvedCashflowRule, string) {
	if problem := config.CheckRuleFields(f, src); problem != "" {
		return ResolvedCashflowRule{}, problem
	}
	return resolveCashflowRule(f, kinds)
}

// ValidateStoredCashflowRule checks a rule read from the store with the same validator as the variable.
func ValidateStoredCashflowRule(r CashflowRule, kinds map[string]string) (ResolvedCashflowRule, string) {
	return ValidateCashflowRule(storedRuleFields(r), config.RuleFromStore, kinds)
}

// variableRuleFields maps a parsed rule to fields. The config loader has already run config.CheckRuleFields on it,
// so ResolveCashflowRules checks only the names and effects.
func variableRuleFields(rule config.CashflowRule) config.RuleFields {
	return config.RuleFields{
		ID:          rule.ID,
		Match:       rule.Match,
		AccountType: rule.AccountType,
		Direction:   rule.Direction,
		Class:       rule.Class,
		Category:    rule.Category,
	}
}

// CashflowStoredRuleEditable is CashflowRuleEditable for a stored rule, whether or not it applies.
func CashflowStoredRuleEditable(r CashflowRule, kinds map[string]string) bool {
	return CashflowRuleEditable(storedRuleFields(r), kinds)
}

// storedRuleFields maps a stored row. Stored empty strings mean unset, so no Has flag is set.
func storedRuleFields(r CashflowRule) config.RuleFields {
	return config.RuleFields{
		ID:          r.ID,
		Match:       r.Match,
		AccountType: config.RuleAccountType(r.AccountType),
		Direction:   config.RuleDirection(r.Direction),
		Class:       r.Class,
		Category:    r.Category,
		MoveType:    config.RuleMoveType(r.MoveType),
	}
}

// resolveCashflowRule checks the names and effects of fields that already passed config.CheckRuleFields.
func resolveCashflowRule(f config.RuleFields, kinds map[string]string) (ResolvedCashflowRule, string) {
	resolved := ResolvedCashflowRule{
		Rule: config.CashflowRule{
			ID:          f.ID,
			Match:       f.Match,
			AccountType: f.AccountType,
			Direction:   f.Direction,
			Class:       f.Class,
			Category:    f.Category,
		},
		Class:    f.Class,
		Category: f.Category,
		MoveType: string(f.MoveType),
	}
	if f.Class != "" && !cashflowClasses[f.Class] {
		return resolved, "unknown class"
	}
	if f.Category != "" {
		kind, ok := kinds[f.Category]
		if !ok {
			return resolved, "unknown category"
		}
		if f.Class == "" {
			resolved.Class = kind
		}
		if resolved.Class != kind {
			return resolved, "category does not fit class"
		}
	}

	switch f.AccountType {
	case config.RuleAccountBank:
		return resolved, ""
	case config.RuleAccountCredit:
		// Move types need BANK, except a card payment, which is allowed on a card's money in.
		if f.MoveType != "" && (f.MoveType != config.MoveCardPayment || f.Direction != config.RuleDirectionCredit) {
			return resolved, "effect not allowed for account"
		}
		if f.Direction == config.RuleDirectionCredit {
			switch resolved.Class {
			case cashflowClassCardPayment, cashflowClassCashTransfer, cashflowKindSpending:
				return resolved, ""
			}
			return resolved, "effect not allowed for account"
		}
		if resolved.Class == cashflowKindSpending {
			return resolved, ""
		}
		return resolved, "effect not allowed for account"
	}
	return resolved, "account_type invalid"
}
