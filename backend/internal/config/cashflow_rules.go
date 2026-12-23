package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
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

// fields maps the wire shape to the shared check. A present key with an empty value keeps its Has flag set.
func (w cashflowRuleJSON) fields(duplicateID bool) RuleFields {
	f := RuleFields{
		ID:          w.ID,
		Match:       w.Match,
		AccountType: w.AccountType,
		DuplicateID: duplicateID,
	}
	if w.Direction != nil {
		f.HasDirection = true
		f.Direction = *w.Direction
	}
	if w.Class != nil {
		f.HasClass = true
		f.Class = *w.Class
	}
	if w.Category != nil {
		f.HasCategory = true
		f.Category = *w.Category
	}
	return f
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
		values := wire.fields(ids[wire.ID])
		if problem := CheckRuleFields(values, RuleFromVariable); problem != "" {
			return nil, &RuleError{Index: index, Problem: problem, Validation: true}
		}
		ids[wire.ID] = true
		rules = append(rules, CashflowRule{
			ID:          values.ID,
			Match:       values.Match,
			AccountType: values.AccountType,
			Direction:   values.Direction,
			Class:       values.Class,
			Category:    values.Category,
		})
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

// RuleError is a CASHFLOW_RULES parse failure. Index is the 1-based rule it belongs to, or 0 when it is not tied to one rule.
// Validation is true only when a parsed rule failed the field check; a shape or JSON error is not a validation failure.
type RuleError struct {
	Index      int
	Problem    string
	Validation bool
}

func (e *RuleError) Error() string {
	if e.Index == 0 {
		return fmt.Sprintf("%s: %s", CashflowRulesEnv, e.Problem)
	}
	return fmt.Sprintf("%s rule %d: %s", CashflowRulesEnv, e.Index, e.Problem)
}

func ruleError(index int, problem string) error {
	return &RuleError{Index: index, Problem: problem}
}
