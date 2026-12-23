package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	"investments-portfolio-manager/backend/internal/textfold"
)

// CashflowRulesEnv is the variable holding the description rules. The database package names it in startup errors.
const CashflowRulesEnv = "CASHFLOW_RULES"

const (
	ruleMinMatchRunes = 3
	errMalformedJSON  = "malformed JSON"
)

// RuleAccountType is the account a rule applies to.
type RuleAccountType string

const (
	RuleAccountBank   RuleAccountType = "BANK"
	RuleAccountCredit RuleAccountType = "CREDIT"
)

// RuleDirection limits a rule to one stored transaction type.
type RuleDirection string

const (
	RuleDirectionDebit  RuleDirection = "debit"
	RuleDirectionCredit RuleDirection = "credit"
)

// CashflowRule is one description rule. Direction is "" when absent, meaning both directions.
type CashflowRule struct {
	ID          string
	Match       string
	AccountType RuleAccountType
	Direction   RuleDirection
	Class       string
	Category    string
}

// cashflowRuleJSON is the wire shape. Direction, class and category are pointers so an empty string is rejected rather than read as absent.
type cashflowRuleJSON struct {
	ID          string          `json:"id"`
	Match       string          `json:"match"`
	AccountType RuleAccountType `json:"account_type"`
	Direction   *RuleDirection  `json:"direction"`
	Class       *string         `json:"class"`
	Category    *string         `json:"category"`
}

// cashflowRuleKeys are the only keys a rule may carry. encoding/json matches keys case-insensitively, so the scan checks exact spelling.
var cashflowRuleKeys = map[string]bool{
	"id": true, "match": true, "account_type": true, "direction": true, "class": true, "category": true,
}

var ruleIDPattern = regexp.MustCompile(`^[a-z0-9_]{1,20}$`)

// loadCashflowRules parses CASHFLOW_RULES. Errors name the variable and the 1-based rule index, never the rule text or id.
func loadCashflowRules(getenv func(string) string) ([]CashflowRule, error) {
	raw := strings.TrimSpace(getenv(CashflowRulesEnv))
	if raw == "" {
		return nil, nil
	}
	if index, problem := scanRuleKeys(raw); problem != "" {
		return nil, ruleError(index, problem)
	}
	var elements []json.RawMessage
	dec := json.NewDecoder(strings.NewReader(raw))
	if err := dec.Decode(&elements); err != nil {
		return nil, ruleError(0, errMalformedJSON)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, ruleError(0, errMalformedJSON)
	}

	var (
		rules []CashflowRule
		ids   = map[string]bool{}
	)
	for i, element := range elements {
		index := i + 1
		var wire cashflowRuleJSON
		fields := json.NewDecoder(bytes.NewReader(element))
		fields.DisallowUnknownFields()
		if err := fields.Decode(&wire); err != nil {
			return nil, ruleError(index, "unknown key or wrong value type")
		}
		if !ruleIDPattern.MatchString(wire.ID) {
			return nil, ruleError(index, "id missing or invalid")
		}
		if ids[wire.ID] {
			return nil, ruleError(index, "duplicate id")
		}
		ids[wire.ID] = true
		if utf8.RuneCountInString(strings.TrimSpace(textfold.Fold(wire.Match))) < ruleMinMatchRunes {
			return nil, ruleError(index, "match missing or under 3 characters")
		}
		if wire.AccountType != RuleAccountBank && wire.AccountType != RuleAccountCredit {
			return nil, ruleError(index, "account_type missing or invalid")
		}
		rule := CashflowRule{
			ID:          wire.ID,
			Match:       wire.Match,
			AccountType: wire.AccountType,
		}
		if wire.Direction != nil {
			if *wire.Direction != RuleDirectionDebit && *wire.Direction != RuleDirectionCredit {
				return nil, ruleError(index, "invalid direction")
			}
			rule.Direction = *wire.Direction
		}
		if wire.Class != nil {
			if *wire.Class == "" {
				return nil, ruleError(index, "unknown class")
			}
			rule.Class = *wire.Class
		}
		if wire.Category != nil {
			if *wire.Category == "" {
				return nil, ruleError(index, "unknown category")
			}
			rule.Category = *wire.Category
		}
		if rule.Class == "" && rule.Category == "" {
			return nil, ruleError(index, "no effect: set class or category")
		}
		rules = append(rules, rule)
	}
	return rules, nil
}

// scanRuleKeys checks that the value is an array of objects whose keys are exactly the known names, each used once,
// with no null values. It returns the 1-based failing element (0 for the array itself) and a fixed problem text,
// or "" when the scan passes.
func scanRuleKeys(raw string) (int, string) {
	dec := json.NewDecoder(strings.NewReader(raw))
	if !expectDelim(dec, '[') {
		return 0, errMalformedJSON
	}
	for i := 1; dec.More(); i++ {
		if !expectDelim(dec, '{') {
			return i, errMalformedJSON
		}
		seen := map[string]bool{}
		for dec.More() {
			tok, err := dec.Token()
			key, ok := tok.(string)
			if err != nil || !ok {
				return i, errMalformedJSON
			}
			if !cashflowRuleKeys[key] {
				return i, "unknown key"
			}
			if seen[key] {
				return i, "duplicate key"
			}
			seen[key] = true
			var value json.RawMessage
			if err := dec.Decode(&value); err != nil {
				return i, errMalformedJSON
			}
			if string(value) == "null" {
				return i, "null value"
			}
		}
		if !expectDelim(dec, '}') {
			return i, errMalformedJSON
		}
	}
	if !expectDelim(dec, ']') {
		return 0, errMalformedJSON
	}
	return 0, ""
}

func expectDelim(dec *json.Decoder, want json.Delim) bool {
	tok, err := dec.Token()
	delim, ok := tok.(json.Delim)
	return err == nil && ok && delim == want
}

func ruleError(index int, problem string) error {
	if index == 0 {
		return fmt.Errorf("%s: %s", CashflowRulesEnv, problem)
	}
	return fmt.Errorf("%s rule %d: %s", CashflowRulesEnv, index, problem)
}
