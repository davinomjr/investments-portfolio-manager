package db

import (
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

// ResolveCashflowRules checks the rules against the migrated seed and returns them with their class resolved.
// Errors name CASHFLOW_RULES and the 1-based rule index only.
func ResolveCashflowRules(database *sql.DB, rules []config.CashflowRule) ([]ResolvedCashflowRule, error) {
	if len(rules) == 0 {
		return nil, nil
	}
	kinds, err := cashflowCategoryKinds(database)
	if err != nil {
		return nil, err
	}
	out := make([]ResolvedCashflowRule, 0, len(rules))
	for i, rule := range rules {
		resolved, problem := resolveCashflowRule(variableRuleFields(rule), kinds)
		if problem != "" {
			return nil, fmt.Errorf("%s rule %d: %s", config.CashflowRulesEnv, i+1, problem)
		}
		out = append(out, resolved)
	}
	return out, nil
}

func cashflowCategoryKinds(database *sql.DB) (map[string]string, error) {
	rows, err := database.Query(cashflowCategoryKindSQL)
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
		AccountType: string(rule.AccountType),
		Direction:   string(rule.Direction),
		Class:       rule.Class,
		Category:    rule.Category,
	}
}

// storedRuleFields maps a stored row. Stored empty strings mean unset, so no Has flag is set.
func storedRuleFields(r CashflowRule) config.RuleFields {
	return config.RuleFields{
		ID:          r.ID,
		Match:       r.Match,
		AccountType: r.AccountType,
		Direction:   r.Direction,
		Class:       r.Class,
		Category:    r.Category,
		MoveType:    r.MoveType,
	}
}

// resolveCashflowRule checks the names and effects of fields that already passed config.CheckRuleFields.
func resolveCashflowRule(f config.RuleFields, kinds map[string]string) (ResolvedCashflowRule, string) {
	resolved := ResolvedCashflowRule{
		Rule: config.CashflowRule{
			ID:          f.ID,
			Match:       f.Match,
			AccountType: config.RuleAccountType(f.AccountType),
			Direction:   config.RuleDirection(f.Direction),
			Class:       f.Class,
			Category:    f.Category,
		},
		Class:    f.Class,
		Category: f.Category,
		MoveType: f.MoveType,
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

	switch config.RuleAccountType(f.AccountType) {
	case config.RuleAccountBank:
		return resolved, ""
	case config.RuleAccountCredit:
		// Move types need BANK, except a card payment, which is allowed on a card's money in.
		if f.MoveType != "" && (f.MoveType != config.MoveCardPayment || f.Direction != string(config.RuleDirectionCredit)) {
			return resolved, "effect not allowed for account"
		}
		if config.RuleDirection(f.Direction) == config.RuleDirectionCredit {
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
