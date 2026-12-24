package db

import (
	"database/sql"
	"fmt"

	"investments-portfolio-manager/backend/internal/config"
)

const cashflowCategoryKindSQL = `SELECT name, kind FROM cashflow_category_kinds`

// ResolvedCashflowRule is a rule whose class is settled. A category-only rule takes the kind of its category.
type ResolvedCashflowRule struct {
	Rule     config.CashflowRule
	Class    string
	Category string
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
		resolved, problem := resolveCashflowRule(rule, kinds)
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

// resolveCashflowRule returns a fixed problem text, or "" when the rule is allowed.
func resolveCashflowRule(rule config.CashflowRule, kinds map[string]string) (ResolvedCashflowRule, string) {
	resolved := ResolvedCashflowRule{Rule: rule, Class: rule.Class, Category: rule.Category}
	if rule.Class != "" && !cashflowClasses[rule.Class] {
		return resolved, "unknown class"
	}
	if rule.Category != "" {
		kind, ok := kinds[rule.Category]
		if !ok {
			return resolved, "unknown category"
		}
		if rule.Class == "" {
			resolved.Class = kind
		}
		if resolved.Class != kind {
			return resolved, "category does not fit class"
		}
	}

	switch rule.AccountType {
	case config.RuleAccountBank:
		return resolved, ""
	case config.RuleAccountCredit:
		if rule.Direction == config.RuleDirectionCredit {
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
