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

const (
	cashflowRulesName = "CASHFLOW_RULES"
	ruleMinMatchRunes = 3
	ruleAccountBank   = "BANK"
	ruleAccountCredit = "CREDIT"
	ruleDirectionDeb  = "debit"
	ruleDirectionCred = "credit"
)

// CashflowRule is one description rule. Direction is "" when absent, meaning both directions.
type CashflowRule struct {
	ID          string
	Match       string
	AccountType string
	Direction   string
	Class       string
	Category    string
}

// cashflowRuleJSON is the wire shape. Direction is a pointer so an empty string is rejected rather than read as absent.
type cashflowRuleJSON struct {
	ID          string  `json:"id"`
	Match       string  `json:"match"`
	AccountType string  `json:"account_type"`
	Direction   *string `json:"direction"`
	Class       string  `json:"class"`
	Category    string  `json:"category"`
}

var ruleIDPattern = regexp.MustCompile(`^[a-z0-9_]{1,20}$`)

// loadCashflowRules parses CASHFLOW_RULES. Errors name the variable and the 1-based rule index, never the rule text or id.
func loadCashflowRules(getenv func(string) string) ([]CashflowRule, error) {
	raw := strings.TrimSpace(getenv(cashflowRulesName))
	if raw == "" {
		return nil, nil
	}
	if index, problem := scanRuleKeys(raw); problem != "" {
		return nil, ruleError(index, problem)
	}
	var elements []json.RawMessage
	dec := json.NewDecoder(strings.NewReader(raw))
	if err := dec.Decode(&elements); err != nil {
		return nil, ruleError(0, "malformed JSON")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, ruleError(0, "malformed JSON")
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
		if wire.AccountType != ruleAccountBank && wire.AccountType != ruleAccountCredit {
			return nil, ruleError(index, "account_type missing or invalid")
		}
		rule := CashflowRule{
			ID:          wire.ID,
			Match:       strings.TrimSpace(wire.Match),
			AccountType: wire.AccountType,
			Class:       wire.Class,
			Category:    wire.Category,
		}
		if wire.Direction != nil {
			if *wire.Direction != ruleDirectionDeb && *wire.Direction != ruleDirectionCred {
				return nil, ruleError(index, "invalid direction")
			}
			rule.Direction = *wire.Direction
		}
		if rule.Class == "" && rule.Category == "" {
			return nil, ruleError(index, "no effect: set class or category")
		}
		rules = append(rules, rule)
	}
	return rules, nil
}

// scanRuleKeys checks that the value is an array of objects with no repeated key in any object. It returns the
// 1-based failing element (0 for the array itself) and a fixed problem text, or "" when the scan passes.
func scanRuleKeys(raw string) (int, string) {
	dec := json.NewDecoder(strings.NewReader(raw))
	if !expectDelim(dec, '[') {
		return 0, "malformed JSON"
	}
	for i := 1; dec.More(); i++ {
		if !expectDelim(dec, '{') {
			return i, "malformed JSON"
		}
		seen := map[string]bool{}
		for dec.More() {
			tok, err := dec.Token()
			key, ok := tok.(string)
			if err != nil || !ok {
				return i, "malformed JSON"
			}
			if seen[key] {
				return i, "duplicate key"
			}
			seen[key] = true
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return i, "malformed JSON"
			}
		}
		if !expectDelim(dec, '}') {
			return i, "malformed JSON"
		}
	}
	if !expectDelim(dec, ']') {
		return 0, "malformed JSON"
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
		return fmt.Errorf("%s: %s", cashflowRulesName, problem)
	}
	return fmt.Errorf("%s rule %d: %s", cashflowRulesName, index, problem)
}
