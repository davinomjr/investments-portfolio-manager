package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"investments-portfolio-manager/backend/internal/config"
)

// rulesImportedKey is written in the import's transaction. While it is absent, the next call imports again.
const (
	rulesImportedKey   = "rules_imported"
	rulesImportedValue = "1"
	// invalidValueProblem is the fixed text for a variable that does not parse and has no rule index.
	invalidValueProblem = "invalid value"
)

const (
	cashflowMarkerSQL             = `SELECT value FROM cashflow_meta WHERE key = ?`
	cashflowSetMarkerSQL          = `INSERT INTO cashflow_meta(key, value) VALUES(?, ?)`
	cashflowTopPositionSQL        = `SELECT COALESCE(MIN(position), 1) - 1 FROM cashflow_rules`
	cashflowInsertImportedRuleSQL = `INSERT INTO cashflow_rules(id, position, "match", account_type, direction, class, category, move_type, revision, created_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, '', 1, ?)`
)

// CashflowImportError says why CASHFLOW_RULES was not imported. Rule is the 1-based rule a failure belongs to, or 0
// when it is not tied to one rule. Database is true for a failed statement, whose text is left out.
// Validation is true when Rule failed the rule check, the only failure the banner may number.
type CashflowImportError struct {
	Rule       int
	Database   bool
	Validation bool
	problem    string
}

// ValidationRule is the 1-based rule that failed validation, or 0 for every other failure.
func (e *CashflowImportError) ValidationRule() int {
	if e.Validation {
		return e.Rule
	}
	return 0
}

func (e *CashflowImportError) Error() string {
	switch {
	case e.Database:
		return config.CashflowRulesEnv + " import: database error"
	case e.Rule > 0:
		return fmt.Sprintf("%s rule %d: %s", config.CashflowRulesEnv, e.Rule, e.problem)
	}
	return config.CashflowRulesEnv + ": " + e.problem
}

func databaseImportError() error {
	return &CashflowImportError{Database: true}
}

// ImportCashflowRules stores the CASHFLOW_RULES value in cashflow_rules and returns the number stored.
// It does nothing once the rules_imported marker is set, and an empty value stores nothing and sets no marker.
func ImportCashflowRules(database *sql.DB, raw string) (int, error) {
	tx, err := database.Begin()
	if err != nil {
		return 0, databaseImportError()
	}
	defer func() { _ = tx.Rollback() }()

	var marked string
	err = tx.QueryRow(cashflowMarkerSQL, rulesImportedKey).Scan(&marked)
	if err == nil {
		return 0, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, databaseImportError()
	}

	rules, err := parseImportedRules(raw)
	if err != nil {
		return 0, err
	}
	if len(rules) == 0 {
		return 0, nil
	}
	kinds, err := cashflowCategoryKinds(context.Background(), tx)
	if err != nil {
		return 0, databaseImportError()
	}
	for i, rule := range rules {
		if _, problem := ValidateCashflowRule(variableRuleFields(rule), config.RuleFromVariable, kinds); problem != "" {
			return 0, &CashflowImportError{Rule: i + 1, Validation: true, problem: problem}
		}
	}

	// Imported rules go below every stored rule. The first variable rule gets the highest of them.
	var top int
	if err := tx.QueryRow(cashflowTopPositionSQL).Scan(&top); err != nil {
		return 0, databaseImportError()
	}
	createdAt := time.Now().UTC().Format(time.RFC3339)
	for i, rule := range rules {
		if _, err := tx.Exec(cashflowInsertImportedRuleSQL, rule.ID, top-i, rule.Match,
			rule.AccountType, rule.Direction, rule.Class, rule.Category, createdAt); err != nil {
			return 0, databaseImportError()
		}
	}
	if _, err := tx.Exec(cashflowSetMarkerSQL, rulesImportedKey, rulesImportedValue); err != nil {
		return 0, databaseImportError()
	}
	if err := tx.Commit(); err != nil {
		return 0, databaseImportError()
	}
	return len(rules), nil
}

// parseImportedRules runs the config parser on the raw value. Its failures keep their rule index.
func parseImportedRules(raw string) ([]config.CashflowRule, error) {
	cfg, err := config.LoadCashflowFrom(func(name string) string {
		if name == config.CashflowRulesEnv {
			return raw
		}
		return ""
	})
	if err != nil {
		return nil, &CashflowImportError{problem: invalidValueProblem}
	}
	if cfg.RulesErr != nil {
		return nil, variableRuleFailure(cfg.RulesErr)
	}
	return cfg.Rules, nil
}

// variableRuleFailure turns a CASHFLOW_RULES parse error into the import error kind the service reports.
// It returns nil for a nil error.
func variableRuleFailure(err error) error {
	if err == nil {
		return nil
	}
	var parseErr *config.RuleError
	if errors.As(err, &parseErr) {
		return &CashflowImportError{Rule: parseErr.Index, Validation: parseErr.Validation, problem: parseErr.Problem}
	}
	return &CashflowImportError{problem: invalidValueProblem}
}
